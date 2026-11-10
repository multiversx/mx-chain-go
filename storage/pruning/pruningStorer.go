package pruning

import (
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"runtime/debug"
	"sync"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/common/statistics"
	"github.com/multiversx/mx-chain-go/epochStart/notifier"
	"github.com/multiversx/mx-chain-go/storage"
	"github.com/multiversx/mx-chain-go/storage/clean"
	"github.com/multiversx/mx-chain-go/storage/storageunit"
	logger "github.com/multiversx/mx-chain-logger-go"
)

var _ storage.Storer = (*PruningStorer)(nil)

var log = logger.GetOrCreate("storage/pruning")

// maxNumEpochsToKeepIfAShardIsStuck represents the maximum number of epochs to be kept active if a shard remains stuck
// and requires data from older epochs
const maxNumEpochsToKeepIfAShardIsStuck = 5

// epochForDefaultEpochPrepareHdr represents the default epoch number for the meta block which is saved on EpochPrepareAction
// it is useful for checking if any metablock of this kind is received
const epochForDefaultEpochPrepareHdr = math.MaxUint32 - 7

// maxNumReopenedPersisters represents the maximum number of closed persisters kept open after being reopened for reads,
// so that reading many keys from an old epoch (e.g. a historical trie walk) does not open and close the database per key
const maxNumReopenedPersisters = 2

// persisterData structure is used so the persister and its path can be kept in the same place
type persisterData struct {
	persister storage.Persister
	path      string
	epoch     uint32
	isClosed  bool
	sync.RWMutex

	numReaders      int
	closeWhenUnused bool
}

func (pd *persisterData) getIsClosed() bool {
	pd.RLock()
	defer pd.RUnlock()

	return pd.isClosed
}

func (pd *persisterData) setIsClosed(closed bool) {
	pd.Lock()
	pd.isClosed = closed
	pd.Unlock()
}

// Close closes the underlying persister
func (pd *persisterData) Close() error {
	pd.setIsClosed(true)
	err := pd.getPersister().Close()
	return err
}

func (pd *persisterData) getPersister() storage.Persister {
	pd.RLock()
	defer pd.RUnlock()

	return pd.persister
}

func (pd *persisterData) setPersisterAndIsClosed(persister storage.Persister, isClosed bool) {
	pd.Lock()
	pd.persister = persister
	pd.isClosed = isClosed
	pd.Unlock()
}

// PruningStorer represents a storer which creates a new persister for each epoch and removes older activePersisters
// TODO unexport PruningStorer
type PruningStorer struct {
	lastEpochNeededHandler func() uint32

	lock             sync.RWMutex
	shardCoordinator storage.ShardCoordinator
	activePersisters []*persisterData
	// it is mandatory to keep map of pointers for persistersMapByEpoch as a loaded pointer might get modified in inner functions
	persistersMapByEpoch   map[uint32]*persisterData
	cacher                 storage.Cacher
	pathManager            storage.PathManagerHandler
	dbPath                 string
	persisterFactory       DbFactoryHandler
	mutEpochPrepareHdr     sync.RWMutex
	epochPrepareHdr        data.HeaderHandler
	oldDataCleanerProvider clean.OldDataCleanerProvider
	customDatabaseRemover  storage.CustomDatabaseRemoverHandler
	identifier             string
	numOfEpochsToKeep      uint32
	numOfActivePersisters  uint32
	epochForPutOperation   uint32
	pruningEnabled         bool
	stateStatsHandler      common.StateStatisticsHandler
	// reopenedPersisters holds the closed persisters reopened for reads, most recently used first; guarded by lock
	reopenedPersisters []*persisterData
}

// NewPruningStorer will return a new instance of PruningStorer without sharded directories' naming scheme
func NewPruningStorer(args StorerArgs) (*PruningStorer, error) {
	err := checkArgs(args)
	if err != nil {
		return nil, err
	}

	activePersisters, persistersMapByEpoch, err := initPersistersInEpoch(args, "")
	if err != nil {
		return nil, err
	}

	ps, err := initPruningStorer(args, "", activePersisters, persistersMapByEpoch)
	if err != nil {
		return nil, err
	}

	ps.registerHandler(args.Notifier)

	return ps, nil
}

// initPruningStorer will create a PruningStorer with or without sharded directories' naming scheme
func initPruningStorer(
	args StorerArgs,
	shardIDStr string,
	activePersisters []*persisterData,
	persistersMapByEpoch map[uint32]*persisterData,
) (*PruningStorer, error) {
	pdb := &PruningStorer{}

	suCache, err := storageunit.NewCache(args.CacheConf)
	if err != nil {
		return nil, err
	}

	identifier := args.Identifier
	if len(shardIDStr) > 0 {
		identifier += shardIDStr
	}

	pdb.pruningEnabled = args.PruningEnabled
	pdb.identifier = identifier
	pdb.persisterFactory = args.PersisterFactory
	pdb.shardCoordinator = args.ShardCoordinator
	pdb.cacher = suCache
	pdb.epochPrepareHdr = &block.MetaBlock{Epoch: epochForDefaultEpochPrepareHdr}
	pdb.epochForPutOperation = args.EpochsData.StartingEpoch
	pdb.pathManager = args.PathManager
	pdb.dbPath = args.DbPath
	pdb.numOfEpochsToKeep = args.EpochsData.NumOfEpochsToKeep
	pdb.numOfActivePersisters = args.EpochsData.NumOfActivePersisters
	pdb.oldDataCleanerProvider = args.OldDataCleanerProvider
	pdb.customDatabaseRemover = args.CustomDatabaseRemover
	pdb.persistersMapByEpoch = persistersMapByEpoch
	pdb.activePersisters = activePersisters
	pdb.lastEpochNeededHandler = pdb.lastEpochNeeded
	pdb.stateStatsHandler = args.StateStatsHandler

	return pdb, nil
}

