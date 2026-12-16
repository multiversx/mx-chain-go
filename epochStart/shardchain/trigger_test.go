package shardchain

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-core-go/marshal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/dataRetriever"
	"github.com/multiversx/mx-chain-go/epochStart"
	"github.com/multiversx/mx-chain-go/epochStart/mock"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/storage"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/cache"
	dataRetrieverMock "github.com/multiversx/mx-chain-go/testscommon/dataRetriever"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	"github.com/multiversx/mx-chain-go/testscommon/hashingMocks"
	statusHandlerMock "github.com/multiversx/mx-chain-go/testscommon/statusHandler"
	storageStubs "github.com/multiversx/mx-chain-go/testscommon/storage"
	vic "github.com/multiversx/mx-chain-go/testscommon/validatorInfoCacher"
)

func createMockShardEpochStartTriggerArguments() *ArgsShardEpochStartTrigger {
	return &ArgsShardEpochStartTrigger{
		Marshalizer: &marshal.GogoProtoMarshalizer{},
		Hasher:      &hashingMocks.HasherMock{},
		HeaderValidator: &mock.HeaderValidatorStub{
			IsHeaderConstructionValidCalled: func(currHdr, prevHdr data.HeaderHandler) error {
				return nil
			},
		},
		Uint64Converter: &mock.Uint64ByteSliceConverterMock{},
		DataPool: &dataRetrieverMock.PoolsHolderStub{
			HeadersCalled: func() dataRetriever.HeadersPool {
				return &mock.HeadersCacherStub{}
			},
			MiniBlocksCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
			CurrEpochValidatorInfoCalled: func() dataRetriever.ValidatorInfoCacher {
				return &vic.ValidatorInfoCacherStub{}
			},
			ProofsCalled: func() dataRetriever.ProofsPool {
				return &dataRetrieverMock.ProofsPoolMock{}
			},
		},
		Storage: &storageStubs.ChainStorerStub{
			GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
				return &storageStubs.StorerStub{
					GetCalled: func(key []byte) (bytes []byte, err error) {
						return []byte("hash"), nil
					},
					PutCalled: func(key, data []byte) error {
						return nil
					},
				}, nil
			},
		},
		RequestHandler:        &testscommon.RequestHandlerStub{},
		EpochStartNotifier:    &mock.EpochStartNotifierStub{},
		PeerMiniBlocksSyncer:  &mock.ValidatorInfoSyncerStub{},
		RoundHandler:          &mock.RoundHandlerStub{},
		AppStatusHandler:      &statusHandlerMock.AppStatusHandlerStub{},
		EnableEpochsHandler:   &enableEpochsHandlerMock.EnableEpochsHandlerStub{},
		ProcessConfigsHandler: &testscommon.ProcessConfigsHandlerStub{},
	}
}

func TestNewEpochStartTrigger_NilArgumentsShouldErr(t *testing.T) {
	t.Parallel()

	epochStartTrigger, err := NewEpochStartTrigger(nil)

	assert.Nil(t, epochStartTrigger)
	assert.Equal(t, epochStart.ErrNilArgsNewShardEpochStartTrigger, err)
}

func TestTrigger_RetryLastFinalizedHeaderRequestsMissingDataInOrder(t *testing.T) {
	t.Parallel()

	headerHash := []byte("last-finalized-header")
	headerPresent := false
	proofPresent := false
	headersPool := &mock.HeadersCacherStub{
		GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
			require.Equal(t, headerHash, hash)
			if !headerPresent {
				return nil, errors.New("missing header")
			}

			return &block.Header{ShardID: 1, Epoch: 7, Nonce: 42}, nil
		},
	}
	proofsPool := &dataRetrieverMock.ProofsPoolMock{
		HasProofCalled: func(shardID uint32, hash []byte) bool {
			require.Equal(t, uint32(1), shardID)
			require.Equal(t, headerHash, hash)
			return proofPresent
		},
	}

	var headerRequests atomic.Int32
	var proofRequests atomic.Int32
	args := createMockShardEpochStartTriggerArguments()
	args.ShardID = 1
	args.DataPool.(*dataRetrieverMock.PoolsHolderStub).HeadersCalled = func() dataRetriever.HeadersPool {
		return headersPool
	}
	args.DataPool.(*dataRetrieverMock.PoolsHolderStub).ProofsCalled = func() dataRetriever.ProofsPool {
		return proofsPool
	}
	args.EnableEpochsHandler = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
		IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
			return flag == common.AndromedaFlag
		},
	}
	args.RequestHandler = &testscommon.RequestHandlerStub{
		RequestShardHeaderForEpochCalled: func(shardID uint32, hash []byte, epoch uint32) {
			require.Equal(t, uint32(1), shardID)
			require.Equal(t, headerHash, hash)
			require.Equal(t, uint32(7), epoch)
			headerRequests.Add(1)
		},
		RequestEquivalentProofByHashForEpochCalled: func(shardID uint32, hash []byte, epoch uint32) {
			require.Equal(t, uint32(1), shardID)
			require.Equal(t, headerHash, hash)
			require.Equal(t, uint32(7), epoch)
			proofRequests.Add(1)
		},
	}

	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tr.Close() })
	tr.mutPendingEpochStartData.Lock()
	tr.pendingProofRetryInterval = time.Hour
	tr.mutPendingEpochStartData.Unlock()
	tr.addLastFinalizedHeaderRequest(&block.MetaBlock{
		Epoch: 8,
		EpochStart: block.EpochStart{LastFinalizedHeaders: []block.EpochStartShardData{
			{ShardID: 0, Epoch: 7, Nonce: 43, HeaderHash: []byte("other-shard")},
			{ShardID: 1, Epoch: 7, Nonce: 42, HeaderHash: headerHash},
		}},
	})

	tr.retryLastFinalizedHeaderRequest(0)
	require.Equal(t, int32(1), headerRequests.Load())
	require.Zero(t, proofRequests.Load())

	headerPresent = true
	tr.retryLastFinalizedHeaderRequest(0)
	require.Equal(t, int32(1), headerRequests.Load())
	require.Equal(t, int32(1), proofRequests.Load())

	proofPresent = true
	tr.retryLastFinalizedHeaderRequest(0)
	require.False(t, tr.hasPendingEpochStartData())
}

func TestTrigger_LastFinalizedHeaderRequestIsDisabledBeforeAndromeda(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	args.ShardID = 1
	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tr.Close() })

	tr.addLastFinalizedHeaderRequest(&block.MetaBlock{
		Epoch: 1,
		EpochStart: block.EpochStart{LastFinalizedHeaders: []block.EpochStartShardData{
			{ShardID: 1, Nonce: 1, HeaderHash: []byte("legacy-header")},
		}},
	})

	require.False(t, tr.hasPendingEpochStartData())
}

func TestNewEpochStartTrigger_NilHasherShouldErr(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	args.Hasher = nil
	epochStartTrigger, err := NewEpochStartTrigger(args)

	assert.Nil(t, epochStartTrigger)
	assert.Equal(t, epochStart.ErrNilHasher, err)
}

func TestNewEpochStartTrigger_NilMarshalizerShouldErr(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	args.Marshalizer = nil
	epochStartTrigger, err := NewEpochStartTrigger(args)

	assert.Nil(t, epochStartTrigger)
	assert.Equal(t, epochStart.ErrNilMarshalizer, err)
}

func TestNewEpochStartTrigger_NilHeaderShouldErr(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	args.HeaderValidator = nil
	epochStartTrigger, err := NewEpochStartTrigger(args)

	assert.Nil(t, epochStartTrigger)
	assert.Equal(t, epochStart.ErrNilHeaderValidator, err)
}

func TestNewEpochStartTrigger_NilDataPoolShouldErr(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	args.DataPool = nil
	epochStartTrigger, err := NewEpochStartTrigger(args)

	assert.Nil(t, epochStartTrigger)
	assert.Equal(t, epochStart.ErrNilDataPoolsHolder, err)
}

func TestNewEpochStartTrigger_NilStorageShouldErr(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	args.Storage = nil
	epochStartTrigger, err := NewEpochStartTrigger(args)

	assert.Nil(t, epochStartTrigger)
	assert.Equal(t, epochStart.ErrNilStorageService, err)
}

func TestNewEpochStartTrigger_NilRequestHandlerShouldErr(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	args.RequestHandler = nil
	epochStartTrigger, err := NewEpochStartTrigger(args)

	assert.Nil(t, epochStartTrigger)
	assert.Equal(t, epochStart.ErrNilRequestHandler, err)
}

func TestNewEpochStartTrigger_NilUint64ConverterShouldErr(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	args.Uint64Converter = nil
	epochStartTrigger, err := NewEpochStartTrigger(args)

	assert.Nil(t, epochStartTrigger)
	assert.Equal(t, epochStart.ErrNilUint64Converter, err)
}

func TestNewEpochStartTrigger_NilEpochStartNotifierShouldErr(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	args.EpochStartNotifier = nil
	epochStartTrigger, err := NewEpochStartTrigger(args)

	assert.Nil(t, epochStartTrigger)
	assert.Equal(t, epochStart.ErrNilEpochStartNotifier, err)
}

func TestNewEpochStartTrigger_GetStorerReturnsErr(t *testing.T) {
	t.Parallel()

	t.Run("missing MetaBlockUnit", testWithMissingStorer(dataRetriever.MetaBlockUnit))
	t.Run("missing BootstrapUnit", testWithMissingStorer(dataRetriever.BootstrapUnit))
	t.Run("missing MetaHdrNonceHashDataUnit", testWithMissingStorer(dataRetriever.MetaHdrNonceHashDataUnit))
	t.Run("missing BlockHeaderUnit", testWithMissingStorer(dataRetriever.BlockHeaderUnit))
}

func testWithMissingStorer(missingUnit dataRetriever.UnitType) func(t *testing.T) {
	return func(t *testing.T) {
		t.Parallel()

		args := createMockShardEpochStartTriggerArguments()
		args.Storage = &storageStubs.ChainStorerStub{
			GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
				if unitType == missingUnit {
					return nil, fmt.Errorf("%w for %s", storage.ErrKeyNotFound, missingUnit.String())
				}
				return &storageStubs.StorerStub{}, nil
			},
		}

		epochStartTrigger, err := NewEpochStartTrigger(args)
		require.NotNil(t, err)
		require.True(t, strings.Contains(err.Error(), storage.ErrKeyNotFound.Error()))
		require.True(t, strings.Contains(err.Error(), missingUnit.String()))
		require.True(t, check.IfNil(epochStartTrigger))
	}
}

func TestNewEpochStartTrigger_NilHeadersPoolShouldErr(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	args.DataPool = &dataRetrieverMock.PoolsHolderStub{
		HeadersCalled: func() dataRetriever.HeadersPool {
			return nil
		},
		MiniBlocksCalled: func() storage.Cacher {
			return cache.NewCacherStub()
		},
	}
	epochStartTrigger, err := NewEpochStartTrigger(args)

	assert.Nil(t, epochStartTrigger)
	assert.Equal(t, epochStart.ErrNilMetaBlocksPool, err)
}

func TestNewEpochStartTrigger_NilValidatorInfoProcessorShouldErr(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	args.PeerMiniBlocksSyncer = nil
	epochStartTrigger, err := NewEpochStartTrigger(args)

	assert.Nil(t, epochStartTrigger)
	assert.Equal(t, epochStart.ErrNilValidatorInfoProcessor, err)
}

func TestNewEpochStartTrigger_NilRoundHandlerShouldErr(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	args.RoundHandler = nil
	epochStartTrigger, err := NewEpochStartTrigger(args)

	assert.Nil(t, epochStartTrigger)
	assert.Equal(t, epochStart.ErrNilRoundHandler, err)
}

func TestNewEpochStartTrigger_NilEnableEpochsHandlerShouldErr(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	args.EnableEpochsHandler = nil
	epochStartTrigger, err := NewEpochStartTrigger(args)

	assert.Nil(t, epochStartTrigger)
	assert.Equal(t, epochStart.ErrNilEnableEpochsHandler, err)
}

func TestNewEpochStartTrigger_InvalidEnableEpochsHandlerShouldErr(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	args.EnableEpochsHandler = enableEpochsHandlerMock.NewEnableEpochsHandlerStubWithNoFlagsDefined()
	epochStartTrigger, err := NewEpochStartTrigger(args)

	assert.Nil(t, epochStartTrigger)
	assert.True(t, errors.Is(err, core.ErrInvalidEnableEpochsHandler))
}

func TestNewEpochStartTrigger_ExtraDelayForRequestBlockInfo(t *testing.T) {
	t.Parallel()

	t.Run("nil process configs handler should error", func(t *testing.T) {
		args := createMockShardEpochStartTriggerArguments()
		args.ProcessConfigsHandler = nil

		trigger, err := NewEpochStartTrigger(args)

		require.Nil(t, trigger)
		require.ErrorIs(t, err, process.ErrNilProcessConfigsHandler)
	})

	t.Run("configured delay should be taken per round", func(t *testing.T) {
		args := createMockShardEpochStartTriggerArguments()
		providedRound := uint64(37)
		args.ProcessConfigsHandler = &testscommon.ProcessConfigsHandlerStub{
			GetExtraDelayForRequestBlockInfoCalled: func(round uint64) time.Duration {
				require.Equal(t, providedRound, round)
				return 400 * time.Millisecond
			},
		}

		trigger, err := NewEpochStartTrigger(args)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, trigger.Close()) })

		require.Equal(t, 400*time.Millisecond, trigger.getExtraDelayForRequestsBlockInfo(providedRound))
	})
}

func TestNewEpochStartTrigger_ShouldOk(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	epochStartTrigger, err := NewEpochStartTrigger(args)

	assert.NotNil(t, epochStartTrigger)
	assert.Nil(t, err)
}

func TestTrigger_BootstrapAdmissionReplaysMetaHeadersOnce(t *testing.T) {
	t.Parallel()

	const numHeaders = maxPendingProofRequestsPerPass + 4
	var numProofRequests atomic.Int32
	mutRequestedHashes := sync.Mutex{}
	requestedHashes := make(map[string]int)
	headersPool := &mock.HeadersCacherStub{
		NoncesCalled: func(shardID uint32) []uint64 {
			require.Equal(t, core.MetachainShardId, shardID)
			nonces := make([]uint64, 0, numHeaders)
			for nonce := uint64(numHeaders); nonce > 0; nonce-- {
				nonces = append(nonces, nonce)
			}

			return nonces
		},
		GetHeaderByNonceAndShardIdCalled: func(nonce uint64, shardID uint32) ([]data.HeaderHandler, [][]byte, error) {
			return []data.HeaderHandler{&block.MetaBlock{
				Nonce:      nonce,
				Round:      nonce,
				Epoch:      uint32(nonce),
				EpochStart: block.EpochStart{LastFinalizedHeaders: []block.EpochStartShardData{{}}},
			}}, [][]byte{[]byte(fmt.Sprintf("hash-%d", nonce))}, nil
		},
		GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
			var nonce uint64
			_, err := fmt.Sscanf(string(hash), "hash-%d", &nonce)
			if err != nil {
				return nil, err
			}

			return &block.MetaBlock{
				Nonce:      nonce,
				Round:      nonce,
				Epoch:      uint32(nonce),
				EpochStart: block.EpochStart{LastFinalizedHeaders: []block.EpochStartShardData{{}}},
			}, nil
		},
	}

	args := createMockShardEpochStartTriggerArguments()
	args.WaitForBootstrapCompletion = true
	args.DataPool = &dataRetrieverMock.PoolsHolderStub{
		HeadersCalled: func() dataRetriever.HeadersPool {
			return headersPool
		},
		MiniBlocksCalled: func() storage.Cacher {
			return cache.NewCacherStub()
		},
		CurrEpochValidatorInfoCalled: func() dataRetriever.ValidatorInfoCacher {
			return &vic.ValidatorInfoCacherStub{}
		},
		ProofsCalled: func() dataRetriever.ProofsPool {
			return &dataRetrieverMock.ProofsPoolMock{
				GetProofCalled: func(_ uint32, _ []byte) (data.HeaderProofHandler, error) {
					return nil, errors.New("missing proof")
				},
			}
		},
	}
	args.EnableEpochsHandler = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
		IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
			return flag == common.AndromedaFlag
		},
	}
	args.RequestHandler = &testscommon.RequestHandlerStub{
		RequestEquivalentProofByHashForEpochCalled: func(_ uint32, hash []byte, _ uint32) {
			numProofRequests.Add(1)
			mutRequestedHashes.Lock()
			requestedHashes[string(hash)]++
			mutRequestedHashes.Unlock()
		},
	}

	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tr.Close() })
	tr.mutPendingEpochStartData.Lock()
	tr.pendingProofRetryInterval = time.Hour
	tr.mutPendingEpochStartData.Unlock()

	tr.receivedMetaBlock(&block.MetaBlock{
		Nonce:      3,
		Epoch:      3,
		EpochStart: block.EpochStart{LastFinalizedHeaders: []block.EpochStartShardData{{}}},
	}, []byte("live-hash"))
	require.Zero(t, numProofRequests.Load())

	tr.OnBootstrapCompleted()
	require.Eventually(t, func() bool {
		return numProofRequests.Load() == 1
	}, time.Second, time.Millisecond)
	tr.mutPendingEpochStartData.Lock()
	numPendingProofs := len(tr.pendingEpochStartProofs)
	tr.mutPendingEpochStartData.Unlock()
	require.Equal(t, numHeaders, numPendingProofs)

	require.True(t, tr.retryPendingEpochStartProofs())
	require.Equal(t, int32(2), numProofRequests.Load())
	mutRequestedHashes.Lock()
	deferredRequestCounts := make([]int, 0, numHeaders-1)
	for nonce := 2; nonce <= numHeaders; nonce++ {
		deferredRequestCounts = append(deferredRequestCounts, requestedHashes[fmt.Sprintf("hash-%d", nonce)])
	}
	mutRequestedHashes.Unlock()
	for _, requestCount := range deferredRequestCounts {
		require.Zero(t, requestCount)
	}

	tr.OnBootstrapCompleted()
	time.Sleep(10 * time.Millisecond)
	require.Equal(t, int32(2), numProofRequests.Load())
}

func TestTrigger_BootstrapAdmissionGatesProofCallback(t *testing.T) {
	t.Parallel()

	var numHeaderLookups atomic.Int32
	headersPool := &mock.HeadersCacherStub{
		GetHeaderByHashCalled: func(_ []byte) (data.HeaderHandler, error) {
			numHeaderLookups.Add(1)
			return &block.MetaBlock{}, nil
		},
	}
	args := createMockShardEpochStartTriggerArguments()
	args.WaitForBootstrapCompletion = true
	args.DataPool = &dataRetrieverMock.PoolsHolderStub{
		HeadersCalled: func() dataRetriever.HeadersPool {
			return headersPool
		},
		MiniBlocksCalled: func() storage.Cacher {
			return cache.NewCacherStub()
		},
		CurrEpochValidatorInfoCalled: func() dataRetriever.ValidatorInfoCacher {
			return &vic.ValidatorInfoCacherStub{}
		},
		ProofsCalled: func() dataRetriever.ProofsPool {
			return &dataRetrieverMock.ProofsPoolMock{}
		},
	}

	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tr.Close() })

	proof := &block.HeaderProof{HeaderShardId: core.MetachainShardId, HeaderHash: []byte("hash")}
	tr.receivedProof(proof)
	require.Zero(t, numHeaderLookups.Load())

	tr.OnBootstrapCompleted()
	tr.receivedProof(proof)
	require.Equal(t, int32(1), numHeaderLookups.Load())
}

func TestTrigger_CloseKeepsBootstrapAdmissionClosed(t *testing.T) {
	t.Parallel()

	var poolScans atomic.Int32
	args := createMockShardEpochStartTriggerArguments()
	args.WaitForBootstrapCompletion = true
	args.DataPool = &dataRetrieverMock.PoolsHolderStub{
		HeadersCalled: func() dataRetriever.HeadersPool {
			return &mock.HeadersCacherStub{
				NoncesCalled: func(_ uint32) []uint64 {
					poolScans.Add(1)
					return nil
				},
			}
		},
		ProofsCalled: func() dataRetriever.ProofsPool {
			return &dataRetrieverMock.ProofsPoolMock{}
		},
		MiniBlocksCalled: func() storage.Cacher {
			return cache.NewCacherStub()
		},
		CurrEpochValidatorInfoCalled: func() dataRetriever.ValidatorInfoCacher {
			return &vic.ValidatorInfoCacherStub{}
		},
	}

	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	require.NoError(t, tr.Close())

	tr.OnBootstrapCompleted()
	require.False(t, tr.callbackAdmission.IsSet())
	require.Zero(t, poolScans.Load())
}

