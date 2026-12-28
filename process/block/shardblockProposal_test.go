package block_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/big"
	"sync"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/common/graceperiod"
	"github.com/multiversx/mx-chain-go/config"
	retriever "github.com/multiversx/mx-chain-go/dataRetriever"
	"github.com/multiversx/mx-chain-go/dataRetriever/blockchain"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/asyncExecution/executionManager"
	"github.com/multiversx/mx-chain-go/process/asyncExecution/executionTrack"
	blproc "github.com/multiversx/mx-chain-go/process/block"
	"github.com/multiversx/mx-chain-go/process/block/processedMb"
	"github.com/multiversx/mx-chain-go/process/estimator"
	"github.com/multiversx/mx-chain-go/process/mock"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/storage"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/cache"
	commonMocks "github.com/multiversx/mx-chain-go/testscommon/common"
	"github.com/multiversx/mx-chain-go/testscommon/dataRetriever"
	"github.com/multiversx/mx-chain-go/testscommon/economicsmocks"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	"github.com/multiversx/mx-chain-go/testscommon/hashingMocks"
	"github.com/multiversx/mx-chain-go/testscommon/mbSelection"
	"github.com/multiversx/mx-chain-go/testscommon/pool"
	"github.com/multiversx/mx-chain-go/testscommon/processMocks"
	"github.com/multiversx/mx-chain-go/testscommon/round"
	stateMock "github.com/multiversx/mx-chain-go/testscommon/state"
	statusHandlerMock "github.com/multiversx/mx-chain-go/testscommon/statusHandler"
	storageStubs "github.com/multiversx/mx-chain-go/testscommon/storage"
)

func getSimpleHeaderV3Mock() *testscommon.HeaderHandlerStub {
	return &testscommon.HeaderHandlerStub{
		IsHeaderV3Called: func() bool {
			return true
		},
		GetLastExecutionResultHandlerCalled: func() data.LastExecutionResultHandler {
			return &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			}
		},
		GetPrevHashCalled: func() []byte {
			return []byte("prev hash")
		},
	}
}

func haveTimeTrue() bool {
	return true
}

func haveTimeFalse() bool {
	return false
}

func newProposalMbHeaderForMb(mb *block.MiniBlock) data.MiniBlockHeaderHandler {
	mbHeader := &block.MiniBlockHeader{
		Hash:            []byte("mbHash"),
		SenderShardID:   mb.SenderShardID,
		ReceiverShardID: mb.ReceiverShardID,
		TxCount:         uint32(len(mb.TxHashes)),
		Type:            mb.Type,
	}
	_ = mbHeader.SetConstructionState(int32(block.Proposed))
	_ = mbHeader.SetProcessingType(int32(block.Normal))

	return mbHeader
}

type processorTest interface {
	CreateBlockProposal(
		initialHdr data.HeaderHandler,
		haveTime func() bool,
	) (data.HeaderHandler, data.BodyHandler, error)
}

func TestShardProcessor_CreateBlockProposal(t *testing.T) {
	t.Parallel()

	t.Run("nil header", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		checkCreateBlockProposalResult(t, sp, nil, haveTimeTrue, process.ErrNilBlockHeader)
	})
	t.Run("not header v3", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		metaHdr := &block.MetaBlock{
			Nonce: 1,
			Round: 1,
		}

		checkCreateBlockProposalResult(t, sp, metaHdr, haveTimeTrue, process.ErrInvalidHeader)
	})
	t.Run("meta header v3", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		metaHdr := &block.MetaBlockV3{
			Nonce: 1,
			Round: 1,
		}

		checkCreateBlockProposalResult(t, sp, metaHdr, haveTimeTrue, process.ErrWrongTypeAssertion)
	})
	t.Run("updateEpochIfNeeded fails due to error on SetEpochStartMetaHash", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		arguments.EpochStartTrigger = &mock.EpochStartTriggerStub{
			IsEpochStartCalled: func() bool {
				return true
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		header := getSimpleHeaderV3Mock()
		header.SetEpochStartMetaHashCalled = func(hash []byte) error {
			return expectedErr
		}

		checkCreateBlockProposalResult(t, sp, header, haveTimeTrue, expectedErr)
	})
	t.Run("updateEpochIfNeeded fails due to error on SetEpoch", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		arguments.EpochStartTrigger = &mock.EpochStartTriggerStub{
			IsEpochStartCalled: func() bool {
				return true
			},
			MetaEpochCalled: func() uint32 {
				return 1
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		header := getSimpleHeaderV3Mock()
		header.EpochField = 2 // different from the one from epochStartTrigger
		header.SetEpochCalled = func(epoch uint32) error {
			return expectedErr
		}

		checkCreateBlockProposalResult(t, sp, header, haveTimeTrue, expectedErr)
	})
	t.Run("epoch update cannot make the proposer skip an epoch", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		dataComponents.BlockChain = &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return &block.HeaderV3{Epoch: 1}
			},
		}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.EpochStartTrigger = &mock.EpochStartTriggerStub{
			IsEpochStartCalled: func() bool { return true },
			MetaEpochCalled:    func() uint32 { return 3 },
			EpochStartMetaHdrHashCalled: func() []byte {
				return []byte("epoch-three-meta")
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.NoError(t, err)

		header := &block.HeaderV3{Epoch: 1}
		_, _, err = sp.CreateBlockProposal(header, haveTimeTrue)
		require.ErrorIs(t, err, process.ErrEpochDoesNotMatch)
		require.Equal(t, uint32(3), header.GetEpoch())
	})
	t.Run("selectIncomingMiniBlocksForProposal fails due to error on ComputeLongestMetaChainFromLastNotarized", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		updateBlockchainForOnProposed(dataComponents)
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		computedOwnShardStuck := false
		arguments.BlockTracker = &mock.BlockTrackerMock{
			ComputeOwnShardStuckCalled: func(_ data.BaseExecutionResultHandler, _ uint64) {
				computedOwnShardStuck = true
			},
			ComputeLongestMetaChainFromLastNotarizedCalled: func() ([]data.HeaderHandler, [][]byte, error) {
				return nil, nil, expectedErr
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		checkCreateBlockProposalResult(t, sp, getSimpleHeaderV3Mock(), haveTimeTrue, expectedErr)
		require.True(t, computedOwnShardStuck)
	})
	t.Run("selectIncomingMiniBlocksForProposal fails due to error on GetLastCrossNotarizedHeader", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		updateBlockchainForOnProposed(dataComponents)
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.BlockTracker = &mock.BlockTrackerMock{
			ComputeLongestMetaChainFromLastNotarizedCalled: func() ([]data.HeaderHandler, [][]byte, error) {
				return []data.HeaderHandler{&block.MetaBlockV3{
					ShardInfo: []block.ShardData{
						{
							ShardID: 1,
							ShardMiniBlockHeaders: []block.MiniBlockHeader{
								{
									SenderShardID:   1,
									ReceiverShardID: 0,
								},
							},
						},
					},
					MiniBlockHeaders: []block.MiniBlockHeader{
						{},
					},
				}}, [][]byte{[]byte("hash")}, nil
			},
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return nil, nil, expectedErr
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		checkCreateBlockProposalResult(t, sp, getSimpleHeaderV3Mock(), haveTimeTrue, expectedErr)
	})
	t.Run("selectIncomingMiniBlocksForProposal fails due to error on selectIncomingMiniBlocks", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		headers := dataComponents.DataPool.Headers()
		updateBlockchainForOnProposed(dataComponents)
		dataComponents.DataPool = &dataRetriever.PoolsHolderStub{
			ProofsCalled: func() retriever.ProofsPool {
				return &dataRetriever.ProofsPoolMock{
					HasProofCalled: func(shardID uint32, headerHash []byte) bool {
						return true
					},
				}
			},
			HeadersCalled: func() retriever.HeadersPool {
				return headers
			},
			PostProcessTransactionsCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			ExecutedMiniBlocksCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			DirectSentTransactionsCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
		}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.BlockTracker = &mock.BlockTrackerMock{
			ComputeLongestMetaChainFromLastNotarizedCalled: func() ([]data.HeaderHandler, [][]byte, error) {
				return []data.HeaderHandler{&block.MetaBlockV3{
					Nonce: 1,
					ShardInfo: []block.ShardData{
						{
							ShardID: 1,
							ShardMiniBlockHeaders: []block.MiniBlockHeader{
								{
									SenderShardID:   1,
									ReceiverShardID: 0,
								},
							},
						},
					},
					MiniBlockHeaders: []block.MiniBlockHeader{
						{},
					},
				}}, [][]byte{[]byte("hash")}, nil
			},
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return &block.MetaBlockV3{}, []byte("hash"), nil // dummy
			},
		}
		arguments.TxCoordinator = &testscommon.TransactionCoordinatorMock{
			CreateMbsCrossShardDstMeCalled: func(header data.HeaderHandler, processedMiniBlocksInfo map[string]*processedMb.ProcessedMiniBlockInfo) ([]block.MiniblockAndHash, []block.MiniblockAndHash, uint32, bool, bool, error) {
				return nil, nil, 0, false, false, expectedError
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		checkCreateBlockProposalResult(t, sp, getSimpleHeaderV3Mock(), haveTimeTrue, expectedErr)
	})
	t.Run("createProposalMiniBlocks fails due to error on CreateAndAddMiniBlockFromTransactions", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		updateBlockchainForOnProposed(dataComponents)
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.MiniBlocksSelectionSession = &mbSelection.MiniBlockSelectionSessionStub{
			CreateAndAddMiniBlockFromTransactionsCalled: func(txHashes [][]byte) error {
				return expectedErr
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		checkCreateBlockProposalResult(t, sp, getSimpleHeaderV3Mock(), haveTimeTrue, expectedErr)
	})
	t.Run("legacy predecessor with non-final mini blocks should error", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()

		leftoverMbHeader := block.MiniBlockHeader{Hash: []byte("leftover")}
		_ = leftoverMbHeader.SetProcessingType(int32(block.Scheduled))
		_ = leftoverMbHeader.SetConstructionState(int32(block.Proposed))
		legacyHeader := &block.Header{
			Nonce:            1,
			MiniBlockHeaders: []block.MiniBlockHeader{leftoverMbHeader},
		}
		dataComponents.BlockChain = &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return legacyHeader
			},
			GetCurrentBlockHeaderHashCalled: func() []byte {
				return []byte("prev hash")
			},
		}

		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		_, _, err = sp.CreateBlockProposal(getSimpleHeaderV3Mock(), haveTimeTrue)
		require.ErrorIs(t, err, process.ErrLeftoverScheduledMiniBlocksOnTransition)
	})
	t.Run("legacy predecessor with unfinished tracker entry should error", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		legacyHeader := &block.Header{Nonce: 1}
		dataComponents.BlockChain = &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return legacyHeader
			},
			GetCurrentBlockHeaderHashCalled: func() []byte {
				return []byte("prev hash")
			},
		}

		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.ProcessedMiniBlocksTracker = &testscommon.ProcessedMiniBlocksTrackerStub{
			HasUnfinishedMiniBlocksCalled: func() bool {
				return true
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.NoError(t, err)

		_, _, err = sp.CreateBlockProposal(getSimpleHeaderV3Mock(), haveTimeTrue)
		require.ErrorIs(t, err, process.ErrLeftoverScheduledMiniBlocksOnTransition)
	})
	t.Run("consistency check fails on scheduled-marked self-sender miniblock", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		updateBlockchainForOnProposed(dataComponents)
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		scheduledReserved, _ := (&block.MiniBlockReserved{ExecutionType: block.Scheduled}).Marshal()
		mb := &block.MiniBlock{
			SenderShardID:   0,
			ReceiverShardID: 0,
			TxHashes:        [][]byte{[]byte("tx1")},
			Type:            block.TxBlock,
			Reserved:        scheduledReserved,
		}
		arguments.MiniBlocksSelectionSession = &mbSelection.MiniBlockSelectionSessionStub{
			GetMiniBlocksCalled: func() block.MiniBlockSlice {
				return block.MiniBlockSlice{mb}
			},
			GetMiniBlockHeaderHandlersCalled: func() []data.MiniBlockHeaderHandler {
				return []data.MiniBlockHeaderHandler{newProposalMbHeaderForMb(mb)}
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		header := getSimpleHeaderV3Mock()
		header.GetShardIDCalled = func() uint32 { return 0 }

		_, _, err = sp.CreateBlockProposal(header, haveTimeTrue)
		require.ErrorIs(t, err, process.ErrInvalidSelfSenderMiniBlock)
	})
	t.Run("consistency check fails on self-sender miniblock not last", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		updateBlockchainForOnProposed(dataComponents)
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		selfMb := &block.MiniBlock{
			SenderShardID:   0,
			ReceiverShardID: 0,
			TxHashes:        [][]byte{[]byte("tx1")},
			Type:            block.TxBlock,
		}
		incomingMb := &block.MiniBlock{
			SenderShardID:   1,
			ReceiverShardID: 0,
			TxHashes:        [][]byte{[]byte("tx2")},
			Type:            block.TxBlock,
		}
		arguments.MiniBlocksSelectionSession = &mbSelection.MiniBlockSelectionSessionStub{
			GetMiniBlocksCalled: func() block.MiniBlockSlice {
				return block.MiniBlockSlice{selfMb, incomingMb}
			},
			GetMiniBlockHeaderHandlersCalled: func() []data.MiniBlockHeaderHandler {
				return []data.MiniBlockHeaderHandler{newProposalMbHeaderForMb(selfMb), newProposalMbHeaderForMb(incomingMb)}
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		header := getSimpleHeaderV3Mock()
		header.GetShardIDCalled = func() uint32 { return 0 }

		_, _, err = sp.CreateBlockProposal(header, haveTimeTrue)
		require.ErrorIs(t, err, process.ErrSelfSenderMiniBlockNotLast)
	})
	t.Run("consistency check fails on header body field mismatch", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		updateBlockchainForOnProposed(dataComponents)
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		mb := &block.MiniBlock{
			SenderShardID:   1,
			ReceiverShardID: 0,
			TxHashes:        [][]byte{[]byte("tx1")},
			Type:            block.TxBlock,
		}
		mismatchedHeader := &block.MiniBlockHeader{
			Hash:            []byte("mbHash"),
			SenderShardID:   2,
			ReceiverShardID: 0,
			TxCount:         1,
			Type:            block.TxBlock,
		}
		_ = mismatchedHeader.SetConstructionState(int32(block.Proposed))
		_ = mismatchedHeader.SetProcessingType(int32(block.Normal))
		arguments.MiniBlocksSelectionSession = &mbSelection.MiniBlockSelectionSessionStub{
			GetMiniBlocksCalled: func() block.MiniBlockSlice {
				return block.MiniBlockSlice{mb}
			},
			GetMiniBlockHeaderHandlersCalled: func() []data.MiniBlockHeaderHandler {
				return []data.MiniBlockHeaderHandler{mismatchedHeader}
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		header := getSimpleHeaderV3Mock()
		header.GetShardIDCalled = func() uint32 { return 0 }

		_, _, err = sp.CreateBlockProposal(header, haveTimeTrue)
		require.ErrorIs(t, err, process.ErrHeaderBodyMismatch)
	})
	t.Run("consistency check fails due to different lengths", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		updateBlockchainForOnProposed(dataComponents)
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.MiniBlocksSelectionSession = &mbSelection.MiniBlockSelectionSessionStub{
			GetMiniBlockHeaderHandlersCalled: func() []data.MiniBlockHeaderHandler {
				return []data.MiniBlockHeaderHandler{
					&block.MiniBlockHeader{
						Hash:            []byte("mbHash1"),
						SenderShardID:   0,
						ReceiverShardID: 1,
						TxCount:         1,
					},
				}
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		checkCreateBlockProposalResult(t, sp, getSimpleHeaderV3Mock(), haveTimeTrue, process.ErrNumOfMiniBlocksAndMiniBlocksHeadersMismatch)
	})
	t.Run("addExecutionResultsOnHeader fails due to error on GetPendingExecutionResults", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		updateBlockchainForOnProposed(dataComponents)
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.ExecutionManager = &processMocks.ExecutionManagerMock{
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return nil, expectedErr
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		checkCreateBlockProposalResult(t, sp, getSimpleHeaderV3Mock(), haveTimeTrue, expectedErr)
	})
	t.Run("addExecutionResultsOnHeader fails due to error on SetLastExecutionResultHandler", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		dataComponents.BlockChain = &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return &block.HeaderV2{} // using V2 for simplicity
			},
			GetCurrentBlockHeaderHashCalled: func() []byte {
				return []byte("hash")
			},
		}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.ExecutionResultsInclusionEstimator = &processMocks.InclusionEstimatorMock{
			DecideCalled: func(lastNotarised *common.LastExecutionResultForInclusion, pending []data.BaseExecutionResultHandler, currentHdrTsMs uint64) (allowed int) {
				return 1 // coverage only
			},
		}
		arguments.ExecutionManager = &processMocks.ExecutionManagerMock{
			GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
				return []data.BaseExecutionResultHandler{
					&block.ExecutionResult{
						BaseExecutionResult: &block.BaseExecutionResult{},
					},
				}, nil
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		header := getSimpleHeaderV3Mock()
		header.SetLastExecutionResultHandlerCalled = func(resultHandler data.LastExecutionResultHandler) error {
			return expectedErr
		}
		checkCreateBlockProposalResult(t, sp, header, haveTimeTrue, expectedErr)
	})
	t.Run("SetMiniBlockHeaderHandlers failure", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		updateBlockchainForOnProposed(dataComponents)
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		header := getSimpleHeaderV3Mock()
		header.SetMiniBlockHeaderHandlersCalled = func(mbsHandlers []data.MiniBlockHeaderHandler) error {
			return expectedErr
		}
		checkCreateBlockProposalResult(t, sp, header, haveTimeFalse, expectedErr) // using haveTimeFalse for extra coverage
	})
	t.Run("SetMetaBlockHashes failure", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		updateBlockchainForOnProposed(dataComponents)
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		header := getSimpleHeaderV3Mock()
		header.SetMetaBlockHashesCalled = func(hashes [][]byte) error {
			return expectedErr
		}
		checkCreateBlockProposalResult(t, sp, header, haveTimeTrue, expectedErr)
	})
	t.Run("SetTxCount failure", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		updateBlockchainForOnProposed(dataComponents)
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		header := getSimpleHeaderV3Mock()
		header.SetTxCountCalled = func(count uint32) error {
			return expectedErr
		}
		checkCreateBlockProposalResult(t, sp, header, haveTimeTrue, expectedErr)
	})
	t.Run("addExecutionResultsOnHeader fails due to error on CreateDataForInclusionEstimation", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		checkCreateBlockProposalResult(t, sp, getSimpleHeaderV3Mock(), haveTimeTrue, process.ErrNilHeaderHandler)
	})
	t.Run("Marshal failure", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		dataComponents.BlockChain = &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return &block.HeaderV3{
					PrevHash: []byte("prev hash"),
					LastExecutionResult: &block.ExecutionResultInfo{
						ExecutionResult: &block.BaseExecutionResult{},
					},
				}
			},
			GetCurrentBlockHeaderHashCalled: func() []byte {
				return []byte("hash")
			},
		}
		coreComponents.IntMarsh = &mock.MarshalizerStub{
			MarshalCalled: func(obj interface{}) ([]byte, error) {
				return nil, expectedErr
			},
		}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		checkCreateBlockProposalResult(t, sp, getSimpleHeaderV3Mock(), haveTimeTrue, expectedErr)
	})
	t.Run("should work", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		coreComponents.IntMarsh = &mock.MarshalizerStub{
			MarshalCalled: func(obj interface{}) ([]byte, error) {
				return []byte("marshalled"), nil
			},
		}
		dataComponents.BlockChain = &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return getSimpleHeaderV3Mock()
			},
			GetCurrentBlockHeaderHashCalled: func() []byte {
				return []byte("hash")
			},
		}
		dataComponents.DataPool = &dataRetriever.PoolsHolderStub{
			ProofsCalled: func() retriever.ProofsPool {
				return &dataRetriever.ProofsPoolMock{
					HasProofCalled: func(shardID uint32, headerHash []byte) bool {
						return true
					},
				}
			},
			HeadersCalled: func() retriever.HeadersPool {
				return &pool.HeadersPoolStub{
					GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
						return &block.HeaderV3{
							LastExecutionResult: &block.ExecutionResultInfo{
								ExecutionResult: &block.BaseExecutionResult{},
							},
						}, nil
					},
				}
			},
			TransactionsCalled: func() retriever.ShardedDataCacherNotifier {
				return &testscommon.ShardedDataStub{
					SearchFirstDataCalled: func(key []byte) (value interface{}, ok bool) {
						value = &transaction.Transaction{}
						ok = true
						return
					},
				}
			},
			PostProcessTransactionsCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			ExecutedMiniBlocksCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			DirectSentTransactionsCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
		}

		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.BlockTracker = &mock.BlockTrackerMock{
			ComputeLongestMetaChainFromLastNotarizedCalled: func() ([]data.HeaderHandler, [][]byte, error) {
				return []data.HeaderHandler{
						&block.MetaBlockV3{
							Nonce: 1,
							ShardInfo: []block.ShardData{
								{
									Nonce:   0,
									ShardID: 1,
									ShardMiniBlockHeaders: []block.MiniBlockHeader{
										{
											SenderShardID:   1,
											ReceiverShardID: 0,
										},
									},
								},
								// for extra coverage, should be skipped as it is empty
								{
									Nonce:                 1,
									ShardID:               1,
									ShardMiniBlockHeaders: []block.MiniBlockHeader{},
								},
							},
							MiniBlockHeaders: []block.MiniBlockHeader{
								{}, {},
							},
						},
						&block.MetaBlockV3{Nonce: 2},
						&block.MetaBlockV3{
							Nonce: 3,
							ShardInfo: []block.ShardData{
								// should be saved as pending and added later
								{
									Nonce:   2,
									ShardID: 1,
									ShardMiniBlockHeaders: []block.MiniBlockHeader{
										{
											SenderShardID:   1,
											ReceiverShardID: 0,
										},
									},
								},
							},
							MiniBlockHeaders: []block.MiniBlockHeader{
								{},
							},
						},
					},
					[][]byte{
						[]byte("hash_ok"),
						[]byte("hash_empty"),
						[]byte("hash_pending"),
					},
					nil
			},
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return &block.MetaBlockV3{
					Nonce: 0,
				}, []byte("hash"), nil // dummy
			},
		}
		providedMb := &block.MiniBlock{
			SenderShardID:   1,
			ReceiverShardID: 0,
			TxHashes:        [][]byte{[]byte("tx_hash")},
		}
		providedPendingMb := &block.MiniBlock{
			SenderShardID:   1,
			ReceiverShardID: 0,
			TxHashes:        [][]byte{[]byte("tx_hash2")},
		}
		providedPendingMb2 := &block.MiniBlock{
			SenderShardID:   1,
			ReceiverShardID: 0,
			TxHashes:        [][]byte{[]byte("tx_hash3")},
		}
		arguments.TxCoordinator = &testscommon.TransactionCoordinatorMock{
			CreateMbsCrossShardDstMeCalled: func(header data.HeaderHandler, processedMiniBlocksInfo map[string]*processedMb.ProcessedMiniBlockInfo) ([]block.MiniblockAndHash, []block.MiniblockAndHash, uint32, bool, bool, error) {
				switch header.GetNonce() {
				case 1:
					return []block.MiniblockAndHash{
							{
								Miniblock: providedMb,
								Hash:      []byte("providedMB"),
							},
						},
						[]block.MiniblockAndHash{
							{
								Miniblock: providedPendingMb,
								Hash:      []byte("providedPendingMB"),
							},
						}, 0, false, false, nil
				case 2:
					return nil, nil, 0, true, false, nil // empty header
				default:
					return []block.MiniblockAndHash{},
						[]block.MiniblockAndHash{
							{
								Miniblock: providedPendingMb2,
								Hash:      []byte("providedPendingMB2"),
							},
						}, 0, false, false, nil
				}
			},
			SelectOutgoingTransactionsCalled: func(nonce uint64, _ uint32, _ func() bool) ([][]byte, []data.MiniBlockHeaderHandler) {
				pendingMbsAdded := []data.MiniBlockHeaderHandler{
					&block.MiniBlockHeader{
						Hash: []byte("providedPendingMB"),
					},
					&block.MiniBlockHeader{
						Hash: []byte("providedPendingMB2"),
					},
				}
				return [][]byte{}, pendingMbsAdded
			},
		}

		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		initialHdr := &block.HeaderV3{
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
			PrevHash:         []byte("prevHash"),
			MiniBlockHeaders: []block.MiniBlockHeader{{}, {}, {}}, // 3 mb headers to match the provided ones
		}
		hdr, body, err := sp.CreateBlockProposal(initialHdr, haveTimeTrue)
		require.NoError(t, err)
		require.NotNil(t, hdr)
		require.NotNil(t, body)

		rawBody, ok := body.(*block.Body)
		require.True(t, ok)
		require.Len(t, rawBody.MiniBlocks, 3)
		require.Equal(t, providedMb, rawBody.MiniBlocks[0])
		require.Equal(t, providedPendingMb, rawBody.MiniBlocks[1])
		require.Equal(t, providedPendingMb2, rawBody.MiniBlocks[2])
		referencedHashes := arguments.MiniBlocksSelectionSession.GetReferencedHeaderHashes()
		require.Len(t, referencedHashes, 3)
		require.Equal(t, "hash_ok", string(referencedHashes[0]))
		require.Equal(t, "hash_empty", string(referencedHashes[1]))
		require.Equal(t, "hash_pending", string(referencedHashes[2]))
	})
	t.Run("should work complex scenario", func(t *testing.T) {
		// test scenario:
		// - nonce 1: completely referenced (2 mini blocks dest me)
		// - nonce 2: has 2 mini blocks dest me -> one is included one is saved as pending which will be included
		// - nonce 3: has 2 mini blocks dest me -> both saved as pending and included
		// - nonce 4: does not have mini blocks dest me -> saved as pending which will be included
		// - nonce 5: has 2 mini blocks dest me -> both saved as pending, only one included
		// - nonce 6: does not have mini blocks dest me -> saved as pending but not included as the last one is not finished
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		coreComponents.IntMarsh = &mock.MarshalizerStub{
			MarshalCalled: func(obj interface{}) ([]byte, error) {
				return []byte("marshalled"), nil
			},
		}
		dataComponents.BlockChain = &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return getSimpleHeaderV3Mock()
			},
			GetCurrentBlockHeaderHashCalled: func() []byte {
				return []byte("hash")
			},
		}
		dataComponents.DataPool = &dataRetriever.PoolsHolderStub{
			ProofsCalled: func() retriever.ProofsPool {
				return &dataRetriever.ProofsPoolMock{
					HasProofCalled: func(shardID uint32, headerHash []byte) bool {
						return true
					},
				}
			},
			HeadersCalled: func() retriever.HeadersPool {
				return &pool.HeadersPoolStub{
					GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
						return &block.HeaderV3{
							LastExecutionResult: &block.ExecutionResultInfo{
								ExecutionResult: &block.BaseExecutionResult{},
							},
						}, nil
					},
				}
			},
			TransactionsCalled: func() retriever.ShardedDataCacherNotifier {
				return &testscommon.ShardedDataStub{
					SearchFirstDataCalled: func(key []byte) (value interface{}, ok bool) {
						value = &transaction.Transaction{}
						ok = true
						return
					},
				}
			},
			PostProcessTransactionsCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			ExecutedMiniBlocksCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			DirectSentTransactionsCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
		}

		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.BlockTracker = &mock.BlockTrackerMock{
			ComputeLongestMetaChainFromLastNotarizedCalled: func() ([]data.HeaderHandler, [][]byte, error) {
				return []data.HeaderHandler{
						&block.MetaBlockV3{
							Nonce: 1,
							ShardInfo: []block.ShardData{
								{
									Nonce:   0,
									ShardID: 1,
									ShardMiniBlockHeaders: []block.MiniBlockHeader{
										{
											SenderShardID:   1,
											ReceiverShardID: 0,
										},
									},
								},
								{
									Nonce:   2,
									ShardID: 1,
									ShardMiniBlockHeaders: []block.MiniBlockHeader{
										{
											SenderShardID:   1,
											ReceiverShardID: 0,
										},
									},
								},
							},
							MiniBlockHeaders: []block.MiniBlockHeader{
								{}, {},
							},
						},
						&block.MetaBlockV3{
							Nonce: 2,
							ShardInfo: []block.ShardData{
								{
									Nonce:   0,
									ShardID: 1,
									ShardMiniBlockHeaders: []block.MiniBlockHeader{
										{
											SenderShardID:   1,
											ReceiverShardID: 0,
										},
									},
								},
								{
									Nonce:   2,
									ShardID: 1,
									ShardMiniBlockHeaders: []block.MiniBlockHeader{
										{
											SenderShardID:   1,
											ReceiverShardID: 0,
										},
									},
								},
							},
							MiniBlockHeaders: []block.MiniBlockHeader{
								{}, {},
							},
						},
						&block.MetaBlockV3{
							Nonce: 3,
							ShardInfo: []block.ShardData{
								{
									Nonce:   0,
									ShardID: 1,
									ShardMiniBlockHeaders: []block.MiniBlockHeader{
										{
											SenderShardID:   1,
											ReceiverShardID: 0,
										},
									},
								},
								{
									Nonce:   2,
									ShardID: 1,
									ShardMiniBlockHeaders: []block.MiniBlockHeader{
										{
											SenderShardID:   1,
											ReceiverShardID: 0,
										},
									},
								},
							},
							MiniBlockHeaders: []block.MiniBlockHeader{
								{}, {},
							},
						},
						&block.MetaBlockV3{
							Nonce:     4,
							ShardInfo: []block.ShardData{},
							MiniBlockHeaders: []block.MiniBlockHeader{
								{},
							},
						},
						&block.MetaBlockV3{
							Nonce: 5,
							ShardInfo: []block.ShardData{
								{
									Nonce:   0,
									ShardID: 1,
									ShardMiniBlockHeaders: []block.MiniBlockHeader{
										{
											SenderShardID:   1,
											ReceiverShardID: 0,
										},
									},
								},
								{
									Nonce:   2,
									ShardID: 1,
									ShardMiniBlockHeaders: []block.MiniBlockHeader{
										{
											SenderShardID:   1,
											ReceiverShardID: 0,
										},
									},
								},
							},
							MiniBlockHeaders: []block.MiniBlockHeader{
								{}, {},
							},
						},
						&block.MetaBlockV3{
							Nonce:     6,
							ShardInfo: []block.ShardData{},
							MiniBlockHeaders: []block.MiniBlockHeader{
								{},
							},
						},
					},
					[][]byte{
						[]byte("hash_1"),
						[]byte("hash_2"),
						[]byte("hash_3"),
						[]byte("hash_4"),
						[]byte("hash_5"),
						[]byte("hash_6"),
					},
					nil
			},
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return &block.MetaBlockV3{
					Nonce: 0,
				}, []byte("hash"), nil // dummy
			},
		}
		providedMb := &block.MiniBlock{
			SenderShardID:   1,
			ReceiverShardID: 0,
			TxHashes:        [][]byte{[]byte("tx_hash")},
		}
		providedPendingMb := &block.MiniBlock{
			SenderShardID:   1,
			ReceiverShardID: 0,
			TxHashes:        [][]byte{[]byte("tx_hash2")},
		}
		arguments.TxCoordinator = &testscommon.TransactionCoordinatorMock{
			CreateMbsCrossShardDstMeCalled: func(header data.HeaderHandler, processedMiniBlocksInfo map[string]*processedMb.ProcessedMiniBlockInfo) ([]block.MiniblockAndHash, []block.MiniblockAndHash, uint32, bool, bool, error) {
				switch header.GetNonce() {
				case 1:
					return []block.MiniblockAndHash{
							{
								Miniblock: providedMb,
								Hash:      []byte("providedMB_1_0"),
							},
							{
								Miniblock: providedMb,
								Hash:      []byte("providedMB_1_1"),
							},
						},
						[]block.MiniblockAndHash{}, 0, true, false, nil
				case 2:
					return []block.MiniblockAndHash{
							{
								Miniblock: providedMb,
								Hash:      []byte("providedMB_2_0"),
							},
						},
						[]block.MiniblockAndHash{
							{
								Miniblock: providedPendingMb,
								Hash:      []byte("providedPendingMB_2_0"),
							},
						}, 0, false, false, nil
				case 3:
					return []block.MiniblockAndHash{},
						[]block.MiniblockAndHash{
							{
								Miniblock: providedPendingMb,
								Hash:      []byte("providedPendingMB_3_0"),
							},
							{
								Miniblock: providedPendingMb,
								Hash:      []byte("providedPendingMB_3_1"),
							},
						}, 0, false, false, nil
				case 5:
					return []block.MiniblockAndHash{},
						[]block.MiniblockAndHash{
							{
								Miniblock: providedPendingMb,
								Hash:      []byte("providedPendingMB_5_0"),
							},
							{
								Miniblock: providedPendingMb,
								Hash:      []byte("providedPendingMB_5_1"),
							},
						}, 0, false, false, nil
				case 4, 6:
					return nil, nil, 0, true, false, nil // empty header
				default:
					require.Fail(t, "should not happen")
					return nil, nil, 0, true, false, nil
				}
			},
			SelectOutgoingTransactionsCalled: func(nonce uint64, _ uint32, _ func() bool) ([][]byte, []data.MiniBlockHeaderHandler) {
				pendingMbsAdded := []data.MiniBlockHeaderHandler{
					&block.MiniBlockHeader{
						Hash: []byte("providedPendingMB_2_0"),
					},
					&block.MiniBlockHeader{
						Hash: []byte("providedPendingMB_3_0"),
					},
					&block.MiniBlockHeader{
						Hash: []byte("providedPendingMB_3_1"),
					},
					&block.MiniBlockHeader{
						Hash: []byte("providedPendingMB_5_0"),
					},
				}
				return [][]byte{}, pendingMbsAdded
			},
		}

		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		initialHdr := &block.HeaderV3{
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
			PrevHash:         []byte("prevHash"),
			MiniBlockHeaders: []block.MiniBlockHeader{{}, {}, {}, {}, {}}, // 5 mb headers to match the provided ones
		}
		hdr, body, err := sp.CreateBlockProposal(initialHdr, haveTimeTrue)
		require.NoError(t, err)
		require.NotNil(t, hdr)
		require.NotNil(t, body)

		rawBody, ok := body.(*block.Body)
		require.True(t, ok)
		require.Len(t, rawBody.MiniBlocks, 7)
		require.Equal(t, providedMb, rawBody.MiniBlocks[0])
		require.Equal(t, providedMb, rawBody.MiniBlocks[1])
		require.Equal(t, providedMb, rawBody.MiniBlocks[2])
		require.Equal(t, providedPendingMb, rawBody.MiniBlocks[3])
		require.Equal(t, providedPendingMb, rawBody.MiniBlocks[4])
		require.Equal(t, providedPendingMb, rawBody.MiniBlocks[5])
		require.Equal(t, providedPendingMb, rawBody.MiniBlocks[6])
		referencedHashes := arguments.MiniBlocksSelectionSession.GetReferencedHeaderHashes()
		require.Len(t, referencedHashes, 5)
		require.Equal(t, "hash_1", string(referencedHashes[0]))
		require.Equal(t, "hash_2", string(referencedHashes[1]))
		require.Equal(t, "hash_3", string(referencedHashes[2]))
		require.Equal(t, "hash_4", string(referencedHashes[3]))
		require.Equal(t, "hash_5", string(referencedHashes[4]))
	})
	t.Run("only empty blocks should work", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		coreComponents.IntMarsh = &mock.MarshalizerStub{
			MarshalCalled: func(obj interface{}) ([]byte, error) {
				return []byte("marshalled"), nil
			},
		}
		dataComponents.BlockChain = &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return getSimpleHeaderV3Mock()
			},
			GetCurrentBlockHeaderHashCalled: func() []byte {
				return []byte("hash")
			},
		}
		dataComponents.DataPool = &dataRetriever.PoolsHolderStub{
			ProofsCalled: func() retriever.ProofsPool {
				return &dataRetriever.ProofsPoolMock{
					HasProofCalled: func(shardID uint32, headerHash []byte) bool {
						return true
					},
				}
			},
			HeadersCalled: func() retriever.HeadersPool {
				return &pool.HeadersPoolStub{
					GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
						return &block.HeaderV3{
							LastExecutionResult: &block.ExecutionResultInfo{
								ExecutionResult: &block.BaseExecutionResult{},
							},
						}, nil
					},
				}
			},
			PostProcessTransactionsCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			ExecutedMiniBlocksCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			DirectSentTransactionsCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
		}

		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.BlockTracker = &mock.BlockTrackerMock{
			ComputeLongestMetaChainFromLastNotarizedCalled: func() ([]data.HeaderHandler, [][]byte, error) {
				return []data.HeaderHandler{
						&block.MetaBlockV3{Nonce: 1}, // Empty - no mini blocks for shard
						&block.MetaBlockV3{Nonce: 2}, // Empty
						&block.MetaBlockV3{Nonce: 3}, // Empty
					},
					[][]byte{
						[]byte("hash_1"),
						[]byte("hash_2"),
						[]byte("hash_3"),
					},
					nil
			},
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return &block.MetaBlockV3{Nonce: 0}, []byte("hash_0"), nil
			},
		}

		arguments.TxCoordinator = &testscommon.TransactionCoordinatorMock{
			SelectOutgoingTransactionsCalled: func(nonce uint64, _ uint32, _ func() bool) ([][]byte, []data.MiniBlockHeaderHandler) {
				return [][]byte{}, nil // no pending incoming added
			},
		}

		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		initialHdr := &block.HeaderV3{
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
			PrevHash: []byte("prevHash"),
		}
		hdr, body, err := sp.CreateBlockProposal(initialHdr, haveTimeTrue)
		require.NoError(t, err)
		require.NotNil(t, hdr)
		require.NotNil(t, body)

		// all three empty meta blocks should be in referenced hashes (consecutive from nonce 1)
		referencedHashes := arguments.MiniBlocksSelectionSession.GetReferencedHeaderHashes()
		require.Len(t, referencedHashes, 3)
		require.Equal(t, "hash_1", string(referencedHashes[0]))
		require.Equal(t, "hash_2", string(referencedHashes[1]))
		require.Equal(t, "hash_3", string(referencedHashes[2]))
	})
	t.Run("no referenced headers with pending incoming should return error", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		coreComponents.IntMarsh = &mock.MarshalizerStub{
			MarshalCalled: func(obj interface{}) ([]byte, error) {
				return []byte("marshalled"), nil
			},
		}
		dataComponents.BlockChain = &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return getSimpleHeaderV3Mock()
			},
			GetCurrentBlockHeaderHashCalled: func() []byte {
				return []byte("hash")
			},
		}
		dataComponents.DataPool = &dataRetriever.PoolsHolderStub{
			ProofsCalled: func() retriever.ProofsPool {
				return &dataRetriever.ProofsPoolMock{
					HasProofCalled: func(shardID uint32, headerHash []byte) bool {
						return true
					},
				}
			},
			HeadersCalled: func() retriever.HeadersPool {
				return &pool.HeadersPoolStub{
					GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
						return &block.HeaderV3{
							LastExecutionResult: &block.ExecutionResultInfo{
								ExecutionResult: &block.BaseExecutionResult{},
							},
						}, nil
					},
				}
			},
			PostProcessTransactionsCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			ExecutedMiniBlocksCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			DirectSentTransactionsCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
		}

		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		arguments.BlockTracker = &mock.BlockTrackerMock{
			ComputeLongestMetaChainFromLastNotarizedCalled: func() ([]data.HeaderHandler, [][]byte, error) {
				return []data.HeaderHandler{}, [][]byte{}, nil
			},
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return &block.MetaBlockV3{Nonce: 0}, []byte("hash_0"), nil
			},
		}

		arguments.TxCoordinator = &testscommon.TransactionCoordinatorMock{
			SelectOutgoingTransactionsCalled: func(nonce uint64, _ uint32, _ func() bool) ([][]byte, []data.MiniBlockHeaderHandler) {
				return [][]byte{}, []data.MiniBlockHeaderHandler{
					&block.MiniBlockHeader{Hash: []byte("pendingMB")},
				}
			},
		}

		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		initialHdr := &block.HeaderV3{
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
			PrevHash: []byte("prevHash"),
		}
		_, _, err = sp.CreateBlockProposal(initialHdr, haveTimeTrue)
		require.Equal(t, process.ErrNoReferencedHeader, err)
	})
	t.Run("pending mini block not found in pending list should return error", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		coreComponents.IntMarsh = &mock.MarshalizerStub{
			MarshalCalled: func(obj interface{}) ([]byte, error) {
				return []byte("marshalled"), nil
			},
		}
		dataComponents.BlockChain = &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return getSimpleHeaderV3Mock()
			},
			GetCurrentBlockHeaderHashCalled: func() []byte {
				return []byte("hash")
			},
		}
		dataComponents.DataPool = &dataRetriever.PoolsHolderStub{
			ProofsCalled: func() retriever.ProofsPool {
				return &dataRetriever.ProofsPoolMock{
					HasProofCalled: func(shardID uint32, headerHash []byte) bool {
						return true
					},
				}
			},
			HeadersCalled: func() retriever.HeadersPool {
				return &pool.HeadersPoolStub{
					GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
						return &block.HeaderV3{
							LastExecutionResult: &block.ExecutionResultInfo{
								ExecutionResult: &block.BaseExecutionResult{},
							},
						}, nil
					},
				}
			},
			TransactionsCalled: func() retriever.ShardedDataCacherNotifier {
				return &testscommon.ShardedDataStub{
					SearchFirstDataCalled: func(key []byte) (value interface{}, ok bool) {
						return &transaction.Transaction{}, true
					},
				}
			},
			PostProcessTransactionsCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			ExecutedMiniBlocksCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			DirectSentTransactionsCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
		}

		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.BlockTracker = &mock.BlockTrackerMock{
			ComputeLongestMetaChainFromLastNotarizedCalled: func() ([]data.HeaderHandler, [][]byte, error) {
				return []data.HeaderHandler{
						&testscommon.HeaderHandlerStub{
							GetNonceCalled: func() uint64 { return 1 },
							GetMiniBlockHeadersWithDstCalled: func(destId uint32) map[string]uint32 {
								return map[string]uint32{"mb": 1}
							},
						},
					},
					[][]byte{
						[]byte("hash_1"),
					},
					nil
			},
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return &block.MetaBlockV3{Nonce: 0}, []byte("hash_0"), nil
			},
		}

		providedMb := &block.MiniBlock{TxHashes: [][]byte{[]byte("tx_hash")}}
		arguments.TxCoordinator = &testscommon.TransactionCoordinatorMock{
			CreateMbsCrossShardDstMeCalled: func(header data.HeaderHandler, processedMiniBlocksInfo map[string]*processedMb.ProcessedMiniBlockInfo) ([]block.MiniblockAndHash, []block.MiniblockAndHash, uint32, bool, bool, error) {
				return []block.MiniblockAndHash{
					{Miniblock: providedMb, Hash: []byte("mb_hash_1")},
				}, nil, 0, true, false, nil
			},
			SelectOutgoingTransactionsCalled: func(nonce uint64, _ uint32, _ func() bool) ([][]byte, []data.MiniBlockHeaderHandler) {
				return [][]byte{}, []data.MiniBlockHeaderHandler{
					&block.MiniBlockHeader{Hash: []byte("nonExistentMB")}, // random pending mb added
				}
			},
		}

		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		initialHdr := &block.HeaderV3{
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
			PrevHash:         []byte("prevHash"),
			MiniBlockHeaders: []block.MiniBlockHeader{{}},
		}
		_, _, err = sp.CreateBlockProposal(initialHdr, haveTimeTrue)
		require.Equal(t, process.ErrInvalidHash, err)
	})
}

