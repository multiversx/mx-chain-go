package block_test

import (
	"bytes"
	"errors"
	"math/big"
	"reflect"
	"sync"
	atomic2 "sync/atomic"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/atomic"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"
	outportcore "github.com/multiversx/mx-chain-core-go/data/outport"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/common/graceperiod"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/dataRetriever"
	"github.com/multiversx/mx-chain-go/dataRetriever/blockchain"
	processOutport "github.com/multiversx/mx-chain-go/outport/process"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/aotSelection"
	"github.com/multiversx/mx-chain-go/process/asyncExecution/executionManager"
	"github.com/multiversx/mx-chain-go/process/asyncExecution/executionTrack"
	processBlock "github.com/multiversx/mx-chain-go/process/block"
	"github.com/multiversx/mx-chain-go/process/block/bootstrapStorage"
	"github.com/multiversx/mx-chain-go/process/block/headerForBlock"
	"github.com/multiversx/mx-chain-go/process/block/processedMb"
	"github.com/multiversx/mx-chain-go/process/coordinator"
	"github.com/multiversx/mx-chain-go/process/estimator"
	"github.com/multiversx/mx-chain-go/process/factory/containers"
	"github.com/multiversx/mx-chain-go/process/missingData"
	"github.com/multiversx/mx-chain-go/process/mock"
	"github.com/multiversx/mx-chain-go/sharding"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/state/disabled"
	"github.com/multiversx/mx-chain-go/storage"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/cache"
	commonMocks "github.com/multiversx/mx-chain-go/testscommon/common"
	dataRetrieverMock "github.com/multiversx/mx-chain-go/testscommon/dataRetriever"
	"github.com/multiversx/mx-chain-go/testscommon/dblookupext"
	"github.com/multiversx/mx-chain-go/testscommon/economicsmocks"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	"github.com/multiversx/mx-chain-go/testscommon/epochNotifier"
	"github.com/multiversx/mx-chain-go/testscommon/factory"
	"github.com/multiversx/mx-chain-go/testscommon/hashingMocks"
	"github.com/multiversx/mx-chain-go/testscommon/outport"
	poolMock "github.com/multiversx/mx-chain-go/testscommon/pool"
	"github.com/multiversx/mx-chain-go/testscommon/processMocks"
	"github.com/multiversx/mx-chain-go/testscommon/shardingMocks"
	stateMock "github.com/multiversx/mx-chain-go/testscommon/state"
	statusHandlerMock "github.com/multiversx/mx-chain-go/testscommon/statusHandler"
	storageStubs "github.com/multiversx/mx-chain-go/testscommon/storage"
	"github.com/multiversx/mx-chain-go/trie"
)

func createMockComponentHolders() (
	*mock.CoreComponentsMock,
	*mock.DataComponentsMock,
	*mock.BootstrapComponentsMock,
	*mock.StatusComponentsMock,
) {
	mdp := initDataPool()
	gracePeriod, _ := graceperiod.NewEpochChangeGracePeriod([]config.EpochChangeGracePeriodByEpoch{{EnableEpoch: 0, GracePeriodInRounds: 1}})
	coreComponents := &mock.CoreComponentsMock{
		IntMarsh:                           &mock.MarshalizerMock{},
		Hash:                               &mock.HasherStub{},
		UInt64ByteSliceConv:                &mock.Uint64ByteSliceConverterMock{},
		StatusField:                        &statusHandlerMock.AppStatusHandlerStub{},
		RoundField:                         &mock.RoundHandlerMock{RoundTimeDuration: time.Second},
		ProcessStatusHandlerField:          &testscommon.ProcessStatusHandlerStub{},
		EpochNotifierField:                 &epochNotifier.EpochNotifierStub{},
		EnableEpochsHandlerField:           enableEpochsHandlerMock.NewEnableEpochsHandlerStub(),
		RoundNotifierField:                 &epochNotifier.RoundNotifierStub{},
		EnableRoundsHandlerField:           &testscommon.EnableRoundsHandlerStub{},
		EpochChangeGracePeriodHandlerField: gracePeriod,
		ProcessConfigsHandlerField:         testscommon.GetDefaultProcessConfigsHandler(),
		ClosingNodeStartedField:            &atomic2.Bool{},
	}

	dataComponents := &mock.DataComponentsMock{
		Storage:    &storageStubs.ChainStorerStub{},
		DataPool:   mdp,
		BlockChain: createTestBlockchain(),
	}
	boostrapComponents := &mock.BootstrapComponentsMock{
		Coordinator:          mock.NewOneShardCoordinatorMock(),
		HdrIntegrityVerifier: &mock.HeaderIntegrityVerifierStub{},
		VersionedHdrFactory: &testscommon.VersionedHeaderFactoryStub{
			CreateCalled: func(epoch uint32, _ uint64) data.HeaderHandler {
				return &block.MetaBlock{}
			},
		},
	}

	statusComponents := &mock.StatusComponentsMock{
		Outport: &outport.OutportStub{},
	}

	return coreComponents, dataComponents, boostrapComponents, statusComponents
}

func createMockMetaArguments(
	coreComponents *mock.CoreComponentsMock,
	dataComponents *mock.DataComponentsMock,
	bootstrapComponents *mock.BootstrapComponentsMock,
	statusComponents *mock.StatusComponentsMock,
) processBlock.ArgMetaProcessor {

	argsHeaderValidator := processBlock.ArgsHeaderValidator{
		Hasher:              &mock.HasherStub{},
		Marshalizer:         &mock.MarshalizerMock{},
		EnableEpochsHandler: coreComponents.EnableEpochsHandler(),
	}
	headerValidator, _ := processBlock.NewHeaderValidator(argsHeaderValidator)

	startHeaders := createGenesisBlocks(bootstrapComponents.ShardCoordinator())
	accountsDb := make(map[state.AccountsDbIdentifier]state.AccountsAdapter)
	accounts := &stateMock.AccountsStub{
		CommitCalled: func() ([]byte, error) {
			return nil, nil
		},
		RootHashCalled: func() ([]byte, error) {
			return nil, nil
		},
		RecreateTrieIfNeededCalled: func(options common.RootHashHolder) error {
			return nil
		},
	}
	accountsDb[state.UserAccountsState] = accounts
	accountsDb[state.PeerAccountsState] = accounts
	statusCoreComponents := &factory.StatusCoreComponentsStub{
		AppStatusHandlerField: &statusHandlerMock.AppStatusHandlerStub{},
	}

	blockTracker := mock.NewBlockTrackerMock(bootstrapComponents.ShardCoordinator(), startHeaders)
	var headersForBlock processBlock.HeadersForBlock = &testscommon.HeadersForBlockMock{}
	if !check.IfNil(coreComponents) && !check.IfNil(bootstrapComponents) && !check.IfNil(dataComponents) {
		headersForBlock, _ = headerForBlock.NewHeadersForBlock(headerForBlock.ArgHeadersForBlock{
			DataPool:              dataComponents.DataPool,
			RequestHandler:        &testscommon.RequestHandlerStub{},
			EnableEpochsHandler:   coreComponents.EnableEpochsHandler(),
			ShardCoordinator:      bootstrapComponents.ShardCoordinator(),
			BlockTracker:          blockTracker,
			TxCoordinator:         &testscommon.TransactionCoordinatorMock{},
			RoundHandler:          coreComponents.RoundHandler(),
			ProcessConfigsHandler: testscommon.GetProcessConfigsHandlerWithExtraDelayForRequestBlockInfo(100 * time.Millisecond),
			GenesisNonce:          0,
		})
	}

	preprocContainer := containers.NewPreProcessorsContainer()
	blockDataRequesterArgs := coordinator.BlockDataRequestArgs{
		RequestHandler:      &testscommon.RequestHandlerStub{},
		MiniBlockPool:       dataComponents.Datapool().MiniBlocks(),
		PreProcessors:       preprocContainer,
		ShardCoordinator:    bootstrapComponents.ShardCoordinator(),
		EnableEpochsHandler: coreComponents.EnableEpochsHandler(),
	}
	// second instance for proposal missing data fetching to avoid interferences
	proposalBlockDataRequester, _ := coordinator.NewBlockDataRequester(blockDataRequesterArgs)

	mbSelectionSession, _ := processBlock.NewMiniBlocksSelectionSession(
		bootstrapComponents.ShardCoordinator().SelfId(),
		coreComponents.InternalMarshalizer(),
		coreComponents.Hasher(),
	)

	executionResultsTracker, _ := executionTrack.NewExecutionResultsTracker(disabled.NewDisabledStateAccessesCollector())
	execManager, _ := executionManager.NewExecutionManager(executionManager.ArgsExecutionManager{
		BlocksCache:             &processMocks.BlocksCacheMock{},
		ExecutionResultsTracker: executionResultsTracker,
		BlockChain:              dataComponents.BlockChain,
		Headers:                 dataComponents.DataPool.Headers(),
		PostProcessTransactions: dataComponents.DataPool.PostProcessTransactions(),
		ExecutedMiniBlocks:      dataComponents.DataPool.ExecutedMiniBlocks(),
		StorageService:          dataComponents.StorageService(),
		Marshaller:              coreComponents.InternalMarshalizer(),
		ShardCoordinator:        bootstrapComponents.ShardCoordinator(),
	})
	execResultsVerifier, _ := processBlock.NewExecutionResultsVerifier(dataComponents.BlockChain, execManager)
	_ = executionResultsTracker.SetLastNotarizedResult(&block.ExecutionResult{})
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

	argsGasConsumption := processBlock.ArgsGasConsumption{
		EconomicsFee:                      &economicsmocks.EconomicsHandlerMock{},
		ShardCoordinator:                  bootstrapComponents.ShardCoordinator(),
		GasHandler:                        &mock.GasHandlerMock{},
		BlockCapacityOverestimationFactor: 200,
		PercentDecreaseLimitsStep:         10,
		BlockSizeComputation:              &testscommon.BlockSizeComputationStub{},
		BlockTracker:                      &mock.BlockTrackerMock{},
	}
	gasComputation, _ := processBlock.NewGasConsumption(argsGasConsumption)

	shardInfoCreateDataArgs := processBlock.ShardInfoCreateDataArgs{
		EnableEpochsHandler:      coreComponents.EnableEpochsHandler(),
		HeadersPool:              dataComponents.Datapool().Headers(),
		ProofsPool:               dataComponents.Datapool().Proofs(),
		PendingMiniBlocksHandler: &mock.PendingMiniBlocksHandlerStub{},
		BlockTracker:             blockTracker,
		Storage:                  dataComponents.StorageService(),
		Marshaller:               coreComponents.InternalMarshalizer(),
	}
	shardInfoCreator, _ := processBlock.NewShardInfoCreateData(shardInfoCreateDataArgs)

	arguments := processBlock.ArgMetaProcessor{
		ArgBaseProcessor: processBlock.ArgBaseProcessor{
			CoreComponents:       coreComponents,
			DataComponents:       dataComponents,
			BootstrapComponents:  bootstrapComponents,
			StatusComponents:     statusComponents,
			StatusCoreComponents: statusCoreComponents,
			AccountsDB:           accountsDb,
			AccountsProposal:     accounts,
			ForkDetector:         &mock.ForkDetectorMock{},
			NodesCoordinator:     shardingMocks.NewNodesCoordinatorMock(),
			FeeHandler:           &mock.FeeAccumulatorStub{},
			RequestHandler:       &testscommon.RequestHandlerStub{},
			BlockChainHook:       &testscommon.BlockChainHookStub{},
			TxCoordinator:        &testscommon.TransactionCoordinatorMock{},
			EpochStartTrigger:    &mock.EpochStartTriggerStub{},
			HeaderValidator:      headerValidator,
			GasHandler:           &mock.GasHandlerMock{},
			BootStorer: &mock.BoostrapStorerMock{
				PutCalled: func(round int64, bootData bootstrapStorage.BootstrapData) error {
					return nil
				},
			},
			BlockTracker:                       blockTracker,
			MiniBlockTracker:                   &testscommon.MiniBlockTrackerStub{},
			BlockSizeThrottler:                 &mock.BlockSizeThrottlerStub{},
			HistoryRepository:                  &dblookupext.HistoryRepositoryStub{},
			ScheduledTxsExecutionHandler:       &testscommon.ScheduledTxsExecutionStub{},
			ProcessedMiniBlocksTracker:         &testscommon.ProcessedMiniBlocksTrackerStub{},
			ReceiptsRepository:                 &testscommon.ReceiptsRepositoryStub{},
			OutportDataProvider:                &outport.OutportDataProviderStub{},
			BlockProcessingCutoffHandler:       &testscommon.BlockProcessingCutoffStub{},
			ManagedPeersHolder:                 &testscommon.ManagedPeersHolderStub{},
			SentSignaturesTracker:              &testscommon.SentSignatureTrackerStub{},
			StateAccessesCollector:             disabled.NewDisabledStateAccessesCollector(),
			HeadersForBlock:                    headersForBlock,
			MiniBlocksSelectionSession:         mbSelectionSession,
			ExecutionResultsVerifier:           execResultsVerifier,
			MissingDataResolver:                missingDataResolver,
			ExecutionResultsInclusionEstimator: inclusionEstimator,
			GasComputation:                     gasComputation,
			ExecutionManager:                   execManager,
			TxExecutionOrderHandler:            &commonMocks.TxExecutionOrderHandlerStub{},
			AOTSelector:                        aotSelection.NewDisabledAOTSelector(),
		},
		SCToProtocol:                 &mock.SCToProtocolStub{},
		PendingMiniBlocksHandler:     &mock.PendingMiniBlocksHandlerStub{},
		EpochStartDataCreator:        &mock.EpochStartDataCreatorStub{},
		EpochEconomics:               &mock.EpochEconomicsStub{},
		EpochRewardsCreator:          &testscommon.RewardsCreatorStub{},
		EpochValidatorInfoCreator:    &testscommon.EpochValidatorInfoCreatorStub{},
		ValidatorStatisticsProcessor: &testscommon.ValidatorStatisticsProcessorStub{},
		EpochSystemSCProcessor:       &testscommon.EpochStartSystemSCStub{},
		ShardInfoCreator:             shardInfoCreator,
	}
	return arguments
}

func createMetaBlockHeader() *block.MetaBlock {
	hdr := block.MetaBlock{
		Nonce:                  1,
		Round:                  1,
		PrevHash:               []byte(""),
		Signature:              []byte("signature"),
		PubKeysBitmap:          []byte("pubKeysBitmap"),
		RootHash:               []byte("rootHash"),
		ShardInfo:              make([]block.ShardData, 0),
		TxCount:                1,
		PrevRandSeed:           make([]byte, 0),
		RandSeed:               make([]byte, 0),
		AccumulatedFeesInEpoch: big.NewInt(0),
		AccumulatedFees:        big.NewInt(0),
		DevFeesInEpoch:         big.NewInt(0),
		DeveloperFees:          big.NewInt(0),
	}

	shardMiniBlockHeaders := make([]block.MiniBlockHeader, 0)
	shardMiniBlockHeader := block.MiniBlockHeader{
		Hash:            []byte("mb_hash1"),
		ReceiverShardID: 0,
		SenderShardID:   0,
		TxCount:         1,
	}
	shardMiniBlockHeaders = append(shardMiniBlockHeaders, shardMiniBlockHeader)
	shardData := block.ShardData{
		Nonce:                 1,
		ShardID:               0,
		HeaderHash:            []byte("hdr_hash1"),
		TxCount:               1,
		ShardMiniBlockHeaders: shardMiniBlockHeaders,
	}
	hdr.ShardInfo = append(hdr.ShardInfo, shardData)

	return &hdr
}

func TestMetaProcessor_IndexBlockDoesNotUseScheduledRoot(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	statusComponents.Outport = &outport.OutportStub{
		HasDriversCalled: func() bool {
			return true
		},
	}
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.ScheduledTxsExecutionHandler = &testscommon.ScheduledTxsExecutionStub{
		GetScheduledRootHashCalled: func() []byte {
			t.Fatal("scheduled root should not be used for a meta block")
			return nil
		},
	}
	wasPrepared := false
	arguments.OutportDataProvider = &outport.OutportDataProviderStub{
		PrepareOutportSaveBlockDataCalled: func(arg processOutport.ArgPrepareOutportSaveBlockData) (*outportcore.OutportBlockWithHeaderAndBody, error) {
			wasPrepared = true
			require.Nil(t, arg.ScheduledRootHash)
			return &outportcore.OutportBlockWithHeaderAndBody{
				OutportBlock: &outportcore.OutportBlock{},
			}, nil
		},
	}
	mp, err := processBlock.NewMetaProcessor(arguments)
	require.NoError(t, err)

	mp.IndexBlock(&block.MetaBlock{Nonce: 1}, []byte("header hash"), &block.Body{}, nil)

	require.True(t, wasPrepared)
}

func TestMetaProcessor_FullExecutionResultIsAvailableAfterRewind(t *testing.T) {
	t.Parallel()

	anchorHash := []byte("anchor hash")
	tipHash := []byte("tip hash")
	baseResult := &block.BaseMetaExecutionResult{
		BaseExecutionResult: &block.BaseExecutionResult{
			HeaderHash:  anchorHash,
			HeaderNonce: 7,
			HeaderRound: 17,
			HeaderEpoch: 2,
			RootHash:    []byte("root hash"),
		},
		ValidatorStatsRootHash: []byte("validator stats root"),
		AccumulatedFeesInEpoch: big.NewInt(100),
		DevFeesInEpoch:         big.NewInt(10),
	}
	fullResult := &block.MetaExecutionResult{
		ExecutionResult: baseResult,
		ReceiptsHash:    []byte("receipts hash"),
		ExecutedTxCount: 11,
	}
	tip := &block.MetaBlockV3{
		Nonce: 9,
		Round: 20,
		LastExecutionResult: &block.MetaExecutionResultInfo{
			NotarizedInRound: 20,
			ExecutionResult:  baseResult,
		},
		ExecutionResults: []*block.MetaExecutionResult{fullResult},
	}
	anchorHeader := &block.MetaBlockV3{
		Nonce: 7,
		LastExecutionResult: &block.MetaExecutionResultInfo{
			ExecutionResult: &block.BaseMetaExecutionResult{
				BaseExecutionResult: &block.BaseExecutionResult{},
			},
		},
	}

	chainHandler := &testscommon.ChainHandlerMock{}
	require.NoError(t, chainHandler.SetGenesisHeader(&block.MetaBlock{}))
	chainHandler.SetGenesisHeaderHash([]byte("genesis hash"))
	execManager, err := executionManager.NewExecutionManager(executionManager.ArgsExecutionManager{
		BlocksCache:             &processMocks.BlocksCacheMock{},
		ExecutionResultsTracker: &processMocks.ExecutionTrackerStub{},
		BlockChain:              chainHandler,
		Headers: &poolMock.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				require.Equal(t, anchorHash, hash)
				return anchorHeader, nil
			},
		},
		PostProcessTransactions: &cache.CacherStub{},
		ExecutedMiniBlocks:      &cache.CacherStub{},
		StorageService:          &storageStubs.ChainStorerStub{},
		Marshaller:              &mock.MarshalizerMock{},
		ShardCoordinator:        mock.NewOneShardCoordinatorMock(),
	})
	require.NoError(t, err)
	require.NoError(t, execManager.SetHeadersExecutor(&processMocks.HeadersExecutorMock{}))
	defer func() {
		require.NoError(t, execManager.Close())
	}()

	err = execManager.RewindExecutionStateToTip(tip, tipHash)
	require.NoError(t, err)
	require.Same(t, fullResult, chainHandler.GetLastExecutionResult())

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.BlockChain = chainHandler
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

	economicsChecked := false
	arguments.EpochEconomics = &mock.EpochEconomicsStub{
		ComputeEndOfEpochEconomicsV3Called: func(
			_ data.MetaHeaderHandler,
			previousResult data.BaseMetaExecutionResultHandler,
			_ data.EpochStartHandler,
		) (*block.Economics, error) {
			require.Same(t, fullResult, previousResult)
			economicsChecked = true
			return &block.Economics{}, nil
		},
	}
	rewardsChecked := false
	arguments.EpochRewardsCreator = &testscommon.RewardsCreatorStub{
		CreateRewardsMiniBlocksV3called: func(
			_ data.MetaHeaderHandler,
			_ state.ShardValidatorsInfoMapHandler,
			_ *block.Economics,
			previousResult data.BaseMetaExecutionResultHandler,
		) (block.MiniBlockSlice, error) {
			require.Same(t, fullResult, previousResult)
			rewardsChecked = true
			return nil, nil
		},
	}
	validatorStatisticsChecked := false
	arguments.ValidatorStatisticsProcessor = &testscommon.ValidatorStatisticsProcessorStub{
		UpdatePeerStateV3Called: func(_ data.MetaHeaderHandler, previousResult data.MetaExecutionResultHandler) ([]byte, error) {
			require.Same(t, fullResult, previousResult)
			validatorStatisticsChecked = true
			return []byte("new validator stats root"), nil
		},
	}

	metaProcessor, err := processBlock.NewMetaProcessor(arguments)
	require.NoError(t, err)
	nextHeader := &block.MetaBlockV3{
		Nonce:    tip.GetNonce() + 1,
		PrevHash: tipHash,
		Epoch:    tip.GetEpoch(),
	}

	err = metaProcessor.ProcessEconomicsDataForEpochStartProposeBlock(nextHeader)
	require.NoError(t, err)
	_, err = metaProcessor.CreateRewardsMiniBlocks(nextHeader, nil, &block.Economics{})
	require.NoError(t, err)
	_, err = metaProcessor.UpdatePeerState(nextHeader, map[string]data.HeaderHandler{
		string(tipHash): tip,
	})
	require.NoError(t, err)
	require.True(t, economicsChecked)
	require.True(t, rewardsChecked)
	require.True(t, validatorStatisticsChecked)
}

func createGenesisBlocks(shardCoordinator sharding.Coordinator) map[uint32]data.HeaderHandler {
	genesisBlocks := make(map[uint32]data.HeaderHandler)
	for ShardID := uint32(0); ShardID < shardCoordinator.NumberOfShards(); ShardID++ {
		genesisBlocks[ShardID] = createGenesisBlock(ShardID)
	}

	genesisBlocks[core.MetachainShardId] = createGenesisMetaBlock()

	return genesisBlocks
}

func createGenesisBlock(ShardID uint32) *block.Header {
	rootHash := []byte("roothash")
	return &block.Header{
		Nonce:         0,
		Round:         0,
		Signature:     rootHash,
		RandSeed:      rootHash,
		PrevRandSeed:  rootHash,
		ShardID:       ShardID,
		PubKeysBitmap: rootHash,
		RootHash:      rootHash,
		PrevHash:      rootHash,
	}
}

func createGenesisMetaBlock() *block.MetaBlock {
	rootHash := []byte("roothash")
	return &block.MetaBlock{
		Nonce:         0,
		Round:         0,
		Signature:     rootHash,
		RandSeed:      rootHash,
		PrevRandSeed:  rootHash,
		PubKeysBitmap: rootHash,
		RootHash:      rootHash,
		PrevHash:      rootHash,
	}
}

func setLastNotarizedHdr(
	noOfShards uint32,
	round uint64,
	nonce uint64,
	randSeed []byte,
	lastNotarizedHdrs map[uint32][]data.HeaderHandler,
	blockTracker process.BlockTracker,
) {
	for i := uint32(0); i < noOfShards; i++ {
		lastHdr := &block.Header{Round: round,
			Nonce:    nonce,
			RandSeed: randSeed,
			ShardID:  i}
		lastNotarizedHdrsCount := len(lastNotarizedHdrs[i])
		if lastNotarizedHdrsCount > 0 {
			lastNotarizedHdrs[i][lastNotarizedHdrsCount-1] = lastHdr
		} else {
			lastNotarizedHdrs[i] = append(lastNotarizedHdrs[i], lastHdr)
		}
		blockTracker.AddCrossNotarizedHeader(i, lastHdr, nil)
	}
}

// ------- NewMetaProcessor