func checkArgs(args StorerArgs) error {
	if args.EpochsData.NumOfActivePersisters < 1 {
		return storage.ErrInvalidNumberOfPersisters
	}
	if check.IfNil(args.Notifier) {
		return storage.ErrNilEpochStartNotifier
	}
	if check.IfNil(args.PersisterFactory) {
		return storage.ErrNilPersisterFactory
	}
	if check.IfNil(args.ShardCoordinator) {
		return storage.ErrNilShardCoordinator
	}
	if check.IfNil(args.PathManager) {
		return storage.ErrNilPathManager
	}
	if check.IfNil(args.CustomDatabaseRemover) {
		return storage.ErrNilCustomDatabaseRemover
	}
	if check.IfNil(args.OldDataCleanerProvider) {
		return storage.ErrNilOldDataCleanerProvider
	}
	if args.MaxBatchSize > int(args.CacheConf.Capacity) {
		return storage.ErrCacheSizeIsLowerThanBatchSize
	}
	if args.EpochsData.NumOfEpochsToKeep < args.EpochsData.NumOfActivePersisters {
		return storage.ErrEpochKeepIsLowerThanNumActive
	}
	if check.IfNil(args.PersistersTracker) {
		return storage.ErrNilPersistersTracker
	}
	if check.IfNil(args.StateStatsHandler) {
		return statistics.ErrNilStateStatsHandler
	}

	return nil
}

func (ps *PruningStorer) lastEpochNeeded() uint32 {
	if len(ps.activePersisters) == 0 {
		return 0
	}

	return ps.activePersisters[0].epoch
}

func initPersistersInEpoch(
	args StorerArgs,
	shardIDStr string,
) ([]*persisterData, map[uint32]*persisterData, error) {
	if !args.PruningEnabled {
		return createPersisterIfPruningDisabled(args, shardIDStr)
	}

	if args.EpochsData.NumOfEpochsToKeep < args.EpochsData.NumOfActivePersisters {
		return nil, nil, fmt.Errorf("invalid epochs configuration")
	}

	var persisters []*persisterData
	persistersMapByEpoch := make(map[uint32]*persisterData)

	for epoch := int64(args.EpochsData.StartingEpoch); epoch >= 0; epoch-- {
		if args.PersistersTracker.HasInitializedEnoughPersisters(epoch) {
			break
		}

		log.Debug("initPersistersInEpoch(): createPersisterDataForEpoch", "identifier", args.Identifier, "epoch", epoch, "shardID", shardIDStr)
		filePath := createPersisterPathForEpoch(args, uint32(epoch), shardIDStr)
		p, err := createPersisterDataForEpoch(args.PersisterFactory, filePath, uint32(epoch))
		if err != nil {
			return nil, nil, err
		}

		persistersMapByEpoch[uint32(epoch)] = p

		ShouldClosePersister := args.PersistersTracker.ShouldClosePersister(epoch)
		args.PersistersTracker.CollectPersisterData(p.getPersister())

		if ShouldClosePersister {
			err = p.Close()
			if err != nil {
				log.Debug("persister.Close()", "identifier", args.Identifier, "error", err.Error())
			}
		} else {
			persisters = append(persisters, p)
			log.Debug("appended a pruning active persister", "epoch", epoch, "identifier", args.Identifier)
		}
	}

	initNextEpochPersisterIfNeeded(args, shardIDStr, persistersMapByEpoch)

	return persisters, persistersMapByEpoch, nil
}

func initNextEpochPersisterIfNeeded(
	args StorerArgs,
	shardIDStr string,
	persistersMapByEpoch map[uint32]*persisterData,
) {
	epoch := args.EpochsData.StartingEpoch
	epoch++

	// TODO: if booting from storage in an epoch > 0, shardId needs to be taken from somewhere else
	// e.g. determined from directories in persister path or taken from boot storer
	filePath := createPersisterPathForEpoch(args, epoch, shardIDStr)

	createPersisterForEpoch(epoch, filePath, persistersMapByEpoch, args.PersisterFactory)

}

func createPersisterForEpoch(
	epoch uint32,
	filePath string,
	persistersMapByEpoch map[uint32]*persisterData,
	persisterFactory DbFactoryHandler,
) {
	_, ok := persistersMapByEpoch[epoch]
	if ok {
		log.Debug("createPersisterForEpoch: persister already in map", "epoch", epoch)
		return
	}

	p, err := createPersisterDataForEpoch(persisterFactory, filePath, epoch)
	if err != nil {
		log.Warn("createPersisterForEpoch", "epoch", epoch, "error", err.Error())
		return
	}

	persistersMapByEpoch[epoch] = p
}

func createPersisterIfPruningDisabled(
	args StorerArgs,
	shardIDStr string,
) ([]*persisterData, map[uint32]*persisterData, error) {
	var persisters []*persisterData
	persistersMapByEpoch := make(map[uint32]*persisterData)

	epoch := uint32(0)
	filePath := createPersisterPathForEpoch(args, epoch, shardIDStr)
	p, err := createPersisterDataForEpoch(args.PersisterFactory, filePath, epoch)
	if err != nil {
		return nil, nil, err
	}
	persisters = append(persisters, p)
	persistersMapByEpoch[epoch] = p

	return persisters, persistersMapByEpoch, nil
}