func Test_addExecutionResultsOnHeader(t *testing.T) {
	t.Parallel()
	t.Run("executionResultsTracker returns error should error", func(t *testing.T) {
		t.Parallel()

		sp, _ := blproc.ConstructPartialShardBlockProcessorForTest(map[string]interface{}{
			"executionManager": &processMocks.ExecutionManagerMock{
				GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
					return nil, expectedErr
				},
			},
			"appStatusHandler": &statusHandlerMock.AppStatusHandlerStub{},
		})
		err := sp.AddExecutionResultsOnHeader(&block.HeaderV3{})
		require.Error(t, err)
		require.Equal(t, expectedErr, err)
	})
	t.Run("GetPrevBlockLastExecutionResult returns error should error", func(t *testing.T) {
		t.Parallel()
		sp, _ := blproc.ConstructPartialShardBlockProcessorForTest(map[string]interface{}{
			"executionManager": &processMocks.ExecutionManagerMock{
				GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
					return []data.BaseExecutionResultHandler{
						&block.ExecutionResult{
							BaseExecutionResult: &block.BaseExecutionResult{},
						},
					}, nil
				},
			},
			"appStatusHandler": &statusHandlerMock.AppStatusHandlerStub{},
		})
		err := sp.AddExecutionResultsOnHeader(&block.HeaderV3{})
		require.Error(t, err)
		require.Equal(t, process.ErrNilBlockChain, err)
	})
	t.Run("CreateDataForInclusionEstimation returns error should error", func(t *testing.T) {
		t.Parallel()
		sp, _ := blproc.ConstructPartialShardBlockProcessorForTest(map[string]interface{}{
			"executionManager": &processMocks.ExecutionManagerMock{
				GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
					return []data.BaseExecutionResultHandler{
						&block.ExecutionResult{
							BaseExecutionResult: &block.BaseExecutionResult{},
						},
					}, nil
				},
			},
			"blockChain": &testscommon.ChainHandlerStub{
				GetCurrentBlockHeaderHashCalled: func() []byte {
					return []byte("hash")
				},
				GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
					return &block.HeaderV3{
						PrevHash: []byte("prev_hash"),
					}
				},
			},
			"appStatusHandler": &statusHandlerMock.AppStatusHandlerStub{},
		})
		err := sp.AddExecutionResultsOnHeader(&block.HeaderV3{})
		require.Error(t, err)
		require.Equal(t, process.ErrNilLastExecutionResultHandler, err)
	})

	t.Run("CreateLastExecutionResultInfoFromExecutionResult returns error should error", func(t *testing.T) {
		t.Parallel()

		baseExecutionResults := &block.BaseExecutionResult{
			HeaderHash:  []byte("hash"),
			HeaderNonce: 100,
			HeaderRound: 1,
			RootHash:    []byte("rootHash"),
		}
		header := &block.HeaderV3{
			PrevHash: []byte("prev_hash"),

			LastExecutionResult: &block.ExecutionResultInfo{
				NotarizedInRound: 1,
				ExecutionResult:  baseExecutionResults,
			},
		}

		prevHeaderHash := []byte("prev_hash")
		sp, _ := blproc.ConstructPartialShardBlockProcessorForTest(map[string]interface{}{
			"executionManager": &processMocks.ExecutionManagerMock{
				GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
					// return one meta execution result (so Decide can include it)
					meta := &block.MetaExecutionResult{
						ExecutionResult: &block.BaseMetaExecutionResult{
							BaseExecutionResult: &block.BaseExecutionResult{
								HeaderHash:  prevHeaderHash,
								HeaderNonce: 1,
								HeaderRound: 2,
								RootHash:    []byte("root"),
								GasUsed:     100000,
							},
							ValidatorStatsRootHash: []byte("vstats"),
							AccumulatedFeesInEpoch: big.NewInt(123),
							DevFeesInEpoch:         big.NewInt(45),
						},
						ReceiptsHash:     []byte{},
						MiniBlockHeaders: nil,
						ExecutedTxCount:  0,
					}
					return []data.BaseExecutionResultHandler{meta}, nil
				},
			},
			"blockChain": &testscommon.ChainHandlerStub{
				GetCurrentBlockHeaderHashCalled: func() []byte {
					return []byte("hash")
				},
				GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
					return header
				},
			},
			"executionResultsInclusionEstimator": &processMocks.InclusionEstimatorMock{
				DecideCalled: func(lastNotarised *common.LastExecutionResultForInclusion, pending []data.BaseExecutionResultHandler, currentHdrTsMs uint64) (allowed int) {
					return 1
				},
			},
			"shardCoordinator": &mock.ShardCoordinatorStub{
				SelfIdCalled: func() uint32 {
					return 0
				},
			},
			"appStatusHandler": &statusHandlerMock.AppStatusHandlerStub{},
		})
		err := sp.AddExecutionResultsOnHeader(&block.HeaderV3{
			Round:    3,
			Nonce:    3,
			PrevHash: prevHeaderHash,
		})
		require.Error(t, err)
		require.Equal(t, process.ErrWrongTypeAssertion, err)
	})
	t.Run("will work with valid data", func(t *testing.T) {
		t.Parallel()

		baseExecutionResults := &block.BaseExecutionResult{
			HeaderHash:  []byte("hash"),
			HeaderNonce: 3,
			HeaderRound: 1,
			RootHash:    []byte("rootHash"),
		}
		header := &block.HeaderV3{
			PrevHash: []byte("prev_hash"),

			LastExecutionResult: &block.ExecutionResultInfo{
				NotarizedInRound: 1,
				ExecutionResult:  baseExecutionResults,
			},
		}

		genesisTimeStampMs := uint64(1000)
		roundTime := uint64(100)
		roundHandler := &round.RoundHandlerMock{
			GetTimeStampForRoundCalled: func(round uint64) uint64 {
				return genesisTimeStampMs + round*roundTime
			},
		}
		defaultCfg := config.ExecutionResultInclusionEstimatorConfig{
			SafetyMargin:       110,
			MaxResultsPerBlock: 10,
		}

		executionResultsInclusionEstimator, _ := estimator.NewExecutionResultInclusionEstimator(defaultCfg, roundHandler, &testscommon.ExecResSizeComputationStub{})

		executionResult1 := &block.ExecutionResult{
			BaseExecutionResult: &block.BaseExecutionResult{HeaderHash: []byte("hash1"), HeaderNonce: 1, HeaderRound: 2, GasUsed: 100_000_000},
		}
		executionResult2 := &block.ExecutionResult{
			BaseExecutionResult: &block.BaseExecutionResult{HeaderHash: []byte("hash2"), HeaderNonce: 2, HeaderRound: 2, GasUsed: 999_000_000},
		}
		sp, _ := blproc.ConstructPartialShardBlockProcessorForTest(map[string]interface{}{
			"executionManager": &processMocks.ExecutionManagerMock{
				GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
					return []data.BaseExecutionResultHandler{
						executionResult1,
						executionResult2,
					}, nil
				},
			},
			"blockChain": &testscommon.ChainHandlerStub{
				GetCurrentBlockHeaderHashCalled: func() []byte {
					return []byte("hash")
				},
				GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
					return header
				},
			},
			"executionResultsInclusionEstimator": executionResultsInclusionEstimator,
			"shardCoordinator": &mock.ShardCoordinatorStub{
				SelfIdCalled: func() uint32 {
					return 0
				},
			},
			"appStatusHandler": &statusHandlerMock.AppStatusHandlerStub{},
		})

		proposalHeader := &block.HeaderV3{Round: 4}
		err := sp.AddExecutionResultsOnHeader(proposalHeader)

		// expected only first pending execution result to be added
		require.NoError(t, err)
		actualLastExecutionResult := proposalHeader.GetLastExecutionResultHandler().(*block.ExecutionResultInfo)
		assert.NotNil(t, actualLastExecutionResult)
		assert.Equal(t, actualLastExecutionResult.ExecutionResult, executionResult1.BaseExecutionResult)
		assert.NotNil(t, proposalHeader.ExecutionResults)
		assert.Len(t, proposalHeader.ExecutionResults, 1)
		assert.Equal(t, proposalHeader.ExecutionResults[0], executionResult1)
	})

	t.Run("should not add non canonical execution results", func(t *testing.T) {
		t.Parallel()

		proposalHeaderNonce := uint64(5)

		baseExecutionResults := &block.BaseExecutionResult{
			HeaderHash:  []byte("hash"),
			HeaderNonce: 3,
			HeaderRound: 1,
			RootHash:    []byte("rootHash"),
		}
		header := &block.HeaderV3{
			PrevHash: []byte("prev_hash"),

			LastExecutionResult: &block.ExecutionResultInfo{
				NotarizedInRound: 1,
				ExecutionResult:  baseExecutionResults,
			},
		}

		genesisTimeStampMs := uint64(1000)
		roundTime := uint64(100)
		roundHandler := &round.RoundHandlerMock{
			GetTimeStampForRoundCalled: func(round uint64) uint64 {
				return genesisTimeStampMs + round*roundTime
			},
		}
		defaultCfg := config.ExecutionResultInclusionEstimatorConfig{
			SafetyMargin:       110,
			MaxResultsPerBlock: 10,
		}

		executionResult1 := &block.ExecutionResult{
			BaseExecutionResult: &block.BaseExecutionResult{
				HeaderHash:  []byte("hash1"),
				HeaderNonce: proposalHeaderNonce,
			},
		}

		execResEst, _ := estimator.NewExecutionResultInclusionEstimator(defaultCfg, roundHandler, &testscommon.ExecResSizeComputationStub{})

		sp, _ := blproc.ConstructPartialShardBlockProcessorForTest(map[string]interface{}{
			"executionManager": &processMocks.ExecutionManagerMock{
				GetPendingExecutionResultsCalled: func() ([]data.BaseExecutionResultHandler, error) {
					return []data.BaseExecutionResultHandler{
						executionResult1,
					}, nil
				},
			},
			"blockChain": &testscommon.ChainHandlerStub{
				GetCurrentBlockHeaderHashCalled: func() []byte {
					return []byte("hash")
				},
				GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
					return header
				},
			},
			"executionResultsInclusionEstimator": execResEst,
			"shardCoordinator": &mock.ShardCoordinatorStub{
				SelfIdCalled: func() uint32 {
					return 0
				},
			},
			"appStatusHandler": &statusHandlerMock.AppStatusHandlerStub{},
		})

		proposalHeader := &block.HeaderV3{
			Nonce: proposalHeaderNonce,
			Round: 3,
		}
		err := sp.AddExecutionResultsOnHeader(proposalHeader)

		// no execution result should be added
		require.NoError(t, err)
		assert.Len(t, proposalHeader.ExecutionResults, 0)
	})
}

