package pruning_test

import (
	"errors"
	"fmt"
	"math/rand"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/storage"
	"github.com/multiversx/mx-chain-go/storage/database"
	"github.com/multiversx/mx-chain-go/storage/mock"
	"github.com/multiversx/mx-chain-go/storage/pruning"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// trackingPersister keeps the data of a path across reopenings and refuses to work while closed
type trackingPersister struct {
	storage.Persister
	factory  *trackingPersisterFactory
	mut      sync.Mutex
	isClosed bool
}

func (tp *trackingPersister) Get(key []byte) ([]byte, error) {
	tp.factory.waitIfReadIsBlocked(key)

	tp.mut.Lock()
	defer tp.mut.Unlock()
	if tp.isClosed {
		return nil, storage.ErrDBIsClosed
	}

	return tp.Persister.Get(key)
}

func (tp *trackingPersister) Put(key, val []byte) error {
	tp.mut.Lock()
	defer tp.mut.Unlock()
	if tp.isClosed {
		return storage.ErrDBIsClosed
	}

	return tp.Persister.Put(key, val)
}

func (tp *trackingPersister) Close() error {
	tp.mut.Lock()
	tp.isClosed = true
	tp.mut.Unlock()

	return nil
}

func (tp *trackingPersister) DestroyClosed() error {
	tp.mut.Lock()
	defer tp.mut.Unlock()
	if !tp.isClosed {
		return errors.New("destroying an open persister")
	}
	tp.factory.markDestroyed(tp)

	return nil
}

func (tp *trackingPersister) getIsClosed() bool {
	tp.mut.Lock()
	defer tp.mut.Unlock()

	return tp.isClosed
}

// readBlocker blocks the first read of a key until unblocked
type readBlocker struct {
	started   chan struct{}
	unblock   chan struct{}
	triggered bool
}

type trackingPersisterFactory struct {
	mut         sync.Mutex
	dataByPath  map[string]storage.Persister
	numCreates  map[string]int
	lastCreated map[string]*trackingPersister
	allCreated  []*trackingPersister
	blockers    map[string]*readBlocker
	createErr   error
	// createErrByPath fails only the creation of the persisters with the given path
	createErrByPath map[string]error
	// numCreatesAfterDestroy counts, for each destroyed path, the persisters created after its destroy
	numCreatesAfterDestroy map[string]int
	pathByPersister        map[*trackingPersister]string
}

func newTrackingPersisterFactory() *trackingPersisterFactory {
	return &trackingPersisterFactory{
		dataByPath:  make(map[string]storage.Persister),
		numCreates:  make(map[string]int),
		lastCreated: make(map[string]*trackingPersister),
		blockers:    make(map[string]*readBlocker),

		createErrByPath: make(map[string]error),

		numCreatesAfterDestroy: make(map[string]int),
		pathByPersister:        make(map[*trackingPersister]string),
	}
}

func (tpf *trackingPersisterFactory) markDestroyed(tp *trackingPersister) {
	tpf.mut.Lock()
	defer tpf.mut.Unlock()

	path := tpf.pathByPersister[tp]
	if _, ok := tpf.numCreatesAfterDestroy[path]; !ok {
		tpf.numCreatesAfterDestroy[path] = 0
	}
}

func (tpf *trackingPersisterFactory) getNumCreatesAfterDestroy() int {
	tpf.mut.Lock()
	defer tpf.mut.Unlock()

	total := 0
	for _, num := range tpf.numCreatesAfterDestroy {
		total += num
	}

	return total
}

func (tpf *trackingPersisterFactory) create(path string) (storage.Persister, error) {
	tpf.mut.Lock()
	defer tpf.mut.Unlock()

	if tpf.createErr != nil {
		return nil, tpf.createErr
	}
	if err := tpf.createErrByPath[path]; err != nil {
		return nil, err
	}

	data, ok := tpf.dataByPath[path]
	if !ok {
		data = database.NewMemDB()
		tpf.dataByPath[path] = data
	}
	tpf.numCreates[path]++
	if _, isDestroyed := tpf.numCreatesAfterDestroy[path]; isDestroyed {
		tpf.numCreatesAfterDestroy[path]++
	}
	persister := &trackingPersister{Persister: data, factory: tpf}
	tpf.pathByPersister[persister] = path
	tpf.lastCreated[path] = persister
	tpf.allCreated = append(tpf.allCreated, persister)

	return persister, nil
}

func (tpf *trackingPersisterFactory) setCreateErr(err error) {
	tpf.mut.Lock()
	tpf.createErr = err
	tpf.mut.Unlock()
}

func (tpf *trackingPersisterFactory) setCreateErrForPath(path string, err error) {
	tpf.mut.Lock()
	tpf.createErrByPath[path] = err
	tpf.mut.Unlock()
}

func (tpf *trackingPersisterFactory) blockFirstReadOfKey(key string) *readBlocker {
	tpf.mut.Lock()
	defer tpf.mut.Unlock()

	blocker := &readBlocker{
		started: make(chan struct{}),
		unblock: make(chan struct{}),
	}
	tpf.blockers[key] = blocker

	return blocker
}

func (tpf *trackingPersisterFactory) waitIfReadIsBlocked(key []byte) {
	tpf.mut.Lock()
	blocker, ok := tpf.blockers[string(key)]
	if !ok || blocker.triggered {
		tpf.mut.Unlock()
		return
	}
	blocker.triggered = true
	tpf.mut.Unlock()

	close(blocker.started)
	<-blocker.unblock
}

func (tpf *trackingPersisterFactory) getNumCreates(path string) int {
	tpf.mut.Lock()
	defer tpf.mut.Unlock()

	return tpf.numCreates[path]
}

func (tpf *trackingPersisterFactory) getTotalNumCreates() int {
	tpf.mut.Lock()
	defer tpf.mut.Unlock()

	total := 0
	for _, num := range tpf.numCreates {
		total += num
	}

	return total
}

func (tpf *trackingPersisterFactory) isLastCreatedClosed(path string) bool {
	tpf.mut.Lock()
	persister := tpf.lastCreated[path]
	tpf.mut.Unlock()

	return persister.getIsClosed()
}

func (tpf *trackingPersisterFactory) getAllCreated() []*trackingPersister {
	tpf.mut.Lock()
	defer tpf.mut.Unlock()

	return append([]*trackingPersister{}, tpf.allCreated...)
}

func createPruningStorerWithTrackingPersisters(
	t *testing.T,
	numActivePersisters uint32,
	numEpochsToKeep uint32,
	shouldDestroy bool,
	shouldCleanOldData bool,
) (*pruning.PruningStorer, *trackingPersisterFactory) {
	tpf := newTrackingPersisterFactory()
	ps, err := pruning.NewPruningStorer(createArgsWithTrackingPersisters(tpf, numActivePersisters, numEpochsToKeep, shouldDestroy, shouldCleanOldData))
	require.Nil(t, err)

	return ps, tpf
}

func createArgsWithTrackingPersisters(
	tpf *trackingPersisterFactory,
	numActivePersisters uint32,
	numEpochsToKeep uint32,
	shouldDestroy bool,
	shouldCleanOldData bool,
) pruning.StorerArgs {
	args := getDefaultArgs()
	args.DbPath = "Epoch_0"
	args.PersisterFactory = &mock.PersisterFactoryStub{CreateCalled: tpf.create}
	args.EpochsData = pruning.EpochArgs{
		NumOfEpochsToKeep:     numEpochsToKeep,
		NumOfActivePersisters: numActivePersisters,
	}
	args.PersistersTracker = pruning.NewPersistersTracker(args.EpochsData)
	args.CustomDatabaseRemover = &testscommon.CustomDatabaseRemoverStub{
		ShouldRemoveCalled: func(_ string, _ uint32) bool {
			return shouldDestroy
		},
	}
	args.OldDataCleanerProvider = &testscommon.OldDataCleanerProviderStub{
		ShouldCleanCalled: func() bool {
			return shouldCleanOldData
		},
	}

	return args
}

func keyOf(epoch uint32) []byte {
	return []byte(fmt.Sprintf("key%d", epoch))
}

func valOf(epoch uint32) []byte {
	return []byte(fmt.Sprintf("val%d", epoch))
}

// putKeysInEpochs saves keyN and keyNb in each epoch N, from 0 to lastEpoch, then clears the cache
func putKeysInEpochs(t *testing.T, ps *pruning.PruningStorer, lastEpoch uint32) {
	for epoch := uint32(0); epoch <= lastEpoch; epoch++ {
		if epoch > 0 {
			require.Nil(t, ps.ChangeEpochSimple(epoch))
		}
		require.Nil(t, ps.PutInEpoch(keyOf(epoch), valOf(epoch), epoch))
		require.Nil(t, ps.PutInEpoch(append(keyOf(epoch), 'b'), valOf(epoch), epoch))
	}
	ps.ClearCache()
}

func pathOf(ps *pruning.PruningStorer, epoch uint32) string {
	return ps.PersistersMapByEpoch()[epoch].GetPath()
}

type readResult struct {
	val []byte
	err error
}

type blockedRead struct {
	result  chan readResult
	blocker *readBlocker
}

func (br *blockedRead) finish() readResult {
	close(br.blocker.unblock)
	return <-br.result
}

// startBlockedRead starts a GetFromEpoch for the provided key and returns once the read reached the persister
func startBlockedRead(ps *pruning.PruningStorer, tpf *trackingPersisterFactory, key []byte, epoch uint32) *blockedRead {
	br := &blockedRead{
		result:  make(chan readResult, 1),
		blocker: tpf.blockFirstReadOfKey(string(key)),
	}
	go func() {
		val, err := ps.GetFromEpoch(key, epoch)
		br.result <- readResult{val: val, err: err}
	}()
	<-br.blocker.started

	return br
}

func requireNotOpenedOnDemand(t *testing.T, ps *pruning.PruningStorer, epoch uint32) {
	requireOnDemandState(t, ps, epoch, false, 0)
}

func requireOnDemandState(t *testing.T, ps *pruning.PruningStorer, epoch uint32, expectedIsOpenedOnDemand bool, expectedNumUsers int) {
	isOpenedOnDemand, numUsers := ps.GetOnDemandState(epoch)
	require.Equal(t, expectedIsOpenedOnDemand, isOpenedOnDemand)
	require.Equal(t, expectedNumUsers, numUsers)
}

// requireNoLeakedPersisters checks that the only open persisters are the active ones and that no epoch has users left
func requireNoLeakedPersisters(t *testing.T, ps *pruning.PruningStorer, tpf *trackingPersisterFactory) {
	activeEpochs := make(map[uint32]struct{})
	for _, epoch := range ps.GetActivePersistersEpochs() {
		activeEpochs[epoch] = struct{}{}
	}

	openPersisters := make(map[storage.Persister]struct{})
	for epoch, pd := range ps.PersistersMapByEpoch() {
		requireNotOpenedOnDemand(t, ps, epoch)

		_, isActive := activeEpochs[epoch]
		require.Equal(t, isActive, !pd.GetIsClosed(), "epoch %d: active %v, open %v", epoch, isActive, !pd.GetIsClosed())
		if isActive {
			openPersisters[pd.GetPersister()] = struct{}{}
		}
	}

	for _, tp := range tpf.getAllCreated() {
		_, shouldBeOpen := openPersisters[tp]
		require.Equal(t, !shouldBeOpen, tp.getIsClosed())
	}
}

func TestPruningStorer_GetFromEpochShouldClosePersisterOpenedOnDemand(t *testing.T) {
	t.Parallel()

	ps, tpf := createPruningStorerWithTrackingPersisters(t, 1, 5, false, false)
	putKeysInEpochs(t, ps, 1)

	pathEpoch0 := pathOf(ps, 0)
	pathEpoch1 := pathOf(ps, 1)
	numCreatesEpoch0 := tpf.getNumCreates(pathEpoch0)
	numCreatesEpoch1 := tpf.getNumCreates(pathEpoch1)

	val, err := ps.GetFromEpoch(keyOf(0), 0)
	require.Nil(t, err)
	assert.Equal(t, valOf(0), val)
	assert.Equal(t, numCreatesEpoch0+1, tpf.getNumCreates(pathEpoch0))
	assert.True(t, tpf.isLastCreatedClosed(pathEpoch0))
	requireNotOpenedOnDemand(t, ps, 0)

	// a missing key is not an error of the persister, which is still closed afterwards
	_, err = ps.GetFromEpoch([]byte("missing"), 0)
	assert.NotNil(t, err)
	assert.Equal(t, numCreatesEpoch0+2, tpf.getNumCreates(pathEpoch0))
	assert.True(t, tpf.isLastCreatedClosed(pathEpoch0))

	// the active persister is used as it is
	val, err = ps.GetFromEpoch(keyOf(1), 1)
	require.Nil(t, err)
	assert.Equal(t, valOf(1), val)
	assert.Equal(t, numCreatesEpoch1, tpf.getNumCreates(pathEpoch1))
	assert.False(t, tpf.isLastCreatedClosed(pathEpoch1))
	requireNotOpenedOnDemand(t, ps, 1)

	requireNoLeakedPersisters(t, ps, tpf)
}

func TestPruningStorer_GetBulkFromEpochShouldOpenTheClosedPersisterOnce(t *testing.T) {
	t.Parallel()

	ps, tpf := createPruningStorerWithTrackingPersisters(t, 1, 5, false, false)
	putKeysInEpochs(t, ps, 1)

	pathEpoch0 := pathOf(ps, 0)
	numCreates := tpf.getNumCreates(pathEpoch0)

	res, err := ps.GetBulkFromEpoch([][]byte{keyOf(0), append(keyOf(0), 'b'), []byte("missing")}, 0)
	require.Nil(t, err)
	require.Len(t, res, 2)
	assert.Equal(t, numCreates+1, tpf.getNumCreates(pathEpoch0))
	assert.True(t, tpf.isLastCreatedClosed(pathEpoch0))

	requireNoLeakedPersisters(t, ps, tpf)
}

func TestPruningStorer_PutInEpochShouldClosePersisterOpenedOnDemand(t *testing.T) {
	t.Parallel()

	ps, tpf := createPruningStorerWithTrackingPersisters(t, 1, 5, false, false)
	putKeysInEpochs(t, ps, 1)

	pathEpoch0 := pathOf(ps, 0)
	numCreates := tpf.getNumCreates(pathEpoch0)

	require.Nil(t, ps.PutInEpoch([]byte("new key"), []byte("new val"), 0))
	assert.Equal(t, numCreates+1, tpf.getNumCreates(pathEpoch0))
	assert.True(t, tpf.isLastCreatedClosed(pathEpoch0))

	ps.ClearCache()
	val, err := ps.GetFromEpoch([]byte("new key"), 0)
	require.Nil(t, err)
	assert.Equal(t, []byte("new val"), val)

	requireNoLeakedPersisters(t, ps, tpf)
}

func TestPruningStorer_PutInEpochWithoutCacheShouldClosePersisterOpenedOnDemand(t *testing.T) {
	t.Parallel()

	tpf := newTrackingPersisterFactory()
	tps, err := pruning.NewTriePruningStorer(createArgsWithTrackingPersisters(tpf, 1, 5, false, false))
	require.Nil(t, err)
	// the trie storer keeps the epochs active until 2 of them are marked as complete
	for epoch := uint32(0); epoch <= 3; epoch++ {
		if epoch > 0 {
			require.Nil(t, tps.ChangeEpochSimple(epoch))
		}
		require.Nil(t, tps.PutInEpochWithoutCache([]byte(common.ActiveDBKey), []byte(common.ActiveDBVal), epoch))
	}

	pathEpoch0 := pathOf(tps.PruningStorer, 0)
	require.True(t, tpf.isLastCreatedClosed(pathEpoch0))

	// a write on a closed epoch while a read holds it open does not close it under the reader
	br := startBlockedRead(tps.PruningStorer, tpf, []byte("missing"), 0)
	require.Nil(t, tps.PutInEpochWithoutCache([]byte("key"), []byte("val"), 0))
	assert.False(t, tpf.isLastCreatedClosed(pathEpoch0))
	br.finish()
	assert.True(t, tpf.isLastCreatedClosed(pathEpoch0))

	require.Nil(t, tps.PutInEpochWithoutCache([]byte("key2"), []byte("val2"), 0))
	assert.True(t, tpf.isLastCreatedClosed(pathEpoch0))

	res, err := tps.GetBulkFromEpoch([][]byte{[]byte("key"), []byte("key2")}, 0)
	require.Nil(t, err)
	assert.Len(t, res, 2)

	err = tps.PutInEpochWithoutCache([]byte("key"), []byte("val"), 7)
	assert.NotNil(t, err)

	requireNoLeakedPersisters(t, tps.PruningStorer, tpf)
}

func TestPruningStorer_MissingEpochShouldErrWithoutOpeningPersisters(t *testing.T) {
	t.Parallel()

	ps, tpf := createPruningStorerWithTrackingPersisters(t, 1, 5, false, false)
	putKeysInEpochs(t, ps, 1)
	numCreates := tpf.getTotalNumCreates()

	_, err := ps.GetFromEpoch(keyOf(0), 7)
	assert.ErrorContains(t, err, "not found")
	_, err = ps.GetBulkFromEpoch([][]byte{keyOf(0)}, 7)
	assert.ErrorContains(t, err, "persister does not exist")
	err = ps.PutInEpoch(keyOf(0), valOf(0), 7)
	assert.ErrorContains(t, err, "persister for epoch 7 not found")

	assert.Equal(t, numCreates, tpf.getTotalNumCreates())
}

func TestPruningStorer_OpenErrorShouldNotMarkThePersisterAsOpenedOnDemand(t *testing.T) {
	t.Parallel()

	ps, tpf := createPruningStorerWithTrackingPersisters(t, 1, 5, false, false)
	putKeysInEpochs(t, ps, 1)

	expectedErr := errors.New("expected error")
	tpf.setCreateErr(expectedErr)

	_, err := ps.GetFromEpoch(keyOf(0), 0)
	assert.Equal(t, expectedErr, err)
	_, err = ps.GetBulkFromEpoch([][]byte{keyOf(0)}, 0)
	assert.Equal(t, expectedErr, err)
	err = ps.PutInEpoch([]byte("new key"), []byte("new val"), 0)
	assert.Equal(t, expectedErr, err)

	requireNotOpenedOnDemand(t, ps, 0)
	assert.True(t, ps.PersistersMapByEpoch()[0].GetIsClosed())

	// the active persister does not need to be opened
	val, err := ps.GetFromEpoch(keyOf(1), 1)
	require.Nil(t, err)
	assert.Equal(t, valOf(1), val)

	// once the persister can be opened again, it works as usual
	tpf.setCreateErr(nil)
	val, err = ps.GetFromEpoch(keyOf(0), 0)
	require.Nil(t, err)
	assert.Equal(t, valOf(0), val)

	requireNoLeakedPersisters(t, ps, tpf)
}

func TestPruningStorer_ReleaseShouldCountOnlyOncePerUser(t *testing.T) {
	t.Parallel()

	ps, tpf := createPruningStorerWithTrackingPersisters(t, 1, 5, false, false)
	putKeysInEpochs(t, ps, 1)
	pathEpoch0 := pathOf(ps, 0)

	persister1, release1, err := ps.AcquirePersisterInEpoch(0)
	require.Nil(t, err)
	persister2, release2, err := ps.AcquirePersisterInEpoch(0)
	require.Nil(t, err)
	require.True(t, persister1 == persister2)

	isOpenedOnDemand, numUsers := ps.GetOnDemandState(0)
	assert.True(t, isOpenedOnDemand)
	assert.Equal(t, 2, numUsers)

	// releasing the same user twice does not close the persister under the other one
	release1()
	release1()
	isOpenedOnDemand, numUsers = ps.GetOnDemandState(0)
	assert.True(t, isOpenedOnDemand)
	assert.Equal(t, 1, numUsers)
	assert.False(t, tpf.isLastCreatedClosed(pathEpoch0))

	release2()
	assert.True(t, tpf.isLastCreatedClosed(pathEpoch0))
	requireNotOpenedOnDemand(t, ps, 0)

	// an active persister is not tracked
	_, releaseActive, err := ps.AcquirePersisterInEpoch(1)
	require.Nil(t, err)
	requireNotOpenedOnDemand(t, ps, 1)
	releaseActive()
	assert.False(t, tpf.isLastCreatedClosed(pathOf(ps, 1)))

	requireNoLeakedPersisters(t, ps, tpf)
}

func TestPruningStorer_PersisterOpenedOnDemandShouldBeClosedByItsLastUser(t *testing.T) {
	t.Parallel()

	ps, tpf := createPruningStorerWithTrackingPersisters(t, 1, 5, false, false)
	putKeysInEpochs(t, ps, 1)

	pathEpoch0 := pathOf(ps, 0)
	numCreates := tpf.getNumCreates(pathEpoch0)
	br := startBlockedRead(ps, tpf, keyOf(0), 0)

	// other users share the opened persister and do not close it under the first one
	val, err := ps.GetFromEpoch(append(keyOf(0), 'b'), 0)
	require.Nil(t, err)
	assert.Equal(t, valOf(0), val)
	res, err := ps.GetBulkFromEpoch([][]byte{append(keyOf(0), 'b')}, 0)
	require.Nil(t, err)
	assert.Len(t, res, 1)
	require.Nil(t, ps.PutInEpoch([]byte("new key"), []byte("new val"), 0))
	assert.Equal(t, numCreates+1, tpf.getNumCreates(pathEpoch0))
	assert.False(t, tpf.isLastCreatedClosed(pathEpoch0))

	readRes := br.finish()
	require.Nil(t, readRes.err)
	assert.Equal(t, valOf(0), readRes.val)
	assert.True(t, tpf.isLastCreatedClosed(pathEpoch0))

	requireNoLeakedPersisters(t, ps, tpf)
}

func TestPruningStorer_PersisterOpenedOnDemandAndRemovedWhileRead(t *testing.T) {
	t.Parallel()

	t.Run("destroyed: closed under the reader, destroyed and never opened again", func(t *testing.T) {
		t.Parallel()

		// the tracking persister refuses to be destroyed while open
		testRemovalWhileRead(t, true, false)
	})
	t.Run("removed from the map: closed under the reader", func(t *testing.T) {
		t.Parallel()

		testRemovalWhileRead(t, false, true)
	})
	t.Run("destroyed and removed from the map", func(t *testing.T) {
		t.Parallel()

		testRemovalWhileRead(t, true, true)
	})
}

func testRemovalWhileRead(t *testing.T, shouldDestroy bool, shouldCleanOldData bool) {
	ps, tpf := createPruningStorerWithTrackingPersisters(t, 1, 2, shouldDestroy, shouldCleanOldData)
	putKeysInEpochs(t, ps, 1)

	pathEpoch0 := pathOf(ps, 0)
	br := startBlockedRead(ps, tpf, keyOf(0), 0)

	// epoch 0 is removed right away, the removal is not postponed because of the reader
	require.Nil(t, ps.ChangeEpochSimple(2))
	_, exists := ps.PersistersMapByEpoch()[0]
	assert.False(t, exists)
	assert.True(t, tpf.isLastCreatedClosed(pathEpoch0))

	oldestEpoch, err := ps.GetOldestEpoch()
	require.Nil(t, err)
	assert.Equal(t, uint32(1), oldestEpoch)

	readRes := br.finish()
	assert.NotNil(t, readRes.err)

	// the removed epoch is not opened again
	numCreates := tpf.getNumCreates(pathEpoch0)
	_, err = ps.GetFromEpoch(keyOf(0), 0)
	assert.NotNil(t, err)
	assert.NotNil(t, ps.PutInEpoch(keyOf(0), valOf(0), 0))
	assert.Equal(t, numCreates, tpf.getNumCreates(pathEpoch0))
	assert.Zero(t, tpf.getNumCreatesAfterDestroy())

	requireNoLeakedPersisters(t, ps, tpf)
}

func TestPruningStorer_PersisterOpenedOnDemandAndKeptInMapShouldBeClosedByItsLastUser(t *testing.T) {
	t.Parallel()

	ps, tpf := createPruningStorerWithTrackingPersisters(t, 1, 2, false, false)
	putKeysInEpochs(t, ps, 1)

	pathEpoch0 := pathOf(ps, 0)
	br := startBlockedRead(ps, tpf, keyOf(0), 0)

	// epoch 0 is neither destroyed nor removed from the map, so the reader keeps using it
	require.Nil(t, ps.ChangeEpochSimple(2))
	_, exists := ps.PersistersMapByEpoch()[0]
	assert.True(t, exists)
	assert.False(t, tpf.isLastCreatedClosed(pathEpoch0))

	readRes := br.finish()
	require.Nil(t, readRes.err)
	assert.Equal(t, valOf(0), readRes.val)
	assert.True(t, tpf.isLastCreatedClosed(pathEpoch0))

	val, err := ps.GetFromEpoch(keyOf(0), 0)
	require.Nil(t, err)
	assert.Equal(t, valOf(0), val)

	requireNoLeakedPersisters(t, ps, tpf)
}

func createStuckShardMetaBlock(epoch uint32, lastFinalizedEpoch uint32) *block.MetaBlock {
	return &block.MetaBlock{
		EpochStart: block.EpochStart{
			LastFinalizedHeaders: []block.EpochStartShardData{{Epoch: lastFinalizedEpoch}},
		},
		Epoch: epoch,
	}
}

func requireKeyInActivePersisters(t *testing.T, ps *pruning.PruningStorer, epoch uint32) {
	ps.ClearCache()
	val, err := ps.Get(keyOf(epoch))
	require.Nil(t, err)
	require.Equal(t, valOf(epoch), val)
	val, err = ps.SearchFirst(keyOf(epoch))
	require.Nil(t, err)
	require.Equal(t, valOf(epoch), val)
	require.Nil(t, ps.Has(keyOf(epoch)))
}

func TestPruningStorer_ExtendActivePersistersShouldIncludePersisterOpenedOnDemand(t *testing.T) {
	t.Parallel()

	t.Run("read in flight during the extension", func(t *testing.T) {
		t.Parallel()

		ps, tpf := createPruningStorerWithTrackingPersisters(t, 2, 4, false, false)
		putKeysInEpochs(t, ps, 3)
		require.Equal(t, []uint32{3, 2}, ps.GetActivePersistersEpochs())

		pathEpoch1 := pathOf(ps, 1)
		br := startBlockedRead(ps, tpf, keyOf(1), 1)

		// a stuck shard extends the active persisters down to epoch 1, which is open for the reader
		require.Nil(t, ps.ChangeEpoch(createStuckShardMetaBlock(4, 1)))
		assert.Equal(t, []uint32{4, 3, 2, 1}, ps.GetActivePersistersEpochs())
		// no longer closed by its users, the in flight reader is still counted
		requireOnDemandState(t, ps, 1, false, 1)

		readRes := br.finish()
		require.Nil(t, readRes.err)

		// the reader does not close the persister that became active
		assert.False(t, tpf.isLastCreatedClosed(pathEpoch1))
		requireKeyInActivePersisters(t, ps, 1)
		requireNoLeakedPersisters(t, ps, tpf)
	})
	t.Run("read done before the extension", func(t *testing.T) {
		t.Parallel()

		ps, tpf := createPruningStorerWithTrackingPersisters(t, 2, 4, false, false)
		putKeysInEpochs(t, ps, 3)

		val, err := ps.GetFromEpoch(keyOf(1), 1)
		require.Nil(t, err)
		require.Equal(t, valOf(1), val)

		require.Nil(t, ps.ChangeEpoch(createStuckShardMetaBlock(4, 1)))
		assert.Equal(t, []uint32{4, 3, 2, 1}, ps.GetActivePersistersEpochs())
		requireKeyInActivePersisters(t, ps, 1)
		requireNoLeakedPersisters(t, ps, tpf)
	})
}

func TestPruningStorer_ChangeEpochWithExistingShouldKeepPersisterOpenedOnDemandOpen(t *testing.T) {
	t.Parallel()

	ps, tpf := createPruningStorerWithTrackingPersisters(t, 1, 5, false, false)
	putKeysInEpochs(t, ps, 1)

	pathEpoch0 := pathOf(ps, 0)
	br := startBlockedRead(ps, tpf, keyOf(0), 0)

	require.Nil(t, ps.ChangeEpochWithExisting(0))
	assert.Equal(t, []uint32{0}, ps.GetActivePersistersEpochs())
	requireOnDemandState(t, ps, 0, false, 1)

	readRes := br.finish()
	require.Nil(t, readRes.err)
	assert.False(t, tpf.isLastCreatedClosed(pathEpoch0))
	requireNotOpenedOnDemand(t, ps, 0)
	requireKeyInActivePersisters(t, ps, 0)
}

func TestPruningStorer_UserFromAnEarlierOpeningShouldNotCloseTheReopenedPersister(t *testing.T) {
	t.Parallel()

	ps, tpf := createPruningStorerWithTrackingPersisters(t, 2, 4, false, false)
	putKeysInEpochs(t, ps, 3)
	pathEpoch1 := pathOf(ps, 1)

	// reader 1 opens epoch 1 on demand, which then becomes active due to a stuck shard
	br1 := startBlockedRead(ps, tpf, keyOf(1), 1)
	require.Nil(t, ps.ChangeEpoch(createStuckShardMetaBlock(4, 1)))
	require.Equal(t, []uint32{4, 3, 2, 1}, ps.GetActivePersistersEpochs())

	// the extension ends, epoch 1 is closed again
	require.Nil(t, ps.ChangeEpochSimple(5))
	require.Equal(t, []uint32{5, 4}, ps.GetActivePersistersEpochs())
	require.True(t, tpf.isLastCreatedClosed(pathEpoch1))

	// reader 2 opens epoch 1 on demand again
	br2 := startBlockedRead(ps, tpf, append(keyOf(1), 'b'), 1)
	isOpenedOnDemand, numUsers := ps.GetOnDemandState(1)
	require.True(t, isOpenedOnDemand)
	require.Equal(t, 2, numUsers)

	// reader 1 is done, but reader 2 still uses the reopened persister
	br1.finish()
	assert.False(t, tpf.isLastCreatedClosed(pathEpoch1))

	readRes := br2.finish()
	require.Nil(t, readRes.err)
	assert.Equal(t, valOf(1), readRes.val)
	assert.True(t, tpf.isLastCreatedClosed(pathEpoch1))

	requireNoLeakedPersisters(t, ps, tpf)
}

func TestPruningStorer_CloseWhilePersisterOpenedOnDemandIsRead(t *testing.T) {
	t.Parallel()

	ps, tpf := createPruningStorerWithTrackingPersisters(t, 1, 5, false, false)
	putKeysInEpochs(t, ps, 1)
	pathEpoch0 := pathOf(ps, 0)

	br := startBlockedRead(ps, tpf, keyOf(0), 0)
	require.Nil(t, ps.Close())
	assert.True(t, tpf.isLastCreatedClosed(pathEpoch0))

	readRes := br.finish()
	assert.NotNil(t, readRes.err)
	requireNotOpenedOnDemand(t, ps, 0)

	for _, tp := range tpf.getAllCreated() {
		assert.True(t, tp.getIsClosed())
	}
}

func TestPruningStorer_ConcurrentOperationsOnEpochsWithEpochChanges(t *testing.T) {
	t.Parallel()

	for _, shouldDestroy := range []bool{false, true} {
		for _, shouldCleanOldData := range []bool{false, true} {
			shouldDestroy, shouldCleanOldData := shouldDestroy, shouldCleanOldData
			name := fmt.Sprintf("destroy %v, clean old data %v", shouldDestroy, shouldCleanOldData)
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				testConcurrentOperationsOnEpochs(t, shouldDestroy, shouldCleanOldData)
			})
		}
	}
}

