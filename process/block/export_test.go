package block

import (
	"context"
	"math"
	"math/big"
	"sync"
	"sync/atomic"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-core-go/data/scheduled"
	"github.com/multiversx/mx-chain-core-go/display"
	"github.com/multiversx/mx-chain-core-go/hashing"
	"github.com/multiversx/mx-chain-core-go/marshal"

	"github.com/multiversx/mx-chain-go/process/aotSelection"
	commonMocks "github.com/multiversx/mx-chain-go/testscommon/common"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/common/configs"
	"github.com/multiversx/mx-chain-go/common/graceperiod"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/dataRetriever"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/asyncExecution"
	"github.com/multiversx/mx-chain-go/process/asyncExecution/cache"
	"github.com/multiversx/mx-chain-go/process/asyncExecution/executionManager"
	"github.com/multiversx/mx-chain-go/process/asyncExecution/executionTrack"
	"github.com/multiversx/mx-chain-go/process/block/bootstrapStorage"
	"github.com/multiversx/mx-chain-go/process/block/headerForBlock"
	"github.com/multiversx/mx-chain-go/process/block/processedMb"
	"github.com/multiversx/mx-chain-go/process/coordinator"
	"github.com/multiversx/mx-chain-go/process/estimator"
	"github.com/multiversx/mx-chain-go/process/factory/containers"
	"github.com/multiversx/mx-chain-go/process/missingData"
	"github.com/multiversx/mx-chain-go/process/mock"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/state/disabled"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/dblookupext"
	"github.com/multiversx/mx-chain-go/testscommon/economicsmocks"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	"github.com/multiversx/mx-chain-go/testscommon/epochNotifier"
	"github.com/multiversx/mx-chain-go/testscommon/factory"
	"github.com/multiversx/mx-chain-go/testscommon/hashingMocks"
	"github.com/multiversx/mx-chain-go/testscommon/outport"
	"github.com/multiversx/mx-chain-go/testscommon/shardingMocks"
	stateMock "github.com/multiversx/mx-chain-go/testscommon/state"
	statusHandlerMock "github.com/multiversx/mx-chain-go/testscommon/statusHandler"
	storageStubs "github.com/multiversx/mx-chain-go/testscommon/storage"
)

// HashAndHdr -
type HashAndHdr = hashAndHdr

// GetHeader -
func (hah *hashAndHdr) GetHeader() data.HeaderHandler {
	return hah.hdr
}

// UsedShardHeadersInfo -
type UsedShardHeadersInfo = usedShardHeadersInfo

// EpochStartDataWrapper -
type EpochStartDataWrapper = epochStartDataWrapper

// ErrNilPreviousHdr -
var ErrNilPreviousHdr = errNilPreviousHeader

// ErrReferencedNonAncestorMetaHeader -
var ErrReferencedNonAncestorMetaHeader = errReferencedNonAncestorMetaHeader

// ErrContendedHeaderWithBetterCompetitor -
var ErrContendedHeaderWithBetterCompetitor = errContendedHeaderWithBetterCompetitor

// ErrContendedHeaderInsideArbitrationWindow -
var ErrContendedHeaderInsideArbitrationWindow = errContendedHeaderInsideArbitrationWindow

// ErrReferencedDeadMetaHeader -
var ErrReferencedDeadMetaHeader = errReferencedDeadMetaHeader

// ComputeHeaderHash -
func (bp *baseProcessor) ComputeHeaderHash(hdr data.HeaderHandler) ([]byte, error) {
	return core.CalculateHash(bp.marshalizer, bp.hasher, hdr)
}

// VerifyStateRoot -
func (bp *baseProcessor) VerifyStateRoot(rootHash []byte) bool {
	return bp.verifyStateRoot(rootHash)
}

// CheckBlockValidity -
func (bp *baseProcessor) CheckBlockValidity(
	headerHandler data.HeaderHandler,
	bodyHandler data.BodyHandler,
) error {
	return bp.checkBlockValidity(headerHandler, bodyHandler)
}

// RemoveHeadersBehindNonceFromPools -
func (bp *baseProcessor) RemoveHeadersBehindNonceFromPools(
	shouldRemoveBlockBody bool,
	shardId uint32,
	nonce uint64,
) {
	bp.removeHeadersBehindNonceFromPools(shouldRemoveBlockBody, shardId, nonce)
}

// GetPruningHandler -
func (bp *baseProcessor) GetPruningHandler(finalHeaderNonce uint64) state.PruningHandler {
	return bp.getPruningHandler(finalHeaderNonce)
}

// SetClosingNodeStarted -
func (bp *baseProcessor) SetClosingNodeStarted(val bool) {
	bp.closingNodeStarted.Store(val)
}

// SetLastRestartNonce -
func (bp *baseProcessor) SetLastRestartNonce(lastRestartNonce uint64) {
	bp.lastRestartNonce = lastRestartNonce
}

// CommitTrieEpochRootHashIfNeeded -
func (bp *baseProcessor) CommitTrieEpochRootHashIfNeeded(metaBlock *block.MetaBlock, rootHash []byte) error {
	return bp.commitTrieEpochRootHashIfNeeded(metaBlock, rootHash)
}

// CreateMiniBlocks -
func (sp *shardProcessor) CreateMiniBlocks(haveTime func() bool) (*block.Body, map[string]*processedMb.ProcessedMiniBlockInfo, error) {
	return sp.createMiniBlocks(haveTime, []byte("random"), &block.Header{})
}

// GetOrderedProcessedMetaBlocksFromHeader -
func (sp *shardProcessor) GetOrderedProcessedMetaBlocksFromHeader(header data.HeaderHandler) ([]data.HeaderHandler, []*hashAndHdr, error) {
	return sp.getOrderedProcessedMetaBlocksFromHeader(header)
}

// UpdateCrossShardInfo -
func (sp *shardProcessor) UpdateCrossShardInfo(processedMetaHdrs []data.HeaderHandler, partialProcessedMetaBlocks []*hashAndHdr) error {
	return sp.updateCrossShardInfo(processedMetaHdrs, partialProcessedMetaBlocks)
}

// UpdateStateStorage -
func (sp *shardProcessor) UpdateStateStorage(finalHeaders []data.HeaderHandler, currentHeader data.HeaderHandler, currentHeaderHash []byte) {
	currShardHeader, ok := currentHeader.(data.ShardHeaderHandler)
	if !ok {
		return
	}
	sp.updateState(finalHeaders, currShardHeader, currentHeaderHash)
}

// PruneTrieHeaderV3 -
func (sp *shardProcessor) PruneTrieHeaderV3(header data.HeaderHandler) {
	sp.pruneTrieHeaderV3(header)
}

