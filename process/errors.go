package process

import (
	"errors"
)

// ErrNilMessage signals that a nil message has been received
var ErrNilMessage = errors.New("nil message")

// ErrNilAccountsAdapter defines the error when trying to use a nil AccountsAddapter
var ErrNilAccountsAdapter = errors.New("nil AccountsAdapter")

// ErrNilCoreComponentsHolder signals that a nil core components holder was provided
var ErrNilCoreComponentsHolder = errors.New("nil core components holder")

// ErrNilBootstrapComponentsHolder signals that a nil bootstrap components holder was provided
var ErrNilBootstrapComponentsHolder = errors.New("nil bootstrap components holder")

// ErrNilStatusComponentsHolder signals that a nil status components holder was provided
var ErrNilStatusComponentsHolder = errors.New("nil status components holder")

// ErrNilStatusCoreComponentsHolder signals that a nil status core components holder was provided
var ErrNilStatusCoreComponentsHolder = errors.New("nil status core components holder")

// ErrNilCryptoComponentsHolder signals that a nil crypto components holder was provided
var ErrNilCryptoComponentsHolder = errors.New("nil crypto components holder")

// ErrNilDataComponentsHolder signals that a nil data components holder was provided
var ErrNilDataComponentsHolder = errors.New("nil data components holder")

// ErrNilHasher signals that an operation has been attempted to or with a nil hasher implementation
var ErrNilHasher = errors.New("nil Hasher")

// ErrNilPubkeyConverter signals that an operation has been attempted to or with a nil public key converter implementation
var ErrNilPubkeyConverter = errors.New("nil pubkey converter")

// ErrNilGasSchedule signals that an operation has been attempted with a nil gas schedule
var ErrNilGasSchedule = errors.New("nil GasSchedule")

// ErrNilAddressContainer signals that an operation has been attempted to or with a nil AddressContainer implementation
var ErrNilAddressContainer = errors.New("nil AddressContainer")

// ErrNilTransaction signals that an operation has been attempted to or with a nil transaction
var ErrNilTransaction = errors.New("nil transaction")

// ErrWrongTransaction signals that transaction is invalid
var ErrWrongTransaction = errors.New("invalid transaction")

// ErrNoVM signals that no SCHandler has been set
var ErrNoVM = errors.New("no VM (hook not set)")

// ErrHigherNonceInTransaction signals the nonce in transaction is higher than the account's nonce
var ErrHigherNonceInTransaction = errors.New("higher nonce in transaction")

// ErrLowerNonceInTransaction signals the nonce in transaction is lower than the account's nonce
var ErrLowerNonceInTransaction = errors.New("lower nonce in transaction")

// ErrInsufficientFunds signals the funds are insufficient for the move balance operation but the
// transaction fee is covered by the current balance
var ErrInsufficientFunds = errors.New("insufficient funds")

// ErrInsufficientFee signals that the current balance doesn't have the required transaction fee
var ErrInsufficientFee = errors.New("insufficient balance for fees")

// ErrNilValue signals the value is nil
var ErrNilValue = errors.New("nil value")

// ErrNilBlockChain signals that an operation has been attempted to or with a nil blockchain
var ErrNilBlockChain = errors.New("nil block chain")

// ErrNilMetaBlockHeader signals that an operation has been attempted to or with a nil metablock
var ErrNilMetaBlockHeader = errors.New("nil metablock header")

// ErrNilTxBlockBody signals that an operation has been attempted to or with a nil tx block body
var ErrNilTxBlockBody = errors.New("nil tx block body")

// ErrNilStore signals that the provided storage service is nil
var ErrNilStore = errors.New("nil data storage service")

// ErrNilBootStorer signals that the provided boot storer is bil
var ErrNilBootStorer = errors.New("nil boot storer")

// ErrNilBlockHeader signals that an operation has been attempted to or with a nil block header
var ErrNilBlockHeader = errors.New("nil block header")

// ErrNilBlockBody signals that an operation has been attempted to or with a nil block body
var ErrNilBlockBody = errors.New("nil block body")

// ErrNilTxHash signals that an operation has been attempted with a nil hash
var ErrNilTxHash = errors.New("nil transaction hash")

// ErrNilPubKeysBitmap signals that an operation has been attempted with a nil public keys bitmap
var ErrNilPubKeysBitmap = errors.New("nil public keys bitmap")

// ErrInvalidPubKeysBitmap signals that an invalid public keys bitmap was provided
var ErrInvalidPubKeysBitmap = errors.New("invalid public keys bitmap")

// ErrNilPreviousBlockHash signals that an operation has been attempted with a nil previous block header hash
var ErrNilPreviousBlockHash = errors.New("nil previous block header hash")

// ErrNilSignature signals that an operation has been attempted with a nil signature
var ErrNilSignature = errors.New("nil signature")

// ErrNilMiniBlocks signals that an operation has been attempted with a nil mini-block
var ErrNilMiniBlocks = errors.New("nil mini blocks")

// ErrNilMiniBlock signals that an operation has been attempted with a nil miniblock
var ErrNilMiniBlock = errors.New("nil mini block")

// ErrNilMiniBlockHeader signals that an operation has been attempted with a nil mini block header
var ErrNilMiniBlockHeader = errors.New("nil mini block header")

// ErrNilRootHash signals that an operation has been attempted with a nil root hash
var ErrNilRootHash = errors.New("root hash is nil")

// ErrWrongNonceInBlock signals the nonce in block is different from expected nonce
var ErrWrongNonceInBlock = errors.New("wrong nonce in block")

// ErrBlockHashDoesNotMatch signals that header hash does not match with the previous one
var ErrBlockHashDoesNotMatch = errors.New("block hash does not match")

// ErrMissingTransaction signals that one transaction is missing
var ErrMissingTransaction = errors.New("missing transaction")

// ErrMarshalWithoutSuccess signals that marshal some data was not done with success
var ErrMarshalWithoutSuccess = errors.New("marshal without success")

// ErrNonCanonicalTransactionEncoding signals that a transaction does not use its canonical protobuf encoding
var ErrNonCanonicalTransactionEncoding = errors.New("non-canonical transaction encoding")

// ErrUnmarshalWithoutSuccess signals that unmarshal some data was not done with success
var ErrUnmarshalWithoutSuccess = errors.New("unmarshal without success")

// ErrRootStateDoesNotMatch signals that root state does not match
var ErrRootStateDoesNotMatch = errors.New("root state does not match")

// ErrValidatorStatsRootHashDoesNotMatch signals that the root hash for the validator statistics does not match
var ErrValidatorStatsRootHashDoesNotMatch = errors.New("root hash for validator statistics does not match")

// ErrAccountStateDirty signals that the accounts were modified before starting the current modification
var ErrAccountStateDirty = errors.New("accountState was dirty before starting to change")

// ErrBlockProcessorBusy signals that the block processor is already busy processing another block
var ErrBlockProcessorBusy = errors.New("block processor is busy")

// ErrInvalidShardId signals that the shard id is invalid
var ErrInvalidShardId = errors.New("invalid shard id")

// ErrMissingHeader signals that header of the block is missing
var ErrMissingHeader = errors.New("missing header")

// ErrMissingHashForHeaderNonce signals that hash of the block is missing
var ErrMissingHashForHeaderNonce = errors.New("missing hash for header nonce")

// ErrMissingBody signals that body of the block is missing
var ErrMissingBody = errors.New("missing body")

// ErrNilBlockProcessor signals that an operation has been attempted to or with a nil BlockProcessor implementation
var ErrNilBlockProcessor = errors.New("nil block processor")

// ErrNilExecutionManager signals that a nil execution manager has been provided
var ErrNilExecutionManager = errors.New("nil execution manager")

// ErrNilMarshalizer signals that an operation has been attempted to or with a nil Marshalizer implementation
var ErrNilMarshalizer = errors.New("nil Marshalizer")

// ErrNilNodesConfigProvider signals that an operation has been attempted to or with a nil nodes config provider
var ErrNilNodesConfigProvider = errors.New("nil nodes config provider")

// ErrNilSystemSCConfig signals that nil system sc config was provided
var ErrNilSystemSCConfig = errors.New("nil system sc config")

// ErrNilRoundHandler signals that an operation has been attempted to or with a nil RoundHandler implementation
var ErrNilRoundHandler = errors.New("nil RoundHandler")

// ErrNilRoundTimeDurationHandler signals that an operation has been attempted to or with a nil RoundTimeDurationHandler implementation
var ErrNilRoundTimeDurationHandler = errors.New("nil RoundTimeDurationHandler")

// ErrNilMessenger signals that a nil Messenger object was provided
var ErrNilMessenger = errors.New("nil Messenger")

// ErrNilTxDataPool signals that a nil transaction pool has been provided
var ErrNilTxDataPool = errors.New("nil transaction data pool")

// ErrNilHeadersDataPool signals that a nil headers pool has been provided
var ErrNilHeadersDataPool = errors.New("nil headers data pool")

// ErrNilCacher signals that a nil cache has been provided
var ErrNilCacher = errors.New("nil cacher")

// ErrNilRcvAddr signals that an operation has been attempted to or with a nil receiver address
var ErrNilRcvAddr = errors.New("nil receiver address")

// ErrInvalidRcvAddr signals that an invalid receiver address was provided
var ErrInvalidRcvAddr = errors.New("invalid receiver address")

// ErrNilSndAddr signals that an operation has been attempted to or with a nil sender address
var ErrNilSndAddr = errors.New("nil sender address")

// ErrInvalidSndAddr signals that an invalid sender address was provided
var ErrInvalidSndAddr = errors.New("invalid sender address")

// ErrNegativeValue signals that a negative value has been detected, and it is not allowed
var ErrNegativeValue = errors.New("negative value")

// ErrNilShardCoordinator signals that an operation has been attempted to or with a nil shard coordinator
var ErrNilShardCoordinator = errors.New("nil shard coordinator")

// ErrNilNodesCoordinator signals that an operation has been attempted to or with a nil nodes coordinator
var ErrNilNodesCoordinator = errors.New("nil nodes coordinator")

// ErrNilStakingDataProvider signals that a nil staking data provider was used
var ErrNilStakingDataProvider = errors.New("nil staking data provider")

// ErrNilKeyGen signals that an operation has been attempted to or with a nil single sign key generator
var ErrNilKeyGen = errors.New("nil key generator")

// ErrNilSingleSigner signals that a nil single signer is used
var ErrNilSingleSigner = errors.New("nil single signer")

// ErrBlockProposerSignatureMissing signals that block proposer signature is missing from the block aggregated sig
var ErrBlockProposerSignatureMissing = errors.New("block proposer signature is missing")

// ErrNilMultiSigVerifier signals that a nil multi-signature verifier is used
var ErrNilMultiSigVerifier = errors.New("nil multi-signature verifier")

