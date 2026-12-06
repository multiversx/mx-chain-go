package processing

import (
	"errors"
	"fmt"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	dataBlock "github.com/multiversx/mx-chain-core-go/data/block"
	logger "github.com/multiversx/mx-chain-logger-go"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/multiversx/mx-chain-vm-common-go/parsers"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/dataRetriever"
	debugFactory "github.com/multiversx/mx-chain-go/debug/factory"
	"github.com/multiversx/mx-chain-go/epochStart"
	metachainEpochStart "github.com/multiversx/mx-chain-go/epochStart/metachain"
	"github.com/multiversx/mx-chain-go/epochStart/metachain/disabled"
	"github.com/multiversx/mx-chain-go/epochStart/notifier"
	mainFactory "github.com/multiversx/mx-chain-go/factory"
	factoryDisabled "github.com/multiversx/mx-chain-go/factory/disabled"
	"github.com/multiversx/mx-chain-go/genesis"
	"github.com/multiversx/mx-chain-go/outport"
	processOutport "github.com/multiversx/mx-chain-go/outport/process"
	factoryOutportProvider "github.com/multiversx/mx-chain-go/outport/process/factory"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/accountAuthentication"
	"github.com/multiversx/mx-chain-go/process/aotSelection"
	"github.com/multiversx/mx-chain-go/process/block"
	"github.com/multiversx/mx-chain-go/process/block/cutoff"
	"github.com/multiversx/mx-chain-go/process/block/headerForBlock"
	"github.com/multiversx/mx-chain-go/process/block/postprocess"
	"github.com/multiversx/mx-chain-go/process/block/preprocess"
	"github.com/multiversx/mx-chain-go/process/coordinator"
	"github.com/multiversx/mx-chain-go/process/estimator"
	"github.com/multiversx/mx-chain-go/process/factory"
	"github.com/multiversx/mx-chain-go/process/factory/metachain"
	"github.com/multiversx/mx-chain-go/process/factory/shard"
	"github.com/multiversx/mx-chain-go/process/missingData"
	"github.com/multiversx/mx-chain-go/process/rewardTransaction"
	"github.com/multiversx/mx-chain-go/process/scToProtocol"
	"github.com/multiversx/mx-chain-go/process/smartContract"
	"github.com/multiversx/mx-chain-go/process/smartContract/builtInFunctions"
	"github.com/multiversx/mx-chain-go/process/smartContract/hooks"
	"github.com/multiversx/mx-chain-go/process/smartContract/hooks/counters"
	"github.com/multiversx/mx-chain-go/process/smartContract/processProxy"
	"github.com/multiversx/mx-chain-go/process/smartContract/scrCommon"
	"github.com/multiversx/mx-chain-go/process/throttle"
	"github.com/multiversx/mx-chain-go/process/transaction"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/state/syncer"
	"github.com/multiversx/mx-chain-go/txcache"
	"github.com/multiversx/mx-chain-go/vm"
)

type blockProcessorAndVmFactories struct {
	blockProcessor         process.BlockProcessor
	vmFactoryForProcessing process.VirtualMachinesContainerFactory
	epochSystemSCProcessor process.EpochStartSystemSCProcessor
	aotSelector            process.AOTTransactionSelector
	transactionProcessor   process.TransactionProcessor
}

func (pcf *processComponentsFactory) newBlockProcessor(
	requestHandler process.RequestHandler,
	forkDetector process.ForkDetector,
	epochStartTrigger epochStart.TriggerHandler,
	bootStorer process.BootStorer,
	validatorStatisticsProcessor process.ValidatorStatisticsProcessor,
	headerValidator process.HeaderConstructionValidator,
	blockTracker process.BlockTracker,
	pendingMiniBlocksHandler process.PendingMiniBlocksHandler,
	wasmVMChangeLocker common.Locker,
	scheduledTxsExecutionHandler process.ScheduledTxsExecutionHandler,
	processedMiniBlocksTracker process.ProcessedMiniBlocksTracker,
	receiptsRepository mainFactory.ReceiptsRepository,
	blockCutoffProcessingHandler cutoff.BlockProcessingCutoffHandler,
	missingTrieNodesNotifier common.MissingTrieNodesNotifier,
	sentSignaturesTracker process.SentSignaturesTracker,
	executionManager process.ExecutionManager,
) (*blockProcessorAndVmFactories, error) {
	shardCoordinator := pcf.bootstrapComponents.ShardCoordinator()
	if shardCoordinator.SelfId() < shardCoordinator.NumberOfShards() {
		return pcf.newShardBlockProcessor(
			requestHandler,
			forkDetector,
			epochStartTrigger,
			bootStorer,
			headerValidator,
			blockTracker,
			pcf.smartContractParser,
			wasmVMChangeLocker,
			scheduledTxsExecutionHandler,
			processedMiniBlocksTracker,
			receiptsRepository,
			blockCutoffProcessingHandler,
			missingTrieNodesNotifier,
			sentSignaturesTracker,
			executionManager,
		)
	}
	if shardCoordinator.SelfId() == core.MetachainShardId {
		return pcf.newMetaBlockProcessor(
			requestHandler,
			forkDetector,
			validatorStatisticsProcessor,
			epochStartTrigger,
			bootStorer,
			headerValidator,
			blockTracker,
			pendingMiniBlocksHandler,
			wasmVMChangeLocker,
			scheduledTxsExecutionHandler,
			processedMiniBlocksTracker,
			receiptsRepository,
			blockCutoffProcessingHandler,
			sentSignaturesTracker,
			executionManager,
		)
	}

	return nil, errors.New("could not create block processor")
}

var log = logger.GetOrCreate("factory")

// createAOTSelector creates the AOT (Ahead-of-Time) transaction selector for shard nodes
// This enables pre-selection of transactions before the next consensus round
func (pcf *processComponentsFactory) createAOTSelector(
	transactionProcessor process.TransactionProcessor,
) (process.AOTTransactionSelector, error) {
	shardCoordinator := pcf.bootstrapComponents.ShardCoordinator()

	// AOT selection only applies to shard nodes, not metachain
	if shardCoordinator.SelfId() == core.MetachainShardId {
		log.Debug("AOT selection is not applicable for metachain")
		return aotSelection.NewDisabledAOTSelector(), nil
	}

	// Check if AOT selection is explicitly disabled in config
	if !pcf.config.AOTSelection.Enabled {
		log.Debug("AOT selection is disabled by configuration")
		return aotSelection.NewDisabledAOTSelector(), nil
	}

	// Get the TxCache from the datapool
	txShardPool := pcf.data.Datapool().Transactions().ShardDataStore(
		process.ShardCacherIdentifier(shardCoordinator.SelfId(), shardCoordinator.SelfId()),
	)
	if txShardPool == nil {
		return nil, fmt.Errorf("createAOTSelector: could not get transaction pool for shard %d", shardCoordinator.SelfId())
	}

	txCache, isTxCache := txShardPool.(preprocess.TxCache)
	if !isTxCache {
		return nil, fmt.Errorf("createAOTSelector: transaction pool is not a TxCache")
	}

	aotSelectorArgs := aotSelection.AOTSelectorArgs{
		NodesCoordinator:          pcf.nodesCoordinator,
		ShardCoordinator:          shardCoordinator,
		KeysHandler:               pcf.crypto.KeysHandler(),
		NodeRedundancy:            pcf.nodeRedundancyHandler,
		TxCache:                   txCache,
		AccountsAdapter:           pcf.state.AccountsAdapterProposal(),
		TransactionProcessor:      transactionProcessor,
		TxVersionChecker:          pcf.coreData.TxVersionChecker(),
		BlockChain:                pcf.data.Blockchain(),
		EconomicsDataHandler:      pcf.coreData.EconomicsData(),
		SelectionTimeout:          time.Duration(pcf.config.AOTSelection.SelectionTimeoutMs) * time.Millisecond,
		CacheSize:                 pcf.config.AOTSelection.CacheSize,
		MaxTxsPerBlock:            pcf.config.TxCacheSelection.SelectionMaxNumTxs,
		LoopDurationCheckInterval: pcf.config.TxCacheSelection.SelectionLoopDurationCheckInterval,
	}

	aotSelector, err := aotSelection.NewAOTSelector(aotSelectorArgs)
	if err != nil {
		return nil, fmt.Errorf("createAOTSelector: could not create AOT selector: %w", err)
	}

	// Set the AOT selector as the preempter for the TxCache
	// This allows the txcache to preempt AOT selection when needed
	txCache.SetAOTSelectionPreempter(aotSelector)

	log.Info("AOT transaction selection enabled",
		"cacheSize", pcf.config.AOTSelection.CacheSize,
		"selectionTimeoutMs", pcf.config.TxCacheSelection.SelectionMaxNumTxs)

	return aotSelector, nil
}

