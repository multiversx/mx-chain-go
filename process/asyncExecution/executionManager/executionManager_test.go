package executionManager_test

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/stretchr/testify/require"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/dataRetriever"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/asyncExecution"
	"github.com/multiversx/mx-chain-go/process/asyncExecution/cache"
	"github.com/multiversx/mx-chain-go/process/asyncExecution/executionManager"
	"github.com/multiversx/mx-chain-go/process/asyncExecution/executionTrack"
	"github.com/multiversx/mx-chain-go/process/mock"
	"github.com/multiversx/mx-chain-go/storage"
	"github.com/multiversx/mx-chain-go/testscommon"
	testCache "github.com/multiversx/mx-chain-go/testscommon/cache"
	"github.com/multiversx/mx-chain-go/testscommon/pool"
	"github.com/multiversx/mx-chain-go/testscommon/processMocks"
	storageStubs "github.com/multiversx/mx-chain-go/testscommon/storage"
)

var errExpected = errors.New("expected error")

func createMockArgs() executionManager.ArgsExecutionManager {
	return executionManager.ArgsExecutionManager{
		BlocksCache:             &processMocks.BlocksCacheMock{},
		ExecutionResultsTracker: &processMocks.ExecutionTrackerStub{},
		BlockChain:              &testscommon.ChainHandlerMock{},
		Headers: &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				return &block.HeaderV3{}, nil
			},
		},
		PostProcessTransactions: &testCache.CacherStub{},
		ExecutedMiniBlocks:      &testCache.CacherStub{},
		StorageService:          &storageStubs.ChainStorerStub{},
		Marshaller:              &mock.MarshalizerMock{},
		ShardCoordinator:        &mock.ShardCoordinatorStub{},
	}
}

func TestNewExecutionManager(t *testing.T) {
	t.Parallel()

	t.Run("nil blocks cache should error", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		args.BlocksCache = nil

		em, err := executionManager.NewExecutionManager(args)
		require.Nil(t, em)
		require.Equal(t, executionManager.ErrNilBlocksCache, err)
	})

	t.Run("nil execution results tracker should error", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		args.ExecutionResultsTracker = nil

		em, err := executionManager.NewExecutionManager(args)
		require.Nil(t, em)
		require.Equal(t, executionManager.ErrNilExecutionResultsTracker, err)
	})

	t.Run("nil blockchain should error", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		args.BlockChain = nil

		em, err := executionManager.NewExecutionManager(args)
		require.Nil(t, em)
		require.Equal(t, executionManager.ErrNilBlockchain, err)
	})

	t.Run("nil headers pool should error", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		args.Headers = nil

		em, err := executionManager.NewExecutionManager(args)
		require.Nil(t, em)
		require.Equal(t, executionManager.ErrNilHeadersPool, err)
	})

	t.Run("nil storage service should error", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		args.StorageService = nil

		em, err := executionManager.NewExecutionManager(args)
		require.Nil(t, em)
		require.Equal(t, process.ErrNilStorage, err)
	})

	t.Run("nil marshaller should error", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		args.Marshaller = nil

		em, err := executionManager.NewExecutionManager(args)
		require.Nil(t, em)
		require.Equal(t, process.ErrNilMarshalizer, err)
	})

	t.Run("nil shard coordinator should error", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		args.ShardCoordinator = nil

		em, err := executionManager.NewExecutionManager(args)
		require.Nil(t, em)
		require.Equal(t, process.ErrNilShardCoordinator, err)
	})

	t.Run("should work", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()

		em, err := executionManager.NewExecutionManager(args)
		require.NoError(t, err)
		require.NotNil(t, em)
	})
}

func TestExecutionManager_IsInterfaceNil(t *testing.T) {
	t.Parallel()

	args := createMockArgs()
	args.Headers = nil
	em, _ := executionManager.NewExecutionManager(args)
	require.True(t, em.IsInterfaceNil())

	em, _ = executionManager.NewExecutionManager(createMockArgs())
	require.False(t, em.IsInterfaceNil())
}

func TestExecutionManager_StartExecution(t *testing.T) {
	t.Parallel()

	args := createMockArgs()
	em, _ := executionManager.NewExecutionManager(args)

	startCalled := false
	mockExecutor := &processMocks.HeadersExecutorMock{
		StartExecutionCalled: func() {
			startCalled = true
		},
	}
	_ = em.SetHeadersExecutor(mockExecutor)

	em.StartExecution()
	require.True(t, startCalled)

	err := em.Close()
	require.NoError(t, err)

	startCalled = false
	em.StartExecution()
	require.False(t, startCalled)
}

func TestExecutionManager_PauseExecution(t *testing.T) {
	t.Parallel()

	args := createMockArgs()
	em, _ := executionManager.NewExecutionManager(args)

	pauseCalled := false
	mockExecutor := &processMocks.HeadersExecutorMock{
		PauseExecutionCalled: func() {
			pauseCalled = true
		},
	}
	_ = em.SetHeadersExecutor(mockExecutor)

	em.PauseExecution()
	require.True(t, pauseCalled)

	err := em.Close()
	require.NoError(t, err)

	pauseCalled = false
	em.PauseExecution()
	require.False(t, pauseCalled)
}

func TestExecutionManager_SetHeadersExecutor(t *testing.T) {
	t.Parallel()

	t.Run("nil headers executor should error", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		em, _ := executionManager.NewExecutionManager(args)

		err := em.SetHeadersExecutor(nil)
		require.Equal(t, executionManager.ErrNilHeadersExecutor, err)
	})

	t.Run("valid headers executor should work", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		em, _ := executionManager.NewExecutionManager(args)

		mockExecutor := &processMocks.HeadersExecutorMock{}
		err := em.SetHeadersExecutor(mockExecutor)
		require.NoError(t, err)
	})

	t.Run("closed manager should reject the executor", func(t *testing.T) {
		t.Parallel()

		em, _ := executionManager.NewExecutionManager(createMockArgs())
		err := em.Close()
		require.NoError(t, err)

		err = em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{})
		require.ErrorIs(t, err, process.ErrProcessClosed)
	})
}