func TestNewMetaProcessor_NilAccountsAdapterShouldErr(t *testing.T) {
	t.Parallel()

	arguments := createMockMetaArguments(createMockComponentHolders())
	arguments.AccountsDB[state.UserAccountsState] = nil

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilAccountsAdapter, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilDataPoolShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	dataComponents.DataPool = nil

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilDataPoolHolder, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilHeadersDataPoolShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	dataComponents.DataPool = &dataRetrieverMock.PoolsHolderStub{
		ProofsCalled: func() dataRetriever.ProofsPool {
			return &dataRetrieverMock.ProofsPoolMock{}
		},
		HeadersCalled: func() dataRetriever.HeadersPool {
			return nil
		},
	}

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilHeadersDataPool, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilSCToProtocolShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.SCToProtocol = nil

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilSCToProtocol, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilForkDetectorShouldErr(t *testing.T) {
	t.Parallel()

	arguments := createMockMetaArguments(createMockComponentHolders())
	arguments.ForkDetector = nil

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilForkDetector, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilEpochStartDataCreatorShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.EpochStartDataCreator = nil

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilEpochStartDataCreator, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilEpochEconomicsShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.EpochEconomics = nil

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilEpochEconomics, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilEpochRewardsCreatorShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.EpochRewardsCreator = nil

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilRewardsCreator, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilEpochValidatorInfoCreatorShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.EpochValidatorInfoCreator = nil

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilEpochStartValidatorInfoCreator, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilValidatorStatisticsProcessorShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.ValidatorStatisticsProcessor = nil

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilValidatorStatistics, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilEpochSystemSCProcessorShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.EpochSystemSCProcessor = nil

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilEpochStartSystemSCProcessor, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilShardCoordinatorShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	bootstrapComponents.Coordinator = nil

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilShardCoordinator, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilHasherShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	coreComponents.Hash = nil
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilHasher, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilMarshalizerShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	coreComponents.IntMarsh = nil
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilMarshalizer, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilChainStorerShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.Storage = nil
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilStorage, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilRequestHeaderHandlerShouldErr(t *testing.T) {
	t.Parallel()

	arguments := createMockMetaArguments(createMockComponentHolders())
	arguments.RequestHandler = nil

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilRequestHandler, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilTxCoordinatorShouldErr(t *testing.T) {
	t.Parallel()

	arguments := createMockMetaArguments(createMockComponentHolders())
	arguments.TxCoordinator = nil

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilTransactionCoordinator, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilEpochStartShouldErr(t *testing.T) {
	t.Parallel()

	arguments := createMockMetaArguments(createMockComponentHolders())
	arguments.EpochStartTrigger = nil

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilEpochStartTrigger, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilRoundNotifierShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponentsMock, bootstrapComponentsMock, statusComponentsMock := createMockComponentHolders()
	coreComponents.RoundNotifierField = nil
	arguments := createMockMetaArguments(coreComponents, dataComponentsMock, bootstrapComponentsMock, statusComponentsMock)

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilRoundNotifier, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilPendingMiniBlocksShouldErr(t *testing.T) {
	t.Parallel()

	arguments := createMockMetaArguments(createMockComponentHolders())
	arguments.PendingMiniBlocksHandler = nil

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilPendingMiniBlocksHandler, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilBlockSizeThrottlerShouldErr(t *testing.T) {
	t.Parallel()

	arguments := createMockMetaArguments(createMockComponentHolders())
	arguments.BlockSizeThrottler = nil

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilBlockSizeThrottler, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilScheduledTxsExecutionHandlerShouldErr(t *testing.T) {
	t.Parallel()

	arguments := createMockMetaArguments(createMockComponentHolders())
	arguments.ScheduledTxsExecutionHandler = nil

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilScheduledTxsExecutionHandler, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_NilBlockProcessingCutoffHandlerShouldErr(t *testing.T) {
	t.Parallel()

	arguments := createMockMetaArguments(createMockComponentHolders())
	arguments.BlockProcessingCutoffHandler = nil

	be, err := processBlock.NewMetaProcessor(arguments)
	assert.Equal(t, process.ErrNilBlockProcessingCutoffHandler, err)
	assert.Nil(t, be)
}

func TestNewMetaProcessor_OkValsShouldWork(t *testing.T) {
	t.Parallel()

	arguments := createMockMetaArguments(createMockComponentHolders())

	mp, err := processBlock.NewMetaProcessor(arguments)
	assert.Nil(t, err)
	assert.NotNil(t, mp)
}

// ------- CheckHeaderBodyCorrelation

func TestMetaProcessor_CheckHeaderBodyCorrelationReceiverMissmatch(t *testing.T) {
	t.Parallel()

	hdr, body := createOneHeaderOneBody()
	arguments := createMockMetaArguments(createMockComponentHolders())
	mp, _ := processBlock.NewMetaProcessor(arguments)

	hdr.MiniBlockHeaders[0].ReceiverShardID = body.MiniBlocks[0].ReceiverShardID + 1
	err := mp.CheckHeaderBodyCorrelation(hdr, body)
	assert.ErrorIs(t, err, process.ErrHeaderBodyMismatch)
}

func TestMetaProcessor_CheckHeaderBodyCorrelationSenderMissmatch(t *testing.T) {
	t.Parallel()

	hdr, body := createOneHeaderOneBody()
	arguments := createMockMetaArguments(createMockComponentHolders())
	mp, _ := processBlock.NewMetaProcessor(arguments)

	hdr.MiniBlockHeaders[0].SenderShardID = body.MiniBlocks[0].SenderShardID + 1
	err := mp.CheckHeaderBodyCorrelation(hdr, body)
	assert.ErrorIs(t, err, process.ErrHeaderBodyMismatch)
}

func TestMetaProcessor_CheckHeaderBodyCorrelationTxCountMissmatch(t *testing.T) {
	t.Parallel()

	hdr, body := createOneHeaderOneBody()
	arguments := createMockMetaArguments(createMockComponentHolders())
	mp, _ := processBlock.NewMetaProcessor(arguments)

	hdr.MiniBlockHeaders[0].TxCount = uint32(len(body.MiniBlocks[0].TxHashes) + 1)
	err := mp.CheckHeaderBodyCorrelation(hdr, body)
	assert.Equal(t, process.ErrHeaderBodyMismatch, err)
}

func TestMetaProcessor_CheckHeaderBodyCorrelationHashMissmatch(t *testing.T) {
	t.Parallel()

	hdr, body := createOneHeaderOneBody()
	arguments := createMockMetaArguments(createMockComponentHolders())
	mp, _ := processBlock.NewMetaProcessor(arguments)

	hdr.MiniBlockHeaders[0].Hash = []byte("wrongHash")
	err := mp.CheckHeaderBodyCorrelation(hdr, body)
	assert.Equal(t, process.ErrHeaderBodyMismatch, err)
}

func TestMetaProcessor_CheckHeaderBodyCorrelationShouldPass(t *testing.T) {
	t.Parallel()

	hdr, body := createOneHeaderOneBody()
	arguments := createMockMetaArguments(createMockComponentHolders())
	mp, _ := processBlock.NewMetaProcessor(arguments)

	err := mp.CheckHeaderBodyCorrelation(hdr, body)
	assert.Nil(t, err)
}

func TestMetaProcessor_CheckHeaderBodyCorrelationWrongProcessingIndexes(t *testing.T) {
	t.Parallel()

	hdr, body := createOneHeaderOneBody()
	arguments := createMockMetaArguments(createMockComponentHolders())
	mp, _ := processBlock.NewMetaProcessor(arguments)

	_ = hdr.MiniBlockHeaders[0].SetIndexOfFirstTxProcessed(0)
	_ = hdr.MiniBlockHeaders[0].SetIndexOfLastTxProcessed(-1)

	err := mp.CheckHeaderBodyCorrelation(hdr, body)
	require.NotNil(t, err)
	require.ErrorContains(t, err, "index is out of bound")
}

func TestMetaProcessor_CheckHeaderBodyCorrelationWrongConstructionState(t *testing.T) {
	t.Parallel()

	hdr, body := createOneHeaderOneBody()
	arguments := createMockMetaArguments(createMockComponentHolders())
	mp, _ := processBlock.NewMetaProcessor(arguments)

	_ = hdr.MiniBlockHeaders[0].SetConstructionState(int32(block.PartialExecuted))

	err := mp.CheckHeaderBodyCorrelation(hdr, body)
	require.NotNil(t, err)
}

func TestMetaProcessor_CheckHeaderBodyCorrelationNilMiniBlock(t *testing.T) {
	t.Parallel()

	hdr, body := createOneHeaderOneBody()
	arguments := createMockMetaArguments(createMockComponentHolders())
	mp, _ := processBlock.NewMetaProcessor(arguments)

	body.MiniBlocks[0] = nil

	err := mp.CheckHeaderBodyCorrelation(hdr, body)
	assert.NotNil(t, err)
	assert.Equal(t, process.ErrNilMiniBlock, err)
}

// ------- ProcessBlock

func TestMetaProcessor_ProcessBlockWithNilHeaderShouldErr(t *testing.T) {
	t.Parallel()

	arguments := createMockMetaArguments(createMockComponentHolders())

	mp, _ := processBlock.NewMetaProcessor(arguments)
	blk := &block.Body{}

	err := mp.ProcessBlock(nil, blk, haveTime)
	assert.Equal(t, process.ErrNilBlockHeader, err)
}

func TestMetaProcessor_ProcessBlockWithNilBlockBodyShouldErr(t *testing.T) {
	t.Parallel()

	arguments := createMockMetaArguments(createMockComponentHolders())
	mp, _ := processBlock.NewMetaProcessor(arguments)

	err := mp.ProcessBlock(&block.MetaBlock{}, nil, haveTime)
	assert.Equal(t, process.ErrNilBlockBody, err)
}

func TestMetaProcessor_ProcessBlockWithNilHaveTimeFuncShouldErr(t *testing.T) {
	t.Parallel()

	arguments := createMockMetaArguments(createMockComponentHolders())
	mp, _ := processBlock.NewMetaProcessor(arguments)
	blk := &block.Body{}

	err := mp.ProcessBlock(&block.MetaBlock{}, blk, nil)
	assert.Equal(t, process.ErrNilHaveTimeHandler, err)
}

func TestMetaProcessor_ProcessBlockShouldErrWhenProcessorBusy(t *testing.T) {
	t.Parallel()

	arguments := createMockMetaArguments(createMockComponentHolders())

	processHandler := arguments.CoreComponents.ProcessStatusHandler()
	mockProcessHandler := processHandler.(*testscommon.ProcessStatusHandlerStub)
	mockProcessHandler.TrySetBusyCalled = func(reason string) bool {
		return false
	}

	mp, _ := processBlock.NewMetaProcessor(arguments)
	blk := &block.Body{}

	err := mp.ProcessBlock(&block.MetaBlock{
		Nonce:         1,
		PubKeysBitmap: []byte("0100101"),
		PrevHash:      []byte(""),
		Signature:     []byte("signature"),
		RootHash:      []byte("roothash"),
	}, blk, haveTime)
	assert.Equal(t, process.ErrBlockProcessorBusy, err)
}

func TestMetaProcessor_CreateBlockShouldErrWhenProcessorBusy(t *testing.T) {
	t.Parallel()

	arguments := createMockMetaArguments(createMockComponentHolders())

	processHandler := arguments.CoreComponents.ProcessStatusHandler()
	mockProcessHandler := processHandler.(*testscommon.ProcessStatusHandlerStub)
	mockProcessHandler.TrySetBusyCalled = func(reason string) bool {
		return false
	}

	mp, _ := processBlock.NewMetaProcessor(arguments)

	hdr, body, err := mp.CreateBlock(&block.MetaBlock{Round: 1}, func() bool { return true })
	assert.Equal(t, process.ErrBlockProcessorBusy, err)
	assert.Nil(t, hdr)
	assert.Nil(t, body)
}

func TestMetaProcessor_ProcessWithDirtyAccountShouldErr(t *testing.T) {
	t.Parallel()

	// set accounts dirty
	journalLen := func() int { return 3 }
	revToSnapshot := func(snapshot int) error { return nil }
	hdr := block.MetaBlock{
		Nonce:         1,
		PubKeysBitmap: []byte("0100101"),
		PrevHash:      []byte(""),
		Signature:     []byte("signature"),
		RootHash:      []byte("roothash"),
	}
	body := &block.Body{}
	arguments := createMockMetaArguments(createMockComponentHolders())
	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
		JournalLenCalled:       journalLen,
		RevertToSnapshotCalled: revToSnapshot,
	}
	mp, _ := processBlock.NewMetaProcessor(arguments)

	// should return err
	err := mp.ProcessBlock(&hdr, body, haveTime)
	assert.NotNil(t, err)
	assert.Equal(t, err, process.ErrAccountStateDirty)
}

func TestMetaProcessor_ProcessWithHeaderNotFirstShouldErr(t *testing.T) {
	t.Parallel()

	arguments := createMockMetaArguments(createMockComponentHolders())
	mp, _ := processBlock.NewMetaProcessor(arguments)

	hdr := &block.MetaBlock{
		Nonce: 2,
	}
	body := &block.Body{}
	err := mp.ProcessBlock(hdr, body, haveTime)
	assert.Equal(t, process.ErrWrongNonceInBlock, err)
}

func TestMetaProcessor_ProcessWithHeaderNotCorrectNonceShouldErr(t *testing.T) {
	t.Parallel()

	blkc, _ := blockchain.NewMetaChain(&statusHandlerMock.AppStatusHandlerStub{})
	_ = blkc.SetCurrentBlockHeaderAndRootHash(
		&block.MetaBlock{
			Round: 1,
			Nonce: 1,
		}, []byte("root hash"),
	)
	_ = blkc.SetGenesisHeader(&block.MetaBlock{Nonce: 0})
	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.BlockChain = blkc
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

	mp, _ := processBlock.NewMetaProcessor(arguments)
	hdr := &block.MetaBlock{
		Round: 3,
		Nonce: 3,
	}
	body := &block.Body{}

	err := mp.ProcessBlock(hdr, body, haveTime)
	assert.Equal(t, process.ErrWrongNonceInBlock, err)
}

func TestMetaProcessor_ProcessWithHeaderNotCorrectPrevHashShouldErr(t *testing.T) {
	t.Parallel()

	blkc, _ := blockchain.NewMetaChain(&statusHandlerMock.AppStatusHandlerStub{})
	_ = blkc.SetCurrentBlockHeaderAndRootHash(
		&block.MetaBlock{
			Round: 1,
			Nonce: 1,
		}, []byte("root hash"),
	)
	_ = blkc.SetGenesisHeader(&block.MetaBlock{Nonce: 0})
	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.BlockChain = blkc
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

	mp, _ := processBlock.NewMetaProcessor(arguments)
	hdr := &block.MetaBlock{
		Round:    2,
		Nonce:    2,
		PrevHash: []byte("X"),
	}

	body := &block.Body{}

	err := mp.ProcessBlock(hdr, body, haveTime)
	assert.Equal(t, process.ErrBlockHashDoesNotMatch, err)
}

func TestMetaProcessor_ProcessBlockWithErrOnVerifyStateRootCallShouldRevertState(t *testing.T) {
	t.Parallel()

	blkc, _ := blockchain.NewMetaChain(&statusHandlerMock.AppStatusHandlerStub{})
	_ = blkc.SetCurrentBlockHeaderAndRootHash(
		&block.MetaBlock{
			Nonce:                  0,
			AccumulatedFeesInEpoch: big.NewInt(0),
			DevFeesInEpoch:         big.NewInt(0),
		}, []byte("root hash"),
	)
	_ = blkc.SetGenesisHeader(&block.MetaBlock{Nonce: 0})
	hdr := createMetaBlockHeader()
	body := &block.Body{}
	// set accounts not dirty
	journalLen := func() int { return 0 }
	wasCalled := false
	revertToSnapshot := func(snapshot int) error {
		wasCalled = true
		return nil
	}
	rootHashCalled := func() ([]byte, error) {
		return []byte("rootHashX"), nil
	}

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.BlockChain = blkc
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
		JournalLenCalled:       journalLen,
		RevertToSnapshotCalled: revertToSnapshot,
		RootHashCalled:         rootHashCalled,
	}
	arguments.HeadersForBlock = &testscommon.HeadersForBlockMock{
		WaitForHeadersIfNeededCalled: func(haveTime func() time.Duration) error {
			return nil
		},
	}
	mp, _ := processBlock.NewMetaProcessor(arguments)

	// should return err
	mp.SetShardBlockFinality(0)
	hdr.ShardInfo = make([]block.ShardData, 0)
	err := mp.ProcessBlock(hdr, body, haveTime)

	assert.Equal(t, process.ErrRootStateDoesNotMatch, err)
	assert.True(t, wasCalled)
}

func TestMetaProcessor_ProcessBlock_MiniBlockChecks(t *testing.T) {
	t.Parallel()

	hash := []byte("hash1")
	miniBlock1 := &block.MiniBlock{TxHashes: [][]byte{hash}}

	txCoordinator := &testscommon.TransactionCoordinatorMock{
		CreateMbsAndProcessCrossShardTransactionsDstMeCalled: func(header data.HeaderHandler, processedMiniBlocksInfo map[string]*processedMb.ProcessedMiniBlockInfo, haveTime func() bool, haveAdditionalTime func() bool, scheduledMode bool, allowStartingPartialExecution bool, _ process.GasProcessingPolicy) (slices block.MiniBlockSlice, u uint32, b bool, err error) {
			return block.MiniBlockSlice{miniBlock1}, 0, true, nil
		},
	}

	blkc := &testscommon.ChainHandlerStub{
		GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
			return &block.MetaBlock{Nonce: 0, AccumulatedFeesInEpoch: big.NewInt(0), DevFeesInEpoch: big.NewInt(0)}
		},
		GetCurrentBlockHeaderHashCalled: func() []byte {
			return hash
		},
		GetGenesisHeaderCalled: func() data.HeaderHandler {
			return &block.Header{Nonce: 0}
		},
	}

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	coreComponents.Hash = &hashingMocks.HasherMock{}
	dataComponents.BlockChain = blkc
	bootstrapComponents.VersionedHdrFactory = &testscommon.VersionedHeaderFactoryStub{
		CreateCalled: func(epoch uint32, round uint64) data.HeaderHandler {
			return &block.MetaBlock{
				Epoch: 0,
				Round: round,
			}
		},
	}
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.TxCoordinator = txCoordinator

	mp, _ := processBlock.NewMetaProcessor(arguments)

	t.Run("should work with valid miniblocks", func(t *testing.T) {
		mb1 := &block.MiniBlock{
			TxHashes:        [][]byte{[]byte("txHash1")},
			SenderShardID:   core.MetachainShardId,
			ReceiverShardID: 1,
			Type:            block.TxBlock,
		}

		mbHash, _ := core.CalculateHash(coreComponents.IntMarsh, coreComponents.Hash, mb1)

		metaBlock := &block.MetaBlock{
			Nonce:                  1,
			Round:                  1,
			PrevHash:               hash,
			AccumulatedFees:        big.NewInt(0),
			AccumulatedFeesInEpoch: big.NewInt(0),
			DeveloperFees:          big.NewInt(0),
			DevFeesInEpoch:         big.NewInt(0),
			TxCount:                1,
			MiniBlockHeaders: []block.MiniBlockHeader{
				{
					Hash:            mbHash,
					SenderShardID:   core.MetachainShardId,
					ReceiverShardID: 1,
					Type:            block.TxBlock,
					TxCount:         1,
				},
			},
		}

		body := &block.Body{
			MiniBlocks: []*block.MiniBlock{
				mb1,
			},
		}

		err := mp.ProcessBlock(metaBlock, body, func() time.Duration { return time.Second })
		require.Nil(t, err)
	})

	t.Run("non epoch start should not have rewards mb", func(t *testing.T) {
		mb1 := &block.MiniBlock{
			TxHashes:        [][]byte{[]byte("txHash1")},
			SenderShardID:   core.MetachainShardId,
			ReceiverShardID: 1,
			Type:            block.RewardsBlock,
		}

		mbHash, _ := core.CalculateHash(coreComponents.IntMarsh, coreComponents.Hash, mb1)

		metaBlock := &block.MetaBlock{
			Nonce:                  1,
			Round:                  1,
			PrevHash:               hash,
			AccumulatedFees:        big.NewInt(0),
			AccumulatedFeesInEpoch: big.NewInt(0),
			DeveloperFees:          big.NewInt(0),
			DevFeesInEpoch:         big.NewInt(0),
			TxCount:                1,
			MiniBlockHeaders: []block.MiniBlockHeader{
				{
					Hash:            mbHash,
					SenderShardID:   core.MetachainShardId,
					ReceiverShardID: 1,
					Type:            block.RewardsBlock,
					TxCount:         1,
				},
			},
		}

		body := &block.Body{
			MiniBlocks: []*block.MiniBlock{
				mb1,
			},
		}

		err := mp.ProcessBlock(metaBlock, body, func() time.Duration { return time.Second })
		require.Equal(t, process.ErrInvalidMiniBlockType, err)
	})

	t.Run("non epoch start should not have peer mb", func(t *testing.T) {
		mb1 := &block.MiniBlock{
			TxHashes:        [][]byte{[]byte("txHash1")},
			SenderShardID:   core.MetachainShardId,
			ReceiverShardID: 1,
			Type:            block.PeerBlock,
		}

		mbHash, _ := core.CalculateHash(coreComponents.IntMarsh, coreComponents.Hash, mb1)

		metaBlock := &block.MetaBlock{
			Nonce:                  1,
			Round:                  1,
			PrevHash:               hash,
			AccumulatedFees:        big.NewInt(0),
			AccumulatedFeesInEpoch: big.NewInt(0),
			DeveloperFees:          big.NewInt(0),
			DevFeesInEpoch:         big.NewInt(0),
			TxCount:                1,
			MiniBlockHeaders: []block.MiniBlockHeader{
				{
					Hash:            mbHash,
					SenderShardID:   core.MetachainShardId,
					ReceiverShardID: 1,
					Type:            block.PeerBlock,
					TxCount:         1,
				},
			},
		}

		body := &block.Body{
			MiniBlocks: []*block.MiniBlock{
				mb1,
			},
		}

		err := mp.ProcessBlock(metaBlock, body, func() time.Duration { return time.Second })
		require.Equal(t, process.ErrInvalidMiniBlockType, err)
	})

	t.Run("epoch start should have rewards or peer mb", func(t *testing.T) {
		mb1 := &block.MiniBlock{
			TxHashes:        [][]byte{[]byte("txHash1")},
			SenderShardID:   core.MetachainShardId,
			ReceiverShardID: 1,
			Type:            block.RewardsBlock,
		}
		mb2 := &block.MiniBlock{
			TxHashes:        [][]byte{[]byte("txHash2")},
			SenderShardID:   core.MetachainShardId,
			ReceiverShardID: core.AllShardId,
			Type:            block.PeerBlock,
		}

		mbHash, _ := core.CalculateHash(coreComponents.IntMarsh, coreComponents.Hash, mb1)
		mbHash2, _ := core.CalculateHash(coreComponents.IntMarsh, coreComponents.Hash, mb2)

		metaBlock := &block.MetaBlock{
			Nonce:                  1,
			Round:                  1,
			PrevHash:               hash,
			AccumulatedFees:        big.NewInt(0),
			AccumulatedFeesInEpoch: big.NewInt(0),
			DeveloperFees:          big.NewInt(0),
			DevFeesInEpoch:         big.NewInt(0),
			TxCount:                1,
			MiniBlockHeaders: []block.MiniBlockHeader{
				{
					Hash:            mbHash,
					SenderShardID:   core.MetachainShardId,
					ReceiverShardID: 1,
					Type:            block.RewardsBlock,
					TxCount:         1,
				},
				{
					Hash:            mbHash2,
					SenderShardID:   core.MetachainShardId,
					ReceiverShardID: core.AllShardId,
					Type:            block.PeerBlock,
					TxCount:         1,
				},
			},
			EpochStart: block.EpochStart{
				LastFinalizedHeaders: []block.EpochStartShardData{
					{
						ShardID: 1,
					},
				},
			},
		}

		body := &block.Body{
			MiniBlocks: []*block.MiniBlock{
				mb1,
				mb2,
			},
		}

		err := mp.ProcessBlock(metaBlock, body, func() time.Duration { return time.Second })
		require.Nil(t, err)
	})

	t.Run("epoch start should not have other mb types", func(t *testing.T) {
		mb1 := &block.MiniBlock{
			TxHashes:        [][]byte{[]byte("txHash1")},
			SenderShardID:   core.MetachainShardId,
			ReceiverShardID: 1,
			Type:            block.TxBlock,
		}
		mb2 := &block.MiniBlock{
			TxHashes:        [][]byte{[]byte("txHash2")},
			SenderShardID:   core.MetachainShardId,
			ReceiverShardID: 1,
			Type:            block.ReceiptBlock,
		}

		mbHash, _ := core.CalculateHash(coreComponents.IntMarsh, coreComponents.Hash, mb1)
		mbHash2, _ := core.CalculateHash(coreComponents.IntMarsh, coreComponents.Hash, mb2)

		metaBlock := &block.MetaBlock{
			Nonce:                  1,
			Round:                  1,
			PrevHash:               hash,
			AccumulatedFees:        big.NewInt(0),
			AccumulatedFeesInEpoch: big.NewInt(0),
			DeveloperFees:          big.NewInt(0),
			DevFeesInEpoch:         big.NewInt(0),
			TxCount:                1,
			MiniBlockHeaders: []block.MiniBlockHeader{
				{
					Hash:            mbHash,
					SenderShardID:   core.MetachainShardId,
					ReceiverShardID: 1,
					Type:            block.TxBlock,
					TxCount:         1,
				},
				{
					Hash:            mbHash2,
					SenderShardID:   core.MetachainShardId,
					ReceiverShardID: 1,
					Type:            block.ReceiptBlock,
					TxCount:         1,
				},
			},
			EpochStart: block.EpochStart{
				LastFinalizedHeaders: []block.EpochStartShardData{
					{
						ShardID: 1,
					},
				},
			},
		}

		body := &block.Body{
			MiniBlocks: []*block.MiniBlock{
				mb1,
				mb2,
			},
		}

		err := mp.ProcessBlock(metaBlock, body, func() time.Duration { return time.Second })
		require.Equal(t, process.ErrInvalidMiniBlockType, err)
	})
}

// ------- CommitBlock

func TestMetaProcessor_CommitBlockMarshalizerFailForHeaderShouldErr(t *testing.T) {
	t.Parallel()

	accounts := &stateMock.AccountsStub{
		RevertToSnapshotCalled: func(snapshot int) error {
			return nil
		},
	}
	errMarshalizer := errors.New("failure")
	hdr := createMetaBlockHeader()
	body := &block.Body{}
	marshalizer := &mock.MarshalizerStub{
		MarshalCalled: func(obj interface{}) (i []byte, e error) {
			if reflect.DeepEqual(obj, hdr) {
				return nil, errMarshalizer
			}

			return []byte("obj"), nil
		},
		UnmarshalCalled: func(obj interface{}, buff []byte) error {
			return nil
		},
	}

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	coreComponents.IntMarsh = marshalizer
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.AccountsDB[state.UserAccountsState] = accounts
	mp, _ := processBlock.NewMetaProcessor(arguments)
	expectedFirstNonce := core.OptionalUint64{
		HasValue: false,
	}
	assert.Equal(t, expectedFirstNonce, mp.NonceOfFirstCommittedBlock())
	err := mp.CommitBlock(hdr, body)

	assert.Equal(t, errMarshalizer, err)
	assert.Equal(t, expectedFirstNonce, mp.NonceOfFirstCommittedBlock())
}

func TestMetaProcessor_CommitBlockStorageFailsForHeaderShouldNotReturnError(t *testing.T) {
	t.Parallel()

	wasCalled := false
	errPersister := errors.New("failure")
	marshalizer := &mock.MarshalizerMock{}
	accounts := &stateMock.AccountsStub{
		CommitCalled: func() (i []byte, e error) {
			return nil, nil
		},
		RootHashCalled: func() ([]byte, error) {
			return []byte("root hash"), nil
		},
	}
	hdr := createMetaBlockHeader()
	body := &block.Body{}
	wg := sync.WaitGroup{}
	wg.Add(1)
	hdrUnit := &storageStubs.StorerStub{
		PutCalled: func(key, data []byte) error {
			wasCalled = true
			wg.Done()
			return errPersister
		},
		GetCalled: func(key []byte) (i []byte, e error) {
			hdrBuff, _ := marshalizer.Marshal(&block.MetaBlock{})
			return hdrBuff, nil
		},
	}
	store := initStore()
	store.AddStorer(dataRetriever.MetaBlockUnit, hdrUnit)
	blkc, _ := blockchain.NewMetaChain(&statusHandlerMock.AppStatusHandlerStub{})
	genesisHeader := &block.MetaBlock{Nonce: 0}
	_ = blkc.SetGenesisHeader(genesisHeader)

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	coreComponents.Hash = &hashingMocks.HasherMock{}

	dataComponents.Storage = store
	dataComponents.BlockChain = blkc
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.AccountsDB[state.UserAccountsState] = accounts
	arguments.AccountsDB[state.PeerAccountsState] = accounts
	arguments.ForkDetector = &mock.ForkDetectorMock{
		AddHeaderCalled: func(header data.HeaderHandler, hash []byte, state process.BlockHeaderState, selfNotarizedHeaders []data.HeaderHandler, selfNotarizedHeadersHashes [][]byte) error {
			return nil
		},
		GetHighestFinalBlockNonceCalled: func() uint64 {
			return 0
		},
	}
	blockTrackerMock := mock.NewBlockTrackerMock(bootstrapComponents.ShardCoordinator(), createGenesisBlocks(bootstrapComponents.ShardCoordinator()))
	blockTrackerMock.GetCrossNotarizedHeaderCalled = func(shardID uint32, offset uint64) (data.HeaderHandler, []byte, error) {
		return &block.Header{}, []byte("hash"), nil
	}
	blockTrackerMock.GetLastSelfNotarizedHeaderCalled = func(shardID uint32) (data.HeaderHandler, []byte, error) {
		return &block.MetaBlock{Nonce: 1}, []byte("hash"), nil
	}
	arguments.BlockTracker = blockTrackerMock
	arguments.StateAccessesCollector = &stateMock.StateAccessesCollectorStub{}
	mp, _ := processBlock.NewMetaProcessor(arguments)

	processHandler := arguments.CoreComponents.ProcessStatusHandler()
	mockProcessHandler := processHandler.(*testscommon.ProcessStatusHandlerStub)
	busyIdleCalled := make([]string, 0)
	mockProcessHandler.SetIdleCalled = func() {
		busyIdleCalled = append(busyIdleCalled, idleIdentifier)
	}
	mockProcessHandler.TrySetBusyCalled = func(reason string) bool {
		busyIdleCalled = append(busyIdleCalled, busyIdentifier)
		return true
	}

	arguments.HeadersForBlock.AddHeaderUsedInBlock("hdr_hash1", &block.Header{})
	expectedFirstNonce := core.OptionalUint64{
		HasValue: false,
	}
	assert.Equal(t, expectedFirstNonce, mp.NonceOfFirstCommittedBlock())
	err := mp.CommitBlock(hdr, body)
	wg.Wait()
	assert.True(t, wasCalled)
	assert.Nil(t, err)
	assert.Equal(t, []string{busyIdentifier, idleIdentifier}, busyIdleCalled) // the order is important

	expectedFirstNonce.HasValue = true
	expectedFirstNonce.Value = hdr.Nonce
	assert.Equal(t, expectedFirstNonce, mp.NonceOfFirstCommittedBlock())
}

func TestMetaProcessor_CommitBlockNoTxInPoolShouldErr(t *testing.T) {
	t.Parallel()

	mdp := initDataPool()
	hdr := createMetaBlockHeader()
	body := &block.Body{}
	accounts := &stateMock.AccountsStub{
		RevertToSnapshotCalled: func(snapshot int) error {
			return nil
		},
		CommitCalled: func() ([]byte, error) {
			return nil, nil
		},
	}
	fd := &mock.ForkDetectorMock{}
	hasher := &mock.HasherStub{}
	store := initStore()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.DataPool = mdp
	dataComponents.Storage = store
	coreComponents.Hash = hasher
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.AccountsDB[state.UserAccountsState] = accounts
	arguments.ForkDetector = fd
	mp, _ := processBlock.NewMetaProcessor(arguments)

	mdp.HeadersCalled = func() dataRetriever.HeadersPool {
		return &mock.HeadersCacherStub{
			MaxSizeCalled: func() int {
				return 1000
			},
		}
	}

	err := mp.CommitBlock(hdr, body)
	assert.True(t, errors.Is(err, process.ErrMissingHeader))
}

func TestMetaProcessor_CommitBlockOkValsShouldWork(t *testing.T) {
	t.Parallel()

	commitCalled := false
	mdp := initDataPool()
	rootHash := []byte("rootHash")
	hdr := createMetaBlockHeader()
	hdr.PubKeysBitmap = []byte{0b11111111}
	body := &block.Body{}
	accounts := &stateMock.AccountsStub{
		CommitCalled: func() (i []byte, e error) {
			commitCalled = true
			return rootHash, nil
		},
		RootHashCalled: func() ([]byte, error) {
			return rootHash, nil
		},
	}
	forkDetectorAddCalled := false
	fd := &mock.ForkDetectorMock{
		AddHeaderCalled: func(header data.HeaderHandler, hash []byte, state process.BlockHeaderState, selfNotarizedHeaders []data.HeaderHandler, selfNotarizedHeadersHashes [][]byte) error {
			if header == hdr {
				forkDetectorAddCalled = true
				return nil
			}

			return errors.New("should have not got here")
		},
		GetHighestFinalBlockNonceCalled: func() uint64 {
			return 0
		},
	}
	blockHeaderUnit := &storageStubs.StorerStub{
		PutCalled: func(key, data []byte) error {
			return nil
		},
	}
	store := initStore()
	store.AddStorer(dataRetriever.BlockHeaderUnit, blockHeaderUnit)

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.DataPool = mdp
	dataComponents.Storage = store
	dataComponents.BlockChain = &testscommon.ChainHandlerStub{
		GetGenesisHeaderCalled: func() data.HeaderHandler {
			return &block.Header{Nonce: 0}
		},
	}

	coreComponents.Hash = &hashingMocks.HasherMock{}
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.AccountsDB[state.UserAccountsState] = accounts
	arguments.AccountsDB[state.PeerAccountsState] = accounts
	arguments.ForkDetector = fd
	blockTrackerMock := mock.NewBlockTrackerMock(bootstrapComponents.ShardCoordinator(), createGenesisBlocks(bootstrapComponents.ShardCoordinator()))
	blockTrackerMock.GetCrossNotarizedHeaderCalled = func(shardID uint32, offset uint64) (data.HeaderHandler, []byte, error) {
		return &block.Header{}, []byte("hash"), nil
	}
	blockTrackerMock.GetLastSelfNotarizedHeaderCalled = func(shardID uint32) (data.HeaderHandler, []byte, error) {
		return &block.MetaBlock{Nonce: 1}, []byte("hash"), nil
	}
	arguments.BlockTracker = blockTrackerMock
	resetCountersForManagedBlockSignerCalled := false
	arguments.SentSignaturesTracker = &testscommon.SentSignatureTrackerStub{
		ResetCountersForManagedBlockSignerCalled: func(signerPk []byte) {
			resetCountersForManagedBlockSignerCalled = true
		},
	}
	arguments.StateAccessesCollector = &stateMock.StateAccessesCollectorStub{}
	pauseExecutionCalled := false
	arguments.ExecutionManager = &processMocks.ExecutionManagerMock{
		PauseExecutionCalled: func() {
			pauseExecutionCalled = true
		},
	}
	gracefulStopCutoffCalled := false
	arguments.BlockProcessingCutoffHandler = &testscommon.BlockProcessingCutoffStub{
		HandleGracefulStopCutoffCalled: func(header data.HeaderHandler, beforeStop func()) {
			require.Equal(t, hdr, header)
			beforeStop()
			gracefulStopCutoffCalled = true
		},
	}

	mp, _ := processBlock.NewMetaProcessor(arguments)

	debuggerMethodWasCalled := false
	debugger := &testscommon.ProcessDebuggerStub{
		SetLastCommittedBlockRoundCalled: func(round uint64) {
			assert.Equal(t, hdr.Round, round)
			debuggerMethodWasCalled = true
		},
	}

	err := mp.SetProcessDebugger(nil)
	assert.Equal(t, process.ErrNilProcessDebugger, err)

	err = mp.SetProcessDebugger(debugger)
	assert.Nil(t, err)

	mdp.HeadersCalled = func() dataRetriever.HeadersPool {
		cs := &mock.HeadersCacherStub{}
		cs.RegisterHandlerCalled = func(i func(header data.HeaderHandler, key []byte)) {
		}
		cs.GetHeaderByHashCalled = func(hash []byte) (handler data.HeaderHandler, e error) {
			return &block.Header{}, nil
		}
		cs.LenCalled = func() int {
			return 0
		}
		cs.MaxSizeCalled = func() int {
			return 1000
		}
		cs.NoncesCalled = func(shardId uint32) []uint64 {
			return nil
		}
		return cs
	}

	arguments.HeadersForBlock.AddHeaderUsedInBlock("hdr_hash1", &block.Header{})
	err = mp.CommitBlock(hdr, body)
	assert.Nil(t, err)
	assert.True(t, forkDetectorAddCalled)
	assert.True(t, debuggerMethodWasCalled)
	assert.True(t, resetCountersForManagedBlockSignerCalled)
	assert.True(t, commitCalled)
	assert.True(t, gracefulStopCutoffCalled)
	assert.True(t, pauseExecutionCalled)
	// this should sleep as there is an async call to display current header and block in CommitBlock
	time.Sleep(time.Second)
}

func TestMetaProcessor_ApplyBodyToHeaderShouldWork(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.DataPool = initDataPool()
	dataComponents.Storage = initStore()
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
		JournalLenCalled: func() int {
			return 0
		},
		RootHashCalled: func() ([]byte, error) {
			return []byte("root"), nil
		},
	}

	mp, _ := processBlock.NewMetaProcessor(arguments)

	hdr := &block.MetaBlock{}
	_, err := mp.ApplyBodyToHeader(hdr, &block.Body{})
	assert.Nil(t, err)
}

func TestMetaProcessor_ApplyBodyToHeaderShouldSetEpochStart(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.DataPool = initDataPool()
	dataComponents.Storage = initStore()
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
		JournalLenCalled: func() int {
			return 0
		},
		RootHashCalled: func() ([]byte, error) {
			return []byte("root"), nil
		},
	}

	mp, _ := processBlock.NewMetaProcessor(arguments)

	metaBlk := &block.MetaBlock{TimeStamp: 12345}
	body := &block.Body{MiniBlocks: []*block.MiniBlock{{Type: 0}}}
	_, err := mp.ApplyBodyToHeader(metaBlk, body)
	assert.Nil(t, err)
}

func TestMetaProcessor_CommitBlockShouldRevertCurrentBlockWhenErr(t *testing.T) {
	t.Parallel()

	// set accounts dirty
	journalEntries := 3
	revToSnapshot := func(snapshot int) error {
		journalEntries = 0
		return nil
	}

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.DataPool = initDataPool()
	dataComponents.Storage = initStore()
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
		RevertToSnapshotCalled: revToSnapshot,
	}
	mp, _ := processBlock.NewMetaProcessor(arguments)

	err := mp.CommitBlock(&block.MetaBlock{
		Nonce: 100,
	}, &block.Body{})
	assert.NotNil(t, err)
	assert.Equal(t, 0, journalEntries)
}

func TestMetaProcessor_RevertStateRevertPeerStateFailsShouldErr(t *testing.T) {
	expectedErr := errors.New("err")
	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.DataPool = initDataPool()
	dataComponents.Storage = initStore()
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{}
	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
		RecreateTrieCalled: func(rootHash common.RootHashHolder) error {
			return nil
		},
	}
	arguments.ValidatorStatisticsProcessor = &testscommon.ValidatorStatisticsProcessorStub{
		RevertPeerStateCalled: func(header data.MetaHeaderHandler) error {
			return expectedErr
		},
	}
	mp, err := processBlock.NewMetaProcessor(arguments)
	require.Nil(t, err)
	require.NotNil(t, mp)

	hdr := block.MetaBlock{Nonce: 37}
	err = mp.RevertStateToBlock(&hdr, hdr.RootHash)
	require.Equal(t, expectedErr, err)
}

func TestMetaProcessor_RevertStateShouldWork(t *testing.T) {
	recreateTrieWasCalled := false
	revertePeerStateWasCalled := false

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.DataPool = initDataPool()
	dataComponents.Storage = initStore()
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
		RecreateTrieCalled: func(rootHash common.RootHashHolder) error {
			recreateTrieWasCalled = true
			return nil
		},
	}
	arguments.ValidatorStatisticsProcessor = &testscommon.ValidatorStatisticsProcessorStub{
		RevertPeerStateCalled: func(header data.MetaHeaderHandler) error {
			revertePeerStateWasCalled = true
			return nil
		},
	}
	mp, _ := processBlock.NewMetaProcessor(arguments)

	hdr := block.MetaBlock{Nonce: 37}
	err := mp.RevertStateToBlock(&hdr, hdr.RootHash)
	assert.Nil(t, err)
	assert.True(t, revertePeerStateWasCalled)
	assert.True(t, recreateTrieWasCalled)
}

