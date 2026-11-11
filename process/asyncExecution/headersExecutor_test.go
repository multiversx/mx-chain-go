package asyncExecution

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	atomicCore "github.com/multiversx/mx-chain-core-go/core/atomic"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/stretchr/testify/require"

	"github.com/multiversx/mx-chain-go/config"

	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/asyncExecution/cache"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/processMocks"
)

var errExpected = errors.New("expected error")

func createMockArgs() ArgsHeadersExecutor {
	headerCache := cache.NewHeaderBodyCache(config.HeaderBodyCacheConfig{})

	return ArgsHeadersExecutor{
		BlocksCache:      headerCache,
		ExecutionTracker: &processMocks.ExecutionTrackerStub{},
		BlockProcessor:   &processMocks.BlockProcessorStub{},
		BlockChain: &testscommon.ChainHandlerStub{
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				return &block.BaseExecutionResult{}
			},
		},
		ProcessConfigsHandler: &testscommon.ProcessConfigsHandlerStub{
			GetMaxBlockProcessingTimeCalled: func(_ uint64) time.Duration {
				return time.Minute
			},
		},
	}
}

func TestNewHeadersExecutor(t *testing.T) {
	t.Parallel()

	t.Run("nil headers queue", func(t *testing.T) {
		args := createMockArgs()
		args.BlocksCache = nil

		_, err := NewHeadersExecutor(args)
		require.Equal(t, ErrNilHeadersCache, err)
	})

	t.Run("nil execution tracker", func(t *testing.T) {
		args := createMockArgs()
		args.ExecutionTracker = nil

		_, err := NewHeadersExecutor(args)
		require.Equal(t, ErrNilExecutionTracker, err)
	})

	t.Run("nil block processor", func(t *testing.T) {
		args := createMockArgs()
		args.BlockProcessor = nil

		_, err := NewHeadersExecutor(args)
		require.Equal(t, ErrNilBlockProcessor, err)
	})

	t.Run("nil chain handler", func(t *testing.T) {
		args := createMockArgs()
		args.BlockChain = nil

		_, err := NewHeadersExecutor(args)
		require.Equal(t, process.ErrNilBlockChain, err)
	})

	t.Run("nil process configs handler", func(t *testing.T) {
		args := createMockArgs()
		args.ProcessConfigsHandler = nil

		_, err := NewHeadersExecutor(args)
		require.Equal(t, process.ErrNilProcessConfigsHandler, err)
	})

	t.Run("should work", func(t *testing.T) {
		args := createMockArgs()

		executor, err := NewHeadersExecutor(args)
		require.NoError(t, err)
		require.NotNil(t, executor)
		require.False(t, executor.IsInterfaceNil())

		err = executor.Close()
		require.NoError(t, err)
	})
}

func TestHeadersExecutor_HandleProcessErrorContextCancelDuringBackoff(t *testing.T) {
	t.Parallel()

	args := createMockArgs()
	executor, err := NewHeadersExecutor(args)
	require.NoError(t, err)

	pair := cache.HeaderBodyPair{
		Header:     &block.HeaderV3{Nonce: 1},
		HeaderHash: []byte("hash"),
		Body:       &block.Body{},
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(2500 * time.Millisecond)
		cancel()
	}()

	// cancel lands inside the 4th backoff sleep (2.4s starting at t=2.1s); without a
	// context-aware sleep the call would return only after that sleep ends (~4.5s)
	start := time.Now()
	executor.handleProcessError(ctx, pair)
	elapsed := time.Since(start)
	require.Less(t, elapsed, 4*time.Second)
	require.GreaterOrEqual(t, elapsed, 2400*time.Millisecond)
}

func TestHeadersExecutor_PauseInterruptsRetryBackoff(t *testing.T) {
	args := createMockArgs()
	executor, err := NewHeadersExecutor(args)
	require.NoError(t, err)

	retryTimer := make(chan time.Time)
	waitDone := make(chan bool, 1)
	go func() {
		waitDone <- executor.waitForRetry(context.Background(), retryTimer)
	}()
	executor.pauseRequested <- struct{}{}

	select {
	case shouldRetry := <-waitDone:
		require.False(t, shouldRetry)
	case <-time.After(time.Second):
		require.FailNow(t, "pause request did not interrupt the retry wait")
	}
}

func TestHeadersExecutor_StartAndClose(t *testing.T) {
	t.Parallel()

	var prevHash = []byte("prevHash")
	calledProcessBlock := uint32(0)
	calledAddExecutionResult := uint32(0)
	args := createMockArgs()
	blocksCache := cache.NewHeaderBodyCache(config.HeaderBodyCacheConfig{})
	args.BlocksCache = blocksCache
	executedNonce := uint64(1)
	executedHash := prevHash
	args.BlockChain = &testscommon.ChainHandlerStub{
		GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
			return &block.HeaderV3{
				Nonce: executedNonce,
			}
		},
		GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
			return &block.BaseExecutionResult{
				HeaderNonce: executedNonce,
				HeaderHash:  executedHash,
			}
		},
		GetLastExecutedBlockInfoCalled: func() (uint64, []byte, []byte) {
			return executedNonce, executedHash, nil
		},
		SetLastExecutionInfoCalled: func(header data.HeaderHandler, result data.BaseExecutionResultHandler) {
			executedNonce = header.GetNonce()
			executedHash = result.GetHeaderHash()
		},
	}

	args.BlockProcessor = &processMocks.BlockProcessorStub{
		ProcessBlockProposalCalled: func(_ context.Context, handler data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
			atomic.AddUint32(&calledProcessBlock, 1)
			return &block.BaseExecutionResult{
				HeaderNonce: handler.GetNonce(),
				HeaderHash:  headerHash,
			}, nil
		},
	}
	args.ExecutionTracker = &processMocks.ExecutionTrackerStub{
		AddExecutionResultCalled: func(executionResult data.BaseExecutionResultHandler) (bool, error) {
			atomic.AddUint32(&calledAddExecutionResult, 1)
			return true, nil
		},
	}

	executor, err := NewHeadersExecutor(args)
	require.NoError(t, err)

	executor.StartExecution()

	err = blocksCache.AddOrReplace(cache.HeaderBodyPair{
		Header: &block.Header{
			Nonce:    2,
			PrevHash: prevHash,
		},
		Body:       &block.Body{},
		HeaderHash: []byte("a"),
	})
	require.NoError(t, err)

	time.Sleep(time.Millisecond * 100)

	err = executor.Close()
	require.NoError(t, err)
	require.Equal(t, uint32(1), atomic.LoadUint32(&calledProcessBlock))
	require.Equal(t, uint32(1), atomic.LoadUint32(&calledAddExecutionResult))

}