func (pcf *processComponentsFactory) newShardBlockProcessor(
	requestHandler process.RequestHandler,
	forkDetector process.ForkDetector,
	epochStartTrigger process.EpochStartTriggerHandler,
	bootStorer process.BootStorer,
	headerValidator process.HeaderConstructionValidator,
	blockTracker process.BlockTracker,
	smartContractParser genesis.InitialSmartContractParser,
	wasmVMChangeLocker common.Locker,
	scheduledTxsExecutionHandler process.ScheduledTxsExecutionHandler,
	processedMiniBlocksTracker process.ProcessedMiniBlocksTracker,
	receiptsRepository mainFactory.ReceiptsRepository,
	blockProcessingCutoffHandler cutoff.BlockProcessingCutoffHandler,
	missingTrieNodesNotifier common.MissingTrieNodesNotifier,
	sentSignaturesTracker process.SentSignaturesTracker,
	executionManager process.ExecutionManager,
) (*blockProcessorAndVmFactories, error) {
	argsParser := smartContract.NewArgumentParser()

	esdtTransferParser, err := parsers.NewESDTTransferParserWithEnableEpochs(pcf.coreData.InternalMarshalizer(), pcf.coreData.EnableEpochsHandler())
	if err != nil {
		return nil, err
	}

	mapDNSAddresses, err := smartContractParser.GetDeployedSCAddresses(genesis.DNSType)
	if err != nil {
		return nil, err
	}

	builtInFuncFactory, err := pcf.createBuiltInFunctionContainer(pcf.state.AccountsAdapter(), mapDNSAddresses)
	if err != nil {
		return nil, err
	}

	log.Debug("blockProcessorCreator: enable epoch for sc deploy", "epoch", pcf.epochConfig.EnableEpochs.SCDeployEnableEpoch)
	log.Debug("blockProcessorCreator: enable epoch for ahead of time gas usage", "epoch", pcf.epochConfig.EnableEpochs.AheadOfTimeGasUsageEnableEpoch)
	log.Debug("blockProcessorCreator: enable epoch for repair callback", "epoch", pcf.epochConfig.EnableEpochs.RepairCallbackEnableEpoch)

	vmFactory, err := pcf.createVMFactoryShard(
		pcf.state.AccountsAdapter(),
		missingTrieNodesNotifier,
		builtInFuncFactory.BuiltInFunctionContainer(),
		esdtTransferParser,
		wasmVMChangeLocker,
		pcf.config.SmartContractsStorage,
		builtInFuncFactory.NFTStorageHandler(),
		builtInFuncFactory.ESDTGlobalSettingsHandler(),
		epochStartTrigger,
	)
	if err != nil {
		return nil, err
	}

	vmContainer, err := vmFactory.Create()
	if err != nil {
		return nil, err
	}

	err = builtInFuncFactory.SetPayableHandler(vmFactory.BlockChainHookImpl())
	if err != nil {
		return nil, err
	}

	err = builtInFuncFactory.SetBlockchainHook(vmFactory.BlockChainHookImpl())
	if err != nil {
		return nil, err
	}

	argsFactory := shard.ArgsNewIntermediateProcessorsContainerFactory{
		ShardCoordinator:        pcf.bootstrapComponents.ShardCoordinator(),
		Marshalizer:             pcf.coreData.InternalMarshalizer(),
		Hasher:                  pcf.coreData.Hasher(),
		PubkeyConverter:         pcf.coreData.AddressPubKeyConverter(),
		Store:                   pcf.data.StorageService(),
		PoolsHolder:             pcf.data.Datapool(),
		EconomicsFee:            pcf.coreData.EconomicsData(),
		EnableEpochsHandler:     pcf.coreData.EnableEpochsHandler(),
		TxExecutionOrderHandler: pcf.txExecutionOrderHandler,
	}

	interimProcFactory, err := shard.NewIntermediateProcessorsContainerFactory(argsFactory)
	if err != nil {
		return nil, err
	}

	interimProcContainer, err := interimProcFactory.Create()
	if err != nil {
		return nil, err
	}

	scForwarder, err := interimProcContainer.Get(dataBlock.SmartContractResultBlock)
	if err != nil {
		return nil, err
	}

	receiptTxInterim, err := interimProcContainer.Get(dataBlock.ReceiptBlock)
	if err != nil {
		return nil, err
	}

	badTxInterim, err := interimProcContainer.Get(dataBlock.InvalidBlock)
	if err != nil {
		return nil, err
	}

	argsTxTypeHandler := coordinator.ArgNewTxTypeHandler{
		PubkeyConverter:     pcf.coreData.AddressPubKeyConverter(),
		ShardCoordinator:    pcf.bootstrapComponents.ShardCoordinator(),
		BuiltInFunctions:    builtInFuncFactory.BuiltInFunctionContainer(),
		ArgumentParser:      parsers.NewCallArgsParser(),
		ESDTTransferParser:  esdtTransferParser,
		EnableEpochsHandler: pcf.coreData.EnableEpochsHandler(),
	}
	txTypeHandler, err := coordinator.NewTxTypeHandler(argsTxTypeHandler)
	if err != nil {
		return nil, err
	}

	executionFees, err := pcf.coreData.EconomicsData().WithAccountAuthenticationEpoch(vmFactory.BlockChainHookImpl().CurrentEpoch)
	if err != nil {
		return nil, err
	}

	gasHandler, err := preprocess.NewGasComputation(
		pcf.coreData.EconomicsData(),
		txTypeHandler,
		pcf.coreData.EnableEpochsHandler(),
	)
	if err != nil {
		return nil, err
	}

	txFeeHandler := postprocess.NewFeeAccumulator()
	argsNewScProcessor := scrCommon.ArgsNewSmartContractProcessor{
		VmContainer:         vmContainer,
		ArgsParser:          argsParser,
		Hasher:              pcf.coreData.Hasher(),
		Marshalizer:         pcf.coreData.InternalMarshalizer(),
		AccountsDB:          pcf.state.AccountsAdapter(),
		BlockChainHook:      vmFactory.BlockChainHookImpl(),
		BuiltInFunctions:    builtInFuncFactory.BuiltInFunctionContainer(),
		PubkeyConv:          pcf.coreData.AddressPubKeyConverter(),
		ShardCoordinator:    pcf.bootstrapComponents.ShardCoordinator(),
		ScrForwarder:        scForwarder,
		TxFeeHandler:        txFeeHandler,
		EconomicsFee:        executionFees,
		GasHandler:          gasHandler,
		GasSchedule:         pcf.gasSchedule,
		TxLogsProcessor:     pcf.txLogsProcessor,
		TxTypeHandler:       txTypeHandler,
		IsGenesisProcessing: false,
		BadTxForwarder:      badTxInterim,
		EnableRoundsHandler: pcf.coreData.EnableRoundsHandler(),
		EnableEpochsHandler: pcf.coreData.EnableEpochsHandler(),
		VMOutputCacher:      txcache.NewDisabledCache(),
		WasmVMChangeLocker:  wasmVMChangeLocker,
	}

	scProcessorProxy, err := processProxy.NewSmartContractProcessorProxy(argsNewScProcessor, pcf.epochNotifier)
	if err != nil {
		return nil, err
	}

	rewardsTxProcessor, err := rewardTransaction.NewRewardTxProcessor(
		pcf.state.AccountsAdapter(),
		pcf.coreData.AddressPubKeyConverter(),
		pcf.bootstrapComponents.ShardCoordinator(),
		pcf.coreData.InternalMarshalizer(),
		pcf.coreData.Hasher(),
	)
	if err != nil {
		return nil, err
	}

	accountAuthorizer, err := accountAuthentication.NewAuthorizer(pcf.crypto.AccountSignatureRegistry(), pcf.coreData.EnableEpochsHandler(), pcf.bootstrapComponents.GuardedAccountHandler(), []byte(pcf.coreData.ChainID()))
	if err != nil {
		return nil, err
	}

	argsNewTxProcessor := transaction.ArgsNewTxProcessor{
		AccountAuthorizer:          accountAuthorizer,
		AccountAuthenticationEpoch: vmFactory.BlockChainHookImpl().CurrentEpoch,
		Accounts:                   pcf.state.AccountsAdapter(),
		Hasher:                     pcf.coreData.Hasher(),
		PubkeyConv:                 pcf.coreData.AddressPubKeyConverter(),
		Marshalizer:                pcf.coreData.InternalMarshalizer(),
		SignMarshalizer:            pcf.coreData.TxMarshalizer(),
		ShardCoordinator:           pcf.bootstrapComponents.ShardCoordinator(),
		ScProcessor:                scProcessorProxy,
		TxFeeHandler:               txFeeHandler,
		TxTypeHandler:              txTypeHandler,
		EconomicsFee:               executionFees,
		ReceiptForwarder:           receiptTxInterim,
		BadTxForwarder:             badTxInterim,
		ArgsParser:                 argsParser,
		ScrForwarder:               scForwarder,
		EnableRoundsHandler:        pcf.coreData.EnableRoundsHandler(),
		EnableEpochsHandler:        pcf.coreData.EnableEpochsHandler(),
		GuardianChecker:            pcf.bootstrapComponents.GuardedAccountHandler(),
		TxVersionChecker:           pcf.coreData.TxVersionChecker(),
		TxLogsProcessor:            pcf.txLogsProcessor,
	}
	transactionProcessor, err := transaction.NewTxProcessor(argsNewTxProcessor)
	if err != nil {
		return nil, errors.New("could not create transaction statisticsProcessor: " + err.Error())
	}

	scheduledTxsExecutionHandler.SetTransactionProcessor(transactionProcessor)

	blockSizeThrottler, err := throttle.NewBlockSizeThrottle(
		pcf.config.BlockSizeThrottleConfig.MinSizeInBytes,
		pcf.config.BlockSizeThrottleConfig.MaxSizeInBytes,
	)
	if err != nil {
		return nil, err
	}

	blockSizeComputationHandler, err := preprocess.NewBlockSizeComputation(
		pcf.coreData.InternalMarshalizer(),
		blockSizeThrottler,
		pcf.config.BlockSizeThrottleConfig.MaxSizeInBytes,
	)
	if err != nil {
		return nil, err
	}

	blockSizeComputationProposalHandler, err := preprocess.NewBlockSizeComputation(
		pcf.coreData.InternalMarshalizer(),
		blockSizeThrottler,
		pcf.config.BlockSizeThrottleConfig.MaxSizeInBytes,
	)
	if err != nil {
		return nil, err
	}

	balanceComputationHandler, err := preprocess.NewBalanceComputation()
	if err != nil {
		return nil, err
	}

	argsGasConsumption := block.ArgsGasConsumption{
		EconomicsFee:                      pcf.coreData.EconomicsData(),
		ShardCoordinator:                  pcf.bootstrapComponents.ShardCoordinator(),
		GasHandler:                        gasHandler,
		BlockCapacityOverestimationFactor: pcf.economicsConfig.FeeSettings.BlockCapacityOverestimationFactor,
		PercentDecreaseLimitsStep:         pcf.economicsConfig.FeeSettings.PercentDecreaseLimitsStep,
		BlockSizeComputation:              blockSizeComputationProposalHandler,
		BlockTracker:                      blockTracker,
	}
	gasConsumption, err := block.NewGasConsumption(argsGasConsumption)
	if err != nil {
		return nil, err
	}

	argsPreProcFactory := shard.ArgsPreProcessorsContainerFactory{
		ShardCoordinator:             pcf.bootstrapComponents.ShardCoordinator(),
		Store:                        pcf.data.StorageService(),
		Marshalizer:                  pcf.coreData.InternalMarshalizer(),
		Hasher:                       pcf.coreData.Hasher(),
		DataPool:                     pcf.data.Datapool(),
		PubkeyConverter:              pcf.coreData.AddressPubKeyConverter(),
		Accounts:                     pcf.state.AccountsAdapter(),
		AccountsProposal:             pcf.state.AccountsAdapterProposal(),
		RequestHandler:               requestHandler,
		TxProcessor:                  transactionProcessor,
		ScProcessor:                  scProcessorProxy,
		ScResultProcessor:            scProcessorProxy,
		RewardsTxProcessor:           rewardsTxProcessor,
		EconomicsFee:                 pcf.coreData.EconomicsData(),
		GasHandler:                   gasHandler,
		BlockTracker:                 blockTracker,
		BlockSizeComputation:         blockSizeComputationHandler,
		BalanceComputation:           balanceComputationHandler,
		EnableEpochsHandler:          pcf.coreData.EnableEpochsHandler(),
		EpochNotifier:                pcf.coreData.EpochNotifier(),
		EnableRoundsHandler:          pcf.coreData.EnableRoundsHandler(),
		RoundNotifier:                pcf.coreData.RoundNotifier(),
		TxTypeHandler:                txTypeHandler,
		ScheduledTxsExecutionHandler: scheduledTxsExecutionHandler,
		ProcessedMiniBlocksTracker:   processedMiniBlocksTracker,
		TxExecutionOrderHandler:      pcf.txExecutionOrderHandler,
		TxCacheSelectionConfig:       pcf.config.TxCacheSelection,
		TxVersionChecker:             pcf.coreData.TxVersionChecker(),
	}
	preProcFactory, err := shard.NewPreProcessorsContainerFactory(argsPreProcFactory)
	if err != nil {
		return nil, err
	}

	preProcContainer, err := preProcFactory.Create()
	if err != nil {
		return nil, err
	}

	proposalPreProcContainer, err := preProcFactory.Create()
	if err != nil {
		return nil, err
	}

	argsDetector := coordinator.ArgsDoubleTransactionsDetector{
		Marshaller:          pcf.coreData.InternalMarshalizer(),
		Hasher:              pcf.coreData.Hasher(),
		EnableEpochsHandler: pcf.coreData.EnableEpochsHandler(),
	}
	doubleTransactionsDetector, err := coordinator.NewDoubleTransactionsDetector(argsDetector)
	if err != nil {
		return nil, err
	}

	blockDataRequesterArgs := coordinator.BlockDataRequestArgs{
		RequestHandler:      requestHandler,
		MiniBlockPool:       pcf.data.Datapool().MiniBlocks(),
		PreProcessors:       preProcContainer,
		ShardCoordinator:    pcf.bootstrapComponents.ShardCoordinator(),
		EnableEpochsHandler: pcf.coreData.EnableEpochsHandler(),
	}

	blockDataRequester, err := coordinator.NewBlockDataRequester(blockDataRequesterArgs)
	if err != nil {
		return nil, err
	}

	proposalBlockDataRequesterArgs := coordinator.BlockDataRequestArgs{
		RequestHandler:      requestHandler,
		MiniBlockPool:       pcf.data.Datapool().MiniBlocks(),
		PreProcessors:       proposalPreProcContainer,
		ShardCoordinator:    pcf.bootstrapComponents.ShardCoordinator(),
		EnableEpochsHandler: pcf.coreData.EnableEpochsHandler(),
	}
	// second instance for proposal missing data fetching to avoid interferences
	proposalBlockDataRequester, err := coordinator.NewBlockDataRequester(proposalBlockDataRequesterArgs)
	if err != nil {
		return nil, err
	}

	aotSelector, err := pcf.createAOTSelector(transactionProcessor)
	if err != nil {
		return nil, err
	}

	argsTransactionCoordinator := coordinator.ArgTransactionCoordinator{
		Hasher:                       pcf.coreData.Hasher(),
		Marshalizer:                  pcf.coreData.InternalMarshalizer(),
		ShardCoordinator:             pcf.bootstrapComponents.ShardCoordinator(),
		Accounts:                     pcf.state.AccountsAdapter(),
		DataPool:                     pcf.data.Datapool(),
		PreProcessors:                preProcContainer,
		PreProcessorsProposal:        proposalPreProcContainer,
		InterProcessors:              interimProcContainer,
		GasHandler:                   gasHandler,
		FeeHandler:                   txFeeHandler,
		BlockSizeComputation:         blockSizeComputationHandler,
		BalanceComputation:           balanceComputationHandler,
		EconomicsFee:                 pcf.coreData.EconomicsData(),
		TxTypeHandler:                txTypeHandler,
		TransactionsLogProcessor:     pcf.txLogsProcessor,
		EnableEpochsHandler:          pcf.coreData.EnableEpochsHandler(),
		EnableRoundsHandler:          pcf.coreData.EnableRoundsHandler(),
		ScheduledTxsExecutionHandler: scheduledTxsExecutionHandler,
		DoubleTransactionsDetector:   doubleTransactionsDetector,
		ProcessedMiniBlocksTracker:   processedMiniBlocksTracker,
		TxExecutionOrderHandler:      pcf.txExecutionOrderHandler,
		BlockDataRequester:           blockDataRequester,
		BlockDataRequesterProposal:   proposalBlockDataRequester,
		GasComputation:               gasConsumption,
		AOTSelector:                  aotSelector,
	}
	txCoordinator, err := coordinator.NewTransactionCoordinator(argsTransactionCoordinator)
	if err != nil {
		return nil, err
	}

	disabledRewardsCreator := disabled.NewDisabledEpochRewards()
	outportDataProvider, err := pcf.createOutportDataProvider(txCoordinator, gasHandler, disabledRewardsCreator)
	if err != nil {
		return nil, err
	}

	scheduledTxsExecutionHandler.SetTransactionCoordinator(txCoordinator)

	accountsDb := make(map[state.AccountsDbIdentifier]state.AccountsAdapter)
	accountsDb[state.UserAccountsState] = pcf.state.AccountsAdapter()
	accountsDb[state.PeerAccountsState] = pcf.state.PeerAccounts()

	argsHeadersForBlock := headerForBlock.ArgHeadersForBlock{
		DataPool:              pcf.data.Datapool(),
		RequestHandler:        requestHandler,
		EnableEpochsHandler:   pcf.coreData.EnableEpochsHandler(),
		ShardCoordinator:      pcf.bootstrapComponents.ShardCoordinator(),
		BlockTracker:          blockTracker,
		TxCoordinator:         txCoordinator,
		RoundHandler:          pcf.coreData.RoundHandler(),
		ProcessConfigsHandler: pcf.coreData.ProcessConfigsHandler(),
		GenesisNonce:          pcf.genesisNonce,
	}
	hdrsForBlock, err := headerForBlock.NewHeadersForBlock(argsHeadersForBlock)
	if err != nil {
		return nil, err
	}

	mbSelectionSession, err := block.NewMiniBlocksSelectionSession(
		pcf.bootstrapComponents.ShardCoordinator().SelfId(),
		pcf.coreData.InternalMarshalizer(),
		pcf.coreData.Hasher(),
	)
	if err != nil {
		return nil, err
	}

	err = process.SetBaseExecutionResult(executionManager, pcf.data.Blockchain())
	if err != nil {
		return nil, err
	}

	execResultsVerifier, err := block.NewExecutionResultsVerifier(pcf.data.Blockchain(), executionManager)
	if err != nil {
		return nil, err
	}

	execResSizeComputationHandler, err := estimator.NewExecResultSizeComputationHandler(
		pcf.coreData.InternalMarshalizer(),
		pcf.config.BlockSizeThrottleConfig.MaxExecResSizeInBytes,
	)
	if err != nil {
		return nil, err
	}

	inclusionEstimator, err := estimator.NewExecutionResultInclusionEstimator(
		pcf.config.ExecutionResultInclusionEstimator,
		pcf.coreData.RoundHandler(),
		execResSizeComputationHandler,
	)
	if err != nil {
		return nil, err
	}

	missingDataArgs := missingData.ResolverArgs{
		HeadersPool:         pcf.data.Datapool().Headers(),
		ProofsPool:          pcf.data.Datapool().Proofs(),
		RequestHandler:      requestHandler,
		BlockDataRequester:  proposalBlockDataRequester,
		EnableEpochsHandler: pcf.coreData.EnableEpochsHandler(),
	}
	missingDataResolver, err := missingData.NewMissingDataResolver(missingDataArgs)
	if err != nil {
		return nil, err
	}

	argumentsBaseProcessor := block.ArgBaseProcessor{
		CoreComponents:                     pcf.coreData,
		DataComponents:                     pcf.data,
		BootstrapComponents:                pcf.bootstrapComponents,
		StatusComponents:                   pcf.statusComponents,
		StatusCoreComponents:               pcf.statusCoreComponents,
		Config:                             pcf.config,
		PrefsConfig:                        pcf.prefConfigs,
		AccountsDB:                         accountsDb,
		AccountsProposal:                   pcf.state.AccountsAdapterProposal(),
		ForkDetector:                       forkDetector,
		NodesCoordinator:                   pcf.nodesCoordinator,
		MiniBlockTracker:                   pcf.miniBlockTracker,
		FeeHandler:                         txFeeHandler,
		RequestHandler:                     requestHandler,
		BlockChainHook:                     vmFactory.BlockChainHookImpl(),
		TxCoordinator:                      txCoordinator,
		EpochStartTrigger:                  epochStartTrigger,
		HeaderValidator:                    headerValidator,
		BootStorer:                         bootStorer,
		BlockTracker:                       blockTracker,
		BlockSizeThrottler:                 blockSizeThrottler,
		Version:                            pcf.flagsConfig.Version,
		HistoryRepository:                  pcf.historyRepo,
		VMContainersFactory:                vmFactory,
		VmContainer:                        vmContainer,
		GasHandler:                         gasHandler,
		OutportDataProvider:                outportDataProvider,
		ScheduledTxsExecutionHandler:       scheduledTxsExecutionHandler,
		ProcessedMiniBlocksTracker:         processedMiniBlocksTracker,
		ReceiptsRepository:                 receiptsRepository,
		BlockProcessingCutoffHandler:       blockProcessingCutoffHandler,
		ManagedPeersHolder:                 pcf.crypto.ManagedPeersHolder(),
		SentSignaturesTracker:              sentSignaturesTracker,
		StateAccessesCollector:             pcf.state.StateAccessesCollector(),
		HeadersForBlock:                    hdrsForBlock,
		MiniBlocksSelectionSession:         mbSelectionSession,
		ExecutionResultsVerifier:           execResultsVerifier,
		MissingDataResolver:                missingDataResolver,
		ExecutionResultsInclusionEstimator: inclusionEstimator,
		GasComputation:                     gasConsumption,
		ExecutionManager:                   executionManager,
		TxExecutionOrderHandler:            pcf.txExecutionOrderHandler,
		AOTSelector:                        aotSelector,
	}
	arguments := block.ArgShardProcessor{
		ArgBaseProcessor: argumentsBaseProcessor,
	}

	blockProcessor, err := block.NewShardProcessor(arguments)
	if err != nil {
		return nil, errors.New("could not create block statisticsProcessor: " + err.Error())
	}

	err = pcf.attachProcessDebugger(blockProcessor, pcf.config.Debug.Process)
	if err != nil {
		return nil, err
	}

	blockProcessorComponents := &blockProcessorAndVmFactories{
		blockProcessor:         blockProcessor,
		vmFactoryForProcessing: vmFactory,
		epochSystemSCProcessor: factoryDisabled.NewDisabledEpochStartSystemSC(),
		aotSelector:            aotSelector,
		transactionProcessor:   transactionProcessor,
	}

	pcf.stakingDataProviderAPI = factoryDisabled.NewDisabledStakingDataProvider()
	pcf.auctionListSelectorAPI = factoryDisabled.NewDisabledAuctionListSelector()

	return blockProcessorComponents, nil
}