func TestMetaProcessor_MarshalizedDataToBroadcastShouldWork(t *testing.T) {
	t.Parallel()

	marshaller := &mock.MarshalizerMock{
		Fail: false,
	}

	selfShardID := uint32(1)
	otherShardID := uint32(2)

	mb1 := &block.MiniBlock{
		TxHashes:        [][]byte{[]byte("txHash1")},
		ReceiverShardID: otherShardID,
		SenderShardID:   selfShardID,
	}
	marshalledMb, _ := marshaller.Marshal(mb1)

	t.Run("should work before header v3", func(t *testing.T) {
		t.Parallel()

		shardCoordinator := testscommon.NewMultiShardsCoordinatorMock(3)
		shardCoordinator.CurrentShard = selfShardID

		mb1 := &block.MiniBlock{
			TxHashes:        [][]byte{[]byte("txHash1")},
			ReceiverShardID: otherShardID,
			SenderShardID:   selfShardID,
		}

		expectedBody := &block.Body{MiniBlocks: []*block.MiniBlock{mb1}}
		expectedBodyMarshalled, _ := marshaller.Marshal(expectedBody)

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		bootstrapComponents.Coordinator = shardCoordinator
		coreComponents.IntMarsh = marshaller

		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		mp, _ := processBlock.NewMetaProcessor(arguments)

		body := &block.Body{
			MiniBlocks: []*block.MiniBlock{
				{
					TxHashes:        [][]byte{[]byte("txHash1")},
					ReceiverShardID: otherShardID,
					SenderShardID:   selfShardID,
				},
			},
		}
		header := &block.MetaBlock{}

		msh, mstx, err := mp.MarshalizedDataToBroadcast(nil, header, body)
		require.Nil(t, err)

		require.Nil(t, msh[selfShardID])
		require.Equal(t, expectedBodyMarshalled, msh[otherShardID])
		require.NotNil(t, mstx)
	})

	t.Run("should work with header v3", func(t *testing.T) {
		t.Parallel()

		shardCoordinator := testscommon.NewMultiShardsCoordinatorMock(3)
		shardCoordinator.CurrentShard = selfShardID

		expectedBody := &block.Body{MiniBlocks: []*block.MiniBlock{mb1}}
		expectedBodyMarshalled, _ := marshaller.Marshal(expectedBody)

		executedMBs := &cache.CacherStub{
			GetCalled: func(key []byte) (value interface{}, ok bool) {
				return marshalledMb, true
			},
		}
		dataPool := initDataPool()
		dataPool.ExecutedMiniBlocksCalled = func() storage.Cacher {
			return executedMBs
		}

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createComponentHolderMocks()
		bootstrapComponents.Coordinator = shardCoordinator
		dataComponents.DataPool = dataPool
		coreComponents.IntMarsh = marshaller

		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		mp, _ := processBlock.NewMetaProcessor(arguments)

		executionResults := []*block.MetaExecutionResult{
			{
				MiniBlockHeaders: []block.MiniBlockHeader{
					{
						Hash:            []byte("mbHash1"),
						ReceiverShardID: otherShardID,
						SenderShardID:   selfShardID,
					},
				},
			},
		}
		header := &block.MetaBlockV3{
			ExecutionResults: executionResults,
		}

		msh, mstx, err := mp.MarshalizedDataToBroadcast([]byte("hash"), header, &block.Body{})
		require.Nil(t, err)

		require.Nil(t, msh[selfShardID])
		require.Equal(t, expectedBodyMarshalled, msh[otherShardID])
		require.NotNil(t, mstx)
	})
}

// ------- createShardInfo

func TestMetaProcessor_CreateShardInfoShouldWorkNoHdrAddataRetrieverMockdedNotValid(t *testing.T) {
	t.Parallel()

	pool := dataRetrieverMock.NewPoolsHolderMock()
	// we will have a 3 hdrs in pool
	hdrHash1 := []byte("hdr hash 1")
	hdrHash2 := []byte("hdr hash 2")
	hdrHash3 := []byte("hdr hash 3")

	mbHash1 := []byte("mb hash 1")
	mbHash2 := []byte("mb hash 2")
	mbHash3 := []byte("mb hash 3")

	miniBlockHeader1 := block.MiniBlockHeader{Hash: mbHash1}
	miniBlockHeader2 := block.MiniBlockHeader{Hash: mbHash2}
	miniBlockHeader3 := block.MiniBlockHeader{Hash: mbHash3}

	miniBlockHeaders1 := make([]block.MiniBlockHeader, 0)
	miniBlockHeaders1 = append(miniBlockHeaders1, miniBlockHeader1)
	miniBlockHeaders1 = append(miniBlockHeaders1, miniBlockHeader2)
	miniBlockHeaders1 = append(miniBlockHeaders1, miniBlockHeader3)

	miniBlockHeaders2 := make([]block.MiniBlockHeader, 0)
	miniBlockHeaders2 = append(miniBlockHeaders2, miniBlockHeader1)
	miniBlockHeaders2 = append(miniBlockHeaders2, miniBlockHeader2)

	miniBlockHeaders3 := make([]block.MiniBlockHeader, 0)
	miniBlockHeaders3 = append(miniBlockHeaders3, miniBlockHeader1)

	// put the existing headers inside datapool
	pool.Headers().AddHeader(hdrHash1, &block.Header{
		Round:            1,
		Nonce:            45,
		ShardID:          0,
		MiniBlockHeaders: miniBlockHeaders1})
	pool.Headers().AddHeader(hdrHash2, &block.Header{
		Round:            2,
		Nonce:            45,
		ShardID:          1,
		MiniBlockHeaders: miniBlockHeaders2})
	pool.Headers().AddHeader(hdrHash3, &block.Header{
		Round:            3,
		Nonce:            45,
		ShardID:          2,
		MiniBlockHeaders: miniBlockHeaders3})

	noOfShards := uint32(5)
	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.DataPool = pool
	dataComponents.Storage = initStore()
	bootstrapComponents.Coordinator = mock.NewMultiShardsCoordinatorMock(noOfShards)
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
		RevertToSnapshotCalled: func(snapshot int) error {
			assert.Fail(t, "revert should have not been called")
			return nil
		},
		JournalLenCalled: func() int {
			return 0
		},
	}

	startHeaders := createGenesisBlocks(bootstrapComponents.ShardCoordinator())
	arguments.BlockTracker = mock.NewBlockTrackerMock(bootstrapComponents.ShardCoordinator(), startHeaders)
	mp, _ := processBlock.NewMetaProcessor(arguments)

	round := uint64(10)
	metaHdr := &block.MetaBlock{Round: round}
	shardInfo, err := mp.CreateShardInfo(metaHdr)
	assert.Nil(t, err)
	assert.Equal(t, 0, len(shardInfo))

	_, err = mp.CreateBlockBody(metaHdr, func() bool {
		return true
	})
	assert.Nil(t, err)
	shardInfo, err = mp.CreateShardInfo(metaHdr)
	assert.Nil(t, err)
	assert.Equal(t, 1, len(shardInfo))
}

func TestMetaProcessor_CreateShardInfoShouldWorkNoHdrAddedNotFinal(t *testing.T) {
	t.Parallel()

	pool := dataRetrieverMock.NewPoolsHolderMock()
	// we will have a 3 hdrs in pool
	hdrHash1 := []byte("hdr hash 1")
	hdrHash2 := []byte("hdr hash 2")
	hdrHash3 := []byte("hdr hash 3")

	mbHash1 := []byte("mb hash 1")
	mbHash2 := []byte("mb hash 2")
	mbHash3 := []byte("mb hash 3")

	miniBlockHeader1 := block.MiniBlockHeader{Hash: mbHash1}
	miniBlockHeader2 := block.MiniBlockHeader{Hash: mbHash2}
	miniBlockHeader3 := block.MiniBlockHeader{Hash: mbHash3}

	miniBlockHeaders1 := make([]block.MiniBlockHeader, 0)
	miniBlockHeaders1 = append(miniBlockHeaders1, miniBlockHeader1)
	miniBlockHeaders1 = append(miniBlockHeaders1, miniBlockHeader2)
	miniBlockHeaders1 = append(miniBlockHeaders1, miniBlockHeader3)

	miniBlockHeaders2 := make([]block.MiniBlockHeader, 0)
	miniBlockHeaders2 = append(miniBlockHeaders2, miniBlockHeader1)
	miniBlockHeaders2 = append(miniBlockHeaders2, miniBlockHeader2)

	miniBlockHeaders3 := make([]block.MiniBlockHeader, 0)
	miniBlockHeaders3 = append(miniBlockHeaders3, miniBlockHeader1)

	noOfShards := uint32(5)
	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.DataPool = pool
	dataComponents.Storage = initStore()
	bootstrapComponents.Coordinator = mock.NewMultiShardsCoordinatorMock(noOfShards)
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
		RevertToSnapshotCalled: func(snapshot int) error {
			assert.Fail(t, "revert should have not been called")
			return nil
		},
		JournalLenCalled: func() int {
			return 0
		},
	}

	startHeaders := createGenesisBlocks(bootstrapComponents.ShardCoordinator())
	arguments.BlockTracker = mock.NewBlockTrackerMock(bootstrapComponents.ShardCoordinator(), startHeaders)
	mp, _ := processBlock.NewMetaProcessor(arguments)

	haveTimeHandler := func() bool { return true }

	prevRandSeed := []byte("prevrand")
	notarizedHdrs := mp.NotarizedHdrs()
	setLastNotarizedHdr(noOfShards, 9, 44, prevRandSeed, notarizedHdrs, arguments.BlockTracker)

	// put the existing headers inside datapool
	prevHash, _ := mp.ComputeHeaderHash(mp.LastNotarizedHdrForShard(0).(*block.Header))
	hdr1 := &block.Header{
		Round:            10,
		Nonce:            45,
		ShardID:          0,
		PrevRandSeed:     prevRandSeed,
		PrevHash:         prevHash,
		MiniBlockHeaders: miniBlockHeaders1}
	pool.Headers().AddHeader(hdrHash1, hdr1)
	arguments.BlockTracker.AddTrackedHeader(hdr1, hdrHash1)

	prevHash, _ = mp.ComputeHeaderHash(mp.LastNotarizedHdrForShard(1).(*block.Header))
	hdr2 := &block.Header{
		Round:            20,
		Nonce:            45,
		ShardID:          1,
		PrevRandSeed:     prevRandSeed,
		PrevHash:         prevHash,
		MiniBlockHeaders: miniBlockHeaders2}
	pool.Headers().AddHeader(hdrHash2, hdr2)
	arguments.BlockTracker.AddTrackedHeader(hdr2, hdrHash2)

	prevHash, _ = mp.ComputeHeaderHash(mp.LastNotarizedHdrForShard(2).(*block.Header))
	hdr3 := &block.Header{
		Round:            30,
		Nonce:            45,
		ShardID:          2,
		PrevRandSeed:     prevRandSeed,
		PrevHash:         prevHash,
		MiniBlockHeaders: miniBlockHeaders3}
	pool.Headers().AddHeader(hdrHash3, hdr3)
	arguments.BlockTracker.AddTrackedHeader(hdr3, hdrHash3)

	mp.SetShardBlockFinality(0)
	round := uint64(40)
	metaHdr := &block.MetaBlock{Round: round}
	shardInfo, err := mp.CreateShardInfo(metaHdr)
	assert.Nil(t, err)
	assert.Equal(t, 0, len(shardInfo))

	_, err = mp.CreateBlockBody(metaHdr, haveTimeHandler)
	assert.Nil(t, err)
	shardInfo, err = mp.CreateShardInfo(metaHdr)
	assert.Nil(t, err)
	assert.Equal(t, 3, len(shardInfo))
}

func TestMetaProcessor_CreateShardInfoShouldWorkHdrsAdded(t *testing.T) {
	t.Parallel()

	pool := dataRetrieverMock.NewPoolsHolderMock()
	// we will have a 3 hdrs in pool
	hdrHash1 := []byte("hdr hash 1")
	hdrHash2 := []byte("hdr hash 2")
	hdrHash3 := []byte("hdr hash 3")

	hdrHash11 := []byte("hdr hash 11")
	hdrHash22 := []byte("hdr hash 22")
	hdrHash33 := []byte("hdr hash 33")

	mbHash1 := []byte("mb hash 1")
	mbHash2 := []byte("mb hash 2")
	mbHash3 := []byte("mb hash 3")

	miniBlockHeader1 := block.MiniBlockHeader{Hash: mbHash1}
	miniBlockHeader2 := block.MiniBlockHeader{Hash: mbHash2}
	miniBlockHeader3 := block.MiniBlockHeader{Hash: mbHash3}

	miniBlockHeaders1 := make([]block.MiniBlockHeader, 0)
	miniBlockHeaders1 = append(miniBlockHeaders1, miniBlockHeader1)
	miniBlockHeaders1 = append(miniBlockHeaders1, miniBlockHeader2)
	miniBlockHeaders1 = append(miniBlockHeaders1, miniBlockHeader3)

	miniBlockHeaders2 := make([]block.MiniBlockHeader, 0)
	miniBlockHeaders2 = append(miniBlockHeaders2, miniBlockHeader1)
	miniBlockHeaders2 = append(miniBlockHeaders2, miniBlockHeader2)

	miniBlockHeaders3 := make([]block.MiniBlockHeader, 0)
	miniBlockHeaders3 = append(miniBlockHeaders3, miniBlockHeader1)

	noOfShards := uint32(5)
	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.DataPool = pool
	dataComponents.Storage = initStore()
	bootstrapComponents.Coordinator = mock.NewMultiShardsCoordinatorMock(noOfShards)
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
		RevertToSnapshotCalled: func(snapshot int) error {
			assert.Fail(t, "revert should have not been called")
			return nil
		},
		JournalLenCalled: func() int {
			return 0
		},
	}
	startHeaders := createGenesisBlocks(bootstrapComponents.ShardCoordinator())
	arguments.BlockTracker = mock.NewBlockTrackerMock(bootstrapComponents.ShardCoordinator(), startHeaders)
	mp, _ := processBlock.NewMetaProcessor(arguments)

	haveTimeHandler := func() bool { return true }

	prevRandSeed := []byte("prevrand")
	currRandSeed := []byte("currrand")
	notarizedHdrs := mp.NotarizedHdrs()
	setLastNotarizedHdr(noOfShards, 9, 44, prevRandSeed, notarizedHdrs, arguments.BlockTracker)

	headers := make([]*block.Header, 0)

	// put the existing headers inside datapool

	// header shard 0
	prevHash, _ := mp.ComputeHeaderHash(mp.LastNotarizedHdrForShard(0).(*block.Header))
	headers = append(headers, &block.Header{
		Round:            10,
		Nonce:            45,
		ShardID:          0,
		PrevRandSeed:     prevRandSeed,
		RandSeed:         currRandSeed,
		PrevHash:         prevHash,
		MiniBlockHeaders: miniBlockHeaders1})

	prevHash, _ = mp.ComputeHeaderHash(headers[0])
	headers = append(headers, &block.Header{
		Round:            11,
		Nonce:            46,
		ShardID:          0,
		PrevRandSeed:     currRandSeed,
		RandSeed:         []byte("nextrand"),
		PrevHash:         prevHash,
		MiniBlockHeaders: miniBlockHeaders1})

	pool.Headers().AddHeader(hdrHash1, headers[0])
	pool.Headers().AddHeader(hdrHash11, headers[1])
	arguments.BlockTracker.AddTrackedHeader(headers[0], hdrHash1)

	// header shard 1
	prevHash, _ = mp.ComputeHeaderHash(mp.LastNotarizedHdrForShard(1).(*block.Header))
	headers = append(headers, &block.Header{
		Round:            10,
		Nonce:            45,
		ShardID:          1,
		PrevRandSeed:     prevRandSeed,
		RandSeed:         currRandSeed,
		PrevHash:         prevHash,
		MiniBlockHeaders: miniBlockHeaders2})

	prevHash, _ = mp.ComputeHeaderHash(headers[2])
	headers = append(headers, &block.Header{
		Round:            11,
		Nonce:            46,
		ShardID:          1,
		PrevRandSeed:     currRandSeed,
		RandSeed:         []byte("nextrand"),
		PrevHash:         prevHash,
		MiniBlockHeaders: miniBlockHeaders2})

	pool.Headers().AddHeader(hdrHash2, headers[2])
	pool.Headers().AddHeader(hdrHash22, headers[3])
	arguments.BlockTracker.AddTrackedHeader(headers[2], hdrHash2)

	// header shard 2
	prevHash, _ = mp.ComputeHeaderHash(mp.LastNotarizedHdrForShard(2).(*block.Header))
	headers = append(headers, &block.Header{
		Round:            10,
		Nonce:            45,
		ShardID:          2,
		PrevRandSeed:     prevRandSeed,
		RandSeed:         currRandSeed,
		PrevHash:         prevHash,
		MiniBlockHeaders: miniBlockHeaders3})

	prevHash, _ = mp.ComputeHeaderHash(headers[4])
	headers = append(headers, &block.Header{
		Round:            11,
		Nonce:            46,
		ShardID:          2,
		PrevRandSeed:     currRandSeed,
		RandSeed:         []byte("nextrand"),
		PrevHash:         prevHash,
		MiniBlockHeaders: miniBlockHeaders3})

	pool.Headers().AddHeader(hdrHash3, headers[4])
	pool.Headers().AddHeader(hdrHash33, headers[5])
	arguments.BlockTracker.AddTrackedHeader(headers[4], hdrHash3)

	mp.SetShardBlockFinality(1)
	round := uint64(15)
	metaHdr := &block.MetaBlock{Round: round}
	shardInfo, err := mp.CreateShardInfo(metaHdr)
	assert.Nil(t, err)
	assert.Equal(t, 0, len(shardInfo))

	_, err = mp.CreateBlockBody(metaHdr, haveTimeHandler)
	assert.Nil(t, err)
	shardInfo, err = mp.CreateShardInfo(metaHdr)
	assert.Nil(t, err)
	assert.Equal(t, 3, len(shardInfo))
}

func TestMetaProcessor_CreateShardInfoEmptyBlockHDRRoundTooHigh(t *testing.T) {
	t.Parallel()

	pool := dataRetrieverMock.NewPoolsHolderMock()
	// we will have a 3 hdrs in pool
	hdrHash1 := []byte("hdr hash 1")
	hdrHash2 := []byte("hdr hash 2")
	hdrHash3 := []byte("hdr hash 3")

	hdrHash11 := []byte("hdr hash 11")
	hdrHash22 := []byte("hdr hash 22")
	hdrHash33 := []byte("hdr hash 33")

	mbHash1 := []byte("mb hash 1")
	mbHash2 := []byte("mb hash 2")
	mbHash3 := []byte("mb hash 3")

	miniBlockHeader1 := block.MiniBlockHeader{Hash: mbHash1}
	miniBlockHeader2 := block.MiniBlockHeader{Hash: mbHash2}
	miniBlockHeader3 := block.MiniBlockHeader{Hash: mbHash3}

	miniBlockHeaders1 := make([]block.MiniBlockHeader, 0)
	miniBlockHeaders1 = append(miniBlockHeaders1, miniBlockHeader1)
	miniBlockHeaders1 = append(miniBlockHeaders1, miniBlockHeader2)
	miniBlockHeaders1 = append(miniBlockHeaders1, miniBlockHeader3)

	miniBlockHeaders2 := make([]block.MiniBlockHeader, 0)
	miniBlockHeaders2 = append(miniBlockHeaders2, miniBlockHeader1)
	miniBlockHeaders2 = append(miniBlockHeaders2, miniBlockHeader2)

	miniBlockHeaders3 := make([]block.MiniBlockHeader, 0)
	miniBlockHeaders3 = append(miniBlockHeaders3, miniBlockHeader1)

	noOfShards := uint32(5)
	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.DataPool = pool
	dataComponents.Storage = initStore()
	bootstrapComponents.Coordinator = mock.NewMultiShardsCoordinatorMock(noOfShards)
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
		RevertToSnapshotCalled: func(snapshot int) error {
			assert.Fail(t, "revert should have not been called")
			return nil
		},
		JournalLenCalled: func() int {
			return 0
		},
	}

	startHeaders := createGenesisBlocks(bootstrapComponents.ShardCoordinator())
	arguments.BlockTracker = mock.NewBlockTrackerMock(bootstrapComponents.ShardCoordinator(), startHeaders)
	mp, _ := processBlock.NewMetaProcessor(arguments)

	haveTimeHandler := func() bool { return true }

	prevRandSeed := []byte("prevrand")
	currRandSeed := []byte("currrand")
	notarizedHdrs := mp.NotarizedHdrs()
	setLastNotarizedHdr(noOfShards, 9, 44, prevRandSeed, notarizedHdrs, arguments.BlockTracker)

	headers := make([]*block.Header, 0)

	// put the existing headers inside datapool

	// header shard 0
	prevHash, _ := mp.ComputeHeaderHash(mp.LastNotarizedHdrForShard(0).(*block.Header))
	headers = append(headers, &block.Header{
		Round:            10,
		Nonce:            45,
		ShardID:          0,
		PrevRandSeed:     prevRandSeed,
		RandSeed:         currRandSeed,
		PrevHash:         prevHash,
		MiniBlockHeaders: miniBlockHeaders1})

	prevHash, _ = mp.ComputeHeaderHash(headers[0])
	headers = append(headers, &block.Header{
		Round:            11,
		Nonce:            46,
		ShardID:          0,
		PrevRandSeed:     currRandSeed,
		RandSeed:         []byte("nextrand"),
		PrevHash:         prevHash,
		MiniBlockHeaders: miniBlockHeaders1})

	pool.Headers().AddHeader(hdrHash1, headers[0])
	pool.Headers().AddHeader(hdrHash11, headers[1])
	arguments.BlockTracker.AddTrackedHeader(headers[0], hdrHash1)

	// header shard 1
	prevHash, _ = mp.ComputeHeaderHash(mp.LastNotarizedHdrForShard(1).(*block.Header))
	headers = append(headers, &block.Header{
		Round:            10,
		Nonce:            45,
		ShardID:          1,
		PrevRandSeed:     prevRandSeed,
		RandSeed:         currRandSeed,
		PrevHash:         prevHash,
		MiniBlockHeaders: miniBlockHeaders2})

	prevHash, _ = mp.ComputeHeaderHash(headers[2])
	headers = append(headers, &block.Header{
		Round:            11,
		Nonce:            46,
		ShardID:          1,
		PrevRandSeed:     currRandSeed,
		RandSeed:         []byte("nextrand"),
		PrevHash:         prevHash,
		MiniBlockHeaders: miniBlockHeaders2})

	pool.Headers().AddHeader(hdrHash2, headers[2])
	pool.Headers().AddHeader(hdrHash22, headers[3])
	arguments.BlockTracker.AddTrackedHeader(headers[2], hdrHash2)

	// header shard 2
	prevHash, _ = mp.ComputeHeaderHash(mp.LastNotarizedHdrForShard(2).(*block.Header))
	headers = append(headers, &block.Header{
		Round:            10,
		Nonce:            45,
		ShardID:          2,
		PrevRandSeed:     prevRandSeed,
		RandSeed:         currRandSeed,
		PrevHash:         prevHash,
		MiniBlockHeaders: miniBlockHeaders3})

	prevHash, _ = mp.ComputeHeaderHash(headers[4])
	headers = append(headers, &block.Header{
		Round:            11,
		Nonce:            46,
		ShardID:          2,
		PrevRandSeed:     currRandSeed,
		RandSeed:         []byte("nextrand"),
		PrevHash:         prevHash,
		MiniBlockHeaders: miniBlockHeaders3})

	pool.Headers().AddHeader(hdrHash3, headers[4])
	pool.Headers().AddHeader(hdrHash33, headers[5])
	arguments.BlockTracker.AddTrackedHeader(headers[4], hdrHash3)

	mp.SetShardBlockFinality(1)
	round := uint64(20)
	metaHdr := &block.MetaBlock{Round: round}
	shardInfo, err := mp.CreateShardInfo(metaHdr)
	assert.Nil(t, err)
	assert.Equal(t, 0, len(shardInfo))

	_, err = mp.CreateBlockBody(metaHdr, haveTimeHandler)
	assert.Nil(t, err)
	shardInfo, err = mp.CreateShardInfo(metaHdr)
	assert.Nil(t, err)
	assert.Equal(t, 3, len(shardInfo))
}

func TestMetaProcessor_RestoreBlockIntoPoolsShouldErrNilMetaBlockHeader(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.Storage = initStore()
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	mp, _ := processBlock.NewMetaProcessor(arguments)

	err := mp.RestoreBlockIntoPools(nil, nil)
	assert.NotNil(t, err)
	assert.Equal(t, err, process.ErrNilMetaBlockHeader)
}

func TestMetaProcessor_RestoreBlockIntoPoolsShouldWork(t *testing.T) {
	t.Parallel()

	pool := dataRetrieverMock.NewPoolsHolderMock()
	marshalizerMock := &mock.MarshalizerMock{}
	body := &block.Body{}
	hdr := block.Header{Nonce: 1}
	buffHdr, _ := marshalizerMock.Marshal(&hdr)
	hdrHash := []byte("hdr_hash1")

	store := &storageStubs.ChainStorerStub{
		GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
			return &storageStubs.StorerStub{
				RemoveCalled: func(key []byte) error {
					return nil
				},
				GetCalled: func(key []byte) ([]byte, error) {
					return buffHdr, nil
				},
			}, nil
		},
	}

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.DataPool = pool
	dataComponents.Storage = store
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	mp, _ := processBlock.NewMetaProcessor(arguments)

	mhdr := createMetaBlockHeader()

	err := mp.RestoreBlockIntoPools(mhdr, body)

	hdrFromPool, _ := pool.Headers().GetHeaderByHash(hdrHash)
	assert.Nil(t, err)
	assert.Equal(t, &hdr, hdrFromPool)
}

