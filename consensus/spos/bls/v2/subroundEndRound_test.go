package v2_test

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
	"github.com/multiversx/mx-chain-core-go/core/atomic"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"
	crypto "github.com/multiversx/mx-chain-crypto-go"
	"github.com/multiversx/mx-chain-crypto-go/signing"
	"github.com/multiversx/mx-chain-crypto-go/signing/mcl"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/consensus"
	"github.com/multiversx/mx-chain-go/consensus/mock"
	"github.com/multiversx/mx-chain-go/consensus/spos"
	"github.com/multiversx/mx-chain-go/consensus/spos/bls"
	v2 "github.com/multiversx/mx-chain-go/consensus/spos/bls/v2"
	"github.com/multiversx/mx-chain-go/dataRetriever/blockchain"
	"github.com/multiversx/mx-chain-go/p2p"
	"github.com/multiversx/mx-chain-go/p2p/factory"
	"github.com/multiversx/mx-chain-go/sharding/nodesCoordinator"
	"github.com/multiversx/mx-chain-go/testscommon"
	consensusMocks "github.com/multiversx/mx-chain-go/testscommon/consensus"
	"github.com/multiversx/mx-chain-go/testscommon/consensus/initializers"
	"github.com/multiversx/mx-chain-go/testscommon/cryptoMocks"
	"github.com/multiversx/mx-chain-go/testscommon/dataRetriever"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	"github.com/multiversx/mx-chain-go/testscommon/p2pmocks"
	"github.com/multiversx/mx-chain-go/testscommon/round"
	"github.com/multiversx/mx-chain-go/testscommon/shardingMocks"
	"github.com/multiversx/mx-chain-go/testscommon/statusHandler"
)

func initSubroundEndRoundWithContainer(
	container *spos.ConsensusCore,
	appStatusHandler core.AppStatusHandler,
) v2.SubroundEndRound {
	ch := make(chan bool, 1)
	consensusState := initializers.InitConsensusStateWithNodesCoordinator(container.NodesCoordinator())
	sr, _ := spos.NewSubround(
		bls.SrSignature,
		bls.SrEndRound,
		-1,
		roundTimeDuration,
		0.85,
		0.95,
		"(END_ROUND)",
		consensusState,
		ch,
		executeStoredMessages,
		container,
		chainID,
		currentPid,
		appStatusHandler,
	)
	sr.SetHeader(&block.HeaderV2{
		Header: createDefaultHeader(),
	})

	srEndRound, _ := v2.NewSubroundEndRound(
		sr,
		v2.ProcessingThresholdPercent,
		appStatusHandler,
		&testscommon.SentSignatureTrackerStub{},
		&consensusMocks.SposWorkerMock{
			ConsensusMetricsCalled: func() spos.ConsensusMetricsHandler {
				consensusMetrics, _ := spos.NewConsensusMetrics(sr.AppStatusHandler())
				return consensusMetrics
			},
		},
	)

	return srEndRound
}

func initSubroundEndRoundWithContainerAndConsensusState(
	container *spos.ConsensusCore,
	appStatusHandler core.AppStatusHandler,
	consensusState *spos.ConsensusState,
) v2.SubroundEndRound {
	ch := make(chan bool, 1)
	sr, _ := spos.NewSubround(
		bls.SrSignature,
		bls.SrEndRound,
		-1,
		roundTimeDuration,
		0.85,
		0.95,
		"(END_ROUND)",
		consensusState,
		ch,
		executeStoredMessages,
		container,
		chainID,
		currentPid,
		appStatusHandler,
	)
	sr.SetHeader(&block.HeaderV2{
		Header: createDefaultHeader(),
	})

	srEndRound, _ := v2.NewSubroundEndRound(
		sr,
		v2.ProcessingThresholdPercent,
		appStatusHandler,
		&testscommon.SentSignatureTrackerStub{},
		&consensusMocks.SposWorkerMock{
			ConsensusMetricsCalled: func() spos.ConsensusMetricsHandler {
				consensusMetrics, _ := spos.NewConsensusMetrics(sr.AppStatusHandler())
				return consensusMetrics
			},
		},
	)

	return srEndRound
}

func initSubroundEndRound(appStatusHandler core.AppStatusHandler) v2.SubroundEndRound {
	container := consensusMocks.InitConsensusCore()
	sr := initSubroundEndRoundWithContainer(container, appStatusHandler)
	sr.SetHeader(&block.HeaderV2{
		Header: createDefaultHeader(),
	})
	return sr
}

func TestNewSubroundEndRound(t *testing.T) {
	t.Parallel()

	container := consensusMocks.InitConsensusCore()
	consensusState := initializers.InitConsensusState()
	ch := make(chan bool, 1)
	sr, _ := spos.NewSubround(
		bls.SrSignature,
		bls.SrEndRound,
		-1,
		roundTimeDuration,
		0.85,
		0.95,
		"(END_ROUND)",
		consensusState,
		ch,
		executeStoredMessages,
		container,
		chainID,
		currentPid,
		&statusHandler.AppStatusHandlerStub{},
	)

	t.Run("nil subround should error", func(t *testing.T) {
		t.Parallel()

		srEndRound, err := v2.NewSubroundEndRound(
			nil,
			v2.ProcessingThresholdPercent,
			&statusHandler.AppStatusHandlerStub{},
			&testscommon.SentSignatureTrackerStub{},
			&consensusMocks.SposWorkerMock{},
		)

		assert.Nil(t, srEndRound)
		assert.Equal(t, spos.ErrNilSubround, err)
	})
	t.Run("nil app status handler should error", func(t *testing.T) {
		t.Parallel()

		srEndRound, err := v2.NewSubroundEndRound(
			sr,
			v2.ProcessingThresholdPercent,
			nil,
			&testscommon.SentSignatureTrackerStub{},
			&consensusMocks.SposWorkerMock{},
		)

		assert.Nil(t, srEndRound)
		assert.Equal(t, spos.ErrNilAppStatusHandler, err)
	})
	t.Run("nil sent signatures tracker should error", func(t *testing.T) {
		t.Parallel()

		srEndRound, err := v2.NewSubroundEndRound(
			sr,
			v2.ProcessingThresholdPercent,
			&statusHandler.AppStatusHandlerStub{},
			nil,
			&consensusMocks.SposWorkerMock{},
		)

		assert.Nil(t, srEndRound)
		assert.Equal(t, v2.ErrNilSentSignatureTracker, err)
	})
	t.Run("nil worker should error", func(t *testing.T) {
		t.Parallel()

		srEndRound, err := v2.NewSubroundEndRound(
			sr,
			v2.ProcessingThresholdPercent,
			&statusHandler.AppStatusHandlerStub{},
			&testscommon.SentSignatureTrackerStub{},
			nil,
		)

		assert.Nil(t, srEndRound)
		assert.Equal(t, spos.ErrNilWorker, err)
	})
}

func TestSubroundEndRound_NewSubroundEndRoundNilBlockChainShouldFail(t *testing.T) {
	t.Parallel()

	container := consensusMocks.InitConsensusCore()
	consensusState := initializers.InitConsensusState()
	ch := make(chan bool, 1)

	sr, _ := spos.NewSubround(
		bls.SrSignature,
		bls.SrEndRound,
		-1,
		roundTimeDuration,
		0.85,
		0.95,
		"(END_ROUND)",
		consensusState,
		ch,
		executeStoredMessages,
		container,
		chainID,
		currentPid,
		&statusHandler.AppStatusHandlerStub{},
	)
	container.SetBlockchain(nil)
	srEndRound, err := v2.NewSubroundEndRound(
		sr,
		v2.ProcessingThresholdPercent,
		&statusHandler.AppStatusHandlerStub{},
		&testscommon.SentSignatureTrackerStub{},
		&consensusMocks.SposWorkerMock{},
	)

	assert.True(t, check.IfNil(srEndRound))
	assert.Equal(t, spos.ErrNilBlockChain, err)
}

func TestSubroundEndRound_NewSubroundEndRoundNilBlockProcessorShouldFail(t *testing.T) {
	t.Parallel()

	container := consensusMocks.InitConsensusCore()
	consensusState := initializers.InitConsensusState()
	ch := make(chan bool, 1)

	sr, _ := spos.NewSubround(
		bls.SrSignature,
		bls.SrEndRound,
		-1,
		roundTimeDuration,
		0.85,
		0.95,
		"(END_ROUND)",
		consensusState,
		ch,
		executeStoredMessages,
		container,
		chainID,
		currentPid,
		&statusHandler.AppStatusHandlerStub{},
	)
	container.SetBlockProcessor(nil)
	srEndRound, err := v2.NewSubroundEndRound(
		sr,
		v2.ProcessingThresholdPercent,
		&statusHandler.AppStatusHandlerStub{},
		&testscommon.SentSignatureTrackerStub{},
		&consensusMocks.SposWorkerMock{},
	)

	assert.True(t, check.IfNil(srEndRound))
	assert.Equal(t, spos.ErrNilBlockProcessor, err)
}

func TestSubroundEndRound_NewSubroundEndRoundNilConsensusStateShouldFail(t *testing.T) {
	t.Parallel()

	container := consensusMocks.InitConsensusCore()
	consensusState := initializers.InitConsensusState()
	ch := make(chan bool, 1)

	sr, _ := spos.NewSubround(
		bls.SrSignature,
		bls.SrEndRound,
		-1,
		roundTimeDuration,
		0.85,
		0.95,
		"(END_ROUND)",
		consensusState,
		ch,
		executeStoredMessages,
		container,
		chainID,
		currentPid,
		&statusHandler.AppStatusHandlerStub{},
	)

	sr.ConsensusStateHandler = nil
	srEndRound, err := v2.NewSubroundEndRound(
		sr,
		v2.ProcessingThresholdPercent,
		&statusHandler.AppStatusHandlerStub{},
		&testscommon.SentSignatureTrackerStub{},
		&consensusMocks.SposWorkerMock{},
	)

	assert.True(t, check.IfNil(srEndRound))
	assert.Equal(t, spos.ErrNilConsensusState, err)
}

func TestSubroundEndRound_NewSubroundEndRoundNilMultiSignerContainerShouldFail(t *testing.T) {
	t.Parallel()

	container := consensusMocks.InitConsensusCore()
	consensusState := initializers.InitConsensusState()
	ch := make(chan bool, 1)

	sr, _ := spos.NewSubround(
		bls.SrSignature,
		bls.SrEndRound,
		-1,
		roundTimeDuration,
		0.85,
		0.95,
		"(END_ROUND)",
		consensusState,
		ch,
		executeStoredMessages,
		container,
		chainID,
		currentPid,
		&statusHandler.AppStatusHandlerStub{},
	)
	container.SetMultiSignerContainer(nil)
	srEndRound, err := v2.NewSubroundEndRound(
		sr,
		v2.ProcessingThresholdPercent,
		&statusHandler.AppStatusHandlerStub{},
		&testscommon.SentSignatureTrackerStub{},
		&consensusMocks.SposWorkerMock{},
	)

	assert.True(t, check.IfNil(srEndRound))
	assert.Equal(t, spos.ErrNilMultiSignerContainer, err)
}

func TestSubroundEndRound_NewSubroundEndRoundNilRoundHandlerShouldFail(t *testing.T) {
	t.Parallel()

	container := consensusMocks.InitConsensusCore()
	consensusState := initializers.InitConsensusState()
	ch := make(chan bool, 1)

	sr, _ := spos.NewSubround(
		bls.SrSignature,
		bls.SrEndRound,
		-1,
		roundTimeDuration,
		0.85,
		0.95,
		"(END_ROUND)",
		consensusState,
		ch,
		executeStoredMessages,
		container,
		chainID,
		currentPid,
		&statusHandler.AppStatusHandlerStub{},
	)
	container.SetRoundHandler(nil)
	srEndRound, err := v2.NewSubroundEndRound(
		sr,
		v2.ProcessingThresholdPercent,
		&statusHandler.AppStatusHandlerStub{},
		&testscommon.SentSignatureTrackerStub{},
		&consensusMocks.SposWorkerMock{},
	)

	assert.True(t, check.IfNil(srEndRound))
	assert.Equal(t, spos.ErrNilRoundHandler, err)
}

func TestSubroundEndRound_NewSubroundEndRoundNilSyncTimerShouldFail(t *testing.T) {
	t.Parallel()

	container := consensusMocks.InitConsensusCore()
	consensusState := initializers.InitConsensusState()
	ch := make(chan bool, 1)

	sr, _ := spos.NewSubround(
		bls.SrSignature,
		bls.SrEndRound,
		-1,
		roundTimeDuration,
		0.85,
		0.95,
		"(END_ROUND)",
		consensusState,
		ch,
		executeStoredMessages,
		container,
		chainID,
		currentPid,
		&statusHandler.AppStatusHandlerStub{},
	)
	container.SetSyncTimer(nil)
	srEndRound, err := v2.NewSubroundEndRound(
		sr,
		v2.ProcessingThresholdPercent,
		&statusHandler.AppStatusHandlerStub{},
		&testscommon.SentSignatureTrackerStub{},
		&consensusMocks.SposWorkerMock{},
	)

	assert.True(t, check.IfNil(srEndRound))
	assert.Equal(t, spos.ErrNilSyncTimer, err)
}