func TestTrigger_CloseRejectsProofCallbackAlreadyInFlight(t *testing.T) {
	t.Parallel()

	headerLookup := make(chan struct{}, 1)
	epochStartHash := []byte("epoch-start")
	epochStartMeta := newEpochStartMetaForTest(1, 10, 10, []byte("parent"))
	args := createHeldFinalTriggerArgs(
		map[string]data.HeaderHandler{string(epochStartHash): epochStartMeta},
		map[string]struct{}{string(epochStartHash): {}},
		true,
	)
	headersPool := args.DataPool.Headers().(*mock.HeadersCacherStub)
	originalGetHeader := headersPool.GetHeaderByHashCalled
	headersPool.GetHeaderByHashCalled = func(hash []byte) (data.HeaderHandler, error) {
		headerLookup <- struct{}{}
		return originalGetHeader(hash)
	}

	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	tr.mutTrigger.Lock()
	callbackDone := make(chan struct{})
	go func() {
		tr.receivedProof(&block.HeaderProof{
			HeaderShardId: core.MetachainShardId,
			HeaderHash:    epochStartHash,
		})
		close(callbackDone)
	}()
	<-headerLookup

	closeDone := make(chan error, 1)
	go func() {
		closeDone <- tr.Close()
	}()
	require.Eventually(t, func() bool {
		return !tr.callbackAdmission.IsSet()
	}, time.Second, time.Millisecond)
	tr.mutTrigger.Unlock()

	select {
	case closeErr := <-closeDone:
		require.NoError(t, closeErr)
	case <-time.After(time.Second):
		require.FailNow(t, "close did not complete")
	}
	select {
	case <-callbackDone:
	case <-time.After(time.Second):
		require.FailNow(t, "proof callback did not complete")
	}
	require.False(t, tr.IsEpochStart())
	require.Empty(t, tr.mapEpochStartHdrs)
}

func TestTrigger_ReceivedHeaderNotEpochStart(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	args.Validity = 2
	args.Finality = 2
	epochStartTrigger, _ := NewEpochStartTrigger(args)

	hash := []byte("hash")
	header := &block.MetaBlock{Nonce: 100}
	header.EpochStart.LastFinalizedHeaders = []block.EpochStartShardData{{ShardID: 0, RootHash: hash, HeaderHash: hash}}
	epochStartTrigger.receivedMetaBlock(header, hash)

	assert.False(t, epochStartTrigger.IsEpochStart())
}

func TestTrigger_ReceivedHeaderIsEpochStartTrue(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	args.Validity = 1
	args.Finality = 2
	epochStartTrigger, _ := NewEpochStartTrigger(args)

	oldEpHeader := &block.MetaBlock{Nonce: 99, Epoch: 0}
	oldHash, _ := core.CalculateHash(args.Marshalizer, args.Hasher, oldEpHeader)

	hash := []byte("hash")
	header := &block.MetaBlock{Nonce: 100, Epoch: 1, PrevHash: oldHash}
	header.EpochStart.LastFinalizedHeaders = []block.EpochStartShardData{{ShardID: 0, RootHash: hash, HeaderHash: hash}}

	prevHash, _ := core.CalculateHash(args.Marshalizer, args.Hasher, header)
	epochStartTrigger.receivedMetaBlock(header, prevHash)
	epochStartTrigger.receivedMetaBlock(oldEpHeader, oldHash)

	header = &block.MetaBlock{Nonce: 101, Epoch: 1, PrevHash: prevHash}
	prevHash, _ = core.CalculateHash(args.Marshalizer, args.Hasher, header)
	epochStartTrigger.receivedMetaBlock(header, prevHash)

	header = &block.MetaBlock{Nonce: 102, Epoch: 1, PrevHash: prevHash}
	currHash, _ := core.CalculateHash(args.Marshalizer, args.Hasher, header)
	epochStartTrigger.receivedMetaBlock(header, currHash)

	assert.True(t, epochStartTrigger.IsEpochStart())
}

func TestTrigger_ReceivedHeaderIsEpochStartTrueWithPeerMiniblocks(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()

	hash := []byte("hash")

	peerMiniblock := &block.MiniBlock{
		TxHashes:        [][]byte{},
		ReceiverShardID: core.AllShardId,
		SenderShardID:   core.MetachainShardId,
	}

	peerMiniBlockHash, _ := args.Marshalizer.Marshal(peerMiniblock)

	miniBlockHeader := block.MiniBlockHeader{
		Hash: peerMiniBlockHash, Type: block.PeerBlock, SenderShardID: core.MetachainShardId, ReceiverShardID: core.AllShardId, TxCount: 1}

	previousHeader99 := &block.MetaBlock{Nonce: 99, Epoch: 0}
	previousHeaderHash, _ := core.CalculateHash(args.Marshalizer, args.Hasher, previousHeader99)

	epochStartHeader := &block.MetaBlock{Nonce: 100, Epoch: 1, PrevHash: previousHeaderHash}
	epochStartHeader.EpochStart.LastFinalizedHeaders = []block.EpochStartShardData{{ShardID: 0, RootHash: hash, HeaderHash: hash}}
	epochStartHeader.MiniBlockHeaders = []block.MiniBlockHeader{miniBlockHeader}
	epochStartHeaderHash, _ := core.CalculateHash(args.Marshalizer, args.Hasher, epochStartHeader)

	newHeader101 := &block.MetaBlock{Nonce: 101, Epoch: 1, PrevHash: epochStartHeaderHash}
	newHeaderHash101, _ := core.CalculateHash(args.Marshalizer, args.Hasher, newHeader101)

	newHeader102 := &block.MetaBlock{Nonce: 102, Epoch: 1, PrevHash: newHeaderHash101}
	newHeaderHash102, _ := core.CalculateHash(args.Marshalizer, args.Hasher, newHeader102)

	hashesToHeaders := make(map[string]data.HeaderHandler)
	hashesToHeaders[string(previousHeaderHash)] = previousHeader99
	hashesToHeaders[string(epochStartHeaderHash)] = epochStartHeader
	hashesToHeaders[string(newHeaderHash101)] = newHeader101
	hashesToHeaders[string(newHeaderHash102)] = newHeader102

	noncesToHeader := make(map[string][]byte)
	noncesToHeader[fmt.Sprint(previousHeader99.Nonce)] = previousHeaderHash
	noncesToHeader[fmt.Sprint(epochStartHeader.Nonce)] = epochStartHeaderHash
	noncesToHeader[fmt.Sprint(newHeader101.Nonce)] = newHeaderHash101
	noncesToHeader[fmt.Sprint(newHeader102.Nonce)] = newHeaderHash102

	args.DataPool = &dataRetrieverMock.PoolsHolderStub{
		HeadersCalled: func() dataRetriever.HeadersPool {
			return &mock.HeadersCacherStub{
				GetHeaderByHashCalled: func(hash []byte) (handler data.HeaderHandler, err error) {
					header, ok := hashesToHeaders[string(hash)]
					if !ok {
						return nil, nil
					}
					return header, nil
				},
				GetHeaderByNonceAndShardIdCalled: func(hdrNonce uint64, shardId uint32) (handlers []data.HeaderHandler, i [][]byte, err error) {
					return nil, nil, nil
				},
			}
		},
		MiniBlocksCalled: func() storage.Cacher {
			return &cache.CacherStub{
				GetCalled: func(key []byte) (value interface{}, ok bool) {
					if bytes.Equal(key, peerMiniBlockHash) {
						return peerMiniblock, true
					}
					return nil, false
				},
			}
		},
		CurrEpochValidatorInfoCalled: func() dataRetriever.ValidatorInfoCacher {
			return &vic.ValidatorInfoCacherStub{}
		},
		ProofsCalled: func() dataRetriever.ProofsPool {
			return &dataRetrieverMock.ProofsPoolMock{}
		},
	}
	args.Uint64Converter = &mock.Uint64ByteSliceConverterMock{
		ToByteSliceCalled: func(u uint64) []byte {
			return []byte(fmt.Sprint(u))
		},
	}
	args.Storage = &storageStubs.ChainStorerStub{
		GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
			return &storageStubs.StorerStub{
				GetCalled: func(key []byte) (bytes []byte, err error) {
					return noncesToHeader[string(key)], nil
				},
				PutCalled: func(key, data []byte) error {
					return nil
				},
			}, nil
		},
	}

	args.Validity = 1
	args.Finality = 2

	epochStartTrigger, _ := NewEpochStartTrigger(args)

	currHash, err := core.CalculateHash(args.Marshalizer, args.Hasher, previousHeader99)
	require.Nil(t, err)
	epochStartTrigger.receivedMetaBlock(previousHeader99, currHash)
	require.False(t, epochStartTrigger.IsEpochStart())

	currHash, err = core.CalculateHash(args.Marshalizer, args.Hasher, epochStartHeader)
	require.Nil(t, err)
	epochStartTrigger.receivedMetaBlock(epochStartHeader, currHash)
	require.False(t, epochStartTrigger.IsEpochStart())

	currHash, err = core.CalculateHash(args.Marshalizer, args.Hasher, newHeader101)
	require.Nil(t, err)
	epochStartTrigger.receivedMetaBlock(newHeader101, currHash)
	require.False(t, epochStartTrigger.IsEpochStart())

	currHash, err = core.CalculateHash(args.Marshalizer, args.Hasher, newHeader102)
	require.Nil(t, err)
	epochStartTrigger.receivedMetaBlock(newHeader102, currHash)
	require.True(t, epochStartTrigger.IsEpochStart())
}

func TestTrigger_Epoch(t *testing.T) {
	t.Parallel()

	epoch := uint32(1)
	args := createMockShardEpochStartTriggerArguments()
	args.Epoch = epoch
	epochStartTrigger, _ := NewEpochStartTrigger(args)

	currentEpoch := epochStartTrigger.Epoch()
	assert.Equal(t, epoch, currentEpoch)
	assert.Equal(t, epoch, epochStartTrigger.processedEpoch())
}

func TestTrigger_RequestEpochStartIfNeeded(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	called := false
	args.RequestHandler = &testscommon.RequestHandlerStub{
		RequestStartOfEpochMetaBlockCalled: func(_ uint32) {
			called = true
		},
	}
	et, _ := NewEpochStartTrigger(args)
	et.epoch = 2

	hash := []byte("hash")
	et.RequestEpochStartIfNeeded(&block.Header{Epoch: 10})
	assert.False(t, called)

	et.RequestEpochStartIfNeeded(&block.MetaBlock{Epoch: 3,
		EpochStart: block.EpochStart{LastFinalizedHeaders: []block.EpochStartShardData{{ShardID: 0, RootHash: hash, HeaderHash: hash}}}})
	assert.False(t, called)

	et.RequestEpochStartIfNeeded(&block.MetaBlock{Epoch: 2})
	assert.False(t, called)

	et.mapEpochStartHdrs[string(hash)] = &block.MetaBlock{Epoch: 3}
	et.RequestEpochStartIfNeeded(&block.MetaBlock{Epoch: 3})
	assert.False(t, called)

	et.RequestEpochStartIfNeeded(&block.MetaBlock{Epoch: 4})
	assert.True(t, called)
}

func TestTrigger_SupernovaEpochStartRecovery(t *testing.T) {
	t.Run("only immediate next Supernova epoch starts recovery", func(t *testing.T) {
		var headerRequests atomic.Int32
		args := createMockShardEpochStartTriggerArguments()
		args.Epoch = 5
		args.EnableEpochsHandler = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
				return flag == common.SupernovaFlag
			},
		}
		args.RequestHandler = &testscommon.RequestHandlerStub{
			RequestMetaHeaderForEpochCalled: func(hash []byte, epoch uint32) {
				require.Equal(t, []byte("epoch-6-meta"), hash)
				require.Equal(t, uint32(6), epoch)
				headerRequests.Add(1)
			},
		}
		args.DataPool = &dataRetrieverMock.PoolsHolderStub{
			HeadersCalled: func() dataRetriever.HeadersPool {
				return &mock.HeadersCacherStub{
					GetHeaderByHashCalled: func(_ []byte) (data.HeaderHandler, error) {
						return nil, errors.New("header not found")
					},
				}
			},
			MiniBlocksCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
			CurrEpochValidatorInfoCalled: func() dataRetriever.ValidatorInfoCacher {
				return &vic.ValidatorInfoCacherStub{}
			},
			ProofsCalled: func() dataRetriever.ProofsPool {
				return &dataRetrieverMock.ProofsPoolMock{}
			},
		}

		tr, err := NewEpochStartTrigger(args)
		require.NoError(t, err)
		defer func() { _ = tr.Close() }()

		tr.RequestEpochStartIfNeeded(&block.Header{Epoch: 7, EpochStartMetaHash: []byte("epoch-7-meta")})
		require.Never(t, func() bool {
			return headerRequests.Load() != 0 || numRecoveryCandidates(tr) != 0
		}, 50*time.Millisecond, 5*time.Millisecond)

		header := &block.Header{Epoch: 6, EpochStartMetaHash: []byte("epoch-6-meta")}
		tr.RequestEpochStartIfNeeded(header)
		tr.RequestEpochStartIfNeeded(header)
		require.Eventually(t, func() bool {
			return headerRequests.Load() >= 1
		}, time.Second, 5*time.Millisecond)
		require.Zero(t, numRecoveryCandidates(tr))
		require.Zero(t, numPendingHeaders(tr))
	})

	t.Run("pre Supernova shard header keeps legacy behavior", func(t *testing.T) {
		args := createMockShardEpochStartTriggerArguments()
		args.Epoch = 5
		requested := make(chan []byte, 1)
		args.RequestHandler = &testscommon.RequestHandlerStub{
			RequestMetaHeaderCalled: func(hash []byte) {
				requested <- hash
			},
		}
		tr, err := NewEpochStartTrigger(args)
		require.NoError(t, err)
		defer func() { _ = tr.Close() }()

		metaHash := []byte("meta")
		tr.RequestEpochStartIfNeeded(&block.Header{Epoch: 6, EpochStartMetaHash: metaHash})
		require.Equal(t, metaHash, <-requested)
		require.Zero(t, numRecoveryCandidates(tr))
		require.Zero(t, numPendingHeaders(tr))
	})

	t.Run("referenced metablock must match the target epoch", func(t *testing.T) {
		metaHash := []byte("wrong-epoch-meta")
		headers := map[string]data.HeaderHandler{
			string(metaHash): newEpochStartMetaForTest(7, 10, 10, []byte("parent")),
		}
		args := createHeldFinalTriggerArgs(headers, map[string]struct{}{}, true)
		args.Epoch = 5
		var proofRequests atomic.Int32
		args.RequestHandler = &testscommon.RequestHandlerStub{
			RequestEquivalentProofByHashForEpochCalled: func(_ uint32, _ []byte, _ uint32) {
				proofRequests.Add(1)
			},
		}

		tr, err := NewEpochStartTrigger(args)
		require.NoError(t, err)
		defer func() { _ = tr.Close() }()

		tr.RequestEpochStartIfNeeded(&block.Header{Epoch: 6, EpochStartMetaHash: metaHash})
		require.Eventually(t, func() bool {
			return numRecoveryCandidates(tr) == 0
		}, time.Second, 5*time.Millisecond)
		require.Zero(t, numPendingHeaders(tr))
		require.Zero(t, proofRequests.Load())
	})

	t.Run("request then recheck consumes an in flight header", func(t *testing.T) {
		args, metaHash := createSupernovaEpochStartRecoveryArgs(false)
		var metaLookups atomic.Int32
		headersPool := args.DataPool.Headers().(*mock.HeadersCacherStub)
		originalGet := headersPool.GetHeaderByHashCalled
		headersPool.GetHeaderByHashCalled = func(hash []byte) (data.HeaderHandler, error) {
			if bytes.Equal(hash, metaHash) && metaLookups.Add(1) == 1 {
				return nil, errors.New("header not found")
			}
			return originalGet(hash)
		}
		var headerRequests atomic.Int32
		args.RequestHandler = &testscommon.RequestHandlerStub{
			RequestMetaHeaderForEpochCalled: func(_ []byte, _ uint32) {
				headerRequests.Add(1)
			},
		}

		tr, err := NewEpochStartTrigger(args)
		require.NoError(t, err)
		defer func() { _ = tr.Close() }()

		tr.RequestEpochStartIfNeeded(&block.Header{Epoch: 6, EpochStartMetaHash: metaHash})
		require.Eventually(t, tr.IsEpochStart, time.Second, 5*time.Millisecond)
		require.Equal(t, int32(1), headerRequests.Load())
		require.Zero(t, numPendingHeaders(tr))
	})

	t.Run("missing validity parent is requested before activation evaluation", func(t *testing.T) {
		parentHash := []byte("missing-parent")
		metaHash := []byte("epoch-start")
		epochStartMeta := newEpochStartMetaForTest(6, 10, 10, parentHash)
		headers := map[string]data.HeaderHandler{string(metaHash): epochStartMeta}
		proofs := map[string]struct{}{string(metaHash): {}}
		args := createHeldFinalTriggerArgs(headers, proofs, true)
		args.Epoch = 5
		var parentRequests atomic.Int32
		args.RequestHandler = &testscommon.RequestHandlerStub{
			RequestMetaHeaderCalled: func(hash []byte) {
				if bytes.Equal(hash, parentHash) {
					parentRequests.Add(1)
				}
			},
		}

		tr, err := NewEpochStartTrigger(args)
		require.NoError(t, err)
		defer func() { _ = tr.Close() }()

		tr.RequestEpochStartIfNeeded(&block.Header{Epoch: 6, EpochStartMetaHash: metaHash})
		require.Eventually(t, func() bool {
			return parentRequests.Load() > 0
		}, time.Second, 5*time.Millisecond)
		require.Zero(t, numPendingFinalityEvidence(tr))
		require.False(t, tr.IsEpochStart())
	})

	t.Run("construction-invalid candidate releases temporary recovery ownership", func(t *testing.T) {
		parentHash := []byte("parent")
		metaHash := []byte("epoch-start")
		headers := map[string]data.HeaderHandler{
			string(parentHash): &block.MetaBlock{Nonce: 9, Round: 9, Epoch: 5},
			string(metaHash):   newEpochStartMetaForTest(6, 10, 10, parentHash),
		}
		proofs := map[string]struct{}{string(metaHash): {}}
		args := createHeldFinalTriggerArgs(headers, proofs, true)
		args.Epoch = 5
		args.HeaderValidator = &mock.HeaderValidatorStub{
			IsHeaderConstructionValidCalled: func(_, _ data.HeaderHandler) error {
				return errors.New("invalid construction")
			},
		}

		tr, err := NewEpochStartTrigger(args)
		require.NoError(t, err)
		defer func() { _ = tr.Close() }()

		tr.RequestEpochStartIfNeeded(&block.Header{Epoch: 6, EpochStartMetaHash: metaHash})
		require.Eventually(t, func() bool {
			return numRecoveryCandidates(tr) == 0 && numPendingFinalityEvidence(tr) == 0
		}, time.Second, 5*time.Millisecond)
		require.False(t, tr.IsEpochStart())
	})

	t.Run("missing miniblocks use the normal synchronization owner", func(t *testing.T) {
		args, metaHash := createSupernovaEpochStartRecoveryArgs(false)
		var syncCalls atomic.Int32
		args.PeerMiniBlocksSyncer = &mock.ValidatorInfoSyncerStub{
			SyncMiniBlocksCalled: func(_ data.HeaderHandler) ([][]byte, data.BodyHandler, error) {
				syncCalls.Add(1)
				return [][]byte{[]byte("missing-miniblock")}, nil, errors.New("missing miniblock")
			},
		}

		tr, err := NewEpochStartTrigger(args)
		require.NoError(t, err)
		defer func() { _ = tr.Close() }()

		header := &block.Header{Epoch: 6, EpochStartMetaHash: metaHash}
		tr.RequestEpochStartIfNeeded(header)
		require.Eventually(t, func() bool {
			tr.mutMissingMiniBlocks.RLock()
			defer tr.mutMissingMiniBlocks.RUnlock()
			return syncCalls.Load() == 1 && len(tr.mapMissingMiniBlocks) == 1
		}, time.Second, 5*time.Millisecond)
		require.Zero(t, numRecoveryCandidates(tr))
	})

	t.Run("missing validator info uses the normal synchronization owner", func(t *testing.T) {
		args, metaHash := createSupernovaEpochStartRecoveryArgs(true)
		var syncCalls atomic.Int32
		args.PeerMiniBlocksSyncer = &mock.ValidatorInfoSyncerStub{
			SyncValidatorsInfoCalled: func(candidateHash string, _ data.BodyHandler) ([][]byte, map[string]*state.ShardValidatorInfo, error) {
				assert.Equal(t, string(metaHash), candidateHash)
				syncCalls.Add(1)
				return [][]byte{[]byte("missing-validator-info")}, nil, errors.New("missing validator info")
			},
		}

		tr, err := NewEpochStartTrigger(args)
		require.NoError(t, err)
		defer func() { _ = tr.Close() }()

		header := &block.Header{Epoch: 6, EpochStartMetaHash: metaHash}
		tr.RequestEpochStartIfNeeded(header)
		require.Eventually(t, func() bool {
			tr.mutMissingValidatorsInfo.RLock()
			defer tr.mutMissingValidatorsInfo.RUnlock()
			return syncCalls.Load() == 1 && len(tr.mapMissingValidatorsInfo) == 1
		}, time.Second, 5*time.Millisecond)
		require.Zero(t, numRecoveryCandidates(tr))
	})

	t.Run("synced validator info is added for the epoch of the epoch start meta", func(t *testing.T) {
		args, metaHash := createSupernovaEpochStartRecoveryArgs(true)
		validatorInfoHash := "validator-info"
		args.PeerMiniBlocksSyncer = &mock.ValidatorInfoSyncerStub{
			SyncValidatorsInfoCalled: func(_ string, _ data.BodyHandler) ([][]byte, map[string]*state.ShardValidatorInfo, error) {
				return nil, map[string]*state.ShardValidatorInfo{validatorInfoHash: {}}, nil
			},
		}
		var numAdded atomic.Int32
		var addedEpoch atomic.Uint32
		args.DataPool.(*dataRetrieverMock.PoolsHolderStub).CurrEpochValidatorInfoCalled = func() dataRetriever.ValidatorInfoCacher {
			return &vic.ValidatorInfoCacherStub{
				AddValidatorInfoCalled: func(hash []byte, _ *state.ShardValidatorInfo, epoch uint32) {
					assert.Equal(t, validatorInfoHash, string(hash))
					addedEpoch.Store(epoch)
					numAdded.Add(1)
				},
			}
		}

		tr, err := NewEpochStartTrigger(args)
		require.NoError(t, err)
		defer func() { _ = tr.Close() }()

		tr.RequestEpochStartIfNeeded(&block.Header{Epoch: 6, EpochStartMetaHash: metaHash})
		require.Eventually(t, func() bool {
			return numAdded.Load() > 0
		}, time.Second, 5*time.Millisecond)
		require.Equal(t, uint32(6), addedEpoch.Load())
	})
}