// NewShardProcessorEmptyWith3shards -
func NewShardProcessorEmptyWith3shards(
	tdp dataRetriever.PoolsHolder,
	genesisBlocks map[uint32]data.HeaderHandler,
	blockChain data.ChainHandler,
) (*shardProcessor, error) {
	shardCoordinator := mock.NewMultiShardsCoordinatorMock(3)
	nodesCoordinator := shardingMocks.NewNodesCoordinatorMock()

	argsHeaderValidator := ArgsHeaderValidator{
		Hasher:              &hashingMocks.HasherMock{},
		Marshalizer:         &mock.MarshalizerMock{},
		EnableEpochsHandler: &enableEpochsHandlerMock.EnableEpochsHandlerStub{},
	}
	hdrValidator, _ := NewHeaderValidator(argsHeaderValidator)

	accountsDb := make(map[state.AccountsDbIdentifier]state.AccountsAdapter)
	accountsDb[state.UserAccountsState] = &stateMock.AccountsStub{}

	gracePeriod, _ := graceperiod.NewEpochChangeGracePeriod([]config.EpochChangeGracePeriodByEpoch{{EnableEpoch: 0, GracePeriodInRounds: 1}})
	processConfigsHandler, _ := configs.NewProcessConfigsHandler([]config.ProcessConfigByEpoch{{
		EnableEpoch:                       0,
		MaxMetaNoncesBehind:               15,
		MaxMetaNoncesBehindForGlobalStuck: 30,
		MaxShardNoncesBehind:              15,
	}},
		[]config.ProcessConfigByRound{
			{
				EnableRound:                            0,
				MaxRoundsWithoutNewBlockReceived:       10,
				MaxRoundsToKeepUnprocessedMiniBlocks:   50,
				MaxRoundsToKeepUnprocessedTransactions: 50,
				NumFloodingRoundsSlowReacting:          20,
				NumFloodingRoundsFastReacting:          30,
				NumFloodingRoundsOutOfSpecs:            40,
				MaxConsecutiveRoundsOfRatingDecrease:   600,
				MaxBlockProcessingTimeMs:               1000,
				ExtraDelayForRequestBlockInfoMs:        1,
			},
		},
		&epochNotifier.RoundNotifierStub{},
	)

	coreComponents := &mock.CoreComponentsMock{
		IntMarsh:                           &mock.MarshalizerMock{},
		Hash:                               &hashingMocks.HasherMock{},
		UInt64ByteSliceConv:                &mock.Uint64ByteSliceConverterMock{},
		StatusField:                        &statusHandlerMock.AppStatusHandlerStub{},
		RoundField:                         &mock.RoundHandlerMock{},
		ProcessStatusHandlerField:          &testscommon.ProcessStatusHandlerStub{},
		EpochNotifierField:                 &epochNotifier.EpochNotifierStub{},
		EnableEpochsHandlerField:           enableEpochsHandlerMock.NewEnableEpochsHandlerStub(),
		RoundNotifierField:                 &epochNotifier.RoundNotifierStub{},
		EnableRoundsHandlerField:           &testscommon.EnableRoundsHandlerStub{},
		EpochChangeGracePeriodHandlerField: gracePeriod,
		ProcessConfigsHandlerField:         processConfigsHandler,
		ClosingNodeStartedField:            &atomic.Bool{},
	}
	dataComponents := &mock.DataComponentsMock{
		Storage:    &storageStubs.ChainStorerStub{},
		DataPool:   tdp,
		BlockChain: blockChain,
	}
	boostrapComponents := &mock.BootstrapComponentsMock{
		Coordinator:          shardCoordinator,
		HdrIntegrityVerifier: &mock.HeaderIntegrityVerifierStub{},
		VersionedHdrFactory:  &testscommon.VersionedHeaderFactoryStub{},
	}
	statusComponents := &mock.StatusComponentsMock{
		Outport: &outport.OutportStub{},
	}
	statusCoreComponents := &factory.StatusCoreComponentsStub{
		AppStatusHandlerField: &statusHandlerMock.AppStatusHandlerStub{},
	}
	preprocessors := containers.NewPreProcessorsContainer()
	blockDataRequesterArgs := coordinator.BlockDataRequestArgs{
		RequestHandler:      &testscommon.RequestHandlerStub{},
		MiniBlockPool:       dataComponents.Datapool().MiniBlocks(),
		PreProcessors:       preprocessors,
		ShardCoordinator:    boostrapComponents.ShardCoordinator(),
		EnableEpochsHandler: coreComponents.EnableEpochsHandler(),
	}
	// second instance for proposal missing data fetching to avoid interferences
	proposalBlockDataRequester, _ := coordinator.NewBlockDataRequester(blockDataRequesterArgs)

	mbSelectionSession, _ := NewMiniBlocksSelectionSession(
		boostrapComponents.ShardCoordinator().SelfId(),
		coreComponents.InternalMarshalizer(),
		coreComponents.Hasher(),
	)

	blocksCache := cache.NewHeaderBodyCache(config.HeaderBodyCacheConfig{})
	executionResultsTracker, _ := executionTrack.NewExecutionResultsTracker(disabled.NewDisabledStateAccessesCollector())
	execManager, _ := executionManager.NewExecutionManager(executionManager.ArgsExecutionManager{
		BlocksCache:             blocksCache,
		ExecutionResultsTracker: executionResultsTracker,
		BlockChain:              dataComponents.BlockChain,
		Headers:                 dataComponents.Datapool().Headers(),
		PostProcessTransactions: dataComponents.DataPool.PostProcessTransactions(),
		ExecutedMiniBlocks:      dataComponents.DataPool.ExecutedMiniBlocks(),
		StorageService:          dataComponents.StorageService(),
		Marshaller:              coreComponents.InternalMarshalizer(),
		ShardCoordinator:        boostrapComponents.ShardCoordinator(),
	})
	execResultsVerifier, _ := NewExecutionResultsVerifier(dataComponents.BlockChain, execManager)
	inclusionEstimator, _ := estimator.NewExecutionResultInclusionEstimator(
		config.ExecutionResultInclusionEstimatorConfig{
			SafetyMargin:       110,
			MaxResultsPerBlock: 20,
		},
		coreComponents.RoundHandler(),
		&testscommon.ExecResSizeComputationStub{},
	)

	missingDataArgs := missingData.ResolverArgs{
		HeadersPool:         dataComponents.DataPool.Headers(),
		ProofsPool:          dataComponents.DataPool.Proofs(),
		RequestHandler:      &testscommon.RequestHandlerStub{},
		BlockDataRequester:  proposalBlockDataRequester,
		EnableEpochsHandler: coreComponents.EnableEpochsHandler(),
	}
	missingDataResolver, _ := missingData.NewMissingDataResolver(missingDataArgs)

	blockTracker := mock.NewBlockTrackerMock(shardCoordinator, genesisBlocks)
	headersForBlockComponent, _ := headerForBlock.NewHeadersForBlock(headerForBlock.ArgHeadersForBlock{
		DataPool:              dataComponents.DataPool,
		RequestHandler:        &testscommon.RequestHandlerStub{},
		EnableEpochsHandler:   coreComponents.EnableEpochsHandler(),
		ShardCoordinator:      boostrapComponents.ShardCoordinator(),
		BlockTracker:          blockTracker,
		TxCoordinator:         &testscommon.TransactionCoordinatorMock{},
		RoundHandler:          coreComponents.RoundHandler(),
		ProcessConfigsHandler: testscommon.GetProcessConfigsHandlerWithExtraDelayForRequestBlockInfo(100 * time.Millisecond),
		GenesisNonce:          0,
	})

	argsGasConsumption := ArgsGasConsumption{
		EconomicsFee:                      &economicsmocks.EconomicsHandlerMock{},
		ShardCoordinator:                  boostrapComponents.ShardCoordinator(),
		GasHandler:                        &mock.GasHandlerMock{},
		BlockCapacityOverestimationFactor: 200,
		PercentDecreaseLimitsStep:         10,
		BlockSizeComputation:              &testscommon.BlockSizeComputationStub{},
		BlockTracker:                      &mock.BlockTrackerMock{},
	}
	gasComputation, _ := NewGasConsumption(argsGasConsumption)

	arguments := ArgShardProcessor{
		ArgBaseProcessor: ArgBaseProcessor{
			CoreComponents:       coreComponents,
			DataComponents:       dataComponents,
			BootstrapComponents:  boostrapComponents,
			StatusComponents:     statusComponents,
			StatusCoreComponents: statusCoreComponents,
			AccountsDB:           accountsDb,
			AccountsProposal:     &stateMock.AccountsStub{},
			ForkDetector:         &mock.ForkDetectorMock{},
			NodesCoordinator:     nodesCoordinator,
			FeeHandler:           &mock.FeeAccumulatorStub{},
			RequestHandler:       &testscommon.RequestHandlerStub{},
			BlockChainHook:       &testscommon.BlockChainHookStub{},
			TxCoordinator:        &testscommon.TransactionCoordinatorMock{},
			EpochStartTrigger:    &mock.EpochStartTriggerStub{},
			HeaderValidator:      hdrValidator,
			BootStorer: &mock.BoostrapStorerMock{
				PutCalled: func(round int64, bootData bootstrapStorage.BootstrapData) error {
					return nil
				},
			},
			BlockTracker:                       blockTracker,
			MiniBlockTracker:                   &testscommon.MiniBlockTrackerStub{},
			BlockSizeThrottler:                 &mock.BlockSizeThrottlerStub{},
			Version:                            "softwareVersion",
			HistoryRepository:                  &dblookupext.HistoryRepositoryStub{},
			GasHandler:                         &mock.GasHandlerMock{},
			OutportDataProvider:                &outport.OutportDataProviderStub{},
			ScheduledTxsExecutionHandler:       &testscommon.ScheduledTxsExecutionStub{},
			ProcessedMiniBlocksTracker:         &testscommon.ProcessedMiniBlocksTrackerStub{},
			ReceiptsRepository:                 &testscommon.ReceiptsRepositoryStub{},
			BlockProcessingCutoffHandler:       &testscommon.BlockProcessingCutoffStub{},
			ManagedPeersHolder:                 &testscommon.ManagedPeersHolderStub{},
			SentSignaturesTracker:              &testscommon.SentSignatureTrackerStub{},
			StateAccessesCollector:             disabled.NewDisabledStateAccessesCollector(),
			HeadersForBlock:                    headersForBlockComponent,
			MiniBlocksSelectionSession:         mbSelectionSession,
			ExecutionResultsVerifier:           execResultsVerifier,
			MissingDataResolver:                missingDataResolver,
			ExecutionResultsInclusionEstimator: inclusionEstimator,
			GasComputation:                     gasComputation,
			ExecutionManager:                   execManager,
			TxExecutionOrderHandler:            &commonMocks.TxExecutionOrderHandlerStub{},
			AOTSelector:                        aotSelection.NewDisabledAOTSelector(),
		},
	}
	shardProc, err := NewShardProcessor(arguments)
	if err != nil {
		return nil, err
	}

	argsHeaderExecutor := asyncExecution.ArgsHeadersExecutor{
		BlocksCache:           blocksCache,
		ExecutionTracker:      executionResultsTracker,
		BlockProcessor:        shardProc,
		BlockChain:            dataComponents.BlockChain,
		ProcessConfigsHandler: &testscommon.ProcessConfigsHandlerStub{},
	}
	headersExecutor, err := asyncExecution.NewHeadersExecutor(argsHeaderExecutor)
	if err != nil {
		return nil, err
	}
	err = execManager.SetHeadersExecutor(headersExecutor)
	if err != nil {
		return nil, err
	}

	return shardProc, nil
}

