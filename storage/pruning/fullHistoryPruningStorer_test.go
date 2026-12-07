package pruning_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-core-go/core/random"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/epochStart"
	"github.com/multiversx/mx-chain-go/storage"
	"github.com/multiversx/mx-chain-go/storage/database"
	"github.com/multiversx/mx-chain-go/storage/factory"
	"github.com/multiversx/mx-chain-go/storage/mock"
	"github.com/multiversx/mx-chain-go/storage/pathmanager"
	"github.com/multiversx/mx-chain-go/storage/pruning"
	"github.com/multiversx/mx-chain-go/testscommon"
	logger "github.com/multiversx/mx-chain-logger-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func unlimitedColdOpenLimiter() pruning.ColdOpenLimiter {
	limiter, _ := pruning.NewColdOpenLimiter(math.MaxInt32, math.MaxInt32, math.MaxInt32)
	return limiter
}

func TestNewFullHistoryPruningStorer_OkValsShouldWork(t *testing.T) {
	t.Parallel()

	args := getDefaultArgs()
	fhArgs := pruning.FullHistoryStorerArgs{
		StorerArgs:               args,
		NumOfOldActivePersisters: 10,
		ColdOpenLimiter:          unlimitedColdOpenLimiter(),
	}
	fhps, err := pruning.NewFullHistoryPruningStorer(fhArgs)

	assert.NotNil(t, fhps)
	assert.Nil(t, err)
}

func TestNewFullHistoryPruningStorer_InvalidNumberOfActivePersistersShouldErr(t *testing.T) {
	t.Parallel()

	args := getDefaultArgs()

	fhArgs := pruning.FullHistoryStorerArgs{
		StorerArgs:               args,
		NumOfOldActivePersisters: 0,
		ColdOpenLimiter:          unlimitedColdOpenLimiter(),
	}
	fhps, err := pruning.NewFullHistoryPruningStorer(fhArgs)

	assert.Nil(t, fhps)
	assert.Equal(t, storage.ErrInvalidNumberOfOldPersisters, err)

	fhArgs = pruning.FullHistoryStorerArgs{
		StorerArgs:               args,
		NumOfOldActivePersisters: math.MaxInt32 + 1,
		ColdOpenLimiter:          unlimitedColdOpenLimiter(),
	}
	fhps, err = pruning.NewFullHistoryPruningStorer(fhArgs)

	assert.Nil(t, fhps)
	assert.Equal(t, storage.ErrInvalidNumberOfOldPersisters, err)
}

func TestNewFullHistoryPruningStorer_PutAndGetInEpochShouldWork(t *testing.T) {
	t.Parallel()

	args := getDefaultArgs()
	fhArgs := pruning.FullHistoryStorerArgs{
		StorerArgs:               args,
		NumOfOldActivePersisters: 2,
		ColdOpenLimiter:          unlimitedColdOpenLimiter(),
	}
	fhps, _ := pruning.NewFullHistoryPruningStorer(fhArgs)

	testKey, testVal := []byte("key"), []byte("value")
	// only the write path may init the persister for epoch 7
	err := fhps.PutInEpoch(testKey, testVal, 7)
	assert.Nil(t, err)

	res, err := fhps.GetFromEpoch(testKey, 7)
	assert.Nil(t, err)
	assert.Equal(t, testVal, res)
}

func TestNewFullHistoryPruningStorer_GetMultipleDifferentEpochsShouldEvict(t *testing.T) {
	t.Parallel()

	args := getDefaultArgs()
	fhArgs := pruning.FullHistoryStorerArgs{
		StorerArgs:               args,
		NumOfOldActivePersisters: 3,
		ColdOpenLimiter:          unlimitedColdOpenLimiter(),
	}
	fhps, _ := pruning.NewFullHistoryPruningStorer(fhArgs)

	testKey, testVal := []byte("key"), []byte("value")
	testEpoch := []byte("7")
	testEpochNext := []byte("8")
	// init persisters for epoch 7 and 8
	_ = fhps.PutInEpoch(testKey, testVal, 7)
	_ = fhps.PutInEpoch(testKey, testVal, 8)
	ok := fhps.GetOldEpochsActivePersisters().Has(testEpoch)
	assert.True(t, ok)

	ok = fhps.GetOldEpochsActivePersisters().Has(testEpochNext)
	assert.True(t, ok)

	// init persisters for epoch 9 and 10, evicting the one for epoch 7
	_ = fhps.PutInEpoch(testKey, testVal, 9)
	_ = fhps.PutInEpoch(testKey, testVal, 10)
	ok = fhps.GetOldEpochsActivePersisters().Has(testEpoch)
	assert.False(t, ok)
}

func TestNewFullHistoryPruningStorer_GetAfterEvictShouldWork(t *testing.T) {
	t.Parallel()

	persistersByPath := make(map[string]storage.Persister)
	persistersByPath["Epoch_0"] = database.NewMemDB()
	args := getDefaultArgs()
	args.DbPath = "Epoch_0"
	args.EpochsData.NumOfActivePersisters = 1
	args.EpochsData.NumOfEpochsToKeep = 2

	fhArgs := pruning.FullHistoryStorerArgs{
		StorerArgs:               args,
		NumOfOldActivePersisters: 3,
		ColdOpenLimiter:          unlimitedColdOpenLimiter(),
	}
	fhps, _ := pruning.NewFullHistoryPruningStorer(fhArgs)
	testVal := []byte("value")
	testKey := []byte("key")
	testEpochKey := []byte("7")
	testEpoch := uint32(7)
	// init persister for epoch 7 on the write path
	err := fhps.PutInEpoch(testKey, testVal, testEpoch)
	assert.Nil(t, err)
	ok := fhps.GetOldEpochsActivePersisters().Has(testEpochKey)
	assert.True(t, ok)

	res, err := fhps.GetFromEpoch(testKey, testEpoch)
	assert.Nil(t, err)
	assert.Equal(t, testVal, res)

	// init persisters for epochs 8, 9 and 10, evicting the one for epoch 7
	for epoch := uint32(8); epoch <= 10; epoch++ {
		_ = fhps.PutInEpoch(testKey, testVal, epoch)
	}
	ok = fhps.GetOldEpochsActivePersisters().Has(testEpochKey)
	assert.False(t, ok)

	// get from evicted epoch 7
	res, err = fhps.GetFromEpoch(testKey, testEpoch)
	assert.Nil(t, err)
	assert.Equal(t, testVal, res)
}

func TestNewFullHistoryPruningStorer_GetFromEpochShouldSearchAlsoInNext(t *testing.T) {
	t.Parallel()

	args := getDefaultArgs()
	fhArgs := pruning.FullHistoryStorerArgs{
		StorerArgs:               args,
		NumOfOldActivePersisters: 5,
		ColdOpenLimiter:          unlimitedColdOpenLimiter(),
	}
	fhps, _ := pruning.NewFullHistoryPruningStorer(fhArgs)
	testVal := []byte("value")
	testKey := []byte("key")
	testEpoch := uint32(7)
	// only the write path may init the persister for epoch 7
	err := fhps.PutInEpoch(testKey, testVal, testEpoch)
	assert.Nil(t, err)

	res1, err := fhps.GetFromEpoch(testKey, testEpoch)
	assert.Nil(t, err)
	assert.Equal(t, testVal, res1)

	res2, err := fhps.GetFromEpoch(testKey, testEpoch-1)
	assert.Nil(t, err)
	assert.Equal(t, testVal, res2)
}

func TestNewFullHistoryPruningStorer_GetBulkFromEpoch(t *testing.T) {
	t.Parallel()

	args := getDefaultArgs()
	fhArgs := pruning.FullHistoryStorerArgs{
		StorerArgs:               args,
		NumOfOldActivePersisters: 5,
		ColdOpenLimiter:          unlimitedColdOpenLimiter(),
	}
	fhps, _ := pruning.NewFullHistoryPruningStorer(fhArgs)
	testVal0, testVal1 := []byte("value0"), []byte("value1")
	testKey0, testKey1 := []byte("key0"), []byte("key1")
	testEpoch := uint32(7)

	_ = fhps.PutInEpoch(testKey0, testVal0, testEpoch)
	_ = fhps.PutInEpoch(testKey1, testVal1, testEpoch)

	res, err := fhps.GetBulkFromEpoch([][]byte{testKey0, testKey1}, testEpoch)
	assert.Nil(t, err)

	expected := []data.KeyValuePair{
		{Key: testKey0, Value: testVal0},
		{Key: testKey1, Value: testVal1},
	}
	assert.Equal(t, expected, res)
}

func TestNewFullHistoryPruningStorer_GetBulkFromMultipleEpochs(t *testing.T) {
	t.Parallel()

	args := getDefaultArgs()
	fhArgs := pruning.FullHistoryStorerArgs{
		StorerArgs:               args,
		NumOfOldActivePersisters: 5,
		ColdOpenLimiter:          unlimitedColdOpenLimiter(),
	}
	fhps, _ := pruning.NewFullHistoryPruningStorer(fhArgs)
	testVal0, testVal1 := []byte("value0"), []byte("value1")
	testKey0, testKey1 := []byte("key0"), []byte("key1")
	testEpoch := uint32(7)

	_ = fhps.PutInEpoch(testKey0, testVal0, testEpoch+1)
	_ = fhps.PutInEpoch(testKey1, testVal1, testEpoch+1)

	// clean cache
	fhps.ClearCache()

	res, err := fhps.GetBulkFromEpoch([][]byte{testKey0, testKey1}, testEpoch)
	assert.Nil(t, err)

	expected := []data.KeyValuePair{
		{Key: testKey0, Value: testVal0},
		{Key: testKey1, Value: testVal1},
	}
	assert.Equal(t, expected, res)

}