func TestTrigger_MetaBlockValidityClampsStepsToNonce(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	args.Validity = 2
	var validationCalls atomic.Int32
	args.HeaderValidator = &mock.HeaderValidatorStub{
		IsHeaderConstructionValidCalled: func(_, _ data.HeaderHandler) error {
			validationCalls.Add(1)
			return nil
		},
	}

	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tr.Close()) })

	genesisHash := "genesis"
	genesisHeader := &block.MetaBlock{Nonce: 0}
	tr.mutTrigger.Lock()
	tr.mapHashHdr[genesisHash] = genesisHeader
	tr.mapNonceHashes[0] = []string{genesisHash}

	result := tr.metaBlockValidity("candidate", &block.MetaBlock{Nonce: 1, PrevHash: []byte(genesisHash)})
	genesisResult := tr.metaBlockValidity("genesis", genesisHeader)
	tr.mutTrigger.Unlock()

	require.Equal(t, metaBlockValidityValid, result)
	require.Equal(t, int32(1), validationCalls.Load())
	require.Equal(t, metaBlockValidityValid, genesisResult)
	require.Equal(t, int32(1), validationCalls.Load())
}

func TestTrigger_PerHashRecoveryDoesNotClearEpochHeaderRecovery(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	defer func() { _ = tr.Close() }()

	const epoch = uint32(6)
	tr.mutPendingEpochStartData.Lock()
	tr.pendingEpochStartHeaders[epoch] = struct{}{}
	tr.epochStartRecoveryCandidates["candidate"] = epoch
	tr.mutPendingEpochStartData.Unlock()

	tr.discardEpochStartRecoveryCandidate("candidate", epoch, tr.recoveryGeneration)
	require.Equal(t, 1, numPendingHeaders(tr))

	tr.mutPendingEpochStartData.Lock()
	tr.epochStartRecoveryCandidates["candidate"] = epoch
	tr.mutPendingEpochStartData.Unlock()
	require.True(t, tr.moveRecoveryToPendingProof([]byte("candidate"), epoch, tr.recoveryGeneration))
	require.Equal(t, 1, numPendingHeaders(tr))
}

func TestTrigger_ClosePreventsFinalityRecoveryFromBeingRecreated(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	require.NoError(t, tr.Close())

	added := tr.addPendingFinalityEvidence(finalityEvidenceRequest{
		epoch: 6,
		hash:  []byte("epoch-start"),
	})

	require.False(t, added)
	require.Zero(t, numPendingFinalityEvidence(tr))
	require.Zero(t, numRecoveryCandidates(tr))
}

func TestTrigger_StaleGenerationCannotMutateRecreatedRecoveryState(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	defer func() { _ = tr.Close() }()

	const epoch = uint32(6)
	const key = "epoch-start"
	staleGeneration := tr.recoveryGeneration
	tr.resetPendingEpochStartData()

	tr.mutPendingEpochStartData.Lock()
	tr.epochStartRecoveryCandidates[key] = epoch
	tr.pendingEpochStartProofs[key] = pendingEpochStartProof{epoch: epoch}
	tr.pendingEpochStartHeaders[epoch] = struct{}{}
	tr.pendingFinalityEvidence[key] = finalityEvidenceRequest{epoch: epoch, hash: []byte(key)}
	tr.mutPendingEpochStartData.Unlock()

	require.False(t, tr.moveCandidateToPendingHeader([]byte(key), epoch, staleGeneration))
	require.False(t, tr.addPendingProofForGeneration([]byte("other"), epoch, &staleGeneration))
	require.False(t, tr.addPendingFinalityEvidenceForGeneration(finalityEvidenceRequest{
		epoch: epoch,
		hash:  []byte("other"),
	}, &staleGeneration))
	tr.removeEpochStartRecoveryCandidateForGeneration(key, epoch, staleGeneration)
	tr.removePendingEpochStartProofForGeneration(key, epoch, staleGeneration)
	tr.removePendingEpochStartHeaderForGeneration(epoch, staleGeneration)
	tr.removePendingFinalityEvidenceForGeneration(key, staleGeneration)

	tr.mutPendingEpochStartData.Lock()
	defer tr.mutPendingEpochStartData.Unlock()
	require.Equal(t, epoch, tr.epochStartRecoveryCandidates[key])
	require.Equal(t, epoch, tr.pendingEpochStartProofs[key].epoch)
	require.Contains(t, tr.pendingEpochStartHeaders, epoch)
	require.Equal(t, epoch, tr.pendingFinalityEvidence[key].epoch)
	require.NotContains(t, tr.pendingEpochStartProofs, "other")
	require.NotContains(t, tr.pendingFinalityEvidence, "other")
}

func numRecoveryCandidates(t *trigger) int {
	t.mutPendingEpochStartData.Lock()
	defer t.mutPendingEpochStartData.Unlock()

	return len(t.epochStartRecoveryCandidates)
}

func numPendingHeaders(t *trigger) int {
	t.mutPendingEpochStartData.Lock()
	defer t.mutPendingEpochStartData.Unlock()

	return len(t.pendingEpochStartHeaders)
}

func TestTrigger_RevertStateToBlockBehindEpochStart(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()

	prevEpochHdr := &block.Header{Round: 20, Epoch: 2}
	prevEpochHdrBuff, _ := args.Marshalizer.Marshal(prevEpochHdr)

	args.Storage = &storageStubs.ChainStorerStub{
		GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
			return &storageStubs.StorerStub{
				GetCalled: func(key []byte) (bytes []byte, err error) {
					return []byte("hash"), nil
				},
				PutCalled: func(key, data []byte) error {
					return nil
				},
				SearchFirstCalled: func(key []byte) (bytes []byte, err error) {
					return prevEpochHdrBuff, nil
				},
				RemoveCalled: func(key []byte) error {
					return nil
				},
			}, nil
		},
	}
	et, _ := NewEpochStartTrigger(args)

	prevHdr := &block.Header{Round: 29, Epoch: 2}
	prevHash, _ := core.CalculateHash(et.marshaller, et.hasher, prevHdr)

	epochStartShHdr := &block.Header{
		Nonce:              30,
		PrevHash:           prevHash,
		Round:              30,
		EpochStartMetaHash: []byte("metaHash"),
		Epoch:              3,
	}
	et.SetProcessed(epochStartShHdr, nil)

	err := et.RevertStateToBlock(epochStartShHdr)
	assert.Nil(t, err)
	assert.Equal(t, et.epoch, epochStartShHdr.Epoch)
	assert.False(t, et.IsEpochStart())

	err = et.RevertStateToBlock(prevHdr)
	assert.Nil(t, err)
	assert.True(t, et.IsEpochStart())
}

func TestTrigger_LastCommitedShardEpochStartBlock(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	et, _ := NewEpochStartTrigger(args)

	epoch := uint32(37)

	epochStartNonce := uint64(100)
	epochStartRound := uint64(101)
	ecpohStartTimeStamp := uint64(102)

	epochStartShHdr := &block.Header{
		Epoch:              epoch,
		Nonce:              epochStartNonce,
		Round:              epochStartRound,
		TimeStamp:          ecpohStartTimeStamp,
		EpochStartMetaHash: []byte("metaHash"),
	}

	nonce := uint64(200)
	round := uint64(201)
	timeStamp := uint64(202)

	shHdr := &block.Header{
		Epoch:     epoch,
		Nonce:     nonce,
		Round:     round,
		TimeStamp: timeStamp,
	}

	et.SetProcessed(epochStartShHdr, nil)
	et.SetProcessed(shHdr, nil)

	lastCommitedEpochStartBlock, err := et.LastCommitedEpochStartHdr()
	require.Nil(t, err)
	require.Equal(t, epochStartShHdr, lastCommitedEpochStartBlock)
}

func TestTrigger_RevertStateToBlockBehindEpochStartNoBlockInAnEpoch(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()

	prevEpochHdr := &block.Header{Round: 20, Epoch: 1}
	prevEpochHdrBuff, _ := args.Marshalizer.Marshal(prevEpochHdr)

	epochStartKey := core.EpochStartIdentifier(prevEpochHdr.Epoch)

	args.Storage = &storageStubs.ChainStorerStub{
		GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
			return &storageStubs.StorerStub{
				GetCalled: func(key []byte) (bytes []byte, err error) {
					return []byte("hash"), nil
				},
				PutCalled: func(key, data []byte) error {
					return nil
				},
				SearchFirstCalled: func(key []byte) ([]byte, error) {
					if bytes.Equal(key, []byte(epochStartKey)) {
						return prevEpochHdrBuff, nil
					}
					return nil, epochStart.ErrMissingHeader
				},
				RemoveCalled: func(key []byte) error {
					return nil
				},
			}, nil
		},
	}
	et, _ := NewEpochStartTrigger(args)

	// epoch 2 produced no shard block: the last block before the epoch 3 start is still epoch 1
	prevHdr := &block.Header{Round: 29, Epoch: 1}
	prevHash, _ := core.CalculateHash(et.marshaller, et.hasher, prevHdr)

	epochStartShHdr := &block.Header{
		Nonce:              30,
		PrevHash:           prevHash,
		Round:              30,
		EpochStartMetaHash: []byte("metaHash"),
		Epoch:              3,
	}
	et.SetProcessed(epochStartShHdr, nil)

	err := et.RevertStateToBlock(epochStartShHdr)
	assert.Nil(t, err)
	assert.Equal(t, et.epoch, epochStartShHdr.Epoch)
	assert.False(t, et.IsEpochStart())

	err = et.RevertStateToBlock(prevHdr)
	assert.Nil(t, err)
	assert.True(t, et.IsEpochStart())
	assert.Equal(t, et.epochStartShardHeader.GetEpoch(), prevEpochHdr.Epoch)
}

func TestTrigger_RevertStateToBlockMissingEpochStartHeaderErrors(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()

	args.Storage = &storageStubs.ChainStorerStub{
		GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
			return &storageStubs.StorerStub{
				GetCalled: func(key []byte) ([]byte, error) {
					return []byte("hash"), nil
				},
				PutCalled: func(key, data []byte) error {
					return nil
				},
				SearchFirstCalled: func(key []byte) ([]byte, error) {
					return nil, epochStart.ErrMissingHeader
				},
				RemoveCalled: func(key []byte) error {
					return nil
				},
			}, nil
		},
	}
	et, _ := NewEpochStartTrigger(args)

	prevHdr := &block.Header{Round: 29, Epoch: 2}
	prevHash, _ := core.CalculateHash(et.marshaller, et.hasher, prevHdr)

	epochStartShHdr := &block.Header{
		Nonce:              30,
		PrevHash:           prevHash,
		Round:              30,
		EpochStartMetaHash: []byte("metaHash"),
		Epoch:              3,
	}
	et.SetProcessed(epochStartShHdr, nil)

	// the target's own epoch start is missing from storage: corruption must surface, not be
	// papered over with fabricated older state
	err := et.RevertStateToBlock(prevHdr)
	assert.Equal(t, epochStart.ErrMissingHeader, err)
	assert.Equal(t, epochStartShHdr.Epoch, et.epochStartShardHeader.GetEpoch())
}

func TestTrigger_RevertStateToBlockSupernovaRestoresCommittedBaseAndRecoversExactHash(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	args.Epoch = 2
	args.EnableEpochsHandler = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
		IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
			return flag == common.AndromedaFlag || flag == common.SupernovaFlag
		},
	}

	previousMetaHash := []byte("epoch-two-meta")
	previousEpochStart := &block.Header{Epoch: 2, Round: 20, EpochStartMetaHash: previousMetaHash}
	previousEpochStartBytes, err := args.Marshalizer.Marshal(previousEpochStart)
	require.NoError(t, err)
	previousMeta := &block.MetaBlock{Epoch: 2, Round: 19}
	previousMetaBytes, err := args.Marshalizer.Marshal(previousMeta)
	require.NoError(t, err)

	var mutSavedRegistry sync.Mutex
	var savedRegistry []byte
	var removedEpoch uint32
	shardStorer := &storageStubs.StorerStub{
		SearchFirstCalled: func(_ []byte) ([]byte, error) {
			return previousEpochStartBytes, nil
		},
		PutCalled: func(_, _ []byte) error { return nil },
		RemoveCalled: func(key []byte) error {
			if string(key) == core.EpochStartIdentifier(3) {
				removedEpoch = 3
			}
			return nil
		},
	}
	metaStorer := &storageStubs.StorerStub{
		SearchFirstCalled: func(_ []byte) ([]byte, error) {
			return previousMetaBytes, nil
		},
		PutCalled: func(_, _ []byte) error { return nil },
	}
	triggerStorer := &storageStubs.StorerStub{
		PutCalled: func(_, value []byte) error {
			mutSavedRegistry.Lock()
			savedRegistry = bytes.Clone(value)
			mutSavedRegistry.Unlock()
			return nil
		},
	}
	otherStorer := &storageStubs.StorerStub{}
	args.Storage = &storageStubs.ChainStorerStub{
		GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
			switch unitType {
			case dataRetriever.BlockHeaderUnit:
				return shardStorer, nil
			case dataRetriever.MetaBlockUnit:
				return metaStorer, nil
			case dataRetriever.BootstrapUnit:
				return triggerStorer, nil
			default:
				return otherStorer, nil
			}
		},
	}

	recoveryHash := []byte("epoch-three-meta")
	requested := make(chan struct{}, 1)
	args.RequestHandler = &testscommon.RequestHandlerStub{
		RequestMetaHeaderForEpochCalled: func(hash []byte, epoch uint32) {
			if bytes.Equal(hash, recoveryHash) && epoch == 3 {
				requested <- struct{}{}
			}
		},
	}

	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tr.Close()) })

	previousBlock := &block.Header{Epoch: 2, Round: 29}
	previousBlockHash, err := core.CalculateHash(tr.marshaller, tr.hasher, previousBlock)
	require.NoError(t, err)
	rolledBackHeader := &block.Header{
		Epoch:              3,
		Round:              30,
		Nonce:              30,
		PrevHash:           previousBlockHash,
		EpochStartMetaHash: recoveryHash,
	}
	tr.SetProcessed(rolledBackHeader, nil)

	tr.mutTrigger.Lock()
	tr.metaEpoch = 4
	tr.isEpochStart = true
	tr.newEpochHdrReceived = true
	tr.epochStartRound = 40
	tr.epochFinalityAttestingRound = 41
	tr.epochMetaBlockHash = []byte("stale-epoch-four")
	tr.epochStartMeta = &block.MetaBlock{Epoch: 4, Round: 40}
	tr.mapEpochStartHdrs["stale"] = tr.epochStartMeta
	tr.mapPreparedEpochStartHdrs["stale"] = struct{}{}
	tr.mutTrigger.Unlock()
	tr.mutMissingMiniBlocks.Lock()
	tr.mapMissingMiniBlocks["stale"] = 4
	tr.mutMissingMiniBlocks.Unlock()
	tr.mutMissingValidatorsInfo.Lock()
	tr.mapMissingValidatorsInfo["stale"] = 4
	tr.mutMissingValidatorsInfo.Unlock()
	tr.mutPendingEpochStartData.Lock()
	tr.pendingEpochStartHeaders[4] = struct{}{}
	tr.mutPendingEpochStartData.Unlock()

	err = tr.RevertStateToBlock(previousBlock)
	require.NoError(t, err)
	select {
	case <-requested:
	case <-time.After(time.Second):
		require.FailNow(t, "exact epoch-start recovery was not requested")
	}

	require.Equal(t, uint32(3), tr.Epoch())
	require.Equal(t, uint32(2), tr.processedEpoch())
	require.Equal(t, uint32(2), tr.MetaEpoch())
	require.False(t, tr.IsEpochStart())
	require.Equal(t, previousMetaHash, tr.EpochStartMetaHdrHash())
	require.Equal(t, uint64(19), tr.EpochStartRound())
	require.Equal(t, uint64(19), tr.EpochFinalityAttestingRound())
	require.Equal(t, uint32(3), removedEpoch)
	require.Empty(t, tr.mapEpochStartHdrs)
	require.Empty(t, tr.mapPreparedEpochStartHdrs)
	tr.mutMissingMiniBlocks.RLock()
	require.Empty(t, tr.mapMissingMiniBlocks)
	tr.mutMissingMiniBlocks.RUnlock()
	tr.mutMissingValidatorsInfo.RLock()
	require.Empty(t, tr.mapMissingValidatorsInfo)
	tr.mutMissingValidatorsInfo.RUnlock()

	mutSavedRegistry.Lock()
	registryBytes := bytes.Clone(savedRegistry)
	mutSavedRegistry.Unlock()
	registry, err := epochStart.UnmarshalShardTrigger(args.Marshalizer, registryBytes)
	require.NoError(t, err)
	require.Equal(t, uint32(3), registry.GetEpoch())
	require.Equal(t, uint32(2), registry.GetMetaEpoch())
	require.Equal(t, uint32(2), registry.GetEpochStartHeaderHandler().GetEpoch())
	require.False(t, registry.GetIsEpochStart())
}

func TestTrigger_RevertStateToBlockSupernovaToEpochZeroRecoversExactHash(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	args.EnableEpochsHandler = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
		IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
			return flag == common.AndromedaFlag || flag == common.SupernovaFlag
		},
	}

	triggerStorer := &storageStubs.StorerStub{}
	shardStorer := &storageStubs.StorerStub{}
	metaStorer := &storageStubs.StorerStub{
		SearchFirstCalled: func(_ []byte) ([]byte, error) {
			return nil, epochStart.ErrMissingHeader
		},
	}
	otherStorer := &storageStubs.StorerStub{}
	args.Storage = &storageStubs.ChainStorerStub{
		GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
			switch unitType {
			case dataRetriever.BlockHeaderUnit:
				return shardStorer, nil
			case dataRetriever.MetaBlockUnit:
				return metaStorer, nil
			case dataRetriever.BootstrapUnit:
				return triggerStorer, nil
			default:
				return otherStorer, nil
			}
		},
	}

	recoveryHash := []byte("epoch-one-meta")
	requested := make(chan struct{}, 1)
	args.RequestHandler = &testscommon.RequestHandlerStub{
		RequestMetaHeaderForEpochCalled: func(hash []byte, epoch uint32) {
			if bytes.Equal(hash, recoveryHash) && epoch == 1 {
				requested <- struct{}{}
			}
		},
	}

	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tr.Close()) })

	previousBlock := &block.Header{Epoch: 0, Round: 9}
	previousBlockHash, err := core.CalculateHash(tr.marshaller, tr.hasher, previousBlock)
	require.NoError(t, err)
	rolledBackHeader := &block.Header{
		Epoch:              1,
		Round:              10,
		Nonce:              10,
		PrevHash:           previousBlockHash,
		EpochStartMetaHash: recoveryHash,
	}
	tr.SetProcessed(rolledBackHeader, nil)

	err = tr.RevertStateToBlock(previousBlock)
	require.NoError(t, err)
	select {
	case <-requested:
	case <-time.After(time.Second):
		require.FailNow(t, "exact epoch-start recovery was not requested")
	}

	require.Equal(t, uint32(1), tr.Epoch())
	require.Equal(t, uint32(0), tr.processedEpoch())
	require.Equal(t, uint32(0), tr.MetaEpoch())
	require.False(t, tr.IsEpochStart())
}