func TestShardProcessor_SelectIncomingMiniBlocks(t *testing.T) {
	t.Parallel()

	providedLastCrossNotarizedMetaHdr := &block.MetaBlockV3{
		Nonce: 1,
	}
	providedOrderedMetaBlocks := []data.HeaderHandler{
		&block.MetaBlockV3{
			Nonce: 2,
		},
		&block.MetaBlockV3{
			Nonce: 3,
		},
	}
	providedOrderedMetaBlocksHashes := [][]byte{
		[]byte("hash2"),
		[]byte("hash3"),
	}
	t.Run("future epoch start meta header stops selection", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.MiniBlocksSelectionSession = &mbSelection.MiniBlockSelectionSessionStub{
			AddReferencedHeaderCalled: func(_ data.HeaderHandler, _ []byte) {
				require.Fail(t, "future epoch-start meta header was referenced")
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.NoError(t, err)

		futureEpochStart := &block.MetaBlockV3{
			Nonce: 2,
			Epoch: 8,
			EpochStart: block.EpochStart{
				LastFinalizedHeaders: []block.EpochStartShardData{{}},
			},
		}
		pendingBlocks, err := sp.SelectIncomingMiniBlocksForEpoch(
			providedLastCrossNotarizedMetaHdr,
			[]data.HeaderHandler{futureEpochStart},
			[][]byte{[]byte("future-epoch-start")},
			haveTimeTrue,
			7,
		)
		require.NoError(t, err)
		require.Empty(t, pendingBlocks)
	})
	t.Run("no time left should break and return nil", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.MiniBlocksSelectionSession = &mbSelection.MiniBlockSelectionSessionStub{
			GetReferencedHeadersCalled: func() []data.HeaderHandler {
				require.Fail(t, "should have not been called")
				return nil
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		_, err = sp.SelectIncomingMiniBlocks(providedLastCrossNotarizedMetaHdr, providedOrderedMetaBlocks, providedOrderedMetaBlocksHashes, haveTimeFalse)
		require.NoError(t, err)
	})
	t.Run("too many referenced blocks should break and return nil", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		headers := dataComponents.DataPool.Headers()
		dataComponents.DataPool = &dataRetriever.PoolsHolderStub{
			HeadersCalled: func() retriever.HeadersPool {
				return headers
			},
			ProofsCalled: func() retriever.ProofsPool {
				return &dataRetriever.ProofsPoolMock{
					HasProofCalled: func(shardID uint32, headerHash []byte) bool {
						require.Fail(t, "should have not been called")
						return true
					},
				}
			},
			PostProcessTransactionsCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			ExecutedMiniBlocksCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			DirectSentTransactionsCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
		}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.MiniBlocksSelectionSession = &mbSelection.MiniBlockSelectionSessionStub{
			GetReferencedHeadersCalled: func() []data.HeaderHandler {
				return make([]data.HeaderHandler, process.MaxMetaHeadersAllowedInOneShardBlock)
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		_, err = sp.SelectIncomingMiniBlocks(providedLastCrossNotarizedMetaHdr, providedOrderedMetaBlocks, providedOrderedMetaBlocksHashes, haveTimeTrue)
		require.NoError(t, err)
	})
	t.Run("nonce too high for one meta header should break", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		coreComponents.EnableEpochsHandlerField = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
				return flag == common.AndromedaFlag
			},
		}
		cntHasProof := 0
		headers := dataComponents.DataPool.Headers()
		dataComponents.DataPool = &dataRetriever.PoolsHolderStub{
			HeadersCalled: func() retriever.HeadersPool {
				return headers
			},
			ProofsCalled: func() retriever.ProofsPool {
				return &dataRetriever.ProofsPoolMock{
					HasProofCalled: func(shardID uint32, headerHash []byte) bool {
						cntHasProof++
						return true
					},
				}
			},
			PostProcessTransactionsCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			ExecutedMiniBlocksCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			DirectSentTransactionsCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
		}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		// fresh headers, not a shallow copy: mutating shared header pointers races with the
		// parallel sibling subtests
		providedOrderedMetaBlocksCopy := []data.HeaderHandler{
			&block.MetaBlockV3{Nonce: 2},
			&block.MetaBlockV3{Nonce: 10},
		}
		_, err = sp.SelectIncomingMiniBlocks(providedLastCrossNotarizedMetaHdr, providedOrderedMetaBlocksCopy, providedOrderedMetaBlocksHashes, haveTimeTrue)
		require.NoError(t, err)
		require.Equal(t, 1, cntHasProof)
	})
	t.Run("pre-flag meta header is selected without proof lookup", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		coreComponents.EnableEpochsHandlerField = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(_ core.EnableEpochFlag, _ uint32) bool {
				return false
			},
		}
		cntHasProof := 0
		headers := dataComponents.DataPool.Headers()
		dataComponents.DataPool = &dataRetriever.PoolsHolderStub{
			HeadersCalled: func() retriever.HeadersPool {
				return headers
			},
			ProofsCalled: func() retriever.ProofsPool {
				return &dataRetriever.ProofsPoolMock{
					HasProofCalled: func(shardID uint32, headerHash []byte) bool {
						cntHasProof++
						return false
					},
				}
			},
			PostProcessTransactionsCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			ExecutedMiniBlocksCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			DirectSentTransactionsCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
		}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		_, err = sp.SelectIncomingMiniBlocks(providedLastCrossNotarizedMetaHdr, providedOrderedMetaBlocks, providedOrderedMetaBlocksHashes, haveTimeTrue)
		require.NoError(t, err)
		require.Equal(t, 0, cntHasProof)
	})
	t.Run("missing proof for one meta header should break", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		coreComponents.EnableEpochsHandlerField = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
				return flag == common.AndromedaFlag
			},
		}
		headers := dataComponents.DataPool.Headers()
		dataComponents.DataPool = &dataRetriever.PoolsHolderStub{
			HeadersCalled: func() retriever.HeadersPool {
				return headers
			},
			ProofsCalled: func() retriever.ProofsPool {
				return &dataRetriever.ProofsPoolMock{
					HasProofCalled: func(shardID uint32, headerHash []byte) bool {
						return false
					},
				}
			},
			PostProcessTransactionsCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			ExecutedMiniBlocksCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			DirectSentTransactionsCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
		}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		orderedMetaBlocks := []data.HeaderHandler{
			&testscommon.HeaderHandlerStub{
				GetMiniBlockHeadersWithDstCalled: func(destId uint32) map[string]uint32 {
					require.Fail(t, "should have not been called")
					return nil
				},
				GetNonceCalled: func() uint64 {
					return 2
				},
			},
		}
		_, err = sp.SelectIncomingMiniBlocks(providedLastCrossNotarizedMetaHdr, orderedMetaBlocks, providedOrderedMetaBlocksHashes, haveTimeTrue)
		require.NoError(t, err)
	})
	t.Run("createMbsCrossShardDstMe fails due to error on AddMiniBlocksAndHashes", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		headers := dataComponents.DataPool.Headers()
		dataComponents.DataPool = &dataRetriever.PoolsHolderStub{
			HeadersCalled: func() retriever.HeadersPool {
				return headers
			},
			ProofsCalled: func() retriever.ProofsPool {
				return &dataRetriever.ProofsPoolMock{
					HasProofCalled: func(shardID uint32, headerHash []byte) bool {
						return true
					},
				}
			},
			PostProcessTransactionsCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			ExecutedMiniBlocksCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			DirectSentTransactionsCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
		}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.MiniBlocksSelectionSession = &mbSelection.MiniBlockSelectionSessionStub{
			AddMiniBlocksAndHashesCalled: func(miniBlocksAndHashes []block.MiniblockAndHash) error {
				return expectedErr
			},
		}
		arguments.TxCoordinator = &testscommon.TransactionCoordinatorMock{
			CreateMbsCrossShardDstMeCalled: func(header data.HeaderHandler, processedMiniBlocksInfo map[string]*processedMb.ProcessedMiniBlockInfo) ([]block.MiniblockAndHash, []block.MiniblockAndHash, uint32, bool, bool, error) {
				return []block.MiniblockAndHash{
					{
						Miniblock: &block.MiniBlock{},
						Hash:      []byte("providedMB"),
					},
				}, nil, 0, true, false, nil
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		orderedMetaBlocks := []data.HeaderHandler{
			&testscommon.HeaderHandlerStub{
				GetMiniBlockHeadersWithDstCalled: func(destId uint32) map[string]uint32 {
					return map[string]uint32{
						"hash2_0": 1,
						"hash2_1": 2,
					}
				},
				GetNonceCalled: func() uint64 {
					return 2
				},
			},
		}
		orderedMetaBlocksHashes := providedOrderedMetaBlocksHashes
		orderedMetaBlocksHashes = orderedMetaBlocksHashes[:1]
		_, err = sp.SelectIncomingMiniBlocks(providedLastCrossNotarizedMetaHdr, orderedMetaBlocks, orderedMetaBlocksHashes, haveTimeTrue)
		require.Equal(t, expectedErr, err)
	})
	t.Run("should work", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		headers := dataComponents.DataPool.Headers()
		dataComponents.DataPool = &dataRetriever.PoolsHolderStub{
			HeadersCalled: func() retriever.HeadersPool {
				return headers
			},
			ProofsCalled: func() retriever.ProofsPool {
				return &dataRetriever.ProofsPoolMock{
					HasProofCalled: func(shardID uint32, headerHash []byte) bool {
						return true
					},
				}
			},
			PostProcessTransactionsCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			ExecutedMiniBlocksCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			DirectSentTransactionsCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
		}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		cntAddReferencedMetaBlockCalled := 0
		arguments.MiniBlocksSelectionSession = &mbSelection.MiniBlockSelectionSessionStub{
			AddReferencedHeaderCalled: func(metaBlock data.HeaderHandler, metaBlockHash []byte) {
				cntAddReferencedMetaBlockCalled++
			},
		}
		cntCreateMbsCrossShardDstMeCalled := 0
		arguments.TxCoordinator = &testscommon.TransactionCoordinatorMock{
			CreateMbsCrossShardDstMeCalled: func(header data.HeaderHandler, processedMiniBlocksInfo map[string]*processedMb.ProcessedMiniBlockInfo) ([]block.MiniblockAndHash, []block.MiniblockAndHash, uint32, bool, bool, error) {
				cntCreateMbsCrossShardDstMeCalled++
				if cntCreateMbsCrossShardDstMeCalled < 2 {
					return []block.MiniblockAndHash{
						{
							Miniblock: &block.MiniBlock{},
							Hash:      []byte("providedMB"),
						},
					}, nil, 0, true, false, nil
				}
				return nil, nil, 0, false, false, nil // shouldContinue = false -> only for coverage
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		orderedMetaBlocks := []data.HeaderHandler{
			&testscommon.HeaderHandlerStub{
				GetMiniBlockHeadersWithDstCalled: func(destId uint32) map[string]uint32 {
					return map[string]uint32{
						"hash2_0": 1,
						"hash2_1": 2,
					}
				},
				GetNonceCalled: func() uint64 {
					return 2
				},
			},
			&testscommon.HeaderHandlerStub{
				GetMiniBlockHeadersWithDstCalled: func(destId uint32) map[string]uint32 {
					return make(map[string]uint32) // empty
				},
				GetNonceCalled: func() uint64 {
					return 3
				},
			},
			&testscommon.HeaderHandlerStub{
				GetMiniBlockHeadersWithDstCalled: func(destId uint32) map[string]uint32 {
					return map[string]uint32{
						"hash2_2": 1,
						"hash2_3": 2,
					}
				},
				GetNonceCalled: func() uint64 {
					return 4 // same nonce
				},
			},
		}
		orderedMetaBlocksHashes := providedOrderedMetaBlocksHashes
		orderedMetaBlocksHashes = append(orderedMetaBlocksHashes, []byte("hash4"))
		_, err = sp.SelectIncomingMiniBlocks(providedLastCrossNotarizedMetaHdr, orderedMetaBlocks, orderedMetaBlocksHashes, haveTimeTrue)
		require.NoError(t, err)
		// should be called for the first 2 meta blocks, the third one does not add any mini blocks, although it has some for the shard, so it is skipped
		require.Equal(t, 2, cntAddReferencedMetaBlockCalled)
	})
	t.Run("missing data should break and not reference further headers", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		headers := dataComponents.DataPool.Headers()
		dataComponents.DataPool = &dataRetriever.PoolsHolderStub{
			HeadersCalled: func() retriever.HeadersPool {
				return headers
			},
			ProofsCalled: func() retriever.ProofsPool {
				return &dataRetriever.ProofsPoolMock{
					HasProofCalled: func(shardID uint32, headerHash []byte) bool {
						return true
					},
				}
			},
			PostProcessTransactionsCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			ExecutedMiniBlocksCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			DirectSentTransactionsCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
		}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		cntAddReferencedHeader := 0
		arguments.MiniBlocksSelectionSession = &mbSelection.MiniBlockSelectionSessionStub{
			AddReferencedHeaderCalled: func(metaBlock data.HeaderHandler, metaBlockHash []byte) {
				cntAddReferencedHeader++
			},
		}
		cntCreateMbs := 0
		arguments.TxCoordinator = &testscommon.TransactionCoordinatorMock{
			CreateMbsCrossShardDstMeCalled: func(header data.HeaderHandler, processedMiniBlocksInfo map[string]*processedMb.ProcessedMiniBlockInfo) ([]block.MiniblockAndHash, []block.MiniblockAndHash, uint32, bool, bool, error) {
				cntCreateMbs++
				// first header has missing data -> all MBs skipped
				return nil, nil, 0, false, true, nil
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		orderedMetaBlocks := []data.HeaderHandler{
			&testscommon.HeaderHandlerStub{
				GetMiniBlockHeadersWithDstCalled: func(destId uint32) map[string]uint32 {
					return map[string]uint32{"mb1": 1}
				},
				GetNonceCalled: func() uint64 { return 2 },
			},
			&testscommon.HeaderHandlerStub{
				GetMiniBlockHeadersWithDstCalled: func(destId uint32) map[string]uint32 {
					return map[string]uint32{"mb2": 1}
				},
				GetNonceCalled: func() uint64 { return 3 },
			},
		}
		orderedMetaBlocksHashes := [][]byte{[]byte("hash2"), []byte("hash3")}
		_, err = sp.SelectIncomingMiniBlocks(providedLastCrossNotarizedMetaHdr, orderedMetaBlocks, orderedMetaBlocksHashes, haveTimeTrue)
		require.NoError(t, err)
		// first header had missing data -> break, second header never processed
		require.Equal(t, 1, cntCreateMbs)
		require.Equal(t, 0, cntAddReferencedHeader)
	})
	t.Run("missing data with some MBs added should break and not reference further headers", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		headers := dataComponents.DataPool.Headers()
		dataComponents.DataPool = &dataRetriever.PoolsHolderStub{
			HeadersCalled: func() retriever.HeadersPool {
				return headers
			},
			ProofsCalled: func() retriever.ProofsPool {
				return &dataRetriever.ProofsPoolMock{
					HasProofCalled: func(shardID uint32, headerHash []byte) bool {
						return true
					},
				}
			},
			PostProcessTransactionsCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			ExecutedMiniBlocksCalled: func() storage.Cacher {
				return &cache.CacherStub{}
			},
			DirectSentTransactionsCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
		}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		cntAddReferencedHeader := 0
		arguments.MiniBlocksSelectionSession = &mbSelection.MiniBlockSelectionSessionStub{
			AddReferencedHeaderCalled: func(metaBlock data.HeaderHandler, metaBlockHash []byte) {
				cntAddReferencedHeader++
			},
		}
		cntCreateMbs := 0
		arguments.TxCoordinator = &testscommon.TransactionCoordinatorMock{
			CreateMbsCrossShardDstMeCalled: func(header data.HeaderHandler, processedMiniBlocksInfo map[string]*processedMb.ProcessedMiniBlockInfo) ([]block.MiniblockAndHash, []block.MiniblockAndHash, uint32, bool, bool, error) {
				cntCreateMbs++
				// first header: some MBs added but has missing data
				return []block.MiniblockAndHash{
					{Miniblock: &block.MiniBlock{}, Hash: []byte("mb")},
				}, nil, 1, false, true, nil
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		orderedMetaBlocks := []data.HeaderHandler{
			&testscommon.HeaderHandlerStub{
				GetMiniBlockHeadersWithDstCalled: func(destId uint32) map[string]uint32 {
					return map[string]uint32{"mb1": 1}
				},
				GetNonceCalled: func() uint64 { return 2 },
			},
			&testscommon.HeaderHandlerStub{
				GetMiniBlockHeadersWithDstCalled: func(destId uint32) map[string]uint32 {
					return map[string]uint32{"mb2": 1}
				},
				GetNonceCalled: func() uint64 { return 3 },
			},
		}
		orderedMetaBlocksHashes := [][]byte{[]byte("hash2"), []byte("hash3")}
		_, err = sp.SelectIncomingMiniBlocks(providedLastCrossNotarizedMetaHdr, orderedMetaBlocks, orderedMetaBlocksHashes, haveTimeTrue)
		require.NoError(t, err)
		// first header had missing data -> break, second header never processed
		require.Equal(t, 1, cntCreateMbs)
		// MBs were added before missing data check, so header was referenced
		require.Equal(t, 1, cntAddReferencedHeader)
	})
}

func TestShardProcessor_VerifyBlockProposal(t *testing.T) {
	t.Parallel()

	t.Run("nil header should error", func(t *testing.T) {
		t.Parallel()

		arguments := CreateMockArguments(createComponentHolderMocks())
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		body := &block.Body{}
		err = sp.VerifyBlockProposal(nil, body, haveTime)
		require.Equal(t, process.ErrNilBlockHeader, err)
	})

	t.Run("block hash does not match should request prev header hash", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()

		currentBlockHeader := &block.Header{}
		_ = dataComponents.BlockChain.SetCurrentBlockHeaderAndRootHash(currentBlockHeader, []byte("root"))
		dataComponents.BlockChain.SetCurrentBlockHeaderHash([]byte("wrong"))

		called := false
		wg := &sync.WaitGroup{}
		wg.Add(1)
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.RequestHandler = &testscommon.RequestHandlerStub{
			RequestShardHeaderForEpochCalled: func(shardID uint32, hash []byte, epoch uint32) {
				called = true
				require.Equal(t, "prevHash", string(hash))
				wg.Done()
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		body := &block.Body{}
		header := &block.Header{
			Nonce:    1,
			Round:    2,
			Epoch:    1,
			PrevHash: []byte("prevHash"),
		}
		err = sp.VerifyBlockProposal(header, body, haveTime)
		require.Equal(t, process.ErrBlockHashDoesNotMatch, err)

		wg.Wait()
		require.True(t, called)
	})

	t.Run("wrong header type should error", func(t *testing.T) {
		t.Parallel()

		arguments := CreateMockArguments(createComponentHolderMocks())
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		body := &block.Body{}
		header := &block.MetaBlock{
			Nonce: 1,
		}
		err = sp.VerifyBlockProposal(header, body, haveTime)
		require.Equal(t, process.ErrWrongTypeAssertion, err)
	})

	t.Run("legacy predecessor with non-final mini blocks should error", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()

		leftoverMbHeader := block.MiniBlockHeader{Hash: []byte("leftover")}
		_ = leftoverMbHeader.SetProcessingType(int32(block.Scheduled))
		_ = leftoverMbHeader.SetConstructionState(int32(block.Proposed))
		legacyHeader := &block.Header{
			Nonce:            1,
			Round:            1,
			MiniBlockHeaders: []block.MiniBlockHeader{leftoverMbHeader},
		}
		_ = dataComponents.BlockChain.SetCurrentBlockHeaderAndRootHash(legacyHeader, []byte("root"))
		dataComponents.BlockChain.SetCurrentBlockHeaderHash([]byte("prevHash"))

		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		header := &block.HeaderV3{
			Nonce:    2,
			Round:    2,
			PrevHash: []byte("prevHash"),
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
		}
		err = sp.VerifyBlockProposal(header, &block.Body{}, haveTime)
		require.ErrorIs(t, err, process.ErrLeftoverScheduledMiniBlocksOnTransition)
	})

	t.Run("legacy predecessor with unfinished tracker entry should fail verification", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		legacyHeader := &block.Header{Nonce: 1, Round: 1}
		_ = dataComponents.BlockChain.SetCurrentBlockHeaderAndRootHash(legacyHeader, []byte("root"))
		dataComponents.BlockChain.SetCurrentBlockHeaderHash([]byte("prevHash"))

		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.ProcessedMiniBlocksTracker = &testscommon.ProcessedMiniBlocksTrackerStub{
			HasUnfinishedMiniBlocksCalled: func() bool {
				return true
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.NoError(t, err)

		header := &block.HeaderV3{
			Nonce:    2,
			Round:    2,
			PrevHash: []byte("prevHash"),
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
		}
		err = sp.VerifyBlockProposal(header, &block.Body{}, haveTime)
		require.ErrorIs(t, err, process.ErrLeftoverScheduledMiniBlocksOnTransition)
	})

	t.Run("legacy predecessor with only final mini blocks should not trip the transition stop", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()

		legacyHeader := &block.Header{
			Nonce:            1,
			Round:            1,
			MiniBlockHeaders: []block.MiniBlockHeader{{Hash: []byte("final")}},
		}
		_ = dataComponents.BlockChain.SetCurrentBlockHeaderAndRootHash(legacyHeader, []byte("root"))
		dataComponents.BlockChain.SetCurrentBlockHeaderHash([]byte("prevHash"))

		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		header := &block.HeaderV3{
			Nonce:    2,
			Round:    2,
			PrevHash: []byte("prevHash"),
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
		}
		err = sp.VerifyBlockProposal(header, &block.Body{}, haveTime)
		require.NotErrorIs(t, err, process.ErrLeftoverScheduledMiniBlocksOnTransition)
	})

	t.Run("wrong header version should error", func(t *testing.T) {
		t.Parallel()

		arguments := CreateMockArguments(createComponentHolderMocks())
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		body := &block.Body{}
		header := &block.Header{
			Nonce: 1,
		}
		err = sp.VerifyBlockProposal(header, body, haveTime)
		require.Equal(t, process.ErrInvalidHeader, err)
	})

	t.Run("wrong body should error", func(t *testing.T) {
		t.Parallel()

		arguments := CreateMockArguments(createComponentHolderMocks())
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		body := &wrongBody{}
		header := &block.HeaderV3{
			Nonce: 1,
		}
		err = sp.VerifyBlockProposal(header, body, haveTime)
		require.Equal(t, process.ErrWrongTypeAssertion, err)
	})
	t.Run("different mbs header from body vs from header should error", func(t *testing.T) {
		t.Parallel()

		arguments := CreateMockArguments(createComponentHolderMocks())
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		body := &block.Body{
			MiniBlocks: []*block.MiniBlock{nil},
		}

		header := &block.HeaderV3{
			Nonce: 1,
			MiniBlockHeaders: []block.MiniBlockHeader{
				{},
			},
		}
		err = sp.VerifyBlockProposal(header, body, haveTime)
		require.Equal(t, process.ErrNilMiniBlock, err)
	})

	t.Run("header execution results verification fails should error", func(t *testing.T) {
		t.Parallel()

		arguments := CreateMockArguments(createComponentHolderMocks())
		arguments.ExecutionResultsVerifier = &processMocks.ExecutionResultsVerifierMock{
			VerifyHeaderExecutionResultsCalled: func(header data.HeaderHandler) error {
				return expectedError
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		body := &block.Body{}

		header := &block.HeaderV3{
			Nonce:            1,
			MiniBlockHeaders: []block.MiniBlockHeader{},
		}
		err = sp.VerifyBlockProposal(header, body, haveTime)
		require.Equal(t, expectedError, err)
	})

	t.Run("check inclusion estimation fails should error", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		currentBlockHeader := &block.HeaderV2{
			Header: &block.Header{},
		}
		_ = dataComponents.BlockChain.SetCurrentBlockHeaderAndRootHash(currentBlockHeader, []byte("root"))
		dataComponents.BlockChain.SetCurrentBlockHeaderHash([]byte("hash"))
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.ExecutionResultsVerifier = &processMocks.ExecutionResultsVerifierMock{
			VerifyHeaderExecutionResultsCalled: func(header data.HeaderHandler) error {
				return nil
			},
		}
		arguments.ExecutionResultsInclusionEstimator = &processMocks.InclusionEstimatorMock{
			DecideCalled: func(lastNotarised *common.LastExecutionResultForInclusion, pending []data.BaseExecutionResultHandler, currentHdrTsMs uint64) (allowed int) {
				return 10
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		body := &block.Body{}

		header := &block.HeaderV3{
			PrevHash:         []byte("hash"),
			Nonce:            1,
			Round:            2,
			MiniBlockHeaders: []block.MiniBlockHeader{},
		}
		err = sp.VerifyBlockProposal(header, body, haveTime)
		require.Equal(t, process.ErrInvalidNumberOfExecutionResultsInHeader, err)
	})

	t.Run("request missing meta headers fails should error", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		currentBlockHeader := &block.HeaderV2{
			Header: &block.Header{},
		}
		_ = dataComponents.BlockChain.SetCurrentBlockHeaderAndRootHash(currentBlockHeader, []byte("root"))
		dataComponents.BlockChain.SetCurrentBlockHeaderHash([]byte("hash"))
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.ExecutionResultsVerifier = &processMocks.ExecutionResultsVerifierMock{
			VerifyHeaderExecutionResultsCalled: func(header data.HeaderHandler) error {
				return nil
			},
		}
		arguments.ExecutionResultsInclusionEstimator = &processMocks.InclusionEstimatorMock{
			DecideCalled: func(lastNotarised *common.LastExecutionResultForInclusion, pending []data.BaseExecutionResultHandler, currentHdrTsMs uint64) (allowed int) {
				return 0
			},
		}

		arguments.MissingDataResolver = &processMocks.MissingDataResolverMock{
			RequestMissingMetaHeadersCalled: func(shardHeader data.ShardHeaderHandler) error {
				return expectedError
			},
		}

		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		body := &block.Body{}

		header := &block.HeaderV3{
			PrevHash:         []byte("hash"),
			Nonce:            1,
			Round:            2,
			MiniBlockHeaders: []block.MiniBlockHeader{},
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
		}
		err = sp.VerifyBlockProposal(header, body, haveTime)
		require.Equal(t, expectedError, err)
	})

	t.Run("wait for missing data fails should error", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		currentBlockHeader := &block.HeaderV2{
			Header: &block.Header{},
		}
		_ = dataComponents.BlockChain.SetCurrentBlockHeaderAndRootHash(currentBlockHeader, []byte("root"))
		dataComponents.BlockChain.SetCurrentBlockHeaderHash([]byte("hash"))
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.ExecutionResultsVerifier = &processMocks.ExecutionResultsVerifierMock{
			VerifyHeaderExecutionResultsCalled: func(header data.HeaderHandler) error {
				return nil
			},
		}
		arguments.ExecutionResultsInclusionEstimator = &processMocks.InclusionEstimatorMock{
			DecideCalled: func(lastNotarised *common.LastExecutionResultForInclusion, pending []data.BaseExecutionResultHandler, currentHdrTsMs uint64) (allowed int) {
				return 0
			},
		}

		arguments.MissingDataResolver = &processMocks.MissingDataResolverMock{
			RequestMissingMetaHeadersCalled: func(shardHeader data.ShardHeaderHandler) error {
				return nil
			},
			WaitForMissingDataCalled: func(timeout time.Duration) error {
				return expectedError
			},
		}

		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		body := &block.Body{}

		header := &block.HeaderV3{
			PrevHash:         []byte("hash"),
			Nonce:            1,
			Round:            2,
			MiniBlockHeaders: []block.MiniBlockHeader{},
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
		}
		err = sp.VerifyBlockProposal(header, body, haveTime)
		require.Equal(t, expectedError, err)
	})

	t.Run("checkEpochCorectnessCrossChain fails should error", func(t *testing.T) {
		t.Parallel()

		subcomponents := createSubComponentsForVerifyProposalTest()
		subcomponents["epochChangeGracePeriodHandler"] = processMocks.GracePeriodErrStub{}
		subcomponents["epochStartTrigger"] = &mock.EpochStartTriggerStub{
			EpochStartRoundCalled: func() uint64 {
				return 10
			},
			EpochFinalityAttestingRoundCalled: func() uint64 {
				return 15
			},
		}
		genesisNonce := uint64(0)
		subcomponents["genesisNonce"] = genesisNonce
		subcomponents["forkDetector"] = &mock.ForkDetectorMock{
			GetHighestFinalBlockNonceCalled: func() uint64 {
				return genesisNonce
			},
		}
		sp, err := blproc.ConstructPartialShardBlockProcessorForTest(subcomponents)
		require.Nil(t, err)

		body := &block.Body{}

		header := &block.HeaderV3{
			PrevHash:         []byte("hash"),
			Nonce:            1,
			Round:            2,
			MiniBlockHeaders: []block.MiniBlockHeader{},
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
		}

		err = sp.VerifyBlockProposal(header, body, haveTime)
		require.Error(t, err)
		assert.Equal(t, "epochChangeGracePeriodHandler forced error", err.Error())
	})
	t.Run("checkEpochCorectness fails should error", func(t *testing.T) {
		t.Parallel()

		subcomponents := createSubComponentsForVerifyProposalTest()

		sp, err := blproc.ConstructPartialShardBlockProcessorForTest(subcomponents)
		require.Nil(t, err)

		body := &block.Body{}

		header := &block.HeaderV3{
			PrevHash:         []byte("hash"),
			Nonce:            1,
			Round:            2,
			Epoch:            5,
			MiniBlockHeaders: []block.MiniBlockHeader{},
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
		}

		err = sp.VerifyBlockProposal(header, body, haveTime)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "epoch does not match")
	})
	t.Run("checkMetaHeadersValidityAndFinalityProposal fails should error", func(t *testing.T) {
		t.Parallel()

		subcomponents := createSubComponentsForVerifyProposalTest()
		subcomponents["blockTracker"] = &mock.BlockTrackerMock{
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return nil, nil, expectedError
			},
		}

		sp, err := blproc.ConstructPartialShardBlockProcessorForTest(subcomponents)
		require.Nil(t, err)

		body := &block.Body{}

		header := &block.HeaderV3{
			PrevHash:         []byte("hash"),
			Nonce:            1,
			Round:            2,
			MiniBlockHeaders: []block.MiniBlockHeader{},
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
		}

		err = sp.VerifyBlockProposal(header, body, haveTime)
		require.Error(t, err)
		assert.Equal(t, expectedError, err)
	})
	t.Run("verifyCrossShardMiniBlockDstMe fails should error", func(t *testing.T) {
		t.Parallel()

		headerValidator := &processMocks.HeaderValidatorMock{
			IsHeaderConstructionValidCalled: func(currHdr, prevHdr data.HeaderHandler) error {
				return nil
			},
		}
		subcomponents := createSubComponentsForVerifyProposalTest()
		subcomponents["headerValidator"] = headerValidator
		subcomponents["hasher"] = &hashingMocks.HasherMock{}
		subcomponents["proofsPool"] = &dataRetriever.ProofsPoolMock{
			HasProofCalled: func(shardID uint32, headerHash []byte) bool {
				return true
			},
		}

		marshaller := &mock.MarshalizerMock{}
		metaHdr1Bytes, errMarshal := marshaller.Marshal(&block.MetaBlockV3{
			Nonce: 1,
			LastExecutionResult: &block.MetaExecutionResultInfo{
				ExecutionResult: &block.BaseMetaExecutionResult{},
			},
		})
		require.Nil(t, errMarshal)
		metaHdr2Bytes, errMarshal := marshaller.Marshal(&block.MetaBlockV3{
			Nonce: 2,
			LastExecutionResult: &block.MetaExecutionResultInfo{
				ExecutionResult: &block.BaseMetaExecutionResult{},
			},
		})
		require.Nil(t, errMarshal)
		subcomponents["store"] = &storageStubs.ChainStorerStub{
			GetStorerCalled: func(unitType retriever.UnitType) (storage.Storer, error) {
				return &storageStubs.StorerStub{
					GetCalled: func(key []byte) ([]byte, error) {
						switch string(key) {
						case "hash1":
							return metaHdr1Bytes, nil
						case "hash2":
							return metaHdr2Bytes, nil
						default:
							return nil, expectedError
						}
					},
				}, nil
			},
		}

		sp, err := blproc.ConstructPartialShardBlockProcessorForTest(subcomponents)
		require.Nil(t, err)

		body := &block.Body{}

		metablockHashes := [][]byte{
			[]byte("hash1"),
			[]byte("hash2"),
		}
		header := &block.HeaderV3{
			PrevHash:         []byte("hash"),
			Nonce:            1,
			Round:            2,
			MiniBlockHeaders: []block.MiniBlockHeader{},
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
			MetaBlockHashes: metablockHashes,
		}

		err = sp.VerifyBlockProposal(header, body, haveTime)

		require.Error(t, err)
		// stub will not return meta headers, causing type assertion to fail
		expError := errors.New("wrong type assertion")
		assert.Equal(t, expError, err)
	})
	t.Run("verifyGasLimit fails should error", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()

		poolMock, ok := dataComponents.DataPool.(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)
		poolMock.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					return &block.HeaderV3{
						LastExecutionResult: &block.ExecutionResultInfo{
							ExecutionResult: &block.BaseExecutionResult{},
						},
					}, nil
				},
			}
		}
		currentBlockHeader := &block.HeaderV3{
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
		}
		_ = dataComponents.BlockChain.SetCurrentBlockHeaderAndRootHash(currentBlockHeader, []byte("root"))
		dataComponents.BlockChain.SetCurrentBlockHeaderHash([]byte("hash"))
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.ExecutionResultsVerifier = &processMocks.ExecutionResultsVerifierMock{
			VerifyHeaderExecutionResultsCalled: func(header data.HeaderHandler) error {
				return nil
			},
		}
		arguments.ExecutionResultsInclusionEstimator = &processMocks.InclusionEstimatorMock{
			DecideCalled: func(lastNotarised *common.LastExecutionResultForInclusion, pending []data.BaseExecutionResultHandler, currentHdrTsMs uint64) (allowed int) {
				return 0
			},
		}
		arguments.GasComputation = &testscommon.GasComputationMock{
			AddIncomingMiniBlocksCalled: func(miniBlocks []data.MiniBlockHeaderHandler, transactions map[string][]data.TransactionHandler) (int, int, error) {
				return 0, 0, expectedError
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		body := &block.Body{}

		header := &block.HeaderV3{
			PrevHash:         []byte("hash"),
			Nonce:            1,
			Round:            2,
			MiniBlockHeaders: []block.MiniBlockHeader{},
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
		}
		err = sp.VerifyBlockProposal(header, body, haveTime)
		require.Error(t, err)
		require.Equal(t, expectedErr, err)
	})
	t.Run("getHeaderHash fails should error", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()

		coreComponents.IntMarsh = &mock.MarshalizerStub{
			MarshalCalled: func(obj interface{}) ([]byte, error) {
				return nil, expectedErr
			},
		}

		poolMock, ok := dataComponents.DataPool.(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)
		poolMock.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					return &block.HeaderV3{
						LastExecutionResult: &block.ExecutionResultInfo{
							ExecutionResult: &block.BaseExecutionResult{},
						},
					}, nil
				},
			}
		}
		currentBlockHeader := &block.HeaderV3{
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
		}
		_ = dataComponents.BlockChain.SetCurrentBlockHeaderAndRootHash(currentBlockHeader, []byte("root"))
		dataComponents.BlockChain.SetCurrentBlockHeaderHash([]byte("hash"))
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.ExecutionResultsVerifier = &processMocks.ExecutionResultsVerifierMock{
			VerifyHeaderExecutionResultsCalled: func(header data.HeaderHandler) error {
				return nil
			},
		}
		arguments.ExecutionResultsInclusionEstimator = &processMocks.InclusionEstimatorMock{
			DecideCalled: func(lastNotarised *common.LastExecutionResultForInclusion, pending []data.BaseExecutionResultHandler, currentHdrTsMs uint64) (allowed int) {
				return 0
			},
		}

		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		body := &block.Body{}

		header := &block.HeaderV3{
			PrevHash:         []byte("hash"),
			Nonce:            1,
			Round:            2,
			MiniBlockHeaders: []block.MiniBlockHeader{},
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
		}
		err = sp.VerifyBlockProposal(header, body, haveTime)
		require.Error(t, err)
		require.Equal(t, expectedErr, err)
	})

	t.Run("nonce gap from last exec result exceeds maximum allowed, should error", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		poolMock, ok := dataComponents.DataPool.(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)
		poolMock.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					return &block.HeaderV3{
						LastExecutionResult: &block.ExecutionResultInfo{
							ExecutionResult: &block.BaseExecutionResult{},
						},
					}, nil
				},
			}
		}
		currentBlockHeader := &block.HeaderV3{
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
			Nonce: 109,
		}
		_ = dataComponents.BlockChain.SetCurrentBlockHeaderAndRootHash(currentBlockHeader, []byte("root"))
		dataComponents.BlockChain.SetCurrentBlockHeaderHash([]byte("hash"))
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.ExecutionResultsVerifier = &processMocks.ExecutionResultsVerifierMock{
			VerifyHeaderExecutionResultsCalled: func(header data.HeaderHandler) error {
				return nil
			},
		}
		arguments.ExecutionResultsInclusionEstimator = &processMocks.InclusionEstimatorMock{
			DecideCalled: func(lastNotarised *common.LastExecutionResultForInclusion, pending []data.BaseExecutionResultHandler, currentHdrTsMs uint64) (allowed int) {
				return 0
			},
		}

		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		body := &block.Body{}

		header := &block.HeaderV3{
			PrevHash:         []byte("hash"),
			Nonce:            110,
			Round:            2,
			MiniBlockHeaders: []block.MiniBlockHeader{},
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{
					HeaderNonce: 5,
				},
			},
		}
		err = sp.VerifyBlockProposal(header, body, haveTime)
		require.ErrorIs(t, err, process.ErrNonceGapTooLarge)
		require.Contains(t, err.Error(), "from last execution")
		require.Contains(t, err.Error(), "gap of 105")
	})

	t.Run("should work", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		poolMock, ok := dataComponents.DataPool.(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)
		poolMock.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					return &block.HeaderV3{
						LastExecutionResult: &block.ExecutionResultInfo{
							ExecutionResult: &block.BaseExecutionResult{},
						},
					}, nil
				},
			}
		}
		currentBlockHeader := &block.HeaderV3{
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
		}
		_ = dataComponents.BlockChain.SetCurrentBlockHeaderAndRootHash(currentBlockHeader, []byte("root"))
		dataComponents.BlockChain.SetCurrentBlockHeaderHash([]byte("hash"))
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		computedOwnShardStuck := false
		blockTracker, ok := arguments.BlockTracker.(*mock.BlockTrackerMock)
		require.True(t, ok)
		blockTracker.ComputeOwnShardStuckCalled = func(_ data.BaseExecutionResultHandler, _ uint64) {
			computedOwnShardStuck = true
		}
		arguments.ExecutionResultsVerifier = &processMocks.ExecutionResultsVerifierMock{
			VerifyHeaderExecutionResultsCalled: func(header data.HeaderHandler) error {
				return nil
			},
		}
		arguments.ExecutionResultsInclusionEstimator = &processMocks.InclusionEstimatorMock{
			DecideCalled: func(lastNotarised *common.LastExecutionResultForInclusion, pending []data.BaseExecutionResultHandler, currentHdrTsMs uint64) (allowed int) {
				return 0
			},
		}

		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		body := &block.Body{}

		header := &block.HeaderV3{
			PrevHash:         []byte("hash"),
			Nonce:            1,
			Round:            2,
			MiniBlockHeaders: []block.MiniBlockHeader{},
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
		}
		err = sp.VerifyBlockProposal(header, body, haveTime)
		require.NoError(t, err)
		require.True(t, computedOwnShardStuck)
	})
}

