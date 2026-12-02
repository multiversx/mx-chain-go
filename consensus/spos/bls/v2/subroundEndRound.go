package v2

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand"
	"sync"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-core-go/display"

	commonConsensus "github.com/multiversx/mx-chain-go/common/consensus"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/consensus"
	"github.com/multiversx/mx-chain-go/consensus/spos"
	"github.com/multiversx/mx-chain-go/consensus/spos/bls"
	"github.com/multiversx/mx-chain-go/p2p"
	"github.com/multiversx/mx-chain-go/process/headerCheck"
)

const timeBetweenSignaturesChecks = time.Millisecond * 5

type subroundEndRound struct {
	*spos.Subround
	appStatusHandler      core.AppStatusHandler
	mutProcessingEndRound sync.Mutex
	sentSignatureTracker  spos.SentSignaturesTracker
	worker                spos.WorkerHandler
}

// NewSubroundEndRound creates a subroundEndRound object
func NewSubroundEndRound(
	baseSubround *spos.Subround,
	processingThresholdPercentage int,
	appStatusHandler core.AppStatusHandler,
	sentSignatureTracker spos.SentSignaturesTracker,
	worker spos.WorkerHandler,
) (*subroundEndRound, error) {
	err := checkNewSubroundEndRoundParams(baseSubround)
	if err != nil {
		return nil, err
	}
	if check.IfNil(appStatusHandler) {
		return nil, spos.ErrNilAppStatusHandler
	}
	if check.IfNil(sentSignatureTracker) {
		return nil, ErrNilSentSignatureTracker
	}
	if check.IfNil(worker) {
		return nil, spos.ErrNilWorker
	}

	baseSubround.SetProcessingThresholdPercent(processingThresholdPercentage)

	srEndRound := subroundEndRound{
		Subround:              baseSubround,
		appStatusHandler:      appStatusHandler,
		mutProcessingEndRound: sync.Mutex{},
		sentSignatureTracker:  sentSignatureTracker,
		worker:                worker,
	}
	srEndRound.Job = srEndRound.doEndRoundJob
	srEndRound.Check = srEndRound.doEndRoundConsensusCheck
	srEndRound.Extend = worker.Extend

	return &srEndRound, nil
}

func checkNewSubroundEndRoundParams(
	baseSubround *spos.Subround,
) error {
	if baseSubround == nil {
		return spos.ErrNilSubround
	}
	if check.IfNil(baseSubround.ConsensusStateHandler) {
		return spos.ErrNilConsensusState
	}

	err := spos.ValidateConsensusCore(baseSubround.ConsensusCoreHandler)

	return err
}

func (sr *subroundEndRound) isProofForCurrentConsensus(proof consensus.ProofHandler) bool {
	return bytes.Equal(sr.GetData(), proof.GetHeaderHash())
}

// receivedProof method is called when a block header final info is received
func (sr *subroundEndRound) receivedProof(proof consensus.ProofHandler) {
	sr.mutProcessingEndRound.Lock()
	defer sr.mutProcessingEndRound.Unlock()

	if sr.IsSelfJobDone(sr.Current()) {
		return
	}
	if !sr.IsConsensusDataSet() {
		return
	}
	if check.IfNil(sr.GetHeader()) {
		return
	}
	if !sr.isProofForCurrentConsensus(proof) {
		return
	}

	// no need to re-verify the proof since it was already verified when it was added to the proofs pool
	log.Debug("step 3: block header final info has been received",
		"PubKeysBitmap", proof.GetPubKeysBitmap(),
		"AggregateSignature", proof.GetAggregatedSignature(),
		"HeaderHash", proof.GetHeaderHash())

	sr.doEndRoundJobByNode()
}

// isRoundWithinBounds accepts a round up to numRounds in the past and at most one round in the future (skew only)
func (sr *subroundEndRound) isRoundWithinBounds(round int64, numRounds uint64) bool {
	if round < 0 {
		return false
	}

	currentRound := sr.RoundHandler().Index()
	return round >= currentRound-int64(numRounds) && round <= currentRound+1
}