func TestNewFullHistoryPruningStorer_GetBulkFromEpochShouldNotLoadFromCache(t *testing.T) {
	t.Parallel()

	args := getDefaultArgs()
	fhArgs := pruning.FullHistoryStorerArgs{
		StorerArgs:               args,
		NumOfOldActivePersisters: 5,
		ColdOpenLimiter:          unlimitedColdOpenLimiter(),
	}
	fhps, _ := pruning.NewFullHistoryPruningStorer(fhArgs)
	testVal0, testVal1 := []byte("value0"), []byte("value1")
	testKey0, testKey1 := []byte("key0"), []byte("key1")
	testEpoch := uint32(7)

	_ = fhps.PutInEpoch(testKey0, testVal0, testEpoch)
	_ = fhps.PutInEpoch(testKey1, testVal1, testEpoch)

	fhps.ClearCache()

	res, err := fhps.GetBulkFromEpoch([][]byte{testKey0, testKey1}, testEpoch)
	assert.Nil(t, err)

	expected := []data.KeyValuePair{
		{Key: testKey0, Value: testVal0},
		{Key: testKey1, Value: testVal1},
	}
	assert.Equal(t, expected, res)
}

func TestFullHistoryPruningStorer_IsEpochActive(t *testing.T) {
	t.Parallel()

	args := getDefaultArgs()
	fhArgs := pruning.FullHistoryStorerArgs{
		StorerArgs:               args,
		NumOfOldActivePersisters: 2,
		ColdOpenLimiter:          unlimitedColdOpenLimiter(),
	}
	fhps, _ := pruning.NewFullHistoryPruningStorer(fhArgs)
	testEpoch := uint32(7)
	_ = fhps.ChangeEpochSimple(testEpoch - 2)
	_ = fhps.ChangeEpochSimple(testEpoch - 1)
	_ = fhps.ChangeEpochSimple(testEpoch)

	assert.True(t, fhps.IsEpochActive(testEpoch))
	assert.True(t, fhps.IsEpochActive(testEpoch-1))
	assert.False(t, fhps.IsEpochActive(testEpoch-2))
	assert.False(t, fhps.IsEpochActive(testEpoch-3))
}

func TestNewFullHistoryShardedPruningStorer_ShouldWork(t *testing.T) {
	t.Parallel()
	args := getDefaultArgs()
	fhArgs := pruning.FullHistoryStorerArgs{
		StorerArgs:               args,
		NumOfOldActivePersisters: 5,
		ColdOpenLimiter:          unlimitedColdOpenLimiter(),
	}
	fhps, err := pruning.NewShardedFullHistoryPruningStorer(fhArgs, 2)

	require.Nil(t, err)
	require.NotNil(t, fhps)
}

func TestFullHistoryPruningStorer_Close(t *testing.T) {
	t.Parallel()

	args := getDefaultArgs()
	fhArgs := pruning.FullHistoryStorerArgs{
		StorerArgs:               args,
		NumOfOldActivePersisters: 5,
		ColdOpenLimiter:          unlimitedColdOpenLimiter(),
	}
	fhps, _ := pruning.NewShardedFullHistoryPruningStorer(fhArgs, 2)
	for i := 0; i < 10; i++ {
		_ = fhps.PutInEpoch([]byte("key"), []byte("value"), uint32(i))
	}
	assert.Equal(t, int(fhArgs.NumOfOldActivePersisters), fhps.GetOldEpochsActivePersisters().Len())

	err := fhps.Close()
	assert.Nil(t, err)
	assert.Equal(t, 0, fhps.GetOldEpochsActivePersisters().Len())
}

func TestFullHistoryPruningStorer_ConcurrentOperations(t *testing.T) {
	t.Skip("this test should be run only when troubleshooting pruning storer concurrent operations")

	startTime := time.Now()

	_ = logger.SetLogLevel("*:DEBUG")
	dbName := "db-concurrent-test"
	testDir := t.TempDir()

	fmt.Println(testDir)
	args := getDefaultArgs()
	persisterFactory, err := factory.NewPersisterFactory(config.DBConfig{
		FilePath:          filepath.Join(testDir, dbName),
		Type:              "LvlDBSerial",
		MaxBatchSize:      100,
		MaxOpenFiles:      10,
		BatchDelaySeconds: 2,
	})
	require.Nil(t, err)
	args.PersisterFactory = persisterFactory

	args.PathManager, err = pathmanager.NewPathManager(testDir+"/epoch_[E]/shard_[S]/[I]", "shard_[S]/[I]", "db")
	require.NoError(t, err)
	fhArgs := pruning.FullHistoryStorerArgs{
		StorerArgs:               args,
		NumOfOldActivePersisters: 2,
		ColdOpenLimiter:          unlimitedColdOpenLimiter(),
	}

	fhps, _ := pruning.NewFullHistoryPruningStorer(fhArgs)
	require.NotNil(t, fhps)

	defer func() {
		_ = fhps.Close()
	}()

	rnd := random.ConcurrentSafeIntRandomizer{}
	numOperations := 5000
	wg := sync.WaitGroup{}
	wg.Add(numOperations)

	mut := sync.Mutex{}
	currentEpoch := 0
	chanChangeEpoch := make(chan struct{}, 10000)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func(ctx context.Context) {
		for {
			select {
			case <-chanChangeEpoch:
				buff := make([]byte, 1)
				_, _ = rand.Read(buff)
				mut.Lock()
				if buff[0] > 200 && currentEpoch > 0 {
					currentEpoch--
				} else {
					currentEpoch++
				}
				newEpoch := currentEpoch
				mut.Unlock()

				_ = fhps.ChangeEpochSimple(uint32(newEpoch))
				log.Debug("called ChangeEpochSimple", "epoch", newEpoch)
				wg.Done()
			case <-ctx.Done():
				return
			}
		}
	}(ctx)

	for idx := 0; idx < numOperations; idx++ {
		if idx%6 != 0 {
			chanChangeEpoch <- struct{}{}
			continue
		}

		go func(index int) {
			time.Sleep(time.Duration(index) * 1 * time.Millisecond)
			switch index % 6 {
			case 1:
				_, _ = fhps.GetFromEpoch([]byte("key"), uint32(index-1))
			case 2:
				_ = fhps.Put([]byte("key"), []byte("value"))
			case 3:
				_, _ = fhps.Get([]byte("key"))
			case 4:
				_, _ = fhps.GetFromEpoch([]byte("key"), uint32(rnd.Intn(100)))
			case 5:
				_, _ = fhps.GetBulkFromEpoch([][]byte{[]byte("key")}, uint32(rnd.Intn(100)))
			}
			wg.Done()
		}(idx)
	}

	wg.Wait()

	log.Info("test done")

	elapsedTime := time.Since(startTime)
	// if the "resource temporary unavailable" occurs, this test will take longer than this to execute
	require.True(t, elapsedTime < 100*time.Second)
}

func TestFullHistoryPruningStorer_IsInterfaceNil(t *testing.T) {
	t.Parallel()

	var fhps *pruning.FullHistoryPruningStorer
	require.True(t, fhps.IsInterfaceNil())

	args := getDefaultArgs()
	fhArgs := pruning.FullHistoryStorerArgs{
		StorerArgs:               args,
		NumOfOldActivePersisters: 10,
		ColdOpenLimiter:          unlimitedColdOpenLimiter(),
	}
	fhps, _ = pruning.NewFullHistoryPruningStorer(fhArgs)
	require.False(t, fhps.IsInterfaceNil())
}

func TestFullHistoryPruningStorer_changeEpochClosesOldDbs(t *testing.T) {
	t.Parallel()

	shouldCleanCalled := false
	args := getDefaultArgs()
	fhArgs := pruning.FullHistoryStorerArgs{
		StorerArgs:               args,
		NumOfOldActivePersisters: 2,
		ColdOpenLimiter:          unlimitedColdOpenLimiter(),
	}
	fhArgs.OldDataCleanerProvider = &testscommon.OldDataCleanerProviderStub{
		ShouldCleanCalled: func() bool {
			shouldCleanCalled = true
			return true
		},
	}
	fhps, err := pruning.NewFullHistoryPruningStorer(fhArgs)
	require.Nil(t, err)

	numEpochsChanged := 10
	startEpoch := uint32(0)
	for i := 0; i < numEpochsChanged; i++ {
		startEpoch++
		key := []byte(fmt.Sprintf("key-%d", i))
		_, _ = fhps.GetFromEpoch(key, startEpoch)
		err = fhps.ChangeEpochSimple(startEpoch)
		require.Nil(t, err)
	}
	require.True(t, shouldCleanCalled)
}