func computeOldestEpochActiveAndToKeep(args EpochArgs) (int64, int64) {
	oldestEpochKeep := int64(args.StartingEpoch) - int64(args.NumOfEpochsToKeep) + 1
	if oldestEpochKeep < 0 {
		oldestEpochKeep = 0
	}
	oldestEpochActive := int64(args.StartingEpoch) - int64(args.NumOfActivePersisters) + 1
	if oldestEpochActive < 0 {
		oldestEpochActive = 0
	}

	log.Debug("initPersistersInEpoch",
		"StartingEpoch", args.StartingEpoch,
		"NumOfEpochsToKeep", args.NumOfEpochsToKeep,
		"oldestEpochKeep", oldestEpochKeep,
		"NumOfActivePersisters", args.NumOfActivePersisters,
		"oldestEpochActive", oldestEpochActive,
	)

	return oldestEpochActive, oldestEpochKeep
}

func (ps *PruningStorer) onEvicted(key interface{}, value interface{}) {
	pd, ok := value.(*persisterData)
	if ok {
		// since the put operation on oldEpochsActivePersistersCache is already done under the mutex we shall not lock
		// the same mutex again here. It is safe to proceed without lock.

		for _, active := range ps.activePersisters {
			if active.epoch == pd.epoch {
				return
			}
		}

		if pd.getIsClosed() {
			return
		}

		err := pd.Close()
		if err != nil {
			log.Warn("initFullHistoryPruningStorer - onEvicted", "key", key, "err", err.Error())
		}
	}
}

// Put adds data to both cache and persistence medium
func (ps *PruningStorer) Put(key, data []byte) error {
	ps.cacher.Put(key, data, len(data))

	persisterToUse := ps.getPersisterToUse()

	return ps.doPutInPersister(key, data, persisterToUse.getPersister(), persisterToUse.epoch)
}

func (ps *PruningStorer) getPersisterToUse() *persisterData {
	ps.lock.RLock()
	defer ps.lock.RUnlock()

	persisterToUse := ps.activePersisters[0]
	if !ps.pruningEnabled {
		return persisterToUse
	}

	persisterInSetEpoch, ok := ps.persistersMapByEpoch[ps.epochForPutOperation]
	if ok && !persisterInSetEpoch.getIsClosed() {
		persisterToUse = persisterInSetEpoch
	} else {
		returningPath := "<nil persisterToUse>"
		if persisterToUse != nil {
			returningPath = persisterToUse.path
			log.Debug("active persister not found",
				"epoch", ps.epochForPutOperation,
				"used", persisterToUse.epoch,
				"path", ps.dbPath,
				"returning persister", returningPath)
		} else {
			log.Debug("active persister not found",
				"epoch", ps.epochForPutOperation,
				"path", ps.dbPath,
				"returning persister", returningPath)
		}
	}

	return persisterToUse
}

func (ps *PruningStorer) doPutInPersister(key, data []byte, persister storage.Persister, epoch uint32) error {
	err := persister.Put(key, data)
	if err != nil {
		ps.cacher.Remove(key)
		return err
	}

	ps.stateStatsHandler.IncrWritePersister(epoch)

	return nil
}

// PutInEpoch adds data to specified epoch
func (ps *PruningStorer) PutInEpoch(key, data []byte, epoch uint32) error {
	if !ps.pruningEnabled {
		return ps.Put(key, data)
	}

	ps.cacher.Put(key, data, len(data))

	ps.lock.RLock()
	pd, exists := ps.persistersMapByEpoch[epoch]
	ps.lock.RUnlock()
	if !exists {
		return fmt.Errorf("put in epoch: persister for epoch %d not found", epoch)
	}

	persister, closePersister, err := ps.createAndInitPersisterIfClosedProtected(pd)
	if err != nil {
		return err
	}
	defer closePersister()

	return ps.doPutInPersister(key, data, persister, epoch)
}

func (ps *PruningStorer) createAndInitPersisterIfClosedProtected(pd *persisterData) (storage.Persister, func(), error) {
	ps.lock.Lock()
	defer ps.lock.Unlock()

	return ps.createAndInitPersisterIfClosedUnprotected(pd)
}

func (ps *PruningStorer) createAndInitPersisterIfClosedUnprotected(pd *persisterData) (storage.Persister, func(), error) {
	isOpen := !pd.getIsClosed()
	if isOpen {
		noopClose := func() {}
		return pd.getPersister(), noopClose, nil
	}

	return ps.createAndInitPersister(pd)
}

func (ps *PruningStorer) createAndInitPersister(pd *persisterData) (storage.Persister, func(), error) {
	isOpen := !pd.getIsClosed()
	if isOpen {
		noopClose := func() {}
		return pd.getPersister(), noopClose, nil
	}

	persister, err := ps.persisterFactory.Create(pd.path)
	if err != nil {
		log.Warn("createAndInitPersister()", "error", err.Error())
		return nil, nil, err
	}

	closeFunc := func() {
		err = pd.Close()
		if err != nil {
			log.Warn("createAndInitPersister(): persister.Close()", "error", err.Error())
		}
	}

	pd.setPersisterAndIsClosed(persister, false)

	return persister, closeFunc, nil
}