func TestExecutionManager_AddPairForExecution(t *testing.T) {
	t.Parallel()

	t.Run("nil header should error", func(t *testing.T) {
		t.Parallel()

		em, err := executionManager.NewExecutionManager(createMockArgs())
		require.NoError(t, err)

		err = em.AddPairForExecution(cache.HeaderBodyPair{})
		require.ErrorIs(t, err, common.ErrNilHeaderHandler)
	})

	t.Run("should work", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		addOrReplaceCalled := false
		args.BlocksCache = &processMocks.BlocksCacheMock{
			AddOrReplaceCalled: func(pair cache.HeaderBodyPair) error {
				addOrReplaceCalled = true
				require.NotNil(t, pair.Header)
				return nil
			},
		}
		em, _ := executionManager.NewExecutionManager(args)

		pair := cache.HeaderBodyPair{
			Header: &block.Header{Nonce: 1},
			Body:   &block.Body{},
		}
		err := em.AddPairForExecution(pair)
		require.NoError(t, err)
		require.True(t, addOrReplaceCalled)
	})

	t.Run("forward execution should not pause the executor", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		em, _ := executionManager.NewExecutionManager(args)

		pauseCalled := false
		mockExecutor := &processMocks.HeadersExecutorMock{
			PauseExecutionCalled: func(_ uint64) {
				pauseCalled = true
			},
		}
		err := em.SetHeadersExecutor(mockExecutor)
		require.NoError(t, err)

		err = em.AddPairForExecution(cache.HeaderBodyPair{
			Header: &block.HeaderV3{Nonce: 1},
			Body:   &block.Body{},
		})
		require.NoError(t, err)
		require.False(t, pauseCalled)
	})

	t.Run("forward pair executed during insertion should not rewind or pause the executor", func(t *testing.T) {
		t.Parallel()

		pairHash := []byte("pair hash")
		pairWasInserted := false
		args := createMockArgs()
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
				if pairWasInserted {
					return &block.HeaderV3{Nonce: 1}
				}
				return &block.HeaderV3{Nonce: 0}
			},
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				return &block.BaseExecutionResult{
					HeaderNonce: 1,
					HeaderHash:  pairHash,
				}
			},
		}
		args.BlocksCache = &processMocks.BlocksCacheMock{
			AddOrReplaceCalled: func(_ cache.HeaderBodyPair) error {
				pairWasInserted = true
				return nil
			},
		}
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				require.Fail(t, "pending results should not be queried")
				return nil, nil
			},
		}

		em, err := executionManager.NewExecutionManager(args)
		require.NoError(t, err)
		require.NoError(t, em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{
			PauseExecutionCalled: func(_ uint64) {
				require.Fail(t, "the in-flight block must not be paused for an executed pair")
			},
		}))

		err = em.AddPairForExecution(cache.HeaderBodyPair{
			Header:     &block.HeaderV3{Nonce: 1},
			HeaderHash: pairHash,
			Body:       &block.Body{},
		})
		require.NoError(t, err)
	})

	t.Run("forward pair replaced during insertion by another executed block should pause before the rewind", func(t *testing.T) {
		t.Parallel()

		pauseCalled, resumeCalled := false, false
		pairWasInserted := false
		removedNonces := make([]uint64, 0, 1)
		args := createMockArgs()
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
				if pairWasInserted {
					return &block.HeaderV3{Nonce: 1}
				}
				return &block.HeaderV3{Nonce: 0}
			},
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				return &block.BaseExecutionResult{
					HeaderNonce: 1,
					HeaderHash:  []byte("other hash"),
				}
			},
		}
		args.BlocksCache = &processMocks.BlocksCacheMock{
			AddOrReplaceCalled: func(_ cache.HeaderBodyPair) error {
				pairWasInserted = true
				return nil
			},
			RemoveCalled: func(nonce uint64) {
				removedNonces = append(removedNonces, nonce)
			},
		}
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return nil, nil
			},
			GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
				require.True(t, pauseCalled, "the rewind must run while the executor is paused")
				return nil, errExpected
			},
		}

		em, err := executionManager.NewExecutionManager(args)
		require.NoError(t, err)
		require.NoError(t, em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{
			PauseExecutionCalled: func(fromNonce uint64) {
				require.Equal(t, uint64(1), fromNonce)
				pauseCalled = true
			},
			ResumeExecutionCalled: func() {
				resumeCalled = true
			},
		}))

		err = em.AddPairForExecution(cache.HeaderBodyPair{
			Header:     &block.HeaderV3{Nonce: 1},
			HeaderHash: []byte("pair hash"),
			Body:       &block.Body{},
		})
		require.ErrorIs(t, err, errExpected)
		require.True(t, pauseCalled)
		require.True(t, resumeCalled)
		require.Equal(t, []uint64{1}, removedNonces, "the pair must be removed, as the cache had none at its nonce")
	})

	t.Run("forward pair executed before the pause took effect should not rewind", func(t *testing.T) {
		t.Parallel()

		pairHash := []byte("pair hash")
		pauseCalled, resumeCalled := false, false
		pairWasInserted := false
		args := createMockArgs()
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
				if pairWasInserted {
					return &block.HeaderV3{Nonce: 1}
				}
				return &block.HeaderV3{Nonce: 0}
			},
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				if pauseCalled {
					return &block.BaseExecutionResult{HeaderNonce: 1, HeaderHash: pairHash}
				}
				return &block.BaseExecutionResult{HeaderNonce: 0}
			},
		}
		args.BlocksCache = &processMocks.BlocksCacheMock{
			AddOrReplaceCalled: func(_ cache.HeaderBodyPair) error {
				pairWasInserted = true
				return nil
			},
			RemoveCalled: func(_ uint64) {
				require.Fail(t, "the cached pair must not be removed")
			},
		}
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return nil, nil
			},
			GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
				require.Fail(t, "an executed pair must not be rewound")
				return nil, errExpected
			},
		}

		em, err := executionManager.NewExecutionManager(args)
		require.NoError(t, err)
		require.NoError(t, em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{
			PauseExecutionCalled: func(_ uint64) {
				pauseCalled = true
			},
			ResumeExecutionCalled: func() {
				resumeCalled = true
			},
		}))

		err = em.AddPairForExecution(cache.HeaderBodyPair{
			Header:     &block.HeaderV3{Nonce: 1},
			HeaderHash: pairHash,
			Body:       &block.Body{},
		})
		require.NoError(t, err)
		require.True(t, pauseCalled)
		require.True(t, resumeCalled)
	})

	t.Run("forward pair found executed in the pending results should not pause the executor", func(t *testing.T) {
		t.Parallel()

		pairHash := []byte("pair hash")
		nextHash := []byte("next hash")
		pairWasInserted := false
		args := createMockArgs()
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
				if pairWasInserted {
					return &block.HeaderV3{Nonce: 2}
				}
				return &block.HeaderV3{Nonce: 0}
			},
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				return &block.BaseExecutionResult{HeaderNonce: 2, HeaderHash: nextHash}
			},
		}
		args.BlocksCache = &processMocks.BlocksCacheMock{
			AddOrReplaceCalled: func(_ cache.HeaderBodyPair) error {
				pairWasInserted = true
				return nil
			},
		}
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return []data.BaseExecutionResultHandler{
					&block.BaseExecutionResult{HeaderNonce: 1, HeaderHash: pairHash},
					&block.BaseExecutionResult{HeaderNonce: 2, HeaderHash: nextHash},
				}, nil
			},
		}

		em, err := executionManager.NewExecutionManager(args)
		require.NoError(t, err)
		require.NoError(t, em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{
			PauseExecutionCalled: func(_ uint64) {
				require.Fail(t, "the in-flight block must not be paused for an executed pair")
			},
		}))

		err = em.AddPairForExecution(cache.HeaderBodyPair{
			Header:     &block.HeaderV3{Nonce: 1},
			HeaderHash: pairHash,
			Body:       &block.Body{},
		})
		require.NoError(t, err)
	})

	t.Run("failing to read the execution results after insertion should error under pause", func(t *testing.T) {
		t.Parallel()

		pauseCalled, resumeCalled := false, false
		pairWasInserted := false
		args := createMockArgs()
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
				if pairWasInserted {
					return &block.HeaderV3{Nonce: 2}
				}
				return &block.HeaderV3{Nonce: 0}
			},
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				return &block.BaseExecutionResult{HeaderNonce: 2}
			},
		}
		previousHash := []byte("previous hash")
		insertedHashes := make([][]byte, 0, 2)
		args.BlocksCache = &processMocks.BlocksCacheMock{
			GetByNonceCalled: func(nonce uint64) (cache.HeaderBodyPair, bool) {
				return cache.HeaderBodyPair{Header: &block.HeaderV3{Nonce: nonce}, HeaderHash: previousHash}, true
			},
			AddOrReplaceCalled: func(pair cache.HeaderBodyPair) error {
				pairWasInserted = true
				insertedHashes = append(insertedHashes, pair.HeaderHash)
				return nil
			},
		}
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return nil, errExpected
			},
		}

		em, err := executionManager.NewExecutionManager(args)
		require.NoError(t, err)
		require.NoError(t, em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{
			PauseExecutionCalled: func(_ uint64) {
				pauseCalled = true
			},
			ResumeExecutionCalled: func() {
				resumeCalled = true
			},
		}))

		err = em.AddPairForExecution(cache.HeaderBodyPair{
			Header:     &block.HeaderV3{Nonce: 1},
			HeaderHash: []byte("pair hash"),
			Body:       &block.Body{},
		})
		require.ErrorIs(t, err, errExpected)
		require.True(t, pauseCalled)
		require.True(t, resumeCalled)
		require.Equal(t, [][]byte{[]byte("pair hash"), previousHash}, insertedHashes, "the previous pair must be restored")
	})

	t.Run("rewind should pause until context and cache are updated", func(t *testing.T) {
		t.Parallel()

		const incomingNonce = uint64(9)
		previousHash := []byte("previous hash")
		events := make([]string, 0, 5)

		args := createMockArgs()
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
				return &block.HeaderV3{Nonce: incomingNonce}
			},
			SetLastExecutionInfoCalled: func(_ data.HeaderHandler, _ data.BaseExecutionResultHandler) {
				events = append(events, "context")
			},
		}
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return nil, nil
			},
			GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
				return &block.BaseExecutionResult{
					HeaderNonce: incomingNonce - 1,
					HeaderHash:  previousHash,
				}, nil
			},
			RemoveFromNonceCalled: func(nonce uint64) error {
				require.Equal(t, incomingNonce, nonce)
				events = append(events, "tracker")
				return nil
			},
		}
		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				require.Equal(t, previousHash, hash)
				return &block.HeaderV3{Nonce: incomingNonce - 1}, nil
			},
		}
		args.BlocksCache = &processMocks.BlocksCacheMock{
			AddOrReplaceCalled: func(_ cache.HeaderBodyPair) error {
				events = append(events, "cache")
				return nil
			},
		}

		em, _ := executionManager.NewExecutionManager(args)
		mockExecutor := &processMocks.HeadersExecutorMock{
			PauseExecutionCalled: func(fromNonce uint64) {
				require.Equal(t, incomingNonce, fromNonce)
				events = append(events, "pause")
			},
			ResumeExecutionCalled: func() {
				events = append(events, "resume")
			},
		}
		err := em.SetHeadersExecutor(mockExecutor)
		require.NoError(t, err)

		err = em.AddPairForExecution(cache.HeaderBodyPair{
			Header: &block.HeaderV3{
				Nonce:    incomingNonce,
				PrevHash: previousHash,
			},
			Body:       &block.Body{},
			HeaderHash: []byte("incoming hash"),
		})
		require.NoError(t, err)
		require.Equal(t, []string{"pause", "context", "tracker", "cache", "resume"}, events)
	})

	t.Run("rewind error should resume the executor", func(t *testing.T) {
		t.Parallel()

		events := make([]string, 0, 2)
		args := createMockArgs()
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
				return &block.HeaderV3{Nonce: 10}
			},
		}
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return nil, errExpected
			},
		}
		args.BlocksCache = &processMocks.BlocksCacheMock{
			AddOrReplaceCalled: func(_ cache.HeaderBodyPair) error {
				require.Fail(t, "cache should not be updated")
				return nil
			},
		}

		em, _ := executionManager.NewExecutionManager(args)
		mockExecutor := &processMocks.HeadersExecutorMock{
			PauseExecutionCalled: func(_ uint64) {
				events = append(events, "pause")
			},
			ResumeExecutionCalled: func() {
				events = append(events, "resume")
			},
		}
		err := em.SetHeadersExecutor(mockExecutor)
		require.NoError(t, err)

		err = em.AddPairForExecution(cache.HeaderBodyPair{
			Header: &block.HeaderV3{Nonce: 9},
			Body:   &block.Body{},
		})
		require.ErrorIs(t, err, errExpected)
		require.Equal(t, []string{"pause", "resume"}, events)
	})

	t.Run("closed manager should not pause or update the cache", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
				require.Fail(t, "blockchain should not be queried")
				return nil
			},
		}
		args.BlocksCache = &processMocks.BlocksCacheMock{
			AddOrReplaceCalled: func(_ cache.HeaderBodyPair) error {
				require.Fail(t, "cache should not be updated")
				return nil
			},
		}

		em, _ := executionManager.NewExecutionManager(args)
		executor := &processMocks.HeadersExecutorMock{
			PauseExecutionCalled: func(_ uint64) {
				require.Fail(t, "executor should not be paused")
			},
		}
		err := em.SetHeadersExecutor(executor)
		require.NoError(t, err)
		err = em.Close()
		require.NoError(t, err)

		err = em.AddPairForExecution(cache.HeaderBodyPair{
			Header: &block.HeaderV3{Nonce: 9},
			Body:   &block.Body{},
		})
		require.ErrorIs(t, err, process.ErrProcessClosed)
	})

	t.Run("if getting the pending execution results fails, the error should be propagated", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
				return &block.HeaderV3{
					Nonce: 10,
				}
			},
		}
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return nil, errExpected
			},
		}

		em, _ := executionManager.NewExecutionManager(args)

		pair := cache.HeaderBodyPair{
			Header: &block.Header{Nonce: 9},
			Body:   &block.Body{},
		}

		err := em.AddPairForExecution(pair)
		require.Equal(t, errExpected, err)
	})

	t.Run("if getting the last notarized execution result fails, the error should be propagated", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
				return &block.HeaderV3{
					Nonce: 10,
				}
			},
		}
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return []data.BaseExecutionResultHandler{}, nil
			},
			GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
				return nil, errExpected
			},
		}

		em, _ := executionManager.NewExecutionManager(args)

		pair := cache.HeaderBodyPair{
			Header: &block.Header{Nonce: 9},
			Body:   &block.Body{},
		}

		err := em.AddPairForExecution(pair)
		require.Equal(t, errExpected, err)
	})

	t.Run("should return err if execution result of previous header is not found", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
				return &block.HeaderV3{
					Nonce: 10,
				}
			},
		}

		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return []data.BaseExecutionResultHandler{}, nil
			},
			GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
				return &block.BaseExecutionResult{
					HeaderNonce: 8,
					RootHash:    []byte("rootHash"),
					HeaderHash:  []byte("hashX"),
				}, nil
			},
		}

		em, _ := executionManager.NewExecutionManager(args)

		pair := cache.HeaderBodyPair{
			Header: &block.Header{
				Nonce:    9,
				PrevHash: []byte("wrongHash"),
			},
			Body: &block.Body{},
		}

		err := em.AddPairForExecution(pair)
		require.Equal(t, process.ErrExecutionResultNotFound, err)
	})

	t.Run("if extracting the header from pool fails, the error should be propagated", func(t *testing.T) {
		t.Parallel()

		counter := 0
		args := createMockArgs()
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
				return &block.HeaderV3{
					Nonce: 10,
				}
			},
			SetLastExecutedBlockHeaderAndRootHashCalled: func(header data.HeaderHandler, blockHash []byte, rootHash []byte) {
				if bytes.Equal(blockHash, []byte("lastNotarizedExecResultHash")) {
					counter += 1
				}
			},
			SetLastExecutionInfoCalled: func(header data.HeaderHandler, result data.BaseExecutionResultHandler) {
				if bytes.Equal(result.GetHeaderHash(), []byte("lastNotarizedExecResultHash")) {
					counter += 1
				}
			},
		}

		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return []data.BaseExecutionResultHandler{}, nil
			},
			GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
				return &block.BaseExecutionResult{
					RootHash:   []byte("rootHash"),
					HeaderHash: []byte("lastNotarizedExecResultHash"),
				}, nil
			},
		}

		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				return nil, errors.New("fetch error")
			},
		}
		args.StorageService = &storageStubs.ChainStorerStub{
			GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
				return &storageStubs.StorerStub{
					GetCalled: func(key []byte) ([]byte, error) {
						return nil, errExpected
					},
				}, nil
			},
		}

		em, _ := executionManager.NewExecutionManager(args)

		pair := cache.HeaderBodyPair{
			Header: &block.Header{
				Nonce:    9,
				PrevHash: []byte("lastNotarizedExecResultHash"),
			},
			Body: &block.Body{},
		}

		err := em.AddPairForExecution(pair)
		require.ErrorIs(t, err, process.ErrMissingHeader)
		require.Equal(t, 0, counter)
	})

	t.Run("if removing from pending execution results fails, the error should be propagated", func(t *testing.T) {
		t.Parallel()

		counter := 0
		args := createMockArgs()
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
				return &block.HeaderV3{
					Nonce: 10,
				}
			},
			SetLastExecutionInfoCalled: func(header data.HeaderHandler, result data.BaseExecutionResultHandler) {
				if bytes.Equal(result.GetHeaderHash(), []byte("lastNotarizedExecResultHash")) {
					counter += 1
				}
			},
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				return &block.ExecutionResult{
					BaseExecutionResult: &block.BaseExecutionResult{
						RootHash:   []byte("rootHash"),
						HeaderHash: []byte("lastExecResultHash"),
					},
				}
			},
		}

		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return []data.BaseExecutionResultHandler{}, nil
			},
			GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
				return &block.BaseExecutionResult{
					RootHash:   []byte("rootHash"),
					HeaderHash: []byte("lastNotarizedExecResultHash"),
				}, nil
			},
			RemoveFromNonceCalled: func(nonce uint64) error {
				return errExpected
			},
		}

		em, _ := executionManager.NewExecutionManager(args)

		pair := cache.HeaderBodyPair{
			Header: &block.Header{
				Nonce:    9,
				PrevHash: []byte("lastNotarizedExecResultHash"),
			},
			Body: &block.Body{},
		}

		err := em.AddPairForExecution(pair)
		require.Equal(t, errExpected, err)
		require.Equal(t, 1, counter)
	})

	t.Run("should work when the execution results of the previous header are notarized", func(t *testing.T) {
		t.Parallel()

		counter := 0
		args := createMockArgs()
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
				return &block.HeaderV3{
					Nonce: 10,
				}
			},
			SetLastExecutionInfoCalled: func(header data.HeaderHandler, result data.BaseExecutionResultHandler) {
				if bytes.Equal(result.GetHeaderHash(), []byte("lastNotarizedExecResultHash")) {
					counter += 1
				}
			},
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				return &block.ExecutionResult{
					BaseExecutionResult: &block.BaseExecutionResult{
						RootHash:   []byte("rootHash"),
						HeaderHash: []byte("lastExecResultHash"),
					},
				}
			},
		}

		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return []data.BaseExecutionResultHandler{}, nil
			},
			GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
				return &block.BaseExecutionResult{
					RootHash:   []byte("rootHash"),
					HeaderHash: []byte("lastNotarizedExecResultHash"),
				}, nil
			},
			RemoveFromNonceCalled: func(nonce uint64) error {
				counter += 1
				return nil
			},
		}

		em, _ := executionManager.NewExecutionManager(args)

		pair := cache.HeaderBodyPair{
			Header: &block.Header{
				Nonce:    9,
				PrevHash: []byte("lastNotarizedExecResultHash"),
			},
			Body: &block.Body{},
		}

		err := em.AddPairForExecution(pair)
		require.Nil(t, err)
		require.Equal(t, 2, counter)
	})

	t.Run("should work if there are pending execution results of previous header", func(t *testing.T) {
		t.Parallel()

		counter := 0
		args := createMockArgs()
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
				return &block.HeaderV3{
					Nonce: 10,
				}
			},
			SetLastExecutionInfoCalled: func(header data.HeaderHandler, result data.BaseExecutionResultHandler) {
				if bytes.Equal(result.GetHeaderHash(), []byte("hashY")) {
					counter += 1
				}
			},
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				return &block.ExecutionResult{
					BaseExecutionResult: &block.BaseExecutionResult{
						RootHash:   []byte("rootHash"),
						HeaderHash: []byte("lastExecResultHash"),
					},
				}
			},
		}

		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return []data.BaseExecutionResultHandler{
					&block.BaseExecutionResult{
						HeaderNonce: 7,
						RootHash:    []byte("rootHash"),
						HeaderHash:  []byte("hashX"),
					},
					&block.BaseExecutionResult{
						HeaderNonce: 8,
						RootHash:    []byte("rootHash"),
						HeaderHash:  []byte("hashY"),
					},
				}, nil
			},
			GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
				return &block.BaseExecutionResult{
					HeaderNonce: 6,
					RootHash:    []byte("rootHash"),
					HeaderHash:  []byte("lastNotarizedExecResultHash"),
				}, nil
			},
			RemoveFromNonceCalled: func(nonce uint64) error {
				counter += 1
				return nil
			},
		}

		em, _ := executionManager.NewExecutionManager(args)

		pair := cache.HeaderBodyPair{
			Header: &block.Header{
				Nonce:    9,
				PrevHash: []byte("hashY"),
			},
			Body: &block.Body{},
		}

		err := em.AddPairForExecution(pair)
		require.Nil(t, err)
		require.Equal(t, 2, counter)
	})
}

