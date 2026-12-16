package pruning

import (
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"sync"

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
	// read: old epoch opens and closes; write: epoch change, Close and DestroyUnit
	lifecycleLock sync.RWMutex
}

// persisterAccess is the use for which the persister of an epoch is requested
type persisterAccess int

const (
	untrustedReadAccess persisterAccess = iota
	writeAccess
	knownEpochWriteAccess
)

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
	if args.NumOfOldActivePersisters < 1 || args.NumOfOldActivePersisters > math.MaxInt32 {
		return nil, storage.ErrInvalidNumberOfOldPersisters
	}
	if check.IfNil(args.ColdOpenLimiter) {
		return nil, storage.ErrNilColdOpenLimiter
	}

	activePersisters, persistersMapByEpoch, err := initPersistersInEpoch(args.StorerArgs, shardId)
	if err != nil {
		return nil, err
	}

	ps, err := initPruningStorer(args.StorerArgs, shardId, activePersisters, persistersMapByEpoch)
	if err != nil {
		return nil, err
	}

	fhps := &FullHistoryPruningStorer{
		PruningStorer:   ps,
		args:            args.StorerArgs,
		shardId:         shardId,
		oldEpochs:       newOldEpochPersisters(int(args.NumOfOldActivePersisters)),
		coldOpenLimiter: args.ColdOpenLimiter,
	}
	fhps.registerHandler(args.Notifier, fhps.changeEpoch)

	return fhps, nil
}

// changeEpoch runs the epoch change logic exclusively with the old epoch opens and closes
func (fhps *FullHistoryPruningStorer) changeEpoch(header data.HeaderHandler) error {
	fhps.lifecycleLock.Lock()
	defer fhps.lifecycleLock.Unlock()

	return fhps.PruningStorer.changeEpoch(header)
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

// PutInEpochWithoutCache adds data to the persister of the given epoch, without adding it to the cache.
// The epoch must be known by the pruning storer.
func (fhps *FullHistoryPruningStorer) PutInEpochWithoutCache(key []byte, data []byte, epoch uint32) error {
	persister, release, err := fhps.getPersisterInKnownEpoch(epoch)
	if err != nil {
		return err
	}
	defer release()

	return persister.Put(key, data)
}

// PutForRecovery persists a repaired node in the given epoch, which must be known by the pruning storer
func (fhps *FullHistoryPruningStorer) PutForRecovery(key, value []byte, epoch uint32) error {
	if !fhps.pruningEnabled {
		return fhps.Put(key, value)
	}

	persister, release, err := fhps.getPersisterInKnownEpoch(epoch)
	if err != nil {
		return err
	}
	defer release()

	fhps.cacher.Put(key, value, len(value))

	return fhps.doPutInPersister(key, value, persister, epoch)
}

func newPersisterNotFoundInEpochError(epoch uint32) error {
	return fmt.Errorf("put in epoch: persister for epoch %d not found", epoch)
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
// It must only be called by PutInEpoch, where the epoch is decided by the node itself.
func (fhps *FullHistoryPruningStorer) getOrOpenPersister(epoch uint32) (storage.Persister, func(), error) {
	return fhps.getPersister(epoch, writeAccess)
}

// getPersisterInKnownEpoch returns the persister of an epoch known by the pruning storer, without creating any
func (fhps *FullHistoryPruningStorer) getPersisterInKnownEpoch(epoch uint32) (storage.Persister, func(), error) {
	return fhps.getPersister(epoch, knownEpochWriteAccess)
}

// getPersisterForRead opens existing databases only, within the cold open limits; reads must not create missing databases.
func (fhps *FullHistoryPruningStorer) getPersisterForRead(epoch uint32) (storage.Persister, func(), error) {
	persister, release, err := fhps.getPersister(epoch, untrustedReadAccess)
	if err != nil && !errors.Is(err, storage.ErrPersisterNotFoundForEpoch) && !errors.Is(err, storage.ErrTooManyColdOpens) {
		return nil, nil, fmt.Errorf("%w: epoch %d, id %s: %w", storage.ErrPersisterAccess, epoch, fhps.identifier, err)
	}

	return persister, release, err
}

// getPersister returns the persister of the epoch and the function to call once done with it
func (fhps *FullHistoryPruningStorer) getPersister(epoch uint32, access persisterAccess) (storage.Persister, func(), error) {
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
			return fhps.getLeasedPersister(entry, access)
		}
		if wait != nil {
			<-wait
			continue
		}

		return fhps.openOldEpochPersister(epoch, access)
	}
}

