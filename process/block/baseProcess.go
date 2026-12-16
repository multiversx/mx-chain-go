package block

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"
	outportcore "github.com/multiversx/mx-chain-core-go/data/outport"
	"github.com/multiversx/mx-chain-core-go/data/scheduled"
	"github.com/multiversx/mx-chain-core-go/data/typeConverters"
	"github.com/multiversx/mx-chain-core-go/display"
	"github.com/multiversx/mx-chain-core-go/hashing"
	"github.com/multiversx/mx-chain-core-go/marshal"
	logger "github.com/multiversx/mx-chain-logger-go"

	nodeFactory "github.com/multiversx/mx-chain-go/cmd/node/factory"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/common/errChan"
	"github.com/multiversx/mx-chain-go/common/holders"
	"github.com/multiversx/mx-chain-go/common/logging"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/consensus"
	"github.com/multiversx/mx-chain-go/dataRetriever"
	"github.com/multiversx/mx-chain-go/dblookupext"
	debugFactory "github.com/multiversx/mx-chain-go/debug/factory"
	"github.com/multiversx/mx-chain-go/outport"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/block/bootstrapStorage"
	"github.com/multiversx/mx-chain-go/process/block/cutoff"
	"github.com/multiversx/mx-chain-go/process/block/processedMb"
	"github.com/multiversx/mx-chain-go/process/headerCheck"
	"github.com/multiversx/mx-chain-go/sharding"
	"github.com/multiversx/mx-chain-go/sharding/nodesCoordinator"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/state/factory"
	"github.com/multiversx/mx-chain-go/state/parsers"
	"github.com/multiversx/mx-chain-go/storage"
	"github.com/multiversx/mx-chain-go/storage/storageunit"
)

const (
	cleanupHeadersDelta                  = 5
	waitForExecutionResultsCheckInterval = 5 * time.Millisecond

	maxGapForEWLThreshold   = 250 // cap to prevent pathological configs
	ewlEntriesPerResult     = 2   // OldRoot + NewRoot per commit
	ewlTolerancePercent     = 130 // 30% tolerance over expected size
	ewlThresholdMinBaseline = 10  // minimum baseline to avoid false resets on small gaps
)

var log = logger.GetOrCreate("process/block")

// CrossShardIncomingMbsCreationResult represents the result of creating cross-shard mini blocks
type CrossShardIncomingMbsCreationResult struct {
	HeaderFinished    bool
	HasMissingData    bool
	PendingMiniBlocks []block.MiniblockAndHash
	AddedMiniBlocks   []block.MiniblockAndHash
}

type hashAndHdr struct {
	hdr  data.HeaderHandler
	hash []byte
}

type splitTxsResult struct {
	incomingMiniBlocks        []data.MiniBlockHeaderHandler
	outGoingMiniBlocks        []data.MiniBlockHeaderHandler
	incomingTransactions      map[string][]data.TransactionHandler
	outgoingTransactionHashes [][]byte
	outgoingTransactions      []data.TransactionHandler
}

type baseProcessor struct {
	shardCoordinator        sharding.Coordinator
	nodesCoordinator        nodesCoordinator.NodesCoordinator
	accountsDB              map[state.AccountsDbIdentifier]state.AccountsAdapter
	accountsProposal        state.AccountsAdapter
	forkDetector            process.ForkDetector
	hasher                  hashing.Hasher
	marshalizer             marshal.Marshalizer
	store                   dataRetriever.StorageService
	uint64Converter         typeConverters.Uint64ByteSliceConverter
	blockSizeThrottler      process.BlockSizeThrottler
	epochStartTrigger       process.EpochStartTriggerHandler
	headerValidator         process.HeaderConstructionValidator
	blockChainHook          process.BlockChainHookHandler
	txCoordinator           process.TransactionCoordinator
	roundHandler            consensus.RoundHandler
	bootStorer              process.BootStorer
	requestBlockBodyHandler process.RequestBlockBodyHandler
	requestHandler          process.RequestHandler
	blockTracker            process.BlockTracker
	miniBlockTracker        process.MiniBlockTracker
	dataPool                dataRetriever.PoolsHolder
	feeHandler              process.TransactionFeeHandler
	blockChain              data.ChainHandler
	hdrsForCurrBlock        HeadersForBlock
	genesisNonce            uint64
	mutProcessDebugger      sync.RWMutex
	processDebugger         process.Debugger
	processStatusHandler    common.ProcessStatusHandler
	managedPeersHolder      common.ManagedPeersHolder
	sentSignaturesTracker   process.SentSignaturesTracker

	versionedHeaderFactory       nodeFactory.VersionedHeaderFactory
	headerIntegrityVerifier      process.HeaderIntegrityVerifier
	scheduledTxsExecutionHandler process.ScheduledTxsExecutionHandler
	blockProcessingCutoffHandler cutoff.BlockProcessingCutoffHandler

	appStatusHandler core.AppStatusHandler
	blockProcessor   blockProcessor
	txCounter        *transactionCounter

	outportHandler                outport.OutportHandler
	outportDataProvider           outport.DataProviderOutport
	historyRepo                   dblookupext.HistoryRepository
	epochNotifier                 process.EpochNotifier
	enableEpochsHandler           common.EnableEpochsHandler
	roundNotifier                 process.RoundNotifier
	enableRoundsHandler           common.EnableRoundsHandler
	vmContainerFactory            process.VirtualMachinesContainerFactory
	vmContainer                   process.VirtualMachinesContainer
	gasConsumedProvider           gasConsumedProvider
	economicsData                 process.EconomicsDataHandler
	epochChangeGracePeriodHandler common.EpochChangeGracePeriodHandler
	stateAccessesCollector        state.StateAccessesCollector
	processConfigsHandler         common.ProcessConfigsHandler

	processDataTriesOnCommitEpoch bool
	lastRestartNonce              uint64
	lastSignaledFinalNonce        uint64
	pruningDelay                  uint32
	processedMiniBlocksTracker    process.ProcessedMiniBlocksTracker
	receiptsRepository            receiptsRepository

	mutNonceOfFirstCommittedBlock sync.RWMutex
	nonceOfFirstCommittedBlock    core.OptionalUint64

	proofsPool                         dataRetriever.ProofsPool
	executionResultsInclusionEstimator process.InclusionEstimator
	miniBlocksSelectionSession         MiniBlocksSelectionSession
	executionResultsVerifier           ExecutionResultsVerifier
	missingDataResolver                MissingDataResolver
	gasComputation                     process.GasComputation
	executionManager                   process.ExecutionManager
	txExecutionOrderHandler            common.TxExecutionOrderHandler
	aotSelector                        process.AOTTransactionSelector
	maxProposalNonceGap                uint64
	ewlResetThreshold                  int
	closingNodeStarted                 *atomic.Bool

	lastPrunedHeaderHash  []byte
	lastPrunedHeaderNonce uint64
	mutLastPrunedHeader   sync.RWMutex
}

type bootStorerDataArgs struct {
	headerInfo                 bootstrapStorage.BootstrapHeaderInfo
	lastSelfNotarizedHeaders   []bootstrapStorage.BootstrapHeaderInfo
	round                      uint64
	highestFinalBlockNonce     uint64
	pendingMiniBlocks          []bootstrapStorage.PendingMiniBlocksInfo
	processedMiniBlocks        []bootstrapStorage.MiniBlocksInMeta
	nodesCoordinatorConfigKey  []byte
	epochStartTriggerConfigKey []byte
}

// NewBaseProcessor will create a new instance of baseProcessor
func NewBaseProcessor(arguments ArgBaseProcessor) (*baseProcessor, error) {
	err := checkProcessorParameters(arguments)
	if err != nil {
		return nil, err
	}

	processDebugger, err := createDisabledProcessDebugger()
	if err != nil {
		return nil, err
	}

	genesisHdr := arguments.DataComponents.Blockchain().GetGenesisHeader()
	if check.IfNil(genesisHdr) {
		return nil, fmt.Errorf("%w for genesis header in DataComponents.Blockchain", process.ErrNilHeaderHandler)
	}

	maxProposalNonceGap := arguments.Config.GeneralSettings.MaxProposalNonceGap
	if maxProposalNonceGap < defaultMaxProposalNonceGap {
		maxProposalNonceGap = defaultMaxProposalNonceGap
	}

	ewlResetThreshold := computeEWLResetThreshold(maxProposalNonceGap)

	base := &baseProcessor{
		accountsDB:                         arguments.AccountsDB,
		accountsProposal:                   arguments.AccountsProposal,
		blockSizeThrottler:                 arguments.BlockSizeThrottler,
		forkDetector:                       arguments.ForkDetector,
		hasher:                             arguments.CoreComponents.Hasher(),
		marshalizer:                        arguments.CoreComponents.InternalMarshalizer(),
		store:                              arguments.DataComponents.StorageService(),
		shardCoordinator:                   arguments.BootstrapComponents.ShardCoordinator(),
		feeHandler:                         arguments.FeeHandler,
		nodesCoordinator:                   arguments.NodesCoordinator,
		uint64Converter:                    arguments.CoreComponents.Uint64ByteSliceConverter(),
		requestHandler:                     arguments.RequestHandler,
		appStatusHandler:                   arguments.StatusCoreComponents.AppStatusHandler(),
		blockChainHook:                     arguments.BlockChainHook,
		txCoordinator:                      arguments.TxCoordinator,
		epochStartTrigger:                  arguments.EpochStartTrigger,
		headerValidator:                    arguments.HeaderValidator,
		roundHandler:                       arguments.CoreComponents.RoundHandler(),
		bootStorer:                         arguments.BootStorer,
		blockTracker:                       arguments.BlockTracker,
		dataPool:                           arguments.DataComponents.Datapool(),
		blockChain:                         arguments.DataComponents.Blockchain(),
		outportHandler:                     arguments.StatusComponents.OutportHandler(),
		genesisNonce:                       genesisHdr.GetNonce(),
		versionedHeaderFactory:             arguments.BootstrapComponents.VersionedHeaderFactory(),
		headerIntegrityVerifier:            arguments.BootstrapComponents.HeaderIntegrityVerifier(),
		historyRepo:                        arguments.HistoryRepository,
		epochNotifier:                      arguments.CoreComponents.EpochNotifier(),
		enableEpochsHandler:                arguments.CoreComponents.EnableEpochsHandler(),
		roundNotifier:                      arguments.CoreComponents.RoundNotifier(),
		enableRoundsHandler:                arguments.CoreComponents.EnableRoundsHandler(),
		epochChangeGracePeriodHandler:      arguments.CoreComponents.EpochChangeGracePeriodHandler(),
		vmContainerFactory:                 arguments.VMContainersFactory,
		vmContainer:                        arguments.VmContainer,
		processDataTriesOnCommitEpoch:      arguments.Config.Debug.EpochStart.ProcessDataTrieOnCommitEpoch,
		gasConsumedProvider:                arguments.GasHandler,
		economicsData:                      arguments.CoreComponents.EconomicsData(),
		scheduledTxsExecutionHandler:       arguments.ScheduledTxsExecutionHandler,
		pruningDelay:                       pruningDelay,
		processedMiniBlocksTracker:         arguments.ProcessedMiniBlocksTracker,
		receiptsRepository:                 arguments.ReceiptsRepository,
		processDebugger:                    processDebugger,
		outportDataProvider:                arguments.OutportDataProvider,
		processStatusHandler:               arguments.CoreComponents.ProcessStatusHandler(),
		blockProcessingCutoffHandler:       arguments.BlockProcessingCutoffHandler,
		managedPeersHolder:                 arguments.ManagedPeersHolder,
		sentSignaturesTracker:              arguments.SentSignaturesTracker,
		stateAccessesCollector:             arguments.StateAccessesCollector,
		proofsPool:                         arguments.DataComponents.Datapool().Proofs(),
		hdrsForCurrBlock:                   arguments.HeadersForBlock,
		processConfigsHandler:              arguments.CoreComponents.ProcessConfigsHandler(),
		executionResultsInclusionEstimator: arguments.ExecutionResultsInclusionEstimator,
		miniBlocksSelectionSession:         arguments.MiniBlocksSelectionSession,
		executionResultsVerifier:           arguments.ExecutionResultsVerifier,
		missingDataResolver:                arguments.MissingDataResolver,
		gasComputation:                     arguments.GasComputation,
		executionManager:                   arguments.ExecutionManager,
		txExecutionOrderHandler:            arguments.TxExecutionOrderHandler,
		aotSelector:                        arguments.AOTSelector,
		maxProposalNonceGap:                maxProposalNonceGap,
		ewlResetThreshold:                  ewlResetThreshold,
		closingNodeStarted:                 arguments.CoreComponents.ClosingNodeStarted(),
		miniBlockTracker:                   arguments.MiniBlockTracker,
	}

	err = base.OnExecutedBlock(genesisHdr, genesisHdr.GetRootHash())
	if err != nil {
		return nil, err
	}

	return base, nil
}

func checkForNils(
	headerHandler data.HeaderHandler,
	bodyHandler data.BodyHandler,
) error {
	if check.IfNil(headerHandler) {
		return process.ErrNilBlockHeader
	}
	if check.IfNil(bodyHandler) {
		return process.ErrNilBlockBody
	}
	return nil
}

// checkBlockValidity method checks if the given block is valid
func (bp *baseProcessor) checkBlockValidity(
	headerHandler data.HeaderHandler,
	bodyHandler data.BodyHandler,
) error {

	err := checkForNils(headerHandler, bodyHandler)
	if err != nil {
		return err
	}

	currentBlockHeader := bp.blockChain.GetCurrentBlockHeader()

	if check.IfNil(currentBlockHeader) {
		if headerHandler.GetNonce() == bp.genesisNonce+1 { // first block after genesis
			if bytes.Equal(headerHandler.GetPrevHash(), bp.blockChain.GetGenesisHeaderHash()) {
				return bp.checkTimestamp(headerHandler)
			}

			log.Debug("hash does not match",
				"local block hash", bp.blockChain.GetGenesisHeaderHash(),
				"received previous hash", headerHandler.GetPrevHash())

			return process.ErrBlockHashDoesNotMatch
		}

		log.Debug("nonce does not match",
			"local block nonce", 0,
			"received nonce", headerHandler.GetNonce())

		return process.ErrWrongNonceInBlock
	}

	if headerHandler.GetRound() <= currentBlockHeader.GetRound() {
		log.Debug("round does not match",
			"local block round", currentBlockHeader.GetRound(),
			"received block round", headerHandler.GetRound())

		return process.ErrLowerRoundInBlock
	}

	if headerHandler.GetNonce() != currentBlockHeader.GetNonce()+1 {
		log.Debug("nonce does not match",
			"local block nonce", currentBlockHeader.GetNonce(),
			"received nonce", headerHandler.GetNonce())

		return process.ErrWrongNonceInBlock
	}

	if !bytes.Equal(headerHandler.GetPrevHash(), bp.blockChain.GetCurrentBlockHeaderHash()) {
		log.Debug("hash does not match",
			"local block hash", bp.blockChain.GetCurrentBlockHeaderHash(),
			"received previous hash", headerHandler.GetPrevHash())

		return process.ErrBlockHashDoesNotMatch
	}

	if !bytes.Equal(headerHandler.GetPrevRandSeed(), currentBlockHeader.GetRandSeed()) {
		log.Debug("random seed does not match",
			"local random seed", currentBlockHeader.GetRandSeed(),
			"received previous random seed", headerHandler.GetPrevRandSeed())

		return process.ErrRandSeedDoesNotMatch
	}

	// verification of epoch
	if headerHandler.GetEpoch() < currentBlockHeader.GetEpoch() {
		return process.ErrEpochDoesNotMatch
	}

	return bp.checkTimestamp(headerHandler)
}

func (bp *baseProcessor) checkTimestamp(headerHandler data.HeaderHandler) error {
	_, headerTimestampMs, err := common.GetHeaderTimestamps(headerHandler, bp.enableEpochsHandler)
	if err != nil {
		return err
	}

	expectedTimestampMs := bp.roundHandler.GetTimeStampForRound(headerHandler.GetRound())
	if headerTimestampMs != expectedTimestampMs {
		log.Debug("timestamp does not match",
			"expected timestamp ms", expectedTimestampMs,
			"received timestamp ms", headerTimestampMs)

		return process.ErrInvalidTimestamp
	}

	return nil
}

// checkScheduledData checks if the scheduled data from the given header matches the locally computed scheduled data
func (bp *baseProcessor) checkScheduledData(headerHandler data.HeaderHandler) error {
	if !bp.enableEpochsHandler.IsFlagEnabled(common.ScheduledMiniBlocksFlag) {
		return nil
	}

	if check.IfNil(headerHandler) {
		return process.ErrNilBlockHeader
	}

	additionalData := headerHandler.GetAdditionalData()
	if check.IfNil(additionalData) {
		return process.ErrNilAdditionalData
	}

	if !bytes.Equal(additionalData.GetScheduledRootHash(), bp.getRootHash()) {
		log.Debug("scheduled root hash does not match",
			"current root hash", bp.getRootHash(),
			"header scheduled root hash", additionalData.GetScheduledRootHash())
		return process.ErrScheduledRootHashDoesNotMatch
	}

	scheduledGasAndFees := bp.scheduledTxsExecutionHandler.GetScheduledGasAndFees()
	if additionalData.GetScheduledAccumulatedFees().Cmp(scheduledGasAndFees.AccumulatedFees) != 0 ||
		additionalData.GetScheduledDeveloperFees().Cmp(scheduledGasAndFees.DeveloperFees) != 0 ||
		additionalData.GetScheduledGasProvided() != scheduledGasAndFees.GasProvided ||
		additionalData.GetScheduledGasPenalized() != scheduledGasAndFees.GasPenalized ||
		additionalData.GetScheduledGasRefunded() != scheduledGasAndFees.GasRefunded {
		log.Debug("scheduled gas and fees do not match",
			"header accumulated fees", additionalData.GetScheduledAccumulatedFees(),
			"computed accumulated fees", scheduledGasAndFees.AccumulatedFees,
			"header developer fees", additionalData.GetScheduledDeveloperFees(),
			"computed developer fees", scheduledGasAndFees.DeveloperFees,
			"header gas provided", additionalData.GetScheduledGasProvided(),
			"computed gas provided", scheduledGasAndFees.GasProvided,
			"header gas penalized", additionalData.GetScheduledGasPenalized(),
			"computed gas penalized", scheduledGasAndFees.GasPenalized,
			"header gas refunded", additionalData.GetScheduledGasRefunded(),
			"computed gas refunded", scheduledGasAndFees.GasRefunded)
		return process.ErrScheduledGasAndFeesDoesNotMatch
	}

	return nil
}

// checkHeaderExecutionResultNonceGap validates the nonce gap between a header's nonce
// and its last execution result's header nonce
func (bp *baseProcessor) checkHeaderExecutionResultNonceGap(header data.HeaderHandler) error {
	headerNonce := header.GetNonce()
	lastExecutionResultNonce := common.GetLastExecutionResultNonce(header)

	if lastExecutionResultNonce > headerNonce {
		return process.ErrInvalidLastExecutionResult
	}

	nonceGap := headerNonce - lastExecutionResultNonce
	if nonceGap > bp.maxProposalNonceGap {
		return fmt.Errorf("%w: header nonce %d has nonce gap of %d from last execution result nonce %d, max allowed gap is %d",
			process.ErrNonceGapTooLarge,
			headerNonce,
			nonceGap,
			lastExecutionResultNonce,
			bp.maxProposalNonceGap)
	}

	return nil
}

// verifyStateRoot verifies the state root hash given as parameter against the
// Merkle trie root hash stored for accounts and returns if equal or not
func (bp *baseProcessor) verifyStateRoot(rootHash []byte) bool {
	trieRootHash, err := bp.accountsDB[state.UserAccountsState].RootHash()
	if err != nil {
		log.Debug("verify account.RootHash", "error", err.Error())
	}

	return bytes.Equal(trieRootHash, rootHash)
}

// getRootHash returns the accounts merkle tree root hash
func (bp *baseProcessor) getRootHash() []byte {
	rootHash, err := bp.accountsDB[state.UserAccountsState].RootHash()
	if err != nil {
		log.Trace("get account.RootHash", "error", err.Error())
	}

	return rootHash
}

func (bp *baseProcessor) requestHeadersIfMissing(
	sortedHdrs []data.HeaderHandler,
	shardId uint32,
) error {

	prevHdr, _, err := bp.blockTracker.GetLastCrossNotarizedHeader(shardId)
	if err != nil {
		return err
	}

	lastNotarizedHdrEpoch := prevHdr.GetEpoch()
	lastNotarizedHdrRound := prevHdr.GetRound()
	lastNotarizedHdrNonce := prevHdr.GetNonce()

	missingNonces := make([]uint64, 0)
	for i := 0; i < len(sortedHdrs); i++ {
		currHdr := sortedHdrs[i]
		if check.IfNil(currHdr) {
			continue
		}

		hdrTooOld := currHdr.GetRound() <= lastNotarizedHdrRound
		if hdrTooOld {
			continue
		}

		maxNumNoncesToAdd := process.MaxHeaderRequestsAllowed - int(int64(prevHdr.GetNonce())-int64(lastNotarizedHdrNonce))
		if maxNumNoncesToAdd <= 0 {
			break
		}

		noncesDiff := int64(currHdr.GetNonce()) - int64(prevHdr.GetNonce())
		nonces := addMissingNonces(noncesDiff, prevHdr.GetNonce(), maxNumNoncesToAdd)
		missingNonces = append(missingNonces, nonces...)

		prevHdr = currHdr
	}

	maxNumNoncesToAdd := process.MaxHeaderRequestsAllowed - int(int64(prevHdr.GetNonce())-int64(lastNotarizedHdrNonce))
	if maxNumNoncesToAdd > 0 {
		lastRound := bp.roundHandler.Index() - 1
		roundsDiff := lastRound - int64(prevHdr.GetRound())
		nonces := addMissingNonces(roundsDiff, prevHdr.GetNonce(), maxNumNoncesToAdd)
		missingNonces = append(missingNonces, nonces...)
	}

	for _, nonce := range missingNonces {
		bp.addHeaderIntoTrackerPool(nonce, shardId)
		go bp.requestHeaderIfNeeded(nonce, shardId)
		go bp.requestProofIfNeeded(nonce, shardId, lastNotarizedHdrEpoch)
	}

	return nil
}

func addMissingNonces(diff int64, lastNonce uint64, maxNumNoncesToAdd int) []uint64 {
	missingNonces := make([]uint64, 0)

	if diff < 2 {
		return missingNonces
	}

	numNonces := uint64(diff) - 1
	startNonce := lastNonce + 1
	endNonce := startNonce + numNonces

	for nonce := startNonce; nonce < endNonce; nonce++ {
		missingNonces = append(missingNonces, nonce)
		if len(missingNonces) >= maxNumNoncesToAdd {
			break
		}
	}

	return missingNonces
}