func TestSubroundEndRound_NewSubroundEndRoundShouldWork(t *testing.T) {
	t.Parallel()

	container := consensusMocks.InitConsensusCore()
	consensusState := initializers.InitConsensusState()
	ch := make(chan bool, 1)

	sr, _ := spos.NewSubround(
		bls.SrSignature,
		bls.SrEndRound,
		-1,
		roundTimeDuration,
		0.85,
		0.95,
		"(END_ROUND)",
		consensusState,
		ch,
		executeStoredMessages,
		container,
		chainID,
		currentPid,
		&statusHandler.AppStatusHandlerStub{},
	)

	srEndRound, err := v2.NewSubroundEndRound(
		sr,
		v2.ProcessingThresholdPercent,
		&statusHandler.AppStatusHandlerStub{},
		&testscommon.SentSignatureTrackerStub{},
		&consensusMocks.SposWorkerMock{},
	)

	assert.False(t, check.IfNil(srEndRound))
	assert.Nil(t, err)
}

func TestSubroundEndRound_DoEndRoundJobNilHeaderShouldFail(t *testing.T) {
	t.Parallel()

	container := consensusMocks.InitConsensusCore()
	sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
	sr.SetHeader(nil)

	r := sr.DoEndRoundJob()
	assert.False(t, r)
}

func TestSubroundEndRound_DoEndRoundJobErrAggregatingSigShouldFail(t *testing.T) {
	t.Parallel()
	container := consensusMocks.InitConsensusCore()
	sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

	signingHandler := &consensusMocks.SigningHandlerStub{
		AggregateSigsCalled: func(bitmap []byte, epoch uint32) ([]byte, error) {
			return nil, crypto.ErrNilHasher
		},
	}
	container.SetSigningHandler(signingHandler)

	sr.SetHeader(&block.Header{})

	sr.SetSelfPubKey("A")

	assert.True(t, sr.IsSelfLeader())
	r := sr.DoEndRoundJob()
	assert.False(t, r)
}

func TestSubroundEndRound_DoEndRoundJobErrCommitBlockShouldFail(t *testing.T) {
	t.Parallel()

	container := consensusMocks.InitConsensusCore()
	sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
	sr.SetSelfPubKey("A")

	blProcMock := consensusMocks.InitBlockProcessorMock(container.Marshalizer())
	blProcMock.CommitBlockCalled = func(
		header data.HeaderHandler,
		body data.BodyHandler,
	) error {
		return blockchain.ErrHeaderUnitNil
	}

	container.SetBlockProcessor(blProcMock)
	sr.SetHeader(&block.Header{})

	r := sr.DoEndRoundJob()
	assert.False(t, r)
}

func TestSubroundEndRound_DoEndRoundJobErrTimeIsOutShouldFail(t *testing.T) {
	t.Parallel()

	container := consensusMocks.InitConsensusCore()
	sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
	sr.SetSelfPubKey("A")

	remainingTime := -time.Millisecond
	roundHandlerMock := &round.RoundHandlerMock{
		RemainingTimeCalled: func(startTime time.Time, maxTime time.Duration) time.Duration {
			return remainingTime
		},
	}

	container.SetRoundHandler(roundHandlerMock)
	sr.SetHeader(&block.Header{})

	r := sr.DoEndRoundJob()
	assert.False(t, r)
}

func TestSubroundEndRound_DoEndRoundJobAllOK(t *testing.T) {
	t.Parallel()

	container := consensusMocks.InitConsensusCore()
	container.SetEquivalentProofsPool(&dataRetriever.ProofsPoolMock{
		HasProofCalled: func(shardID uint32, headerHash []byte) bool {
			return true
		},
	})
	sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
	sr.SetSelfPubKey("A")

	sr.SetHeader(&block.Header{})

	for _, participant := range sr.ConsensusGroup() {
		_ = sr.SetJobDone(participant, bls.SrSignature, true)
	}

	r := sr.DoEndRoundJob()
	assert.True(t, r)
}

func TestSubroundEndRound_DoEndRoundConsensusCheckShouldReturnFalseWhenRoundIsCanceled(t *testing.T) {
	t.Parallel()

	sr := initSubroundEndRound(&statusHandler.AppStatusHandlerStub{})
	sr.SetRoundCanceled(true)

	ok := sr.DoEndRoundConsensusCheck()
	assert.False(t, ok)
}

func TestSubroundEndRound_DoEndRoundConsensusCheckShouldReturnTrueWhenRoundIsFinished(t *testing.T) {
	t.Parallel()

	sr := initSubroundEndRound(&statusHandler.AppStatusHandlerStub{})
	sr.SetStatus(bls.SrEndRound, spos.SsFinished)

	ok := sr.DoEndRoundConsensusCheck()
	assert.True(t, ok)
}

func TestSubroundEndRound_DoEndRoundConsensusCheckShouldReturnFalseWhenRoundIsNotFinished(t *testing.T) {
	t.Parallel()

	sr := initSubroundEndRound(&statusHandler.AppStatusHandlerStub{})

	ok := sr.DoEndRoundConsensusCheck()
	assert.False(t, ok)
}

func TestSubroundEndRound_CheckSignaturesValidityShouldErrNilSignature(t *testing.T) {
	t.Parallel()

	sr := initSubroundEndRound(&statusHandler.AppStatusHandlerStub{})

	bitmap := make([]byte, len(sr.ConsensusGroup())/8+1)
	bitmap[0] = 0x77
	bitmap[1] = 0x01
	err := sr.CheckSignaturesValidity(bitmap)

	assert.Equal(t, spos.ErrNilSignature, err)
}

func TestSubroundEndRound_CheckSignaturesValidityShouldReturnNil(t *testing.T) {
	t.Parallel()

	sr := initSubroundEndRound(&statusHandler.AppStatusHandlerStub{})

	for _, pubKey := range sr.ConsensusGroup() {
		_ = sr.SetJobDone(pubKey, bls.SrSignature, true)
	}

	bitmap := make([]byte, len(sr.ConsensusGroup())/8+1)
	bitmap[0] = 0x77
	bitmap[1] = 0x01

	err := sr.CheckSignaturesValidity(bitmap)
	require.Nil(t, err)
}

func TestSubroundEndRound_CreateAndBroadcastProofShouldBeCalled(t *testing.T) {
	t.Parallel()

	chanRcv := make(chan bool, 1)
	leaderSigInHdr := []byte("leader sig")
	container := consensusMocks.InitConsensusCore()
	messenger := &consensusMocks.BroadcastMessengerMock{
		BroadcastEquivalentProofCalled: func(proof data.HeaderProofHandler, pkBytes []byte) error {
			chanRcv <- true
			return nil
		},
	}
	container.SetBroadcastMessenger(messenger)
	sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
	sr.SetHeader(&block.Header{LeaderSignature: leaderSigInHdr})
	sr.CreateAndBroadcastProof([]byte("sig"), []byte("bitmap"))

	select {
	case <-chanRcv:
	case <-time.After(100 * time.Millisecond):
		assert.Fail(t, "broadcast not called")
	}
}

func TestSubroundEndRound_ReceivedProof(t *testing.T) {
	t.Parallel()

	t.Run("should work", func(t *testing.T) {
		t.Parallel()

		hdr := &block.Header{Nonce: 37}
		container := consensusMocks.InitConsensusCore()
		wasCommitBlockCalled := false
		bp := &testscommon.BlockProcessorStub{
			CommitBlockCalled: func(header data.HeaderHandler, body data.BodyHandler) error {
				wasCommitBlockCalled = true
				return nil
			},
		}
		proofsPool := &dataRetriever.ProofsPoolMock{
			HasProofCalled: func(shardID uint32, headerHash []byte) bool {
				return true // skip signatures waiting
			},
		}
		container.SetBlockProcessor(bp)
		container.SetEquivalentProofsPool(proofsPool)
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		sr.SetHeader(hdr)
		sr.AddReceivedHeader(hdr)

		sr.SetStatus(2, spos.SsFinished)
		sr.SetStatus(3, spos.SsNotFinished)

		headerHash := []byte("hash")
		sr.SetData(headerHash)
		proof := &block.HeaderProof{
			HeaderHash: headerHash,
		}
		sr.ReceivedProof(proof)
		require.True(t, wasCommitBlockCalled)
	})
	t.Run("should early return when job is already done", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		bp := &testscommon.BlockProcessorStub{
			CommitBlockCalled: func(header data.HeaderHandler, body data.BodyHandler) error {
				require.Fail(t, "should have not been called")
				return nil
			},
		}
		container.SetBlockProcessor(bp)
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		_ = sr.SetJobDone(sr.SelfPubKey(), sr.Current(), true)

		sr.ReceivedProof(&block.HeaderProof{})
	})
	t.Run("should early return when header is nil", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		bp := &testscommon.BlockProcessorStub{
			CommitBlockCalled: func(header data.HeaderHandler, body data.BodyHandler) error {
				require.Fail(t, "should have not been called")
				return nil
			},
		}
		container.SetBlockProcessor(bp)
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		sr.SetHeader(nil)

		proof := &block.HeaderProof{}

		sr.ReceivedProof(proof)
	})
	t.Run("should early return when header is not for current consensus", func(t *testing.T) {
		t.Parallel()

		hdr := &block.Header{Nonce: 37}
		container := consensusMocks.InitConsensusCore()
		bp := &testscommon.BlockProcessorStub{
			CommitBlockCalled: func(header data.HeaderHandler, body data.BodyHandler) error {
				require.Fail(t, "should have not been called")
				return nil
			},
		}
		container.SetBlockProcessor(bp)
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		sr.SetHeader(hdr)
		sr.AddReceivedHeader(hdr)

		proof := &block.HeaderProof{}
		sr.ReceivedProof(proof)
	})
	t.Run("should early return when proof is not valid", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()

		headerSigVerifier := &consensusMocks.HeaderSigVerifierMock{
			VerifyLeaderSignatureCalled: func(header data.HeaderHandler) error {
				return errors.New("error")
			},
		}
		bp := &testscommon.BlockProcessorStub{
			CommitBlockCalled: func(header data.HeaderHandler, body data.BodyHandler) error {
				require.Fail(t, "should have not been called")
				return nil
			},
		}

		container.SetHeaderSigVerifier(headerSigVerifier)
		container.SetBlockProcessor(bp)
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		proof := &block.HeaderProof{}
		sr.ReceivedProof(proof)
	})
	t.Run("should early return when consensus data is not set", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		bp := &testscommon.BlockProcessorStub{
			CommitBlockCalled: func(header data.HeaderHandler, body data.BodyHandler) error {
				require.Fail(t, "should have not been called")
				return nil
			},
		}
		container.SetBlockProcessor(bp)
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		sr.SetData(nil)

		proof := &block.HeaderProof{}
		sr.ReceivedProof(proof)
	})
	t.Run("should early return when sender is not in consensus group", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		bp := &testscommon.BlockProcessorStub{
			CommitBlockCalled: func(header data.HeaderHandler, body data.BodyHandler) error {
				require.Fail(t, "should have not been called")
				return nil
			},
		}
		container.SetBlockProcessor(bp)
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		proof := &block.HeaderProof{}
		sr.ReceivedProof(proof)
	})
	t.Run("should early return when sender is self", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		bp := &testscommon.BlockProcessorStub{
			CommitBlockCalled: func(header data.HeaderHandler, body data.BodyHandler) error {
				require.Fail(t, "should have not been called")
				return nil
			},
		}
		container.SetBlockProcessor(bp)
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		sr.SetSelfPubKey("A")

		proof := &block.HeaderProof{}
		sr.ReceivedProof(proof)
	})
	t.Run("should early return when different data is received", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		bp := &testscommon.BlockProcessorStub{
			CommitBlockCalled: func(header data.HeaderHandler, body data.BodyHandler) error {
				require.Fail(t, "should have not been called")
				return nil
			},
		}
		container.SetBlockProcessor(bp)
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		sr.SetData([]byte("Y"))

		proof := &block.HeaderProof{}
		sr.ReceivedProof(proof)
	})
	t.Run("should early return when proof already received", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		enableEpochsHandler := &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
				return flag == common.AndromedaFlag
			},
		}
		container.SetEnableEpochsHandler(enableEpochsHandler)

		container.SetEquivalentProofsPool(&dataRetriever.ProofsPoolMock{
			HasProofCalled: func(shardID uint32, headerHash []byte) bool {
				return true
			},
		})

		bp := &testscommon.BlockProcessorStub{
			CommitBlockCalled: func(header data.HeaderHandler, body data.BodyHandler) error {
				require.Fail(t, "should have not been called")
				return nil
			},
		}
		container.SetBlockProcessor(bp)

		ch := make(chan bool, 1)
		consensusState := initializers.InitConsensusState()
		sr, _ := spos.NewSubround(
			bls.SrSignature,
			bls.SrEndRound,
			-1,
			roundTimeDuration,
			0.85,
			0.95,
			"(END_ROUND)",
			consensusState,
			ch,
			executeStoredMessages,
			container,
			chainID,
			currentPid,
			&statusHandler.AppStatusHandlerStub{},
		)
		sr.SetHeader(&block.HeaderV2{
			Header: createDefaultHeader(),
		})

		srEndRound, _ := v2.NewSubroundEndRound(
			sr,
			v2.ProcessingThresholdPercent,
			&statusHandler.AppStatusHandlerStub{},
			&testscommon.SentSignatureTrackerStub{},
			&consensusMocks.SposWorkerMock{},
		)

		proof := &block.HeaderProof{}
		srEndRound.ReceivedProof(proof)
	})
}

func TestSubroundEndRound_IsOutOfTimeShouldReturnFalse(t *testing.T) {
	t.Parallel()

	sr := initSubroundEndRound(&statusHandler.AppStatusHandlerStub{})

	res := sr.IsOutOfTime()
	assert.False(t, res)
}