func TestExecutionManager_AddPairForExecutionCursorCrossing(t *testing.T) {
	const (
		previousNonce = uint64(7)
		incomingNonce = previousNonce + 1
	)

	previousHash := []byte("previous hash")
	firstHash := []byte("first hash")
	secondHash := []byte("second hash")
	replacementHash := []byte("replacement hash")

	underlyingCache := cache.NewHeaderBodyCache(config.HeaderBodyCacheConfig{})
	blockingCache := &blockingBlocksCache{
		BlocksCache: underlyingCache,
		blockedHash: replacementHash,
		entered:     make(chan struct{}),
		release:     make(chan struct{}),
	}

	pendingMut := sync.Mutex{}
	pendingResults := make([]data.BaseExecutionResultHandler, 0, 2)
	lastNotarized := &block.BaseExecutionResult{
		HeaderNonce: previousNonce,
		HeaderHash:  previousHash,
	}
	tracker := &processMocks.ExecutionTrackerStub{
		AddExecutionResultCalled: func(result data.BaseExecutionResultHandler) (bool, error) {
			pendingMut.Lock()
			pendingResults = append(pendingResults, result)
			pendingMut.Unlock()
			return true, nil
		},
		GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
			pendingMut.Lock()
			defer pendingMut.Unlock()

			return append([]data.BaseExecutionResultHandler(nil), pendingResults...), nil
		},
		GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
			return lastNotarized, nil
		},
		RemoveFromNonceCalled: func(nonce uint64) error {
			pendingMut.Lock()
			defer pendingMut.Unlock()

			for idx, result := range pendingResults {
				if result.GetHeaderNonce() >= nonce {
					pendingResults = pendingResults[:idx]
					break
				}
			}
			return nil
		},
	}

	chainMut := sync.RWMutex{}
	lastExecutedHeader := data.HeaderHandler(&block.HeaderV3{Nonce: previousNonce})
	lastExecutionResult := data.BaseExecutionResultHandler(lastNotarized)
	firstProcessing := make(chan struct{})
	releaseFirstProcessing := make(chan struct{})
	firstProcessingOnce := sync.Once{}
	secondExecuted := make(chan struct{})
	secondExecutedOnce := sync.Once{}
	replacementExecuted := make(chan struct{})
	replacementExecutedOnce := sync.Once{}
	chain := &testscommon.ChainHandlerStub{
		GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
			chainMut.RLock()
			defer chainMut.RUnlock()
			return lastExecutedHeader
		},
		GetLastExecutedBlockInfoCalled: func() (uint64, []byte, []byte) {
			chainMut.RLock()
			defer chainMut.RUnlock()
			return lastExecutionResult.GetHeaderNonce(), lastExecutionResult.GetHeaderHash(), nil
		},
		GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
			chainMut.RLock()
			defer chainMut.RUnlock()
			return lastExecutionResult
		},
		SetLastExecutionInfoCalled: func(header data.HeaderHandler, result data.BaseExecutionResultHandler) {
			chainMut.Lock()
			lastExecutedHeader = header
			lastExecutionResult = result
			chainMut.Unlock()

			if bytes.Equal(result.GetHeaderHash(), replacementHash) {
				replacementExecutedOnce.Do(func() {
					close(replacementExecuted)
				})
			}
			if bytes.Equal(result.GetHeaderHash(), secondHash) {
				secondExecutedOnce.Do(func() {
					close(secondExecuted)
				})
			}
		},
	}

	args := createMockArgs()
	args.BlocksCache = blockingCache
	args.ExecutionResultsTracker = tracker
	args.BlockChain = chain
	args.Headers = &pool.HeadersPoolStub{
		GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
			return &block.HeaderV3{Nonce: previousNonce}, nil
		},
	}
	em, err := executionManager.NewExecutionManager(args)
	require.NoError(t, err)

	executor, err := asyncExecution.NewHeadersExecutor(asyncExecution.ArgsHeadersExecutor{
		BlocksCache:           blockingCache,
		ExecutionTracker:      tracker,
		BlockChain:            chain,
		ProcessConfigsHandler: &testscommon.ProcessConfigsHandlerStub{},
		BlockProcessor: &processMocks.BlockProcessorStub{
			ProcessBlockProposalCalled: func(_ context.Context, header data.HeaderHandler, headerHash []byte, _ data.BodyHandler) (data.BaseExecutionResultHandler, error) {
				if bytes.Equal(headerHash, firstHash) {
					firstProcessingOnce.Do(func() {
						close(firstProcessing)
						<-releaseFirstProcessing
					})
				}
				return &block.ExecutionResult{
					BaseExecutionResult: &block.BaseExecutionResult{
						HeaderNonce: header.GetNonce(),
						HeaderHash:  headerHash,
					},
				}, nil
			},
		},
	})
	require.NoError(t, err)
	require.NoError(t, em.SetHeadersExecutor(executor))

	require.NoError(t, underlyingCache.AddOrReplace(cache.HeaderBodyPair{
		Header:     &block.HeaderV3{Nonce: incomingNonce, PrevHash: previousHash},
		HeaderHash: firstHash,
		Body:       &block.Body{},
	}))
	require.NoError(t, underlyingCache.AddOrReplace(cache.HeaderBodyPair{
		Header:     &block.HeaderV3{Nonce: incomingNonce + 1, PrevHash: firstHash},
		HeaderHash: secondHash,
		Body:       &block.Body{},
	}))
	em.StartExecution()
	defer func() {
		require.NoError(t, em.Close())
	}()

	addDone := make(chan error, 1)
	go func() {
		addDone <- em.AddPairForExecution(cache.HeaderBodyPair{
			Header:     &block.HeaderV3{Nonce: incomingNonce, PrevHash: previousHash},
			HeaderHash: replacementHash,
			Body:       &block.Body{},
		})
	}()

	select {
	case <-firstProcessing:
	case <-time.After(time.Second):
		require.FailNow(t, "initial block processing did not start")
	}

	select {
	case <-blockingCache.entered:
	case <-time.After(time.Second):
		require.FailNow(t, "replacement insertion did not reach the synchronization point")
	}

	close(releaseFirstProcessing)
	select {
	case <-secondExecuted:
	case <-time.After(time.Second):
		require.FailNow(t, "second block processing did not finish")
	}
	close(blockingCache.release)

	select {
	case err = <-addDone:
		require.NoError(t, err)
	case <-time.After(time.Second):
		require.FailNow(t, "replacement insertion did not complete")
	}

	select {
	case <-replacementExecuted:
	case <-time.After(time.Second):
		require.FailNow(t, "replacement was stranded below the executor cursor")
	}
}