func TestMetaProcessor_RestoreBlockIntoPoolsV3ShouldWork(t *testing.T) {
	t.Parallel()

	pool := dataRetrieverMock.NewPoolsHolderMock()
	marshalizerMock := &mock.MarshalizerMock{}
	body := &block.Body{}
	hdr := block.Header{Nonce: 1}
	buffHdr, _ := marshalizerMock.Marshal(&hdr)
	hdrHash := []byte("hdr_hash1")

	removedKeysByUnit := make(map[dataRetriever.UnitType][][]byte)
	store := &storageStubs.ChainStorerStub{
		GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
			return &storageStubs.StorerStub{
				RemoveCalled: func(key []byte) error {
					removedKeysByUnit[unitType] = append(removedKeysByUnit[unitType], key)
					return nil
				},
				GetCalled: func(key []byte) ([]byte, error) {
					return buffHdr, nil
				},
			}, nil
		},
	}

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.DataPool = pool
	dataComponents.Storage = store
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	revertedHeaders := make([]data.HeaderHandler, 0)
	arguments.PendingMiniBlocksHandler = &mock.PendingMiniBlocksHandlerStub{
		RevertHeaderCalled: func(handler data.HeaderHandler) error {
			revertedHeaders = append(revertedHeaders, handler)
			return nil
		},
	}
	mp, _ := processBlock.NewMetaProcessor(arguments)

	// v3 meta blocks reference their notarized shard headers through the proposal shard info
	mhdr := &block.MetaBlockV3{
		Nonce: 10,
		ShardInfoProposal: []block.ShardDataProposal{
			{ShardID: 0, HeaderHash: hdrHash, Nonce: 1},
		},
	}

	err := mp.RestoreBlockIntoPools(mhdr, body)
	assert.Nil(t, err)

	hdrFromPool, _ := pool.Headers().GetHeaderByHash(hdrHash)
	assert.Equal(t, &hdr, hdrFromPool)
	assert.Len(t, removedKeysByUnit[dataRetriever.GetHdrNonceHashDataUnit(0)], 1)
	assert.Len(t, revertedHeaders, 1)
	assert.Equal(t, mhdr, revertedHeaders[0])
}

// pins the execution path contention plumbing: the context must carry the processed meta block's
// own round and proof state into checkShardHeaderContention
func TestMetaProcessor_CheckShardHeadersValidityContentionRegimes(t *testing.T) {
	t.Parallel()

	parentShardHash := []byte("parentShardHash")
	parentShard := &block.Header{ShardID: 0, Nonce: 10, Round: 10}
	// rounds 11-13 skipped after the parent -> contended
	contended := &block.Header{ShardID: 0, Nonce: 11, Round: 14, PrevHash: parentShardHash}
	metaParent := &block.MetaBlock{Nonce: 99}

	buildProcessor := func(t *testing.T, ownProofed bool) interface {
		CheckShardHeadersValidity(header *block.MetaBlock) (map[uint32]data.HeaderHandler, error)
	} {
		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		coreComponents.EnableRoundsHandlerField = testscommon.NewEnableRoundsHandlerStub(common.SupernovaRoundFlag)
		coreComponents.EnableEpochsHandlerField = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledCalled: func(flag core.EnableEpochFlag) bool {
				return flag == common.SupernovaFlag
			},
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
				return flag == common.SupernovaFlag
			},
		}
		if ph, ok := dataComponents.DataPool.(*dataRetrieverMock.PoolsHolderStub); ok {
			ph.HeadersCalled = func() dataRetriever.HeadersPool {
				return &mock.HeadersCacherStub{
					GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
						return metaParent, nil
					},
					GetHeaderByNonceAndShardIdCalled: func(hdrNonce uint64, shardID uint32) ([]data.HeaderHandler, [][]byte, error) {
						return nil, nil, errors.New("no headers")
					},
				}
			}
			ph.ProofsCalled = func() dataRetriever.ProofsPool {
				return &dataRetrieverMock.ProofsPoolMock{
					HasProofCalled: func(shardID uint32, headerHash []byte) bool { return ownProofed },
				}
			}
		}
		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.HeaderValidator = &processMocks.HeaderValidatorMock{
			IsHeaderConstructionValidCalled: func(currHdr, prevHdr data.HeaderHandler) error { return nil },
		}
		arguments.BlockTracker = &mock.BlockTrackerMock{
			GetLastCrossNotarizedHeaderCalled: func(shardID uint32) (data.HeaderHandler, []byte, error) {
				return parentShard, parentShardHash, nil
			},
			IsSettledCrossHeaderCalled: func(header data.HeaderHandler, headerHash []byte) bool {
				return false
			},
		}
		arguments.HeadersForBlock.AddHeaderUsedInBlock("contendedHash", contended)
		mp, err := processBlock.NewMetaProcessor(arguments)
		require.Nil(t, err)

		return mp
	}

	t.Run("unproofed inside the window rejects on the execution path", func(t *testing.T) {
		t.Parallel()

		mp := buildProcessor(t, false)
		metaHdr := &block.MetaBlock{Nonce: 100, Round: contended.Round + 2, PrevHash: []byte("metaParentHash")}

		_, err := mp.CheckShardHeadersValidity(metaHdr)
		require.ErrorIs(t, err, processBlock.ErrContendedHeaderInsideArbitrationWindow)
	})

	t.Run("own proof skips the contention on the execution path", func(t *testing.T) {
		t.Parallel()

		mp := buildProcessor(t, true)
		metaHdr := &block.MetaBlock{Nonce: 100, Round: contended.Round + 2, PrevHash: []byte("metaParentHash")}

		// contention superseded; the flow reaches the shard data comparison instead
		_, err := mp.CheckShardHeadersValidity(metaHdr)
		require.ErrorIs(t, err, process.ErrHeaderShardDataMismatch)
	})
}

// the trigger flag transitions at commit must be undone at restore, else the flag equality check on
// the verify path rejects the canonical sibling after an epoch boundary rollback
func TestMetaProcessor_RestoreBlockIntoPoolsRevertsEpochChangeProposed(t *testing.T) {
	t.Parallel()

	newProcessor := func(t *testing.T, flagCalls *[]bool) interface {
		RestoreBlockIntoPools(headerHandler data.HeaderHandler, bodyHandler data.BodyHandler) error
	} {
		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		dataComponents.Storage = initStore()
		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.EpochStartTrigger = &mock.EpochStartTriggerStub{
			SetEpochChangeProposedCalled: func(value bool) {
				*flagCalls = append(*flagCalls, value)
			},
		}
		mp, err := processBlock.NewMetaProcessor(arguments)
		require.Nil(t, err)

		return mp
	}

	epochStartData := block.EpochStart{
		LastFinalizedHeaders: []block.EpochStartShardData{{ShardID: 0}},
	}

	t.Run("v3 epoch start restore rearms the proposed flag", func(t *testing.T) {
		t.Parallel()

		flagCalls := make([]bool, 0)
		mp := newProcessor(t, &flagCalls)

		err := mp.RestoreBlockIntoPools(&block.MetaBlockV3{Nonce: 5, EpochStart: epochStartData}, &block.Body{})
		require.Nil(t, err)
		require.Equal(t, []bool{true}, flagCalls)
	})

	t.Run("v3 propose block restore clears the proposed flag", func(t *testing.T) {
		t.Parallel()

		flagCalls := make([]bool, 0)
		mp := newProcessor(t, &flagCalls)

		err := mp.RestoreBlockIntoPools(&block.MetaBlockV3{Nonce: 5, EpochChangeProposed: true}, &block.Body{})
		require.Nil(t, err)
		require.Equal(t, []bool{false}, flagCalls)
	})

	t.Run("plain v3 restore leaves the flag untouched", func(t *testing.T) {
		t.Parallel()

		flagCalls := make([]bool, 0)
		mp := newProcessor(t, &flagCalls)

		err := mp.RestoreBlockIntoPools(&block.MetaBlockV3{Nonce: 5}, &block.Body{})
		require.Nil(t, err)
		require.Empty(t, flagCalls)
	})

	t.Run("legacy epoch start restore leaves the flag untouched", func(t *testing.T) {
		t.Parallel()

		flagCalls := make([]bool, 0)
		mp := newProcessor(t, &flagCalls)

		err := mp.RestoreBlockIntoPools(&block.MetaBlock{Nonce: 5, EpochStart: epochStartData}, &block.Body{})
		require.Nil(t, err)
		require.Empty(t, flagCalls)
	})
}

func TestMetaProcessor_CreateLastNotarizedHdrs(t *testing.T) {
	t.Parallel()

	pool := dataRetrieverMock.NewPoolsHolderMock()
	noOfShards := uint32(5)
	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	coreComponents.Hash = &hashingMocks.HasherMock{}
	dataComponents.DataPool = pool
	dataComponents.Storage = initStore()
	bootstrapComponents.Coordinator = mock.NewMultiShardsCoordinatorMock(noOfShards)
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
		RevertToSnapshotCalled: func(snapshot int) error {
			assert.Fail(t, "revert should have not been called")
			return nil
		},
		JournalLenCalled: func() int {
			return 0
		},
	}

	startHeaders := createGenesisBlocks(bootstrapComponents.ShardCoordinator())
	arguments.BlockTracker = mock.NewBlockTrackerMock(bootstrapComponents.ShardCoordinator(), startHeaders)
	mp, _ := processBlock.NewMetaProcessor(arguments)

	prevRandSeed := []byte("prevrand")
	currRandSeed := []byte("currrand")
	notarizedHdrs := mp.NotarizedHdrs()
	firstNonce := uint64(44)
	setLastNotarizedHdr(noOfShards, 9, firstNonce, prevRandSeed, notarizedHdrs, arguments.BlockTracker)

	// put the existing headers inside datapool

	// header shard 0
	prevHash, _ := mp.ComputeHeaderHash(mp.LastNotarizedHdrForShard(0).(*block.Header))
	prevHdr := &block.Header{
		Round:        10,
		Nonce:        45,
		ShardID:      0,
		PrevRandSeed: prevRandSeed,
		RandSeed:     currRandSeed,
		PrevHash:     prevHash,
		RootHash:     []byte("prevRootHash")}

	prevHash, _ = mp.ComputeHeaderHash(prevHdr)
	currHdr := &block.Header{
		Round:        11,
		Nonce:        46,
		ShardID:      0,
		PrevRandSeed: currRandSeed,
		RandSeed:     []byte("nextrand"),
		PrevHash:     prevHash,
		RootHash:     []byte("currRootHash")}
	currHash, _ := mp.ComputeHeaderHash(currHdr)
	prevHash, _ = mp.ComputeHeaderHash(prevHdr)

	metaHdr := &block.MetaBlock{Round: 15}
	shDataCurr := block.ShardData{ShardID: 0, HeaderHash: currHash}
	metaHdr.ShardInfo = make([]block.ShardData, 0)
	metaHdr.ShardInfo = append(metaHdr.ShardInfo, shDataCurr)
	shDataPrev := block.ShardData{ShardID: 0, HeaderHash: prevHash}
	metaHdr.ShardInfo = append(metaHdr.ShardInfo, shDataPrev)

	// test header not in pool and defer called
	err := mp.SaveLastNotarizedHeader(metaHdr)
	assert.True(t, errors.Is(err, process.ErrMissingHeader))
	assert.Equal(t, firstNonce, mp.LastNotarizedHdrForShard(currHdr.ShardID).GetNonce())

	// wrong header type in pool and defer called
	pool.Headers().AddHeader(currHash, metaHdr)
	pool.Headers().AddHeader(prevHash, prevHdr)
	arguments.HeadersForBlock.AddHeaderUsedInBlock(string(currHash), metaHdr)
	arguments.HeadersForBlock.AddHeaderUsedInBlock(string(prevHash), prevHdr)

	err = mp.SaveLastNotarizedHeader(metaHdr)
	assert.Equal(t, process.ErrWrongTypeAssertion, err)
	assert.Equal(t, firstNonce, mp.LastNotarizedHdrForShard(currHdr.ShardID).GetNonce())

	// put headers in pool
	pool.Headers().AddHeader(currHash, currHdr)
	pool.Headers().AddHeader(prevHash, prevHdr)
	_ = mp.CreateBlockStarted()
	arguments.HeadersForBlock.AddHeaderUsedInBlock(string(currHash), currHdr)
	arguments.HeadersForBlock.AddHeaderUsedInBlock(string(prevHash), prevHdr)

	err = mp.SaveLastNotarizedHeader(metaHdr)
	assert.Nil(t, err)
	assert.Equal(t, currHdr, mp.LastNotarizedHdrForShard(currHdr.ShardID))
}

func TestMetaProcessor_saveLastNotarizedHeader(t *testing.T) {
	t.Parallel()

	t.Run("get headerV3 by hash error case", func(t *testing.T) {
		t.Parallel()

		headersPool := &poolMock.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				return nil, expectedErr
			},
		}
		pool := dataRetrieverMock.NewPoolsHolderMock()
		pool.SetHeadersPool(headersPool)

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		dataComponents.DataPool = pool
		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		mp, _ := processBlock.NewMetaProcessor(arguments)

		metaHdr := &block.MetaBlockV3{}
		shDataCurr := block.ShardDataProposal{HeaderHash: []byte("hash")}
		metaHdr.ShardInfoProposal = make([]block.ShardDataProposal, 0)
		metaHdr.ShardInfoProposal = append(metaHdr.ShardInfoProposal, shDataCurr)

		err := mp.SaveLastNotarizedHeader(metaHdr)
		require.Error(t, err, expectedErr)
	})
	t.Run("get headerV3 by hash from headers pool, should work", func(t *testing.T) {
		t.Parallel()

		hdr := &block.Header{}
		hdrHash := []byte("hash")

		wasCalledGetHeaderFromPool := false
		headersPool := &poolMock.HeadersPoolStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				wasCalledGetHeaderFromPool = true
				require.Equal(t, hdrHash, hash)
				return hdr, nil
			},
		}
		pool := dataRetrieverMock.NewPoolsHolderMock()
		pool.SetHeadersPool(headersPool)

		hdrsForCurrBlock := &testscommon.HeadersForBlockMock{
			GetHeaderInfoCalled: func(_ string) (headerForBlock.HeaderInfo, bool) {
				require.Fail(t, "should not be called for headerV3")
				return nil, false
			},
		}

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		dataComponents.DataPool = pool
		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.HeadersForBlock = hdrsForCurrBlock
		mp, _ := processBlock.NewMetaProcessor(arguments)

		pool.Headers().AddHeader(hdrHash, hdr)

		metaHdr := &block.MetaBlockV3{}
		shDataCurr := block.ShardDataProposal{HeaderHash: hdrHash}
		metaHdr.ShardInfoProposal = make([]block.ShardDataProposal, 0)
		metaHdr.ShardInfoProposal = append(metaHdr.ShardInfoProposal, shDataCurr)

		err := mp.SaveLastNotarizedHeader(metaHdr)
		require.NoError(t, err)
		require.True(t, wasCalledGetHeaderFromPool)
	})
}

func TestMetaProcessor_SaveLastNotarizedHeader_ReleasesImmunityForCommittedShardBlocks(t *testing.T) {
	t.Parallel()

	pool := dataRetrieverMock.NewPoolsHolderMock()
	noOfShards := uint32(3)
	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	coreComponents.Hash = &hashingMocks.HasherMock{}
	dataComponents.DataPool = pool
	dataComponents.Storage = initStore()
	bootstrapComponents.Coordinator = mock.NewMultiShardsCoordinatorMock(noOfShards)
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

	startHeaders := createGenesisBlocks(bootstrapComponents.ShardCoordinator())
	arguments.BlockTracker = mock.NewBlockTrackerMock(bootstrapComponents.ShardCoordinator(), startHeaders)

	received := make(map[uint32]uint64)
	var mu sync.Mutex
	arguments.MiniBlockTracker = &testscommon.MiniBlockTrackerStub{
		ReleaseImmunityForCommittedShardBlocksCalled: func(senderShard uint32, threshold uint64) {
			mu.Lock()
			received[senderShard] = threshold
			mu.Unlock()
		},
	}

	mp, err := processBlock.NewMetaProcessor(arguments)
	require.Nil(t, err)

	const baseNonce = uint64(44)
	setLastNotarizedHdr(noOfShards, 9, baseNonce, []byte("randseed"), mp.NotarizedHdrs(), arguments.BlockTracker)

	err = mp.SaveLastNotarizedHeader(&block.MetaBlock{})
	require.Nil(t, err)

	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, int(noOfShards), len(received), "every shard should receive a release")
	for shardID := uint32(0); shardID < noOfShards; shardID++ {
		require.Equal(t, baseNonce+1, received[shardID], "shard %d expected hdr.GetNonce()+1", shardID)
	}
}

func TestMetaProcessor_CheckShardHeadersValidity(t *testing.T) {
	t.Parallel()

	pool := dataRetrieverMock.NewPoolsHolderMock()
	noOfShards := uint32(5)
	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	coreComponents.Hash = &hashingMocks.HasherMock{}
	dataComponents.DataPool = pool
	dataComponents.Storage = initStore()
	bootstrapComponents.Coordinator = mock.NewMultiShardsCoordinatorMock(noOfShards)
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
		RevertToSnapshotCalled: func(snapshot int) error {
			assert.Fail(t, "revert should have not been called")
			return nil
		},
		JournalLenCalled: func() int {
			return 0
		},
	}

	startHeaders := createGenesisBlocks(bootstrapComponents.ShardCoordinator())
	arguments.BlockTracker = mock.NewBlockTrackerMock(bootstrapComponents.ShardCoordinator(), startHeaders)

	argsHeaderValidator := processBlock.ArgsHeaderValidator{
		Hasher:              coreComponents.Hash,
		Marshalizer:         coreComponents.InternalMarshalizer(),
		EnableEpochsHandler: coreComponents.EnableEpochsHandler(),
	}
	arguments.HeaderValidator, _ = processBlock.NewHeaderValidator(argsHeaderValidator)

	mp, _ := processBlock.NewMetaProcessor(arguments)

	prevRandSeed := []byte("prevrand")
	currRandSeed := []byte("currrand")
	notarizedHdrs := mp.NotarizedHdrs()
	setLastNotarizedHdr(noOfShards, 9, 44, prevRandSeed, notarizedHdrs, arguments.BlockTracker)

	// put the existing headers inside datapool

	// header shard 0
	prevHash, _ := mp.ComputeHeaderHash(mp.LastNotarizedHdrForShard(0).(*block.Header))
	prevHdr := &block.Header{
		Round:           10,
		Nonce:           45,
		ShardID:         0,
		PrevRandSeed:    prevRandSeed,
		RandSeed:        currRandSeed,
		PrevHash:        prevHash,
		RootHash:        []byte("prevRootHash"),
		AccumulatedFees: big.NewInt(0),
		DeveloperFees:   big.NewInt(0),
	}

	prevHash, _ = mp.ComputeHeaderHash(prevHdr)
	currHdr := &block.Header{
		Round:           11,
		Nonce:           46,
		ShardID:         0,
		PrevRandSeed:    currRandSeed,
		RandSeed:        []byte("nextrand"),
		PrevHash:        prevHash,
		RootHash:        []byte("currRootHash"),
		AccumulatedFees: big.NewInt(0),
		DeveloperFees:   big.NewInt(0),
	}
	currHash, _ := mp.ComputeHeaderHash(currHdr)
	pool.Headers().AddHeader(currHash, currHdr)
	prevHash, _ = mp.ComputeHeaderHash(prevHdr)
	pool.Headers().AddHeader(prevHash, prevHdr)
	wrongCurrHdr := &block.Header{
		Round:           11,
		Nonce:           48,
		ShardID:         0,
		PrevRandSeed:    currRandSeed,
		RandSeed:        []byte("nextrand"),
		PrevHash:        prevHash,
		RootHash:        []byte("currRootHash"),
		AccumulatedFees: big.NewInt(0),
		DeveloperFees:   big.NewInt(0),
	}
	wrongCurrHash, _ := mp.ComputeHeaderHash(wrongCurrHdr)
	pool.Headers().AddHeader(wrongCurrHash, wrongCurrHdr)

	metaHdr := &block.MetaBlock{Round: 20}
	shDataCurr := block.ShardData{ShardID: 0, HeaderHash: wrongCurrHash}
	metaHdr.ShardInfo = make([]block.ShardData, 0)
	metaHdr.ShardInfo = append(metaHdr.ShardInfo, shDataCurr)
	shDataPrev := block.ShardData{ShardID: 0, HeaderHash: prevHash}
	metaHdr.ShardInfo = append(metaHdr.ShardInfo, shDataPrev)

	arguments.HeadersForBlock.AddHeaderUsedInBlock(string(wrongCurrHash), wrongCurrHdr)
	arguments.HeadersForBlock.AddHeaderUsedInBlock(string(prevHash), prevHdr)

	_, err := mp.CheckShardHeadersValidity(metaHdr)
	assert.True(t, errors.Is(err, process.ErrWrongNonceInBlock))

	shDataCurr = block.ShardData{
		ShardID:         0,
		HeaderHash:      currHash,
		Round:           currHdr.Round,
		Nonce:           currHdr.Nonce,
		PrevRandSeed:    currHdr.PrevRandSeed,
		PrevHash:        currHdr.PrevHash,
		AccumulatedFees: big.NewInt(0),
		DeveloperFees:   big.NewInt(0),
		TxCount:         currHdr.TxCount,
	}
	metaHdr.ShardInfo = make([]block.ShardData, 0)
	metaHdr.ShardInfo = append(metaHdr.ShardInfo, shDataCurr)
	shDataPrev = block.ShardData{
		ShardID:         0,
		HeaderHash:      prevHash,
		Round:           prevHdr.Round,
		Nonce:           prevHdr.Nonce,
		PrevRandSeed:    prevHdr.PrevRandSeed,
		PrevHash:        prevHdr.PrevHash,
		AccumulatedFees: big.NewInt(0),
		DeveloperFees:   big.NewInt(0),
		TxCount:         prevHdr.TxCount,
	}
	metaHdr.ShardInfo = append(metaHdr.ShardInfo, shDataPrev)

	_ = mp.CreateBlockStarted()
	arguments.HeadersForBlock.AddHeaderUsedInBlock(string(currHash), currHdr)
	arguments.HeadersForBlock.AddHeaderUsedInBlock(string(prevHash), prevHdr)

	highestNonceHdrs, err := mp.CheckShardHeadersValidity(metaHdr)
	assert.Nil(t, err)
	assert.NotNil(t, highestNonceHdrs)
	assert.Equal(t, currHdr.Nonce, highestNonceHdrs[currHdr.ShardID].GetNonce())
}

func TestMetaProcessor_CheckShardHeadersValidityWrongNonceFromLastNoted(t *testing.T) {
	t.Parallel()

	pool := dataRetrieverMock.NewPoolsHolderMock()
	noOfShards := uint32(5)
	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.DataPool = pool
	dataComponents.Storage = initStore()
	bootstrapComponents.Coordinator = mock.NewMultiShardsCoordinatorMock(noOfShards)
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
		RevertToSnapshotCalled: func(snapshot int) error {
			assert.Fail(t, "revert should have not been called")
			return nil
		},
		JournalLenCalled: func() int {
			return 0
		},
	}

	startHeaders := createGenesisBlocks(bootstrapComponents.ShardCoordinator())
	arguments.BlockTracker = mock.NewBlockTrackerMock(bootstrapComponents.ShardCoordinator(), startHeaders)
	mp, _ := processBlock.NewMetaProcessor(arguments)

	prevRandSeed := []byte("prevrand")
	currRandSeed := []byte("currrand")
	notarizedHdrs := mp.NotarizedHdrs()
	setLastNotarizedHdr(noOfShards, 9, 44, prevRandSeed, notarizedHdrs, arguments.BlockTracker)

	// put the existing headers inside datapool
	currHdr := &block.Header{
		Round:        11,
		Nonce:        46,
		ShardID:      0,
		PrevRandSeed: currRandSeed,
		RandSeed:     []byte("nextrand"),
		PrevHash:     []byte("prevhash"),
		RootHash:     []byte("currRootHash")}
	currHash := []byte("currHash")
	pool.Headers().AddHeader(currHash, currHdr)
	metaHdr := &block.MetaBlock{Round: 20}

	shDataCurr := block.ShardData{ShardID: 0, HeaderHash: currHash}
	metaHdr.ShardInfo = make([]block.ShardData, 0)
	metaHdr.ShardInfo = append(metaHdr.ShardInfo, shDataCurr)

	arguments.HeadersForBlock.AddHeaderUsedInBlock(string(currHash), currHdr)

	highestNonceHdrs, err := mp.CheckShardHeadersValidity(metaHdr)
	assert.Nil(t, highestNonceHdrs)
	assert.True(t, errors.Is(err, process.ErrWrongNonceInBlock))
}

func TestMetaProcessor_CheckShardHeadersValidityRoundZeroLastNoted(t *testing.T) {
	t.Parallel()

	pool := dataRetrieverMock.NewPoolsHolderMock()

	noOfShards := uint32(5)
	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.DataPool = pool
	dataComponents.Storage = initStore()
	dataComponents.BlockChain, _ = blockchain.NewMetaChain(&statusHandlerMock.AppStatusHandlerStub{})
	_ = dataComponents.Blockchain().SetGenesisHeader(&block.MetaBlock{Nonce: 0})
	_ = dataComponents.Blockchain().SetCurrentBlockHeaderAndRootHash(&block.MetaBlock{Nonce: 1}, []byte("root hash"))
	bootstrapComponents.Coordinator = mock.NewMultiShardsCoordinatorMock(noOfShards)
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
		RevertToSnapshotCalled: func(snapshot int) error {
			assert.Fail(t, "revert should have not been called")
			return nil
		},
		JournalLenCalled: func() int {
			return 0
		},
	}

	startHeaders := createGenesisBlocks(bootstrapComponents.ShardCoordinator())
	arguments.BlockTracker = mock.NewBlockTrackerMock(bootstrapComponents.ShardCoordinator(), startHeaders)
	mp, _ := processBlock.NewMetaProcessor(arguments)

	prevRandSeed := startHeaders[0].GetRandSeed()
	currRandSeed := []byte("currrand")
	prevHash, _ := mp.ComputeHeaderHash(startHeaders[0])
	notarizedHdrs := mp.NotarizedHdrs()
	setLastNotarizedHdr(noOfShards, 0, 0, prevRandSeed, notarizedHdrs, arguments.BlockTracker)

	// put the existing headers inside datapool
	currHdr := &block.Header{
		Round:           1,
		Nonce:           1,
		ShardID:         0,
		PrevRandSeed:    prevRandSeed,
		RandSeed:        currRandSeed,
		PrevHash:        prevHash,
		RootHash:        []byte("currRootHash"),
		AccumulatedFees: big.NewInt(0),
		DeveloperFees:   big.NewInt(0),
	}
	currHash := []byte("currhash")
	metaHdr := &block.MetaBlock{Round: 20}

	shDataCurr := block.ShardData{
		ShardID:               0,
		HeaderHash:            currHash,
		Round:                 currHdr.Round,
		Nonce:                 currHdr.Nonce,
		PrevRandSeed:          currHdr.PrevRandSeed,
		PrevHash:              currHdr.PrevHash,
		AccumulatedFees:       big.NewInt(0),
		DeveloperFees:         big.NewInt(0),
		NumPendingMiniBlocks:  0,
		LastIncludedMetaNonce: 0,
		TxCount:               currHdr.TxCount,
	}
	metaHdr.ShardInfo = make([]block.ShardData, 0)
	metaHdr.ShardInfo = append(metaHdr.ShardInfo, shDataCurr)

	highestNonceHdrs, err := mp.CheckShardHeadersValidity(metaHdr)
	assert.Nil(t, err)
	assert.Equal(t, 0, len(highestNonceHdrs))
	assert.Nil(t, err)

	pool.Headers().AddHeader(currHash, currHdr)
	arguments.HeadersForBlock.AddHeaderUsedInBlock(string(currHash), currHdr)
	highestNonceHdrs, err = mp.CheckShardHeadersValidity(metaHdr)
	assert.NotNil(t, highestNonceHdrs)
	assert.Nil(t, err)
	assert.Equal(t, currHdr.Nonce, highestNonceHdrs[currHdr.ShardID].GetNonce())
}

func TestMetaProcessor_CheckShardHeadersFinality(t *testing.T) {
	t.Parallel()

	pool := dataRetrieverMock.NewPoolsHolderMock()
	noOfShards := uint32(5)
	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.DataPool = pool
	dataComponents.Storage = initStore()
	bootstrapComponents.Coordinator = mock.NewMultiShardsCoordinatorMock(noOfShards)
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
		RevertToSnapshotCalled: func(snapshot int) error {
			assert.Fail(t, "revert should have not been called")
			return nil
		},
		JournalLenCalled: func() int {
			return 0
		},
	}

	startHeaders := createGenesisBlocks(bootstrapComponents.ShardCoordinator())
	arguments.BlockTracker = mock.NewBlockTrackerMock(bootstrapComponents.ShardCoordinator(), startHeaders)
	mp, _ := processBlock.NewMetaProcessor(arguments)

	prevRandSeed := []byte("prevrand")
	currRandSeed := []byte("currrand")
	notarizedHdrs := mp.NotarizedHdrs()
	setLastNotarizedHdr(noOfShards, 9, 44, prevRandSeed, notarizedHdrs, arguments.BlockTracker)

	// put the existing headers inside datapool

	// header shard 0
	prevHash, _ := mp.ComputeHeaderHash(mp.LastNotarizedHdrForShard(0).(*block.Header))
	prevHdr := &block.Header{
		Round:        10,
		Nonce:        45,
		ShardID:      0,
		PrevRandSeed: prevRandSeed,
		RandSeed:     currRandSeed,
		PrevHash:     prevHash,
		RootHash:     []byte("prevRootHash")}

	prevHash, _ = mp.ComputeHeaderHash(prevHdr)
	currHdr := &block.Header{
		Round:        11,
		Nonce:        46,
		ShardID:      0,
		PrevRandSeed: currRandSeed,
		RandSeed:     []byte("nextrand"),
		PrevHash:     prevHash,
		RootHash:     []byte("currRootHash")}

	nextWrongHdr := &block.Header{
		Round:        11,
		Nonce:        44,
		ShardID:      0,
		PrevRandSeed: currRandSeed,
		RandSeed:     []byte("nextrand"),
		PrevHash:     prevHash,
		RootHash:     []byte("currRootHash")}
	prevHash, _ = mp.ComputeHeaderHash(nextWrongHdr)
	pool.Headers().AddHeader(prevHash, nextWrongHdr)

	mp.SetShardBlockFinality(0)
	metaHdr := &block.MetaBlock{Round: 1}

	highestNonceHdrs := make(map[uint32]data.HeaderHandler)
	for i := uint32(0); i < noOfShards; i++ {
		highestNonceHdrs[i] = nil
	}

	err := mp.CheckShardHeadersFinality(highestNonceHdrs)
	assert.Equal(t, process.ErrNilBlockHeader, err)

	for i := uint32(0); i < noOfShards; i++ {
		highestNonceHdrs[i] = mp.LastNotarizedHdrForShard(i)
	}

	// should work for empty highest nonce hdrs - no hdrs added this round to metablock
	err = mp.CheckShardHeadersFinality(nil)
	assert.Nil(t, err)

	mp.SetShardBlockFinality(0)
	highestNonceHdrs = make(map[uint32]data.HeaderHandler)
	highestNonceHdrs[0] = currHdr
	err = mp.CheckShardHeadersFinality(highestNonceHdrs)
	assert.Nil(t, err)

	mp.SetShardBlockFinality(1)
	err = mp.CheckShardHeadersFinality(highestNonceHdrs)
	assert.Equal(t, process.ErrHeaderNotFinal, err)

	prevHash, _ = mp.ComputeHeaderHash(currHdr)
	nextHdr := &block.Header{
		Round:        12,
		Nonce:        47,
		ShardID:      0,
		PrevRandSeed: []byte("nextrand"),
		RandSeed:     []byte("nextnextrand"),
		PrevHash:     prevHash,
		RootHash:     []byte("currRootHash")}

	nextHash, _ := mp.ComputeHeaderHash(nextHdr)
	pool.Headers().AddHeader(nextHash, nextHdr)
	arguments.HeadersForBlock.AddHeaderNotUsedInBlock(string(nextHash), nextHdr)

	metaHdr.Round = 20
	err = mp.CheckShardHeadersFinality(highestNonceHdrs)
	assert.Nil(t, err)
}

