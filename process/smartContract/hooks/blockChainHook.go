package hooks

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/big"
	"path"
	"reflect"
	"runtime/debug"
	"sync"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-core-go/data/esdt"
	"github.com/multiversx/mx-chain-core-go/data/typeConverters"
	"github.com/multiversx/mx-chain-core-go/hashing/keccak"
	"github.com/multiversx/mx-chain-core-go/marshal"
	logger "github.com/multiversx/mx-chain-logger-go"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/multiversx/mx-chain-vm-common-go/parsers"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/dataRetriever"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/factory/containers"
	"github.com/multiversx/mx-chain-go/process/smartContract/scrCommon"
	"github.com/multiversx/mx-chain-go/sharding"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/storage"
	"github.com/multiversx/mx-chain-go/storage/factory"
	"github.com/multiversx/mx-chain-go/storage/storageunit"
)

var _ process.BlockChainHookHandler = (*BlockChainHookImpl)(nil)

var log = logger.GetOrCreate("process/smartcontract/blockchainhook")

const defaultCompiledSCPath = "compiledSCStorage"
const executeDurationAlarmThreshold = time.Duration(50) * time.Millisecond
const maxTokenIdentifierLen = 32

// ArgBlockChainHook represents the arguments structure for the blockchain hook
type ArgBlockChainHook struct {
	Accounts                 state.AccountsAdapter
	PubkeyConv               core.PubkeyConverter
	StorageService           dataRetriever.StorageService
	DataPool                 dataRetriever.PoolsHolder
	BlockChain               data.ChainHandler
	ShardCoordinator         sharding.Coordinator
	Marshalizer              marshal.Marshalizer
	Uint64Converter          typeConverters.Uint64ByteSliceConverter
	BuiltInFunctions         vmcommon.BuiltInFunctionContainer
	NFTStorageHandler        vmcommon.SimpleESDTNFTStorageHandler
	GlobalSettingsHandler    vmcommon.ESDTGlobalSettingsHandler
	CompiledSCPool           storage.Cacher
	ConfigSCStorage          config.StorageConfig
	EnableEpochs             config.EnableEpochs
	EpochNotifier            vmcommon.EpochNotifier
	EnableEpochsHandler      common.EnableEpochsHandler
	WorkingDir               string
	NilCompiledSCStore       bool
	GasSchedule              core.GasScheduleNotifier
	Counter                  BlockChainHookCounter
	MissingTrieNodesNotifier common.MissingTrieNodesNotifier
	EpochStartTrigger        EpochStartTriggerHandler
	RoundHandler             RoundHandler
}

// BlockChainHookImpl is a wrapper over AccountsAdapter that satisfy vmcommon.BlockchainHook interface
type BlockChainHookImpl struct {
	accounts              state.AccountsAdapter
	pubkeyConv            core.PubkeyConverter
	storageService        dataRetriever.StorageService
	blockChain            data.ChainHandler
	shardCoordinator      sharding.Coordinator
	marshalizer           marshal.Marshalizer
	uint64Converter       typeConverters.Uint64ByteSliceConverter
	builtInFunctions      vmcommon.BuiltInFunctionContainer
	vmContainer           process.VirtualMachinesContainer
	nftStorageHandler     vmcommon.SimpleESDTNFTStorageHandler
	globalSettingsHandler vmcommon.ESDTGlobalSettingsHandler
	enableEpochsHandler   common.EnableEpochsHandler
	counter               BlockChainHookCounter
	epochStartTrigger     EpochStartTriggerHandler
	roundHandler          RoundHandler

	mutCurrentHdr sync.RWMutex
	currentHdr    data.HeaderHandler

	mutEpochStartHdr sync.RWMutex
	epochStartHdr    data.HeaderHandler

	compiledScPool    storage.Cacher
	mutCompiledSc     sync.RWMutex
	compiledScStorage storage.Storer
	configSCStorage   config.StorageConfig

	workingDir         string
	nilCompiledSCStore bool

	mapActivationEpochs map[uint32]struct{}

	mutGasLock               sync.RWMutex
	gasSchedule              core.GasScheduleNotifier
	missingTrieNodesNotifier common.MissingTrieNodesNotifier
}

// NewBlockChainHookImpl creates a new BlockChainHookImpl instance
func NewBlockChainHookImpl(
	args ArgBlockChainHook,
) (*BlockChainHookImpl, error) {
	err := checkForNil(args)
	if err != nil {
		return nil, err
	}

	blockChainHookImpl := &BlockChainHookImpl{
		accounts:                 args.Accounts,
		pubkeyConv:               args.PubkeyConv,
		storageService:           args.StorageService,
		blockChain:               args.BlockChain,
		shardCoordinator:         args.ShardCoordinator,
		marshalizer:              args.Marshalizer,
		uint64Converter:          args.Uint64Converter,
		builtInFunctions:         args.BuiltInFunctions,
		compiledScPool:           args.CompiledSCPool,
		configSCStorage:          args.ConfigSCStorage,
		workingDir:               args.WorkingDir,
		nilCompiledSCStore:       args.NilCompiledSCStore,
		nftStorageHandler:        args.NFTStorageHandler,
		globalSettingsHandler:    args.GlobalSettingsHandler,
		enableEpochsHandler:      args.EnableEpochsHandler,
		gasSchedule:              args.GasSchedule,
		counter:                  args.Counter,
		missingTrieNodesNotifier: args.MissingTrieNodesNotifier,
		epochStartTrigger:        args.EpochStartTrigger,
		roundHandler:             args.RoundHandler,
	}

	err = blockChainHookImpl.makeCompiledSCStorage()
	if err != nil {
		return nil, err
	}

	blockChainHookImpl.ClearCompiledCodes()
	blockChainHookImpl.currentHdr = &block.Header{}
	blockChainHookImpl.epochStartHdr = &block.Header{}
	blockChainHookImpl.mapActivationEpochs = createMapActivationEpochs(&args.EnableEpochs)
	blockChainHookImpl.vmContainer = containers.NewVirtualMachinesContainer()

	args.EpochNotifier.RegisterNotifyHandler(blockChainHookImpl)
	args.GasSchedule.RegisterNotifyHandler(blockChainHookImpl)

	return blockChainHookImpl, nil
}