func TestFullHistoryPruningStorer_ReadPathShouldNotCreatePersisters(t *testing.T) {
	t.Parallel()

	createArgs := func(t *testing.T) (pruning.FullHistoryStorerArgs, *[]string, *[]string) {
		createdPaths := make([]string, 0)
		existsCheckedPaths := make([]string, 0)
		mutPaths := sync.Mutex{}

		args := getDefaultArgs()
		persistersMap := make(map[string]storage.Persister)
		args.PersisterFactory = &mock.PersisterFactoryStub{
			CreateCalled: func(path string) (storage.Persister, error) {
				mutPaths.Lock()
				defer mutPaths.Unlock()

				persister, exists := persistersMap[path]
				if !exists {
					persister = database.NewMemDB()
					persistersMap[path] = persister
					createdPaths = append(createdPaths, path)
				}

				return persister, nil
			},
			PersisterExistsCalled: func(path string) (bool, error) {
				mutPaths.Lock()
				defer mutPaths.Unlock()

				existsCheckedPaths = append(existsCheckedPaths, path)
				_, exists := persistersMap[path]

				return exists, nil
			},
		}

		return pruning.FullHistoryStorerArgs{
			StorerArgs:               args,
			NumOfOldActivePersisters: 5,
			ColdOpenLimiter:          unlimitedColdOpenLimiter(),
		}, &createdPaths, &existsCheckedPaths
	}

	t.Run("GetFromEpoch on a future epoch should not touch the persister factory", func(t *testing.T) {
		t.Parallel()

		fhArgs, createdPaths, existsCheckedPaths := createArgs(t)
		fhps, err := pruning.NewFullHistoryPruningStorer(fhArgs)
		require.Nil(t, err)

		numCreatedOnInit := len(*createdPaths)
		numPersistersOnInit := len(fhps.GetPersistersEpochs())

		for epoch := uint32(1000); epoch < 1010; epoch++ {
			value, errGet := fhps.GetFromEpoch([]byte("key"), epoch)
			require.Nil(t, value)
			require.True(t, errors.Is(errGet, storage.ErrPersisterNotFoundForEpoch))
		}

		assert.Equal(t, numCreatedOnInit, len(*createdPaths))
		assert.Empty(t, *existsCheckedPaths)
		assert.Equal(t, numPersistersOnInit, len(fhps.GetPersistersEpochs()))
		assert.Equal(t, 0, fhps.GetOldEpochsActivePersisters().Len())
	})
	t.Run("GetBulkFromEpoch on a future epoch should not create persisters", func(t *testing.T) {
		t.Parallel()

		fhArgs, createdPaths, _ := createArgs(t)
		fhps, err := pruning.NewFullHistoryPruningStorer(fhArgs)
		require.Nil(t, err)

		numCreatedOnInit := len(*createdPaths)
		numPersistersOnInit := len(fhps.GetPersistersEpochs())

		res, err := fhps.GetBulkFromEpoch([][]byte{[]byte("key")}, 1000)
		require.Nil(t, res)
		require.True(t, errors.Is(err, storage.ErrPersisterNotFoundForEpoch))

		assert.Equal(t, numCreatedOnInit, len(*createdPaths))
		assert.Equal(t, numPersistersOnInit, len(fhps.GetPersistersEpochs()))
	})
	t.Run("GetFromEpoch on an old, never stored epoch should not create persisters", func(t *testing.T) {
		t.Parallel()

		fhArgs, createdPaths, existsCheckedPaths := createArgs(t)
		// make epoch 20 the current one, so that the older epochs are not rejected as future epochs
		fhArgs.StorerArgs.EpochsData.StartingEpoch = 20
		fhArgs.StorerArgs.EpochsData.NumOfEpochsToKeep = 3
		fhArgs.StorerArgs.EpochsData.NumOfActivePersisters = 2
		fhArgs.StorerArgs.PersistersTracker = pruning.NewPersistersTracker(fhArgs.StorerArgs.EpochsData)

		fhps, err := pruning.NewFullHistoryPruningStorer(fhArgs)
		require.Nil(t, err)

		numCreatedOnInit := len(*createdPaths)
		numPersistersOnInit := len(fhps.GetPersistersEpochs())

		value, err := fhps.GetFromEpoch([]byte("key"), 5)
		require.Nil(t, value)
		require.True(t, errors.Is(err, storage.ErrPersisterNotFoundForEpoch))

		assert.Equal(t, numCreatedOnInit, len(*createdPaths))
		assert.NotEmpty(t, *existsCheckedPaths)
		assert.Equal(t, numPersistersOnInit, len(fhps.GetPersistersEpochs()))
	})
	t.Run("GetFromEpoch on a registered epoch should reuse it", func(t *testing.T) {
		t.Parallel()

		fhArgs, createdPaths, _ := createArgs(t)
		fhps, err := pruning.NewFullHistoryPruningStorer(fhArgs)
		require.Nil(t, err)

		testKey, testVal := []byte("key"), []byte("value")
		// the write path creates the persister, as it is driven by the node's own epoch
		require.Nil(t, fhps.PutInEpoch(testKey, testVal, 1))

		numCreatedAfterPut := len(*createdPaths)

		res, err := fhps.GetFromEpoch(testKey, 1)
		require.Nil(t, err)
		assert.Equal(t, testVal, res)
		assert.Equal(t, numCreatedAfterPut, len(*createdPaths))
	})
}

func TestFullHistoryPruningStorer_ReadProbeFailureAndFallback(t *testing.T) {
	t.Parallel()

	probeErr := &os.PathError{Op: "stat", Path: "not found/epoch", Err: os.ErrPermission}
	for _, testCase := range []struct {
		name           string
		firstErr       error
		fallbackErr    error
		fallbackExists bool
		fallbackData   bool
		wantErr        error
	}{
		{name: "both absent", wantErr: storage.ErrPersisterNotFoundForEpoch},
		{name: "probe failure then absence", firstErr: probeErr, wantErr: probeErr},
		{name: "absence then probe failure", fallbackErr: probeErr, wantErr: probeErr},
		{name: "both probes fail", firstErr: probeErr, fallbackErr: probeErr, wantErr: probeErr},
		{name: "probe failure then empty database", firstErr: probeErr, fallbackExists: true, wantErr: probeErr},
		{name: "probe failure then data", firstErr: probeErr, fallbackExists: true, fallbackData: true},
		{name: "absence then data", fallbackExists: true, fallbackData: true},
	} {
		for _, bulk := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/bulk=%v", testCase.name, bulk), func(t *testing.T) {
				args := getDefaultArgs()
				args.EpochsData.StartingEpoch = 20
				args.PersistersTracker = pruning.NewPersistersTracker(args.EpochsData)
				args.PathManager = &testscommon.PathManagerStub{
					PathForEpochCalled: func(_ string, epoch uint32, _ string) string {
						return fmt.Sprint(epoch)
					},
				}
				opened := make([]string, 0)
				args.PersisterFactory = &mock.PersisterFactoryStub{
					PersisterExistsCalled: func(path string) (bool, error) {
						if path == "5" {
							return false, testCase.firstErr
						}
						require.Equal(t, "6", path)
						return testCase.fallbackExists, testCase.fallbackErr
					},
					CreateCalled: func(path string) (storage.Persister, error) {
						opened = append(opened, path)
						db := database.NewMemDB()
						if path == "6" && testCase.fallbackData {
							require.NoError(t, db.Put([]byte("key"), []byte("value")))
						}
						return db, nil
					},
				}
				fhps, err := pruning.NewFullHistoryPruningStorer(pruning.FullHistoryStorerArgs{
					StorerArgs: args, NumOfOldActivePersisters: 2, ColdOpenLimiter: unlimitedColdOpenLimiter(),
				})
				require.NoError(t, err)
				t.Cleanup(func() { require.NoError(t, fhps.Close()) })
				opened = nil
				var value []byte
				if bulk {
					var values []data.KeyValuePair
					values, err = fhps.GetBulkFromEpoch([][]byte{[]byte("key")}, 5)
					if len(values) > 0 {
						require.Len(t, values, 1)
						value = values[0].Value
					}
				} else {
					value, err = fhps.GetFromEpoch([]byte("key"), 5)
				}
				wantErr := testCase.wantErr
				// a bulk read does not let the next epoch hide a real error, as it could return a partial result
				isProbeErrorKept := bulk && testCase.firstErr != nil && testCase.fallbackExists
				if isProbeErrorKept {
					wantErr = probeErr
				}
				if wantErr != nil {
					require.ErrorIs(t, err, wantErr)
					require.Nil(t, value)
					if errors.Is(wantErr, probeErr) {
						require.ErrorIs(t, err, storage.ErrPersisterAccess)
						require.False(t, storage.IsNotFoundInStorageErr(err))
					}
				} else {
					require.NoError(t, err)
					require.Equal(t, []byte("value"), value)
				}
				if testCase.fallbackExists && testCase.fallbackErr == nil && !isProbeErrorKept {
					require.Equal(t, []string{"6"}, opened)
				} else {
					require.Empty(t, opened)
				}
			})
		}
	}
}