func TestSubroundEndRound_IsOutOfTimeShouldReturnTrue(t *testing.T) {
	t.Parallel()

	// update roundHandler's mock, so it will calculate for real the duration
	container := consensusMocks.InitConsensusCore()
	roundHandler := round.RoundHandlerMock{RemainingTimeCalled: func(startTime time.Time, maxTime time.Duration) time.Duration {
		currentTime := time.Now()
		elapsedTime := currentTime.Sub(startTime)
		remainingTime := maxTime - elapsedTime

		return remainingTime
	}}
	container.SetRoundHandler(&roundHandler)
	sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

	sr.SetRoundTimeStamp(time.Now().AddDate(0, 0, -1))

	res := sr.IsOutOfTime()
	assert.True(t, res)
}

func TestVerifyNodesOnAggSigVerificationFail(t *testing.T) {
	t.Parallel()

	t.Run("fail to get signature share", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		signingHandler := &consensusMocks.SigningHandlerStub{
			SignatureShareCalled: func(index uint16) ([]byte, error) {
				return nil, expectedErr
			},
		}

		container.SetSigningHandler(signingHandler)

		sr.SetHeader(&block.Header{})
		leader, err := sr.GetLeader()
		require.Nil(t, err)
		_ = sr.SetJobDone(leader, bls.SrSignature, true)

		// New behavior: logs error and continues, so we expect nil error here
		_, err = sr.VerifyNodesOnAggSigFail(context.TODO())
		require.Nil(t, err)
	})

	t.Run("fail to verify signature share, job done will be set to false", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		signingHandler := &consensusMocks.SigningHandlerStub{
			SignatureShareCalled: func(index uint16) ([]byte, error) {
				return nil, nil
			},
			VerifySignatureShareCalled: func(index uint16, sig, msg []byte, epoch uint32) error {
				return expectedErr
			},
		}

		sr.SetHeader(&block.Header{})
		leader, err := sr.GetLeader()
		require.Nil(t, err)
		_ = sr.SetJobDone(leader, bls.SrSignature, true)
		container.SetSigningHandler(signingHandler)
		_, err = sr.VerifyNodesOnAggSigFail(context.TODO())
		require.Nil(t, err)

		isJobDone, err := sr.JobDone(leader, bls.SrSignature)
		require.Nil(t, err)
		require.False(t, isJobDone)
	})

	t.Run("fail to verify signature share, an element will return an error on SignatureShare, should not panic", func(t *testing.T) {
		t.Parallel()
		container := consensusMocks.InitConsensusCore()
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		signingHandler := &consensusMocks.SigningHandlerStub{
			SignatureShareCalled: func(index uint16) ([]byte, error) {
				if index < 8 {
					return nil, nil
				}
				return nil, expectedErr
			},
			VerifySignatureShareCalled: func(index uint16, sig, msg []byte, epoch uint32) error {
				time.Sleep(100 * time.Millisecond)
				return expectedErr
			},
			VerifyCalled: func(msg, bitmap []byte, epoch uint32) error {
				return nil
			},
		}
		container.SetSigningHandler(signingHandler)

		sr.SetHeader(&block.Header{})
		_ = sr.SetJobDone(sr.ConsensusGroup()[0], bls.SrSignature, true)
		_ = sr.SetJobDone(sr.ConsensusGroup()[1], bls.SrSignature, true)
		_ = sr.SetJobDone(sr.ConsensusGroup()[2], bls.SrSignature, true)
		_ = sr.SetJobDone(sr.ConsensusGroup()[3], bls.SrSignature, true)
		_ = sr.SetJobDone(sr.ConsensusGroup()[4], bls.SrSignature, true)
		_ = sr.SetJobDone(sr.ConsensusGroup()[5], bls.SrSignature, true)
		_ = sr.SetJobDone(sr.ConsensusGroup()[6], bls.SrSignature, true)
		_ = sr.SetJobDone(sr.ConsensusGroup()[7], bls.SrSignature, true)
		_ = sr.SetJobDone(sr.ConsensusGroup()[8], bls.SrSignature, true)
		go func() {
			defer func() {
				if r := recover(); r != nil {
					t.Error("Should not panic")
				}
			}()
			invalidSigners, err := sr.VerifyNodesOnAggSigFail(context.TODO())
			time.Sleep(200 * time.Millisecond)
			// New behavior: logs error and continues, so we expect nil error
			require.Nil(t, err)
			// invalidSigners might contain those that failed verification (index < 8 failed VerifySignatureShareCalled)
			// expectedErr in VerifySignatureShareCalled means they consider it invalid?
			// The stub says `return expectedErr`.
			// In `verifyNodesOnAggSigFail`, if verifySignature returns error, it adds to invalidPubKeys.
			// So invalidSigners should NOT be nil.
			require.NotNil(t, invalidSigners)
		}()
		time.Sleep(time.Second)

	})

	t.Run("should work", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		signingHandler := &consensusMocks.SigningHandlerStub{
			SignatureShareCalled: func(index uint16) ([]byte, error) {
				return nil, nil
			},
			VerifySignatureShareCalled: func(index uint16, sig, msg []byte, epoch uint32) error {
				return nil
			},
			VerifyCalled: func(msg, bitmap []byte, epoch uint32) error {
				return nil
			},
		}
		container.SetSigningHandler(signingHandler)

		sr.SetHeader(&block.Header{})
		_ = sr.SetJobDone(sr.ConsensusGroup()[0], bls.SrSignature, true)
		_ = sr.SetJobDone(sr.ConsensusGroup()[1], bls.SrSignature, true)
		invalidSigners, err := sr.VerifyNodesOnAggSigFail(context.TODO())
		require.Nil(t, err)
		require.NotNil(t, invalidSigners)
	})

	t.Run("concurrency stress test with worker pool", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()

		// Expand consensus group to 100 nodes (larger than maxParallelVerifications=50)
		nodes := make([]string, 100)
		for i := 0; i < 100; i++ {
			nodes[i] = fmt.Sprintf("node_%d", i)
		}

		consensusState := initializers.InitConsensusStateWithArgsVerifySignature(&testscommon.KeysHandlerStub{}, nodes)
		sr := initSubroundEndRoundWithContainerAndConsensusState(container, &statusHandler.AppStatusHandlerStub{}, consensusState)

		signingHandler := &consensusMocks.SigningHandlerStub{
			SignatureShareCalled: func(index uint16) ([]byte, error) {
				return []byte("signature"), nil
			},
			VerifySignatureShareCalled: func(index uint16, sig, msg []byte, epoch uint32) error {
				// Simulate work to force concurrency
				time.Sleep(10 * time.Millisecond)
				// Fail for even indices
				if index%2 == 0 {
					return errors.New("invalid signature")
				}
				return nil
			},
			VerifyCalled: func(msg, bitmap []byte, epoch uint32) error {
				return nil
			},
		}
		container.SetSigningHandler(signingHandler)

		sr.SetHeader(&block.Header{})
		// Mark all as done
		for _, pk := range sr.ConsensusGroup() {
			_ = sr.SetJobDone(pk, bls.SrSignature, true)
		}

		invalidSigners, err := sr.VerifyNodesOnAggSigFail(context.TODO())
		require.Nil(t, err)

		// Verification
		// We expect half of the consensus group (the even indices) to be invalid.
		// Note: indices are 0 to len-1.
		consensusGroup := sr.ConsensusGroup()
		require.Equal(t, 100, len(consensusGroup))
		expectedInvalidCount := (len(consensusGroup) + 1) / 2 // approx half
		require.GreaterOrEqual(t, len(invalidSigners), expectedInvalidCount-1)
	})

	t.Run("context cancellation should exclude unverified validators", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()

		nodes := make([]string, 50)
		for i := 0; i < 50; i++ {
			nodes[i] = fmt.Sprintf("node_%d", i)
		}

		consensusState := initializers.InitConsensusStateWithArgsVerifySignature(&testscommon.KeysHandlerStub{}, nodes)
		sr := initSubroundEndRoundWithContainerAndConsensusState(container, &statusHandler.AppStatusHandlerStub{}, consensusState)

		signingHandler := &consensusMocks.SigningHandlerStub{
			SignatureShareCalled: func(index uint16) ([]byte, error) {
				return []byte("signature"), nil
			},
			VerifySignatureShareCalled: func(index uint16, sig, msg []byte, epoch uint32) error {
				// Slow verification to ensure context cancels before all are processed
				time.Sleep(50 * time.Millisecond)
				return nil
			},
		}
		container.SetSigningHandler(signingHandler)

		sr.SetHeader(&block.Header{})
		for _, pk := range sr.ConsensusGroup() {
			_ = sr.SetJobDone(pk, bls.SrSignature, true)
		}

		// Cancel context almost immediately so most validators won't be verified
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
		defer cancel()

		_, err := sr.VerifyNodesOnAggSigFail(ctx)
		require.Nil(t, err)

		// After the sweep, all validators that were not individually verified
		// should have JobDone=false. Count remaining valid ones.
		numStillValid := 0
		for _, pk := range sr.ConsensusGroup() {
			isJobDone, errJob := sr.JobDone(pk, bls.SrSignature)
			require.Nil(t, errJob)
			if isJobDone {
				numStillValid++
			}
		}

		require.Less(t, numStillValid, len(sr.ConsensusGroup()))
	})

	t.Run("signature share retrieval failure should exclude validator", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		signingHandler := &consensusMocks.SigningHandlerStub{
			SignatureShareCalled: func(index uint16) ([]byte, error) {
				return nil, expectedErr
			},
		}
		container.SetSigningHandler(signingHandler)

		sr.SetHeader(&block.Header{})
		leader, err := sr.GetLeader()
		require.Nil(t, err)
		_ = sr.SetJobDone(leader, bls.SrSignature, true)

		_, err = sr.VerifyNodesOnAggSigFail(context.TODO())
		require.Nil(t, err)

		// The leader's signature share couldn't be retrieved, so it was never
		// positively verified. The sweep should have set JobDone=false.
		isJobDone, err := sr.JobDone(leader, bls.SrSignature)
		require.Nil(t, err)
		require.False(t, isJobDone)
	})
}

func TestComputeAddSigOnValidNodes(t *testing.T) {
	t.Parallel()

	t.Run("invalid number of valid sig shares", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		sr.SetHeader(&block.Header{})
		sr.SetThreshold(bls.SrSignature, 2)

		_, _, err := sr.ComputeAggSigOnValidNodes()
		require.True(t, errors.Is(err, spos.ErrInvalidNumSigShares))
	})

	t.Run("invalid number of valid sig shares, with fallback validation", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		container.SetFallbackHeaderValidator(&testscommon.FallBackHeaderValidatorStub{
			ShouldApplyFallbackValidationCalled: func(headerHandler data.HeaderHandler) bool {
				return true
			},
		})

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		sr.SetHeader(&block.Header{})
		sr.SetFallbackThreshold(bls.SrSignature, 2)

		_, _, err := sr.ComputeAggSigOnValidNodes()
		require.True(t, errors.Is(err, spos.ErrInvalidNumSigShares))
	})

	t.Run("fail to created aggregated sig", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		signingHandler := &consensusMocks.SigningHandlerStub{
			AggregateSigsCalled: func(bitmap []byte, epoch uint32) ([]byte, error) {
				return nil, expectedErr
			},
		}
		container.SetSigningHandler(signingHandler)

		sr.SetHeader(&block.Header{})
		for _, participant := range sr.ConsensusGroup() {
			_ = sr.SetJobDone(participant, bls.SrSignature, true)
		}

		_, _, err := sr.ComputeAggSigOnValidNodes()
		require.Equal(t, expectedErr, err)
	})

	t.Run("fail to set aggregated sig", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		signingHandler := &consensusMocks.SigningHandlerStub{
			SetAggregatedSigCalled: func(_ []byte) error {
				return expectedErr
			},
		}
		container.SetSigningHandler(signingHandler)
		sr.SetHeader(&block.Header{})
		for _, participant := range sr.ConsensusGroup() {
			_ = sr.SetJobDone(participant, bls.SrSignature, true)
		}

		_, _, err := sr.ComputeAggSigOnValidNodes()
		require.Equal(t, expectedErr, err)
	})

	t.Run("should work", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		sr.SetHeader(&block.Header{})
		for _, participant := range sr.ConsensusGroup() {
			_ = sr.SetJobDone(participant, bls.SrSignature, true)
		}

		bitmap, sig, err := sr.ComputeAggSigOnValidNodes()
		require.NotNil(t, bitmap)
		require.NotNil(t, sig)
		require.Nil(t, err)
	})
}