type blockingBlocksCache struct {
	process.BlocksCache
	blockedHash []byte
	entered     chan struct{}
	release     chan struct{}
	once        sync.Once
}

func (bbc *blockingBlocksCache) AddOrReplace(pair cache.HeaderBodyPair) error {
	if bytes.Equal(pair.HeaderHash, bbc.blockedHash) {
		bbc.once.Do(func() {
			close(bbc.entered)
			<-bbc.release
		})
	}

	return bbc.BlocksCache.AddOrReplace(pair)
}

func TestExecutionManager_GetPendingExecutionResults(t *testing.T) {
	t.Parallel()

	args := createMockArgs()
	expectedResults := []data.BaseExecutionResultHandler{
		&block.ExecutionResult{},
	}
	args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
		GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
			return expectedResults, nil
		},
	}
	em, _ := executionManager.NewExecutionManager(args)

	results, err := em.GetPendingExecutionResults()
	require.NoError(t, err)
	require.Equal(t, expectedResults, results)
}

func TestExecutionManager_SetLastNotarizedResult(t *testing.T) {
	t.Parallel()

	args := createMockArgs()
	setLastNotarizedCalled := false
	args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
		SetLastNotarizedResultCalled: func(executionResult data.BaseExecutionResultHandler) error {
			setLastNotarizedCalled = true
			return nil
		},
	}
	em, _ := executionManager.NewExecutionManager(args)

	execResult := &block.ExecutionResult{}
	err := em.SetLastNotarizedResult(execResult)
	require.NoError(t, err)
	require.True(t, setLastNotarizedCalled)
}

func TestExecutionManager_CleanConfirmedExecutionResults(t *testing.T) {
	t.Parallel()

	args := createMockArgs()
	cleanCalled := false
	args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
		CleanConfirmedExecutionResultsCalled: func(header data.HeaderHandler) error {
			cleanCalled = true
			return nil
		},
	}
	em, _ := executionManager.NewExecutionManager(args)

	header := &block.Header{Nonce: 1}
	err := em.CleanConfirmedExecutionResults(header)
	require.NoError(t, err)
	require.True(t, cleanCalled)
}

func TestExecutionManager_CleanConfirmedExecutionResultsIsSerializedWithRemoval(t *testing.T) {
	removalHasWatermark := make(chan struct{})
	releaseRemoval := make(chan struct{})
	cleanEntered := make(chan struct{})
	cleanStarted := make(chan struct{})

	lastNotarized := &block.BaseExecutionResult{
		HeaderNonce: 5,
		HeaderHash:  []byte("hash 5"),
	}
	args := createMockArgs()
	args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
		GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
			close(removalHasWatermark)
			<-releaseRemoval
			return lastNotarized, nil
		},
		RemoveFromNonceCalled: func(_ uint64) error {
			return nil
		},
		GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
			return nil, nil
		},
		CleanConfirmedExecutionResultsCalled: func(_ data.HeaderHandler) error {
			close(cleanEntered)
			return nil
		},
	}
	args.Headers = &pool.HeadersPoolStub{
		GetHeaderByHashCalled: func(_ []byte) (data.HeaderHandler, error) {
			return &block.HeaderV3{Nonce: 5}, nil
		},
	}
	em, err := executionManager.NewExecutionManager(args)
	require.NoError(t, err)
	require.NoError(t, em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{}))

	removeDone := make(chan error, 1)
	go func() {
		removeDone <- em.RemoveAtNonceAndHigher(6)
	}()

	select {
	case <-removalHasWatermark:
	case <-time.After(time.Second):
		require.FailNow(t, "removal did not reach the synchronization point")
	}

	cleanDone := make(chan error, 1)
	go func() {
		close(cleanStarted)
		cleanDone <- em.CleanConfirmedExecutionResults(&block.HeaderV3{})
	}()
	<-cleanStarted

	select {
	case <-cleanEntered:
		require.FailNow(t, "cleanup entered while removal held the manager lock")
	case <-time.After(50 * time.Millisecond):
	}
	close(releaseRemoval)

	select {
	case err = <-removeDone:
		require.NoError(t, err)
	case <-time.After(time.Second):
		require.FailNow(t, "removal did not complete")
	}
	select {
	case err = <-cleanDone:
		require.NoError(t, err)
	case <-time.After(time.Second):
		require.FailNow(t, "cleanup did not complete")
	}
}