func TestShardProcessor_CheckInclusionEstimationForExecutionResults(t *testing.T) {
	t.Parallel()

	t.Run("cannot get prev block last execution results should error", func(t *testing.T) {
		t.Parallel()

		arguments := CreateMockArguments(createComponentHolderMocks())
		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{}
		err := sp.CheckInclusionEstimationForExecutionResults(header)
		require.Equal(t, process.ErrNilHeaderHandler, err)
	})

	t.Run("invalid number of execution results", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		currentBlockHeader := &block.HeaderV2{
			Header: &block.Header{},
		}
		_ = dataComponents.BlockChain.SetCurrentBlockHeaderAndRootHash(currentBlockHeader, []byte("root"))
		dataComponents.BlockChain.SetCurrentBlockHeaderHash([]byte("hash"))
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		arguments.ExecutionResultsInclusionEstimator = &processMocks.InclusionEstimatorMock{
			DecideCalled: func(lastNotarised *common.LastExecutionResultForInclusion, pending []data.BaseExecutionResultHandler, currentHdrTsMs uint64) (allowed int) {
				return 1
			},
		}

		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{}
		err := sp.CheckInclusionEstimationForExecutionResults(header)
		require.Equal(t, process.ErrInvalidNumberOfExecutionResultsInHeader, err)
	})

	t.Run("should propagate the error in case of non canonical execution results", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		currentBlockHeader := &block.HeaderV2{
			Header: &block.Header{},
		}
		_ = dataComponents.BlockChain.SetCurrentBlockHeaderAndRootHash(currentBlockHeader, []byte("root"))
		dataComponents.BlockChain.SetCurrentBlockHeaderHash([]byte("hash"))
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{
			Nonce: 2,
			ExecutionResults: []*block.ExecutionResult{
				{
					BaseExecutionResult: &block.BaseExecutionResult{
						HeaderNonce: 2,
					},
				},
			},
		}

		err := sp.CheckInclusionEstimationForExecutionResults(header)
		require.Equal(t, process.ErrNonCanonicalExecutionResultIncluded, err)
	})

	t.Run("should work", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		currentBlockHeader := &block.HeaderV2{
			Header: &block.Header{},
		}
		_ = dataComponents.BlockChain.SetCurrentBlockHeaderAndRootHash(currentBlockHeader, []byte("root"))
		dataComponents.BlockChain.SetCurrentBlockHeaderHash([]byte("hash"))
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{}
		err := sp.CheckInclusionEstimationForExecutionResults(header)
		require.Equal(t, nil, err)
	})
}