func TestSubroundEndRound_DoEndRoundJobByNode(t *testing.T) {
	t.Parallel()

	t.Run("equivalent messages flag enabled and message already received", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		enableEpochsHandler := &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
				return flag == common.AndromedaFlag
			},
		}
		container.SetEnableEpochsHandler(enableEpochsHandler)

		wasHasEquivalentProofCalled := false
		container.SetEquivalentProofsPool(&dataRetriever.ProofsPoolMock{
			HasProofCalled: func(shardID uint32, headerHash []byte) bool {
				wasHasEquivalentProofCalled = true
				return true
			},
		})

		ch := make(chan bool, 1)
		consensusState := initializers.InitConsensusState()
		sr, _ := spos.NewSubround(
			bls.SrSignature,
			bls.SrEndRound,
			-1,
			roundTimeDuration,
			0.85,
			0.95,
			"(END_ROUND)",
			consensusState,
			ch,
			executeStoredMessages,
			container,
			chainID,
			currentPid,
			&statusHandler.AppStatusHandlerStub{},
		)
		sr.SetHeader(&block.HeaderV2{
			Header: createDefaultHeader(),
		})

		srEndRound, _ := v2.NewSubroundEndRound(
			sr,
			v2.ProcessingThresholdPercent,
			&statusHandler.AppStatusHandlerStub{},
			&testscommon.SentSignatureTrackerStub{},
			&consensusMocks.SposWorkerMock{
				ConsensusMetricsCalled: func() spos.ConsensusMetricsHandler {
					consensusMetrics, _ := spos.NewConsensusMetrics(sr.AppStatusHandler())
					return consensusMetrics
				},
			},
		)

		srEndRound.SetThreshold(bls.SrSignature, 2)

		for _, participant := range srEndRound.ConsensusGroup() {
			_ = srEndRound.SetJobDone(participant, bls.SrSignature, true)
		}

		r := srEndRound.DoEndRoundJobByNode()
		require.True(t, r)
		require.True(t, wasHasEquivalentProofCalled)
	})

	t.Run("should work without equivalent messages flag active", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		numCalls := 0
		container.SetEquivalentProofsPool(&dataRetriever.ProofsPoolMock{
			HasProofCalled: func(shardID uint32, headerHash []byte) bool {
				if numCalls <= 9 {
					numCalls++
					return false
				}
				return true
			},
		})
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		verifySigShareNumCalls := 0
		mutex := &sync.Mutex{}
		verifyFirstCall := true
		signingHandler := &consensusMocks.SigningHandlerStub{
			SignatureShareCalled: func(index uint16) ([]byte, error) {
				return nil, nil
			},
			VerifySignatureShareCalled: func(index uint16, sig, msg []byte, epoch uint32) error {
				mutex.Lock()
				defer mutex.Unlock()
				if verifySigShareNumCalls == 0 {
					verifySigShareNumCalls++
					return expectedErr
				}

				verifySigShareNumCalls++
				return nil
			},
			VerifyCalled: func(msg, bitmap []byte, epoch uint32) error {
				mutex.Lock()
				defer mutex.Unlock()
				if verifyFirstCall {
					verifyFirstCall = false
					return expectedErr
				}

				return nil
			},
		}

		container.SetSigningHandler(signingHandler)

		sr.SetThreshold(bls.SrEndRound, 2)

		for _, participant := range sr.ConsensusGroup() {
			_ = sr.SetJobDone(participant, bls.SrSignature, true)
		}

		sr.SetHeader(&block.Header{})

		r := sr.DoEndRoundJobByNode()
		require.True(t, r)

		assert.False(t, verifyFirstCall)
		assert.Equal(t, 9, verifySigShareNumCalls)
	})
	t.Run("should work with equivalent messages flag active", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		container.SetBlockchain(&testscommon.ChainHandlerStub{
			GetGenesisHeaderCalled: func() data.HeaderHandler {
				return &block.HeaderV2{}
			},
		})
		container.SetEquivalentProofsPool(&dataRetriever.ProofsPoolMock{
			HasProofCalled: func(shardID uint32, headerHash []byte) bool {
				return true
			},
		})
		enableEpochsHandler := &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
				return flag == common.AndromedaFlag
			},
		}
		container.SetEnableEpochsHandler(enableEpochsHandler)

		wasIncrementHandlerCalled := false
		wasSetStringValueHandlerCalled := false
		sh := &statusHandler.AppStatusHandlerStub{
			IncrementHandler: func(key string) {
				require.Equal(t, common.MetricCountAcceptedBlocks, key)
				wasIncrementHandlerCalled = true
			},
			SetStringValueHandler: func(key string, value string) {
				require.Equal(t, common.MetricConsensusRoundState, key)
				wasSetStringValueHandlerCalled = true
			},
		}
		ch := make(chan bool, 1)
		consensusState := initializers.InitConsensusState()
		sr, _ := spos.NewSubround(
			bls.SrSignature,
			bls.SrEndRound,
			-1,
			roundTimeDuration,
			0.85,
			0.95,
			"(END_ROUND)",
			consensusState,
			ch,
			executeStoredMessages,
			container,
			chainID,
			currentPid,
			sh,
		)

		srEndRound, _ := v2.NewSubroundEndRound(
			sr,
			v2.ProcessingThresholdPercent,
			sh,
			&testscommon.SentSignatureTrackerStub{},
			&consensusMocks.SposWorkerMock{
				ConsensusMetricsCalled: func() spos.ConsensusMetricsHandler {
					consensusMetrics, _ := spos.NewConsensusMetrics(sr.AppStatusHandler())
					return consensusMetrics
				},
			},
		)

		srEndRound.SetThreshold(bls.SrEndRound, 2)

		for _, participant := range srEndRound.ConsensusGroup() {
			_ = srEndRound.SetJobDone(participant, bls.SrSignature, true)
		}

		srEndRound.SetHeader(&block.HeaderV2{
			Header:                   createDefaultHeader(),
			ScheduledRootHash:        []byte("sch root hash"),
			ScheduledAccumulatedFees: big.NewInt(0),
			ScheduledDeveloperFees:   big.NewInt(0),
		})

		sr.SetLeader(sr.SelfPubKey())

		r := srEndRound.DoEndRoundJobByNode()
		require.True(t, r)

		require.True(t, wasIncrementHandlerCalled)
		require.True(t, wasSetStringValueHandlerCalled)
	})
	t.Run("invalid signers should wait for more signatures then work", func(t *testing.T) {
		t.Parallel()

		chanSendNewSig := make(chan bool)
		container := consensusMocks.InitConsensusCore()
		shouldNotFailAnymore := atomic.Flag{}
		signingHandler := &consensusMocks.SigningHandlerStub{
			VerifySignatureShareCalled: func(index uint16, sig []byte, msg []byte, epoch uint32) error {
				if index == 3 {
					return expectedErr
				}
				return nil
			},
			AggregateSigsCalled: func(bitmap []byte, epoch uint32) ([]byte, error) {
				if !shouldNotFailAnymore.IsSet() {
					return nil, expectedErr // force invalid signers on first aggregation
				}

				return []byte("sig"), nil
			},
		}
		container.SetSigningHandler(signingHandler)
		container.SetBlockchain(&testscommon.ChainHandlerStub{
			GetGenesisHeaderCalled: func() data.HeaderHandler {
				return &block.HeaderV2{}
			},
		})
		cntHasProof := 0
		container.SetEquivalentProofsPool(&dataRetriever.ProofsPoolMock{
			HasProofCalled: func(shardID uint32, headerHash []byte) bool {
				cntHasProof++
				// second check for proof should be after recursive call
				if cntHasProof == 3 {
					chanSendNewSig <- true
				}
				return shouldNotFailAnymore.IsSet()
			},
		})
		enableEpochsHandler := &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
				return flag == common.AndromedaFlag
			},
		}
		container.SetEnableEpochsHandler(enableEpochsHandler)

		ch := make(chan bool, 1)
		consensusState := initializers.InitConsensusState()
		sr, _ := spos.NewSubround(
			bls.SrSignature,
			bls.SrEndRound,
			-1,
			roundTimeDuration,
			0.85,
			0.95,
			"(END_ROUND)",
			consensusState,
			ch,
			executeStoredMessages,
			container,
			chainID,
			currentPid,
			&statusHandler.AppStatusHandlerStub{},
		)

		srEndRound, _ := v2.NewSubroundEndRound(
			sr,
			v2.ProcessingThresholdPercent,
			&statusHandler.AppStatusHandlerStub{},
			&testscommon.SentSignatureTrackerStub{},
			&consensusMocks.SposWorkerMock{
				ConsensusMetricsCalled: func() spos.ConsensusMetricsHandler {
					consensusMetrics, _ := spos.NewConsensusMetrics(sr.AppStatusHandler())
					return consensusMetrics
				},
			},
		)

		consensusSize := sr.ConsensusGroupSize()
		threshold := 2*consensusSize/3 + 1
		srEndRound.SetThreshold(bls.SrSignature, threshold)

		for i := 0; i < threshold; i++ {
			participant := srEndRound.ConsensusGroup()[i]
			_ = srEndRound.SetJobDone(participant, bls.SrSignature, true)
		}

		srEndRound.SetHeader(&block.HeaderV2{
			Header:                   createDefaultHeader(),
			ScheduledRootHash:        []byte("sch root hash"),
			ScheduledAccumulatedFees: big.NewInt(0),
			ScheduledDeveloperFees:   big.NewInt(0),
		})

		go func() {
			for {
				select {
				case <-chanSendNewSig:
					// add one more valid signature and avoid further errors
					participant := srEndRound.ConsensusGroup()[threshold]
					_ = srEndRound.SetJobDone(participant, bls.SrSignature, true)
					shouldNotFailAnymore.SetValue(true)
					return
				case <-time.After(roundTimeDuration):
					require.Fail(t, "should have not passed all time")
					return
				}
			}
		}()

		r := srEndRound.DoEndRoundJobByNode()
		require.True(t, r)
	})
}