func displayHeader(
	headerHandler data.HeaderHandler,
	headerProof data.HeaderProofHandler,
) []*display.LineData {
	var valStatRootHash, epochStartMetaHash, scheduledRootHash []byte
	metaHeader, isMetaHeader := headerHandler.(data.MetaHeaderHandler)
	if isMetaHeader {
		valStatRootHash = metaHeader.GetValidatorStatsRootHash()
	} else {
		shardHeader, isShardHeader := headerHandler.(data.ShardHeaderHandler)
		if isShardHeader {
			epochStartMetaHash = shardHeader.GetEpochStartMetaHash()
		}
	}
	additionalData := headerHandler.GetAdditionalData()
	if !check.IfNil(additionalData) {
		scheduledRootHash = additionalData.GetScheduledRootHash()
	}

	var aggregatedSig, bitmap []byte
	var proofShard, proofEpoch uint32
	var proofRound, proofNonce uint64
	var isStartOfEpoch, hasProofInfo bool
	if !check.IfNil(headerProof) {
		hasProofInfo = true
		aggregatedSig, bitmap = headerProof.GetAggregatedSignature(), headerProof.GetPubKeysBitmap()
		proofShard = headerProof.GetHeaderShardId()
		proofEpoch = headerProof.GetHeaderEpoch()
		proofRound = headerProof.GetHeaderRound()
		proofNonce = headerProof.GetHeaderNonce()
		isStartOfEpoch = headerProof.GetIsStartOfEpoch()
	}

	logLines := []*display.LineData{
		display.NewLineData(false, []string{
			"",
			"ChainID",
			logger.DisplayByteSlice(headerHandler.GetChainID())}),
		display.NewLineData(false, []string{
			"",
			"Epoch",
			fmt.Sprintf("%d", headerHandler.GetEpoch())}),
		display.NewLineData(false, []string{
			"",
			"Round",
			fmt.Sprintf("%d", headerHandler.GetRound())}),
		display.NewLineData(false, []string{
			"",
			"TimeStamp",
			fmt.Sprintf("%d", headerHandler.GetTimeStamp())}),
		display.NewLineData(false, []string{
			"",
			"Nonce",
			fmt.Sprintf("%d", headerHandler.GetNonce())}),
		display.NewLineData(false, []string{
			"",
			"Prev hash",
			logger.DisplayByteSlice(headerHandler.GetPrevHash())}),
		display.NewLineData(false, []string{
			"",
			"Prev rand seed",
			logger.DisplayByteSlice(headerHandler.GetPrevRandSeed())}),
		display.NewLineData(false, []string{
			"",
			"Rand seed",
			logger.DisplayByteSlice(headerHandler.GetRandSeed())}),
		display.NewLineData(false, []string{
			"",
			"Signature",
			logger.DisplayByteSlice(headerHandler.GetSignature())}),
		display.NewLineData(false, []string{
			"",
			"Leader's Signature",
			logger.DisplayByteSlice(headerHandler.GetLeaderSignature())}),
		display.NewLineData(false, []string{
			"",
			"Validator stats root hash",
			logger.DisplayByteSlice(valStatRootHash)}),
		display.NewLineData(false, []string{
			"",
			"Receipts hash",
			logger.DisplayByteSlice(headerHandler.GetReceiptsHash())}),
		display.NewLineData(!headerHandler.IsHeaderV3(), []string{
			"",
			"Epoch start meta hash",
			logger.DisplayByteSlice(epochStartMetaHash)}),
	}

	if headerHandler.IsHeaderV3() {
		if isMetaHeader {
			logLines = append(logLines, display.NewLineData(false, []string{
				"",
				"Is epoch change proposed",
				fmt.Sprintf("%t", metaHeader.IsEpochChangeProposed())}))
		}

		lastExecResult, _ := common.GetLastBaseExecutionResultHandler(headerHandler)
		if !check.IfNil(lastExecResult) {
			horizontalLineAfterLastExecResult := len(headerHandler.GetExecutionResultsHandlers()) == 0
			logLines = append(logLines, display.NewLineData(horizontalLineAfterLastExecResult, []string{
				"",
				"Last execution result",
				logger.DisplayByteSlice(lastExecResult.GetHeaderHash())}))
		}

		for idx, execRes := range headerHandler.GetExecutionResultsHandlers() {
			shouldAddHorizontalLine := idx == len(headerHandler.GetExecutionResultsHandlers())-1
			logLines = append(logLines, display.NewLineData(shouldAddHorizontalLine, []string{
				"",
				fmt.Sprintf("Execution result %d", execRes.GetHeaderNonce()),
				logger.DisplayByteSlice(execRes.GetHeaderHash())}))
		}
	} else {
		logLines = append(logLines,
			display.NewLineData(false, []string{
				"",
				"Scheduled root hash",
				logger.DisplayByteSlice(scheduledRootHash)}),
			display.NewLineData(false, []string{
				"",
				"Root hash",
				logger.DisplayByteSlice(headerHandler.GetRootHash())}))
	}

	if hasProofInfo {
		logLines = append(logLines,
			display.NewLineData(false, []string{
				"Header proof",
				"Aggregated signature",
				logger.DisplayByteSlice(aggregatedSig)}),
			display.NewLineData(false, []string{
				"",
				"Pub keys bitmap",
				logger.DisplayByteSlice(bitmap)}),
			display.NewLineData(false, []string{
				"",
				"Epoch",
				fmt.Sprintf("%d", proofEpoch)}),
			display.NewLineData(false, []string{
				"",
				"Round",
				fmt.Sprintf("%d", proofRound)}),
			display.NewLineData(false, []string{
				"",
				"Shard",
				fmt.Sprintf("%d", proofShard)}),
			display.NewLineData(false, []string{
				"",
				"Nonce",
				fmt.Sprintf("%d", proofNonce)}),
			display.NewLineData(true, []string{
				"",
				"IsStartOfEpoch",
				fmt.Sprintf("%t", isStartOfEpoch)}),
		)
	}

	return logLines
}

// checkProcessorParameters will check the input parameters values
func checkProcessorParameters(arguments ArgBaseProcessor) error {
	for key := range arguments.AccountsDB {
		if check.IfNil(arguments.AccountsDB[key]) {
			return process.ErrNilAccountsAdapter
		}
	}
	if check.IfNil(arguments.AccountsProposal) {
		return fmt.Errorf("%w for proposal", process.ErrNilAccountsAdapter)
	}
	if check.IfNil(arguments.DataComponents) {
		return process.ErrNilDataComponentsHolder
	}
	if check.IfNil(arguments.CoreComponents) {
		return process.ErrNilCoreComponentsHolder
	}
	if check.IfNil(arguments.BootstrapComponents) {
		return process.ErrNilBootstrapComponentsHolder
	}
	if check.IfNil(arguments.StatusComponents) {
		return process.ErrNilStatusComponentsHolder
	}
	if check.IfNil(arguments.ForkDetector) {
		return process.ErrNilForkDetector
	}
	if check.IfNil(arguments.CoreComponents.Hasher()) {
		return process.ErrNilHasher
	}
	if check.IfNil(arguments.CoreComponents.InternalMarshalizer()) {
		return process.ErrNilMarshalizer
	}
	if check.IfNil(arguments.DataComponents.StorageService()) {
		return process.ErrNilStorage
	}
	if check.IfNil(arguments.BootstrapComponents.ShardCoordinator()) {
		return process.ErrNilShardCoordinator
	}
	if check.IfNil(arguments.NodesCoordinator) {
		return process.ErrNilNodesCoordinator
	}
	if check.IfNil(arguments.CoreComponents.Uint64ByteSliceConverter()) {
		return process.ErrNilUint64Converter
	}
	if check.IfNil(arguments.RequestHandler) {
		return process.ErrNilRequestHandler
	}
	if check.IfNil(arguments.EpochStartTrigger) {
		return process.ErrNilEpochStartTrigger
	}
	if check.IfNil(arguments.CoreComponents.RoundHandler()) {
		return process.ErrNilRoundHandler
	}
	if check.IfNil(arguments.BootStorer) {
		return process.ErrNilStorage
	}
	if check.IfNil(arguments.BlockChainHook) {
		return process.ErrNilBlockChainHook
	}
	if check.IfNil(arguments.TxCoordinator) {
		return process.ErrNilTransactionCoordinator
	}
	if check.IfNil(arguments.HeaderValidator) {
		return process.ErrNilHeaderValidator
	}
	if check.IfNil(arguments.BlockTracker) {
		return process.ErrNilBlockTracker
	}
	if check.IfNil(arguments.MiniBlockTracker) {
		return process.ErrNilMiniBlockTracker
	}
	if check.IfNil(arguments.FeeHandler) {
		return process.ErrNilEconomicsFeeHandler
	}
	if check.IfNil(arguments.DataComponents.Blockchain()) {
		return process.ErrNilBlockChain
	}
	if check.IfNil(arguments.BlockSizeThrottler) {
		return process.ErrNilBlockSizeThrottler
	}
	if check.IfNil(arguments.StatusComponents.OutportHandler()) {
		return process.ErrNilOutportHandler
	}
	if check.IfNil(arguments.HistoryRepository) {
		return process.ErrNilHistoryRepository
	}
	if check.IfNil(arguments.BootstrapComponents.HeaderIntegrityVerifier()) {
		return process.ErrNilHeaderIntegrityVerifier
	}
	if check.IfNil(arguments.CoreComponents.EpochNotifier()) {
		return process.ErrNilEpochNotifier
	}
	enableEpochsHandler := arguments.CoreComponents.EnableEpochsHandler()
	if check.IfNil(enableEpochsHandler) {
		return process.ErrNilEnableEpochsHandler
	}
	err := core.CheckHandlerCompatibility(enableEpochsHandler, []core.EnableEpochFlag{
		common.ScheduledMiniBlocksFlag,
		common.StakingV2Flag,
		common.CurrentRandomnessOnSortingFlag,
		common.AndromedaFlag,
		common.FullShardDataValidationFlag,
		common.RelayedTransactionsV1V2DisableFlag,
	})
	if err != nil {
		return err
	}
	if check.IfNil(arguments.CoreComponents.EpochChangeGracePeriodHandler()) {
		return process.ErrNilEpochChangeGracePeriodHandler
	}
	if check.IfNil(arguments.CoreComponents.RoundNotifier()) {
		return process.ErrNilRoundNotifier
	}
	if check.IfNil(arguments.CoreComponents.EnableRoundsHandler()) {
		return process.ErrNilEnableRoundsHandler
	}
	if check.IfNil(arguments.StatusCoreComponents) {
		return process.ErrNilStatusCoreComponentsHolder
	}
	if check.IfNil(arguments.StatusCoreComponents.AppStatusHandler()) {
		return process.ErrNilAppStatusHandler
	}
	if check.IfNil(arguments.GasHandler) {
		return process.ErrNilGasHandler
	}
	if check.IfNil(arguments.CoreComponents.EconomicsData()) {
		return process.ErrNilEconomicsData
	}
	if check.IfNil(arguments.OutportDataProvider) {
		return process.ErrNilOutportDataProvider
	}
	if check.IfNil(arguments.ScheduledTxsExecutionHandler) {
		return process.ErrNilScheduledTxsExecutionHandler
	}
	if check.IfNil(arguments.BootstrapComponents.VersionedHeaderFactory()) {
		return process.ErrNilVersionedHeaderFactory
	}
	if check.IfNil(arguments.ProcessedMiniBlocksTracker) {
		return process.ErrNilProcessedMiniBlocksTracker
	}
	if check.IfNil(arguments.ReceiptsRepository) {
		return process.ErrNilReceiptsRepository
	}
	if check.IfNil(arguments.BlockProcessingCutoffHandler) {
		return process.ErrNilBlockProcessingCutoffHandler
	}
	if check.IfNil(arguments.ManagedPeersHolder) {
		return process.ErrNilManagedPeersHolder
	}
	if check.IfNil(arguments.SentSignaturesTracker) {
		return process.ErrNilSentSignatureTracker
	}
	if check.IfNil(arguments.StateAccessesCollector) {
		return process.ErrNilStateAccessesCollector
	}
	if check.IfNil(arguments.HeadersForBlock) {
		return process.ErrNilHeadersForBlock
	}
	if check.IfNil(arguments.DataComponents.Datapool()) {
		return process.ErrNilDataPoolHolder
	}
	if check.IfNil(arguments.DataComponents.Datapool().Headers()) {
		return process.ErrNilHeadersDataPool
	}
	if check.IfNil(arguments.DataComponents.Datapool().Transactions()) {
		return process.ErrNilTransactionPool
	}
	if check.IfNil(arguments.DataComponents.Datapool().DirectSentTransactions()) {
		return process.ErrNilDirectSentCache
	}
	if check.IfNil(arguments.ExecutionResultsInclusionEstimator) {
		return process.ErrNilExecutionResultsInclusionEstimator
	}
	if check.IfNil(arguments.MiniBlocksSelectionSession) {
		return process.ErrNilMiniBlocksSelectionSession
	}
	if check.IfNil(arguments.ExecutionResultsVerifier) {
		return process.ErrNilExecutionResultsVerifier
	}
	if check.IfNil(arguments.MissingDataResolver) {
		return process.ErrNilMissingDataResolver
	}
	if check.IfNil(arguments.GasComputation) {
		return process.ErrNilGasComputation
	}
	if check.IfNil(arguments.ExecutionManager) {
		return process.ErrNilExecutionManager
	}
	if check.IfNil(arguments.TxExecutionOrderHandler) {
		return process.ErrNilTxExecutionOrderHandler
	}
	if check.IfNil(arguments.AOTSelector) {
		return process.ErrNilAOTSelector
	}
	if arguments.CoreComponents.ClosingNodeStarted() == nil {
		return process.ErrNilClosingNodeStartedFlag
	}

	return nil
}

func (bp *baseProcessor) createBlockStarted() error {
	bp.hdrsForCurrBlock.Reset()
	scheduledGasAndFees := bp.scheduledTxsExecutionHandler.GetScheduledGasAndFees()
	bp.txCoordinator.CreateBlockStarted()
	bp.feeHandler.CreateBlockStarted(scheduledGasAndFees)

	err := bp.txCoordinator.AddIntermediateTransactions(bp.scheduledTxsExecutionHandler.GetScheduledIntermediateTxs(), nil)
	if err != nil {
		return err
	}

	return nil
}

func (bp *baseProcessor) verifyFees(header data.HeaderHandler) error {
	if header.GetAccumulatedFees().Cmp(bp.feeHandler.GetAccumulatedFees()) != 0 {
		return process.ErrAccumulatedFeesDoNotMatch
	}
	if header.GetDeveloperFees().Cmp(bp.feeHandler.GetDeveloperFees()) != 0 {
		return process.ErrDeveloperFeesDoNotMatch
	}

	return nil
}

// TODO: remove bool parameter and give instead the set to sort
func (bp *baseProcessor) sortHeadersForCurrentBlockByNonce(usedInBlock bool) (map[uint32][]data.HeaderHandler, error) {
	hdrsForCurrentBlock, err := bp.hdrsForCurrBlock.ComputeHeadersForCurrentBlock(usedInBlock)
	if err != nil {
		return nil, err
	}

	// sort headers for each shard
	for _, hdrsForShard := range hdrsForCurrentBlock {
		process.SortHeadersByNonce(hdrsForShard)
	}

	return hdrsForCurrentBlock, nil
}

func (bp *baseProcessor) sortHeaderHashesForCurrentBlockByNonce(usedInBlock bool) (map[uint32][][]byte, error) {
	hdrsForCurrentBlockInfo, err := bp.hdrsForCurrBlock.ComputeHeadersForCurrentBlockInfo(usedInBlock)
	if err != nil {
		return nil, err
	}

	for _, hdrsForShard := range hdrsForCurrentBlockInfo {
		if len(hdrsForShard) > 1 {
			sort.Slice(hdrsForShard, func(i, j int) bool {
				return hdrsForShard[i].GetNonce() < hdrsForShard[j].GetNonce()
			})
		}
	}

	hdrsHashesForCurrentBlock := make(map[uint32][][]byte, len(hdrsForCurrentBlockInfo))
	for shardId, hdrsForShard := range hdrsForCurrentBlockInfo {
		for _, hdrForShard := range hdrsForShard {
			hdrsHashesForCurrentBlock[shardId] = append(hdrsHashesForCurrentBlock[shardId], hdrForShard.GetHash())
		}
	}

	return hdrsHashesForCurrentBlock, nil
}

func (bp *baseProcessor) createMiniBlockHeaderHandlersForExecutionResults(body *block.Body) (int, []data.MiniBlockHeaderHandler, error) {
	if len(body.MiniBlocks) == 0 {
		return 0, nil, nil
	}

	totalTxCount := 0
	miniBlockHeaderHandlers := make([]data.MiniBlockHeaderHandler, len(body.MiniBlocks))
	var err error
	var txCount int
	for i := 0; i < len(body.MiniBlocks); i++ {
		txCount, miniBlockHeaderHandlers[i], err = bp.createMbHeaderWithoutReservedFields(body.MiniBlocks[i])
		if err != nil {
			return 0, nil, err
		}
		totalTxCount += txCount

		err = setMiniBlockHeaderReservedFieldForExecutionResults(miniBlockHeaderHandlers[i])
		if err != nil {
			return 0, nil, err
		}
	}

	return totalTxCount, miniBlockHeaderHandlers, nil
}

func (bp *baseProcessor) createMiniBlockHeaderHandlers(
	body *block.Body,
	processedMiniBlocksDestMeInfo map[string]*processedMb.ProcessedMiniBlockInfo,
) (int, []data.MiniBlockHeaderHandler, error) {
	if len(body.MiniBlocks) == 0 {
		return 0, nil, nil
	}

	totalTxCount := 0
	miniBlockHeaderHandlers := make([]data.MiniBlockHeaderHandler, len(body.MiniBlocks))
	var err error
	var txCount int
	for i := 0; i < len(body.MiniBlocks); i++ {
		txCount, miniBlockHeaderHandlers[i], err = bp.createMbHeaderWithoutReservedFields(body.MiniBlocks[i])
		if err != nil {
			return 0, nil, err
		}
		totalTxCount += txCount

		err = bp.setMiniBlockHeaderReservedField(body.MiniBlocks[i], miniBlockHeaderHandlers[i], processedMiniBlocksDestMeInfo)
		if err != nil {
			return 0, nil, err
		}
	}

	return totalTxCount, miniBlockHeaderHandlers, nil
}

func (bp *baseProcessor) createMbHeaderWithoutReservedFields(miniBlock *block.MiniBlock) (int, data.MiniBlockHeaderHandler, error) {
	miniBlockHash, err := core.CalculateHash(bp.marshalizer, bp.hasher, miniBlock)
	if err != nil {
		return 0, nil, err
	}
	txCount := len(miniBlock.TxHashes)

	mbHeaderHandler := &block.MiniBlockHeader{
		Hash:            miniBlockHash,
		SenderShardID:   miniBlock.SenderShardID,
		ReceiverShardID: miniBlock.ReceiverShardID,
		TxCount:         uint32(txCount),
		Type:            miniBlock.Type,
	}

	return txCount, mbHeaderHandler, nil
}

func setMiniBlockHeaderReservedFieldForExecutionResults(
	miniBlockHeaderHandler data.MiniBlockHeaderHandler,
) error {

	err := miniBlockHeaderHandler.SetIndexOfFirstTxProcessed(0)
	if err != nil {
		return err
	}

	err = miniBlockHeaderHandler.SetIndexOfLastTxProcessed(int32(miniBlockHeaderHandler.GetTxCount()) - 1)
	if err != nil {
		return err
	}

	err = miniBlockHeaderHandler.SetProcessingType(int32(block.Normal))
	if err != nil {
		return err
	}

	return miniBlockHeaderHandler.SetConstructionState(int32(block.Final))
}

func (bp *baseProcessor) setMiniBlockHeaderReservedField(
	miniBlock *block.MiniBlock,
	miniBlockHeaderHandler data.MiniBlockHeaderHandler,
	processedMiniBlocksDestMeInfo map[string]*processedMb.ProcessedMiniBlockInfo,
) error {
	if !bp.enableEpochsHandler.IsFlagEnabled(common.ScheduledMiniBlocksFlag) {
		return nil
	}

	err := bp.setIndexOfFirstTxProcessed(miniBlockHeaderHandler)
	if err != nil {
		return err
	}

	err = bp.setIndexOfLastTxProcessed(miniBlockHeaderHandler, processedMiniBlocksDestMeInfo)
	if err != nil {
		return err
	}

	notEmpty := len(miniBlock.TxHashes) > 0
	isScheduledMiniBlock := notEmpty && bp.scheduledTxsExecutionHandler.IsScheduledTx(miniBlock.TxHashes[0])
	if isScheduledMiniBlock {
		return bp.setProcessingTypeAndConstructionStateForScheduledMb(miniBlockHeaderHandler, processedMiniBlocksDestMeInfo)
	}

	return bp.setProcessingTypeAndConstructionStateForNormalMb(miniBlockHeaderHandler, processedMiniBlocksDestMeInfo)
}

func (bp *baseProcessor) setIndexOfFirstTxProcessed(miniBlockHeaderHandler data.MiniBlockHeaderHandler) error {
	processedMiniBlockInfo, _ := bp.processedMiniBlocksTracker.GetProcessedMiniBlockInfo(miniBlockHeaderHandler.GetHash())
	return miniBlockHeaderHandler.SetIndexOfFirstTxProcessed(processedMiniBlockInfo.IndexOfLastTxProcessed + 1)
}

func (bp *baseProcessor) setIndexOfLastTxProcessed(
	miniBlockHeaderHandler data.MiniBlockHeaderHandler,
	processedMiniBlocksDestMeInfo map[string]*processedMb.ProcessedMiniBlockInfo,
) error {
	processedMiniBlockInfo := processedMiniBlocksDestMeInfo[string(miniBlockHeaderHandler.GetHash())]
	if processedMiniBlockInfo != nil {
		return miniBlockHeaderHandler.SetIndexOfLastTxProcessed(processedMiniBlockInfo.IndexOfLastTxProcessed)
	}

	return miniBlockHeaderHandler.SetIndexOfLastTxProcessed(int32(miniBlockHeaderHandler.GetTxCount()) - 1)
}

func (bp *baseProcessor) setProcessingTypeAndConstructionStateForScheduledMb(
	miniBlockHeaderHandler data.MiniBlockHeaderHandler,
	processedMiniBlocksDestMeInfo map[string]*processedMb.ProcessedMiniBlockInfo,
) error {
	err := miniBlockHeaderHandler.SetProcessingType(int32(block.Scheduled))
	if err != nil {
		return err
	}

	if miniBlockHeaderHandler.GetSenderShardID() == bp.shardCoordinator.SelfId() {
		err = miniBlockHeaderHandler.SetConstructionState(int32(block.Proposed))
		if err != nil {
			return err
		}
	} else {
		constructionState := getConstructionState(miniBlockHeaderHandler, processedMiniBlocksDestMeInfo)
		err = miniBlockHeaderHandler.SetConstructionState(constructionState)
		if err != nil {
			return err
		}
	}
	return nil
}

func (bp *baseProcessor) setProcessingTypeAndConstructionStateForNormalMb(
	miniBlockHeaderHandler data.MiniBlockHeaderHandler,
	processedMiniBlocksDestMeInfo map[string]*processedMb.ProcessedMiniBlockInfo,
) error {
	if bp.scheduledTxsExecutionHandler.IsMiniBlockExecuted(miniBlockHeaderHandler.GetHash()) {
		err := miniBlockHeaderHandler.SetProcessingType(int32(block.Processed))
		if err != nil {
			return err
		}
	} else {
		err := miniBlockHeaderHandler.SetProcessingType(int32(block.Normal))
		if err != nil {
			return err
		}
	}

	constructionState := getConstructionState(miniBlockHeaderHandler, processedMiniBlocksDestMeInfo)
	err := miniBlockHeaderHandler.SetConstructionState(constructionState)
	if err != nil {
		return err
	}

	return nil
}