// GetDataPool -
func (mp *metaProcessor) GetDataPool() dataRetriever.PoolsHolder {
	return mp.dataPool
}

// AddHdrHashToRequestedList -
func (mp *metaProcessor) AddHdrHashToRequestedList(hdr data.HeaderHandler, hdrHash []byte) {
	mp.hdrsForCurrBlock.AddHeaderUsedInBlock(string(hdrHash), hdr)
}

// IsHdrMissing -
func (mp *metaProcessor) IsHdrMissing(hdrHash []byte) bool {
	hdrInfoValue, ok := mp.hdrsForCurrBlock.GetHeaderInfo(string(hdrHash))
	if !ok {
		return true
	}

	return check.IfNil(hdrInfoValue.GetHeader())
}

// CreateShardInfo -
func (mp *metaProcessor) CreateShardInfo(metaHeader data.MetaHeaderHandler) ([]data.ShardDataHandler, error) {
	return mp.createShardInfo(metaHeader)
}

// SaveMetricCrossCheckBlockHeight -
func (mp *metaProcessor) SaveMetricCrossCheckBlockHeight() {
	mp.saveMetricCrossCheckBlockHeight()
}

// NotarizedHdrs -
func (bp *baseProcessor) NotarizedHdrs() map[uint32][]data.HeaderHandler {
	lastCrossNotarizedHeaders := make(map[uint32][]data.HeaderHandler)
	for shardID := uint32(0); shardID < bp.shardCoordinator.NumberOfShards(); shardID++ {
		lastCrossNotarizedHeaderForShard := bp.LastNotarizedHdrForShard(shardID)
		if !check.IfNil(lastCrossNotarizedHeaderForShard) {
			lastCrossNotarizedHeaders[shardID] = append(lastCrossNotarizedHeaders[shardID], lastCrossNotarizedHeaderForShard)
		}
	}

	lastCrossNotarizedHeaderForShard := bp.LastNotarizedHdrForShard(core.MetachainShardId)
	if !check.IfNil(lastCrossNotarizedHeaderForShard) {
		lastCrossNotarizedHeaders[core.MetachainShardId] = append(lastCrossNotarizedHeaders[core.MetachainShardId], lastCrossNotarizedHeaderForShard)
	}

	return lastCrossNotarizedHeaders
}

// LastNotarizedHdrForShard -
func (bp *baseProcessor) LastNotarizedHdrForShard(shardID uint32) data.HeaderHandler {
	lastCrossNotarizedHeaderForShard, _, _ := bp.blockTracker.GetLastCrossNotarizedHeader(shardID)
	if check.IfNil(lastCrossNotarizedHeaderForShard) {
		return nil
	}

	return lastCrossNotarizedHeaderForShard
}

// SetMarshalizer -
func (bp *baseProcessor) SetMarshalizer(marshal marshal.Marshalizer) {
	bp.marshalizer = marshal
}

// SetHasher -
func (bp *baseProcessor) SetHasher(hasher hashing.Hasher) {
	bp.hasher = hasher
}

// SetHeaderValidator -
func (bp *baseProcessor) SetHeaderValidator(validator process.HeaderConstructionValidator) {
	bp.headerValidator = validator
}

// RequestHeadersIfMissing -
func (bp *baseProcessor) RequestHeadersIfMissing(sortedHdrs []data.HeaderHandler, shardId uint32) error {
	return bp.requestHeadersIfMissing(sortedHdrs, shardId)
}

// SetShardBlockFinality -
func (mp *metaProcessor) SetShardBlockFinality(val uint32) {
	mp.shardBlockFinality = val
}

// SaveLastNotarizedHeader -
func (mp *metaProcessor) SaveLastNotarizedHeader(header data.MetaHeaderHandler) error {
	return mp.saveLastNotarizedHeader(header)
}

// CheckShardHeadersValidity -
func (mp *metaProcessor) CheckShardHeadersValidity(header *block.MetaBlock) (map[uint32]data.HeaderHandler, error) {
	return mp.checkShardHeadersValidity(header)
}

// CheckShardHeadersFinality -
func (mp *metaProcessor) CheckShardHeadersFinality(highestNonceHdrs map[uint32]data.HeaderHandler) error {
	return mp.checkShardHeadersFinality(highestNonceHdrs)
}

// CheckHeaderBodyCorrelation -
func (mp *metaProcessor) CheckHeaderBodyCorrelation(hdr data.HeaderHandler, body *block.Body) error {
	return mp.checkHeaderBodyCorrelation(hdr.GetMiniBlockHeaderHandlers(), body, hdr.GetShardID(), hdr.GetEpoch(), false)
}

// IsHdrConstructionValid -
func (bp *baseProcessor) IsHdrConstructionValid(currHdr, prevHdr data.HeaderHandler) error {
	return bp.headerValidator.IsHeaderConstructionValid(currHdr, prevHdr)
}

// UpdateShardsHeadersNonce -
func (mp *metaProcessor) UpdateShardsHeadersNonce(key uint32, value uint64) {
	mp.updateShardHeadersNonce(key, value)
}

// GetShardsHeadersNonce -
func (mp *metaProcessor) GetShardsHeadersNonce() *sync.Map {
	return mp.shardsHeadersNonce
}

// SaveLastNotarizedHeader -
func (sp *shardProcessor) SaveLastNotarizedHeader(shardId uint32, processedHdrs []data.HeaderHandler) error {
	return sp.saveLastNotarizedHeader(shardId, processedHdrs)
}

// CheckHeaderBodyCorrelation -
func (sp *shardProcessor) CheckHeaderBodyCorrelation(hdr data.HeaderHandler, body *block.Body) error {
	return sp.checkHeaderBodyCorrelation(hdr.GetMiniBlockHeaderHandlers(), body, hdr.GetShardID(), hdr.GetEpoch(), false)
}

// CheckAndRequestIfMetaHeadersMissing -
func (sp *shardProcessor) CheckAndRequestIfMetaHeadersMissing() {
	sp.checkAndRequestIfMetaHeadersMissing()
}

// GetHashAndHdrStruct -
func (sp *shardProcessor) GetHashAndHdrStruct(header data.HeaderHandler, hash []byte) *hashAndHdr {
	return &hashAndHdr{header, hash}
}

// SetHdrForCurrentBlock -
func (bp *baseProcessor) SetHdrForCurrentBlock(headerHash []byte, headerHandler data.HeaderHandler, usedInBlock bool) {
	if usedInBlock {
		bp.hdrsForCurrBlock.AddHeaderUsedInBlock(string(headerHash), headerHandler)
		return
	}
	bp.hdrsForCurrBlock.AddHeaderNotUsedInBlock(string(headerHash), headerHandler)
}

// CheckMetaHeadersValidityAndFinality -
func (sp *shardProcessor) CheckMetaHeadersValidityAndFinality(header data.ShardHeaderHandler) error {
	return sp.checkMetaHeadersValidityAndFinality(header)
}

// CheckMetaBlockHashesOrder -
func (sp *shardProcessor) CheckMetaBlockHashesOrder(header data.ShardHeaderHandler) error {
	return sp.checkMetaBlockHashesOrder(header)
}

// CheckMetaBlockHashesBasicValidity -
func CheckMetaBlockHashesBasicValidity(header data.ShardHeaderHandler) error {
	return checkMetaBlockHashesBasicValidity(header)
}

// VerifyCrossShardMiniBlockDstMe -
func (sp *shardProcessor) VerifyCrossShardMiniBlockDstMe(header data.ShardHeaderHandler) error {
	return sp.verifyCrossShardMiniBlockDstMe(header)
}

// CheckReferencedMetaBlocksFullyConsumed -
func (sp *shardProcessor) CheckReferencedMetaBlocksFullyConsumed(header data.ShardHeaderHandler) error {
	return sp.checkReferencedMetaBlocksFullyConsumed(header)
}

// CreateAndProcessMiniBlocksDstMe -
func (sp *shardProcessor) CreateAndProcessMiniBlocksDstMe(
	haveTime func() bool,
) (block.MiniBlockSlice, uint32, uint32, error) {
	createAndProcessInfo, err := sp.createAndProcessMiniBlocksDstMe(haveTime, true, process.GasProcessingPolicy{}, math.MaxUint32)
	if err != nil {
		return nil, 0, 0, err
	}

	return createAndProcessInfo.miniBlocks, createAndProcessInfo.numHdrsAdded, createAndProcessInfo.numTxsAdded, err
}