func TestFullHistoryPruningStorer_ReadOpenFailure(t *testing.T) {
	t.Parallel()

	args := getDefaultArgs()
	args.EpochsData.StartingEpoch = 20
	args.PersistersTracker = pruning.NewPersistersTracker(args.EpochsData)
	args.PathManager = &testscommon.PathManagerStub{
		PathForEpochCalled: func(_ string, epoch uint32, _ string) string { return fmt.Sprint(epoch) },
	}
	probeCalls, openCalls := 0, 0
	args.PersisterFactory = &mock.PersisterFactoryStub{
		PersisterExistsCalled: func(path string) (bool, error) {
			if path != "5" {
				return false, nil
			}
			probeCalls++
			return true, nil
		},
		CreateCalled: func(path string) (storage.Persister, error) {
			if path == "5" {
				openCalls++
				return nil, os.ErrPermission
			}
			return database.NewMemDB(), nil
		},
	}
	fhps, err := pruning.NewFullHistoryPruningStorer(pruning.FullHistoryStorerArgs{
		StorerArgs: args, NumOfOldActivePersisters: 2, ColdOpenLimiter: unlimitedColdOpenLimiter(),
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, fhps.Close()) })
	before := fhps.GetPersistersEpochs()
	value, err := fhps.GetFromEpoch([]byte("key"), 5)
	require.Nil(t, value)
	require.ErrorIs(t, err, os.ErrPermission)
	require.ErrorIs(t, err, storage.ErrPersisterAccess)
	require.Equal(t, 1, probeCalls)
	require.Equal(t, 1, openCalls)
	require.Equal(t, before, fhps.GetPersistersEpochs())
	require.Zero(t, fhps.GetOldEpochsActivePersisters().Len())
}

func TestFullHistoryPruningStorer_ReadColdDatabase(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	args := getDefaultArgs()
	args.EpochsData.StartingEpoch = 20
	args.PersistersTracker = pruning.NewPersistersTracker(args.EpochsData)
	args.PathManager = &testscommon.PathManagerStub{
		PathForEpochCalled: func(_ string, epoch uint32, _ string) string {
			return filepath.Join(dir, fmt.Sprint(epoch))
		},
	}
	pf, err := factory.NewPersisterFactory(config.DBConfig{
		Type: "LvlDBSerial", MaxBatchSize: 10, MaxOpenFiles: 10, BatchDelaySeconds: 1,
	})
	require.NoError(t, err)
	args.PersisterFactory = pf
	db, err := pf.Create(filepath.Join(dir, "5"))
	require.NoError(t, err)
	require.NoError(t, db.Put([]byte("key"), []byte("value")))
	require.NoError(t, db.Close())

	fhps, err := pruning.NewFullHistoryPruningStorer(pruning.FullHistoryStorerArgs{
		StorerArgs: args, NumOfOldActivePersisters: 2, ColdOpenLimiter: unlimitedColdOpenLimiter(),
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, fhps.Close()) })
	require.NotContains(t, fhps.GetPersistersEpochs(), uint32(5))
	require.Zero(t, fhps.GetOldEpochsActivePersisters().Len())
	value, err := fhps.GetFromEpoch([]byte("key"), 5)
	require.NoError(t, err)
	require.Equal(t, []byte("value"), value)
	require.NotContains(t, fhps.GetPersistersEpochs(), uint32(5), "an old epoch is held privately by the pool")
	require.True(t, fhps.GetOldEpochsActivePersisters().Has([]byte("5")))
	_, err = os.Stat(filepath.Join(dir, "6"))
	require.True(t, os.IsNotExist(err))
}

type closableTestPersister struct {
	storage.Persister
	isClosed  atomic.Bool
	getFailed error
	onClose   func()
}

func (p *closableTestPersister) Get(key []byte) ([]byte, error) {
	if p.isClosed.Load() {
		return nil, storage.ErrDBIsClosed
	}
	if p.getFailed != nil {
		return nil, p.getFailed
	}

	return p.Persister.Get(key)
}

func (p *closableTestPersister) Close() error {
	if !p.isClosed.Swap(true) && p.onClose != nil {
		p.onClose()
	}
	return nil
}

// oldEpochsTestSetup emulates the database lock: a path can be opened by a single handle at a time
type oldEpochsTestSetup struct {
	mut                sync.Mutex
	dbs                map[string]storage.Persister
	openPaths          map[string]bool
	onCreate           func(path string)
	onClose            func(path string)
	getFailure         error
	epochStartHandlers []epochStart.ActionHandler
}

func (s *oldEpochsTestSetup) isPathOpen(path string) bool {
	s.mut.Lock()
	defer s.mut.Unlock()

	return s.openPaths[path]
}

func (s *oldEpochsTestSetup) numOpenPaths() int {
	s.mut.Lock()
	defer s.mut.Unlock()

	return len(s.openPaths)
}

func (s *oldEpochsTestSetup) setOnCreate(hook func(path string)) {
	s.mut.Lock()
	defer s.mut.Unlock()

	s.onCreate = hook
}

// setOnClose sets a hook called while the closed path is still open
func (s *oldEpochsTestSetup) setOnClose(hook func(path string)) {
	s.mut.Lock()
	defer s.mut.Unlock()

	s.onClose = hook
}

// notifyEpochStart runs the epoch start handlers registered by the storer, as the epoch start notifier does
func (s *oldEpochsTestSetup) notifyEpochStart(epoch uint32) {
	s.mut.Lock()
	handlers := s.epochStartHandlers
	s.mut.Unlock()

	for _, handler := range handlers {
		handler.EpochStartAction(&block.Header{Epoch: epoch})
	}
}

func (s *oldEpochsTestSetup) newArgs(numOld uint32, limiter pruning.ColdOpenLimiter) pruning.FullHistoryStorerArgs {
	s.dbs = make(map[string]storage.Persister)
	s.openPaths = make(map[string]bool)
	args := getDefaultArgs()
	args.EpochsData.StartingEpoch = 20
	args.PersistersTracker = pruning.NewPersistersTracker(args.EpochsData)
	args.PathManager = &testscommon.PathManagerStub{
		PathForEpochCalled: func(_ string, epoch uint32, _ string) string { return fmt.Sprint(epoch) },
	}
	args.Notifier = &mock.EpochStartNotifierStub{
		RegisterHandlerCalled: func(handler epochStart.ActionHandler) {
			s.mut.Lock()
			s.epochStartHandlers = append(s.epochStartHandlers, handler)
			s.mut.Unlock()
		},
	}
	args.PersisterFactory = &mock.PersisterFactoryStub{
		PersisterExistsCalled: func(path string) (bool, error) { return true, nil },
		CreateCalled:          s.create,
	}

	return pruning.FullHistoryStorerArgs{StorerArgs: args, NumOfOldActivePersisters: numOld, ColdOpenLimiter: limiter}
}

func (s *oldEpochsTestSetup) create(path string) (storage.Persister, error) {
	s.mut.Lock()
	onCreate := s.onCreate
	s.mut.Unlock()
	if onCreate != nil {
		onCreate(path)
	}

	s.mut.Lock()
	defer s.mut.Unlock()
	if s.openPaths[path] {
		return nil, fmt.Errorf("path %s is already open", path)
	}
	db, ok := s.dbs[path]
	if !ok {
		db = database.NewMemDB()
		s.dbs[path] = db
	}
	s.openPaths[path] = true
	onClose := func() {
		s.mut.Lock()
		hook := s.onClose
		s.mut.Unlock()
		if hook != nil {
			hook(path)
		}

		s.mut.Lock()
		delete(s.openPaths, path)
		s.mut.Unlock()
	}

	return &closableTestPersister{Persister: db, getFailed: s.getFailure, onClose: onClose}, nil
}

func (s *oldEpochsTestSetup) newStorer(t *testing.T, numOld uint32, limiter pruning.ColdOpenLimiter) *pruning.FullHistoryPruningStorer {
	fhps, err := pruning.NewFullHistoryPruningStorer(s.newArgs(numOld, limiter))
	require.NoError(t, err)
	t.Cleanup(func() { _ = fhps.Close() })

	return fhps
}

func TestFullHistoryPruningStorer_ConcurrentReadsOnMoreEpochsThanHeldNeverSeeClosedDatabases(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorer(t, 1, unlimitedColdOpenLimiter())
	for epoch := uint32(1); epoch <= 3; epoch++ {
		require.NoError(t, fhps.PutInEpoch([]byte(fmt.Sprint("key", epoch)), []byte("value"), epoch))
	}
	fhps.ClearCache()

	wg := sync.WaitGroup{}
	for epoch := uint32(1); epoch <= 3; epoch++ {
		wg.Add(1)
		go func(epoch uint32) {
			defer wg.Done()
			key := []byte(fmt.Sprint("key", epoch))
			for i := 0; i < 200; i++ {
				value, err := fhps.GetFromEpoch(key, epoch)
				assert.NoError(t, err)
				assert.Equal(t, []byte("value"), value)

				values, err := fhps.GetBulkFromEpoch([][]byte{key}, epoch)
				assert.NoError(t, err)
				assert.Len(t, values, 1)
			}
		}(epoch)
	}
	wg.Wait()
}

func TestFullHistoryPruningStorer_SlowOldEpochOpenDoesNotBlockCurrentEpoch(t *testing.T) {
	t.Parallel()

	opening := make(chan struct{})
	unblock := make(chan struct{})
	setup := &oldEpochsTestSetup{}
	setup.onCreate = func(path string) {
		if path == "5" {
			close(opening)
			<-unblock
		}
	}
	fhps := setup.newStorer(t, 2, unlimitedColdOpenLimiter())

	readDone := make(chan struct{})
	go func() {
		_, _ = fhps.GetFromEpoch([]byte("key"), 5)
		close(readDone)
	}()
	<-opening

	writeDone := make(chan error)
	go func() {
		errPut := fhps.Put([]byte("current"), []byte("value"))
		fhps.ClearCache()
		_, errGet := fhps.Get([]byte("current"))
		writeDone <- errors.Join(errPut, errGet)
	}()

	select {
	case err := <-writeDone:
		require.NoError(t, err)
	case <-time.After(time.Second):
		require.Fail(t, "current epoch put/get blocked by an old epoch open")
	}

	close(unblock)
	<-readDone
}

