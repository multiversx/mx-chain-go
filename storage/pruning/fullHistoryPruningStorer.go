package pruning

import (
	"encoding/hex"
	"errors"
	"fmt"
	"math"

	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-go/storage"
)

// FullHistoryPruningStorer represents a storer for full history nodes
// which creates a new persister for each epoch and removes older activePersisters
type FullHistoryPruningStorer struct {
	*PruningStorer
	args            StorerArgs
	shardId         string
	oldEpochs       *oldEpochPersisters
	coldOpenLimiter ColdOpenLimiter
}

// NewFullHistoryPruningStorer will return a new instance of PruningStorer without sharded directories' naming scheme
func NewFullHistoryPruningStorer(args FullHistoryStorerArgs) (*FullHistoryPruningStorer, error) {
	return initFullHistoryPruningStorer(args, "")
}

// NewShardedFullHistoryPruningStorer will return a new instance of PruningStorer with sharded directories' naming scheme
func NewShardedFullHistoryPruningStorer(
	args FullHistoryStorerArgs,
	shardID uint32,
) (*FullHistoryPruningStorer, error) {
	shardStr := fmt.Sprintf("%d", shardID)
	return initFullHistoryPruningStorer(args, shardStr)
}

func initFullHistoryPruningStorer(args FullHistoryStorerArgs, shardId string) (*FullHistoryPruningStorer, error) {
	err := checkArgs(args.StorerArgs)
	if err != nil {
		return nil, err
	}

	activePersisters, persistersMapByEpoch, err := initPersistersInEpoch(args.StorerArgs, shardId)
	if err != nil {
		return nil, err
	}

	ps, err := initPruningStorer(args.StorerArgs, shardId, activePersisters, persistersMapByEpoch)
	if err != nil {
		return nil, err
	}

	ps.registerHandler(args.Notifier)

	if args.NumOfOldActivePersisters < 1 || args.NumOfOldActivePersisters > math.MaxInt32 {
		return nil, storage.ErrInvalidNumberOfOldPersisters
	}
	if check.IfNil(args.ColdOpenLimiter) {
		return nil, storage.ErrNilColdOpenLimiter
	}

	return &FullHistoryPruningStorer{
		PruningStorer:   ps,
		args:            args.StorerArgs,
		shardId:         shardId,
		oldEpochs:       newOldEpochPersisters(int(args.NumOfOldActivePersisters)),
		coldOpenLimiter: args.ColdOpenLimiter,
	}, nil
}

// GetFromEpoch will search a key only in the persister for the given epoch
func (fhps *FullHistoryPruningStorer) GetFromEpoch(key []byte, epoch uint32) ([]byte, error) {
	value, err := fhps.searchInEpoch(key, epoch)
	if err == nil && value != nil {
		return value, nil
	}

	fallbackValue, fallbackErr := fhps.searchInEpoch(key, epoch+1)
	if fallbackErr == nil && fallbackValue != nil {
		return fallbackValue, nil
	}
	if err != nil && !storage.IsNotFoundInStorageErr(err) {
		return nil, err
	}

	return fallbackValue, fallbackErr
}

// GetBulkFromEpoch will search a bulk of keys in the persister for the given epoch.
// Missing keys are skipped; other storage errors are returned.
func (fhps *FullHistoryPruningStorer) GetBulkFromEpoch(keys [][]byte, epoch uint32) ([]data.KeyValuePair, error) {
	res, err := fhps.searchBulkInEpoch(keys, epoch)
	if err == nil && len(res) > 0 {
		return res, nil
	}
	if err != nil && !storage.IsNotFoundInStorageErr(err) {
		return nil, err
	}

	return fhps.searchBulkInEpoch(keys, epoch+1)
}

func (fhps *FullHistoryPruningStorer) searchBulkInEpoch(keys [][]byte, epoch uint32) ([]data.KeyValuePair, error) {
	persister, release, err := fhps.getPersisterForRead(epoch)
	if err != nil {
		return nil, err
	}
	defer release()

	results := make([]data.KeyValuePair, 0, len(keys))
	for _, key := range keys {
		dataInCache, found := fhps.cacher.Get(key)
		if found {
			keyValue := data.KeyValuePair{Key: key, Value: dataInCache.([]byte)}
			results = append(results, keyValue)
			continue
		}
		value, errGet := persister.Get(key)
		if errGet != nil && !storage.IsNotFoundInStorageErr(errGet) {
			return nil, errGet
		}
		if errGet == nil && value != nil {
			keyValue := data.KeyValuePair{Key: key, Value: value}
			results = append(results, keyValue)
		}
	}

	return results, nil
}