// getPersisterForRead returns the persister of the provided epoch data, reopening it if it is closed.
// A reopened persister is kept open (up to maxNumReopenedPersisters) so that consecutive reads from the
// same old epoch do not open and close the database for each key.
// The returned release function must be called once the read is done.
func (ps *PruningStorer) getPersisterForRead(pd *persisterData) (storage.Persister, func(), error) {
	ps.lock.Lock()
	defer ps.lock.Unlock()

	if !pd.getIsClosed() {
		if pd.closeWhenUnused {
			pd.closeWhenUnused = false
			ps.addReopenedPersisterUnprotected(pd)
		} else {
			ps.markReopenedPersisterAsUsedUnprotected(pd)
		}

		return pd.getPersister(), ps.acquireReaderUnprotected(pd), nil
	}

	persister, _, err := ps.createAndInitPersister(pd)
	if err != nil {
		return nil, nil, err
	}

	ps.addReopenedPersisterUnprotected(pd)

	return persister, ps.acquireReaderUnprotected(pd), nil
}

func (ps *PruningStorer) acquireReaderUnprotected(pd *persisterData) func() {
	pd.numReaders++

	var once sync.Once
	return func() {
		once.Do(func() {
			ps.lock.Lock()
			defer ps.lock.Unlock()

			pd.numReaders--
			if pd.numReaders > 0 || !pd.closeWhenUnused {
				return
			}

			pd.closeWhenUnused = false
			ps.closeReopenedPersister(pd)
		})
	}
}

func (ps *PruningStorer) markReopenedPersisterAsUsedUnprotected(pd *persisterData) {
	idx := ps.indexOfReopenedPersisterUnprotected(pd)
	if idx < 0 {
		return
	}

	ps.reopenedPersisters = append(ps.reopenedPersisters[:idx], ps.reopenedPersisters[idx+1:]...)
	ps.reopenedPersisters = append([]*persisterData{pd}, ps.reopenedPersisters...)
}

func (ps *PruningStorer) addReopenedPersisterUnprotected(pd *persisterData) {
	ps.reopenedPersisters = append([]*persisterData{pd}, ps.reopenedPersisters...)
	if len(ps.reopenedPersisters) <= maxNumReopenedPersisters {
		return
	}

	evicted := ps.reopenedPersisters[maxNumReopenedPersisters:]
	ps.reopenedPersisters = ps.reopenedPersisters[:maxNumReopenedPersisters]
	for _, evictedPd := range evicted {
		ps.closeReopenedPersisterWhenUnusedUnprotected(evictedPd)
	}
}

// releaseReopenedPersisterUnprotected stops tracking the provided persister as reopened, closing it if requested
func (ps *PruningStorer) releaseReopenedPersisterUnprotected(pd *persisterData, shouldClose bool) {
	if !shouldClose {
		pd.closeWhenUnused = false
	}

	idx := ps.indexOfReopenedPersisterUnprotected(pd)
	if idx < 0 {
		return
	}

	ps.reopenedPersisters = append(ps.reopenedPersisters[:idx], ps.reopenedPersisters[idx+1:]...)
	if shouldClose {
		ps.closeReopenedPersisterWhenUnusedUnprotected(pd)
	}
}

func (ps *PruningStorer) indexOfReopenedPersisterUnprotected(pd *persisterData) int {
	for idx, reopenedPd := range ps.reopenedPersisters {
		if reopenedPd == pd {
			return idx
		}
	}

	return -1
}

// closeReopenedPersisterWhenUnusedUnprotected closes the provided persister, or defers the close to its last reader
func (ps *PruningStorer) closeReopenedPersisterWhenUnusedUnprotected(pd *persisterData) {
	if pd.numReaders > 0 {
		pd.closeWhenUnused = true
		return
	}

	ps.closeReopenedPersister(pd)
}

func (ps *PruningStorer) closeReopenedPersister(pd *persisterData) {
	if pd.getIsClosed() {
		return
	}

	err := pd.Close()
	if err != nil {
		log.Warn("cannot close reopened persister", "id", ps.identifier, "epoch", pd.epoch, "error", err.Error())
	}
}

// Get searches the key in the cache. In case it is not found, the key may be in the db.
func (ps *PruningStorer) Get(key []byte) ([]byte, error) {
	v, ok := ps.cacher.Get(key)
	if ok {
		ps.stateStatsHandler.IncrCache()
		return v.([]byte), nil
	}

	// not found in cache
	// search it in active persisters
	ps.lock.RLock()
	defer ps.lock.RUnlock()

	numClosedDbs := 0
	for idx := 0; idx < len(ps.activePersisters); idx++ {
		ps.stateStatsHandler.IncrPersister(ps.activePersisters[idx].epoch)

		val, err := ps.activePersisters[idx].getPersister().Get(key)
		if err != nil {
			if errors.Is(err, storage.ErrDBIsClosed) {
				numClosedDbs++
			}

			continue
		}

		// if found in persistence unit, add it to cache and return
		_ = ps.cacher.Put(key, val, len(val))

		return val, nil
	}

	if numClosedDbs == len(ps.activePersisters) && len(ps.activePersisters) > 0 {
		return nil, storage.ErrDBIsClosed
	}

	return nil, fmt.Errorf("key %s not found in %s", hex.EncodeToString(key), ps.identifier)
}

// Close will close PruningStorer
func (ps *PruningStorer) Close() error {
	closedSuccessfully := true

	ps.lock.RLock()
	for _, pd := range ps.activePersisters {
		err := pd.Close()

		if err != nil {
			log.Warn("cannot close pd", "error", err)
			closedSuccessfully = false
		}
	}

	// close also any remaining persisters by map
	// this includes the persister created in advance
	for _, pd := range ps.persistersMapByEpoch {
		if pd.getIsClosed() {
			continue
		}

		err := pd.Close()
		if err != nil {
			log.Warn("cannot close pd", "error", err)
			closedSuccessfully = false
		}
	}
	ps.lock.RUnlock()

	ps.cacher.Clear()

	if closedSuccessfully {
		log.Debug("successfully closed pruningStorer", "identifier", ps.identifier)
		return nil
	}

	return storage.ErrClosingPersisters
}