// CreateAndProcessMiniBlocksDstMeForEpoch runs destination-me processing for a candidate epoch.
func (sp *shardProcessor) CreateAndProcessMiniBlocksDstMeForEpoch(
	haveTime func() bool,
	candidateShardEpoch uint32,
) (block.MiniBlockSlice, uint32, uint32, error) {
	createAndProcessInfo, err := sp.createAndProcessMiniBlocksDstMe(haveTime, true, process.GasProcessingPolicy{}, candidateShardEpoch)
	if err != nil {
		return nil, 0, 0, err
	}

	return createAndProcessInfo.miniBlocks, createAndProcessInfo.numHdrsAdded, createAndProcessInfo.numTxsAdded, nil
}

// CreateMbsAndProcessCrossShardTransactionsDstMe -
func (sp *shardProcessor) CreateMbsAndProcessCrossShardTransactionsDstMe(
	header data.HeaderHandler,
	allowLegacyWork bool,
) (bool, error) {
	return sp.createMbsAndProcessCrossShardTransactionsDstMe(&createAndProcessMiniBlocksDestMeInfo{
		currMetaHdr:                   header,
		currProcessedMiniBlocksInfo:   make(map[string]*processedMb.ProcessedMiniBlockInfo),
		allProcessedMiniBlocksInfo:    make(map[string]*processedMb.ProcessedMiniBlockInfo),
		haveTime:                      func() bool { return true },
		haveAdditionalTime:            func() bool { return false },
		allowScheduledMode:            allowLegacyWork,
		allowStartingPartialExecution: allowLegacyWork,
	})
}

// DisplayLogInfo -
func (sp *shardProcessor) DisplayLogInfo(
	header data.HeaderHandler,
	body *block.Body,
	headerHash []byte,
	numShards uint32,
	selfId uint32,
	dataPool dataRetriever.PoolsHolder,
	blockTracker process.BlockTracker,
) {
	sp.txCounter.displayLogInfo(header, body, headerHash, numShards, selfId, dataPool, blockTracker)
}

// GetHighestHdrForOwnShardFromMetachain -
func (sp *shardProcessor) GetHighestHdrForOwnShardFromMetachain(processedHdrs []data.HeaderHandler) ([]data.HeaderHandler, [][]byte, error) {
	return sp.getHighestHdrForOwnShardFromMetachain(processedHdrs)
}

// RestoreMetaBlockIntoPool -
func (sp *shardProcessor) RestoreMetaBlockIntoPool(
	miniBlockHashes map[string]uint32,
	metaBlockHashes [][]byte,
	headerHandler data.HeaderHandler,
) error {
	return sp.restoreMetaBlockIntoPool(headerHandler, miniBlockHashes, metaBlockHashes)
}

// GetAllMiniBlockDstMeFromMeta -
func (sp *shardProcessor) GetAllMiniBlockDstMeFromMeta(
	header data.ShardHeaderHandler,
) (map[string][]byte, error) {
	return sp.getAllMiniBlockDstMeFromMeta(header)
}

// CreateBlockStarted -
func (bp *baseProcessor) CreateBlockStarted() error {
	return bp.createBlockStarted()
}

// SaveBody -
func (bp *baseProcessor) SaveBody(body *block.Body, header data.HeaderHandler, headerHash []byte) {
	bp.saveBody(body, header, headerHash)
}

// AddProcessedCrossMiniBlocksFromHeader -
func (sp *shardProcessor) AddProcessedCrossMiniBlocksFromHeader(header data.HeaderHandler) error {
	return sp.addProcessedCrossMiniBlocksFromHeader(header)
}

// VerifyCrossShardMiniBlockDstMe -
func (mp *metaProcessor) VerifyCrossShardMiniBlockDstMe(header *block.MetaBlock) error {
	return mp.verifyCrossShardMiniBlockDstMe(header)
}

// ApplyBodyToHeader -
func (mp *metaProcessor) ApplyBodyToHeader(metaHdr data.MetaHeaderHandler, body *block.Body) (data.BodyHandler, error) {
	return mp.applyBodyToHeader(metaHdr, body)
}

// ApplyBodyToHeader -
func (sp *shardProcessor) ApplyBodyToHeader(shardHdr data.ShardHeaderHandler, body *block.Body, processedMiniBlocksDestMeInfo map[string]*processedMb.ProcessedMiniBlockInfo) (*block.Body, error) {
	return sp.applyBodyToHeader(shardHdr, body, processedMiniBlocksDestMeInfo)
}

// CreateBlockBody -
func (mp *metaProcessor) CreateBlockBody(metaBlock data.HeaderHandler, haveTime func() bool) (data.BodyHandler, error) {
	return mp.createBlockBody(metaBlock, haveTime)
}

// CreateBlockBody -
func (sp *shardProcessor) CreateBlockBody(shardHdr data.HeaderHandler, haveTime func() bool) (data.BodyHandler, map[string]*processedMb.ProcessedMiniBlockInfo, error) {
	return sp.createBlockBody(shardHdr, haveTime)
}

// CheckEpochCorrectnessCrossChain -
func (sp *shardProcessor) CheckEpochCorrectnessCrossChain() error {
	return sp.checkEpochCorrectnessCrossChain()
}

// CheckEpochCorrectness -
func (sp *shardProcessor) CheckEpochCorrectness(header *block.Header) error {
	return sp.checkEpochCorrectness(header)
}

// CheckConsecutiveShardEpochForProposal exports the proposal guard for tests.
func (sp *shardProcessor) CheckConsecutiveShardEpochForProposal(header data.ShardHeaderHandler) error {
	return sp.checkConsecutiveShardEpochForProposal(header)
}

// GetBootstrapHeadersInfo -
func (sp *shardProcessor) GetBootstrapHeadersInfo(
	selfNotarizedHeaders []data.HeaderHandler,
	selfNotarizedHeadersHashes [][]byte,
) []bootstrapStorage.BootstrapHeaderInfo {
	return sp.getBootstrapHeadersInfo(selfNotarizedHeaders, selfNotarizedHeadersHashes)
}

// RequestMetaHeadersIfNeeded -
func (sp *shardProcessor) RequestMetaHeadersIfNeeded(hdrsAdded uint32, lastMetaHdr data.HeaderHandler) {
	sp.requestMetaHeadersIfNeeded(hdrsAdded, lastMetaHdr)
}

// RequestShardHeadersIfNeeded -
func (mp *metaProcessor) RequestShardHeadersIfNeeded(hdrsAddedForShard map[uint32]uint32, lastShardHdr map[uint32]data.HeaderHandler) {
	mp.requestShardHeadersIfNeeded(hdrsAddedForShard, lastShardHdr)
}

// AddHeaderIntoTrackerPool -
func (bp *baseProcessor) AddHeaderIntoTrackerPool(nonce uint64, shardID uint32) {
	bp.addHeaderIntoTrackerPool(nonce, shardID)
}

// UpdateState -
func (bp *baseProcessor) UpdateState(
	finalHeader data.HeaderHandler,
	rootHash []byte,
	prevRootHash []byte,
	accounts state.AccountsAdapter,
) {
	bp.updateStateStorage(finalHeader.GetNonce(), rootHash, prevRootHash, accounts)
}

// UpdateState -
func (mp *metaProcessor) UpdateState(metaBlock data.MetaHeaderHandler, metaBlockHash []byte) {
	mp.updateState(metaBlock, metaBlockHash, metaBlock, metaBlockHash)
}

// SignalNewlyFinalBlocks -
func (mp *metaProcessor) SignalNewlyFinalBlocks(metaBlock data.MetaHeaderHandler, metaBlockHash []byte) {
	mp.signalNewlyFinalBlocks(metaBlock, metaBlockHash)
}

// SetLastSignaledFinalNonce -
func (mp *metaProcessor) SetLastSignaledFinalNonce(nonce uint64) {
	mp.lastSignaledFinalNonce = nonce
}

// GetLastSignaledFinalNonce -
func (mp *metaProcessor) GetLastSignaledFinalNonce() uint64 {
	return mp.lastSignaledFinalNonce
}

// CheckScheduledData -
func (bp *baseProcessor) CheckScheduledData(headerHandler data.HeaderHandler) error {
	return bp.checkScheduledData(headerHandler)
}

// GasAndFeesDelta -
func GasAndFeesDelta(initialGasAndFees, finalGasAndFees scheduled.GasAndFees) scheduled.GasAndFees {
	return gasAndFeesDelta(initialGasAndFees, finalGasAndFees)
}

// RequestEpochStartInfo -
func (sp *shardProcessor) RequestEpochStartInfo(header data.ShardHeaderHandler, haveTime func() time.Duration) error {
	return sp.requestEpochStartInfo(header, haveTime)
}

// ProcessEpochStartMetaBlock -
func (mp *metaProcessor) ProcessEpochStartMetaBlock(
	header *block.MetaBlock,
	body *block.Body,
) error {
	return mp.processEpochStartMetaBlock(header, body)
}