// PutInEpoch will set the key-value pair in the given epoch
func (fhps *FullHistoryPruningStorer) PutInEpoch(key []byte, data []byte, epoch uint32) error {
	fhps.cacher.Put(key, data, len(data))

	persister, release, err := fhps.getOrOpenPersister(epoch)
	if err != nil {
		return err
	}
	defer release()

	return fhps.doPutInPersister(key, data, persister, epoch)
}

func (fhps *FullHistoryPruningStorer) searchInEpoch(key []byte, epoch uint32) ([]byte, error) {
	if fhps.isEpochActive(epoch) {
		return fhps.PruningStorer.SearchFirst(key)
	}

	value, err := fhps.getFromOldEpoch(key, epoch)
	if err != nil {
		return nil, err
	}

	return value, nil
}

func (fhps *FullHistoryPruningStorer) isEpochActive(epoch uint32) bool {
	fhps.lock.RLock()
	defer fhps.lock.RUnlock()

	return fhps.isEpochActiveUnprotected(epoch)
}

func (fhps *FullHistoryPruningStorer) isEpochActiveUnprotected(epoch uint32) bool {
	oldestEpochInCurrentSetting := fhps.activePersisters[len(fhps.activePersisters)-1].epoch
	newestEpochInCurrentSetting := fhps.activePersisters[0].epoch

	return epoch >= oldestEpochInCurrentSetting && epoch <= newestEpochInCurrentSetting
}

func (fhps *FullHistoryPruningStorer) getFromOldEpoch(key []byte, epoch uint32) ([]byte, error) {
	persister, release, err := fhps.getPersisterForRead(epoch)
	if err != nil {
		return nil, err
	}
	defer release()

	res, err := persister.Get(key)
	if err == nil {
		return res, nil
	}

	log.Trace("FullHistoryPruningStorer.getFromOldEpoch",
		"id", fhps.identifier,
		"epoch", epoch,
		"key", key,
		"error", err.Error())

	return nil, fmt.Errorf("key %s not found in %s",
		hex.EncodeToString(key), fhps.identifier)
}

// getOrOpenPersister returns the persister for the provided epoch, creating it if it does not exist.
// It must only be called on write paths (PutInEpoch), where the epoch is decided by the node itself.
func (fhps *FullHistoryPruningStorer) getOrOpenPersister(epoch uint32) (storage.Persister, func(), error) {
	return fhps.getPersister(epoch, false)
}

// getPersisterForRead opens existing databases only, within the cold open limits; reads must not create missing databases.
func (fhps *FullHistoryPruningStorer) getPersisterForRead(epoch uint32) (storage.Persister, func(), error) {
	persister, release, err := fhps.getPersister(epoch, true)
	if err != nil && !errors.Is(err, storage.ErrPersisterNotFoundForEpoch) && !errors.Is(err, storage.ErrTooManyColdOpens) {
		return nil, nil, fmt.Errorf("%w: epoch %d, id %s: %w", storage.ErrPersisterAccess, epoch, fhps.identifier, err)
	}

	return persister, release, err
}

// getPersister returns the persister of the epoch and the function to call once done with it
func (fhps *FullHistoryPruningStorer) getPersister(epoch uint32, isUntrustedRead bool) (storage.Persister, func(), error) {
	pdata, ok := fhps.getOpenPersisterOwnedByPruningStorer(epoch)
	if ok {
		return pdata.getPersister(), func() {}, nil
	}

	for {
		entry, wait, toClose, err := fhps.oldEpochs.acquire(epoch)
		fhps.closeOldEpochPersisters(toClose)
		if err != nil {
			return nil, nil, err
		}
		if entry != nil {
			return entry.pdata.getPersister(), fhps.releaseFunc(entry), nil
		}
		if wait != nil {
			<-wait
			continue
		}

		return fhps.openOldEpochPersister(epoch, isUntrustedRead)
	}
}