// ErrNilDataToProcess signals that nil data was provided
var ErrNilDataToProcess = errors.New("nil data to process")

// ErrNilPoolsHolder signals that an operation has been attempted to or with a nil pools holder object
var ErrNilPoolsHolder = errors.New("nil pools holder")

// ErrNilStorage signals that a nil storage has been provided
var ErrNilStorage = errors.New("nil storage")

// ErrNilShardedDataCacherNotifier signals that a nil sharded data cacher notifier has been provided
var ErrNilShardedDataCacherNotifier = errors.New("nil sharded data cacher notifier")

// ErrInvalidTxInPool signals an invalid transaction in the transactions pool
var ErrInvalidTxInPool = errors.New("invalid transaction in the transactions pool")

// ErrTxNotFound signals that a transaction has not found
var ErrTxNotFound = errors.New("transaction not found")

// ErrNilTransactionPool signals that a nil transaction pool was used
var ErrNilTransactionPool = errors.New("nil transaction pool")

// ErrNilMiniBlockPool signals that a nil mini blocks pool was used
var ErrNilMiniBlockPool = errors.New("nil mini block pool")

// ErrNilPostProcessTransactionsCache signals that a nil post-process transactions cache has been provided
var ErrNilPostProcessTransactionsCache = errors.New("nil post process transactions cache")

// ErrNilExecutedMiniBlocksCache signals that a nil executed mini blocks cache has been provided
var ErrNilExecutedMiniBlocksCache = errors.New("nil executed mini blocks cache")

// ErrNilMetaBlocksPool signals that a nil meta blocks pool was used
var ErrNilMetaBlocksPool = errors.New("nil meta blocks pool")

// ErrNilProofsPool signals that a nil proofs pool was used
var ErrNilProofsPool = errors.New("nil proofs pool")

// ErrNilMetaFinalityView signals that a nil meta finality view was used
var ErrNilMetaFinalityView = errors.New("nil meta finality view")

// ErrNilTxProcessor signals that a nil transactions processor was used
var ErrNilTxProcessor = errors.New("nil transactions processor")

// ErrNilDataPoolHolder signals that the data pool holder is nil
var ErrNilDataPoolHolder = errors.New("nil data pool holder")

// ErrTimeIsOut signals that time is out
var ErrTimeIsOut = errors.New("time is out")

// ErrNilForkDetector signals that the fork detector is nil
var ErrNilForkDetector = errors.New("nil fork detector")

// ErrNilContainerElement signals when trying to add a nil element in the container
var ErrNilContainerElement = errors.New("element cannot be nil")

// ErrNilArgumentStruct signals that a function has received nil instead of an instantiated Arg... structure
var ErrNilArgumentStruct = errors.New("nil argument struct")

// ErrInvalidContainerKey signals that an element does not exist in the container's map
var ErrInvalidContainerKey = errors.New("element does not exist in container")

// ErrContainerKeyAlreadyExists signals that an element was already set in the container's map
var ErrContainerKeyAlreadyExists = errors.New("provided key already exists in container")

// ErrNilRequestHandler signals that a nil request handler interface was provided
var ErrNilRequestHandler = errors.New("nil request handler")

// ErrNilHaveTimeHandler signals that a nil have time handler func was provided
var ErrNilHaveTimeHandler = errors.New("nil have time handler")

// ErrWrongTypeInContainer signals that a wrong type of object was found in container
var ErrWrongTypeInContainer = errors.New("wrong type of object inside container")

// ErrLenMismatch signals that 2 or more slices have different lengths
var ErrLenMismatch = errors.New("lengths mismatch")

// ErrWrongTypeAssertion signals that a type assertion failed
var ErrWrongTypeAssertion = errors.New("wrong type assertion")

// ErrHeaderShardDataMismatch signals that shard header does not match created shard info
var ErrHeaderShardDataMismatch = errors.New("shard header does not match shard info")

// ErrNoDataInMessage signals that no data was found after parsing received p2p message
var ErrNoDataInMessage = errors.New("no data found in received message")

// ErrNilBuffer signals that a provided byte buffer is nil
var ErrNilBuffer = errors.New("provided byte buffer is nil")

// ErrNilRandSeed signals that a nil rand seed has been provided
var ErrNilRandSeed = errors.New("provided rand seed is nil")

// ErrNilPrevRandSeed signals that a nil previous rand seed has been provided
var ErrNilPrevRandSeed = errors.New("provided previous rand seed is nil")

// ErrReservedFieldInvalid signals that reserved field has an invalid content
var ErrReservedFieldInvalid = errors.New("reserved field content is invalid")

// ErrLowerRoundInBlock signals that a header round is too low for processing it
var ErrLowerRoundInBlock = errors.New("header round is lower than last committed")

// ErrHigherRoundInBlock signals that a block with higher round than permitted has been provided
var ErrHigherRoundInBlock = errors.New("higher round in block")

// ErrLowerNonceInBlock signals that a block with lower nonce than permitted has been provided
var ErrLowerNonceInBlock = errors.New("lower nonce in block")

// ErrHigherNonceInBlock signals that a block with higher nonce than permitted has been provided
var ErrHigherNonceInBlock = errors.New("higher nonce in block")

// ErrRandSeedDoesNotMatch signals that random seed does not match with the previous one
var ErrRandSeedDoesNotMatch = errors.New("random seed does not match")

// ErrHeaderNotFinal signals that header is not final, and it should be
var ErrHeaderNotFinal = errors.New("header in metablock is not final")

// ErrShardIdMissmatch signals shard ID does not match expectations
var ErrShardIdMissmatch = errors.New("shard ID missmatch")

// ErrNotarizedHeadersSliceIsNil signals that the slice holding notarized headers is nil
var ErrNotarizedHeadersSliceIsNil = errors.New("notarized headers slice is nil")

// ErrNotarizedHeadersSliceForShardIsNil signals that the slice holding notarized headers for shard is nil
var ErrNotarizedHeadersSliceForShardIsNil = errors.New("notarized headers slice for shard is nil")

// ErrCrossShardMBWithoutConfirmationFromMeta signals that miniblock was not yet notarized by metachain
var ErrCrossShardMBWithoutConfirmationFromMeta = errors.New("cross shard miniblock with destination current shard is not confirmed by metachain")

// ErrMetaBlockNotFullyConsumed signals that a referenced meta block was not fully consumed while a higher nonce one was also referenced
var ErrMetaBlockNotFullyConsumed = errors.New("referenced meta block not fully consumed while referencing a higher nonce meta block")

// ErrHeaderBodyMismatch signals that the header does not attest all data from the block
var ErrHeaderBodyMismatch = errors.New("body cannot be validated from header data")

// ErrScheduledMiniBlocksMismatch signals that scheduled mini blocks created and executed in the last block, which are not yet final,
// do not match with the ones received in the next proposed body
var ErrScheduledMiniBlocksMismatch = errors.New("scheduled miniblocks does not match")

// ErrNilSmartContractProcessor signals that smart contract call executor is nil
var ErrNilSmartContractProcessor = errors.New("smart contract processor is nil")

// ErrNilArgumentParser signals that the argument parser is nil
var ErrNilArgumentParser = errors.New("argument parser is nil")

// ErrNilSCDestAccount signals that destination account is nil
var ErrNilSCDestAccount = errors.New("nil destination SC account")

// ErrWrongNonceInVMOutput signals that nonce in vm output is wrong
var ErrWrongNonceInVMOutput = errors.New("nonce invalid from SC run")

// ErrNilVMOutput signals that vmoutput is nil
var ErrNilVMOutput = errors.New("nil vm output")

// ErrNilValueFromRewardTransaction signals that the transfered value is nil
var ErrNilValueFromRewardTransaction = errors.New("transferred value is nil in reward transaction")

// ErrNilTemporaryAccountsHandler signals that temporary accounts handler is nil
var ErrNilTemporaryAccountsHandler = errors.New("temporary accounts handler is nil")

// ErrNotEnoughValidBlocksInStorage signals that bootstrap from storage failed due to not enough valid blocks stored
var ErrNotEnoughValidBlocksInStorage = errors.New("not enough valid blocks to start from storage")

// ErrNilSmartContractResult signals that the smart contract result is nil
var ErrNilSmartContractResult = errors.New("smart contract result is nil")

// ErrNilRewardTransaction signals that the reward transaction is nil
var ErrNilRewardTransaction = errors.New("reward transaction is nil")

// ErrNilUTxDataPool signals that unsigned transaction pool is nil
var ErrNilUTxDataPool = errors.New("unsigned transactions pool is nil")

// ErrNilRewardTxDataPool signals that the reward transactions pool is nil
var ErrNilRewardTxDataPool = errors.New("reward transactions pool is nil")

// ErrNilUnsignedTxDataPool signals that the unsigned transactions pool is nil
var ErrNilUnsignedTxDataPool = errors.New("unsigned transactions pool is nil")

// ErrNilScAddress signals that a nil smart contract address has been provided
var ErrNilScAddress = errors.New("nil SC address")

// ErrEmptyFunctionName signals that an empty function name has been provided
var ErrEmptyFunctionName = errors.New("empty function name")

// ErrMiniBlockHashMismatch signals that miniblock hashes does not match
var ErrMiniBlockHashMismatch = errors.New("miniblocks does not match")

// ErrNilIntermediateTransactionHandler signals that nil intermediate transaction handler was provided
var ErrNilIntermediateTransactionHandler = errors.New("intermediate transaction handler is nil")

// ErrWrongTypeInMiniBlock signals that type is not correct for processing
var ErrWrongTypeInMiniBlock = errors.New("type in miniblock is not correct for processing")

// ErrNilTransactionCoordinator signals that transaction coordinator is nil
var ErrNilTransactionCoordinator = errors.New("transaction coordinator is nil")

// ErrNilUint64Converter signals that uint64converter is nil
var ErrNilUint64Converter = errors.New("uint64converter is nil")

// ErrNilSmartContractResultProcessor signals that smart contract result processor is nil
var ErrNilSmartContractResultProcessor = errors.New("nil smart contract result processor")

// ErrNilRewardsTxProcessor signals that the rewards transaction processor is nil
var ErrNilRewardsTxProcessor = errors.New("nil rewards transaction processor")

// ErrNilIntermediateProcessorContainer signals that intermediate processors container is nil
var ErrNilIntermediateProcessorContainer = errors.New("intermediate processor container is nil")

// ErrNilPreProcessorsContainer signals that preprocessors container is nil
var ErrNilPreProcessorsContainer = errors.New("preprocessors container is nil")

// ErrNilPreProcessor signals that preprocessors is nil
var ErrNilPreProcessor = errors.New("preprocessor is nil")

// ErrNilGasHandler signals that gas handler is nil
var ErrNilGasHandler = errors.New("nil gas handler")

// ErrUnknownBlockType signals that block type is not correct
var ErrUnknownBlockType = errors.New("block type is unknown")