func testConcurrentOperationsOnEpochs(t *testing.T, shouldDestroy bool, shouldCleanOldData bool) {
	ps, tpf := createPruningStorerWithTrackingPersisters(t, 2, 4, shouldDestroy, shouldCleanOldData)

	numEpochs := uint32(20)
	currentEpoch := atomic.Uint32{}
	stop := make(chan struct{})
	numOperations := atomic.Int64{}

	wg := sync.WaitGroup{}
	numWorkers := 8
	wg.Add(numWorkers)
	for i := 0; i < numWorkers; i++ {
		go func(seed int64) {
			defer wg.Done()

			rnd := rand.New(rand.NewSource(seed))
			for {
				select {
				case <-stop:
					return
				default:
				}

				epoch := uint32(rnd.Intn(int(currentEpoch.Load()) + 1))
				key := keyOf(epoch)
				switch rnd.Intn(4) {
				case 0:
					_, _ = ps.GetBulkFromEpoch([][]byte{key, append(key, 'b')}, epoch)
				case 1:
					_ = ps.PutInEpoch(append(key, 'c'), valOf(epoch), epoch)
				default:
					_, _ = ps.GetFromEpoch(key, epoch)
				}
				ps.ClearCache()
				numOperations.Add(1)
			}
		}(int64(i))
	}

	for epoch := uint32(0); epoch <= numEpochs; epoch++ {
		if epoch > 0 {
			// would fail if an open persister was destroyed
			require.Nil(t, ps.ChangeEpochSimple(epoch))
		}
		require.Nil(t, ps.PutInEpoch(keyOf(epoch), valOf(epoch), epoch))
		currentEpoch.Store(epoch)
		time.Sleep(time.Millisecond * 5)
	}
	close(stop)
	wg.Wait()

	require.Greater(t, numOperations.Load(), int64(numEpochs))
	requireNoLeakedPersisters(t, ps, tpf)
	// a destroyed database is never opened again, which would recreate it on disk
	require.Zero(t, tpf.getNumCreatesAfterDestroy())

	ps.ClearCache()
	for _, epoch := range ps.GetActivePersistersEpochs() {
		val, err := ps.GetFromEpoch(keyOf(epoch), epoch)
		require.Nil(t, err)
		require.Equal(t, valOf(epoch), val)
	}
}