// UpdateEpochStartHeader -
func (mp *metaProcessor) UpdateEpochStartHeader(metaHdr *block.MetaBlock) error {
	return mp.updateEpochStartHeader(metaHdr)
}

// CreateEpochStartBody -
func (mp *metaProcessor) CreateEpochStartBody(metaBlock *block.MetaBlock) (data.BodyHandler, error) {
	return mp.createEpochStartBody(metaBlock)
}

// GetIndexOfFirstMiniBlockToBeExecuted -
func (bp *baseProcessor) GetIndexOfFirstMiniBlockToBeExecuted(header data.HeaderHandler) (int, error) {
	return bp.getIndexOfFirstMiniBlockToBeExecuted(header)
}

// GetFinalMiniBlocks -
func (bp *baseProcessor) GetFinalMiniBlocks(headerHash []byte, header data.HeaderHandler, body *block.Body) (*block.Body, map[string]block.MiniBlockSlice, error) {
	return bp.getFinalMiniBlocks(headerHash, header, body)
}

// GetScheduledMiniBlocksFromMe -
func GetScheduledMiniBlocksFromMe(headerHandler data.HeaderHandler, bodyHandler data.BodyHandler) (block.MiniBlockSlice, error) {
	return getScheduledMiniBlocksFromMe(headerHandler, bodyHandler)
}

// CheckScheduledMiniBlocksValidity -
func (bp *baseProcessor) CheckScheduledMiniBlocksValidity(headerHandler data.HeaderHandler) error {
	return bp.checkScheduledMiniBlocksValidity(headerHandler)
}

// SetMiniBlockHeaderReservedField -
func (bp *baseProcessor) SetMiniBlockHeaderReservedField(
	miniBlock *block.MiniBlock,
	miniBlockHeaderHandler data.MiniBlockHeaderHandler,
	processedMiniBlocksDestMeInfo map[string]*processedMb.ProcessedMiniBlockInfo,
) error {
	return bp.setMiniBlockHeaderReservedField(miniBlock, miniBlockHeaderHandler, processedMiniBlocksDestMeInfo)
}

// GetFinalMiniBlockHeaders -
func (mp *metaProcessor) GetFinalMiniBlockHeaders(miniBlockHeaderHandlers []data.MiniBlockHeaderHandler) []data.MiniBlockHeaderHandler {
	return mp.getFinalMiniBlockHeaders(miniBlockHeaderHandlers)
}

// CheckProcessorNilParameters -
func CheckProcessorNilParameters(arguments ArgBaseProcessor) error {
	return checkProcessorParameters(arguments)
}

// SetIndexOfFirstTxProcessed -
func (bp *baseProcessor) SetIndexOfFirstTxProcessed(miniBlockHeaderHandler data.MiniBlockHeaderHandler) error {
	return bp.setIndexOfFirstTxProcessed(miniBlockHeaderHandler)
}

// SetIndexOfLastTxProcessed -
func (bp *baseProcessor) SetIndexOfLastTxProcessed(
	miniBlockHeaderHandler data.MiniBlockHeaderHandler,
	processedMiniBlocksDestMeInfo map[string]*processedMb.ProcessedMiniBlockInfo,
) error {
	return bp.setIndexOfLastTxProcessed(miniBlockHeaderHandler, processedMiniBlocksDestMeInfo)
}

// GetProcessedMiniBlocksTracker -
func (bp *baseProcessor) GetProcessedMiniBlocksTracker() process.ProcessedMiniBlocksTracker {
	return bp.processedMiniBlocksTracker
}

// SetProcessingTypeAndConstructionStateForScheduledMb -
func (bp *baseProcessor) SetProcessingTypeAndConstructionStateForScheduledMb(
	miniBlockHeaderHandler data.MiniBlockHeaderHandler,
	processedMiniBlocksDestMeInfo map[string]*processedMb.ProcessedMiniBlockInfo,
) error {
	return bp.setProcessingTypeAndConstructionStateForScheduledMb(miniBlockHeaderHandler, processedMiniBlocksDestMeInfo)
}

// SetProcessingTypeAndConstructionStateForNormalMb -
func (bp *baseProcessor) SetProcessingTypeAndConstructionStateForNormalMb(
	miniBlockHeaderHandler data.MiniBlockHeaderHandler,
	processedMiniBlocksDestMeInfo map[string]*processedMb.ProcessedMiniBlockInfo,
) error {
	return bp.setProcessingTypeAndConstructionStateForNormalMb(miniBlockHeaderHandler, processedMiniBlocksDestMeInfo)
}

// RollBackProcessedMiniBlockInfo -
func (sp *shardProcessor) RollBackProcessedMiniBlockInfo(miniBlockHeader data.MiniBlockHeaderHandler, miniBlockHash []byte) {
	sp.rollBackProcessedMiniBlockInfo(miniBlockHeader, miniBlockHash)
}

// SetProcessedMiniBlocksInfo -
func (sp *shardProcessor) SetProcessedMiniBlocksInfo(miniBlockHashes [][]byte, metaBlockHash string, metaBlock *block.MetaBlock) {
	sp.setProcessedMiniBlocksInfo(miniBlockHashes, metaBlockHash, metaBlock)
}

// GetIndexOfLastTxProcessedInMiniBlock -
func (sp *shardProcessor) GetIndexOfLastTxProcessedInMiniBlock(miniBlockHash []byte, metaBlock *block.MetaBlock) int32 {
	return getIndexOfLastTxProcessedInMiniBlock(miniBlockHash, metaBlock)
}

// RollBackProcessedMiniBlocksInfo -
func (sp *shardProcessor) RollBackProcessedMiniBlocksInfo(headerHandler data.HeaderHandler, mapMiniBlockHashes map[string]uint32) {
	sp.rollBackProcessedMiniBlocksInfo(headerHandler, mapMiniBlockHashes)
}

// CheckConstructionStateProcessingTypeAndIndexesCorrectness -
func CheckConstructionStateProcessingTypeAndIndexesCorrectness(mbh data.MiniBlockHeaderHandler, miniBlock *block.MiniBlock, blockShardID uint32) error {
	return checkConstructionStateProcessingTypeAndIndexesCorrectness(mbh, miniBlock, blockShardID)
}

// GetAllMarshalledTxs -
func (mp *metaProcessor) GetAllMarshalledTxs(body *block.Body) map[string][][]byte {
	return mp.getAllMarshalledTxs(body)
}

// SetNonceOfFirstCommittedBlock -
func (bp *baseProcessor) SetNonceOfFirstCommittedBlock(nonce uint64) {
	bp.setNonceOfFirstCommittedBlock(nonce)
}

// CheckSentSignaturesAtCommitTime -
func (bp *baseProcessor) CheckSentSignaturesAtCommitTime(header data.HeaderHandler) error {
	return bp.checkSentSignaturesAtCommitTime(header)
}

// GetHdrForBlock -
func (mp *metaProcessor) GetHdrForBlock() HeadersForBlock {
	return mp.hdrsForCurrBlock
}

// GetHdrForBlock -
func (sp *shardProcessor) GetHdrForBlock() HeadersForBlock {
	return sp.hdrsForCurrBlock
}

// PendingMiniBlocksAfterSelection -
type PendingMiniBlocksAfterSelection = pendingBlocksAfterSelection

// NewPendingMiniBlocksAfterSelection -
func NewPendingMiniBlocksAfterSelection(
	headerHash []byte,
	header data.HeaderHandler,
	pendingMiniBlocks map[string]*block.MiniBlock,
) *PendingMiniBlocksAfterSelection {
	return &pendingBlocksAfterSelection{
		headerHash:        headerHash,
		header:            header,
		pendingMiniBlocks: pendingMiniBlocks,
	}
}

// AppendPendingMiniBlocksAfterSelectingOutgoingTransactions -
func (sp *shardProcessor) AppendPendingMiniBlocksAfterSelectingOutgoingTransactions(
	pendingBlocksLeft []*PendingMiniBlocksAfterSelection,
	pendingIncomingMiniBlocksAdded []data.MiniBlockHeaderHandler,
) error {
	return sp.appendPendingMiniBlocksAfterSelectingOutgoingTransactions(pendingBlocksLeft, pendingIncomingMiniBlocksAdded)
}

// GetHeaderHash -
func (p *PendingMiniBlocksAfterSelection) GetHeaderHash() []byte {
	return p.headerHash
}

// GetHeader -
func (p *PendingMiniBlocksAfterSelection) GetHeader() data.HeaderHandler {
	return p.header
}

// GetMiniBlocksAndHashes -
func (p *PendingMiniBlocksAfterSelection) GetMiniBlocksAndHashes() map[string]*block.MiniBlock {
	return p.pendingMiniBlocks
}