func TestSubroundEndRound_ReceivedInvalidSignersInfo(t *testing.T) {
	t.Parallel()

	t.Run("received message node is not leader in current round", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		cnsData := consensus.Message{
			BlockHeaderHash: []byte("X"),
			PubKey:          []byte("other node"),
		}

		res := sr.ReceivedInvalidSignersInfo(&cnsData)
		assert.False(t, res)
	})

	t.Run("received message from self leader should return false", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		sr.SetSelfPubKey("A")

		cnsData := consensus.Message{
			BlockHeaderHash: []byte("X"),
			PubKey:          []byte("A"),
		}

		res := sr.ReceivedInvalidSignersInfo(&cnsData)
		assert.False(t, res)
	})

	t.Run("received message from self multikey leader should return false", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		keysHandler := &testscommon.KeysHandlerStub{
			IsKeyManagedByCurrentNodeCalled: func(pkBytes []byte) bool {
				return string(pkBytes) == "A"
			},
		}
		ch := make(chan bool, 1)
		consensusState := initializers.InitConsensusStateWithKeysHandler(keysHandler)
		sr, _ := spos.NewSubround(
			bls.SrSignature,
			bls.SrEndRound,
			-1,
			roundTimeDuration,
			0.85,
			0.95,
			"(END_ROUND)",
			consensusState,
			ch,
			executeStoredMessages,
			container,
			chainID,
			currentPid,
			&statusHandler.AppStatusHandlerStub{},
		)

		srEndRound, _ := v2.NewSubroundEndRound(
			sr,
			v2.ProcessingThresholdPercent,
			&statusHandler.AppStatusHandlerStub{},
			&testscommon.SentSignatureTrackerStub{},
			&consensusMocks.SposWorkerMock{},
		)

		srEndRound.SetSelfPubKey("A")

		cnsData := consensus.Message{
			BlockHeaderHash: []byte("X"),
			PubKey:          []byte("A"),
		}

		res := srEndRound.ReceivedInvalidSignersInfo(&cnsData)
		assert.False(t, res)
	})

	t.Run("message from future round should return false", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		container.SetRoundHandler(&round.RoundHandlerMock{
			IndexCalled: func() int64 { return 5 },
		})

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		// RoundIndex=7 is two rounds ahead of currentRound=5, outside window [5,6]
		cnsData := consensus.Message{
			BlockHeaderHash: []byte("X"),
			PubKey:          []byte("A"),
			InvalidSigners:  []byte("data"),
			RoundIndex:      7,
		}

		res := sr.ReceivedInvalidSignersInfo(&cnsData)
		assert.False(t, res)
	})
	t.Run("message from two rounds ago should return false", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		container.SetRoundHandler(&round.RoundHandlerMock{
			IndexCalled: func() int64 { return 12 },
		})

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		cnsData := consensus.Message{
			BlockHeaderHash: []byte("X"),
			PubKey:          []byte("A"),
			InvalidSigners:  []byte("data"),
			RoundIndex:      10,
		}

		res := sr.ReceivedInvalidSignersInfo(&cnsData)
		assert.False(t, res)
	})
	t.Run("empty invalid signers", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		container.SetRoundHandler(&round.RoundHandlerMock{
			IndexCalled: func() int64 { return 5 },
		})

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		cnsData := consensus.Message{
			BlockHeaderHash: []byte("X"),
			PubKey:          []byte("A"),
			InvalidSigners:  []byte{},
			RoundIndex:      5,
		}

		res := sr.ReceivedInvalidSignersInfo(&cnsData)
		assert.False(t, res)
	})
	t.Run("invalid signers cache already has this message", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		invalidSignersCache := &consensusMocks.InvalidSignersCacheMock{
			CheckKnownInvalidSignersCalled: func(headerHash []byte, invalidSigners []byte) bool {
				return true
			},
		}
		container.SetInvalidSignersCache(invalidSignersCache)
		container.SetRoundHandler(&round.RoundHandlerMock{
			IndexCalled: func() int64 { return 5 },
		})

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		cnsData := consensus.Message{
			BlockHeaderHash: []byte("X"),
			PubKey:          []byte("A"),
			InvalidSigners:  []byte("invalidSignersData"),
			RoundIndex:      5,
		}

		res := sr.ReceivedInvalidSignersInfo(&cnsData)
		assert.False(t, res)
	})
	t.Run("invalid signers data", func(t *testing.T) {
		t.Parallel()

		messageSigningHandler := &mock.MessageSigningHandlerStub{
			DeserializeCalled: func(messagesBytes []byte) ([]p2p.MessageP2P, error) {
				return nil, expectedErr
			},
		}

		container := consensusMocks.InitConsensusCore()
		container.SetMessageSigningHandler(messageSigningHandler)
		container.SetRoundHandler(&round.RoundHandlerMock{
			IndexCalled: func() int64 { return 5 },
		})

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		cnsData := consensus.Message{
			BlockHeaderHash: []byte("X"),
			PubKey:          []byte("A"),
			InvalidSigners:  []byte("invalid data"),
			RoundIndex:      5,
		}

		res := sr.ReceivedInvalidSignersInfo(&cnsData)
		assert.False(t, res)
	})

	t.Run("should not work for out of bounds round", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		wasAddInvalidSignersCalled := false
		invalidSignersCache := &consensusMocks.InvalidSignersCacheMock{
			AddInvalidSignersCalled: func(headerHash []byte, invalidSigners []byte, invalidPublicKeys []string) {
				wasAddInvalidSignersCalled = true
			},
		}
		container.SetInvalidSignersCache(invalidSignersCache)

		roundHandlerMock := &round.RoundHandlerMock{
			IndexCalled: func() int64 {
				return 10
			},
		}

		container.SetRoundHandler(roundHandlerMock)

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		sr.SetHeader(&block.HeaderV2{
			Header: createDefaultHeader(),
		})

		cnsData := consensus.Message{
			BlockHeaderHash: []byte("X"),
			PubKey:          []byte("A"),
			InvalidSigners:  []byte("B"),
			RoundIndex:      9,
		}

		res := sr.ReceivedInvalidSignersInfo(&cnsData)
		assert.False(t, res)
		require.False(t, wasAddInvalidSignersCalled)

		cnsData = consensus.Message{
			BlockHeaderHash: []byte("X"),
			PubKey:          []byte("A"),
			InvalidSigners:  []byte("B"),
			RoundIndex:      12,
		}

		res = sr.ReceivedInvalidSignersInfo(&cnsData)
		assert.False(t, res)
		require.False(t, wasAddInvalidSignersCalled)
	})

	t.Run("no confirmed invalid signers should blacklist sender and return false", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		container.SetRoundHandler(&round.RoundHandlerMock{
			IndexCalled: func() int64 { return 10 },
		})
		wasPeerHonestyChangeCalled := false
		container.SetPeerHonestyHandler(&testscommon.PeerHonestyHandlerStub{
			ChangeScoreCalled: func(pk string, topic string, units int) {
				wasPeerHonestyChangeCalled = true
			},
		})
		// default Deserialize returns nil,nil -> 0 messages -> 0 confirmed invalid signers
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		cnsData := consensus.Message{
			BlockHeaderHash: []byte("X"),
			PubKey:          []byte("A"),
			InvalidSigners:  []byte("B"),
			RoundIndex:      10,
		}

		res := sr.ReceivedInvalidSignersInfo(&cnsData)
		assert.False(t, res)
		assert.True(t, wasPeerHonestyChangeCalled)
	})

	t.Run("should work for current round", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		wasAddInvalidSignersCalled := false
		invalidSignersCache := &consensusMocks.InvalidSignersCacheMock{
			AddInvalidSignersCalled: func(headerHash []byte, invalidSigners []byte, invalidPublicKeys []string) {
				wasAddInvalidSignersCalled = true
			},
		}
		container.SetInvalidSignersCache(invalidSignersCache)

		currentRound := int64(10)
		container.SetRoundHandler(&round.RoundHandlerMock{
			IndexCalled: func() int64 { return currentRound },
		})

		// inner consensus message with RoundIndex within the accepted window [10,11]
		// TimestampField=0 matches the default SyncTimerMock (time.Unix(0,0))
		innerMsg := &consensus.Message{
			BlockHeaderHash: []byte("X"),
			PubKey:          []byte("C"),
			MsgType:         int64(bls.MtSignature),
			RoundIndex:      currentRound,
		}
		innerMsgBytes, _ := container.Marshalizer().Marshal(innerMsg)
		invalidSigner := &factory.Message{
			FromField: []byte("peer"),
			DataField: innerMsgBytes,
		}
		container.SetMessageSigningHandler(&mock.MessageSigningHandlerStub{
			DeserializeCalled: func(_ []byte) ([]p2p.MessageP2P, error) {
				return []p2p.MessageP2P{invalidSigner}, nil
			},
		})
		container.SetSigningHandler(&consensusMocks.SigningHandlerStub{
			VerifySingleSignatureCalled: func(publicKeyBytes []byte, message []byte, signature []byte) error {
				return errors.New("bad signature")
			},
		})

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		sr.SetHeader(&block.HeaderV2{
			Header: createDefaultHeader(),
		})
		cnsData := consensus.Message{
			BlockHeaderHash: []byte("X"),
			PubKey:          []byte("A"),
			InvalidSigners:  []byte("some invalid signers data"),
			RoundIndex:      10,
		}

		res := sr.ReceivedInvalidSignersInfo(&cnsData)
		assert.True(t, res)
		require.True(t, wasAddInvalidSignersCalled)
	})

	t.Run("should work for next round", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		wasAddInvalidSignersCalled := false
		invalidSignersCache := &consensusMocks.InvalidSignersCacheMock{
			AddInvalidSignersCalled: func(headerHash []byte, invalidSigners []byte, invalidPublicKeys []string) {
				wasAddInvalidSignersCalled = true
			},
		}
		container.SetInvalidSignersCache(invalidSignersCache)

		currentRound := int64(10)
		container.SetRoundHandler(&round.RoundHandlerMock{
			IndexCalled: func() int64 { return currentRound },
		})

		// inner consensus message with RoundIndex within the accepted window [10,11]
		// TimestampField=0 matches the default SyncTimerMock (time.Unix(0,0))
		innerMsg := &consensus.Message{
			BlockHeaderHash: []byte("X"),
			PubKey:          []byte("C"),
			MsgType:         int64(bls.MtSignature),
			RoundIndex:      currentRound,
		}
		innerMsgBytes, _ := container.Marshalizer().Marshal(innerMsg)
		invalidSigner := &factory.Message{
			FromField: []byte("peer"),
			DataField: innerMsgBytes,
		}
		container.SetMessageSigningHandler(&mock.MessageSigningHandlerStub{
			DeserializeCalled: func(_ []byte) ([]p2p.MessageP2P, error) {
				return []p2p.MessageP2P{invalidSigner}, nil
			},
		})
		container.SetSigningHandler(&consensusMocks.SigningHandlerStub{
			VerifySingleSignatureCalled: func(publicKeyBytes []byte, message []byte, signature []byte) error {
				return errors.New("bad signature")
			},
		})

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		sr.SetHeader(&block.HeaderV2{
			Header: createDefaultHeader(),
		})
		// cnsDta.RoundIndex=11 is currentRound+1, still within the accepted window [10,11]
		cnsData := consensus.Message{
			BlockHeaderHash: []byte("X"),
			PubKey:          []byte("A"),
			InvalidSigners:  []byte("some invalid signers data"),
			RoundIndex:      11,
		}

		res := sr.ReceivedInvalidSignersInfo(&cnsData)
		assert.True(t, res)
		require.True(t, wasAddInvalidSignersCalled)
	})
}