func TestPruningStorer_FailedChangeEpochWithExistingShouldNotLeakPersisters(t *testing.T) {
	t.Parallel()

	t.Run("persister opened on demand stays owned by its user", func(t *testing.T) {
		t.Parallel()

		ps, tpf := createPruningStorerWithTrackingPersisters(t, 2, 10, false, false)
		putKeysInEpochs(t, ps, 3)
		require.Equal(t, []uint32{3, 2}, ps.GetActivePersistersEpochs())
		pathEpoch1 := pathOf(ps, 1)

		br := startBlockedRead(ps, tpf, keyOf(1), 1)
		tpf.setCreateErrForPath(pathOf(ps, 0), errors.New("open failed"))

		// epoch 1 is handled first, then opening epoch 0 fails
		require.Error(t, ps.ChangeEpochWithExisting(1))
		assert.Equal(t, []uint32{3, 2}, ps.GetActivePersistersEpochs())
		requireOnDemandState(t, ps, 1, true, 1)

		readRes := br.finish()
		require.Nil(t, readRes.err)
		assert.Equal(t, valOf(1), readRes.val)
		assert.True(t, tpf.isLastCreatedClosed(pathEpoch1))
		requireNoLeakedPersisters(t, ps, tpf)
	})
	t.Run("persister opened by the failed attempt is closed", func(t *testing.T) {
		t.Parallel()

		ps, tpf := createPruningStorerWithTrackingPersisters(t, 2, 10, false, false)
		putKeysInEpochs(t, ps, 3)
		pathEpoch0 := pathOf(ps, 0)
		pathEpoch1 := pathOf(ps, 1)
		numCreatesEpoch1 := tpf.getNumCreates(pathEpoch1)

		tpf.setCreateErrForPath(pathEpoch0, errors.New("open failed"))
		require.Error(t, ps.ChangeEpochWithExisting(1))
		assert.Equal(t, []uint32{3, 2}, ps.GetActivePersistersEpochs())

		// epoch 1 was opened by the attempt, which has to close it
		assert.Equal(t, numCreatesEpoch1+1, tpf.getNumCreates(pathEpoch1))
		assert.True(t, tpf.isLastCreatedClosed(pathEpoch1))
		requireNoLeakedPersisters(t, ps, tpf)

		// a retry after the error cleared succeeds
		tpf.setCreateErrForPath(pathEpoch0, nil)
		require.Nil(t, ps.ChangeEpochWithExisting(1))
		assert.Equal(t, []uint32{1, 0}, ps.GetActivePersistersEpochs())
		assert.False(t, tpf.isLastCreatedClosed(pathEpoch1))
		assert.False(t, tpf.isLastCreatedClosed(pathEpoch0))
		requireNotOpenedOnDemand(t, ps, 1)
		requireNotOpenedOnDemand(t, ps, 0)
	})
}