func TestTrigger_RevertStateToBlockSupernovaPersistenceFailureRestoresState(t *testing.T) {
	t.Parallel()

	errPersistence := errors.New("persistence failed")
	args := createMockShardEpochStartTriggerArguments()
	args.Epoch = 2
	args.EnableEpochsHandler = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
		IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
			return flag == common.SupernovaFlag
		},
	}

	previousEpochStart := &block.Header{Epoch: 2, Round: 20, EpochStartMetaHash: []byte("epoch-two-meta")}
	previousEpochStartBytes, err := args.Marshalizer.Marshal(previousEpochStart)
	require.NoError(t, err)
	previousMetaBytes, err := args.Marshalizer.Marshal(&block.MetaBlock{Epoch: 2, Round: 19})
	require.NoError(t, err)

	var failPersistence atomic.Bool
	var removals atomic.Int32
	shardStorer := &storageStubs.StorerStub{
		SearchFirstCalled: func(_ []byte) ([]byte, error) { return previousEpochStartBytes, nil },
		RemoveCalled: func(_ []byte) error {
			removals.Add(1)
			return nil
		},
	}
	metaStorer := &storageStubs.StorerStub{
		SearchFirstCalled: func(_ []byte) ([]byte, error) { return previousMetaBytes, nil },
	}
	triggerStorer := &storageStubs.StorerStub{
		PutCalled: func(_, _ []byte) error {
			if failPersistence.Load() {
				return errPersistence
			}
			return nil
		},
	}
	otherStorer := &storageStubs.StorerStub{}
	args.Storage = &storageStubs.ChainStorerStub{
		GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
			switch unitType {
			case dataRetriever.BlockHeaderUnit:
				return shardStorer, nil
			case dataRetriever.MetaBlockUnit:
				return metaStorer, nil
			case dataRetriever.BootstrapUnit:
				return triggerStorer, nil
			default:
				return otherStorer, nil
			}
		},
	}
	var requests atomic.Int32
	args.RequestHandler = &testscommon.RequestHandlerStub{
		RequestMetaHeaderForEpochCalled: func(_ []byte, _ uint32) {
			requests.Add(1)
		},
	}

	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tr.Close()) })
	previousBlock := &block.Header{Epoch: 2, Round: 29}
	previousBlockHash, err := core.CalculateHash(tr.marshaller, tr.hasher, previousBlock)
	require.NoError(t, err)
	rolledBackHeader := &block.Header{
		Epoch:              3,
		Round:              30,
		PrevHash:           previousBlockHash,
		EpochStartMetaHash: []byte("epoch-three-meta"),
	}
	tr.mutTrigger.Lock()
	tr.epoch = 3
	tr.epochStartShardHeader = rolledBackHeader
	tr.metaEpoch = 4
	tr.isEpochStart = true
	tr.newEpochHdrReceived = true
	tr.epochStartRound = 40
	tr.epochFinalityAttestingRound = 41
	tr.epochMetaBlockHash = []byte("epoch-four-meta")
	tr.epochStartMeta = &block.MetaBlock{Epoch: 4, Round: 40}
	tr.mapEpochStartHdrs["stale"] = tr.epochStartMeta
	tr.mutTrigger.Unlock()
	tr.mutPendingEpochStartData.Lock()
	tr.pendingEpochStartHeaders[4] = struct{}{}
	tr.mutPendingEpochStartData.Unlock()

	failPersistence.Store(true)
	err = tr.RevertStateToBlock(previousBlock)
	require.ErrorIs(t, err, errPersistence)
	require.Equal(t, uint32(3), tr.processedEpoch())
	require.Equal(t, uint32(4), tr.MetaEpoch())
	require.True(t, tr.IsEpochStart())
	require.Equal(t, []byte("epoch-four-meta"), tr.EpochStartMetaHdrHash())
	require.Same(t, rolledBackHeader, tr.epochStartShardHeader)
	require.Contains(t, tr.mapEpochStartHdrs, "stale")
	require.Equal(t, 1, numPendingHeaders(tr))
	require.Zero(t, removals.Load())
	require.Zero(t, requests.Load())
}

func TestTrigger_ReceivedEpochStartHeaderChangeEpochFinalityAttestingRound(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	args.Validity = 1
	args.Finality = 1
	epochStartTrigger, _ := NewEpochStartTrigger(args)

	oldEpHeader := &block.MetaBlock{Nonce: 99, Round: 99, Epoch: 0}
	oldHash, _ := core.CalculateHash(args.Marshalizer, args.Hasher, oldEpHeader)

	hash := []byte("hash")
	header := &block.MetaBlock{Nonce: 100, Round: 100, Epoch: 1, PrevHash: oldHash}
	header.EpochStart.LastFinalizedHeaders = []block.EpochStartShardData{{ShardID: 0, RootHash: hash, HeaderHash: hash}}

	epochStartHash, _ := core.CalculateHash(args.Marshalizer, args.Hasher, header)
	epochStartTrigger.receivedMetaBlock(header, epochStartHash)
	epochStartTrigger.receivedMetaBlock(oldEpHeader, oldHash)

	header102 := &block.MetaBlock{Nonce: 101, Round: 102, Epoch: 1, PrevHash: epochStartHash}
	hash102, _ := core.CalculateHash(args.Marshalizer, args.Hasher, header102)
	epochStartTrigger.receivedMetaBlock(header102, hash102)

	require.True(t, epochStartTrigger.IsEpochStart())
	require.Equal(t, uint64(102), epochStartTrigger.EpochFinalityAttestingRound())

	header = &block.MetaBlock{Nonce: 101, Round: 101, Epoch: 1, PrevHash: epochStartHash}
	currHash, _ := core.CalculateHash(args.Marshalizer, args.Hasher, header)
	epochStartTrigger.receivedMetaBlock(header, currHash)

	require.Equal(t, uint64(101), epochStartTrigger.EpochFinalityAttestingRound())

	header103 := &block.MetaBlock{Nonce: 102, Round: 103, Epoch: 1, PrevHash: hash102}
	hash103, _ := core.CalculateHash(args.Marshalizer, args.Hasher, header102)
	epochStartTrigger.receivedMetaBlock(header103, hash103)
	require.Equal(t, uint64(102), epochStartTrigger.EpochFinalityAttestingRound())
}

func TestTrigger_ReceivedHeaderChangeEpochWithoutPrevHeader(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	args.Validity = 1
	args.Finality = 1

	oldEpHeader := &block.MetaBlock{Nonce: 99, Round: 99, Epoch: 0}
	oldHash, _ := core.CalculateHash(args.Marshalizer, args.Hasher, oldEpHeader)

	hash := []byte("hash")
	epochStartHeader := &block.MetaBlock{Nonce: 100, Round: 100, Epoch: 1, PrevHash: oldHash}
	epochStartHeader.EpochStart.LastFinalizedHeaders = []block.EpochStartShardData{{ShardID: 0, RootHash: hash, HeaderHash: hash}}
	epochStartHash, _ := core.CalculateHash(args.Marshalizer, args.Hasher, epochStartHeader)

	nextHeader := &block.MetaBlock{Nonce: 101, Round: 101, Epoch: 1, PrevHash: epochStartHash}
	nextHeaderHash, _ := core.CalculateHash(args.Marshalizer, args.Hasher, nextHeader)

	numGetHeadersFromPoolCalls := 0
	args.DataPool = &dataRetrieverMock.PoolsHolderStub{
		HeadersCalled: func() dataRetriever.HeadersPool {
			return &mock.HeadersCacherStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					if bytes.Equal(hash, oldHash) {
						if numGetHeadersFromPoolCalls == 0 {
							numGetHeadersFromPoolCalls++
							return nil, errors.New("not found")
						}

						return oldEpHeader, nil
					}

					if bytes.Equal(hash, epochStartHash) {
						return epochStartHeader, nil
					}
					if bytes.Equal(hash, nextHeaderHash) {
						return nextHeader, nil
					}

					return &block.MetaBlock{}, nil
				},
				GetHeaderByNonceAndShardIdCalled: func(hdrNonce uint64, shardId uint32) ([]data.HeaderHandler, [][]byte, error) {
					if hdrNonce == epochStartHeader.Nonce {
						return []data.HeaderHandler{epochStartHeader}, [][]byte{epochStartHash}, nil
					}

					if hdrNonce == nextHeader.Nonce {
						return []data.HeaderHandler{nextHeader}, [][]byte{nextHeaderHash}, nil
					}

					return make([]data.HeaderHandler, 0), make([][]byte, 0), nil
				},
			}
		},
		MiniBlocksCalled: func() storage.Cacher {
			return cache.NewCacherStub()
		},
		CurrEpochValidatorInfoCalled: func() dataRetriever.ValidatorInfoCacher {
			return &vic.ValidatorInfoCacherStub{}
		},
		ProofsCalled: func() dataRetriever.ProofsPool {
			return &dataRetrieverMock.ProofsPoolMock{}
		},
	}

	args.Storage = &storageStubs.ChainStorerStub{
		GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
			return &storageStubs.StorerStub{
				GetCalled: func(key []byte) (b []byte, err error) {
					if bytes.Equal(key, oldHash) {
						return nil, errors.New("failed to get header from storage")
					}

					if bytes.Equal(key, nextHeaderHash) {
						return nextHeaderHash, nil
					}

					return []byte("hash"), nil
				},
				PutCalled: func(key, data []byte) error {
					return nil
				},
			}, nil
		},
	}

	epochStartTrigger, err := NewEpochStartTrigger(args)
	require.Nil(t, err)

	epochStartTrigger.receivedMetaBlock(epochStartHeader, epochStartHash)

	require.False(t, epochStartTrigger.IsEpochStart())

	epochStartTrigger.receivedMetaBlock(epochStartHeader, epochStartHash)

	require.True(t, epochStartTrigger.IsEpochStart())
}

func TestTrigger_ReceivedMetaBlock_WithoutProof(t *testing.T) {
	t.Parallel()

	t.Run("receivedMetaBlock should request proof when missing", func(t *testing.T) {
		t.Parallel()

		var proofRequested atomic.Int32
		var requestedHashMut sync.Mutex
		var requestedHash []byte
		var requestedEpoch uint32

		args := createMockShardEpochStartTriggerArguments()
		args.Epoch = 5
		args.EnableEpochsHandler = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
				return flag == common.AndromedaFlag
			},
		}
		args.RequestHandler = &testscommon.RequestHandlerStub{
			RequestEquivalentProofByHashForEpochCalled: func(headerShard uint32, headerHash []byte, epoch uint32) {
				requestedHashMut.Lock()
				requestedHash = headerHash
				requestedEpoch = epoch
				requestedHashMut.Unlock()
				proofRequested.Add(1)
			},
		}

		args.DataPool = &dataRetrieverMock.PoolsHolderStub{
			HeadersCalled: func() dataRetriever.HeadersPool {
				return &mock.HeadersCacherStub{}
			},
			MiniBlocksCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
			CurrEpochValidatorInfoCalled: func() dataRetriever.ValidatorInfoCacher {
				return &vic.ValidatorInfoCacherStub{}
			},
			ProofsCalled: func() dataRetriever.ProofsPool {
				return &dataRetrieverMock.ProofsPoolMock{
					GetProofCalled: func(_ uint32, _ []byte) (data.HeaderProofHandler, error) {
						return nil, errors.New("proof not found")
					},
				}
			},
		}

		et, err := NewEpochStartTrigger(args)
		require.Nil(t, err)
		defer func() {
			_ = et.Close()
		}()

		metaBlockHash := []byte("metablock-hash")
		et.receivedMetaBlock(&block.MetaBlock{
			Nonce:      10,
			Round:      42,
			Epoch:      6,
			EpochStart: block.EpochStart{LastFinalizedHeaders: []block.EpochStartShardData{{}}},
		}, metaBlockHash)

		time.Sleep(10 * time.Millisecond)

		require.Equal(t, int32(1), proofRequested.Load())

		requestedHashMut.Lock()
		require.Equal(t, metaBlockHash, requestedHash)
		require.Equal(t, uint32(6), requestedEpoch)
		requestedHashMut.Unlock()
	})
}

type pendingProofTestHarness struct {
	trigger        *trigger
	proofRequests  atomic.Int32
	headerRequests atomic.Int32

	mutRequested        sync.Mutex
	lastProofRequested  []byte
	lastProofEpoch      uint32
	lastHeaderEpoch     uint32
	proofRequestsByHash map[string]int

	mutPools      sync.Mutex
	pooledHeaders map[string]data.HeaderHandler
	pooledProofs  map[string]data.HeaderProofHandler
}

func newPendingProofTestHarness(t *testing.T, triggerEpoch uint32) *pendingProofTestHarness {
	h := &pendingProofTestHarness{
		pooledHeaders:       make(map[string]data.HeaderHandler),
		pooledProofs:        make(map[string]data.HeaderProofHandler),
		proofRequestsByHash: make(map[string]int),
	}

	args := createMockShardEpochStartTriggerArguments()
	args.Epoch = triggerEpoch
	args.EnableEpochsHandler = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
		IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
			return flag == common.AndromedaFlag
		},
	}
	// round handler far ahead of header rounds skips the late-broadcast wait in updateTriggerHeaderData
	args.RoundHandler = &mock.RoundHandlerStub{IndexCalled: func() int64 {
		return 1000
	}}
	args.RequestHandler = &testscommon.RequestHandlerStub{
		RequestEquivalentProofByHashForEpochCalled: func(headerShard uint32, headerHash []byte, epoch uint32) {
			h.mutRequested.Lock()
			h.lastProofRequested = headerHash
			h.lastProofEpoch = epoch
			h.proofRequestsByHash[string(headerHash)]++
			h.mutRequested.Unlock()
			h.proofRequests.Add(1)
		},
		RequestStartOfEpochMetaBlockCalled: func(epoch uint32) {
			h.mutRequested.Lock()
			h.lastHeaderEpoch = epoch
			h.mutRequested.Unlock()
			h.headerRequests.Add(1)
		},
	}
	args.DataPool = &dataRetrieverMock.PoolsHolderStub{
		HeadersCalled: func() dataRetriever.HeadersPool {
			return &mock.HeadersCacherStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					h.mutPools.Lock()
					defer h.mutPools.Unlock()
					header, found := h.pooledHeaders[string(hash)]
					if !found {
						return nil, errors.New("header not found")
					}
					return header, nil
				},
			}
		},
		MiniBlocksCalled: func() storage.Cacher {
			return cache.NewCacherStub()
		},
		CurrEpochValidatorInfoCalled: func() dataRetriever.ValidatorInfoCacher {
			return &vic.ValidatorInfoCacherStub{}
		},
		ProofsCalled: func() dataRetriever.ProofsPool {
			return &dataRetrieverMock.ProofsPoolMock{
				GetProofCalled: func(_ uint32, headerHash []byte) (data.HeaderProofHandler, error) {
					h.mutPools.Lock()
					defer h.mutPools.Unlock()
					proof, found := h.pooledProofs[string(headerHash)]
					if !found {
						return nil, errors.New("proof not found")
					}
					return proof, nil
				},
			}
		},
	}

	et, err := NewEpochStartTrigger(args)
	require.Nil(t, err)
	t.Cleanup(func() {
		_ = et.Close()
	})
	h.trigger = et

	return h
}

func (h *pendingProofTestHarness) setRetryInterval(interval time.Duration) {
	h.trigger.mutPendingEpochStartData.Lock()
	h.trigger.pendingProofRetryInterval = interval
	h.trigger.mutPendingEpochStartData.Unlock()
}

func (h *pendingProofTestHarness) putHeader(hash []byte, header data.HeaderHandler) {
	h.mutPools.Lock()
	h.pooledHeaders[string(hash)] = header
	h.mutPools.Unlock()
}

func (h *pendingProofTestHarness) dropHeader(hash []byte) {
	h.mutPools.Lock()
	delete(h.pooledHeaders, string(hash))
	h.mutPools.Unlock()
}

func (h *pendingProofTestHarness) putProof(hash []byte) {
	h.mutPools.Lock()
	h.pooledProofs[string(hash)] = &block.HeaderProof{HeaderHash: hash, HeaderShardId: core.MetachainShardId}
	h.mutPools.Unlock()
}

func (h *pendingProofTestHarness) pendingProofs() int {
	h.trigger.mutPendingEpochStartData.Lock()
	defer h.trigger.mutPendingEpochStartData.Unlock()

	return len(h.trigger.pendingEpochStartProofs)
}

func (h *pendingProofTestHarness) pendingRecoveries() int {
	h.trigger.mutPendingEpochStartData.Lock()
	defer h.trigger.mutPendingEpochStartData.Unlock()

	return len(h.trigger.pendingEpochStartProofs) + len(h.trigger.pendingEpochStartHeaders)
}

func (h *pendingProofTestHarness) isPending(hash []byte) bool {
	h.trigger.mutPendingEpochStartData.Lock()
	defer h.trigger.mutPendingEpochStartData.Unlock()

	_, found := h.trigger.pendingEpochStartProofs[string(hash)]
	return found
}

func (h *pendingProofTestHarness) isPendingHeader(epoch uint32) bool {
	h.trigger.mutPendingEpochStartData.Lock()
	defer h.trigger.mutPendingEpochStartData.Unlock()

	_, found := h.trigger.pendingEpochStartHeaders[epoch]
	return found
}

func (h *pendingProofTestHarness) wasEpochStartHdrRecorded(hash []byte) bool {
	h.trigger.mutTrigger.RLock()
	defer h.trigger.mutTrigger.RUnlock()

	_, found := h.trigger.mapEpochStartHdrs[string(hash)]
	return found
}

func (h *pendingProofTestHarness) proofRequestCount(hash []byte) int {
	h.mutRequested.Lock()
	defer h.mutRequested.Unlock()

	return h.proofRequestsByHash[string(hash)]
}

func createEpochStartMetaHdr(epoch uint32, nonce uint64) *block.MetaBlock {
	return &block.MetaBlock{
		Nonce:      nonce,
		Round:      nonce,
		Epoch:      epoch,
		EpochStart: block.EpochStart{LastFinalizedHeaders: []block.EpochStartShardData{{}}},
	}
}