func (pcf *processComponentsFactory) newMetaBlockProcessor(
	requestHandler process.RequestHandler,
	forkDetector process.ForkDetector,
	validatorStatisticsProcessor process.ValidatorStatisticsProcessor,
	epochStartTrigger process.EpochStartTriggerHandler,
	bootStorer process.BootStorer,
	headerValidator process.HeaderConstructionValidator,
	blockTracker process.BlockTracker,
	pendingMiniBlocksHandler process.PendingMiniBlocksHandler,
	wasmVMChangeLocker common.Locker,
	scheduledTxsExecutionHandler process.ScheduledTxsExecutionHandler,
	processedMiniBlocksTracker process.ProcessedMiniBlocksTracker,
	receiptsRepository mainFactory.ReceiptsRepository,
	blockProcessingCutoffhandler cutoff.BlockProcessingCutoffHandler,
	sentSignaturesTracker process.SentSignaturesTracker,
	executionManager process.ExecutionManager,
) (*blockProcessorAndVmFactories, error) {
	builtInFuncFactory, err := pcf.createBuiltInFunctionContainer(pcf.state.AccountsAdapter(), make(map[string]struct{}))
	if err != nil {
		return nil, err
	}

	argsParser := smartContract.NewArgumentParser()

	vmFactory, err := pcf.createVMFactoryMeta(
		pcf.state.AccountsAdapter(),
		pcf.state.PeerAccounts(),
		builtInFuncFactory.BuiltInFunctionContainer(),
		pcf.config.SmartContractsStorage,
		builtInFuncFactory.NFTStorageHandler(),
		builtInFuncFactory.ESDTGlobalSettingsHandler(),
		epochStartTrigger,
	)
	if err != nil {
		return nil, err
	}

	vmContainer, err := vmFactory.Create()
	if err != nil {
		return nil, err
	}

	argsFactory := metachain.ArgsNewIntermediateProcessorsContainerFactory{
		ShardCoordinator:        pcf.bootstrapComponents.ShardCoordinator(),
		Marshalizer:             pcf.coreData.InternalMarshalizer(),
		Hasher:                  pcf.coreData.Hasher(),
		PubkeyConverter:         pcf.coreData.AddressPubKeyConverter(),
		Store:                   pcf.data.StorageService(),
		PoolsHolder:             pcf.data.Datapool(),
		EconomicsFee:            pcf.coreData.EconomicsData(),
		EnableEpochsHandler:     pcf.coreData.EnableEpochsHandler(),
		TxExecutionOrderHandler: pcf.txExecutionOrderHandler,
	}

	interimProcFactory, err := metachain.NewIntermediateProcessorsContainerFactory(argsFactory)
	if err != nil {
		return nil, err
	}

	interimProcContainer, err := interimProcFactory.Create()
	if err != nil {
		return nil, err
	}

	scForwarder, err := interimProcContainer.Get(dataBlock.SmartContractResultBlock)
	if err != nil {
		return nil, err
	}

	badTxForwarder, err := interimProcContainer.Get(dataBlock.InvalidBlock)
	if err != nil {
		return nil, err
	}

	esdtTransferParser, err := parsers.NewESDTTransferParserWithEnableEpochs(pcf.coreData.InternalMarshalizer(), pcf.coreData.EnableEpochsHandler())
	if err != nil {
		return nil, err
	}

	argsTxTypeHandler := coordinator.ArgNewTxTypeHandler{
		PubkeyConverter:     pcf.coreData.AddressPubKeyConverter(),
		ShardCoordinator:    pcf.bootstrapComponents.ShardCoordinator(),
		BuiltInFunctions:    builtInFuncFactory.BuiltInFunctionContainer(),
		ArgumentParser:      parsers.NewCallArgsParser(),
		ESDTTransferParser:  esdtTransferParser,
		EnableEpochsHandler: pcf.coreData.EnableEpochsHandler(),
	}
	txTypeHandler, err := coordinator.NewTxTypeHandler(argsTxTypeHandler)
	if err != nil {
		return nil, err
	}

	gasHandler, err := preprocess.NewGasComputation(
		pcf.coreData.EconomicsData(),
		txTypeHandler,
		pcf.coreData.EnableEpochsHandler(),
	)
	if err != nil {
		return nil, err
	}

	txFeeHandler := postprocess.NewFeeAccumulator()
	enableEpochs := pcf.epochConfig.EnableEpochs
	argsNewScProcessor := scrCommon.ArgsNewSmartContractProcessor{
		VmContainer:         vmContainer,
		ArgsParser:          argsParser,
		Hasher:              pcf.coreData.Hasher(),
		Marshalizer:         pcf.coreData.InternalMarshalizer(),
		AccountsDB:          pcf.state.AccountsAdapter(),
		BlockChainHook:      vmFactory.BlockChainHookImpl(),
		BuiltInFunctions:    builtInFuncFactory.BuiltInFunctionContainer(),
		PubkeyConv:          pcf.coreData.AddressPubKeyConverter(),
		ShardCoordinator:    pcf.bootstrapComponents.ShardCoordinator(),
		ScrForwarder:        scForwarder,
		TxFeeHandler:        txFeeHandler,
		EconomicsFee:        pcf.coreData.EconomicsData(),
		TxTypeHandler:       txTypeHandler,
		GasHandler:          gasHandler,
		GasSchedule:         pcf.gasSchedule,
		TxLogsProcessor:     pcf.txLogsProcessor,
		IsGenesisProcessing: false,
		BadTxForwarder:      badTxForwarder,
		EnableRoundsHandler: pcf.coreData.EnableRoundsHandler(),
		EnableEpochsHandler: pcf.coreData.EnableEpochsHandler(),
		VMOutputCacher:      txcache.NewDisabledCache(),
		WasmVMChangeLocker:  wasmVMChangeLocker,
	}

	scProcessorProxy, err := processProxy.NewSmartContractProcessorProxy(argsNewScProcessor, pcf.epochNotifier)
	if err != nil {
		return nil, err
	}

	argsNewMetaTxProcessor := transaction.ArgsNewMetaTxProcessor{
		Hasher:              pcf.coreData.Hasher(),
		Marshalizer:         pcf.coreData.InternalMarshalizer(),
		Accounts:            pcf.state.AccountsAdapter(),
		PubkeyConv:          pcf.coreData.AddressPubKeyConverter(),
		ShardCoordinator:    pcf.bootstrapComponents.ShardCoordinator(),
		ScProcessor:         scProcessorProxy,
		TxTypeHandler:       txTypeHandler,
		EconomicsFee:        pcf.coreData.EconomicsData(),
		EnableEpochsHandler: pcf.coreData.EnableEpochsHandler(),
		GuardianChecker:     pcf.bootstrapComponents.GuardedAccountHandler(),
		TxVersionChecker:    pcf.coreData.TxVersionChecker(),
	}

	transactionProcessor, err := transaction.NewMetaTxProcessor(argsNewMetaTxProcessor)
	if err != nil {
		return nil, errors.New("could not create transaction processor: " + err.Error())
	}

	scheduledTxsExecutionHandler.SetTransactionProcessor(transactionProcessor)

	blockSizeThrottler, err := throttle.NewBlockSizeThrottle(pcf.config.BlockSizeThrottleConfig.MinSizeInBytes, pcf.config.BlockSizeThrottleConfig.MaxSizeInBytes)
	if err != nil {
		return nil, err
	}

	blockSizeComputationHandler, err := preprocess.NewBlockSizeComputation(
		pcf.coreData.InternalMarshalizer(),
		blockSizeThrottler,
		pcf.config.BlockSizeThrottleConfig.MaxSizeInBytes,
	)
	if err != nil {
		return nil, err
	}

	blockSizeComputationProposalHandler, err := preprocess.NewBlockSizeComputation(
		pcf.coreData.InternalMarshalizer(),
		blockSizeThrottler,
		pcf.config.BlockSizeThrottleConfig.MaxSizeInBytes,
	)
	if err != nil {
		return nil, err
	}

	balanceComputationHandler, err := preprocess.NewBalanceComputation()
	if err != nil {
		return nil, err
	}

	argsGasConsumption := block.ArgsGasConsumption{
		EconomicsFee:                      pcf.coreData.EconomicsData(),
		ShardCoordinator:                  pcf.bootstrapComponents.ShardCoordinator(),
		GasHandler:                        gasHandler,
		BlockCapacityOverestimationFactor: pcf.economicsConfig.FeeSettings.BlockCapacityOverestimationFactor,
		PercentDecreaseLimitsStep:         pcf.economicsConfig.FeeSettings.PercentDecreaseLimitsStep,
		BlockSizeComputation:              blockSizeComputationProposalHandler,
		BlockTracker:                      blockTracker,
	}
	gasConsumption, err := block.NewGasConsumption(argsGasConsumption)
	if err != nil {
		return nil, err
	}

	argsPreprocContainerFactory := metachain.ArgsPreProcessorsContainerFactory{
		ShardCoordinator:             pcf.bootstrapComponents.ShardCoordinator(),
		Store:                        pcf.data.StorageService(),
		Marshalizer:                  pcf.coreData.InternalMarshalizer(),
		Hasher:                       pcf.coreData.Hasher(),
		DataPool:                     pcf.data.Datapool(),
		Accounts:                     pcf.state.AccountsAdapter(),
		AccountsProposal:             pcf.state.AccountsAdapterProposal(),
		RequestHandler:               requestHandler,
		TxProcessor:                  transactionProcessor,
		ScResultProcessor:            scProcessorProxy,
		EconomicsFee:                 pcf.coreData.EconomicsData(),
		GasHandler:                   gasHandler,
		BlockTracker:                 blockTracker,
		PubkeyConverter:              pcf.coreData.AddressPubKeyConverter(),
		BlockSizeComputation:         blockSizeComputationHandler,
		BalanceComputation:           balanceComputationHandler,
		EnableEpochsHandler:          pcf.coreData.EnableEpochsHandler(),
		EpochNotifier:                pcf.coreData.EpochNotifier(),
		EnableRoundsHandler:          pcf.coreData.EnableRoundsHandler(),
		RoundNotifier:                pcf.coreData.RoundNotifier(),
		TxTypeHandler:                txTypeHandler,
		ScheduledTxsExecutionHandler: scheduledTxsExecutionHandler,
		ProcessedMiniBlocksTracker:   processedMiniBlocksTracker,
		TxExecutionOrderHandler:      pcf.txExecutionOrderHandler,
		TxCacheSelectionConfig:       pcf.config.TxCacheSelection,
		TxVersionCheckerHandler:      pcf.coreData.TxVersionChecker(),
	}

	preProcFactory, err := metachain.NewPreProcessorsContainerFactory(argsPreprocContainerFactory)
	if err != nil {
		return nil, err
	}

	preProcContainer, err := preProcFactory.Create()
	if err != nil {
		return nil, err
	}
	proposalPreProcContainer, err := preProcFactory.Create()
	if err != nil {
		return nil, err
	}

	argsDetector := coordinator.ArgsDoubleTransactionsDetector{
		Marshaller:          pcf.coreData.InternalMarshalizer(),
		Hasher:              pcf.coreData.Hasher(),
		EnableEpochsHandler: pcf.coreData.EnableEpochsHandler(),
	}
	doubleTransactionsDetector, err := coordinator.NewDoubleTransactionsDetector(argsDetector)
	if err != nil {
		return nil, err
	}

	blockDataRequesterArgs := coordinator.BlockDataRequestArgs{
		RequestHandler:      requestHandler,
		MiniBlockPool:       pcf.data.Datapool().MiniBlocks(),
		PreProcessors:       preProcContainer,
		ShardCoordinator:    pcf.bootstrapComponents.ShardCoordinator(),
		EnableEpochsHandler: pcf.coreData.EnableEpochsHandler(),
	}

	blockDataRequester, err := coordinator.NewBlockDataRequester(blockDataRequesterArgs)
	if err != nil {
		return nil, err
	}

	proposalBlockDataRequesterArgs := coordinator.BlockDataRequestArgs{
		RequestHandler:      requestHandler,
		MiniBlockPool:       pcf.data.Datapool().MiniBlocks(),
		PreProcessors:       proposalPreProcContainer,
		ShardCoordinator:    pcf.bootstrapComponents.ShardCoordinator(),
		EnableEpochsHandler: pcf.coreData.EnableEpochsHandler(),
	}
	// second instance for proposal missing data fetching to avoid interferences
	proposalBlockDataRequester, err := coordinator.NewBlockDataRequester(proposalBlockDataRequesterArgs)
	if err != nil {
		return nil, err
	}

	argsTransactionCoordinator := coordinator.ArgTransactionCoordinator{
		Hasher:                       pcf.coreData.Hasher(),
		Marshalizer:                  pcf.coreData.InternalMarshalizer(),
		ShardCoordinator:             pcf.bootstrapComponents.ShardCoordinator(),
		Accounts:                     pcf.state.AccountsAdapter(),
		DataPool:                     pcf.data.Datapool(),
		PreProcessors:                preProcContainer,
		PreProcessorsProposal:        proposalPreProcContainer,
		InterProcessors:              interimProcContainer,
		GasHandler:                   gasHandler,
		FeeHandler:                   txFeeHandler,
		BlockSizeComputation:         blockSizeComputationHandler,
		BalanceComputation:           balanceComputationHandler,
		EconomicsFee:                 pcf.coreData.EconomicsData(),
		TxTypeHandler:                txTypeHandler,
		TransactionsLogProcessor:     pcf.txLogsProcessor,
		EnableEpochsHandler:          pcf.coreData.EnableEpochsHandler(),
		EnableRoundsHandler:          pcf.coreData.EnableRoundsHandler(),
		ScheduledTxsExecutionHandler: scheduledTxsExecutionHandler,
		DoubleTransactionsDetector:   doubleTransactionsDetector,
		ProcessedMiniBlocksTracker:   processedMiniBlocksTracker,
		TxExecutionOrderHandler:      pcf.txExecutionOrderHandler,
		BlockDataRequester:           blockDataRequester,
		BlockDataRequesterProposal:   proposalBlockDataRequester,
		GasComputation:               gasConsumption,
		AOTSelector:                  aotSelection.NewDisabledAOTSelector(),
	}
	txCoordinator, err := coordinator.NewTransactionCoordinator(argsTransactionCoordinator)
	if err != nil {
		return nil, err
	}

	scheduledTxsExecutionHandler.SetTransactionCoordinator(txCoordinator)

	argsStaking := scToProtocol.ArgStakingToPeer{
		PubkeyConv:          pcf.coreData.ValidatorPubKeyConverter(),
		Hasher:              pcf.coreData.Hasher(),
		Marshalizer:         pcf.coreData.InternalMarshalizer(),
		PeerState:           pcf.state.PeerAccounts(),
		BaseState:           pcf.state.AccountsAdapter(),
		ArgParser:           argsParser,
		CurrTxs:             pcf.data.Datapool().CurrentBlockTxs(),
		RatingsData:         pcf.coreData.RatingsData(),
		EnableEpochsHandler: pcf.coreData.EnableEpochsHandler(),
	}
	smartContractToProtocol, err := scToProtocol.NewStakingToPeer(argsStaking)
	if err != nil {
		return nil, err
	}

	genesisHdr := pcf.data.Blockchain().GetGenesisHeader()
	argsEpochStartData := metachainEpochStart.ArgsNewEpochStartData{
		Marshalizer:         pcf.coreData.InternalMarshalizer(),
		Hasher:              pcf.coreData.Hasher(),
		Store:               pcf.data.StorageService(),
		DataPool:            pcf.data.Datapool(),
		BlockTracker:        blockTracker,
		ShardCoordinator:    pcf.bootstrapComponents.ShardCoordinator(),
		EpochStartTrigger:   epochStartTrigger,
		RequestHandler:      requestHandler,
		GenesisEpoch:        genesisHdr.GetEpoch(),
		EnableEpochsHandler: pcf.coreData.EnableEpochsHandler(),
	}
	epochStartDataCreator, err := metachainEpochStart.NewEpochStartData(argsEpochStartData)
	if err != nil {
		return nil, err
	}

	economicsDataProvider := metachainEpochStart.NewEpochEconomicsStatistics()
	argsEpochEconomics := metachainEpochStart.ArgsNewEpochEconomics{
		Marshalizer:           pcf.coreData.InternalMarshalizer(),
		Hasher:                pcf.coreData.Hasher(),
		Store:                 pcf.data.StorageService(),
		Headers:               pcf.data.Datapool().Headers(),
		ShardCoordinator:      pcf.bootstrapComponents.ShardCoordinator(),
		RewardsHandler:        pcf.coreData.EconomicsData(),
		RoundTime:             pcf.coreData.RoundHandler(),
		GenesisNonce:          genesisHdr.GetNonce(),
		GenesisEpoch:          genesisHdr.GetEpoch(),
		GenesisTimestamp:      genesisHdr.GetTimeStamp(),
		GenesisTotalSupply:    pcf.coreData.EconomicsData().GenesisTotalSupply(),
		EconomicsDataNotified: economicsDataProvider,
		StakingV2EnableEpoch:  pcf.coreData.EnableEpochsHandler().GetActivationEpoch(common.StakingV2Flag),
		EnableEpochsHandler:   pcf.coreData.EnableEpochsHandler(),
		ChainParamsHandler:    pcf.coreData.ChainParametersHandler(),
	}
	epochEconomics, err := metachainEpochStart.NewEndOfEpochEconomicsDataCreator(argsEpochEconomics)
	if err != nil {
		return nil, err
	}

	systemVM, err := vmContainer.Get(factory.SystemVirtualMachine)
	if err != nil {
		return nil, err
	}

	argsStakingDataProvider := metachainEpochStart.StakingDataProviderArgs{
		EnableEpochsHandler: pcf.coreData.EnableEpochsHandler(),
		SystemVM:            systemVM,
		MinNodePrice:        pcf.systemSCConfig.StakingSystemSCConfig.GenesisNodePrice,
	}

	// TODO: in case of changing the minimum node price, make sure to update the staking data provider
	stakingDataProvider, err := metachainEpochStart.NewStakingDataProvider(argsStakingDataProvider)
	if err != nil {
		return nil, err
	}

	rewardsStorage, err := pcf.data.StorageService().GetStorer(dataRetriever.RewardTransactionUnit)
	if err != nil {
		return nil, err
	}

	miniBlockStorage, err := pcf.data.StorageService().GetStorer(dataRetriever.MiniBlockUnit)
	if err != nil {
		return nil, err
	}

	stakingDataProviderAPI, err := metachainEpochStart.NewStakingDataProvider(argsStakingDataProvider)
	if err != nil {
		return nil, err
	}

	pcf.stakingDataProviderAPI = stakingDataProviderAPI

	argsEpochRewards := metachainEpochStart.RewardsCreatorProxyArgs{
		BaseRewardsCreatorArgs: metachainEpochStart.BaseRewardsCreatorArgs{
			ShardCoordinator:      pcf.bootstrapComponents.ShardCoordinator(),
			PubkeyConverter:       pcf.coreData.AddressPubKeyConverter(),
			RewardsStorage:        rewardsStorage,
			MiniBlockStorage:      miniBlockStorage,
			Hasher:                pcf.coreData.Hasher(),
			Marshalizer:           pcf.coreData.InternalMarshalizer(),
			DataPool:              pcf.data.Datapool(),
			NodesConfigProvider:   pcf.nodesCoordinator,
			UserAccountsDB:        pcf.state.AccountsAdapter(),
			EnableEpochsHandler:   pcf.coreData.EnableEpochsHandler(),
			ExecutionOrderHandler: pcf.txExecutionOrderHandler,
			RewardsHandler:        pcf.coreData.EconomicsData(),
		},
		StakingDataProvider:   stakingDataProvider,
		EconomicsDataProvider: economicsDataProvider,
	}
	epochRewards, err := metachainEpochStart.NewRewardsCreatorProxy(argsEpochRewards)
	if err != nil {
		return nil, err
	}

	validatorInfoStorage, err := pcf.data.StorageService().GetStorer(dataRetriever.UnsignedTransactionUnit)
	if err != nil {
		return nil, err
	}
	argsEpochValidatorInfo := metachainEpochStart.ArgsNewValidatorInfoCreator{
		ShardCoordinator:     pcf.bootstrapComponents.ShardCoordinator(),
		ValidatorInfoStorage: validatorInfoStorage,
		MiniBlockStorage:     miniBlockStorage,
		Hasher:               pcf.coreData.Hasher(),
		Marshalizer:          pcf.coreData.InternalMarshalizer(),
		DataPool:             pcf.data.Datapool(),
		EnableEpochsHandler:  pcf.coreData.EnableEpochsHandler(),
	}
	validatorInfoCreator, err := metachainEpochStart.NewValidatorInfoCreator(argsEpochValidatorInfo)
	if err != nil {
		return nil, err
	}

	outportDataProvider, err := pcf.createOutportDataProvider(txCoordinator, gasHandler, epochRewards)
	if err != nil {
		return nil, err
	}

	accountsDb := make(map[state.AccountsDbIdentifier]state.AccountsAdapter)
	accountsDb[state.UserAccountsState] = pcf.state.AccountsAdapter()
	accountsDb[state.PeerAccountsState] = pcf.state.PeerAccounts()

	argsHeadersForBlock := headerForBlock.ArgHeadersForBlock{
		DataPool:              pcf.data.Datapool(),
		RequestHandler:        requestHandler,
		EnableEpochsHandler:   pcf.coreData.EnableEpochsHandler(),
		ShardCoordinator:      pcf.bootstrapComponents.ShardCoordinator(),
		BlockTracker:          blockTracker,
		TxCoordinator:         txCoordinator,
		RoundHandler:          pcf.coreData.RoundHandler(),
		ProcessConfigsHandler: pcf.coreData.ProcessConfigsHandler(),
		GenesisNonce:          pcf.genesisNonce,
	}
	hdrsForBlock, err := headerForBlock.NewHeadersForBlock(argsHeadersForBlock)
	if err != nil {
		return nil, err
	}

	mbSelectionSession, err := block.NewMiniBlocksSelectionSession(
		pcf.bootstrapComponents.ShardCoordinator().SelfId(),
		pcf.coreData.InternalMarshalizer(),
		pcf.coreData.Hasher(),
	)
	if err != nil {
		return nil, err
	}

	err = process.SetBaseExecutionResult(executionManager, pcf.data.Blockchain())
	if err != nil {
		return nil, err
	}

	execResultsVerifier, err := block.NewExecutionResultsVerifier(pcf.data.Blockchain(), executionManager)
	if err != nil {
		return nil, err
	}

	execResSizeComputationHandler, err := estimator.NewExecResultSizeComputationHandler(
		pcf.coreData.InternalMarshalizer(),
		pcf.config.BlockSizeThrottleConfig.MaxExecResSizeInBytes,
	)
	if err != nil {
		return nil, err
	}

	inclusionEstimator, err := estimator.NewExecutionResultInclusionEstimator(
		pcf.config.ExecutionResultInclusionEstimator,
		pcf.coreData.RoundHandler(),
		execResSizeComputationHandler,
	)
	if err != nil {
		return nil, err
	}

	missingDataArgs := missingData.ResolverArgs{
		HeadersPool:         pcf.data.Datapool().Headers(),
		ProofsPool:          pcf.data.Datapool().Proofs(),
		RequestHandler:      requestHandler,
		BlockDataRequester:  proposalBlockDataRequester,
		EnableEpochsHandler: pcf.coreData.EnableEpochsHandler(),
	}
	missingDataResolver, err := missingData.NewMissingDataResolver(missingDataArgs)
	if err != nil {
		return nil, err
	}

	aotSelector := aotSelection.NewDisabledAOTSelector() // Metachain doesn't use AOT selection
	argumentsBaseProcessor := block.ArgBaseProcessor{
		CoreComponents:                     pcf.coreData,
		DataComponents:                     pcf.data,
		BootstrapComponents:                pcf.bootstrapComponents,
		StatusComponents:                   pcf.statusComponents,
		StatusCoreComponents:               pcf.statusCoreComponents,
		Config:                             pcf.config,
		PrefsConfig:                        pcf.prefConfigs,
		Version:                            pcf.flagsConfig.Version,
		AccountsDB:                         accountsDb,
		AccountsProposal:                   pcf.state.AccountsAdapterProposal(),
		ForkDetector:                       forkDetector,
		NodesCoordinator:                   pcf.nodesCoordinator,
		RequestHandler:                     requestHandler,
		BlockChainHook:                     vmFactory.BlockChainHookImpl(),
		TxCoordinator:                      txCoordinator,
		EpochStartTrigger:                  epochStartTrigger,
		HeaderValidator:                    headerValidator,
		BootStorer:                         bootStorer,
		BlockTracker:                       blockTracker,
		MiniBlockTracker:                   pcf.miniBlockTracker,
		FeeHandler:                         txFeeHandler,
		BlockSizeThrottler:                 blockSizeThrottler,
		HistoryRepository:                  pcf.historyRepo,
		VMContainersFactory:                vmFactory,
		VmContainer:                        vmContainer,
		GasHandler:                         gasHandler,
		ScheduledTxsExecutionHandler:       scheduledTxsExecutionHandler,
		ProcessedMiniBlocksTracker:         processedMiniBlocksTracker,
		ReceiptsRepository:                 receiptsRepository,
		OutportDataProvider:                outportDataProvider,
		BlockProcessingCutoffHandler:       blockProcessingCutoffhandler,
		ManagedPeersHolder:                 pcf.crypto.ManagedPeersHolder(),
		SentSignaturesTracker:              sentSignaturesTracker,
		StateAccessesCollector:             pcf.state.StateAccessesCollector(),
		HeadersForBlock:                    hdrsForBlock,
		MiniBlocksSelectionSession:         mbSelectionSession,
		ExecutionResultsVerifier:           execResultsVerifier,
		MissingDataResolver:                missingDataResolver,
		ExecutionResultsInclusionEstimator: inclusionEstimator,
		GasComputation:                     gasConsumption,
		ExecutionManager:                   executionManager,
		TxExecutionOrderHandler:            pcf.txExecutionOrderHandler,
		AOTSelector:                        aotSelector,
	}

	esdtOwnerAddress, err := pcf.coreData.AddressPubKeyConverter().Decode(pcf.systemSCConfig.ESDTSystemSCConfig.OwnerAddress)
	if err != nil {
		return nil, fmt.Errorf("%w while decoding systemSCConfig.ESDTSystemSCConfig.OwnerAddress "+
			"in processComponentsFactory.newMetaBlockProcessor", err)
	}

	maxNodesChangeConfigProvider, err := notifier.NewNodesConfigProvider(
		pcf.epochNotifier,
		enableEpochs.MaxNodesChangeEnableEpoch,
	)
	if err != nil {
		return nil, err
	}

	argsAuctionListDisplayer := metachainEpochStart.ArgsAuctionListDisplayer{
		TableDisplayHandler:      metachainEpochStart.NewTableDisplayer(),
		ValidatorPubKeyConverter: pcf.coreData.ValidatorPubKeyConverter(),
		AddressPubKeyConverter:   pcf.coreData.AddressPubKeyConverter(),
		AuctionConfig:            pcf.systemSCConfig.SoftAuctionConfig,
		Denomination:             pcf.economicsConfig.GlobalSettings.Denomination,
	}
	auctionListDisplayer, err := metachainEpochStart.NewAuctionListDisplayer(argsAuctionListDisplayer)
	if err != nil {
		return nil, err
	}

	argsAuctionListSelector := metachainEpochStart.AuctionListSelectorArgs{
		ShardCoordinator:             pcf.bootstrapComponents.ShardCoordinator(),
		StakingDataProvider:          stakingDataProvider,
		MaxNodesChangeConfigProvider: maxNodesChangeConfigProvider,
		AuctionListDisplayHandler:    auctionListDisplayer,
		SoftAuctionConfig:            pcf.systemSCConfig.SoftAuctionConfig,
		Denomination:                 pcf.economicsConfig.GlobalSettings.Denomination,
	}
	auctionListSelector, err := metachainEpochStart.NewAuctionListSelector(argsAuctionListSelector)
	if err != nil {
		return nil, err
	}

	maxNodesChangeConfigProviderAPI, err := notifier.NewNodesConfigProviderAPI(pcf.epochNotifier, pcf.epochConfig.EnableEpochs)
	if err != nil {
		return nil, err
	}
	argsAuctionListSelectorAPI := metachainEpochStart.AuctionListSelectorArgs{
		ShardCoordinator:             pcf.bootstrapComponents.ShardCoordinator(),
		StakingDataProvider:          stakingDataProviderAPI,
		MaxNodesChangeConfigProvider: maxNodesChangeConfigProviderAPI,
		SoftAuctionConfig:            pcf.systemSCConfig.SoftAuctionConfig,
		Denomination:                 pcf.economicsConfig.GlobalSettings.Denomination,
		AuctionListDisplayHandler:    factoryDisabled.NewDisabledAuctionListDisplayer(),
	}
	auctionListSelectorAPI, err := metachainEpochStart.NewAuctionListSelector(argsAuctionListSelectorAPI)
	if err != nil {
		return nil, err
	}

	pcf.auctionListSelectorAPI = auctionListSelectorAPI

	argsEpochSystemSC := metachainEpochStart.ArgsNewEpochStartSystemSCProcessing{
		SystemVM:                     systemVM,
		UserAccountsDB:               pcf.state.AccountsAdapter(),
		PeerAccountsDB:               pcf.state.PeerAccounts(),
		Marshalizer:                  pcf.coreData.InternalMarshalizer(),
		StartRating:                  pcf.coreData.RatingsData().StartRating(),
		ValidatorInfoCreator:         validatorStatisticsProcessor,
		EndOfEpochCallerAddress:      vm.EndOfEpochAddress,
		StakingSCAddress:             vm.StakingSCAddress,
		ChanceComputer:               pcf.coreData.Rater(),
		EpochNotifier:                pcf.coreData.EpochNotifier(),
		GenesisNodesConfig:           pcf.coreData.GenesisNodesSetup(),
		StakingDataProvider:          stakingDataProvider,
		NodesConfigProvider:          pcf.nodesCoordinator,
		ShardCoordinator:             pcf.bootstrapComponents.ShardCoordinator(),
		ESDTOwnerAddressBytes:        esdtOwnerAddress,
		EnableEpochsHandler:          pcf.coreData.EnableEpochsHandler(),
		MaxNodesChangeConfigProvider: maxNodesChangeConfigProvider,
		AuctionListSelector:          auctionListSelector,
	}

	epochStartSystemSCProcessor, err := metachainEpochStart.NewSystemSCProcessor(argsEpochSystemSC)
	if err != nil {
		return nil, err
	}

	shardInfoCreateDataArgs := block.ShardInfoCreateDataArgs{
		EnableEpochsHandler:      pcf.coreData.EnableEpochsHandler(),
		HeadersPool:              pcf.data.Datapool().Headers(),
		ProofsPool:               pcf.data.Datapool().Proofs(),
		PendingMiniBlocksHandler: pendingMiniBlocksHandler,
		BlockTracker:             blockTracker,
		Storage:                  pcf.data.StorageService(),
		Marshaller:               pcf.coreData.InternalMarshalizer(),
	}
	shardInfoCreator, err := block.NewShardInfoCreateData(shardInfoCreateDataArgs)
	if err != nil {
		return nil, err
	}

	arguments := block.ArgMetaProcessor{
		ArgBaseProcessor:             argumentsBaseProcessor,
		SCToProtocol:                 smartContractToProtocol,
		PendingMiniBlocksHandler:     pendingMiniBlocksHandler,
		EpochStartDataCreator:        epochStartDataCreator,
		EpochEconomics:               epochEconomics,
		EpochRewardsCreator:          epochRewards,
		EpochValidatorInfoCreator:    validatorInfoCreator,
		ValidatorStatisticsProcessor: validatorStatisticsProcessor,
		EpochSystemSCProcessor:       epochStartSystemSCProcessor,
		ShardInfoCreator:             shardInfoCreator,
	}

	metaProcessor, err := block.NewMetaProcessor(arguments)
	if err != nil {
		return nil, errors.New("could not create block processor: " + err.Error())
	}

	err = pcf.attachProcessDebugger(metaProcessor, pcf.config.Debug.Process)
	if err != nil {
		return nil, err
	}

	blockProcessorComponents := &blockProcessorAndVmFactories{
		blockProcessor:         metaProcessor,
		vmFactoryForProcessing: vmFactory,
		epochSystemSCProcessor: epochStartSystemSCProcessor,
		aotSelector:            aotSelector,
		transactionProcessor:   transactionProcessor,
	}

	return blockProcessorComponents, nil
}