func createMapActivationEpochs(enableEpochs *config.EnableEpochs) map[uint32]struct{} {
	mapActivationEpoch := make(map[uint32]struct{})

	reflectVal := reflect.ValueOf(enableEpochs).Elem()
	for i := 0; i < reflectVal.NumField(); i++ {
		f := reflectVal.Field(i)
		epoch, ok := f.Interface().(uint32)
		if !ok {
			continue
		}
		mapActivationEpoch[epoch] = struct{}{}
	}
	return mapActivationEpoch
}

func checkForNil(args ArgBlockChainHook) error {
	if check.IfNil(args.Accounts) {
		return process.ErrNilAccountsAdapter
	}
	if check.IfNil(args.PubkeyConv) {
		return process.ErrNilPubkeyConverter
	}
	if check.IfNil(args.StorageService) {
		return process.ErrNilStorage
	}
	if check.IfNil(args.BlockChain) {
		return process.ErrNilBlockChain
	}
	if check.IfNil(args.ShardCoordinator) {
		return process.ErrNilShardCoordinator
	}
	if check.IfNil(args.Marshalizer) {
		return process.ErrNilMarshalizer
	}
	if check.IfNil(args.Uint64Converter) {
		return process.ErrNilUint64Converter
	}
	if check.IfNil(args.BuiltInFunctions) {
		return process.ErrNilBuiltInFunction
	}
	if check.IfNil(args.CompiledSCPool) {
		return process.ErrNilCacher
	}
	if check.IfNil(args.NFTStorageHandler) {
		return process.ErrNilNFTStorageHandler
	}
	if check.IfNil(args.EpochNotifier) {
		return process.ErrNilEpochNotifier
	}
	if check.IfNil(args.GlobalSettingsHandler) {
		return process.ErrNilESDTGlobalSettingsHandler
	}
	if check.IfNil(args.EnableEpochsHandler) {
		return process.ErrNilEnableEpochsHandler
	}
	err := core.CheckHandlerCompatibility(args.EnableEpochsHandler, []core.EnableEpochFlag{
		common.PayableBySCFlag,
		common.DoNotReturnOldBlockInBlockchainHookFlag,
		common.OptimizeNFTStoreFlag,
		common.MaxBlockchainHookCountersFlag,
		common.FixEpochChangeProposedCurrentEpochFlag,
		common.VMHardeningV1Flag,
	})
	if err != nil {
		return err
	}
	if check.IfNil(args.GasSchedule) || args.GasSchedule.LatestGasSchedule() == nil {
		return process.ErrNilGasSchedule
	}
	if check.IfNil(args.Counter) {
		return ErrNilBlockchainHookCounter
	}
	if check.IfNil(args.MissingTrieNodesNotifier) {
		return ErrNilMissingTrieNodesNotifier
	}
	if check.IfNil(args.EpochStartTrigger) {
		return ErrNilEpochStartTriggerHandler
	}
	if check.IfNil(args.RoundHandler) {
		return ErrNilRoundHandler
	}
	return nil
}

// GetCode returns the code for the given account
func (bh *BlockChainHookImpl) GetCode(account vmcommon.UserAccountHandler) []byte {
	if check.IfNil(account) {
		return nil
	}

	return bh.accounts.GetCode(account.GetCodeHash())
}

func (bh *BlockChainHookImpl) isNotSystemAccountAndCrossShard(address []byte) bool {
	dstShardId := bh.shardCoordinator.ComputeId(address)
	return !core.IsSystemAccountAddress(address) && dstShardId != bh.shardCoordinator.SelfId()
}

// GetUserAccount returns the balance of a shard account
func (bh *BlockChainHookImpl) GetUserAccount(address []byte) (vmcommon.UserAccountHandler, error) {
	defer stopMeasure(startMeasure("GetUserAccount"))

	if bh.isNotSystemAccountAndCrossShard(address) {
		return nil, state.ErrAccNotFound
	}

	acc, err := bh.accounts.GetExistingAccount(address)
	if err != nil {
		return nil, err
	}

	dstAccount, ok := acc.(vmcommon.UserAccountHandler)
	if !ok {
		return nil, process.ErrWrongTypeAssertion
	}

	return dstAccount, nil
}

// GetStorageData returns the storage value of a variable held in account's data trie
func (bh *BlockChainHookImpl) GetStorageData(accountAddress []byte, index []byte) ([]byte, uint32, error) {
	defer stopMeasure(startMeasure("GetStorageData"))

	err := bh.processMaxReadsCounters()
	if err != nil {
		return nil, 0, err
	}

	userAcc, err := bh.GetUserAccount(accountAddress)
	if err == state.ErrAccNotFound {
		return make([]byte, 0), 0, nil
	}
	if err != nil {
		return nil, 0, err
	}

	value, trieDepth, err := userAcc.AccountDataHandler().RetrieveValue(index)

	messages := []interface{}{
		"address", accountAddress,
		"rootHash", userAcc.GetRootHash(),
		"key", index,
		"value", value,
	}
	if err != nil {
		messages = append(messages, "error")
		messages = append(messages, err)

		bh.syncIfMissingDataTrieNode(err)
	}
	log.Trace("GetStorageData ", messages...)

	// returning nil here ensures backwards compatibility as the error wasn't taken into account by the previous versions
	// of the vm. Now, the VM take into account this error so the processMaxReadsCounters call can stop the execution of the contract
	return value, trieDepth, nil
}