// receivedInvalidSignersInfo method is called when a message with invalid signers has been received
func (sr *subroundEndRound) receivedInvalidSignersInfo(_ context.Context, cnsDta *consensus.Message) bool {
	messageSender := string(cnsDta.PubKey)

	isSelfSender := sr.IsNodeSelf(messageSender) || sr.IsKeyManagedBySelf([]byte(messageSender))
	if isSelfSender {
		return false
	}
	if !sr.IsNodeInConsensusGroup(messageSender) {
		return false
	}

	// round index can be corrupted; accept the past propagation window and one future round (skew)
	if !sr.isRoundWithinBounds(cnsDta.RoundIndex, spos.NumRoundsInvalidSignersPropagation) {
		return false
	}

	if len(cnsDta.InvalidSigners) == 0 {
		return false
	}

	invalidSignersCache := sr.InvalidSignersCache()
	if invalidSignersCache.CheckKnownInvalidSigners(cnsDta.BlockHeaderHash, cnsDta.InvalidSigners) {
		return false
	}

	invalidSignersPubKeys, err := sr.verifyInvalidSigners(messageSender, cnsDta.BlockHeaderHash, cnsDta.InvalidSigners)
	if err != nil {
		log.Trace("receivedInvalidSignersInfo.verifyInvalidSigners", "error", err.Error())

		if errors.Is(err, ErrValidSignatureFromInvalidSigner) {
			originatorPeer := core.PeerID(cnsDta.OriginatorPid)
			sr.applyBlacklistOnNode(originatorPeer)
		}

		if errors.Is(err, ErrSelfReportedInvalidSigner) || errors.Is(err, ErrDuplicatedInvalidSigner) {
			sr.penalizeInvalidSignersSender(messageSender, core.PeerID(cnsDta.OriginatorPid))
		}

		return false
	}

	log.Debug("step 3: invalid signers info has been evaluated", "num invalid signers", len(invalidSignersPubKeys))

	// if no invalid signers confirmed, blacklist consensus message sender
	if len(invalidSignersPubKeys) == 0 {
		sr.penalizeInvalidSignersSender(messageSender, core.PeerID(cnsDta.OriginatorPid))

		return false
	}

	invalidSignersCache.AddInvalidSigners(cnsDta.BlockHeaderHash, cnsDta.InvalidSigners, invalidSignersPubKeys)

	sr.PeerHonestyHandler().ChangeScore(
		messageSender,
		spos.GetConsensusTopicID(sr.ShardCoordinator()),
		spos.ValidatorPeerHonestyIncreaseFactor,
	)

	return true
}

func (sr *subroundEndRound) penalizeInvalidSignersSender(messageSender string, originatorPeer core.PeerID) {
	sr.PeerHonestyHandler().ChangeScore(
		messageSender,
		spos.GetConsensusTopicID(sr.ShardCoordinator()),
		spos.ValidatorPeerHonestyDecreaseFactor,
	)

	sr.applyBlacklistOnNode(originatorPeer)
}

func (sr *subroundEndRound) verifyInvalidSigners(
	sender string,
	headerHash []byte,
	invalidSigners []byte,
) ([]string, error) {
	messages, err := sr.MessageSigningHandler().Deserialize(invalidSigners)
	if err != nil {
		return nil, err
	}

	if len(messages) > sr.ConsensusGroupSize() {
		return nil, ErrTooManyInvalidSigners
	}

	cnsMsgs := make([]*consensus.Message, 0, len(messages))
	checkedPubKeys := make(map[string]struct{}, len(messages))
	for _, msg := range messages {
		cnsMsg, errCheck := sr.checkInvalidSignerMessage(headerHash, msg)
		if errCheck != nil {
			return nil, errCheck
		}

		pubKey := string(cnsMsg.PubKey)
		if pubKey == sender {
			return nil, ErrSelfReportedInvalidSigner
		}
		_, isDuplicated := checkedPubKeys[pubKey]
		if isDuplicated {
			return nil, ErrDuplicatedInvalidSigner
		}
		checkedPubKeys[pubKey] = struct{}{}

		cnsMsgs = append(cnsMsgs, cnsMsg)
	}

	invalidSignersCache := sr.InvalidSignersCache()
	pubKeys := make([]string, 0, len(messages))
	for i, msg := range messages {
		pubKey := string(cnsMsgs[i].PubKey)
		if invalidSignersCache.IsKnownInvalidSigner(headerHash, pubKey) {
			pubKeys = append(pubKeys, pubKey)
			continue
		}

		errVerify := sr.verifyInvalidSignerSignatures(msg, cnsMsgs[i])
		if errVerify != nil {
			return nil, errVerify
		}

		pubKeys = append(pubKeys, pubKey)
	}

	return pubKeys, nil
}

// isTimestampWithinBounds accepts a timestamp up to numRounds round-durations plus skew in the past and one skew in the future
func (sr *subroundEndRound) isTimestampWithinBounds(timeStampSec int64, numRounds uint64) bool {
	if timeStampSec < 0 {
		return false
	}

	msgTime := time.Unix(timeStampSec, 0)
	now := sr.SyncTimer().CurrentTime()

	pastWindow := time.Duration(numRounds)*sr.RoundHandler().TimeDuration() + acceptedClockSkew

	if msgTime.After(now.Add(acceptedClockSkew)) {
		return false
	}

	if msgTime.Before(now.Add(-pastWindow)) {
		return false
	}

	return true
}

func (sr *subroundEndRound) checkInvalidSignerMessage(
	headerHash []byte,
	msg p2p.MessageP2P,
) (*consensus.Message, error) {
	if !sr.isTimestampWithinBounds(msg.Timestamp(), spos.NumRoundsInvalidSignersPropagation) {
		return nil, ErrOutOfBoundsInvalidSignersMessage
	}

	cnsMsg := &consensus.Message{}
	err := sr.Marshalizer().Unmarshal(cnsMsg, msg.Data())
	if err != nil {
		return nil, err
	}

	msgType := consensus.MessageType(cnsMsg.MsgType)
	if !sr.MessagesHandler().IsMessageWithSignature(msgType) {
		return nil, spos.ErrInvalidMessageType
	}

	if !sr.isRoundWithinBounds(cnsMsg.RoundIndex, spos.NumRoundsInvalidSignersPropagation) {
		return nil, ErrOutOfBoundsInvalidSignersMessage
	}

	if !bytes.Equal(headerHash, cnsMsg.BlockHeaderHash) {
		return nil, ErrHeaderHashMismatch
	}

	if !sr.IsNodeInConsensusGroup(string(cnsMsg.PubKey)) {
		return nil, ErrSignerNotInConsensusGroup
	}

	return cnsMsg, nil
}