// getOpenPersisterOwnedByPruningStorer returns the persister of an active epoch, or one opened in advance by the pruning storer
func (fhps *FullHistoryPruningStorer) getOpenPersisterOwnedByPruningStorer(epoch uint32) (*persisterData, bool) {
	fhps.lock.RLock()
	defer fhps.lock.RUnlock()

	pdata, ok := fhps.persistersMapByEpoch[epoch]
	if !ok || pdata.getIsClosed() {
		return nil, false
	}

	isOpenedInAdvance := epoch == fhps.activePersisters[0].epoch+1
	if fhps.isEpochActiveUnprotected(epoch) || isOpenedInAdvance {
		return pdata, true
	}

	return nil, false
}

func (fhps *FullHistoryPruningStorer) openOldEpochPersister(epoch uint32, isUntrustedRead bool) (storage.Persister, func(), error) {
	pdata, isOwnedByPruningStorer, err := fhps.openPersisterData(epoch, isUntrustedRead)
	if err != nil || isOwnedByPruningStorer {
		fhps.oldEpochs.finishOpening(epoch, nil)
		if err != nil {
			return nil, nil, err
		}

		return pdata.getPersister(), func() {}, nil
	}

	entry, toClose := fhps.oldEpochs.finishOpening(epoch, pdata)
	fhps.closeOldEpochPersisters(toClose)
	log.Trace("full history pruning storer - opened old epoch persister", "id", fhps.identifier, "epoch", epoch)

	return entry.pdata.getPersister(), fhps.releaseFunc(entry), nil
}

// openPersisterData opens the database of an old epoch. Persister data found open belongs to the pruning storer.
// The disk operations hold no lock that regular reads and writes wait on, except for persister data known by the
// pruning storer, which is reopened under the read lock as the epoch change logic may reopen it too.
func (fhps *FullHistoryPruningStorer) openPersisterData(epoch uint32, isUntrustedRead bool) (*persisterData, bool, error) {
	fhps.lock.RLock()
	pdata, exists := fhps.persistersMapByEpoch[epoch]
	if exists {
		isOwnedByPruningStorer, err := fhps.openKnownPersisterDataUnprotected(pdata, isUntrustedRead)
		fhps.lock.RUnlock()
		return pdata, isOwnedByPruningStorer, err
	}

	// the epoch change logic only creates epochs above the newest one, so older ones can be held privately
	isPrivate := epoch < fhps.activePersisters[0].epoch
	var err error
	if isUntrustedRead {
		err = fhps.checkPersisterExistsForEpochUnprotected(epoch)
	}
	fhps.lock.RUnlock()
	if err != nil {
		return nil, false, err
	}

	if isPrivate {
		pdata, err = fhps.createPersisterData(epoch, isUntrustedRead)
		return pdata, false, err
	}

	return fhps.createPersisterDataInMap(epoch, isUntrustedRead)
}

func (fhps *FullHistoryPruningStorer) createPersisterDataInMap(epoch uint32, isUntrustedRead bool) (*persisterData, bool, error) {
	fhps.lock.Lock()
	defer fhps.lock.Unlock()

	pdata, exists := fhps.persistersMapByEpoch[epoch]
	if exists {
		isOwnedByPruningStorer, err := fhps.openKnownPersisterDataUnprotected(pdata, isUntrustedRead)
		return pdata, isOwnedByPruningStorer, err
	}

	pdata, err := fhps.createPersisterData(epoch, isUntrustedRead)
	if err != nil {
		return nil, false, err
	}
	fhps.persistersMapByEpoch[epoch] = pdata

	return pdata, false, nil
}

// openKnownPersisterDataUnprotected reopens persister data from the pruning storer's map, if closed.
// It returns true if the persister data was open, so it is owned by the pruning storer.
// It must be called while holding fhps.lock.
func (fhps *FullHistoryPruningStorer) openKnownPersisterDataUnprotected(pdata *persisterData, isUntrustedRead bool) (bool, error) {
	if !pdata.getIsClosed() {
		return true, nil
	}

	release, err := fhps.acquireColdOpen(isUntrustedRead)
	if err != nil {
		return false, err
	}
	defer release()

	persister, err := fhps.args.PersisterFactory.Create(pdata.path)
	if err != nil {
		return false, err
	}
	pdata.setPersisterAndIsClosed(persister, false)

	return false, nil
}