func (pcf *processComponentsFactory) attachProcessDebugger(
	processor mainFactory.ProcessDebuggerSetter,
	configs config.ProcessDebugConfig,
) error {
	processDebugger, err := debugFactory.CreateProcessDebugger(configs)
	if err != nil {
		return err
	}

	return processor.SetProcessDebugger(processDebugger)
}

func (pcf *processComponentsFactory) createOutportDataProvider(
	txCoordinator process.TransactionCoordinator,
	gasConsumedProvider processOutport.GasConsumedProvider,
	epochRewards processOutport.EpochRewardsGetter,
) (outport.DataProviderOutport, error) {
	return factoryOutportProvider.CreateOutportDataProvider(factoryOutportProvider.ArgOutportDataProviderFactory{
		HasDrivers:             pcf.statusComponents.OutportHandler().HasDrivers(),
		AddressConverter:       pcf.coreData.AddressPubKeyConverter(),
		AccountsDB:             pcf.state.AccountsAdapterAPI(),
		Marshaller:             pcf.coreData.InternalMarshalizer(),
		EsdtDataStorageHandler: pcf.esdtNftStorage,
		ShardCoordinator:       pcf.bootstrapComponents.ShardCoordinator(),
		TxCoordinator:          txCoordinator,
		NodesCoordinator:       pcf.nodesCoordinator,
		GasConsumedProvider:    gasConsumedProvider,
		EconomicsData:          pcf.coreData.EconomicsData(),
		IsImportDBMode:         pcf.importDBConfig.IsImportDBMode,
		Hasher:                 pcf.coreData.Hasher(),
		EnableEpochsHandler:    pcf.coreData.EnableEpochsHandler(),
		ExecutionOrderGetter:   pcf.txExecutionOrderHandler,
		DataPool:               pcf.data.Datapool(),
		StateAccessesCollector: pcf.state.StateAccessesCollector(),
		RoundHandler:           pcf.coreData.RoundHandler(),
		RewardsGetter:          epochRewards,
		StorageService:         pcf.data.StorageService(),
	})
}