// GetFromEpoch will search a key only in the persister for the given epoch
func (ps *PruningStorer) GetFromEpoch(key []byte, epoch uint32) ([]byte, error) {
	// TODO: this will be used when requesting from resolvers
	v, ok := ps.cacher.Get(key)
	if ok {
		ps.stateStatsHandler.IncrCache()
		return v.([]byte), nil
	}

	ps.lock.RLock()
	pd, exists := ps.persistersMapByEpoch[epoch]
	ps.lock.RUnlock()
	if !exists {
		return nil, fmt.Errorf("key %s not found in %s",
			hex.EncodeToString(key), ps.identifier)
	}

	persister, release, err := ps.getPersisterForRead(pd)
	if err != nil {
		return nil, err
	}
	defer release()

	ps.stateStatsHandler.IncrPersister(pd.epoch)

	res, err := persister.Get(key)
	if err == nil {
		return res, nil
	}

	log.Debug("get from closed persister",
		"id", ps.identifier,
		"epoch", epoch,
		"key", key,
		"error", err.Error())

	return nil, fmt.Errorf("key %s not found in %s",
		hex.EncodeToString(key), ps.identifier)
}

// GetBulkFromEpoch will return a slice of keys only in the persister for the given epoch
func (ps *PruningStorer) GetBulkFromEpoch(keys [][]byte, epoch uint32) ([]data.KeyValuePair, error) {
	ps.lock.RLock()
	pd, exists := ps.persistersMapByEpoch[epoch]
	ps.lock.RUnlock()
	if !exists {
		log.Warn("get from removed persister",
			"id", ps.identifier,
			"epoch", epoch)
		return nil, errors.New("persister does not exist")
	}

	persisterToRead, release, err := ps.getPersisterForRead(pd)
	if err != nil {
		return nil, err
	}
	defer release()

	results := make([]data.KeyValuePair, 0, len(keys))
	for _, key := range keys {
		v, ok := ps.cacher.Get(key)
		if ok {
			keyValue := data.KeyValuePair{Key: key, Value: v.([]byte)}
			results = append(results, keyValue)
			ps.stateStatsHandler.IncrCache()
			continue
		}

		ps.stateStatsHandler.IncrPersister(pd.epoch)
		res, errGet := persisterToRead.Get(key)
		if errGet != nil {
			log.Warn("cannot get from persister",
				"hash", hex.EncodeToString(key),
				"error", errGet.Error(),
			)
			continue
		}

		keyValue := data.KeyValuePair{Key: key, Value: res}
		results = append(results, keyValue)
	}

	return results, nil
}

// SearchFirst will search a given key in all the active persisters, from the newest to the oldest
func (ps *PruningStorer) SearchFirst(key []byte) ([]byte, error) {
	v, ok := ps.cacher.Get(key)
	if ok {
		ps.stateStatsHandler.IncrCache()
		return v.([]byte), nil
	}

	var res []byte
	var err error

	ps.lock.RLock()
	defer ps.lock.RUnlock()
	for _, pd := range ps.activePersisters {
		ps.stateStatsHandler.IncrPersister(pd.epoch)

		res, err = pd.getPersister().Get(key)
		if err == nil {
			return res, nil
		}
	}

	return nil, fmt.Errorf("%w - SearchFirst, unit = %s, key = %s, num active persisters = %d",
		storage.ErrKeyNotFound,
		ps.identifier,
		hex.EncodeToString(key),
		len(ps.activePersisters),
	)
}

// Has checks if the key is in the Unit.
// It first checks the cache. If it is not found, it checks the db
func (ps *PruningStorer) Has(key []byte) error {
	has := ps.cacher.Has(key)
	if has {
		ps.stateStatsHandler.IncrCache()
		return nil
	}

	ps.lock.RLock()
	defer ps.lock.RUnlock()

	for _, persister := range ps.activePersisters {
		ps.stateStatsHandler.IncrPersister(persister.epoch)
		if persister.getPersister().Has(key) != nil {
			continue
		}

		return nil
	}

	return storage.ErrKeyNotFound
}

// SetEpochForPutOperation will set the epoch to be used when using the put operation
func (ps *PruningStorer) SetEpochForPutOperation(epoch uint32) {
	ps.lock.RLock()
	epochForPutOperation := ps.epochForPutOperation
	ps.lock.RUnlock()

	// do not try to aquire full lock if epoch already set
	if epoch == epochForPutOperation {
		return
	}

	ps.lock.Lock()
	ps.epochForPutOperation = epoch
	ps.lock.Unlock()
}

// RemoveFromCurrentEpoch removes the data associated to the given key from both cache and the current epoch persistence medium
func (ps *PruningStorer) RemoveFromCurrentEpoch(key []byte) error {
	ps.cacher.Remove(key)

	ps.lock.RLock()
	defer ps.lock.RUnlock()
	if len(ps.activePersisters) == 0 {
		return nil
	}

	persisterToUse := ps.activePersisters[0]

	ps.stateStatsHandler.IncrWritePersister(persisterToUse.epoch)
	return persisterToUse.getPersister().Remove(key)
}