func TestTrigger_PendingEpochStartProofRecovery(t *testing.T) {
	t.Parallel()

	metaHash := []byte("epoch-start-meta-hash")

	t.Run("missing proof records pending state and requests immediately", func(t *testing.T) {
		h := newPendingProofTestHarness(t, 5)
		metaHdr := createEpochStartMetaHdr(6, 42)
		h.putHeader(metaHash, metaHdr)

		h.trigger.receivedMetaBlock(metaHdr, metaHash)

		require.Eventually(t, func() bool {
			return h.proofRequests.Load() == 1
		}, time.Second, 5*time.Millisecond)
		require.Equal(t, 1, h.pendingProofs())

		h.mutRequested.Lock()
		require.Equal(t, metaHash, h.lastProofRequested)
		require.Equal(t, uint32(6), h.lastProofEpoch)
		h.mutRequested.Unlock()

		time.Sleep(100 * time.Millisecond)
		require.Equal(t, int32(1), h.proofRequests.Load())
	})

	t.Run("pending proof is re-requested without further callbacks", func(t *testing.T) {
		h := newPendingProofTestHarness(t, 5)
		h.setRetryInterval(20 * time.Millisecond)
		metaHdr := createEpochStartMetaHdr(6, 42)
		h.putHeader(metaHash, metaHdr)

		h.trigger.receivedMetaBlock(metaHdr, metaHash)

		require.Eventually(t, func() bool {
			return h.proofRequests.Load() >= 3
		}, 2*time.Second, 10*time.Millisecond)
		require.Equal(t, 1, h.pendingProofs())
	})

	t.Run("ordinary metablock notifications do not postpone the retry", func(t *testing.T) {
		h := newPendingProofTestHarness(t, 5)
		h.setRetryInterval(30 * time.Millisecond)
		metaHdr := createEpochStartMetaHdr(6, 42)
		h.putHeader(metaHash, metaHdr)
		h.trigger.receivedMetaBlock(metaHdr, metaHash)

		stopSpam := make(chan struct{})
		defer close(stopSpam)
		go func() {
			ordinaryHdr := &block.MetaBlock{Nonce: 43, Round: 43, Epoch: 5}
			for {
				select {
				case <-stopSpam:
					return
				default:
					h.trigger.receivedMetaBlock(ordinaryHdr, []byte("ordinary-hash"))
					time.Sleep(5 * time.Millisecond)
				}
			}
		}()

		require.Eventually(t, func() bool {
			return h.proofRequests.Load() >= 3
		}, 2*time.Second, 10*time.Millisecond)
		require.Equal(t, 1, h.pendingProofs())
	})

	t.Run("proof discovered in pool during retry is actively processed", func(t *testing.T) {
		h := newPendingProofTestHarness(t, 5)
		h.setRetryInterval(20 * time.Millisecond)
		metaHdr := createEpochStartMetaHdr(6, 42)
		h.putHeader(metaHash, metaHdr)
		h.trigger.receivedMetaBlock(metaHdr, metaHash)
		require.Equal(t, 1, h.pendingProofs())

		h.putProof(metaHash)

		require.Eventually(t, func() bool {
			return h.pendingProofs() == 0 && h.wasEpochStartHdrRecorded(metaHash)
		}, 2*time.Second, 10*time.Millisecond)
	})

	t.Run("receivedProof clears pending state", func(t *testing.T) {
		h := newPendingProofTestHarness(t, 5)
		metaHdr := createEpochStartMetaHdr(6, 42)
		h.putHeader(metaHash, metaHdr)
		h.trigger.receivedMetaBlock(metaHdr, metaHash)
		require.Equal(t, 1, h.pendingProofs())

		h.trigger.receivedProof(&block.HeaderProof{HeaderHash: metaHash, HeaderShardId: core.MetachainShardId})

		require.Equal(t, 0, h.pendingProofs())
		require.True(t, h.wasEpochStartHdrRecorded(metaHash))
	})

	t.Run("evicted header is collapsed to epoch recovery until reacquired", func(t *testing.T) {
		h := newPendingProofTestHarness(t, 5)
		h.setRetryInterval(20 * time.Millisecond)
		metaHdr := createEpochStartMetaHdr(6, 42)
		h.putHeader(metaHash, metaHdr)
		h.trigger.receivedMetaBlock(metaHdr, metaHash)
		require.Equal(t, 1, h.pendingProofs())

		h.dropHeader(metaHash)

		require.Eventually(t, func() bool {
			return h.headerRequests.Load() >= 2
		}, 2*time.Second, 10*time.Millisecond)
		require.Equal(t, 1, h.pendingRecoveries())

		h.mutRequested.Lock()
		require.Equal(t, uint32(6), h.lastHeaderEpoch)
		h.mutRequested.Unlock()

		h.putHeader(metaHash, metaHdr)
		h.trigger.receivedMetaBlock(metaHdr, metaHash)

		proofRequestsBeforeReacquisition := h.proofRequests.Load()
		require.Eventually(t, func() bool {
			return h.proofRequests.Load() > proofRequestsBeforeReacquisition
		}, 2*time.Second, 10*time.Millisecond)
		require.Equal(t, 1, h.pendingProofs())

		h.putProof(metaHash)

		require.Eventually(t, func() bool {
			return h.pendingProofs() == 0 && h.wasEpochStartHdrRecorded(metaHash)
		}, 2*time.Second, 10*time.Millisecond)
	})

	t.Run("evicted candidates from the same epoch collapse to one recovery entry", func(t *testing.T) {
		h := newPendingProofTestHarness(t, 5)
		h.setRetryInterval(20 * time.Millisecond)
		hashA := []byte("epoch-start-hash-a")
		hashB := []byte("epoch-start-hash-b")
		metaHdrA := createEpochStartMetaHdr(6, 42)
		metaHdrB := createEpochStartMetaHdr(6, 43)
		h.putHeader(hashA, metaHdrA)
		h.putHeader(hashB, metaHdrB)
		h.trigger.receivedMetaBlock(metaHdrA, hashA)
		h.trigger.receivedMetaBlock(metaHdrB, hashB)
		require.Equal(t, 2, h.pendingProofs())

		h.dropHeader(hashA)
		h.dropHeader(hashB)

		require.Eventually(t, func() bool {
			return h.pendingProofs() == 0 && h.pendingRecoveries() == 1
		}, 2*time.Second, 10*time.Millisecond)
	})

	t.Run("proofless replacement candidate does not clear epoch header recovery", func(t *testing.T) {
		h := newPendingProofTestHarness(t, 5)
		hashA := []byte("evicted-epoch-start-hash")
		hashB := []byte("replacement-epoch-start-hash")

		h.trigger.addPendingProof(hashA, 6)
		h.trigger.movePendingProofToHeaderRecoveryForGeneration(string(hashA), 6, h.trigger.recoveryGeneration)
		h.trigger.addPendingProof(hashB, 6)

		require.True(t, h.isPendingHeader(6))
		require.True(t, h.isPending(hashB))
		require.Equal(t, 2, h.pendingRecoveries())
	})

	t.Run("periodic proof requests are bounded and rotate fairly", func(t *testing.T) {
		h := newPendingProofTestHarness(t, 5)
		h.setRetryInterval(time.Hour)
		numCandidates := maxPendingProofRequestsPerPass + 5
		hashes := make([][]byte, numCandidates)
		for index := range hashes {
			hashes[index] = []byte(fmt.Sprintf("epoch-start-hash-%d", index))
			metaHdr := createEpochStartMetaHdr(6, uint64(100+index))
			h.putHeader(hashes[index], metaHdr)
			h.trigger.receivedMetaBlock(metaHdr, hashes[index])
		}

		require.Eventually(t, func() bool {
			return h.proofRequests.Load() == int32(numCandidates)
		}, 2*time.Second, 10*time.Millisecond)

		numPasses := (numCandidates + maxPendingProofRequestsPerPass - 1) / maxPendingProofRequestsPerPass
		for range numPasses {
			requestsBeforePass := h.proofRequests.Load()
			h.trigger.retryPendingEpochStartProofs()
			requestsInPass := h.proofRequests.Load() - requestsBeforePass
			require.LessOrEqual(t, requestsInPass, int32(maxPendingProofRequestsPerPass))
		}

		for _, hash := range hashes {
			require.GreaterOrEqual(t, h.proofRequestCount(hash), 2)
		}

		h.mutRequested.Lock()
		require.Equal(t, uint32(6), h.lastProofEpoch)
		h.mutRequested.Unlock()
	})

	t.Run("proof discovery is not limited by the request budget", func(t *testing.T) {
		h := newPendingProofTestHarness(t, 5)
		h.setRetryInterval(time.Hour)
		numCandidates := maxPendingProofRequestsPerPass + 1
		var lastHash []byte
		for index := range numCandidates {
			hash := []byte(fmt.Sprintf("epoch-start-hash-%d", index))
			metaHdr := createEpochStartMetaHdr(6, uint64(100+index))
			h.putHeader(hash, metaHdr)
			h.trigger.receivedMetaBlock(metaHdr, hash)
			lastHash = hash
		}

		require.Eventually(t, func() bool {
			return h.proofRequests.Load() == int32(numCandidates)
		}, 2*time.Second, 10*time.Millisecond)

		h.putProof(lastHash)
		h.trigger.retryPendingEpochStartProofs()

		require.False(t, h.isPending(lastHash))
		require.True(t, h.wasEpochStartHdrRecorded(lastHash))
	})

	t.Run("entry is dropped once the trigger epoch reaches it", func(t *testing.T) {
		h := newPendingProofTestHarness(t, 5)
		h.setRetryInterval(20 * time.Millisecond)
		metaHdr := createEpochStartMetaHdr(6, 42)
		h.putHeader(metaHash, metaHdr)
		h.trigger.receivedMetaBlock(metaHdr, metaHash)
		require.Equal(t, 1, h.pendingProofs())

		h.trigger.mutTrigger.Lock()
		h.trigger.epoch = 6
		h.trigger.mutTrigger.Unlock()

		require.Eventually(t, func() bool {
			return h.pendingProofs() == 0
		}, 2*time.Second, 10*time.Millisecond)

		requestsAfterDrop := h.proofRequests.Load()
		time.Sleep(150 * time.Millisecond)
		require.Equal(t, requestsAfterDrop, h.proofRequests.Load())
	})

	t.Run("multiple pending hashes are retried independently", func(t *testing.T) {
		h := newPendingProofTestHarness(t, 5)
		h.setRetryInterval(20 * time.Millisecond)
		hashA := []byte("epoch-start-hash-a")
		hashB := []byte("epoch-start-hash-b")
		metaHdrA := createEpochStartMetaHdr(6, 42)
		metaHdrB := createEpochStartMetaHdr(6, 142)
		h.putHeader(hashA, metaHdrA)
		h.putHeader(hashB, metaHdrB)
		h.trigger.receivedMetaBlock(metaHdrA, hashA)
		h.trigger.receivedMetaBlock(metaHdrB, hashB)
		require.Equal(t, 2, h.pendingProofs())

		require.Eventually(t, func() bool {
			return h.proofRequests.Load() >= 4
		}, 2*time.Second, 10*time.Millisecond)

		h.putProof(hashA)

		require.Eventually(t, func() bool {
			return h.pendingProofs() == 1 && h.isPending(hashB)
		}, 2*time.Second, 10*time.Millisecond)

		requestsAfterCompletion := h.proofRequests.Load()
		require.Eventually(t, func() bool {
			return h.proofRequests.Load() > requestsAfterCompletion
		}, 2*time.Second, 10*time.Millisecond)
	})

	t.Run("repeated receipt of the same hash creates a single pending entry", func(t *testing.T) {
		h := newPendingProofTestHarness(t, 5)
		metaHdr := createEpochStartMetaHdr(6, 42)
		h.putHeader(metaHash, metaHdr)

		h.trigger.receivedMetaBlock(metaHdr, metaHash)
		h.trigger.receivedMetaBlock(metaHdr, metaHash)

		require.Equal(t, 1, h.pendingProofs())
	})

	t.Run("close stops the retries", func(t *testing.T) {
		h := newPendingProofTestHarness(t, 5)
		h.setRetryInterval(time.Millisecond)
		metaHdr := createEpochStartMetaHdr(6, 42)
		h.putHeader(metaHash, metaHdr)
		h.trigger.receivedMetaBlock(metaHdr, metaHash)

		require.Eventually(t, func() bool {
			return h.proofRequests.Load() >= 2
		}, 2*time.Second, time.Millisecond)

		_ = h.trigger.Close()
		// drain a pass that may have started before cancellation; the ctx guard blocks new ones
		time.Sleep(20 * time.Millisecond)

		requestsAfterClose := h.proofRequests.Load()
		time.Sleep(150 * time.Millisecond)
		require.Equal(t, requestsAfterClose, h.proofRequests.Load())
	})

	t.Run("concurrent completion by callback and retry pass is safe", func(t *testing.T) {
		h := newPendingProofTestHarness(t, 5)
		h.setRetryInterval(time.Millisecond)
		metaHdr := createEpochStartMetaHdr(6, 42)
		h.putHeader(metaHash, metaHdr)
		h.trigger.receivedMetaBlock(metaHdr, metaHash)

		h.putProof(metaHash)

		var wg sync.WaitGroup
		for i := 0; i < 10; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				h.trigger.receivedProof(&block.HeaderProof{HeaderHash: metaHash, HeaderShardId: core.MetachainShardId})
			}()
		}
		wg.Wait()

		require.Eventually(t, func() bool {
			return h.pendingProofs() == 0
		}, 2*time.Second, 10*time.Millisecond)
		require.True(t, h.wasEpochStartHdrRecorded(metaHash))
	})

	t.Run("proof already pooled is processed without entering pending state", func(t *testing.T) {
		h := newPendingProofTestHarness(t, 5)
		metaHdr := createEpochStartMetaHdr(6, 42)
		h.putHeader(metaHash, metaHdr)
		h.putProof(metaHash)

		h.trigger.receivedMetaBlock(metaHdr, metaHash)

		require.Equal(t, 0, h.pendingProofs())
		require.True(t, h.wasEpochStartHdrRecorded(metaHash))
		require.Equal(t, int32(0), h.proofRequests.Load())
	})

	t.Run("non-epoch-start and current-epoch headers do not enter pending state", func(t *testing.T) {
		h := newPendingProofTestHarness(t, 5)

		ordinaryHdr := &block.MetaBlock{Nonce: 43, Round: 43, Epoch: 6}
		h.trigger.receivedMetaBlock(ordinaryHdr, []byte("ordinary-hash"))

		currentEpochStartHdr := createEpochStartMetaHdr(5, 40)
		h.trigger.receivedMetaBlock(currentEpochStartHdr, []byte("current-epoch-start-hash"))

		require.Equal(t, 0, h.pendingProofs())
		require.Equal(t, int32(0), h.proofRequests.Load())
	})
}

func TestTrigger_ClearMissingValidatorsInfoMapShouldWork(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	epochStartTrigger, _ := NewEpochStartTrigger(args)

	epochStartTrigger.mutMissingValidatorsInfo.Lock()
	epochStartTrigger.mapMissingValidatorsInfo["a"] = 0
	epochStartTrigger.mapMissingValidatorsInfo["b"] = 0
	epochStartTrigger.mapMissingValidatorsInfo["c"] = 1
	epochStartTrigger.mapMissingValidatorsInfo["d"] = 1
	epochStartTrigger.mutMissingValidatorsInfo.Unlock()

	epochStartTrigger.mutMissingValidatorsInfo.RLock()
	numMissingValidatorsInfo := len(epochStartTrigger.mapMissingValidatorsInfo)
	epochStartTrigger.mutMissingValidatorsInfo.RUnlock()
	assert.Equal(t, 4, numMissingValidatorsInfo)

	epochStartTrigger.clearMissingValidatorsInfoMap(0)

	epochStartTrigger.mutMissingValidatorsInfo.RLock()
	numMissingValidatorsInfo = len(epochStartTrigger.mapMissingValidatorsInfo)
	epochStartTrigger.mutMissingValidatorsInfo.RUnlock()
	assert.Equal(t, 2, numMissingValidatorsInfo)

	assert.Equal(t, uint32(1), epochStartTrigger.mapMissingValidatorsInfo["c"])
	assert.Equal(t, uint32(1), epochStartTrigger.mapMissingValidatorsInfo["d"])
}

func TestTrigger_UpdateMissingValidatorsInfo(t *testing.T) {
	t.Parallel()

	t.Run("update missing validators when there are no missing validators", func(t *testing.T) {
		t.Parallel()

		args := createMockShardEpochStartTriggerArguments()
		epochStartTrigger, _ := NewEpochStartTrigger(args)

		epochStartTrigger.updateMissingValidatorsInfo()

		epochStartTrigger.mutMissingValidatorsInfo.RLock()
		assert.Equal(t, 0, len(epochStartTrigger.mapMissingValidatorsInfo))
		epochStartTrigger.mutMissingValidatorsInfo.RUnlock()
	})

	t.Run("found validator info is removed from the retry list even after pool eviction", func(t *testing.T) {
		t.Parallel()

		svi1 := &state.ShardValidatorInfo{PublicKey: []byte("x")}
		svi2 := &state.ShardValidatorInfo{PublicKey: []byte("y")}

		args := createMockShardEpochStartTriggerArguments()
		cInPool := true
		validatorsInfoPool := &testscommon.ShardedDataStub{
			SearchFirstDataCalled: func(key []byte) (interface{}, bool) {
				switch string(key) {
				case "a":
					return svi1, true
				case "b":
					return svi2, true
				case "c":
					return svi2, cInPool
				default:
					return nil, false
				}
			},
		}
		syncerArgs := createDefaultArguments()
		syncerArgs.ValidatorsInfoPool = validatorsInfoPool
		syncer, err := NewPeerMiniBlockSyncer(syncerArgs)
		require.NoError(t, err)
		body := &block.Body{MiniBlocks: []*block.MiniBlock{{Type: block.PeerBlock, TxHashes: [][]byte{[]byte("c")}}}}
		_, _, err = syncer.SyncValidatorsInfo("candidate", body)
		require.NoError(t, err)
		cInPool = false
		args.PeerMiniBlocksSyncer = syncer

		args.DataPool = &dataRetrieverMock.PoolsHolderStub{
			HeadersCalled: func() dataRetriever.HeadersPool {
				return &mock.HeadersCacherStub{}
			},
			MiniBlocksCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
			CurrEpochValidatorInfoCalled: func() dataRetriever.ValidatorInfoCacher {
				return &vic.ValidatorInfoCacherStub{}
			},
			ValidatorsInfoCalled: func() dataRetriever.ShardedDataCacherNotifier {
				return validatorsInfoPool
			},
			ProofsCalled: func() dataRetriever.ProofsPool {
				return &dataRetrieverMock.ProofsPoolMock{}
			},
		}

		epochStartTrigger, err := NewEpochStartTrigger(args)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, epochStartTrigger.Close()) })

		epochStartTrigger.mutMissingValidatorsInfo.Lock()
		epochStartTrigger.mapMissingValidatorsInfo["a"] = 1
		epochStartTrigger.mapMissingValidatorsInfo["b"] = 1
		epochStartTrigger.mapMissingValidatorsInfo["c"] = 1
		epochStartTrigger.mapMissingValidatorsInfo["d"] = 1
		epochStartTrigger.mutMissingValidatorsInfo.Unlock()

		epochStartTrigger.updateMissingValidatorsInfo()

		epochStartTrigger.mutMissingValidatorsInfo.RLock()
		assert.Equal(t, 1, len(epochStartTrigger.mapMissingValidatorsInfo))
		assert.Equal(t, uint32(1), epochStartTrigger.mapMissingValidatorsInfo["d"])
		epochStartTrigger.mutMissingValidatorsInfo.RUnlock()
	})
}

func TestTrigger_ActivatesWithValidatorInfoLargerThanPool(t *testing.T) {
	t.Parallel()

	metaHash := []byte("epoch-start")
	meta := newEpochStartMetaForTest(1, 1, 1, nil)
	peerBlock := &block.MiniBlock{Type: block.PeerBlock, TxHashes: [][]byte{[]byte("a"), []byte("b"), []byte("c")}}
	meta.MiniBlockHeaders = []block.MiniBlockHeader{{Type: block.PeerBlock, Hash: []byte("peer-block")}}
	args := createHeldFinalTriggerArgs(map[string]data.HeaderHandler{string(metaHash): meta}, map[string]struct{}{string(metaHash): {}}, false)
	args.Validity = 0
	args.EnableEpochsHandler = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
		IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
			return flag == common.AndromedaFlag || flag == common.RefactorPeersMiniBlocksFlag
		},
	}

	var notifyAdded func([]byte, interface{})
	var pooledHash []byte
	var pooledInfo *state.ShardValidatorInfo
	validatorPool := &testscommon.ShardedDataStub{
		RegisterOnAddedCalled: func(notify func([]byte, interface{})) { notifyAdded = notify },
		SearchFirstDataCalled: func(hash []byte) (interface{}, bool) { return pooledInfo, bytes.Equal(hash, pooledHash) },
	}
	miniBlocksPool := &cache.CacherStub{
		PeekCalled: func(key []byte) (interface{}, bool) { return peerBlock, string(key) == "peer-block" },
	}
	pools := args.DataPool.(*dataRetrieverMock.PoolsHolderStub)
	pools.ValidatorsInfoCalled = func() dataRetriever.ShardedDataCacherNotifier { return validatorPool }
	pools.MiniBlocksCalled = func() storage.Cacher { return miniBlocksPool }
	syncer, err := NewPeerMiniBlockSyncer(ArgPeerMiniBlockSyncer{
		MiniBlocksPool: miniBlocksPool, ValidatorsInfoPool: validatorPool, RequestHandler: args.RequestHandler,
	})
	require.NoError(t, err)
	args.PeerMiniBlocksSyncer = syncer
	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tr.Close()) })
	// Drive retry polls explicitly so each entry arrives in a separate round.
	tr.cancelFunc()
	tr.receivedMetaBlock(meta, metaHash)
	require.False(t, tr.IsEpochStart())

	for i, hash := range peerBlock.TxHashes {
		pooledHash, pooledInfo = hash, &state.ShardValidatorInfo{PublicKey: hash}
		notifyAdded(hash, pooledInfo)
		tr.updateMissingValidatorsInfo()
		require.Equal(t, i == len(peerBlock.TxHashes)-1, tr.IsEpochStart())
	}
	require.Equal(t, metaHash, tr.EpochStartMetaHdrHash())
	require.False(t, syncer.HasRetainedValidatorInfo("a"), "finalization should release the pending candidate")
}

func TestTrigger_AddMissingValidatorsInfo(t *testing.T) {
	t.Parallel()

	args := createMockShardEpochStartTriggerArguments()
	epochStartTrigger, _ := NewEpochStartTrigger(args)

	missingValidatorsInfoHashes := [][]byte{
		[]byte("a"),
		[]byte("b"),
		[]byte("c"),
	}

	epochStartTrigger.addMissingValidatorsInfo(1, missingValidatorsInfoHashes)

	epochStartTrigger.mutMissingValidatorsInfo.RLock()
	assert.Equal(t, 3, len(epochStartTrigger.mapMissingValidatorsInfo))
	assert.Equal(t, uint32(1), epochStartTrigger.mapMissingValidatorsInfo["a"])
	assert.Equal(t, uint32(1), epochStartTrigger.mapMissingValidatorsInfo["b"])
	assert.Equal(t, uint32(1), epochStartTrigger.mapMissingValidatorsInfo["c"])
	epochStartTrigger.mutMissingValidatorsInfo.RUnlock()
}