func TestExecutionManager_RemoveAtNonceAndHigher(t *testing.T) {
	t.Parallel()

	t.Run("closed manager should not access the tracker", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
				require.Fail(t, "tracker should not be queried")
				return nil, nil
			},
		}
		em, _ := executionManager.NewExecutionManager(args)
		err := em.Close()
		require.NoError(t, err)

		err = em.RemoveAtNonceAndHigher(5)
		require.ErrorIs(t, err, process.ErrProcessClosed)
	})

	t.Run("error getting last notarized result should error", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
				return nil, errExpected
			},
		}
		em, _ := executionManager.NewExecutionManager(args)

		err := em.RemoveAtNonceAndHigher(5)
		require.Equal(t, errExpected, err)
	})

	t.Run("nonce lower than last notarized should adjust nonce", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		pauseCalled := false
		resumeCalled := false
		removeFromNonceCalled := false

		lastNotarizedExecResult := &block.ExecutionResult{
			BaseExecutionResult: &block.BaseExecutionResult{
				HeaderNonce: 10,
				HeaderHash:  []byte("hash10"),
				RootHash:    []byte("root10"),
			},
		}
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
				return lastNotarizedExecResult, nil
			},
			RemoveFromNonceCalled: func(nonce uint64) error {
				removeFromNonceCalled = true
				require.Equal(t, uint64(11), nonce)
				return nil
			},
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return []data.BaseExecutionResultHandler{}, nil
			},
		}
		args.BlocksCache = &processMocks.BlocksCacheMock{
			RemoveAtNonceAndHigherCalled: func(nonce uint64) []uint64 {
				// Should be adjusted to lastNotarizedNonce + 1 = 11
				require.Equal(t, uint64(11), nonce)
				return []uint64{11}
			},
		}
		header := &block.Header{Nonce: 10}
		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				return header, nil
			},
		}
		chainMock := &testscommon.ChainHandlerMock{}
		args.BlockChain = chainMock

		em, _ := executionManager.NewExecutionManager(args)
		mockExecutor := &processMocks.HeadersExecutorMock{
			PauseExecutionCalled: func(fromNonce uint64) {
				pauseCalled = true
				require.Equal(t, uint64(11), fromNonce)
			},
			ResumeExecutionCalled: func() {
				resumeCalled = true
			},
		}
		_ = em.SetHeadersExecutor(mockExecutor)

		err := em.RemoveAtNonceAndHigher(5) // Lower than last notarized (10)
		require.NoError(t, err)
		require.True(t, pauseCalled)
		require.True(t, resumeCalled)
		require.True(t, removeFromNonceCalled)

		// Verify blockchain was updated to last notarized state
		nonce, hash, rootHash := chainMock.GetLastExecutedBlockInfo()
		require.Equal(t, uint64(10), nonce)
		require.Equal(t, []byte("hash10"), hash)
		require.Equal(t, []byte("root10"), rootHash)
	})

	t.Run("nonce still in cache should still perform cleanup", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		pauseCalled := false
		resumeCalled := false
		removeFromNonceCalled := false

		lastNotarizedExecResult := &block.ExecutionResult{
			BaseExecutionResult: &block.BaseExecutionResult{
				HeaderNonce: 9,
				HeaderHash:  []byte("hash9"),
				RootHash:    []byte("root9"),
			},
		}
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
				return lastNotarizedExecResult, nil
			},
			RemoveFromNonceCalled: func(nonce uint64) error {
				removeFromNonceCalled = true
				require.Equal(t, uint64(10), nonce)
				return nil
			},
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return []data.BaseExecutionResultHandler{}, nil
			},
		}
		args.BlocksCache = &processMocks.BlocksCacheMock{
			RemoveAtNonceAndHigherCalled: func(nonce uint64) []uint64 {
				require.Equal(t, uint64(10), nonce)
				// First removed nonce matches the requested nonce (block still in cache)
				return []uint64{10, 11, 12}
			},
		}
		header := &block.Header{Nonce: 9}
		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				return header, nil
			},
		}
		chainMock := &testscommon.ChainHandlerMock{}
		args.BlockChain = chainMock

		em, _ := executionManager.NewExecutionManager(args)
		mockExecutor := &processMocks.HeadersExecutorMock{
			PauseExecutionCalled: func(_ uint64) {
				pauseCalled = true
			},
			ResumeExecutionCalled: func() {
				resumeCalled = true
			},
		}
		_ = em.SetHeadersExecutor(mockExecutor)

		err := em.RemoveAtNonceAndHigher(10)
		require.NoError(t, err)
		require.True(t, pauseCalled)
		require.True(t, resumeCalled)
		require.True(t, removeFromNonceCalled)

		// Verify blockchain was updated to last notarized state
		nonce, hash, rootHash := chainMock.GetLastExecutedBlockInfo()
		require.Equal(t, uint64(9), nonce)
		require.Equal(t, []byte("hash9"), hash)
		require.Equal(t, []byte("root9"), rootHash)

		retLastExecutionResult := chainMock.GetLastExecutionResult()
		require.Equal(t, lastNotarizedExecResult, retLastExecutionResult)
	})

	t.Run("nonce already popped should clean tracker and update blockchain", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		pauseCalled := false
		resumeCalled := false
		removeFromNonceCalled := false

		lastNotarizedExecResult := &block.ExecutionResult{
			BaseExecutionResult: &block.BaseExecutionResult{
				HeaderNonce: 5,
				HeaderHash:  []byte("hash5"),
				RootHash:    []byte("root5"),
			},
		}
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
				return lastNotarizedExecResult, nil
			},
			RemoveFromNonceCalled: func(nonce uint64) error {
				removeFromNonceCalled = true
				require.Equal(t, uint64(10), nonce)
				return nil
			},
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return []data.BaseExecutionResultHandler{}, nil
			},
		}
		args.BlocksCache = &processMocks.BlocksCacheMock{
			RemoveAtNonceAndHigherCalled: func(nonce uint64) []uint64 {
				require.Equal(t, uint64(10), nonce)
				// First removed nonce does NOT match the requested nonce
				return []uint64{11, 12}
			},
		}
		header := &block.Header{Nonce: 5}
		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				return header, nil
			},
		}
		chainMock := &testscommon.ChainHandlerMock{}
		args.BlockChain = chainMock

		em, _ := executionManager.NewExecutionManager(args)
		mockExecutor := &processMocks.HeadersExecutorMock{
			PauseExecutionCalled: func(_ uint64) {
				pauseCalled = true
			},
			ResumeExecutionCalled: func() {
				resumeCalled = true
			},
		}
		_ = em.SetHeadersExecutor(mockExecutor)

		err := em.RemoveAtNonceAndHigher(10)
		require.NoError(t, err)
		require.True(t, pauseCalled)
		require.True(t, resumeCalled)
		require.True(t, removeFromNonceCalled)

		// Verify blockchain was updated
		nonce, hash, rootHash := chainMock.GetLastExecutedBlockInfo()
		require.Equal(t, uint64(5), nonce)
		require.Equal(t, []byte("hash5"), hash)
		require.Equal(t, []byte("root5"), rootHash)

		retLastExecutionResult := chainMock.GetLastExecutionResult()
		require.Equal(t, lastNotarizedExecResult, retLastExecutionResult)
	})

	t.Run("nonce in cache and already processed should clean tracker and update blockchain", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		pauseCalled := false
		resumeCalled := false
		removeFromNonceCalled := false

		// Block at nonce 10 was processed, execution result exists as pending
		pendingExecResult := &block.BaseExecutionResult{
			HeaderNonce: 10,
			HeaderHash:  []byte("hash10"),
			RootHash:    []byte("root10"),
		}
		lastNotarizedExecResult := &block.ExecutionResult{
			BaseExecutionResult: &block.BaseExecutionResult{
				HeaderNonce: 9,
				HeaderHash:  []byte("hash9"),
				RootHash:    []byte("root9"),
			},
		}
		removePendingCalled := false
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
				return lastNotarizedExecResult, nil
			},
			RemoveFromNonceCalled: func(nonce uint64) error {
				removeFromNonceCalled = true
				require.Equal(t, uint64(10), nonce)
				removePendingCalled = true
				return nil
			},
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				if removePendingCalled {
					// after RemoveFromNonce, pending is empty
					return []data.BaseExecutionResultHandler{}, nil
				}
				// before removal, pending has the processed result
				return []data.BaseExecutionResultHandler{pendingExecResult}, nil
			},
		}
		args.BlocksCache = &processMocks.BlocksCacheMock{
			RemoveAtNonceAndHigherCalled: func(nonce uint64) []uint64 {
				require.Equal(t, uint64(10), nonce)
				// Block was still in cache but was already processed by headersExecutor
				return []uint64{10}
			},
		}
		header := &block.Header{Nonce: 9}
		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				return header, nil
			},
		}
		chainMock := &testscommon.ChainHandlerMock{}
		args.BlockChain = chainMock

		em, _ := executionManager.NewExecutionManager(args)
		mockExecutor := &processMocks.HeadersExecutorMock{
			PauseExecutionCalled: func(_ uint64) {
				pauseCalled = true
			},
			ResumeExecutionCalled: func() {
				resumeCalled = true
			},
		}
		_ = em.SetHeadersExecutor(mockExecutor)

		err := em.RemoveAtNonceAndHigher(10)
		require.NoError(t, err)
		require.True(t, pauseCalled)
		require.True(t, resumeCalled)
		require.True(t, removeFromNonceCalled)

		// Verify blockchain was rolled back to last notarized state
		nonce, hash, rootHash := chainMock.GetLastExecutedBlockInfo()
		require.Equal(t, uint64(9), nonce)
		require.Equal(t, []byte("hash9"), hash)
		require.Equal(t, []byte("root9"), rootHash)

		retLastExecutionResult := chainMock.GetLastExecutionResult()
		require.Equal(t, lastNotarizedExecResult, retLastExecutionResult)
	})

	t.Run("error from tracker remove should error", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
				return &block.ExecutionResult{
					BaseExecutionResult: &block.BaseExecutionResult{
						HeaderNonce: 5,
					},
				}, nil
			},
			RemoveFromNonceCalled: func(nonce uint64) error {
				return errExpected
			},
		}
		args.BlocksCache = &processMocks.BlocksCacheMock{
			RemoveAtNonceAndHigherCalled: func(nonce uint64) []uint64 {
				// First removed nonce does NOT match
				return []uint64{11, 12}
			},
		}
		em, _ := executionManager.NewExecutionManager(args)

		err := em.RemoveAtNonceAndHigher(10)
		require.Equal(t, errExpected, err)
	})

	t.Run("error getting header from pool should error", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
				return &block.ExecutionResult{
					BaseExecutionResult: &block.BaseExecutionResult{
						HeaderNonce: 5,
						HeaderHash:  []byte("hash5"),
					},
				}, nil
			},
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return []data.BaseExecutionResultHandler{}, nil
			},
		}
		args.BlocksCache = &processMocks.BlocksCacheMock{
			RemoveAtNonceAndHigherCalled: func(nonce uint64) []uint64 {
				return []uint64{11, 12}
			},
		}
		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				return nil, errExpected
			},
		}
		args.StorageService = &storageStubs.ChainStorerStub{
			GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
				return &storageStubs.StorerStub{
					GetCalled: func(key []byte) ([]byte, error) {
						return nil, errExpected
					},
				}, nil
			},
		}
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return &block.HeaderV3{
					Nonce: 10,
				}
			},
		}

		em, _ := executionManager.NewExecutionManager(args)

		err := em.RemoveAtNonceAndHigher(10)
		require.ErrorIs(t, err, process.ErrMissingHeader)
	})

	t.Run("with pending execution results should use last pending", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()

		lastExecutionResult := &block.ExecutionResult{
			BaseExecutionResult: &block.BaseExecutionResult{
				HeaderNonce: 7,
				HeaderHash:  []byte("hash7"),
				RootHash:    []byte("root7"),
			},
		}
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
				return &block.ExecutionResult{
					BaseExecutionResult: &block.BaseExecutionResult{
						HeaderNonce: 5,
						HeaderHash:  []byte("hash5"),
						RootHash:    []byte("root5"),
					},
				}, nil
			},
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return []data.BaseExecutionResultHandler{
					&block.ExecutionResult{
						BaseExecutionResult: &block.BaseExecutionResult{
							HeaderNonce: 6,
							HeaderHash:  []byte("hash6"),
							RootHash:    []byte("root6"),
						},
					},
					lastExecutionResult,
				}, nil
			},
		}
		args.BlocksCache = &processMocks.BlocksCacheMock{
			RemoveAtNonceAndHigherCalled: func(nonce uint64) []uint64 {
				return []uint64{11, 12}
			},
		}
		header := &block.Header{Nonce: 7}
		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				require.Equal(t, []byte("hash7"), hash)
				return header, nil
			},
		}
		chainMock := &testscommon.ChainHandlerMock{}
		args.BlockChain = chainMock

		em, _ := executionManager.NewExecutionManager(args)

		err := em.RemoveAtNonceAndHigher(10)
		require.NoError(t, err)

		// Verify blockchain was updated with last pending
		nonce, hash, rootHash := chainMock.GetLastExecutedBlockInfo()
		require.Equal(t, uint64(7), nonce)
		require.Equal(t, []byte("hash7"), hash)
		require.Equal(t, []byte("root7"), rootHash)

		lastExecHeader := chainMock.GetLastExecutedBlockHeader()
		require.Equal(t, header, lastExecHeader)

		retLastExecutionResult := chainMock.GetLastExecutionResult()
		require.Equal(t, lastExecutionResult, retLastExecutionResult)
	})

	t.Run("error getting pending execution results should error", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		blockchainLastExec := &block.BaseExecutionResult{HeaderNonce: 8, HeaderHash: []byte("hash8")}
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				return blockchainLastExec
			},
		}
		lastNotarized := &block.ExecutionResult{
			BaseExecutionResult: &block.BaseExecutionResult{
				HeaderNonce: 5,
				HeaderHash:  []byte("hash5"),
			},
		}
		var cleanedWith data.BaseExecutionResultHandler
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
				return lastNotarized, nil
			},
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return nil, errExpected
			},
			CleanCalled: func(lastNotarizedResult data.BaseExecutionResultHandler) {
				cleanedWith = lastNotarizedResult
			},
		}
		wasCacheCleaned := false
		args.BlocksCache = &processMocks.BlocksCacheMock{
			RemoveAtNonceAndHigherCalled: func(nonce uint64) []uint64 {
				// First removed nonce does NOT match
				return []uint64{11, 12}
			},
			CleanCalled: func() {
				wasCacheCleaned = true
			},
		}
		em, _ := executionManager.NewExecutionManager(args)
		wasPauseExecutionCalled := false
		wasResumeExecutionCalled := false
		err := em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{
			PauseExecutionCalled: func(_ uint64) {
				wasPauseExecutionCalled = true
			},
			ResumeExecutionCalled: func() {
				wasResumeExecutionCalled = true
			},
		})
		require.NoError(t, err)

		err = em.RemoveAtNonceAndHigher(10)
		require.Equal(t, errExpected, err)
		require.True(t, wasPauseExecutionCalled)
		require.True(t, wasResumeExecutionCalled)
		require.True(t, wasCacheCleaned)
		require.Equal(t, lastNotarized, cleanedWith)
	})
}