func getConstructionState(
	miniBlockHeaderHandler data.MiniBlockHeaderHandler,
	processedMiniBlocksDestMeInfo map[string]*processedMb.ProcessedMiniBlockInfo,
) int32 {
	constructionState := int32(block.Final)
	if isPartiallyExecuted(miniBlockHeaderHandler, processedMiniBlocksDestMeInfo) {
		constructionState = int32(block.PartialExecuted)
	}

	return constructionState
}

func isPartiallyExecuted(
	miniBlockHeaderHandler data.MiniBlockHeaderHandler,
	processedMiniBlocksDestMeInfo map[string]*processedMb.ProcessedMiniBlockInfo,
) bool {
	processedMiniBlockInfo := processedMiniBlocksDestMeInfo[string(miniBlockHeaderHandler.GetHash())]
	return processedMiniBlockInfo != nil && !processedMiniBlockInfo.FullyProcessed
}

func checkConstructionStateProcessingTypeAndIndexesCorrectnessProposal(
	miniBlockHeader data.MiniBlockHeaderHandler,
	miniBlock *block.MiniBlock,
	blockShardID uint32,
) error {
	// for Supernova all miniBlocks not part of an execution result need to have construction state Proposed
	if miniBlockHeader.GetConstructionState() != int32(block.Proposed) {
		return process.ErrWrongMiniBlockConstructionState
	}
	if miniBlockHeader.GetProcessingType() != int32(block.Normal) {
		return process.ErrWrongMiniBlockProcessingType
	}
	if miniBlock.SenderShardID != blockShardID {
		// incoming miniBlock bytes are pinned to meta-notarized source results and
		// their body processing type is never read on execution, so it is not constrained
		return nil
	}

	return checkSelfSenderMiniBlockProposal(miniBlockHeader, miniBlock, blockShardID)
}

func checkSelfSenderMiniBlockProposal(
	miniBlockHeader data.MiniBlockHeaderHandler,
	miniBlock *block.MiniBlock,
	blockShardID uint32,
) error {
	if blockShardID == core.MetachainShardId {
		return process.ErrSelfSenderMiniBlockOnMeta
	}
	if miniBlock.GetProcessingType() != int32(block.Normal) {
		return fmt.Errorf("%w: body processing type %d", process.ErrInvalidSelfSenderMiniBlock, miniBlock.GetProcessingType())
	}
	if miniBlock.ReceiverShardID != blockShardID {
		return fmt.Errorf("%w: receiver shard id %d", process.ErrInvalidSelfSenderMiniBlock, miniBlock.ReceiverShardID)
	}
	if miniBlock.Type != block.TxBlock {
		return fmt.Errorf("%w: type %s", process.ErrInvalidSelfSenderMiniBlock, miniBlock.Type)
	}
	if len(miniBlock.TxHashes) == 0 {
		return fmt.Errorf("%w: no transactions", process.ErrInvalidSelfSenderMiniBlock)
	}

	lastTxIndex := int32(len(miniBlock.TxHashes)) - 1
	if miniBlockHeader.GetIndexOfFirstTxProcessed() != 0 || miniBlockHeader.GetIndexOfLastTxProcessed() != lastTxIndex {
		return process.ErrInvalidSelfSenderIndexes
	}

	return nil
}

func checkMiniBlockFieldsAgainstHeader(mbHdr data.MiniBlockHeaderHandler, miniBlock *block.MiniBlock) error {
	if mbHdr.GetTxCount() != uint32(len(miniBlock.TxHashes)) {
		return process.ErrHeaderBodyMismatch
	}

	if mbHdr.GetReceiverShardID() != miniBlock.ReceiverShardID {
		return fmt.Errorf("%w: different mb receiver shard ID", process.ErrHeaderBodyMismatch)
	}

	if mbHdr.GetSenderShardID() != miniBlock.SenderShardID {
		return fmt.Errorf("%w: different mb sender shard ID", process.ErrHeaderBodyMismatch)
	}

	if mbHdr.GetTypeInt32() != int32(miniBlock.Type) {
		return fmt.Errorf("%w: different mb sender type", process.ErrHeaderBodyMismatch)
	}

	return nil
}

// checkProposalMiniBlocksConsistency validates created proposal miniBlocks against the
// same per-miniblock and ordering rules enforced at verification, without re-hashing
func checkProposalMiniBlocksConsistency(
	miniBlockHeaders []data.MiniBlockHeaderHandler,
	miniBlocks block.MiniBlockSlice,
	blockShardID uint32,
) error {
	if len(miniBlocks) != len(miniBlockHeaders) {
		log.Warn("checkProposalMiniBlocksConsistency: num of mini blocks and mini block headers does not match",
			"num of mb", len(miniBlocks), "num of mbh", len(miniBlockHeaders))
		return process.ErrNumOfMiniBlocksAndMiniBlocksHeadersMismatch
	}

	selfSenderSeen := false
	for i, miniBlock := range miniBlocks {
		if miniBlock == nil {
			return process.ErrNilMiniBlock
		}
		mbHeader := miniBlockHeaders[i]
		if mbHeader == nil {
			return process.ErrNilMiniBlockHeader
		}

		err := checkMiniBlockFieldsAgainstHeader(mbHeader, miniBlock)
		if err != nil {
			return err
		}

		if selfSenderSeen {
			if miniBlock.SenderShardID == blockShardID {
				return process.ErrMultipleSelfSenderMiniBlocks
			}
			return process.ErrSelfSenderMiniBlockNotLast
		}
		selfSenderSeen = miniBlock.SenderShardID == blockShardID

		err = checkConstructionStateProcessingTypeAndIndexesCorrectnessProposal(mbHeader, miniBlock, blockShardID)
		if err != nil {
			return err
		}
	}

	return nil
}

type supernovaTransitionState struct {
	firstNonFinalMiniBlockHash []byte
	numNonFinalMiniBlocks      int
	hasUnfinishedMiniBlocks    bool
}

func (state supernovaTransitionState) isReady() bool {
	return state.numNonFinalMiniBlocks == 0 && !state.hasUnfinishedMiniBlocks
}

func (bp *baseProcessor) getSupernovaTransitionState(header data.HeaderHandler) supernovaTransitionState {
	state := supernovaTransitionState{}
	numNonFinalMiniBlocks := 0
	for _, mbHeader := range header.GetMiniBlockHeaderHandlers() {
		if !mbHeader.IsFinal() {
			numNonFinalMiniBlocks++
			if state.firstNonFinalMiniBlockHash == nil {
				state.firstNonFinalMiniBlockHash = mbHeader.GetHash()
			}
		}
	}
	state.numNonFinalMiniBlocks = numNonFinalMiniBlocks
	state.hasUnfinishedMiniBlocks = numNonFinalMiniBlocks == 0 &&
		bp.shardCoordinator.SelfId() != core.MetachainShardId &&
		bp.processedMiniBlocksTracker.HasUnfinishedMiniBlocks()

	return state
}

// checkLegacyPredecessorReadyForV3 rejects the transition while legacy work remains in the predecessor or tracker.
func (bp *baseProcessor) checkLegacyPredecessorReadyForV3(header data.HeaderHandler) error {
	prevHeader := bp.blockChain.GetCurrentBlockHeader()
	if check.IfNil(prevHeader) || prevHeader.IsHeaderV3() {
		return nil
	}
	if !bytes.Equal(bp.blockChain.GetCurrentBlockHeaderHash(), header.GetPrevHash()) {
		return nil
	}

	transitionState := bp.getSupernovaTransitionState(prevHeader)
	if transitionState.numNonFinalMiniBlocks > 0 {
		log.Error("supernova transition blocked: the last legacy block still carries non-final mini blocks and their work would be discarded",
			"legacy nonce", prevHeader.GetNonce(),
			"num mini blocks", transitionState.numNonFinalMiniBlocks,
			"first hash", transitionState.firstNonFinalMiniBlockHash,
		)

		return fmt.Errorf("%w: %d non-final mini blocks in legacy block with nonce %d",
			process.ErrLeftoverScheduledMiniBlocksOnTransition,
			transitionState.numNonFinalMiniBlocks,
			prevHeader.GetNonce(),
		)
	}

	if !transitionState.hasUnfinishedMiniBlocks {
		return nil
	}

	log.Error("supernova transition blocked: the processed mini blocks tracker contains unfinished work",
		"legacy nonce", prevHeader.GetNonce(),
	)

	return fmt.Errorf("%w: unfinished tracked mini blocks after legacy block with nonce %d",
		process.ErrLeftoverScheduledMiniBlocksOnTransition,
		prevHeader.GetNonce(),
	)
}

func (bp *baseProcessor) checkSupernovaDrainRules(header data.HeaderHandler) error {
	isInDrainWindow := common.IsInSupernovaDrainWindowForEpochAndRound(
		bp.enableEpochsHandler,
		bp.enableRoundsHandler,
		header.GetEpoch(),
		header.GetRound(),
	)
	if !isInDrainWindow {
		return nil
	}

	for _, miniBlockHeader := range header.GetMiniBlockHeaderHandlers() {
		if miniBlockHeader.GetProcessingType() == int32(block.Scheduled) {
			return process.ErrScheduledMiniBlockInSupernovaDrain
		}
		if miniBlockHeader.GetConstructionState() != int32(block.PartialExecuted) {
			continue
		}

		processedMbInfo, metaBlockHash := bp.processedMiniBlocksTracker.GetProcessedMiniBlockInfo(miniBlockHeader.GetHash())
		isExistingContinuation := processedMbInfo != nil &&
			len(metaBlockHash) > 0 &&
			processedMbInfo.IndexOfLastTxProcessed >= 0 &&
			!processedMbInfo.FullyProcessed
		if !isExistingContinuation {
			return process.ErrNewPartialMiniBlockInSupernovaDrain
		}
	}

	return nil
}

func (bp *baseProcessor) checkMiniBlockWithMiniBlockHeaderWithoutConstructionAndProcessing(mbHash []byte, mbHdr data.MiniBlockHeaderHandler, miniBlock *block.MiniBlock) error {
	if !bytes.Equal(mbHash, mbHdr.GetHash()) {
		return process.ErrHeaderBodyMismatch
	}

	err := checkMiniBlockFieldsAgainstHeader(mbHdr, miniBlock)
	if err != nil {
		return err
	}

	err = process.CheckIfIndexesAreOutOfBound(mbHdr.GetIndexOfFirstTxProcessed(), mbHdr.GetIndexOfLastTxProcessed(), miniBlock)
	if err != nil {
		return err
	}

	err = bp.checkIndexOfFirstTxProcessedAgainstTracker(mbHdr, mbHash)
	if err != nil {
		return err
	}

	return nil
}

func (bp *baseProcessor) checkMiniBlockWithMiniBlockHeaderProposal(mbHash []byte, mbHdr data.MiniBlockHeaderHandler, miniBlock *block.MiniBlock, blockShardID uint32) error {
	err := bp.checkMiniBlockWithMiniBlockHeaderWithoutConstructionAndProcessing(mbHash, mbHdr, miniBlock)
	if err != nil {
		return err
	}
	err = checkConstructionStateProcessingTypeAndIndexesCorrectnessProposal(mbHdr, miniBlock, blockShardID)
	if err != nil {
		return err
	}

	return process.CheckMiniBlock(miniBlock, bp.shardCoordinator)
}

func (bp *baseProcessor) checkMiniBlockWithMiniBlockHeader(mbHash []byte, mbHdr data.MiniBlockHeaderHandler, miniBlock *block.MiniBlock, blockShardID uint32) error {
	err := bp.checkMiniBlockWithMiniBlockHeaderWithoutConstructionAndProcessing(mbHash, mbHdr, miniBlock)
	if err != nil {
		return err
	}
	return checkConstructionStateProcessingTypeAndIndexesCorrectness(mbHdr, miniBlock, blockShardID)
}

// check if header has the same mini blocks as presented in body
func (bp *baseProcessor) checkHeaderBodyCorrelation(miniBlockHeaders []data.MiniBlockHeaderHandler, body *block.Body, blockShardID uint32, headerEpoch uint32, proposal bool) error {
	mbHashesFromHdr := make(map[string]data.MiniBlockHeaderHandler, len(miniBlockHeaders))
	for i := 0; i < len(miniBlockHeaders); i++ {
		if miniBlockHeaders[i] == nil {
			return process.ErrNilMiniBlockHeader
		}

		mbHashesFromHdr[string(miniBlockHeaders[i].GetHash())] = miniBlockHeaders[i]
	}

	if len(miniBlockHeaders) != len(body.MiniBlocks) {
		return process.ErrHeaderBodyMismatch
	}

	if len(mbHashesFromHdr) != len(miniBlockHeaders) {
		return process.ErrDuplicatedHashInBlock
	}

	var mbHdr data.MiniBlockHeaderHandler
	var miniBlock *block.MiniBlock
	var mbHash []byte
	var err error
	selfSenderSeen := false
	for i := 0; i < len(body.MiniBlocks); i++ {
		miniBlock = body.MiniBlocks[i]
		mbHdr = miniBlockHeaders[i]
		if miniBlock == nil {
			return process.ErrNilMiniBlock
		}
		if mbHdr == nil {
			return process.ErrNilMiniBlockHeader
		}

		mbHash, err = core.CalculateHash(bp.marshalizer, bp.hasher, miniBlock)
		if err != nil {
			return err
		}

		mbHashStr := string(mbHash)
		_, ok := mbHashesFromHdr[mbHashStr]
		if !ok {
			return process.ErrHeaderBodyMismatch
		}

		if !proposal {
			err = bp.checkMiniBlockWithMiniBlockHeader(mbHash, mbHdr, miniBlock, blockShardID)
		} else {
			if selfSenderSeen {
				if miniBlock.SenderShardID == blockShardID {
					return process.ErrMultipleSelfSenderMiniBlocks
				}
				return process.ErrSelfSenderMiniBlockNotLast
			}
			selfSenderSeen = miniBlock.SenderShardID == blockShardID
			err = bp.checkMiniBlockWithMiniBlockHeaderProposal(mbHash, mbHdr, miniBlock, blockShardID)
		}
		if err != nil {
			return err
		}

		delete(mbHashesFromHdr, mbHashStr)
	}

	// duplicated tx hashes were legitimate while failed relayed txs v1/v2 were added to invalid miniblocks
	if bp.enableEpochsHandler.IsFlagEnabledInEpoch(common.RelayedTransactionsV1V2DisableFlag, headerEpoch) {
		return checkForDuplicatedTxHashes(body)
	}

	return nil
}

func checkForDuplicatedTxHashes(body *block.Body) error {
	txHashesSeen := make(map[string]struct{})
	for _, miniBlock := range body.MiniBlocks {
		if miniBlock == nil {
			continue
		}
		for _, txHash := range miniBlock.TxHashes {
			txHashStr := string(txHash)
			if _, ok := txHashesSeen[txHashStr]; ok {
				return process.ErrDuplicatedTransactionInBlockBody
			}
			txHashesSeen[txHashStr] = struct{}{}
		}
	}
	return nil
}

// checkConstructionStateProcessingTypeAndIndexesCorrectness validates the (miniBlock,
// miniBlockHeader) pair belonging to a block of shard blockShardID against the legal
// (hdrPT, sender == blockShardID?, allowed state) rows. PartialExecuted is allowed alongside
// the primary state of each processing type, validated by the index check:
//
//	Normal,    yes -> Final
//	Normal,    no  -> Final | PartialExecuted
//	Scheduled, yes -> Proposed | PartialExecuted
//	Scheduled, no  -> Final | PartialExecuted
//	Processed, yes -> Final
//	Processed, no  -> impossible
//
// As a stricter exception, an incoming miniblock at the metachain must be
// Normal and Final.
//
// It also checks body PT validity, type-vs-scheduling, and IndexOfLastTxProcessed vs
// ConstructionState. Body-vs-header PT consistency is enforced only when sender is
// blockShardID; for incoming MBs the body PT belongs to the source shard.
func checkConstructionStateProcessingTypeAndIndexesCorrectness(
	mbh data.MiniBlockHeaderHandler,
	miniBlock *block.MiniBlock,
	blockShardID uint32,
) error {
	bodyPT := miniBlock.GetProcessingType()
	hdrPT := mbh.GetProcessingType()
	mbType := miniBlock.Type
	senderIsBlockShard := mbh.GetSenderShardID() == blockShardID

	// Processed is a header-only re-inclusion tag and must never appear on the body.
	if bodyPT != int32(block.Normal) && bodyPT != int32(block.Scheduled) {
		return fmt.Errorf("%w: body has invalid processing type %d",
			process.ErrInvalidMiniBlockProcessingType, bodyPT)
	}

	if mbType != block.TxBlock {
		if bodyPT != int32(block.Normal) || hdrPT != int32(block.Normal) {
			return fmt.Errorf("%w: miniblock type %s cannot be scheduled (body=%d, header=%d)",
				process.ErrInvalidMiniBlockProcessingTypeForType, mbType, bodyPT, hdrPT)
		}
	}

	constructionState := mbh.GetConstructionState()
	if blockShardID == core.MetachainShardId {
		err := process.CheckIncomingMiniBlockHeaderAtMetachain(mbh)
		if err != nil {
			return err
		}
	}

	switch hdrPT {
	case int32(block.Normal):
		if senderIsBlockShard {
			if bodyPT != int32(block.Normal) {
				return fmt.Errorf("%w: Normal header at sender shard requires Normal body, got body=%d",
					process.ErrProcessingTypeBodyHeaderMismatch, bodyPT)
			}
			if constructionState != int32(block.Final) {
				return fmt.Errorf("%w: Normal header at sender shard requires Final, got %d",
					process.ErrInvalidConstructionState, constructionState)
			}
		} else {
			// an incoming normal miniblock may be partially executed at the destination
			if constructionState != int32(block.Final) && constructionState != int32(block.PartialExecuted) {
				return fmt.Errorf("%w: incoming Normal header requires Final or PartialExecuted, got %d",
					process.ErrInvalidConstructionState, constructionState)
			}
		}
	case int32(block.Scheduled):
		if senderIsBlockShard {
			if bodyPT != int32(block.Scheduled) {
				return fmt.Errorf("%w: header=Scheduled requires body=Scheduled, got body=%d",
					process.ErrProcessingTypeBodyHeaderMismatch, bodyPT)
			}
			if constructionState != int32(block.Proposed) && constructionState != int32(block.PartialExecuted) {
				return fmt.Errorf("%w: Scheduled header at sender shard requires Proposed or PartialExecuted, got %d",
					process.ErrInvalidConstructionState, constructionState)
			}
		} else {
			// incoming body PT belongs to the source shard, so it is not constrained here
			if constructionState != int32(block.Final) && constructionState != int32(block.PartialExecuted) {
				return fmt.Errorf("%w: cross-shard incoming Scheduled requires Final or PartialExecuted, got %d",
					process.ErrInvalidConstructionState, constructionState)
			}
		}
	case int32(block.Processed):
		if bodyPT != int32(block.Scheduled) {
			return fmt.Errorf("%w: header=Processed requires body=Scheduled, got body=%d",
				process.ErrProcessingTypeBodyHeaderMismatch, bodyPT)
		}
		if !senderIsBlockShard {
			return fmt.Errorf("%w: Processed header requires sender == blockShard",
				process.ErrInvalidMiniBlockShardRole)
		}
		if constructionState != int32(block.Final) {
			return fmt.Errorf("%w: Processed header requires Final, got %d",
				process.ErrInvalidConstructionState, constructionState)
		}
	default:
		return fmt.Errorf("%w: unknown header processing type %d",
			process.ErrInvalidMiniBlockProcessingType, hdrPT)
	}

	lastIdx := mbh.GetIndexOfLastTxProcessed()
	finalIdx := int32(mbh.GetTxCount()) - 1
	if constructionState == int32(block.PartialExecuted) && lastIdx == finalIdx {
		return process.ErrIndexDoesNotMatchWithPartialExecutedMiniBlock
	}
	if constructionState != int32(block.PartialExecuted) && lastIdx != finalIdx {
		return process.ErrIndexDoesNotMatchWithFullyExecutedMiniBlock
	}

	return nil
}

func (bp *baseProcessor) checkIndexOfFirstTxProcessedAgainstTracker(mbHdr data.MiniBlockHeaderHandler, miniBlockHash []byte) error {
	selfShardID := bp.shardCoordinator.SelfId()
	isIncomingCross := mbHdr.GetReceiverShardID() == selfShardID && mbHdr.GetSenderShardID() != selfShardID
	if !isIncomingCross {
		return nil
	}

	processedMiniBlockInfo, _ := bp.processedMiniBlocksTracker.GetProcessedMiniBlockInfo(miniBlockHash)
	expectedIndexOfFirstTxProcessed := processedMiniBlockInfo.IndexOfLastTxProcessed + 1
	if mbHdr.GetIndexOfFirstTxProcessed() != expectedIndexOfFirstTxProcessed {
		log.Debug("checkIndexOfFirstTxProcessedAgainstTracker: mismatch",
			"mb hash", miniBlockHash,
			"sender shard", mbHdr.GetSenderShardID(),
			"receiver shard", mbHdr.GetReceiverShardID(),
			"header index of first tx processed", mbHdr.GetIndexOfFirstTxProcessed(),
			"expected index of first tx processed", expectedIndexOfFirstTxProcessed,
		)
		return process.ErrIndexOfFirstTxProcessedMismatch
	}

	return nil
}

func (bp *baseProcessor) checkScheduledMiniBlocksValidity(headerHandler data.HeaderHandler) error {
	if !bp.enableEpochsHandler.IsFlagEnabled(common.ScheduledMiniBlocksFlag) {
		return nil
	}

	scheduledMiniBlocks := bp.scheduledTxsExecutionHandler.GetScheduledMiniBlocks()
	if len(scheduledMiniBlocks) > len(headerHandler.GetMiniBlockHeadersHashes()) {
		log.Debug("baseProcessor.checkScheduledMiniBlocksValidity", "num mbs scheduled", len(scheduledMiniBlocks), "num mbs received", len(headerHandler.GetMiniBlockHeadersHashes()))
		return process.ErrScheduledMiniBlocksMismatch
	}

	for index, scheduledMiniBlock := range scheduledMiniBlocks {
		scheduledMiniBlockHash, err := core.CalculateHash(bp.marshalizer, bp.hasher, scheduledMiniBlock)
		if err != nil {
			return err
		}

		if !bytes.Equal(scheduledMiniBlockHash, headerHandler.GetMiniBlockHeadersHashes()[index]) {
			log.Debug("baseProcessor.checkScheduledMiniBlocksValidity", "index", index, "scheduled mb hash", scheduledMiniBlockHash, "received mb hash", headerHandler.GetMiniBlockHeadersHashes()[index])
			return process.ErrScheduledMiniBlocksMismatch
		}
	}

	return nil
}

func (bp *baseProcessor) requestHeaderByShardAndNonce(shardID uint32, nonce uint64) {
	if shardID == core.MetachainShardId {
		bp.requestHandler.RequestMetaHeaderByNonce(nonce)
	} else {
		bp.requestHandler.RequestShardHeaderByNonce(shardID, nonce)
	}
}

func (bp *baseProcessor) cleanExecutionResultsFromTracker(header data.HeaderHandler) error {
	return bp.executionManager.CleanConfirmedExecutionResults(header)
}