func (pcf *processComponentsFactory) createVMFactoryShard(
	accounts state.AccountsAdapter,
	notifier common.MissingTrieNodesNotifier,
	builtInFuncs vmcommon.BuiltInFunctionContainer,
	esdtTransferParser vmcommon.ESDTTransferParser,
	wasmVMChangeLocker common.Locker,
	configSCStorage config.StorageConfig,
	nftStorageHandler vmcommon.SimpleESDTNFTStorageHandler,
	globalSettingsHandler vmcommon.ESDTGlobalSettingsHandler,
	epochStartTriggerHandler process.EpochStartTriggerHandler,
) (process.VirtualMachinesContainerFactory, error) {
	counter, err := counters.NewUsageCounter(esdtTransferParser, pcf.coreData.EnableEpochsHandler())
	if err != nil {
		return nil, err
	}

	argsHook := hooks.ArgBlockChainHook{
		Accounts:                 accounts,
		PubkeyConv:               pcf.coreData.AddressPubKeyConverter(),
		StorageService:           pcf.data.StorageService(),
		BlockChain:               pcf.data.Blockchain(),
		ShardCoordinator:         pcf.bootstrapComponents.ShardCoordinator(),
		Marshalizer:              pcf.coreData.InternalMarshalizer(),
		Uint64Converter:          pcf.coreData.Uint64ByteSliceConverter(),
		BuiltInFunctions:         builtInFuncs,
		DataPool:                 pcf.data.Datapool(),
		CompiledSCPool:           pcf.data.Datapool().SmartContracts(),
		WorkingDir:               pcf.flagsConfig.WorkingDir,
		NFTStorageHandler:        nftStorageHandler,
		GlobalSettingsHandler:    globalSettingsHandler,
		EpochNotifier:            pcf.coreData.EpochNotifier(),
		EnableEpochsHandler:      pcf.coreData.EnableEpochsHandler(),
		NilCompiledSCStore:       false,
		ConfigSCStorage:          configSCStorage,
		GasSchedule:              pcf.gasSchedule,
		Counter:                  counter,
		MissingTrieNodesNotifier: notifier,
		EpochStartTrigger:        epochStartTriggerHandler,
		RoundHandler:             pcf.coreData.RoundHandler(),
	}

	blockChainHookImpl, err := hooks.NewBlockChainHookImpl(argsHook)
	if err != nil {
		return nil, err
	}

	argsNewVMFactory := shard.ArgVMContainerFactory{
		BlockChainHook:      blockChainHookImpl,
		BuiltInFunctions:    argsHook.BuiltInFunctions,
		Config:              pcf.config.VirtualMachine.Execution,
		BlockGasLimit:       pcf.coreData.EconomicsData().MaxGasLimitPerBlock(pcf.bootstrapComponents.ShardCoordinator().SelfId()),
		GasSchedule:         pcf.gasSchedule,
		EpochNotifier:       pcf.coreData.EpochNotifier(),
		EnableEpochsHandler: pcf.coreData.EnableEpochsHandler(),
		WasmVMChangeLocker:  wasmVMChangeLocker,
		ESDTTransferParser:  esdtTransferParser,
		Hasher:              pcf.coreData.Hasher(),
		PubKeyConverter:     pcf.coreData.AddressPubKeyConverter(),
	}

	return shard.NewVMContainerFactory(argsNewVMFactory)
}