// SelectIncomingMiniBlocks -
func (sp *shardProcessor) SelectIncomingMiniBlocks(
	lastCrossNotarizedMetaHdr data.HeaderHandler,
	orderedMetaBlocks []data.HeaderHandler,
	orderedMetaBlocksHashes [][]byte,
	haveTime func() bool,
) ([]*PendingMiniBlocksAfterSelection, error) {
	return sp.selectIncomingMiniBlocks(lastCrossNotarizedMetaHdr, orderedMetaBlocks, orderedMetaBlocksHashes, haveTime, math.MaxUint32)
}

// SelectIncomingMiniBlocksForEpoch selects incoming miniblocks for a candidate epoch.
func (sp *shardProcessor) SelectIncomingMiniBlocksForEpoch(
	lastCrossNotarizedMetaHdr data.HeaderHandler,
	orderedMetaBlocks []data.HeaderHandler,
	orderedMetaBlocksHashes [][]byte,
	haveTime func() bool,
	candidateShardEpoch uint32,
) ([]*PendingMiniBlocksAfterSelection, error) {
	return sp.selectIncomingMiniBlocks(lastCrossNotarizedMetaHdr, orderedMetaBlocks, orderedMetaBlocksHashes, haveTime, candidateShardEpoch)
}

// DisplayHeader -
func DisplayHeader(
	headerHandler data.HeaderHandler,
	headerProof data.HeaderProofHandler,
) []*display.LineData {
	return displayHeader(headerHandler, headerProof)
}

// VerifyShardDataAgainstHeaders -
func (mp *metaProcessor) VerifyShardDataAgainstHeaders(metaHdr *block.MetaBlock) error {
	return mp.verifyShardDataAgainstHeaders(metaHdr)
}

// IndexBlock -
func (mp *metaProcessor) IndexBlock(
	metaBlock data.HeaderHandler,
	headerHash []byte,
	body data.BodyHandler,
	lastMetaBlock data.HeaderHandler,
) {
	mp.indexBlock(metaBlock, headerHash, body, lastMetaBlock, nil, nil)
}

// BuildShardDataFromHeader -
func (mp *metaProcessor) BuildShardDataFromHeader(shardHdr data.ShardHeaderHandler, headerHash []byte) block.ShardData {
	return mp.buildShardDataFromHeader(shardHdr, headerHash)
}

// CreateBaseProcessorWithMockedTracker -
func CreateBaseProcessorWithMockedTracker(tracker process.BlockTracker) *baseProcessor {
	return &baseProcessor{
		blockTracker: tracker,
	}
}

// SetGasComputation
func (bp *baseProcessor) SetGasComputation(instance process.GasComputation) {
	bp.gasComputation = instance
}

// SetBlockChain -
func (bp *baseProcessor) SetBlockChain(chain data.ChainHandler) {
	bp.blockChain = chain
}

// UpdateGasConsumptionLimitsForProposal -
func (bp *baseProcessor) UpdateGasConsumptionLimitsForProposal() error {
	return bp.updateGasConsumptionLimitsForProposal()
}

// UpdateGasConsumptionLimitsIfNeeded -
func (bp *baseProcessor) UpdateGasConsumptionLimitsIfNeeded() {
	bp.updateGasConsumptionLimitsIfNeeded()
}

// ComputeOwnShardStuckIfNeeded -
func (bp *baseProcessor) ComputeOwnShardStuckIfNeeded(header data.HeaderHandler) error {
	return bp.computeOwnShardStuckIfNeeded(header)
}

// SetMiniBlockSelectionSession -
func (bp *baseProcessor) SetMiniBlockSelectionSession(session MiniBlocksSelectionSession) {
	bp.miniBlocksSelectionSession = session
}

// CheckHeaderBodyCorrelationProposal -
func (bp *baseProcessor) CheckHeaderBodyCorrelationProposal(miniBlockHeaders []data.MiniBlockHeaderHandler, body *block.Body, headerShardID uint32, headerEpoch uint32) error {
	return bp.checkHeaderBodyCorrelation(miniBlockHeaders, body, headerShardID, headerEpoch, true)
}

// CheckProposalMiniBlocksConsistency -
func CheckProposalMiniBlocksConsistency(miniBlockHeaders []data.MiniBlockHeaderHandler, miniBlocks block.MiniBlockSlice, blockShardID uint32) error {
	return checkProposalMiniBlocksConsistency(miniBlockHeaders, miniBlocks, blockShardID)
}

// CheckLegacyPredecessorReadyForV3 -
func (bp *baseProcessor) CheckLegacyPredecessorReadyForV3(header data.HeaderHandler) error {
	return bp.checkLegacyPredecessorReadyForV3(header)
}

// CheckSupernovaDrainRules -
func (bp *baseProcessor) CheckSupernovaDrainRules(header data.HeaderHandler) error {
	return bp.checkSupernovaDrainRules(header)
}

// GetFinalMiniBlocksFromExecutionResults -
func (bp *baseProcessor) GetFinalMiniBlocksFromExecutionResults(
	header data.HeaderHandler,
) (*block.Body, map[string]block.MiniBlockSlice, error) {
	return bp.getFinalMiniBlocksFromExecutionResults(header)
}

// GetFinalBlockNonce -
func (bp *baseProcessor) GetFinalBlockNonce(headerHandler data.HeaderHandler) uint64 {
	return bp.getFinalBlockNonce(headerHandler)
}

// RequestProofIfNeeded -
func (bp *baseProcessor) RequestProofIfNeeded(
	nonce uint64,
	shardID uint32,
	epoch uint32,
) {
	bp.requestProofIfNeeded(nonce, shardID, epoch)
}

// AddCrossShardMiniBlocksDstMeToMap -
func (sp *shardProcessor) AddCrossShardMiniBlocksDstMeToMap(
	header data.ShardHeaderHandler,
	referencedMetaBlockHash []byte,
	referencedMetaHeaderHandler data.HeaderHandler,
	lastCrossNotarizedHeader data.HeaderHandler,
	miniBlockMetaHashes map[string][]byte,
) error {
	return sp.addCrossShardMiniBlocksDstMeToMap(header, referencedMetaBlockHash, referencedMetaHeaderHandler, lastCrossNotarizedHeader, miniBlockMetaHashes)
}

// CheckInclusionEstimationForExecutionResults -
func (sp *shardProcessor) CheckInclusionEstimationForExecutionResults(header data.HeaderHandler) error {
	return sp.checkInclusionEstimationForExecutionResults(header)
}

// CheckMetaHeadersValidityAndFinalityProposal -
func (sp *shardProcessor) CheckMetaHeadersValidityAndFinalityProposal(header data.ShardHeaderHandler) error {
	return sp.checkMetaHeadersValidityAndFinalityProposal(header)
}

// VerifyGasLimit -
func (sp *shardProcessor) VerifyGasLimit(header data.ShardHeaderHandler, miniBlocks block.MiniBlockSlice, isProposer bool) error {
	return sp.verifyGasLimit(header, miniBlocks, isProposer)
}

// VerifyGasLimit -
func (mp *metaProcessor) VerifyGasLimit(header data.MetaHeaderHandler, miniBlocks block.MiniBlockSlice, isProposer bool) error {
	return mp.verifyGasLimit(header, miniBlocks, isProposer)
}

// SelectOutgoingTransactions -
func (sp *shardProcessor) SelectOutgoingTransactions(nonce uint64, haveTimeForSelection func() bool) ([][]byte, []data.MiniBlockHeaderHandler) {
	return sp.selectOutgoingTransactions(nonce, haveTimeForSelection)
}

// CheckEpochStartInfoAvailableIfNeeded -
func (sp *shardProcessor) CheckEpochStartInfoAvailableIfNeeded(header data.ShardHeaderHandler) error {
	return sp.checkEpochStartInfoAvailableIfNeeded(header)
}

// EnsureEpochStartInfoAvailable -
func (sp *shardProcessor) EnsureEpochStartInfoAvailable(header data.ShardHeaderHandler, haveTime func() time.Duration) error {
	return sp.ensureEpochStartInfoAvailable(header, haveTime)
}

// HeadersPool -
func (sp *shardProcessor) HeadersPool() dataRetriever.HeadersPool {
	return sp.dataPool.Headers()
}

// ProofsPool -
func (sp *shardProcessor) ProofsPool() dataRetriever.ProofsPool {
	return sp.dataPool.Proofs()
}

// DataPool -
func (sp *shardProcessor) DataPool() dataRetriever.PoolsHolder {
	return sp.dataPool
}

// ShouldEpochStartInfoBeAvailable -
func (sp *shardProcessor) ShouldEpochStartInfoBeAvailable(header data.ShardHeaderHandler) bool {
	return sp.shouldEpochStartInfoBeAvailable(header)
}

// CollectExecutionResults -
func (sp *shardProcessor) CollectExecutionResults(headerHash []byte, header data.HeaderHandler, body *block.Body) (data.BaseExecutionResultHandler, error) {
	return sp.collectExecutionResults(headerHash, header, body)
}