func TestTrigger_ReceivedProof(t *testing.T) {
	t.Parallel()

	t.Run("early exits", func(t *testing.T) {
		t.Parallel()

		args := createMockShardEpochStartTriggerArguments()
		args.DataPool = &dataRetrieverMock.PoolsHolderStub{
			HeadersCalled: func() dataRetriever.HeadersPool {
				return &mock.HeadersCacherStub{
					GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
						require.Fail(t, "should have not been called")
						return nil, nil
					},
				}
			},
		}
		epochStartTrigger, _ := NewEpochStartTrigger(args)

		// nil proof
		epochStartTrigger.receivedProof(nil)

		epochStartTrigger.receivedProof(&block.HeaderProof{
			HeaderShardId: 0, // not meta
		})
	})
	t.Run("GetHeaderByHash error should early exit", func(t *testing.T) {
		t.Parallel()

		expectedErr := errors.New("expected error")
		args := createMockShardEpochStartTriggerArguments()
		args.DataPool = &dataRetrieverMock.PoolsHolderStub{
			HeadersCalled: func() dataRetriever.HeadersPool {
				return &mock.HeadersCacherStub{
					GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
						return nil, expectedErr
					},
				}
			},
			MiniBlocksCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
			CurrEpochValidatorInfoCalled: func() dataRetriever.ValidatorInfoCacher {
				return &vic.ValidatorInfoCacherStub{}
			},
			ProofsCalled: func() dataRetriever.ProofsPool {
				return &dataRetrieverMock.ProofsPoolMock{}
			},
		}
		args.EpochStartNotifier = &mock.EpochStartNotifierStub{
			NotifyEpochChangeConfirmedCalled: func(epoch uint32) {
				require.Fail(t, "should not have been called")
			},
		}
		epochStartTrigger, _ := NewEpochStartTrigger(args)

		epochStartTrigger.receivedProof(&block.HeaderProof{
			HeaderShardId: core.MetachainShardId,
		})
	})
	t.Run("not meta block should exit", func(t *testing.T) {
		t.Parallel()

		args := createMockShardEpochStartTriggerArguments()
		args.DataPool = &dataRetrieverMock.PoolsHolderStub{
			HeadersCalled: func() dataRetriever.HeadersPool {
				return &mock.HeadersCacherStub{
					GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
						return &block.Header{}, nil
					},
				}
			},
			MiniBlocksCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
			CurrEpochValidatorInfoCalled: func() dataRetriever.ValidatorInfoCacher {
				return &vic.ValidatorInfoCacherStub{}
			},
			ProofsCalled: func() dataRetriever.ProofsPool {
				return &dataRetrieverMock.ProofsPoolMock{}
			},
		}
		args.EpochStartNotifier = &mock.EpochStartNotifierStub{
			NotifyEpochChangeConfirmedCalled: func(epoch uint32) {
				require.Fail(t, "should not have been called")
			},
		}
		epochStartTrigger, _ := NewEpochStartTrigger(args)

		epochStartTrigger.receivedProof(&block.HeaderProof{
			HeaderShardId: core.MetachainShardId,
		})
	})
	t.Run("should not update trigger should early exit", func(t *testing.T) {
		t.Parallel()

		args := createMockShardEpochStartTriggerArguments()
		args.DataPool = &dataRetrieverMock.PoolsHolderStub{
			HeadersCalled: func() dataRetriever.HeadersPool {
				return &mock.HeadersCacherStub{
					GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
						return &block.MetaBlock{}, nil
					},
				}
			},
			MiniBlocksCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
			CurrEpochValidatorInfoCalled: func() dataRetriever.ValidatorInfoCacher {
				return &vic.ValidatorInfoCacherStub{}
			},
			ProofsCalled: func() dataRetriever.ProofsPool {
				return &dataRetrieverMock.ProofsPoolMock{}
			},
		}
		args.EpochStartNotifier = &mock.EpochStartNotifierStub{
			NotifyEpochChangeConfirmedCalled: func(epoch uint32) {
				require.Fail(t, "should not have been called")
			},
		}
		epochStartTrigger, _ := NewEpochStartTrigger(args)

		epochStartTrigger.receivedProof(&block.HeaderProof{
			HeaderShardId: core.MetachainShardId,
		})
	})
	t.Run("should work and notify", func(t *testing.T) {
		t.Parallel()

		args := createMockShardEpochStartTriggerArguments()
		args.Validity = 2
		args.DataPool = &dataRetrieverMock.PoolsHolderStub{
			HeadersCalled: func() dataRetriever.HeadersPool {
				return &mock.HeadersCacherStub{
					GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
						return &block.MetaBlock{
							Epoch: 1,
							Nonce: 3,
							EpochStart: block.EpochStart{
								LastFinalizedHeaders: []block.EpochStartShardData{
									{
										ShardID: 0,
									},
								},
							},
						}, nil
					},
				}
			},
			MiniBlocksCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
			CurrEpochValidatorInfoCalled: func() dataRetriever.ValidatorInfoCacher {
				return &vic.ValidatorInfoCacherStub{}
			},
			ProofsCalled: func() dataRetriever.ProofsPool {
				return &dataRetrieverMock.ProofsPoolMock{}
			},
		}
		wasCalled := false
		args.EpochStartNotifier = &mock.EpochStartNotifierStub{
			NotifyEpochChangeConfirmedCalled: func(epoch uint32) {
				wasCalled = true
			},
		}
		epochStartTrigger, _ := NewEpochStartTrigger(args)

		epochStartTrigger.receivedProof(&block.HeaderProof{
			HeaderShardId: core.MetachainShardId,
		})

		require.True(t, wasCalled)
	})
}

func TestTrigger_WatchdogRequestEpochStartMetaBlock(t *testing.T) {
	t.Parallel()

	t.Run("fires after timeout", func(t *testing.T) {
		t.Parallel()

		var requestedEpoch atomic.Uint32
		var called atomic.Int32
		args := createMockShardEpochStartTriggerArguments()
		args.RoundHandler = &mock.RoundHandlerStub{
			TimeDurationCalled: func() time.Duration {
				return 10 * time.Millisecond
			},
		}
		args.Epoch = 5
		args.RequestHandler = &testscommon.RequestHandlerStub{
			RequestStartOfEpochMetaBlockCalled: func(epoch uint32) {
				requestedEpoch.Store(epoch)
				called.Add(1)
			},
		}
		args.EnableEpochsHandler = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
				return flag == common.AndromedaFlag
			},
		}

		et, err := NewEpochStartTrigger(args)
		require.Nil(t, err)
		defer func() {
			_ = et.Close()
		}()

		time.Sleep(200 * time.Millisecond)

		require.Greater(t, called.Load(), int32(0))
		require.Equal(t, uint32(6), requestedEpoch.Load())
	})

	t.Run("resets timer on any metablock reception", func(t *testing.T) {
		t.Parallel()

		var called atomic.Int32
		args := createMockShardEpochStartTriggerArguments()
		args.RoundHandler = &mock.RoundHandlerStub{
			TimeDurationCalled: func() time.Duration {
				return 30 * time.Millisecond
			},
		}
		args.RequestHandler = &testscommon.RequestHandlerStub{
			RequestStartOfEpochMetaBlockCalled: func(epoch uint32) {
				called.Add(1)
			},
		}
		args.EnableEpochsHandler = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
				return flag == common.AndromedaFlag
			},
		}

		et, err := NewEpochStartTrigger(args)
		require.Nil(t, err)
		defer func() {
			_ = et.Close()
		}()

		for i := 0; i < 10; i++ {
			select {
			case et.chanMetaBlockReceived <- struct{}{}:
			default:
			}
			time.Sleep(20 * time.Millisecond)
		}

		require.Equal(t, int32(0), called.Load())
	})

	t.Run("skips when epoch start already detected", func(t *testing.T) {
		t.Parallel()

		var called atomic.Int32
		args := createMockShardEpochStartTriggerArguments()
		args.RoundHandler = &mock.RoundHandlerStub{
			TimeDurationCalled: func() time.Duration {
				return 10 * time.Millisecond
			},
			IndexCalled: func() int64 {
				return 100
			},
		}
		args.RequestHandler = &testscommon.RequestHandlerStub{
			RequestStartOfEpochMetaBlockCalled: func(epoch uint32) {
				called.Add(1)
			},
		}
		args.EnableEpochsHandler = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
				return flag == common.AndromedaFlag
			},
		}

		et, err := NewEpochStartTrigger(args)
		require.Nil(t, err)
		defer func() {
			_ = et.Close()
		}()

		et.mutTrigger.Lock()
		et.isEpochStart = true
		et.mutTrigger.Unlock()

		time.Sleep(200 * time.Millisecond)

		require.Equal(t, int32(0), called.Load())
	})

	t.Run("fires even when Andromeda disabled", func(t *testing.T) {
		t.Parallel()

		var requestedEpoch atomic.Uint32
		var called atomic.Int32
		args := createMockShardEpochStartTriggerArguments()
		args.RoundHandler = &mock.RoundHandlerStub{
			TimeDurationCalled: func() time.Duration {
				return 10 * time.Millisecond
			},
			IndexCalled: func() int64 {
				return 100
			},
		}
		args.Epoch = 5
		args.RequestHandler = &testscommon.RequestHandlerStub{
			RequestStartOfEpochMetaBlockCalled: func(epoch uint32) {
				requestedEpoch.Store(epoch)
				called.Add(1)
			},
		}
		args.EnableEpochsHandler = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
				return false
			},
		}

		et, err := NewEpochStartTrigger(args)
		require.Nil(t, err)
		defer func() {
			_ = et.Close()
		}()

		time.Sleep(200 * time.Millisecond)

		require.Greater(t, called.Load(), int32(0))
		require.Equal(t, uint32(6), requestedEpoch.Load())
	})

	t.Run("stops on context cancellation", func(t *testing.T) {
		t.Parallel()

		var called atomic.Int32
		args := createMockShardEpochStartTriggerArguments()
		args.RoundHandler = &mock.RoundHandlerStub{
			TimeDurationCalled: func() time.Duration {
				return 10 * time.Millisecond
			},
			IndexCalled: func() int64 {
				return 100
			},
		}
		args.RequestHandler = &testscommon.RequestHandlerStub{
			RequestStartOfEpochMetaBlockCalled: func(epoch uint32) {
				called.Add(1)
			},
		}
		args.EnableEpochsHandler = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
				return flag == common.AndromedaFlag
			},
		}

		et, err := NewEpochStartTrigger(args)
		require.Nil(t, err)

		err = et.Close()
		require.Nil(t, err)

		calledBefore := called.Load()
		time.Sleep(200 * time.Millisecond)

		require.Equal(t, calledBefore, called.Load())
	})

	t.Run("does not start when TimeDuration is zero", func(t *testing.T) {
		t.Parallel()

		var called atomic.Int32
		args := createMockShardEpochStartTriggerArguments()
		args.RoundHandler = &mock.RoundHandlerStub{
			TimeDurationCalled: func() time.Duration {
				return 0
			},
		}
		args.RequestHandler = &testscommon.RequestHandlerStub{
			RequestStartOfEpochMetaBlockCalled: func(epoch uint32) {
				called.Add(1)
			},
		}
		args.EnableEpochsHandler = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
				return flag == common.AndromedaFlag
			},
		}

		et, err := NewEpochStartTrigger(args)
		require.Nil(t, err)
		defer func() {
			_ = et.Close()
		}()

		time.Sleep(100 * time.Millisecond)

		require.Equal(t, int32(0), called.Load())
	})

	t.Run("receivedMetaBlock signals watchdog", func(t *testing.T) {
		t.Parallel()

		args := createMockShardEpochStartTriggerArguments()
		// zero TimeDuration prevents the watchdog goroutine from starting
		args.RoundHandler = &mock.RoundHandlerStub{
			TimeDurationCalled: func() time.Duration {
				return 0
			},
		}
		et, err := NewEpochStartTrigger(args)
		require.Nil(t, err)
		defer func() {
			_ = et.Close()
		}()

		et.receivedMetaBlock(&block.MetaBlock{
			Nonce: 10,
			Round: 42,
		}, []byte("hash"))

		select {
		case <-et.chanMetaBlockReceived:
			// expected
		default:
			require.Fail(t, "channel should have been signaled")
		}
	})

	t.Run("receivedMetaBlock requests proof when missing in Andromeda", func(t *testing.T) {
		t.Parallel()

		var proofRequested atomic.Int32
		var requestedHashMut sync.Mutex
		var requestedHash []byte
		var requestedEpoch uint32
		args := createMockShardEpochStartTriggerArguments()
		args.Epoch = 5
		args.EnableEpochsHandler = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
				return flag == common.AndromedaFlag
			},
		}
		args.RequestHandler = &testscommon.RequestHandlerStub{
			RequestEquivalentProofByHashForEpochCalled: func(headerShard uint32, headerHash []byte, epoch uint32) {
				requestedHashMut.Lock()
				requestedHash = headerHash
				requestedEpoch = epoch
				requestedHashMut.Unlock()
				proofRequested.Add(1)
			},
		}
		args.DataPool = &dataRetrieverMock.PoolsHolderStub{
			HeadersCalled: func() dataRetriever.HeadersPool {
				return &mock.HeadersCacherStub{}
			},
			MiniBlocksCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
			CurrEpochValidatorInfoCalled: func() dataRetriever.ValidatorInfoCacher {
				return &vic.ValidatorInfoCacherStub{}
			},
			ProofsCalled: func() dataRetriever.ProofsPool {
				return &dataRetrieverMock.ProofsPoolMock{
					GetProofCalled: func(_ uint32, _ []byte) (data.HeaderProofHandler, error) {
						return nil, errors.New("proof not found")
					},
				}
			},
		}

		et, err := NewEpochStartTrigger(args)
		require.Nil(t, err)
		defer func() {
			_ = et.Close()
		}()

		metaBlockHash := []byte("metablock-hash")
		et.receivedMetaBlock(&block.MetaBlock{
			Nonce:      10,
			Round:      42,
			Epoch:      6,
			EpochStart: block.EpochStart{LastFinalizedHeaders: []block.EpochStartShardData{{}}},
		}, metaBlockHash)

		time.Sleep(50 * time.Millisecond)

		require.Equal(t, int32(1), proofRequested.Load())
		requestedHashMut.Lock()
		require.Equal(t, metaBlockHash, requestedHash)
		require.Equal(t, uint32(6), requestedEpoch)
		requestedHashMut.Unlock()

		proofRequested.Store(0)
		et.receivedMetaBlock(&block.MetaBlock{
			Nonce: 11,
			Round: 43,
			Epoch: 6,
		}, []byte("regular-metablock-hash"))

		time.Sleep(50 * time.Millisecond)
		require.Equal(t, int32(0), proofRequested.Load())

		proofRequested.Store(0)
		et.receivedMetaBlock(&block.MetaBlock{
			Nonce:      5,
			Round:      30,
			Epoch:      5,
			EpochStart: block.EpochStart{LastFinalizedHeaders: []block.EpochStartShardData{{}}},
		}, []byte("old-epoch-start-hash"))

		time.Sleep(50 * time.Millisecond)
		require.Equal(t, int32(0), proofRequested.Load())
	})
}

func TestTrigger_WatchdogDoesNotWrapMaximumEpoch(t *testing.T) {
	t.Parallel()

	var requests atomic.Int32
	args := createMockShardEpochStartTriggerArguments()
	args.Epoch = math.MaxUint32
	args.RequestHandler = &testscommon.RequestHandlerStub{
		RequestStartOfEpochMetaBlockCalled: func(_ uint32) {
			requests.Add(1)
		},
	}
	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tr.Close()) })

	tr.handleWatchdogTimeout()
	require.Zero(t, requests.Load())
}

// mutHeldFinalPools guards the plain maps backing the held-final pool stubs; the trigger reads them
// from its own goroutines, so post-construction writes must go through putHeldFinalHeader/Proof
var mutHeldFinalPools sync.RWMutex

func putHeldFinalHeader(headersByHash map[string]data.HeaderHandler, hash []byte, header data.HeaderHandler) {
	mutHeldFinalPools.Lock()
	headersByHash[string(hash)] = header
	mutHeldFinalPools.Unlock()
}

func putHeldFinalProof(proofed map[string]struct{}, hash []byte) {
	mutHeldFinalPools.Lock()
	proofed[string(hash)] = struct{}{}
	mutHeldFinalPools.Unlock()
}

func createSupernovaEpochStartRecoveryArgs(withRefactorPeersMiniBlocks bool) (*ArgsShardEpochStartTrigger, []byte) {
	parentHash := []byte("parent")
	metaHash := []byte("epoch-start")
	headers := map[string]data.HeaderHandler{
		string(parentHash): &block.MetaBlock{Nonce: 9, Round: 9, Epoch: 5},
		string(metaHash):   newEpochStartMetaForTest(6, 10, 10, parentHash),
	}
	proofs := map[string]struct{}{
		string(parentHash): {},
		string(metaHash):   {},
	}
	args := createHeldFinalTriggerArgs(headers, proofs, true)
	args.Epoch = 5
	args.Validity = 0
	if withRefactorPeersMiniBlocks {
		args.EnableEpochsHandler = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
				return flag == common.AndromedaFlag || flag == common.SupernovaFlag || flag == common.RefactorPeersMiniBlocksFlag
			},
		}
	}

	return args, metaHash
}

func createHeldFinalTriggerArgs(
	headersByHash map[string]data.HeaderHandler,
	proofed map[string]struct{},
	withSupernova bool,
) *ArgsShardEpochStartTrigger {
	args := createMockShardEpochStartTriggerArguments()
	args.Validity = 1
	args.EnableEpochsHandler = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
		IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
			if flag == common.AndromedaFlag {
				return true
			}
			return withSupernova && flag == common.SupernovaFlag
		},
	}
	args.RoundHandler = &mock.RoundHandlerStub{
		IndexCalled: func() int64 {
			return 1000
		},
	}

	headersPool := &mock.HeadersCacherStub{
		NoncesCalled: func(shardID uint32) []uint64 {
			mutHeldFinalPools.RLock()
			defer mutHeldFinalPools.RUnlock()
			noncesSet := make(map[uint64]struct{})
			for _, header := range headersByHash {
				if header.GetShardID() == shardID {
					noncesSet[header.GetNonce()] = struct{}{}
				}
			}
			nonces := make([]uint64, 0, len(noncesSet))
			for nonce := range noncesSet {
				nonces = append(nonces, nonce)
			}
			return nonces
		},
		GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
			mutHeldFinalPools.RLock()
			defer mutHeldFinalPools.RUnlock()
			header, ok := headersByHash[string(hash)]
			if !ok {
				return nil, errors.New("header not found")
			}
			return header, nil
		},
		GetHeaderByNonceAndShardIdCalled: func(hdrNonce uint64, shardId uint32) ([]data.HeaderHandler, [][]byte, error) {
			mutHeldFinalPools.RLock()
			defer mutHeldFinalPools.RUnlock()
			headers := make([]data.HeaderHandler, 0)
			hashes := make([][]byte, 0)
			for hash, header := range headersByHash {
				if header.GetNonce() == hdrNonce && header.GetShardID() == shardId {
					headers = append(headers, header)
					hashes = append(hashes, []byte(hash))
				}
			}
			if len(headers) == 0 {
				return nil, nil, errors.New("no headers at nonce")
			}
			return headers, hashes, nil
		},
	}
	proofsPool := &dataRetrieverMock.ProofsPoolMock{
		HasProofCalled: func(_ uint32, headerHash []byte) bool {
			mutHeldFinalPools.RLock()
			defer mutHeldFinalPools.RUnlock()
			_, ok := proofed[string(headerHash)]
			return ok
		},
		GetProofCalled: func(_ uint32, headerHash []byte) (data.HeaderProofHandler, error) {
			mutHeldFinalPools.RLock()
			defer mutHeldFinalPools.RUnlock()
			if _, ok := proofed[string(headerHash)]; !ok {
				return nil, errors.New("proof not found")
			}
			return &block.HeaderProof{HeaderHash: headerHash}, nil
		},
	}
	args.DataPool = &dataRetrieverMock.PoolsHolderStub{
		HeadersCalled: func() dataRetriever.HeadersPool {
			return headersPool
		},
		ProofsCalled: func() dataRetriever.ProofsPool {
			return proofsPool
		},
		MiniBlocksCalled: func() storage.Cacher {
			return cache.NewCacherStub()
		},
		CurrEpochValidatorInfoCalled: func() dataRetriever.ValidatorInfoCacher {
			return &vic.ValidatorInfoCacherStub{}
		},
	}

	return args
}

func newEpochStartMetaForTest(epoch uint32, nonce uint64, round uint64, prevHash []byte) *block.MetaBlock {
	return &block.MetaBlock{
		Epoch:    epoch,
		Nonce:    nonce,
		Round:    round,
		PrevHash: prevHash,
		EpochStart: block.EpochStart{
			LastFinalizedHeaders: []block.EpochStartShardData{
				{ShardID: 0},
			},
		},
	}
}

func TestTrigger_SupernovaEpochStartActivation(t *testing.T) {
	t.Parallel()

	parentHash := []byte("parentHash")
	esHash := []byte("epochStartHash")
	childHash := []byte("childHash")

	t.Run("contested epoch start defers activation until settled", func(t *testing.T) {
		t.Parallel()

		parent := &block.MetaBlock{Nonce: 9, Round: 15}
		epochStartMeta := newEpochStartMetaForTest(1, 10, 20, parentHash)

		headersByHash := map[string]data.HeaderHandler{
			string(parentHash): parent,
			string(esHash):     epochStartMeta,
		}
		proofed := map[string]struct{}{
			string(parentHash): {},
			string(esHash):     {},
		}
		epochStartTrigger, err := NewEpochStartTrigger(createHeldFinalTriggerArgs(headersByHash, proofed, true))
		require.Nil(t, err)

		epochStartTrigger.receivedMetaBlock(epochStartMeta, esHash)
		require.False(t, epochStartTrigger.IsEpochStart())

		putHeldFinalHeader(headersByHash, childHash, &block.MetaBlock{Epoch: 1, Nonce: 11, Round: 21, PrevHash: esHash})
		putHeldFinalProof(proofed, childHash)
		epochStartTrigger.receivedProof(&block.HeaderProof{
			HeaderShardId: core.MetachainShardId,
			HeaderHash:    childHash,
		})

		require.True(t, epochStartTrigger.IsEpochStart())
		require.Equal(t, uint32(1), epochStartTrigger.MetaEpoch())
		require.Equal(t, esHash, epochStartTrigger.EpochStartMetaHdrHash())
	})

	t.Run("non contended proofed epoch start activates instantly", func(t *testing.T) {
		t.Parallel()

		parent := &block.MetaBlock{Nonce: 9, Round: 15}
		epochStartMeta := newEpochStartMetaForTest(1, 10, 16, parentHash)

		headersByHash := map[string]data.HeaderHandler{
			string(parentHash): parent,
			string(esHash):     epochStartMeta,
		}
		proofed := map[string]struct{}{
			string(parentHash): {},
			string(esHash):     {},
		}
		epochStartTrigger, err := NewEpochStartTrigger(createHeldFinalTriggerArgs(headersByHash, proofed, true))
		require.Nil(t, err)

		epochStartTrigger.receivedMetaBlock(epochStartMeta, esHash)

		require.True(t, epochStartTrigger.IsEpochStart())
		require.Equal(t, esHash, epochStartTrigger.EpochStartMetaHdrHash())
	})

	t.Run("pre Supernova keeps proof only activation", func(t *testing.T) {
		t.Parallel()

		parent := &block.MetaBlock{Nonce: 9, Round: 15}
		epochStartMeta := newEpochStartMetaForTest(1, 10, 20, parentHash)

		headersByHash := map[string]data.HeaderHandler{
			string(parentHash): parent,
			string(esHash):     epochStartMeta,
		}
		proofed := map[string]struct{}{
			string(esHash): {},
		}
		epochStartTrigger, err := NewEpochStartTrigger(createHeldFinalTriggerArgs(headersByHash, proofed, false))
		require.Nil(t, err)

		epochStartTrigger.receivedMetaBlock(epochStartMeta, esHash)

		require.True(t, epochStartTrigger.IsEpochStart())
	})
}