func TestFullHistoryPruningStorer_ColdOpenLimitAppliesToReadsOnly(t *testing.T) {
	t.Parallel()

	limiter, _ := pruning.NewColdOpenLimiter(1, 0.001, 1)
	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorer(t, 1, limiter)
	require.NoError(t, fhps.PutInEpoch([]byte("key"), []byte("value"), 3), "the write path is not limited")
	require.NoError(t, fhps.PutInEpoch([]byte("other"), []byte("value"), 9), "the write path is not limited")
	fhps.ClearCache()

	value, err := fhps.GetFromEpoch([]byte("key"), 3)
	require.NoError(t, err)
	require.Equal(t, []byte("value"), value)

	_, err = fhps.GetFromEpoch([]byte("key"), 7)
	require.ErrorIs(t, err, storage.ErrTooManyColdOpens)
	require.False(t, storage.IsNotFoundInStorageErr(err))

	value, err = fhps.GetFromEpoch([]byte("key"), 3)
	require.NoError(t, err, "an open epoch is not a cold open")
	require.Equal(t, []byte("value"), value)
}

func TestFullHistoryPruningStorer_GetBulkFromEpochReturnsStorageErrors(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{getFailure: errors.New("disk failure")}
	fhps := setup.newStorer(t, 2, unlimitedColdOpenLimiter())

	values, err := fhps.GetBulkFromEpoch([][]byte{[]byte("key")}, 3)
	require.Nil(t, values)
	require.ErrorContains(t, err, "disk failure")
}

func TestNewFullHistoryPruningStorer_NilColdOpenLimiterShouldErr(t *testing.T) {
	t.Parallel()

	fhps, err := pruning.NewFullHistoryPruningStorer(pruning.FullHistoryStorerArgs{
		StorerArgs:               getDefaultArgs(),
		NumOfOldActivePersisters: 1,
	})
	require.Nil(t, fhps)
	require.Equal(t, storage.ErrNilColdOpenLimiter, err)
}

func TestFullHistoryPruningStorer_EvictedPersisterIsClosedByItsLastReader(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorer(t, 1, unlimitedColdOpenLimiter())
	require.NoError(t, fhps.PutInEpoch([]byte("key"), []byte("value"), 3))
	fhps.ClearCache()

	leased, release, err := fhps.GetPersisterForRead(3)
	require.NoError(t, err)

	_, _ = fhps.GetFromEpoch([]byte("key"), 7)
	require.False(t, fhps.GetOldEpochsActivePersisters().Has([]byte("3")), "epoch 3 must be evicted")
	require.False(t, leased.(*closableTestPersister).isClosed.Load(), "a leased persister must not be closed")
	value, err := leased.Get([]byte("key"))
	require.NoError(t, err)
	require.Equal(t, []byte("value"), value)

	release()
	require.True(t, leased.(*closableTestPersister).isClosed.Load())

	value, err = fhps.GetFromEpoch([]byte("key"), 3)
	require.NoError(t, err, "the epoch is reopened on the next read")
	require.Equal(t, []byte("value"), value)
}

func TestFullHistoryPruningStorer_OpenFindsPersisterOwnedByPruningStorer(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorer(t, 1, unlimitedColdOpenLimiter())
	require.NoError(t, fhps.Put([]byte("key"), []byte("value")))

	// the epoch became active between the ownership check and the open
	require.NoError(t, fhps.TakeOpenerRole(20))
	persister, release, err := fhps.OpenOldEpochPersister(20)
	require.NoError(t, err)
	value, err := persister.Get([]byte("key"))
	require.NoError(t, err)
	require.Equal(t, []byte("value"), value)
	release()

	require.Equal(t, 0, fhps.GetOldEpochsActivePersisters().Len(), "an active persister must not be pooled")
	require.False(t, fhps.GetOldEpochsActivePersisters().IsOpening(20), "the opener role must be released")
	require.False(t, persister.(*closableTestPersister).isClosed.Load())
}

func TestFullHistoryPruningStorer_ReadAfterCloseShouldErr(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorer(t, 1, unlimitedColdOpenLimiter())
	require.NoError(t, fhps.Close())

	_, _, err := fhps.GetPersisterForRead(3)
	require.ErrorIs(t, err, storage.ErrDBIsClosed)
}

func TestFullHistoryPruningStorer_EvictingPooledEpochThatBecameActiveKeepsItOpen(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorer(t, 1, unlimitedColdOpenLimiter())
	require.NoError(t, fhps.PutInEpoch([]byte("key"), []byte("value"), 22))
	fhps.ClearCache()

	_, err := fhps.GetFromEpoch([]byte("key"), 22)
	require.NoError(t, err)
	require.True(t, fhps.GetOldEpochsActivePersisters().Has([]byte("22")))

	require.NoError(t, fhps.ChangeEpochSimple(21))
	require.NoError(t, fhps.ChangeEpochSimple(22))
	require.True(t, fhps.IsEpochActive(22))

	// evicts the pooled epoch 22, which is now active
	_, _ = fhps.GetFromEpoch([]byte("key"), 5)
	require.False(t, fhps.GetOldEpochsActivePersisters().Has([]byte("22")))

	require.NoError(t, fhps.Put([]byte("current"), []byte("value")))
	fhps.ClearCache()
	value, err := fhps.Get([]byte("current"))
	require.NoError(t, err, "the active persister must stay open")
	require.Equal(t, []byte("value"), value)
}

func TestFullHistoryPruningStorer_ColdOpensDoNotStallCurrentEpochWhileAnotherOneCompletes(t *testing.T) {
	t.Parallel()

	opening := make(chan struct{})
	unblock := make(chan struct{})
	setup := &oldEpochsTestSetup{}
	setup.onCreate = func(path string) {
		if path == "5" {
			close(opening)
			<-unblock
		}
	}
	fhps := setup.newStorer(t, 4, unlimitedColdOpenLimiter())

	slowReadDone := make(chan struct{})
	go func() {
		_, _ = fhps.GetFromEpoch([]byte("key"), 5)
		close(slowReadDone)
	}()
	<-opening
	defer func() {
		close(unblock)
		<-slowReadDone
	}()

	// a second open of an epoch never loaded must not queue a writer behind the slow one
	_, _ = fhps.GetFromEpoch([]byte("key"), 9)

	putDone := make(chan error)
	go func() {
		putDone <- fhps.Put([]byte("current"), []byte("value"))
	}()
	select {
	case err := <-putDone:
		require.NoError(t, err)
	case <-time.After(time.Second):
		require.Fail(t, "current epoch put blocked by an old epoch open")
	}
}

func TestFullHistoryPruningStorer_CloseClosesOldEpochPersisters(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorer(t, 2, unlimitedColdOpenLimiter())
	require.NoError(t, fhps.PutInEpoch([]byte("key"), []byte("value"), 5))
	require.NoError(t, fhps.PutInEpoch([]byte("key"), []byte("value"), 6))
	require.Equal(t, 2, fhps.GetOldEpochsActivePersisters().Len())

	require.NoError(t, fhps.Close())
	require.Zero(t, setup.numOpenPaths())
}

func TestFullHistoryPruningStorer_EpochAboveTheNewestIsSharedWithTheEpochChange(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorer(t, 2, unlimitedColdOpenLimiter())
	require.NoError(t, fhps.PutInEpoch([]byte("key"), []byte("value"), 22))
	require.Contains(t, fhps.GetPersistersEpochs(), uint32(22))

	require.NoError(t, fhps.ChangeEpochSimple(21))
	require.NoError(t, fhps.ChangeEpochSimple(22), "the epoch change must reuse the persister, not open the path again")
	fhps.ClearCache()
	value, err := fhps.Get([]byte("key"))
	require.NoError(t, err)
	require.Equal(t, []byte("value"), value)
}

type switchableColdOpenLimiter struct {
	refuse atomic.Bool
}

func (l *switchableColdOpenLimiter) TryAcquire() bool {
	return !l.refuse.Load()
}

func (l *switchableColdOpenLimiter) Release() {
}

func (l *switchableColdOpenLimiter) IsInterfaceNil() bool {
	return l == nil
}

func (s *oldEpochsTestSetup) setPathOpen(path string, isOpen bool) {
	s.mut.Lock()
	defer s.mut.Unlock()

	if isOpen {
		s.openPaths[path] = true
		return
	}
	delete(s.openPaths, path)
}

func TestFullHistoryPruningStorer_FailedReopenOfEpochClosedByEpochChangeCanBeRetried(t *testing.T) {
	t.Parallel()

	limiter := &switchableColdOpenLimiter{}
	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorerWithClosedKnownEpoch(t, 2, limiter)

	limiter.refuse.Store(true)
	_, err := fhps.GetFromEpoch([]byte("key"), 20)
	require.ErrorIs(t, err, storage.ErrTooManyColdOpens)
	limiter.refuse.Store(false)

	setup.setPathOpen("20", true)
	_, err = fhps.GetFromEpoch([]byte("key"), 20)
	require.ErrorIs(t, err, storage.ErrPersisterAccess)
	setup.setPathOpen("20", false)

	value, err := fhps.GetFromEpoch([]byte("key"), 20)
	require.NoError(t, err)
	require.Equal(t, []byte("value"), value)
}