func TestShardProcessor_CheckMetaHeadersValidityAndFinalityProposal(t *testing.T) {
	t.Parallel()

	t.Run("future epoch start meta header should error", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.BlockTracker = &mock.BlockTrackerMock{
			GetLastCrossNotarizedHeaderCalled: func(_ uint32) (data.HeaderHandler, []byte, error) {
				return &block.MetaBlockV3{}, nil, nil
			},
		}
		arguments.HeaderValidator = &processMocks.HeaderValidatorMock{
			IsHeaderConstructionValidCalled: func(_, _ data.HeaderHandler) error {
				require.Fail(t, "future epoch-start meta header reached construction validation")
				return nil
			},
		}
		dataPool, ok := dataComponents.Datapool().(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)
		dataPool.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(_ []byte) (data.HeaderHandler, error) {
					return &block.MetaBlockV3{
						Epoch: 8,
						EpochStart: block.EpochStart{
							LastFinalizedHeaders: []block.EpochStartShardData{{}},
						},
					}, nil
				},
			}
		}

		sp, err := blproc.NewShardProcessor(arguments)
		require.NoError(t, err)

		header := &block.HeaderV3{
			Epoch:           7,
			MetaBlockHashes: [][]byte{[]byte("future-epoch-start")},
		}
		err = sp.CheckMetaHeadersValidityAndFinalityProposal(header)
		require.ErrorContains(t, err, "future epoch start meta block")
	})

	t.Run("cannot get last notarized header should err", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		dataPool, ok := dataComponents.DataPool.(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)
		dataPool.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					return &block.HeaderV3{}, nil
				},
			}
		}

		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		arguments.BlockTracker = &mock.BlockTrackerMock{
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return nil, nil, expectedError
			},
		}

		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{}
		err := sp.CheckMetaHeadersValidityAndFinalityProposal(header)
		require.Equal(t, expectedError, err)
	})

	t.Run("contended unsettled meta header should error", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		coreComponents.EnableRoundsHandlerField = testscommon.NewEnableRoundsHandlerStub(common.SupernovaRoundFlag)
		coreComponents.EnableEpochsHandlerField = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledCalled: func(flag core.EnableEpochFlag) bool {
				return flag == common.SupernovaFlag
			},
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
				return flag == common.SupernovaFlag
			},
		}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		lastNotarizedMeta := &block.MetaBlockV3{Round: 1, Nonce: 1}
		arguments.BlockTracker = &mock.BlockTrackerMock{
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return lastNotarizedMeta, []byte("h"), nil
			},
			IsSettledCrossHeaderCalled: func(header data.HeaderHandler, headerHash []byte) bool {
				return false
			},
		}
		arguments.HeaderValidator = &processMocks.HeaderValidatorMock{
			IsHeaderConstructionValidCalled: func(currHdr, prevHdr data.HeaderHandler) error {
				require.Fail(t, "should not have been called for a contended unsettled header")
				return nil
			},
		}

		dataPool, ok := dataComponents.Datapool().(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)
		dataPool.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					// rounds 2-4 skipped after the last notarized meta header
					return &block.MetaBlockV3{Round: 5, Nonce: 2}, nil
				},
			}
		}

		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{
			MetaBlockHashes: [][]byte{[]byte("hh")},
		}
		err := sp.CheckMetaHeadersValidityAndFinalityProposal(header)
		require.ErrorContains(t, err, "included contended header not yet settled")
	})

	t.Run("pre-Supernova contended meta header is not subject to settlement", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		coreComponents.EnableRoundsHandlerField = testscommon.NewEnableRoundsHandlerStub(common.SupernovaRoundFlag)
		coreComponents.EnableEpochsHandlerField = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledCalled: func(flag core.EnableEpochFlag) bool {
				return flag == common.SupernovaFlag
			},
			IsFlagEnabledInEpochCalled: func(_ core.EnableEpochFlag, _ uint32) bool {
				return false
			},
		}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		lastNotarizedMeta := &block.MetaBlockV3{Round: 1, Nonce: 1}
		arguments.BlockTracker = &mock.BlockTrackerMock{
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return lastNotarizedMeta, []byte("h"), nil
			},
			IsSettledCrossHeaderCalled: func(header data.HeaderHandler, headerHash []byte) bool {
				require.Fail(t, "settlement must not be consulted for a pre-Supernova header")
				return false
			},
		}
		arguments.HeaderValidator = &processMocks.HeaderValidatorMock{
			IsHeaderConstructionValidCalled: func(currHdr, prevHdr data.HeaderHandler) error {
				return nil
			},
		}

		dataPool, ok := dataComponents.Datapool().(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)
		dataPool.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					// rounds 2-4 skipped after the last notarized meta header
					return &block.MetaBlockV3{Round: 5, Nonce: 2}, nil
				},
			}
		}

		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{
			MetaBlockHashes: [][]byte{[]byte("hh")},
		}
		err := sp.CheckMetaHeadersValidityAndFinalityProposal(header)
		require.Nil(t, err)
	})

	t.Run("own proof supersedes the contended unsettled gate", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		coreComponents.EnableRoundsHandlerField = testscommon.NewEnableRoundsHandlerStub(common.SupernovaRoundFlag)
		coreComponents.EnableEpochsHandlerField = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledCalled: func(flag core.EnableEpochFlag) bool {
				return flag == common.SupernovaFlag
			},
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
				return flag == common.SupernovaFlag
			},
		}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		lastNotarizedMeta := &block.MetaBlockV3{Round: 1, Nonce: 1}
		arguments.BlockTracker = &mock.BlockTrackerMock{
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return lastNotarizedMeta, []byte("h"), nil
			},
			IsSettledCrossHeaderCalled: func(header data.HeaderHandler, headerHash []byte) bool {
				return false
			},
		}
		arguments.HeaderValidator = &processMocks.HeaderValidatorMock{
			IsHeaderConstructionValidCalled: func(currHdr, prevHdr data.HeaderHandler) error {
				return nil
			},
		}

		dataPool, ok := dataComponents.Datapool().(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)
		dataPool.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					// rounds 2-4 skipped after the last notarized meta header
					return &block.MetaBlockV3{Round: 5, Nonce: 2}, nil
				},
			}
		}
		dataPool.ProofsCalled = func() retriever.ProofsPool {
			return &dataRetriever.ProofsPoolMock{
				HasProofCalled: func(_ uint32, _ []byte) bool { return true },
			}
		}

		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{
			MetaBlockHashes: [][]byte{[]byte("hh")},
		}
		err := sp.CheckMetaHeadersValidityAndFinalityProposal(header)
		require.Nil(t, err)
	})

	t.Run("dead referenced meta header should error", func(t *testing.T) {
		t.Parallel()

		referencedMetaHash := []byte("referencedMetaHash")
		foreignChildHash := []byte("foreignChildHash")
		foreignGrandChildHash := []byte("foreignGrandChildHash")
		foreignChild := &block.MetaBlockV3{Nonce: 3, Round: 4, PrevHash: []byte("foreignParentHash")}
		foreignGrandChild := &block.MetaBlockV3{Nonce: 4, Round: 5, PrevHash: foreignChildHash}

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		coreComponents.EnableRoundsHandlerField = testscommon.NewEnableRoundsHandlerStub(common.SupernovaRoundFlag)
		coreComponents.EnableEpochsHandlerField = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledCalled: func(flag core.EnableEpochFlag) bool {
				return flag == common.SupernovaFlag
			},
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
				return flag == common.SupernovaFlag
			},
		}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		lastNotarizedMeta := &block.MetaBlockV3{Round: 1, Nonce: 1}
		arguments.BlockTracker = &mock.BlockTrackerMock{
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return lastNotarizedMeta, []byte("h"), nil
			},
		}

		dataPool, ok := dataComponents.Datapool().(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)
		referencedMetaHeader := data.HeaderHandler(&block.MetaBlockV3{Round: 2, Nonce: 2})
		dataPool.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					return referencedMetaHeader, nil
				},
				GetHeaderByNonceAndShardIdCalled: func(hdrNonce uint64, shardID uint32) ([]data.HeaderHandler, [][]byte, error) {
					switch hdrNonce {
					case 3:
						return []data.HeaderHandler{foreignChild}, [][]byte{foreignChildHash}, nil
					case 4:
						return []data.HeaderHandler{foreignGrandChild}, [][]byte{foreignGrandChildHash}, nil
					}
					return nil, nil, expectedError
				},
			}
		}
		dataPool.ProofsCalled = func() retriever.ProofsPool {
			return &dataRetriever.ProofsPoolMock{
				// the dead branch evidence proofs are meta chain proofs; the shard block under
				// validation has no proof of its own yet, the consensus time regime
				HasProofCalled: func(shardID uint32, _ []byte) bool {
					return shardID == core.MetachainShardId
				},
			}
		}

		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{
			MetaBlockHashes: [][]byte{referencedMetaHash},
		}
		err := sp.CheckMetaHeadersValidityAndFinalityProposal(header)
		require.ErrorIs(t, err, blproc.ErrReferencedDeadMetaHeader)

		arguments.HeaderValidator = &processMocks.HeaderValidatorMock{
			IsHeaderConstructionValidCalled: func(currHdr, prevHdr data.HeaderHandler) error {
				return nil
			},
		}
		referencedMetaHeader = &block.MetaBlock{Round: 2, Nonce: 2}
		spLegacyMeta, _ := blproc.NewShardProcessor(arguments)
		require.NoError(t, spLegacyMeta.CheckMetaHeadersValidityAndFinalityProposal(header))

		// with its own proof pooled, the network verdict supersedes the local dead evidence
		referencedMetaHeader = &block.MetaBlockV3{Round: 2, Nonce: 2}
		dataPool.ProofsCalled = func() retriever.ProofsPool {
			return &dataRetriever.ProofsPoolMock{
				HasProofCalled: func(_ uint32, _ []byte) bool { return true },
			}
		}
		spProofed, _ := blproc.NewShardProcessor(arguments)
		err = spProofed.CheckMetaHeadersValidityAndFinalityProposal(header)
		require.Nil(t, err)
	})

	t.Run("pre Supernova keeps the dead gate disabled", func(t *testing.T) {
		t.Parallel()

		referencedMetaHash := []byte("referencedMetaHash")
		foreignChildHash := []byte("foreignChildHash")
		foreignGrandChildHash := []byte("foreignGrandChildHash")
		foreignChild := &block.MetaBlockV3{Nonce: 3, Round: 4, PrevHash: []byte("foreignParentHash")}
		foreignGrandChild := &block.MetaBlockV3{Nonce: 4, Round: 5, PrevHash: foreignChildHash}

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		coreComponents.EnableEpochsHandlerField = &enableEpochsHandlerMock.EnableEpochsHandlerStub{}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		lastNotarizedMeta := &block.MetaBlockV3{Round: 1, Nonce: 1}
		arguments.BlockTracker = &mock.BlockTrackerMock{
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return lastNotarizedMeta, []byte("h"), nil
			},
		}
		arguments.HeaderValidator = &processMocks.HeaderValidatorMock{
			IsHeaderConstructionValidCalled: func(currHdr, prevHdr data.HeaderHandler) error {
				return nil
			},
		}

		dataPool, ok := dataComponents.Datapool().(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)
		dataPool.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					return &block.MetaBlockV3{Round: 2, Nonce: 2}, nil
				},
				GetHeaderByNonceAndShardIdCalled: func(hdrNonce uint64, shardID uint32) ([]data.HeaderHandler, [][]byte, error) {
					switch hdrNonce {
					case 3:
						return []data.HeaderHandler{foreignChild}, [][]byte{foreignChildHash}, nil
					case 4:
						return []data.HeaderHandler{foreignGrandChild}, [][]byte{foreignGrandChildHash}, nil
					}
					return nil, nil, expectedError
				},
			}
		}
		dataPool.ProofsCalled = func() retriever.ProofsPool {
			return &dataRetriever.ProofsPoolMock{
				HasProofCalled: func(_ uint32, headerHash []byte) bool {
					return true
				},
			}
		}

		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{
			MetaBlockHashes: [][]byte{referencedMetaHash},
		}
		err := sp.CheckMetaHeadersValidityAndFinalityProposal(header)
		require.Nil(t, err)
	})

	t.Run("referenced meta header with a linked continuation passes the dead gate", func(t *testing.T) {
		t.Parallel()

		referencedMetaHash := []byte("referencedMetaHash")
		ownChildHash := []byte("ownChildHash")
		ownChild := &block.MetaBlockV3{Nonce: 3, Round: 3, PrevHash: referencedMetaHash}

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		coreComponents.EnableEpochsHandlerField = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledCalled: func(flag core.EnableEpochFlag) bool {
				return flag == common.SupernovaFlag
			},
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
				return flag == common.SupernovaFlag
			},
		}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		lastNotarizedMeta := &block.MetaBlockV3{Round: 1, Nonce: 1}
		arguments.BlockTracker = &mock.BlockTrackerMock{
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return lastNotarizedMeta, []byte("h"), nil
			},
		}
		arguments.HeaderValidator = &processMocks.HeaderValidatorMock{
			IsHeaderConstructionValidCalled: func(currHdr, prevHdr data.HeaderHandler) error {
				return nil
			},
		}

		dataPool, ok := dataComponents.Datapool().(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)
		dataPool.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					return &block.MetaBlockV3{Round: 2, Nonce: 2}, nil
				},
				GetHeaderByNonceAndShardIdCalled: func(hdrNonce uint64, shardID uint32) ([]data.HeaderHandler, [][]byte, error) {
					if hdrNonce == 3 {
						return []data.HeaderHandler{ownChild}, [][]byte{ownChildHash}, nil
					}
					return nil, nil, expectedError
				},
			}
		}
		dataPool.ProofsCalled = func() retriever.ProofsPool {
			return &dataRetriever.ProofsPoolMock{
				HasProofCalled: func(_ uint32, headerHash []byte) bool {
					return true
				},
			}
		}

		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{
			MetaBlockHashes: [][]byte{referencedMetaHash},
		}
		err := sp.CheckMetaHeadersValidityAndFinalityProposal(header)
		require.Nil(t, err)
	})

	t.Run("contended settled meta header should pass the gate", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		coreComponents.EnableRoundsHandlerField = testscommon.NewEnableRoundsHandlerStub(common.SupernovaRoundFlag)
		coreComponents.EnableEpochsHandlerField = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledCalled: func(flag core.EnableEpochFlag) bool {
				return flag == common.SupernovaFlag
			},
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
				return flag == common.SupernovaFlag
			},
		}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		lastNotarizedMeta := &block.MetaBlockV3{Round: 1, Nonce: 1}
		arguments.BlockTracker = &mock.BlockTrackerMock{
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return lastNotarizedMeta, []byte("h"), nil
			},
			IsSettledCrossHeaderCalled: func(header data.HeaderHandler, headerHash []byte) bool {
				return true
			},
		}
		arguments.HeaderValidator = &processMocks.HeaderValidatorMock{
			IsHeaderConstructionValidCalled: func(currHdr, prevHdr data.HeaderHandler) error {
				return nil
			},
		}

		dataPool, ok := dataComponents.Datapool().(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)
		dataPool.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					return &block.MetaBlockV3{Round: 5, Nonce: 2}, nil
				},
			}
		}
		dataPool.ProofsCalled = func() retriever.ProofsPool {
			return &dataRetriever.ProofsPoolMock{
				HasProofCalled: func(shardID uint32, headerHash []byte) bool {
					return true
				},
			}
		}

		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{
			MetaBlockHashes: [][]byte{[]byte("hh")},
		}
		err := sp.CheckMetaHeadersValidityAndFinalityProposal(header)
		require.Nil(t, err)
	})

	t.Run("non-contended meta header skips the settlement lookup", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		coreComponents.EnableRoundsHandlerField = testscommon.NewEnableRoundsHandlerStub(common.SupernovaRoundFlag)
		coreComponents.EnableEpochsHandlerField = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledCalled: func(flag core.EnableEpochFlag) bool {
				return flag == common.SupernovaFlag
			},
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
				return flag == common.SupernovaFlag
			},
		}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		lastNotarizedMeta := &block.MetaBlockV3{Round: 1, Nonce: 1}
		arguments.BlockTracker = &mock.BlockTrackerMock{
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return lastNotarizedMeta, []byte("h"), nil
			},
			IsSettledCrossHeaderCalled: func(header data.HeaderHandler, headerHash []byte) bool {
				require.Fail(t, "settlement must not be checked on the clean path")
				return false
			},
		}
		arguments.HeaderValidator = &processMocks.HeaderValidatorMock{
			IsHeaderConstructionValidCalled: func(currHdr, prevHdr data.HeaderHandler) error {
				return nil
			},
		}

		dataPool, ok := dataComponents.Datapool().(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)
		dataPool.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					return &block.MetaBlockV3{Round: 2, Nonce: 2}, nil
				},
			}
		}
		dataPool.ProofsCalled = func() retriever.ProofsPool {
			return &dataRetriever.ProofsPoolMock{
				HasProofCalled: func(shardID uint32, headerHash []byte) bool {
					return true
				},
			}
		}

		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{
			MetaBlockHashes: [][]byte{[]byte("hh")},
		}
		err := sp.CheckMetaHeadersValidityAndFinalityProposal(header)
		require.Nil(t, err)
	})

	t.Run("invalid header should error", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		metaHeader := &block.MetaBlockV3{}
		arguments.BlockTracker = &mock.BlockTrackerMock{
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return metaHeader, []byte("h"), nil
			},
		}
		arguments.HeaderValidator = &processMocks.HeaderValidatorMock{
			IsHeaderConstructionValidCalled: func(currHdr, prevHdr data.HeaderHandler) error {
				return expectedError
			},
		}

		dataPool, ok := dataComponents.Datapool().(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)

		dataPool.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					return &block.MetaBlockV3{}, nil
				},
			}
		}

		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{
			MetaBlockHashes: [][]byte{[]byte("hh")},
		}
		err := sp.CheckMetaHeadersValidityAndFinalityProposal(header)
		require.NotNil(t, err)
		require.ErrorContains(t, err, expectedError.Error())
	})

	t.Run("missing proof should error", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		coreComponents.EnableEpochsHandlerField = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
				return flag == common.AndromedaFlag
			},
		}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		metaHeader := &block.MetaBlockV3{}

		arguments.HeaderValidator = &processMocks.HeaderValidatorMock{
			IsHeaderConstructionValidCalled: func(currHdr, prevHdr data.HeaderHandler) error {
				return nil
			},
		}

		arguments.BlockTracker = &mock.BlockTrackerMock{
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return metaHeader, []byte("h"), nil
			},
		}

		dataPool, ok := dataComponents.Datapool().(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)

		dataPool.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					// non-zero nonce: a nonce-0 (genesis) referenced header would make
					// common.IsProofsFlagEnabledForHeader skip the proof requirement entirely
					return &block.MetaBlockV3{Nonce: 1}, nil
				},
			}
		}

		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{
			MetaBlockHashes: [][]byte{[]byte("hh")},
		}
		err := sp.CheckMetaHeadersValidityAndFinalityProposal(header)
		require.NotNil(t, err)
		require.ErrorContains(t, err, process.ErrHeaderNotFinal.Error())
	})

	t.Run("pre-flag referenced meta header needs no proof", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		coreComponents.EnableEpochsHandlerField = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(_ core.EnableEpochFlag, _ uint32) bool {
				return false
			},
		}
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		metaHeader := &block.MetaBlockV3{}

		arguments.HeaderValidator = &processMocks.HeaderValidatorMock{
			IsHeaderConstructionValidCalled: func(currHdr, prevHdr data.HeaderHandler) error {
				return nil
			},
		}

		arguments.BlockTracker = &mock.BlockTrackerMock{
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return metaHeader, []byte("h"), nil
			},
		}

		dataPool, ok := dataComponents.Datapool().(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)

		dataPool.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					// must implement data.MetaHeaderHandler: checkMetaBlockHashesOrder now
					// fetches this same hash through getHeaderFromHash -> GetMetaHeader
					return &block.MetaBlockV3{Nonce: 1}, nil
				},
			}
		}
		dataPool.ProofsCalled = func() retriever.ProofsPool {
			return &dataRetriever.ProofsPoolMock{
				HasProofCalled: func(_ uint32, _ []byte) bool {
					require.Fail(t, "proofs pool must not be consulted for a pre-flag header")
					return false
				},
			}
		}

		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{
			MetaBlockHashes: [][]byte{[]byte("hh")},
		}
		err := sp.CheckMetaHeadersValidityAndFinalityProposal(header)
		require.Nil(t, err)
	})

	t.Run("GetHeaderByHash error should propagate", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		metaHeader := &block.MetaBlockV3{}

		arguments.HeaderValidator = &processMocks.HeaderValidatorMock{
			IsHeaderConstructionValidCalled: func(currHdr, prevHdr data.HeaderHandler) error {
				return nil
			},
		}

		arguments.BlockTracker = &mock.BlockTrackerMock{
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return metaHeader, []byte("h"), nil
			},
		}

		dataPool, ok := dataComponents.Datapool().(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)

		expectedError := errors.New("expected error from GetHeaderByHash")
		numCalls := 0
		dataPool.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					numCalls++
					if numCalls == 1 {
						// first call comes from checkMetaBlockHashesOrder which should pass
						return &block.MetaBlockV3{}, nil
					}
					return nil, expectedError
				},
			}
		}
		dataPool.ProofsCalled = func() retriever.ProofsPool {
			return &dataRetriever.ProofsPoolMock{
				HasProofCalled: func(shardID uint32, headerHash []byte) bool {
					return true
				},
			}
		}

		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{
			MetaBlockHashes: [][]byte{[]byte("hh")},
		}
		err := sp.CheckMetaHeadersValidityAndFinalityProposal(header)
		require.Error(t, err)
		require.ErrorIs(t, err, expectedError)
	})

	t.Run("should work", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		metaHeader := &block.MetaBlockV3{}

		arguments.HeaderValidator = &processMocks.HeaderValidatorMock{
			IsHeaderConstructionValidCalled: func(currHdr, prevHdr data.HeaderHandler) error {
				return nil
			},
		}

		arguments.BlockTracker = &mock.BlockTrackerMock{
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return metaHeader, []byte("h"), nil
			},
		}

		dataPool, ok := dataComponents.Datapool().(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)

		dataPool.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					return &block.MetaBlockV3{}, nil
				},
			}
		}
		dataPool.ProofsCalled = func() retriever.ProofsPool {
			return &dataRetriever.ProofsPoolMock{
				HasProofCalled: func(shardID uint32, headerHash []byte) bool {
					return true
				},
			}
		}

		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{
			MetaBlockHashes: [][]byte{[]byte("hh")},
		}
		err := sp.CheckMetaHeadersValidityAndFinalityProposal(header)
		require.Nil(t, err)
	})
}

func checkCreateBlockProposalResult(
	t *testing.T,
	processor processorTest,
	header data.HeaderHandler,
	haveTime func() bool,
	expectedError error,
) {
	hdr, body, err := processor.CreateBlockProposal(header, haveTime)
	require.Equal(t, expectedError, err)
	require.Nil(t, hdr)
	require.Nil(t, body)
}

func TestShardBlockProposal_CreateAndVerifyProposal(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
	arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

	blkc, _ := blockchain.NewBlockChain(&statusHandlerMock.AppStatusHandlerStub{})
	_ = blkc.SetGenesisHeader(&block.Header{Nonce: 0})

	currentHeader := &block.HeaderV3{
		Nonce: 10,
		Round: 10,
		LastExecutionResult: &block.ExecutionResultInfo{
			NotarizedInRound: 10,
			ExecutionResult: &block.BaseExecutionResult{
				HeaderHash:  []byte("prevHeaderHash"),
				HeaderNonce: 9,
				HeaderRound: 9,
				RootHash:    []byte("prevRootHash"),
				GasUsed:     100000,
			},
		},
	}
	currentHeaderHash := []byte("currHdrHash")
	blkc.SetCurrentBlockHeaderHash(currentHeaderHash)
	err := blkc.SetCurrentBlockHeaderAndRootHash(currentHeader, []byte("currHdrRootHash"))
	require.Nil(t, err)
	dataComponents.DataPool = &dataRetriever.PoolsHolderStub{
		ProofsCalled: func() retriever.ProofsPool {
			return &dataRetriever.ProofsPoolMock{
				HasProofCalled: func(shardID uint32, headerHash []byte) bool {
					return true
				},
			}
		},
		HeadersCalled: func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					return &block.HeaderV3{
						LastExecutionResult: &block.ExecutionResultInfo{
							ExecutionResult: &block.BaseExecutionResult{},
						},
					}, nil
				},
			}
		},
		PostProcessTransactionsCalled: func() storage.Cacher {
			return &cache.CacherStub{}
		},
		ExecutedMiniBlocksCalled: func() storage.Cacher {
			return &cache.CacherStub{}
		},
		DirectSentTransactionsCalled: func() storage.Cacher {
			return cache.NewCacherStub()
		},
	}
	dataComponents.BlockChain = blkc

	executionResultsTracker, _ := executionTrack.NewExecutionResultsTracker(&stateMock.StateAccessesCollectorStub{})
	execManager, _ := executionManager.NewExecutionManager(executionManager.ArgsExecutionManager{
		BlocksCache:             &processMocks.BlocksCacheMock{},
		ExecutionResultsTracker: executionResultsTracker,
		BlockChain:              blkc,
		Headers:                 dataComponents.DataPool.Headers(),
		PostProcessTransactions: dataComponents.DataPool.PostProcessTransactions(),
		ExecutedMiniBlocks:      dataComponents.DataPool.ExecutedMiniBlocks(),
		StorageService:          dataComponents.StorageService(),
		Marshaller:              coreComponents.InternalMarshalizer(),
		ShardCoordinator:        bootstrapComponents.ShardCoordinator(),
	})
	execResultsVerifier, _ := blproc.NewExecutionResultsVerifier(dataComponents.BlockChain, execManager)

	arguments.ArgBaseProcessor.ExecutionManager = execManager
	arguments.ArgBaseProcessor.ExecutionResultsVerifier = execResultsVerifier

	shardProcessor, err := blproc.NewShardProcessor(arguments)
	require.Nil(t, err)

	t.Run("should work - without miniblocks and transactions", func(t *testing.T) {
		header := &block.HeaderV3{
			Round:    11,
			Nonce:    11,
			PrevHash: currentHeaderHash,
		}
		headerProposed, bodyProposed, err := shardProcessor.CreateBlockProposal(header, haveTimeTrue)
		require.Nil(t, err)
		require.NotNil(t, headerProposed)
		require.NotNil(t, bodyProposed)

		err = shardProcessor.VerifyBlockProposal(headerProposed, bodyProposed, func() time.Duration { return time.Second })
		require.Nil(t, err)
	})

	t.Run("nil proposed block should fail", func(t *testing.T) {
		headerProposed, bodyProposed, err := shardProcessor.CreateBlockProposal(nil, haveTimeTrue)
		require.Equal(t, process.ErrNilBlockHeader, err)
		require.Nil(t, headerProposed)
		require.Nil(t, bodyProposed)
	})

	t.Run("nil proposed body should fail", func(t *testing.T) {
		header := &block.HeaderV3{
			Round:    11,
			Nonce:    11,
			PrevHash: currentHeaderHash,
		}
		headerProposed, bodyProposed, err := shardProcessor.CreateBlockProposal(header, haveTimeTrue)
		require.Nil(t, err)
		require.NotNil(t, headerProposed)
		require.NotNil(t, bodyProposed)

		err = shardProcessor.VerifyBlockProposal(headerProposed, nil, func() time.Duration { return time.Second })
		require.Equal(t, process.ErrNilBlockBody, err)
	})
}

func TestShardBlockProposal_CreateAndVerifyProposal_WithTransactions(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
	arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

	blkc, _ := blockchain.NewBlockChain(&statusHandlerMock.AppStatusHandlerStub{})
	_ = blkc.SetGenesisHeader(&block.Header{Nonce: 0})

	currentHeader := &block.HeaderV3{
		Nonce: 10,
		Round: 10,
		LastExecutionResult: &block.ExecutionResultInfo{
			NotarizedInRound: 10,
			ExecutionResult: &block.BaseExecutionResult{
				HeaderHash:  []byte("prevHeaderHash"),
				HeaderNonce: 9,
				HeaderRound: 9,
				RootHash:    []byte("prevRootHash"),
				GasUsed:     100000,
			},
		},
	}
	currentHeaderHash := []byte("currHdrHash")
	blkc.SetCurrentBlockHeaderHash(currentHeaderHash)
	err := blkc.SetCurrentBlockHeaderAndRootHash(currentHeader, []byte("currHdrRootHash"))
	require.Nil(t, err)

	epochStartMetaHash := []byte("epochStartMetaHash")
	metaBlockHash1 := []byte("metaBlockHash1")
	metaBlock1 := &block.MetaBlockV3{
		Round: 10,
	}
	lastCommitedMetaHash := []byte("lastCommitedMeta")
	lastCommitedMeta := &block.MetaBlockV3{
		Round: 9,
		Nonce: 9,
	}
	lastCrossNotarizedMetaHdrHash := []byte("lastCrossNotarizedMetaHdrHash")
	lastCrossNotarizedMetaHdr := &block.MetaBlockV3{
		Round: 8,
		Nonce: 8,
	}

	providedMb := &block.MiniBlock{
		TxHashes: [][]byte{[]byte("tx_hash")},
	}

	headers := &mock.HeadersCacherStub{}
	headers.GetHeaderByHashCalled = func(hash []byte) (data.HeaderHandler, error) {
		if bytes.Equal(hash, epochStartMetaHash) {
			return &block.MetaBlockV3{}, nil
		}
		if bytes.Equal(hash, metaBlockHash1) {
			return metaBlock1, nil
		}
		if bytes.Equal(hash, lastCommitedMetaHash) {
			return lastCommitedMeta, nil
		}
		if bytes.Equal(hash, lastCrossNotarizedMetaHdrHash) {
			return lastCrossNotarizedMetaHdr, nil
		}

		return &block.HeaderV3{
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{},
			},
		}, nil
	}

	headers.AddHeader(epochStartMetaHash, &block.MetaBlockV3{})

	dataComponents.DataPool = &dataRetriever.PoolsHolderStub{
		ProofsCalled: func() retriever.ProofsPool {
			return &dataRetriever.ProofsPoolMock{
				HasProofCalled: func(shardID uint32, headerHash []byte) bool {
					return true
				},
			}
		},
		HeadersCalled: func() retriever.HeadersPool {
			return headers
		},
		TransactionsCalled: func() retriever.ShardedDataCacherNotifier {
			return &testscommon.ShardedDataStub{
				SearchFirstDataCalled: func(key []byte) (value interface{}, ok bool) {
					value = &transaction.Transaction{}
					ok = true
					return
				},
			}
		},
		PostProcessTransactionsCalled: func() storage.Cacher {
			return &cache.CacherStub{}
		},
		ExecutedMiniBlocksCalled: func() storage.Cacher {
			return &cache.CacherStub{}
		},
		DirectSentTransactionsCalled: func() storage.Cacher {
			return cache.NewCacherStub()
		},
	}
	dataComponents.BlockChain = blkc

	executionResultsTracker, _ := executionTrack.NewExecutionResultsTracker(&stateMock.StateAccessesCollectorStub{})
	execManager, _ := executionManager.NewExecutionManager(executionManager.ArgsExecutionManager{
		BlocksCache:             &processMocks.BlocksCacheMock{},
		ExecutionResultsTracker: executionResultsTracker,
		BlockChain:              blkc,
		Headers:                 dataComponents.DataPool.Headers(),
		PostProcessTransactions: dataComponents.DataPool.PostProcessTransactions(),
		ExecutedMiniBlocks:      dataComponents.DataPool.ExecutedMiniBlocks(),
		StorageService:          dataComponents.StorageService(),
		Marshaller:              coreComponents.InternalMarshalizer(),
		ShardCoordinator:        bootstrapComponents.ShardCoordinator(),
	})
	execResultsVerifier, _ := blproc.NewExecutionResultsVerifier(dataComponents.BlockChain, execManager)

	arguments.ArgBaseProcessor.ExecutionManager = execManager
	arguments.ArgBaseProcessor.ExecutionResultsVerifier = execResultsVerifier

	arguments.MissingDataResolver = &processMocks.MissingDataResolverMock{
		WaitForMissingDataCalled: func(timeout time.Duration) error {
			return nil
		},
	}

	arguments.BlockTracker = &mock.BlockTrackerMock{
		ComputeLongestMetaChainFromLastNotarizedCalled: func() ([]data.HeaderHandler, [][]byte, error) {
			return []data.HeaderHandler{&block.MetaBlockV3{
					ShardInfo: []block.ShardData{
						{
							ShardID: 1,
							ShardMiniBlockHeaders: []block.MiniBlockHeader{
								{
									SenderShardID:   1,
									ReceiverShardID: 0,
								},
							},
						},
					},
					MiniBlockHeaders: []block.MiniBlockHeader{
						{},
					},
				}},
				[][]byte{lastCommitedMetaHash},
				nil
		},
		GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
			return lastCrossNotarizedMetaHdr, lastCrossNotarizedMetaHdrHash, nil
		},
	}
	mbHash, _ := core.CalculateHash(arguments.CoreComponents.InternalMarshalizer(), arguments.CoreComponents.Hasher(), providedMb)
	arguments.TxCoordinator = &testscommon.TransactionCoordinatorMock{
		CreateMbsCrossShardDstMeCalled: func(header data.HeaderHandler, processedMiniBlocksInfo map[string]*processedMb.ProcessedMiniBlockInfo) ([]block.MiniblockAndHash, []block.MiniblockAndHash, uint32, bool, bool, error) {
			return []block.MiniblockAndHash{
				{
					Miniblock: providedMb,
					Hash:      mbHash,
				},
			}, nil, 0, true, false, nil
		},
	}

	shardProcessor, err := blproc.NewShardProcessor(arguments)
	require.Nil(t, err)

	argsHeaderValidator := blproc.ArgsHeaderValidator{
		Hasher:              coreComponents.Hasher(),
		Marshalizer:         coreComponents.InternalMarshalizer(),
		EnableEpochsHandler: coreComponents.EnableEpochsHandler(),
	}
	headerValidator, _ := blproc.NewHeaderValidator(argsHeaderValidator)
	shardProcessor.SetHeaderValidator(headerValidator)

	header := &block.HeaderV3{
		Round:           11,
		Nonce:           11,
		PrevHash:        currentHeaderHash,
		MetaBlockHashes: [][]byte{metaBlockHash1},
		LastExecutionResult: &block.ExecutionResultInfo{
			ExecutionResult: &block.BaseExecutionResult{},
		},
	}
	headerProposed, bodyProposed, err := shardProcessor.CreateBlockProposal(header, haveTimeTrue)
	require.Nil(t, err)
	require.NotNil(t, headerProposed)
	require.NotNil(t, bodyProposed)

	err = shardProcessor.VerifyBlockProposal(headerProposed, bodyProposed, func() time.Duration { return time.Second })
	require.Nil(t, err)
}