func (bp *baseProcessor) cleanupPools(headerHandler data.HeaderHandler) {
	noncesToPrevFinal := bp.getNoncesToFinal(headerHandler) + 1

	bp.cleanupPoolsForSelf(noncesToPrevFinal)

	if bp.shardCoordinator.SelfId() == core.MetachainShardId {
		for shardID := uint32(0); shardID < bp.shardCoordinator.NumberOfShards(); shardID++ {
			bp.cleanupPoolsForCrossShard(shardID, noncesToPrevFinal)
		}
	} else {
		bp.cleanupPoolsForCrossShard(core.MetachainShardId, noncesToPrevFinal)
	}

	bp.cleanupBlockTrackerPools(noncesToPrevFinal)

	for _, executionResult := range headerHandler.GetExecutionResultsHandlers() {
		executionResultHeaderHash := executionResult.GetHeaderHash()
		// cleanup all intra shard miniblocks
		bp.dataPool.MiniBlocks().Remove(executionResultHeaderHash)
		// cleanup all log events
		bp.dataPool.PostProcessTransactions().Remove(common.PrepareLogEventsKey(executionResultHeaderHash))
		// cleanup all unexecuted transaction from txpool
		bp.cleanupUnexecutableTxsFromPool(executionResultHeaderHash)
	}
}

func (bp *baseProcessor) cleanupUnexecutableTxsFromPool(headerHash []byte) {
	unexecutableTxHashes, err := common.GetCachedUnexecutableTxHashes(bp.dataPool.PostProcessTransactions(), headerHash)
	if err != nil {
		log.Warn("bp.cleanupPools cannot get unexecutable tx hashes", "err", err)
		return
	}

	cacheID := process.ShardCacherIdentifier(bp.shardCoordinator.SelfId(), bp.shardCoordinator.SelfId())
	for _, txHash := range unexecutableTxHashes {
		bp.dataPool.Transactions().RemoveData(txHash, cacheID)
	}

	bp.dataPool.PostProcessTransactions().Remove(common.PrepareUnexecutableTxHashesKey(headerHash))
}

func (bp *baseProcessor) cleanupPoolsForCrossShard(
	shardID uint32,
	noncesToPrevFinal uint64,
) {
	crossNotarizedHeader, _, err := bp.blockTracker.GetCrossNotarizedHeader(shardID, noncesToPrevFinal)
	if err != nil {
		displayCleanupErrorMessage("cleanupPoolsForCrossShard",
			shardID,
			noncesToPrevFinal,
			err)
		return
	}

	bp.cleanupPoolsForHeader(shardID, crossNotarizedHeader, false)
}

func (bp *baseProcessor) cleanupPoolsForSelf(noncesToPrevFinal uint64) {
	shardID := bp.shardCoordinator.SelfId()
	selfNotarizedHeader, _, err := bp.blockTracker.GetSelfNotarizedHeader(shardID, noncesToPrevFinal)
	if err != nil {
		displayCleanupErrorMessage("cleanupPoolsForSelf",
			shardID,
			noncesToPrevFinal,
			err)
		return
	}

	bp.cleanupPoolsForHeader(shardID, selfNotarizedHeader, true)
}

func (bp *baseProcessor) cleanupPoolsForHeader(
	shardID uint32,
	header data.HeaderHandler,
	removeBody bool,
) {
	firstNonceToBeRemoved, shouldRemove := getFirstNonceToBeRemoved(header)
	if !shouldRemove {
		return
	}

	bp.removeHeadersBehindNonceFromPools(
		removeBody,
		shardID,
		firstNonceToBeRemoved,
	)

	if common.IsFlagEnabledAfterEpochsStartBlock(header, bp.enableEpochsHandler, common.AndromedaFlag) {
		err := bp.dataPool.Proofs().CleanupProofsBehindNonce(shardID, firstNonceToBeRemoved)
		if err != nil {
			log.Warn("failed to cleanup notarized proofs behind nonce",
				"firstNonceToBeRemoved", firstNonceToBeRemoved,
				"shardID", shardID,
				"error", err)
		}
	}
}

func getFirstNonceToBeRemoved(headerHandler data.HeaderHandler) (uint64, bool) {
	nonceToBeRemoved := common.GetFirstExecutionResultNonce(headerHandler)
	if nonceToBeRemoved <= cleanupHeadersDelta {
		return 0, false
	}

	nonceToBeRemoved -= cleanupHeadersDelta
	return nonceToBeRemoved, true
}

func (bp *baseProcessor) removeHeadersBehindNonceFromPools(
	shouldRemoveBlockBody bool,
	shardId uint32,
	nonce uint64,
) {
	if nonce <= 1 {
		return
	}

	headersPool := bp.dataPool.Headers()
	nonces := headersPool.Nonces(shardId)
	for _, nonceFromCache := range nonces {
		if nonceFromCache >= nonce {
			continue
		}

		if shouldRemoveBlockBody {
			bp.removeBlocksBody(nonceFromCache, shardId)
		}

		headersPool.RemoveHeaderByNonceAndShardId(nonceFromCache, shardId)
	}
}

func (bp *baseProcessor) removeBlocksBody(nonce uint64, shardId uint32) {
	headersPool := bp.dataPool.Headers()
	headers, _, err := headersPool.GetHeadersByNonceAndShardId(nonce, shardId)
	if err != nil {
		return
	}

	for _, header := range headers {
		errNotCritical := bp.removeBlockBodyOfHeader(header)
		if errNotCritical != nil {
			log.Debug("RemoveBlockDataFromPool", "error", errNotCritical.Error())
		}
	}
}

func (bp *baseProcessor) removeBlockBodyOfHeader(headerHandler data.HeaderHandler) error {
	bodyHandler, err := bp.requestBlockBodyHandler.GetProposedAndExecutedMiniBlockHeaders(headerHandler)
	if err != nil {
		return err
	}

	return bp.removeBlockDataFromPools(headerHandler, bodyHandler)
}

func (bp *baseProcessor) removeBlockDataFromPools(headerHandler data.HeaderHandler, bodyHandler data.BodyHandler) error {
	body, ok := bodyHandler.(*block.Body)
	if !ok {
		return process.ErrWrongTypeAssertion
	}

	err := bp.txCoordinator.RemoveBlockDataFromPool(body)
	if err != nil {
		return err
	}

	err = bp.blockProcessor.removeStartOfEpochBlockDataFromPools(headerHandler, bodyHandler)
	if err != nil {
		return err
	}

	return nil
}

func (bp *baseProcessor) removeTxsFromPools(headerHash []byte, header data.HeaderHandler, body *block.Body) error {
	newBody, _, err := bp.getFinalMiniBlocks(headerHash, header, body)
	if err != nil {
		return err
	}

	rootHashHolder, err := bp.extractRootHashForCleanup(header)
	if err != nil {
		return err
	}

	return bp.txCoordinator.RemoveTxsFromPool(newBody, rootHashHolder)
}

func (bp *baseProcessor) marshalledBodyToBroadcast(body *block.Body) map[uint32][]byte {
	bodies := make(map[uint32]block.MiniBlockSlice)

	for _, miniBlock := range body.MiniBlocks {
		if miniBlock.SenderShardID != bp.shardCoordinator.SelfId() ||
			miniBlock.ReceiverShardID == bp.shardCoordinator.SelfId() {
			continue
		}
		bodies[miniBlock.ReceiverShardID] = append(bodies[miniBlock.ReceiverShardID], miniBlock)
	}

	marshalledData := make(map[uint32][]byte, len(bodies))
	for shardId, subsetBlockBody := range bodies {
		buff, err := bp.marshalizer.Marshal(&block.Body{MiniBlocks: subsetBlockBody})
		if err != nil {
			log.Error("metaProcessor.MarshalizedDataToBroadcast.Marshal", "error", err.Error())
			continue
		}
		marshalledData[shardId] = buff
	}

	return marshalledData
}

func (bp *baseProcessor) getFinalMiniBlocks(headerHash []byte, header data.HeaderHandler, body *block.Body) (*block.Body, map[string]block.MiniBlockSlice, error) {
	if header.IsHeaderV3() {
		return bp.getFinalMiniBlocksFromExecutionResults(header)
	}

	if !bp.enableEpochsHandler.IsFlagEnabled(common.ScheduledMiniBlocksFlag) {
		return body,
			map[string]block.MiniBlockSlice{
				string(headerHash): body.MiniBlocks, // all miniBlocks are from the current header
			}, nil
	}

	var miniBlocks block.MiniBlockSlice

	if len(body.MiniBlocks) != len(header.GetMiniBlockHeaderHandlers()) {
		log.Warn("baseProcessor.getFinalMiniBlocks: num of mini blocks and mini blocks headers does not match", "num of mb", len(body.MiniBlocks), "num of mbh", len(header.GetMiniBlockHeaderHandlers()))
		return nil, nil, process.ErrNumOfMiniBlocksAndMiniBlocksHeadersMismatch
	}

	for index, miniBlock := range body.MiniBlocks {
		miniBlockHeader := header.GetMiniBlockHeaderHandlers()[index]
		if !miniBlockHeader.IsFinal() {
			log.Debug("shardProcessor.getFinalMiniBlocks: do not remove from pool / broadcast mini block which is not final", "mb hash", miniBlockHeader.GetHash())
			continue
		}

		miniBlocks = append(miniBlocks, miniBlock)
	}

	return &block.Body{MiniBlocks: miniBlocks},
		map[string]block.MiniBlockSlice{
			string(headerHash): miniBlocks, // all miniBlocks are from the current header
		}, nil
}

func (bp *baseProcessor) getFinalMiniBlocksFromExecutionResults(
	header data.HeaderHandler,
) (*block.Body, map[string]block.MiniBlockSlice, error) {
	var miniBlocks block.MiniBlockSlice
	miniBlocksMap := make(map[string]block.MiniBlockSlice)

	baseExecutionResults := header.GetExecutionResultsHandlers()
	if len(baseExecutionResults) == 0 {
		return &block.Body{}, miniBlocksMap, nil
	}

	executedMiniBlocksCache := bp.dataPool.ExecutedMiniBlocks()
	for _, baseExecutionResult := range baseExecutionResults {
		miniBlockHeaderHandlers, err := common.GetMiniBlocksHeaderHandlersFromExecResult(baseExecutionResult)
		if err != nil {
			return nil, nil, err
		}

		headerHash := baseExecutionResult.GetHeaderHash()
		for _, miniBlockHeaderHandler := range miniBlockHeaderHandlers {
			mbHash := miniBlockHeaderHandler.GetHash()
			cachedMiniBlock, found := executedMiniBlocksCache.Get(mbHash)
			if !found {
				log.Warn("mini block from execution result not cached after execution",
					"mini block hash", mbHash)
				return nil, nil, process.ErrMissingMiniBlock
			}

			cachedMiniBlockBytes := cachedMiniBlock.([]byte)

			miniBlock := &block.MiniBlock{}
			err = bp.marshalizer.Unmarshal(miniBlock, cachedMiniBlockBytes)
			if err != nil {
				return nil, nil, err
			}

			miniBlocksMap[string(headerHash)] = append(miniBlocksMap[string(headerHash)], miniBlock)
			miniBlocks = append(miniBlocks, miniBlock)
		}
	}

	return &block.Body{MiniBlocks: miniBlocks}, miniBlocksMap, nil
}

func (bp *baseProcessor) cleanupBlockTrackerPools(noncesToPrevFinal uint64) {
	bp.cleanupBlockTrackerPoolsForShard(bp.shardCoordinator.SelfId(), noncesToPrevFinal)

	if bp.shardCoordinator.SelfId() == core.MetachainShardId {
		for shardID := uint32(0); shardID < bp.shardCoordinator.NumberOfShards(); shardID++ {
			bp.cleanupBlockTrackerPoolsForShard(shardID, noncesToPrevFinal)
		}
	} else {
		bp.cleanupBlockTrackerPoolsForShard(core.MetachainShardId, noncesToPrevFinal)
	}
}

func (bp *baseProcessor) cleanupBlockTrackerPoolsForShard(shardID uint32, noncesToPrevFinal uint64) {
	selfNotarizedHeader, _, errSelfNotarized := bp.blockTracker.GetSelfNotarizedHeader(shardID, noncesToPrevFinal)
	if errSelfNotarized != nil {
		displayCleanupErrorMessage("cleanupBlockTrackerPoolsForShard.GetSelfNotarizedHeader",
			shardID,
			noncesToPrevFinal,
			errSelfNotarized)
		return
	}

	selfNotarizedNonce := common.GetLastExecutionResultNonce(selfNotarizedHeader)

	crossNotarizedNonce := uint64(0)
	if shardID != bp.shardCoordinator.SelfId() {
		crossNotarizedHeader, _, errCrossNotarized := bp.blockTracker.GetCrossNotarizedHeader(shardID, noncesToPrevFinal)
		if errCrossNotarized != nil {
			displayCleanupErrorMessage("cleanupBlockTrackerPoolsForShard.GetCrossNotarizedHeader",
				shardID,
				noncesToPrevFinal,
				errCrossNotarized)
			return
		}

		crossNotarizedNonce = common.GetLastExecutionResultNonce(crossNotarizedHeader)
	}

	bp.blockTracker.CleanupHeadersBehindNonce(
		shardID,
		selfNotarizedNonce,
		crossNotarizedNonce,
	)

	log.Trace("cleanupBlockTrackerPoolsForShard.CleanupHeadersBehindNonce",
		"shard", shardID,
		"self notarized nonce", selfNotarizedNonce,
		"cross notarized nonce", crossNotarizedNonce,
		"nonces to previous final", noncesToPrevFinal)
}

func (bp *baseProcessor) prepareDataForBootStorer(args bootStorerDataArgs) {
	lastCrossNotarizedHeaders := bp.getLastCrossNotarizedHeaders()

	bootData := bootstrapStorage.BootstrapData{
		LastHeader:                 args.headerInfo,
		LastCrossNotarizedHeaders:  lastCrossNotarizedHeaders,
		LastSelfNotarizedHeaders:   args.lastSelfNotarizedHeaders,
		PendingMiniBlocks:          args.pendingMiniBlocks,
		ProcessedMiniBlocks:        args.processedMiniBlocks,
		HighestFinalBlockNonce:     args.highestFinalBlockNonce,
		NodesCoordinatorConfigKey:  args.nodesCoordinatorConfigKey,
		EpochStartTriggerConfigKey: args.epochStartTriggerConfigKey,
	}

	startTime := time.Now()

	err := bp.bootStorer.Put(int64(args.round), bootData)
	if err != nil {
		logging.LogErrAsWarnExceptAsDebugIfClosingError(log, err,
			"cannot save boot data in storage",
			"err", err)
	}

	elapsedTime := time.Since(startTime)
	if elapsedTime >= bp.getPutInStorerMaxTime() {
		log.Warn("saveDataForBootStorer", "elapsed time", elapsedTime)
	}
}

func (bp *baseProcessor) getLastCrossNotarizedHeaders() []bootstrapStorage.BootstrapHeaderInfo {
	lastCrossNotarizedHeaders := make([]bootstrapStorage.BootstrapHeaderInfo, 0, bp.shardCoordinator.NumberOfShards()+1)

	for shardID := uint32(0); shardID < bp.shardCoordinator.NumberOfShards(); shardID++ {
		bootstrapHeaderInfo := bp.getLastCrossNotarizedHeadersForShard(shardID)
		if bootstrapHeaderInfo != nil {
			lastCrossNotarizedHeaders = append(lastCrossNotarizedHeaders, *bootstrapHeaderInfo)
		}
	}

	bootstrapHeaderInfo := bp.getLastCrossNotarizedHeadersForShard(core.MetachainShardId)
	if bootstrapHeaderInfo != nil {
		lastCrossNotarizedHeaders = append(lastCrossNotarizedHeaders, *bootstrapHeaderInfo)
	}

	if len(lastCrossNotarizedHeaders) == 0 {
		return nil
	}

	return trimSliceBootstrapHeaderInfo(lastCrossNotarizedHeaders)
}

func (bp *baseProcessor) getLastCrossNotarizedHeadersForShard(shardID uint32) *bootstrapStorage.BootstrapHeaderInfo {
	lastCrossNotarizedHeader, lastCrossNotarizedHeaderHash, err := bp.blockTracker.GetLastCrossNotarizedHeader(shardID)
	if err != nil {
		log.Warn("getLastCrossNotarizedHeadersForShard",
			"shard", shardID,
			"error", err.Error())
		return nil
	}

	if lastCrossNotarizedHeader.GetNonce() == 0 {
		return nil
	}

	headerInfo := &bootstrapStorage.BootstrapHeaderInfo{
		ShardId: lastCrossNotarizedHeader.GetShardID(),
		Nonce:   lastCrossNotarizedHeader.GetNonce(),
		Hash:    lastCrossNotarizedHeaderHash,
	}

	return headerInfo
}

func (bp *baseProcessor) getLastSelfNotarizedHeaders() []bootstrapStorage.BootstrapHeaderInfo {
	lastSelfNotarizedHeaders := make([]bootstrapStorage.BootstrapHeaderInfo, 0, bp.shardCoordinator.NumberOfShards()+1)

	for shardID := uint32(0); shardID < bp.shardCoordinator.NumberOfShards(); shardID++ {
		bootstrapHeaderInfo := bp.getLastSelfNotarizedHeadersForShard(shardID)
		if bootstrapHeaderInfo != nil {
			lastSelfNotarizedHeaders = append(lastSelfNotarizedHeaders, *bootstrapHeaderInfo)
		}
	}

	bootstrapHeaderInfo := bp.getLastSelfNotarizedHeadersForShard(core.MetachainShardId)
	if bootstrapHeaderInfo != nil {
		lastSelfNotarizedHeaders = append(lastSelfNotarizedHeaders, *bootstrapHeaderInfo)
	}

	if len(lastSelfNotarizedHeaders) == 0 {
		return nil
	}

	return trimSliceBootstrapHeaderInfo(lastSelfNotarizedHeaders)
}

func (bp *baseProcessor) getLastSelfNotarizedHeadersForShard(shardID uint32) *bootstrapStorage.BootstrapHeaderInfo {
	lastSelfNotarizedHeader, lastSelfNotarizedHeaderHash, err := bp.blockTracker.GetLastSelfNotarizedHeader(shardID)
	if err != nil {
		log.Warn("getLastSelfNotarizedHeadersForShard",
			"shard", shardID,
			"error", err.Error())
		return nil
	}

	if lastSelfNotarizedHeader.GetNonce() == 0 {
		return nil
	}

	headerInfo := &bootstrapStorage.BootstrapHeaderInfo{
		ShardId: shardID,
		Nonce:   lastSelfNotarizedHeader.GetNonce(),
		Hash:    lastSelfNotarizedHeaderHash,
	}

	return headerInfo
}

func deleteSelfReceiptsMiniBlocks(body *block.Body) *block.Body {
	newBody := &block.Body{}
	for _, mb := range body.MiniBlocks {
		isInShardUnsignedMB := mb.ReceiverShardID == mb.SenderShardID &&
			(mb.Type == block.ReceiptBlock || mb.Type == block.SmartContractResultBlock)
		if isInShardUnsignedMB {
			continue
		}

		newBody.MiniBlocks = append(newBody.MiniBlocks, mb)
	}

	return newBody
}

func (bp *baseProcessor) getNoncesToFinal(headerHandler data.HeaderHandler) uint64 {
	currentBlockNonce := bp.genesisNonce
	if !check.IfNil(headerHandler) {
		currentBlockNonce = headerHandler.GetNonce()
	}

	noncesToFinal := uint64(0)
	finalBlockNonce := bp.getFinalBlockNonce(headerHandler)
	if currentBlockNonce > finalBlockNonce {
		noncesToFinal = currentBlockNonce - finalBlockNonce
	}

	return noncesToFinal
}

func (bp *baseProcessor) getFinalBlockNonce(
	headerHandler data.HeaderHandler,
) uint64 {
	finalBlockNonce := bp.forkDetector.GetHighestFinalBlockNonce()
	if !headerHandler.IsHeaderV3() {
		return finalBlockNonce
	}

	finalHeaderHandler, err := bp.dataPool.Headers().GetHeaderByHash(bp.forkDetector.GetHighestFinalBlockHash())
	if err != nil {
		log.Debug("getFinalBlockNonce: could not find header",
			"hash", bp.forkDetector.GetHighestFinalBlockHash(),
		)
		return finalBlockNonce
	}

	if !finalHeaderHandler.IsHeaderV3() {
		return finalHeaderHandler.GetNonce()
	}

	return common.GetLastExecutionResultNonce(finalHeaderHandler)
}

// DecodeBlockBody method decodes block body from a given byte array
func (bp *baseProcessor) DecodeBlockBody(dta []byte) data.BodyHandler {
	body := &block.Body{}
	if dta == nil {
		return body
	}

	err := bp.marshalizer.Unmarshal(body, dta)
	if err != nil {
		log.Debug("DecodeBlockBody.Unmarshal", "error", err.Error())
		return nil
	}

	return body
}

func (bp *baseProcessor) saveBody(body *block.Body, header data.HeaderHandler, headerHash []byte) {
	startTime := time.Now()
	err := bp.saveProposedTxsToStorage(header, body)
	if err != nil {
		log.Error("saveBody.saveProposedTxsToStorage", "error", err.Error())
	}
	log.Trace("saveBody.SaveTxsToStorage", "time", time.Since(startTime))

	var errNotCritical error
	var marshalizedMiniBlock []byte
	for i := 0; i < len(body.MiniBlocks); i++ {
		marshalizedMiniBlock, errNotCritical = bp.marshalizer.Marshal(body.MiniBlocks[i])
		if errNotCritical != nil {
			log.Warn("saveBody.Marshal", "error", errNotCritical.Error())
			continue
		}

		miniBlockHash := bp.hasher.Compute(string(marshalizedMiniBlock))
		errNotCritical = bp.store.Put(dataRetriever.MiniBlockUnit, miniBlockHash, marshalizedMiniBlock)
		if errNotCritical != nil {
			logging.LogErrAsWarnExceptAsDebugIfClosingError(log, errNotCritical,
				"saveBody.Put -> MiniBlockUnit",
				"err", errNotCritical)
		}
		log.Trace("saveBody.Put -> MiniBlockUnit", "time", time.Since(startTime), "hash", miniBlockHash)
	}

	if !header.IsHeaderV3() {
		errNotCritical = bp.saveReceiptsForHeader(header, headerHash)
		logging.LogErrAsWarnExceptAsDebugIfClosingError(log, errNotCritical,
			"saveBody(), error on receiptsRepository.SaveReceipts()",
			"err", errNotCritical)
	}

	if header.HasScheduledSupport() {
		bp.scheduledTxsExecutionHandler.SaveStateIfNeeded(headerHash)
	}

	elapsedTime := time.Since(startTime)
	if elapsedTime >= bp.getPutInStorerMaxTime() {
		log.Warn("saveBody", "elapsed time", elapsedTime)
	}
}

func (bp *baseProcessor) saveProposedTxsToStorage(header data.HeaderHandler, body *block.Body) error {
	if !header.IsHeaderV3() {
		bp.txCoordinator.SaveTxsToStorage(body)
		return nil
	}

	separatedBodies := process.SeparateBodyByType(body)
	for blockType, blockBody := range separatedBodies {
		dataPool, err := process.GetDataPoolByBlockType(blockType, bp.dataPool)
		if err != nil {
			return err
		}

		unit, err := process.GetStorageUnitByBlockType(blockType)
		if err != nil {
			return err
		}

		storer, err := bp.store.GetStorer(unit)
		if err != nil {
			return err
		}

		for i := 0; i < len(blockBody.MiniBlocks); i++ {
			miniBlock := blockBody.MiniBlocks[i]
			err = bp.saveTxsToStorage(dataPool, storer, miniBlock)
			if err != nil {
				return err
			}
		}
	}

	return nil
}

