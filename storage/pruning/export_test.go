package pruning

import (
	"sort"
	"strconv"

	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-go/storage"
	"github.com/multiversx/mx-chain-go/storage/mock"
)

// GetIsClosed -
func (pd *persisterData) GetIsClosed() bool {
	return pd.getIsClosed()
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

// OldEpochsView -
type OldEpochsView struct {
	pool *oldEpochPersisters
}

// Has returns whether the persister of the epoch is held and not evicted
func (v OldEpochsView) Has(epoch []byte) bool {
	e, _ := strconv.ParseUint(string(epoch), 10, 32)
	v.pool.mut.Lock()
	defer v.pool.mut.Unlock()

	entry, ok := v.pool.byEpoch[uint32(e)]
	return ok && !entry.evicted
}

// Len returns the number of held, not evicted, persisters
func (v OldEpochsView) Len() int {
	v.pool.mut.Lock()
	defer v.pool.mut.Unlock()

	return len(v.pool.recency)
}

// IsOpening returns whether an open of the epoch is in progress
func (v OldEpochsView) IsOpening(epoch uint32) bool {
	v.pool.mut.Lock()
	defer v.pool.mut.Unlock()

	_, ok := v.pool.opening[epoch]
	return ok
}

// GetOldEpochsActivePersisters -
func (fhps *FullHistoryPruningStorer) GetOldEpochsActivePersisters() OldEpochsView {
	return OldEpochsView{pool: fhps.oldEpochs}
}

// GetPersisterForRead -
func (fhps *FullHistoryPruningStorer) GetPersisterForRead(epoch uint32) (storage.Persister, func(), error) {
	return fhps.getPersisterForRead(epoch)
}

// OpenOldEpochPersisterAsOpener takes the opener role for the epoch, then opens it like a read does
func (fhps *FullHistoryPruningStorer) OpenOldEpochPersisterAsOpener(epoch uint32) (storage.Persister, func(), error) {
	_, _, _, err := fhps.oldEpochs.acquire(epoch)
	if err != nil {
		return nil, nil, err
	}

	return fhps.openOldEpochPersister(epoch, true)
}

// IsEpochActive -
func (fhps *FullHistoryPruningStorer) IsEpochActive(epoch uint32) bool {
	return fhps.isEpochActive(epoch)
}

// SetStorerWithEpochOperations -
func (fhtps *fullHistoryTriePruningStorer) SetStorerWithEpochOperations(storer storerWithEpochOperations) {
	fhtps.storerWithEpochOperations = storer
}