func (fhps *FullHistoryPruningStorer) getLeasedPersister(entry *oldEpochPersister, access persisterAccess) (storage.Persister, func(), error) {
	release := fhps.releaseFunc(entry)
	if access == knownEpochWriteAccess && !fhps.isKnownPersisterData(entry.pdata) {
		release()
		return nil, nil, newPersisterNotFoundInEpochError(entry.pdata.epoch)
	}

	return entry.pdata.getPersister(), release, nil
}

// getOpenPersisterOwnedByPruningStorer returns the persister of an active epoch, or one opened in advance by the pruning storer
func (fhps *FullHistoryPruningStorer) getOpenPersisterOwnedByPruningStorer(epoch uint32) (*persisterData, bool) {
	fhps.lock.RLock()
	defer fhps.lock.RUnlock()

	pdata, ok := fhps.persistersMapByEpoch[epoch]
	if !ok || pdata.getIsClosed() || !fhps.isEpochOwnedByPruningStorerUnprotected(epoch) {
		return nil, false
	}

	return pdata, true
}

// isEpochOwnedByPruningStorerUnprotected returns true for the active epochs and for the next one, opened in advance
func (fhps *FullHistoryPruningStorer) isEpochOwnedByPruningStorerUnprotected(epoch uint32) bool {
	isOpenedInAdvance := epoch == fhps.activePersisters[0].epoch+1
	return isOpenedInAdvance || fhps.isEpochActiveUnprotected(epoch)
}

// openOldEpochPersister opens the persister of the epoch, for which the caller became the opener in acquire
func (fhps *FullHistoryPruningStorer) openOldEpochPersister(epoch uint32, access persisterAccess) (storage.Persister, func(), error) {
	isOpeningFinished := false
	defer func() {
		if !isOpeningFinished {
			fhps.oldEpochs.finishOpening(epoch, nil)
		}
	}()

	pdata, isOwnedByPruningStorer, err := fhps.openPersisterData(epoch, access)
	if err != nil {
		return nil, nil, err
	}
	if isOwnedByPruningStorer {
		return pdata.getPersister(), func() {}, nil
	}

	isOpeningFinished = true
	entry, toClose := fhps.oldEpochs.finishOpening(epoch, pdata)
	fhps.closeOldEpochPersisters(toClose)
	if entry == nil {
		return nil, nil, storage.ErrDBIsClosed
	}
	log.Trace("full history pruning storer - opened old epoch persister", "id", fhps.identifier, "epoch", epoch)

	return entry.pdata.getPersister(), fhps.releaseFunc(entry), nil
}

// openPersisterData opens the database of an old epoch, unless the storer was closed. Persister data found open
// belongs to the pruning storer. The disk operations hold no lock that current epoch reads and writes wait on,
// except when an epoch is added to the pruning storer's map.
func (fhps *FullHistoryPruningStorer) openPersisterData(epoch uint32, access persisterAccess) (*persisterData, bool, error) {
	fhps.lifecycleLock.RLock()
	defer fhps.lifecycleLock.RUnlock()

	if fhps.oldEpochs.getIsClosed() {
		return nil, false, storage.ErrDBIsClosed
	}

	isUntrustedRead := access == untrustedReadAccess
	pdata, newestEpoch := fhps.getPersisterDataAndNewestEpoch(epoch)
	if pdata != nil {
		isOwnedByPruningStorer, err := fhps.openKnownPersisterData(pdata, isUntrustedRead)
		return pdata, isOwnedByPruningStorer, err
	}
	if access == knownEpochWriteAccess {
		return nil, false, newPersisterNotFoundInEpochError(epoch)
	}

	if isUntrustedRead {
		err := fhps.checkPersisterExistsForEpoch(epoch, newestEpoch)
		if err != nil {
			return nil, false, err
		}
	}

	// the epoch change logic only adds epochs above the newest one, so older ones can be held privately
	isPrivate := epoch < newestEpoch
	if !isPrivate {
		return fhps.createPersisterDataInMap(epoch, isUntrustedRead)
	}

	pdata, err := fhps.createPersisterData(epoch, isUntrustedRead)
	return pdata, false, err
}