func TestExecutionManager_RewindExecutionStateToTip(t *testing.T) {
	t.Parallel()

	newTip := &block.HeaderV3{
		Nonce: 9,
		LastExecutionResult: &block.ExecutionResultInfo{
			ExecutionResult: &block.BaseExecutionResult{
				HeaderNonce: 7,
				HeaderHash:  []byte("hash7"),
				RootHash:    []byte("root7"),
			},
		},
		ExecutionResults: []*block.ExecutionResult{
			{
				BaseExecutionResult: &block.BaseExecutionResult{
					HeaderNonce: 7,
					HeaderHash:  []byte("hash7"),
					RootHash:    []byte("root7"),
				},
				ReceiptsHash:    []byte("receipts7"),
				ExecutedTxCount: 11,
			},
		},
	}

	t.Run("nil header should error", func(t *testing.T) {
		t.Parallel()

		em, _ := executionManager.NewExecutionManager(createMockArgs())

		err := em.RewindExecutionStateToTip(nil, nil)
		require.Equal(t, process.ErrNilHeaderHandler, err)
	})

	t.Run("header without last execution result should error", func(t *testing.T) {
		t.Parallel()

		em, _ := executionManager.NewExecutionManager(createMockArgs())

		err := em.RewindExecutionStateToTip(&block.HeaderV3{Nonce: 9}, []byte("hash9"))
		require.Error(t, err)
	})

	t.Run("closed manager should not resolve or rewind state", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(_ []byte) (data.HeaderHandler, error) {
				require.Fail(t, "header should not be resolved")
				return nil, nil
			},
		}
		em, _ := executionManager.NewExecutionManager(args)
		err := em.Close()
		require.NoError(t, err)

		err = em.RewindExecutionStateToTip(newTip, []byte("hash9"))
		require.ErrorIs(t, err, process.ErrProcessClosed)
	})

	t.Run("shard rewind keeps the full execution result and realigns blockchain", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		pauseCalled := false
		resumeCalled := false
		cacheCleaned := false
		var rewoundWith data.BaseExecutionResultHandler
		var rewoundTipNonce uint64

		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			CleanCalled: func(lastNotarizedResult data.BaseExecutionResultHandler) {
				require.Fail(t, "generic clean should not be used during rewind")
			},
			RewindCalled: func(lastNotarizedResult data.BaseExecutionResultHandler, chainTipNonce uint64) {
				rewoundWith = lastNotarizedResult
				rewoundTipNonce = chainTipNonce
			},
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return []data.BaseExecutionResultHandler{}, nil
			},
		}
		args.BlocksCache = &processMocks.BlocksCacheMock{
			CleanCalled: func() {
				cacheCleaned = true
			},
		}
		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				require.Equal(t, []byte("hash7"), hash)
				return &block.HeaderV3{Nonce: 7}, nil
			},
		}
		chainMock := &testscommon.ChainHandlerMock{}
		args.BlockChain = chainMock

		em, _ := executionManager.NewExecutionManager(args)
		_ = em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{
			PauseExecutionCalled: func(fromNonce uint64) {
				require.Equal(t, uint64(0), fromNonce, "the whole queue is dropped")
				pauseCalled = true
			},
			ResumeExecutionCalled: func() {
				resumeCalled = true
			},
		})

		err := em.RewindExecutionStateToTip(newTip, []byte("hash9"))
		require.NoError(t, err)
		require.True(t, pauseCalled)
		require.True(t, resumeCalled)
		require.True(t, cacheCleaned)
		require.NotNil(t, rewoundWith)
		require.Same(t, newTip.ExecutionResults[0], rewoundWith)
		require.Equal(t, uint64(7), rewoundWith.GetHeaderNonce())
		require.Equal(t, []byte("hash7"), rewoundWith.GetHeaderHash())
		require.Equal(t, newTip.GetNonce(), rewoundTipNonce)
		fullShardResult, ok := chainMock.GetLastExecutionResult().(data.ExecutionResultHandler)
		require.True(t, ok)
		require.Equal(t, []byte("receipts7"), fullShardResult.GetReceiptsHash())
		require.Equal(t, uint64(11), fullShardResult.GetExecutedTxCount())

		nonce, hash, rootHash := chainMock.GetLastExecutedBlockInfo()
		require.Equal(t, uint64(7), nonce)
		require.Equal(t, []byte("hash7"), hash)
		require.Equal(t, []byte("root7"), rootHash)
	})

	t.Run("metachain rewind keeps the full execution result", func(t *testing.T) {
		t.Parallel()

		fullResult := &block.MetaExecutionResult{
			ExecutionResult: &block.BaseMetaExecutionResult{
				BaseExecutionResult: &block.BaseExecutionResult{
					HeaderHash:  []byte("metaHash113003"),
					HeaderNonce: 113003,
					HeaderRound: 113202,
					HeaderEpoch: 115,
					RootHash:    []byte("metaRoot113003"),
				},
				ValidatorStatsRootHash: []byte("validatorStatsRoot"),
			},
			ReceiptsHash:    []byte("receiptsHash"),
			ExecutedTxCount: 42,
		}
		tip := &block.MetaBlockV3{
			Nonce: 113004,
			Round: 113204,
			LastExecutionResult: &block.MetaExecutionResultInfo{
				NotarizedInRound: 113204,
				ExecutionResult: &block.BaseMetaExecutionResult{
					BaseExecutionResult: &block.BaseExecutionResult{
						HeaderHash:  []byte("metaHash113003"),
						HeaderNonce: 113003,
						HeaderRound: 113202,
						HeaderEpoch: 115,
						RootHash:    []byte("metaRoot113003"),
					},
					ValidatorStatsRootHash: []byte("validatorStatsRoot"),
				},
			},
			ExecutionResults: []*block.MetaExecutionResult{fullResult},
		}

		args := createMockArgs()
		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				require.Equal(t, []byte("metaHash113003"), hash)
				return &block.MetaBlockV3{Nonce: 113003}, nil
			},
		}
		chainMock := &testscommon.ChainHandlerMock{}
		args.BlockChain = chainMock

		em, err := executionManager.NewExecutionManager(args)
		require.NoError(t, err)
		require.NoError(t, em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{}))

		err = em.RewindExecutionStateToTip(tip, []byte("metaHash113004"))
		require.NoError(t, err)
		require.Same(t, fullResult, chainMock.GetLastExecutionResult())
		_, ok := chainMock.GetLastExecutionResult().(data.MetaExecutionResultHandler)
		require.True(t, ok)
	})

	t.Run("finds a full execution result carried by an earlier header", func(t *testing.T) {
		t.Parallel()

		fullResult := &block.ExecutionResult{
			BaseExecutionResult: &block.BaseExecutionResult{
				HeaderHash:  []byte("hash7"),
				HeaderNonce: 7,
				HeaderRound: 17,
				RootHash:    []byte("root7"),
			},
			ReceiptsHash: []byte("receipts7"),
		}
		carrier := &block.HeaderV3{
			Nonce:            9,
			Round:            20,
			PrevHash:         []byte("hash8"),
			ExecutionResults: []*block.ExecutionResult{fullResult},
		}
		header10 := &block.HeaderV3{Nonce: 10, PrevHash: []byte("hash9")}
		tip := &block.HeaderV3{
			Nonce:    11,
			PrevHash: []byte("hash10"),
			LastExecutionResult: &block.ExecutionResultInfo{
				NotarizedInRound: 20,
				ExecutionResult: &block.BaseExecutionResult{
					HeaderHash:  []byte("hash7"),
					HeaderNonce: 7,
					HeaderRound: 17,
					RootHash:    []byte("root7"),
				},
			},
		}

		args := createMockArgs()
		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				switch string(hash) {
				case "hash7":
					return &block.HeaderV3{Nonce: 7}, nil
				case "hash10":
					return header10, nil
				case "hash9":
					return carrier, nil
				default:
					return nil, errExpected
				}
			},
		}
		chainMock := &testscommon.ChainHandlerMock{}
		args.BlockChain = chainMock

		em, err := executionManager.NewExecutionManager(args)
		require.NoError(t, err)
		require.NoError(t, em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{}))

		err = em.RewindExecutionStateToTip(tip, []byte("hash11"))
		require.NoError(t, err)
		require.Same(t, fullResult, chainMock.GetLastExecutionResult())
	})

	t.Run("finds a full metachain execution result carried by an earlier header", func(t *testing.T) {
		t.Parallel()

		baseResult := &block.BaseMetaExecutionResult{
			BaseExecutionResult: &block.BaseExecutionResult{
				HeaderHash:  []byte("metaHash7"),
				HeaderNonce: 7,
				HeaderRound: 17,
				RootHash:    []byte("metaRoot7"),
			},
			ValidatorStatsRootHash: []byte("validatorStatsRoot7"),
		}
		fullResult := &block.MetaExecutionResult{
			ExecutionResult: baseResult,
			ReceiptsHash:    []byte("receipts7"),
		}
		carrier := &block.MetaBlockV3{
			Nonce:            9,
			Round:            20,
			PrevHash:         []byte("metaHash8"),
			ExecutionResults: []*block.MetaExecutionResult{fullResult},
		}
		header10 := &block.MetaBlockV3{Nonce: 10, PrevHash: []byte("metaHash9")}
		tip := &block.MetaBlockV3{
			Nonce:    11,
			PrevHash: []byte("metaHash10"),
			LastExecutionResult: &block.MetaExecutionResultInfo{
				NotarizedInRound: 20,
				ExecutionResult:  baseResult,
			},
		}

		args := createMockArgs()
		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				switch string(hash) {
				case "metaHash7":
					return &block.MetaBlockV3{Nonce: 7}, nil
				case "metaHash10":
					return header10, nil
				case "metaHash9":
					return carrier, nil
				default:
					return nil, errExpected
				}
			},
		}
		chainMock := &testscommon.ChainHandlerMock{}
		args.BlockChain = chainMock

		em, err := executionManager.NewExecutionManager(args)
		require.NoError(t, err)
		require.NoError(t, em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{}))

		err = em.RewindExecutionStateToTip(tip, []byte("metaHash11"))
		require.NoError(t, err)
		require.Same(t, fullResult, chainMock.GetLastExecutionResult())
	})

	t.Run("invalid execution result nonce fails without mutating state", func(t *testing.T) {
		t.Parallel()

		tip := &block.HeaderV3{
			Nonce: 7,
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{
					HeaderHash:  []byte("hash7"),
					HeaderNonce: 7,
				},
			},
		}
		rewindCalled := false
		args := createMockArgs()
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			RewindCalled: func(data.BaseExecutionResultHandler, uint64) {
				rewindCalled = true
			},
		}
		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				require.Equal(t, []byte("hash7"), hash)
				return &block.HeaderV3{Nonce: 7}, nil
			},
		}

		em, err := executionManager.NewExecutionManager(args)
		require.NoError(t, err)
		require.NoError(t, em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{}))

		err = em.RewindExecutionStateToTip(tip, []byte("tipHash"))
		require.ErrorIs(t, err, process.ErrInvalidLastExecutionResult)
		require.False(t, rewindCalled)
	})

	t.Run("invalid ancestry fails without mutating state", func(t *testing.T) {
		t.Parallel()

		testCases := []struct {
			name           string
			previousHeader data.HeaderHandler
		}{
			{
				name:           "wrong shard",
				previousHeader: &block.HeaderV3{Nonce: 9, ShardID: 1},
			},
			{
				name:           "non consecutive nonce",
				previousHeader: &block.HeaderV3{Nonce: 8},
			},
		}

		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				tip := &block.HeaderV3{
					Nonce:    10,
					PrevHash: []byte("hash9"),
					LastExecutionResult: &block.ExecutionResultInfo{
						ExecutionResult: &block.BaseExecutionResult{
							HeaderHash:  []byte("hash7"),
							HeaderNonce: 7,
						},
					},
				}
				rewindCalled := false
				args := createMockArgs()
				args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
					RewindCalled: func(data.BaseExecutionResultHandler, uint64) {
						rewindCalled = true
					},
				}
				args.Headers = &pool.HeadersPoolStub{
					GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
						if bytes.Equal(hash, []byte("hash7")) {
							return &block.HeaderV3{Nonce: 7}, nil
						}
						return testCase.previousHeader, nil
					},
				}

				em, err := executionManager.NewExecutionManager(args)
				require.NoError(t, err)
				require.NoError(t, em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{}))

				err = em.RewindExecutionStateToTip(tip, []byte("tipHash"))
				require.ErrorIs(t, err, process.ErrInvalidLastExecutionResult)
				require.False(t, rewindCalled)
			})
		}
	})

	t.Run("invalid execution result type fails without mutating state", func(t *testing.T) {
		t.Parallel()

		tip := &testscommon.HeaderHandlerStub{
			RoundField: 18,
			GetNonceCalled: func() uint64 {
				return 8
			},
			GetShardIDCalled: func() uint32 {
				return 0
			},
			IsHeaderV3Called: func() bool {
				return true
			},
			GetLastExecutionResultHandlerCalled: func() data.LastExecutionResultHandler {
				return &block.ExecutionResultInfo{
					NotarizedInRound: 18,
					ExecutionResult: &block.BaseExecutionResult{
						HeaderHash:  []byte("hash7"),
						HeaderNonce: 7,
					},
				}
			},
			GetExecutionResultsHandlersCalled: func() []data.BaseExecutionResultHandler {
				return []data.BaseExecutionResultHandler{
					&block.MetaExecutionResult{
						ExecutionResult: &block.BaseMetaExecutionResult{
							BaseExecutionResult: &block.BaseExecutionResult{
								HeaderHash:  []byte("hash7"),
								HeaderNonce: 7,
							},
						},
					},
				}
			},
		}
		rewindCalled := false
		args := createMockArgs()
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			RewindCalled: func(data.BaseExecutionResultHandler, uint64) {
				rewindCalled = true
			},
		}
		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				require.Equal(t, []byte("hash7"), hash)
				return &block.HeaderV3{Nonce: 7}, nil
			},
		}

		em, err := executionManager.NewExecutionManager(args)
		require.NoError(t, err)
		require.NoError(t, em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{}))

		err = em.RewindExecutionStateToTip(tip, []byte("tipHash"))
		require.ErrorIs(t, err, process.ErrWrongTypeAssertion)
		require.False(t, rewindCalled)
	})

	t.Run("previous header resolution failure does not mutate state", func(t *testing.T) {
		t.Parallel()

		testCases := []struct {
			name           string
			previousHeader data.HeaderHandler
			previousError  error
			expectedError  error
		}{
			{
				name:          "missing header",
				previousError: errExpected,
			},
			{
				name: "nil header",
				previousHeader: func() data.HeaderHandler {
					var nilHeader *block.HeaderV3
					return nilHeader
				}(),
				expectedError: process.ErrNilHeaderHandler,
			},
		}

		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				tip := &block.HeaderV3{
					Nonce:    10,
					PrevHash: []byte("hash9"),
					LastExecutionResult: &block.ExecutionResultInfo{
						ExecutionResult: &block.BaseExecutionResult{
							HeaderHash:  []byte("hash7"),
							HeaderNonce: 7,
						},
					},
				}
				rewindCalled := false
				cacheCleaned := false
				args := createMockArgs()
				args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
					RewindCalled: func(data.BaseExecutionResultHandler, uint64) {
						rewindCalled = true
					},
				}
				args.BlocksCache = &processMocks.BlocksCacheMock{
					CleanCalled: func() {
						cacheCleaned = true
					},
				}
				args.Headers = &pool.HeadersPoolStub{
					GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
						if bytes.Equal(hash, []byte("hash7")) {
							return &block.HeaderV3{Nonce: 7}, nil
						}
						return testCase.previousHeader, testCase.previousError
					},
				}
				args.StorageService = &storageStubs.ChainStorerStub{
					GetStorerCalled: func(dataRetriever.UnitType) (storage.Storer, error) {
						return &storageStubs.StorerStub{
							GetCalled: func([]byte) ([]byte, error) {
								return nil, errExpected
							},
						}, nil
					},
				}

				em, err := executionManager.NewExecutionManager(args)
				require.NoError(t, err)
				require.NoError(t, em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{}))

				err = em.RewindExecutionStateToTip(tip, []byte("tipHash"))
				if testCase.expectedError != nil {
					require.ErrorIs(t, err, testCase.expectedError)
				} else {
					require.Error(t, err)
				}
				require.False(t, rewindCalled)
				require.False(t, cacheCleaned)
			})
		}
	})

	t.Run("loads the metachain ancestry from storage", func(t *testing.T) {
		t.Parallel()

		baseResult := &block.BaseMetaExecutionResult{
			BaseExecutionResult: &block.BaseExecutionResult{
				HeaderHash:  []byte("metaHash7"),
				HeaderNonce: 7,
				HeaderRound: 17,
				RootHash:    []byte("metaRoot7"),
			},
			ValidatorStatsRootHash: []byte("validatorStatsRoot7"),
		}
		carrier := &block.MetaBlockV3{
			Nonce:    9,
			Round:    20,
			PrevHash: []byte("metaHash8"),
			LastExecutionResult: &block.MetaExecutionResultInfo{
				ExecutionResult: &block.BaseMetaExecutionResult{
					BaseExecutionResult: &block.BaseExecutionResult{},
				},
			},
			ExecutionResults: []*block.MetaExecutionResult{
				{
					ExecutionResult: baseResult,
					ReceiptsHash:    []byte("receipts7"),
					ExecutedTxCount: 11,
				},
			},
		}
		anchor := &block.MetaBlockV3{
			Nonce: 7,
			LastExecutionResult: &block.MetaExecutionResultInfo{
				ExecutionResult: &block.BaseMetaExecutionResult{
					BaseExecutionResult: &block.BaseExecutionResult{},
				},
			},
		}
		tip := &block.MetaBlockV3{
			Nonce:    10,
			PrevHash: []byte("metaHash9"),
			LastExecutionResult: &block.MetaExecutionResultInfo{
				NotarizedInRound: 20,
				ExecutionResult:  baseResult,
			},
		}
		marshaller := &mock.MarshalizerMock{}
		anchorBytes, err := marshaller.Marshal(anchor)
		require.NoError(t, err)
		carrierBytes, err := marshaller.Marshal(carrier)
		require.NoError(t, err)

		args := createMockArgs()
		args.Marshaller = marshaller
		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func([]byte) (data.HeaderHandler, error) {
				return nil, errExpected
			},
		}
		args.StorageService = &storageStubs.ChainStorerStub{
			GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
				require.Equal(t, dataRetriever.MetaBlockUnit, unitType)
				return &storageStubs.StorerStub{
					GetCalled: func(hash []byte) ([]byte, error) {
						switch string(hash) {
						case "metaHash7":
							return anchorBytes, nil
						case "metaHash9":
							return carrierBytes, nil
						default:
							return nil, errExpected
						}
					},
				}, nil
			},
		}
		chainMock := &testscommon.ChainHandlerMock{}
		args.BlockChain = chainMock

		em, err := executionManager.NewExecutionManager(args)
		require.NoError(t, err)
		require.NoError(t, em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{}))

		err = em.RewindExecutionStateToTip(tip, []byte("metaHash10"))
		require.NoError(t, err)
		restoredResult, ok := chainMock.GetLastExecutionResult().(*block.MetaExecutionResult)
		require.True(t, ok)
		require.Equal(t, []byte("receipts7"), restoredResult.GetReceiptsHash())
		require.Equal(t, uint64(11), restoredResult.GetExecutedTxCount())
	})

	t.Run("V3 tip referencing a legacy header keeps the compact transition anchor", func(t *testing.T) {
		t.Parallel()

		tip := &block.HeaderV3{
			Nonce: 8,
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{
					HeaderHash:  []byte("legacyHash7"),
					HeaderNonce: 7,
					RootHash:    []byte("legacyRoot7"),
				},
			},
		}
		legacyHeader := &block.HeaderV2{Header: &block.Header{Nonce: 7}}

		args := createMockArgs()
		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				require.Equal(t, []byte("legacyHash7"), hash)
				return legacyHeader, nil
			},
		}
		chainMock := &testscommon.ChainHandlerMock{}
		args.BlockChain = chainMock

		em, err := executionManager.NewExecutionManager(args)
		require.NoError(t, err)
		require.NoError(t, em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{}))

		err = em.RewindExecutionStateToTip(tip, []byte("hash8"))
		require.NoError(t, err)
		require.Same(t, legacyHeader, chainMock.GetLastExecutedBlockHeader())
		require.IsType(t, &block.BaseExecutionResult{}, chainMock.GetLastExecutionResult())
	})

	t.Run("mismatching full V3 result fails without mutating state", func(t *testing.T) {
		t.Parallel()

		tip := &block.HeaderV3{
			Nonce: 8,
			LastExecutionResult: &block.ExecutionResultInfo{
				NotarizedInRound: 18,
				ExecutionResult: &block.BaseExecutionResult{
					HeaderHash:  []byte("hash7"),
					HeaderNonce: 7,
					RootHash:    []byte("expectedRoot7"),
				},
			},
			Round: 18,
			ExecutionResults: []*block.ExecutionResult{
				{
					BaseExecutionResult: &block.BaseExecutionResult{
						HeaderHash:  []byte("hash7"),
						HeaderNonce: 7,
						RootHash:    []byte("differentRoot7"),
					},
				},
			},
		}
		rewindCalled := false
		args := createMockArgs()
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			RewindCalled: func(data.BaseExecutionResultHandler, uint64) {
				rewindCalled = true
			},
		}
		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				require.Equal(t, []byte("hash7"), hash)
				return &block.HeaderV3{Nonce: 7}, nil
			},
		}

		em, err := executionManager.NewExecutionManager(args)
		require.NoError(t, err)
		require.NoError(t, em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{}))

		err = em.RewindExecutionStateToTip(tip, []byte("hash8"))
		require.ErrorIs(t, err, process.ErrInvalidLastExecutionResult)
		require.False(t, rewindCalled)
	})

	t.Run("missing full V3 result fails without mutating state", func(t *testing.T) {
		t.Parallel()

		tip := &block.HeaderV3{
			Nonce: 8,
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{
					HeaderHash:  []byte("hash7"),
					HeaderNonce: 7,
				},
			},
		}
		rewindCalled := false
		cacheCleaned := false
		args := createMockArgs()
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			RewindCalled: func(data.BaseExecutionResultHandler, uint64) {
				rewindCalled = true
			},
		}
		args.BlocksCache = &processMocks.BlocksCacheMock{
			CleanCalled: func() {
				cacheCleaned = true
			},
		}
		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				require.Equal(t, []byte("hash7"), hash)
				return &block.HeaderV3{Nonce: 7}, nil
			},
		}

		em, err := executionManager.NewExecutionManager(args)
		require.NoError(t, err)
		require.NoError(t, em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{}))

		err = em.RewindExecutionStateToTip(tip, []byte("hash8"))
		require.ErrorIs(t, err, process.ErrExecutionResultNotFound)
		require.False(t, rewindCalled)
		require.False(t, cacheCleaned)
	})

	t.Run("legacy tip should synthesize the execution anchor", func(t *testing.T) {
		t.Parallel()

		legacyTipHash := []byte("hash8")
		legacyTip := &block.HeaderV2{
			Header: &block.Header{
				Nonce:    8,
				Round:    12,
				Epoch:    2,
				RootHash: []byte("root8"),
			},
		}

		var rewoundWith data.BaseExecutionResultHandler
		var rewoundTipNonce uint64
		args := createMockArgs()
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			RewindCalled: func(lastNotarizedResult data.BaseExecutionResultHandler, chainTipNonce uint64) {
				rewoundWith = lastNotarizedResult
				rewoundTipNonce = chainTipNonce
			},
		}
		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(_ []byte) (data.HeaderHandler, error) {
				require.Fail(t, "legacy tip should not be resolved from the pool")
				return nil, nil
			},
		}
		chainMock := &testscommon.ChainHandlerMock{}
		args.BlockChain = chainMock

		em, _ := executionManager.NewExecutionManager(args)
		_ = em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{})

		err := em.RewindExecutionStateToTip(legacyTip, legacyTipHash)
		require.NoError(t, err)
		require.NotNil(t, rewoundWith)
		require.Equal(t, legacyTip.GetNonce(), rewoundTipNonce)
		require.Equal(t, legacyTip.GetNonce(), rewoundWith.GetHeaderNonce())
		require.Equal(t, legacyTip.GetRound(), rewoundWith.GetHeaderRound())
		require.Equal(t, legacyTip.GetEpoch(), rewoundWith.GetHeaderEpoch())
		require.Equal(t, legacyTipHash, rewoundWith.GetHeaderHash())
		require.Equal(t, legacyTip.GetRootHash(), rewoundWith.GetRootHash())
		require.Same(t, legacyTip, chainMock.GetLastExecutedBlockHeader())
		require.Same(t, rewoundWith, chainMock.GetLastExecutionResult())
	})

	t.Run("missing header for the new watermark should error without touching any state", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		pauseCalled := false
		resumeCalled := false
		rewindCalled := false

		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return []data.BaseExecutionResultHandler{}, nil
			},
			RewindCalled: func(lastNotarizedResult data.BaseExecutionResultHandler, chainTipNonce uint64) {
				rewindCalled = true
			},
		}
		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				return nil, errExpected
			},
		}
		args.StorageService = &storageStubs.ChainStorerStub{
			GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
				return &storageStubs.StorerStub{
					GetCalled: func(key []byte) ([]byte, error) {
						return nil, errExpected
					},
				}, nil
			},
		}

		em, _ := executionManager.NewExecutionManager(args)
		_ = em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{
			PauseExecutionCalled: func(fromNonce uint64) {
				require.Equal(t, uint64(0), fromNonce, "the whole queue is dropped")
				pauseCalled = true
			},
			ResumeExecutionCalled: func() {
				resumeCalled = true
			},
		})

		err := em.RewindExecutionStateToTip(newTip, []byte("hash9"))
		require.Error(t, err)
		// the header is resolved before any mutation, so the rewind is a no-op on failure
		require.False(t, rewindCalled)
		require.False(t, pauseCalled)
		require.False(t, resumeCalled)
	})

	t.Run("real tracker keeps committed hashes through the tip and removes the losing suffix", func(t *testing.T) {
		t.Parallel()

		discardedHashes := make([]string, 0, 4)
		tracker, err := executionTrack.NewExecutionResultsTracker(&processMocks.BlockProcessorStub{
			DiscardStateAccessesCalled: func(headerHash []byte) {
				discardedHashes = append(discardedHashes, string(headerHash))
			},
		})
		require.NoError(t, err)
		require.NoError(t, tracker.SetLastNotarizedResult(&block.BaseExecutionResult{
			HeaderHash:  []byte("hash8"),
			HeaderNonce: 8,
		}))

		addResult := func(nonce uint64, hash string) {
			added, addErr := tracker.AddExecutionResult(&block.BaseExecutionResult{
				HeaderHash:  []byte(hash),
				HeaderNonce: nonce,
			})
			require.NoError(t, addErr)
			require.True(t, added)
		}
		addResult(9, "hash9")
		addResult(10, "hash10")
		addResult(11, "hash11")
		addResult(12, "losingHash12")
		tracker.CleanOnConsensusReached([]byte("hash10"), &block.HeaderV3{Nonce: 10})
		tracker.CleanOnConsensusReached([]byte("hash11"), &block.HeaderV3{Nonce: 11})
		tracker.CleanOnConsensusReached([]byte("losingHash12"), &block.HeaderV3{Nonce: 12})

		cacheCleaned := false
		args := createMockArgs()
		args.ExecutionResultsTracker = tracker
		args.BlocksCache = &processMocks.BlocksCacheMock{
			CleanCalled: func() {
				cacheCleaned = true
			},
		}
		header9 := &block.HeaderV3{Nonce: 9}
		args.Headers = &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				require.Equal(t, []byte("hash9"), hash)
				return header9, nil
			},
		}
		chainMock := &testscommon.ChainHandlerMock{}
		args.BlockChain = chainMock

		em, err := executionManager.NewExecutionManager(args)
		require.NoError(t, err)
		require.NoError(t, em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{}))
		tip := &block.HeaderV3{
			Nonce: 11,
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{
					HeaderHash:  []byte("hash9"),
					HeaderNonce: 9,
					RootHash:    []byte("root9"),
				},
			},
			ExecutionResults: []*block.ExecutionResult{
				{
					BaseExecutionResult: &block.BaseExecutionResult{
						HeaderHash:  []byte("hash9"),
						HeaderNonce: 9,
						RootHash:    []byte("root9"),
					},
				},
			},
		}

		err = em.RewindExecutionStateToTip(tip, []byte("hash11"))
		require.NoError(t, err)
		require.True(t, cacheCleaned)
		require.Same(t, header9, chainMock.GetLastExecutedBlockHeader())
		require.Equal(t, uint64(9), chainMock.GetLastExecutionResult().GetHeaderNonce())
		require.ElementsMatch(t, []string{"hash9", "hash10", "hash11", "losingHash12"}, discardedHashes)

		added, err := tracker.AddExecutionResult(&block.BaseExecutionResult{
			HeaderHash:  []byte("otherHash10"),
			HeaderNonce: 10,
		})
		require.NoError(t, err)
		require.False(t, added)
		addResult(10, "hash10")
		addResult(11, "hash11")
		addResult(12, "canonicalHash12")
	})
}