func TestPruningStorer_FailedExtendActivePersistersShouldNotLeakPersisters(t *testing.T) {
	t.Parallel()

	t.Run("persister opened on demand stays owned by its user", func(t *testing.T) {
		t.Parallel()

		ps, tpf := createPruningStorerWithTrackingPersisters(t, 2, 10, false, false)
		putKeysInEpochs(t, ps, 3)
		pathEpoch1 := pathOf(ps, 1)

		br := startBlockedRead(ps, tpf, keyOf(1), 1)
		tpf.setCreateErrForPath(pathOf(ps, 0), errors.New("open failed"))

		// a stuck shard extends the active persisters down to epoch 0: epoch 1 is handled first, then opening epoch 0
		// fails, so the extension is dropped and the epoch change continues without it
		require.Nil(t, ps.ChangeEpoch(createStuckShardMetaBlock(4, 0)))
		assert.NotContains(t, ps.GetActivePersistersEpochs(), uint32(1))
		requireOnDemandState(t, ps, 1, true, 1)

		readRes := br.finish()
		require.Nil(t, readRes.err)
		assert.Equal(t, valOf(1), readRes.val)
		assert.True(t, tpf.isLastCreatedClosed(pathEpoch1))
		requireNoLeakedPersisters(t, ps, tpf)
	})
	t.Run("persister opened by the failed attempt is closed", func(t *testing.T) {
		t.Parallel()

		ps, tpf := createPruningStorerWithTrackingPersisters(t, 2, 10, false, false)
		putKeysInEpochs(t, ps, 3)
		pathEpoch1 := pathOf(ps, 1)
		numCreatesEpoch1 := tpf.getNumCreates(pathEpoch1)

		tpf.setCreateErrForPath(pathOf(ps, 0), errors.New("open failed"))
		require.Nil(t, ps.ChangeEpoch(createStuckShardMetaBlock(4, 0)))
		assert.NotContains(t, ps.GetActivePersistersEpochs(), uint32(1))

		// epoch 1 was opened by the extension, which has to close it
		assert.Equal(t, numCreatesEpoch1+1, tpf.getNumCreates(pathEpoch1))
		assert.True(t, tpf.isLastCreatedClosed(pathEpoch1))
		requireNoLeakedPersisters(t, ps, tpf)
	})
}