// ErrMissingPreProcessor signals that required pre-processor is missing
var ErrMissingPreProcessor = errors.New("pre processor is missing")

// ErrNilAppStatusHandler defines the error for setting a nil AppStatusHandler
var ErrNilAppStatusHandler = errors.New("nil AppStatusHandler")

// ErrNilInterceptedDataFactory signals that a nil intercepted data factory was provided
var ErrNilInterceptedDataFactory = errors.New("nil intercepted data factory")

// ErrNilInterceptedDataProcessor signals that a nil intercepted data processor was provided
var ErrNilInterceptedDataProcessor = errors.New("nil intercepted data processor")

// ErrNilInterceptorThrottler signals that a nil interceptor throttler was provided
var ErrNilInterceptorThrottler = errors.New("nil interceptor throttler")

// ErrNilUnsignedTxHandler signals that the unsigned tx handler is nil
var ErrNilUnsignedTxHandler = errors.New("nil unsigned tx handler")

// ErrNilTxTypeHandler signals that tx type handler is nil
var ErrNilTxTypeHandler = errors.New("nil tx type handler")

// ErrNilPeerAccountsAdapter signals that a nil peer accounts database was provided
var ErrNilPeerAccountsAdapter = errors.New("nil peer accounts database")

// ErrInvalidPeerAccount signals that a peer account is invalid
var ErrInvalidPeerAccount = errors.New("invalid peer account")

// ErrInvalidMetaHeader signals that a wrong implementation of HeaderHandler was provided
var ErrInvalidMetaHeader = errors.New("invalid header provided, expected MetaBlock")

// ErrInvalidChainID signals that an invalid chain ID was provided
var ErrInvalidChainID = errors.New("invalid chain ID")

// ErrNilEpochStartTrigger signals that a nil start of epoch trigger was provided
var ErrNilEpochStartTrigger = errors.New("nil start of epoch trigger")

// ErrNilEpochHandler signals that a nil epoch handler was provided
var ErrNilEpochHandler = errors.New("nil epoch handler")

// ErrNilEpochStartNotifier signals that the provided epochStartNotifier is nil
var ErrNilEpochStartNotifier = errors.New("nil epochStartNotifier")

// ErrNilEpochNotifier signals that the provided EpochNotifier is nil
var ErrNilEpochNotifier = errors.New("nil EpochNotifier")

// ErrNilRoundNotifier signals that the provided EpochNotifier is nil
var ErrNilRoundNotifier = errors.New("nil RoundNotifier")

// ErrNilChainParametersHandler signals that the provided chain parameters handler is nil
var ErrNilChainParametersHandler = errors.New("nil chain parameters handler")

// ErrInvalidCacheRefreshIntervalInSec signals that the cacheRefreshIntervalInSec is invalid - zero or less
var ErrInvalidCacheRefreshIntervalInSec = errors.New("invalid cacheRefreshIntervalInSec")

// ErrEpochDoesNotMatch signals that epoch does not match between headers
var ErrEpochDoesNotMatch = errors.New("epoch does not match")

// ErrEpochStartPending signals that the local epoch trigger is not ready yet.
var ErrEpochStartPending = errors.New("epoch start pending")

// ErrInvalidTimestamp signals that the header timestamp does not match the expected value for the round
var ErrInvalidTimestamp = errors.New("invalid timestamp")

// ErrStartOfEpochExecutionResultsDoNotExist signals that the start of epoch execution results do not exist
var ErrStartOfEpochExecutionResultsDoNotExist = errors.New("start of epoch execution results do not exist")

// ErrOverallBalanceChangeFromSC signals that all sumed balance changes are not zero
var ErrOverallBalanceChangeFromSC = errors.New("SC output balance updates are wrong")

// ErrOverflow signals that an overflow occured
var ErrOverflow = errors.New("type overflow occured")

// ErrNilTxValidator signals that a nil tx validator has been provided
var ErrNilTxValidator = errors.New("nil transaction validator")

// ErrNilPendingMiniBlocksHandler signals that a nil pending miniblocks handler has been provided
var ErrNilPendingMiniBlocksHandler = errors.New("nil pending miniblocks handler")

// ErrNilEconomicsFeeHandler signals that fee handler is nil
var ErrNilEconomicsFeeHandler = errors.New("nil economics fee handler")

// ErrSystemBusy signals that the system is busy
var ErrSystemBusy = errors.New("system busy")

// ErrInsufficientGasPriceInTx signals that a lower gas price than required was provided
var ErrInsufficientGasPriceInTx = errors.New("insufficient gas price in tx")

// ErrInsufficientGasLimitInTx signals that a lower gas limit than required was provided
var ErrInsufficientGasLimitInTx = errors.New("insufficient gas limit in tx")

// ErrInvalidMaxGasLimitPerBlock signals that an invalid max gas limit per block has been read from config file
var ErrInvalidMaxGasLimitPerBlock = errors.New("invalid max gas limit per block")

// ErrInvalidMaxGasLimitPerMiniBlock signals that an invalid max gas limit per mini block has been read from config file
var ErrInvalidMaxGasLimitPerMiniBlock = errors.New("invalid max gas limit per mini block")

// ErrInvalidMaxGasLimitPerMetaBlock signals that an invalid max gas limit per meta block has been read from config file
var ErrInvalidMaxGasLimitPerMetaBlock = errors.New("invalid max gas limit per meta block")

// ErrInvalidMaxGasLimitPerMetaMiniBlock signals that an invalid max gas limit per meta mini block has been read from config file
var ErrInvalidMaxGasLimitPerMetaMiniBlock = errors.New("invalid max gas limit per meta mini block")

// ErrInvalidMaxGasLimitPerTx signals that an invalid max gas limit per tx has been read from config file
var ErrInvalidMaxGasLimitPerTx = errors.New("invalid max gas limit per tx")

// ErrInvalidGasPerDataByte signals that an invalid gas per data byte has been read from config file
var ErrInvalidGasPerDataByte = errors.New("invalid gas per data byte")

// ErrMaxGasLimitPerMiniBlockInReceiverShardIsReached signals that max gas limit per mini block in receiver shard has been reached
var ErrMaxGasLimitPerMiniBlockInReceiverShardIsReached = errors.New("max gas limit per mini block in receiver shard is reached")

// ErrMaxGasLimitPerOneTxInReceiverShardIsReached signals that max gas limit per one transaction in receiver shard has been reached
var ErrMaxGasLimitPerOneTxInReceiverShardIsReached = errors.New("max gas limit per one transaction in receiver shard is reached")

// ErrMaxGasLimitPerBlockInSelfShardIsReached signals that max gas limit per block in self shard has been reached
var ErrMaxGasLimitPerBlockInSelfShardIsReached = errors.New("max gas limit per block in self shard is reached")

// ErrMaxGasLimitUsedForDestMeTxsIsReached signals that max gas limit used for dest me txs has been reached
var ErrMaxGasLimitUsedForDestMeTxsIsReached = errors.New("max gas limit used for dest me txs is reached")

// ErrMaxGasLimitPerTransactionIsReached signals that max gas limit per transactions has been reached
var ErrMaxGasLimitPerTransactionIsReached = errors.New("max gas limit per transaction is reached")

// ErrMaxGasLimitPerMiniBlockIsReached signals that max gas limit per mini block has been reached
var ErrMaxGasLimitPerMiniBlockIsReached = errors.New("max gas limit per mini block is reached")

// ErrInvalidMinimumGasPrice signals that an invalid gas price has been read from config file
var ErrInvalidMinimumGasPrice = errors.New("invalid minimum gas price")

// ErrInvalidExtraGasLimitGuardedTx signals that an invalid gas limit has been provided in the config file
var ErrInvalidExtraGasLimitGuardedTx = errors.New("invalid extra gas limit for guarded transactions")

// ErrInvalidMaxGasPriceSetGuardian signals that an invalid maximum gas price has been provided in the config file
var ErrInvalidMaxGasPriceSetGuardian = errors.New("invalid maximum gas price for set guardian")

// ErrInvalidBlockCapacityOverestimationFactor signals that an invalid block capacity overestimation factor has been provided in the config file
var ErrInvalidBlockCapacityOverestimationFactor = errors.New("invalid block capacity overestimation factor")

// ErrInvalidMaxGasHigherFactorAccepted signals that an invalid gas factor has been provided in the config file
var ErrInvalidMaxGasHigherFactorAccepted = errors.New("invalid gas higher factor accepted")

// ErrGuardianSignatureNotExpected signals that the guardian signature is not expected
var ErrGuardianSignatureNotExpected = errors.New("guardian signature not expected")

// ErrGuardianAddressNotExpected signals that the guardian address is not expected
var ErrGuardianAddressNotExpected = errors.New("guardian address not expected")

// ErrInvalidMinimumGasLimitForTx signals that an invalid minimum gas limit for transactions has been read from config file
var ErrInvalidMinimumGasLimitForTx = errors.New("invalid minimum gas limit for transactions")

// ErrEmptyEpochRewardsConfig signals that the epoch rewards config is empty
var ErrEmptyEpochRewardsConfig = errors.New("the epoch rewards config is empty")

// ErrEmptyGasLimitSettings signals that the gas limit settings is empty
var ErrEmptyGasLimitSettings = errors.New("the gas limit settings is empty")

// ErrEmptyYearSettings signals that the year settings is empty
var ErrEmptyYearSettings = errors.New("the year settings is empty")

// ErrInvalidRewardsPercentages signals that rewards percentages are not correct
var ErrInvalidRewardsPercentages = errors.New("invalid rewards percentages")

// ErrInvalidInflationPercentages signals that inflation percentages are not correct
var ErrInvalidInflationPercentages = errors.New("invalid inflation percentages")

// ErrInvalidNonceRequest signals that invalid nonce was requested
var ErrInvalidNonceRequest = errors.New("invalid nonce request")

// ErrInvalidBlockRequestOldEpoch signals that invalid block was requested from old epoch
var ErrInvalidBlockRequestOldEpoch = errors.New("invalid block request from old epoch")

// ErrNilBlockChainHook signals that nil blockchain hook has been provided
var ErrNilBlockChainHook = errors.New("nil blockchain hook")

// ErrNilTxForCurrentBlockHandler signals that nil tx for current block handler has been provided
var ErrNilTxForCurrentBlockHandler = errors.New("nil tx for current block handler")

// ErrNilSCToProtocol signals that nil smart contract to protocol handler has been provided
var ErrNilSCToProtocol = errors.New("nil sc to protocol")

// ErrNilNodesSetup signals that nil nodes setup has been provided
var ErrNilNodesSetup = errors.New("nil nodes setup")

// ErrNilBlackListCacher signals that a nil black list cacher was provided
var ErrNilBlackListCacher = errors.New("nil black list cacher")