func (sr *subroundEndRound) verifyInvalidSignerSignatures(
	msg p2p.MessageP2P,
	cnsMsg *consensus.Message,
) error {
	err := sr.MessageSigningHandler().Verify(msg)
	if err != nil {
		return err
	}

	err = sr.PeerSignatureHandler().VerifyPeerSignature(cnsMsg.PubKey, msg.Peer(), cnsMsg.Signature)
	if err != nil {
		return ErrPublicKeyMismatch
	}

	err = sr.SigningHandler().VerifySingleSignature(cnsMsg.PubKey, cnsMsg.BlockHeaderHash, cnsMsg.SignatureShare)
	if err != nil {
		log.Debug("verifyInvalidSigner: confirmed that node provided invalid signature",
			"pubKey", cnsMsg.PubKey,
			"blockHeaderHash", cnsMsg.BlockHeaderHash,
			"error", err.Error(),
		)
		sr.applyBlacklistOnNode(msg.Peer())

		return nil
	}

	return ErrValidSignatureFromInvalidSigner
}

func (sr *subroundEndRound) applyBlacklistOnNode(peer core.PeerID) {
	sr.PeerBlacklistHandler().BlacklistPeer(peer, common.InvalidSigningBlacklistDuration)
}

// doEndRoundJob method does the job of the subround EndRound
func (sr *subroundEndRound) doEndRoundJob(_ context.Context) bool {
	if check.IfNil(sr.GetHeader()) {
		return false
	}

	sr.mutProcessingEndRound.Lock()
	defer sr.mutProcessingEndRound.Unlock()

	return sr.doEndRoundJobByNode()
}

func (sr *subroundEndRound) commitBlock() error {
	startTime := time.Now()
	err := sr.BlockProcessor().CommitBlock(sr.GetHeader(), sr.GetBody())
	elapsedTime := time.Since(startTime)
	if elapsedTime >= common.CommitMaxTime {
		log.Warn("doEndRoundJobByNode.CommitBlock", "elapsed time", elapsedTime)
	} else {
		log.Debug("elapsed time to commit block", "time [s]", elapsedTime)
	}
	if err != nil {
		log.Debug("doEndRoundJobByNode.CommitBlock", "error", err)
		return err
	}

	return nil
}

func (sr *subroundEndRound) doEndRoundJobByNode() bool {
	for sr.shouldSendProof() {
		if !sr.waitForSignalSync() {
			return false
		}

		if sr.HasProofForCompetingBlock() {
			log.Debug("doEndRoundJobByNode: competing block proof detected, aborting end round job")
			return false
		}

		proofSent, err := sr.sendProof()
		// Not enough valid signatures: wait for more or for a proof from another participant
		if errors.Is(err, spos.ErrInvalidNumSigShares) {
			continue
		}

		if proofSent {
			errBroadcastBlockData := sr.prepareBroadcastBlockData()
			log.LogIfError(errBroadcastBlockData)
		}

		break
	}

	return sr.finalizeConfirmedBlock()
}

func (sr *subroundEndRound) prepareBroadcastBlockData() error {
	miniBlocks, transactions, err := sr.BlockProcessor().MarshalizedDataToBroadcast(sr.GetData(), sr.GetHeader(), sr.GetBody())
	if err != nil {
		return err
	}

	getEquivalentProofSender := sr.getEquivalentProofSender()
	go sr.BroadcastMessenger().PrepareBroadcastBlockDataWithEquivalentProofs(sr.GetHeader(), miniBlocks, transactions, []byte(getEquivalentProofSender))

	return nil
}

func (sr *subroundEndRound) waitForProof() bool {
	shardID := sr.ShardCoordinator().SelfId()
	headerHash := sr.GetData()
	if sr.EquivalentProofsPool().HasProof(shardID, headerHash) {
		return true
	}

	timeLeft := sr.RoundHandler().RemainingTime(sr.RoundHandler().TimeStamp(), sr.RoundHandler().TimeDuration())
	ctx, cancel := context.WithTimeout(context.Background(), timeLeft)
	defer cancel()

	for {
		select {
		case <-time.After(time.Millisecond):
			if sr.EquivalentProofsPool().HasProof(shardID, headerHash) {
				return true
			}
			if sr.HasProofForCompetingBlock() {
				log.Debug("waitForProof: competing block proof detected, aborting wait")
				return false
			}
		case <-ctx.Done():
			return false
		}
	}
}

func (sr *subroundEndRound) finalizeConfirmedBlock() bool {
	if !sr.waitForProof() {
		return false
	}

	sr.updateConsensusMetricsProof()
	sr.updateNonceDeltaMetrics()

	if !sr.GetHeader().IsHeaderV3() {
		ok := sr.ScheduledProcessor().IsProcessedOKWithTimeout()
		// placeholder for subroundEndRound.doEndRoundJobByLeader script
		if !ok {
			return false
		}
	}

	err := sr.commitBlock()
	if err != nil {
		return false
	}

	sr.SetStatus(sr.Current(), spos.SsFinished)

	// Trigger AOT selection for next round after block commits
	// This prepares transactions for the next block while state is consistent (post-OnExecuted)
	sr.triggerAOTSelection()

	sr.worker.DisplayStatistics()

	log.Debug("step 3: Body and Header have been committed")

	msg := fmt.Sprintf("Added proposed block with nonce  %d  in blockchain", sr.GetHeader().GetNonce())
	log.Debug(display.Headline(msg, sr.SyncTimer().FormattedCurrentTime(), "+"))

	// log the header output for debugging purposes
	common.LogPrettifiedHeader(sr.GetHeader(), "committed", "v2", sr.CommonConfigsHandler())

	sr.updateMetricsForLeader()

	return true
}