func TestHeadersExecutor_ProcessBlock(t *testing.T) {
	t.Parallel()

	var prevHash = []byte("prevHash")
	var currentHash = []byte("currentHash")

	t.Run("pause/resume should work", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		cntWasPopCalled := uint32(0)
		lastExecutedBlockNonce := 0

		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
				if lastExecutedBlockNonce > 0 {
					return &block.HeaderV3{
						Nonce:    uint64(lastExecutedBlockNonce),
						PrevHash: prevHash,
					}
				}
				return &block.HeaderV3{
					Nonce: 0,
				}
			},
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				if lastExecutedBlockNonce > 0 {
					return &block.BaseExecutionResult{
						HeaderNonce: uint64(lastExecutedBlockNonce),
						HeaderHash:  currentHash,
					}
				}
				return &block.BaseExecutionResult{
					HeaderNonce: 0,
					HeaderHash:  prevHash,
				}
			},
			GetLastExecutedBlockInfoCalled: func() (uint64, []byte, []byte) {
				if lastExecutedBlockNonce > 0 {
					return uint64(lastExecutedBlockNonce), currentHash, nil
				}
				return 0, prevHash, nil
			},
			SetLastExecutedBlockHeaderAndRootHashCalled: func(header data.HeaderHandler, blockHash []byte, rootHash []byte) {
				lastExecutedBlockNonce = int(header.GetNonce())
			},
		}
		args.BlocksCache = &processMocks.BlocksCacheMock{
			GetByNonceCalled: func(nonce uint64) (cache.HeaderBodyPair, bool) {
				atomic.AddUint32(&cntWasPopCalled, 1)

				return cache.HeaderBodyPair{
					Header: &block.Header{
						Nonce:    1,
						PrevHash: prevHash,
					},
					Body: &block.Body{},
				}, true
			},
		}

		wasProcessBlockProposalCalled := atomicCore.Flag{}
		args.BlockProcessor = &processMocks.BlockProcessorStub{
			ProcessBlockProposalCalled: func(_ context.Context, handler data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
				wasProcessBlockProposalCalled.SetValue(true)
				time.Sleep(time.Millisecond * 500) // force pause to be called first

				return &block.BaseExecutionResult{
					HeaderNonce: handler.GetNonce(),
					HeaderHash:  headerHash,
				}, nil
			},
		}

		executor, err := NewHeadersExecutor(args)
		require.NoError(t, err)

		executor.PauseExecution(0) // coverage, should early exit

		executor.StartExecution()

		// allow some Pop operations
		time.Sleep(time.Millisecond * 200)

		require.True(t, wasProcessBlockProposalCalled.IsSet()) // require this here so we know the processing is in progress

		executor.PauseExecution(0) // blocks until any ongoing processing completes
		cntWasPopCalledAtPause := atomic.LoadUint32(&cntWasPopCalled)

		executor.PauseExecution(0) // coverage, already paused

		cntWasPopCalledBeforeResume := atomic.LoadUint32(&cntWasPopCalled)
		require.Equal(t, cntWasPopCalledAtPause, cntWasPopCalledBeforeResume)

		executor.ResumeExecution()

		time.Sleep(time.Millisecond * 200)

		cntWasPopCalledAfterResume := atomic.LoadUint32(&cntWasPopCalled)
		require.Greater(t, cntWasPopCalledAfterResume, cntWasPopCalledBeforeResume)

		err = executor.Close()
		require.NoError(t, err)
	})

	t.Run("concurrent pause/resume should work", func(t *testing.T) {
		t.Parallel()

		require.NotPanics(t, func() {
			args := createMockArgs()
			args.BlockProcessor = &processMocks.BlockProcessorStub{
				ProcessBlockProposalCalled: func(_ context.Context, handler data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
					return &block.BaseExecutionResult{
						HeaderHash: headerHash,
					}, nil
				},
			}
			args.BlockChain = &testscommon.ChainHandlerStub{
				GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
					return &block.BaseExecutionResult{}
				},
			}

			executor, err := NewHeadersExecutor(args)
			require.NoError(t, err)

			executor.StartExecution()

			wg := sync.WaitGroup{}
			numCalls := 100
			wg.Add(numCalls)
			for i := 0; i < numCalls; i++ {
				go func(idx int) {
					defer wg.Done()

					switch idx % 2 {
					case 0:
						executor.PauseExecution(0)
					case 1:
						executor.ResumeExecution()
					default:
						require.Fail(t, "should not happen")
					}

					time.Sleep(time.Millisecond * 3)
				}(i)
			}

			wg.Wait()

			err = executor.Close()
			require.NoError(t, err)
		})
	})

	t.Run("add execution result error", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		blocksCache := cache.NewHeaderBodyCache(config.HeaderBodyCacheConfig{})
		args.BlocksCache = blocksCache
		wasAddExecutionResultCalled := atomicCore.Flag{}
		executedNonce := uint64(0)
		executedHash := prevHash
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
				return &block.HeaderV3{
					Nonce: executedNonce,
				}
			},
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				return &block.BaseExecutionResult{
					HeaderNonce: executedNonce,
					HeaderHash:  executedHash,
				}
			},
			GetLastExecutedBlockInfoCalled: func() (uint64, []byte, []byte) {
				return executedNonce, executedHash, nil
			},
			SetLastExecutedBlockHeaderAndRootHashCalled: func(header data.HeaderHandler, blockHash []byte, rootHash []byte) {
				executedNonce = header.GetNonce()
				executedHash = blockHash
			},
		}
		args.BlockProcessor = &processMocks.BlockProcessorStub{
			ProcessBlockProposalCalled: func(_ context.Context, handler data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
				return &block.BaseExecutionResult{
					HeaderNonce: handler.GetNonce(),
					HeaderHash:  headerHash,
				}, nil
			},
		}
		args.ExecutionTracker = &processMocks.ExecutionTrackerStub{
			AddExecutionResultCalled: func(executionResult data.BaseExecutionResultHandler) (bool, error) {
				if wasAddExecutionResultCalled.IsSet() {
					// return nil after first call to allow processing to complete
					return true, nil
				}
				wasAddExecutionResultCalled.SetValue(true)
				return false, errExpected
			},
		}

		executor, err := NewHeadersExecutor(args)
		require.NoError(t, err)

		err = blocksCache.AddOrReplace(cache.HeaderBodyPair{
			Header: &block.Header{
				Nonce:    1,
				PrevHash: prevHash,
			},
			Body:       &block.Body{},
			HeaderHash: []byte("a"),
		})
		require.NoError(t, err)

		executor.StartExecution()

		// allow Pop operation
		time.Sleep(time.Millisecond * 100)

		err = executor.Close()
		require.NoError(t, err)
		require.True(t, wasAddExecutionResultCalled.IsSet())
	})

	t.Run("block processing error, after retry should work", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		blocksCache := cache.NewHeaderBodyCache(config.HeaderBodyCacheConfig{})
		count := 0
		countAddResult := 0
		args.BlocksCache = blocksCache
		wg := &sync.WaitGroup{}
		wg.Add(1)
		nonce := uint64(0)
		executedHash := prevHash
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
				return &block.HeaderV3{
					Nonce: nonce,
				}
			},
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				return &block.BaseExecutionResult{
					HeaderNonce: nonce,
					HeaderHash:  executedHash,
				}
			},
			GetLastExecutedBlockInfoCalled: func() (uint64, []byte, []byte) {
				return nonce, executedHash, nil
			},
			SetLastExecutedBlockHeaderAndRootHashCalled: func(header data.HeaderHandler, blockHash []byte, rootHash []byte) {
				nonce = header.GetNonce()
				executedHash = blockHash
			},
			SetLastExecutionInfoCalled: func(header data.HeaderHandler, result data.BaseExecutionResultHandler) {
				nonce = header.GetNonce()
				executedHash = result.GetHeaderHash()
			},
		}
		args.BlockProcessor = &processMocks.BlockProcessorStub{
			ProcessBlockProposalCalled: func(_ context.Context, handler data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
				if count == 1 {
					return &block.BaseExecutionResult{
						HeaderNonce: handler.GetNonce(),
						HeaderHash:  headerHash,
					}, nil
				}
				count++
				return nil, errExpected
			},
		}
		args.ExecutionTracker = &processMocks.ExecutionTrackerStub{
			AddExecutionResultCalled: func(executionResult data.BaseExecutionResultHandler) (bool, error) {
				countAddResult++
				wg.Done()
				return true, nil
			},
		}

		executor, err := NewHeadersExecutor(args)
		require.NoError(t, err)

		executor.StartExecution()

		err = blocksCache.AddOrReplace(cache.HeaderBodyPair{
			Header: &block.Header{
				Nonce:    1,
				PrevHash: prevHash,
			},
			Body:       &block.Body{},
			HeaderHash: []byte("a"),
		})
		require.NoError(t, err)

		wg.Wait()
		err = executor.Close()
		require.NoError(t, err)
		require.Equal(t, 1, countAddResult)
	})

	t.Run("block processing error, different hash should early exit", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		blocksCache := cache.NewHeaderBodyCache(config.HeaderBodyCacheConfig{})

		count := 0
		countAddResult := 0
		nonce := uint64(0)
		executedHash := prevHash
		args.BlocksCache = blocksCache
		wg := &sync.WaitGroup{}
		wg.Add(1)
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
				return &block.HeaderV3{
					Nonce: nonce,
				}
			},
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				return &block.BaseExecutionResult{
					HeaderNonce: nonce,
					HeaderHash:  executedHash,
				}
			},
			GetLastExecutedBlockInfoCalled: func() (uint64, []byte, []byte) {
				return nonce, executedHash, nil
			},
			SetLastExecutedBlockHeaderAndRootHashCalled: func(header data.HeaderHandler, blockHash []byte, rootHash []byte) {
				nonce = header.GetNonce()
				executedHash = blockHash
			},
			SetLastExecutionInfoCalled: func(header data.HeaderHandler, result data.BaseExecutionResultHandler) {
				nonce = header.GetNonce()
				executedHash = result.GetHeaderHash()
			},
		}
		args.BlockProcessor = &processMocks.BlockProcessorStub{
			ProcessBlockProposalCalled: func(_ context.Context, handler data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
				time.Sleep(time.Millisecond)
				if handler.GetRound() == 1 {
					return nil, errExpected
				}

				count++
				return &block.BaseExecutionResult{
					HeaderNonce: handler.GetNonce(),
					HeaderHash:  headerHash,
				}, nil
			},
		}
		args.ExecutionTracker = &processMocks.ExecutionTrackerStub{
			AddExecutionResultCalled: func(executionResult data.BaseExecutionResultHandler) (bool, error) {
				countAddResult++
				wg.Done()
				return true, nil
			},
		}

		executor, err := NewHeadersExecutor(args)
		require.NoError(t, err)

		executor.StartExecution()

		err = blocksCache.AddOrReplace(cache.HeaderBodyPair{
			Header: &block.Header{
				Nonce:    1,
				Round:    1,
				PrevHash: prevHash,
			},
			Body:       &block.Body{},
			HeaderHash: []byte("a"),
		})
		require.NoError(t, err)

		time.Sleep(time.Millisecond)
		err = blocksCache.AddOrReplace(cache.HeaderBodyPair{
			Header: &block.Header{
				Nonce:    1,
				Round:    2,
				PrevHash: prevHash,
			},
			Body:       &block.Body{},
			HeaderHash: currentHash,
		})
		require.NoError(t, err)

		wg.Wait()

		require.Equal(t, 1, count)
	})
}