func (bh *BlockChainHookImpl) syncIfMissingDataTrieNode(err error) {
	if !core.IsGetNodeFromDBError(err) {
		return
	}

	getNodeErr := core.UnwrapGetNodeFromDBErr(err)
	if check.IfNil(getNodeErr) {
		return
	}

	bh.missingTrieNodesNotifier.AsyncNotifyMissingTrieNode(getNodeErr.GetKey())
}

func (bh *BlockChainHookImpl) processMaxReadsCounters() error {
	if !bh.enableEpochsHandler.IsFlagEnabled(common.MaxBlockchainHookCountersFlag) {
		return nil
	}
	if bh.shardCoordinator.SelfId() == core.MetachainShardId {
		return nil
	}

	return bh.counter.ProcessCrtNumberOfTrieReadsCounter()
}

// GetBlockhash returns the header hash for a requested nonce delta
func (bh *BlockChainHookImpl) GetBlockhash(nonce uint64) ([]byte, error) {
	defer stopMeasure(startMeasure("GetBlockhash"))

	lastExecHdr := bh.blockChain.GetLastExecutedBlockHeader()
	if check.IfNil(lastExecHdr) {
		return nil, process.ErrNilBlockHeader
	}
	if nonce > lastExecHdr.GetNonce() {
		return nil, process.ErrInvalidNonceRequest
	}
	if nonce == lastExecHdr.GetNonce() {
		_, lastExecHash, _ := bh.blockChain.GetLastExecutedBlockInfo()
		return lastExecHash, nil
	}
	if bh.enableEpochsHandler.IsFlagEnabled(common.DoNotReturnOldBlockInBlockchainHookFlag) {
		return nil, process.ErrInvalidNonceRequest
	}

	header, hash, err := process.GetHeaderFromStorageWithNonce(
		nonce,
		bh.shardCoordinator.SelfId(),
		bh.storageService,
		bh.uint64Converter,
		bh.marshalizer,
	)
	if err != nil {
		return nil, err
	}

	if header.GetEpoch() != lastExecHdr.GetEpoch() {
		return nil, process.ErrInvalidBlockRequestOldEpoch
	}

	return hash, nil
}

// LastNonce returns the nonce from the last executed block
func (bh *BlockChainHookImpl) LastNonce() uint64 {
	lastExecHdr := bh.blockChain.GetLastExecutedBlockHeader()
	if check.IfNil(lastExecHdr) {
		return 0
	}

	return lastExecHdr.GetNonce()
}

// LastRound returns the round from the last executed block
func (bh *BlockChainHookImpl) LastRound() uint64 {
	lastExecHdr := bh.blockChain.GetLastExecutedBlockHeader()
	if check.IfNil(lastExecHdr) {
		return 0
	}

	return lastExecHdr.GetRound()
}

// LastTimeStamp returns the timeStamp from the last executed block
func (bh *BlockChainHookImpl) LastTimeStamp() uint64 {
	lastExecHdr := bh.blockChain.GetLastExecutedBlockHeader()
	if check.IfNil(lastExecHdr) {
		return 0
	}

	timestampS, _, _ := common.GetHeaderTimestamps(lastExecHdr, bh.enableEpochsHandler)

	return timestampS
}

// LastTimeStampMs returns the timeStamp in milliseconds from the last executed block
func (bh *BlockChainHookImpl) LastTimeStampMs() uint64 {
	lastExecHdr := bh.blockChain.GetLastExecutedBlockHeader()
	if check.IfNil(lastExecHdr) {
		return 0
	}

	_, timestampMs, _ := common.GetHeaderTimestamps(lastExecHdr, bh.enableEpochsHandler)

	return timestampMs
}

// LastRandomSeed returns the random seed from the last executed block
func (bh *BlockChainHookImpl) LastRandomSeed() []byte {
	lastExecHdr := bh.blockChain.GetLastExecutedBlockHeader()
	if check.IfNil(lastExecHdr) {
		return make([]byte, 0)
	}

	return lastExecHdr.GetRandSeed()
}

// LastEpoch returns the epoch from the last executed block
func (bh *BlockChainHookImpl) LastEpoch() uint32 {
	lastExecHdr := bh.blockChain.GetLastExecutedBlockHeader()
	if check.IfNil(lastExecHdr) {
		return 0
	}

	return lastExecHdr.GetEpoch()
}

// RoundTime returns the duration of a round
func (bh *BlockChainHookImpl) RoundTime() uint64 {
	bh.mutCurrentHdr.RLock()
	currentRound := bh.currentHdr.GetRound()
	bh.mutCurrentHdr.RUnlock()

	roundDuration := bh.roundHandler.TimeDurationForRound(currentRound)

	return uint64(roundDuration.Milliseconds())
}