func (bp *baseProcessor) saveTxsToStorage(dataPool dataRetriever.ShardedDataCacherNotifier, storer storage.Storer, miniBlock *block.MiniBlock) error {
	if miniBlock.Type == block.PeerBlock {
		// peer infos need special treatment as they do not implement TransactionHandler
		return bp.savePeerInfoToStorage(dataPool, storer, miniBlock)
	}

	txHashes := miniBlock.TxHashes
	senderShardID := miniBlock.SenderShardID
	receiverShardID := miniBlock.ReceiverShardID
	method := process.SearchMethodPeekWithFallbackSearchFirst

	for _, txHash := range txHashes {
		tx, err := process.GetTransactionHandlerFromPool(senderShardID, receiverShardID, txHash, dataPool, method)
		if err != nil {
			log.Warn("baseProcessor.saveTxsToStorage cannot get transaction from pool", "error", err.Error())
			continue
		}

		marshalledTx, err := bp.marshalizer.Marshal(tx)
		if err != nil {
			return err
		}

		err = storer.Put(txHash, marshalledTx)
		if err != nil {
			return err
		}
	}

	return nil
}

func (bp *baseProcessor) savePeerInfoToStorage(dataPool dataRetriever.ShardedDataCacherNotifier, storer storage.Storer, miniBlock *block.MiniBlock) error {
	hashes := miniBlock.TxHashes
	numMissing := 0
	for _, hash := range hashes {
		validatorInfo, err := bp.getValidatorInfoToSave(dataPool, hash)
		if errors.Is(err, dataRetriever.ErrValidatorInfoNotFound) {
			numMissing++
			continue
		}
		if err != nil {
			return err
		}

		buff, err := bp.marshalizer.Marshal(validatorInfo)
		if err != nil {
			return err
		}

		err = storer.Put(hash, buff)
		if err != nil {
			return err
		}
	}

	if numMissing > 0 {
		log.Warn("baseProcessor.savePeerInfoToStorage cannot get validator info from pools",
			"num missing", numMissing,
			"num validator info", len(hashes),
		)
	}

	return nil
}

func (bp *baseProcessor) getValidatorInfoToSave(validatorsInfoPool dataRetriever.ShardedDataCacherNotifier, hash []byte) (*state.ShardValidatorInfo, error) {
	val, ok := validatorsInfoPool.SearchFirstData(hash)
	if ok {
		validatorInfo, isValidatorInfo := val.(*state.ShardValidatorInfo)
		if !isValidatorInfo {
			return nil, fmt.Errorf("%w for hash %s", process.ErrInvalidTxInPool, hex.EncodeToString(hash))
		}

		return validatorInfo, nil
	}

	currentEpochValidatorInfo := bp.dataPool.CurrentEpochValidatorInfo()
	if check.IfNil(currentEpochValidatorInfo) {
		return nil, dataRetriever.ErrValidatorInfoNotFound
	}

	validatorInfo, err := currentEpochValidatorInfo.GetValidatorInfo(hash)
	if err != nil {
		return nil, dataRetriever.ErrValidatorInfoNotFound
	}

	return validatorInfo, nil
}

func (bp *baseProcessor) saveShardHeader(header data.HeaderHandler, headerHash []byte, marshalizedHeader []byte) {
	startTime := time.Now()

	nonceToByteSlice := bp.uint64Converter.ToByteSlice(header.GetNonce())
	hdrNonceHashDataUnit := dataRetriever.GetHdrNonceHashDataUnit(header.GetShardID())

	errNotCritical := bp.store.Put(hdrNonceHashDataUnit, nonceToByteSlice, headerHash)
	if errNotCritical != nil {
		logging.LogErrAsWarnExceptAsDebugIfClosingError(log, errNotCritical,
			fmt.Sprintf("saveHeader.Put -> ShardHdrNonceHashDataUnit_%d", header.GetShardID()),
			"err", errNotCritical)
	}

	errNotCritical = bp.store.Put(dataRetriever.BlockHeaderUnit, headerHash, marshalizedHeader)
	if errNotCritical != nil {
		logging.LogErrAsWarnExceptAsDebugIfClosingError(log, errNotCritical,
			"saveHeader.Put -> BlockHeaderUnit",
			"err", errNotCritical)
	}

	bp.saveProof(headerHash, header)

	elapsedTime := time.Since(startTime)
	if elapsedTime >= bp.getPutInStorerMaxTime() {
		log.Warn("saveShardHeader", "elapsed time", elapsedTime)
	}
}

func (bp *baseProcessor) saveMetaHeader(header data.HeaderHandler, headerHash []byte, marshalizedHeader []byte) {
	startTime := time.Now()

	nonceToByteSlice := bp.uint64Converter.ToByteSlice(header.GetNonce())

	errNotCritical := bp.store.Put(dataRetriever.MetaHdrNonceHashDataUnit, nonceToByteSlice, headerHash)
	if errNotCritical != nil {
		logging.LogErrAsWarnExceptAsDebugIfClosingError(log, errNotCritical,
			"saveMetaHeader.Put -> MetaHdrNonceHashDataUnit",
			"err", errNotCritical)
	}

	errNotCritical = bp.store.Put(dataRetriever.MetaBlockUnit, headerHash, marshalizedHeader)
	if errNotCritical != nil {
		logging.LogErrAsWarnExceptAsDebugIfClosingError(log, errNotCritical,
			"saveMetaHeader.Put -> MetaBlockUnit",
			"err", errNotCritical)
	}

	bp.saveProof(headerHash, header)

	elapsedTime := time.Since(startTime)
	if elapsedTime >= bp.getPutInStorerMaxTime() {
		log.Warn("saveMetaHeader", "elapsed time", elapsedTime)
	}
}

// setEpochForPutOperation points the storers at the committed block's epoch, timed because it waits on
// the storers' own locks, which the epoch change holds while it opens and closes persisters
func (bp *baseProcessor) setEpochForPutOperation(epoch uint32) {
	startTime := time.Now()
	bp.store.SetEpochForPutOperation(epoch)

	elapsedTime := time.Since(startTime)
	if elapsedTime >= bp.getPutInStorerMaxTime() {
		log.Warn("baseProcessor.setEpochForPutOperation", "elapsed time", elapsedTime, "epoch", epoch)
	}
}

// warnIfSlowCommitPrologue splits a slow start of CommitBlock between the code before the first
// commit log line and that log write itself, which can stall for seconds on a saturated disk
func (bp *baseProcessor) warnIfSlowCommitPrologue(entryTime time.Time, beforeLogTime time.Time) {
	logWriteTime := time.Since(beforeLogTime)
	preLogTime := beforeLogTime.Sub(entryTime)
	maxTime := bp.getPutInStorerMaxTime()
	if preLogTime >= maxTime {
		log.Warn("slow CommitBlock prologue", "elapsed time", preLogTime)
	}
	if logWriteTime >= maxTime {
		log.Warn("slow CommitBlock prologue log write", "elapsed time", logWriteTime)
	}
}

func (bp *baseProcessor) getPutInStorerMaxTime() time.Duration {
	if bp.enableEpochsHandler.IsFlagEnabled(common.SupernovaFlag) {
		return common.PutInStorerMaxTimeSupernova
	}

	return common.PutInStorerMaxTime
}

func (bp *baseProcessor) saveProof(
	hash []byte,
	header data.HeaderHandler,
) {
	if !common.IsProofsFlagEnabledForHeader(bp.enableEpochsHandler, header) {
		return
	}

	proof, err := bp.proofsPool.GetProof(header.GetShardID(), hash)
	if err != nil {
		log.Error("could not find proof for header",
			"hash", hex.EncodeToString(hash),
			"shard", header.GetShardID(),
		)
		return
	}
	marshalledProof, errNotCritical := bp.marshalizer.Marshal(proof)
	if errNotCritical != nil {
		logging.LogErrAsWarnExceptAsDebugIfClosingError(log, errNotCritical,
			"saveProof.Marshal proof",
			"err", errNotCritical)
		return
	}

	errNotCritical = bp.store.Put(dataRetriever.ProofsUnit, proof.GetHeaderHash(), marshalledProof)
	if errNotCritical != nil {
		logging.LogErrAsWarnExceptAsDebugIfClosingError(log, errNotCritical,
			"saveProof.Put -> ProofsUnit",
			"err", errNotCritical)
	}

	log.Trace("saved proof to storage", "hash", hash)
}

func getLastSelfNotarizedHeaderByItself(chainHandler data.ChainHandler) (data.HeaderHandler, []byte) {
	currentHeader := chainHandler.GetCurrentBlockHeader()
	if check.IfNil(currentHeader) {
		return chainHandler.GetGenesisHeader(), chainHandler.GetGenesisHeaderHash()
	}

	currentBlockHash := chainHandler.GetCurrentBlockHeaderHash()

	return currentHeader, currentBlockHash
}

func (bp *baseProcessor) setFinalizedHeaderHashInIndexer(hdrHash []byte) {
	log.Debug("baseProcessor.setFinalizedHeaderHashInIndexer", "finalized header hash", hdrHash)

	bp.outportHandler.FinalizedBlock(&outportcore.FinalizedBlock{ShardID: bp.shardCoordinator.SelfId(), HeaderHash: hdrHash})
}

func (bp *baseProcessor) updateStateStorage(
	finalHeaderNonce uint64,
	currRootHash []byte,
	prevRootHash []byte,
	accounts state.AccountsAdapter,
) {
	if !accounts.IsPruningEnabled() {
		return
	}

	if bytes.Equal(prevRootHash, currRootHash) {
		return
	}

	accounts.CancelPrune(prevRootHash, state.NewRoot)
	accounts.PruneTrie(prevRootHash, state.OldRoot, bp.getPruningHandler(finalHeaderNonce))
}

// RevertCurrentBlock reverts the current block for cleanup failed process
func (bp *baseProcessor) RevertCurrentBlock() {
	bp.revertAccountState()
	bp.revertScheduledInfo()
}

// RevertHeaderV3OnCommit reverts the current block for commit failed
func (bp *baseProcessor) RevertHeaderV3OnCommit(headerHandler data.HeaderHandler) {
	if check.IfNil(headerHandler) || !headerHandler.IsHeaderV3() {
		return
	}

	err := bp.executionManager.RemoveAtNonceAndHigher(headerHandler.GetNonce())
	if err != nil {
		log.Debug("baseProcessor.RevertHeaderV3OnCommit", "err", err)
	}
}

func (bp *baseProcessor) revertAccountState() {
	for key := range bp.accountsDB {
		err := bp.accountsDB[key].RevertToSnapshot(0)
		if err != nil {
			log.Error("RevertToSnapshot", "error", err.Error())
		}
	}
}

func (bp *baseProcessor) revertScheduledInfo() {
	header, headerHash := bp.getLastCommittedHeaderAndHash()
	if !header.HasScheduledSupport() {
		return
	}

	err := bp.scheduledTxsExecutionHandler.RollBackToBlock(headerHash)
	if err != nil {
		log.Trace("baseProcessor.revertScheduledInfo", "error", err.Error())
		scheduledInfo := &process.ScheduledInfo{
			RootHash:        header.GetRootHash(),
			IntermediateTxs: make(map[block.Type][]data.TransactionHandler),
			GasAndFees:      process.GetZeroGasAndFees(),
			MiniBlocks:      make(block.MiniBlockSlice, 0),
		}
		bp.scheduledTxsExecutionHandler.SetScheduledInfo(scheduledInfo)
	}
}

func (bp *baseProcessor) getLastCommittedHeaderAndHash() (data.HeaderHandler, []byte) {
	headerHandler := bp.blockChain.GetCurrentBlockHeader()
	headerHash := bp.blockChain.GetCurrentBlockHeaderHash()
	if check.IfNil(headerHandler) {
		headerHandler = bp.blockChain.GetGenesisHeader()
		headerHash = bp.blockChain.GetGenesisHeaderHash()
	}

	return headerHandler, headerHash
}

// GetAccountsDBSnapshot returns the account snapshot
func (bp *baseProcessor) GetAccountsDBSnapshot() map[state.AccountsDbIdentifier]int {
	snapshots := make(map[state.AccountsDbIdentifier]int)
	for key := range bp.accountsDB {
		snapshots[key] = bp.accountsDB[key].JournalLen()
	}

	return snapshots
}

// RevertAccountsDBToSnapshot reverts the accountsDB to the given snapshot
func (bp *baseProcessor) RevertAccountsDBToSnapshot(accountsSnapshot map[state.AccountsDbIdentifier]int) {
	for key := range bp.accountsDB {
		err := bp.accountsDB[key].RevertToSnapshot(accountsSnapshot[key])
		if err != nil {
			log.Debug("RevertAccountsDBToSnapshot", "error", err.Error())
		}
	}
}

func (bp *baseProcessor) commitState(headerHandler data.HeaderHandler) error {
	startTime := time.Now()
	defer func() {
		elapsedTime := time.Since(startTime)
		log.Debug("elapsed time to commit accounts state",
			"time [s]", elapsedTime,
			"header nonce", headerHandler.GetNonce(),
		)
	}()

	if headerHandler.IsStartOfEpochBlock() {
		return bp.commitInLastEpoch(headerHandler.GetEpoch())
	}

	return bp.commit()
}

func (bp *baseProcessor) commitStateForHeader(headerHandler data.HeaderHandler, headerHash []byte) error {
	err := bp.commitStateAndCollectAccesses(headerHandler, headerHash)
	if err != nil {
		return err
	}

	if observer, ok := bp.accountsDB[state.PeerAccountsState].(importDBPeerCommitObserver); ok {
		observer.RecordImportDBPeerCommit(headerHandler, headerHash)
	}
	return nil
}

func (bp *baseProcessor) commitStateAndCollectAccesses(headerHandler data.HeaderHandler, headerHash []byte) error {
	if !bp.outportHandler.HasDrivers() {
		return bp.commitState(headerHandler)
	}

	bp.stateAccessesCollector.BeginExecution(headerHash)
	defer bp.stateAccessesCollector.EndExecution(headerHash)

	err := bp.commitState(headerHandler)
	if err != nil {
		bp.stateAccessesCollector.DiscardStateAccessesForHeader(headerHash)
	}
	return err
}

// DiscardStateAccessesForHeader removes accesses retained for a header
func (bp *baseProcessor) DiscardStateAccessesForHeader(headerHash []byte) {
	bp.stateAccessesCollector.DiscardStateAccessesForHeader(headerHash)
}

func (bp *baseProcessor) cleanupStateAccessesAfterOutport(header data.HeaderHandler, headerHash []byte) {
	if !header.IsHeaderV3() {
		bp.stateAccessesCollector.DiscardStateAccessesForHeader(headerHash)
		return
	}

	for _, executionResult := range header.GetExecutionResultsHandlers() {
		bp.stateAccessesCollector.DiscardStateAccessesForHeader(executionResult.GetHeaderHash())
	}
}

func (bp *baseProcessor) commitInLastEpoch(currentEpoch uint32) error {
	lastEpoch := uint32(0)
	if currentEpoch > 0 {
		lastEpoch = currentEpoch - 1
	}

	return bp.commitInEpoch(currentEpoch, lastEpoch)
}

func (bp *baseProcessor) commit() error {
	for key := range bp.accountsDB {
		_, err := bp.accountsDB[key].Commit()
		if err != nil {
			return err
		}
	}

	return nil
}

func (bp *baseProcessor) commitInEpoch(currentEpoch uint32, epochToCommit uint32) error {
	for key := range bp.accountsDB {
		_, err := bp.accountsDB[key].CommitInEpoch(currentEpoch, epochToCommit)
		if err != nil {
			return err
		}
	}

	return nil
}

// PruneStateOnRollback recreates the state tries to the root hashes indicated by the provided headers.
// V3 rollback uses execution-result pruning instead of this legacy path.
func (bp *baseProcessor) PruneStateOnRollback(currHeader data.HeaderHandler, currHeaderHash []byte, prevHeader data.HeaderHandler, prevHeaderHash []byte) {
	for key := range bp.accountsDB {
		if !bp.accountsDB[key].IsPruningEnabled() {
			continue
		}

		rootHash, prevRootHash := bp.getRootHashes(currHeader, prevHeader, key)
		if key == state.UserAccountsState {
			if currHeader.HasScheduledSupport() {
				scheduledRootHash, err := bp.scheduledTxsExecutionHandler.GetScheduledRootHashForHeader(currHeaderHash)
				if err == nil {
					rootHash = scheduledRootHash
				}
			}

			if prevHeader.HasScheduledSupport() {
				scheduledPrevRootHash, err := bp.scheduledTxsExecutionHandler.GetScheduledRootHashForHeader(prevHeaderHash)
				if err == nil {
					prevRootHash = scheduledPrevRootHash
				}

				prevAdditionalData := prevHeader.GetAdditionalData()
				if prevAdditionalData != nil && prevAdditionalData.GetScheduledRootHash() != nil {
					prevStartScheduledRootHash := prevAdditionalData.GetScheduledRootHash()
					if bytes.Equal(prevStartScheduledRootHash, prevRootHash) {
						bp.accountsDB[key].CancelPrune(prevStartScheduledRootHash, state.OldRoot)
					}
				}
			}
		}

		if bytes.Equal(rootHash, prevRootHash) {
			continue
		}

		bp.accountsDB[key].CancelPrune(prevRootHash, state.OldRoot)
		bp.accountsDB[key].PruneTrie(rootHash, state.NewRoot, bp.getPruningHandler(currHeader.GetNonce()))
	}
}

func (bp *baseProcessor) getPruningHandler(finalHeaderNonce uint64) state.PruningHandler {
	if finalHeaderNonce < bp.lastRestartNonce || finalHeaderNonce-bp.lastRestartNonce <= uint64(bp.pruningDelay) {
		log.Debug("will skip pruning",
			"finalHeaderNonce", finalHeaderNonce,
			"last restart nonce", bp.lastRestartNonce,
			"num blocks for pruning delay", bp.pruningDelay,
		)
		return state.NewPruningHandler(state.DisableDataRemoval)
	}

	if bp.closingNodeStarted.Load() {
		log.Debug("will skip pruning as closing node already started",
			"finalHeaderNonce", finalHeaderNonce,
		)
		return state.NewPruningHandler(state.DisableDataRemoval)
	}

	return state.NewPruningHandler(state.EnableDataRemoval)
}

func (bp *baseProcessor) getRootHashes(currHeader data.HeaderHandler, prevHeader data.HeaderHandler, identifier state.AccountsDbIdentifier) ([]byte, []byte) {
	switch identifier {
	case state.UserAccountsState:
		return currHeader.GetRootHash(), prevHeader.GetRootHash()
	case state.PeerAccountsState:
		currMetaHeader, ok := currHeader.(data.MetaHeaderHandler)
		if !ok {
			return []byte{}, []byte{}
		}
		prevMetaHeader, ok := prevHeader.(data.MetaHeaderHandler)
		if !ok {
			return []byte{}, []byte{}
		}
		return currMetaHeader.GetValidatorStatsRootHash(), prevMetaHeader.GetValidatorStatsRootHash()
	default:
		return []byte{}, []byte{}
	}
}

func (bp *baseProcessor) displayMiniBlocksPool() {
	miniBlocksPool := bp.dataPool.MiniBlocks()

	for _, hash := range miniBlocksPool.Keys() {
		value, ok := miniBlocksPool.Get(hash)
		if !ok {
			log.Debug("displayMiniBlocksPool: mini block not found", "hash", logger.DisplayByteSlice(hash))
			continue
		}

		miniBlock, ok := value.(*block.MiniBlock)
		if !ok {
			log.Debug("displayMiniBlocksPool: wrong type assertion", "hash", logger.DisplayByteSlice(hash))
			continue
		}

		log.Trace("mini block in pool",
			"hash", logger.DisplayByteSlice(hash),
			"type", miniBlock.Type,
			"sender", miniBlock.SenderShardID,
			"receiver", miniBlock.ReceiverShardID,
			"num txs", len(miniBlock.TxHashes))
	}
}

// trimSliceBootstrapHeaderInfo creates a copy of the provided slice without the excess capacity
func trimSliceBootstrapHeaderInfo(in []bootstrapStorage.BootstrapHeaderInfo) []bootstrapStorage.BootstrapHeaderInfo {
	if len(in) == 0 {
		return []bootstrapStorage.BootstrapHeaderInfo{}
	}
	ret := make([]bootstrapStorage.BootstrapHeaderInfo, len(in))
	copy(ret, in)
	return ret
}

func (bp *baseProcessor) restoreBlockBody(headerHandler data.HeaderHandler, bodyHandler data.BodyHandler) {
	if check.IfNil(bodyHandler) {
		log.Debug("restoreMiniblocks nil bodyHandler")
		return
	}

	body, ok := bodyHandler.(*block.Body)
	if !ok {
		log.Debug("restoreMiniblocks wrong type assertion for bodyHandler")
		return
	}

	_, errNotCritical := bp.txCoordinator.RestoreBlockDataFromStorage(body)
	if errNotCritical != nil {
		log.Debug("restoreBlockBody RestoreBlockDataFromStorage", "error", errNotCritical.Error())
	}

	go bp.txCounter.headerReverted(headerHandler)
}

// RemoveHeaderFromPool removes the header from the pool
func (bp *baseProcessor) RemoveHeaderFromPool(headerHash []byte) {
	headersPool := bp.dataPool.Headers()
	headersPool.RemoveHeaderByHash(headerHash)
}

// RestoreBlockBodyIntoPools restores the block body into associated pools
func (bp *baseProcessor) RestoreBlockBodyIntoPools(bodyHandler data.BodyHandler) error {
	if check.IfNil(bodyHandler) {
		return process.ErrNilBlockBody
	}

	body, ok := bodyHandler.(*block.Body)
	if !ok {
		return process.ErrWrongTypeAssertion
	}

	_, err := bp.txCoordinator.RestoreBlockDataFromStorage(body)
	if err != nil {
		return err
	}

	return nil
}

func (bp *baseProcessor) recordBlockInHistory(blockHeaderHash []byte, blockHeader data.HeaderHandler, blockBody data.BodyHandler) {
	scrResultsFromPool := bp.txCoordinator.GetAllCurrentUsedTxs(block.SmartContractResultBlock)
	receiptsFromPool := bp.txCoordinator.GetAllCurrentUsedTxs(block.ReceiptBlock)
	logs := bp.txCoordinator.GetAllCurrentLogs()
	intraMiniBlocks := bp.txCoordinator.GetCreatedInShardMiniBlocks()

	err := bp.historyRepo.RecordBlock(blockHeaderHash, blockHeader, blockBody, scrResultsFromPool, receiptsFromPool, intraMiniBlocks, logs)
	if err != nil {
		logLevel := logger.LogError
		if core.IsClosingError(err) {
			logLevel = logger.LogDebug
		}
		log.Log(logLevel, "historyRepo.RecordBlock()", "blockHeaderHash", blockHeaderHash, "error", err.Error())
	}
}

func (bp *baseProcessor) addHeaderIntoTrackerPool(nonce uint64, shardID uint32) {
	headersPool := bp.dataPool.Headers()
	headers, hashes, err := headersPool.GetHeadersByNonceAndShardId(nonce, shardID)
	if err != nil {
		log.Trace("baseProcessor.addHeaderIntoTrackerPool", "error", err.Error())
		return
	}

	for i := 0; i < len(headers); i++ {
		bp.blockTracker.AddTrackedHeader(headers[i], hashes[i])
	}
}