func (sr *subroundEndRound) sendProof() (bool, error) {
	if !sr.shouldSendProof() {
		return false, nil
	}
	if sr.ShouldRefuseCompetingParent(sr.GetHeader().GetEpoch(), sr.GetHeader().GetRound()) {
		return false, nil
	}

	bitmap := sr.GenerateBitmap(bls.SrSignature)
	err := sr.checkSignaturesValidity(bitmap)
	if err != nil {
		log.Debug("sendProof.checkSignaturesValidity", "error", err.Error())
		return false, err
	}

	currentSender := sr.getEquivalentProofSender()

	// Aggregate signatures, handle invalid signers and send final info if needed
	bitmap, sig, err := sr.aggregateSigsAndHandleInvalidSigners(bitmap, currentSender)
	if err != nil {
		log.Debug("sendProof.aggregateSigsAndHandleInvalidSigners", "error", err.Error())
		return false, err
	}

	log.Debug("step 3: aggregate signature has been created",
		"PubKeysBitmap", bitmap,
		"AggregateSignature", sig,
	)

	// Re-check grace period after aggregation which may have been slow under CPU contention
	if !sr.shouldSendProof() {
		return false, nil
	}
	if sr.ShouldRefuseCompetingParent(sr.GetHeader().GetEpoch(), sr.GetHeader().GetRound()) {
		return false, nil
	}

	// broadcast header proof
	err = sr.createAndBroadcastProof(sig, bitmap, currentSender)
	if err != nil && !errors.Is(err, ErrProofAlreadyPropagated) {
		log.Warn("sendProof.createAndBroadcastProof", "error", err.Error())
	}

	proofSent := err == nil
	return proofSent, err
}

func (sr *subroundEndRound) shouldSendProof() bool {
	// Allow proof sending with a grace period into the next round so the proof can
	// reach nodes delaying before signing a competing block (equivocation prevention).
	consensusRoundStart := sr.GetRoundTimeStamp()
	roundDuration := sr.RoundHandler().TimeDuration()
	graceDuration := time.Duration(float64(roundDuration) * competingProofSendDelay)
	maxDuration := roundDuration + graceDuration
	remaining := sr.RoundHandler().RemainingTime(consensusRoundStart, maxDuration)
	if remaining <= 0 {
		log.Debug("shouldSendProof: grace period expired, not sending proof",
			"consensus round", sr.GetRoundIndex(),
			"current round", sr.RoundHandler().Index())
		return false
	}

	if sr.EquivalentProofsPool().HasProof(sr.ShardCoordinator().SelfId(), sr.GetData()) {
		log.Debug("shouldSendProof: equivalent message already processed")
		return false
	}

	shouldSingleKeySendProof := sr.IsNodeInConsensusGroup(sr.SelfPubKey()) && commonConsensus.ShouldConsiderSelfKeyInConsensus(sr.NodeRedundancyHandler())
	shouldMultiKeySendProof := sr.IsMultiKeyInConsensusGroup()
	return shouldSingleKeySendProof || shouldMultiKeySendProof
}

func (sr *subroundEndRound) aggregateSigsAndHandleInvalidSigners(bitmap []byte, sender string) ([]byte, []byte, error) {
	if sr.EquivalentProofsPool().HasProof(sr.ShardCoordinator().SelfId(), sr.GetData()) {
		return nil, nil, ErrProofAlreadyPropagated
	}
	sig, err := sr.SigningHandler().AggregateSigs(bitmap, sr.GetHeader().GetEpoch())
	if err != nil {
		log.Debug("doEndRoundJobByNode.AggregateSigs", "error", err.Error())

		return sr.handleInvalidSignersOnAggSigFail(sender)
	}

	err = sr.SigningHandler().SetAggregatedSig(sig)
	if err != nil {
		log.Debug("doEndRoundJobByNode.SetAggregatedSig", "error", err.Error())
		return nil, nil, err
	}

	// the header (hash) verified here is with leader signature on it
	err = sr.SigningHandler().Verify(sr.GetData(), bitmap, sr.GetHeader().GetEpoch())
	if err != nil {
		log.Debug("doEndRoundJobByNode.Verify", "error", err.Error())

		return sr.handleInvalidSignersOnAggSigFail(sender)
	}

	return bitmap, sig, nil
}