func TestShardProcessor_VerifyGasLimit(t *testing.T) {
	t.Parallel()

	t.Run("splitTransactionsForHeader fails due to invalid mini blocks", func(t *testing.T) {
		t.Parallel()

		outgoingMbh, outgoingMb, incomingMbh, _ := createMiniBlocks()
		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		dataPool := adaptDataPoolForVerifyGas(dataComponents.DataPool)
		dataComponents.DataPool = dataPool
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		sp, err := blproc.NewShardProcessor(arguments)
		require.NoError(t, err)

		err = sp.VerifyGasLimit(createHeaderFromMBs(outgoingMbh, incomingMbh), block.MiniBlockSlice{outgoingMb}, false) // less mbs in slice
		require.Error(t, err)
	})
	t.Run("getTransactionsForMiniBlock fails due to error on GetTransactionHandlerFromPool", func(t *testing.T) {
		t.Parallel()

		outgoingMbh, outgoingMb, incomingMbh, incomingMb := createMiniBlocks()
		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		dataPool := adaptDataPoolForVerifyGas(dataComponents.DataPool)
		dataPool.TransactionsCalled = func() retriever.ShardedDataCacherNotifier {
			return &testscommon.ShardedDataStub{
				SearchFirstDataCalled: func(key []byte) (value interface{}, ok bool) {
					return nil, false
				},
			}
		}
		dataComponents.DataPool = dataPool
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		sp, err := blproc.NewShardProcessor(arguments)
		require.NoError(t, err)

		err = sp.VerifyGasLimit(createHeaderFromMBs(outgoingMbh, incomingMbh), block.MiniBlockSlice{outgoingMb, incomingMb}, false)
		require.Error(t, err)
	})
	t.Run("AddIncomingMiniBlocks error", func(t *testing.T) {
		t.Parallel()

		outgoingMbh, outgoingMb, incomingMbh, incomingMb := createMiniBlocks()
		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		dataPool := adaptDataPoolForVerifyGas(dataComponents.DataPool)
		dataComponents.DataPool = dataPool
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.GasComputation = &testscommon.GasComputationMock{
			AddIncomingMiniBlocksCalled: func(miniBlocks []data.MiniBlockHeaderHandler, transactions map[string][]data.TransactionHandler) (int, int, error) {
				return 0, 0, expectedError
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.NoError(t, err)

		err = sp.VerifyGasLimit(createHeaderFromMBs(outgoingMbh, incomingMbh), block.MiniBlockSlice{outgoingMb, incomingMb}, false)
		require.Equal(t, expectedError, err)
	})
	t.Run("AddOutgoingTransactions error", func(t *testing.T) {
		t.Parallel()

		outgoingMbh, outgoingMb, incomingMbh, incomingMb := createMiniBlocks()
		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		dataPool := adaptDataPoolForVerifyGas(dataComponents.DataPool)
		dataComponents.DataPool = dataPool
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.GasComputation = &testscommon.GasComputationMock{
			AddIncomingMiniBlocksCalled: func(miniBlocks []data.MiniBlockHeaderHandler, transactions map[string][]data.TransactionHandler) (int, int, error) {
				return len(miniBlocks), 0, nil
			},
			AddOutgoingTransactionsCalled: func(txHashes [][]byte, transactions []data.TransactionHandler, epoch uint32, isProposer bool) ([][]byte, []data.MiniBlockHeaderHandler, error) {
				require.Equal(t, uint32(17), epoch)
				require.False(t, isProposer)
				return nil, nil, expectedError
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.NoError(t, err)

		header := createHeaderFromMBs(outgoingMbh, incomingMbh)
		require.NoError(t, header.SetEpoch(17))
		err = sp.VerifyGasLimit(header, block.MiniBlockSlice{outgoingMb, incomingMb}, false)
		require.Equal(t, expectedError, err)
	})
	t.Run("AddOutgoingTransactions results in limit exceeded", func(t *testing.T) {
		t.Parallel()

		outgoingMbh, outgoingMb, incomingMbh, incomingMb := createMiniBlocks()
		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		dataPool := adaptDataPoolForVerifyGas(dataComponents.DataPool)
		dataComponents.DataPool = dataPool
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.GasComputation = &testscommon.GasComputationMock{
			AddIncomingMiniBlocksCalled: func(miniBlocks []data.MiniBlockHeaderHandler, transactions map[string][]data.TransactionHandler) (int, int, error) {
				return len(miniBlocks), 0, nil
			},
			AddOutgoingTransactionsCalled: func(txHashes [][]byte, transactions []data.TransactionHandler, epoch uint32, isProposer bool) ([][]byte, []data.MiniBlockHeaderHandler, error) {
				return txHashes[:len(txHashes)-1], nil, nil // one tx over the limit
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.NoError(t, err)

		err = sp.VerifyGasLimit(createHeaderFromMBs(outgoingMbh, incomingMbh), block.MiniBlockSlice{outgoingMb, incomingMb}, false)
		require.ErrorIs(t, err, process.ErrInvalidMaxGasLimitPerMiniBlock)
		require.Contains(t, err.Error(), "outgoing transactions exceeded")
	})
	t.Run("AddOutgoingTransactions adds extra pending mini blocks on AddOutgoingTransactions", func(t *testing.T) {
		t.Parallel()

		outgoingMbh, outgoingMb, incomingMbh, incomingMb := createMiniBlocks()
		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		dataPool := adaptDataPoolForVerifyGas(dataComponents.DataPool)
		dataComponents.DataPool = dataPool
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.GasComputation = &testscommon.GasComputationMock{
			AddIncomingMiniBlocksCalled: func(miniBlocks []data.MiniBlockHeaderHandler, transactions map[string][]data.TransactionHandler) (int, int, error) {
				return len(miniBlocks), 0, nil // no pending mini blocks left
			},
			AddOutgoingTransactionsCalled: func(txHashes [][]byte, transactions []data.TransactionHandler, epoch uint32, isProposer bool) ([][]byte, []data.MiniBlockHeaderHandler, error) {
				return txHashes, []data.MiniBlockHeaderHandler{&block.MiniBlockHeader{}}, nil // one pending mini block added
			},
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.NoError(t, err)

		err = sp.VerifyGasLimit(createHeaderFromMBs(outgoingMbh, incomingMbh), block.MiniBlockSlice{outgoingMb, incomingMb}, false)
		require.ErrorIs(t, err, process.ErrInvalidMaxGasLimitPerMiniBlock)
		require.Contains(t, err.Error(), "incoming mini blocks exceeded the limit")
	})
	t.Run("own shard stuck rejects incoming mini blocks before gas accounting", func(t *testing.T) {
		t.Parallel()

		_, _, incomingMbh, incomingMb := createMiniBlocks()
		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		dataComponents.DataPool = adaptDataPoolForVerifyGas(dataComponents.DataPool)
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.BlockTracker = &mock.BlockTrackerMock{
			IsOwnShardStuckCalled: func() bool {
				return true
			},
		}
		gasAccountingCalled := false
		arguments.GasComputation = &testscommon.GasComputationMock{
			ResetCalled: func() {
				gasAccountingCalled = true
			},
			AddIncomingMiniBlocksCalled: func(_ []data.MiniBlockHeaderHandler, _ map[string][]data.TransactionHandler) (int, int, error) {
				gasAccountingCalled = true
				return 0, 0, nil
			},
		}

		sp, err := blproc.NewShardProcessor(arguments)
		require.NoError(t, err)

		err = sp.VerifyGasLimit(createHeaderFromMBs(incomingMbh), block.MiniBlockSlice{incomingMb}, false)
		require.ErrorIs(t, err, process.ErrInvalidMaxGasLimitPerMiniBlock)
		require.False(t, gasAccountingCalled)
	})
	t.Run("own shard stuck rejects outgoing transactions before gas accounting", func(t *testing.T) {
		t.Parallel()

		outgoingMbh, outgoingMb, _, _ := createMiniBlocks()
		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		dataComponents.DataPool = adaptDataPoolForVerifyGas(dataComponents.DataPool)
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.BlockTracker = &mock.BlockTrackerMock{
			IsOwnShardStuckCalled: func() bool {
				return true
			},
		}
		gasAccountingCalled := false
		arguments.GasComputation = &testscommon.GasComputationMock{
			ResetCalled: func() {
				gasAccountingCalled = true
			},
			AddOutgoingTransactionsCalled: func(_ [][]byte, _ []data.TransactionHandler, _ uint32, _ bool) ([][]byte, []data.MiniBlockHeaderHandler, error) {
				gasAccountingCalled = true
				return nil, nil, nil
			},
		}

		sp, err := blproc.NewShardProcessor(arguments)
		require.NoError(t, err)

		err = sp.VerifyGasLimit(createHeaderFromMBs(outgoingMbh), block.MiniBlockSlice{outgoingMb}, false)
		require.ErrorIs(t, err, process.ErrInvalidMaxGasLimitPerMiniBlock)
		require.False(t, gasAccountingCalled)
	})
	t.Run("should work", func(t *testing.T) {
		t.Parallel()

		outgoingMbh, outgoingMb, incomingMbh, incomingMb := createMiniBlocks()
		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		dataPool := adaptDataPoolForVerifyGas(dataComponents.DataPool)
		dataComponents.DataPool = dataPool
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		sp, err := blproc.NewShardProcessor(arguments)
		require.NoError(t, err)

		header := createHeaderFromMBs(outgoingMbh, incomingMbh)
		headerV3, ok := header.(*block.HeaderV3)
		require.True(t, ok)
		headerV3.LastExecutionResult = &block.ExecutionResultInfo{
			ExecutionResult: &block.BaseExecutionResult{},
		}
		err = sp.VerifyGasLimit(headerV3, block.MiniBlockSlice{outgoingMb, incomingMb}, false)
		require.NoError(t, err)
	})
}

func TestShardProcessor_SelectOutgoingTransactions_ShardIsStuck(t *testing.T) {
	t.Parallel()

	t.Run("should skip selection when global stuck", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.BlockTracker = &mock.BlockTrackerMock{
			ShouldSkipMiniBlocksCreationFromSelfCalled: func() bool {
				return true
			},
		}
		arguments.TxCoordinator = &testscommon.TransactionCoordinatorMock{
			SelectOutgoingTransactionsCalled: func(nonce uint64, _ uint32, _ func() bool) ([][]byte, []data.MiniBlockHeaderHandler) {
				require.Fail(t, "should not be called when global stuck")
				return nil, nil
			},
		}

		sp, err := blproc.NewShardProcessor(arguments)
		require.NoError(t, err)

		outgoingTxHashes, pendingIncomingMiniBlocksAdded := sp.SelectOutgoingTransactions(1, haveTimeTrue)
		require.Empty(t, outgoingTxHashes)
		require.Empty(t, pendingIncomingMiniBlocksAdded)
	})

	t.Run("should skip selection when meta stuck", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.BlockTracker = &mock.BlockTrackerMock{
			ShouldSkipMiniBlocksCreationFromSelfCalled: func() bool {
				return false
			},
			IsShardStuckCalled: func(shardId uint32) bool {
				return shardId == core.MetachainShardId
			},
		}
		arguments.TxCoordinator = &testscommon.TransactionCoordinatorMock{
			SelectOutgoingTransactionsCalled: func(nonce uint64, _ uint32, _ func() bool) ([][]byte, []data.MiniBlockHeaderHandler) {
				require.Fail(t, "should not be called when meta stuck")
				return nil, nil
			},
		}

		sp, err := blproc.NewShardProcessor(arguments)
		require.NoError(t, err)

		outgoingTxHashes, pendingIncomingMiniBlocksAdded := sp.SelectOutgoingTransactions(1, haveTimeTrue)
		require.Empty(t, outgoingTxHashes)
		require.Empty(t, pendingIncomingMiniBlocksAdded)
	})

	t.Run("should select outgoing transactions when not stuck", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.BlockTracker = &mock.BlockTrackerMock{
			ShouldSkipMiniBlocksCreationFromSelfCalled: func() bool {
				return false
			},
		}
		providedTxHashes := [][]byte{[]byte("tx_hash")}
		providedPendingMbs := []data.MiniBlockHeaderHandler{&block.MiniBlockHeader{Hash: []byte("pending_mb")}}
		wasCalled := false
		arguments.TxCoordinator = &testscommon.TransactionCoordinatorMock{
			SelectOutgoingTransactionsCalled: func(nonce uint64, _ uint32, _ func() bool) ([][]byte, []data.MiniBlockHeaderHandler) {
				wasCalled = true
				return providedTxHashes, providedPendingMbs
			},
		}

		sp, err := blproc.NewShardProcessor(arguments)
		require.NoError(t, err)

		outgoingTxHashes, pendingIncomingMiniBlocksAdded := sp.SelectOutgoingTransactions(1, haveTimeTrue)
		require.True(t, wasCalled)
		require.Equal(t, providedTxHashes, outgoingTxHashes)
		require.Equal(t, providedPendingMbs, pendingIncomingMiniBlocksAdded)
	})
}

func adaptDataPoolForVerifyGas(
	initialPool retriever.PoolsHolder,
) *dataRetriever.PoolsHolderStub {
	headers := initialPool.Headers()
	proofs := initialPool.Proofs()
	postProcessTxs := initialPool.PostProcessTransactions()
	executedMbs := initialPool.ExecutedMiniBlocks()
	dsTxs := initialPool.DirectSentTransactions()
	return &dataRetriever.PoolsHolderStub{
		HeadersCalled: func() retriever.HeadersPool {
			return headers
		},
		ProofsCalled: func() retriever.ProofsPool {
			return proofs
		},
		TransactionsCalled: func() retriever.ShardedDataCacherNotifier {
			return &testscommon.ShardedDataStub{
				SearchFirstDataCalled: func(key []byte) (value interface{}, ok bool) {
					value = &transaction.Transaction{}
					ok = true
					return
				},
			}
		},
		PostProcessTransactionsCalled: func() storage.Cacher {
			return postProcessTxs
		},
		ExecutedMiniBlocksCalled: func() storage.Cacher {
			return executedMbs
		},
		DirectSentTransactionsCalled: func() storage.Cacher {
			return dsTxs
		},
	}
}

func createHeaderFromMBs(mbs ...block.MiniBlockHeader) data.ShardHeaderHandler {
	return &block.HeaderV3{MiniBlockHeaders: mbs}
}

func createMiniBlocks() (
	outgoingMbh block.MiniBlockHeader,
	outgoingMb *block.MiniBlock,
	incomingMbh block.MiniBlockHeader,
	incomingMb *block.MiniBlock,
) {
	outgoingMbh, outgoingMb = createMiniBlock("outgoingMBHash", 0, 0)
	incomingMbh, incomingMb = createMiniBlock("incomingMBHash", 1, 0)
	return
}

func createMiniBlock(hash string, srcShard uint32, dstShard uint32) (block.MiniBlockHeader, *block.MiniBlock) {
	mbh := block.MiniBlockHeader{
		Hash:            []byte(hash),
		SenderShardID:   srcShard,
		ReceiverShardID: dstShard,
	}
	mb := &block.MiniBlock{
		TxHashes: [][]byte{
			[]byte("txHash"),
		},
		SenderShardID:   srcShard,
		ReceiverShardID: dstShard,
	}
	return mbh, mb
}

func TestShardProcessor_ProcessBlockProposal(t *testing.T) {
	t.Parallel()

	arguments := CreateMockArguments(createComponentHolderMocks())
	headerHash := []byte("headerHash")
	t.Run("nil header should error", func(t *testing.T) {
		t.Parallel()

		sp, _ := blproc.NewShardProcessor(arguments)
		body := &block.Body{}
		_, err := sp.ProcessBlockProposal(context.Background(), nil, headerHash, body)

		require.Equal(t, process.ErrNilBlockHeader, err)
	})
	t.Run("nil body should error", func(t *testing.T) {
		t.Parallel()

		sp, _ := blproc.NewShardProcessor(arguments)
		header := &block.HeaderV3{}
		_, err := sp.ProcessBlockProposal(context.Background(), header, headerHash, nil)

		require.Equal(t, process.ErrNilBlockBody, err)
	})
	t.Run("not headerV3 should error", func(t *testing.T) {
		t.Parallel()

		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.Header{} // wrong type
		body := &block.Body{}
		_, err := sp.ProcessBlockProposal(context.Background(), header, headerHash, body)

		require.Equal(t, process.ErrInvalidHeader, err)
	})
	t.Run("wrong header type (meta) should error", func(t *testing.T) {
		t.Parallel()

		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.MetaBlockV3{} // wrong type
		body := &block.Body{}
		_, err := sp.ProcessBlockProposal(context.Background(), header, headerHash, body)

		require.Equal(t, process.ErrWrongTypeAssertion, err)
	})
	t.Run("wrong body type should error", func(t *testing.T) {
		t.Parallel()

		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{}
		body := &wrongBody{} // wrong type
		_, err := sp.ProcessBlockProposal(context.Background(), header, headerHash, body)

		require.Equal(t, process.ErrWrongTypeAssertion, err)
	})
	t.Run("createBlockStarted fails should error", func(t *testing.T) {
		t.Parallel()

		args := CreateMockArguments(createComponentHolderMocks())
		args.TxCoordinator = &testscommon.TransactionCoordinatorMock{
			AddIntermediateTransactionsCalled: func(mapSCRs map[block.Type][]data.TransactionHandler, key []byte) error {
				return expectedErr
			},
		}
		sp, _ := blproc.NewShardProcessor(args)

		header := &block.HeaderV3{
			Nonce: 1,
		}
		body := &block.Body{}
		_, err := sp.ProcessBlockProposal(context.Background(), header, headerHash, body)

		require.Equal(t, expectedErr, err)
	})
	t.Run("IsDataPreparedForProcessing fails should error", func(t *testing.T) {
		t.Parallel()

		args := CreateMockArguments(createComponentHolderMocks())
		args.TxCoordinator = &testscommon.TransactionCoordinatorMock{
			IsDataPreparedForProcessingCalled: func(haveTime func() time.Duration) error {
				return expectedErr
			},
		}
		sp, _ := blproc.NewShardProcessor(args)

		header := &block.HeaderV3{
			Nonce: 1,
		}
		body := &block.Body{}
		_, err := sp.ProcessBlockProposal(context.Background(), header, headerHash, body)

		require.Equal(t, expectedErr, err)
	})
	t.Run("checkEpochStartInfoAvailableIfNeeded fails should error", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		args := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		args.EpochStartTrigger = &mock.EpochStartTriggerStub{
			MetaEpochCalled: func() uint32 {
				return 5
			},
			IsEpochStartCalled: func() bool {
				return false
			},
		}
		dataComponents.DataPool = &dataRetriever.PoolsHolderStub{
			ProofsCalled: func() retriever.ProofsPool {
				return &dataRetriever.ProofsPoolMock{}
			},
			HeadersCalled: func() retriever.HeadersPool {
				return &pool.HeadersPoolStub{
					GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
						return nil, expectedErr
					},
				}
			},
			DirectSentTransactionsCalled: func() storage.Cacher {
				return cache.NewCacherStub()
			},
		}
		sp, _ := blproc.NewShardProcessor(args)

		header := &block.HeaderV3{
			Nonce:              1,
			Epoch:              10,
			EpochStartMetaHash: []byte("epochStartHash"),
		}
		body := &block.Body{}
		_, err := sp.ProcessBlockProposal(context.Background(), header, headerHash, body)

		require.Error(t, err)
		require.ErrorIs(t, err, process.ErrEpochStartInfoNotAvailable)
	})
	t.Run("WaitForHeadersIfNeeded fails should error", func(t *testing.T) {
		t.Parallel()

		args := CreateMockArguments(createComponentHolderMocks())
		args.HeadersForBlock = &testscommon.HeadersForBlockMock{
			WaitForHeadersIfNeededCalled: func(haveTime func() time.Duration) error {
				return expectedErr
			},
		}
		sp, _ := blproc.NewShardProcessor(args)

		header := &block.HeaderV3{
			Nonce: 1,
		}
		body := &block.Body{}
		_, err := sp.ProcessBlockProposal(context.Background(), header, headerHash, body)
		require.Equal(t, expectedErr, err)
	})
	t.Run("WaitForHeadersIfNeeded fails should error", func(t *testing.T) {
		t.Parallel()

		args := CreateMockArguments(createComponentHolderMocks())
		args.BlockChainHook = &testscommon.BlockChainHookStub{
			SetCurrentHeaderCalled: func(hdr data.HeaderHandler) error {
				return expectedErr
			},
		}
		sp, _ := blproc.NewShardProcessor(args)

		header := &block.HeaderV3{
			Nonce: 1,
		}
		body := &block.Body{}
		_, err := sp.ProcessBlockProposal(context.Background(), header, headerHash, body)
		require.Equal(t, expectedErr, err)
	})
	t.Run("ProcessBlockTransaction fails should error", func(t *testing.T) {
		t.Parallel()

		args := CreateMockArguments(createComponentHolderMocks())
		wasRemoveAtNonceAndHigherCalled := false
		args.ExecutionManager = &processMocks.ExecutionManagerMock{
			RemoveAtNonceAndHigherCalled: func(nonce uint64) error {
				wasRemoveAtNonceAndHigherCalled = true
				return nil
			},
		}
		args.TxCoordinator = &testscommon.TransactionCoordinatorMock{
			ProcessBlockTransactionCalled: func(header data.HeaderHandler, body *block.Body, haveTime func() time.Duration) error {
				return expectedErr
			},
		}
		sp, _ := blproc.NewShardProcessor(args)

		header := &block.HeaderV3{
			Nonce: 1,
		}
		body := &block.Body{}
		_, err := sp.ProcessBlockProposal(context.Background(), header, headerHash, body)
		require.Equal(t, expectedErr, err)
		require.False(t, wasRemoveAtNonceAndHigherCalled)
	})
	t.Run("transaction execution is not bounded by the block budget, only by cancellation", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(context.Background())
		args := CreateMockArguments(createComponentHolderMocks())
		args.TxCoordinator = &testscommon.TransactionCoordinatorMock{
			ProcessBlockTransactionCalled: func(header data.HeaderHandler, body *block.Body, haveTime func() time.Duration) error {
				if haveTime() < time.Hour {
					return expectedErr
				}
				cancel()
				if haveTime() >= 0 {
					return expectedErr
				}
				return context.Canceled
			},
		}
		sp, _ := blproc.NewShardProcessor(args)

		header := &block.HeaderV3{
			Nonce: 1,
		}
		_, err := sp.ProcessBlockProposal(ctx, header, headerHash, &block.Body{})
		require.Equal(t, context.Canceled, err)
	})
	t.Run("VerifyCreatedBlockTransactions fails should error", func(t *testing.T) {
		t.Parallel()

		args := CreateMockArguments(createComponentHolderMocks())
		args.TxCoordinator = &testscommon.TransactionCoordinatorMock{
			VerifyCreatedBlockTransactionsCalled: func(hdr data.HeaderHandler, body *block.Body) error {
				return expectedErr
			},
		}
		sp, _ := blproc.NewShardProcessor(args)

		header := &block.HeaderV3{
			Nonce: 1,
		}
		body := &block.Body{}
		_, err := sp.ProcessBlockProposal(context.Background(), header, headerHash, body)
		require.Equal(t, expectedErr, err)
	})
	t.Run("collectExecutionResults fails should error", func(t *testing.T) {
		t.Parallel()

		args := CreateMockArguments(createComponentHolderMocks())
		args.TxCoordinator = &testscommon.TransactionCoordinatorMock{
			CreateReceiptsHashCalled: func() ([]byte, error) {
				return nil, expectedErr
			},
		}
		sp, _ := blproc.NewShardProcessor(args)

		header := &block.HeaderV3{
			Nonce: 1,
		}
		body := &block.Body{}
		_, err := sp.ProcessBlockProposal(context.Background(), header, headerHash, body)
		require.Equal(t, expectedErr, err)
	})
	t.Run("HandleProcessErrorCutoff fails should error", func(t *testing.T) {
		t.Parallel()

		args := CreateMockArguments(createComponentHolderMocks())
		args.BlockProcessingCutoffHandler = &testscommon.BlockProcessingCutoffStub{
			HandleProcessErrorCutoffCalled: func(header data.HeaderHandler) error {
				return expectedErr
			},
		}
		sp, _ := blproc.NewShardProcessor(args)

		header := &block.HeaderV3{
			Nonce: 1,
		}
		body := &block.Body{}
		_, err := sp.ProcessBlockProposal(context.Background(), header, headerHash, body)
		require.Equal(t, expectedErr, err)
	})
	t.Run("commit state is not called by ProcessBlockProposal", func(t *testing.T) {
		t.Parallel()

		commitCalled := false

		args := CreateMockArguments(createComponentHolderMocks())
		args.AccountsDB = map[state.AccountsDbIdentifier]state.AccountsAdapter{
			state.UserAccountsState: &stateMock.AccountsStub{
				CommitCalled: func() ([]byte, error) {
					commitCalled = true
					return []byte("stateRoot"), nil
				},
				RootHashCalled: func() ([]byte, error) {
					return nil, nil
				},
				RecreateTrieIfNeededCalled: func(options common.RootHashHolder) error {
					return nil
				},
			},
		}

		sp, _ := blproc.NewShardProcessor(args)

		header := &block.HeaderV3{
			Nonce: 1,
		}
		body := &block.Body{}
		_, err := sp.ProcessBlockProposal(context.Background(), header, headerHash, body)
		require.Nil(t, err)
		require.False(t, commitCalled)

		err = sp.CommitBlockProposalState(header, []byte("header hash"))
		require.Nil(t, err)
		require.True(t, commitCalled)
	})
	t.Run("should work, no transactions", func(t *testing.T) {
		t.Parallel()

		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{
			Nonce: 1,
		}
		body := &block.Body{}
		_, err := sp.ProcessBlockProposal(context.Background(), header, headerHash, body)

		require.Nil(t, err)
	})
}

func TestShardProcessor_ShouldEpochStartInfoBeAvailable(t *testing.T) {
	t.Parallel()

	t.Run("no epoch start meta hash should return false", func(t *testing.T) {
		t.Parallel()

		arguments := CreateMockArguments(createComponentHolderMocks())
		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{}
		result := sp.ShouldEpochStartInfoBeAvailable(header)
		require.False(t, result)
	})

	t.Run("epoch start triggered should return false", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.EpochStartTrigger = &mock.EpochStartTriggerStub{
			IsEpochStartCalled: func() bool {
				return true
			},
		}
		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{}
		_ = header.SetEpochStartMetaHash([]byte("hash"))
		result := sp.ShouldEpochStartInfoBeAvailable(header)
		require.False(t, result)
	})

	t.Run("epoch less than or equal to meta epoch should return false", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.EpochStartTrigger = &mock.EpochStartTriggerStub{
			IsEpochStartCalled: func() bool {
				return false
			},
			MetaEpochCalled: func() uint32 {
				return 5
			},
		}
		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{}
		_ = header.SetEpochStartMetaHash([]byte("hash"))
		_ = header.SetEpoch(5) // equal
		result := sp.ShouldEpochStartInfoBeAvailable(header)
		require.False(t, result)

		_ = header.SetEpoch(4) // less than
		result = sp.ShouldEpochStartInfoBeAvailable(header)
		require.False(t, result)
	})

	t.Run("should return true when all conditions met", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.EpochStartTrigger = &mock.EpochStartTriggerStub{
			IsEpochStartCalled: func() bool {
				return false
			},
			MetaEpochCalled: func() uint32 {
				return 5
			},
		}
		sp, _ := blproc.NewShardProcessor(arguments)

		header := &block.HeaderV3{}
		_ = header.SetEpochStartMetaHash([]byte("hash"))
		_ = header.SetEpoch(10)
		result := sp.ShouldEpochStartInfoBeAvailable(header)
		require.True(t, result)
	})
}