func TestMetaProcessor_IsHdrConstructionValid(t *testing.T) {
	t.Parallel()

	pool := dataRetrieverMock.NewPoolsHolderMock()
	noOfShards := uint32(5)
	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.DataPool = pool
	dataComponents.Storage = initStore()
	bootstrapComponents.Coordinator = mock.NewMultiShardsCoordinatorMock(noOfShards)
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
		RevertToSnapshotCalled: func(snapshot int) error {
			assert.Fail(t, "revert should have not been called")
			return nil
		},
		JournalLenCalled: func() int {
			return 0
		},
	}

	startHeaders := createGenesisBlocks(bootstrapComponents.ShardCoordinator())
	arguments.BlockTracker = mock.NewBlockTrackerMock(bootstrapComponents.ShardCoordinator(), startHeaders)
	mp, _ := processBlock.NewMetaProcessor(arguments)

	prevRandSeed := []byte("prevrand")
	currRandSeed := []byte("currrand")
	notarizedHdrs := mp.NotarizedHdrs()
	setLastNotarizedHdr(noOfShards, 9, 44, prevRandSeed, notarizedHdrs, arguments.BlockTracker)

	// put the existing headers inside datapool

	// header shard 0
	prevHash, _ := mp.ComputeHeaderHash(mp.LastNotarizedHdrForShard(0).(*block.Header))
	prevHdr := &block.Header{
		Round:        10,
		Nonce:        45,
		ShardID:      0,
		PrevRandSeed: prevRandSeed,
		RandSeed:     currRandSeed,
		PrevHash:     prevHash,
		RootHash:     []byte("prevRootHash")}

	prevHash, _ = mp.ComputeHeaderHash(prevHdr)
	currHdr := &block.Header{
		Round:        11,
		Nonce:        46,
		ShardID:      0,
		PrevRandSeed: currRandSeed,
		RandSeed:     []byte("nextrand"),
		PrevHash:     prevHash,
		RootHash:     []byte("currRootHash")}

	err := mp.IsHdrConstructionValid(nil, prevHdr)
	assert.Equal(t, err, process.ErrNilBlockHeader)

	err = mp.IsHdrConstructionValid(currHdr, nil)
	assert.Equal(t, err, process.ErrNilBlockHeader)

	currHdr.Nonce = 0
	err = mp.IsHdrConstructionValid(currHdr, prevHdr)
	assert.Equal(t, err, process.ErrWrongNonceInBlock)

	currHdr.Nonce = 46
	prevHdr.Nonce = 45
	prevHdr.Round = currHdr.Round + 1
	err = mp.IsHdrConstructionValid(currHdr, prevHdr)
	assert.Equal(t, err, process.ErrLowerRoundInBlock)

	prevHdr.Round = currHdr.Round - 1
	currHdr.Nonce = prevHdr.Nonce + 2
	err = mp.IsHdrConstructionValid(currHdr, prevHdr)
	assert.Equal(t, err, process.ErrWrongNonceInBlock)

	currHdr.Nonce = prevHdr.Nonce + 1
	currHdr.PrevHash = []byte("wronghash")
	err = mp.IsHdrConstructionValid(currHdr, prevHdr)
	assert.Equal(t, err, process.ErrBlockHashDoesNotMatch)

	prevHdr.RandSeed = []byte("randomwrong")
	currHdr.PrevHash, _ = mp.ComputeHeaderHash(prevHdr)
	err = mp.IsHdrConstructionValid(currHdr, prevHdr)
	assert.Equal(t, err, process.ErrRandSeedDoesNotMatch)

	currHdr.PrevHash = prevHash
	prevHdr.RandSeed = currRandSeed
	prevHdr.RootHash = []byte("prevRootHash")
	err = mp.IsHdrConstructionValid(currHdr, prevHdr)
	assert.Nil(t, err)
}

func TestMetaProcessor_DecodeBlockBody(t *testing.T) {
	t.Parallel()

	marshalizerMock := &mock.MarshalizerMock{}
	arguments := createMockMetaArguments(createMockComponentHolders())
	mp, _ := processBlock.NewMetaProcessor(arguments)
	b := &block.Body{}
	message, err := marshalizerMock.Marshal(b)
	assert.Nil(t, err)

	bodyNil := &block.Body{}
	dcdBlk := mp.DecodeBlockBody(nil)
	assert.Equal(t, bodyNil, dcdBlk)

	dcdBlk = mp.DecodeBlockBody(message)
	assert.Equal(t, b, dcdBlk)
}

func TestMetaProcessor_DecodeBlockHeader(t *testing.T) {
	t.Parallel()

	marshalizerMock := &mock.MarshalizerMock{}
	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.BlockChain = &testscommon.ChainHandlerStub{
		GetGenesisHeaderCalled: func() data.HeaderHandler {
			return &block.MetaBlock{Nonce: 0}
		},
	}
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	mp, _ := processBlock.NewMetaProcessor(arguments)
	hdr := &block.MetaBlock{}
	hdr.Nonce = 1
	hdr.TimeStamp = uint64(0)
	hdr.Signature = []byte("A")
	hdr.AccumulatedFees = new(big.Int)
	hdr.AccumulatedFeesInEpoch = new(big.Int)
	_, err := marshalizerMock.Marshal(hdr)
	assert.Nil(t, err)

	message, err := marshalizerMock.Marshal(hdr)
	assert.Nil(t, err)

	dcdHdr := mp.DecodeBlockHeader(nil)
	assert.Nil(t, dcdHdr)

	dcdHdr = mp.DecodeBlockHeader(message)
	assert.Equal(t, hdr, dcdHdr)
	assert.Equal(t, []byte("A"), dcdHdr.GetSignature())
}

func TestMetaProcessor_UpdateShardsHeadersNonce_ShouldWork(t *testing.T) {
	t.Parallel()

	arguments := createMockMetaArguments(createMockComponentHolders())
	mp, _ := processBlock.NewMetaProcessor(arguments)

	numberOfShards := uint32(4)
	type DataForMap struct {
		ShardID     uint32
		HeaderNonce uint64
	}
	testData := []DataForMap{
		{uint32(0), uint64(100)},
		{uint32(1), uint64(200)},
		{uint32(2), uint64(300)},
		{uint32(3), uint64(400)},
		{uint32(0), uint64(400)},
	}

	for i := range testData {
		mp.UpdateShardsHeadersNonce(testData[i].ShardID, testData[i].HeaderNonce)
	}

	shardsHeadersNonce := mp.GetShardsHeadersNonce()

	mapDates := make([]uint64, 0)

	// Get all data from map and put then in a slice
	for i := uint32(0); i < numberOfShards; i++ {
		mapDataI, _ := shardsHeadersNonce.Load(i)
		mapDates = append(mapDates, mapDataI.(uint64))

	}

	// Check data from map is stored correctly
	expectedData := []uint64{400, 200, 300, 400}
	for i := 0; i < int(numberOfShards); i++ {
		assert.Equal(t, expectedData[i], mapDates[i])
	}
}

func TestMetaProcessor_CreateMiniBlocksJournalLenNotZeroShouldReturnEmptyBody(t *testing.T) {
	t.Parallel()

	accntAdapter := &stateMock.AccountsStub{
		JournalLenCalled: func() int {
			return 1
		},
	}
	arguments := createMockMetaArguments(createMockComponentHolders())
	arguments.AccountsDB[state.UserAccountsState] = accntAdapter
	mp, _ := processBlock.NewMetaProcessor(arguments)
	round := uint64(10)
	metaHdr := &block.MetaBlock{Round: round}

	bodyHandler, err := mp.CreateBlockBody(metaHdr, func() bool { return true })
	assert.Nil(t, err)
	assert.Equal(t, &block.Body{}, bodyHandler)
}

func TestMetaProcessor_CreateMiniBlocksNoTimeShouldReturnEmptyBody(t *testing.T) {
	t.Parallel()

	arguments := createMockMetaArguments(createMockComponentHolders())
	mp, _ := processBlock.NewMetaProcessor(arguments)
	round := uint64(10)
	metaHdr := &block.MetaBlock{Round: round}

	bodyHandler, err := mp.CreateBlockBody(metaHdr, func() bool { return false })
	assert.Nil(t, err)
	assert.Equal(t, &block.Body{}, bodyHandler)
}

func TestMetaProcessor_CreateBlockBodyEpochZeroDrainUsesDefaultGasPolicy(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	coreComponents.EnableEpochsHandlerField = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
		IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
			return flag == common.SupernovaFlag
		},
		GetActivationEpochCalled: func(flag core.EnableEpochFlag) uint32 {
			require.Equal(t, common.SupernovaFlag, flag)
			return 0
		},
	}
	coreComponents.EnableRoundsHandlerField = &testscommon.EnableRoundsHandlerStub{}

	blockStarted := false
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.TxCoordinator = &testscommon.TransactionCoordinatorMock{
		CreateBlockStartedCalled: func() {
			blockStarted = true
		},
	}
	mp, err := processBlock.NewMetaProcessor(arguments)
	require.NoError(t, err)

	_, err = mp.CreateBlockBody(&block.MetaBlock{Epoch: 0, Round: 1}, func() bool { return true })
	require.NoError(t, err)
	require.True(t, blockStarted)
}

func TestMetaProcessor_CreateMiniBlocksDestMe(t *testing.T) {
	t.Parallel()

	const (
		supernovaEpoch = uint32(2)
		supernovaRound = uint64(100)
		legacyGasLimit = uint64(15_000_000_000)
	)

	hash1 := []byte("hash1")
	hdr1 := &block.Header{
		Nonce:            1,
		Round:            1,
		PrevRandSeed:     []byte("roothash"),
		MiniBlockHeaders: []block.MiniBlockHeader{{Hash: hash1, SenderShardID: 1, ReceiverShardID: core.MetachainShardId}},
	}
	hdrHash1Bytes := []byte("hdr_hash1")
	hdr2 := &block.Header{Nonce: 2, Round: 2}
	hdrHash2Bytes := []byte("hdr_hash2")
	expectedMiniBlock1 := &block.MiniBlock{TxHashes: [][]byte{hash1}}
	expectedMiniBlock2 := &block.MiniBlock{TxHashes: [][]byte{[]byte("hash2")}}
	dPool := initDataPool()
	dPool.TransactionsCalled = func() dataRetriever.ShardedDataCacherNotifier {
		return testscommon.NewShardedDataStub()
	}
	dPool.HeadersCalled = func() dataRetriever.HeadersPool {
		cs := &mock.HeadersCacherStub{}
		cs.RegisterHandlerCalled = func(i func(header data.HeaderHandler, key []byte)) {
		}
		cs.GetHeaderByNonceAndShardIdCalled = func(hdrNonce uint64, shardId uint32) (handlers []data.HeaderHandler, i [][]byte, e error) {
			if hdrNonce == 1 {
				return []data.HeaderHandler{hdr1}, [][]byte{hdrHash1Bytes}, nil
			}
			if hdrNonce == 2 {
				return []data.HeaderHandler{hdr2}, [][]byte{hdrHash2Bytes}, nil
			}
			return nil, nil, errors.New("err")
		}
		cs.LenCalled = func() int {
			return 0
		}
		cs.NoncesCalled = func(shardId uint32) []uint64 {
			return []uint64{1, 2}
		}
		cs.MaxSizeCalled = func() int {
			return 1000
		}
		return cs
	}

	txCoordinator := &testscommon.TransactionCoordinatorMock{
		CreateMbsAndProcessCrossShardTransactionsDstMeCalled: func(header data.HeaderHandler, processedMiniBlocksInfo map[string]*processedMb.ProcessedMiniBlockInfo, haveTime func() bool, haveAdditionalTime func() bool, scheduledMode bool, allowStartingPartialExecution bool, gasProcessingPolicy process.GasProcessingPolicy) (slices block.MiniBlockSlice, u uint32, b bool, err error) {
			require.True(t, gasProcessingPolicy.HasMaxGasLimitPerBlock())
			require.Equal(t, legacyGasLimit, gasProcessingPolicy.MaxGasLimitPerBlock())
			return block.MiniBlockSlice{expectedMiniBlock1}, 0, true, nil
		},
		CreateMbsAndProcessTransactionsFromMeCalled: func(haveTime func() bool) block.MiniBlockSlice {
			return block.MiniBlockSlice{expectedMiniBlock2}
		},
	}

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	bootstrapComponents.Coordinator = &mock.ShardCoordinatorStub{
		NumberOfShardsCalled: func() uint32 { return 1 },
		SelfIdCalled:         func() uint32 { return core.MetachainShardId },
	}
	coreComponents.EnableEpochsHandlerField = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
		IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
			return flag == common.SupernovaFlag && epoch >= supernovaEpoch
		},
		GetActivationEpochCalled: func(flag core.EnableEpochFlag) uint32 {
			require.Equal(t, common.SupernovaFlag, flag)
			return supernovaEpoch
		},
	}
	coreComponents.EnableRoundsHandlerField = &testscommon.EnableRoundsHandlerStub{
		IsFlagEnabledInRoundCalled: func(flag common.EnableRoundFlag, round uint64) bool {
			return flag == common.SupernovaRoundFlag && round >= supernovaRound
		},
	}
	coreComponents.EconomicsDataField = &economicsmocks.EconomicsHandlerMock{
		MaxGasLimitPerBlockInEpochCalled: func(shardID uint32, epoch uint32) uint64 {
			require.Equal(t, core.MetachainShardId, shardID)
			require.Equal(t, supernovaEpoch-1, epoch)
			return legacyGasLimit
		},
	}
	dataComponents.DataPool = dPool
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.TxCoordinator = txCoordinator
	arguments.BlockTracker.AddTrackedHeader(hdr1, hdrHash1Bytes)

	mp, _ := processBlock.NewMetaProcessor(arguments)
	metaHdr := &block.MetaBlock{Epoch: supernovaEpoch, Round: supernovaRound - 1}
	bodyHandler, err := mp.CreateBlockBody(metaHdr, func() bool { return true })
	b, _ := bodyHandler.(*block.Body)

	t.Logf("The block: %#v", b)
	assert.Equal(t, expectedMiniBlock1, b.MiniBlocks[0])
	assert.Equal(t, expectedMiniBlock2, b.MiniBlocks[1])
	assert.Nil(t, err)
}

func TestMetaProcessor_ProcessBlockWrongHeaderShouldErr(t *testing.T) {
	t.Parallel()

	journalLen := func() int { return 0 }
	revToSnapshot := func(snapshot int) error { return nil }
	hdr := block.MetaBlock{
		Nonce:         1,
		PubKeysBitmap: []byte("0100101"),
		PrevHash:      []byte(""),
		Signature:     []byte("signature"),
		RootHash:      []byte("roothash"),
		ShardInfo: []block.ShardData{
			{
				ShardID:               0,
				ShardMiniBlockHeaders: []block.MiniBlockHeader{{Hash: []byte("hash1")}},
			},
			{
				ShardID:               1,
				ShardMiniBlockHeaders: []block.MiniBlockHeader{{Hash: []byte("hash2")}},
			},
		},
	}
	body := &block.Body{
		MiniBlocks: []*block.MiniBlock{
			{
				TxHashes:        [][]byte{[]byte("hashTx")},
				ReceiverShardID: 0,
			},
		},
	}
	arguments := createMockMetaArguments(createMockComponentHolders())
	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
		JournalLenCalled:       journalLen,
		RevertToSnapshotCalled: revToSnapshot,
	}
	mp, _ := processBlock.NewMetaProcessor(arguments)

	// should return err
	err := mp.ProcessBlock(&hdr, body, haveTime)
	assert.Equal(t, process.ErrHeaderBodyMismatch, err)
}

func TestMetaProcessor_ProcessBlockNoShardHeadersReceivedShouldErr(t *testing.T) {
	t.Parallel()

	hash1 := []byte("hash1")
	hash2 := []byte("hash2")
	hasher := &mock.HasherStub{}
	hasher.ComputeCalled = func(s string) []byte {
		return []byte("hash1")
	}
	journalLen := func() int { return 0 }
	revToSnapshot := func(snapshot int) error { return nil }
	hdr := block.MetaBlock{
		Nonce:         1,
		PubKeysBitmap: []byte("0100101"),
		PrevHash:      []byte(""),
		Signature:     []byte("signature"),
		RootHash:      []byte("roothash"),
		ShardInfo: []block.ShardData{
			{
				Nonce:                 1,
				ShardID:               0,
				ShardMiniBlockHeaders: []block.MiniBlockHeader{{Hash: []byte("hashTx"), TxCount: 1}},
				TxCount:               1,
			},
			{
				Nonce:                 1,
				ShardID:               0,
				ShardMiniBlockHeaders: []block.MiniBlockHeader{{Hash: hash2, TxCount: 1}},
				TxCount:               1,
			},
		},
		MiniBlockHeaders: []block.MiniBlockHeader{{Hash: hash1, SenderShardID: 0, TxCount: 1}},
	}
	body := &block.Body{
		MiniBlocks: []*block.MiniBlock{
			{
				TxHashes:        [][]byte{hash1},
				ReceiverShardID: 0,
			},
		},
	}
	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	coreComponents.Hash = hasher
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
		JournalLenCalled:       journalLen,
		RevertToSnapshotCalled: revToSnapshot,
	}
	arguments.HeadersForBlock = &testscommon.HeadersForBlockMock{
		WaitForHeadersIfNeededCalled: func(haveTime func() time.Duration) error {
			return expectedErr
		},
	}
	mp, _ := processBlock.NewMetaProcessor(arguments)

	err := mp.ProcessBlock(&hdr, body, haveTime)
	assert.Equal(t, expectedErr, err)
}

func TestMetaProcessor_VerifyCrossShardMiniBlocksDstMe(t *testing.T) {
	t.Parallel()

	hash1 := []byte("hash1")
	hash2 := []byte("hash2")
	hdrHash1Bytes := []byte("hdr_hash1")
	hdrHash2Bytes := []byte("hdr_hash2")
	miniBlock1 := &block.MiniBlock{TxHashes: [][]byte{hash1}}
	miniBlock2 := &block.MiniBlock{TxHashes: [][]byte{hash2}}
	dPool := initDataPool()
	dPool.TransactionsCalled = func() dataRetriever.ShardedDataCacherNotifier {
		return testscommon.NewShardedDataStub()
	}
	dPool.HeadersCalled = func() dataRetriever.HeadersPool {
		cs := &mock.HeadersCacherStub{}
		cs.RegisterHandlerCalled = func(i func(header data.HeaderHandler, key []byte)) {
		}
		cs.GetHeaderByHashCalled = func(key []byte) (handler data.HeaderHandler, e error) {
			if bytes.Equal(hdrHash1Bytes, key) {
				return &block.Header{
					Nonce:            1,
					Round:            1,
					PrevRandSeed:     []byte("roothash"),
					MiniBlockHeaders: []block.MiniBlockHeader{{Hash: hash1, SenderShardID: 1}},
				}, nil
			}
			if bytes.Equal(hdrHash2Bytes, key) {
				return &block.Header{Nonce: 2, Round: 2}, nil
			}
			return nil, errors.New("err")
		}
		cs.LenCalled = func() int {
			return 0
		}
		cs.NoncesCalled = func(shardId uint32) []uint64 {
			return []uint64{1, 2}
		}
		cs.MaxSizeCalled = func() int {
			return 1000
		}
		return cs
	}

	txCoordinator := &testscommon.TransactionCoordinatorMock{
		CreateMbsAndProcessCrossShardTransactionsDstMeCalled: func(header data.HeaderHandler, processedMiniBlocksInfo map[string]*processedMb.ProcessedMiniBlockInfo, haveTime func() bool, haveAdditionalTime func() bool, scheduledMode bool, allowStartingPartialExecution bool, _ process.GasProcessingPolicy) (slices block.MiniBlockSlice, u uint32, b bool, err error) {
			return block.MiniBlockSlice{miniBlock1}, 0, true, nil
		},
		CreateMbsAndProcessTransactionsFromMeCalled: func(haveTime func() bool) block.MiniBlockSlice {
			return block.MiniBlockSlice{miniBlock2}
		},
	}

	hdr := &block.MetaBlock{
		Nonce:         1,
		PubKeysBitmap: []byte("0100101"),
		PrevHash:      []byte(""),
		Signature:     []byte("signature"),
		Round:         2,
		RootHash:      []byte("roothash"),
		ShardInfo: []block.ShardData{
			{
				HeaderHash:            hdrHash1Bytes,
				ShardID:               0,
				ShardMiniBlockHeaders: []block.MiniBlockHeader{{Hash: hash1, TxCount: 1}},
				TxCount:               1,
			},
			{
				ShardID:               0,
				ShardMiniBlockHeaders: []block.MiniBlockHeader{{Hash: hash2, TxCount: 1}},
				TxCount:               1,
			},
		},
		MiniBlockHeaders: []block.MiniBlockHeader{{Hash: hash1, SenderShardID: 0, TxCount: 1}},
	}

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.DataPool = dPool
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.TxCoordinator = txCoordinator

	mp, _ := processBlock.NewMetaProcessor(arguments)
	round := uint64(10)

	metaHdr := &block.MetaBlock{Round: round}
	_, err := mp.CreateBlockBody(metaHdr, func() bool { return true })
	assert.Nil(t, err)

	err = mp.VerifyCrossShardMiniBlockDstMe(hdr)
	assert.Error(t, err)
	assert.ErrorIs(t, err, process.ErrMissingHeader)
}

func TestMetaProcess_CreateNewBlockHeaderProcessHeaderExpectCheckRoundCalled(t *testing.T) {
	t.Parallel()

	round := uint64(4)
	checkRoundCt := atomic.Counter{}

	roundsNotifier := &epochNotifier.RoundNotifierStub{
		CheckRoundCalled: func(header data.HeaderHandler) {
			checkRoundCt.Increment()
			require.Equal(t, round, header.GetRound())
		},
	}

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	coreComponents.RoundNotifierField = roundsNotifier
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

	metaProcessor, _ := processBlock.NewMetaProcessor(arguments)
	metaHeader := &block.MetaBlock{Round: round}
	bodyHandler, _ := metaProcessor.CreateBlockBody(metaHeader, func() bool { return true })

	headerHandler, _ := metaProcessor.CreateNewHeader(round, 1)
	require.Equal(t, int64(1), checkRoundCt.Get())

	_ = metaProcessor.ProcessBlock(headerHandler, bodyHandler, func() time.Duration { return time.Second })
	require.Equal(t, int64(2), checkRoundCt.Get())
}

func TestMetaProcessor_CreateBlockCreateHeaderProcessBlock(t *testing.T) {
	t.Parallel()

	hash := []byte("hash1")
	hdrHash1Bytes := []byte("hdr_hash1")
	hrdHash2Bytes := []byte("hdr_hash2")
	hasher := &mock.HasherStub{}
	hasher.ComputeCalled = func(s string) []byte {
		return hash
	}
	miniBlock1 := &block.MiniBlock{TxHashes: [][]byte{hash}}
	dPool := initDataPool()
	dPool.TransactionsCalled = func() dataRetriever.ShardedDataCacherNotifier {
		return testscommon.NewShardedDataStub()
	}
	dPool.HeadersCalled = func() dataRetriever.HeadersPool {
		cs := &mock.HeadersCacherStub{}
		cs.RegisterHandlerCalled = func(i func(header data.HeaderHandler, key []byte)) {
		}
		cs.GetHeaderByHashCalled = func(key []byte) (handler data.HeaderHandler, e error) {
			if bytes.Equal(hdrHash1Bytes, key) {
				return &block.MetaBlock{
					PrevHash:         []byte("hash1"),
					Nonce:            1,
					Round:            1,
					PrevRandSeed:     []byte("roothash"),
					MiniBlockHeaders: []block.MiniBlockHeader{{Hash: []byte("hash1"), SenderShardID: 1}},
				}, nil
			}
			if bytes.Equal(hrdHash2Bytes, key) {
				return &block.Header{Nonce: 2, Round: 2}, nil
			}
			return nil, errors.New("err")
		}
		cs.LenCalled = func() int {
			return 0
		}
		cs.NoncesCalled = func(shardId uint32) []uint64 {
			return []uint64{1, 2}
		}
		cs.MaxSizeCalled = func() int {
			return 1000
		}
		return cs
	}

	txCoordinator := &testscommon.TransactionCoordinatorMock{
		CreateMbsAndProcessCrossShardTransactionsDstMeCalled: func(header data.HeaderHandler, processedMiniBlocksInfo map[string]*processedMb.ProcessedMiniBlockInfo, haveTime func() bool, haveAdditionalTime func() bool, scheduledMode bool, allowStartingPartialExecution bool, _ process.GasProcessingPolicy) (slices block.MiniBlockSlice, u uint32, b bool, err error) {
			return block.MiniBlockSlice{miniBlock1}, 0, true, nil
		},
	}

	blkc := &testscommon.ChainHandlerStub{
		GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
			return &block.MetaBlock{Nonce: 0, AccumulatedFeesInEpoch: big.NewInt(0), DevFeesInEpoch: big.NewInt(0)}
		},
		GetCurrentBlockHeaderHashCalled: func() []byte {
			return hash
		},
		GetGenesisHeaderCalled: func() data.HeaderHandler {
			return &block.Header{Nonce: 0}
		},
	}

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	coreComponents.Hash = hasher
	dataComponents.DataPool = dPool
	dataComponents.BlockChain = blkc
	bootstrapComponents.VersionedHdrFactory = &testscommon.VersionedHeaderFactoryStub{
		CreateCalled: func(epoch uint32, _ uint64) data.HeaderHandler {
			return &block.MetaBlock{
				Epoch: 0,
			}
		},
	}
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.TxCoordinator = txCoordinator

	mp, _ := processBlock.NewMetaProcessor(arguments)
	round := uint64(10)
	nonce := uint64(5)

	metaHdr := &block.MetaBlock{Round: round}
	bodyHandler, err := mp.CreateBlockBody(metaHdr, func() bool { return true })
	require.Nil(t, err)

	headerHandler, err := mp.CreateNewHeader(round, nonce)
	require.Nil(t, err)
	require.NotNil(t, headerHandler)

	err = headerHandler.SetRound(uint64(1))
	require.Nil(t, err)

	err = headerHandler.SetNonce(1)
	require.Nil(t, err)

	err = headerHandler.SetPrevHash(hash)
	require.Nil(t, err)

	err = headerHandler.SetAccumulatedFees(big.NewInt(0))
	require.Nil(t, err)

	err = mp.ProcessBlock(headerHandler, bodyHandler, func() time.Duration { return time.Second })
	require.Nil(t, err)
}

func TestMetaProcessor_RequestShardHeadersIfNeededShouldAddHeaderIntoTrackerPool(t *testing.T) {
	t.Parallel()

	var addedNonces []uint64
	poolsHolderStub := initDataPool()
	poolsHolderStub.HeadersCalled = func() dataRetriever.HeadersPool {
		return &mock.HeadersCacherStub{
			GetHeaderByNonceAndShardIdCalled: func(hdrNonce uint64, shardId uint32) ([]data.HeaderHandler, [][]byte, error) {
				addedNonces = append(addedNonces, hdrNonce)
				return []data.HeaderHandler{&block.Header{Nonce: 1}}, [][]byte{[]byte("hash")}, nil
			},
		}
	}

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.DataPool = poolsHolderStub
	roundHandlerMock := &mock.RoundHandlerMock{}
	coreComponents.RoundField = roundHandlerMock
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	mp, _ := processBlock.NewMetaProcessor(arguments)

	roundHandlerMock.RoundIndex = 20
	header := &block.Header{
		Round: 9,
		Nonce: 5,
	}

	hdrsAddedForShard := make(map[uint32]uint32)
	lastShardHdr := make(map[uint32]data.HeaderHandler)
	lastShardHdr[header.ShardID] = header

	mp.RequestShardHeadersIfNeeded(hdrsAddedForShard, lastShardHdr)

	expectedAddedNonces := []uint64{6, 7}
	assert.Equal(t, expectedAddedNonces, addedNonces)
}