// Remove removes the data associated to the given key from both cache and persistence medium
func (ps *PruningStorer) Remove(key []byte) error {
	var err error
	ps.cacher.Remove(key)

	ps.lock.RLock()
	defer ps.lock.RUnlock()
	for _, pd := range ps.activePersisters {
		ps.stateStatsHandler.IncrWritePersister(pd.epoch)
		err = pd.getPersister().Remove(key)
		if err == nil {
			return nil
		}
	}

	return err
}

// RemoveFromAllActiveEpochs removes a key from every active persister.
func (ps *PruningStorer) RemoveFromAllActiveEpochs(key []byte) error {
	ps.cacher.Remove(key)

	ps.lock.RLock()
	defer ps.lock.RUnlock()
	for _, pd := range ps.activePersisters {
		ps.stateStatsHandler.IncrWritePersister(pd.epoch)
		if err := pd.getPersister().Remove(key); err != nil {
			return err
		}
	}

	return nil
}

// ClearCache cleans up the entire cache
func (ps *PruningStorer) ClearCache() {
	ps.cacher.Clear()
}

// GetOldestEpoch returns the oldest epoch from current configuration
func (ps *PruningStorer) GetOldestEpoch() (uint32, error) {
	ps.lock.RLock()
	defer ps.lock.RUnlock()

	if len(ps.persistersMapByEpoch) == 0 {
		return 0, fmt.Errorf("no epoch configuration in pruning storer with identifer %s", ps.identifier)
	}

	oldestEpoch := uint32(math.MaxUint32)
	for epoch := range ps.persistersMapByEpoch {
		if epoch < oldestEpoch {
			oldestEpoch = epoch
		}
	}

	log.Debug("pruningStorer.GetOldestEpoch", "identifier", ps.identifier, "epoch", oldestEpoch)

	return oldestEpoch, nil
}

// DestroyUnit cleans up the cache and the dbs
func (ps *PruningStorer) DestroyUnit() error {
	ps.lock.Lock()
	defer ps.lock.Unlock()

	ps.cacher.Clear()

	var err error
	numOfPersistersRemoved := 0
	totalNumOfPersisters := len(ps.persistersMapByEpoch)
	for _, pd := range ps.persistersMapByEpoch {
		if pd.getIsClosed() {
			err = pd.getPersister().DestroyClosed()
		} else {
			err = pd.getPersister().Destroy()
		}

		if err != nil {
			log.Debug("pruning db: destroy",
				"error", err.Error())
			continue
		}
		numOfPersistersRemoved++
	}

	if numOfPersistersRemoved != totalNumOfPersisters {
		log.Debug("error destroying pruning db",
			"identifier", ps.identifier,
			"destroyed", numOfPersistersRemoved,
			"total", totalNumOfPersisters)
		return storage.ErrDestroyingUnit
	}

	return nil
}

// registerHandler will register a new function to the epoch start notifier
func (ps *PruningStorer) registerHandler(handler EpochStartNotifier) {
	subscribeHandler := notifier.NewHandlerForEpochStart(
		func(hdr data.HeaderHandler) {
			err := ps.changeEpoch(hdr)
			if err != nil {
				log.Warn("change epoch in storer", "error", err.Error())
			}

			go ps.createNextEpochPersisterIfNeeded(hdr.GetEpoch())
		},
		func(metaHdr data.HeaderHandler) {
			err := ps.saveHeaderForEpochStartPrepare(metaHdr)
			if err != nil {
				log.Warn("prepare epoch change in storer", "error", err.Error())
			}
		},
		common.StorerOrder)

	handler.RegisterHandler(subscribeHandler)
}

func (ps *PruningStorer) saveHeaderForEpochStartPrepare(header data.HeaderHandler) error {
	ps.mutEpochPrepareHdr.Lock()
	defer ps.mutEpochPrepareHdr.Unlock()

	var ok bool
	ps.epochPrepareHdr, ok = header.(data.MetaHeaderHandler)
	if !ok {
		return storage.ErrWrongTypeAssertion
	}

	return nil
}

// changeEpoch will handle creating a new persister and removing of the older ones
func (ps *PruningStorer) changeEpoch(header data.HeaderHandler) error {
	ps.lock.Lock()
	defer ps.lock.Unlock()

	epoch := header.GetEpoch()
	log.Debug("PruningStorer - change epoch", "unit", ps.identifier, "epoch", epoch, "bytes in cache", ps.cacher.SizeInBytesContained())
	// if pruning is not enabled, don't create new persisters, but use the same one instead
	if !ps.pruningEnabled {
		log.Debug("PruningStorer - change epoch - pruning is disabled")
		return nil
	}

	shardID := core.GetShardIDString(ps.shardCoordinator.SelfId())

	_, ok := ps.persistersMapByEpoch[epoch]
	if ok {
		err := ps.changeEpochWithExisting(epoch)
		if err != nil {
			log.Warn("change epoch", "epoch", epoch, "error", err)
			return err
		}
		log.Debug("change epoch pruning storer success", "persister", ps.identifier, "epoch", epoch)

		return ps.removeOldPersistersIfNeeded(header)
	}

	filePath := ps.pathManager.PathForEpoch(shardID, epoch, ps.identifier)
	db, err := ps.persisterFactory.Create(filePath)
	if err != nil {
		log.Warn("change epoch", "persister", ps.identifier, "error", err.Error())
		return err
	}

	newPersister := &persisterData{
		persister: db,
		epoch:     epoch,
		path:      filePath,
		isClosed:  false,
	}

	singleItemPersisters := []*persisterData{newPersister}

	ps.activePersisters = append(singleItemPersisters, ps.activePersisters...)
	ps.persistersMapByEpoch[epoch] = newPersister

	return ps.removeOldPersistersIfNeeded(header)
}