func TestHeadersExecutor_Process(t *testing.T) {
	t.Parallel()

	var testPrevHash = []byte("prevHash")
	var testDifferentHash = []byte("differentHash")
	var testCommittedHash = []byte("committedHash")
	var testChangedHash = []byte("changedHash")
	var testNonce = uint64(1)

	t.Run("should return error on failing to process block", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()

		expectedErr := errors.New("expected error")
		args.BlockProcessor = &processMocks.BlockProcessorStub{
			ProcessBlockProposalCalled: func(_ context.Context, handler data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
				return nil, expectedErr
			},
		}

		executor, _ := NewHeadersExecutor(args)

		pair := cache.HeaderBodyPair{
			Header: &block.Header{
				Nonce: testNonce,
			},
			Body: &block.Body{},
		}

		err := executor.Process(pair)
		require.Equal(t, expectedErr, err)
	})

	t.Run("should return error on failing to add execution results to execution tracker", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		countAddResult := 0

		expectedErr := errors.New("expected error")
		args.BlockProcessor = &processMocks.BlockProcessorStub{
			ProcessBlockProposalCalled: func(_ context.Context, handler data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
				return &block.BaseExecutionResult{
					HeaderHash: headerHash,
				}, nil
			},
		}
		args.ExecutionTracker = &processMocks.ExecutionTrackerStub{
			AddExecutionResultCalled: func(executionResult data.BaseExecutionResultHandler) (bool, error) {
				countAddResult++
				return false, expectedErr
			},
		}

		executor, _ := NewHeadersExecutor(args)

		pair := cache.HeaderBodyPair{
			Header: &block.Header{
				Nonce: testNonce,
			},
			Body: &block.Body{},
		}

		err := executor.Process(pair)
		require.Equal(t, expectedErr, err)
	})

	t.Run("should call CommitBlockProposalState when all checks pass", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()

		commitCalled := false
		revertCalled := false
		args.BlockProcessor = &processMocks.BlockProcessorStub{
			ProcessBlockProposalCalled: func(_ context.Context, handler data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
				return &block.BaseExecutionResult{
					HeaderHash: headerHash,
				}, nil
			},
			CommitBlockProposalStateCalled: func(headerHandler data.HeaderHandler, headerHash []byte) error {
				commitCalled = true
				require.Equal(t, []byte("header hash"), headerHash)
				return nil
			},
			RevertBlockProposalStateCalled: func() {
				revertCalled = true
			},
		}
		args.ExecutionTracker = &processMocks.ExecutionTrackerStub{
			AddExecutionResultCalled: func(executionResult data.BaseExecutionResultHandler) (bool, error) {
				return true, nil
			},
		}

		executor, _ := NewHeadersExecutor(args)

		pair := cache.HeaderBodyPair{
			HeaderHash: []byte("header hash"),
			Header: &block.Header{
				Nonce: testNonce,
			},
			Body: &block.Body{},
		}

		err := executor.Process(pair)
		require.Nil(t, err)
		require.True(t, commitCalled)
		require.False(t, revertCalled)
	})

	t.Run("should call RevertBlockProposalState when nil execution result is returned", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()

		revertCalled := false
		commitCalled := false
		args.BlockProcessor = &processMocks.BlockProcessorStub{
			ProcessBlockProposalCalled: func(_ context.Context, handler data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
				return nil, nil
			},
			CommitBlockProposalStateCalled: func(headerHandler data.HeaderHandler, _ []byte) error {
				commitCalled = true
				return nil
			},
			RevertBlockProposalStateCalled: func() {
				revertCalled = true
			},
		}

		executor, _ := NewHeadersExecutor(args)

		pair := cache.HeaderBodyPair{
			Header: &block.Header{
				Nonce: testNonce,
			},
			Body: &block.Body{},
		}

		err := executor.Process(pair)
		require.Equal(t, ErrNilExecutionResult, err)
		require.True(t, revertCalled)
		require.False(t, commitCalled)
	})

	t.Run("should call RevertBlockProposalState when context mismatch after processing", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()

		revertCalled := false
		commitCalled := false
		callCount := 0
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				callCount++
				if callCount == 1 {
					// First call (before processing) - return valid context
					return &block.BaseExecutionResult{
						HeaderNonce: 0,
						HeaderHash:  testPrevHash,
					}
				}
				// Second call (after processing) - return mismatched context to trigger revert
				return &block.BaseExecutionResult{
					HeaderNonce: 5,
					HeaderHash:  testDifferentHash,
				}
			},
		}
		args.BlockProcessor = &processMocks.BlockProcessorStub{
			ProcessBlockProposalCalled: func(_ context.Context, handler data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
				return &block.BaseExecutionResult{
					HeaderHash: headerHash,
				}, nil
			},
			CommitBlockProposalStateCalled: func(headerHandler data.HeaderHandler, _ []byte) error {
				commitCalled = true
				return nil
			},
			RevertBlockProposalStateCalled: func() {
				revertCalled = true
			},
		}

		executor, _ := NewHeadersExecutor(args)

		pair := cache.HeaderBodyPair{
			Header: &block.Header{
				Nonce:    testNonce,
				PrevHash: testPrevHash,
			},
			Body: &block.Body{},
		}

		err := executor.Process(pair)
		require.Nil(t, err)
		require.True(t, revertCalled)
		require.False(t, commitCalled)
	})

	t.Run("should call RevertBlockProposalState when committed block hash differs", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()

		revertCalled := false
		commitCalled := false
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				return &block.BaseExecutionResult{}
			},
			GetCurrentBlockHeaderAndHashCalled: func() (data.HeaderHandler, []byte) {
				return &block.Header{
					Nonce: testNonce,
				}, testCommittedHash
			},
		}
		args.BlockProcessor = &processMocks.BlockProcessorStub{
			ProcessBlockProposalCalled: func(_ context.Context, handler data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
				return &block.BaseExecutionResult{
					HeaderNonce: testNonce,
					HeaderHash:  testDifferentHash,
				}, nil
			},
			CommitBlockProposalStateCalled: func(headerHandler data.HeaderHandler, _ []byte) error {
				commitCalled = true
				return nil
			},
			RevertBlockProposalStateCalled: func() {
				revertCalled = true
			},
		}

		executor, _ := NewHeadersExecutor(args)

		pair := cache.HeaderBodyPair{
			Header: &block.Header{
				Nonce: testNonce,
			},
			Body: &block.Body{},
		}

		err := executor.Process(pair)
		require.Nil(t, err)
		require.True(t, revertCalled)
		require.False(t, commitCalled)
	})

	t.Run("should call RevertBlockProposalState when last execution result header hash mismatches prevHash", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()

		revertCalled := false
		commitCalled := false
		getLastExecResultCallCount := 0
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				getLastExecResultCallCount++
				if getLastExecResultCallCount <= 2 {
					// First two calls (checkLastExecutionResultContext before and after processing):
					// return matching context so those checks pass
					return &block.BaseExecutionResult{
						HeaderNonce: 0,
						HeaderHash:  testPrevHash,
					}
				}
				// Third call (explicit prevHash comparison):
				// return mismatched header hash to trigger the revert
				return &block.BaseExecutionResult{
					HeaderNonce: 0,
					HeaderHash:  testChangedHash,
				}
			},
		}
		args.BlockProcessor = &processMocks.BlockProcessorStub{
			ProcessBlockProposalCalled: func(_ context.Context, handler data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
				return &block.BaseExecutionResult{
					HeaderHash: headerHash,
				}, nil
			},
			CommitBlockProposalStateCalled: func(headerHandler data.HeaderHandler, _ []byte) error {
				commitCalled = true
				return nil
			},
			RevertBlockProposalStateCalled: func() {
				revertCalled = true
			},
		}

		executor, _ := NewHeadersExecutor(args)

		pair := cache.HeaderBodyPair{
			Header: &block.Header{
				Nonce:    testNonce,
				PrevHash: testPrevHash,
			},
			Body: &block.Body{},
		}

		err := executor.Process(pair)
		require.Nil(t, err)
		require.True(t, revertCalled)
		require.False(t, commitCalled)
	})

	t.Run("should call RevertBlockProposalState when CommitBlockProposalState fails", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()

		revertCalled := false
		expectedErr := errors.New("commit failed")
		args.BlockProcessor = &processMocks.BlockProcessorStub{
			ProcessBlockProposalCalled: func(_ context.Context, handler data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
				return &block.BaseExecutionResult{
					HeaderHash: headerHash,
				}, nil
			},
			CommitBlockProposalStateCalled: func(headerHandler data.HeaderHandler, _ []byte) error {
				return expectedErr
			},
			RevertBlockProposalStateCalled: func() {
				revertCalled = true
			},
		}

		executor, _ := NewHeadersExecutor(args)

		pair := cache.HeaderBodyPair{
			Header: &block.Header{
				Nonce: testNonce,
			},
			Body: &block.Body{},
		}

		err := executor.Process(pair)
		require.Equal(t, expectedErr, err)
		require.True(t, revertCalled)
	})

	t.Run("should not call RevertBlockProposalState when AddExecutionResult fails after commit", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()

		commitCalled := false
		revertCalled := false
		discardCalled := false
		expectedErr := errors.New("add result failed")
		args.BlockProcessor = &processMocks.BlockProcessorStub{
			ProcessBlockProposalCalled: func(_ context.Context, handler data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
				return &block.BaseExecutionResult{
					HeaderHash: headerHash,
				}, nil
			},
			CommitBlockProposalStateCalled: func(headerHandler data.HeaderHandler, _ []byte) error {
				commitCalled = true
				return nil
			},
			RevertBlockProposalStateCalled: func() {
				revertCalled = true
			},
			DiscardStateAccessesCalled: func(headerHash []byte) {
				discardCalled = true
				require.Equal(t, []byte("header hash"), headerHash)
			},
		}
		args.ExecutionTracker = &processMocks.ExecutionTrackerStub{
			AddExecutionResultCalled: func(executionResult data.BaseExecutionResultHandler) (bool, error) {
				return false, expectedErr
			},
		}

		executor, _ := NewHeadersExecutor(args)

		pair := cache.HeaderBodyPair{
			HeaderHash: []byte("header hash"),
			Header: &block.Header{
				Nonce: testNonce,
			},
			Body: &block.Body{},
		}

		err := executor.Process(pair)
		require.Equal(t, expectedErr, err)
		require.True(t, commitCalled)
		require.False(t, revertCalled)
		require.True(t, discardCalled)
	})

	t.Run("should not call RevertBlockProposalState when AddExecutionResult rejects after commit", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()

		commitCalled := false
		revertCalled := false
		discardCalled := false
		args.BlockProcessor = &processMocks.BlockProcessorStub{
			ProcessBlockProposalCalled: func(_ context.Context, handler data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
				return &block.BaseExecutionResult{
					HeaderHash: headerHash,
				}, nil
			},
			CommitBlockProposalStateCalled: func(headerHandler data.HeaderHandler, _ []byte) error {
				commitCalled = true
				return nil
			},
			RevertBlockProposalStateCalled: func() {
				revertCalled = true
			},
			DiscardStateAccessesCalled: func(headerHash []byte) {
				discardCalled = true
				require.Equal(t, []byte("header hash"), headerHash)
			},
		}
		args.ExecutionTracker = &processMocks.ExecutionTrackerStub{
			AddExecutionResultCalled: func(executionResult data.BaseExecutionResultHandler) (bool, error) {
				return false, nil
			},
		}

		setFinalBlockInfoCalled := false
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				return &block.BaseExecutionResult{}
			},
			SetFinalBlockInfoCalled: func(nonce uint64, headerHash, rootHash []byte) {
				setFinalBlockInfoCalled = true
			},
		}

		executor, _ := NewHeadersExecutor(args)

		pair := cache.HeaderBodyPair{
			HeaderHash: []byte("header hash"),
			Header: &block.Header{
				Nonce: testNonce,
			},
			Body: &block.Body{},
		}

		err := executor.Process(pair)
		require.Nil(t, err)
		require.True(t, commitCalled)
		require.False(t, revertCalled)
		require.True(t, discardCalled)
		require.False(t, setFinalBlockInfoCalled)
	})

	t.Run("should add execution result info to blockchain handler", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()

		args.BlockProcessor = &processMocks.BlockProcessorStub{
			ProcessBlockProposalCalled: func(_ context.Context, handler data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
				return &block.BaseExecutionResult{
					HeaderHash: headerHash,
				}, nil
			},
		}
		args.ExecutionTracker = &processMocks.ExecutionTrackerStub{
			AddExecutionResultCalled: func(executionResult data.BaseExecutionResultHandler) (bool, error) {
				return true, nil
			},
		}

		setFinalBlockInfoCalled := false
		setLastExecutedBlockInfoCalled := false
		setLastExecutionResultCalled := false
		args.BlockChain = &testscommon.ChainHandlerStub{
			SetFinalBlockInfoCalled: func(nonce uint64, headerHash, rootHash []byte) {
				setFinalBlockInfoCalled = true
			},
			SetLastExecutedBlockHeaderAndRootHashCalled: func(header data.HeaderHandler, headerHash, rootHash []byte) {
				setLastExecutedBlockInfoCalled = true
			},
			SetLastExecutionInfoCalled: func(header data.HeaderHandler, result data.BaseExecutionResultHandler) {
				setLastExecutionResultCalled = true
			},
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				return &block.BaseExecutionResult{}
			},
		}

		executor, _ := NewHeadersExecutor(args)

		pair := cache.HeaderBodyPair{
			Header: &block.Header{
				Nonce: testNonce,
			},
			Body: &block.Body{},
		}

		err := executor.Process(pair)
		require.Nil(t, err)

		require.False(t, setFinalBlockInfoCalled)
		require.False(t, setLastExecutedBlockInfoCalled)
		require.True(t, setLastExecutionResultCalled)
	})
}