func TestMetaProcessor_CreateAndProcessBlockCallsProcessAfterFirstEpoch(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	hash := []byte("hash1")
	hdrHash1Bytes := []byte("hdr_hash1")
	hrdHash2Bytes := []byte("hdr_hash2")
	hasher := &mock.HasherStub{}
	hasher.ComputeCalled = func(s string) []byte {
		return hash
	}
	coreComponents.TxSignHasherField = hasher

	miniBlock1 := &block.MiniBlock{TxHashes: [][]byte{hash}}
	dPool := initDataPool()
	dPool.TransactionsCalled = func() dataRetriever.ShardedDataCacherNotifier {
		return testscommon.NewShardedDataStub()
	}
	dPool.HeadersCalled = func() dataRetriever.HeadersPool {
		cs := &mock.HeadersCacherStub{}
		cs.RegisterHandlerCalled = func(i func(header data.HeaderHandler, key []byte)) {
		}
		cs.GetHeaderByHashCalled = func(key []byte) (handler data.HeaderHandler, e error) {
			if bytes.Equal(hdrHash1Bytes, key) {
				return &block.Header{
					PrevHash:         []byte("hash1"),
					Nonce:            1,
					Round:            1,
					PrevRandSeed:     []byte("roothash"),
					MiniBlockHeaders: []block.MiniBlockHeader{{Hash: []byte("hash1"), SenderShardID: 1}},
				}, nil
			}
			if bytes.Equal(hrdHash2Bytes, key) {
				return &block.Header{Nonce: 2, Round: 2}, nil
			}
			return nil, errors.New("err")
		}
		cs.LenCalled = func() int {
			return 0
		}
		cs.NoncesCalled = func(shardId uint32) []uint64 {
			return []uint64{1, 2}
		}
		cs.MaxSizeCalled = func() int {
			return 1000
		}
		return cs
	}

	txCoordinator := &testscommon.TransactionCoordinatorMock{
		CreateMbsAndProcessCrossShardTransactionsDstMeCalled: func(header data.HeaderHandler, processedMiniBlocksInfo map[string]*processedMb.ProcessedMiniBlockInfo, haveTime func() bool, haveAdditionalTime func() bool, scheduledMode bool, allowStartingPartialExecution bool, _ process.GasProcessingPolicy) (slices block.MiniBlockSlice, u uint32, b bool, err error) {
			return block.MiniBlockSlice{miniBlock1}, 0, true, nil
		},
	}

	blkc := &testscommon.ChainHandlerStub{
		GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
			return &block.MetaBlock{
				Nonce:                  0,
				AccumulatedFeesInEpoch: big.NewInt(0),
				DevFeesInEpoch:         big.NewInt(0),
				EpochStart: block.EpochStart{
					LastFinalizedHeaders: []block.EpochStartShardData{{}},
					Economics:            block.Economics{},
				},
			}
		},
		GetCurrentBlockHeaderHashCalled: func() []byte {
			return hash
		},
		GetGenesisHeaderCalled: func() data.HeaderHandler {
			return &block.Header{Nonce: 0}
		},
	}

	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.TxCoordinator = txCoordinator
	dataComponents.DataPool = dPool
	dataComponents.BlockChain = blkc
	calledSaveNodesCoordinator := false
	arguments.ValidatorStatisticsProcessor = &testscommon.ValidatorStatisticsProcessorStub{
		SaveNodesCoordinatorUpdatesCalled: func(epoch uint32) (bool, error) {
			calledSaveNodesCoordinator = true
			return true, nil
		},
	}

	toggleCalled := false
	arguments.EpochSystemSCProcessor = &testscommon.EpochStartSystemSCStub{
		ToggleUnStakeUnBondCalled: func(value bool) error {
			toggleCalled = true
			assert.Equal(t, value, true)
			return nil
		},
	}
	processHandler := arguments.CoreComponents.ProcessStatusHandler()
	mockProcessHandler := processHandler.(*testscommon.ProcessStatusHandlerStub)
	busyIdleCalled := make([]string, 0)
	mockProcessHandler.SetIdleCalled = func() {
		busyIdleCalled = append(busyIdleCalled, idleIdentifier)
	}
	mockProcessHandler.TrySetBusyCalled = func(reason string) bool {
		busyIdleCalled = append(busyIdleCalled, busyIdentifier)
		return true
	}

	mp, _ := processBlock.NewMetaProcessor(arguments)
	metaHdr := &block.MetaBlock{}
	headerHandler, bodyHandler, err := mp.CreateBlock(metaHdr, func() bool { return true })
	assert.Nil(t, err)
	assert.True(t, toggleCalled, calledSaveNodesCoordinator)
	assert.Equal(t, []string{busyIdentifier, idleIdentifier}, busyIdleCalled) // the order is important

	err = headerHandler.SetRound(uint64(1))
	assert.Nil(t, err)

	err = headerHandler.SetNonce(1)
	assert.Nil(t, err)

	err = headerHandler.SetPrevHash(hash)
	assert.Nil(t, err)

	err = headerHandler.SetAccumulatedFees(big.NewInt(0))
	assert.Nil(t, err)

	metaHeaderHandler, _ := headerHandler.(data.MetaHeaderHandler)
	err = metaHeaderHandler.SetAccumulatedFeesInEpoch(big.NewInt(0))
	assert.Nil(t, err)

	toggleCalled = false
	calledSaveNodesCoordinator = false
	busyIdleCalled = make([]string, 0)
	err = mp.ProcessBlock(headerHandler, bodyHandler, func() time.Duration { return time.Second })
	assert.Nil(t, err)
	assert.True(t, toggleCalled, calledSaveNodesCoordinator)
	assert.Equal(t, []string{busyIdentifier, idleIdentifier}, busyIdleCalled) // the order is important
}

func TestMetaProcessor_CreateNewHeaderErrWrongTypeAssertion(t *testing.T) {
	t.Parallel()

	cc, dc, _, sc := createMockComponentHolders()

	boostrapComponents := &mock.BootstrapComponentsMock{
		Coordinator:          mock.NewOneShardCoordinatorMock(),
		HdrIntegrityVerifier: &mock.HeaderIntegrityVerifierStub{},
		VersionedHdrFactory: &testscommon.VersionedHeaderFactoryStub{
			CreateCalled: func(epoch uint32, _ uint64) data.HeaderHandler {
				return &block.Header{}
			},
		},
	}

	arguments := createMockMetaArguments(cc, dc, boostrapComponents, sc)

	mp, err := processBlock.NewMetaProcessor(arguments)
	assert.Nil(t, err)

	h, err := mp.CreateNewHeader(1, 1)

	assert.Equal(t, process.ErrWrongTypeAssertion, err)
	assert.Nil(t, h)
}

func TestMetaProcessor_CreateNewHeaderValsOK(t *testing.T) {
	t.Parallel()

	rootHash := []byte("root")
	round := uint64(7)
	nonce := uint64(8)
	epoch := uint32(5)

	coreComponents, dataComponents, _, statusComponents := createMockComponentHolders()

	boostrapComponents := &mock.BootstrapComponentsMock{
		Coordinator:          mock.NewOneShardCoordinatorMock(),
		HdrIntegrityVerifier: &mock.HeaderIntegrityVerifierStub{},
		VersionedHdrFactory: &testscommon.VersionedHeaderFactoryStub{
			CreateCalled: func(epoch uint32, _ uint64) data.HeaderHandler {
				return &block.Header{}
			},
		},
	}

	boostrapComponents.VersionedHdrFactory = &testscommon.VersionedHeaderFactoryStub{
		CreateCalled: func(epoch uint32, _ uint64) data.HeaderHandler {
			return &block.MetaBlock{
				Epoch: epoch,
			}
		},
	}

	arguments := createMockMetaArguments(coreComponents, dataComponents, boostrapComponents, statusComponents)
	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
		RootHashCalled: func() ([]byte, error) {
			return rootHash, nil
		},
	}
	arguments.EpochStartTrigger = &mock.EpochStartTriggerStub{
		EpochCalled: func() uint32 {
			return epoch
		},
	}

	mp, err := processBlock.NewMetaProcessor(arguments)
	assert.Nil(t, err)

	h, err := mp.CreateNewHeader(round, nonce)
	assert.Nil(t, err)
	assert.IsType(t, &block.MetaBlock{}, h)
	assert.Equal(t, epoch, h.GetEpoch())
	assert.Equal(t, round, h.GetRound())
	assert.Equal(t, nonce, h.GetNonce())

	zeroInt := big.NewInt(0)
	metaHeader := h.(*block.MetaBlock)
	assert.Equal(t, zeroInt, metaHeader.AccumulatedFeesInEpoch)
	assert.Equal(t, zeroInt, metaHeader.AccumulatedFees)
	assert.Equal(t, zeroInt, metaHeader.DeveloperFees)
	assert.Equal(t, zeroInt, metaHeader.DevFeesInEpoch)
}

func TestCreateNewHeaderProposal(t *testing.T) {
	t.Parallel()

	rootHash := []byte("root")
	round := uint64(7)
	nonce := uint64(10)
	epoch := uint32(5)

	coreComponents, dataComponents, _, statusComponents := createMockComponentHolders()
	coreComponents.EnableRoundsHandlerField = &testscommon.EnableRoundsHandlerStub{
		IsFlagEnabledCalled: func(flag common.EnableRoundFlag) bool {
			return true
		},
	}
	// supernova epoch flag enabled
	coreComponents.EnableEpochsHandlerField = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
		IsFlagEnabledCalled: func(flag core.EnableEpochFlag) bool {
			return true
		},
	}

	boostrapComponents := &mock.BootstrapComponentsMock{
		Coordinator:          mock.NewOneShardCoordinatorMock(),
		HdrIntegrityVerifier: &mock.HeaderIntegrityVerifierStub{},
		VersionedHdrFactory: &testscommon.VersionedHeaderFactoryStub{
			CreateCalled: func(epoch uint32, _ uint64) data.HeaderHandler {
				return &block.MetaBlockV3{
					Epoch: epoch,
				}
			},
		},
	}

	arguments := createMockMetaArguments(coreComponents, dataComponents, boostrapComponents, statusComponents)
	dataComponents = &mock.DataComponentsMock{
		BlockChain: &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return &block.MetaBlockV3{
					Epoch: epoch,
					LastExecutionResult: &block.MetaExecutionResultInfo{
						NotarizedInRound: 10,
						ExecutionResult: &block.BaseMetaExecutionResult{
							BaseExecutionResult: &block.BaseExecutionResult{
								HeaderHash:  []byte("hash2"),
								HeaderNonce: 9,
								HeaderRound: 9,
								HeaderEpoch: epoch,
								RootHash:    []byte("root hash"),
								GasUsed:     1000,
							},
						},
					},
				}
			},
			GetCurrentBlockHeaderHashCalled: func() []byte {
				return []byte("hash")
			},
		},
		DataPool: arguments.DataComponents.Datapool(),
		Storage:  arguments.DataComponents.StorageService(),
	}

	arguments.DataComponents = dataComponents
	arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
		RootHashCalled: func() ([]byte, error) {
			return rootHash, nil
		},
	}

	arguments.EpochStartTrigger = &mock.EpochStartTriggerStub{
		EpochCalled: func() uint32 {
			return epoch
		},
		ShouldProposeEpochChangeCalled: func(round uint64, nonce uint64) bool {
			return true
		},
	}

	mp, err := processBlock.NewMetaProcessor(arguments)
	assert.Nil(t, err)

	newHeader, err := mp.CreateNewHeaderProposal(round, nonce)
	require.Nil(t, err)
	require.IsType(t, &block.MetaBlockV3{}, newHeader)
	require.Equal(t, epoch, newHeader.GetEpoch())
}

func TestMetaProcessor_ProcessEpochStartMetaBlock(t *testing.T) {
	t.Parallel()

	headerMeta := &block.MetaBlock{
		Nonce:           1,
		Round:           1,
		Epoch:           3,
		PrevHash:        []byte("hash1"),
		AccumulatedFees: big.NewInt(0),
		DeveloperFees:   big.NewInt(0),
	}

	t.Run("rewards V2 enabled", func(t *testing.T) {
		t.Parallel()

		coreC, dataC, bootstrapC, statusC := createMockComponentHolders()
		enableEpochsHandler, _ := coreC.EnableEpochsHandlerField.(*enableEpochsHandlerMock.EnableEpochsHandlerStub)
		enableEpochsHandler.IsFlagEnabledInEpochCalled = func(flag core.EnableEpochFlag, epoch uint32) bool {
			return flag == common.StakingV2Flag
		}
		arguments := createMockMetaArguments(coreC, dataC, bootstrapC, statusC)

		wasCalled := false
		arguments.EpochRewardsCreator = &testscommon.RewardsCreatorStub{
			VerifyRewardsMiniBlocksCalled: func(
				metaBlock data.MetaHeaderHandler, validatorsInfo state.ShardValidatorsInfoMapHandler, computedEconomics *block.Economics,
			) error {
				assert.True(t, wasCalled)
				return nil
			},
		}

		arguments.EpochSystemSCProcessor = &testscommon.EpochStartSystemSCStub{
			ProcessSystemSmartContractCalled: func(validatorsInfo state.ShardValidatorsInfoMapHandler, header data.HeaderHandler) error {
				assert.Equal(t, headerMeta, header)
				wasCalled = true
				return nil
			},
		}

		wasVerifyCalled := false
		arguments.EpochValidatorInfoCreator = &testscommon.EpochValidatorInfoCreatorStub{
			VerifyValidatorInfoMiniBlocksCalled: func(_ []*block.MiniBlock, _ state.ShardValidatorsInfoMapHandler, epoch uint32) error {
				assert.Equal(t, headerMeta.GetEpoch(), epoch)
				wasVerifyCalled = true
				return nil
			},
		}

		mp, _ := processBlock.NewMetaProcessor(arguments)

		err := mp.ProcessEpochStartMetaBlock(headerMeta, &block.Body{})
		assert.Nil(t, err)
		assert.True(t, wasVerifyCalled)
	})

	t.Run("rewards V2 Not enabled", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		coreComponents.EnableEpochsHandlerField = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
				if flag == common.StakingV2Flag {
					return epoch >= 10
				}
				return false
			},
		}
		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.ValidatorStatisticsProcessor = &testscommon.ValidatorStatisticsProcessorStub{}

		wasCalled := false
		arguments.EpochRewardsCreator = &testscommon.RewardsCreatorStub{
			VerifyRewardsMiniBlocksCalled: func(
				metaBlock data.MetaHeaderHandler, validatorsInfo state.ShardValidatorsInfoMapHandler, computedEconomics *block.Economics,
			) error {
				wasCalled = true
				return nil
			},
		}

		arguments.EpochSystemSCProcessor = &testscommon.EpochStartSystemSCStub{
			ProcessSystemSmartContractCalled: func(validatorInfos state.ShardValidatorsInfoMapHandler, header data.HeaderHandler) error {
				assert.Equal(t, headerMeta, header)
				assert.True(t, wasCalled)
				return nil
			},
		}

		mp, _ := processBlock.NewMetaProcessor(arguments)

		err := mp.ProcessEpochStartMetaBlock(headerMeta, &block.Body{})
		assert.Nil(t, err)
	})
}

func TestMetaProcessor_UpdateEpochStartHeader(t *testing.T) {
	t.Parallel()

	accFeesInEpoch := big.NewInt(1000)
	devFeesInEpoch := big.NewInt(100)
	blkc, _ := blockchain.NewMetaChain(&statusHandlerMock.AppStatusHandlerStub{})
	_ = blkc.SetCurrentBlockHeaderAndRootHash(
		&block.MetaBlock{
			Round:                  1,
			Nonce:                  1,
			AccumulatedFeesInEpoch: accFeesInEpoch,
			DevFeesInEpoch:         devFeesInEpoch,
		}, []byte("root hash"),
	)
	_ = blkc.SetGenesisHeader(&block.MetaBlock{Nonce: 0})
	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataComponents.BlockChain = blkc

	t.Run("fail to compute end of epoch economics", func(t *testing.T) {
		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		arguments.EpochEconomics = &mock.EpochEconomicsStub{
			ComputeEndOfEpochEconomicsCalled: func(metaBlock data.MetaHeaderHandler) (*block.Economics, error) {
				return nil, expectedErr
			},
		}

		mp, _ := processBlock.NewMetaProcessor(arguments)

		header := &block.MetaBlock{
			AccumulatedFeesInEpoch: big.NewInt(0),
			DevFeesInEpoch:         big.NewInt(0),
		}

		err := mp.UpdateEpochStartHeader(header)
		assert.Equal(t, expectedErr, err)
	})

	t.Run("should work", func(t *testing.T) {
		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		expectedEconomics := &block.Economics{
			TotalSupply:                      big.NewInt(100),
			TotalToDistribute:                big.NewInt(101),
			TotalNewlyMinted:                 big.NewInt(102),
			RewardsPerBlock:                  big.NewInt(103),
			RewardsForProtocolSustainability: big.NewInt(104),
			NodePrice:                        big.NewInt(105),
			PrevEpochStartRound:              10,
			PrevEpochStartHash:               []byte("prevEpochStartHash"),
		}
		arguments.EpochEconomics = &mock.EpochEconomicsStub{
			ComputeEndOfEpochEconomicsCalled: func(metaBlock data.MetaHeaderHandler) (*block.Economics, error) {
				return expectedEconomics, nil
			},
		}

		mp, _ := processBlock.NewMetaProcessor(arguments)

		header := &block.MetaBlock{
			AccumulatedFeesInEpoch: big.NewInt(0),
			DevFeesInEpoch:         big.NewInt(0),
		}

		err := mp.UpdateEpochStartHeader(header)
		assert.Nil(t, err)
		assert.Equal(t, accFeesInEpoch, header.GetAccumulatedFeesInEpoch())
		assert.Equal(t, devFeesInEpoch, header.GetDevFeesInEpoch())
		assert.Equal(t, expectedEconomics, header.GetEpochStartHandler().GetEconomicsHandler())
	})
}

func TestMetaProcessor_CreateEpochStartBodyShouldFail(t *testing.T) {
	t.Parallel()

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()

	t.Run("fail to get root hash", func(t *testing.T) {
		t.Parallel()

		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		expectedErr := errors.New("expected error")
		arguments.ValidatorStatisticsProcessor = &testscommon.ValidatorStatisticsProcessorStub{
			RootHashCalled: func() ([]byte, error) {
				return nil, expectedErr
			},
		}

		mp, _ := processBlock.NewMetaProcessor(arguments)

		body, err := mp.CreateEpochStartBody(&block.MetaBlock{})
		assert.Equal(t, expectedErr, err)
		assert.Nil(t, body)
	})
	t.Run("fail to get validators info root hash", func(t *testing.T) {
		t.Parallel()

		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		expectedErr := errors.New("expected error")
		arguments.ValidatorStatisticsProcessor = &testscommon.ValidatorStatisticsProcessorStub{
			GetValidatorInfoForRootHashCalled: func(rootHash []byte) (state.ShardValidatorsInfoMapHandler, error) {
				return nil, expectedErr
			},
		}

		mp, _ := processBlock.NewMetaProcessor(arguments)

		body, err := mp.CreateEpochStartBody(&block.MetaBlock{})
		assert.Equal(t, expectedErr, err)
		assert.Nil(t, body)
	})
	t.Run("fail to process ratings end of epoch", func(t *testing.T) {
		t.Parallel()

		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		expectedErr := errors.New("expected error")
		arguments.ValidatorStatisticsProcessor = &testscommon.ValidatorStatisticsProcessorStub{
			ProcessRatingsEndOfEpochCalled: func(validatorsInfo state.ShardValidatorsInfoMapHandler, epoch uint32) error {
				return expectedErr
			},
		}

		mp, _ := processBlock.NewMetaProcessor(arguments)

		body, err := mp.CreateEpochStartBody(&block.MetaBlock{})
		assert.Equal(t, expectedErr, err)
		assert.Nil(t, body)
	})
}

func TestMetaProcessor_CreateEpochStartBodyShouldWork(t *testing.T) {
	t.Parallel()

	expectedValidatorsInfo := state.NewShardValidatorsInfoMap()
	_ = expectedValidatorsInfo.Add(
		&state.ValidatorInfo{
			ShardId:         1,
			RewardAddress:   []byte("rewardAddr1"),
			AccumulatedFees: big.NewInt(10),
		})

	rewardMiniBlocks := block.MiniBlockSlice{
		&block.MiniBlock{
			TxHashes:        [][]byte{[]byte("txHash1")},
			ReceiverShardID: 1,
			SenderShardID:   core.MetachainShardId,
			Type:            block.RewardsBlock,
		},
	}

	validatorInfoMiniBlocks := block.MiniBlockSlice{
		&block.MiniBlock{
			TxHashes:        [][]byte{[]byte("txHash1")},
			ReceiverShardID: core.AllShardId,
			SenderShardID:   1,
			Type:            block.PeerBlock,
		},
	}

	t.Run("rewards V2 enabled", func(t *testing.T) {
		t.Parallel()

		coreC, dataC, bootstrapC, statusC := createMockComponentHolders()
		enableEpochsHandler, _ := coreC.EnableEpochsHandlerField.(*enableEpochsHandlerMock.EnableEpochsHandlerStub)
		enableEpochsHandler.IsFlagEnabledInEpochCalled = func(flag core.EnableEpochFlag, epoch uint32) bool {
			return flag == common.StakingV2Flag
		}
		arguments := createMockMetaArguments(coreC, dataC, bootstrapC, statusC)

		mb := &block.MetaBlock{
			Nonce: 1,
			Epoch: 1,
			EpochStart: block.EpochStart{
				Economics: block.Economics{
					RewardsForProtocolSustainability: big.NewInt(0),
				},
			},
		}

		expectedRootHash := []byte("root hash")
		arguments.ValidatorStatisticsProcessor = &testscommon.ValidatorStatisticsProcessorStub{
			RootHashCalled: func() ([]byte, error) {
				return expectedRootHash, nil
			},
			GetValidatorInfoForRootHashCalled: func(rootHash []byte) (state.ShardValidatorsInfoMapHandler, error) {
				assert.Equal(t, expectedRootHash, rootHash)

				return expectedValidatorsInfo, nil
			},
		}

		wasCalled := false
		arguments.EpochSystemSCProcessor = &testscommon.EpochStartSystemSCStub{
			ProcessSystemSmartContractCalled: func(validatorsInfo state.ShardValidatorsInfoMapHandler, header data.HeaderHandler) error {
				wasCalled = true
				assert.Equal(t, mb, header)
				return nil
			},
		}

		expectedRewardsForProtocolSustain := big.NewInt(11)
		arguments.EpochRewardsCreator = &testscommon.RewardsCreatorStub{
			CreateRewardsMiniBlocksCalled: func(
				metaBlock data.MetaHeaderHandler, validatorsInfo state.ShardValidatorsInfoMapHandler, computedEconomics *block.Economics,
			) (block.MiniBlockSlice, error) {
				assert.Equal(t, expectedValidatorsInfo, validatorsInfo)
				assert.Equal(t, mb, metaBlock)
				assert.True(t, wasCalled)
				return rewardMiniBlocks, nil
			},
			GetAcceleratorRewardsCalled: func() *big.Int {
				return expectedRewardsForProtocolSustain
			},
		}

		arguments.EpochValidatorInfoCreator = &testscommon.EpochValidatorInfoCreatorStub{
			CreateValidatorInfoMiniBlocksCalled: func(validatorsInfo state.ShardValidatorsInfoMapHandler, epoch uint32) (block.MiniBlockSlice, error) {
				assert.Equal(t, expectedValidatorsInfo, validatorsInfo)
				assert.Equal(t, mb.GetEpoch(), epoch)
				return validatorInfoMiniBlocks, nil
			},
		}

		mp, _ := processBlock.NewMetaProcessor(arguments)

		miniBlocks := make([]*block.MiniBlock, 0)
		miniBlocks = append(miniBlocks, rewardMiniBlocks...)
		miniBlocks = append(miniBlocks, validatorInfoMiniBlocks...)
		expectedBody := &block.Body{MiniBlocks: miniBlocks}

		body, err := mp.CreateEpochStartBody(mb)
		assert.Nil(t, err)
		assert.Equal(t, expectedBody, body)
		assert.Equal(t, expectedRewardsForProtocolSustain, mb.EpochStart.Economics.GetRewardsForProtocolSustainability())
	})
	t.Run("rewards V2 Not enabled", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		coreComponents.EnableEpochsHandlerField = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
				if flag == common.StakingV2Flag {
					return epoch >= 10
				}
				return false
			},
		}
		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		mb := &block.MetaBlock{
			Nonce: 1,
			Epoch: 1,
			EpochStart: block.EpochStart{
				Economics: block.Economics{
					RewardsForProtocolSustainability: big.NewInt(0),
				},
			},
		}

		expectedRootHash := []byte("root hash")
		arguments.ValidatorStatisticsProcessor = &testscommon.ValidatorStatisticsProcessorStub{
			RootHashCalled: func() ([]byte, error) {
				return expectedRootHash, nil
			},
			GetValidatorInfoForRootHashCalled: func(rootHash []byte) (state.ShardValidatorsInfoMapHandler, error) {
				assert.Equal(t, expectedRootHash, rootHash)
				return expectedValidatorsInfo, nil
			},
		}

		wasCalled := false
		expectedRewardsForProtocolSustain := big.NewInt(11)
		arguments.EpochRewardsCreator = &testscommon.RewardsCreatorStub{
			CreateRewardsMiniBlocksCalled: func(
				metaBlock data.MetaHeaderHandler, validatorsInfo state.ShardValidatorsInfoMapHandler, computedEconomics *block.Economics,
			) (block.MiniBlockSlice, error) {
				wasCalled = true
				assert.Equal(t, expectedValidatorsInfo, validatorsInfo)
				assert.Equal(t, mb, metaBlock)
				return rewardMiniBlocks, nil
			},
			GetAcceleratorRewardsCalled: func() *big.Int {
				return expectedRewardsForProtocolSustain
			},
		}

		arguments.EpochValidatorInfoCreator = &testscommon.EpochValidatorInfoCreatorStub{
			CreateValidatorInfoMiniBlocksCalled: func(validatorsInfo state.ShardValidatorsInfoMapHandler, epoch uint32) (block.MiniBlockSlice, error) {
				assert.Equal(t, expectedValidatorsInfo, validatorsInfo)
				assert.Equal(t, mb.GetEpoch(), epoch)
				return validatorInfoMiniBlocks, nil
			},
		}

		arguments.EpochSystemSCProcessor = &testscommon.EpochStartSystemSCStub{
			ProcessSystemSmartContractCalled: func(validatorsInfo state.ShardValidatorsInfoMapHandler, header data.HeaderHandler) error {
				assert.True(t, wasCalled)
				assert.Equal(t, mb, header)
				return nil
			},
		}

		mp, _ := processBlock.NewMetaProcessor(arguments)

		miniBlocks := make([]*block.MiniBlock, 0)
		miniBlocks = append(miniBlocks, rewardMiniBlocks...)
		miniBlocks = append(miniBlocks, validatorInfoMiniBlocks...)
		expectedBody := &block.Body{MiniBlocks: miniBlocks}

		body, err := mp.CreateEpochStartBody(mb)
		assert.Nil(t, err)
		assert.Equal(t, expectedBody, body)
		assert.Equal(t, expectedRewardsForProtocolSustain, mb.EpochStart.Economics.GetRewardsForProtocolSustainability())
	})
}

func TestMetaProcessor_getFinalMiniBlockHashes(t *testing.T) {
	t.Parallel()

	t.Run("scheduledMiniBlocks flag not set", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		mp, _ := processBlock.NewMetaProcessor(arguments)

		expectedMbHeaders := make([]data.MiniBlockHeaderHandler, 1)

		mbHeaders := mp.GetFinalMiniBlockHeaders(expectedMbHeaders)
		assert.Equal(t, expectedMbHeaders, mbHeaders)
	})

	t.Run("should work, return only final mini block header", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		coreComponents.EnableEpochsHandlerField = enableEpochsHandlerMock.NewEnableEpochsHandlerStub(common.ScheduledMiniBlocksFlag)
		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		mp, _ := processBlock.NewMetaProcessor(arguments)

		mbh1 := &block.MiniBlockHeader{
			Hash: []byte("hash1"),
		}
		mbhReserved1 := block.MiniBlockHeaderReserved{State: block.Proposed}
		mbh1.Reserved, _ = mbhReserved1.Marshal()

		mbh2 := &block.MiniBlockHeader{
			Hash: []byte("hash2"),
		}
		mbhReserved2 := block.MiniBlockHeaderReserved{State: block.Final}
		mbh2.Reserved, _ = mbhReserved2.Marshal()

		mbHeaders := []data.MiniBlockHeaderHandler{
			mbh1,
			mbh2,
		}

		expectedMbHeaders := []data.MiniBlockHeaderHandler{
			mbh2,
		}

		retMbHeaders := mp.GetFinalMiniBlockHeaders(mbHeaders)
		assert.Equal(t, expectedMbHeaders, retMbHeaders)
	})
}

func TestMetaProcessor_getAllMarshalledTxs(t *testing.T) {
	t.Parallel()

	arguments := createMockMetaArguments(createMockComponentHolders())
	arguments.EpochRewardsCreator = &testscommon.RewardsCreatorStub{
		CreateMarshalledDataCalled: func(body *block.Body) map[string][][]byte {
			marshalledData := make(map[string][][]byte)
			for _, miniBlock := range body.MiniBlocks {
				if miniBlock.Type != block.RewardsBlock {
					continue
				}
				marshalledData["rewards"] = append(marshalledData["rewards"], miniBlock.TxHashes...)
			}
			return marshalledData
		},
	}

	arguments.EpochValidatorInfoCreator = &testscommon.EpochValidatorInfoCreatorStub{
		CreateMarshalledDataCalled: func(body *block.Body) map[string][][]byte {
			marshalledData := make(map[string][][]byte)
			for _, miniBlock := range body.MiniBlocks {
				if miniBlock.Type != block.PeerBlock {
					continue
				}
				marshalledData["validatorInfo"] = append(marshalledData["validatorInfo"], miniBlock.TxHashes...)
			}
			return marshalledData
		},
	}

	mp, _ := processBlock.NewMetaProcessor(arguments)

	body := &block.Body{
		MiniBlocks: []*block.MiniBlock{
			{
				SenderShardID:   core.MetachainShardId,
				ReceiverShardID: 0,
				Type:            block.TxBlock,
				TxHashes: [][]byte{
					[]byte("a"),
					[]byte("b"),
					[]byte("c"),
				},
			},
			{
				SenderShardID:   core.MetachainShardId,
				ReceiverShardID: 0,
				Type:            block.RewardsBlock,
				TxHashes: [][]byte{
					[]byte("d"),
					[]byte("e"),
					[]byte("f"),
				},
			},
			{
				SenderShardID:   core.MetachainShardId,
				ReceiverShardID: 0,
				Type:            block.PeerBlock,
				TxHashes: [][]byte{
					[]byte("g"),
					[]byte("h"),
					[]byte("i"),
				},
			},
		},
	}

	allMarshalledTxs := mp.GetAllMarshalledTxs(body)

	require.Equal(t, 2, len(allMarshalledTxs))

	require.Equal(t, 3, len(allMarshalledTxs["rewards"]))
	require.Equal(t, 3, len(allMarshalledTxs["validatorInfo"]))

	assert.Equal(t, []byte("d"), allMarshalledTxs["rewards"][0])
	assert.Equal(t, []byte("e"), allMarshalledTxs["rewards"][1])
	assert.Equal(t, []byte("f"), allMarshalledTxs["rewards"][2])

	assert.Equal(t, []byte("g"), allMarshalledTxs["validatorInfo"][0])
	assert.Equal(t, []byte("h"), allMarshalledTxs["validatorInfo"][1])
	assert.Equal(t, []byte("i"), allMarshalledTxs["validatorInfo"][2])
}