func TestVerifyInvalidSigners(t *testing.T) {
	t.Parallel()

	pubKey := []byte("A") // it's in consensus
	headerHash := []byte("headerHash")

	t.Run("failed to deserialize invalidSigners field, should error", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()

		messageSigningHandler := &mock.MessageSigningHandlerStub{
			DeserializeCalled: func(messagesBytes []byte) ([]p2p.MessageP2P, error) {
				return nil, expectedErr
			},
		}

		container.SetMessageSigningHandler(messageSigningHandler)

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		_, err := sr.VerifyInvalidSigners("sender", headerHash, []byte{})
		require.Equal(t, expectedErr, err)
	})

	t.Run("failed to verify low level p2p message, should error", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()

		consensusMsg := &consensus.Message{
			BlockHeaderHash: headerHash,
			PubKey:          pubKey,
			MsgType:         int64(bls.MtSignature),
		}

		consensusMsgBytes, _ := container.Marshalizer().Marshal(consensusMsg)
		invalidSigners := []p2p.MessageP2P{&factory.Message{
			FromField: []byte("from"),
			DataField: consensusMsgBytes,
		}}
		invalidSignersBytes, _ := container.Marshalizer().Marshal(invalidSigners)

		messageSigningHandler := &mock.MessageSigningHandlerStub{
			DeserializeCalled: func(messagesBytes []byte) ([]p2p.MessageP2P, error) {
				require.Equal(t, invalidSignersBytes, messagesBytes)
				return invalidSigners, nil
			},
			VerifyCalled: func(message p2p.MessageP2P) error {
				return expectedErr
			},
		}

		container.SetMessageSigningHandler(messageSigningHandler)

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		_, err := sr.VerifyInvalidSigners("sender", headerHash, invalidSignersBytes)
		require.Equal(t, expectedErr, err)
	})

	t.Run("peer signature binding fails should error", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()

		consensusMsg := &consensus.Message{
			BlockHeaderHash: headerHash,
			PubKey:          pubKey,
			MsgType:         int64(bls.MtSignature),
		}
		consensusMsgBytes, _ := container.Marshalizer().Marshal(consensusMsg)

		invalidSigners := []p2p.MessageP2P{&factory.Message{
			FromField: []byte("attackerPid"),
			DataField: consensusMsgBytes,
		}}
		invalidSignersBytes, _ := container.Marshalizer().Marshal(invalidSigners)

		messageSigningHandler := &mock.MessageSigningHandlerStub{
			DeserializeCalled: func(messagesBytes []byte) ([]p2p.MessageP2P, error) {
				return invalidSigners, nil
			},
		}
		container.SetMessageSigningHandler(messageSigningHandler)

		container.SetPeerSignatureHandler(&cryptoMocks.PeerSignatureHandlerStub{
			VerifyPeerSignatureCalled: func(pk []byte, pid core.PeerID, signature []byte) error {
				return expectedErr
			},
		})

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		_, err := sr.VerifyInvalidSigners("sender", headerHash, invalidSignersBytes)
		require.Equal(t, v2.ErrPublicKeyMismatch, err)
	})

	t.Run("invalid message type should err", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()

		consensusMsg := &consensus.Message{
			PubKey:  pubKey,
			MsgType: int64(bls.MtBlockBody),
		}
		consensusMsgBytes, _ := container.Marshalizer().Marshal(consensusMsg)

		invalidSigners := []p2p.MessageP2P{&factory.Message{
			FromField: []byte("from"),
			DataField: consensusMsgBytes,
		}}
		invalidSignersBytes, _ := container.Marshalizer().Marshal(invalidSigners)

		messageSigningHandler := &mock.MessageSigningHandlerStub{
			DeserializeCalled: func(messagesBytes []byte) ([]p2p.MessageP2P, error) {
				require.Equal(t, invalidSignersBytes, messagesBytes)
				return invalidSigners, nil
			},
		}

		wasCalled := false
		signingHandler := &consensusMocks.SigningHandlerStub{
			VerifySingleSignatureCalled: func(publicKeyBytes []byte, message []byte, signature []byte) error {
				wasCalled = true
				return nil
			},
		}

		container.SetSigningHandler(signingHandler)
		container.SetMessageSigningHandler(messageSigningHandler)

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		_, err := sr.VerifyInvalidSigners("sender", headerHash, invalidSignersBytes)
		require.Equal(t, spos.ErrInvalidMessageType, err)
		require.False(t, wasCalled)
	})

	t.Run("signer not in consensus group should err", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()

		unknownPubKey := []byte("unknownKey")
		consensusMsg := &consensus.Message{
			BlockHeaderHash: headerHash,
			PubKey:          unknownPubKey,
			MsgType:         int64(bls.MtSignature),
		}
		consensusMsgBytes, _ := container.Marshalizer().Marshal(consensusMsg)

		invalidSigners := []p2p.MessageP2P{&factory.Message{
			FromField: []byte("from"),
			DataField: consensusMsgBytes,
		}}
		invalidSignersBytes, _ := container.Marshalizer().Marshal(invalidSigners)

		messageSigningHandler := &mock.MessageSigningHandlerStub{
			DeserializeCalled: func(messagesBytes []byte) ([]p2p.MessageP2P, error) {
				return invalidSigners, nil
			},
		}
		container.SetMessageSigningHandler(messageSigningHandler)

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		_, err := sr.VerifyInvalidSigners("sender", headerHash, invalidSignersBytes)
		require.Equal(t, v2.ErrSignerNotInConsensusGroup, err)
	})

	t.Run("failed to verify signature share", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()

		consensusMsg := &consensus.Message{
			BlockHeaderHash: headerHash,
			PubKey:          pubKey,
			MsgType:         int64(bls.MtSignature),
		}
		consensusMsgBytes, _ := container.Marshalizer().Marshal(consensusMsg)

		invalidSigners := []p2p.MessageP2P{&factory.Message{
			FromField: []byte("from"),
			DataField: consensusMsgBytes,
		}}
		invalidSignersBytes, _ := container.Marshalizer().Marshal(invalidSigners)

		messageSigningHandler := &mock.MessageSigningHandlerStub{
			DeserializeCalled: func(messagesBytes []byte) ([]p2p.MessageP2P, error) {
				require.Equal(t, invalidSignersBytes, messagesBytes)
				return invalidSigners, nil
			},
		}

		wasCalled := false
		signingHandler := &consensusMocks.SigningHandlerStub{
			VerifySingleSignatureCalled: func(publicKeyBytes []byte, message []byte, signature []byte) error {
				wasCalled = true
				return errors.New("expected err")
			},
		}

		container.SetSigningHandler(signingHandler)
		container.SetMessageSigningHandler(messageSigningHandler)

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		_, err := sr.VerifyInvalidSigners("sender", headerHash, invalidSignersBytes)
		require.Nil(t, err)
		require.True(t, wasCalled)
	})

	t.Run("valid signature for invalid signer should fail", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		container.SetSigningHandler(&consensusMocks.SigningHandlerStub{
			VerifySingleSignatureCalled: func(publicKeyBytes []byte, message []byte, signature []byte) error {
				return expectedErr
			},
		})

		consensusMsg := &consensus.Message{
			BlockHeaderHash: headerHash,
			PubKey:          pubKey,
			MsgType:         int64(bls.MtSignature),
		}
		consensusMsgBytes, _ := container.Marshalizer().Marshal(consensusMsg)

		invalidSigners := []p2p.MessageP2P{&factory.Message{
			FromField: []byte("from"),
			DataField: consensusMsgBytes,
		}}
		invalidSignersBytes, _ := container.Marshalizer().Marshal(invalidSigners)

		messageSigningHandler := &mock.MessageSigningHandlerStub{
			DeserializeCalled: func(messagesBytes []byte) ([]p2p.MessageP2P, error) {
				require.Equal(t, invalidSignersBytes, messagesBytes)
				return invalidSigners, nil
			},
		}

		wasCalled := false
		signingHandler := &consensusMocks.SigningHandlerStub{
			VerifySingleSignatureCalled: func(publicKeyBytes []byte, message []byte, signature []byte) error {
				wasCalled = true
				return nil
			},
		}

		container.SetSigningHandler(signingHandler)
		container.SetMessageSigningHandler(messageSigningHandler)

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		_, err := sr.VerifyInvalidSigners("sender", headerHash, invalidSignersBytes)
		require.Equal(t, v2.ErrValidSignatureFromInvalidSigner, err)
		require.True(t, wasCalled)
	})

	t.Run("should return nil err on invalid signature", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()

		consensusMsg := &consensus.Message{
			BlockHeaderHash: headerHash,
			PubKey:          pubKey,
			MsgType:         int64(bls.MtSignature),
		}
		consensusMsgBytes, _ := container.Marshalizer().Marshal(consensusMsg)

		invalidSigners := []p2p.MessageP2P{&factory.Message{
			FromField: []byte("from"),
			DataField: consensusMsgBytes,
		}}
		invalidSignersBytes, _ := container.Marshalizer().Marshal(invalidSigners)

		signingHandler := &consensusMocks.SigningHandlerStub{
			VerifySingleSignatureCalled: func(publicKeyBytes []byte, message []byte, signature []byte) error {
				return errors.New("expected err")
			},
		}

		container.SetSigningHandler(signingHandler)

		messageSigningHandler := &mock.MessageSignerMock{}
		container.SetMessageSigningHandler(messageSigningHandler)

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		retPubKey, err := sr.VerifyInvalidSigners("sender", headerHash, invalidSignersBytes)
		require.Nil(t, err)
		require.Equal(t, pubKey, []byte(retPubKey[0]))
	})

	t.Run("should fail if header hash does not match", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()

		consensusMsg := &consensus.Message{
			BlockHeaderHash: headerHash,
			PubKey:          pubKey,
			MsgType:         int64(bls.MtSignature),
		}
		consensusMsgBytes, _ := container.Marshalizer().Marshal(consensusMsg)

		invalidSigners := []p2p.MessageP2P{&factory.Message{
			FromField: []byte("from"),
			DataField: consensusMsgBytes,
		}}
		invalidSignersBytes, _ := container.Marshalizer().Marshal(invalidSigners)

		messageSigningHandler := &mock.MessageSignerMock{}
		container.SetMessageSigningHandler(messageSigningHandler)

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		otherHash := []byte("otherHash")
		retPubKey, err := sr.VerifyInvalidSigners("sender", otherHash, invalidSignersBytes)
		require.Equal(t, v2.ErrHeaderHashMismatch, err)
		require.Nil(t, retPubKey)
	})

	t.Run("future timestamp on p2p message should error", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		// SyncTimerMock defaults to time.Unix(0,0); skew tolerance is 1, so Timestamp=2 is beyond the future bound
		invalidSigners := []p2p.MessageP2P{&factory.Message{
			FromField:      []byte("from"),
			TimestampField: 2,
		}}
		container.SetMessageSigningHandler(&mock.MessageSigningHandlerStub{
			DeserializeCalled: func(_ []byte) ([]p2p.MessageP2P, error) {
				return invalidSigners, nil
			},
		})

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		_, err := sr.VerifyInvalidSigners("sender", headerHash, []byte("any"))
		require.Equal(t, v2.ErrOutOfBoundsInvalidSignersMessage, err)
	})

	t.Run("too old timestamp on p2p message should error", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		container.SetSyncTimer(&consensusMocks.SyncTimerMock{
			CurrentTimeCalled: func() time.Time { return time.Unix(1000, 0) },
		})
		// now=1000; past window = 1 round (default 4s) + 1s skew = 5s, so 994 is too old (< 995)
		invalidSigners := []p2p.MessageP2P{&factory.Message{
			FromField:      []byte("from"),
			TimestampField: 994,
		}}
		container.SetMessageSigningHandler(&mock.MessageSigningHandlerStub{
			DeserializeCalled: func(_ []byte) ([]p2p.MessageP2P, error) {
				return invalidSigners, nil
			},
		})

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		_, err := sr.VerifyInvalidSigners("sender", headerHash, []byte("any"))
		require.Equal(t, v2.ErrOutOfBoundsInvalidSignersMessage, err)
	})

	t.Run("negative timestamp on p2p message should error", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		// now=Unix(0,0); -1 falls within the past window but a corrupted negative timestamp must be rejected
		invalidSigners := []p2p.MessageP2P{&factory.Message{
			FromField:      []byte("from"),
			TimestampField: -1,
		}}
		container.SetMessageSigningHandler(&mock.MessageSigningHandlerStub{
			DeserializeCalled: func(_ []byte) ([]p2p.MessageP2P, error) {
				return invalidSigners, nil
			},
		})

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		_, err := sr.VerifyInvalidSigners("sender", headerHash, []byte("any"))
		require.Equal(t, v2.ErrOutOfBoundsInvalidSignersMessage, err)
	})

	t.Run("inner message round out of bounds should error", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		// currentRound=0 (default); inner cnsMsg.RoundIndex=7 is beyond window [-1,1]
		outOfBoundsMsg := &consensus.Message{
			BlockHeaderHash: headerHash,
			PubKey:          []byte("A"),
			MsgType:         int64(bls.MtSignature),
			RoundIndex:      7,
		}
		outOfBoundsMsgBytes, _ := container.Marshalizer().Marshal(outOfBoundsMsg)
		invalidSigners := []p2p.MessageP2P{&factory.Message{
			FromField: []byte("from"),
			DataField: outOfBoundsMsgBytes,
		}}
		container.SetMessageSigningHandler(&mock.MessageSigningHandlerStub{
			DeserializeCalled: func(_ []byte) ([]p2p.MessageP2P, error) {
				return invalidSigners, nil
			},
		})

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		_, err := sr.VerifyInvalidSigners("sender", headerHash, []byte("any"))
		require.Equal(t, v2.ErrOutOfBoundsInvalidSignersMessage, err)
	})
}

func createInvalidSignersMessages(t *testing.T, container *spos.ConsensusCore, headerHash []byte, pubKeys ...string) []p2p.MessageP2P {
	messages := make([]p2p.MessageP2P, 0, len(pubKeys))
	for i, pk := range pubKeys {
		cnsMsg := &consensus.Message{
			BlockHeaderHash: headerHash,
			PubKey:          []byte(pk),
			MsgType:         int64(bls.MtSignature),
		}
		cnsMsgBytes, err := container.Marshalizer().Marshal(cnsMsg)
		require.Nil(t, err)

		messages = append(messages, &factory.Message{
			FromField: []byte(fmt.Sprintf("pid%d", i)),
			DataField: cnsMsgBytes,
		})
	}

	return messages
}

type cryptoCallsCounter struct {
	numP2PVerify      atomic.Counter
	numPeerSigVerify  atomic.Counter
	numSigShareVerify atomic.Counter
	sigShareVerifyErr error
}

func (counter *cryptoCallsCounter) total() int64 {
	return counter.numP2PVerify.Get() + counter.numPeerSigVerify.Get() + counter.numSigShareVerify.Get()
}

func setCountingCryptoHandlers(container *spos.ConsensusCore, messages []p2p.MessageP2P, counter *cryptoCallsCounter) {
	container.SetMessageSigningHandler(&mock.MessageSigningHandlerStub{
		DeserializeCalled: func(_ []byte) ([]p2p.MessageP2P, error) {
			return messages, nil
		},
		VerifyCalled: func(_ p2p.MessageP2P) error {
			counter.numP2PVerify.Increment()
			return nil
		},
	})
	container.SetPeerSignatureHandler(&cryptoMocks.PeerSignatureHandlerStub{
		VerifyPeerSignatureCalled: func(_ []byte, _ core.PeerID, _ []byte) error {
			counter.numPeerSigVerify.Increment()
			return nil
		},
	})
	container.SetSigningHandler(&consensusMocks.SigningHandlerStub{
		VerifySingleSignatureCalled: func(_ []byte, _ []byte, _ []byte) error {
			counter.numSigShareVerify.Increment()
			return counter.sigShareVerifyErr
		},
	})
}

func TestVerifyInvalidSigners_ShouldRejectAbusiveMessagesBeforeAnySignatureVerification(t *testing.T) {
	t.Parallel()

	headerHash := []byte("headerHash")

	t.Run("duplicated signer should error without verifying signatures", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		messages := createInvalidSignersMessages(t, container, headerHash, "B", "C", "B")
		counter := &cryptoCallsCounter{sigShareVerifyErr: expectedErr}
		setCountingCryptoHandlers(container, messages, counter)

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		pubKeys, err := sr.VerifyInvalidSigners("A", headerHash, []byte("invalid signers"))
		require.Equal(t, v2.ErrDuplicatedInvalidSigner, err)
		require.Nil(t, pubKeys)
		require.Zero(t, counter.total())
	})
	t.Run("signer equal to the message sender should error without verifying signatures", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		messages := createInvalidSignersMessages(t, container, headerHash, "B", "A")
		counter := &cryptoCallsCounter{sigShareVerifyErr: expectedErr}
		setCountingCryptoHandlers(container, messages, counter)

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		pubKeys, err := sr.VerifyInvalidSigners("A", headerHash, []byte("invalid signers"))
		require.Equal(t, v2.ErrSelfReportedInvalidSigner, err)
		require.Nil(t, pubKeys)
		require.Zero(t, counter.total())
	})
	t.Run("invalid last entry should error without verifying the previous entries", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		messages := createInvalidSignersMessages(t, container, headerHash, "B", "C", "unknown key")
		counter := &cryptoCallsCounter{sigShareVerifyErr: expectedErr}
		setCountingCryptoHandlers(container, messages, counter)

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		pubKeys, err := sr.VerifyInvalidSigners("A", headerHash, []byte("invalid signers"))
		require.Equal(t, v2.ErrSignerNotInConsensusGroup, err)
		require.Nil(t, pubKeys)
		require.Zero(t, counter.total())
	})
	t.Run("signer already confirmed for the header should not be verified again", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		messages := createInvalidSignersMessages(t, container, headerHash, "B", "C")
		counter := &cryptoCallsCounter{sigShareVerifyErr: expectedErr}
		setCountingCryptoHandlers(container, messages, counter)
		container.SetInvalidSignersCache(&consensusMocks.InvalidSignersCacheMock{
			IsKnownInvalidSignerCalled: func(hash []byte, pubKey string) bool {
				return bytes.Equal(hash, headerHash) && pubKey == "B"
			},
		})

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		pubKeys, err := sr.VerifyInvalidSigners("A", headerHash, []byte("invalid signers"))
		require.Nil(t, err)
		require.Equal(t, []string{"B", "C"}, pubKeys)
		require.Equal(t, int64(1), counter.numP2PVerify.Get())
		require.Equal(t, int64(1), counter.numPeerSigVerify.Get())
		require.Equal(t, int64(1), counter.numSigShareVerify.Get())
	})
	t.Run("distinct invalid signers should work", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		messages := createInvalidSignersMessages(t, container, headerHash, "B", "C")
		counter := &cryptoCallsCounter{sigShareVerifyErr: expectedErr}
		setCountingCryptoHandlers(container, messages, counter)

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		pubKeys, err := sr.VerifyInvalidSigners("A", headerHash, []byte("invalid signers"))
		require.Nil(t, err)
		require.Equal(t, []string{"B", "C"}, pubKeys)
		require.Equal(t, int64(2), counter.numSigShareVerify.Get())
	})
}

func TestSubroundEndRound_ReceivedInvalidSignersInfoAbusiveMessages(t *testing.T) {
	t.Parallel()

	t.Run("self reported or duplicated signers should penalize the sender", func(t *testing.T) {
		t.Parallel()

		testPenalty := func(pubKeys ...string) {
			container := consensusMocks.InitConsensusCore()
			messages := createInvalidSignersMessages(t, container, []byte("X"), pubKeys...)
			counter := &cryptoCallsCounter{sigShareVerifyErr: expectedErr}
			setCountingCryptoHandlers(container, messages, counter)

			scoreChanges := make(map[string]int)
			container.SetPeerHonestyHandler(&testscommon.PeerHonestyHandlerStub{
				ChangeScoreCalled: func(pk string, _ string, units int) {
					scoreChanges[pk] += units
				},
			})
			blacklistedPeers := make([]core.PeerID, 0)
			container.SetPeerBlacklistHandler(&mock.PeerBlacklistHandlerStub{
				BlacklistPeerCalled: func(peer core.PeerID, _ time.Duration) {
					blacklistedPeers = append(blacklistedPeers, peer)
				},
			})
			wasAddInvalidSignersCalled := false
			container.SetInvalidSignersCache(&consensusMocks.InvalidSignersCacheMock{
				AddInvalidSignersCalled: func(_ []byte, _ []byte, _ []string) {
					wasAddInvalidSignersCalled = true
				},
			})

			sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
			cnsData := consensus.Message{
				BlockHeaderHash: []byte("X"),
				PubKey:          []byte("A"),
				InvalidSigners:  []byte("invalid signers"),
				OriginatorPid:   []byte("sender pid"),
			}

			res := sr.ReceivedInvalidSignersInfo(&cnsData)
			require.False(t, res)
			require.False(t, wasAddInvalidSignersCalled)
			require.Zero(t, counter.total())
			require.Equal(t, spos.ValidatorPeerHonestyDecreaseFactor, scoreChanges["A"])
			require.Equal(t, []core.PeerID{"sender pid"}, blacklistedPeers)
		}

		testPenalty("B", "A")
		testPenalty("B", "B")
	})
}