func TestHeadersExecutor_GetSignalProcessCompletionChan(t *testing.T) {
	t.Parallel()

	t.Run("should return nil when channel is not set", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		args.SignalProcessCompletionChan = nil

		executor, err := NewHeadersExecutor(args)
		require.NoError(t, err)

		ch := executor.GetSignalProcessCompletionChan()
		require.Nil(t, ch)

		err = executor.Close()
		require.NoError(t, err)
	})

	t.Run("should return channel when set", func(t *testing.T) {
		t.Parallel()

		signalChan := make(chan uint64, 1)
		args := createMockArgs()
		args.SignalProcessCompletionChan = signalChan

		executor, err := NewHeadersExecutor(args)
		require.NoError(t, err)

		ch := executor.GetSignalProcessCompletionChan()
		require.NotNil(t, ch)
		require.Equal(t, signalChan, ch)

		err = executor.Close()
		require.NoError(t, err)
	})
}

func TestHeadersExecutor_SignalProcessCompletion(t *testing.T) {
	t.Parallel()

	t.Run("should signal channel on successful process", func(t *testing.T) {
		t.Parallel()

		signalChan := make(chan uint64, 1)
		args := createMockArgs()
		args.SignalProcessCompletionChan = signalChan

		args.BlockProcessor = &processMocks.BlockProcessorStub{
			ProcessBlockProposalCalled: func(_ context.Context, handler data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
				return &block.BaseExecutionResult{
					HeaderNonce: handler.GetNonce(),
					HeaderHash:  headerHash,
				}, nil
			},
		}
		args.ExecutionTracker = &processMocks.ExecutionTrackerStub{
			AddExecutionResultCalled: func(executionResult data.BaseExecutionResultHandler) (bool, error) {
				return true, nil
			},
		}
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				return nil // Return nil so checkLastExecutionResultContext passes
			},
		}

		executor, err := NewHeadersExecutor(args)
		require.NoError(t, err)

		pair := cache.HeaderBodyPair{
			Header: &block.Header{
				Nonce: 5,
			},
			Body:       &block.Body{},
			HeaderHash: []byte("hash"),
		}

		err = executor.Process(pair)
		require.NoError(t, err)

		// Check that signal was sent
		select {
		case nonce := <-signalChan:
			require.Equal(t, uint64(5), nonce)
		default:
			require.Fail(t, "expected signal on channel")
		}

		err = executor.Close()
		require.NoError(t, err)
	})

	t.Run("should not block when channel is full", func(t *testing.T) {
		t.Parallel()

		signalChan := make(chan uint64, 1)
		// Pre-fill the channel
		signalChan <- 1

		args := createMockArgs()
		args.SignalProcessCompletionChan = signalChan

		args.BlockProcessor = &processMocks.BlockProcessorStub{
			ProcessBlockProposalCalled: func(_ context.Context, handler data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
				return &block.BaseExecutionResult{
					HeaderNonce: handler.GetNonce(),
					HeaderHash:  headerHash,
				}, nil
			},
		}
		args.ExecutionTracker = &processMocks.ExecutionTrackerStub{
			AddExecutionResultCalled: func(executionResult data.BaseExecutionResultHandler) (bool, error) {
				return true, nil
			},
		}
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				return nil // Return nil so checkLastExecutionResultContext passes
			},
		}

		executor, err := NewHeadersExecutor(args)
		require.NoError(t, err)

		pair := cache.HeaderBodyPair{
			Header: &block.Header{
				Nonce: 5,
			},
			Body:       &block.Body{},
			HeaderHash: []byte("hash"),
		}

		// Should not block even though channel is full
		done := make(chan struct{})
		go func() {
			err := executor.Process(pair)
			require.NoError(t, err)
			close(done)
		}()

		select {
		case <-done:
			// Success - process completed without blocking
		case <-time.After(time.Second):
			require.Fail(t, "process blocked when channel was full")
		}

		err = executor.Close()
		require.NoError(t, err)
	})

	t.Run("should not panic when channel is nil", func(t *testing.T) {
		t.Parallel()

		args := createMockArgs()
		args.SignalProcessCompletionChan = nil

		args.BlockProcessor = &processMocks.BlockProcessorStub{
			ProcessBlockProposalCalled: func(_ context.Context, handler data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
				return &block.BaseExecutionResult{
					HeaderNonce: handler.GetNonce(),
					HeaderHash:  headerHash,
				}, nil
			},
		}
		args.ExecutionTracker = &processMocks.ExecutionTrackerStub{
			AddExecutionResultCalled: func(executionResult data.BaseExecutionResultHandler) (bool, error) {
				return true, nil
			},
		}
		args.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				return nil // Return nil so checkLastExecutionResultContext passes
			},
		}

		executor, err := NewHeadersExecutor(args)
		require.NoError(t, err)

		pair := cache.HeaderBodyPair{
			Header: &block.Header{
				Nonce: 5,
			},
			Body:       &block.Body{},
			HeaderHash: []byte("hash"),
		}

		require.NotPanics(t, func() {
			err := executor.Process(pair)
			require.NoError(t, err)
		})

		err = executor.Close()
		require.NoError(t, err)
	})
}