func (bp *baseProcessor) commitTrieEpochRootHashIfNeeded(metaBlock data.MetaHeaderHandler, rootHash []byte) error {
	trieEpochRootHashStorageUnit, err := bp.store.GetStorer(dataRetriever.TrieEpochRootHashUnit)
	if err != nil {
		return err
	}

	if check.IfNil(trieEpochRootHashStorageUnit) {
		return nil
	}
	_, isStorerDisabled := trieEpochRootHashStorageUnit.(*storageunit.NilStorer)
	if isStorerDisabled {
		return nil
	}

	userAccountsDb := bp.accountsDB[state.UserAccountsState]
	if userAccountsDb == nil {
		return fmt.Errorf("%w for user accounts state", process.ErrNilAccountsAdapter)
	}

	epochBytes := bp.uint64Converter.ToByteSlice(uint64(metaBlock.GetEpoch()))

	err = trieEpochRootHashStorageUnit.Put(epochBytes, rootHash)
	if err != nil {
		return err
	}

	iteratorChannels := &common.TrieIteratorChannels{
		LeavesChan: make(chan core.KeyValueHolder, common.TrieLeavesChannelDefaultCapacity),
		ErrChan:    errChan.NewErrChanWrapper(),
	}
	err = userAccountsDb.GetAllLeaves(iteratorChannels, context.Background(), rootHash, parsers.NewMainTrieLeafParser())
	if err != nil {
		return err
	}

	processDataTries := bp.processDataTriesOnCommitEpoch
	balanceSum := big.NewInt(0)
	numAccountLeaves := 0
	numAccountsWithDataTrie := 0
	numCodeLeaves := 0
	totalSizeAccounts := 0
	totalSizeAccountsDataTries := 0
	totalSizeCodeLeaves := 0

	argsAccCreator := factory.ArgsAccountCreator{
		Hasher:                 bp.hasher,
		Marshaller:             bp.marshalizer,
		EnableEpochsHandler:    bp.enableEpochsHandler,
		StateAccessesCollector: bp.stateAccessesCollector,
	}
	accountCreator, err := factory.NewAccountCreator(argsAccCreator)
	if err != nil {
		return err
	}

	for leaf := range iteratorChannels.LeavesChan {
		userAccount, errUnmarshal := bp.unmarshalUserAccount(accountCreator, leaf.Key(), leaf.Value())
		if errUnmarshal != nil {
			numCodeLeaves++
			totalSizeCodeLeaves += len(leaf.Value())
			log.Trace("cannot unmarshal user account. it may be a code leaf", "error", errUnmarshal)
			continue
		}

		if processDataTries {
			rh := userAccount.GetRootHash()
			if len(rh) != 0 {
				dataTrie := &common.TrieIteratorChannels{
					LeavesChan: make(chan core.KeyValueHolder, common.TrieLeavesChannelDefaultCapacity),
					ErrChan:    errChan.NewErrChanWrapper(),
				}
				errDataTrieGet := userAccountsDb.GetAllLeaves(dataTrie, context.Background(), rh, parsers.NewMainTrieLeafParser())
				if errDataTrieGet != nil {
					continue
				}

				currentSize := 0
				for lf := range dataTrie.LeavesChan {
					currentSize += len(lf.Value())
				}

				err = dataTrie.ErrChan.ReadFromChanNonBlocking()
				if err != nil {
					return err
				}

				totalSizeAccountsDataTries += currentSize
				numAccountsWithDataTrie++
			}
		}

		numAccountLeaves++
		totalSizeAccounts += len(leaf.Value())

		balanceSum.Add(balanceSum, userAccount.GetBalance())
	}

	err = iteratorChannels.ErrChan.ReadFromChanNonBlocking()
	if err != nil {
		return err
	}

	totalSizeAccounts += totalSizeAccountsDataTries

	stats := []interface{}{
		"shard", bp.shardCoordinator.SelfId(),
		"epoch", metaBlock.GetEpoch(),
		"sum", balanceSum.String(),
		"processDataTries", processDataTries,
		"numCodeLeaves", numCodeLeaves,
		"totalSizeCodeLeaves", totalSizeCodeLeaves,
		"numAccountLeaves", numAccountLeaves,
		"totalSizeAccountsLeaves", totalSizeAccounts,
	}

	if processDataTries {
		stats = append(stats, []interface{}{
			"from which numAccountsWithDataTrie", numAccountsWithDataTrie,
			"from which totalSizeAccountsDataTries", totalSizeAccountsDataTries}...)
	}

	log.Debug("sum of addresses in shard at epoch start", stats...)

	return nil
}

func (bp *baseProcessor) unmarshalUserAccount(
	accountCreator state.AccountFactory,
	address []byte,
	userAccountsBytes []byte,
) (state.UserAccountHandler, error) {
	account, err := accountCreator.CreateAccount(address)
	if err != nil {
		return nil, err
	}
	err = bp.marshalizer.Unmarshal(account, userAccountsBytes)
	if err != nil {
		return nil, err
	}

	userAccount, ok := account.(state.UserAccountHandler)
	if !ok {
		return nil, process.ErrWrongTypeAssertion
	}

	return userAccount, nil
}

// ProposedDirectSentTransactionsToBroadcast creates marshaled intra-shard transactions received via direct-send for broadcasting
func (bp *baseProcessor) ProposedDirectSentTransactionsToBroadcast(proposedBody data.BodyHandler) map[string][][]byte {
	return bp.txCoordinator.ProposedDirectSentTransactionsToBroadcast(proposedBody)
}

// Close closes all underlying components
func (bp *baseProcessor) Close() error {
	var err1, err2, err3 error
	if !check.IfNil(bp.vmContainer) {
		err1 = bp.vmContainer.Close()
	}
	if !check.IfNil(bp.vmContainerFactory) {
		err2 = bp.vmContainerFactory.Close()
	}
	err3 = bp.processDebugger.Close()
	if err1 != nil || err2 != nil || err3 != nil {
		return fmt.Errorf("vmContainer close error: %v, vmContainerFactory close error: %v, processDebugger close: %v",
			err1, err2, err3)
	}

	return nil
}

// ProcessScheduledBlock processes a scheduled block
func (bp *baseProcessor) ProcessScheduledBlock(headerHandler data.HeaderHandler, bodyHandler data.BodyHandler, haveTime func() time.Duration) error {
	if check.IfNil(headerHandler) {
		return process.ErrNilBlockHeader
	}
	if !headerHandler.HasScheduledSupport() {
		return nil
	}
	var err error
	if !bp.processStatusHandler.TrySetBusy("baseProcessor.ProcessScheduledBlock") {
		return process.ErrBlockProcessorBusy
	}
	defer func() {
		if err != nil {
			bp.RevertCurrentBlock()
		}
		bp.processStatusHandler.SetIdle()
	}()

	scheduledMiniBlocksFromMe, err := getScheduledMiniBlocksFromMe(headerHandler, bodyHandler)
	if err != nil {
		return err
	}

	bp.scheduledTxsExecutionHandler.AddScheduledMiniBlocks(scheduledMiniBlocksFromMe)

	normalProcessingGasAndFees := bp.getGasAndFees()

	startTime := time.Now()
	err = bp.scheduledTxsExecutionHandler.ExecuteAll(haveTime)
	elapsedTime := time.Since(startTime)
	log.Debug("elapsed time to execute all scheduled transactions",
		"time [s]", elapsedTime,
	)
	if err != nil {
		return err
	}

	rootHash, err := bp.accountsDB[state.UserAccountsState].RootHash()
	if err != nil {
		return err
	}

	_ = bp.txCoordinator.CreatePostProcessMiniBlocks()

	finalProcessingGasAndFees := bp.getGasAndFeesWithScheduled()

	scheduledProcessingGasAndFees := gasAndFeesDelta(normalProcessingGasAndFees, finalProcessingGasAndFees)
	bp.scheduledTxsExecutionHandler.SetScheduledRootHash(rootHash)
	bp.scheduledTxsExecutionHandler.SetScheduledGasAndFees(scheduledProcessingGasAndFees)

	return nil
}

func getScheduledMiniBlocksFromMe(headerHandler data.HeaderHandler, bodyHandler data.BodyHandler) (block.MiniBlockSlice, error) {
	body, ok := bodyHandler.(*block.Body)
	if !ok {
		return nil, process.ErrWrongTypeAssertion
	}

	if len(body.MiniBlocks) != len(headerHandler.GetMiniBlockHeaderHandlers()) {
		log.Warn("getScheduledMiniBlocksFromMe: num of mini blocks and mini blocks headers does not match", "num of mb", len(body.MiniBlocks), "num of mbh", len(headerHandler.GetMiniBlockHeaderHandlers()))
		return nil, process.ErrNumOfMiniBlocksAndMiniBlocksHeadersMismatch
	}

	miniBlocks := make(block.MiniBlockSlice, 0)
	for index, miniBlock := range body.MiniBlocks {
		miniBlockHeader := headerHandler.GetMiniBlockHeaderHandlers()[index]
		isScheduledMiniBlockFromMe := miniBlockHeader.GetSenderShardID() == headerHandler.GetShardID() && miniBlockHeader.GetProcessingType() == int32(block.Scheduled)
		if isScheduledMiniBlockFromMe {
			miniBlocks = append(miniBlocks, miniBlock)
		}

	}

	return miniBlocks, nil
}

func (bp *baseProcessor) getGasAndFees() scheduled.GasAndFees {
	return scheduled.GasAndFees{
		AccumulatedFees: bp.feeHandler.GetAccumulatedFees(),
		DeveloperFees:   bp.feeHandler.GetDeveloperFees(),
		GasProvided:     bp.gasConsumedProvider.TotalGasProvided(),
		GasPenalized:    bp.gasConsumedProvider.TotalGasPenalized(),
		GasRefunded:     bp.gasConsumedProvider.TotalGasRefunded(),
	}
}

func (bp *baseProcessor) getGasAndFeesWithScheduled() scheduled.GasAndFees {
	gasAndFees := bp.getGasAndFees()
	gasAndFees.GasProvided = bp.gasConsumedProvider.TotalGasProvidedWithScheduled()
	return gasAndFees
}

func gasAndFeesDelta(initialGasAndFees, finalGasAndFees scheduled.GasAndFees) scheduled.GasAndFees {
	zero := big.NewInt(0)
	result := process.GetZeroGasAndFees()

	deltaAccumulatedFees := big.NewInt(0).Sub(finalGasAndFees.AccumulatedFees, initialGasAndFees.AccumulatedFees)
	if deltaAccumulatedFees.Cmp(zero) < 0 {
		log.Error("gasAndFeesDelta",
			"initial accumulatedFees", initialGasAndFees.AccumulatedFees.String(),
			"final accumulatedFees", finalGasAndFees.AccumulatedFees.String(),
			"error", process.ErrNegativeValue)
		return result
	}

	deltaDevFees := big.NewInt(0).Sub(finalGasAndFees.DeveloperFees, initialGasAndFees.DeveloperFees)
	if deltaDevFees.Cmp(zero) < 0 {
		log.Error("gasAndFeesDelta",
			"initial devFees", initialGasAndFees.DeveloperFees.String(),
			"final devFees", finalGasAndFees.DeveloperFees.String(),
			"error", process.ErrNegativeValue)
		return result
	}

	deltaGasProvided := int64(finalGasAndFees.GasProvided) - int64(initialGasAndFees.GasProvided)
	if deltaGasProvided < 0 {
		log.Error("gasAndFeesDelta",
			"initial gasProvided", initialGasAndFees.GasProvided,
			"final gasProvided", finalGasAndFees.GasProvided,
			"error", process.ErrNegativeValue)
		return result
	}

	deltaGasPenalized := int64(finalGasAndFees.GasPenalized) - int64(initialGasAndFees.GasPenalized)
	if deltaGasPenalized < 0 {
		log.Error("gasAndFeesDelta",
			"initial gasPenalized", initialGasAndFees.GasPenalized,
			"final gasPenalized", finalGasAndFees.GasPenalized,
			"error", process.ErrNegativeValue)
		return result
	}

	deltaGasRefunded := int64(finalGasAndFees.GasRefunded) - int64(initialGasAndFees.GasRefunded)
	if deltaGasRefunded < 0 {
		log.Error("gasAndFeesDelta",
			"initial gasRefunded", initialGasAndFees.GasRefunded,
			"final gasRefunded", finalGasAndFees.GasRefunded,
			"error", process.ErrNegativeValue)
		return result
	}

	return scheduled.GasAndFees{
		AccumulatedFees: deltaAccumulatedFees,
		DeveloperFees:   deltaDevFees,
		GasProvided:     uint64(deltaGasProvided),
		GasPenalized:    uint64(deltaGasPenalized),
		GasRefunded:     uint64(deltaGasRefunded),
	}
}

func (bp *baseProcessor) getIndexOfFirstMiniBlockToBeExecuted(header data.HeaderHandler) (int, error) {
	if !bp.enableEpochsHandler.IsFlagEnabled(common.ScheduledMiniBlocksFlag) {
		return 0, nil
	}

	miniBlockHeaderHandlers := header.GetMiniBlockHeaderHandlers()
	indexOfFirstMiniBlockToBeExecuted := len(miniBlockHeaderHandlers)
	foundFirstNonProcessed := false
	for index, miniBlockHeaderHandler := range miniBlockHeaderHandlers {
		isProcessed := miniBlockHeaderHandler.GetProcessingType() == int32(block.Processed)

		// processed mini blocks are the ones executed as scheduled in the previous block and
		// must form the contiguous leading prefix of the body; any later one is unverified
		if foundFirstNonProcessed {
			if isProcessed {
				return 0, fmt.Errorf("%w: %s",
					process.ErrProcessedMiniBlockNotInLeadingPrefix,
					hex.EncodeToString(miniBlockHeaderHandler.GetHash()))
			}
			continue
		}

		if !isProcessed {
			indexOfFirstMiniBlockToBeExecuted = index
			foundFirstNonProcessed = true
			continue
		}

		if !bp.scheduledTxsExecutionHandler.IsMiniBlockExecuted(miniBlockHeaderHandler.GetHash()) {
			return 0, fmt.Errorf("%w: mini block %s not executed",
				process.ErrMiniBlockNotExecuted,
				hex.EncodeToString(miniBlockHeaderHandler.GetHash()))
		}
	}

	return indexOfFirstMiniBlockToBeExecuted, nil
}

func displayCleanupErrorMessage(message string, shardID uint32, noncesToPrevFinal uint64, err error) {
	// 2 blocks on shard + 2 blocks on meta + 1 block to previous final
	maxNoncesToPrevFinalWithoutWarn := uint64(process.BlockFinality+1)*2 + 1
	level := logger.LogWarning
	if noncesToPrevFinal <= maxNoncesToPrevFinalWithoutWarn {
		level = logger.LogDebug
	}

	log.Log(level, message,
		"shard", shardID,
		"nonces to previous final", noncesToPrevFinal,
		"error", err.Error())
}

// SetProcessDebugger sets the process debugger associated to this block processor
func (bp *baseProcessor) SetProcessDebugger(debugger process.Debugger) error {
	if check.IfNil(debugger) {
		return process.ErrNilProcessDebugger
	}

	bp.mutProcessDebugger.Lock()
	bp.processDebugger = debugger
	bp.mutProcessDebugger.Unlock()

	return nil
}

func (bp *baseProcessor) updateLastCommittedInDebugger(round uint64) {
	bp.mutProcessDebugger.RLock()
	bp.processDebugger.SetLastCommittedBlockRound(round)
	bp.mutProcessDebugger.RUnlock()
}

func createDisabledProcessDebugger() (process.Debugger, error) {
	configs := config.ProcessDebugConfig{
		Enabled: false,
	}

	return debugFactory.CreateProcessDebugger(configs)
}

// NonceOfFirstCommittedBlock returns the first committed block's nonce. The optional Uint64 will contain a-not-set value
// if no block was committed by the node
func (bp *baseProcessor) NonceOfFirstCommittedBlock() core.OptionalUint64 {
	bp.mutNonceOfFirstCommittedBlock.RLock()
	defer bp.mutNonceOfFirstCommittedBlock.RUnlock()

	return bp.nonceOfFirstCommittedBlock
}

func (bp *baseProcessor) setNonceOfFirstCommittedBlock(nonce uint64) {
	bp.mutNonceOfFirstCommittedBlock.Lock()
	defer bp.mutNonceOfFirstCommittedBlock.Unlock()

	if bp.nonceOfFirstCommittedBlock.HasValue {
		return
	}

	bp.nonceOfFirstCommittedBlock.HasValue = true
	bp.nonceOfFirstCommittedBlock.Value = nonce
}

// OnProposedBlock calls the OnProposedBlock from transactions pool
func (bp *baseProcessor) OnProposedBlock(
	proposedBody data.BodyHandler,
	proposedHeader data.HeaderHandler,
	proposedHash []byte,
) error {
	// this should be removed once OnProposedBlock accepts bodyHandler
	proposedBodyPtr, ok := proposedBody.(*block.Body)
	if !ok {
		return process.ErrWrongTypeAssertion
	}

	lastExecResHandler, err := bp.prepareAccountsForProposal()
	if err != nil {
		return err
	}

	accountsProvider, err := state.NewAccountsEphemeralProvider(bp.accountsProposal)
	if err != nil {
		return err
	}

	return bp.dataPool.Transactions().OnProposedBlock(proposedHash, proposedBodyPtr, proposedHeader, accountsProvider, lastExecResHandler.GetHeaderHash())
}

// OnBackfilledBlock adds a previously consensus-agreed block as tracked without breadcrumb validation.
func (bp *baseProcessor) OnBackfilledBlock(
	proposedBody data.BodyHandler,
	proposedHeader data.HeaderHandler,
	proposedHash []byte,
) error {
	proposedBodyPtr, ok := proposedBody.(*block.Body)
	if !ok {
		return process.ErrWrongTypeAssertion
	}

	return bp.dataPool.Transactions().OnBackfilledBlock(proposedHash, proposedBodyPtr, proposedHeader)
}

func (bp *baseProcessor) prepareAccountsForProposal() (data.BaseExecutionResultHandler, error) {
	prevHeader := bp.blockChain.GetCurrentBlockHeader()
	prevHeaderHash := bp.blockChain.GetCurrentBlockHeaderHash()
	if check.IfNil(prevHeader) || len(prevHeaderHash) == 0 {
		return nil, process.ErrNilHeaderHandler
	}
	lastExecResHandler, err := common.GetOrCreateLastExecutionResultForPrevHeader(prevHeader, prevHeaderHash)
	if err != nil {
		return nil, err
	}
	rootHash := lastExecResHandler.GetRootHash()
	rootHashHolder := holders.NewDefaultRootHashesHolder(rootHash)
	err = bp.accountsProposal.RecreateTrieIfNeeded(rootHashHolder)
	if err != nil {
		return nil, err
	}

	return lastExecResHandler, nil
}

// OnExecutedBlock notifies the underlying TxCache
func (bp *baseProcessor) OnExecutedBlock(header data.HeaderHandler, rootHash []byte) error {
	bp.appStatusHandler.SetUInt64Value(common.MetricNumTrackedBlocks, bp.dataPool.Transactions().GetNumTrackedBlocks())
	bp.appStatusHandler.SetUInt64Value(common.MetricNumTrackedAccounts, bp.dataPool.Transactions().GetNumTrackedAccounts())

	err := bp.dataPool.Transactions().OnExecutedBlock(header, rootHash)
	if err != nil {
		log.Error("baseProcessor.OnExecutedBlock", "err", err)
		return err
	}

	return nil
}

func (bp *baseProcessor) recreateTrieIfNeeded() error {
	rootHash := bp.blockChain.GetCurrentBlockRootHash()
	if len(rootHash) == 0 {
		genesisBlock := bp.blockChain.GetGenesisHeader()
		rootHash = genesisBlock.GetRootHash()
	}

	rh := holders.NewDefaultRootHashesHolder(rootHash)
	err := bp.accountsProposal.RecreateTrieIfNeeded(rh)
	if err != nil {
		log.Error("baseProcessor.recreateTrieIfNeeded", "err", err)
		return err
	}

	return nil
}

func (bp *baseProcessor) extractRootHashForCleanup(header data.HeaderHandler) (common.RootHashHolder, error) {
	if header.IsHeaderV3() {
		latestExecutionResult, err := common.GetLastBaseExecutionResultHandler(header)
		if err != nil {
			return nil, err
		}

		return holders.NewDefaultRootHashesHolder(latestExecutionResult.GetRootHash()), nil
	}

	additionalData := header.GetAdditionalData()
	if additionalData == nil {
		rootHash := bp.blockChain.GetCurrentBlockRootHash()
		return holders.NewDefaultRootHashesHolder(rootHash), nil
	}

	return holders.NewDefaultRootHashesHolder(additionalData.GetScheduledRootHash()), nil
}

func (bp *baseProcessor) checkSentSignaturesAtCommitTime(header data.HeaderHandler) error {
	_, validatorsGroup, err := headerCheck.ComputeConsensusGroup(header, bp.nodesCoordinator)
	if err != nil {
		return err
	}

	consensusGroup := make([]string, 0, len(validatorsGroup))
	for _, validator := range validatorsGroup {
		consensusGroup = append(consensusGroup, string(validator.PubKey()))
	}

	signers := headerCheck.ComputeSignersPublicKeys(consensusGroup, header.GetPubKeysBitmap())

	for _, signer := range signers {
		bp.sentSignaturesTracker.ResetCountersForManagedBlockSigner([]byte(signer))
	}

	return nil
}

func (bp *baseProcessor) getHeaderHash(header data.HeaderHandler) ([]byte, error) {
	marshalledHeader, errMarshal := bp.marshalizer.Marshal(header)
	if errMarshal != nil {
		return nil, errMarshal
	}

	return bp.hasher.Compute(string(marshalledHeader)), nil
}

// hasOwnProof reports whether the block under validation already carries its own proof - the
// network verdict, which supersedes the subjective local-evidence contention checks
func (bp *baseProcessor) hasOwnProof(header data.HeaderHandler) bool {
	headerHash, err := bp.getHeaderHash(header)
	if err != nil {
		return false
	}

	return bp.proofsPool.HasProof(header.GetShardID(), headerHash)
}

// ownProofResolver memoizes hasOwnProof, so the clean path never pays the hash computation
func (bp *baseProcessor) ownProofResolver(header data.HeaderHandler) func() bool {
	resolved := false
	hasProof := false

	return func() bool {
		if !resolved {
			hasProof = bp.hasOwnProof(header)
			resolved = true
		}
		return hasProof
	}
}

func (bp *baseProcessor) computeOwnShardStuckIfNeeded(header data.HeaderHandler) error {
	if !header.IsHeaderV3() {
		return nil
	}

	lastExecResultsHandler, err := common.GetLastBaseExecutionResultHandler(header)
	if err != nil {
		return err
	}

	bp.blockTracker.ComputeOwnShardStuck(lastExecResultsHandler, header.GetNonce())
	return nil
}