func (pcf *processComponentsFactory) createVMFactoryMeta(
	accounts state.AccountsAdapter,
	peerAccounts state.AccountsAdapter,
	builtInFuncs vmcommon.BuiltInFunctionContainer,
	configSCStorage config.StorageConfig,
	nftStorageHandler vmcommon.SimpleESDTNFTStorageHandler,
	globalSettingsHandler vmcommon.ESDTGlobalSettingsHandler,
	epochStartTriggerHandler process.EpochStartTriggerHandler,
) (process.VirtualMachinesContainerFactory, error) {
	argsHook := hooks.ArgBlockChainHook{
		Accounts:                 accounts,
		PubkeyConv:               pcf.coreData.AddressPubKeyConverter(),
		StorageService:           pcf.data.StorageService(),
		BlockChain:               pcf.data.Blockchain(),
		ShardCoordinator:         pcf.bootstrapComponents.ShardCoordinator(),
		Marshalizer:              pcf.coreData.InternalMarshalizer(),
		Uint64Converter:          pcf.coreData.Uint64ByteSliceConverter(),
		BuiltInFunctions:         builtInFuncs,
		DataPool:                 pcf.data.Datapool(),
		CompiledSCPool:           pcf.data.Datapool().SmartContracts(),
		ConfigSCStorage:          configSCStorage,
		WorkingDir:               pcf.flagsConfig.WorkingDir,
		NFTStorageHandler:        nftStorageHandler,
		GlobalSettingsHandler:    globalSettingsHandler,
		EpochNotifier:            pcf.coreData.EpochNotifier(),
		EnableEpochsHandler:      pcf.coreData.EnableEpochsHandler(),
		NilCompiledSCStore:       false,
		GasSchedule:              pcf.gasSchedule,
		Counter:                  counters.NewDisabledCounter(),
		MissingTrieNodesNotifier: syncer.NewMissingTrieNodesNotifier(),
		EpochStartTrigger:        epochStartTriggerHandler,
		RoundHandler:             pcf.coreData.RoundHandler(), // TODO: @laurci - this needs to be replaced when changing the round duration
	}

	blockChainHookImpl, err := hooks.NewBlockChainHookImpl(argsHook)
	if err != nil {
		return nil, err
	}

	argsNewVMContainer := metachain.ArgsNewVMContainerFactory{
		BlockChainHook:      blockChainHookImpl,
		PubkeyConv:          argsHook.PubkeyConv,
		Economics:           pcf.coreData.EconomicsData(),
		MessageSignVerifier: pcf.crypto.MessageSignVerifier(),
		GasSchedule:         pcf.gasSchedule,
		NodesConfigProvider: pcf.coreData.GenesisNodesSetup(),
		Hasher:              pcf.coreData.Hasher(),
		Marshalizer:         pcf.coreData.InternalMarshalizer(),
		SystemSCConfig:      pcf.systemSCConfig,
		ValidatorAccountsDB: peerAccounts,
		UserAccountsDB:      accounts,
		ChanceComputer:      pcf.coreData.Rater(),
		ShardCoordinator:    pcf.bootstrapComponents.ShardCoordinator(),
		EnableEpochsHandler: pcf.coreData.EnableEpochsHandler(),
		EnableRoundsHandler: pcf.coreData.EnableRoundsHandler(),
		NodesCoordinator:    pcf.nodesCoordinator,
	}
	return metachain.NewVMContainerFactory(argsNewVMContainer)
}

