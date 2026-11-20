package pruning

import (
	"sort"

	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-go/storage"
	"github.com/multiversx/mx-chain-go/storage/mock"
)

// GetIsClosed -
func (pd *persisterData) GetIsClosed() bool {
	return pd.getIsClosed()
}

// GetPath -
func (pd *persisterData) GetPath() string {
	return pd.path
}

// GetPersister -
func (pd *persisterData) GetPersister() storage.Persister {
	return pd.getPersister()
}

// AcquirePersisterInEpoch -
func (ps *PruningStorer) AcquirePersisterInEpoch(epoch uint32) (storage.Persister, func(), error) {
	return ps.acquirePersisterInEpoch(epoch)
}

// GetOnDemandState returns if the persister of the provided epoch is opened on demand and its number of users
func (ps *PruningStorer) GetOnDemandState(epoch uint32) (bool, int) {
	ps.lock.RLock()
	defer ps.lock.RUnlock()

	pd, ok := ps.persistersMapByEpoch[epoch]
	if !ok {
		return false, 0
	}

	return pd.isOpenedOnDemand, pd.numUsers
}

// NewEmptyPruningStorer -
func NewEmptyPruningStorer() *PruningStorer {
	return &PruningStorer{
		persistersMapByEpoch: make(map[uint32]*persisterData),
	}
}

// AddMockActivePersisters -
func (ps *PruningStorer) AddMockActivePersisters(epochs []uint32, ordered bool, withMap bool) {
	for _, e := range epochs {
		pd := &persisterData{
			epoch:     e,
			persister: &mock.PersisterStub{},
		}

		if ordered {
			ps.activePersisters = append([]*persisterData{pd}, ps.activePersisters...)
		} else {
			ps.activePersisters = append(ps.activePersisters, pd)
		}

		if withMap {
			ps.persistersMapByEpoch[e] = pd
		}
	}
}

// ClearPersisters -
func (ps *PruningStorer) ClearPersisters() {
	ps.activePersisters = make([]*persisterData, 0)
	ps.persistersMapByEpoch = make(map[uint32]*persisterData)
}

// PersistersMapByEpoch -
func (ps *PruningStorer) PersistersMapByEpoch() map[uint32]*persisterData {
	return ps.persistersMapByEpoch
}

// AddMockActivePersister -
func (ps *PruningStorer) AddMockActivePersister(epoch uint32, persister storage.Persister) {
	pd := &persisterData{
		epoch:     epoch,
		persister: persister,
	}

	ps.activePersisters = append([]*persisterData{pd}, ps.activePersisters...)
	ps.persistersMapByEpoch[epoch] = pd
}

// PersistersMapByEpochToSlice -
func (ps *PruningStorer) PersistersMapByEpochToSlice() []uint32 {
	slice := make([]uint32, 0)
	for epoch := range ps.persistersMapByEpoch {
		slice = append(slice, epoch)
	}

	sort.Slice(slice, func(i, j int) bool {
		return slice[i] < slice[j]
	})

	return slice
}

// ProcessPersistersToClose -
func (ps *PruningStorer) ProcessPersistersToClose(lastEpochNeeded uint32) []uint32 {
	persistersToClose := ps.processPersistersToClose(lastEpochNeeded)
	slice := make([]uint32, 0)
	for _, p := range persistersToClose {
		slice = append(slice, p.epoch)
	}

	return slice
}

func (ps *PruningStorer) SetNumActivePersistersParameter(num uint32) {
	ps.numOfActivePersisters = num
}

// ChangeEpoch -
func (ps *PruningStorer) ChangeEpoch(hdr data.HeaderHandler) error {
	return ps.changeEpoch(hdr)
}

// PrepareChangeEpoch -
func (ps *PruningStorer) PrepareChangeEpoch(metaBlock data.HeaderHandler) error {
	return ps.saveHeaderForEpochStartPrepare(metaBlock)
}

// ChangeEpochSimple -
func (ps *PruningStorer) ChangeEpochSimple(epochNum uint32) error {
	return ps.changeEpoch(&block.Header{Epoch: epochNum})
}

// CreateNextEpochPersisterIfNeeded -
func (ps *PruningStorer) CreateNextEpochPersisterIfNeeded(epoch uint32) {
	ps.createNextEpochPersisterIfNeeded(epoch)
}

// ChangeEpochWithExisting -
func (ps *PruningStorer) ChangeEpochWithExisting(epoch uint32) error {
	return ps.changeEpochWithExisting(epoch)
}

// GetActivePersistersEpochs -
func (ps *PruningStorer) GetActivePersistersEpochs() []uint32 {
	ps.lock.RLock()
	defer ps.lock.RUnlock()

	sliceToRet := make([]uint32, 0)
	for _, actP := range ps.activePersisters {
		sliceToRet = append(sliceToRet, actP.epoch)
	}

	return sliceToRet
}

// GetPersistersEpochs -
func (ps *PruningStorer) GetPersistersEpochs() []uint32 {
	ps.lock.RLock()
	defer ps.lock.RUnlock()

	persistersEpochs := make([]uint32, 0)
	for epoch := range ps.persistersMapByEpoch {
		persistersEpochs = append(persistersEpochs, epoch)
	}

	sort.Slice(persistersEpochs, func(i, j int) bool {
		return persistersEpochs[i] > persistersEpochs[j]
	})

	return persistersEpochs
}

// GetActivePersistersEpochs -
func (ps *PruningStorer) SetCacher(cacher storage.Cacher) {
	ps.lock.Lock()
	defer ps.lock.Unlock()

	ps.cacher = cacher
}

// GetNumActivePersisters -
func (ps *PruningStorer) GetNumActivePersisters() int {
	ps.lock.RLock()
	defer ps.lock.RUnlock()

	return len(ps.activePersisters)
}

// ClosePersisters -
func (ps *PruningStorer) ClosePersisters(epoch uint32) error {
	return ps.closeAndDestroyPersisters(epoch)
}

// GetOldEpochsActivePersisters -
func (fhps *FullHistoryPruningStorer) GetOldEpochsActivePersisters() storage.Cacher {
	return fhps.oldEpochsActivePersistersCache
}

// IsEpochActive -
func (fhps *FullHistoryPruningStorer) IsEpochActive(epoch uint32) bool {
	return fhps.isEpochActive(epoch)
}

// SetStorerWithEpochOperations -
func (fhtps *fullHistoryTriePruningStorer) SetStorerWithEpochOperations(storer storerWithEpochOperations) {
	fhtps.storerWithEpochOperations = storer
}