// verifySignature implements parallel signature verification
func (sr *subroundEndRound) verifySignature(i int, pk string, sigShare []byte) error {
	err := sr.SigningHandler().VerifySignatureShare(uint16(i), sigShare, sr.GetData(), sr.GetHeader().GetEpoch())
	if err != nil {
		log.Trace("VerifySignatureShare returned an error: ", "error", err)
		errSetJob := sr.SetJobDone(pk, bls.SrSignature, false)
		if errSetJob != nil {
			return errSetJob
		}

		decreaseFactor := -spos.ValidatorPeerHonestyIncreaseFactor + spos.ValidatorPeerHonestyDecreaseFactor

		sr.PeerHonestyHandler().ChangeScore(
			pk,
			spos.GetConsensusTopicID(sr.ShardCoordinator()),
			decreaseFactor,
		)
		return err
	}

	log.Trace("verifyNodesOnAggSigVerificationFail: verifying signature share", "public key", pk)

	return nil
}

const maxParallelVerifications = 30

func (sr *subroundEndRound) verifyNodesOnAggSigFail(ctx context.Context) ([]string, error) {
	pubKeys := sr.ConsensusGroup()
	invalidPubKeys := make([]string, 0)
	verifiedValidPubKeys := make(map[string]struct{})
	var mu sync.Mutex

	if check.IfNil(sr.GetHeader()) {
		return nil, spos.ErrNilHeader
	}

	// Create worker pool
	workChan := make(chan struct {
		index  int
		pubKey string
	}, len(pubKeys))

	var wg sync.WaitGroup

	// Start workers (bounded parallelism)
	numWorkers := maxParallelVerifications
	if len(pubKeys) < numWorkers {
		numWorkers = len(pubKeys)
	}

	for i := 0; i < numWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for work := range workChan {
				select {
				case <-ctx.Done():
					return
				default:
					isJobDone, err := sr.JobDone(work.pubKey, bls.SrSignature)
					if err != nil || !isJobDone {
						continue
					}

					sigShare, err := sr.SigningHandler().SignatureShare(uint16(work.index))
					if err != nil {
						log.Debug("verifyNodesOnAggSigFail: failed to get signature share",
							"public key", work.pubKey,
							"error", err)
						continue
					}

					err = sr.verifySignature(work.index, work.pubKey, sigShare)
					if err != nil {
						mu.Lock()
						invalidPubKeys = append(invalidPubKeys, work.pubKey)
						mu.Unlock()
					} else {
						mu.Lock()
						verifiedValidPubKeys[work.pubKey] = struct{}{}
						mu.Unlock()
					}
				}
			}
		}()
	}

	// Send work
	for i, pk := range pubKeys {
		workChan <- struct {
			index  int
			pubKey string
		}{i, pk}
	}
	close(workChan)

	wg.Wait()
	sr.clearJobDoneForUnVerifiedSignatures(pubKeys, verifiedValidPubKeys)

	return invalidPubKeys, nil
}

func (sr *subroundEndRound) clearJobDoneForUnVerifiedSignatures(pubKeys []string, verifiedValidPubKeys map[string]struct{}) {
	for _, pk := range pubKeys {
		isJobDone, err := sr.JobDone(pk, bls.SrSignature)
		if err != nil || !isJobDone {
			continue
		}

		if _, wasVerified := verifiedValidPubKeys[pk]; !wasVerified {
			log.Debug("verifyNodesOnAggSigFail: excluding unverified validator from aggregation",
				"public key", pk)
			_ = sr.SetJobDone(pk, bls.SrSignature, false)
		}
	}
}

func (sr *subroundEndRound) getFullMessagesForInvalidSigners(invalidPubKeys []string) ([]byte, error) {
	p2pMessages := make([]p2p.MessageP2P, 0)
	headerHash := sr.GetData()

	for _, pk := range invalidPubKeys {
		p2pMsg, ok := sr.GetMessageWithSignature(spos.SignatureMessageKey(headerHash, pk))
		if !ok {
			log.Trace("message not found in state for invalid signer", "pubkey", pk)
			continue
		}

		p2pMessages = append(p2pMessages, p2pMsg)
	}

	invalidSigners, err := sr.MessageSigningHandler().Serialize(p2pMessages)
	if err != nil {
		return nil, err
	}

	return invalidSigners, nil
}

func (sr *subroundEndRound) handleInvalidSignersOnAggSigFail(sender string) ([]byte, []byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), sr.RoundHandler().TimeDuration())
	invalidPubKeys, err := sr.verifyNodesOnAggSigFail(ctx)
	cancel()
	if err != nil {
		log.Debug("handleInvalidSignersOnAggSigFail.verifyNodesOnAggSigFail", "error", err.Error())
		return nil, nil, err
	}

	invalidSigners, err := sr.getFullMessagesForInvalidSigners(invalidPubKeys)
	if err != nil {
		log.Debug("handleInvalidSignersOnAggSigFail.getFullMessagesForInvalidSigners", "error", err.Error())
		return nil, nil, err
	}

	if sr.EquivalentProofsPool().HasProof(sr.ShardCoordinator().SelfId(), sr.GetData()) {
		return nil, nil, ErrProofAlreadyPropagated
	}

	// TODO: add time limit check before broadcasting

	if len(invalidSigners) > 0 {
		sr.createAndBroadcastInvalidSigners(invalidSigners, invalidPubKeys, sender)
	}

	bitmap, sig, err := sr.computeAggSigOnValidNodes()
	if err != nil {
		log.Debug("handleInvalidSignersOnAggSigFail.computeAggSigOnValidNodes", "error", err.Error())
		return nil, nil, err
	}

	return bitmap, sig, nil
}