// ErrNilPeerShardMapper signals that a nil peer shard mapper has been provided
var ErrNilPeerShardMapper = errors.New("nil peer shard mapper")

// ErrNilBlockTracker signals that a nil block tracker was provided
var ErrNilBlockTracker = errors.New("nil block tracker")

// ErrNilMiniBlockTracker signals that a nil miniblock tracker was provided
var ErrNilMiniBlockTracker = errors.New("nil miniblock tracker")

// ErrHeaderIsBlackListed signals that the header provided is blacklisted
var ErrHeaderIsBlackListed = errors.New("header is black listed")

// ErrNilEconomicsData signals that nil economics data has been provided
var ErrNilEconomicsData = errors.New("nil economics data")

// ErrNilOutportDataProvider signals that a nil outport data provider has been given
var ErrNilOutportDataProvider = errors.New("nil outport data  provider")

// ErrZeroMaxComputableRounds signals that a value of zero was provided on the maxComputableRounds
var ErrZeroMaxComputableRounds = errors.New("max computable rounds is zero")

// ErrZeroMaxConsecutiveRoundsOfRatingDecrease signals that a value of zero was provided on the MaxConsecutiveRoundsOfRatingDecrease
var ErrZeroMaxConsecutiveRoundsOfRatingDecrease = errors.New("max consecutive number of rounds, in which we can decrease a validator rating, is zero")

// ErrNilRater signals that nil rater has been provided
var ErrNilRater = errors.New("nil rater")

// ErrNilNetworkWatcher signals that a nil network watcher has been provided
var ErrNilNetworkWatcher = errors.New("nil network watcher")

// ErrNilHeaderValidator signals that nil header validator has been provided
var ErrNilHeaderValidator = errors.New("nil header validator")

// ErrMaxRatingIsSmallerThanMinRating signals that the max rating is smaller than the min rating value
var ErrMaxRatingIsSmallerThanMinRating = errors.New("max rating is smaller than min rating")

// ErrMinRatingSmallerThanOne signals that the min rating is smaller than the min value of 1
var ErrMinRatingSmallerThanOne = errors.New("min rating is smaller than one")

// ErrStartRatingNotBetweenMinAndMax signals that the start rating is not between min and max rating
var ErrStartRatingNotBetweenMinAndMax = errors.New("start rating is not between min and max rating")

// ErrSignedBlocksThresholdNotBetweenZeroAndOne signals that the signed blocks threshold is not between 0 and 1
var ErrSignedBlocksThresholdNotBetweenZeroAndOne = errors.New("signed blocks threshold is not between 0 and 1")

// ErrConsecutiveMissedBlocksPenaltyLowerThanOne signals that the ConsecutiveMissedBlocksPenalty is lower than 1
var ErrConsecutiveMissedBlocksPenaltyLowerThanOne = errors.New("consecutive missed blocks penalty lower than 1")

// ErrDecreaseRatingsStepMoreThanMinusOne signals that the decrease rating step has a vale greater than -1
var ErrDecreaseRatingsStepMoreThanMinusOne = errors.New("decrease rating step has a value greater than -1")

// ErrHoursToMaxRatingFromStartRatingZero signals that the number of hours to reach max rating step is zero
var ErrHoursToMaxRatingFromStartRatingZero = errors.New("hours to reach max rating is zero")

// ErrSCDeployFromSCRIsNotPermitted signals that operation is not permitted
var ErrSCDeployFromSCRIsNotPermitted = errors.New("it is not permitted to deploy a smart contract from another smart contract cross shard")

// ErrNotEnoughGas signals that not enough gas has been provided
var ErrNotEnoughGas = errors.New("not enough gas was sent in the transaction")

// ErrInvalidValue signals that an invalid value was provided
var ErrInvalidValue = errors.New("invalid value provided")

// ErrNilQuotaStatusHandler signals that a nil quota status handler has been provided
var ErrNilQuotaStatusHandler = errors.New("nil quota status handler")

// ErrNilAntifloodHandler signals that a nil antiflood handler has been provided
var ErrNilAntifloodHandler = errors.New("nil antiflood handler")

// ErrNilHeaderSigVerifier signals that a nil header sig verifier has been provided
var ErrNilHeaderSigVerifier = errors.New("nil header sig verifier")

// ErrNilHeaderIntegrityVerifier signals that a nil header integrity verifier has been provided
var ErrNilHeaderIntegrityVerifier = errors.New("nil header integrity verifier")

// ErrFailedTransaction signals that transaction is of type failed.
var ErrFailedTransaction = errors.New("failed transaction, gas consumed")

// ErrNilBadTxHandler signals that bad tx handler is nil
var ErrNilBadTxHandler = errors.New("nil bad tx handler")

// ErrNilReceiptHandler signals that receipt handler is nil
var ErrNilReceiptHandler = errors.New("nil receipt handler")

// ErrTooManyReceiptsMiniBlocks signals that there were too many receipts miniblocks created
var ErrTooManyReceiptsMiniBlocks = errors.New("too many receipts miniblocks")

// ErrReceiptsHashMissmatch signals that overall receipts has does not match
var ErrReceiptsHashMissmatch = errors.New("receipts hash missmatch")

// ErrMiniBlockNumMissMatch signals that number of miniblocks does not match
var ErrMiniBlockNumMissMatch = errors.New("num miniblocks does not match")

// ErrEpochStartDataDoesNotMatch signals that EpochStartData is not the same as the leader created
var ErrEpochStartDataDoesNotMatch = errors.New("epoch start data does not match")

// ErrNotEpochStartBlock signals that block is not of type epoch start
var ErrNotEpochStartBlock = errors.New("not epoch start block")

// ErrGettingShardDataFromEpochStartData signals that could not get shard data from previous epoch start block
var ErrGettingShardDataFromEpochStartData = errors.New("could not find shard data from previous epoch start metablock")

// ErrNilValidityAttester signals that a nil validity attester has been provided
var ErrNilValidityAttester = errors.New("nil validity attester")

// ErrNilHeaderHandler signals that a nil header handler has been provided
var ErrNilHeaderHandler = errors.New("nil header handler")

// ErrNilMiniBlocksProvider signals that a nil miniblocks data provider has been passed over
var ErrNilMiniBlocksProvider = errors.New("nil miniblocks provider")

// ErrNilWhiteListHandler signals that white list handler is nil
var ErrNilWhiteListHandler = errors.New("nil whitelist handler")

// ErrNilPreferredPeersHolder signals that preferred peers holder is nil
var ErrNilPreferredPeersHolder = errors.New("nil preferred peers holder")

// ErrNilInterceptedDataVerifier signals that intercepted data verifier is nil
var ErrNilInterceptedDataVerifier = errors.New("nil intercepted data verifier")

// ErrMiniBlocksInWrongOrder signals the miniblocks are in wrong order
var ErrMiniBlocksInWrongOrder = errors.New("miniblocks in wrong order, should have been only from me")

// ErrEmptyTopic signals that an empty topic has been provided
var ErrEmptyTopic = errors.New("empty topic")

// ErrInvalidArguments signals that invalid arguments were given to process built-in function
var ErrInvalidArguments = errors.New("invalid arguments to process built-in function")

// ErrNilBuiltInFunction signals that built-in function is nil
var ErrNilBuiltInFunction = errors.New("built in function is nil")

// ErrRewardMiniBlockNotFromMeta signals that miniblock has a different sender shard than meta
var ErrRewardMiniBlockNotFromMeta = errors.New("rewards miniblocks should come only from meta")

// ErrValidatorInfoMiniBlockNotFromMeta signals that miniblock has a different sender shard than meta
var ErrValidatorInfoMiniBlockNotFromMeta = errors.New("validatorInfo miniblocks should come only from meta")

// ErrAccumulatedFeesDoNotMatch signals that accumulated fees do not match
var ErrAccumulatedFeesDoNotMatch = errors.New("accumulated fees do not match")

// ErrDeveloperFeesDoNotMatch signals that developer fees do not match
var ErrDeveloperFeesDoNotMatch = errors.New("developer fees do not match")

// ErrAccumulatedFeesInEpochDoNotMatch signals that accumulated fees in epoch do not match
var ErrAccumulatedFeesInEpochDoNotMatch = errors.New("accumulated fees in epoch do not match")

// ErrDevFeesInEpochDoNotMatch signals that developer fees in epoch do not match
var ErrDevFeesInEpochDoNotMatch = errors.New("developer fees in epoch do not match")

// ErrShardInfoOnEpochStartBlock signals that an epoch-start block contains shard info entries which should not be present
var ErrShardInfoOnEpochStartBlock = errors.New("epoch-start block should not contain shard info entries")

// ErrMiniBlockNotExecuted signals that a mini block was not executed locally
var ErrMiniBlockNotExecuted = errors.New("mini block not executed")

// ErrProcessedMiniBlockNotInLeadingPrefix signals that a processed mini block was found outside the leading scheduled-executed prefix
var ErrProcessedMiniBlockNotInLeadingPrefix = errors.New("processed mini block found outside the leading scheduled-executed prefix")

// ErrNilRewardsHandler signals that rewards handler is nil
var ErrNilRewardsHandler = errors.New("rewards handler is nil")

// ErrNilEpochEconomics signals that nil end of epoch economics was provided
var ErrNilEpochEconomics = errors.New("nil epoch economics")

// ErrNilEpochStartDataCreator signals that nil epoch start data creator was provided
var ErrNilEpochStartDataCreator = errors.New("nil epoch start data creator")

// ErrNilRewardsCreator signals that nil epoch start rewards creator was provided
var ErrNilRewardsCreator = errors.New("nil epoch start rewards creator")

// ErrNilEpochStartValidatorInfoCreator signals that nil epoch start validator info creator was provided
var ErrNilEpochStartValidatorInfoCreator = errors.New("nil epoch start validator info creator")

// ErrInvalidGenesisTotalSupply signals that invalid genesis total supply was provided
var ErrInvalidGenesisTotalSupply = errors.New("invalid genesis total supply")

// ErrDuplicateThreshold signals that two thresholds are the same
var ErrDuplicateThreshold = errors.New("two thresholds are the same")

// ErrNoChancesForMaxThreshold signals that the max threshold has no chance defined
var ErrNoChancesForMaxThreshold = errors.New("max threshold has no chances")

// ErrNoChancesProvided signals that there were no chances provided
var ErrNoChancesProvided = errors.New("no chances are provided")

// ErrNilMinChanceIfZero signals that there was no min chance provided if a chance is still needed
var ErrNilMinChanceIfZero = errors.New("no min chance ")

// ErrInvalidShardCacherIdentifier signals an invalid identifier
var ErrInvalidShardCacherIdentifier = errors.New("invalid identifier for shard cacher")

// ErrMaxBlockSizeReached signals that max block size has been reached
var ErrMaxBlockSizeReached = errors.New("max block size has been reached")

