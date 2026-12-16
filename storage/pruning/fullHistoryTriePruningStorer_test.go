package pruning_test

import (
	"sync/atomic"
	"testing"

	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/storage/pruning"
	"github.com/multiversx/mx-chain-go/testscommon/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewFullHistoryTriePruningStorer(t *testing.T) {
	t.Parallel()

	args := getDefaultArgs()
	fhArgs := pruning.FullHistoryStorerArgs{
		StorerArgs:               args,
		NumOfOldActivePersisters: 10,
		ColdOpenLimiter:          unlimitedColdOpenLimiter(),
	}
	fhps, err := pruning.NewFullHistoryTriePruningStorer(fhArgs)
	assert.Nil(t, err)
	assert.NotNil(t, fhps)
}

func TestFullHistoryTriePruningStorer_CallsMethodsFromUndelyingFHPS(t *testing.T) {
	t.Parallel()

	t.Run("GetFromEpoch called", func(t *testing.T) {
		t.Parallel()

		args := getDefaultArgs()
		fhArgs := pruning.FullHistoryStorerArgs{
			StorerArgs:               args,
			NumOfOldActivePersisters: 10,
			ColdOpenLimiter:          unlimitedColdOpenLimiter(),
		}
		fhps, _ := pruning.NewFullHistoryTriePruningStorer(fhArgs)

		getFromEpochCalled := false
		sweo := &storage.StorerStub{
			GetFromEpochCalled: func(_ []byte, _ uint32) ([]byte, error) {
				getFromEpochCalled = true
				return nil, nil
			},
		}
		fhps.SetStorerWithEpochOperations(sweo)
		_, _ = fhps.GetFromEpoch([]byte("key"), 0)

		assert.True(t, getFromEpochCalled)
	})

	t.Run("GetBulkFromEpoch called", func(t *testing.T) {
		t.Parallel()

		args := getDefaultArgs()
		fhArgs := pruning.FullHistoryStorerArgs{
			StorerArgs:               args,
			NumOfOldActivePersisters: 10,
			ColdOpenLimiter:          unlimitedColdOpenLimiter(),
		}
		fhps, _ := pruning.NewFullHistoryTriePruningStorer(fhArgs)

		getBulkFromEpochCalled := false
		sweo := &storage.StorerStub{
			GetBulkFromEpochCalled: func(_ [][]byte, _ uint32) ([]data.KeyValuePair, error) {
				getBulkFromEpochCalled = true
				return nil, nil
			},
		}
		fhps.SetStorerWithEpochOperations(sweo)
		_, _ = fhps.GetBulkFromEpoch([][]byte{[]byte("key")}, 0)

		assert.True(t, getBulkFromEpochCalled)
	})

	t.Run("PutInEpoch called", func(t *testing.T) {
		t.Parallel()

		args := getDefaultArgs()
		fhArgs := pruning.FullHistoryStorerArgs{
			StorerArgs:               args,
			NumOfOldActivePersisters: 10,
			ColdOpenLimiter:          unlimitedColdOpenLimiter(),
		}
		fhps, _ := pruning.NewFullHistoryTriePruningStorer(fhArgs)

		putInEpochCalled := false
		sweo := &storage.StorerStub{
			PutInEpochCalled: func(_ []byte, _ []byte, _ uint32) error {
				putInEpochCalled = true
				return nil
			},
		}
		fhps.SetStorerWithEpochOperations(sweo)
		_ = fhps.PutInEpoch([]byte("key"), []byte("data"), 0)

		assert.True(t, putInEpochCalled)
	})

	t.Run("PutInEpochWithoutCache called", func(t *testing.T) {
		t.Parallel()

		fhps, _ := pruning.NewFullHistoryTriePruningStorer(pruning.FullHistoryStorerArgs{
			StorerArgs:               getDefaultArgs(),
			NumOfOldActivePersisters: 10,
			ColdOpenLimiter:          unlimitedColdOpenLimiter(),
		})

		putInEpochWithoutCacheCalled := false
		fhps.SetStorerWithEpochOperations(&storage.StorerStub{
			PutInEpochWithoutCacheCalled: func(_ []byte, _ []byte, _ uint32) error {
				putInEpochWithoutCacheCalled = true
				return nil
			},
		})
		_ = fhps.PutInEpochWithoutCache([]byte("key"), []byte("data"), 0)

		assert.True(t, putInEpochWithoutCacheCalled)
	})

	t.Run("PutForRecovery called", func(t *testing.T) {
		t.Parallel()

		fhps, _ := pruning.NewFullHistoryTriePruningStorer(pruning.FullHistoryStorerArgs{
			StorerArgs:               getDefaultArgs(),
			NumOfOldActivePersisters: 10,
			ColdOpenLimiter:          unlimitedColdOpenLimiter(),
		})

		putForRecoveryCalled := false
		fhps.SetStorerWithEpochOperations(&storage.StorerStub{
			PutForRecoveryCalled: func(_ []byte, _ []byte, _ uint32) error {
				putForRecoveryCalled = true
				return nil
			},
		})
		_ = fhps.PutForRecovery([]byte("key"), []byte("data"), 0)

		assert.True(t, putForRecoveryCalled)
	})

	t.Run("DestroyUnit called", func(t *testing.T) {
		t.Parallel()

		fhps, _ := pruning.NewFullHistoryTriePruningStorer(pruning.FullHistoryStorerArgs{
			StorerArgs:               getDefaultArgs(),
			NumOfOldActivePersisters: 10,
			ColdOpenLimiter:          unlimitedColdOpenLimiter(),
		})

		destroyUnitCalled := false
		fhps.SetStorerWithEpochOperations(&storage.StorerStub{
			DestroyUnitCalled: func() error {
				destroyUnitCalled = true
				return nil
			},
		})
		_ = fhps.DestroyUnit()

		assert.True(t, destroyUnitCalled)
	})

	t.Run("Close called", func(t *testing.T) {
		t.Parallel()

		args := getDefaultArgs()
		fhArgs := pruning.FullHistoryStorerArgs{
			StorerArgs:               args,
			NumOfOldActivePersisters: 10,
			ColdOpenLimiter:          unlimitedColdOpenLimiter(),
		}
		fhps, _ := pruning.NewFullHistoryTriePruningStorer(fhArgs)

		closeCalled := false
		sweo := &storage.StorerStub{
			CloseCalled: func() error {
				closeCalled = true
				return nil
			},
		}
		fhps.SetStorerWithEpochOperations(sweo)
		_ = fhps.Close()

		assert.True(t, closeCalled)
	})
}