func TestMetaProcessor_CrossChecksBlockHeightsMetrics(t *testing.T) {
	t.Parallel()

	requireInstance := require.New(t)

	savedMetrics := make(map[string]interface{})
	arguments := createMockMetaArguments(createMockComponentHolders())
	arguments.StatusCoreComponents = &factory.StatusCoreComponentsStub{
		AppStatusHandlerField: &statusHandlerMock.AppStatusHandlerStub{
			SetUInt64ValueHandler: func(key string, value uint64) {
				savedMetrics[key] = value
			},
			SetStringValueHandler: func(key string, value string) {
				savedMetrics[key] = value
			},
		},
	}
	arguments.BootstrapComponents = &mock.BootstrapComponentsMock{
		Coordinator:          mock.NewMultiShardsCoordinatorMock(3),
		HdrIntegrityVerifier: &mock.HeaderIntegrityVerifierStub{},
		VersionedHdrFactory: &testscommon.VersionedHeaderFactoryStub{
			CreateCalled: func(epoch uint32, _ uint64) data.HeaderHandler {
				return &block.MetaBlock{}
			},
		},
	}

	mp, _ := processBlock.NewMetaProcessor(arguments)

	mp.UpdateShardsHeadersNonce(0, 37)
	mp.UpdateShardsHeadersNonce(1, 38)
	mp.UpdateShardsHeadersNonce(2, 39)

	mp.SaveMetricCrossCheckBlockHeight()

	requireInstance.NotEmpty(savedMetrics)
	requireInstance.Equal("0: 37, 1: 38, 2: 39, ", savedMetrics["erd_cross_check_block_height"])
	requireInstance.Equal(uint64(37), savedMetrics["erd_cross_check_block_height_0"])
	requireInstance.Equal(uint64(38), savedMetrics["erd_cross_check_block_height_1"])
	requireInstance.Equal(uint64(39), savedMetrics["erd_cross_check_block_height_2"])
}

func TestMetaProcessor_PruneTrieAsyncHeader(t *testing.T) {
	t.Parallel()

	t.Run("prune trie for headerV3, prev header is headerV2", func(t *testing.T) {
		t.Parallel()

		rootHash1 := []byte("state root hash 1")
		validatorStatsRootHash1 := []byte("validator stats root hash 1")

		prevHeader := &block.MetaBlock{
			RootHash:               rootHash1,
			ValidatorStatsRootHash: validatorStatsRootHash1,
		}
		pruneTrieForHeaderV3Test(t, prevHeader, rootHash1, validatorStatsRootHash1)
	})

	t.Run("prune trie for headerV3, prev header is headerV3", func(t *testing.T) {
		t.Parallel()

		rootHash1 := []byte("state root hash 1")
		validatorStatsRootHash1 := []byte("validator stats root hash 1")
		prevHeader := &block.MetaBlockV3{
			LastExecutionResult: &block.MetaExecutionResultInfo{
				ExecutionResult: &block.BaseMetaExecutionResult{
					BaseExecutionResult: &block.BaseExecutionResult{
						RootHash: rootHash1,
					},
					ValidatorStatsRootHash: validatorStatsRootHash1,
				},
			},
		}
		pruneTrieForHeaderV3Test(t, prevHeader, rootHash1, validatorStatsRootHash1)
	})
}

func TestMetaProcessor_UpdateState(t *testing.T) {
	t.Parallel()

	t.Run("trigger updateStateStorage for metaBlock", func(t *testing.T) {
		t.Parallel()

		pruneCalledForUserAccounts := false
		pruneCalledForPeerAccounts := false
		cancelPruneCalledForUserAccounts := false
		cancelPruneCalledForPeerAccounts := false

		prevHeader := &block.MetaBlock{
			RootHash:               []byte("prev state root hash"),
			ValidatorStatsRootHash: []byte("prev validator stats root hash"),
		}
		coreComponents, dataComponents, boostrapComponents, statusComponents := createMockComponentHolders()
		dataPool := initDataPool()
		dataPool.HeadersCalled = func() dataRetriever.HeadersPool {
			return &mock.HeadersCacherStub{
				GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
					return prevHeader, nil
				},
			}
		}
		dataComponents.DataPool = dataPool
		arguments := createMockMetaArguments(coreComponents, dataComponents, boostrapComponents, statusComponents)
		arguments.AccountsDB = map[state.AccountsDbIdentifier]state.AccountsAdapter{
			state.UserAccountsState: &stateMock.AccountsStub{
				IsPruningEnabledCalled: func() bool {
					return true
				},
				CancelPruneCalled: func(rootHash []byte, identifier state.TriePruningIdentifier) {
					cancelPruneCalledForUserAccounts = true
				},
				PruneTrieCalled: func(rootHash []byte, identifier state.TriePruningIdentifier, handler state.PruningHandler) {
					pruneCalledForUserAccounts = true
				},
			},
			state.PeerAccountsState: &stateMock.AccountsStub{
				IsPruningEnabledCalled: func() bool {
					return true
				},
				CancelPruneCalled: func(rootHash []byte, identifier state.TriePruningIdentifier) {
					cancelPruneCalledForPeerAccounts = true
				},
				PruneTrieCalled: func(rootHash []byte, identifier state.TriePruningIdentifier, handler state.PruningHandler) {
					pruneCalledForPeerAccounts = true
				},
			},
		}

		mp, _ := processBlock.NewMetaProcessor(arguments)

		metaBlockHash := []byte("meta block hash")
		metaBlock := &block.MetaBlock{
			RootHash:               []byte("state root hash"),
			ValidatorStatsRootHash: []byte("validator stats root hash"),
		}

		mp.UpdateState(metaBlock, metaBlockHash)

		assert.True(t, pruneCalledForUserAccounts)
		assert.True(t, pruneCalledForPeerAccounts)
		assert.True(t, cancelPruneCalledForUserAccounts)
		assert.True(t, cancelPruneCalledForPeerAccounts)
	})
}

func pruneTrieForHeaderV3Test(t *testing.T, prevHeader data.HeaderHandler, rootHash1 []byte, validatorStatsRootHash1 []byte) {
	pruneCalledForUserAccounts := 0
	pruneCalledForPeerAccounts := 0
	cancelPruneCalledForUserAccounts := 0
	cancelPruneCalledForPeerAccounts := 0

	rootHash2 := []byte("state root hash 2")
	validatorStatsRootHash2 := []byte("validator stats root hash 2")

	metaBlockHash := []byte("metaHash")
	var metaBlockInPool data.HeaderHandler

	coreComponents, dataComponents, boostrapComponents, statusComponents := createMockComponentHolders()
	dataPool := initDataPool()
	dataPool.HeadersCalled = func() dataRetriever.HeadersPool {
		return &mock.HeadersCacherStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				if bytes.Equal(hash, metaBlockHash) {
					return metaBlockInPool, nil
				}

				return prevHeader, nil
			},
		}
	}
	dataComponents.DataPool = dataPool
	arguments := createMockMetaArguments(coreComponents, dataComponents, boostrapComponents, statusComponents)
	metaCoordinator := mock.NewMultipleShardsCoordinatorMock()
	metaCoordinator.CurrentShard = core.MetachainShardId
	boostrapComponents.Coordinator = metaCoordinator
	arguments.ForkDetector = &mock.ForkDetectorMock{
		GetHighestSettledBlockInfoCalled: func() (uint64, []byte) {
			return 1, metaBlockHash
		},
	}
	arguments.AccountsDB = map[state.AccountsDbIdentifier]state.AccountsAdapter{
		state.UserAccountsState: &stateMock.AccountsStub{
			IsPruningEnabledCalled: func() bool {
				return true
			},
			CancelPruneCalled: func(rootHash []byte, identifier state.TriePruningIdentifier) {
				if bytes.Equal(rootHash, rootHash1) {
					cancelPruneCalledForUserAccounts++
					return
				}
				if bytes.Equal(rootHash, rootHash2) {
					cancelPruneCalledForUserAccounts++
					return
				}
				assert.Fail(t, "unexpected root hash in CancelPruneCalled for user accounts")
			},
			PruneTrieCalled: func(rootHash []byte, identifier state.TriePruningIdentifier, handler state.PruningHandler) {
				if bytes.Equal(rootHash, rootHash1) {
					pruneCalledForUserAccounts++
					return
				}
				if bytes.Equal(rootHash, rootHash2) {
					pruneCalledForUserAccounts++
					return
				}
				assert.Fail(t, "unexpected root hash in PruneTrieCalled for user accounts")
			},
		},
		state.PeerAccountsState: &stateMock.AccountsStub{
			IsPruningEnabledCalled: func() bool {
				return true
			},
			CancelPruneCalled: func(rootHash []byte, identifier state.TriePruningIdentifier) {
				if bytes.Equal(rootHash, validatorStatsRootHash1) {
					cancelPruneCalledForPeerAccounts++
					return
				}
				if bytes.Equal(rootHash, validatorStatsRootHash2) {
					cancelPruneCalledForPeerAccounts++
					return
				}
				assert.Fail(t, "unexpected root hash in CancelPruneCalled for peer accounts")
			},
			PruneTrieCalled: func(rootHash []byte, identifier state.TriePruningIdentifier, handler state.PruningHandler) {
				if bytes.Equal(rootHash, validatorStatsRootHash1) {
					pruneCalledForPeerAccounts++
					return
				}
				if bytes.Equal(rootHash, validatorStatsRootHash2) {
					pruneCalledForPeerAccounts++
					return
				}
				assert.Fail(t, "unexpected root hash in PruneTrieCalled for peer accounts")
			},
		},
	}

	metaBlock := &block.MetaBlockV3{
		PrevHash: []byte("hash"),
		ExecutionResults: []*block.MetaExecutionResult{
			{
				ExecutionResult: &block.BaseMetaExecutionResult{
					BaseExecutionResult: &block.BaseExecutionResult{
						RootHash: rootHash2,
					},
					ValidatorStatsRootHash: validatorStatsRootHash2,
				},
			},
			{
				ExecutionResult: &block.BaseMetaExecutionResult{
					BaseExecutionResult: &block.BaseExecutionResult{
						RootHash: []byte("state root hash 3"),
					},
					ValidatorStatsRootHash: []byte("validator stats root hash 3"),
				},
			},
		},
		LastExecutionResult: &block.MetaExecutionResultInfo{
			ExecutionResult: &block.BaseMetaExecutionResult{
				BaseExecutionResult: &block.BaseExecutionResult{
					RootHash: []byte("state root hash 3"),
				},
				ValidatorStatsRootHash: []byte("validator stats root hash 3"),
			},
		},
	}

	metaBlockInPool = metaBlock

	mp, _ := processBlock.NewMetaProcessor(arguments)

	mp.PruneTrieAsyncHeader()

	assert.Equal(t, 2, pruneCalledForUserAccounts)
	assert.Equal(t, 2, pruneCalledForPeerAccounts)
	assert.Equal(t, 2, cancelPruneCalledForUserAccounts)
	assert.Equal(t, 2, cancelPruneCalledForPeerAccounts)
}

func TestMetaProcessor_prepareEpochStartBodyForTrigger(t *testing.T) {
	t.Parallel()

	metaBlockV3 := &block.MetaBlockV3{
		ExecutionResults: []*block.MetaExecutionResult{
			{
				ExecutionResult: &block.BaseMetaExecutionResult{
					BaseExecutionResult: &block.BaseExecutionResult{
						HeaderHash: []byte("hdrHash1"),
					},
				},
			},
			{
				ExecutionResult: &block.BaseMetaExecutionResult{
					BaseExecutionResult: &block.BaseExecutionResult{
						HeaderHash: []byte("hdrHash2"),
					},
				},
			},
		},
	}

	t.Run("meta header v1", func(t *testing.T) {
		t.Parallel()

		args := createMockMetaArguments(createMockComponentHolders())
		mp, _ := processBlock.NewMetaProcessor(args)

		body := &block.Body{MiniBlocks: []*block.MiniBlock{{ReceiverShardID: 1}}}
		res, err := mp.PrepareEpochStartBodyForTrigger(&block.MetaBlock{}, body)
		require.Nil(t, err)
		require.Equal(t, body, res)
	})

	t.Run("cannot get executed mbs from data pool", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		dataPoolMock := initDataPool()
		dataPoolMock.ExecutedMiniBlocksCalled = func() storage.Cacher {
			return &cache.CacherStub{
				GetCalled: func(key []byte) (value interface{}, ok bool) {
					return nil, false
				},
			}
		}

		dataComponents.DataPool = dataPoolMock
		args := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		mp, _ := processBlock.NewMetaProcessor(args)
		res, err := mp.PrepareEpochStartBodyForTrigger(metaBlockV3, nil)
		require.Nil(t, res)
		require.ErrorIs(t, err, trie.ErrKeyNotFound)
	})

	t.Run("retrieved data from pool is not byte array", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		dataPoolMock := initDataPool()
		dataPoolMock.ExecutedMiniBlocksCalled = func() storage.Cacher {
			return &cache.CacherStub{
				GetCalled: func(key []byte) (value interface{}, ok bool) {
					return "data as string", true
				},
			}
		}

		dataComponents.DataPool = dataPoolMock
		args := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		mp, _ := processBlock.NewMetaProcessor(args)
		res, err := mp.PrepareEpochStartBodyForTrigger(metaBlockV3, nil)
		require.Nil(t, res)
		require.ErrorIs(t, err, process.ErrWrongTypeAssertion)
	})

	t.Run("cannot assert to miniblocks, should fail", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		dataPoolMock := initDataPool()
		dataPoolMock.ExecutedMiniBlocksCalled = func() storage.Cacher {
			return &cache.CacherStub{
				GetCalled: func(key []byte) (value interface{}, ok bool) {
					return []*block.HeaderV2{}, true
				},
			}
		}

		dataComponents.DataPool = dataPoolMock
		args := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		mp, _ := processBlock.NewMetaProcessor(args)

		res, err := mp.PrepareEpochStartBodyForTrigger(metaBlockV3, nil)
		require.Nil(t, res)
		require.ErrorIs(t, err, process.ErrWrongTypeAssertion)
	})

	t.Run("should work", func(t *testing.T) {
		t.Parallel()

		hdrHash1 := []byte("hdrHash1")
		hdrHash2 := []byte("hdrHash2")

		metaBlock := &block.MetaBlockV3{
			ExecutionResults: []*block.MetaExecutionResult{
				{
					ExecutionResult: &block.BaseMetaExecutionResult{
						BaseExecutionResult: &block.BaseExecutionResult{
							HeaderHash: hdrHash1,
						},
					},
				},
				{
					ExecutionResult: &block.BaseMetaExecutionResult{
						BaseExecutionResult: &block.BaseExecutionResult{
							HeaderHash: hdrHash2,
						},
					},
				},
			},
		}

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		dataPoolMock := initDataPool()

		mbs := []*block.MiniBlock{
			{
				Type: block.PeerBlock,
			},
			{
				Type: block.RewardsBlock,
			},
		}

		dataPoolMock.ExecutedMiniBlocksCalled = func() storage.Cacher {
			return &cache.CacherStub{
				GetCalled: func(key []byte) (value interface{}, ok bool) {
					if bytes.Equal(key, hdrHash1) {
						return mbs, true
					}

					return []*block.MiniBlock{}, true
				},
			}
		}

		dataComponents.DataPool = dataPoolMock
		args := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		mp, _ := processBlock.NewMetaProcessor(args)

		res, err := mp.PrepareEpochStartBodyForTrigger(metaBlock, nil)
		require.Nil(t, err)
		require.Equal(t, &block.Body{MiniBlocks: mbs}, res)
	})
}

func TestMetaProcessor_commitEpochStartMetaBlockV3(t *testing.T) {
	t.Parallel()

	metaBlockV3 := &block.MetaBlockV3{
		ExecutionResults: []*block.MetaExecutionResult{
			{
				ExecutionResult: &block.BaseMetaExecutionResult{
					BaseExecutionResult: &block.BaseExecutionResult{
						HeaderHash: []byte("hdrHash1"),
					},
				},
			},
		},
		EpochStart: block.EpochStart{LastFinalizedHeaders: make([]block.EpochStartShardData, 1)},
	}

	mbs := []*block.MiniBlock{
		{
			Type: block.PeerBlock,
		},
	}

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	dataPoolMock := initDataPool()
	dataPoolMock.ExecutedMiniBlocksCalled = func() storage.Cacher {
		return &cache.CacherStub{
			GetCalled: func(key []byte) (value interface{}, ok bool) {
				return mbs, true
			},
		}
	}
	dataComponents.DataPool = dataPoolMock

	expectedBody := &block.Body{MiniBlocks: mbs}

	args := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	args.EpochStartTrigger = &mock.EpochStartTriggerStub{
		SetProcessedCalled: func(header data.HeaderHandler, body data.BodyHandler) {
			require.Equal(t, metaBlockV3, header)
			require.Equal(t, expectedBody, body)
		},
	}

	wg := sync.WaitGroup{}
	wg.Add(2)
	args.EpochRewardsCreator = &testscommon.RewardsCreatorStub{
		SaveBlockDataToStorageCalled: func(metaBlock data.MetaHeaderHandler, body *block.Body) {
			wg.Done()
			require.Equal(t, metaBlockV3, metaBlock)
			require.Equal(t, expectedBody, body)
		},
	}
	args.EpochValidatorInfoCreator = &testscommon.EpochValidatorInfoCreatorStub{
		SaveBlockDataToStorageCalled: func(metaBlock data.HeaderHandler, body *block.Body) {
			wg.Done()
			require.Equal(t, metaBlockV3, metaBlock)
			require.Equal(t, expectedBody, body)
		},
	}

	mp, _ := processBlock.NewMetaProcessor(args)

	// Call this with empty block body
	err := mp.CommitEpochStart(metaBlockV3, &block.Body{})
	require.Nil(t, err)
	wg.Wait()
}

func TestPrepareBlockHeaderInternalMapForValidatorProcessor(t *testing.T) {
	t.Parallel()

	t.Run("get current block header should work", func(t *testing.T) {
		t.Parallel()

		metaHdr := &block.MetaBlock{}
		metaHdrHash := []byte("hash")
		wasAddHeaderNotUsedInBlockCalled := false

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		dataComponents.BlockChain = &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return metaHdr
			},
			GetCurrentBlockHeaderHashCalled: func() []byte {
				return metaHdrHash
			},
		}
		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		hdrsForCurrBlock := &testscommon.HeadersForBlockMock{
			AddHeaderNotUsedInBlockCalled: func(hash string, header data.HeaderHandler) {
				require.Equal(t, string(metaHdrHash), hash)
				require.Equal(t, metaHdr, header)
				wasAddHeaderNotUsedInBlockCalled = true
			},
		}
		arguments.HeadersForBlock = hdrsForCurrBlock

		mp, _ := processBlock.NewMetaProcessor(arguments)
		mp.PrepareBlockHeaderInternalMapForValidatorProcessor(&block.MetaBlock{})
		require.True(t, wasAddHeaderNotUsedInBlockCalled)
	})
	t.Run("get last executed block for headerV3 should work", func(t *testing.T) {
		t.Parallel()

		metaHdr := &block.MetaBlockV3{}
		metaHdrHash := []byte("hash")
		wasAddHeaderNotUsedInBlockCalled := false

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		dataComponents.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutedBlockHeaderCalled: func() data.HeaderHandler {
				return metaHdr
			},
			GetLastExecutedBlockInfoCalled: func() (uint64, []byte, []byte) {
				return 0, metaHdrHash, nil
			},
		}
		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		hdrsForCurrBlock := &testscommon.HeadersForBlockMock{
			AddHeaderNotUsedInBlockCalled: func(hash string, header data.HeaderHandler) {
				require.Equal(t, string(metaHdrHash), hash)
				require.Equal(t, metaHdr, header)
				wasAddHeaderNotUsedInBlockCalled = true
			},
		}
		arguments.HeadersForBlock = hdrsForCurrBlock

		mp, _ := processBlock.NewMetaProcessor(arguments)
		mp.PrepareBlockHeaderInternalMapForValidatorProcessor(&block.MetaBlockV3{})
		require.True(t, wasAddHeaderNotUsedInBlockCalled)
	})
}

func TestUpdatePeerState(t *testing.T) {
	t.Parallel()

	t.Run("update peer state should work", func(t *testing.T) {
		t.Parallel()

		hdr := &block.MetaBlock{}
		expectedRootHash := []byte("rootHash")
		wasUpdatePeerStateCalled := false

		arguments := createMockMetaArguments(createMockComponentHolders())
		arguments.ValidatorStatisticsProcessor = &testscommon.ValidatorStatisticsProcessorStub{
			UpdatePeerStateCalled: func(header data.MetaHeaderHandler) ([]byte, error) {
				require.Equal(t, hdr, header)
				wasUpdatePeerStateCalled = true
				return expectedRootHash, nil
			},
		}

		mp, _ := processBlock.NewMetaProcessor(arguments)
		rootHash, err := mp.UpdatePeerState(hdr, map[string]data.HeaderHandler{"": &block.MetaBlock{}})
		require.NoError(t, err)
		require.Equal(t, expectedRootHash, rootHash)
		require.True(t, wasUpdatePeerStateCalled)
	})
	t.Run("update peer state v3 missing last execution result, should error", func(t *testing.T) {
		t.Parallel()

		hdr := &block.MetaBlockV3{}
		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		dataComponents.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				return nil
			},
		}
		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		mp, _ := processBlock.NewMetaProcessor(arguments)
		rootHash, err := mp.UpdatePeerState(hdr, map[string]data.HeaderHandler{"": &block.MetaBlockV3{}})
		require.ErrorContains(t, err, "missing last execution result")
		require.Nil(t, rootHash)
	})
	t.Run("update peer state v3 invalid last execution result, should error", func(t *testing.T) {
		t.Parallel()

		hdr := &block.MetaBlockV3{}
		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		dataComponents.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				return &block.ExecutionResult{}
			},
		}
		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		mp, _ := processBlock.NewMetaProcessor(arguments)
		rootHash, err := mp.UpdatePeerState(hdr, map[string]data.HeaderHandler{"": &block.MetaBlockV3{}})
		require.ErrorIs(t, err, process.ErrWrongTypeAssertion)
		require.Nil(t, rootHash)
	})
	t.Run("update peer state v3 should work", func(t *testing.T) {
		t.Parallel()

		hdr := &block.MetaBlockV3{}
		metaExecResult := &block.MetaExecutionResult{}
		wasUpdatePeerStateCalled := false

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		dataComponents.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				return metaExecResult
			},
		}
		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.ValidatorStatisticsProcessor = &testscommon.ValidatorStatisticsProcessorStub{
			UpdatePeerStateV3Called: func(header data.MetaHeaderHandler, metaExecutionResult data.MetaExecutionResultHandler) ([]byte, error) {
				require.Equal(t, hdr, header)
				require.Equal(t, metaExecResult, metaExecutionResult)
				wasUpdatePeerStateCalled = true

				return make([]byte, 0), nil
			},
		}

		mp, _ := processBlock.NewMetaProcessor(arguments)
		_, err := mp.UpdatePeerState(hdr, map[string]data.HeaderHandler{"": &block.MetaBlockV3{}})
		require.NoError(t, err)
		require.True(t, wasUpdatePeerStateCalled)
	})
	t.Run("update peer state v3 in supernova enable round", func(t *testing.T) {
		t.Parallel()

		prevHash := []byte("prevHdr")
		hdr := &block.MetaBlockV3{PrevHash: prevHash}

		accFees := big.NewInt(1)
		devFees := big.NewInt(2)

		expectedExecRes := &block.MetaExecutionResult{
			AccumulatedFees: accFees,
			DeveloperFees:   devFees,
		}
		prevHdr := &block.MetaBlock{
			AccumulatedFees: accFees,
			DeveloperFees:   devFees,
		}

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		coreComponents.EnableRoundsHandlerField = &testscommon.EnableRoundsHandlerStub{
			IsFlagEnabledInRoundCalled: func(flag common.EnableRoundFlag, round uint64) bool {
				return flag == common.SupernovaRoundFlag
			},
		}

		dataComponents.BlockChain = &testscommon.ChainHandlerStub{
			GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
				require.Fail(t, "should not get last execution result from blockchain hook")
				return nil
			},
		}

		wasUpdatePeerStateCalled := false
		expectedRootHash := []byte("rootHash")
		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.ValidatorStatisticsProcessor = &testscommon.ValidatorStatisticsProcessorStub{
			UpdatePeerStateV3Called: func(header data.MetaHeaderHandler, metaExecutionResult data.MetaExecutionResultHandler) ([]byte, error) {
				require.Equal(t, hdr, header)
				require.Equal(t, expectedExecRes, metaExecutionResult)
				wasUpdatePeerStateCalled = true

				return expectedRootHash, nil
			},
		}

		mp, _ := processBlock.NewMetaProcessor(arguments)

		// No previous header found in cache, should return error
		mapCache := make(map[string]data.HeaderHandler)
		rootHash, err := mp.UpdatePeerState(hdr, mapCache)
		require.Nil(t, rootHash)
		require.ErrorIs(t, err, processBlock.ErrNilPreviousHdr)
		require.False(t, wasUpdatePeerStateCalled)

		mapCache[string(prevHash)] = prevHdr
		rootHash, err = mp.UpdatePeerState(hdr, mapCache)
		require.Nil(t, err)
		require.Equal(t, expectedRootHash, rootHash)
		require.True(t, wasUpdatePeerStateCalled)
	})
}

func Test_getCurrentlyAccumulatedFees(t *testing.T) {
	t.Parallel()

	t.Run("should return reset fees for epoch start v3", func(t *testing.T) {
		t.Parallel()

		mp, err := processBlock.ConstructPartialMetaBlockProcessorForTest(map[string]interface{}{})
		require.NoError(t, err)

		metaBlock := &block.MetaBlockV3{
			EpochChangeProposed: true,
		}
		currentlyAccumulatedFeesInEpoch, currentDevFeesInEpoch, err := mp.GetCurrentlyAccumulatedFees(metaBlock)
		require.Nil(t, err)
		require.Equal(t, big.NewInt(0), currentDevFeesInEpoch)
		require.Equal(t, big.NewInt(0), currentlyAccumulatedFeesInEpoch)
	})

	t.Run("should return err in case of nil last execution result", func(t *testing.T) {
		t.Parallel()

		mp, err := processBlock.ConstructPartialMetaBlockProcessorForTest(map[string]interface{}{
			"blockChain": &testscommon.ChainHandlerStub{
				GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
					return nil
				},
			},
		})
		require.NoError(t, err)

		metaBlock := &block.MetaBlockV3{}
		currentlyAccumulatedFeesInEpoch, currentDevFeesInEpoch, err := mp.GetCurrentlyAccumulatedFees(metaBlock)
		require.Equal(t, big.NewInt(0), currentlyAccumulatedFeesInEpoch)
		require.Equal(t, big.NewInt(0), currentDevFeesInEpoch)
		require.Nil(t, err)
	})

	t.Run("should return accumulated fees for v3 from last executed block", func(t *testing.T) {
		t.Parallel()

		mp, err := processBlock.ConstructPartialMetaBlockProcessorForTest(map[string]interface{}{
			"blockChain": &testscommon.ChainHandlerStub{
				GetLastExecutionResultCalled: func() data.BaseExecutionResultHandler {
					return &block.BaseMetaExecutionResult{
						AccumulatedFeesInEpoch: big.NewInt(10),
						DevFeesInEpoch:         big.NewInt(10),
					}
				},
			},
		})
		require.NoError(t, err)

		metaBlock := &block.MetaBlockV3{
			LastExecutionResult: &block.MetaExecutionResultInfo{
				ExecutionResult: &block.BaseMetaExecutionResult{
					AccumulatedFeesInEpoch: big.NewInt(12),
					DevFeesInEpoch:         big.NewInt(12),
				},
			},
		}
		currentlyAccumulatedFeesInEpoch, currentDevFeesInEpoch, err := mp.GetCurrentlyAccumulatedFees(metaBlock)
		require.Nil(t, err)
		require.Equal(t, big.NewInt(10), currentDevFeesInEpoch)
		require.Equal(t, big.NewInt(10), currentlyAccumulatedFeesInEpoch)
	})

	t.Run("should return reset values in case of not v3 and nil current block header", func(t *testing.T) {
		t.Parallel()

		mp, err := processBlock.ConstructPartialMetaBlockProcessorForTest(map[string]interface{}{
			"blockChain": &testscommon.ChainHandlerStub{
				GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
					return nil
				},
			},
		})
		require.NoError(t, err)

		metaBlock := &block.MetaBlock{}
		currentlyAccumulatedFeesInEpoch, currentDevFeesInEpoch, err := mp.GetCurrentlyAccumulatedFees(metaBlock)
		require.Nil(t, err)
		require.Equal(t, big.NewInt(0), currentDevFeesInEpoch)
		require.Equal(t, big.NewInt(0), currentlyAccumulatedFeesInEpoch)
	})

	t.Run("should return ErrWrongTypeAssertion because of wrong type of last current block header", func(t *testing.T) {
		t.Parallel()

		mp, err := processBlock.ConstructPartialMetaBlockProcessorForTest(map[string]interface{}{
			"blockChain": &testscommon.ChainHandlerStub{
				GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
					return &block.Header{}
				},
			},
		})
		require.NoError(t, err)

		metaBlock := &block.MetaBlock{}
		_, _, err = mp.GetCurrentlyAccumulatedFees(metaBlock)
		require.Equal(t, common.ErrWrongTypeAssertion, err)
	})

	t.Run("should return reset values in case of not v3 and epoch start block", func(t *testing.T) {
		t.Parallel()

		mp, err := processBlock.ConstructPartialMetaBlockProcessorForTest(map[string]interface{}{
			"blockChain": &testscommon.ChainHandlerStub{
				GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
					return &block.MetaBlock{
						EpochStart: block.EpochStart{
							LastFinalizedHeaders: []block.EpochStartShardData{
								{}, {}, {},
							},
						},
					}
				},
			},
		})
		require.NoError(t, err)

		metaBlock := &block.MetaBlock{}
		currentlyAccumulatedFeesInEpoch, currentDevFeesInEpoch, err := mp.GetCurrentlyAccumulatedFees(metaBlock)
		require.Nil(t, err)
		require.Equal(t, big.NewInt(0), currentDevFeesInEpoch)
		require.Equal(t, big.NewInt(0), currentlyAccumulatedFeesInEpoch)
	})

	t.Run("should accumulate fees", func(t *testing.T) {
		t.Parallel()

		mp, err := processBlock.ConstructPartialMetaBlockProcessorForTest(map[string]interface{}{
			"blockChain": &testscommon.ChainHandlerStub{
				GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
					return &block.MetaBlock{
						AccumulatedFeesInEpoch: big.NewInt(5),
						DevFeesInEpoch:         big.NewInt(5),
					}
				},
			},
		})
		require.NoError(t, err)

		metaBlock := &block.MetaBlock{}
		currentlyAccumulatedFeesInEpoch, currentDevFeesInEpoch, err := mp.GetCurrentlyAccumulatedFees(metaBlock)
		require.Nil(t, err)
		require.Equal(t, big.NewInt(5), currentDevFeesInEpoch)
		require.Equal(t, big.NewInt(5), currentlyAccumulatedFeesInEpoch)
	})
}