func createCancelTestArgs(processBlock func(ctx context.Context, call int32) error) (ArgsHeadersExecutor, *atomic.Uint64) {
	args := createMockArgs()
	prevHash := []byte("prevHash")
	blocksCache := cache.NewHeaderBodyCache(config.HeaderBodyCacheConfig{})
	_ = blocksCache.AddOrReplace(cache.HeaderBodyPair{
		Header:     &block.Header{Nonce: 1, Round: 7, PrevHash: prevHash},
		Body:       &block.Body{},
		HeaderHash: []byte("hash1"),
	})
	args.BlocksCache = blocksCache

	executedNonce := &atomic.Uint64{}
	mutExecuted := sync.Mutex{}
	executedHash := prevHash
	args.BlockChain = &testscommon.ChainHandlerStub{
		GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
			return &block.HeaderV3{Nonce: executedNonce.Load()}
		},
		GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
			mutExecuted.Lock()
			defer mutExecuted.Unlock()
			return &block.BaseExecutionResult{HeaderNonce: executedNonce.Load(), HeaderHash: executedHash}
		},
		GetLastExecutedBlockInfoCalled: func() (uint64, []byte, []byte) {
			mutExecuted.Lock()
			defer mutExecuted.Unlock()
			return executedNonce.Load(), executedHash, nil
		},
		SetLastExecutionInfoCalled: func(header data.HeaderHandler, result data.BaseExecutionResultHandler) {
			mutExecuted.Lock()
			defer mutExecuted.Unlock()
			executedHash = result.GetHeaderHash()
			executedNonce.Store(header.GetNonce())
		},
	}

	numCalls := &atomic.Int32{}
	args.BlockProcessor = &processMocks.BlockProcessorStub{
		ProcessBlockProposalCalled: func(ctx context.Context, handler data.HeaderHandler, headerHash []byte, _ data.BodyHandler) (data.BaseExecutionResultHandler, error) {
			err := processBlock(ctx, numCalls.Add(1))
			if err != nil {
				return nil, err
			}
			return &block.BaseExecutionResult{HeaderNonce: handler.GetNonce(), HeaderHash: headerHash}, nil
		},
	}

	return args, executedNonce
}