func TestFullHistoryTriePruningStorer_IsInterfaceNil(t *testing.T) {
	t.Parallel()

	fhtps, _ := pruning.NewFullHistoryTriePruningStorer(pruning.FullHistoryStorerArgs{})
	require.True(t, fhtps.IsInterfaceNil())

	args := getDefaultArgs()
	fhArgs := pruning.FullHistoryStorerArgs{
		StorerArgs:               args,
		NumOfOldActivePersisters: 10,
		ColdOpenLimiter:          unlimitedColdOpenLimiter(),
	}
	fhtps, _ = pruning.NewFullHistoryTriePruningStorer(fhArgs)
	require.False(t, fhtps.IsInterfaceNil())
}

func TestNewFullHistoryTriePruningStorer_RegistersOneEpochStartHandler(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhtps, err := pruning.NewFullHistoryTriePruningStorer(setup.newArgs(2, unlimitedColdOpenLimiter()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = fhtps.Close() })

	require.Len(t, setup.epochStartHandlers, 1)
}

func TestFullHistoryTriePruningStorer_WritesInKnownOldEpochGoThroughTheOldEpochsPool(t *testing.T) {
	t.Parallel()

	type epochWriter interface {
		PutInEpochWithoutCache(key []byte, data []byte, epoch uint32) error
		PutForRecovery(key, value []byte, epoch uint32) error
	}
	writes := map[string]func(fhtps epochWriter, key []byte) error{
		"PutInEpochWithoutCache": func(fhtps epochWriter, key []byte) error {
			return fhtps.PutInEpochWithoutCache(key, []byte("value"), 20)
		},
		"PutForRecovery": func(fhtps epochWriter, key []byte) error {
			return fhtps.PutForRecovery(key, []byte("value"), 20)
		},
	}
	for name, write := range writes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			setup := &oldEpochsTestSetup{}
			fhtps, err := pruning.NewFullHistoryTriePruningStorer(setup.newArgs(2, unlimitedColdOpenLimiter()))
			require.NoError(t, err)
			t.Cleanup(func() { _ = fhtps.Close() })
			// the trie storer closes epoch 20 once two newer epochs are marked as active databases
			for epoch := uint32(21); epoch <= 23; epoch++ {
				require.NoError(t, fhtps.ChangeEpochSimple(epoch))
				require.NoError(t, fhtps.PutInEpoch([]byte(common.ActiveDBKey), []byte(common.ActiveDBVal), epoch))
			}
			require.Contains(t, fhtps.GetPersistersEpochs(), uint32(20))
			require.NotContains(t, fhtps.GetActivePersistersEpochs(), uint32(20))

			numCreates := &atomic.Int32{}
			setup.setOnCreate(func(path string) {
				if path == "20" {
					numCreates.Add(1)
				}
			})
			require.NoError(t, write(fhtps, []byte("key1")))
			require.NoError(t, write(fhtps, []byte("key2")))
			require.Equal(t, int32(1), numCreates.Load(), "the persister must stay open between writes")

			value, err := fhtps.GetFromEpoch([]byte("key2"), 20)
			require.NoError(t, err)
			require.Equal(t, []byte("value"), value)
		})
	}
}

func TestFullHistoryTriePruningStorer_StuckShardExtensionIncludesEpochHeldOpenByThePool(t *testing.T) {
	t.Parallel()

	setup := &oldEpochsTestSetup{}
	fhtps, err := pruning.NewFullHistoryTriePruningStorer(setup.newArgs(10, unlimitedColdOpenLimiter()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = fhtps.Close() })
	require.NoError(t, fhtps.PutInEpoch([]byte(common.ActiveDBKey), []byte(common.ActiveDBVal), 20))
	for epoch := uint32(21); epoch <= 24; epoch++ {
		setup.notifyEpochStart(epoch)
		require.NoError(t, fhtps.PutInEpoch([]byte(common.ActiveDBKey), []byte(common.ActiveDBVal), epoch))
	}
	require.NoError(t, fhtps.PutInEpoch([]byte("key"), []byte("value"), 21))
	require.Equal(t, []uint32{24, 23, 22}, fhtps.GetActivePersistersEpochs())

	// a shard stuck in epoch 21 keeps the epochs from 21 active
	require.NoError(t, fhtps.PrepareChangeEpoch(&block.MetaBlock{
		Epoch:      25,
		EpochStart: block.EpochStart{LastFinalizedHeaders: []block.EpochStartShardData{{Epoch: 21}}},
	}))
	setup.notifyEpochStart(25)

	require.Equal(t, []uint32{25, 24, 23, 22, 21}, fhtps.GetActivePersistersEpochs())
	fhtps.ClearCache()
	value, err := fhtps.Get([]byte("key"))
	require.NoError(t, err)
	require.Equal(t, []byte("value"), value)
}