// ErrBlockBodyHashMismatch signals that block body hashes does not match
var ErrBlockBodyHashMismatch = errors.New("block bodies does not match")

// ErrInvalidMiniBlockType signals that an invalid miniblock type has been provided
var ErrInvalidMiniBlockType = errors.New("invalid miniblock type")

// ErrInvalidBody signals that an invalid body has been provided
var ErrInvalidBody = errors.New("invalid body")

// ErrNilBlockSizeComputationHandler signals that a nil block size computation handler has been provided
var ErrNilBlockSizeComputationHandler = errors.New("nil block size computation handler")

// ErrNilValidatorStatistics signals that a nil validator statistics has been provided
var ErrNilValidatorStatistics = errors.New("nil validator statistics")

// ErrAccountNotFound signals that the account was not found for the provided address
var ErrAccountNotFound = errors.New("account not found")

// ErrMaxRatingZero signals that maxrating with a value of zero has been provided
var ErrMaxRatingZero = errors.New("max rating is zero")

// ErrNilValidatorInfos signals that a nil validator infos has been provided
var ErrNilValidatorInfos = errors.New("nil validator infos")

// ErrNilBlockSizeThrottler signals that block size throttler si nil
var ErrNilBlockSizeThrottler = errors.New("block size throttler is nil")

// ErrNilHistoryRepository signals that history processor is nil
var ErrNilHistoryRepository = errors.New("history repository is nil")

// ErrInvalidMetaTransaction signals that meta transaction is invalid
var ErrInvalidMetaTransaction = errors.New("meta transaction is invalid")

// ErrLogNotFound is the error returned when a transaction has no logs
var ErrLogNotFound = errors.New("no logs for queried transaction")

// ErrNilTxLogsProcessor is the error returned when a transaction has no logs
var ErrNilTxLogsProcessor = errors.New("nil transaction logs processor")

// ErrIncreaseStepLowerThanOne signals that an increase step lower than one has been provided
var ErrIncreaseStepLowerThanOne = errors.New("increase step is lower than one")

// ErrNilVmInput signals that provided vm input is nil
var ErrNilVmInput = errors.New("nil vm input")

// ErrNilDnsAddresses signals that nil dns addresses map was provided
var ErrNilDnsAddresses = errors.New("nil dns addresses map")

// ErrNilProtocolSustainabilityAddress signals that a nil protocol sustainability address was provided
var ErrNilProtocolSustainabilityAddress = errors.New("nil protocol sustainability address")

// ErrNilEcosystemGrowthAddress signals that a nil ecosystem growth address was provided
var ErrNilEcosystemGrowthAddress = errors.New("nil ecosystem growth address")

// ErrNilGrowthDividendAddress signals that a nil growth dividend address was provided
var ErrNilGrowthDividendAddress = errors.New("nil growth dividend address")

// ErrUserNameDoesNotMatch signals that username does not match
var ErrUserNameDoesNotMatch = errors.New("user name does not match")

// ErrUserNameDoesNotMatchInCrossShardTx signals that username does not match in case of cross shard tx
var ErrUserNameDoesNotMatchInCrossShardTx = errors.New("mismatch between receiver username and address")

// ErrNilBalanceComputationHandler signals that a nil balance computation handler has been provided
var ErrNilBalanceComputationHandler = errors.New("nil balance computation handler")

// ErrNilRatingsInfoHandler signals that nil ratings info handler has been provided
var ErrNilRatingsInfoHandler = errors.New("nil ratings info handler")

// ErrNilDebugger signals that a nil debug handler has been provided
var ErrNilDebugger = errors.New("nil debug handler")

// ErrEmptyFloodPreventerList signals that an empty flood preventer list has been provided
var ErrEmptyFloodPreventerList = errors.New("empty flood preventer provided")

// ErrNilTopicFloodPreventer signals that a nil topic flood preventer has been provided
var ErrNilTopicFloodPreventer = errors.New("nil topic flood preventer")

// ErrOriginatorIsBlacklisted signals that a message originator is blacklisted on the current node
var ErrOriginatorIsBlacklisted = errors.New("originator is blacklisted")

// ErrShardIsStuck signals that a shard is stuck
var ErrShardIsStuck = errors.New("shard is stuck")

// ErrRelayedTxBeneficiaryDoesNotMatchReceiver signals that an invalid address was provided in the relayed tx
var ErrRelayedTxBeneficiaryDoesNotMatchReceiver = errors.New("invalid address in relayed tx")

// ErrRecursiveRelayedTxIsNotAllowed signals that recursive relayed tx is not allowed
var ErrRecursiveRelayedTxIsNotAllowed = errors.New("recursive relayed tx is not allowed")

// ErrRelayedTxValueHigherThenUserTxValue signals that relayed tx value is higher than user tx value
var ErrRelayedTxValueHigherThenUserTxValue = errors.New("relayed tx value is higher than user tx value")

// ErrNilInterceptorContainer signals that nil interceptor container has been provided
var ErrNilInterceptorContainer = errors.New("nil interceptor container")

// ErrInvalidTransactionVersion signals  that an invalid transaction version has been provided
var ErrInvalidTransactionVersion = errors.New("invalid transaction version")

// ErrTxValueTooBig signals that transaction value is too big
var ErrTxValueTooBig = errors.New("tx value is too big")

// ErrInvalidUserNameLength signals that provided username length is invalid
var ErrInvalidUserNameLength = errors.New("invalid user name length")

// ErrTxValueOutOfBounds signals that transaction value is out of bounds
var ErrTxValueOutOfBounds = errors.New("tx value is out of bounds")

// ErrNilBlackListedPkCache signals that a nil black listed public key cache has been provided
var ErrNilBlackListedPkCache = errors.New("nil black listed public key cache")

// ErrInvalidDecayCoefficient signals that the provided decay coefficient is invalid
var ErrInvalidDecayCoefficient = errors.New("decay coefficient is invalid")

// ErrInvalidDecayIntervalInSeconds signals that an invalid interval in seconds was provided
var ErrInvalidDecayIntervalInSeconds = errors.New("invalid decay interval in seconds")

// ErrInvalidMinScore signals that an invalid minimum score was provided
var ErrInvalidMinScore = errors.New("invalid minimum score")

// ErrInvalidMaxScore signals that an invalid maximum score was provided
var ErrInvalidMaxScore = errors.New("invalid maximum score")

// ErrInvalidUnitValue signals that an invalid unit value was provided
var ErrInvalidUnitValue = errors.New("invalid unit value")

// ErrInvalidBadPeerThreshold signals that an invalid bad peer threshold has been provided
var ErrInvalidBadPeerThreshold = errors.New("invalid bad peer threshold")

// ErrNilPeerValidatorMapper signals that nil peer validator mapper has been provided
var ErrNilPeerValidatorMapper = errors.New("nil peer validator mapper")

// ErrOnlyValidatorsCanUseThisTopic signals that topic can be used by validator only
var ErrOnlyValidatorsCanUseThisTopic = errors.New("only validators can use this topic")

// ErrTransactionIsNotWhitelisted signals that a transaction is not whitelisted
var ErrTransactionIsNotWhitelisted = errors.New("transaction is not whitelisted")

// ErrTrieNodeIsNotWhitelisted signals that a trie node is not whitelisted
var ErrTrieNodeIsNotWhitelisted = errors.New("trie node is not whitelisted")

// ErrInterceptedDataNotForCurrentShard signals that intercepted data is not for current shard
var ErrInterceptedDataNotForCurrentShard = errors.New("intercepted data not for current shard")

// ErrAccountNotPayable will be sent when trying to send money to a non-payable account
var ErrAccountNotPayable = errors.New("sending value to non payable contract")

// ErrNilOutportHandler signals that outport is nil
var ErrNilOutportHandler = errors.New("outport handler is nil")

// ErrSmartContractDeploymentIsDisabled signals that smart contract deployment was disabled
var ErrSmartContractDeploymentIsDisabled = errors.New("smart Contract deployment is disabled")

// ErrUpgradeNotAllowed signals that upgrade is not allowed
var ErrUpgradeNotAllowed = errors.New("upgrade is allowed only for owner")

// ErrBuiltInFunctionsAreDisabled signals that built-in functions are disabled
var ErrBuiltInFunctionsAreDisabled = errors.New("built in functions are disabled")

// ErrRelayedTxDisabled signals that relayed tx are disabled
var ErrRelayedTxDisabled = errors.New("relayed tx is disabled")

// ErrRelayedTxV2Disabled signals that the v2 version of relayed tx is disabled
var ErrRelayedTxV2Disabled = errors.New("relayed tx v2 is disabled")

// ErrRelayedTxV2ZeroVal signals that the v2 version of relayed tx should be created with 0 as value
var ErrRelayedTxV2ZeroVal = errors.New("relayed tx v2 value should be 0")

// ErrEmptyConsensusGroup is raised when an operation is attempted with an empty consensus group
var ErrEmptyConsensusGroup = errors.New("consensusGroup is empty")

// ErrRelayedTxGasLimitMissmatch signals that relayed tx gas limit is higher than user tx gas limit
var ErrRelayedTxGasLimitMissmatch = errors.New("relayed tx gas limit higher then user tx gas limit")

// ErrRelayedGasPriceMissmatch signals that relayed gas price is not equal with user tx
var ErrRelayedGasPriceMissmatch = errors.New("relayed gas price missmatch")

// ErrNilUserAccount signals that nil user account was provided
var ErrNilUserAccount = errors.New("nil user account")

// ErrNilEpochStartSystemSCProcessor signals that nil epoch start system sc processor was provided
var ErrNilEpochStartSystemSCProcessor = errors.New("nil epoch start system sc processor")

// ErrEmptyPeerID signals that an empty peer ID has been provided
var ErrEmptyPeerID = errors.New("empty peer ID")

// ErrNilFallbackHeaderValidator signals that a nil fallback header validator has been provided
var ErrNilFallbackHeaderValidator = errors.New("nil fallback header validator")

// ErrTransactionSignedWithHashIsNotEnabled signals that a transaction signed with hash is not enabled
var ErrTransactionSignedWithHashIsNotEnabled = errors.New("transaction signed with hash is not enabled")

// ErrNilTransactionVersionChecker signals that provided transaction version checker is nil
var ErrNilTransactionVersionChecker = errors.New("nil transaction version checker")

// ErrInvalidRewardsTopUpGradientPoint signals that the top-up gradient point is invalid
var ErrInvalidRewardsTopUpGradientPoint = errors.New("rewards top up gradient point is invalid")

// ErrInvalidVMInputGasComputation signals that invalid vm input gas computation was provided
var ErrInvalidVMInputGasComputation = errors.New("invalid vm input gas computation")

// ErrMoreGasConsumedThanProvided signals that VM used more gas than provided
var ErrMoreGasConsumedThanProvided = errors.New("more gas used than provided")