func TestExecutionManager_Close(t *testing.T) {
	t.Parallel()

	t.Run("should work", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		executorCloseCalls := 0

		mockExecutor := &processMocks.HeadersExecutorMock{
			CloseCalled: func() error {
				executorCloseCalls++
				return nil
			},
		}
		em, _ := executionManager.NewExecutionManager(args)
		_ = em.SetHeadersExecutor(mockExecutor)

		err := em.Close()
		require.NoError(t, err)
		err = em.Close()
		require.NoError(t, err)
		require.Equal(t, 1, executorCloseCalls)
	})

	t.Run("error closing headers executor", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		mockExecutor := &processMocks.HeadersExecutorMock{
			CloseCalled: func() error {
				return errExpected
			},
		}
		em, _ := executionManager.NewExecutionManager(args)
		_ = em.SetHeadersExecutor(mockExecutor)

		err := em.Close()
		require.NoError(t, err)
	})
}

func TestExecutionManager_Concurrency(t *testing.T) {
	require.NotPanics(t, func() {
		t.Parallel()

		args := createMockArgs()
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return []data.BaseExecutionResultHandler{}, nil
			},
			GetLastNotarizedExecutionResultCalled: func() (data.BaseExecutionResultHandler, error) {
				return &block.ExecutionResult{}, nil
			},
		}
		args.BlockChain = &testscommon.ChainHandlerStub{}
		em, _ := executionManager.NewExecutionManager(args)

		const numCalls = 100
		wg := sync.WaitGroup{}
		wg.Add(numCalls)

		for i := 0; i < numCalls; i++ {
			go func(idx int) {
				defer wg.Done()

				switch idx % 6 {
				case 0:
					pair := cache.HeaderBodyPair{
						Header: &block.HeaderV3{Nonce: uint64(idx)},
						Body:   &block.Body{},
					}
					_ = em.AddPairForExecution(pair)
				case 1:
					_ = em.RemoveAtNonceAndHigher(uint64(idx))
				case 2:
					_, _ = em.GetPendingExecutionResults()
				case 3:
					_ = em.SetHeadersExecutor(&processMocks.HeadersExecutorMock{})
				case 4:
					_ = em.SetLastNotarizedResult(&block.BaseExecutionResult{})
				case 5:
					_ = em.CleanConfirmedExecutionResults(&block.HeaderV3{Nonce: uint64(idx)})
				case 6:
					require.Fail(t, "should not happen")
				}
			}(i)
		}

		wg.Wait()
	})
}