func TestShardProcessor_GetCrossShardIncomingMiniBlocksFromBody(t *testing.T) {
	t.Parallel()

	t.Run("empty body should return empty", func(t *testing.T) {
		t.Parallel()

		arguments := CreateMockArguments(createComponentHolderMocks())
		sp, _ := blproc.NewShardProcessor(arguments)

		body := &block.Body{}
		result := sp.GetCrossShardIncomingMiniBlocksFromBody(body)
		require.Empty(t, result)
	})

	t.Run("should filter only cross shard incoming miniblocks", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		// Using default OneShardCoordinator from createComponentHolderMocks
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		sp, _ := blproc.NewShardProcessor(arguments)

		// Test with different shard IDs - one matching self shard, others cross-shard
		// Default coordinator has selfId = 0
		body := &block.Body{
			MiniBlocks: []*block.MiniBlock{
				{
					SenderShardID:   0,
					ReceiverShardID: 0,
					TxHashes:        [][]byte{[]byte("tx1")},
				},
				{
					SenderShardID:   1,
					ReceiverShardID: 0,
					TxHashes:        [][]byte{[]byte("tx2")},
				},
				{
					SenderShardID:   0,
					ReceiverShardID: 1,
					TxHashes:        [][]byte{[]byte("tx3")},
				},
				{
					SenderShardID:   2,
					ReceiverShardID: 0,
					TxHashes:        [][]byte{[]byte("tx4")},
				},
			},
		}
		result := sp.GetCrossShardIncomingMiniBlocksFromBody(body)
		// Should include miniblocks from shard 1 and 2 going to shard 0
		require.Len(t, result, 2)
		require.Equal(t, uint32(1), result[0].SenderShardID)
		require.Equal(t, uint32(2), result[1].SenderShardID)
	})
}

func TestGetHaveTimeForProposal(t *testing.T) {
	t.Parallel()

	startTime := time.Now()
	maxDuration := 100 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	haveTimeLocal := blproc.GetHaveTimeForProposal(ctx, startTime, maxDuration)
	remaining := haveTimeLocal()

	require.Greater(t, remaining, time.Duration(0))
	require.LessOrEqual(t, remaining, maxDuration)

	cancel()
	require.Less(t, haveTimeLocal(), time.Duration(0))
}

func TestWarnIfExecutionExceededBudget(t *testing.T) {
	t.Parallel()

	require.NotPanics(t, func() {
		// the header is read only when the budget is exceeded
		blproc.WarnIfExecutionExceededBudget(nil, time.Second, time.Second)
	})
	require.NotPanics(t, func() {
		blproc.WarnIfExecutionExceededBudget(&block.HeaderV3{Nonce: 1}, 2*time.Second, time.Second)
	})
}

func TestGetHaveTimeForExecution(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	haveTimeLocal := blproc.GetHaveTimeForExecution(ctx)
	require.Greater(t, haveTimeLocal(), time.Hour)

	cancel()
	require.Less(t, haveTimeLocal(), time.Duration(0))
}

func TestShardProcessor_OnProposedBlock(t *testing.T) {
	t.Parallel()

	t.Run("wrong type assertion on body should error", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		wrongBodyInstance := &wrongBody{}
		header := getSimpleHeaderV3Mock()
		proposedHash := []byte("proposedHash")

		err = sp.OnProposedBlock(wrongBodyInstance, header, proposedHash)
		require.Equal(t, process.ErrWrongTypeAssertion, err)
	})

	t.Run("GetCurrentHeaderHash empty should return error", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		dataComponents.BlockChain = &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return &block.HeaderV3{
					LastExecutionResult: &block.ExecutionResultInfo{
						ExecutionResult: &block.BaseExecutionResult{
							RootHash: []byte("rootHash"),
						},
					},
				}
			},
			GetCurrentBlockHeaderHashCalled: func() []byte {
				return nil
			},
		}

		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		body := &block.Body{}
		header := getSimpleHeaderV3Mock()
		proposedHash := []byte("proposedHash")

		err = sp.OnProposedBlock(body, header, proposedHash)
		require.Equal(t, process.ErrNilHeaderHandler, err)
	})

	t.Run("GetLastBaseExecutionResultHandler error should return error", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		dataPool, ok := dataComponents.DataPool.(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)
		dataPool.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					return &block.HeaderV3{}, nil // nil last exec result
				},
			}
		}

		dataComponents.BlockChain = &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				// without execution result should generate error
				return &block.HeaderV3{}
			},
		}

		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		cntAddRef := 0
		arguments.MiniBlocksSelectionSession = &mbSelection.MiniBlockSelectionSessionStub{
			AddReferencedHeaderCalled: func(metaBlock data.HeaderHandler, metaBlockHash []byte) { cntAddRef++ },
		}
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		body := &block.Body{}
		header := getSimpleHeaderV3Mock()
		proposedHash := []byte("proposedHash")

		err = sp.OnProposedBlock(body, header, proposedHash)
		require.Error(t, err)
	})

	t.Run("should work with previous V3 header", func(t *testing.T) {
		t.Parallel()

		wasOnProposedBlockCalled := false
		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		dataPool, ok := dataComponents.DataPool.(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)
		dataPool.TransactionsCalled = func() retriever.ShardedDataCacherNotifier {
			return &testscommon.ShardedDataStub{
				OnProposedBlockCalled: func(blockHash []byte, blockBody *block.Body, blockHeader data.HeaderHandler, accountsProvider common.AccountNonceAndBalanceProvider, latestExecutedHash []byte) error {
					wasOnProposedBlockCalled = true
					return nil
				},
			}
		}
		dataPool.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					return getSimpleHeaderV3Mock(), nil
				},
			}
		}
		dataComponents.DataPool = dataPool
		updateBlockchainForOnProposed(dataComponents)
		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		body := &block.Body{}
		header := getSimpleHeaderV3Mock()
		proposedHash := []byte("proposedHash")

		err = sp.OnProposedBlock(body, header, proposedHash)
		require.NoError(t, err)
		require.True(t, wasOnProposedBlockCalled)
	})
	t.Run("should work with previous V2 header", func(t *testing.T) {
		t.Parallel()

		wasOnProposedBlockCalled := false
		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		dataPool, ok := dataComponents.DataPool.(*dataRetriever.PoolsHolderStub)
		require.True(t, ok)
		dataPool.TransactionsCalled = func() retriever.ShardedDataCacherNotifier {
			return &testscommon.ShardedDataStub{
				OnProposedBlockCalled: func(blockHash []byte, blockBody *block.Body, blockHeader data.HeaderHandler, accountsProvider common.AccountNonceAndBalanceProvider, latestExecutedHash []byte) error {
					wasOnProposedBlockCalled = true
					return nil
				},
			}
		}
		dataPool.HeadersCalled = func() retriever.HeadersPool {
			return &pool.HeadersPoolStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					return getSimpleHeaderV3Mock(), nil
				},
			}
		}
		dataComponents.DataPool = dataPool
		dataComponents.BlockChain = &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return &block.HeaderV2{
					Header: &block.Header{
						RootHash: []byte("rootHash"),
					},
				}
			},
			GetCurrentBlockHeaderHashCalled: func() []byte {
				return []byte("prev header hash")
			},
		}

		arguments := CreateMockArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		sp, err := blproc.NewShardProcessor(arguments)
		require.Nil(t, err)

		body := &block.Body{}
		header := getSimpleHeaderV3Mock()
		proposedHash := []byte("proposedHash")

		err = sp.OnProposedBlock(body, header, proposedHash)
		require.NoError(t, err)
		require.True(t, wasOnProposedBlockCalled)
	})
}

func TestShardProcessor_collectExecutionResults(t *testing.T) {
	t.Parallel()

	t.Run("with CreateReceiptsHash error should return error", func(t *testing.T) {
		t.Parallel()

		txCoordinator := &testscommon.TransactionCoordinatorMock{
			CreateReceiptsHashCalled: func() ([]byte, error) {
				return nil, expectedErr
			},
		}
		sp, err := blproc.ConstructPartialShardBlockProcessorForTest(map[string]interface{}{
			"txCoordinator": txCoordinator,
			"shardCoordinator": &mock.ShardCoordinatorStub{
				SelfIdCalled: func() uint32 {
					return 0
				},
			},
		})
		require.Nil(t, err)

		header := &block.HeaderV3{}
		_, err = sp.CollectExecutionResults(make([]byte, 0), header, &block.Body{})
		require.Equal(t, expectedErr, err)
	})

	t.Run("with gas used exceeds gas provided should return error", func(t *testing.T) {
		t.Parallel()

		subComponents, header, body := createSubComponentsForCollectExecutionResultsTest()
		gasProvider := subComponents["gasConsumedProvider"].(*testscommon.GasHandlerStub)
		gasProvider.TotalGasProvidedCalled = func() uint64 {
			return 10 // less than gas used in test
		}
		sp, err := blproc.ConstructPartialShardBlockProcessorForTest(subComponents)
		require.Nil(t, err)
		headerHash := []byte("header hash to be tested")
		_, err = sp.CollectExecutionResults(headerHash, header, body)
		assert.Equal(t, process.ErrGasUsedExceedsGasProvided, err)
	})

	t.Run("with cacheExecutedMiniBlocks error should return error", func(t *testing.T) {
		t.Parallel()

		expectedErr := errors.New("MarshalizerMock generic error")
		subComponents, header, body := createSubComponentsForCollectExecutionResultsTest()

		expected_blocks := 10
		marshallerCalled := 0
		marshallerMock := subComponents["marshalizer"].(*mock.MarshalizerMock)
		marshaller := &mock.MarshalizerStub{
			MarshalCalled: func(obj interface{}) ([]byte, error) {
				// Marshaller is first called for mini block headers, then for executed mini blocks
				// We want to fail on the executed mini blocks marshalling

				if marshallerCalled == expected_blocks {
					marshallerMock.Fail = true
				}
				marshallerCalled++
				return marshallerMock.Marshal(obj)
			},
		}
		subComponents["marshalizer"] = marshaller
		sp, err := blproc.ConstructPartialShardBlockProcessorForTest(subComponents)
		require.Nil(t, err)
		headerHash := []byte("header hash to be tested")
		_, err = sp.CollectExecutionResults(headerHash, header, body)
		assert.Error(t, err)
		assert.Equal(t, expectedErr, err)
	})

	t.Run("with createMiniBlockHeaderHandlers error should return error", func(t *testing.T) {
		t.Parallel()

		expectedErr := errors.New("MarshalizerMock generic error")
		subComponents, header, body := createSubComponentsForCollectExecutionResultsTest()

		marshaller := subComponents["marshalizer"].(*mock.MarshalizerMock)
		marshaller.Fail = true
		sp, err := blproc.ConstructPartialShardBlockProcessorForTest(subComponents)
		require.Nil(t, err)
		headerHash := []byte("header hash to be tested")
		_, err = sp.CollectExecutionResults(headerHash, header, body)
		assert.Error(t, err)
		assert.Equal(t, expectedErr, err)
	})

	t.Run("should work", func(t *testing.T) {
		t.Parallel()

		subComponents, header, body := createSubComponentsForCollectExecutionResultsTest()

		sp, err := blproc.ConstructPartialShardBlockProcessorForTest(subComponents)
		require.Nil(t, err)

		headerHash := []byte("header hash to be tested")
		result, err := sp.CollectExecutionResults(headerHash, header, body)

		require.Nil(t, err)
		require.NotNil(t, result)
		assert.Equal(t, uint64(1350), result.GetGasUsed(), "gas used should be set correctly")
		assert.Equal(t, uint32(10), result.GetHeaderEpoch(), "epoch should be 10 as per mock header")
		assert.Equal(t, headerHash, result.GetHeaderHash(), "header hash should match input")
		assert.Equal(t, uint64(155), result.GetHeaderNonce(), "nonce should be 155 as per mock header")
		assert.Equal(t, uint64(2067), result.GetHeaderRound(), "round should be 2067 as per mock header")
		assert.Equal(t, []byte("root hash to be tested"), result.GetRootHash(), "root hash should match mock")

		realResult := result.(*block.ExecutionResult)
		realResult.GetMiniBlockHeaders()
		actual_miniblocks := map[block.Type]int{}
		expected_miniblocks := map[block.Type]int{
			block.TxBlock:                  4,
			block.SmartContractResultBlock: 2,
			block.ReceiptBlock:             1,
			block.RewardsBlock:             1,
			block.InvalidBlock:             1,
			block.PeerBlock:                1,
		}
		for i, mbResult := range realResult.GetMiniBlockHeaders() {
			switch mbResult.GetType() {
			case block.TxBlock:
				actual_miniblocks[block.TxBlock]++
				if mbResult.GetSenderShardID() == uint32(0) && mbResult.GetReceiverShardID() == uint32(0) {
					assert.Equal(t, uint32(2), mbResult.GetTxCount(), "same-shard tx miniblock should have 2 txs as per mock")
					continue
				}
				if mbResult.GetSenderShardID() == uint32(0) && mbResult.GetReceiverShardID() == uint32(1) {
					assert.Equal(t, uint32(2), mbResult.GetTxCount(), "cross-shard tx miniblock should have 2 txs as per mock")
					continue
				}
				if mbResult.GetSenderShardID() == uint32(1) && mbResult.GetReceiverShardID() == uint32(0) {
					assert.Equal(t, uint32(1), mbResult.GetTxCount(), "cross-shard tx miniblock should have 1 tx as per mock")
					continue
				}
				if mbResult.GetSenderShardID() == uint32(2) && mbResult.GetReceiverShardID() == uint32(0) {
					assert.Equal(t, uint32(1), mbResult.GetTxCount(), "cross-shard tx miniblock should have 1 tx as per mock")
					continue
				}
				require.Fail(t, "unexpected tx miniblock shard IDs")

			case block.SmartContractResultBlock:
				actual_miniblocks[block.SmartContractResultBlock]++
				if mbResult.GetSenderShardID() == uint32(0) && mbResult.GetReceiverShardID() == uint32(1) {
					assert.Equal(t, uint32(1), mbResult.GetTxCount(), "outgoing SCR miniblock should have 1 tx as per mock")
					continue
				}
				if mbResult.GetSenderShardID() == uint32(2) && mbResult.GetReceiverShardID() == uint32(0) {
					assert.Equal(t, uint32(2), mbResult.GetTxCount(), "incoming SCR miniblock should have 2 txs as per mock")
					continue
				}
				require.Fail(t, "unexpected SCR miniblock shard IDs")

			case block.ReceiptBlock:
				actual_miniblocks[block.ReceiptBlock]++
				assert.NotEqual(t, uint32(0), mbResult.GetSenderShardID(), "receipt miniblock should not be self-shard")
				assert.Equal(t, uint32(1), mbResult.GetTxCount(), "receipt miniblock should have 1 tx as per mock")
			case block.RewardsBlock:
				actual_miniblocks[block.RewardsBlock]++
				assert.Equal(t, uint32(1), mbResult.GetTxCount(), "rewards miniblock should have 1 tx as per mock")
			case block.InvalidBlock:
				actual_miniblocks[block.InvalidBlock]++
				assert.Equal(t, uint32(1), mbResult.GetTxCount(), "invalid miniblock should have 1 tx as per mock")
			case block.PeerBlock:
				actual_miniblocks[block.PeerBlock]++
				assert.Equal(t, uint32(1), mbResult.GetTxCount(), "peer miniblock should have 1 tx as per mock")
			default:
				require.Fail(t, "unexpected miniblock type")
			}

			fmt.Println("MiniBlockHeader Result ", i, ": type ", mbResult.GetType(), ", sender shard ", mbResult.GetSenderShardID(), ", receiver shard ", mbResult.GetReceiverShardID(), ", tx count ", mbResult.GetTxCount())
		}
		assert.Equal(t, expected_miniblocks, actual_miniblocks, "miniblock counts by type should match expected")
		assert.Equal(t, big.NewInt(1000), realResult.GetAccumulatedFees(), "accumulated fees should match mock")
		assert.Equal(t, big.NewInt(100), realResult.GetDeveloperFees(), "developer fees should match mock")
	})
}

func Test_getOrderedProcessedMetaBlocksFromMiniBlockHashesV3(t *testing.T) {
	t.Parallel()

	mbHash1 := []byte("miniBlockHeaderHash1")
	mbHash2 := []byte("miniBlockHeaderHash2")
	metaHeaderHash1 := []byte("metaHeaderHash1")
	metaHeaderHash2 := []byte("metaHeaderHash2")

	t.Run("should return ErrWrongTypeAssertion in case of wrong header type", func(t *testing.T) {
		t.Parallel()

		sp, err := blproc.ConstructPartialShardBlockProcessorForTest(map[string]interface{}{})
		require.Nil(t, err)

		_, _, err = sp.GetOrderedProcessedMetaBlocksFromMiniBlockHashesV3(
			&block.MetaBlockV3{},
			nil,
		)
		require.Equal(t, process.ErrWrongTypeAssertion, err)
	})

	t.Run("if GetHeaderByHash from dataPool fails, the error should be propagated", func(t *testing.T) {
		t.Parallel()

		sp, err := blproc.ConstructPartialShardBlockProcessorForTest(map[string]interface{}{
			"dataPool": &dataRetriever.PoolsHolderStub{
				ProofsCalled: func() retriever.ProofsPool {
					return &dataRetriever.ProofsPoolMock{}
				},
				HeadersCalled: func() retriever.HeadersPool {
					return &pool.HeadersPoolStub{
						GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
							return nil, expectedErr
						},
					}
				},
			},
			"processedMiniBlocksTracker": &testscommon.ProcessedMiniBlocksTrackerStub{},
		})
		require.Nil(t, err)

		header := &block.HeaderV3{
			MetaBlockHashes: [][]byte{metaHeaderHash1},
		}
		_, _, err = sp.GetOrderedProcessedMetaBlocksFromMiniBlockHashesV3(
			header,
			make(map[int][]byte),
		)
		require.Equal(t, expectedErr, err)
	})

	t.Run("should mark a meta block as fully referenced in case of no cross mini blocks with dst", func(t *testing.T) {
		t.Parallel()

		headersByHash := map[string]data.HeaderHandler{
			string(metaHeaderHash1): &block.MetaBlockV3{
				Nonce: 1,
				ShardInfo: []block.ShardData{
					{
						ShardID: 0,
						ShardMiniBlockHeaders: []block.MiniBlockHeader{
							{
								ReceiverShardID: 0,
								Hash:            mbHash1,
							},
						},
					},
				},
			},
		}

		sp, err := blproc.ConstructPartialShardBlockProcessorForTest(map[string]interface{}{
			"dataPool": &dataRetriever.PoolsHolderStub{
				ProofsCalled: func() retriever.ProofsPool {
					return &dataRetriever.ProofsPoolMock{}
				},
				HeadersCalled: func() retriever.HeadersPool {
					return &pool.HeadersPoolStub{
						GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
							return headersByHash[string(hash)], nil
						},
					}
				},
			},
			"shardCoordinator": &mock.CoordinatorStub{SelfIdCalled: func() uint32 {
				return 1
			}},
			"processedMiniBlocksTracker": &testscommon.ProcessedMiniBlocksTrackerStub{},
		})
		require.Nil(t, err)

		header := &block.HeaderV3{MetaBlockHashes: [][]byte{metaHeaderHash1}}
		fullyReferencedMetaBlocks, _, err := sp.GetOrderedProcessedMetaBlocksFromMiniBlockHashesV3(
			header,
			make(map[int][]byte),
		)
		require.Nil(t, err)
		require.Equal(t, 1, len(fullyReferencedMetaBlocks))
	})

	t.Run("should mark a meta block as fully referenced in case of all hashes referenced on block", func(t *testing.T) {
		t.Parallel()

		metaHeader1 := &block.MetaBlockV3{
			Nonce: 1,
			ShardInfo: []block.ShardData{
				{
					ShardID: 0,
					ShardMiniBlockHeaders: []block.MiniBlockHeader{
						{
							ReceiverShardID: 1,
							Hash:            mbHash1,
						},
					},
				},
			},
		}

		metaHeader2 := &block.MetaBlockV3{
			Nonce: 2,
			ShardInfo: []block.ShardData{
				{
					ShardID: 0,
					ShardMiniBlockHeaders: []block.MiniBlockHeader{
						{
							ReceiverShardID: 1,
							Hash:            mbHash2,
						},
					},
				},
			},
		}

		headersByHash := map[string]data.HeaderHandler{
			string(metaHeaderHash1): metaHeader1,
			string(metaHeaderHash2): metaHeader2,
		}

		sp, err := blproc.ConstructPartialShardBlockProcessorForTest(map[string]interface{}{
			"dataPool": &dataRetriever.PoolsHolderStub{
				ProofsCalled: func() retriever.ProofsPool {
					return &dataRetriever.ProofsPoolMock{}
				},
				HeadersCalled: func() retriever.HeadersPool {
					return &pool.HeadersPoolStub{
						GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
							return headersByHash[string(hash)], nil
						},
					}
				},
			},
			"shardCoordinator": &mock.CoordinatorStub{SelfIdCalled: func() uint32 {
				return 1
			}},
			"processedMiniBlocksTracker": &testscommon.ProcessedMiniBlocksTrackerStub{},
		})
		require.Nil(t, err)

		header := &block.HeaderV3{
			MetaBlockHashes: [][]byte{metaHeaderHash1, metaHeaderHash2},
		}
		fullyReferencedMetaBlocks, _, err := sp.GetOrderedProcessedMetaBlocksFromMiniBlockHashesV3(
			header,
			map[int][]byte{
				0: mbHash1,
				1: mbHash2,
			},
		)

		expectedFullyReferencedMetaBlocks := []data.HeaderHandler{metaHeader1, metaHeader2}
		require.Nil(t, err)
		require.Equal(t, 2, len(fullyReferencedMetaBlocks))
		require.Equal(t, expectedFullyReferencedMetaBlocks, fullyReferencedMetaBlocks)
	})

	t.Run("fully referenced meta block above a partial one is trimmed", func(t *testing.T) {
		t.Parallel()

		headersByHash := map[string]data.HeaderHandler{
			string(metaHeaderHash1): &block.MetaBlockV3{
				Nonce: 1,
				ShardInfo: []block.ShardData{
					{
						ShardID: 0,
						ShardMiniBlockHeaders: []block.MiniBlockHeader{
							{
								ReceiverShardID: 1,
								Hash:            []byte("miniBlockHeaderHash1"),
							},
						},
					},
				},
			},
			string(metaHeaderHash2): &block.MetaBlockV3{
				Nonce: 2,
				ShardInfo: []block.ShardData{
					{
						ShardID: 0,
						ShardMiniBlockHeaders: []block.MiniBlockHeader{
							{
								ReceiverShardID: 1,
								Hash:            []byte("miniBlockHeaderHash2"),
							},
						},
					},
				},
			},
		}
		sp, err := blproc.ConstructPartialShardBlockProcessorForTest(map[string]interface{}{
			"dataPool": &dataRetriever.PoolsHolderStub{
				ProofsCalled: func() retriever.ProofsPool {
					return &dataRetriever.ProofsPoolMock{}
				},
				HeadersCalled: func() retriever.HeadersPool {
					return &pool.HeadersPoolStub{
						GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
							return headersByHash[string(hash)], nil
						},
					}
				},
			},
			"shardCoordinator": &mock.CoordinatorStub{SelfIdCalled: func() uint32 {
				return 1
			}},
			"processedMiniBlocksTracker": &testscommon.ProcessedMiniBlocksTrackerStub{},
		})
		require.Nil(t, err)

		header := &block.HeaderV3{
			MetaBlockHashes: [][]byte{metaHeaderHash1, metaHeaderHash2},
		}
		fullyReferencedMetaBlocks, partialReferencedMetaBlocks, err := sp.GetOrderedProcessedMetaBlocksFromMiniBlockHashesV3(
			header,
			map[int][]byte{
				0: mbHash2,
			},
		)
		require.Nil(t, err)
		require.Empty(t, fullyReferencedMetaBlocks)
		require.Len(t, partialReferencedMetaBlocks, 1)
		require.Equal(t, uint64(1), partialReferencedMetaBlocks[0].GetHeader().GetNonce())
	})
	t.Run("metablock fully referenced across multiple shard headers", func(t *testing.T) {
		t.Parallel()

		metaHeader1 := &block.MetaBlockV3{
			Nonce: 1,
			ShardInfo: []block.ShardData{
				{
					ShardID: 0,
					ShardMiniBlockHeaders: []block.MiniBlockHeader{
						{
							ReceiverShardID: 1,
							Hash:            mbHash1,
						},
					},
				},
			},
		}

		metaHeader2 := &block.MetaBlockV3{
			Nonce:     2,
			ShardInfo: []block.ShardData{},
		}

		headersByHash := map[string]data.HeaderHandler{
			string(metaHeaderHash1): metaHeader1,
			string(metaHeaderHash2): metaHeader2,
		}

		sp, err := blproc.ConstructPartialShardBlockProcessorForTest(map[string]interface{}{
			"dataPool": &dataRetriever.PoolsHolderStub{
				ProofsCalled: func() retriever.ProofsPool {
					return &dataRetriever.ProofsPoolMock{}
				},
				HeadersCalled: func() retriever.HeadersPool {
					return &pool.HeadersPoolStub{
						GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
							return headersByHash[string(hash)], nil
						},
					}
				},
			},
			"shardCoordinator": &mock.CoordinatorStub{SelfIdCalled: func() uint32 {
				return 1
			}},
			"processedMiniBlocksTracker": &testscommon.ProcessedMiniBlocksTrackerStub{
				IsMiniBlockFullyProcessedCalled: func(metaBlockHash []byte, miniBlockHash []byte) bool {
					return bytes.Equal(miniBlockHash, mbHash2)
				},
			},
		})
		require.Nil(t, err)

		header := &block.HeaderV3{
			MetaBlockHashes: [][]byte{metaHeaderHash1, metaHeaderHash2},
		}
		fullyReferencedMetaBlocks, _, err := sp.GetOrderedProcessedMetaBlocksFromMiniBlockHashesV3(
			header,
			map[int][]byte{
				0: mbHash1,
				1: mbHash2,
			},
		)

		expectedFullyReferencedMetaBlocks := []data.HeaderHandler{metaHeader1, metaHeader2}
		require.Nil(t, err)
		require.Equal(t, 2, len(fullyReferencedMetaBlocks))
		require.Equal(t, expectedFullyReferencedMetaBlocks, fullyReferencedMetaBlocks)
	})
}