func TestIsRoundWithinBounds(t *testing.T) {
	t.Parallel()

	container := consensusMocks.InitConsensusCore()
	container.SetRoundHandler(&round.RoundHandlerMock{
		IndexCalled: func() int64 { return 5 },
	})
	sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

	// negative round should return false
	assert.False(t, sr.IsRoundWithinBounds(-1, 1))
	// round before current minus numRounds should return false
	assert.False(t, sr.IsRoundWithinBounds(3, 1)) // 5-1-1=3 < 5-1
	// current round minus numRounds boundary should return true
	assert.True(t, sr.IsRoundWithinBounds(4, 1)) // 5-1=4
	// current round should return true
	assert.True(t, sr.IsRoundWithinBounds(5, 1))
	// one round in the future is accepted (clock-skew tolerance)
	assert.True(t, sr.IsRoundWithinBounds(6, 1)) // 5+1=6
	// more than one round in the future should return false
	assert.False(t, sr.IsRoundWithinBounds(7, 1)) // 5+2 > 5+1

	// a larger past window widens only the past bound...
	assert.True(t, sr.IsRoundWithinBounds(3, 2)) // 5-2=3
	// ...the future bound stays at a single round of skew
	assert.False(t, sr.IsRoundWithinBounds(7, 2)) // future capped at 5+1
}

func TestIsTimestampWithinBounds(t *testing.T) {
	t.Parallel()

	container := consensusMocks.InitConsensusCore()
	container.SetSyncTimer(&consensusMocks.SyncTimerMock{
		CurrentTimeCalled: func() time.Time { return time.Unix(1000, 0) },
	})
	container.SetRoundHandler(&round.RoundHandlerMock{
		TimeDurationCalled: func() time.Duration { return time.Second },
	})
	sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

	// numRounds=2, roundDuration=1s, skew=1s -> window [1000-3, 1000+1]
	// timestamp at current time should return true
	assert.True(t, sr.IsTimestampWithinBounds(1000, 2))
	// future within skew should return true, beyond skew should return false
	assert.True(t, sr.IsTimestampWithinBounds(1001, 2))  // 1000+1 skew
	assert.False(t, sr.IsTimestampWithinBounds(1002, 2)) // > 1000+1
	// past at the round-derived boundary should return true, beyond should return false
	assert.True(t, sr.IsTimestampWithinBounds(997, 2))  // 1000-(2*1+1)=997
	assert.False(t, sr.IsTimestampWithinBounds(996, 2)) // < 997

	// a corrupted negative timestamp is rejected unconditionally, even when it would fall within the window
	containerEpoch := consensusMocks.InitConsensusCore() // now defaults to Unix(0,0)
	srEpoch := initSubroundEndRoundWithContainer(containerEpoch, &statusHandler.AppStatusHandlerStub{})
	assert.False(t, srEpoch.IsTimestampWithinBounds(-1, 2))
}

func TestSubroundEndRound_CreateAndBroadcastInvalidSigners(t *testing.T) {
	t.Parallel()

	t.Run("redundancy node should not send while main is active", func(t *testing.T) {
		t.Parallel()

		expectedInvalidSigners := []byte("invalid signers")

		container := consensusMocks.InitConsensusCore()
		nodeRedundancy := &mock.NodeRedundancyHandlerStub{
			IsRedundancyNodeCalled: func() bool {
				return true
			},
			IsMainMachineActiveCalled: func() bool {
				return true
			},
		}
		container.SetNodeRedundancyHandler(nodeRedundancy)
		messenger := &consensusMocks.BroadcastMessengerMock{
			BroadcastConsensusMessageCalled: func(message *consensus.Message) error {
				assert.Fail(t, "should have not been called")
				return nil
			},
		}
		container.SetBroadcastMessenger(messenger)
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		sr.CreateAndBroadcastInvalidSigners(expectedInvalidSigners)
	})
	t.Run("should work", func(t *testing.T) {
		t.Parallel()

		wg := &sync.WaitGroup{}
		wg.Add(1)

		expectedInvalidSigners := []byte("invalid signers")

		wasBroadcastConsensusMessageCalled := false
		container := consensusMocks.InitConsensusCore()
		messenger := &consensusMocks.BroadcastMessengerMock{
			BroadcastConsensusMessageCalled: func(message *consensus.Message) error {
				assert.Equal(t, expectedInvalidSigners, message.InvalidSigners)
				wasBroadcastConsensusMessageCalled = true
				wg.Done()
				return nil
			},
		}
		container.SetBroadcastMessenger(messenger)

		wasAddInvalidSignersCalled := false
		invalidSignersCache := &consensusMocks.InvalidSignersCacheMock{
			AddInvalidSignersCalled: func(headerHash []byte, invalidSigners []byte, invalidPublicKeys []string) {
				wasAddInvalidSignersCalled = true
			},
		}
		container.SetInvalidSignersCache(invalidSignersCache)
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		sr.SetSelfPubKey("A")

		sr.CreateAndBroadcastInvalidSigners(expectedInvalidSigners)

		wg.Wait()

		require.True(t, wasBroadcastConsensusMessageCalled)
		require.True(t, wasAddInvalidSignersCalled)
	})
}

func TestGetFullMessagesForInvalidSigners(t *testing.T) {
	t.Parallel()

	t.Run("empty p2p messages slice if not in state", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()

		messageSigningHandler := &mock.MessageSigningHandlerStub{
			SerializeCalled: func(messages []p2p.MessageP2P) ([]byte, error) {
				require.Equal(t, 0, len(messages))

				return []byte{}, nil
			},
		}

		container.SetMessageSigningHandler(messageSigningHandler)

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		invalidSigners := []string{"B", "C"}

		invalidSignersBytes, err := sr.GetFullMessagesForInvalidSigners(invalidSigners)
		require.Nil(t, err)
		require.Equal(t, []byte{}, invalidSignersBytes)
	})

	t.Run("should work", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()

		expectedInvalidSigners := []byte("expectedInvalidSigners")

		messageSigningHandler := &mock.MessageSigningHandlerStub{
			SerializeCalled: func(messages []p2p.MessageP2P) ([]byte, error) {
				require.Equal(t, 2, len(messages))

				return expectedInvalidSigners, nil
			},
		}

		container.SetMessageSigningHandler(messageSigningHandler)

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
		headerHash := sr.GetData()
		sr.AddMessageWithSignature(spos.SignatureMessageKey(headerHash, "B"), &p2pmocks.P2PMessageMock{})
		sr.AddMessageWithSignature(spos.SignatureMessageKey(headerHash, "C"), &p2pmocks.P2PMessageMock{})

		invalidSigners := []string{"B", "C"}

		invalidSignersBytes, err := sr.GetFullMessagesForInvalidSigners(invalidSigners)
		require.Nil(t, err)
		require.Equal(t, expectedInvalidSigners, invalidSignersBytes)
	})
}

func TestSubroundEndRound_getMinConsensusGroupIndexOfManagedKeys(t *testing.T) {
	t.Parallel()

	container := consensusMocks.InitConsensusCore()
	keysHandler := &testscommon.KeysHandlerStub{}
	ch := make(chan bool, 1)
	consensusState := initializers.InitConsensusStateWithKeysHandler(keysHandler)
	sr, _ := spos.NewSubround(
		bls.SrSignature,
		bls.SrEndRound,
		-1,
		roundTimeDuration,
		0.85,
		0.95,
		"(END_ROUND)",
		consensusState,
		ch,
		executeStoredMessages,
		container,
		chainID,
		currentPid,
		&statusHandler.AppStatusHandlerStub{},
	)

	srEndRound, _ := v2.NewSubroundEndRound(
		sr,
		v2.ProcessingThresholdPercent,
		&statusHandler.AppStatusHandlerStub{},
		&testscommon.SentSignatureTrackerStub{},
		&consensusMocks.SposWorkerMock{},
	)

	t.Run("no managed keys from consensus group", func(t *testing.T) {
		keysHandler.IsKeyManagedByCurrentNodeCalled = func(pkBytes []byte) bool {
			return false
		}

		assert.Equal(t, 9, srEndRound.GetMinConsensusGroupIndexOfManagedKeys())
	})
	t.Run("first managed key in consensus group should return 0", func(t *testing.T) {
		keysHandler.IsKeyManagedByCurrentNodeCalled = func(pkBytes []byte) bool {
			return bytes.Equal([]byte("A"), pkBytes)
		}

		assert.Equal(t, 0, srEndRound.GetMinConsensusGroupIndexOfManagedKeys())
	})
	t.Run("third managed key in consensus group should return 2", func(t *testing.T) {
		keysHandler.IsKeyManagedByCurrentNodeCalled = func(pkBytes []byte) bool {
			return bytes.Equal([]byte("C"), pkBytes)
		}

		assert.Equal(t, 2, srEndRound.GetMinConsensusGroupIndexOfManagedKeys())
	})
	t.Run("last managed key in consensus group should return 8", func(t *testing.T) {
		keysHandler.IsKeyManagedByCurrentNodeCalled = func(pkBytes []byte) bool {
			return bytes.Equal([]byte("I"), pkBytes)
		}

		assert.Equal(t, 8, srEndRound.GetMinConsensusGroupIndexOfManagedKeys())
	})
}

func TestSubroundEndRound_ReceivedSignature(t *testing.T) {
	t.Parallel()

	sr := initSubroundEndRound(&statusHandler.AppStatusHandlerStub{})
	signature := []byte("signature")
	cnsMsg := consensus.NewConsensusMessage(
		sr.GetData(),
		signature,
		nil,
		nil,
		[]byte(sr.ConsensusGroup()[1]),
		[]byte("sig"),
		int(bls.MtSignature),
		0,
		chainID,
		nil,
		nil,
		nil,
		currentPid,
		nil,
	)

	sr.SetHeader(&block.Header{})
	sr.SetData(nil)
	r := sr.ReceivedSignature(cnsMsg)
	assert.False(t, r)

	sr.SetData([]byte("Y"))
	r = sr.ReceivedSignature(cnsMsg)
	assert.False(t, r)

	sr.SetData([]byte("X"))
	r = sr.ReceivedSignature(cnsMsg)
	assert.False(t, r)
	leader, err := sr.GetLeader()
	assert.Nil(t, err)

	sr.SetSelfPubKey(leader)

	cnsMsg.PubKey = []byte("X")
	r = sr.ReceivedSignature(cnsMsg)
	assert.False(t, r)

	cnsMsg.PubKey = []byte(sr.ConsensusGroup()[1])
	maxCount := len(sr.ConsensusGroup()) * 2 / 3
	count := 0
	for i := 0; i < len(sr.ConsensusGroup()); i++ {
		if sr.ConsensusGroup()[i] != string(cnsMsg.PubKey) {
			_ = sr.SetJobDone(sr.ConsensusGroup()[i], bls.SrSignature, true)
			count++
			if count == maxCount {
				break
			}
		}
	}
	r = sr.ReceivedSignature(cnsMsg)
	assert.True(t, r)
}

func TestSubroundEndRound_ReceivedSignatureStoreShareFailed(t *testing.T) {
	t.Parallel()

	errStore := errors.New("signature share store failed")
	storeSigShareCalled := false
	signingHandler := &consensusMocks.SigningHandlerStub{
		VerifySignatureShareCalled: func(index uint16, sig, msg []byte, epoch uint32) error {
			return nil
		},
		StoreSignatureShareCalled: func(index uint16, sig []byte) error {
			storeSigShareCalled = true
			return errStore
		},
	}

	container := consensusMocks.InitConsensusCore()
	container.SetSigningHandler(signingHandler)
	sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})
	sr.SetHeader(&block.Header{})

	signature := []byte("signature")
	cnsMsg := consensus.NewConsensusMessage(
		sr.GetData(),
		signature,
		nil,
		nil,
		[]byte(sr.ConsensusGroup()[1]),
		[]byte("sig"),
		int(bls.MtSignature),
		0,
		chainID,
		nil,
		nil,
		nil,
		currentPid,
		nil,
	)

	sr.SetData(nil)
	r := sr.ReceivedSignature(cnsMsg)
	assert.False(t, r)

	sr.SetData([]byte("Y"))
	r = sr.ReceivedSignature(cnsMsg)
	assert.False(t, r)

	sr.SetData([]byte("X"))
	r = sr.ReceivedSignature(cnsMsg)
	assert.False(t, r)

	leader, err := sr.GetLeader()
	assert.Nil(t, err)
	sr.SetSelfPubKey(leader)

	cnsMsg.PubKey = []byte("X")
	r = sr.ReceivedSignature(cnsMsg)
	assert.False(t, r)

	cnsMsg.PubKey = []byte(sr.ConsensusGroup()[1])
	maxCount := len(sr.ConsensusGroup()) * 2 / 3
	count := 0
	for i := 0; i < len(sr.ConsensusGroup()); i++ {
		if sr.ConsensusGroup()[i] != string(cnsMsg.PubKey) {
			_ = sr.SetJobDone(sr.ConsensusGroup()[i], bls.SrSignature, true)
			count++
			if count == maxCount {
				break
			}
		}
	}
	r = sr.ReceivedSignature(cnsMsg)
	assert.False(t, r)
	assert.True(t, storeSigShareCalled)
}