func (bp *baseProcessor) updateGasConsumptionLimitsForProposal() error {
	currentHeader := bp.blockChain.GetCurrentBlockHeader()
	if check.IfNil(currentHeader) || !currentHeader.IsHeaderV3() {
		bp.blockTracker.ResetOwnShardStuck()
		bp.gasComputation.ResetIncomingLimit()
		bp.gasComputation.ResetOutgoingLimit()

		return nil
	}

	err := bp.computeOwnShardStuckIfNeeded(currentHeader)
	if err != nil {
		return err
	}

	bp.updateGasConsumptionLimitsIfNeeded()

	return nil
}

func (bp *baseProcessor) updateGasConsumptionLimitsIfNeeded() {
	if !bp.blockTracker.IsOwnShardStuck() {
		bp.gasComputation.ResetIncomingLimit()
		bp.gasComputation.ResetOutgoingLimit()

		return
	}

	// shard is stuck, zeroing the limits
	bp.gasComputation.ZeroIncomingLimit()
	bp.gasComputation.ZeroOutgoingLimit()
}

func (bp *baseProcessor) getMaxRoundsWithoutBlockReceived(round uint64) uint64 {
	maxRoundsWithoutNewBlockReceived := bp.processConfigsHandler.GetMaxRoundsWithoutNewBlockReceivedByRound(round)
	return uint64(maxRoundsWithoutNewBlockReceived)
}

func (bp *baseProcessor) saveExecutedData(header data.HeaderHandler) error {
	if !header.IsHeaderV3() {
		return nil
	}

	executionResults := header.GetExecutionResultsHandlers()
	for _, execResult := range executionResults {
		if check.IfNil(execResult) {
			return process.ErrNilExecutionResultHandler
		}

		err := bp.saveReceiptsForExecutionResult(execResult)
		if err != nil {
			return err
		}

		err = bp.saveMiniBlocksFromExecutionResults(execResult)
		if err != nil {
			return err
		}

		err = bp.saveIntermediateTxs(execResult.GetHeaderHash())
		if err != nil {
			return err
		}

		// Publish the execution result only after the data used to build its API block is stored.
		err = bp.saveExecutionResult(execResult)
		if err != nil {
			return err
		}
	}

	return nil
}

func (bp *baseProcessor) saveExecutionResult(
	execResult data.BaseExecutionResultHandler,
) error {
	if check.IfNil(execResult) {
		return process.ErrNilExecutionResultHandler
	}

	headerHash := execResult.GetHeaderHash()
	execResBytes, err := bp.marshalizer.Marshal(execResult)
	if err != nil {
		return err
	}

	storer, err := bp.store.GetStorer(dataRetriever.ExecutionResultsUnit)
	if err != nil {
		return err
	}

	return storer.PutInEpoch(headerHash, execResBytes, execResult.GetHeaderEpoch())
}

func (bp *baseProcessor) cleanPostProcessCache(header data.HeaderHandler) error {
	executionResults := header.GetExecutionResultsHandlers()
	postProcessTxsCache := bp.dataPool.PostProcessTransactions()
	executedMbs := bp.dataPool.ExecutedMiniBlocks()
	for _, execResult := range executionResults {
		err := process.CleanCachesForExecutionResult(execResult, postProcessTxsCache, executedMbs)
		if err != nil {
			return err
		}
	}

	return nil
}

func (bp *baseProcessor) saveMiniBlocksFromExecutionResults(baseExecutionResult data.BaseExecutionResultHandler) error {
	miniBlockHeaderHandlers, err := common.GetMiniBlocksHeaderHandlersFromExecResult(baseExecutionResult)
	if err != nil {
		return err
	}

	return bp.putMiniBlocksIntoStorage(miniBlockHeaderHandlers)
}

func (bp *baseProcessor) putMiniBlocksIntoStorage(miniBlockHeaderHandlers []data.MiniBlockHeaderHandler) error {
	if len(miniBlockHeaderHandlers) == 0 {
		return nil
	}

	miniBlockStorer, err := bp.store.GetStorer(dataRetriever.MiniBlockUnit)
	if err != nil {
		return err
	}

	executedMiniBlocksCache := bp.dataPool.ExecutedMiniBlocks()
	for _, miniBlockHeaderHandler := range miniBlockHeaderHandlers {
		mbHash := miniBlockHeaderHandler.GetHash()
		// do not save the cross-shard incoming mini blocks
		selfShardID := bp.shardCoordinator.SelfId()
		isCrossShardIncoming := miniBlockHeaderHandler.GetReceiverShardID() == selfShardID &&
			miniBlockHeaderHandler.GetSenderShardID() != selfShardID
		if isCrossShardIncoming {
			continue
		}

		cachedMiniBlock, found := executedMiniBlocksCache.Get(mbHash)
		if !found {
			log.Warn("mini block from execution result not cached after execution",
				"mini block hash", mbHash)
			return process.ErrMissingMiniBlock
		}

		cachedMiniBlockBytes, ok := cachedMiniBlock.([]byte)
		if !ok {
			return process.ErrWrongTypeAssertion
		}

		errPut := miniBlockStorer.Put(mbHash, cachedMiniBlockBytes)
		if errPut != nil {
			return errPut
		}
	}

	return nil
}

func (bp *baseProcessor) cacheIntraShardMiniBlocks(headerHash []byte, miniBlocks []*block.MiniBlock) error {
	// TODO: analyse better ways to estimate cached data size, without marshalling
	marshalledMbsSize, err := process.GetMarshaledSliceSize(miniBlocks, bp.marshalizer)
	if err != nil {
		return err
	}

	bp.dataPool.ExecutedMiniBlocks().Put(headerHash, miniBlocks, marshalledMbsSize)

	return nil
}

func (bp *baseProcessor) saveReceiptsForHeader(header data.HeaderHandler, headerHash []byte) error {
	miniBlocks := bp.txCoordinator.GetCreatedInShardMiniBlocks()
	if len(miniBlocks) == 0 {
		return nil
	}

	receiptsHolder := holders.NewReceiptsHolder(miniBlocks)
	return bp.receiptsRepository.SaveReceipts(receiptsHolder, header, headerHash)
}

func (bp *baseProcessor) saveReceiptsForExecutionResult(
	execResult data.BaseExecutionResultHandler,
) error {
	miniBlocks, err := bp.getMiniBlocksForReceiptsV3(execResult)
	if err != nil {
		return err
	}

	if len(miniBlocks) == 0 {
		return nil
	}

	receiptsHolder := holders.NewReceiptsHolder(miniBlocks)
	return bp.receiptsRepository.SaveReceiptsForExecResult(receiptsHolder, execResult)
}

func (bp *baseProcessor) getMiniBlocksForReceiptsV3(execResult data.BaseExecutionResultHandler) ([]*block.MiniBlock, error) {
	headerHash := execResult.GetHeaderHash()

	executedMiniBlocksCache := bp.dataPool.ExecutedMiniBlocks()
	miniBlocksBuff, ok := executedMiniBlocksCache.Get(headerHash)
	if !ok {
		log.Warn("miniblocks not found in dataPool", "hash", headerHash)
		return make([]*block.MiniBlock, 0), nil
	}

	receiptsMiniBlocks, ok := miniBlocksBuff.([]*block.MiniBlock)
	if !ok {
		return nil, fmt.Errorf("%w for GetCachedMbs", process.ErrWrongTypeAssertion)
	}

	return receiptsMiniBlocks, nil
}

func (bp *baseProcessor) cacheLogEvents(headerHash []byte, logs []data.LogDataHandler) error {
	logsMarshalledSize, err := process.GetMarshaledSliceSize(logs, bp.marshalizer)
	if err != nil {
		return err
	}

	key := common.PrepareLogEventsKey(headerHash)
	bp.dataPool.PostProcessTransactions().Put(key, logs, logsMarshalledSize)

	return nil
}

func (bp *baseProcessor) cacheExecutedMiniBlocks(body *block.Body, miniBlockHeaders []data.MiniBlockHeaderHandler) error {
	for i, mbHeader := range miniBlockHeaders {
		miniBlockHash := mbHeader.GetHash()
		marshalledMiniBlock, err := bp.marshalizer.Marshal(body.MiniBlocks[i])
		if err != nil {
			return err
		}

		bp.dataPool.ExecutedMiniBlocks().Put(miniBlockHash, marshalledMiniBlock, len(marshalledMiniBlock))
	}

	return nil
}

func (bp *baseProcessor) cacheIntermediateTxsForHeader(headerHash []byte) error {
	intermediateTxs := bp.txCoordinator.GetAllIntermediateTxs()
	intermediateTxsSize, err := bp.getAllIntermediateTxsSize(intermediateTxs)
	if err != nil {
		return err
	}

	bp.dataPool.PostProcessTransactions().Put(headerHash, intermediateTxs, intermediateTxsSize)

	return nil
}

func (bp *baseProcessor) getAllIntermediateTxsSize(
	allTxs map[block.Type]map[string]data.TransactionHandler,
) (int, error) {
	size := 0

	for _, txs := range allTxs {
		numTxs := len(txs)

		oneTxSize := 0

		var err error
		if numTxs == 0 {
			continue
		}

		oneTxSize, err = getOneTxSizeFromMap(txs, bp.marshalizer)
		if err != nil {
			return 0, err
		}

		size += oneTxSize * numTxs
	}

	return size, nil
}

func getOneTxSizeFromMap(
	txs map[string]data.TransactionHandler,
	marshaller marshal.Marshalizer,
) (int, error) {
	for _, tx := range txs {
		// get size of first tx, if any
		marshalledTx, err := marshaller.Marshal(tx)
		if err != nil {
			return 0, err
		}

		return len(marshalledTx), nil
	}

	return 0, nil
}

func (bp *baseProcessor) saveIntermediateTxs(headerHash []byte) error {
	postProcessTxsCache := bp.dataPool.PostProcessTransactions()
	cachedIntermediateTxs, ok := postProcessTxsCache.Get(headerHash)
	if !ok {
		log.Warn("saveIntermediateTxs: intermediateTxs not found in dataPool", "hash", headerHash)
		return fmt.Errorf("%w for header %s", process.ErrMissingHeader, hex.EncodeToString(headerHash))
	}

	cachedIntermediateTxsMap, ok := cachedIntermediateTxs.(map[block.Type]map[string]data.TransactionHandler)
	if !ok {
		log.Warn("saveIntermediateTxs: intermediateTxs cannot cast to concrete type", "hash", headerHash)
	}

	for blockType, cachedTransactionsMap := range cachedIntermediateTxsMap {
		err := bp.putTransactionsIntoStorage(blockType, cachedTransactionsMap)
		if err != nil {
			return err
		}
	}

	return nil
}

func (bp *baseProcessor) putTransactionsIntoStorage(blockType block.Type, cachedTransactionsMap map[string]data.TransactionHandler) error {
	unit, err := getStorageUnitFromBlockType(blockType)
	if err != nil {
		return err
	}

	storer, errGetStorer := bp.store.GetStorer(unit)
	if errGetStorer != nil {
		return errGetStorer
	}

	for txHash, txHandler := range cachedTransactionsMap {
		err = bp.putOneTransactionIntoStorage(storer, []byte(txHash), txHandler)
		if err != nil {
			return err
		}
	}

	return nil
}

func (bp *baseProcessor) putOneTransactionIntoStorage(
	storer storage.Storer,
	txHash []byte,
	tx data.TransactionHandler,
) error {
	if check.IfNil(tx) {
		return process.ErrNilTransaction
	}

	buff, errMarshal := bp.marshalizer.Marshal(tx)
	if errMarshal != nil {
		return errMarshal
	}

	return storer.Put(txHash, buff)
}

func getStorageUnitFromBlockType(blockType block.Type) (dataRetriever.UnitType, error) {
	switch blockType {
	case block.TxBlock, block.InvalidBlock:
		return dataRetriever.TransactionUnit, nil
	case block.SmartContractResultBlock:
		return dataRetriever.UnsignedTransactionUnit, nil
	case block.ReceiptBlock:
		return dataRetriever.ReceiptsUnit, nil
	case block.RewardsBlock:
		return dataRetriever.UnsignedTransactionUnit, nil
	}
	return 0, process.ErrInvalidBlockType
}

func (bp *baseProcessor) waitForExecutionResultsVerification(
	header data.HeaderHandler,
	haveTime func() time.Duration,
) error {
	isWaiting := false
	for {
		err := bp.executionResultsVerifier.VerifyHeaderExecutionResults(header)
		if !errors.Is(err, process.ErrExecutionResultsNumberMismatch) {
			return err
		}

		remainingTime := haveTime()
		if remainingTime <= 0 {
			log.Debug("waitForExecutionResultsVerification: timed out waiting for execution results",
				"header nonce", header.GetNonce(),
			)
			return err
		}

		if !isWaiting {
			isWaiting = true
			log.Debug("waitForExecutionResultsVerification: waiting for execution results",
				"header nonce", header.GetNonce(),
				"remaining time", remainingTime,
			)
		}

		time.Sleep(min(waitForExecutionResultsCheckInterval, remainingTime))
	}
}

func (bp *baseProcessor) checkInclusionEstimationForExecutionResults(header data.HeaderHandler) error {
	prevBlockLastExecutionResult, err := process.GetPrevBlockLastExecutionResult(bp.blockChain)
	if err != nil {
		return err
	}

	lastResultData, err := process.CreateDataForInclusionEstimation(prevBlockLastExecutionResult)
	if err != nil {
		return err
	}
	executionResults := header.GetExecutionResultsHandlers()
	sanitizedExecutionResults := bp.excludeRevertedExecutionResultsForHeader(header, executionResults)
	if len(sanitizedExecutionResults) != len(executionResults) {
		log.Warn("non canonical execution result included",
			"sanitized num results", len(sanitizedExecutionResults),
			"header num results", len(executionResults),
		)
		return process.ErrNonCanonicalExecutionResultIncluded
	}
	allowed := bp.executionResultsInclusionEstimator.Decide(lastResultData, executionResults, header.GetRound())
	bp.updateInclusionEstimatorMetrics(len(executionResults), allowed)
	if allowed != len(executionResults) {
		log.Warn("number of execution results included in the header is not correct",
			"expected", allowed,
			"actual", len(executionResults),
		)
		return process.ErrInvalidNumberOfExecutionResultsInHeader
	}

	return nil
}

func (bp *baseProcessor) addExecutionResultsOnHeader(header data.HeaderHandler) error {
	pendingExecutionResults, err := bp.executionManager.GetPendingExecutionResults()
	if err != nil {
		return err
	}

	lastExecutionResultHandler, err := process.GetPrevBlockLastExecutionResult(bp.blockChain)
	if err != nil {
		return err
	}

	lastNotarizedExecutionResultInfo, err := process.CreateDataForInclusionEstimation(lastExecutionResultHandler)
	if err != nil {
		return err
	}

	sanitizedExecutionResults := bp.excludeRevertedExecutionResultsForHeader(header, pendingExecutionResults)
	var lastExecutionResultForCurrentBlock data.LastExecutionResultHandler
	numToInclude := bp.executionResultsInclusionEstimator.Decide(lastNotarizedExecutionResultInfo, sanitizedExecutionResults, header.GetRound())

	executionResultsToInclude := sanitizedExecutionResults[:numToInclude]
	lastExecutionResultForCurrentBlock = lastExecutionResultHandler
	if len(executionResultsToInclude) > 0 {
		lastExecutionResult := executionResultsToInclude[len(executionResultsToInclude)-1]
		lastExecutionResultForCurrentBlock, err = process.CreateLastExecutionResultInfoFromExecutionResult(header.GetRound(), lastExecutionResult, bp.shardCoordinator.SelfId())
		if err != nil {
			return err
		}
	}

	err = header.SetLastExecutionResultHandler(lastExecutionResultForCurrentBlock)
	if err != nil {
		return err
	}

	return header.SetExecutionResultsHandlers(executionResultsToInclude)
}

func (bp *baseProcessor) excludeRevertedExecutionResultsForHeader(
	header data.HeaderHandler,
	pendingExecutionResults []data.BaseExecutionResultHandler,
) []data.BaseExecutionResultHandler {
	// only last pending execution result can be wrong if the block is reverted
	// check that and exclude if needed
	if len(pendingExecutionResults) == 0 {
		return pendingExecutionResults
	}

	lastPendingExecutionResult := pendingExecutionResults[len(pendingExecutionResults)-1]
	if lastPendingExecutionResult.GetHeaderNonce() == header.GetNonce() {
		// last pending execution result cannot be for the current header that is being constructed
		// so we need to exclude it
		return pendingExecutionResults[:len(pendingExecutionResults)-1]
	}

	// only headers that have passed consensus are stored
	_, err := process.GetHeaderFromStorage(
		header.GetShardID(),
		lastPendingExecutionResult.GetHeaderHash(),
		bp.marshalizer,
		bp.store,
	)

	if err != nil {
		return pendingExecutionResults[:len(pendingExecutionResults)-1]
	}

	return pendingExecutionResults
}

func (bp *baseProcessor) createMbsCrossShardDstMe(
	currentBlockHash []byte,
	currentBlock data.HeaderHandler,
	miniBlockProcessingInfo map[string]*processedMb.ProcessedMiniBlockInfo,
) (*CrossShardIncomingMbsCreationResult, error) {
	currMiniBlocksAdded, pendingMiniBlocks, currNumTxsAdded, hdrFinished, missingData, errCreate := bp.txCoordinator.CreateMbsCrossShardDstMe(
		currentBlock,
		miniBlockProcessingInfo,
	)
	if errCreate != nil {
		return nil, errCreate
	}

	if !hdrFinished {
		log.Debug("block cannot be fully processed",
			"round", currentBlock.GetRound(),
			"nonce", currentBlock.GetNonce(),
			"hash", currentBlockHash,
			"num mbs added", len(currMiniBlocksAdded),
			"num txs added", currNumTxsAdded,
			"has missing data", missingData)
	}

	return &CrossShardIncomingMbsCreationResult{
		HeaderFinished:    hdrFinished,
		HasMissingData:    missingData,
		PendingMiniBlocks: pendingMiniBlocks,
		AddedMiniBlocks:   currMiniBlocksAdded,
	}, nil
}

func (bp *baseProcessor) revertGasForCrossShardDstMeMiniBlocks(added, pending []block.MiniblockAndHash) {
	miniBlockHashesToRevert := make([][]byte, 0, len(added))
	for _, mbAndHash := range added {
		miniBlockHashesToRevert = append(miniBlockHashesToRevert, mbAndHash.Hash)
	}
	for _, mbAndHash := range pending {
		miniBlockHashesToRevert = append(miniBlockHashesToRevert, mbAndHash.Hash)
	}

	bp.gasComputation.RevertIncomingMiniBlocks(miniBlockHashesToRevert)
}

func (bp *baseProcessor) setCurrentBlockInfo(
	header data.HeaderHandler,
	headerHash []byte,
	rootHash []byte,
) error {
	if header.IsHeaderV3() {
		bp.executionManager.CleanOnConsensusReached(headerHash, header)
		// last executed info and header will be set on headers executor in async mode
		return bp.blockChain.SetCurrentBlockHeaderAndHash(headerHash, header)
	}

	err := bp.blockChain.SetCurrentBlockHeaderAndRootHash(header, rootHash)
	if err != nil {
		return err
	}

	// set also last executed block info and header
	// this will be useful at transition to Supernova with headers v3
	bp.blockChain.SetLastExecutedBlockHeaderAndRootHash(header, headerHash, rootHash)
	bp.executionManager.CleanOnConsensusReached(headerHash, header)

	// before header v3, create and set execution result in tracker
	lastExecResHandler, err := common.GetOrCreateLastExecutionResultForPrevHeader(header, headerHash)
	if err != nil {
		return err
	}
	bp.blockChain.SetCurrentBlockHeaderHash(headerHash)

	return bp.executionManager.SetLastNotarizedResult(lastExecResHandler)
}

func (bp *baseProcessor) getLastExecutedRootHash(
	header data.HeaderHandler,
) []byte {
	var rootHash []byte
	if !header.IsHeaderV3() {
		rootHash = bp.getRootHash()
		return rootHash
	}

	lastExecutionResult, err := common.GetLastBaseExecutionResultHandler(header)
	if err != nil {
		log.Warn("failed to get last execution result for header", "err", err)
		_, _, rootHash = bp.blockChain.GetLastExecutedBlockInfo()
		return rootHash
	}

	return lastExecutionResult.GetRootHash()
}

// requestProofIfNeeded will request proof if Andromeda flag activated and not already in pool
func (bp *baseProcessor) requestProofIfNeeded(
	nonce uint64,
	shardID uint32,
	epoch uint32,
) {
	if !bp.enableEpochsHandler.IsFlagEnabledInEpoch(common.AndromedaFlag, epoch) {
		return
	}

	proofsPool := bp.dataPool.Proofs()
	_, err := proofsPool.GetProofByNonce(nonce, shardID)
	if err == nil {
		// proof already in pool, no need to request it
		return
	}

	bp.requestHandler.RequestEquivalentProofByNonce(shardID, nonce)
}

func (bp *baseProcessor) requestHeadersFromHeaderIfNeeded(
	lastHeader data.HeaderHandler,
) {
	lastRound := lastHeader.GetRound()
	shardID := lastHeader.GetShardID()

	shouldRequestCrossHeaders := bp.roundHandler.Index() > int64(lastRound+bp.getMaxRoundsWithoutBlockReceived(lastRound))

	if !shouldRequestCrossHeaders {
		return
	}

	fromNonce := lastHeader.GetNonce() + 1
	toNonce := fromNonce + bp.processConfigsHandler.GetNumHeadersToRequestInAdvance(lastRound)

	for nonce := fromNonce; nonce <= toNonce; nonce++ {
		bp.requestHeaderIfNeeded(nonce, shardID)
		bp.requestProofIfNeeded(nonce, shardID, lastHeader.GetEpoch())
	}
}

func (bp *baseProcessor) requestHeaderIfNeeded(
	nonce uint64,
	shardID uint32,
) {
	headersPool := bp.dataPool.Headers()
	_, _, err := headersPool.GetHeadersByNonceAndShardId(nonce, shardID)
	if err == nil {
		// header already in pool, no need to request it
		return
	}

	bp.requestHeaderByShardAndNonce(shardID, nonce)
}

func (bp *baseProcessor) verifyGasLimit(header data.HeaderHandler, miniBlocks block.MiniBlockSlice, isProposer bool) error {
	splitRes, err := bp.splitTransactionsForHeader(header, miniBlocks)
	if err != nil {
		return err
	}

	err = bp.checkMetaOutgoingResults(header, splitRes)
	if err != nil {
		return err
	}
	if bp.blockTracker.IsOwnShardStuck() &&
		(len(splitRes.incomingMiniBlocks) > 0 || len(splitRes.outgoingTransactionHashes) > 0) {
		return fmt.Errorf("%w, transactions are disabled while own shard is stuck", process.ErrInvalidMaxGasLimitPerMiniBlock)
	}

	bp.gasComputation.Reset()
	_, numPendingMiniBlocks, err := bp.gasComputation.AddIncomingMiniBlocks(splitRes.incomingMiniBlocks, splitRes.incomingTransactions)
	if err != nil {
		return err
	}

	// for meta, both splitRes.outgoingTransactionHashes and splitRes.outgoingTransactions should be empty, checked on checkMetaOutgoingResults
	addedTxHashes, pendingMiniBlocksAdded, err := bp.gasComputation.AddOutgoingTransactions(splitRes.outgoingTransactionHashes, splitRes.outgoingTransactions, isProposer)
	if err != nil {
		return err
	}
	if len(addedTxHashes) != len(splitRes.outgoingTransactionHashes) {
		return fmt.Errorf("%w, outgoing transactions exceeded the limit", process.ErrInvalidMaxGasLimitPerMiniBlock)
	}

	if numPendingMiniBlocks != len(pendingMiniBlocksAdded) {
		return fmt.Errorf("%w, incoming mini blocks exceeded the limit", process.ErrInvalidMaxGasLimitPerMiniBlock)
	}

	return nil
}