// AddExecutionResultsOnHeader -
func (sp *shardProcessor) AddExecutionResultsOnHeader(shardHeader data.HeaderHandler) error {
	return sp.addExecutionResultsOnHeader(shardHeader)
}

// GetCrossShardIncomingMiniBlocksFromBody -
func (sp *shardProcessor) GetCrossShardIncomingMiniBlocksFromBody(body *block.Body) []*block.MiniBlock {
	return sp.getCrossShardIncomingMiniBlocksFromBody(body)
}

// GetLastExecutionResultHeader -
func (sp *shardProcessor) GetLastExecutionResultHeader(
	currentHeader data.HeaderHandler,
) (data.HeaderHandler, error) {
	return sp.getLastExecutionResultHeader(currentHeader)
}

// HasExecutionResultsForProposedEpochChange -
func (mp *metaProcessor) HasExecutionResultsForProposedEpochChange(headerHandler data.MetaHeaderHandler) (bool, error) {
	return mp.hasExecutionResultsForProposedEpochChange(headerHandler)
}

// CheckEpochCorrectnessV3 -
func (mp *metaProcessor) CheckEpochCorrectnessV3(
	headerHandler data.MetaHeaderHandler,
) error {
	return mp.checkEpochCorrectnessV3(headerHandler)
}

// CheckShardInfoValidity -
func (mp *metaProcessor) CheckShardInfoValidity(
	metaHeaderHandler data.MetaHeaderHandler,
	usedShardHeadersInfo *usedShardHeadersInfo,
) error {
	return mp.checkShardInfoValidity(metaHeaderHandler, usedShardHeadersInfo)
}

// CheckHeadersSequenceCorrectness runs with a permissive contention context: past the window and
// unproofed, preserving the pre-regime behavior for the existing fixtures
func (mp *metaProcessor) CheckHeadersSequenceCorrectness(hdrsForShard []ShardHeaderInfo, lastNotarizedHeaderInfoForShard ShardHeaderInfo) error {
	permissiveCtx := contentionContext{metaRound: math.MaxUint64, isOwnProofed: func() bool { return false }}
	return mp.checkHeadersSequenceCorrectness(hdrsForShard, lastNotarizedHeaderInfoForShard, mp.newProposalAncestryView(), permissiveCtx)
}

// CheckHeadersSequenceCorrectnessWithContention -
func (mp *metaProcessor) CheckHeadersSequenceCorrectnessWithContention(
	hdrsForShard []ShardHeaderInfo,
	lastNotarizedHeaderInfoForShard ShardHeaderInfo,
	metaRound uint64,
	metaProofed bool,
) error {
	contentionCtx := contentionContext{metaRound: metaRound, isOwnProofed: func() bool { return metaProofed }}
	return mp.checkHeadersSequenceCorrectness(hdrsForShard, lastNotarizedHeaderInfoForShard, mp.newProposalAncestryView(), contentionCtx)
}

// CheckShardHeadersValidityAndFinalityProposal -
func (mp *metaProcessor) CheckShardHeadersValidityAndFinalityProposal(
	metaHeaderHandler data.MetaHeaderHandler,
) error {
	return mp.checkShardHeadersValidityAndFinalityProposal(metaHeaderHandler)
}

// SetComputedEpochStartData -
func (mp *metaProcessor) SetComputedEpochStartData(epoch uint32, epochStartData *block.EpochStart) {
	mp.mutEpochStartData.Lock()
	defer mp.mutEpochStartData.Unlock()
	mp.epochStartDataWrapper.Epoch = epoch
	mp.epochStartDataWrapper.EpochStartData = epochStartData
}

// GetComputedEpochStartData -
func (mp *metaProcessor) GetComputedEpochStartData(epoch uint32) (*block.EpochStart, error) {
	return mp.getComputedEpochStartData(epoch)
}

// CheckReferencedMetaAncestryForProposal probes the ancestry gate for all headers sharing one view
func (mp *metaProcessor) CheckReferencedMetaAncestryForProposal(headers []data.HeaderHandler) error {
	view := mp.newProposalAncestryView()
	for _, header := range headers {
		err := mp.checkReferencedMetaAncestry(header, view)
		if err != nil {
			return err
		}
	}

	return nil
}

// GetLastExecutionResultsRootHash -
func (bp *baseProcessor) GetLastExecutedRootHash(
	header data.HeaderHandler,
) []byte {
	return bp.getLastExecutedRootHash(header)
}

// RequestHeadersForShardIfNeeded -
func (bp *baseProcessor) RequestHeadersFromHeaderIfNeeded(
	lastHeader data.HeaderHandler,
) {
	bp.requestHeadersFromHeaderIfNeeded(lastHeader)
}

// CacheIntraShardMiniBlocks -
func (bp *baseProcessor) CacheIntraShardMiniBlocks(headerHash []byte, mbs block.MiniBlockSlice) error {
	return bp.cacheIntraShardMiniBlocks(headerHash, mbs)
}

// GetHaveTimeForProposal -
func GetHaveTimeForProposal(ctx context.Context, startTime time.Time, maxDuration time.Duration) func() time.Duration {
	return getHaveTimeForProposal(ctx, startTime, maxDuration)
}

// GetHaveTimeForExecution -
func GetHaveTimeForExecution(ctx context.Context) func() time.Duration {
	return getHaveTimeForExecution(ctx)
}

// ConstructPartialShardBlockProcessorForTest -
func ConstructPartialShardBlockProcessorForTest(subcomponents map[string]interface{}) (*shardProcessor, error) {
	sp := &shardProcessor{}
	err := factory.ConstructPartialComponentForTest(sp, subcomponents)
	if err != nil {
		return nil, err
	}
	return sp, err
}

// HasProofsForHeaders -
func (mp *metaProcessor) HasProofsForHeaders(headersPerShard map[uint32][]ShardHeaderInfo) bool {
	return mp.hasProofsForHeaders(headersPerShard)
}

// ConstructPartialMetaBlockProcessorForTest -
func ConstructPartialMetaBlockProcessorForTest(subcomponents map[string]interface{}) (*metaProcessor, error) {
	mp := &metaProcessor{}
	err := factory.ConstructPartialComponentForTest(mp, subcomponents)
	if err != nil {
		return nil, err
	}
	return mp, err
}

// SetEpochStartData -
func (mp *metaProcessor) SetEpochStartData(epochStartData *EpochStartDataWrapper) {
	mp.epochStartDataWrapper = epochStartData
}

// GetTxCountExecutionResults -
func GetTxCountExecutionResults(metaHeader data.MetaHeaderHandler) (uint32, error) {
	return getTxCountExecutionResults(metaHeader)
}

// PrepareBlockHeaderInternalMapForValidatorProcessor -
func (mp *metaProcessor) PrepareBlockHeaderInternalMapForValidatorProcessor(metaHeader data.MetaHeaderHandler) {
	mp.prepareBlockHeaderInternalMapForValidatorProcessor(metaHeader)
}

// UpdatePeerState -
func (mp *metaProcessor) UpdatePeerState(
	header data.MetaHeaderHandler,
	cache map[string]data.HeaderHandler,
) ([]byte, error) {
	return mp.updatePeerState(header, cache)
}

// HasStartOfEpochExecutionResults -
func (mp *metaProcessor) HasStartOfEpochExecutionResults(metaHeader data.MetaHeaderHandler) (bool, error) {
	return mp.hasStartOfEpochExecutionResults(metaHeader)
}

// HasRewardOrPeerMiniBlocksFromMeta -
func HasRewardOrPeerMiniBlocksFromMeta(miniBlockHeaders []data.MiniBlockHeaderHandler) bool {
	return hasRewardOrPeerMiniBlocksFromMeta(miniBlockHeaders)
}

// CreateProposalMiniBlocks -
func (mp *metaProcessor) CreateProposalMiniBlocks(round uint64, haveTime func() bool) error {
	return mp.createProposalMiniBlocks(round, haveTime)
}

// SelectIncomingMiniBlocksForProposal -
func (mp *metaProcessor) SelectIncomingMiniBlocksForProposal(
	round uint64,
	haveTime func() bool,
) error {
	return mp.selectIncomingMiniBlocksForProposal(round, haveTime)
}

// SelectIncomingMiniBlocks -
func (mp *metaProcessor) SelectIncomingMiniBlocks(
	lastShardHdrs map[uint32]ShardHeaderInfo,
	orderedHdrs []data.HeaderHandler,
	orderedHdrsHashes [][]byte,
	maxNumHeadersFromSameShard uint32,
	haveTime func() bool,
) (map[uint32]uint32, error) {
	return mp.selectIncomingMiniBlocks(lastShardHdrs, orderedHdrs, orderedHdrsHashes, maxNumHeadersFromSameShard, mp.newProposalAncestryView(), haveTime)
}