func TestFullHistoryPruningStorer_ConcurrentReadsOfColdEpochOpenItOnce(t *testing.T) {
	t.Parallel()

	opening := make(chan struct{})
	unblock := make(chan struct{})
	numCreates := &atomic.Int32{}
	setup := &oldEpochsTestSetup{}
	setup.onCreate = func(path string) {
		if path != "5" {
			return
		}
		if numCreates.Add(1) == 1 {
			close(opening)
			<-unblock
		}
	}
	fhps := setup.newStorer(t, 2, unlimitedColdOpenLimiter())

	errs := make(chan error, 2)
	read := func() {
		_, err := fhps.GetFromEpoch([]byte("key"), 5)
		errs <- err
	}
	go read()
	<-opening
	go read()
	// lets the second read reach the wait for the open in progress
	time.Sleep(100 * time.Millisecond)
	close(unblock)

	for i := 0; i < 2; i++ {
		err := <-errs
		require.True(t, storage.IsNotFoundInStorageErr(err), err)
	}
	require.Equal(t, int32(1), numCreates.Load())
}

func TestFullHistoryPruningStorer_FailedCreateOfEpochAboveTheNewestIsNotShared(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorer(t, 2, unlimitedColdOpenLimiter())

	setup.setPathOpen("22", true)
	require.Error(t, fhps.PutInEpoch([]byte("key"), []byte("value"), 22))
	require.NotContains(t, fhps.GetPersistersEpochs(), uint32(22))
	setup.setPathOpen("22", false)

	require.NoError(t, fhps.PutInEpoch([]byte("key"), []byte("value"), 22))
	require.NoError(t, fhps.ChangeEpochSimple(21))
	require.NoError(t, fhps.ChangeEpochSimple(22))
	fhps.ClearCache()
	value, err := fhps.Get([]byte("key"))
	require.NoError(t, err)
	require.Equal(t, []byte("value"), value)
}

// newStorerWithClosedKnownEpoch returns a storer where epoch 20 holds "key" and is closed in the pruning storer's map
func (s *oldEpochsTestSetup) newStorerWithClosedKnownEpoch(t *testing.T, numOld uint32, limiter pruning.ColdOpenLimiter) *pruning.FullHistoryPruningStorer {
	fhps := s.newStorer(t, numOld, limiter)
	require.NoError(t, fhps.Put([]byte("key"), []byte("value")))
	require.NoError(t, fhps.ChangeEpochSimple(21))
	require.NoError(t, fhps.ChangeEpochSimple(22))
	require.Contains(t, fhps.GetPersistersEpochs(), uint32(20))
	require.False(t, fhps.IsEpochActive(20))
	fhps.ClearCache()

	return fhps
}

func (s *oldEpochsTestSetup) newStorerWithClosedKnownEpochAndNoColdOpensLeft(t *testing.T) *pruning.FullHistoryPruningStorer {
	limiter, err := pruning.NewColdOpenLimiter(1, 0.001, 1)
	require.NoError(t, err)
	require.True(t, limiter.TryAcquire())

	return s.newStorerWithClosedKnownEpoch(t, 2, limiter)
}

func requireDoneInTime(t *testing.T, done <-chan struct{}, message string) {
	t.Helper()

	select {
	case <-done:
	case <-time.After(time.Second):
		require.Fail(t, message)
	}
}

func TestFullHistoryPruningStorer_ReopenOfKnownEpochDoesNotStallCurrentEpochBehindAWriter(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorerWithClosedKnownEpoch(t, 2, unlimitedColdOpenLimiter())

	opening := make(chan struct{})
	unblock := make(chan struct{})
	setup.setOnCreate(func(path string) {
		if path == "20" {
			close(opening)
			<-unblock
		}
	})
	readDone := make(chan struct{})
	go func() {
		_, _ = fhps.GetFromEpoch([]byte("key"), 20)
		close(readDone)
	}()
	<-opening
	defer func() {
		close(unblock)
		<-readDone
	}()

	go fhps.SetEpochForPutOperation(22)
	// lets the writer queue on the storer lock
	time.Sleep(100 * time.Millisecond)

	putDone := make(chan struct{})
	go func() {
		assert.NoError(t, fhps.Put([]byte("current"), []byte("value")))
		close(putDone)
	}()
	requireDoneInTime(t, putDone, "current epoch put blocked by the reopen of a known epoch")
}

func TestFullHistoryPruningStorer_PanicDuringOpenReleasesLocksAndOpenerRole(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorerWithClosedKnownEpoch(t, 2, unlimitedColdOpenLimiter())
	setup.setOnCreate(func(path string) {
		if path == "20" {
			panic("create failed")
		}
	})
	require.Panics(t, func() { _, _ = fhps.GetFromEpoch([]byte("key"), 20) })
	setup.setOnCreate(nil)

	done := make(chan struct{})
	go func() {
		defer close(done)
		setup.notifyEpochStart(23)
		value, err := fhps.GetFromEpoch([]byte("key"), 20)
		assert.NoError(t, err)
		assert.Equal(t, []byte("value"), value)
	}()
	requireDoneInTime(t, done, "a panic during an open left a lock or the opener role held")
}

func TestFullHistoryPruningStorer_PanicDuringCloseReleasesLocksAndClosingEntries(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorer(t, 1, unlimitedColdOpenLimiter())
	require.NoError(t, fhps.PutInEpoch([]byte("key"), []byte("value"), 5))
	setup.setOnClose(func(path string) {
		if path == "5" {
			panic("close failed")
		}
	})
	// opening epoch 6 evicts epoch 5
	require.Panics(t, func() { _ = fhps.PutInEpoch([]byte("key"), []byte("value"), 6) })
	setup.setOnClose(nil)

	done := make(chan struct{})
	go func() {
		defer close(done)
		setup.notifyEpochStart(21)
		// the emulated database lock of epoch 5 was not released, so only the return matters
		_, _ = fhps.GetFromEpoch([]byte("key"), 5)
	}()
	requireDoneInTime(t, done, "a panic during a close left a lock or a closing entry held")
}

func TestFullHistoryPruningStorer_CloseWaitsForOpenInProgressAndDoesNotLeakIt(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorer(t, 2, unlimitedColdOpenLimiter())
	opening := make(chan struct{})
	unblock := make(chan struct{})
	setup.setOnCreate(func(path string) {
		if path == "5" {
			close(opening)
			<-unblock
		}
	})
	readDone := make(chan struct{})
	go func() {
		_, _ = fhps.GetFromEpoch([]byte("key"), 5)
		close(readDone)
	}()
	<-opening

	closeDone := make(chan struct{})
	go func() {
		assert.NoError(t, fhps.Close())
		close(closeDone)
	}()
	time.Sleep(100 * time.Millisecond)
	select {
	case <-closeDone:
		require.Fail(t, "Close must wait for the open in progress")
	default:
	}
	close(unblock)
	<-readDone
	<-closeDone

	require.Zero(t, setup.numOpenPaths())
}

func TestFullHistoryPruningStorer_EpochChangeWaitsForReopenOfKnownEpoch(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorerWithClosedKnownEpoch(t, 2, unlimitedColdOpenLimiter())

	numCreates := &atomic.Int32{}
	opening := make(chan struct{})
	unblock := make(chan struct{})
	setup.setOnCreate(func(path string) {
		if path == "20" && numCreates.Add(1) == 1 {
			close(opening)
			<-unblock
		}
	})
	readDone := make(chan struct{})
	go func() {
		value, err := fhps.GetFromEpoch([]byte("key"), 20)
		assert.NoError(t, err)
		assert.Equal(t, []byte("value"), value)
		close(readDone)
	}()
	<-opening

	// epoch 21 makes epoch 20 active again
	changeDone := make(chan struct{})
	go func() {
		setup.notifyEpochStart(21)
		close(changeDone)
	}()
	time.Sleep(100 * time.Millisecond)
	close(unblock)
	<-readDone
	<-changeDone

	require.True(t, fhps.IsEpochActive(20))
	require.Equal(t, int32(1), numCreates.Load(), "the epoch change must reuse the persister opened meanwhile")
}

func TestFullHistoryPruningStorer_EpochChangeWaitsForCloseOfKnownEpoch(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorerWithClosedKnownEpoch(t, 1, unlimitedColdOpenLimiter())
	_, err := fhps.GetFromEpoch([]byte("key"), 20)
	require.NoError(t, err)
	require.True(t, fhps.GetOldEpochsActivePersisters().Has([]byte("20")))

	closing := make(chan struct{})
	unblock := make(chan struct{})
	once := sync.Once{}
	setup.setOnClose(func(path string) {
		if path == "20" {
			once.Do(func() {
				close(closing)
				<-unblock
			})
		}
	})
	evictDone := make(chan struct{})
	go func() {
		_, _ = fhps.GetFromEpoch([]byte("key"), 5)
		close(evictDone)
	}()
	<-closing

	// epoch 21 makes epoch 20 active again
	changeDone := make(chan struct{})
	go func() {
		setup.notifyEpochStart(21)
		close(changeDone)
	}()
	time.Sleep(100 * time.Millisecond)
	close(unblock)
	<-evictDone
	<-changeDone

	require.True(t, fhps.IsEpochActive(20))
	fhps.ClearCache()
	value, err := fhps.GetFromEpoch([]byte("key"), 20)
	require.NoError(t, err, "the epoch made active again must be open")
	require.Equal(t, []byte("value"), value)
}