func (fhps *FullHistoryPruningStorer) createPersisterData(epoch uint32, isUntrustedRead bool) (*persisterData, error) {
	release, err := fhps.acquireColdOpen(isUntrustedRead)
	if err != nil {
		return nil, err
	}
	defer release()

	filePath := createPersisterPathForEpoch(fhps.args, epoch, fhps.shardId)
	return createPersisterDataForEpoch(fhps.args.PersisterFactory, filePath, epoch)
}

func (fhps *FullHistoryPruningStorer) acquireColdOpen(isUntrustedRead bool) (func(), error) {
	if !isUntrustedRead {
		return func() {}, nil
	}
	if !fhps.coldOpenLimiter.TryAcquire() {
		return nil, storage.ErrTooManyColdOpens
	}

	return fhps.coldOpenLimiter.Release, nil
}

func (fhps *FullHistoryPruningStorer) releaseFunc(entry *oldEpochPersister) func() {
	return func() {
		toClose := fhps.oldEpochs.release(entry)
		if toClose != nil {
			fhps.closeOldEpochPersisters([]*oldEpochPersister{toClose})
		}
	}
}

func (fhps *FullHistoryPruningStorer) closeOldEpochPersisters(entries []*oldEpochPersister) {
	for _, entry := range entries {
		fhps.closeOldEpochPersister(entry.pdata)
		fhps.oldEpochs.finishClosing(entry)
	}
}

// closeOldEpochPersister closes a private persister without locking. One shared with the pruning storer is closed
// under the read lock, unless the epoch change logic made it active again.
func (fhps *FullHistoryPruningStorer) closeOldEpochPersister(pdata *persisterData) {
	fhps.lock.RLock()
	isShared := fhps.persistersMapByEpoch[pdata.epoch] == pdata
	if !isShared {
		fhps.lock.RUnlock()
		fhps.closePersisterData(pdata)
		return
	}

	if !fhps.isEpochActiveUnprotected(pdata.epoch) {
		fhps.closePersisterData(pdata)
	}
	fhps.lock.RUnlock()
}

func (fhps *FullHistoryPruningStorer) closePersisterData(pdata *persisterData) {
	if pdata.getIsClosed() {
		return
	}

	err := pdata.Close()
	if err != nil {
		log.Warn("full history pruning storer - close old epoch persister", "id", fhps.identifier, "epoch", pdata.epoch, "error", err)
	}
}

// checkPersisterExistsForEpochUnprotected returns nil only if the node can hold data for the provided
// epoch: the epoch is not in the future and a database was already created for it on the persister's path.
// It must be called while holding fhps.lock (either for read or for write).
func (fhps *FullHistoryPruningStorer) checkPersisterExistsForEpochUnprotected(epoch uint32) error {
	if len(fhps.activePersisters) > 0 {
		newestEpoch := fhps.activePersisters[0].epoch
		// the persister of the next epoch is created in advance, so it is a valid target as well
		isFutureEpoch := epoch > newestEpoch && epoch-newestEpoch > 1
		if isFutureEpoch {
			return fmt.Errorf("%w: epoch %d is newer than the last known epoch %d, id %s",
				storage.ErrPersisterNotFoundForEpoch, epoch, newestEpoch, fhps.identifier)
		}
	}

	filePath := createPersisterPathForEpoch(fhps.args, epoch, fhps.shardId)
	exists, err := fhps.args.PersisterFactory.PersisterExists(filePath)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("%w: epoch %d, id %s", storage.ErrPersisterNotFoundForEpoch, epoch, fhps.identifier)
	}

	return nil
}

// Close will try to close all opened persisters, including the old epoch ones
func (fhps *FullHistoryPruningStorer) Close() error {
	for _, entry := range fhps.oldEpochs.close() {
		fhps.closeOldEpochPersister(entry.pdata)
	}

	return fhps.PruningStorer.Close()
}

// IsInterfaceNil returns true if there is no value under the interface
func (fhps *FullHistoryPruningStorer) IsInterfaceNil() bool {
	return fhps == nil
}