func (ps *PruningStorer) createNextEpochPersisterIfNeeded(epoch uint32) {
	epoch++

	shardID := core.GetShardIDString(ps.shardCoordinator.SelfId())
	filePath := ps.pathManager.PathForEpoch(shardID, epoch, ps.identifier)

	ps.lock.Lock()
	defer ps.lock.Unlock()

	createPersisterForEpoch(epoch, filePath, ps.persistersMapByEpoch, ps.persisterFactory)
}

func (ps *PruningStorer) removeOldPersistersIfNeeded(header data.HeaderHandler) error {
	epoch := header.GetEpoch()
	wasExtended := ps.extendSavedEpochsIfNeeded(header)
	if wasExtended {
		if len(ps.activePersisters) > int(ps.numOfActivePersisters) {
			log.Debug("PruningStorer - skip closing and destroying persisters due to a stuck shard -",
				"current epoch", epoch,
				"num active persisters", len(ps.activePersisters),
				"default maximum num active persisters", ps.numOfActivePersisters,
				"oldest epoch in storage", ps.activePersisters[len(ps.activePersisters)-1].epoch)
		}
		return nil
	}

	err := ps.closeAndDestroyPersisters(epoch)
	if err != nil {
		log.Warn("closing persisters", "error", err.Error())
		return err
	}

	return nil
}

// should be called under mutex protection
func (ps *PruningStorer) extendSavedEpochsIfNeeded(header data.HeaderHandler) bool {
	epoch := header.GetEpoch()
	metaBlock, mbOk := header.(data.MetaHeaderHandler)
	if !mbOk {
		ps.mutEpochPrepareHdr.RLock()
		epochPrepareHdr := ps.epochPrepareHdr
		ps.mutEpochPrepareHdr.RUnlock()
		if epochPrepareHdr != nil {
			var ok bool
			metaBlock, ok = epochPrepareHdr.(data.MetaHeaderHandler)
			if !ok {
				log.Warn("PruningStorer.extendSavedEpochsIfNeeded", "error", "invalid type assertion")
				return false
			}
		} else {
			return false
		}
	}
	shouldExtend := metaBlock.GetEpoch() != epochForDefaultEpochPrepareHdr
	if !shouldExtend {
		return false
	}

	oldestEpochInCurrentSetting := ps.activePersisters[len(ps.activePersisters)-1].epoch

	oldestEpochToKeep := computeOldestEpoch(metaBlock)
	shouldKeepOlderEpochsIfShardIsStuck := epoch-oldestEpochToKeep < maxNumEpochsToKeepIfAShardIsStuck
	if oldestEpochToKeep <= oldestEpochInCurrentSetting && shouldKeepOlderEpochsIfShardIsStuck {
		err := ps.extendActivePersisters(oldestEpochToKeep, oldestEpochInCurrentSetting)
		if err != nil {
			log.Warn("PruningStorer - extend epochs", "error", err)
			return false
		}

		return true
	}

	return false
}

// should be called under mutex protection
func (ps *PruningStorer) changeEpochWithExisting(epoch uint32) error {
	numActivePersisters := ps.numOfActivePersisters

	activePersisters := make([]*persisterData, 0, numActivePersisters)

	oldestEpochActive := int64(epoch) - int64(numActivePersisters) + 1
	if oldestEpochActive < 0 {
		oldestEpochActive = 0
	}
	log.Trace("PruningStorer.changeEpochWithExisting",
		"oldestEpochActive", oldestEpochActive, "epoch", epoch, "numActivePersisters", numActivePersisters)

	if len(ps.activePersisters) > 0 {
		// this should solve the case when extended persisters are present
		lastActivePersister := ps.activePersisters[len(ps.activePersisters)-1]
		if oldestEpochActive > int64(lastActivePersister.epoch) {
			oldestEpochActive = int64(lastActivePersister.epoch)
		}
	}

	persisters := make([]*persisterData, 0)
	for e := int64(epoch); e >= oldestEpochActive; e-- {
		p, ok := ps.persistersMapByEpoch[uint32(e)]
		if !ok {
			continue
		}
		persisters = append(persisters, p)
	}

	for _, p := range persisters {
		if p.getIsClosed() {
			db, errCreate := ps.persisterFactory.Create(p.path)
			if errCreate != nil {
				return errCreate
			}

			p.setPersisterAndIsClosed(db, false)
		}

		activePersisters = append(activePersisters, p)
	}

	for _, p := range activePersisters {
		ps.releaseReopenedPersisterUnprotected(p, false)
	}
	ps.activePersisters = activePersisters

	return nil
}

// should be called under mutex protection
func (ps *PruningStorer) extendActivePersisters(from uint32, to uint32) error {
	persisters := make([]*persisterData, 0)
	for e := int(to); e >= int(from); e-- {
		p, ok := ps.persistersMapByEpoch[uint32(e)]
		if !ok {
			continue
		}
		persisters = append(persisters, p)
	}

	reOpenedPersisters := make([]*persisterData, 0)
	for _, p := range persisters {
		if p.getIsClosed() {
			persister, err := ps.persisterFactory.Create(p.path)
			if err != nil {
				return err
			}
			reOpenedPersisters = append(reOpenedPersisters, p)
			p.setPersisterAndIsClosed(persister, false)
		}
	}

	ps.activePersisters = append(ps.activePersisters, reOpenedPersisters...)

	return nil
}