func TestNewFullHistoryPruningStorer_InvalidArgsShouldNotOpenPersisters(t *testing.T) {
	t.Parallel()

	t.Run("invalid number of old persisters", func(t *testing.T) {
		t.Parallel()

		setup := &oldEpochsTestSetup{}
		args := setup.newArgs(0, unlimitedColdOpenLimiter())
		_, err := pruning.NewFullHistoryPruningStorer(args)
		require.ErrorIs(t, err, storage.ErrInvalidNumberOfOldPersisters)
		require.Zero(t, setup.numOpenPaths())
		require.Empty(t, setup.epochStartHandlers)
	})
	t.Run("nil cold open limiter", func(t *testing.T) {
		t.Parallel()

		setup := &oldEpochsTestSetup{}
		args := setup.newArgs(2, nil)
		_, err := pruning.NewFullHistoryPruningStorer(args)
		require.ErrorIs(t, err, storage.ErrNilColdOpenLimiter)
		require.Zero(t, setup.numOpenPaths())
		require.Empty(t, setup.epochStartHandlers)
	})
}

func TestFullHistoryPruningStorer_PutInEpochWithoutCache(t *testing.T) {
	t.Parallel()

	t.Run("epoch unknown to the pruning storer should error", func(t *testing.T) {
		t.Parallel()

		setup := &oldEpochsTestSetup{}
		fhps := setup.newStorer(t, 2, unlimitedColdOpenLimiter())
		err := fhps.PutInEpochWithoutCache([]byte("key"), []byte("value"), 5)
		require.ErrorContains(t, err, "persister for epoch 5 not found")
		require.Zero(t, fhps.GetOldEpochsActivePersisters().Len())
	})
	t.Run("known epoch outside the active window should be written through the old epochs pool", func(t *testing.T) {
		t.Parallel()

		setup := &oldEpochsTestSetup{}
		fhps := setup.newStorerWithClosedKnownEpoch(t, 2, unlimitedColdOpenLimiter())
		numCreates := &atomic.Int32{}
		setup.setOnCreate(func(path string) {
			if path == "20" {
				numCreates.Add(1)
			}
		})

		require.NoError(t, fhps.PutInEpochWithoutCache([]byte("key1"), []byte("value1"), 20))
		require.NoError(t, fhps.PutInEpochWithoutCache([]byte("key2"), []byte("value2"), 20))
		require.Equal(t, int32(1), numCreates.Load(), "the persister must stay open between writes")
		require.True(t, fhps.GetOldEpochsActivePersisters().Has([]byte("20")))
		_, err := fhps.Get([]byte("key1"))
		require.Error(t, err, "the value must not be cached")

		value, err := fhps.GetFromEpoch([]byte("key2"), 20)
		require.NoError(t, err)
		require.Equal(t, []byte("value2"), value)
	})
	t.Run("known epoch should be reopened regardless of the cold open limits", func(t *testing.T) {
		t.Parallel()

		setup := &oldEpochsTestSetup{}
		fhps := setup.newStorerWithClosedKnownEpochAndNoColdOpensLeft(t)

		require.NoError(t, fhps.PutInEpochWithoutCache([]byte("key"), []byte("value"), 20))
	})
	t.Run("active epoch should work", func(t *testing.T) {
		t.Parallel()

		setup := &oldEpochsTestSetup{}
		fhps := setup.newStorer(t, 2, unlimitedColdOpenLimiter())
		require.NoError(t, fhps.PutInEpochWithoutCache([]byte("key"), []byte("value"), 20))
		require.Zero(t, fhps.GetOldEpochsActivePersisters().Len())

		value, err := fhps.Get([]byte("key"))
		require.NoError(t, err)
		require.Equal(t, []byte("value"), value)
	})
}

// newStorerWithRemovableKnownEpoch returns a storer whose closed epoch 20 is removed by the epoch change once the flag is set
func (s *oldEpochsTestSetup) newStorerWithRemovableKnownEpoch(t *testing.T) (*pruning.FullHistoryPruningStorer, *atomic.Bool) {
	args := s.newArgs(2, unlimitedColdOpenLimiter())
	shouldRemove := &atomic.Bool{}
	args.CustomDatabaseRemover = &testscommon.CustomDatabaseRemoverStub{
		ShouldRemoveCalled: func(_ string, _ uint32) bool { return shouldRemove.Load() },
	}
	fhps, err := pruning.NewFullHistoryPruningStorer(args)
	require.NoError(t, err)
	t.Cleanup(func() { _ = fhps.Close() })
	require.NoError(t, fhps.ChangeEpochSimple(21))
	require.NoError(t, fhps.ChangeEpochSimple(22))
	require.Contains(t, fhps.GetPersistersEpochs(), uint32(20))
	require.False(t, fhps.IsEpochActive(20))

	return fhps, shouldRemove
}

func TestFullHistoryPruningStorer_KnownEpochWriteOfEpochRemovedBeforeTheOpenCreatesNothing(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps, shouldRemove := setup.newStorerWithRemovableKnownEpoch(t)
	numCreates := &atomic.Int32{}
	setup.setOnCreate(func(path string) {
		if path == "20" {
			numCreates.Add(1)
		}
	})
	// the epoch change destroys epoch 20 after the write took the opener role, before the open
	require.NoError(t, fhps.TakeOpenerRole(20))
	shouldRemove.Store(true)
	setup.notifyEpochStart(23)
	require.NotContains(t, fhps.GetPersistersEpochs(), uint32(20))

	_, _, err := fhps.OpenOldEpochPersisterForKnownEpochWrite(20)

	require.ErrorContains(t, err, "persister for epoch 20 not found")
	require.Zero(t, numCreates.Load())
	require.False(t, fhps.GetOldEpochsActivePersisters().IsOpening(20))
	require.Zero(t, fhps.GetOldEpochsActivePersisters().Len())
}

func TestFullHistoryPruningStorer_EpochChangeCannotRemoveKnownEpochBetweenTheLookupAndTheReopen(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps, shouldRemove := setup.newStorerWithRemovableKnownEpoch(t)
	isCreatedWhileUnknown := &atomic.Bool{}
	setup.setOnCreate(func(path string) {
		if path == "20" && !slices.Contains(fhps.GetPersistersEpochs(), uint32(20)) {
			isCreatedWhileUnknown.Store(true)
		}
	})

	// the write waits for the opener role, then opens the epoch and waits for the map lookup
	require.NoError(t, fhps.TakeOpenerRole(20))
	writeDone := make(chan struct{})
	go func() {
		_ = fhps.PutInEpochWithoutCache([]byte("key"), []byte("value"), 20)
		close(writeDone)
	}()
	time.Sleep(100 * time.Millisecond)
	unlockPersistersMap := fhps.LockPersistersMap()
	fhps.ReleaseOpenerRole(20)
	time.Sleep(100 * time.Millisecond)

	shouldRemove.Store(true)
	changeDone := make(chan struct{})
	go func() {
		setup.notifyEpochStart(23)
		close(changeDone)
	}()
	time.Sleep(100 * time.Millisecond)
	unlockPersistersMap()
	<-writeDone
	<-changeDone

	require.False(t, isCreatedWhileUnknown.Load(), "the write reopened an epoch removed by the epoch change")
	require.NotContains(t, fhps.GetPersistersEpochs(), uint32(20))
}

func TestFullHistoryPruningStorer_OpenFinishedAfterThePoolWasClosedClosesThePersister(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorer(t, 2, unlimitedColdOpenLimiter())
	// emulates a Close between the open and its end
	setup.setOnCreate(func(path string) {
		if path == "5" {
			require.Zero(t, fhps.CloseOldEpochsPool())
		}
	})

	_, _, err := fhps.GetPersisterForRead(5)

	require.ErrorIs(t, err, storage.ErrDBIsClosed)
	require.False(t, setup.isPathOpen("5"), "the persister opened meanwhile must be closed")
	require.False(t, fhps.GetOldEpochsActivePersisters().IsOpening(5))
}

func TestFullHistoryPruningStorer_KnownEpochWriteToPooledEpochUnknownToPruningStorerShouldErr(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorer(t, 2, unlimitedColdOpenLimiter())
	require.NoError(t, fhps.PutInEpoch([]byte("key1"), []byte("value1"), 5))
	require.True(t, fhps.GetOldEpochsActivePersisters().Has([]byte("5")))

	err := fhps.PutInEpochWithoutCache([]byte("key2"), []byte("value2"), 5)
	require.ErrorContains(t, err, "persister for epoch 5 not found")
	err = fhps.PutForRecovery([]byte("key2"), []byte("value2"), 5)
	require.ErrorContains(t, err, "persister for epoch 5 not found")

	_, err = fhps.GetFromEpoch([]byte("key2"), 5)
	require.Error(t, err)
	// opening two more epochs evicts epoch 5, which closes at once only if no lease was left behind
	_, _ = fhps.GetFromEpoch([]byte("key"), 7)
	require.False(t, fhps.GetOldEpochsActivePersisters().Has([]byte("5")))
	require.False(t, setup.isPathOpen("5"))
}