func TestTrigger_DisarmDeadEpochStartActivation(t *testing.T) {
	t.Parallel()

	parentHash := []byte("parentHash")
	deadHash := []byte("deadEpochStartHash")
	canonicalHash := []byte("canonicalEpochStartHash")

	t.Run("no armed activation for the epoch is a no-op", func(t *testing.T) {
		t.Parallel()

		args := createMockShardEpochStartTriggerArguments()
		epochStartTrigger, err := NewEpochStartTrigger(args)
		require.Nil(t, err)

		require.False(t, epochStartTrigger.DisarmDeadEpochStartActivation(1, deadHash))
	})

	t.Run("different armed hash is a no-op", func(t *testing.T) {
		t.Parallel()

		parent := &block.MetaBlock{Nonce: 9, Round: 15}
		epochStartMeta := newEpochStartMetaForTest(1, 10, 16, parentHash)

		headersByHash := map[string]data.HeaderHandler{
			string(parentHash): parent,
			string(deadHash):   epochStartMeta,
		}
		proofed := map[string]struct{}{
			string(parentHash): {},
			string(deadHash):   {},
		}
		epochStartTrigger, err := NewEpochStartTrigger(createHeldFinalTriggerArgs(headersByHash, proofed, true))
		require.Nil(t, err)

		epochStartTrigger.receivedMetaBlock(epochStartMeta, deadHash)
		require.True(t, epochStartTrigger.IsEpochStart())

		require.False(t, epochStartTrigger.DisarmDeadEpochStartActivation(1, []byte("otherHash")))
		require.True(t, epochStartTrigger.IsEpochStart())
	})

	t.Run("disarms, restores state and lets the canonical sibling re-arm", func(t *testing.T) {
		t.Parallel()

		parent := &block.MetaBlock{Nonce: 9, Round: 15}
		deadEpochStart := newEpochStartMetaForTest(1, 10, 16, parentHash)

		headersByHash := map[string]data.HeaderHandler{
			string(parentHash): parent,
			string(deadHash):   deadEpochStart,
		}
		proofed := map[string]struct{}{
			string(parentHash): {},
			string(deadHash):   {},
		}
		args := createHeldFinalTriggerArgs(headersByHash, proofed, true)

		removedKeys := make(map[string]int)
		registryPuts := make([][]byte, 0)
		args.Storage = &storageStubs.ChainStorerStub{
			GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
				return &storageStubs.StorerStub{
					PutCalled: func(key, value []byte) error {
						if strings.HasPrefix(string(key), common.TriggerRegistryKeyPrefix) {
							registryPuts = append(registryPuts, value)
						}
						return nil
					},
					RemoveCalled: func(key []byte) error {
						removedKeys[string(key)]++
						return nil
					},
					SearchFirstCalled: func(key []byte) ([]byte, error) {
						return nil, errors.New("not found")
					},
				}, nil
			},
		}
		epochStartTrigger, err := NewEpochStartTrigger(args)
		require.Nil(t, err)

		epochStartTrigger.receivedMetaBlock(deadEpochStart, deadHash)
		require.True(t, epochStartTrigger.IsEpochStart())
		require.Equal(t, uint32(1), epochStartTrigger.MetaEpoch())

		numRegistryPuts := len(registryPuts)
		require.True(t, epochStartTrigger.DisarmDeadEpochStartActivation(1, deadHash))

		require.False(t, epochStartTrigger.IsEpochStart())
		require.Equal(t, uint32(0), epochStartTrigger.MetaEpoch())
		require.Empty(t, epochStartTrigger.EpochStartMetaHdrHash())
		require.Empty(t, epochStartTrigger.mapFinalizedEpochs)
		require.Empty(t, epochStartTrigger.mapEpochStartHdrs)
		require.NotContains(t, epochStartTrigger.mapHashHdr, string(deadHash))
		require.NotContains(t, epochStartTrigger.mapNonceHashes[10], string(deadHash))

		epochStartIdentifier := core.EpochStartIdentifier(1)
		require.Equal(t, 2, removedKeys[epochStartIdentifier])

		require.Greater(t, len(registryPuts), numRegistryPuts)
		registry, errUnmarshal := epochStart.UnmarshalShardTrigger(args.Marshalizer, registryPuts[len(registryPuts)-1])
		require.Nil(t, errUnmarshal)
		require.False(t, registry.GetIsEpochStart())
		require.Equal(t, uint32(0), registry.GetMetaEpoch())

		require.False(t, epochStartTrigger.DisarmDeadEpochStartActivation(1, deadHash))

		canonicalEpochStart := newEpochStartMetaForTest(1, 10, 16, parentHash)
		canonicalEpochStart.TimeStamp = 1
		putHeldFinalHeader(headersByHash, canonicalHash, canonicalEpochStart)
		putHeldFinalProof(proofed, canonicalHash)
		epochStartTrigger.receivedMetaBlock(canonicalEpochStart, canonicalHash)

		require.True(t, epochStartTrigger.IsEpochStart())
		require.Equal(t, uint32(1), epochStartTrigger.MetaEpoch())
		require.Equal(t, canonicalHash, epochStartTrigger.EpochStartMetaHdrHash())
	})

	t.Run("restores the current epoch start round from storage", func(t *testing.T) {
		t.Parallel()

		parent := &block.MetaBlock{Epoch: 2, Nonce: 9, Round: 15}
		deadEpochStart := newEpochStartMetaForTest(3, 10, 16, parentHash)

		headersByHash := map[string]data.HeaderHandler{
			string(parentHash): parent,
			string(deadHash):   deadEpochStart,
		}
		proofed := map[string]struct{}{
			string(parentHash): {},
			string(deadHash):   {},
		}
		args := createHeldFinalTriggerArgs(headersByHash, proofed, true)
		args.Epoch = 2

		prevEpochStartMeta := &block.MetaBlock{Epoch: 2, Round: 55}
		prevEpochStartMetaBuff, errMarshal := args.Marshalizer.Marshal(prevEpochStartMeta)
		require.Nil(t, errMarshal)
		args.Storage = &storageStubs.ChainStorerStub{
			GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
				return &storageStubs.StorerStub{
					PutCalled: func(key, value []byte) error {
						return nil
					},
					RemoveCalled: func(key []byte) error {
						return nil
					},
					SearchFirstCalled: func(key []byte) ([]byte, error) {
						require.Equal(t, []byte(core.EpochStartIdentifier(2)), key)
						return prevEpochStartMetaBuff, nil
					},
				}, nil
			},
		}
		epochStartTrigger, err := NewEpochStartTrigger(args)
		require.Nil(t, err)

		epochStartTrigger.receivedMetaBlock(deadEpochStart, deadHash)
		require.True(t, epochStartTrigger.IsEpochStart())
		require.Equal(t, uint32(3), epochStartTrigger.MetaEpoch())
		require.Equal(t, uint64(16), epochStartTrigger.EpochStartRound())

		require.True(t, epochStartTrigger.DisarmDeadEpochStartActivation(3, deadHash))

		require.False(t, epochStartTrigger.IsEpochStart())
		require.Equal(t, uint32(2), epochStartTrigger.MetaEpoch())
		require.Equal(t, uint64(55), epochStartTrigger.EpochStartRound())
		require.Equal(t, uint64(55), epochStartTrigger.EpochFinalityAttestingRound())
	})
}

// numPendingFinalityEvidence reports how many epoch start candidates are still waiting for the
// neighbour data that would settle them
func numPendingFinalityEvidence(t *trigger) int {
	t.mutPendingEpochStartData.Lock()
	defer t.mutPendingEpochStartData.Unlock()

	return len(t.pendingFinalityEvidence)
}

func setPendingProofRetryInterval(t *trigger, interval time.Duration) {
	t.mutPendingEpochStartData.Lock()
	t.pendingProofRetryInterval = interval
	t.mutPendingEpochStartData.Unlock()
}

type epochReadSignalHeader struct {
	testscommon.HeaderHandlerStub
	read     chan struct{}
	readOnce sync.Once
}

func (header *epochReadSignalHeader) GetEpoch() uint32 {
	header.readOnce.Do(func() {
		close(header.read)
	})

	return header.EpochField
}

func TestTrigger_PendingEpochStartDataSnapshotRetriesAcrossEpochChange(t *testing.T) {
	t.Parallel()

	tr, err := NewEpochStartTrigger(createMockShardEpochStartTriggerArguments())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tr.Close()) })

	epochRead := make(chan struct{})
	tr.mutTrigger.Lock()
	tr.epochStartShardHeader = &epochReadSignalHeader{
		HeaderHandlerStub: testscommon.HeaderHandlerStub{EpochField: 2},
		read:              epochRead,
	}
	tr.mutTrigger.Unlock()

	tr.mutPendingEpochStartData.Lock()
	tr.pendingEpochStartHeaders[2] = struct{}{}

	type snapshot struct {
		processedEpoch uint32
		pendingHeaders map[uint32]struct{}
	}
	snapshotResult := make(chan snapshot, 1)
	go func() {
		processedEpoch, _, pendingHeaders, _ := tr.pendingEpochStartDataSnapshot()
		snapshotResult <- snapshot{
			processedEpoch: processedEpoch,
			pendingHeaders: pendingHeaders,
		}
	}()

	<-epochRead
	tr.mutTrigger.Lock()
	tr.epochStartShardHeader = &block.Header{Epoch: 1}
	tr.mutTrigger.Unlock()
	tr.mutPendingEpochStartData.Unlock()

	result := <-snapshotResult
	require.Equal(t, uint32(1), result.processedEpoch)
	require.Contains(t, result.pendingHeaders, uint32(2))
}

// TestTrigger_EpochStartNotHeldFinalRequestsNeighbours covers the sync edge case in which a node
// receives a proofed epoch start meta block long after its neighbourhood has left the pools. The
// activation gate reads the pools alone, so without an explicit request the trigger would stay in
// the old epoch forever and every epoch start shard block would fail verification.
func TestTrigger_EpochStartNotHeldFinalRequestsNeighbours(t *testing.T) {
	t.Parallel()

	var (
		parentHash      = []byte("meta-parent-hash")
		esHash          = []byte("epoch-start-meta-hash")
		childHash       = []byte("meta-child-hash")
		epochStartNonce = uint64(10)
		epochStartRound = uint64(16)
		childNonce      = epochStartNonce + 1
	)

	t.Run("neighbourhood absent from pools requests parent and child, epoch does not advance", func(t *testing.T) {
		t.Parallel()

		epochStartMeta := newEpochStartMetaForTest(1, epochStartNonce, epochStartRound, parentHash)
		headersByHash := map[string]data.HeaderHandler{string(esHash): epochStartMeta}
		proofed := map[string]struct{}{string(esHash): {}}

		args := createHeldFinalTriggerArgs(headersByHash, proofed, true)
		// the construction check walks back over the trigger's own maps and is not the subject here
		args.Validity = 0

		// the trigger requests from its own goroutines, so the counters need guarding
		var mutRequests sync.Mutex
		parentHeaderRequests, childNonceRequests := 0, 0
		args.RequestHandler = &testscommon.RequestHandlerStub{
			RequestMetaHeaderForEpochCalled: func(hash []byte, epoch uint32) {
				mutRequests.Lock()
				if bytes.Equal(hash, parentHash) && epoch == 0 {
					parentHeaderRequests++
				}
				mutRequests.Unlock()
			},
			RequestMetaHeaderByNonceForEpochCalled: func(nonce uint64, epoch uint32) {
				mutRequests.Lock()
				if nonce == childNonce && epoch == 1 {
					childNonceRequests++
				}
				mutRequests.Unlock()
			},
		}

		epochStartTrigger, err := NewEpochStartTrigger(args)
		require.Nil(t, err)
		defer func() {
			_ = epochStartTrigger.Close()
		}()

		epochStartTrigger.receivedMetaBlock(epochStartMeta, esHash)

		require.Eventually(t, func() bool {
			mutRequests.Lock()
			defer mutRequests.Unlock()
			return parentHeaderRequests >= 1 && childNonceRequests >= 1
		}, time.Second, 5*time.Millisecond)

		require.Equal(t, 1, numPendingFinalityEvidence(epochStartTrigger))
		// the gate is not satisfied, so the trigger must stay put
		require.False(t, epochStartTrigger.IsEpochStart())
		require.Equal(t, uint32(0), epochStartTrigger.MetaEpoch())
	})

	t.Run("parent present without proof requests only the parent proof", func(t *testing.T) {
		t.Parallel()

		parent := &block.MetaBlock{Nonce: epochStartNonce - 1, Round: epochStartRound - 1}
		epochStartMeta := newEpochStartMetaForTest(1, epochStartNonce, epochStartRound, parentHash)
		headersByHash := map[string]data.HeaderHandler{
			string(parentHash): parent,
			string(esHash):     epochStartMeta,
		}
		// the parent is held but unproofed, so it cannot settle the epoch start yet
		proofed := map[string]struct{}{string(esHash): {}}

		args := createHeldFinalTriggerArgs(headersByHash, proofed, true)

		var mutRequests sync.Mutex
		parentHeaderRequests, parentProofRequests := 0, 0
		args.RequestHandler = &testscommon.RequestHandlerStub{
			RequestMetaHeaderForEpochCalled: func(hash []byte, _ uint32) {
				mutRequests.Lock()
				if bytes.Equal(hash, parentHash) {
					parentHeaderRequests++
				}
				mutRequests.Unlock()
			},
			RequestEquivalentProofByHashForEpochCalled: func(_ uint32, headerHash []byte, _ uint32) {
				mutRequests.Lock()
				if bytes.Equal(headerHash, parentHash) {
					parentProofRequests++
				}
				mutRequests.Unlock()
			},
		}

		epochStartTrigger, err := NewEpochStartTrigger(args)
		require.Nil(t, err)
		defer func() {
			_ = epochStartTrigger.Close()
		}()

		epochStartTrigger.receivedMetaBlock(epochStartMeta, esHash)

		require.Eventually(t, func() bool {
			mutRequests.Lock()
			defer mutRequests.Unlock()
			return parentProofRequests >= 1
		}, time.Second, 5*time.Millisecond)

		// the header is already held, asking for it again would be wasted traffic
		mutRequests.Lock()
		require.Zero(t, parentHeaderRequests)
		mutRequests.Unlock()

		require.False(t, epochStartTrigger.IsEpochStart())
	})

	t.Run("contended parent is not worth a proof request, only the child is", func(t *testing.T) {
		t.Parallel()

		// a round gap across the boundary: the parent settles nothing however well proofed
		parent := &block.MetaBlock{Nonce: epochStartNonce - 1, Round: epochStartRound - 5}
		epochStartMeta := newEpochStartMetaForTest(1, epochStartNonce, epochStartRound, parentHash)
		headersByHash := map[string]data.HeaderHandler{
			string(parentHash): parent,
			string(esHash):     epochStartMeta,
		}
		proofed := map[string]struct{}{string(esHash): {}}

		args := createHeldFinalTriggerArgs(headersByHash, proofed, true)

		var mutRequests sync.Mutex
		parentHeaderRequests, parentProofRequests, childNonceRequests := 0, 0, 0
		args.RequestHandler = &testscommon.RequestHandlerStub{
			RequestMetaHeaderForEpochCalled: func(hash []byte, _ uint32) {
				mutRequests.Lock()
				if bytes.Equal(hash, parentHash) {
					parentHeaderRequests++
				}
				mutRequests.Unlock()
			},
			RequestMetaHeaderByNonceForEpochCalled: func(nonce uint64, epoch uint32) {
				mutRequests.Lock()
				if nonce == childNonce && epoch == 1 {
					childNonceRequests++
				}
				mutRequests.Unlock()
			},
			RequestEquivalentProofByHashForEpochCalled: func(_ uint32, headerHash []byte, _ uint32) {
				mutRequests.Lock()
				if bytes.Equal(headerHash, parentHash) {
					parentProofRequests++
				}
				mutRequests.Unlock()
			},
		}

		epochStartTrigger, err := NewEpochStartTrigger(args)
		require.Nil(t, err)
		defer func() {
			_ = epochStartTrigger.Close()
		}()

		epochStartTrigger.receivedMetaBlock(epochStartMeta, esHash)

		require.Eventually(t, func() bool {
			mutRequests.Lock()
			defer mutRequests.Unlock()
			return childNonceRequests >= 1
		}, time.Second, 5*time.Millisecond)

		mutRequests.Lock()
		require.Zero(t, parentProofRequests)
		require.Zero(t, parentHeaderRequests)
		mutRequests.Unlock()
	})

	t.Run("evidence arriving later lets the retry pass activate the trigger", func(t *testing.T) {
		t.Parallel()

		parent := &block.MetaBlock{Nonce: epochStartNonce - 1, Round: epochStartRound - 5}
		epochStartMeta := newEpochStartMetaForTest(1, epochStartNonce, epochStartRound, parentHash)
		headersByHash := map[string]data.HeaderHandler{
			string(parentHash): parent,
			string(esHash):     epochStartMeta,
		}
		proofed := map[string]struct{}{string(esHash): {}}

		args := createHeldFinalTriggerArgs(headersByHash, proofed, true)

		epochStartTrigger, err := NewEpochStartTrigger(args)
		require.Nil(t, err)
		defer func() {
			_ = epochStartTrigger.Close()
		}()
		setPendingProofRetryInterval(epochStartTrigger, 10*time.Millisecond)

		epochStartTrigger.receivedMetaBlock(epochStartMeta, esHash)

		require.Eventually(t, func() bool {
			return numPendingFinalityEvidence(epochStartTrigger) == 1
		}, time.Second, 5*time.Millisecond)
		require.False(t, epochStartTrigger.IsEpochStart())

		// the requested child finally reaches the pools, proofed
		putHeldFinalHeader(headersByHash, childHash, &block.MetaBlock{
			Epoch:    1,
			Nonce:    childNonce,
			Round:    epochStartRound + 1,
			PrevHash: esHash,
		})
		putHeldFinalProof(proofed, childHash)

		// no callback is fired for it, only the retry pass can pick it up
		require.Eventually(t, func() bool {
			return epochStartTrigger.MetaEpoch() == 1
		}, 2*time.Second, 5*time.Millisecond)

		require.True(t, epochStartTrigger.IsEpochStart())
		require.Equal(t, epochStartRound, epochStartTrigger.EpochStartRound())
		require.Equal(t, esHash, epochStartTrigger.EpochStartMetaHdrHash())

		// activation clears the pending entry, so the retry loop goes back to sleep
		require.Eventually(t, func() bool {
			return numPendingFinalityEvidence(epochStartTrigger) == 0
		}, time.Second, 5*time.Millisecond)
	})

	t.Run("a competing candidate settling the epoch clears the pending entry", func(t *testing.T) {
		t.Parallel()

		siblingHash := []byte("competing-epoch-start-hash")
		siblingChildHash := []byte("competing-child-hash")
		siblingParentHash := []byte("competing-parent-hash")

		// the candidate the node cannot settle, its child never arrives
		deadEpochStart := newEpochStartMetaForTest(1, epochStartNonce, epochStartRound, parentHash)
		parent := &block.MetaBlock{Nonce: epochStartNonce - 1, Round: epochStartRound - 5}
		// a sibling of the same epoch, fully settled by a proofed child
		sibling := newEpochStartMetaForTest(1, epochStartNonce, epochStartRound+1, siblingParentHash)
		siblingChild := &block.MetaBlock{
			Epoch:    1,
			Nonce:    childNonce,
			Round:    epochStartRound + 2,
			PrevHash: siblingHash,
		}

		headersByHash := map[string]data.HeaderHandler{
			string(parentHash): parent,
			string(esHash):     deadEpochStart,
		}
		proofed := map[string]struct{}{string(esHash): {}}

		args := createHeldFinalTriggerArgs(headersByHash, proofed, true)
		args.Validity = 0

		epochStartTrigger, err := NewEpochStartTrigger(args)
		require.Nil(t, err)
		defer func() {
			_ = epochStartTrigger.Close()
		}()

		epochStartTrigger.receivedMetaBlock(deadEpochStart, esHash)
		require.Eventually(t, func() bool {
			return numPendingFinalityEvidence(epochStartTrigger) == 1
		}, time.Second, 5*time.Millisecond)

		putHeldFinalHeader(headersByHash, siblingHash, sibling)
		putHeldFinalProof(proofed, siblingHash)
		putHeldFinalHeader(headersByHash, siblingChildHash, siblingChild)
		putHeldFinalProof(proofed, siblingChildHash)

		epochStartTrigger.receivedMetaBlock(sibling, siblingHash)

		require.Eventually(t, func() bool {
			return epochStartTrigger.MetaEpoch() == 1
		}, time.Second, 5*time.Millisecond)

		// the settled epoch needs no neighbourhood for any of its candidates
		require.Eventually(t, func() bool {
			return numPendingFinalityEvidence(epochStartTrigger) == 0
		}, time.Second, 5*time.Millisecond)
	})

	t.Run("held final on arrival activates without requesting anything", func(t *testing.T) {
		t.Parallel()

		parent := &block.MetaBlock{Nonce: epochStartNonce - 1, Round: epochStartRound - 1}
		epochStartMeta := newEpochStartMetaForTest(1, epochStartNonce, epochStartRound, parentHash)
		headersByHash := map[string]data.HeaderHandler{
			string(parentHash): parent,
			string(esHash):     epochStartMeta,
		}
		proofed := map[string]struct{}{
			string(parentHash): {},
			string(esHash):     {},
		}

		args := createHeldFinalTriggerArgs(headersByHash, proofed, true)

		var mutRequests sync.Mutex
		parentHeaderRequests, childNonceRequests := 0, 0
		args.RequestHandler = &testscommon.RequestHandlerStub{
			RequestMetaHeaderCalled: func(hash []byte) {
				mutRequests.Lock()
				if bytes.Equal(hash, parentHash) {
					parentHeaderRequests++
				}
				mutRequests.Unlock()
			},
			RequestMetaHeaderByNonceCalled: func(nonce uint64) {
				mutRequests.Lock()
				if nonce == childNonce {
					childNonceRequests++
				}
				mutRequests.Unlock()
			},
		}

		epochStartTrigger, err := NewEpochStartTrigger(args)
		require.Nil(t, err)
		defer func() {
			_ = epochStartTrigger.Close()
		}()

		epochStartTrigger.receivedMetaBlock(epochStartMeta, esHash)

		require.True(t, epochStartTrigger.IsEpochStart())
		require.Equal(t, uint32(1), epochStartTrigger.MetaEpoch())
		require.Zero(t, numPendingFinalityEvidence(epochStartTrigger))

		mutRequests.Lock()
		require.Zero(t, parentHeaderRequests)
		require.Zero(t, childNonceRequests)
		mutRequests.Unlock()
	})
}