func (bp *baseProcessor) checkMetaOutgoingResults(
	header data.HeaderHandler,
	splitRes *splitTxsResult,
) error {
	_, ok := header.(data.MetaHeaderHandler)
	if !ok {
		return nil
	}

	numOutGoingMBs := len(splitRes.outGoingMiniBlocks)
	if numOutGoingMBs != 0 {
		return fmt.Errorf("%w, received: %d", errInvalidNumOutGoingMBInMetaHdrProposal, numOutGoingMBs)
	}

	numOutGoingTxs := len(splitRes.outgoingTransactions)
	if numOutGoingTxs != 0 {
		return fmt.Errorf("%w in metaProcessor.verifyGasLimit, received: %d",
			errInvalidNumOutGoingTxsInMetaHdrProposal,
			numOutGoingTxs,
		)
	}

	return nil
}

func (bp *baseProcessor) splitTransactionsForHeader(header data.HeaderHandler, miniBlocks block.MiniBlockSlice) (*splitTxsResult, error) {
	if len(header.GetMiniBlockHeaderHandlers()) != len(miniBlocks) {
		return nil, errInvalidMiniBlocks
	}

	incomingMiniBlocks := make([]data.MiniBlockHeaderHandler, 0)
	outGoingMiniBlocks := make([]data.MiniBlockHeaderHandler, 0)
	outgoingTransactionHashes := make([][]byte, 0)
	incomingTransactions := make(map[string][]data.TransactionHandler)
	outgoingTransactions := make([]data.TransactionHandler, 0)
	for mbIdx, mb := range header.GetMiniBlockHeaderHandlers() {
		txHashes := miniBlocks[mbIdx].TxHashes
		txsForMb, err := bp.getTransactionsForMiniBlock(mb, txHashes)
		if err != nil {
			return nil, err
		}

		if mb.GetSenderShardID() == bp.shardCoordinator.SelfId() {
			outgoingTransactionHashes = append(outgoingTransactionHashes, txHashes...)
			outgoingTransactions = append(outgoingTransactions, txsForMb...)
			outGoingMiniBlocks = append(outGoingMiniBlocks, mb)
			continue
		}

		incomingMiniBlocks = append(incomingMiniBlocks, mb)
		incomingTransactions[string(mb.GetHash())] = txsForMb
	}

	return &splitTxsResult{
		incomingMiniBlocks:        incomingMiniBlocks,
		outGoingMiniBlocks:        outGoingMiniBlocks,
		incomingTransactions:      incomingTransactions,
		outgoingTransactionHashes: outgoingTransactionHashes,
		outgoingTransactions:      outgoingTransactions,
	}, nil
}

func (bp *baseProcessor) getTransactionsForMiniBlock(
	miniBlock data.MiniBlockHeaderHandler,
	txHashes [][]byte,
) ([]data.TransactionHandler, error) {
	mbType := miniBlock.GetTypeInt32()
	if mbType == int32(block.RewardsBlock) || mbType == int32(block.PeerBlock) {
		// rewards and validator info have 0 gas limit, thus they should be included anyway without checking their transactions
		return make([]data.TransactionHandler, 0), nil
	}

	pool, err := process.GetDataPoolByBlockType(block.Type(miniBlock.GetTypeInt32()), bp.dataPool)
	if err != nil {
		return nil, err
	}

	txs := make([]data.TransactionHandler, len(txHashes))
	for idx, txHash := range txHashes {
		txs[idx], err = process.GetTransactionHandlerFromPool(
			miniBlock.GetSenderShardID(),
			miniBlock.GetReceiverShardID(),
			txHash,
			pool,
			process.SearchMethodSearchFirst,
		)
		if err != nil {
			return nil, err
		}
	}

	return txs, nil
}

func (bp *baseProcessor) getLastExecutionResultHeader(
	currentHeader data.HeaderHandler,
) (data.HeaderHandler, error) {
	if !currentHeader.IsHeaderV3() {
		return currentHeader, nil
	}

	lastExecutionResult, err := common.GetLastBaseExecutionResultHandler(currentHeader)
	if err != nil {
		return nil, err
	}

	return process.GetHeader(
		lastExecutionResult.GetHeaderHash(),
		bp.dataPool.Headers(),
		bp.store,
		bp.marshalizer,
		currentHeader.GetShardID(),
	)
}

func (bp *baseProcessor) checkAndUpdateContextBeforeExecution(header data.HeaderHandler, headerHash []byte) error {
	lastExecutionResult := bp.blockChain.GetLastExecutionResult()
	if process.IsReplacementBlockForExecution(header, headerHash, lastExecutionResult) {
		err := process.UpdateContextForReplacedHeader(
			header,
			bp.executionManager,
			bp.blockChain,
			bp.dataPool.Headers(),
			bp.dataPool.PostProcessTransactions(),
			bp.dataPool.ExecutedMiniBlocks(),
			bp.store,
			bp.marshalizer,
			bp.shardCoordinator.SelfId(),
		)
		if err != nil {
			return err
		}
	}

	lastExecutedNonce, lastExecutedHash, lastExecutedRootHash := bp.blockChain.GetLastExecutedBlockInfo()
	if !bytes.Equal(header.GetPrevHash(), lastExecutedHash) {
		log.Debug("checkContextBeforeExecution: hash does not match",
			"lastExecutedHash", lastExecutedHash,
			"prevHash", header.GetPrevHash(),
		)
		return process.ErrBlockHashDoesNotMatch
	}
	if header.GetNonce() != lastExecutedNonce+1 {
		log.Debug("checkContextBeforeExecution: nonce does not match",
			"lastExecutedNonce+1", lastExecutedNonce+1,
			"nonce", header.GetNonce(),
		)
		return process.ErrWrongNonceInBlock
	}

	err := bp.checkAndUpdateAccountsRootHash(state.UserAccountsState, lastExecutedRootHash)
	if err != nil {
		return err
	}

	return bp.checkPeerAccountsRootHash(header.GetShardID())
}

func (bp *baseProcessor) checkPeerAccountsRootHash(
	shardID uint32,
) error {
	if shardID != core.MetachainShardId {
		return nil
	}

	lastExecutedPeerRootHash, err := bp.getLastValidatorStatsRootHash()
	if err != nil {
		return err
	}

	return bp.checkAndUpdateAccountsRootHash(state.PeerAccountsState, lastExecutedPeerRootHash)
}

func (bp *baseProcessor) getLastValidatorStatsRootHash() ([]byte, error) {
	lastExecutedHeader := bp.blockChain.GetLastExecutedBlockHeader()

	if !lastExecutedHeader.IsHeaderV3() {
		lastExecutedHeaderMeta, ok := lastExecutedHeader.(data.MetaHeaderHandler)
		if !ok {
			return nil, process.ErrWrongTypeAssertion
		}

		return lastExecutedHeaderMeta.GetValidatorStatsRootHash(), nil
	}

	lastExecutedResult := bp.blockChain.GetLastExecutionResult()

	lastMetaExecResult, ok := lastExecutedResult.(data.BaseMetaExecutionResultHandler)
	if !ok {
		return nil, process.ErrWrongTypeAssertion
	}

	return lastMetaExecResult.GetValidatorStatsRootHash(), nil
}

func (bp *baseProcessor) checkAndUpdateAccountsRootHash(
	accountsStateID state.AccountsDbIdentifier,
	lastExecutedRootHash []byte,
) error {
	lastCommittedRootHash, err := bp.accountsDB[accountsStateID].RootHash()
	if err != nil {
		return err
	}

	if bytes.Equal(lastCommittedRootHash, lastExecutedRootHash) {
		return nil
	}

	lastCommittedRootHash, err = bp.recreateAccountsTrie(accountsStateID, lastExecutedRootHash)
	if err != nil {
		return err
	}

	if !bytes.Equal(lastCommittedRootHash, lastExecutedRootHash) {
		log.Debug("checkContextBeforeExecution: rootHash does not match",
			"lastExecutedRootHash", lastExecutedRootHash,
			"lastCommittedRootHash", lastCommittedRootHash,
		)
		return process.ErrRootStateDoesNotMatch
	}

	return nil
}

func (bp *baseProcessor) recreateAccountsTrie(
	trieStateId state.AccountsDbIdentifier,
	lastExecutedRootHash []byte,
) ([]byte, error) {
	rootHashHolder := holders.NewDefaultRootHashesHolder(lastExecutedRootHash)
	err := bp.accountsDB[trieStateId].RecreateTrie(rootHashHolder)
	if err != nil {
		return nil, err
	}

	return bp.accountsDB[trieStateId].RootHash()
}

func (bp *baseProcessor) getCrossShardIncomingMiniBlocksFromBody(body *block.Body) []*block.MiniBlock {
	miniBlocks := make([]*block.MiniBlock, 0)

	isReceiverCurrentShard := false
	for _, mb := range body.MiniBlocks {
		isReceiverCurrentShard = mb.ReceiverShardID == bp.shardCoordinator.SelfId() || mb.ReceiverShardID == core.AllShardId
		if isReceiverCurrentShard && mb.SenderShardID != bp.shardCoordinator.SelfId() {
			miniBlocks = append(miniBlocks, mb)
		}
	}
	return miniBlocks
}

func (bp *baseProcessor) collectMiniBlocks(
	headerHash []byte,
	body *block.Body,
) ([]data.MiniBlockHeaderHandler, int, []byte, error) {
	bodyAfterExecution := bp.createBlockBodyAfterExecution(body)
	receiptHash, err := bp.txCoordinator.CreateReceiptsHash()
	if err != nil {
		return nil, 0, nil, err
	}

	// remove the self-receipts and self smart contract results mini blocks - similar to Pre-Supernova
	sanitizedBodyAfterExecution := deleteSelfReceiptsMiniBlocks(bodyAfterExecution)
	totalTxCount, miniBlockHeaderHandlers, err := bp.createMiniBlockHeaderHandlersForExecutionResults(sanitizedBodyAfterExecution)
	if err != nil {
		return nil, 0, nil, err
	}

	intraMiniBlocks := bp.txCoordinator.GetCreatedInShardMiniBlocks()
	err = bp.cacheIntraShardMiniBlocks(headerHash, intraMiniBlocks)
	if err != nil {
		return nil, 0, nil, err
	}

	err = bp.cacheExecutedMiniBlocks(sanitizedBodyAfterExecution, miniBlockHeaderHandlers)
	if err != nil {
		return nil, 0, nil, err
	}

	return miniBlockHeaderHandlers, totalTxCount, receiptHash, nil
}

func (bp *baseProcessor) createBlockBodyAfterExecution(
	proposedBody *block.Body,
) *block.Body {
	crossShardIncomingMiniBlocks := bp.getCrossShardIncomingMiniBlocksFromBody(proposedBody)
	miniBlocksFromSelf := bp.txCoordinator.GetCreatedMiniBlocksFromMe()
	postProcessMiniBlocks := bp.txCoordinator.CreatePostProcessMiniBlocks()

	allMiniBlocks := make([]*block.MiniBlock, 0, len(crossShardIncomingMiniBlocks)+len(miniBlocksFromSelf)+len(postProcessMiniBlocks))
	allMiniBlocks = append(allMiniBlocks, crossShardIncomingMiniBlocks...)
	allMiniBlocks = append(allMiniBlocks, miniBlocksFromSelf...)
	allMiniBlocks = append(allMiniBlocks, postProcessMiniBlocks...)

	bodyAfterExecution := &block.Body{MiniBlocks: allMiniBlocks}

	return bodyAfterExecution
}

func (bp *baseProcessor) cacheOrderedTxHashes(headerHash []byte) {
	executionOrderKey := common.PrepareOrderedTxHashesKey(headerHash)
	items := bp.txExecutionOrderHandler.GetItems()

	size := len(items) * common.HashSize // number of items * length of a transaction hash
	bp.dataPool.PostProcessTransactions().Put(executionOrderKey, items, size)
}

func (bp *baseProcessor) cacheHeaderGasData(headerHash []byte) {
	headerGasData := &outportcore.HeaderGasConsumption{
		GasProvided:    bp.gasConsumedProvider.TotalGasProvidedWithScheduled(),
		GasPenalized:   bp.gasConsumedProvider.TotalGasPenalized(),
		GasRefunded:    bp.gasConsumedProvider.TotalGasRefunded(),
		MaxGasPerBlock: bp.economicsData.MaxGasLimitPerBlock(bp.shardCoordinator.SelfId()),
	}

	key := common.PrepareHeaderGasDataKey(headerHash)
	bp.dataPool.PostProcessTransactions().Put(key, headerGasData, headerGasData.Size())
}

func (bp *baseProcessor) cacheUnexecutableTxHashes(headerHash []byte) {
	unexecutableTxHashes := bp.txCoordinator.GetUnExecutableTransactions()

	hashes := make([][]byte, 0, len(unexecutableTxHashes))
	for txHash := range unexecutableTxHashes {
		hashes = append(hashes, []byte(txHash))
	}

	key := common.PrepareUnexecutableTxHashesKey(headerHash)

	size := len(unexecutableTxHashes) * common.HashSize
	bp.dataPool.PostProcessTransactions().Put(key, hashes, size)
}

func (bp *baseProcessor) getBlockBodyFromPool(
	_ data.HeaderHandler,
	miniBlockHeaderHandlers []data.MiniBlockHeaderHandler,
) (data.BodyHandler, error) {
	miniBlocksPool := bp.dataPool.MiniBlocks()
	var miniBlocks block.MiniBlockSlice

	for _, mbHeader := range miniBlockHeaderHandlers {
		obj, hashInPool := miniBlocksPool.Get(mbHeader.GetHash())
		if !hashInPool {
			continue
		}

		miniBlock, typeOk := obj.(*block.MiniBlock)
		if !typeOk {
			return nil, process.ErrWrongTypeAssertion
		}

		miniBlocks = append(miniBlocks, miniBlock)
	}

	return &block.Body{MiniBlocks: miniBlocks}, nil
}

func (bp *baseProcessor) getHeaderFromHash(
	isHeaderV3 bool,
	headerHash []byte,
	shardID uint32,
) (data.HeaderHandler, error) {
	if isHeaderV3 {
		return process.GetHeader(headerHash, bp.dataPool.Headers(), bp.store, bp.marshalizer, shardID)
	}

	headerInfo, ok := bp.hdrsForCurrBlock.GetHeaderInfo(string(headerHash))
	if !ok {
		return nil, process.ErrMissingHeader
	}

	return headerInfo.GetHeader(), nil
}

func getProposedAndExecutedMiniBlockHeaders(
	header data.HeaderHandler,
) ([]data.MiniBlockHeaderHandler, error) {
	if !header.IsHeaderV3() {
		return header.GetMiniBlockHeaderHandlers(), nil
	}

	execResultsMiniBlockHeaders, err := common.GetMiniBlockHeadersFromExecResult(header)
	if err != nil {
		return nil, err
	}

	miniBlockHeaders := header.GetMiniBlockHeaderHandlers()
	miniBlockHeaders = append(miniBlockHeaders, execResultsMiniBlockHeaders...)

	return miniBlockHeaders, nil
}

func (bp *baseProcessor) updateInclusionEstimatorMetrics(executionResultsLen int, allowed int) {
	rejected, err := core.SafeSubUint64(uint64(executionResultsLen), uint64(allowed))
	if err != nil {
		rejected = uint64(executionResultsLen)
	}

	bp.appStatusHandler.SetUInt64Value(common.MetricNumInclusionEstimationRejected, rejected)
}

func (bp *baseProcessor) saveEpochStartEconomicsMetrics(epochStartMetaBlock data.MetaHeaderHandler) {
	economics := epochStartMetaBlock.GetEpochStartHandler().GetEconomicsHandler()

	bp.appStatusHandler.SetStringValue(common.MetricTotalSupply, economics.GetTotalSupply().String())
	bp.appStatusHandler.SetStringValue(common.MetricInflation, economics.GetTotalNewlyMinted().String())
	bp.appStatusHandler.SetUInt64Value(common.MetricEpochForEconomicsData, uint64(epochStartMetaBlock.GetEpoch()))

	if epochStartMetaBlock.IsHeaderV3() {
		// fee metrics for meta block v3 will be handled separately when propose epoch change block is processed
		return
	}

	bp.appStatusHandler.SetStringValue(common.MetricTotalFees, epochStartMetaBlock.GetAccumulatedFeesInEpoch().String())
	bp.appStatusHandler.SetStringValue(common.MetricDevRewardsInEpoch, epochStartMetaBlock.GetDevFeesInEpoch().String())
}

func (bp *baseProcessor) cleanupDismissedEWLEntries() {
	dismissedBatches := bp.executionManager.PopDismissedResults()

	if len(dismissedBatches) > 0 {
		totalDismissed := 0
		for _, batch := range dismissedBatches {
			totalDismissed += len(batch.Results)
		}
		log.Debug("cleanupDismissedEWLEntries: draining dismissed batches",
			"batches", len(dismissedBatches),
			"totalDismissed", totalDismissed,
		)

		bp.blockProcessor.cancelPruneForDismissedExecutionResults(dismissedBatches)
	}

	bp.checkEWLSizeAndReset()
}

// checkEWLSizeAndReset is a safety net (Layer 3). If the EWL size exceeds the
// precomputed threshold, it resets pruning to prevent unbounded memory growth.
func (bp *baseProcessor) checkEWLSizeAndReset() {
	for key, accountsDb := range bp.accountsDB {
		if !accountsDb.IsPruningEnabled() {
			continue
		}
		ewlSize := accountsDb.GetEvictionWaitingListSize()
		if ewlSize > bp.ewlResetThreshold {
			log.Warn("EWL cache size exceeds threshold, resetting pruning",
				"accountsDB", key,
				"ewlSize", ewlSize,
				"threshold", bp.ewlResetThreshold,
			)
			accountsDb.ResetPruning()
		}
	}
}

func computeEWLResetThreshold(maxProposalNonceGap uint64) int {
	gap := maxProposalNonceGap
	if gap > maxGapForEWLThreshold {
		gap = maxGapForEWLThreshold
	}
	expected := gap * ewlEntriesPerResult
	return int(expected*ewlTolerancePercent/100) + ewlThresholdMinBaseline
}

// cancelPruneForRootHashTransition cancels pruning for a root hash transition from prev to current.
// It issues CancelPrune for currentRootHash as NewRoot and prevRootHash as OldRoot.
func cancelPruneForRootHashTransition(accountsDb state.AccountsAdapter, prevRootHash, currentRootHash []byte) {
	if len(prevRootHash) == 0 || len(currentRootHash) == 0 {
		return
	}
	if bytes.Equal(prevRootHash, currentRootHash) {
		return
	}
	accountsDb.CancelPrune(currentRootHash, state.NewRoot)
	accountsDb.CancelPrune(prevRootHash, state.OldRoot)
}

// PruneTrieAsyncHeader will trigger trie pruning for header from async execution flow
func (bp *baseProcessor) PruneTrieAsyncHeader() {
	bp.mutLastPrunedHeader.Lock()
	defer bp.mutLastPrunedHeader.Unlock()

	// prune keyed on the settled checkpoint, never the committed tip: a rollback can legally land
	// on any block down to the settled one and re-execution then needs its notarized state root
	settledNonce, settledHash := bp.forkDetector.GetHighestSettledBlockInfo()
	if len(settledHash) == 0 {
		return
	}

	hasPrunedBefore := len(bp.lastPrunedHeaderHash) != 0
	if hasPrunedBefore && settledNonce <= bp.lastPrunedHeaderNonce {
		return
	}

	settledHeader, err := process.GetHeader(
		settledHash,
		bp.dataPool.Headers(),
		bp.store,
		bp.marshalizer,
		bp.shardCoordinator.SelfId(),
	)
	if err != nil {
		log.Debug("PruneTrieAsyncHeader: settled header not available, pruning postponed",
			"nonce", settledNonce,
			"hash", settledHash,
			"error", err,
		)
		return
	}

	if !hasPrunedBefore {
		bp.blockProcessor.pruneTrieHeaderV3(settledHeader)
	} else {
		err = bp.pruneTrieForHeadersUnprotected(settledHash, settledHeader)
		if err != nil {
			// there was an error while fetching intermediate headers
			// reset pruning context
			bp.blockProcessor.resetPruning()
		}
	}

	bp.lastPrunedHeaderHash = settledHash
	bp.lastPrunedHeaderNonce = settledNonce
}

func (bp *baseProcessor) pruneTrieForHeadersUnprotected(
	headerHash []byte,
	header data.HeaderHandler,
) error {
	if bytes.Equal(headerHash, bp.lastPrunedHeaderHash) {
		return nil
	}

	headersToPrune := make([]data.HeaderHandler, 0)
	headersToPrune = append(headersToPrune, header)

	lastPrunedHeaderHash := bp.lastPrunedHeaderHash
	walkerHash := header.GetPrevHash()

	for !bytes.Equal(walkerHash, lastPrunedHeaderHash) {
		// headers pool is cleaned on consensus flow based on last execution result
		// included on the committed header (plus some delta), so intermediate headers
		// should be available in pool, since trie pruning is triggered from
		// execution flow; if there are no included blocks from execution flow
		// (and not pruning triggered) headers will not be removed from pool
		header, err := process.GetHeader(
			walkerHash,
			bp.dataPool.Headers(),
			bp.store,
			bp.marshalizer,
			header.GetShardID(),
		)
		if err != nil {
			log.Warn("failed to get intermediate header for pruning", "error", err)
			return err
		}

		headersToPrune = append(headersToPrune, header)

		walkerHash = header.GetPrevHash()
	}

	for i := len(headersToPrune) - 1; i >= 0; i-- {
		header := headersToPrune[i]
		bp.blockProcessor.pruneTrieHeaderV3(header)
	}

	return nil
}

// isContendedUnsettledCrossHeader applies the cross-shard referencing gate: a header that
// skipped a round after its parent is not includable until it settles (see IsSettledCrossHeader)
func (bp *baseProcessor) isContendedUnsettledCrossHeader(header data.HeaderHandler, parentHeader data.HeaderHandler, headerHash []byte) bool {
	if !common.IsCrossHeaderSettlementEnabledForHeader(bp.enableEpochsHandler, bp.enableRoundsHandler, header) {
		return false
	}
	if !common.IsContendedHeader(header, parentHeader) {
		return false
	}

	return !bp.blockTracker.IsSettledCrossHeader(header, headerHash)
}

// checkNotContendedUnsettled errors when a referenced cross-shard header is contended and not yet
// settled; the header hash is computed only on the contended path
func (bp *baseProcessor) checkNotContendedUnsettled(header data.HeaderHandler, parentHeader data.HeaderHandler) error {
	if !common.IsCrossHeaderSettlementEnabledForHeader(bp.enableEpochsHandler, bp.enableRoundsHandler, header) {
		return nil
	}
	if !common.IsContendedHeader(header, parentHeader) {
		return nil
	}

	headerHash, err := bp.getHeaderHash(header)
	if err != nil {
		return err
	}

	if !bp.blockTracker.IsSettledCrossHeader(header, headerHash) {
		return fmt.Errorf("%w with hash %x", errIncludedContendedUnsettledHeader, headerHash)
	}

	return nil
}