func TestAppendPendingMiniBlocksAfterSelectingOutgoingTransactions_LastReferencedHeaderAlreadyFinished(t *testing.T) {
	t.Parallel()

	session, err := blproc.NewMiniBlocksSelectionSession(0, &mock.MarshalizerMock{}, &hashingMocks.HasherMock{})
	require.NoError(t, err)

	metaHeader1 := &block.MetaBlockV3{Nonce: 1}
	metaHeader2 := &block.MetaBlockV3{Nonce: 2}
	metaHeaderHash1 := []byte("metaHeaderHash1")
	metaHeaderHash2 := []byte("metaHeaderHash2")
	miniBlockHash := []byte("miniBlockHash")
	miniBlock := &block.MiniBlock{
		SenderShardID:   1,
		ReceiverShardID: 0,
		TxHashes:        [][]byte{[]byte("txHash")},
	}

	session.AddReferencedHeader(metaHeader1, metaHeaderHash1)
	sp, err := blproc.ConstructPartialShardBlockProcessorForTest(map[string]interface{}{})
	require.NoError(t, err)
	sp.SetMiniBlockSelectionSession(session)

	pendingBlocks := []*blproc.PendingMiniBlocksAfterSelection{
		blproc.NewPendingMiniBlocksAfterSelection(metaHeaderHash2, metaHeader2, map[string]*block.MiniBlock{
			string(miniBlockHash): miniBlock,
		}),
	}
	pendingHeaders := []data.MiniBlockHeaderHandler{&block.MiniBlockHeader{Hash: miniBlockHash}}

	err = sp.AppendPendingMiniBlocksAfterSelectingOutgoingTransactions(pendingBlocks, pendingHeaders)
	require.NoError(t, err)
	require.Equal(t, [][]byte{metaHeaderHash1, metaHeaderHash2}, session.GetReferencedHeaderHashes())
	require.Equal(t, [][]byte{miniBlockHash}, session.GetMiniBlockHashes())
}

func TestAppendPendingMiniBlocksAfterSelectingOutgoingTransactions_CompletesLastHeaderThenAddsNext(t *testing.T) {
	t.Parallel()

	session, err := blproc.NewMiniBlocksSelectionSession(0, &mock.MarshalizerMock{}, &hashingMocks.HasherMock{})
	require.NoError(t, err)
	session.AddReferencedHeader(&block.MetaBlockV3{Nonce: 1}, []byte("metaHeaderHash1"))

	miniBlockHash1 := []byte("miniBlockHash1")
	miniBlockHash2 := []byte("miniBlockHash2")
	pendingBlocks := []*blproc.PendingMiniBlocksAfterSelection{
		blproc.NewPendingMiniBlocksAfterSelection([]byte("metaHeaderHash1"), &block.MetaBlockV3{Nonce: 1}, map[string]*block.MiniBlock{
			string(miniBlockHash1): {SenderShardID: 1, ReceiverShardID: 0},
		}),
		blproc.NewPendingMiniBlocksAfterSelection([]byte("metaHeaderHash2"), &block.MetaBlockV3{Nonce: 2}, map[string]*block.MiniBlock{
			string(miniBlockHash2): {SenderShardID: 1, ReceiverShardID: 0},
		}),
	}

	sp, err := blproc.ConstructPartialShardBlockProcessorForTest(map[string]interface{}{})
	require.NoError(t, err)
	sp.SetMiniBlockSelectionSession(session)

	err = sp.AppendPendingMiniBlocksAfterSelectingOutgoingTransactions(pendingBlocks, []data.MiniBlockHeaderHandler{
		&block.MiniBlockHeader{Hash: miniBlockHash1},
		&block.MiniBlockHeader{Hash: miniBlockHash2},
	})
	require.NoError(t, err)
	require.Equal(t, [][]byte{[]byte("metaHeaderHash1"), []byte("metaHeaderHash2")}, session.GetReferencedHeaderHashes())
	require.Equal(t, [][]byte{miniBlockHash1, miniBlockHash2}, session.GetMiniBlockHashes())
}

func TestAppendPendingMiniBlocksAfterSelectingOutgoingTransactions_StopsAtReferenceLimit(t *testing.T) {
	t.Parallel()

	session, err := blproc.NewMiniBlocksSelectionSession(0, &mock.MarshalizerMock{}, &hashingMocks.HasherMock{})
	require.NoError(t, err)
	for nonce := uint64(1); nonce < process.MaxMetaHeadersAllowedInOneShardBlock; nonce++ {
		session.AddReferencedHeader(&block.MetaBlockV3{Nonce: nonce}, []byte(fmt.Sprintf("metaHeaderHash%d", nonce)))
	}

	miniBlockHash50 := []byte("miniBlockHash50")
	miniBlockHash51 := []byte("miniBlockHash51")
	pendingBlocks := []*blproc.PendingMiniBlocksAfterSelection{
		blproc.NewPendingMiniBlocksAfterSelection([]byte("metaHeaderHash50"), &block.MetaBlockV3{Nonce: 50}, map[string]*block.MiniBlock{
			string(miniBlockHash50): {SenderShardID: 1, ReceiverShardID: 0},
		}),
		blproc.NewPendingMiniBlocksAfterSelection([]byte("metaHeaderHash51"), &block.MetaBlockV3{Nonce: 51}, map[string]*block.MiniBlock{
			string(miniBlockHash51): {SenderShardID: 1, ReceiverShardID: 0},
		}),
	}

	var revertedHashes [][]byte
	sp, err := blproc.ConstructPartialShardBlockProcessorForTest(map[string]interface{}{
		"gasComputation": &testscommon.GasComputationMock{
			RevertIncomingMiniBlocksCalled: func(hashes [][]byte) {
				revertedHashes = hashes
			},
		},
	})
	require.NoError(t, err)
	sp.SetMiniBlockSelectionSession(session)

	err = sp.AppendPendingMiniBlocksAfterSelectingOutgoingTransactions(pendingBlocks, []data.MiniBlockHeaderHandler{
		&block.MiniBlockHeader{Hash: miniBlockHash50},
		&block.MiniBlockHeader{Hash: miniBlockHash51},
	})
	require.NoError(t, err)
	require.Len(t, session.GetReferencedHeaders(), process.MaxMetaHeadersAllowedInOneShardBlock)
	require.Equal(t, [][]byte{miniBlockHash50}, session.GetMiniBlockHashes())
	require.Equal(t, [][]byte{miniBlockHash51}, revertedHashes)
}

func TestAppendPendingMiniBlocksAfterSelectingOutgoingTransactions_StopsAfterPartialHeader(t *testing.T) {
	t.Parallel()

	session, err := blproc.NewMiniBlocksSelectionSession(0, &mock.MarshalizerMock{}, &hashingMocks.HasherMock{})
	require.NoError(t, err)
	session.AddReferencedHeader(&block.MetaBlockV3{Nonce: 1}, []byte("metaHeaderHash1"))

	miniBlockHash1 := []byte("miniBlockHash1")
	miniBlockHash2 := []byte("miniBlockHash2")
	miniBlockHash3 := []byte("miniBlockHash3")
	pendingBlocks := []*blproc.PendingMiniBlocksAfterSelection{
		blproc.NewPendingMiniBlocksAfterSelection([]byte("metaHeaderHash1"), &block.MetaBlockV3{Nonce: 1}, map[string]*block.MiniBlock{
			string(miniBlockHash1): {SenderShardID: 1, ReceiverShardID: 0},
			string(miniBlockHash2): {SenderShardID: 1, ReceiverShardID: 0},
		}),
		blproc.NewPendingMiniBlocksAfterSelection([]byte("metaHeaderHash2"), &block.MetaBlockV3{Nonce: 2}, map[string]*block.MiniBlock{
			string(miniBlockHash3): {SenderShardID: 1, ReceiverShardID: 0},
		}),
	}

	var revertedHashes [][]byte
	sp, err := blproc.ConstructPartialShardBlockProcessorForTest(map[string]interface{}{
		"gasComputation": &testscommon.GasComputationMock{
			RevertIncomingMiniBlocksCalled: func(hashes [][]byte) {
				revertedHashes = hashes
			},
		},
	})
	require.NoError(t, err)
	sp.SetMiniBlockSelectionSession(session)

	err = sp.AppendPendingMiniBlocksAfterSelectingOutgoingTransactions(pendingBlocks, []data.MiniBlockHeaderHandler{
		&block.MiniBlockHeader{Hash: miniBlockHash1},
		&block.MiniBlockHeader{Hash: miniBlockHash3},
	})
	require.NoError(t, err)
	require.Equal(t, [][]byte{[]byte("metaHeaderHash1")}, session.GetReferencedHeaderHashes())
	require.Equal(t, [][]byte{miniBlockHash1}, session.GetMiniBlockHashes())
	require.Equal(t, [][]byte{miniBlockHash3}, revertedHashes)
}

func TestAppendPendingMiniBlocksAfterSelectingOutgoingTransactions_StopsWhenGapFillerReachesLimit(t *testing.T) {
	t.Parallel()

	session, err := blproc.NewMiniBlocksSelectionSession(0, &mock.MarshalizerMock{}, &hashingMocks.HasherMock{})
	require.NoError(t, err)
	for nonce := uint64(1); nonce < process.MaxMetaHeadersAllowedInOneShardBlock; nonce++ {
		session.AddReferencedHeader(&block.MetaBlockV3{Nonce: nonce}, []byte(fmt.Sprintf("metaHeaderHash%d", nonce)))
	}

	miniBlockHash52 := []byte("miniBlockHash52")
	pendingBlocks := []*blproc.PendingMiniBlocksAfterSelection{
		blproc.NewPendingMiniBlocksAfterSelection([]byte("metaHeaderHash50"), &block.MetaBlockV3{Nonce: 50}, nil),
		blproc.NewPendingMiniBlocksAfterSelection([]byte("metaHeaderHash51"), &block.MetaBlockV3{Nonce: 51}, nil),
		blproc.NewPendingMiniBlocksAfterSelection([]byte("metaHeaderHash52"), &block.MetaBlockV3{Nonce: 52}, map[string]*block.MiniBlock{
			string(miniBlockHash52): {SenderShardID: 1, ReceiverShardID: 0},
		}),
	}

	var revertedHashes [][]byte
	sp, err := blproc.ConstructPartialShardBlockProcessorForTest(map[string]interface{}{
		"gasComputation": &testscommon.GasComputationMock{
			RevertIncomingMiniBlocksCalled: func(hashes [][]byte) {
				revertedHashes = hashes
			},
		},
	})
	require.NoError(t, err)
	sp.SetMiniBlockSelectionSession(session)

	err = sp.AppendPendingMiniBlocksAfterSelectingOutgoingTransactions(pendingBlocks, []data.MiniBlockHeaderHandler{
		&block.MiniBlockHeader{Hash: miniBlockHash52},
	})
	require.NoError(t, err)
	require.Len(t, session.GetReferencedHeaders(), process.MaxMetaHeadersAllowedInOneShardBlock)
	require.Equal(t, uint64(50), session.GetLastHeader().GetNonce())
	require.Empty(t, session.GetMiniBlockHashes())
	require.Equal(t, [][]byte{miniBlockHash52}, revertedHashes)
}

func TestAppendPendingMiniBlocksAfterSelectingOutgoingTransactions_TrailingEmptyHeadersRespectLimit(t *testing.T) {
	t.Parallel()

	session, err := blproc.NewMiniBlocksSelectionSession(0, &mock.MarshalizerMock{}, &hashingMocks.HasherMock{})
	require.NoError(t, err)
	for nonce := uint64(1); nonce < process.MaxMetaHeadersAllowedInOneShardBlock; nonce++ {
		session.AddReferencedHeader(&block.MetaBlockV3{Nonce: nonce}, []byte(fmt.Sprintf("metaHeaderHash%d", nonce)))
	}

	miniBlockHash50 := []byte("miniBlockHash50")
	pendingBlocks := []*blproc.PendingMiniBlocksAfterSelection{
		blproc.NewPendingMiniBlocksAfterSelection([]byte("metaHeaderHash50"), &block.MetaBlockV3{Nonce: 50}, map[string]*block.MiniBlock{
			string(miniBlockHash50): {SenderShardID: 1, ReceiverShardID: 0},
		}),
		blproc.NewPendingMiniBlocksAfterSelection([]byte("metaHeaderHash51"), &block.MetaBlockV3{Nonce: 51}, nil),
	}

	sp, err := blproc.ConstructPartialShardBlockProcessorForTest(map[string]interface{}{})
	require.NoError(t, err)
	sp.SetMiniBlockSelectionSession(session)

	err = sp.AppendPendingMiniBlocksAfterSelectingOutgoingTransactions(pendingBlocks, []data.MiniBlockHeaderHandler{
		&block.MiniBlockHeader{Hash: miniBlockHash50},
	})
	require.NoError(t, err)
	require.Len(t, session.GetReferencedHeaders(), process.MaxMetaHeadersAllowedInOneShardBlock)
	require.Equal(t, uint64(50), session.GetLastHeader().GetNonce())
	require.Equal(t, [][]byte{miniBlockHash50}, session.GetMiniBlockHashes())
}

func createSubComponentsForCollectExecutionResultsTest() (map[string]interface{}, data.HeaderHandler, *block.Body) {

	txCoordinator := &testscommon.TransactionCoordinatorMock{
		GetCreatedMiniBlocksFromMeCalled: func() block.MiniBlockSlice {
			return block.MiniBlockSlice{
				// same-shard regular transactions
				{
					SenderShardID:   0,
					ReceiverShardID: 0,
					Type:            block.TxBlock,
					TxHashes: [][]byte{
						[]byte("tx_self_3"),
						[]byte("tx_self_4"),
					},
				},
				// cross-shard outgoing transactions
				{
					SenderShardID:   0,
					ReceiverShardID: 1,
					Type:            block.TxBlock,
					TxHashes: [][]byte{
						[]byte("tx_cross_3"),
						[]byte("tx_cross_4"),
					},
				},
				// invalid transactions
				{
					SenderShardID:   0,
					ReceiverShardID: 0,
					Type:            block.InvalidBlock,
					TxHashes: [][]byte{
						[]byte("tx_invalid_1"),
					},
				},
			}
		},

		CreatePostProcessMiniBlocksCalled: func() block.MiniBlockSlice {
			return block.MiniBlockSlice{
				// self shard SCRs - should be sanitized out
				{
					SenderShardID:   0,
					ReceiverShardID: 0,
					Type:            block.SmartContractResultBlock,
					TxHashes: [][]byte{
						[]byte("scr_self_1"),
						[]byte("scr_self_2"),
					},
				},
				// outgoing SCRs
				{
					SenderShardID:   0,
					ReceiverShardID: 1,
					Type:            block.SmartContractResultBlock,
					TxHashes: [][]byte{
						[]byte("scr_out_1"),
					},
				},
				// self shard receipts - should be sanitized out
				{
					SenderShardID:   0,
					ReceiverShardID: 0,
					Type:            block.ReceiptBlock,
					TxHashes: [][]byte{
						[]byte("rcpt_0"),
					},
				},
			}
		},

		CreateReceiptsHashCalled: func() ([]byte, error) {
			return []byte("mock_receipts_hash"), nil
		},
		GetAllIntermediateTxsCalled: func() map[block.Type]map[string]data.TransactionHandler {
			return map[block.Type]map[string]data.TransactionHandler{}
		},
	}

	rootHash := []byte("root hash to be tested")
	accounts := map[state.AccountsDbIdentifier]state.AccountsAdapter{
		0: &stateMock.AccountsStub{
			RootHashCalled: func() ([]byte, error) {
				return rootHash, nil
			},
		},
	}
	feeHandler := &mock.FeeAccumulatorStub{
		GetAccumulatedFeesCalled: func() *big.Int {
			return big.NewInt(1000)
		},
		GetDeveloperFeesCalled: func() *big.Int {
			return big.NewInt(100)
		},
	}
	gasConsumedProvider := &testscommon.GasHandlerStub{
		TotalGasProvidedCalled: func() uint64 {
			return 1500
		},
		TotalGasRefundedCalled: func() uint64 {
			return 100
		},
		TotalGasPenalizedCalled: func() uint64 {
			return 50
		},
	}
	subComponents := map[string]interface{}{
		"txCoordinator": txCoordinator,
		"shardCoordinator": &mock.ShardCoordinatorStub{
			SelfIdCalled: func() uint32 {
				return 0
			},
		},
		"feeHandler":              feeHandler,
		"gasConsumedProvider":     gasConsumedProvider,
		"marshalizer":             &mock.MarshalizerMock{},
		"hasher":                  &hashingMocks.HasherMock{},
		"enableEpochsHandler":     enableEpochsHandlerMock.NewEnableEpochsHandlerStub(),
		"dataPool":                initDataPool(),
		"accountsDB":              accounts,
		"txExecutionOrderHandler": &commonMocks.TxExecutionOrderHandlerStub{},
		"economicsData":           &economicsmocks.EconomicsHandlerMock{},
	}

	header, body := createHeaderAndBodyForTestingProcessBlockProposal()

	return subComponents, header, body
}

func createHeaderAndBodyForTestingProcessBlockProposal() (data.HeaderHandler, *block.Body) {
	header := &block.HeaderV3{
		PrevHash: []byte("previousHash"),
		Epoch:    10,
		Nonce:    155,
		Round:    2067,
		TxCount:  13,
	}
	body := &block.Body{
		MiniBlocks: []*block.MiniBlock{
			// Outgoing miniblock from shard
			{
				SenderShardID: 0,
				TxHashes: [][]byte{
					[]byte("tx_self_1"),
					[]byte("tx_self_2"),
					[]byte("tx_cross_1"),
					[]byte("tx_cross_2"),
					[]byte("tx_invalid_1"),
					[]byte("tx_unexecutable_1"),
				},
			},
			// Incoming miniblocks to shard
			{
				SenderShardID:   1,
				ReceiverShardID: 0,
				TxHashes:        [][]byte{[]byte("tx_incoming_1")},
			},
			{
				SenderShardID:   2,
				ReceiverShardID: 0,
				TxHashes:        [][]byte{[]byte("tx_incoming_2")},
			},
			// Incoming SCR miniblock
			{
				SenderShardID:   2,
				ReceiverShardID: 0,
				TxHashes:        [][]byte{[]byte("tx_scr_in_1"), []byte("tx_scr_in_2")},
				Type:            block.SmartContractResultBlock,
			},
			// Other types of miniblocks
			{
				Type:            block.RewardsBlock,
				SenderShardID:   core.MetachainShardId,
				ReceiverShardID: 0,
				TxHashes:        [][]byte{[]byte("reward1")},
			},
			{
				Type:            block.PeerBlock,
				SenderShardID:   core.MetachainShardId,
				ReceiverShardID: 0,
				TxHashes:        [][]byte{[]byte("peer1")},
			},
			{
				Type:            block.ReceiptBlock,
				SenderShardID:   2,
				ReceiverShardID: 0,
				TxHashes:        [][]byte{[]byte("rcpt_1")},
			},
		},
	}
	return header, body
}

func createSubComponentsForVerifyProposalTest() map[string]interface{} {
	poolMock := initDataPool()
	poolMock.HeadersCalled = func() retriever.HeadersPool {
		return &pool.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				return &block.HeaderV3{
					LastExecutionResult: &block.ExecutionResultInfo{
						ExecutionResult: &block.BaseExecutionResult{},
					},
				}, nil
			},
		}
	}
	currentBlockHeader := &block.HeaderV3{
		PrevHash: []byte("hash"),
		Nonce:    0,
		Round:    1,
		ShardID:  0,
		LastExecutionResult: &block.ExecutionResultInfo{
			ExecutionResult: &block.BaseExecutionResult{},
		},
	}

	blkc, _ := blockchain.NewBlockChain(&statusHandlerMock.AppStatusHandlerStub{})
	_ = blkc.SetCurrentBlockHeaderAndRootHash(currentBlockHeader, []byte("root"))
	blkc.SetCurrentBlockHeaderHash([]byte("hash"))
	gracePeriod, _ := graceperiod.NewEpochChangeGracePeriod([]config.EpochChangeGracePeriodByEpoch{{EnableEpoch: 0, GracePeriodInRounds: 1}})

	return map[string]interface{}{
		"blockChain": blkc,
		"dataPool":   poolMock,
		"shardCoordinator": &mock.ShardCoordinatorStub{
			SelfIdCalled: func() uint32 {
				return 0
			},
		},
		"executionResultsVerifier": &processMocks.ExecutionResultsVerifierMock{
			VerifyHeaderExecutionResultsCalled: func(header data.HeaderHandler) error {
				return nil
			},
		},
		"executionResultsInclusionEstimator": &processMocks.InclusionEstimatorMock{
			DecideCalled: func(lastNotarised *common.LastExecutionResultForInclusion, pending []data.BaseExecutionResultHandler, currentHdrTsMs uint64) (allowed int) {
				return 0
			},
		},
		"missingDataResolver": &processMocks.MissingDataResolverMock{
			WaitForMissingDataCalled: func(timeout time.Duration) error {
				return nil
			},
		},
		"epochStartTrigger": &mock.EpochStartTriggerStub{
			EpochStartRoundCalled: func() uint64 {
				return 10
			},
			EpochFinalityAttestingRoundCalled: func() uint64 {
				return 5
			},
		},
		"enableEpochsHandler":           enableEpochsHandlerMock.NewEnableEpochsHandlerStub(),
		"epochChangeGracePeriodHandler": gracePeriod,
		"blockTracker": &mock.BlockTrackerMock{
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return &block.MetaBlockV3{}, []byte("h"), nil
			},
		},
		"gasComputation": &testscommon.GasComputationMock{
			AddIncomingMiniBlocksCalled: func(miniBlocks []data.MiniBlockHeaderHandler, transactions map[string][]data.TransactionHandler) (int, int, error) {
				return len(miniBlocks) - 1, 0, nil // no pending mini blocks left
			},
			AddOutgoingTransactionsCalled: func(txHashes [][]byte, transactions []data.TransactionHandler, epoch uint32, isProposer bool) ([][]byte, []data.MiniBlockHeaderHandler, error) {
				return txHashes, []data.MiniBlockHeaderHandler{&block.MiniBlockHeader{}}, nil // one pending mini block added
			},
		},
		"appStatusHandler":    &statusHandlerMock.AppStatusHandlerStub{},
		"marshalizer":         &mock.MarshalizerMock{},
		"roundHandler":        &mock.RoundHandlerMock{},
		"maxProposalNonceGap": uint64(10),
	}
}

func updateBlockchainForOnProposed(dataComponents *mock.DataComponentsMock) {
	dataComponents.BlockChain = &testscommon.ChainHandlerStub{
		GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
			return &block.HeaderV3{
				LastExecutionResult: &block.ExecutionResultInfo{
					ExecutionResult: &block.BaseExecutionResult{
						RootHash: []byte("rootHash"),
					},
				},
			}
		},
		GetCurrentBlockHeaderHashCalled: func() []byte {
			return []byte("prev header hash")
		},
	}
}