func TestHeadersExecutor_PauseCancelsInFlightExecution(t *testing.T) {
	t.Parallel()

	t.Run("pause at or below the in-flight nonce cancels it and the block is re-executed after resume", func(t *testing.T) {
		t.Parallel()

		started := make(chan struct{})
		numCalls := &atomic.Int32{}
		args, executedNonce := createCancelTestArgs(func(ctx context.Context, call int32) error {
			numCalls.Store(call)
			if call > 1 {
				return nil
			}
			close(started)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(10 * time.Second):
				return nil
			}
		})

		executor, err := NewHeadersExecutor(args)
		require.NoError(t, err)
		executor.StartExecution()
		defer func() {
			_ = executor.Close()
		}()

		<-started
		pauseStart := time.Now()
		executor.PauseExecution(1)
		require.Less(t, time.Since(pauseStart), 2*time.Second)
		require.Equal(t, uint64(0), executedNonce.Load())

		// a canceled execution is not retried while paused
		time.Sleep(timeToSleepOnError + 100*time.Millisecond)
		require.Equal(t, int32(1), numCalls.Load())

		executor.ResumeExecution()
		require.Eventually(t, func() bool {
			return executedNonce.Load() == 1
		}, 5*time.Second, 10*time.Millisecond)
		require.Equal(t, int32(2), numCalls.Load())
	})

	t.Run("pause above the in-flight nonce waits for it to complete", func(t *testing.T) {
		t.Parallel()

		started := make(chan struct{})
		wasCanceled := atomicCore.Flag{}
		args, executedNonce := createCancelTestArgs(func(ctx context.Context, call int32) error {
			if call == 1 {
				close(started)
			}
			time.Sleep(300 * time.Millisecond)
			wasCanceled.SetValue(ctx.Err() != nil)
			return nil
		})

		executor, err := NewHeadersExecutor(args)
		require.NoError(t, err)
		executor.StartExecution()
		defer func() {
			_ = executor.Close()
		}()

		<-started
		executor.PauseExecution(2)
		require.False(t, wasCanceled.IsSet())
		require.Equal(t, uint64(1), executedNonce.Load())
		executor.ResumeExecution()
	})

	t.Run("pause above the in-flight nonce cancels it once the block budget passed", func(t *testing.T) {
		t.Parallel()

		started := make(chan struct{})
		numCalls := &atomic.Int32{}
		args, executedNonce := createCancelTestArgs(func(ctx context.Context, call int32) error {
			numCalls.Store(call)
			if call > 1 {
				return nil
			}
			close(started)
			<-ctx.Done()
			return ctx.Err()
		})
		budget := 200 * time.Millisecond
		args.ProcessConfigsHandler = &testscommon.ProcessConfigsHandlerStub{
			GetMaxBlockProcessingTimeCalled: func(round uint64) time.Duration {
				require.Equal(t, uint64(7), round, "the budget of the in-flight block")
				return budget
			},
		}

		executor, err := NewHeadersExecutor(args)
		require.NoError(t, err)
		executor.StartExecution()
		defer func() {
			_ = executor.Close()
		}()

		<-started
		pauseStart := time.Now()
		executor.PauseExecution(2)
		pauseDuration := time.Since(pauseStart)
		require.GreaterOrEqual(t, pauseDuration, budget)
		require.Less(t, pauseDuration, 2*time.Second)

		time.Sleep(timeToSleepOnError + 100*time.Millisecond)
		require.Equal(t, int32(1), numCalls.Load(), "the canceled block must not be retried while paused")

		executor.ResumeExecution()
		require.Eventually(t, func() bool {
			return executedNonce.Load() == 1
		}, 5*time.Second, 10*time.Millisecond)
	})

	t.Run("pause cancels a retry of a failed execution", func(t *testing.T) {
		t.Parallel()

		retryStarted := make(chan struct{})
		numCalls := &atomic.Int32{}
		args, executedNonce := createCancelTestArgs(func(ctx context.Context, call int32) error {
			numCalls.Store(call)
			switch call {
			case 1:
				return errExpected
			case 2:
				close(retryStarted)
				<-ctx.Done()
				return ctx.Err()
			default:
				return nil
			}
		})

		executor, err := NewHeadersExecutor(args)
		require.NoError(t, err)
		executor.StartExecution()
		defer func() {
			_ = executor.Close()
		}()

		<-retryStarted
		pauseStart := time.Now()
		executor.PauseExecution(1)
		require.Less(t, time.Since(pauseStart), 2*time.Second)

		time.Sleep(2*timeToSleepOnError + 100*time.Millisecond)
		require.Equal(t, int32(2), numCalls.Load(), "the canceled retry must not be retried while paused")

		executor.ResumeExecution()
		require.Eventually(t, func() bool {
			return executedNonce.Load() == 1
		}, 5*time.Second, 10*time.Millisecond)
	})

	t.Run("close cancels the in-flight execution", func(t *testing.T) {
		t.Parallel()

		started := make(chan struct{})
		canceled := make(chan struct{})
		numCalls := &atomic.Int32{}
		args, executedNonce := createCancelTestArgs(func(ctx context.Context, call int32) error {
			numCalls.Store(call)
			if call > 1 {
				return nil
			}
			close(started)
			<-ctx.Done()
			close(canceled)
			return ctx.Err()
		})

		executor, err := NewHeadersExecutor(args)
		require.NoError(t, err)
		executor.StartExecution()

		<-started
		require.NoError(t, executor.Close())
		select {
		case <-canceled:
		case <-time.After(2 * time.Second):
			require.Fail(t, "close did not cancel the in-flight execution")
		}

		time.Sleep(timeToSleepOnError + 100*time.Millisecond)
		require.Equal(t, int32(1), numCalls.Load(), "nothing is executed after close")
		require.Equal(t, uint64(0), executedNonce.Load())
	})

	t.Run("the budget may pass right after the in-flight block completed", func(t *testing.T) {
		t.Parallel()

		executor, err := NewHeadersExecutor(createMockArgs())
		require.NoError(t, err)

		_, endAttempt := executor.startAttempt(context.Background(), &block.Header{Nonce: 5})
		endAttempt()
		require.NotPanics(t, executor.cancelInFlightAttempt)
	})

	t.Run("an attempt started while a pause is pending starts canceled", func(t *testing.T) {
		t.Parallel()

		executor, err := NewHeadersExecutor(createMockArgs())
		require.NoError(t, err)

		executor.isPaused = true
		ctx, endAttempt := executor.startAttempt(context.Background(), &block.Header{Nonce: 5})
		require.Error(t, ctx.Err())
		endAttempt()

		executor.isPaused = false
		ctx, endAttempt = executor.startAttempt(context.Background(), &block.Header{Nonce: 5})
		require.NoError(t, ctx.Err())
		endAttempt()
		require.Error(t, ctx.Err())
		require.Nil(t, executor.cancelInFlight)
	})
}