func TestSubroundEndRound_WaitForProof(t *testing.T) {
	t.Parallel()

	t.Run("should return true if there is proof", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		container.SetEquivalentProofsPool(&dataRetriever.ProofsPoolMock{
			HasProofCalled: func(shardID uint32, headerHash []byte) bool {
				return true
			},
		})

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		ok := sr.WaitForProof()
		require.True(t, ok)
	})

	t.Run("should return true after waiting and finding proof", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()

		numCalls := 0
		container.SetEquivalentProofsPool(&dataRetriever.ProofsPoolMock{
			HasProofCalled: func(shardID uint32, headerHash []byte) bool {
				if numCalls < 2 {
					numCalls++
					return false
				}

				return true
			},
		})

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		ok := sr.WaitForProof()
		require.True(t, ok)

		require.Equal(t, 2, numCalls)
	})

	t.Run("should return false on timeout", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()

		container.SetEquivalentProofsPool(&dataRetriever.ProofsPoolMock{
			HasProofCalled: func(shardID uint32, headerHash []byte) bool {
				return false
			},
		})

		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		ok := sr.WaitForProof()
		require.False(t, ok)
	})
}

func TestSubroundEndRound_GetEquivalentProofSender(t *testing.T) {
	t.Parallel()

	t.Run("for single key, return self pubkey", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		selfKey := sr.SelfPubKey()

		sender := sr.GetEquivalentProofSender()
		require.Equal(t, selfKey, sender)
	})

	t.Run("for multi key, return random key", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()

		suite := mcl.NewSuiteBLS12()
		kg := signing.NewKeyGenerator(suite)

		mapKeys := generateKeyPairs(kg)

		pubKeys := make([]string, 0)
		for pubKey := range mapKeys {
			pubKeys = append(pubKeys, pubKey)
		}

		nc := &shardingMocks.NodesCoordinatorMock{
			ComputeValidatorsGroupCalled: func(randomness []byte, round uint64, shardId uint32, epoch uint32) (nodesCoordinator.Validator, []nodesCoordinator.Validator, error) {
				defaultSelectionChances := uint32(1)
				leader := shardingMocks.NewValidatorMock([]byte(pubKeys[0]), 1, defaultSelectionChances)
				return leader, []nodesCoordinator.Validator{
					leader,
					shardingMocks.NewValidatorMock([]byte(pubKeys[1]), 1, defaultSelectionChances),
					shardingMocks.NewValidatorMock([]byte(pubKeys[2]), 1, defaultSelectionChances),
					shardingMocks.NewValidatorMock([]byte(pubKeys[3]), 1, defaultSelectionChances),
					shardingMocks.NewValidatorMock([]byte(pubKeys[4]), 1, defaultSelectionChances),
					shardingMocks.NewValidatorMock([]byte(pubKeys[5]), 1, defaultSelectionChances),
					shardingMocks.NewValidatorMock([]byte(pubKeys[6]), 1, defaultSelectionChances),
					shardingMocks.NewValidatorMock([]byte(pubKeys[7]), 1, defaultSelectionChances),
					shardingMocks.NewValidatorMock([]byte(pubKeys[8]), 1, defaultSelectionChances),
				}, nil
			},
		}
		container.SetNodesCoordinator(nc)

		keysHandlerMock := &testscommon.KeysHandlerStub{
			IsKeyManagedByCurrentNodeCalled: func(pkBytes []byte) bool {
				_, ok := mapKeys[string(pkBytes)]
				return ok
			},
		}

		consensusState := initializers.InitConsensusStateWithArgs(keysHandlerMock, mapKeys)
		sr := initSubroundEndRoundWithContainerAndConsensusState(container, &statusHandler.AppStatusHandlerStub{}, consensusState)
		sr.SetSelfPubKey("not in consensus")

		selfKey := sr.SelfPubKey()

		sender := sr.GetEquivalentProofSender()
		assert.NotEqual(t, selfKey, sender)
	})
}

func TestSubroundEndRound_SendProof(t *testing.T) {
	t.Parallel()

	t.Run("existing proof should not send again", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		proofsPool := &dataRetriever.ProofsPoolMock{
			HasProofCalled: func(shardID uint32, headerHash []byte) bool {
				return true
			},
		}
		container.SetEquivalentProofsPool(proofsPool)
		bm := &consensusMocks.BroadcastMessengerMock{
			BroadcastEquivalentProofCalled: func(proof data.HeaderProofHandler, pkBytes []byte) error {
				require.Fail(t, "should have not been called")
				return nil
			},
		}
		container.SetBroadcastMessenger(bm)
		wasSent, err := sr.SendProof()
		require.False(t, wasSent)
		require.NoError(t, err)
	})
	t.Run("not enough signatures should not send proof", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		bm := &consensusMocks.BroadcastMessengerMock{
			BroadcastEquivalentProofCalled: func(proof data.HeaderProofHandler, pkBytes []byte) error {
				require.Fail(t, "should have not been called")
				return nil
			},
		}
		container.SetBroadcastMessenger(bm)
		wasSent, err := sr.SendProof()
		require.False(t, wasSent)
		require.Error(t, err)
	})
	t.Run("signature aggregation failure should not send proof", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		bm := &consensusMocks.BroadcastMessengerMock{
			BroadcastEquivalentProofCalled: func(proof data.HeaderProofHandler, pkBytes []byte) error {
				require.Fail(t, "should have not been called")
				return nil
			},
		}
		container.SetBroadcastMessenger(bm)
		signingHandler := &consensusMocks.SigningHandlerStub{
			AggregateSigsCalled: func(bitmap []byte, epoch uint32) ([]byte, error) {
				return nil, expectedErr
			},
		}
		container.SetSigningHandler(signingHandler)

		for _, pubKey := range sr.ConsensusGroup() {
			_ = sr.SetJobDone(pubKey, bls.SrSignature, true)
		}

		wasSent, err := sr.SendProof()
		require.False(t, wasSent)
		require.Equal(t, expectedErr, err)
	})
	t.Run("broadcast failure should not send proof", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		bm := &consensusMocks.BroadcastMessengerMock{
			BroadcastEquivalentProofCalled: func(proof data.HeaderProofHandler, pkBytes []byte) error {
				return expectedErr
			},
		}
		container.SetBroadcastMessenger(bm)

		for _, pubKey := range sr.ConsensusGroup() {
			_ = sr.SetJobDone(pubKey, bls.SrSignature, true)
		}

		wasSent, err := sr.SendProof()
		require.False(t, wasSent)
		require.Equal(t, expectedErr, err)
	})
	t.Run("should send", func(t *testing.T) {
		t.Parallel()

		container := consensusMocks.InitConsensusCore()
		sr := initSubroundEndRoundWithContainer(container, &statusHandler.AppStatusHandlerStub{})

		wasBroadcastEquivalentProofCalled := false
		bm := &consensusMocks.BroadcastMessengerMock{
			BroadcastEquivalentProofCalled: func(proof data.HeaderProofHandler, pkBytes []byte) error {
				wasBroadcastEquivalentProofCalled = true
				return nil
			},
		}
		container.SetBroadcastMessenger(bm)

		for _, pubKey := range sr.ConsensusGroup() {
			_ = sr.SetJobDone(pubKey, bls.SrSignature, true)
		}

		wasSent, err := sr.SendProof()
		require.True(t, wasSent)
		require.NoError(t, err)
		require.True(t, wasBroadcastEquivalentProofCalled)
	})
}

func TestSubroundEndRound_UpdateConsensusMetrics(t *testing.T) {
	t.Parallel()

	now := time.Now()
	container := consensusMocks.InitConsensusCore()
	syncTimerMock := &consensusMocks.SyncTimerMock{
		CurrentTimeCalled: func() time.Time {
			return now
		},
	}
	roundHandlerMock := testscommon.RoundHandlerMock{
		TimeStampCalled: func() time.Time {
			return now.Add(-500 * time.Nanosecond)
		},
	}
	container.SetSyncTimer(syncTimerMock)
	container.SetRoundHandler(&roundHandlerMock)

	appStatusHandler := statusHandler.NewAppStatusHandlerMock()

	ch := make(chan bool, 1)
	consensusState := initializers.InitConsensusStateWithNodesCoordinator(container.NodesCoordinator())
	sr, _ := spos.NewSubround(
		bls.SrSignature,
		bls.SrEndRound,
		-1,
		roundTimeDuration,
		0.85,
		0.95,
		"(END_ROUND)",
		consensusState,
		ch,
		executeStoredMessages,
		container,
		chainID,
		currentPid,
		appStatusHandler,
	)
	sr.SetHeader(&block.HeaderV2{
		Header: createDefaultHeader(),
	})

	consensusMetrics, _ := spos.NewConsensusMetrics(sr.AppStatusHandler())
	consensusMetrics.ResetInstanceValues()
	consensusMetrics.ResetAverages()

	worker := consensusMocks.SposWorkerMock{
		ConsensusMetricsCalled: func() spos.ConsensusMetricsHandler {
			return consensusMetrics
		},
	}

	srEndRound, _ := v2.NewSubroundEndRound(
		sr,
		v2.ProcessingThresholdPercent,
		appStatusHandler,
		&testscommon.SentSignatureTrackerStub{},
		&worker,
	)

	srEndRound.SetHeader(&block.Header{})
	srEndRound.SetData([]byte("hash"))

	consensusMetrics.SetBlockReceivedOrSent(uint64(200))

	srEndRound.UpdateConsensusMetricsProof()
	// instance value = 500 - 200 = 300; avg = 300
	assert.Equal(t, uint64(300), appStatusHandler.GetUint64(common.MetricReceivedProof), "MetricReceivedProof should be set")
	assert.Equal(t, uint64(300), appStatusHandler.GetUint64(common.MetricAvgReceivedProof), "MetricAvgProofsReceived should be set")

	consensusMetrics.ResetInstanceValues()
	consensusMetrics.SetBlockReceivedOrSent(uint64(400))

	srEndRound.UpdateConsensusMetricsProof()
	// instance value = 500 - 400 = 100; avg = 300 + 100 / 2 = 200
	assert.Equal(t, uint64(100), appStatusHandler.GetUint64(common.MetricReceivedProof), "MetricReceivedProof should be set")
	assert.Equal(t, uint64(200), appStatusHandler.GetUint64(common.MetricAvgReceivedProof), "MetricAvgProofsReceived should be set")
}

func TestSubroundEndRound_UpdateDeltaMetrics(t *testing.T) {
	t.Parallel()

	baseExecutionResults := &block.BaseExecutionResult{
		HeaderHash:  []byte("hash"),
		HeaderNonce: 3,
		HeaderRound: 1,
		RootHash:    []byte("rootHash"),
	}
	baseMetaExecutionResult := &block.BaseMetaExecutionResult{
		BaseExecutionResult: baseExecutionResults,
	}

	header := &block.HeaderV3{
		PrevHash: []byte("prev_hash"),
		Nonce:    10,
		LastExecutionResult: &block.ExecutionResultInfo{
			NotarizedInRound: 1,
			ExecutionResult:  baseExecutionResults,
		},
	}

	meta := &block.MetaBlockV3{
		PrevHash: []byte("prev_hash"),
		Nonce:    10,
		LastExecutionResult: &block.MetaExecutionResultInfo{
			NotarizedInRound: 1,
			ExecutionResult:  baseMetaExecutionResult,
		},
	}
	container := consensusMocks.InitConsensusCore()
	appStatusHandler := statusHandler.NewAppStatusHandlerMock()

	ch := make(chan bool, 1)
	consensusState := initializers.InitConsensusStateWithNodesCoordinator(container.NodesCoordinator())
	sr, _ := spos.NewSubround(
		bls.SrSignature,
		bls.SrEndRound,
		-1,
		roundTimeDuration,
		0.85,
		0.95,
		"(END_ROUND)",
		consensusState,
		ch,
		executeStoredMessages,
		container,
		chainID,
		currentPid,
		appStatusHandler,
	)

	consensusMetrics, _ := spos.NewConsensusMetrics(sr.AppStatusHandler())

	worker := consensusMocks.SposWorkerMock{
		ConsensusMetricsCalled: func() spos.ConsensusMetricsHandler {
			return consensusMetrics
		},
	}

	srEndRound, _ := v2.NewSubroundEndRound(
		sr,
		v2.ProcessingThresholdPercent,
		appStatusHandler,
		&testscommon.SentSignatureTrackerStub{},
		&worker,
	)

	srEndRound.SetHeader(header)
	srEndRound.SetData([]byte("hash"))
	srEndRound.UpdateNonceDeltaMetrics()
	assert.Equal(t, uint64(7), appStatusHandler.GetUint64(common.MetricDeltaHeaderNonceLastExecutionResultNonce), "MetricNonceDelta should be set for header v3")

	srEndRound.SetHeader(meta)
	srEndRound.SetData([]byte("hash"))
	srEndRound.UpdateNonceDeltaMetrics()
	assert.Equal(t, uint64(7), appStatusHandler.GetUint64(common.MetricDeltaHeaderNonceLastExecutionResultNonce), "MetricNonceDelta should be set for meta v3")
}