// SelectContendedShardHeaders -
func (mp *metaProcessor) SelectContendedShardHeaders(
	round uint64,
	lastShardHdrs map[uint32]ShardHeaderInfo,
	hdrsAddedForShard map[uint32]uint32,
	haveTime func() bool,
) error {
	return mp.selectContendedShardHeaders(round, lastShardHdrs, hdrsAddedForShard, mp.newProposalAncestryView(), haveTime)
}

// VerifyEpochStartData -
func (mp *metaProcessor) VerifyEpochStartData(
	headerHandler data.MetaHeaderHandler,
) bool {
	return mp.verifyEpochStartData(headerHandler)
}

// PrepareEpochStartBodyForTrigger -
func (mp *metaProcessor) PrepareEpochStartBodyForTrigger(header data.MetaHeaderHandler, body *block.Body) (*block.Body, error) {
	return mp.prepareEpochStartBodyForTrigger(header, body)
}

// CommitEpochStart -
func (mp *metaProcessor) CommitEpochStart(header data.MetaHeaderHandler, body *block.Body) error {
	return mp.commitEpochStart(header, body)
}

// RecreateTrieIfNeeded -
func (bp *baseProcessor) RecreateTrieIfNeeded() error {
	return bp.recreateTrieIfNeeded()
}

// ExtractRootHashForCleanup -
func (bp *baseProcessor) ExtractRootHashForCleanup(header data.HeaderHandler) (common.RootHashHolder, error) {
	return bp.extractRootHashForCleanup(header)
}

// CheckContextBeforeExecution -
func (bp *baseProcessor) CheckContextBeforeExecution(header data.HeaderHandler, headerHash []byte) error {
	return bp.checkAndUpdateContextBeforeExecution(header, headerHash)
}

// SaveProposedTxsToStorage -
func (bp *baseProcessor) SaveProposedTxsToStorage(header data.HeaderHandler, body *block.Body) error {
	return bp.saveProposedTxsToStorage(header, body)
}

// ProcessIfFirstBlockAfterEpochStartBlockV3 -
func (mp *metaProcessor) ProcessIfFirstBlockAfterEpochStartBlockV3() error {
	return mp.processIfFirstBlockAfterEpochStartBlockV3()
}

// ProcessEpochStartProposeBlock -
func (mp *metaProcessor) ProcessEpochStartProposeBlock(metaHeader data.MetaHeaderHandler, body *block.Body) (data.BaseExecutionResultHandler, error) {
	return mp.processEpochStartProposeBlock(metaHeader, body)
}

// ProcessEconomicsDataForEpochStartProposeBlock -
func (mp *metaProcessor) ProcessEconomicsDataForEpochStartProposeBlock(metaHeader data.MetaHeaderHandler) error {
	return mp.processEconomicsDataForEpochStartProposeBlock(metaHeader)
}

// CreateRewardsMiniBlocks -
func (mp *metaProcessor) CreateRewardsMiniBlocks(
	metaHeader data.MetaHeaderHandler,
	validatorsInfo state.ShardValidatorsInfoMapHandler,
	computedEconomics *block.Economics,
) (block.MiniBlockSlice, error) {
	return mp.createRewardsMiniBlocks(metaHeader, validatorsInfo, computedEconomics)
}

// CreateExecutionResult -
func (mp *metaProcessor) CreateExecutionResult(
	miniBlockHeaderHandlers []data.MiniBlockHeaderHandler,
	header data.MetaHeaderHandler,
	headerHash []byte,
	receiptHash []byte,
	valStatRootHash []byte,
	totalTxCount int,
) (data.BaseExecutionResultHandler, error) {
	return mp.createExecutionResult(miniBlockHeaderHandlers, header, headerHash, receiptHash, valStatRootHash, totalTxCount)
}

// CollectExecutionResults -
func (mp *metaProcessor) CollectExecutionResults(
	headerHash []byte,
	header data.MetaHeaderHandler,
	body *block.Body,
	valStatRootHash []byte,
) (data.BaseExecutionResultHandler, error) {
	return mp.collectExecutionResults(headerHash, header, body, valStatRootHash)
}

// CollectExecutionResultsEpochStartProposal -
func (mp *metaProcessor) CollectExecutionResultsEpochStartProposal(
	headerHash []byte,
	header data.MetaHeaderHandler,
	constructedBody *block.Body,
	valStatRootHash []byte,
) (data.BaseExecutionResultHandler, error) {
	return mp.collectExecutionResultsEpochStartProposal(headerHash, header, constructedBody, valStatRootHash)
}

// CollectMiniBlocks -
func (bp *baseProcessor) CollectMiniBlocks(
	headerHash []byte,
	body *block.Body,
) ([]data.MiniBlockHeaderHandler, int, []byte, error) {
	return bp.collectMiniBlocks(headerHash, body)
}

// GetCurrentlyAccumulatedFees -
func (mp *metaProcessor) GetCurrentlyAccumulatedFees(metaHdr data.MetaHeaderHandler) (*big.Int, *big.Int, error) {
	return mp.getCurrentlyAccumulatedFees(metaHdr)
}

// GetOrderedProcessedMetaBlocksFromMiniBlockHashesV3 -
func (sp *shardProcessor) GetOrderedProcessedMetaBlocksFromMiniBlockHashesV3(
	header data.HeaderHandler,
	miniBlockHashes map[int][]byte,
) ([]data.HeaderHandler, []*hashAndHdr, error) {
	return sp.getOrderedProcessedMetaBlocksFromMiniBlockHashesV3(header, miniBlockHashes)
}

// ExcludeRevertedExecutionResultsForHeader -
func (bp *baseProcessor) ExcludeRevertedExecutionResultsForHeader(
	header data.HeaderHandler,
	pendingExecutionResults []data.BaseExecutionResultHandler,
) []data.BaseExecutionResultHandler {
	return bp.excludeRevertedExecutionResultsForHeader(header, pendingExecutionResults)
}

// SaveExecutionResult -
func (bp *baseProcessor) SaveExecutionResult(
	execResult data.BaseExecutionResultHandler,
) error {
	return bp.saveExecutionResult(execResult)
}

// WaitForExecutionResultsVerification -
func (bp *baseProcessor) WaitForExecutionResultsVerification(
	header data.HeaderHandler,
	haveTime func() time.Duration,
) error {
	return bp.waitForExecutionResultsVerification(header, haveTime)
}

// SetLastPrunedNonce -
func (bp *baseProcessor) SetLastPrunedNonce(nonce uint64) {
	bp.mutLastPrunedHeader.Lock()
	bp.lastPrunedHeaderNonce = nonce
	bp.mutLastPrunedHeader.Unlock()
}

// SetLastPrunedHash -
func (bp *baseProcessor) SetLastPrunedHash(hash []byte) {
	bp.mutLastPrunedHeader.Lock()
	bp.lastPrunedHeaderHash = hash
	bp.mutLastPrunedHeader.Unlock()
}

// GetLastPrunedHash -
func (bp *baseProcessor) GetLastPrunedHash() []byte {
	bp.mutLastPrunedHeader.RLock()
	lastPrunedHeaderHash := bp.lastPrunedHeaderHash
	bp.mutLastPrunedHeader.RUnlock()

	return lastPrunedHeaderHash
}

// GetLastPrunedNonce -
func (bp *baseProcessor) GetLastPrunedNonce() uint64 {
	bp.mutLastPrunedHeader.RLock()
	lastPrunedHeaderNonce := bp.lastPrunedHeaderNonce
	bp.mutLastPrunedHeader.RUnlock()

	return lastPrunedHeaderNonce
}

// CleanupDismissedEWLEntries -
func (bp *baseProcessor) CleanupDismissedEWLEntries() {
	bp.cleanupDismissedEWLEntries()
}

// CheckEWLSizeAndReset -
func (bp *baseProcessor) CheckEWLSizeAndReset() {
	bp.checkEWLSizeAndReset()
}

// ComputeEWLResetThreshold -
func ComputeEWLResetThreshold(maxProposalNonceGap uint64) int {
	return computeEWLResetThreshold(maxProposalNonceGap)
}

// CancelPruneForRootHashTransition -
func CancelPruneForRootHashTransition(accountsDb state.AccountsAdapter, prevRootHash, currentRootHash []byte) {
	cancelPruneForRootHashTransition(accountsDb, prevRootHash, currentRootHash)
}

// CancelPruneForDismissedExecutionResults -
func (sp *shardProcessor) CancelPruneForDismissedExecutionResults(batches []executionTrack.DismissedBatch) {
	sp.cancelPruneForDismissedExecutionResults(batches)
}

// CancelPruneForDismissedExecutionResults -
func (mp *metaProcessor) CancelPruneForDismissedExecutionResults(batches []executionTrack.DismissedBatch) {
	mp.cancelPruneForDismissedExecutionResults(batches)
}

// WarnIfExecutionExceededBudget -
func WarnIfExecutionExceededBudget(header data.HeaderHandler, elapsed time.Duration, budget time.Duration) {
	warnIfExecutionExceededBudget(header, elapsed, budget)
}