func (fhps *FullHistoryPruningStorer) getPersisterDataAndNewestEpoch(epoch uint32) (*persisterData, uint32) {
	fhps.lock.RLock()
	defer fhps.lock.RUnlock()

	return fhps.persistersMapByEpoch[epoch], fhps.activePersisters[0].epoch
}

func (fhps *FullHistoryPruningStorer) createPersisterDataInMap(epoch uint32, isUntrustedRead bool) (*persisterData, bool, error) {
	fhps.lock.Lock()
	defer fhps.lock.Unlock()

	pdata, exists := fhps.persistersMapByEpoch[epoch]
	if exists {
		isOwnedByPruningStorer, err := fhps.openKnownPersisterData(pdata, isUntrustedRead)
		return pdata, isOwnedByPruningStorer, err
	}

	pdata, err := fhps.createPersisterData(epoch, isUntrustedRead)
	if err != nil {
		return nil, false, err
	}
	fhps.persistersMapByEpoch[epoch] = pdata

	return pdata, false, nil
}

// openKnownPersisterData reopens persister data from the pruning storer's map, if closed.
// It returns true if the persister data was open, so it is owned by the pruning storer.
// It must be called while holding lifecycleLock.
func (fhps *FullHistoryPruningStorer) openKnownPersisterData(pdata *persisterData, isUntrustedRead bool) (bool, error) {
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
	if len(entries) == 0 {
		return
	}
	defer fhps.oldEpochs.finishClosing(entries)

	fhps.lifecycleLock.RLock()
	defer fhps.lifecycleLock.RUnlock()

	for _, entry := range entries {
		fhps.closeIfNotOwnedByPruningStorer(entry.pdata)
	}
}

// closeIfNotOwnedByPruningStorer closes the persister data of an old epoch, unless the epoch change logic made it
// active again or it is the next epoch's. It must be called while holding lifecycleLock.
func (fhps *FullHistoryPruningStorer) closeIfNotOwnedByPruningStorer(pdata *persisterData) {
	if fhps.isOwnedByPruningStorer(pdata) {
		return
	}

	fhps.closePersisterData(pdata)
}

func (fhps *FullHistoryPruningStorer) isOwnedByPruningStorer(pdata *persisterData) bool {
	fhps.lock.RLock()
	defer fhps.lock.RUnlock()

	return fhps.persistersMapByEpoch[pdata.epoch] == pdata && fhps.isEpochOwnedByPruningStorerUnprotected(pdata.epoch)
}

func (fhps *FullHistoryPruningStorer) isKnownPersisterData(pdata *persisterData) bool {
	fhps.lock.RLock()
	defer fhps.lock.RUnlock()

	return fhps.persistersMapByEpoch[pdata.epoch] == pdata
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

// checkPersisterExistsForEpoch returns nil only if the node can hold data for the provided epoch: the epoch
// is not in the future and a database was already created for it on the persister's path.
func (fhps *FullHistoryPruningStorer) checkPersisterExistsForEpoch(epoch uint32, newestEpoch uint32) error {
	// the persister of the next epoch is created in advance, so it is a valid target as well
	isFutureEpoch := epoch > newestEpoch && epoch-newestEpoch > 1
	if isFutureEpoch {
		return fmt.Errorf("%w: epoch %d is newer than the last known epoch %d, id %s",
			storage.ErrPersisterNotFoundForEpoch, epoch, newestEpoch, fhps.identifier)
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
	fhps.lifecycleLock.Lock()
	defer fhps.lifecycleLock.Unlock()

	fhps.closeOldEpochsPool()

	return fhps.PruningStorer.Close()
}

// DestroyUnit closes the old epoch persisters, then destroys the persisters of the pruning storer
func (fhps *FullHistoryPruningStorer) DestroyUnit() error {
	fhps.lifecycleLock.Lock()
	defer fhps.lifecycleLock.Unlock()

	fhps.closeOldEpochsPool()

	return fhps.PruningStorer.DestroyUnit()
}

// closeOldEpochsPool stops leasing old epoch persisters and closes them. It must be called while holding lifecycleLock
// for write.
func (fhps *FullHistoryPruningStorer) closeOldEpochsPool() {
	for _, entry := range fhps.oldEpochs.close() {
		fhps.closeIfNotOwnedByPruningStorer(entry.pdata)
	}
}

// IsInterfaceNil returns true if there is no value under the interface
func (fhps *FullHistoryPruningStorer) IsInterfaceNil() bool {
	return fhps == nil
}