// EpochStartBlockTimeStampMs returns the timestamp of the first block of the current epoch in milliseconds
func (bh *BlockChainHookImpl) EpochStartBlockTimeStampMs() uint64 {
	bh.mutEpochStartHdr.RLock()
	defer bh.mutEpochStartHdr.RUnlock()

	_, timestampMs, _ := common.GetHeaderTimestamps(bh.epochStartHdr, bh.enableEpochsHandler)

	return timestampMs
}

// EpochStartBlockNonce returns the nonce of the first block of the current epoch
func (bh *BlockChainHookImpl) EpochStartBlockNonce() uint64 {
	bh.mutEpochStartHdr.RLock()
	defer bh.mutEpochStartHdr.RUnlock()

	return bh.epochStartHdr.GetNonce()
}

// EpochStartBlockRound returns the round of the first block of the current epoch
func (bh *BlockChainHookImpl) EpochStartBlockRound() uint64 {
	bh.mutEpochStartHdr.RLock()
	defer bh.mutEpochStartHdr.RUnlock()

	return bh.epochStartHdr.GetRound()
}

// GetStateRootHash returns the state root hash from the last committed block
func (bh *BlockChainHookImpl) GetStateRootHash() []byte {
	rootHash := bh.getCurrentRootHash()
	if len(rootHash) > 0 {
		return rootHash
	}

	return make([]byte, 0)
}

func (bh *BlockChainHookImpl) getCurrentRootHash() []byte {
	_, _, lastExecutedRootHash := bh.blockChain.GetLastExecutedBlockInfo()
	return lastExecutedRootHash
}

// CurrentNonce returns the nonce from the current block
func (bh *BlockChainHookImpl) CurrentNonce() uint64 {
	bh.mutCurrentHdr.RLock()
	defer bh.mutCurrentHdr.RUnlock()

	return bh.currentHdr.GetNonce()
}

// CurrentRound returns the round from the current block
func (bh *BlockChainHookImpl) CurrentRound() uint64 {
	bh.mutCurrentHdr.RLock()
	defer bh.mutCurrentHdr.RUnlock()

	return bh.currentHdr.GetRound()
}

// ApplyDRWASyncEnvelopeBytes applies a DRWA sync batch atomically from an encoded envelope payload.
func (bh *BlockChainHookImpl) ApplyDRWASyncEnvelopeBytes(payload []byte, callerAddress []byte) error {
	envelope, err := decodeDRWASyncEnvelope(payload)
	if err != nil {
		return err
	}

	_, err = applyDRWASyncEnvelope(
		newDRWAHookStateAdapter(bh.accounts),
		envelope,
		drwaSyncMaxOperations,
		callerAddress,
	)

	return err
}

// CurrentTimeStamp return the timestamp from the current block
func (bh *BlockChainHookImpl) CurrentTimeStamp() uint64 {
	bh.mutCurrentHdr.RLock()
	defer bh.mutCurrentHdr.RUnlock()

	timestampS, _, _ := common.GetHeaderTimestamps(bh.currentHdr, bh.enableEpochsHandler)

	return timestampS
}

// CurrentTimeStampMs return the timestamp in milliseconds from the current block
func (bh *BlockChainHookImpl) CurrentTimeStampMs() uint64 {
	bh.mutCurrentHdr.RLock()
	defer bh.mutCurrentHdr.RUnlock()

	_, timestampMs, _ := common.GetHeaderTimestamps(bh.currentHdr, bh.enableEpochsHandler)

	return timestampMs
}

// CurrentRandomSeed returns the random seed from the current header
func (bh *BlockChainHookImpl) CurrentRandomSeed() []byte {
	bh.mutCurrentHdr.RLock()
	defer bh.mutCurrentHdr.RUnlock()

	return bh.currentHdr.GetRandSeed()
}

// CurrentEpoch returns the current epoch
func (bh *BlockChainHookImpl) CurrentEpoch() uint32 {
	bh.mutCurrentHdr.RLock()
	defer bh.mutCurrentHdr.RUnlock()

	currentEpoch := bh.currentHdr.GetEpoch()
	metaHeader, isMetaHeader := bh.currentHdr.(data.MetaHeaderHandler)
	if !isMetaHeader || !metaHeader.IsHeaderV3() || !metaHeader.IsEpochChangeProposed() {
		return currentEpoch
	}

	epochToPrepare := currentEpoch + 1
	if bh.enableEpochsHandler.IsFlagEnabledInEpoch(common.FixEpochChangeProposedCurrentEpochFlag, epochToPrepare) {
		return epochToPrepare
	}

	return currentEpoch
}

// NewAddress is a hook which creates a new smart contract address from the creators address and nonce
// The address is created by applied keccak256 on the appended value off creator address and nonce
// Prefix mask is applied for first 8 bytes 0, and for bytes 9-10 - VM type
// Suffix mask is applied - last 2 bytes are for the shard ID - mask is applied as suffix mask
func (bh *BlockChainHookImpl) NewAddress(creatorAddress []byte, creatorNonce uint64, vmType []byte) ([]byte, error) {
	addressLength := bh.pubkeyConv.Len()
	if len(creatorAddress) != addressLength {
		return nil, ErrAddressLengthNotCorrect
	}

	if len(vmType) != core.VMTypeLen {
		return nil, ErrVMTypeLengthIsNotCorrect
	}

	base := hashFromAddressAndNonce(creatorAddress, creatorNonce)
	prefixMask := createPrefixMask(vmType)
	suffixMask := createSuffixMask(creatorAddress)

	copy(base[:core.NumInitCharactersForScAddress], prefixMask)
	copy(base[len(base)-core.ShardIdentiferLen:], suffixMask)

	return base, nil
}