func (pcf *processComponentsFactory) createBuiltInFunctionContainer(
	accounts state.AccountsAdapter,
	mapDNSAddresses map[string]struct{},
) (vmcommon.BuiltInFunctionFactory, error) {
	convertedAddresses, err := mainFactory.DecodeAddresses(
		pcf.coreData.AddressPubKeyConverter(),
		pcf.config.BuiltInFunctions.AutomaticCrawlerAddresses,
	)
	if err != nil {
		return nil, err
	}

	convertedDNSV2Addresses, err := mainFactory.DecodeAddresses(
		pcf.coreData.AddressPubKeyConverter(),
		pcf.config.BuiltInFunctions.DNSV2Addresses,
	)
	if err != nil {
		return nil, err
	}

	mapDNSV2Addresses := make(map[string]struct{})
	for _, address := range convertedDNSV2Addresses {
		mapDNSV2Addresses[string(address)] = struct{}{}
	}

	argsBuiltIn := builtInFunctions.ArgsCreateBuiltInFunctionContainer{
		GasSchedule:               pcf.gasSchedule,
		MapDNSAddresses:           mapDNSAddresses,
		MapDNSV2Addresses:         mapDNSV2Addresses,
		Marshalizer:               pcf.coreData.InternalMarshalizer(),
		Accounts:                  accounts,
		ShardCoordinator:          pcf.bootstrapComponents.ShardCoordinator(),
		EpochNotifier:             pcf.coreData.EpochNotifier(),
		EnableEpochsHandler:       pcf.coreData.EnableEpochsHandler(),
		GuardedAccountHandler:     pcf.bootstrapComponents.GuardedAccountHandler(),
		AutomaticCrawlerAddresses: convertedAddresses,
		MaxNumNodesInTransferRole: pcf.config.BuiltInFunctions.MaxNumAddressesInTransferRole,
	}

	return builtInFunctions.CreateBuiltInFunctionsFactory(argsBuiltIn)
}