func TestExecutionManager_CleanOnConsensusReached(t *testing.T) {
	t.Parallel()

	t.Run("should call tracker and remove higher nonce blocks from cache", func(t *testing.T) {
		t.Parallel()

		trackerCalled := false
		var trackerHash []byte
		var trackerNonce uint64
		var removedNonce uint64

		args := createMockArgs()
		args.ExecutionResultsTracker = &processMocks.ExecutionTrackerStub{
			CleanOnConsensusReachedCalled: func(headerHash []byte, header data.HeaderHandler) {
				trackerCalled = true
				trackerHash = headerHash
				trackerNonce = header.GetNonce()
			},
		}
		args.BlocksCache = &processMocks.BlocksCacheMock{
			RemoveAtNonceAndHigherCalled: func(nonce uint64) []uint64 {
				removedNonce = nonce
				return []uint64{}
			},
		}

		em, err := executionManager.NewExecutionManager(args)
		require.NoError(t, err)

		committedNonce := uint64(10)
		committedHash := []byte("committedHash")
		em.CleanOnConsensusReached(committedHash, &block.HeaderV3{Nonce: committedNonce})

		require.True(t, trackerCalled)
		require.Equal(t, committedHash, trackerHash)
		require.Equal(t, committedNonce, trackerNonce)
		require.Equal(t, committedNonce+1, removedNonce)
	})
}