// ErrInvalidGasModifier signals that provided gas modifier is invalid
var ErrInvalidGasModifier = errors.New("invalid gas modifier")

// ErrMoreGasThanGasLimitPerBlock signals that more gas was provided than gas limit per block
var ErrMoreGasThanGasLimitPerBlock = errors.New("more gas was provided than gas limit per block")

// ErrMoreGasThanGasLimitPerMiniBlockForSafeCrossShard signals that more gas was provided than gas limit per mini block for safe cross shard
var ErrMoreGasThanGasLimitPerMiniBlockForSafeCrossShard = errors.New("more gas was provided than gas limit per mini block for safe cross shard")

// ErrNotEnoughGasInUserTx signals that not enough gas was provided in user tx
var ErrNotEnoughGasInUserTx = errors.New("not enough gas provided in user tx")

// ErrNegativeBalanceDeltaOnCrossShardAccount signals that negative balance delta was given on cross shard account
var ErrNegativeBalanceDeltaOnCrossShardAccount = errors.New("negative balance delta on cross shard account")

// ErrNilOrEmptyList signals that a nil or empty list was provided
var ErrNilOrEmptyList = errors.New("nil or empty provided list")

// ErrNilScQueryElement signals that a nil sc query service element was provided
var ErrNilScQueryElement = errors.New("nil SC query service element")

// ErrMaxAccumulatedFeesExceeded signals that max accumulated fees has been exceeded
var ErrMaxAccumulatedFeesExceeded = errors.New("max accumulated fees has been exceeded")

// ErrMaxDeveloperFeesExceeded signals that max developer fees has been exceeded
var ErrMaxDeveloperFeesExceeded = errors.New("max developer fees has been exceeded")

// ErrInvalidEpochStartMetaBlockConsensusPercentage signals that a small epoch start meta block consensus percentage has been provided
var ErrInvalidEpochStartMetaBlockConsensusPercentage = errors.New("invalid epoch start meta block consensus percentage")

// ErrNilNumConnectedPeersProvider signals that a nil number of connected peers provider has been provided
var ErrNilNumConnectedPeersProvider = errors.New("nil number of connected peers provider")

// ErrNilLocker signals that a nil locker was provided
var ErrNilLocker = errors.New("nil locker")

// ErrNilAllowExternalQueriesChan signals that a nil channel for signaling the allowance of external queries provided is nil
var ErrNilAllowExternalQueriesChan = errors.New("nil channel for signaling the allowance of external queries")

// ErrQueriesNotAllowedYet signals that the node is not ready yet to process VM Queries
var ErrQueriesNotAllowedYet = errors.New("node is not ready yet to process VM Queries")

// ErrNilChunksProcessor signals that a nil chunks processor has been provided
var ErrNilChunksProcessor = errors.New("nil chunks processor")

// ErrIncompatibleReference signals that an incompatible reference was provided when processing a batch
var ErrIncompatibleReference = errors.New("incompatible reference when processing batch")

// ErrProcessClosed signals that an incomplete processing occurred due to the early process closing
var ErrProcessClosed = errors.New("incomplete processing: process is closing")

// ErrNilAccountsDBSyncer signals that a nil accounts db syncer has been provided
var ErrNilAccountsDBSyncer = errors.New("nil accounts DB syncer")

// ErrNilCurrentNetworkEpochProvider signals that a nil CurrentNetworkEpochProvider handler has been provided
var ErrNilCurrentNetworkEpochProvider = errors.New("nil current network epoch provider")

// ErrNilESDTTransferParser signals that a nil ESDT transfer parser has been provided
var ErrNilESDTTransferParser = errors.New("nil esdt transfer parser")

// ErrResultingSCRIsTooBig signals that resulting smart contract result is too big
var ErrResultingSCRIsTooBig = errors.New("resulting SCR is too big")

// ErrNotAllowedToWriteUnderProtectedKey signals that writing under protected key is not allowed
var ErrNotAllowedToWriteUnderProtectedKey = errors.New("not allowed to write under protected key")

// ErrNilNFTStorageHandler signals that nil NFT storage handler has been provided
var ErrNilNFTStorageHandler = errors.New("nil NFT storage handler")

// ErrNilBootstrapper signals that a nil bootstraper has been provided
var ErrNilBootstrapper = errors.New("nil bootstrapper")

// ErrNodeIsNotSynced signals that the VM query cannot be executed because the node is not synced and the request required this
var ErrNodeIsNotSynced = errors.New("node is not synced")

// ErrStateChangedWhileExecutingVmQuery signals that the state has been changed while executing a vm query and the request required not to
var ErrStateChangedWhileExecutingVmQuery = errors.New("state changed while executing vm query")

// ErrNilEnableRoundsHandler signals a nil enable rounds handler has been provided
var ErrNilEnableRoundsHandler = errors.New("nil enable rounds handler has been provided")

// ErrNilScheduledTxsExecutionHandler signals that scheduled txs execution handler is nil
var ErrNilScheduledTxsExecutionHandler = errors.New("nil scheduled txs execution handler")

// ErrNilVersionedHeaderFactory signals that the versioned header factory is nil
var ErrNilVersionedHeaderFactory = errors.New("nil versioned header factory")

// ErrNilIntermediateProcessor signals that intermediate processors is nil
var ErrNilIntermediateProcessor = errors.New("intermediate processor is nil")

// ErrNilSyncTimer signals that the sync timer is nil
var ErrNilSyncTimer = errors.New("sync timer is nil")

// ErrNilIsShardStuckHandler signals a nil shard stuck handler
var ErrNilIsShardStuckHandler = errors.New("nil handler for checking stuck shard")

// ErrNilIsMaxBlockSizeReachedHandler signals a nil max block size reached handler
var ErrNilIsMaxBlockSizeReachedHandler = errors.New("nil handler for max block size reached")

// ErrNilTxMaxTotalCostHandler signals a nil transaction max total cost
var ErrNilTxMaxTotalCostHandler = errors.New("nil transaction max total cost")

// ErrScheduledRootHashDoesNotMatch signals that scheduled root hash does not match
var ErrScheduledRootHashDoesNotMatch = errors.New("scheduled root hash does not match")

// ErrScheduledGasAndFeesDoesNotMatch signals that scheduled gas and fees do not match
var ErrScheduledGasAndFeesDoesNotMatch = errors.New("scheduled gas and fees do not match")

// ErrNilAdditionalData signals that additional data is nil
var ErrNilAdditionalData = errors.New("nil additional data")

// ErrNumOfMiniBlocksAndMiniBlocksHeadersMismatch signals that number of mini blocks and mini blocks headers does not match
var ErrNumOfMiniBlocksAndMiniBlocksHeadersMismatch = errors.New("num of mini blocks and mini blocks headers does not match")

// ErrNilDoubleTransactionsDetector signals that a nil double transactions detector has been provided
var ErrNilDoubleTransactionsDetector = errors.New("nil double transactions detector")

// ErrNoTxToProcess signals that no transaction were sent for processing
var ErrNoTxToProcess = errors.New("no transaction to process")

// ErrInvalidPeerSubType signals that an invalid peer subtype was provided
var ErrInvalidPeerSubType = errors.New("invalid peer subtype")

// ErrNilSignaturesHandler signals that a nil signatures handler was provided
var ErrNilSignaturesHandler = errors.New("nil signatures handler")

// ErrMessageExpired signals that a received message is expired
var ErrMessageExpired = errors.New("message expired")

// ErrInvalidExpiryTimespan signals that an invalid expiry timespan was provided
var ErrInvalidExpiryTimespan = errors.New("invalid expiry timespan")

// ErrNilPeerSignatureHandler signals that a nil peer signature handler was provided
var ErrNilPeerSignatureHandler = errors.New("nil peer signature handler")

// ErrNilInterceptedDataVerifierFactory signals that a nil intercepted data verifier factory was provided
var ErrNilInterceptedDataVerifierFactory = errors.New("nil intercepted data verifier factory")

// ErrNilPeerAuthenticationCacher signals that a nil peer authentication cacher was provided
var ErrNilPeerAuthenticationCacher = errors.New("nil peer authentication cacher")

// ErrNilHeartbeatCacher signals that a nil heartbeat cacher was provided
var ErrNilHeartbeatCacher = errors.New("nil heartbeat cacher")

// ErrInvalidProcessWaitTime signals that an invalid process wait time was provided
var ErrInvalidProcessWaitTime = errors.New("invalid process wait time")

// ErrMetaHeaderEpochOutOfRange signals that the given header is out of accepted range
var ErrMetaHeaderEpochOutOfRange = errors.New("epoch out of range for meta block header")

// ErrNilHardforkTrigger signals that a nil hardfork trigger has been provided
var ErrNilHardforkTrigger = errors.New("nil hardfork trigger")

// ErrMissingMiniBlockHeader signals that mini block header is missing
var ErrMissingMiniBlockHeader = errors.New("missing mini block header")

// ErrMissingMiniBlock signals that mini block is missing
var ErrMissingMiniBlock = errors.New("missing mini block")

// ErrIndexIsOutOfBound signals that the given index is out of bound
var ErrIndexIsOutOfBound = errors.New("index is out of bound")

// ErrIndexDoesNotMatchWithPartialExecutedMiniBlock signals that the given index does not match with a partial executed mini block
var ErrIndexDoesNotMatchWithPartialExecutedMiniBlock = errors.New("index does not match with a partial executed mini block")

// ErrIndexDoesNotMatchWithFullyExecutedMiniBlock signals that the given index does not match with a fully executed mini block
var ErrIndexDoesNotMatchWithFullyExecutedMiniBlock = errors.New("index does not match with a fully executed mini block")

// ErrIndexOfFirstTxProcessedMismatch signals that the index of first tx processed from the header does not match the local processed mini blocks tracker
var ErrIndexOfFirstTxProcessedMismatch = errors.New("index of first tx processed does not match the local processed mini blocks tracker")

// ErrInvalidMiniBlockProcessingType signals that an invalid miniblock processing type has been provided
var ErrInvalidMiniBlockProcessingType = errors.New("invalid miniblock processing type")

// ErrInvalidMiniBlockProcessingTypeForType signals an invalid miniblock processing type for the given miniblock type
var ErrInvalidMiniBlockProcessingTypeForType = errors.New("invalid miniblock processing type for miniblock type")

// ErrProcessingTypeBodyHeaderMismatch signals a processing type mismatch between the miniblock body and its header
var ErrProcessingTypeBodyHeaderMismatch = errors.New("processing type mismatch between miniblock body and miniblock header")

// ErrInvalidConstructionState signals an invalid construction state for the given processing type and shard role
var ErrInvalidConstructionState = errors.New("invalid construction state for the given processing type and shard role")