func (sr *subroundEndRound) computeAggSigOnValidNodes() ([]byte, []byte, error) {
	threshold := sr.getThreshold()
	numValidSigShares := sr.ComputeSize(bls.SrSignature)

	if check.IfNil(sr.GetHeader()) {
		return nil, nil, spos.ErrNilHeader
	}

	if numValidSigShares < threshold {
		return nil, nil, fmt.Errorf("%w: number of valid sig shares lower than threshold, numSigShares: %d, threshold: %d",
			spos.ErrInvalidNumSigShares, numValidSigShares, threshold)
	}

	bitmap := sr.GenerateBitmap(bls.SrSignature)
	err := sr.checkSignaturesValidity(bitmap)
	if err != nil {
		return nil, nil, err
	}

	sig, err := sr.SigningHandler().AggregateSigs(bitmap, sr.GetHeader().GetEpoch())
	if err != nil {
		return nil, nil, err
	}

	err = sr.SigningHandler().SetAggregatedSig(sig)
	if err != nil {
		return nil, nil, err
	}

	log.Trace("computeAggSigOnValidNodes",
		"bitmap", bitmap,
		"threshold", threshold,
		"numValidSigShares", numValidSigShares,
	)

	return bitmap, sig, nil
}

func (sr *subroundEndRound) createAndBroadcastProof(
	signature []byte,
	bitmap []byte,
	sender string,
) error {
	if sr.EquivalentProofsPool().HasProof(sr.ShardCoordinator().SelfId(), sr.GetData()) {
		// no need to broadcast a proof if already received and verified one
		return ErrProofAlreadyPropagated
	}
	if sr.ShouldRefuseCompetingParent(sr.GetHeader().GetEpoch(), sr.GetHeader().GetRound()) {
		return ErrProofAlreadyPropagated
	}

	headerProof := &block.HeaderProof{
		PubKeysBitmap:       bitmap,
		AggregatedSignature: signature,
		HeaderHash:          sr.GetData(),
		HeaderEpoch:         sr.GetHeader().GetEpoch(),
		HeaderNonce:         sr.GetHeader().GetNonce(),
		HeaderShardId:       sr.GetHeader().GetShardID(),
		HeaderRound:         sr.GetHeader().GetRound(),
		IsStartOfEpoch:      sr.GetHeader().IsStartOfEpochBlock(),
	}

	added := sr.EquivalentProofsPool().AddProof(headerProof)
	if !added {
		log.Debug("createAndBroadcastProof failed to add proof from self")
		return ErrProofAlreadyPropagated
	}

	err := sr.BroadcastMessenger().BroadcastEquivalentProof(headerProof, []byte(sender))
	if err != nil {
		return err
	}

	log.Debug("step 3: block header proof has been sent",
		"proof sender", hex.EncodeToString([]byte(sender)))

	return nil
}

func (sr *subroundEndRound) getEquivalentProofSender() string {
	if sr.IsNodeInConsensusGroup(sr.SelfPubKey()) {
		return sr.SelfPubKey() // single key mode
	}

	return sr.getRandomManagedKeyProofSender()
}

func (sr *subroundEndRound) getRandomManagedKeyProofSender() string {
	// in multikey mode, we randomly select one managed key for the proof
	consensusKeysManagedByCurrentNode := make([]string, 0)
	for _, validator := range sr.ConsensusGroup() {
		if !sr.IsKeyManagedBySelf([]byte(validator)) {
			continue
		}

		consensusKeysManagedByCurrentNode = append(consensusKeysManagedByCurrentNode, validator)
	}

	if len(consensusKeysManagedByCurrentNode) == 0 {
		return sr.SelfPubKey() // fallback return self pub key, should never happen
	}

	randIdx := rand.Intn(len(consensusKeysManagedByCurrentNode))
	randManagedKey := consensusKeysManagedByCurrentNode[randIdx]

	return randManagedKey
}

func (sr *subroundEndRound) createAndBroadcastInvalidSigners(
	invalidSigners []byte,
	invalidSignersPubKeys []string,
	sender string,
) {
	if !commonConsensus.ShouldConsiderSelfKeyInConsensus(sr.NodeRedundancyHandler()) && !sr.IsMultiKeyInConsensusGroup() {
		return
	}

	cnsMsg := consensus.NewConsensusMessage(
		sr.GetData(),
		nil,
		nil,
		nil,
		[]byte(sender),
		nil,
		int(bls.MtInvalidSigners),
		sr.RoundHandler().Index(),
		sr.ChainID(),
		nil,
		nil,
		nil,
		sr.GetAssociatedPid([]byte(sender)),
		invalidSigners,
	)

	sr.InvalidSignersCache().AddInvalidSigners(sr.GetData(), invalidSigners, invalidSignersPubKeys)

	err := sr.BroadcastMessenger().BroadcastConsensusMessage(cnsMsg)
	if err != nil {
		log.Debug("doEndRoundJob.BroadcastConsensusMessage", "error", err.Error())
		return
	}

	log.Debug("step 3: invalid signers info has been sent", "sender", hex.EncodeToString([]byte(sender)))
}