// ProcessBuiltInFunction is the hook through which a smart contract can execute a built-in function
func (bh *BlockChainHookImpl) ProcessBuiltInFunction(input *vmcommon.ContractCallInput) (*vmcommon.VMOutput, error) {
	defer stopMeasure(startMeasure("ProcessBuiltInFunction"))

	if input == nil {
		return nil, process.ErrNilVmInput
	}

	function, err := bh.builtInFunctions.Get(input.Function)
	if err != nil {
		return nil, err
	}

	sndAccount, dstAccount, err := bh.getUserAccounts(input)
	if err != nil {
		return nil, err
	}

	err = bh.processMaxBuiltInCounters(input)
	if err != nil {
		return nil, err
	}

	snapshot := bh.accounts.JournalLen()
	vmOutput, err := function.ProcessBuiltinFunction(sndAccount, dstAccount, input)
	if err != nil {
		_ = bh.accounts.RevertToSnapshot(snapshot)
		return nil, err
	}

	if !check.IfNil(sndAccount) {
		err = bh.accounts.SaveAccount(sndAccount)
		if err != nil {
			_ = bh.accounts.RevertToSnapshot(snapshot)
			return nil, err
		}
	}

	if !check.IfNil(dstAccount) && !bytes.Equal(input.CallerAddr, input.RecipientAddr) {
		err = bh.accounts.SaveAccount(dstAccount)
		if err != nil {
			_ = bh.accounts.RevertToSnapshot(snapshot)
			return nil, err
		}
	}

	return vmOutput, nil
}

func (bh *BlockChainHookImpl) processMaxBuiltInCounters(input *vmcommon.ContractCallInput) error {
	if !bh.enableEpochsHandler.IsFlagEnabled(common.MaxBlockchainHookCountersFlag) {
		return nil
	}
	if bh.shardCoordinator.SelfId() == core.MetachainShardId {
		return nil
	}

	return bh.counter.ProcessMaxBuiltInCounters(input)
}

// SaveNFTMetaDataToSystemAccount will save NFT meta-data to system account for the given transaction
func (bh *BlockChainHookImpl) SaveNFTMetaDataToSystemAccount(tx data.TransactionHandler) error {
	return bh.nftStorageHandler.SaveNFTMetaData(tx)
}

// GetShardOfAddress is the hook that returns the shard of a given address
func (bh *BlockChainHookImpl) GetShardOfAddress(address []byte) uint32 {
	return bh.shardCoordinator.ComputeId(address)
}

// IsSmartContract returns whether the address points to a smart contract
func (bh *BlockChainHookImpl) IsSmartContract(address []byte) bool {
	return core.IsSmartContractAddress(address)
}