// ErrInvalidMiniBlockShardRole signals an invalid miniblock shard role for the given processing type
var ErrInvalidMiniBlockShardRole = errors.New("invalid miniblock shard role for the given processing type")

// ErrNilProcessedMiniBlocksTracker signals that a nil processed mini blocks tracker has been provided
var ErrNilProcessedMiniBlocksTracker = errors.New("nil processed mini blocks tracker")

// ErrNilReceiptsRepository signals that a nil receipts repository has been provided
var ErrNilReceiptsRepository = errors.New("nil receipts repository")

// ErrNilBlockProcessingCutoffHandler signals that a nil block processing cutoff handler has been provided
var ErrNilBlockProcessingCutoffHandler = errors.New("nil block processing cutoff handler")

// ErrNilESDTGlobalSettingsHandler signals that nil global settings handler was provided
var ErrNilESDTGlobalSettingsHandler = errors.New("nil esdt global settings handler")

// ErrNilEnableEpochsHandler signals that a nil enable epochs handler has been provided
var ErrNilEnableEpochsHandler = errors.New("nil enable epochs handler")

// ErrNilWatchdog signals that a nil watchdog has been provided
var ErrNilWatchdog = errors.New("nil watchdog")

// ErrNilEpochChangeGracePeriodHandler signals that a nil epoch change grace period handler has been provided
var ErrNilEpochChangeGracePeriodHandler = errors.New("nil epoch change grace period handler")

// ErrNilProcessConfigsHandler signals that a nil process configs by epoch handler has been provided
var ErrNilProcessConfigsHandler = errors.New("nil process configs by epoch handler")

// ErrNilAntifloodConfigsHandler signals that a nil antiflood configs handler has been provided
var ErrNilAntifloodConfigsHandler = errors.New("nil antiflood configs handler")

// ErrNilMultiSignerContainer signals that the given multisigner container is nil
var ErrNilMultiSignerContainer = errors.New("nil multiSigner container")

// ErrNilCrawlerAllowedAddress signals that no crawler allowed address was found
var ErrNilCrawlerAllowedAddress = errors.New("nil crawler allowed address")

// ErrNilPayloadValidator signals that a nil payload validator was provided
var ErrNilPayloadValidator = errors.New("nil payload validator")

// ErrNilValidatorInfoPool signals that a nil validator info pool has been provided
var ErrNilValidatorInfoPool = errors.New("nil validator info pool")

// ErrPropertyTooLong signals that a heartbeat property was too long
var ErrPropertyTooLong = errors.New("property too long")

// ErrPropertyTooShort signals that a heartbeat property was too short
var ErrPropertyTooShort = errors.New("property too short")

// ErrNilProcessDebugger signals that a nil process debugger was provided
var ErrNilProcessDebugger = errors.New("nil process debugger")

// ErrAsyncCallsDisabled signals that async calls are disabled
var ErrAsyncCallsDisabled = errors.New("async calls disabled")

// ErrNilVMContainer defines the error when trying to use a nil vm container
var ErrNilVMContainer = errors.New("nil ErrNilVMContainer")

// ErrMaxCallsReached signals that the allowed max number of calls was reached
var ErrMaxCallsReached = errors.New("max calls reached")

// ErrNilTxExecutionOrderHandler signals that a nil transaction execution order handler was provided
var ErrNilTxExecutionOrderHandler = errors.New("nil transaction execution order handler")

// ErrNilBlockDataRequester signals that a nil processor requester was provided
var ErrNilBlockDataRequester = errors.New("nil block data requester")

// ErrWrongTransactionType signals that transaction is invalid
var ErrWrongTransactionType = errors.New("invalid transaction type")

// ErrNilGuardianChecker signals that a nil guardian checker was provided
var ErrNilGuardianChecker = errors.New("nil guardian checker")

// ErrAccountHasNoGuardianSet signals that the account has no guardians set
var ErrAccountHasNoGuardianSet = errors.New("account has no guardian set")

// ErrAccountHasNoActiveGuardian signals that the account has no active guardian
var ErrAccountHasNoActiveGuardian = errors.New("account has no active guardian")

// ErrAccountHasNoPendingGuardian signals that the account has no pending guardian
var ErrAccountHasNoPendingGuardian = errors.New("account has no pending guardian")

// ErrNilGuardedAccountHandler signals that a nil guarded account handler was provided
var ErrNilGuardedAccountHandler = errors.New("nil guarded account handler")

// ErrTransactionNotExecutable signals that a transaction is not executable and gas will not be consumed
var ErrTransactionNotExecutable = errors.New("transaction is not executable and gas will not be consumed")

// ErrTransactionAndAccountGuardianMismatch signals a mismatch between the guardian on the account and the one on the transaction
var ErrTransactionAndAccountGuardianMismatch = errors.New("mismatch between transaction guardian and configured account guardian")

// ErrInvalidSetGuardianEpochsDelay signals an invalid configuration for the epochs delay
var ErrInvalidSetGuardianEpochsDelay = errors.New("incorrect setting for set guardian epochs delay")

// ErrCannotReplaceGuardedAccountPendingGuardian signals that a pending guardian on a guarded account cannot be replaced
var ErrCannotReplaceGuardedAccountPendingGuardian = errors.New("cannot replace pending guardian on guarded account")

// ErrNilGuardianServiceUID signals that a nil guardian service identifier was provided
var ErrNilGuardianServiceUID = errors.New("nil guardian service unique identifier")

// ErrGasPriceTooHigh signals a too high gas price
var ErrGasPriceTooHigh = errors.New("gas price is too high for the transaction")

// ErrGuardedTransactionNotExpected signals that a guarded transaction was received for processing but the account is not guarded
var ErrGuardedTransactionNotExpected = errors.New("guarded transaction not expected")

// ErrBuiltinFunctionMismatch signals that a builtin function mismatch was detected
var ErrBuiltinFunctionMismatch = errors.New("builtin function mismatch")

// ErrBuiltinFunctionNotExecutable signals that a builtin function is not executable
var ErrBuiltinFunctionNotExecutable = errors.New("builtin function not executable")

// ErrNilManagedPeersHolder signals that a nil managed peers holder has been provided
var ErrNilManagedPeersHolder = errors.New("nil managed peers holder")

// ErrNilStorageService signals that a nil storage service has been provided
var ErrNilStorageService = errors.New("nil storage service")

// ErrNilPubKeysHandler signals that a nil public keys handler has been provided
var ErrNilPubKeysHandler = errors.New("nil public keys handler")

// ErrInvalidAsyncArguments signals that invalid arguments were given for async/callBack processing
var ErrInvalidAsyncArguments = errors.New("invalid arguments to process async/callback function")

// ErrNilSentSignatureTracker defines the error for setting a nil SentSignatureTracker
var ErrNilSentSignatureTracker = errors.New("nil sent signature tracker")

// ErrNilStateAccessesCollector signals that a nil state access collector has been given
var ErrNilStateAccessesCollector = errors.New("nil state accesses collector")

// ErrTransferAndExecuteByUserAddressesAreNil signals that transfer and execute by user addresses are nil
var ErrTransferAndExecuteByUserAddressesAreNil = errors.New("transfer and execute by user addresses are nil")

// ErrRelayedTxV3Disabled signals that relayed tx v3 are disabled
var ErrRelayedTxV3Disabled = errors.New("relayed tx v3 are disabled")

// ErrMissingConfigurationForEpochZero signals that the provided configuration doesn't include anything for epoch 0
var ErrMissingConfigurationForEpochZero = errors.New("missing configuration for epoch 0")

// ErrEmptyChainParametersConfiguration signals that an empty chain parameters configuration has been provided
var ErrEmptyChainParametersConfiguration = errors.New("empty chain parameters configuration")

// ErrNoMatchingConfigForProvidedEpoch signals that there is no matching configuration for the provided epoch
var ErrNoMatchingConfigForProvidedEpoch = errors.New("no matching configuration")

// ErrGuardedRelayerNotAllowed signals that the provided relayer is guarded
var ErrGuardedRelayerNotAllowed = errors.New("guarded relayer not allowed")

// ErrRelayedByGuardianNotAllowed signals that the provided guardian is also the relayer
var ErrRelayedByGuardianNotAllowed = errors.New("relayed by guardian not allowed")

// ErrInvalidRelayedTxV3 signals that an invalid relayed tx v3 has been provided
var ErrInvalidRelayedTxV3 = errors.New("invalid relayed transaction")

// ErrProtocolSustainabilityAddressInMetachain signals that protocol sustainability address is in metachain which is not allowed
var ErrProtocolSustainabilityAddressInMetachain = errors.New("protocol sustainability address in metachain")

// ErrNilHeaderProof signals that a nil header proof has been provided
var ErrNilHeaderProof = errors.New("nil header proof")

// ErrNilInterceptedDataCache signals that a nil cacher was provided for intercepted data verifier
var ErrNilInterceptedDataCache = errors.New("nil cache for intercepted data")

// ErrNilDirectSentCache signals that a nil cacher was provided for direct-sent data
var ErrNilDirectSentCache = errors.New("nil cache for direct sent")

// ErrFlagNotActive signals that a flag is not active
var ErrFlagNotActive = errors.New("flag not active")

// ErrInvalidInterceptedData signals that an invalid data has been intercepted
var ErrInvalidInterceptedData = errors.New("invalid intercepted data")

// ErrMissingHeaderProof signals that the proof for the header is missing
var ErrMissingHeaderProof = errors.New("missing header proof")

// ErrInvalidHeader signals that an invalid header has been provided
var ErrInvalidHeader = errors.New("invalid header")

// ErrUnexpectedHeaderProof signals that a header proof has been provided unexpectedly
var ErrUnexpectedHeaderProof = errors.New("unexpected header proof")

// ErrEpochMismatch signals that the epoch do not match
var ErrEpochMismatch = errors.New("epoch mismatch")

// ErrInvalidRatingsConfig signals that an invalid ratings config has been provided
var ErrInvalidRatingsConfig = errors.New("invalid ratings config")

// ErrNilKeyRWMutexHandler signals that a nil KeyRWMutexHandler has been provided
var ErrNilKeyRWMutexHandler = errors.New("nil key rw mutex handler")

// ErrZeroDurationForEpoch signals that duration for epoch is zero
var ErrZeroDurationForEpoch = errors.New("zero duration for epoch")

// ErrInvalidChainParameters signals that invalid chain parameters has been provided
var ErrInvalidChainParameters = errors.New("invalid chain parameters")

// ErrDuplicatedHashInBlock signals that the same hash appears more than once where uniqueness is expected
var ErrDuplicatedHashInBlock = errors.New("duplicated hash in block")

// ErrMetaBlockHashesNotInCanonicalOrder signals that referenced metablocks are not strictly ordered by nonce
var ErrMetaBlockHashesNotInCanonicalOrder = errors.New("metablock hashes are not in canonical order")