func TestMetaProcessor_CommitBlockV3FailAfterHeadMutationShouldRestoreChainHead(t *testing.T) {
	t.Parallel()

	t.Run("should restore nil head after failed V3 commit", func(t *testing.T) {
		t.Parallel()

		genesisHeaderHash := []byte("genesis_hash")
		computedHeaderHash := []byte("computed_header_hash")

		var currentHeader data.HeaderHandler
		var currentHeaderHash []byte

		testBlockchain := &testscommon.ChainHandlerStub{
			GetGenesisHeaderCalled: func() data.HeaderHandler {
				return &block.MetaBlock{Nonce: 0}
			},
			GetGenesisHeaderHashCalled: func() []byte {
				return genesisHeaderHash
			},
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return currentHeader
			},
			GetCurrentBlockHeaderHashCalled: func() []byte {
				return currentHeaderHash
			},
			SetCurrentBlockHeaderCalled: func(header data.HeaderHandler) error {
				currentHeader = header
				return nil
			},
			SetCurrentBlockHeaderHashCalled: func(hash []byte) {
				currentHeaderHash = hash
			},
			SetFinalBlockInfoCalled: func(nonce uint64, headerHash []byte, rootHash []byte) {},
		}

		v3Header := &block.MetaBlockV3{
			Nonce:    1,
			Round:    1,
			PrevHash: genesisHeaderHash,
			LastExecutionResult: &block.MetaExecutionResultInfo{
				ExecutionResult: &block.BaseMetaExecutionResult{
					BaseExecutionResult: &block.BaseExecutionResult{
						HeaderHash:  []byte("nonexistent_exec_result_hash"),
						HeaderNonce: 1,
						RootHash:    []byte("exec_root_hash"),
					},
				},
			},
		}
		body := &block.Body{}

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		coreComponents.Hash = &mock.HasherStub{
			ComputeCalled: func(s string) []byte {
				return computedHeaderHash
			},
		}

		dataComponents.BlockChain = testBlockchain
		dataComponents.Storage = initStore()

		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.ExecutionManager = &processMocks.ExecutionManagerMock{}
		arguments.ForkDetector = &mock.ForkDetectorMock{}
		arguments.BlockTracker = mock.NewBlockTrackerMock(mock.NewOneShardCoordinatorMock(), createGenesisBlocks(mock.NewOneShardCoordinatorMock()))

		mp, err := processBlock.NewMetaProcessor(arguments)
		require.Nil(t, err)

		require.Nil(t, testBlockchain.GetCurrentBlockHeader())
		require.Nil(t, testBlockchain.GetCurrentBlockHeaderHash())

		err = mp.CommitBlock(v3Header, body)
		require.NotNil(t, err)

		assert.Nil(t, testBlockchain.GetCurrentBlockHeader(),
			"currentBlockHeader should be restored to nil after failed V3 commit")
		assert.Nil(t, testBlockchain.GetCurrentBlockHeaderHash(),
			"currentBlockHeaderHash should be restored to nil after failed V3 commit")
	})

	t.Run("should restore non-nil head after failed V3 commit", func(t *testing.T) {
		t.Parallel()

		prevHeaderHash := []byte("prev_header_hash")
		computedHeaderHash := []byte("computed_header_hash")

		prevHeader := &block.MetaBlockV3{
			Nonce: 5,
			Round: 10,
			LastExecutionResult: &block.MetaExecutionResultInfo{
				ExecutionResult: &block.BaseMetaExecutionResult{
					BaseExecutionResult: &block.BaseExecutionResult{
						HeaderHash:  []byte("prev_exec_hash"),
						HeaderNonce: 5,
						RootHash:    []byte("prev_root_hash"),
					},
				},
			},
		}

		var currentHeader data.HeaderHandler = prevHeader
		currentHeaderHash := make([]byte, len(prevHeaderHash))
		copy(currentHeaderHash, prevHeaderHash)

		testBlockchain := &testscommon.ChainHandlerStub{
			GetGenesisHeaderCalled: func() data.HeaderHandler {
				return &block.MetaBlock{Nonce: 0}
			},
			GetGenesisHeaderHashCalled: func() []byte {
				return []byte("genesis_hash")
			},
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return currentHeader
			},
			GetCurrentBlockHeaderHashCalled: func() []byte {
				return currentHeaderHash
			},
			SetCurrentBlockHeaderCalled: func(header data.HeaderHandler) error {
				currentHeader = header
				return nil
			},
			SetCurrentBlockHeaderHashCalled: func(hash []byte) {
				currentHeaderHash = hash
			},
			SetFinalBlockInfoCalled: func(nonce uint64, headerHash []byte, rootHash []byte) {},
		}

		v3Header := &block.MetaBlockV3{
			Nonce:    6,
			Round:    12,
			PrevHash: prevHeaderHash,
			LastExecutionResult: &block.MetaExecutionResultInfo{
				ExecutionResult: &block.BaseMetaExecutionResult{
					BaseExecutionResult: &block.BaseExecutionResult{
						HeaderHash:  []byte("nonexistent_exec_result_hash"),
						HeaderNonce: 6,
						RootHash:    []byte("exec_root_hash"),
					},
				},
			},
		}
		body := &block.Body{}

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		coreComponents.Hash = &mock.HasherStub{
			ComputeCalled: func(s string) []byte {
				return computedHeaderHash
			},
		}

		dataComponents.BlockChain = testBlockchain
		dataComponents.Storage = initStore()

		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.ExecutionManager = &processMocks.ExecutionManagerMock{}
		arguments.ForkDetector = &mock.ForkDetectorMock{}
		arguments.BlockTracker = mock.NewBlockTrackerMock(mock.NewOneShardCoordinatorMock(), createGenesisBlocks(mock.NewOneShardCoordinatorMock()))

		mp, err := processBlock.NewMetaProcessor(arguments)
		require.Nil(t, err)

		require.Equal(t, prevHeader, testBlockchain.GetCurrentBlockHeader())
		require.Equal(t, prevHeaderHash, testBlockchain.GetCurrentBlockHeaderHash())

		err = mp.CommitBlock(v3Header, body)
		require.NotNil(t, err)

		assert.Equal(t, prevHeader, testBlockchain.GetCurrentBlockHeader(),
			"currentBlockHeader should be restored to previous header after failed V3 commit")
		assert.Equal(t, prevHeaderHash, testBlockchain.GetCurrentBlockHeaderHash(),
			"currentBlockHeaderHash should be restored to previous hash after failed V3 commit")
	})
}

func TestMetaProcessor_CancelPruneForDismissedExecutionResults(t *testing.T) {
	t.Parallel()

	t.Run("both pruning disabled should not call CancelPrune", func(t *testing.T) {
		t.Parallel()

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
			IsPruningEnabledCalled: func() bool { return false },
			CancelPruneCalled: func(rootHash []byte, identifier state.TriePruningIdentifier) {
				require.Fail(t, "CancelPrune should not be called on user accounts")
			},
		}
		arguments.AccountsDB[state.PeerAccountsState] = &stateMock.AccountsStub{
			IsPruningEnabledCalled: func() bool { return false },
			CancelPruneCalled: func(rootHash []byte, identifier state.TriePruningIdentifier) {
				require.Fail(t, "CancelPrune should not be called on peer accounts")
			},
		}

		mp, err := processBlock.NewMetaProcessor(arguments)
		require.Nil(t, err)

		batches := []executionTrack.DismissedBatch{
			{
				AnchorResult: &block.MetaExecutionResult{
					ExecutionResult: &block.BaseMetaExecutionResult{
						BaseExecutionResult:    &block.BaseExecutionResult{RootHash: []byte("R0")},
						ValidatorStatsRootHash: []byte("V0"),
					},
				},
				Results: []data.BaseExecutionResultHandler{
					&block.MetaExecutionResult{
						ExecutionResult: &block.BaseMetaExecutionResult{
							BaseExecutionResult:    &block.BaseExecutionResult{RootHash: []byte("R1")},
							ValidatorStatsRootHash: []byte("V1"),
						},
					},
				},
			},
		}
		mp.CancelPruneForDismissedExecutionResults(batches)
	})
	t.Run("user and peer pruning enabled should cancel prune for both", func(t *testing.T) {
		t.Parallel()

		type cancelPruneCall struct {
			rootHash   []byte
			identifier state.TriePruningIdentifier
		}
		userCalls := make([]cancelPruneCall, 0)
		peerCalls := make([]cancelPruneCall, 0)

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
			IsPruningEnabledCalled: func() bool { return true },
			CancelPruneCalled: func(rootHash []byte, identifier state.TriePruningIdentifier) {
				userCalls = append(userCalls, cancelPruneCall{rootHash: rootHash, identifier: identifier})
			},
		}
		arguments.AccountsDB[state.PeerAccountsState] = &stateMock.AccountsStub{
			IsPruningEnabledCalled: func() bool { return true },
			CancelPruneCalled: func(rootHash []byte, identifier state.TriePruningIdentifier) {
				peerCalls = append(peerCalls, cancelPruneCall{rootHash: rootHash, identifier: identifier})
			},
		}

		mp, err := processBlock.NewMetaProcessor(arguments)
		require.Nil(t, err)

		// Dismissed chain: anchor(R0,V0) -> (R1,V1) -> (R2,V2)
		batches := []executionTrack.DismissedBatch{
			{
				AnchorResult: &block.MetaExecutionResult{
					ExecutionResult: &block.BaseMetaExecutionResult{
						BaseExecutionResult:    &block.BaseExecutionResult{RootHash: []byte("R0")},
						ValidatorStatsRootHash: []byte("V0"),
					},
				},
				Results: []data.BaseExecutionResultHandler{
					&block.MetaExecutionResult{
						ExecutionResult: &block.BaseMetaExecutionResult{
							BaseExecutionResult:    &block.BaseExecutionResult{RootHash: []byte("R1")},
							ValidatorStatsRootHash: []byte("V1"),
						},
					},
					&block.MetaExecutionResult{
						ExecutionResult: &block.BaseMetaExecutionResult{
							BaseExecutionResult:    &block.BaseExecutionResult{RootHash: []byte("R2")},
							ValidatorStatsRootHash: []byte("V2"),
						},
					},
				},
			},
		}
		mp.CancelPruneForDismissedExecutionResults(batches)

		// User accounts: 2 transitions, 2 CancelPrune calls each = 4
		require.Len(t, userCalls, 4)
		require.Equal(t, []byte("R1"), userCalls[0].rootHash)
		require.Equal(t, state.NewRoot, userCalls[0].identifier)
		require.Equal(t, []byte("R0"), userCalls[1].rootHash)
		require.Equal(t, state.OldRoot, userCalls[1].identifier)
		require.Equal(t, []byte("R2"), userCalls[2].rootHash)
		require.Equal(t, state.NewRoot, userCalls[2].identifier)
		require.Equal(t, []byte("R1"), userCalls[3].rootHash)
		require.Equal(t, state.OldRoot, userCalls[3].identifier)

		// Peer accounts: 2 transitions, 2 CancelPrune calls each = 4
		require.Len(t, peerCalls, 4)
		require.Equal(t, []byte("V1"), peerCalls[0].rootHash)
		require.Equal(t, state.NewRoot, peerCalls[0].identifier)
		require.Equal(t, []byte("V0"), peerCalls[1].rootHash)
		require.Equal(t, state.OldRoot, peerCalls[1].identifier)
		require.Equal(t, []byte("V2"), peerCalls[2].rootHash)
		require.Equal(t, state.NewRoot, peerCalls[2].identifier)
		require.Equal(t, []byte("V1"), peerCalls[3].rootHash)
		require.Equal(t, state.OldRoot, peerCalls[3].identifier)
	})
	t.Run("result not implementing BaseMetaExecutionResultHandler should skip peer cancel prune", func(t *testing.T) {
		t.Parallel()

		userCancelCalls := 0
		peerCancelCalls := 0

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
			IsPruningEnabledCalled: func() bool { return true },
			CancelPruneCalled: func(rootHash []byte, identifier state.TriePruningIdentifier) {
				userCancelCalls++
			},
		}
		arguments.AccountsDB[state.PeerAccountsState] = &stateMock.AccountsStub{
			IsPruningEnabledCalled: func() bool { return true },
			CancelPruneCalled: func(rootHash []byte, identifier state.TriePruningIdentifier) {
				peerCancelCalls++
			},
		}

		mp, err := processBlock.NewMetaProcessor(arguments)
		require.Nil(t, err)

		// Use ExecutionResult (not MetaExecutionResult) - does NOT implement BaseMetaExecutionResultHandler
		batches := []executionTrack.DismissedBatch{
			{
				AnchorResult: &block.ExecutionResult{
					BaseExecutionResult: &block.BaseExecutionResult{RootHash: []byte("R0")},
				},
				Results: []data.BaseExecutionResultHandler{
					&block.ExecutionResult{
						BaseExecutionResult: &block.BaseExecutionResult{RootHash: []byte("R1")},
					},
				},
			},
		}
		mp.CancelPruneForDismissedExecutionResults(batches)

		// User accounts should still get CancelPrune (R0->R1 = 2 calls)
		require.Equal(t, 2, userCancelCalls)
		// Peer accounts should get 0 calls (validator root hashes are nil from non-meta results)
		require.Equal(t, 0, peerCancelCalls)
	})
	t.Run("only user pruning enabled should skip peer operations", func(t *testing.T) {
		t.Parallel()

		userCancelCalls := 0

		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
		arguments.AccountsDB[state.UserAccountsState] = &stateMock.AccountsStub{
			IsPruningEnabledCalled: func() bool { return true },
			CancelPruneCalled: func(rootHash []byte, identifier state.TriePruningIdentifier) {
				userCancelCalls++
			},
		}
		arguments.AccountsDB[state.PeerAccountsState] = &stateMock.AccountsStub{
			IsPruningEnabledCalled: func() bool { return false },
			CancelPruneCalled: func(rootHash []byte, identifier state.TriePruningIdentifier) {
				require.Fail(t, "CancelPrune should not be called on peer accounts when pruning disabled")
			},
		}

		mp, err := processBlock.NewMetaProcessor(arguments)
		require.Nil(t, err)

		batches := []executionTrack.DismissedBatch{
			{
				AnchorResult: &block.MetaExecutionResult{
					ExecutionResult: &block.BaseMetaExecutionResult{
						BaseExecutionResult:    &block.BaseExecutionResult{RootHash: []byte("R0")},
						ValidatorStatsRootHash: []byte("V0"),
					},
				},
				Results: []data.BaseExecutionResultHandler{
					&block.MetaExecutionResult{
						ExecutionResult: &block.BaseMetaExecutionResult{
							BaseExecutionResult:    &block.BaseExecutionResult{RootHash: []byte("R1")},
							ValidatorStatsRootHash: []byte("V1"),
						},
					},
				},
			},
		}
		mp.CancelPruneForDismissedExecutionResults(batches)

		require.Equal(t, 2, userCancelCalls)
	})
}

func TestMetaProcessor_VerifyShardDataAgainstHeadersFlagGating(t *testing.T) {
	t.Parallel()

	shardHeaderHash := []byte("shard_hdr_hash_1")
	makeShardHeader := func() *block.Header {
		return &block.Header{
			Nonce:           42,
			Round:           7,
			ShardID:         0,
			PrevHash:        []byte("prev"),
			PrevRandSeed:    []byte("prs"),
			PubKeysBitmap:   []byte("pkb"),
			AccumulatedFees: big.NewInt(0),
			DeveloperFees:   big.NewInt(0),
		}
	}

	buildArguments := func(flagEnabled bool, pendingCount int, lastSelfNotarizedNonce uint64) processBlock.ArgMetaProcessor {
		coreC, dataC, bootstrapC, statusC := createMockComponentHolders()
		handler, _ := coreC.EnableEpochsHandlerField.(*enableEpochsHandlerMock.EnableEpochsHandlerStub)
		handler.IsFlagEnabledInEpochCalled = func(flag core.EnableEpochFlag, _ uint32) bool {
			return flagEnabled && flag == common.FullShardDataValidationFlag
		}

		arguments := createMockMetaArguments(coreC, dataC, bootstrapC, statusC)

		hashes := make([][]byte, pendingCount)
		for i := range hashes {
			hashes[i] = []byte{byte(i)}
		}
		arguments.PendingMiniBlocksHandler = &mock.PendingMiniBlocksHandlerStub{
			GetPendingMiniBlocksCalled: func(uint32) [][]byte { return hashes },
		}

		bt := mock.NewBlockTrackerMock(mock.NewOneShardCoordinatorMock(), nil)
		bt.GetLastSelfNotarizedHeaderCalled = func(uint32) (data.HeaderHandler, []byte, error) {
			return &block.MetaBlock{Nonce: lastSelfNotarizedNonce}, nil, nil
		}
		arguments.BlockTracker = bt
		return arguments
	}

	t.Run("flag disabled ignores NumPendingMiniBlocks and LastIncludedMetaNonce", func(t *testing.T) {
		t.Parallel()

		mp, err := processBlock.NewMetaProcessor(buildArguments(false, 2, 999))
		require.NoError(t, err)

		shardHdr := makeShardHeader()
		mp.AddHdrHashToRequestedList(shardHdr, shardHeaderHash)

		sd := mp.BuildShardDataFromHeader(shardHdr, shardHeaderHash)
		sd.NumPendingMiniBlocks = 77
		sd.LastIncludedMetaNonce = 88

		metaHdr := &block.MetaBlock{ShardInfo: []block.ShardData{sd}}

		require.NoError(t, mp.VerifyShardDataAgainstHeaders(metaHdr))
	})

	t.Run("flag enabled matches computed NumPendingMiniBlocks and LastIncludedMetaNonce", func(t *testing.T) {
		t.Parallel()

		mp, err := processBlock.NewMetaProcessor(buildArguments(true, 2, 999))
		require.NoError(t, err)

		shardHdr := makeShardHeader()
		mp.AddHdrHashToRequestedList(shardHdr, shardHeaderHash)

		sd := mp.BuildShardDataFromHeader(shardHdr, shardHeaderHash)
		sd.NumPendingMiniBlocks = 2
		sd.LastIncludedMetaNonce = 999

		metaHdr := &block.MetaBlock{ShardInfo: []block.ShardData{sd}}

		require.NoError(t, mp.VerifyShardDataAgainstHeaders(metaHdr))
	})

	t.Run("flag enabled rejects mismatched NumPendingMiniBlocks", func(t *testing.T) {
		t.Parallel()

		mp, err := processBlock.NewMetaProcessor(buildArguments(true, 2, 999))
		require.NoError(t, err)

		shardHdr := makeShardHeader()
		mp.AddHdrHashToRequestedList(shardHdr, shardHeaderHash)

		sd := mp.BuildShardDataFromHeader(shardHdr, shardHeaderHash)
		sd.NumPendingMiniBlocks = 5
		sd.LastIncludedMetaNonce = 999

		metaHdr := &block.MetaBlock{ShardInfo: []block.ShardData{sd}}

		require.ErrorIs(t, mp.VerifyShardDataAgainstHeaders(metaHdr), process.ErrHeaderShardDataMismatch)
	})

	t.Run("flag enabled rejects mismatched LastIncludedMetaNonce", func(t *testing.T) {
		t.Parallel()

		mp, err := processBlock.NewMetaProcessor(buildArguments(true, 2, 999))
		require.NoError(t, err)

		shardHdr := makeShardHeader()
		mp.AddHdrHashToRequestedList(shardHdr, shardHeaderHash)

		sd := mp.BuildShardDataFromHeader(shardHdr, shardHeaderHash)
		sd.NumPendingMiniBlocks = 2
		sd.LastIncludedMetaNonce = 1234

		metaHdr := &block.MetaBlock{ShardInfo: []block.ShardData{sd}}

		require.ErrorIs(t, mp.VerifyShardDataAgainstHeaders(metaHdr), process.ErrHeaderShardDataMismatch)
	})
}

func TestMetaProcessor_CheckShardHeadersValidityContendedGate(t *testing.T) {
	t.Parallel()

	buildProcessorAndHeader := func(settled bool, withCompetitor bool, preSupernovaEra bool, supernovaRoundActivated bool) (interface {
		CheckShardHeadersValidity(header *block.MetaBlock) (map[uint32]data.HeaderHandler, error)
	}, *block.MetaBlock) {
		pool := dataRetrieverMock.NewPoolsHolderMock()
		noOfShards := uint32(5)
		coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
		coreComponents.Hash = &hashingMocks.HasherMock{}
		if supernovaRoundActivated {
			coreComponents.EnableRoundsHandlerField = testscommon.NewEnableRoundsHandlerStub(common.SupernovaRoundFlag)
		}
		coreComponents.EnableEpochsHandlerField = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledCalled: func(flag core.EnableEpochFlag) bool {
				return flag == common.SupernovaFlag
			},
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
				return !preSupernovaEra && flag == common.SupernovaFlag
			},
		}
		dataComponents.DataPool = pool
		dataComponents.Storage = initStore()
		bootstrapComponents.Coordinator = mock.NewMultiShardsCoordinatorMock(noOfShards)
		arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)

		startHeaders := createGenesisBlocks(bootstrapComponents.ShardCoordinator())
		blockTracker := mock.NewBlockTrackerMock(bootstrapComponents.ShardCoordinator(), startHeaders)
		blockTracker.IsSettledCrossHeaderCalled = func(header data.HeaderHandler, headerHash []byte) bool {
			return settled
		}
		arguments.BlockTracker = blockTracker

		argsHeaderValidator := processBlock.ArgsHeaderValidator{
			Hasher:              coreComponents.Hash,
			Marshalizer:         coreComponents.InternalMarshalizer(),
			EnableEpochsHandler: coreComponents.EnableEpochsHandler(),
		}
		arguments.HeaderValidator, _ = processBlock.NewHeaderValidator(argsHeaderValidator)

		mp, _ := processBlock.NewMetaProcessor(arguments)

		prevRandSeed := []byte("prevrand")
		currRandSeed := []byte("currrand")
		notarizedHdrs := mp.NotarizedHdrs()
		setLastNotarizedHdr(noOfShards, 9, 44, prevRandSeed, notarizedHdrs, arguments.BlockTracker)

		// rounds 10-11 skipped after the last notarized shard header (round 9) -> contended
		prevHash, _ := mp.ComputeHeaderHash(mp.LastNotarizedHdrForShard(0).(*block.Header))
		contendedHdr := &block.Header{
			Round:           12,
			Nonce:           45,
			ShardID:         0,
			PrevRandSeed:    prevRandSeed,
			RandSeed:        currRandSeed,
			PrevHash:        prevHash,
			RootHash:        []byte("rootHash"),
			AccumulatedFees: big.NewInt(0),
			DeveloperFees:   big.NewInt(0),
		}
		contendedHash, _ := mp.ComputeHeaderHash(contendedHdr)
		pool.Headers().AddHeader(contendedHash, contendedHdr)

		if withCompetitor {
			competitorHdr := &block.Header{
				Round:           10,
				Nonce:           45,
				ShardID:         0,
				PrevRandSeed:    prevRandSeed,
				RandSeed:        []byte("competitorRand"),
				PrevHash:        prevHash,
				RootHash:        []byte("competitorRootHash"),
				AccumulatedFees: big.NewInt(0),
				DeveloperFees:   big.NewInt(0),
			}
			competitorHash, _ := mp.ComputeHeaderHash(competitorHdr)
			pool.Headers().AddHeader(competitorHash, competitorHdr)
			_ = pool.Proofs().AddProof(&block.HeaderProof{
				HeaderHash:    competitorHash,
				HeaderNonce:   competitorHdr.Nonce,
				HeaderRound:   competitorHdr.Round,
				HeaderShardId: competitorHdr.ShardID,
			})
		}

		metaHdr := &block.MetaBlock{Round: 20}
		metaHdr.ShardInfo = []block.ShardData{{
			ShardID:         0,
			HeaderHash:      contendedHash,
			Round:           contendedHdr.Round,
			Nonce:           contendedHdr.Nonce,
			PrevRandSeed:    contendedHdr.PrevRandSeed,
			PrevHash:        contendedHdr.PrevHash,
			AccumulatedFees: big.NewInt(0),
			DeveloperFees:   big.NewInt(0),
			TxCount:         contendedHdr.TxCount,
		}}

		arguments.HeadersForBlock.AddHeaderUsedInBlock(string(contendedHash), contendedHdr)

		return mp, metaHdr
	}

	t.Run("contended unsettled referenced shard header without competitor should pass", func(t *testing.T) {
		t.Parallel()

		mp, metaHdr := buildProcessorAndHeader(false, false, false, true)
		_, err := mp.CheckShardHeadersValidity(metaHdr)
		assert.Nil(t, err)
	})

	t.Run("contended unsettled referenced shard header with better proofed competitor should error", func(t *testing.T) {
		t.Parallel()

		mp, metaHdr := buildProcessorAndHeader(false, true, false, true)
		_, err := mp.CheckShardHeadersValidity(metaHdr)
		assert.ErrorContains(t, err, "better proofed competitor")
	})

	t.Run("contended settled referenced shard header should pass", func(t *testing.T) {
		t.Parallel()

		mp, metaHdr := buildProcessorAndHeader(true, false, false, true)
		_, err := mp.CheckShardHeadersValidity(metaHdr)
		assert.Nil(t, err)
	})

	t.Run("pre-Supernova contended referenced shard header skips the contention gate", func(t *testing.T) {
		t.Parallel()

		mp, metaHdr := buildProcessorAndHeader(false, true, true, true)
		_, err := mp.CheckShardHeadersValidity(metaHdr)
		assert.Nil(t, err)
	})

	t.Run("Supernova epoch active but round not active: contended referenced shard header skips the contention gate", func(t *testing.T) {
		t.Parallel()

		mp, metaHdr := buildProcessorAndHeader(false, true, false, false)
		_, err := mp.CheckShardHeadersValidity(metaHdr)
		assert.Nil(t, err)
	})
}

func TestMetaProcessor_UpdateStateSignalsNewlyFinalBlocksUnderSupernova(t *testing.T) {
	t.Parallel()

	hash4, hash5, hash6, hash7, hash8 := []byte("hash4"), []byte("hash5"), []byte("hash6"), []byte("hash7"), []byte("hash8")
	newMetaBlock := func(nonce uint64, round uint64, prevHash []byte) *block.MetaBlock {
		return &block.MetaBlock{
			Nonce:                  nonce,
			Round:                  round,
			PrevHash:               prevHash,
			RootHash:               append([]byte("rootHash"), byte(nonce)),
			ValidatorStatsRootHash: append([]byte("validatorRootHash"), byte(nonce)),
		}
	}
	hdr4 := newMetaBlock(4, 4, []byte("hash3"))
	hdr5 := newMetaBlock(5, 5, hash4)
	contendedHdr6 := newMetaBlock(6, 8, hash5)
	contendedHdr7 := newMetaBlock(7, 11, hash6)
	cleanHdr8 := newMetaBlock(8, 12, hash7)
	headersByHash := map[string]data.HeaderHandler{
		string(hash4): hdr4,
		string(hash5): hdr5,
		string(hash6): contendedHdr6,
		string(hash7): contendedHdr7,
	}

	coreComponents, dataComponents, bootstrapComponents, statusComponents := createMockComponentHolders()
	coreComponents.EnableEpochsHandlerField = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
		IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
			return flag == common.AndromedaFlag || flag == common.SupernovaFlag
		},
	}

	dataPool := initDataPool()
	dataPool.HeadersCalled = func() dataRetriever.HeadersPool {
		return &mock.HeadersCacherStub{
			GetHeaderByHashCalled: func(hash []byte) (data.HeaderHandler, error) {
				header, ok := headersByHash[string(hash)]
				if !ok {
					return nil, errors.New("header not found")
				}
				return header, nil
			},
		}
	}
	dataComponents.DataPool = dataPool

	setFinalBlockInfos := make([]uint64, 0)
	dataComponents.BlockChain = &testscommon.ChainHandlerStub{
		GetGenesisHeaderCalled: func() data.HeaderHandler {
			return &block.Header{Nonce: 0}
		},
		SetFinalBlockInfoCalled: func(nonce uint64, headerHash []byte, rootHash []byte) {
			setFinalBlockInfos = append(setFinalBlockInfos, nonce)
		},
	}

	outportCapture := &finalizedBlocksCapture{OutportStub: &outport.OutportStub{}}
	statusComponents.Outport = outportCapture

	settledHashByNonce := map[uint64][]byte{4: hash4, 5: hash5, 6: hash6, 7: hash7, 8: hash8}
	settledNonce := uint64(5)
	arguments := createMockMetaArguments(coreComponents, dataComponents, bootstrapComponents, statusComponents)
	arguments.ForkDetector = &mock.ForkDetectorMock{
		GetHighestSettledBlockInfoCalled: func() (uint64, []byte) {
			return settledNonce, settledHashByNonce[settledNonce]
		},
	}
	mp, _ := processBlock.NewMetaProcessor(arguments)

	// the settled block is signaled; the first signal never walks back, so hash4 stays unsignaled
	mp.UpdateState(hdr5, hash5)
	require.Equal(t, [][]byte{hash5}, outportCapture.finalizedHashes)
	require.Equal(t, []uint64{5}, setFinalBlockInfos)

	// contended committed block is not signaled while unsettled
	mp.UpdateState(contendedHdr6, hash6)
	require.Equal(t, [][]byte{hash5}, outportCapture.finalizedHashes)
	require.Equal(t, []uint64{5}, setFinalBlockInfos)

	// the committed child settles its parent: the parent is signaled, the contended child is not
	settledNonce = 6
	mp.UpdateState(contendedHdr7, hash7)
	require.Equal(t, [][]byte{hash5, hash6}, outportCapture.finalizedHashes)
	require.Equal(t, []uint64{5, 6}, setFinalBlockInfos)

	// settlement jumps over nonce 7: the skipped block is backfilled before the settled one
	settledNonce = 8
	mp.UpdateState(cleanHdr8, hash8)
	require.Equal(t, [][]byte{hash5, hash6, hash7, hash8}, outportCapture.finalizedHashes)
	require.Equal(t, []uint64{5, 6, 8}, setFinalBlockInfos)
}