// IsPayable checks whether the provided address can receive ERD or not
func (bh *BlockChainHookImpl) IsPayable(sndAddress []byte, recvAddress []byte) (bool, error) {
	if core.IsSystemAccountAddress(recvAddress) {
		return false, nil
	}

	if !bh.IsSmartContract(recvAddress) {
		return true, nil
	}

	if bh.isNotSystemAccountAndCrossShard(recvAddress) {
		return true, nil
	}

	userAcc, err := bh.GetUserAccount(recvAddress)
	if err == state.ErrAccNotFound {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	metadata := vmcommon.CodeMetadataFromBytes(userAcc.GetCodeMetadata())
	if bh.enableEpochsHandler.IsFlagEnabled(common.PayableBySCFlag) && bh.IsSmartContract(sndAddress) {
		return metadata.Payable || metadata.PayableBySC, nil
	}

	return metadata.Payable, nil
}

// FilterCodeMetadataForUpgrade will filter the provided input bytes as a correctly constructed vmcommon.CodeMetadata bytes
// taking into account the activation flags for the future flags. This should be used in the upgrade SC process
func (bh *BlockChainHookImpl) FilterCodeMetadataForUpgrade(input []byte) ([]byte, error) {
	isFilterCodeMetadataFlagSet := bh.enableEpochsHandler.IsFlagEnabled(common.PayableBySCFlag)
	if !isFilterCodeMetadataFlagSet {
		// return the raw bytes unconditioned here for backwards compatibility reasons
		return input, nil
	}

	raw := vmcommon.CodeMetadataFromBytes(input)
	filtered := bh.ApplyFiltersOnSCCodeMetadata(raw)
	if bytes.Equal(input, filtered.ToBytes()) {
		return filtered.ToBytes(), nil
	}

	return nil, parsers.ErrInvalidCodeMetadata
}

// ApplyFiltersOnSCCodeMetadata will apply all known filters on the provided code metadata value
func (bh *BlockChainHookImpl) ApplyFiltersOnSCCodeMetadata(codeMetadata vmcommon.CodeMetadata) vmcommon.CodeMetadata {
	codeMetadata.PayableBySC = codeMetadata.PayableBySC && bh.enableEpochsHandler.IsFlagEnabled(common.PayableBySCFlag)
	codeMetadata.Guarded = false

	return codeMetadata
}

func (bh *BlockChainHookImpl) getUserAccounts(
	input *vmcommon.ContractCallInput,
) (vmcommon.UserAccountHandler, vmcommon.UserAccountHandler, error) {
	var sndAccount vmcommon.UserAccountHandler
	sndShardId := bh.shardCoordinator.ComputeId(input.CallerAddr)
	if sndShardId == bh.shardCoordinator.SelfId() {
		acc, err := bh.accounts.GetExistingAccount(input.CallerAddr)
		if err != nil {
			return nil, nil, err
		}

		var ok bool
		sndAccount, ok = acc.(vmcommon.UserAccountHandler)
		if !ok {
			return nil, nil, process.ErrWrongTypeAssertion
		}

		if bytes.Equal(input.CallerAddr, input.RecipientAddr) {
			return sndAccount, sndAccount, nil
		}
	}

	var dstAccount vmcommon.UserAccountHandler
	dstShardId := bh.shardCoordinator.ComputeId(input.RecipientAddr)
	if dstShardId == bh.shardCoordinator.SelfId() {
		acc, err := bh.accounts.LoadAccount(input.RecipientAddr)
		if err != nil {
			return nil, nil, err
		}

		var ok bool
		dstAccount, ok = acc.(vmcommon.UserAccountHandler)
		if !ok {
			return nil, nil, process.ErrWrongTypeAssertion
		}
	}

	return sndAccount, dstAccount, nil
}

// GetBuiltinFunctionNames returns the built-in function names
func (bh *BlockChainHookImpl) GetBuiltinFunctionNames() vmcommon.FunctionNames {
	return bh.builtInFunctions.Keys()
}

// GetBuiltinFunctionsContainer returns the built-in functions container
func (bh *BlockChainHookImpl) GetBuiltinFunctionsContainer() vmcommon.BuiltInFunctionContainer {
	return bh.builtInFunctions
}

func (bh *BlockChainHookImpl) IsBuiltinFunctionName(functionName string) bool {
	function, err := bh.builtInFunctions.Get(functionName)
	if err != nil {
		return false
	}

	return function.IsActive()
}

// GetAllState returns the underlying state of a given account
// TODO remove this func completely
func (bh *BlockChainHookImpl) GetAllState(_ []byte) (map[string][]byte, error) {
	return nil, nil
}

// GetESDTToken returns the unmarshalled esdt data for the given key
func (bh *BlockChainHookImpl) GetESDTToken(address []byte, tokenID []byte, nonce uint64) (*esdt.ESDigitalToken, error) {
	if bh.enableEpochsHandler.IsFlagEnabled(common.FixCorrectSmallIntAndGasLimitsFlag) {
		if len(tokenID) == 0 || len(tokenID) > maxTokenIdentifierLen {
			return nil, ErrInvalidTokenIdentifier
		}
	}

	if bh.enableEpochsHandler.IsFlagEnabled(common.VMHardeningV1Flag) {
		err := bh.processMaxReadsCounters()
		if err != nil {
			return nil, err
		}
	}

	userAcc, err := bh.GetUserAccount(address)
	esdtData := &esdt.ESDigitalToken{Value: big.NewInt(0)}
	if err == state.ErrAccNotFound {
		return esdtData, nil
	}
	if err != nil {
		return nil, err
	}

	esdtTokenKey := []byte(core.ProtectedKeyPrefix + core.ESDTKeyIdentifier + string(tokenID))
	if !bh.enableEpochsHandler.IsFlagEnabled(common.OptimizeNFTStoreFlag) {
		return bh.returnESDTTokenByLegacyMethod(userAcc, esdtData, esdtTokenKey, nonce)
	}

	esdtData, _, err = bh.nftStorageHandler.GetESDTNFTTokenOnDestination(userAcc, esdtTokenKey, nonce)
	if err != nil {
		return nil, err
	}

	return esdtData, nil
}

// IsPaused returns true if the transfers for the given token ID are paused
func (bh *BlockChainHookImpl) IsPaused(tokenID []byte) bool {
	if bh.enableEpochsHandler.IsFlagEnabled(common.FixCorrectSmallIntAndGasLimitsFlag) {
		if len(tokenID) == 0 || len(tokenID) > maxTokenIdentifierLen {
			return false
		}
	}

	esdtTokenKey := []byte(core.ProtectedKeyPrefix + core.ESDTKeyIdentifier + string(tokenID))
	return bh.globalSettingsHandler.IsPaused(esdtTokenKey)
}

// IsLimitedTransfer returns true if the transfers
func (bh *BlockChainHookImpl) IsLimitedTransfer(tokenID []byte) bool {
	if bh.enableEpochsHandler.IsFlagEnabled(common.FixCorrectSmallIntAndGasLimitsFlag) {
		if len(tokenID) == 0 || len(tokenID) > maxTokenIdentifierLen {
			return false
		}
	}

	esdtTokenKey := []byte(core.ProtectedKeyPrefix + core.ESDTKeyIdentifier + string(tokenID))
	return bh.globalSettingsHandler.IsLimitedTransfer(esdtTokenKey)
}

func (bh *BlockChainHookImpl) returnESDTTokenByLegacyMethod(
	userAcc vmcommon.UserAccountHandler,
	esdtData *esdt.ESDigitalToken,
	esdtTokenKey []byte,
	nonce uint64,
) (*esdt.ESDigitalToken, error) {
	if nonce > 0 {
		esdtTokenKey = append(esdtTokenKey, big.NewInt(0).SetUint64(nonce).Bytes()...)
	}

	value, _, err := userAcc.AccountDataHandler().RetrieveValue(esdtTokenKey)
	if err != nil {
		return nil, err
	}
	if len(value) == 0 {
		return esdtData, nil
	}

	err = bh.marshalizer.Unmarshal(esdtData, value)
	if err != nil {
		return nil, err
	}

	return esdtData, nil
}

// NumberOfShards returns the number of shards
func (bh *BlockChainHookImpl) NumberOfShards() uint32 {
	return bh.shardCoordinator.NumberOfShards()
}

func hashFromAddressAndNonce(creatorAddress []byte, creatorNonce uint64) []byte {
	buffNonce := make([]byte, 8)
	binary.LittleEndian.PutUint64(buffNonce, creatorNonce)
	adrAndNonce := append(creatorAddress, buffNonce...)
	scAddress := keccak.NewKeccak().Compute(string(adrAndNonce))

	return scAddress
}

func createPrefixMask(vmType []byte) []byte {
	prefixMask := make([]byte, core.NumInitCharactersForScAddress-core.VMTypeLen)
	prefixMask = append(prefixMask, vmType...)

	return prefixMask
}

func createSuffixMask(creatorAddress []byte) []byte {
	return creatorAddress[len(creatorAddress)-2:]
}

// SetCurrentHeader sets current header to be used by smart contracts
func (bh *BlockChainHookImpl) SetCurrentHeader(hdr data.HeaderHandler) error {
	if check.IfNil(hdr) {
		return ErrNilCurrentHeader
	}

	bh.mutCurrentHdr.Lock()
	defer bh.mutCurrentHdr.Unlock()

	err := bh.updateEpochStartHeaderFromCurrentHeader(hdr)
	if err != nil {
		return err
	}

	bh.currentHdr = hdr
	return nil
}

func (bh *BlockChainHookImpl) updateEpochStartHeaderFromCurrentHeader(hdr data.HeaderHandler) error {
	bh.mutEpochStartHdr.Lock()
	defer bh.mutEpochStartHdr.Unlock()

	if hdr.IsStartOfEpochBlock() {
		bh.epochStartHdr = hdr
		return nil
	}

	if hdr.GetEpoch() == 0 {
		bh.epochStartHdr = bh.blockChain.GetGenesisHeader()
		return nil
	}

	if bh.epochStartHdr.GetEpoch() == hdr.GetEpoch() {
		return nil
	}

	epochStartHdr, err := bh.epochStartTrigger.LastCommitedEpochStartHdr()
	if err != nil {
		log.Warn("BlockChainHookImpl.updateEpochStartHeaderFromCurrentHeader: epochStartTrigger.LastCommitedEpochStartHdr", "error", err)
		return err
	}

	if check.IfNil(epochStartHdr) {
		log.Warn("BlockChainHookImpl.updateEpochStartHeaderFromCurrentHeader: epochStartHdr is nil")
		return ErrNilLastCommitedEpochStartHdr
	}

	if epochStartHdr.GetEpoch() != hdr.GetEpoch() {
		log.Debug("BlockChainHookImpl.updateEpochStartHeaderFromCurrentHeader: epochStartHdr.GetEpoch() != hdr.GetEpoch()", "epochStartHdr", epochStartHdr.GetEpoch(), "hdr", hdr.GetEpoch())

		epochStartHdr, err = bh.epochStartTrigger.GetEpochStartHdrFromStorage(hdr.GetEpoch())
		if err != nil {
			log.Warn("BlockChainHookImpl.updateEpochStartHeaderFromCurrentHeader: epochStartTrigger.GetEpochStartHdrFromStorage", "error", err, "stack trace", string(debug.Stack()))
			return err
		}

		if check.IfNil(epochStartHdr) {
			log.Warn("BlockChainHookImpl.updateEpochStartHeaderFromCurrentHeader: epochStartHdr from storage is nil")
			return ErrNilLastCommitedEpochStartHdr
		}
	}

	bh.epochStartHdr = epochStartHdr

	return nil
}

// SetEpochStartHeader sets the epoch start header to be used by smart contracts
func (bh *BlockChainHookImpl) SetEpochStartHeader(header data.HeaderHandler) error {
	bh.mutEpochStartHdr.Lock()
	defer bh.mutEpochStartHdr.Unlock()

	if check.IfNil(header) {
		return ErrNilEpochStartHeader
	}

	bh.epochStartHdr = header

	return nil
}

// SaveCompiledCode saves the compiled code to cache and storage
func (bh *BlockChainHookImpl) SaveCompiledCode(codeHash []byte, code []byte) {
	bh.compiledScPool.Put(codeHash, code, len(code))

	bh.mutCompiledSc.RLock()
	err := bh.compiledScStorage.Put(codeHash, code)
	bh.mutCompiledSc.RUnlock()
	if err != nil {
		log.Debug("BlockChainHookImpl.SaveCompiledCode: compiledScStorage.Put",
			"error", err, "codeHash", codeHash)
	}
}

// GetCompiledCode returns the compiled code if it is found in the cache or storage
func (bh *BlockChainHookImpl) GetCompiledCode(codeHash []byte) (bool, []byte) {
	val, found := bh.compiledScPool.Get(codeHash)
	if found {
		compiledCode, ok := val.([]byte)
		if ok {
			return true, compiledCode
		}
	}

	bh.mutCompiledSc.RLock()
	compiledCode, err := bh.compiledScStorage.Get(codeHash)
	bh.mutCompiledSc.RUnlock()
	if err != nil || len(compiledCode) == 0 {
		return false, nil
	}

	bh.compiledScPool.Put(codeHash, compiledCode, len(compiledCode))

	return true, compiledCode
}

// DeleteCompiledCode deletes the compiled code from storage and cache
func (bh *BlockChainHookImpl) DeleteCompiledCode(codeHash []byte) {
	bh.compiledScPool.Remove(codeHash)

	bh.mutCompiledSc.RLock()
	err := bh.compiledScStorage.Remove(codeHash)
	bh.mutCompiledSc.RUnlock()
	if err != nil {
		log.Debug("BlockChainHookImpl.DeleteCompiledCode: compiledScStorage.Remove",
			"error", err, "codeHash", codeHash)
	}
}

// Close closes/cleans up the blockchain hook
func (bh *BlockChainHookImpl) Close() error {
	bh.compiledScPool.Clear()

	bh.mutCompiledSc.Lock()
	defer bh.mutCompiledSc.Unlock()

	return bh.compiledScStorage.DestroyUnit()
}

// ClearCompiledCodes deletes the compiled codes from storage and cache
func (bh *BlockChainHookImpl) ClearCompiledCodes() {
	bh.compiledScPool.Clear()

	bh.mutCompiledSc.Lock()
	defer bh.mutCompiledSc.Unlock()

	err := bh.compiledScStorage.DestroyUnit()
	if err != nil {
		log.Debug("BlockChainHookImpl.ClearCompiledCodes: compiledScStorage.DestroyUnit", "error", err)
	}

	err = bh.makeCompiledSCStorage()
	if err != nil {
		log.Debug("BlockChainHookImpl.ClearCompiledCodes: makeCompiledSCStorage", "error", err)
	}
}

func (bh *BlockChainHookImpl) makeCompiledSCStorage() error {
	if bh.nilCompiledSCStore {
		bh.compiledScStorage = storageunit.NewNilStorer()
		return nil
	}

	dbConfig := factory.GetDBFromConfig(bh.configSCStorage.DB)
	dbConfig.FilePath = path.Join(bh.workingDir, defaultCompiledSCPath, bh.configSCStorage.DB.FilePath)

	persisterFactory, err := factory.NewPersisterFactory(bh.configSCStorage.DB)
	if err != nil {
		return err
	}

	store, err := storageunit.NewStorageUnitFromConf(
		factory.GetCacherFromConfig(bh.configSCStorage.Cache),
		dbConfig,
		persisterFactory,
	)
	if err != nil {
		return err
	}

	bh.compiledScStorage = store
	return nil
}

// GetSnapshot gets the number of entries in the journal as a snapshot id
func (bh *BlockChainHookImpl) GetSnapshot() int {
	return bh.accounts.JournalLen()
}

// RevertToSnapshot reverts snapshots up to the specified one
func (bh *BlockChainHookImpl) RevertToSnapshot(snapshot int) error {
	return bh.accounts.RevertToSnapshot(snapshot)
}

// EpochConfirmed is called whenever a new epoch is confirmed
func (bh *BlockChainHookImpl) EpochConfirmed(epoch uint32, _ uint64) {
	_, ok := bh.mapActivationEpochs[epoch]
	if ok {
		bh.ClearCompiledCodes()
	}
}

// ExecuteSmartContractCallOnOtherVM on another VM
func (bh *BlockChainHookImpl) ExecuteSmartContractCallOnOtherVM(input *vmcommon.ContractCallInput) (*vmcommon.VMOutput, error) {
	vmExec, _, err := scrCommon.FindVMByScAddress(bh.vmContainer, input.RecipientAddr)
	if err != nil {
		return nil, err
	}
	return vmExec.RunSmartContractCall(input)
}

// SetVMContainer sets the vm container in order to be used for sc execution via blockchain
func (bh *BlockChainHookImpl) SetVMContainer(vmContainer process.VirtualMachinesContainer) error {
	if check.IfNil(vmContainer) {
		return process.ErrNilVMContainer
	}
	bh.vmContainer = vmContainer
	return nil
}

// GasScheduleChange sets the new gas schedule where it is needed
func (bh *BlockChainHookImpl) GasScheduleChange(gasSchedule map[string]map[string]uint64) {
	maxPerTransaction := bh.getMaxPerTransactionValues(gasSchedule)
	if maxPerTransaction == nil {
		log.Error("maxPerTransaction definition is missing in the current gas schedule, using old values")
		return
	}

	bh.counter.SetMaximumValues(maxPerTransaction)
}

func (bh *BlockChainHookImpl) getMaxPerTransactionValues(gasSchedule map[string]map[string]uint64) map[string]uint64 {
	bh.mutGasLock.Lock()
	defer bh.mutGasLock.Unlock()

	maxPerTransaction := gasSchedule[common.MaxPerTransaction]
	if maxPerTransaction == nil {
		return nil
	}

	result := make(map[string]uint64)
	for key, value := range maxPerTransaction {
		result[key] = value
	}

	return result
}

// ResetCounters resets the state counters for the blockchain hook
func (bh *BlockChainHookImpl) ResetCounters() {
	bh.counter.ResetCounters()
}

// GetCounterValues returns the current counter values
func (bh *BlockChainHookImpl) GetCounterValues() map[string]uint64 {
	return bh.counter.GetCounterValues()
}

// GetAccountsAdapter returns the managed accounts adapter
func (bh *BlockChainHookImpl) GetAccountsAdapter() state.AccountsAdapter {
	return bh.accounts
}

// IsInterfaceNil returns true if there is no value under the interface
func (bh *BlockChainHookImpl) IsInterfaceNil() bool {
	return bh == nil
}

func startMeasure(hook string) (string, *core.StopWatch) {
	sw := core.NewStopWatch()
	sw.Start(hook)
	return hook, sw
}

func stopMeasure(hook string, sw *core.StopWatch) {
	sw.Stop(hook)

	duration := sw.GetMeasurement(hook)
	if duration > executeDurationAlarmThreshold {
		log.Debug(fmt.Sprintf("%s took > %s", hook, executeDurationAlarmThreshold), "duration", duration)
	} else {
		log.Trace(hook, "duration", duration)
	}
}