func (sr *subroundEndRound) updateMetricsForLeader() {
	if !sr.IsSelfLeader() {
		return
	}

	sr.appStatusHandler.Increment(common.MetricCountAcceptedBlocks)

	roundTimeStamp := sr.RoundHandler().TimeStamp()
	timeSinceRound := time.Since(roundTimeStamp)
	sr.appStatusHandler.SetStringValue(common.MetricConsensusRoundState,
		fmt.Sprintf("valid block produced in %s", timeSinceRound.String()))
}

// doEndRoundConsensusCheck method checks if the consensus is achieved
func (sr *subroundEndRound) doEndRoundConsensusCheck() bool {
	if sr.GetRoundCanceled() {
		return false
	}

	return sr.IsSubroundFinished(sr.Current())
}

func (sr *subroundEndRound) checkSignaturesValidity(bitmap []byte) error {
	consensusGroup := sr.ConsensusGroup()

	shouldApplyFallbackValidation := sr.FallbackHeaderValidator().ShouldApplyFallbackValidation(sr.GetHeader())
	err := common.IsConsensusBitmapValid(log, consensusGroup, bitmap, shouldApplyFallbackValidation)
	if err != nil {
		return err
	}

	signers := headerCheck.ComputeSignersPublicKeys(consensusGroup, bitmap)
	for _, pubKey := range signers {
		isSigJobDone, err := sr.JobDone(pubKey, bls.SrSignature)
		if err != nil {
			return err
		}

		if !isSigJobDone {
			return spos.ErrNilSignature
		}
	}

	return nil
}

func (sr *subroundEndRound) isOutOfTime() bool {
	startTime := sr.GetRoundTimeStamp()
	maxTime := sr.RoundHandler().TimeDuration() * time.Duration(sr.ProcessingThresholdPercent()) / 100
	if sr.RoundHandler().RemainingTime(startTime, maxTime) < 0 {
		log.Debug("canceled round, time is out",
			"round", sr.SyncTimer().FormattedCurrentTime(), sr.RoundHandler().Index(),
			"subround", sr.Name())

		sr.SetRoundCanceled(true)
		return true
	}

	return false
}

func (sr *subroundEndRound) getMinConsensusGroupIndexOfManagedKeys() int {
	minIdx := sr.ConsensusGroupSize()

	for idx, validator := range sr.ConsensusGroup() {
		if !sr.IsKeyManagedBySelf([]byte(validator)) {
			continue
		}

		if idx < minIdx {
			minIdx = idx
		}
	}

	return minIdx
}