func TestFullHistoryPruningStorer_EvictingPooledNextEpochKeepsItOpen(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorer(t, 1, unlimitedColdOpenLimiter())
	require.NoError(t, fhps.ChangeEpochSimple(21))
	require.NotContains(t, fhps.GetPersistersEpochs(), uint32(22))
	// the pool opens the next epoch before the pruning storer opens it in advance
	require.NoError(t, fhps.PutInEpoch([]byte("key"), []byte("value"), 22))
	require.True(t, fhps.GetOldEpochsActivePersisters().Has([]byte("22")))

	// evicts the pooled epoch 22
	_, _ = fhps.GetFromEpoch([]byte("key"), 5)
	require.False(t, fhps.GetOldEpochsActivePersisters().Has([]byte("22")))

	require.True(t, setup.isPathOpen("22"))
	require.NoError(t, fhps.PutInEpoch([]byte("next"), []byte("value"), 22))
	require.False(t, fhps.GetOldEpochsActivePersisters().Has([]byte("22")), "the pruning storer owns the next epoch")
}

func TestFullHistoryPruningStorer_WriteToNextEpochDoesNotWaitForAnOpenOfIt(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorer(t, 1, unlimitedColdOpenLimiter())
	require.True(t, setup.isPathOpen("21"), "the next epoch is opened in advance")
	require.NoError(t, fhps.TakeOpenerRole(21))

	done := make(chan struct{})
	go func() {
		assert.NoError(t, fhps.PutInEpoch([]byte("key"), []byte("value"), 21))
		close(done)
	}()
	requireDoneInTime(t, done, "the write must use the persister opened in advance")

	_, release, err := fhps.OpenOldEpochPersister(21)
	require.NoError(t, err)
	release()
	require.False(t, fhps.GetOldEpochsActivePersisters().IsOpening(21))
}

func TestFullHistoryPruningStorer_PutForRecovery(t *testing.T) {
	t.Parallel()

	t.Run("epoch unknown to the pruning storer should error", func(t *testing.T) {
		t.Parallel()

		setup := &oldEpochsTestSetup{}
		fhps := setup.newStorer(t, 2, unlimitedColdOpenLimiter())
		err := fhps.PutForRecovery([]byte("key"), []byte("value"), 5)
		require.ErrorContains(t, err, "persister for epoch 5 not found")
		require.Zero(t, fhps.GetOldEpochsActivePersisters().Len())
		_, err = fhps.Get([]byte("key"))
		require.Error(t, err, "the value must not be cached")
	})
	t.Run("known epoch outside the active window should be written through the old epochs pool", func(t *testing.T) {
		t.Parallel()

		setup := &oldEpochsTestSetup{}
		fhps := setup.newStorerWithClosedKnownEpoch(t, 2, unlimitedColdOpenLimiter())
		numCreates := &atomic.Int32{}
		setup.setOnCreate(func(path string) {
			if path == "20" {
				numCreates.Add(1)
			}
		})

		require.NoError(t, fhps.PutForRecovery([]byte("key1"), []byte("value1"), 20))
		require.NoError(t, fhps.PutForRecovery([]byte("key2"), []byte("value2"), 20))
		require.Equal(t, int32(1), numCreates.Load(), "the persister must stay open between writes")
		require.True(t, fhps.GetOldEpochsActivePersisters().Has([]byte("20")))
	})
	t.Run("known epoch should be reopened regardless of the cold open limits", func(t *testing.T) {
		t.Parallel()

		setup := &oldEpochsTestSetup{}
		fhps := setup.newStorerWithClosedKnownEpochAndNoColdOpensLeft(t)

		require.NoError(t, fhps.PutForRecovery([]byte("key"), []byte("value"), 20))
	})
	t.Run("pruning disabled should put in the single persister", func(t *testing.T) {
		t.Parallel()

		setup := &oldEpochsTestSetup{}
		args := setup.newArgs(2, unlimitedColdOpenLimiter())
		args.PruningEnabled = false
		fhps, err := pruning.NewFullHistoryPruningStorer(args)
		require.NoError(t, err)
		t.Cleanup(func() { _ = fhps.Close() })

		require.NoError(t, fhps.PutForRecovery([]byte("key"), []byte("value"), 5))
		fhps.ClearCache()
		value, err := fhps.Get([]byte("key"))
		require.NoError(t, err)
		require.Equal(t, []byte("value"), value)
		require.Zero(t, fhps.GetOldEpochsActivePersisters().Len())
	})
}

func TestFullHistoryPruningStorer_OpenAfterCloseOfEpochMadeActiveShouldErr(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorerWithClosedKnownEpoch(t, 2, unlimitedColdOpenLimiter())
	require.NoError(t, fhps.TakeOpenerRole(20))
	// epoch 21 makes epoch 20 active again, then the storer is closed before the open starts
	setup.notifyEpochStart(21)
	require.True(t, fhps.IsEpochActive(20))
	require.NoError(t, fhps.Close())

	_, _, err := fhps.OpenOldEpochPersister(20)
	require.ErrorIs(t, err, storage.ErrDBIsClosed)
	require.Zero(t, setup.numOpenPaths())
	require.False(t, fhps.GetOldEpochsActivePersisters().IsOpening(20))
}

func TestFullHistoryPruningStorer_DestroyUnitClosesOldEpochPersisters(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorer(t, 2, unlimitedColdOpenLimiter())
	require.NoError(t, fhps.PutInEpoch([]byte("key"), []byte("value"), 5))
	require.True(t, setup.isPathOpen("5"))

	require.NoError(t, fhps.DestroyUnit())

	require.False(t, setup.isPathOpen("5"))
	_, err := fhps.GetFromEpoch([]byte("key"), 5)
	require.ErrorIs(t, err, storage.ErrDBIsClosed)
}

func TestFullHistoryPruningStorer_StuckShardExtensionIncludesEpochHeldOpenByThePool(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhps := setup.newStorer(t, 10, unlimitedColdOpenLimiter())
	for epoch := uint32(21); epoch <= 25; epoch++ {
		setup.notifyEpochStart(epoch)
	}
	require.NoError(t, fhps.PutInEpoch([]byte("key"), []byte("value"), 23))
	require.Equal(t, []uint32{25, 24}, fhps.GetActivePersistersEpochs())
	require.True(t, fhps.GetOldEpochsActivePersisters().Has([]byte("23")))

	// a shard stuck in epoch 22 keeps the epochs from 22 active
	require.NoError(t, fhps.PrepareChangeEpoch(&block.MetaBlock{
		Epoch:      26,
		EpochStart: block.EpochStart{LastFinalizedHeaders: []block.EpochStartShardData{{Epoch: 22}}},
	}))
	setup.notifyEpochStart(26)

	require.Equal(t, []uint32{26, 25, 24, 23, 22}, fhps.GetActivePersistersEpochs())
	fhps.ClearCache()
	value, err := fhps.GetFromEpoch([]byte("key"), 23)
	require.NoError(t, err)
	require.Equal(t, []byte("value"), value)
}

func TestFullHistoryPruningStorer_ExtensionRollbackPreservesPooledLease(t *testing.T) {
	t.Parallel()
	setup := &oldEpochsTestSetup{}
	args := setup.newArgs(1, unlimitedColdOpenLimiter())
	args.EpochsData.NumOfActivePersisters = 1
	args.PersistersTracker = pruning.NewPersistersTracker(args.EpochsData)
	factory := args.PersisterFactory.(*mock.PersisterFactoryStub)
	create := factory.CreateCalled
	var fail atomic.Bool
	factory.CreateCalled = func(path string) (storage.Persister, error) {
		if path == "21" && fail.Load() {
			return nil, errors.New("open failed")
		}
		return create(path)
	}
	storer, err := pruning.NewFullHistoryPruningStorer(args)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, storer.Close()) })
	for epoch := uint32(21); epoch <= 24; epoch++ {
		require.NoError(t, storer.ChangeEpochSimple(epoch))
	}
	require.NoError(t, storer.PutInEpoch([]byte("key"), []byte("value"), 22))
	leased, releaseLease, err := storer.GetPersisterForRead(22)
	require.NoError(t, err)
	release := sync.OnceFunc(releaseLease)
	t.Cleanup(release)
	require.NoError(t, storer.PrepareChangeEpoch(&block.MetaBlock{
		Epoch:      25,
		EpochStart: block.EpochStart{LastFinalizedHeaders: []block.EpochStartShardData{{Epoch: 21}}},
	}))

	var opened23 atomic.Int32
	setup.setOnCreate(func(path string) {
		if path == "23" {
			opened23.Add(1)
		}
	})
	fail.Store(true)
	require.NoError(t, storer.ChangeEpochSimple(25))
	require.Equal(t, []uint32{25}, storer.GetActivePersistersEpochs())
	require.Equal(t, int32(1), opened23.Load())
	require.False(t, setup.isPathOpen("23"), "the failed extension must close its own new handle")
	require.True(t, setup.isPathOpen("22"), "the failed extension must preserve the pool's handle")
	value, err := leased.Get([]byte("key"))
	require.NoError(t, err)
	require.Equal(t, []byte("value"), value)

	fail.Store(false)
	require.NoError(t, storer.ChangeEpochSimple(25))
	require.Equal(t, []uint32{25, 24, 23, 22, 21}, storer.GetActivePersistersEpochs())
	require.NoError(t, storer.PutInEpoch([]byte("other"), []byte("other"), 5))
	require.False(t, storer.GetOldEpochsActivePersisters().Has([]byte("22")))
	release()
	require.True(t, setup.isPathOpen("22"), "releasing the evicted lease must not close an active persister")
	storer.ClearCache()
	value, err = storer.Get([]byte("key"))
	require.NoError(t, err)
	require.Equal(t, []byte("value"), value)
}