// should be called under mutex protection
func (ps *PruningStorer) closeAndDestroyPersisters(epoch uint32) error {
	lastEpochNeeded := ps.lastEpochNeededHandler()

	// activePersisters outside the numOfActivePersisters border have to he closed for both scenarios: full archive or not
	persistersToClose := ps.processPersistersToClose(lastEpochNeeded)

	epochsToRemove := make([]uint32, 0)
	idxToRemove := epoch - ps.numOfEpochsToKeep
	if idxToRemove >= lastEpochNeeded {
		idxToRemove = lastEpochNeeded - 1
	}
	if uint32(len(ps.persistersMapByEpoch)) > ps.numOfEpochsToKeep {
		for {
			_, exists := ps.persistersMapByEpoch[idxToRemove]
			if !exists {
				break
			}
			epochsToRemove = append(epochsToRemove, idxToRemove)
			idxToRemove--
		}
	}

	for _, pd := range persistersToClose {
		err := pd.Close()
		if err != nil {
			log.Warn("error closing persister", "error", err.Error(), "id", ps.identifier)
		}
	}

	shouldRemoveFromMapDueToOldData := ps.oldDataCleanerProvider.ShouldClean()

	for _, epochToRemove := range epochsToRemove {
		persisterToRemove := ps.persistersMapByEpoch[epochToRemove]
		// a persister reopened for reads must be closed before it is destroyed or dropped from the map
		ps.releaseReopenedPersisterUnprotected(persisterToRemove, true)
		if persisterToRemove.numReaders > 0 {
			log.Debug("persister still in use, postponing its removal", "id", ps.identifier, "epoch", epochToRemove)
			continue
		}
		if ps.customDatabaseRemover.ShouldRemove(persisterToRemove.path, epochToRemove) {
			log.Debug("destroying persister", "path", persisterToRemove.path)
			err := persisterToRemove.getPersister().DestroyClosed()
			if err != nil {
				return err
			}

			// destroyed persisters have to be removed from the map, regardless on the shouldRemoveFromMapDueToOldData value
			delete(ps.persistersMapByEpoch, epochToRemove)
		}

		if shouldRemoveFromMapDueToOldData {
			delete(ps.persistersMapByEpoch, epochToRemove)
		}
	}

	return nil
}

func (ps *PruningStorer) getNumPersistersToKeep(lastEpochNeeded uint32) uint32 {
	numPersistersToKeep := uint32(0)
	for _, activePersister := range ps.activePersisters {
		if activePersister.epoch >= lastEpochNeeded {
			numPersistersToKeep++
		}
	}

	return numPersistersToKeep
}

func (ps *PruningStorer) processPersistersToClose(lastEpochNeeded uint32) []*persisterData {
	persistersToClose := make([]*persisterData, 0)

	epochsToClose := make([]uint32, 0)
	allEpochsBeforeProcess := make([]uint32, 0)
	for _, p := range ps.activePersisters {
		allEpochsBeforeProcess = append(allEpochsBeforeProcess, p.epoch)
	}

	if ps.numOfActivePersisters < uint32(len(ps.activePersisters)) {
		numPersistersToKeep := ps.getNumPersistersToKeep(lastEpochNeeded)
		allowedNumPersistersToKeep := core.MaxUint32(numPersistersToKeep, ps.numOfActivePersisters)
		persistersToClose = ps.activePersisters[allowedNumPersistersToKeep:]
		ps.activePersisters = ps.activePersisters[:allowedNumPersistersToKeep]

		for _, p := range persistersToClose {
			ps.persistersMapByEpoch[p.epoch] = p
			epochsToClose = append(epochsToClose, p.epoch)
		}
	}

	allEpochsAfterProcess := make([]uint32, 0)
	for _, p := range ps.activePersisters {
		allEpochsAfterProcess = append(allEpochsAfterProcess, p.epoch)
	}

	log.Debug("PruningStorer.processPersistersToClose",
		"epochs to close", epochsToClose,
		"before process", allEpochsBeforeProcess,
		"after process", allEpochsAfterProcess)

	return persistersToClose
}

// RangeKeys does nothing as it is unable to iterate over multiple persisters
// RangeKeys -
func (ps *PruningStorer) RangeKeys(_ func(key []byte, val []byte) bool) {
	log.Error("improper use of PruningStorer.RangeKeys()")
	debug.PrintStack()
}

// IsInterfaceNil returns true if there is no value under the interface
func (ps *PruningStorer) IsInterfaceNil() bool {
	return ps == nil
}

func createPersisterPathForEpoch(args StorerArgs, epoch uint32, shard string) string {
	filePath := args.PathManager.PathForEpoch(core.GetShardIDString(args.ShardCoordinator.SelfId()), epoch, args.Identifier)
	if len(shard) > 0 {
		filePath += shard
	}

	return filePath
}

func createPersisterDataForEpoch(
	persisterFactory DbFactoryHandler,
	filePath string,
	epoch uint32,
) (*persisterData, error) {
	db, err := persisterFactory.Create(filePath)
	if err != nil {
		log.Warn("persister create error", "error", err.Error())
		return nil, err
	}

	p := &persisterData{
		persister: db,
		epoch:     epoch,
		path:      filePath,
		isClosed:  false,
	}

	return p, nil
}

func computeOldestEpoch(metaBlock data.MetaHeaderHandler) uint32 {
	oldestEpoch := metaBlock.GetEpoch()
	for _, lastHdr := range metaBlock.GetEpochStartHandler().GetLastFinalizedHeaderHandlers() {
		if lastHdr.GetEpoch() < oldestEpoch {
			oldestEpoch = lastHdr.GetEpoch()
		}
	}

	return oldestEpoch
}