func TestTrigger_RetryReconstructsFutureFinalityCandidateAfterSetProcessed(t *testing.T) {
	t.Parallel()

	parentHash := []byte("future-parent")
	epochStartHash := []byte("future-epoch-start")
	childHash := []byte("future-child")
	epochStartMeta := newEpochStartMetaForTest(3, 30, 40, parentHash)
	headersByHash := map[string]data.HeaderHandler{
		string(parentHash):     &block.MetaBlock{Epoch: 2, Nonce: 29, Round: 35},
		string(epochStartHash): epochStartMeta,
	}
	proofed := map[string]struct{}{string(epochStartHash): {}}

	args := createHeldFinalTriggerArgs(headersByHash, proofed, true)
	args.Epoch = 1
	args.Validity = 0
	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tr.Close()) })
	setPendingProofRetryInterval(tr, time.Hour)

	tr.receivedMetaBlock(epochStartMeta, epochStartHash)
	require.Zero(t, numPendingFinalityEvidence(tr))
	require.False(t, tr.IsEpochStart())
	require.Empty(t, tr.mapEpochStartHdrs)

	tr.SetProcessed(&block.Header{
		Epoch:              2,
		EpochStartMetaHash: []byte("epoch-two"),
	}, nil)
	require.Eventually(t, func() bool {
		return numPendingFinalityEvidence(tr) == 1
	}, time.Second, time.Millisecond)

	putHeldFinalHeader(headersByHash, childHash, &block.MetaBlock{
		Epoch:    3,
		Nonce:    31,
		Round:    41,
		PrevHash: epochStartHash,
	})
	putHeldFinalProof(proofed, childHash)

	require.False(t, tr.retryPendingEpochStartProofs())
	require.True(t, tr.IsEpochStart())
	require.Equal(t, uint32(3), tr.MetaEpoch())
	require.Equal(t, epochStartHash, tr.EpochStartMetaHdrHash())
	require.Zero(t, numPendingFinalityEvidence(tr))
}

func TestTrigger_FutureSupernovaEpochStartWithoutProofCreatesNoPrivateOwnership(t *testing.T) {
	t.Parallel()

	epochStartHash := []byte("future-epoch-start")
	epochStartMeta := newEpochStartMetaForTest(3, 30, 40, []byte("parent"))
	args := createHeldFinalTriggerArgs(
		map[string]data.HeaderHandler{string(epochStartHash): epochStartMeta},
		map[string]struct{}{},
		true,
	)
	args.Epoch = 1
	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tr.Close()) })

	tr.receivedMetaBlock(epochStartMeta, epochStartHash)
	require.Zero(t, numPendingHeaders(tr))
	require.Zero(t, numRecoveryCandidates(tr))
	require.Zero(t, numPendingFinalityEvidence(tr))
	tr.mutPendingEpochStartData.Lock()
	require.Empty(t, tr.pendingEpochStartProofs)
	tr.mutPendingEpochStartData.Unlock()
	require.Empty(t, tr.mapEpochStartHdrs)
}

func TestTrigger_SetProcessedReconsidersMissingProofFromPool(t *testing.T) {
	t.Parallel()

	epochStartHash := []byte("future-epoch-start")
	epochStartMeta := newEpochStartMetaForTest(3, 30, 40, []byte("parent"))
	headersByHash := map[string]data.HeaderHandler{string(epochStartHash): epochStartMeta}
	args := createHeldFinalTriggerArgs(headersByHash, map[string]struct{}{}, true)
	args.Epoch = 1
	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tr.Close()) })
	setPendingProofRetryInterval(tr, time.Hour)

	tr.SetProcessed(&block.Header{Epoch: 2, EpochStartMetaHash: []byte("epoch-two")}, nil)
	require.Eventually(t, func() bool {
		tr.mutPendingEpochStartData.Lock()
		defer tr.mutPendingEpochStartData.Unlock()
		pending, found := tr.pendingEpochStartProofs[string(epochStartHash)]
		return found && pending.epoch == 3
	}, time.Second, time.Millisecond)
}

func TestTrigger_SetProcessedDoesNotScanPoolsForLegacyEpoch(t *testing.T) {
	t.Parallel()

	var poolScans atomic.Int32
	args := createMockShardEpochStartTriggerArguments()
	args.DataPool = &dataRetrieverMock.PoolsHolderStub{
		HeadersCalled: func() dataRetriever.HeadersPool {
			return &mock.HeadersCacherStub{
				NoncesCalled: func(_ uint32) []uint64 {
					poolScans.Add(1)
					return nil
				},
			}
		},
		ProofsCalled: func() dataRetriever.ProofsPool {
			return &dataRetrieverMock.ProofsPoolMock{}
		},
		MiniBlocksCalled: func() storage.Cacher {
			return cache.NewCacherStub()
		},
		CurrEpochValidatorInfoCalled: func() dataRetriever.ValidatorInfoCacher {
			return &vic.ValidatorInfoCacherStub{}
		},
	}
	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tr.Close()) })

	tr.SetProcessed(&block.Header{Epoch: 1, EpochStartMetaHash: []byte("epoch-one")}, nil)
	require.Never(t, func() bool {
		return poolScans.Load() != 0
	}, 20*time.Millisecond, time.Millisecond)
}

func TestTrigger_RetryRequestBudgetIsSharedAcrossRecoveryClasses(t *testing.T) {
	t.Parallel()

	var numRequests atomic.Int32
	var numHeaderRecoveryRequests atomic.Int32
	var numFinalityRecoveryRequests atomic.Int32
	var numProofRecoveryRequests atomic.Int32
	args := createMockShardEpochStartTriggerArguments()
	args.Validity = 0
	args.DataPool = &dataRetrieverMock.PoolsHolderStub{
		HeadersCalled: func() dataRetriever.HeadersPool {
			return &mock.HeadersCacherStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					if strings.HasPrefix(string(hash), "proof-") {
						return &block.MetaBlock{Epoch: 1}, nil
					}
					return nil, errors.New("missing header")
				},
				GetHeaderByNonceAndShardIdCalled: func(_ uint64, _ uint32) ([]data.HeaderHandler, [][]byte, error) {
					return nil, nil, errors.New("missing headers")
				},
			}
		},
		ProofsCalled: func() dataRetriever.ProofsPool {
			return &dataRetrieverMock.ProofsPoolMock{
				GetProofCalled: func(_ uint32, _ []byte) (data.HeaderProofHandler, error) {
					return nil, errors.New("missing proof")
				},
			}
		},
		MiniBlocksCalled: func() storage.Cacher {
			return cache.NewCacherStub()
		},
		CurrEpochValidatorInfoCalled: func() dataRetriever.ValidatorInfoCacher {
			return &vic.ValidatorInfoCacherStub{}
		},
	}
	args.RequestHandler = &testscommon.RequestHandlerStub{
		RequestStartOfEpochMetaBlockCalled: func(_ uint32) {
			numRequests.Add(1)
			numHeaderRecoveryRequests.Add(1)
		},
		RequestMetaHeaderForEpochCalled: func(_ []byte, _ uint32) {
			numRequests.Add(1)
			numFinalityRecoveryRequests.Add(1)
		},
		RequestMetaHeaderByNonceForEpochCalled: func(_ uint64, _ uint32) {
			numRequests.Add(1)
			numFinalityRecoveryRequests.Add(1)
		},
		RequestEquivalentProofByHashForEpochCalled: func(_ uint32, _ []byte, _ uint32) {
			numRequests.Add(1)
			numProofRecoveryRequests.Add(1)
		},
	}

	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tr.Close()) })
	setPendingProofRetryInterval(tr, time.Hour)

	tr.mutPendingEpochStartData.Lock()
	tr.pendingEpochStartHeaders[1] = struct{}{}
	for index := 1; index <= maxPendingProofRequestsPerPass; index++ {
		proofHash := fmt.Sprintf("proof-%d", index)
		tr.pendingEpochStartProofs[proofHash] = pendingEpochStartProof{
			epoch:           1,
			requestSequence: uint64(index),
		}
		hash := fmt.Sprintf("finality-%d", index)
		tr.pendingFinalityEvidence[hash] = finalityEvidenceRequest{
			epoch:    1,
			nonce:    uint64(index),
			hash:     []byte(hash),
			prevHash: []byte(fmt.Sprintf("parent-%d", index)),
		}
	}
	tr.mutPendingEpochStartData.Unlock()

	require.True(t, tr.retryPendingEpochStartProofs())
	require.Equal(t, int32(maxPendingProofRequestsPerPass), numRequests.Load())
	require.Positive(t, numHeaderRecoveryRequests.Load())
	require.Positive(t, numFinalityRecoveryRequests.Load())
	require.Positive(t, numProofRecoveryRequests.Load())
}

func TestTrigger_RetryDoesNotReinsertRetainedFinalityCandidate(t *testing.T) {
	t.Parallel()

	parentHash := []byte("retained-parent")
	epochStartHash := []byte("retained-epoch-start")
	epochStartMeta := newEpochStartMetaForTest(1, 10, 20, parentHash)
	headersByHash := map[string]data.HeaderHandler{
		string(parentHash):     &block.MetaBlock{Nonce: 9, Round: 15},
		string(epochStartHash): epochStartMeta,
	}
	proofed := map[string]struct{}{string(epochStartHash): {}}
	args := createHeldFinalTriggerArgs(headersByHash, proofed, true)
	args.Validity = 0

	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tr.Close()) })
	setPendingProofRetryInterval(tr, time.Hour)

	tr.receivedMetaBlock(epochStartMeta, epochStartHash)
	require.Eventually(t, func() bool {
		return numPendingFinalityEvidence(tr) == 1
	}, time.Second, time.Millisecond)

	tr.mutTrigger.RLock()
	require.Len(t, tr.mapNonceHashes[epochStartMeta.Nonce], 1)
	tr.mutTrigger.RUnlock()

	require.True(t, tr.retryPendingEpochStartProofs())
	require.True(t, tr.retryPendingEpochStartProofs())

	tr.mutTrigger.RLock()
	require.Len(t, tr.mapNonceHashes[epochStartMeta.Nonce], 1)
	tr.mutTrigger.RUnlock()
}

func TestTrigger_RetryDeduplicatesEquivalentHeaderRecoveryRequests(t *testing.T) {
	t.Parallel()

	var numRequests atomic.Int32
	args := createMockShardEpochStartTriggerArguments()
	args.DataPool = &dataRetrieverMock.PoolsHolderStub{
		HeadersCalled: func() dataRetriever.HeadersPool {
			return &mock.HeadersCacherStub{
				GetHeaderByHashCalled: func(_ []byte) (data.HeaderHandler, error) {
					return nil, errors.New("missing header")
				},
			}
		},
		ProofsCalled: func() dataRetriever.ProofsPool {
			return &dataRetrieverMock.ProofsPoolMock{}
		},
		MiniBlocksCalled: func() storage.Cacher {
			return cache.NewCacherStub()
		},
		CurrEpochValidatorInfoCalled: func() dataRetriever.ValidatorInfoCacher {
			return &vic.ValidatorInfoCacherStub{}
		},
	}
	args.RequestHandler = &testscommon.RequestHandlerStub{
		RequestStartOfEpochMetaBlockCalled: func(_ uint32) {
			numRequests.Add(1)
		},
	}

	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tr.Close()) })
	setPendingProofRetryInterval(tr, time.Hour)

	const epoch = uint32(1)
	tr.mutPendingEpochStartData.Lock()
	tr.pendingEpochStartHeaders[epoch] = struct{}{}
	for index := 0; index < maxPendingProofRequestsPerPass; index++ {
		hash := fmt.Sprintf("missing-header-%d", index)
		tr.pendingEpochStartProofs[hash] = pendingEpochStartProof{epoch: epoch}
	}
	tr.mutPendingEpochStartData.Unlock()

	require.True(t, tr.retryPendingEpochStartProofs())
	require.Equal(t, int32(1), numRequests.Load())
}

func TestTrigger_RetryProcessesEpochsSequentially(t *testing.T) {
	t.Parallel()

	requestedEpochs := make([]uint32, 0)
	args := createMockShardEpochStartTriggerArguments()
	args.RequestHandler = &testscommon.RequestHandlerStub{
		RequestStartOfEpochMetaBlockCalled: func(epoch uint32) {
			requestedEpochs = append(requestedEpochs, epoch)
		},
	}
	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tr.Close()) })

	tr.mutPendingEpochStartData.Lock()
	for epoch := uint32(1); epoch <= 32; epoch++ {
		tr.pendingEpochStartHeaders[epoch] = struct{}{}
	}
	tr.mutPendingEpochStartData.Unlock()

	require.True(t, tr.retryPendingEpochStartProofs())
	require.Equal(t, []uint32{1}, requestedEpochs)

	tr.mutTrigger.Lock()
	tr.epoch = 1
	tr.mutTrigger.Unlock()
	require.True(t, tr.retryPendingEpochStartProofs())
	require.Equal(t, []uint32{1, 2}, requestedEpochs)
}

func TestTrigger_RetryBoundsFinalityCandidateDiscovery(t *testing.T) {
	t.Parallel()

	var numHeaderLookups atomic.Int32
	args := createMockShardEpochStartTriggerArguments()
	args.DataPool = &dataRetrieverMock.PoolsHolderStub{
		HeadersCalled: func() dataRetriever.HeadersPool {
			return &mock.HeadersCacherStub{
				GetHeaderByHashCalled: func(_ []byte) (data.HeaderHandler, error) {
					numHeaderLookups.Add(1)
					return nil, errors.New("missing header")
				},
			}
		},
		ProofsCalled: func() dataRetriever.ProofsPool {
			return &dataRetrieverMock.ProofsPoolMock{}
		},
		MiniBlocksCalled: func() storage.Cacher {
			return cache.NewCacherStub()
		},
		CurrEpochValidatorInfoCalled: func() dataRetriever.ValidatorInfoCacher {
			return &vic.ValidatorInfoCacherStub{}
		},
	}
	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tr.Close()) })
	setPendingProofRetryInterval(tr, time.Hour)

	tr.mutPendingEpochStartData.Lock()
	for index := 1; index <= 2*maxPendingProofRequestsPerPass; index++ {
		hash := fmt.Sprintf("bounded-finality-%d", index)
		tr.pendingFinalityEvidence[hash] = finalityEvidenceRequest{
			epoch: 1,
			hash:  []byte(hash),
		}
	}
	tr.mutPendingEpochStartData.Unlock()

	require.True(t, tr.retryPendingEpochStartProofs())
	require.Equal(t, int32(maxPendingProofRequestsPerPass), numHeaderLookups.Load())
}

func TestTrigger_SupernovaActivationEpochUsesPreviousEpochStartFinality(t *testing.T) {
	t.Parallel()

	const activationEpoch = uint32(1)
	parentHash := []byte("activation-parent")
	epochStartHash := []byte("activation-epoch-start")
	epochStartMeta := newEpochStartMetaForTest(activationEpoch, 10, 20, parentHash)
	headersByHash := map[string]data.HeaderHandler{
		string(parentHash):     &block.MetaBlock{Nonce: 9, Round: 15},
		string(epochStartHash): epochStartMeta,
	}
	proofed := map[string]struct{}{string(epochStartHash): {}}
	args := createHeldFinalTriggerArgs(headersByHash, proofed, true)
	args.Validity = 0
	args.EnableEpochsHandler = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
		IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
			return flag == common.AndromedaFlag || flag == common.SupernovaFlag && epoch >= activationEpoch
		},
		GetActivationEpochCalled: func(flag core.EnableEpochFlag) uint32 {
			require.Equal(t, common.SupernovaFlag, flag)
			return activationEpoch
		},
	}

	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tr.Close()) })

	tr.receivedMetaBlock(epochStartMeta, epochStartHash)
	require.True(t, tr.IsEpochStart())
	require.Equal(t, activationEpoch, tr.MetaEpoch())
	require.Zero(t, numPendingFinalityEvidence(tr))
}

func TestTrigger_ImportModeDisablesOnlyEpochStartWatchdog(t *testing.T) {
	for _, importMode := range []bool{false, true} {
		t.Run(fmt.Sprintf("import=%t", importMode), func(t *testing.T) {
			args := createMockShardEpochStartTriggerArguments()
			args.IsImportDBMode = importMode
			args.Epoch = 2243
			args.RoundHandler = &mock.RoundHandlerStub{
				TimeDurationCalled: func() time.Duration { return 10 * time.Millisecond },
			}
			requested := make(chan uint32, 1)
			args.RequestHandler = &testscommon.RequestHandlerStub{
				RequestStartOfEpochMetaBlockCalled: func(epoch uint32) {
					select {
					case requested <- epoch:
					default:
					}
				},
			}
			tr, err := NewEpochStartTrigger(args)
			require.NoError(t, err)
			defer func() {
				_ = tr.Close()
			}()
			if importMode {
				select {
				case epoch := <-requested:
					t.Fatalf("import watchdog requested epoch %d", epoch)
				case <-time.After(250 * time.Millisecond):
				}
			} else {
				select {
				case epoch := <-requested:
					require.Equal(t, uint32(2244), epoch)
				case <-time.After(time.Second):
					t.Fatal("normal-mode watchdog did not request the next epoch")
				}
			}
		})
	}
}

func TestTrigger_ImportModeStillProcessesRequestedEpochStart(t *testing.T) {
	parentHash, startHash := []byte("parent"), []byte("epoch-start")
	headers := map[string]data.HeaderHandler{}
	proofs := map[string]struct{}{}
	args := createHeldFinalTriggerArgs(headers, proofs, true)
	args.IsImportDBMode = true
	args.Epoch = 2243
	proofRequested := make(chan uint32, 1)
	args.RequestHandler = &testscommon.RequestHandlerStub{
		RequestEquivalentProofByHashForEpochCalled: func(_ uint32, hash []byte, epoch uint32) {
			if bytes.Equal(hash, startHash) {
				select {
				case proofRequested <- epoch:
				default:
				}
			}
		},
	}
	tr, err := NewEpochStartTrigger(args)
	require.NoError(t, err)
	defer func() {
		_ = tr.Close()
	}()
	tr.OnBootstrapCompleted()
	parent := &block.MetaBlockV3{Epoch: 2243, Nonce: 9, Round: 19}
	start := &block.MetaBlockV3{Epoch: 2244, Nonce: 10, Round: 20, PrevHash: parentHash,
		EpochStart: block.EpochStart{LastFinalizedHeaders: []block.EpochStartShardData{{ShardID: 1}}},
	}
	putHeldFinalHeader(headers, parentHash, parent)
	putHeldFinalHeader(headers, startHash, start)
	putHeldFinalProof(proofs, parentHash)
	tr.receivedMetaBlock(start, startHash)
	select {
	case epoch := <-proofRequested:
		require.Equal(t, uint32(2244), epoch)
	case <-time.After(time.Second):
		t.Fatal("import mode did not request the missing epoch-start proof")
	}
	putHeldFinalProof(proofs, startHash)
	tr.receivedProof(&block.HeaderProof{HeaderShardId: core.MetachainShardId, HeaderHash: startHash})
	require.Equal(t, uint32(2244), tr.MetaEpoch())
	tr.SetProcessed(&block.Header{Epoch: 2244, Nonce: 10, EpochStartMetaHash: startHash}, nil)
	require.Equal(t, uint32(2244), tr.processedEpoch())
}