// ErrTooManyMetaBlockHashes signals that a shard header references more metablocks than allowed
var ErrTooManyMetaBlockHashes = errors.New("too many metablock hashes")

// ErrDoubleTransactionsFound signals that double transactions found
var ErrDoubleTransactionsFound = errors.New("double transactions found")

// ErrDuplicatedTransactionInBlockBody signals that a transaction hash appears more than once in the block body
var ErrDuplicatedTransactionInBlockBody = errors.New("duplicated transaction in block body")

// ErrPeerAlreadyAuthenticated signals that a peer authentication message was received for a peer that already has an existing mapping
var ErrPeerAlreadyAuthenticated = errors.New("peer already authenticated")

// ErrBadSelectionGasBandwidthIncreasePercent signals a bad txcache config
var ErrBadSelectionGasBandwidthIncreasePercent = errors.New("bad selection gas bandwidth increase percent")

// ErrBadSelectionGasBandwidthIncreaseScheduledPercent signals a bad txcache config
var ErrBadSelectionGasBandwidthIncreaseScheduledPercent = errors.New("bad selection gas bandwidth increase scheduled percent")

// ErrBadTxCacheSelectionGasRequested signals a bad txcache config
var ErrBadTxCacheSelectionGasRequested = errors.New("bad tx cache selection gas requested")

// ErrBadTxCacheSelectionMaxNumTxs signals a bad txcache config
var ErrBadTxCacheSelectionMaxNumTxs = errors.New("bad tx cache selection max num txs")

// ErrBadTxCacheSelectionLoopDurationCheckInterval signals a bad txcache config
var ErrBadTxCacheSelectionLoopDurationCheckInterval = errors.New("bad selection loop duration check interval")

// ErrDuplicatedInterceptedDataNotAllowed signals that duplicated intercepted data is not allowed
var ErrDuplicatedInterceptedDataNotAllowed = errors.New("duplicated intercepted data not allowed")

// ErrNilTxsForBlockHandler signals that a nil transactions for block handler has been provided
var ErrNilTxsForBlockHandler = errors.New("nil txs for block handler")

// ErrNilHeadersForBlock signals that a nil headers for block has been provided
var ErrNilHeadersForBlock = errors.New("nil headers for block")

// ErrNilLastExecutionResultHandler signals that a nil last execution result handler has been provided
var ErrNilLastExecutionResultHandler = errors.New("nil last execution result handler")

// ErrNilExecutionResultHandler signals that a nil execution result handler has been provided
var ErrNilExecutionResultHandler = errors.New("nil execution result handler")

// ErrExecutionResultDoesNotMatch signals that the execution result does not match the expected one
var ErrExecutionResultDoesNotMatch = errors.New("execution result does not match")

// ErrExecutionResultsNumberMismatch signals that the number of execution results does not match the expected one
var ErrExecutionResultsNumberMismatch = errors.New("execution results number mismatch")

// ErrInvalidHash signals that an invalid hash has been provided
var ErrInvalidHash = errors.New("invalid hash")

// ErrExecutionResultsNonConsecutive signals that execution results are not consecutive
var ErrExecutionResultsNonConsecutive = errors.New("execution results non consecutive")

// ErrInvalidMaxNonceDifference signals that an invalid max nonce difference has been provided
var ErrInvalidMaxNonceDifference = errors.New("invalid max nonce difference")

// ErrNilBaseExecutionResult signals that a nil base execution result has been provided
var ErrNilBaseExecutionResult = errors.New("nil base execution result")

// ErrNilGasComputation signals that a nil gas computation has been provided
var ErrNilGasComputation = errors.New("nil gas computation")

// ErrNilExecutionResultsInclusionEstimator signals that a nil execution results inclusion estimator has been provided
var ErrNilExecutionResultsInclusionEstimator = errors.New("nil execution results inclusion estimator")

// ErrNilMiniBlocksSelectionSession signals that a nil miniblocks selection session has been provided
var ErrNilMiniBlocksSelectionSession = errors.New("nil miniblocks selection session")

// ErrNilExecutionResultsVerifier signals that a nil execution results verifier has been provided
var ErrNilExecutionResultsVerifier = errors.New("nil execution results verifier")

// ErrNilMissingDataResolver signals that a nil missing data resolver has been provided
var ErrNilMissingDataResolver = errors.New("nil missing data resolver")

// ErrWrongMiniBlockConstructionState signals that the mini block construction state is not as expected
var ErrWrongMiniBlockConstructionState = errors.New("wrong mini block construction state")

// ErrWrongMiniBlockProcessingType signals that the mini block processing type is not as expected
var ErrWrongMiniBlockProcessingType = errors.New("wrong mini block processing type")

// ErrMultipleSelfSenderMiniBlocks signals that a proposal body holds more than one self-sender mini block
var ErrMultipleSelfSenderMiniBlocks = errors.New("multiple self-sender mini blocks in proposal body")

// ErrSelfSenderMiniBlockNotLast signals that a proposal body holds an incoming mini block after the self-sender one
var ErrSelfSenderMiniBlockNotLast = errors.New("self-sender mini block is not the last in proposal body")

// ErrSelfSenderMiniBlockOnMeta signals that a meta proposal body holds a self-sender mini block
var ErrSelfSenderMiniBlockOnMeta = errors.New("self-sender mini block in meta proposal body")

// ErrInvalidSelfSenderMiniBlock signals that a self-sender proposal mini block has an invalid shape
var ErrInvalidSelfSenderMiniBlock = errors.New("invalid self-sender mini block in proposal body")

// ErrInvalidSelfSenderIndexes signals that a self-sender proposal mini block does not cover all its transactions
var ErrInvalidSelfSenderIndexes = errors.New("self-sender mini block indexes do not cover all transactions")

// ErrLeftoverScheduledMiniBlocksOnTransition signals that the legacy predecessor of the first Supernova block carries non-final mini blocks
var ErrLeftoverScheduledMiniBlocksOnTransition = errors.New("leftover scheduled mini blocks on supernova transition")

// ErrScheduledMiniBlockInSupernovaDrain signals that a block starts scheduled work during the Supernova drain window
var ErrScheduledMiniBlockInSupernovaDrain = errors.New("scheduled mini block in supernova drain window")

// ErrNewPartialMiniBlockInSupernovaDrain signals that a block starts partial execution during the Supernova drain window
var ErrNewPartialMiniBlockInSupernovaDrain = errors.New("new partial mini block in supernova drain window")

// ErrInvalidNumberOfExecutionResultsInHeader signals that the number of execution results in header is invalid
var ErrInvalidNumberOfExecutionResultsInHeader = errors.New("invalid number of execution results in header")

// ErrEpochStartInfoNotAvailable signals that epoch start info is not available
var ErrEpochStartInfoNotAvailable = errors.New("epoch start info not available")

// ErrDuplicatedTransaction signals that a duplicated transaction was found
var ErrDuplicatedTransaction = errors.New("duplicated transaction")

// ErrTransactionsMismatch signals that transactions do not match
var ErrTransactionsMismatch = errors.New("transactions mismatch")

// ErrGasUsedExceedsGasProvided signals that gas used exceeds gas provided
var ErrGasUsedExceedsGasProvided = errors.New("gas used exceeds gas provided")

// ErrInvalidBlockType signals that an invalid block type has been provided
var ErrInvalidBlockType = errors.New("invalid block type")

// ErrNilEpochStartData signals that nil epoch start data has been provided
var ErrNilEpochStartData = errors.New("nil epoch start data")

// ErrInconsistentShardHeadersAndHashes signals that shard headers are inconsistent with their hashes
var ErrInconsistentShardHeadersAndHashes = errors.New("inconsistent shard headers and hashes")

// ErrNilShardInfoCreator signals that a nil shard info creator has been provided
var ErrNilShardInfoCreator = errors.New("nil shard info creator")

// ErrEpochStartProposeBlockHasMiniBlocks signals that epoch start propose block has mini blocks
var ErrEpochStartProposeBlockHasMiniBlocks = errors.New("epoch start propose block has mini blocks")

// ErrEpochChangeProposedOutsideTriggerWindow signals that an epoch change was proposed outside the trigger window
var ErrEpochChangeProposedOutsideTriggerWindow = errors.New("epoch change proposed outside trigger window")

// ErrNonCanonicalExecutionResultIncluded signals that a non-canonical execution result has been included
var ErrNonCanonicalExecutionResultIncluded = errors.New("non-canonical execution result included")

// ErrNoReferencedHeader signals that no header was referenced
var ErrNoReferencedHeader = errors.New("no referenced header")

// ErrExecutionResultNotFound signals that the execution result was not found
var ErrExecutionResultNotFound = errors.New("execution result not found")

// ErrShardHeadersShouldNotBeNotarized signals that shard headers should not be notarized
var ErrShardHeadersShouldNotBeNotarized = errors.New("shard headers should not be notarized")

// ErrNilKeysHandler signals that a nil keys handler has been provided
var ErrNilKeysHandler = errors.New("nil keys handler")

// ErrNilNodeRedundancyHandler signals that a nil node redundancy handler has been provided
var ErrNilNodeRedundancyHandler = errors.New("nil node redundancy handler")

// ErrNilTxCache signals that a nil transaction cache has been provided
var ErrNilTxCache = errors.New("nil tx cache")

// ErrNilAOTSelector signals that a nil AOT selector has been provided
var ErrNilAOTSelector = errors.New("nil AOT selector")

// ErrNonceGapTooLarge signals that nonce gap between finalized and proposed shard headers is too large
var ErrNonceGapTooLarge = errors.New("nonce gap between finalized and proposed shard headers is too large")

// ErrInvalidLastExecutionResult signals that an invalid last execution result has been included
var ErrInvalidLastExecutionResult = errors.New("invalid last execution result")

// ErrInvalidProposedNonce signals that an invalid nonce has been proposed
var ErrInvalidProposedNonce = errors.New("invalid proposed nonce")

// ErrMissingCrossNotarizedHeader signals that there is a missing cross notarized header
var ErrMissingCrossNotarizedHeader = errors.New("missing cross notarized header")

// ErrInvalidShardInfo signals that an invalid shard info has been provided
var ErrInvalidShardInfo = errors.New("invalid shard info")

// ErrNilClosingNodeStartedFlag signals that the closing node started flag is nil
var ErrNilClosingNodeStartedFlag = errors.New("closing node started flag is nil")

// ErrOutgoingTxsDisabled signals that the outgoing transactions are disabled
var ErrOutgoingTxsDisabled = errors.New("outgoing transactions are disabled")

// ErrAccountAddressMismatch signals that the output account address is wrong
var ErrAccountAddressMismatch = errors.New("account address mismatch")

var ErrNilAccountAuthenticationEpoch = errors.New("nil account authentication epoch provider")

var ErrNilAccountAuthorizer = errors.New("nil account authorizer")