func (sr *subroundEndRound) waitForSignalSync() bool {
	if sr.IsSubroundFinished(sr.Current()) {
		return true
	}

	if sr.checkReceivedSignaturesOrProof() {
		return true
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go sr.waitSignatures(ctx)
	timerBetweenStatusChecks := time.NewTimer(timeBetweenSignaturesChecks)
	defer timerBetweenStatusChecks.Stop()

	remainingSRTime := sr.remainingTime()
	timeout := time.NewTimer(remainingSRTime)
	defer timeout.Stop()
	for {
		select {
		case <-timerBetweenStatusChecks.C:
			if sr.IsSubroundFinished(sr.Current()) {
				log.Trace("subround already finished", "subround", sr.Name())
				return true
			}

			if sr.checkReceivedSignaturesOrProof() {
				return true
			}
			timerBetweenStatusChecks.Reset(timeBetweenSignaturesChecks)
		case <-timeout.C:
			log.Debug("timeout while waiting for signatures or final info", "subround", sr.Name())
			return false
		}
	}
}

func (sr *subroundEndRound) waitSignatures(ctx context.Context) {
	remainingTime := sr.remainingTime()
	if sr.IsSubroundFinished(sr.Current()) {
		return
	}
	sr.SetWaitingAllSignaturesTimeOut(true)

	timer := time.NewTimer(remainingTime)
	defer timer.Stop()

	select {
	case <-timer.C:
	case <-ctx.Done():
	}
	select {
	case sr.ConsensusChannel() <- true:
	default:
	}
}

// maximum time to wait for signatures
func (sr *subroundEndRound) remainingTime() time.Duration {
	startTime := sr.RoundHandler().TimeStamp()
	maxTime := time.Duration(float64(sr.StartTime()) + float64(sr.EndTime()-sr.StartTime())*waitingAllSigsMaxTimeThreshold)
	remainingTime := sr.RoundHandler().RemainingTime(startTime, maxTime)

	return remainingTime
}

// receivedSignature method is called when a signature is received through the signature channel.
// If the signature is valid, then the jobDone map corresponding to the node which sent it,
// is set on true for the subround Signature
func (sr *subroundEndRound) receivedSignature(_ context.Context, cnsDta *consensus.Message) bool {
	node := string(cnsDta.PubKey)
	pkForLogs := core.GetTrimmedPk(hex.EncodeToString(cnsDta.PubKey))

	if !sr.IsConsensusDataSet() {
		return false
	}

	if !sr.IsNodeInConsensusGroup(node) {
		sr.PeerHonestyHandler().ChangeScore(
			node,
			spos.GetConsensusTopicID(sr.ShardCoordinator()),
			spos.ValidatorPeerHonestyDecreaseFactor,
		)

		return false
	}

	if !sr.IsConsensusDataEqual(cnsDta.BlockHeaderHash) {
		return false
	}

	if sr.IsJobDone(node, bls.SrSignature) {
		return false
	}
	if !sr.CanProcessReceivedMessage(cnsDta, sr.RoundHandler().Index(), sr.Current()) {
		return false
	}

	if sr.HasProofForCompetingBlock() {
		log.Debug("receivedSignature: competing block proof detected, dropping signature")
		return false
	}

	remainingTime := sr.remainingTime()
	if remainingTime <= 0 {
		return false
	}

	index, err := sr.ConsensusGroupIndex(node)
	if err != nil {
		log.Debug("receivedSignature.ConsensusGroupIndex",
			"node", pkForLogs,
			"error", err.Error())
		return false
	}

	err = sr.SigningHandler().StoreSignatureShare(uint16(index), cnsDta.SignatureShare)
	if err != nil {
		log.Debug("receivedSignature.StoreSignatureShare",
			"node", pkForLogs,
			"index", index,
			"error", err.Error())
		return false
	}

	err = sr.SetJobDone(node, bls.SrSignature, true)
	if err != nil {
		log.Debug("receivedSignature.SetJobDone",
			"node", pkForLogs,
			"subround", sr.Name(),
			"error", err.Error())
		return false
	}

	sr.PeerHonestyHandler().ChangeScore(
		node,
		spos.GetConsensusTopicID(sr.ShardCoordinator()),
		spos.ValidatorPeerHonestyIncreaseFactor,
	)

	return true
}

func (sr *subroundEndRound) getThreshold() int {
	threshold, fallbackApplied := computeSignatureThreshold(sr.Subround, sr.GetHeader())
	if fallbackApplied {
		log.Warn("subroundEndRound.checkReceivedSignaturesOrProof: fallback validation has been applied",
			"minimum number of signatures required", threshold,
			"actual number of signatures received", sr.getNumOfSignaturesCollected(),
		)
	}

	return threshold
}

func (sr *subroundEndRound) checkReceivedSignaturesOrProof() bool {
	threshold := sr.getThreshold()

	areSignaturesCollected, numSigs := sr.areSignaturesCollected(threshold)
	areAllSignaturesCollected := numSigs == sr.ConsensusGroupSize()
	isProofReceived := sr.EquivalentProofsPool().HasProof(sr.ShardCoordinator().SelfId(), sr.GetData())

	isSignatureCollectionDone := isProofReceived || areAllSignaturesCollected || (areSignaturesCollected && sr.GetWaitingAllSignaturesTimeOut())

	isSelfJobDone := sr.IsSelfJobDone(bls.SrSignature)

	shouldStopWaitingSignatures := isSelfJobDone && isSignatureCollectionDone
	if shouldStopWaitingSignatures {
		log.Debug("step 2: signatures collection done",
			"subround", sr.Name(),
			"signatures received", numSigs,
			"is proof received", isProofReceived,
			"total signatures", len(sr.ConsensusGroup()),
			"threshold", threshold)

		return true
	}

	return false
}

func (sr *subroundEndRound) getNumOfSignaturesCollected() int {
	n := 0

	for i := 0; i < len(sr.ConsensusGroup()); i++ {
		node := sr.ConsensusGroup()[i]

		isSignJobDone, err := sr.JobDone(node, bls.SrSignature)
		if err != nil {
			log.Debug("getNumOfSignaturesCollected.JobDone",
				"node", node,
				"subround", sr.Name(),
				"error", err.Error())
			continue
		}

		if isSignJobDone {
			n++
		}
	}

	return n
}

func (sr *subroundEndRound) updateNonceDeltaMetrics() {
	if !sr.GetHeader().IsHeaderV3() {
		return
	}

	lastExecutionResultHeaderNonce := common.GetLastExecutionResultNonce(sr.GetHeader())

	sr.appStatusHandler.SetUInt64Value(common.MetricDeltaHeaderNonceLastExecutionResultNonce,
		sr.GetHeader().GetNonce()-lastExecutionResultHeaderNonce)
}

// updateConsensusMetricsProof sets the consensus metrics
func (sr *subroundEndRound) updateConsensusMetricsProof() {

	currentTime := sr.SyncTimer().CurrentTime()
	metricsTime := currentTime.Sub(sr.RoundHandler().TimeStamp()).Nanoseconds()

	sr.worker.ConsensusMetrics().SetProofReceived(uint64(metricsTime))
}

// areSignaturesCollected method checks if the signatures received from the nodes, belonging to the current
// jobDone group, are more than the necessary given threshold
func (sr *subroundEndRound) areSignaturesCollected(threshold int) (bool, int) {
	n := sr.getNumOfSignaturesCollected()
	return n >= threshold, n
}

// triggerAOTSelection triggers ahead-of-time transaction selection for the next block
// This is called after a block commits to prepare transactions for when this node becomes leader
func (sr *subroundEndRound) triggerAOTSelection() {
	aotSelector := sr.AOTSelector()
	if check.IfNil(aotSelector) {
		return
	}

	committedHeader := sr.GetHeader()
	if check.IfNil(committedHeader) {
		log.Debug("triggerAOTSelection: no committed header available")
		return
	}

	currentRound := uint64(sr.RoundHandler().Index())
	aotSelector.TriggerAOTSelection(committedHeader, currentRound)
}

// IsInterfaceNil returns true if there is no value under the interface
func (sr *subroundEndRound) IsInterfaceNil() bool {
	return sr == nil
}
