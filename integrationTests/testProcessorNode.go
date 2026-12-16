package integrationTests

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/core/partitioning"
	"github.com/multiversx/mx-chain-core-go/core/pubkeyConverter"
	"github.com/multiversx/mx-chain-core-go/core/versioning"
	"github.com/multiversx/mx-chain-core-go/data"
	dataBlock "github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-core-go/data/endProcess"
	dataTransaction "github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-core-go/data/typeConverters/uint64ByteSlice"
	"github.com/multiversx/mx-chain-core-go/hashing/keccak"
	"github.com/multiversx/mx-chain-core-go/hashing/sha256"
	"github.com/multiversx/mx-chain-core-go/marshal"
	crypto "github.com/multiversx/mx-chain-crypto-go"
	"github.com/multiversx/mx-chain-crypto-go/signing"
	"github.com/multiversx/mx-chain-crypto-go/signing/ed25519"
	ed25519SingleSig "github.com/multiversx/mx-chain-crypto-go/signing/ed25519/singlesig"
	"github.com/multiversx/mx-chain-crypto-go/signing/mcl"
	mclsig "github.com/multiversx/mx-chain-crypto-go/signing/mcl/singlesig"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/multiversx/mx-chain-vm-common-go/parsers"
	wasmConfig "github.com/multiversx/mx-chain-vm-go/config"

	"github.com/multiversx/mx-chain-go/testscommon/epochNotifier"

	"github.com/multiversx/mx-chain-go/process/aotSelection"
	"github.com/multiversx/mx-chain-go/process/asyncExecution"
	"github.com/multiversx/mx-chain-go/process/asyncExecution/executionManager"

	headersCache "github.com/multiversx/mx-chain-go/process/asyncExecution/cache"

	"github.com/multiversx/mx-chain-go/process/asyncExecution/executionTrack"
	"github.com/multiversx/mx-chain-go/process/estimator"
	"github.com/multiversx/mx-chain-go/process/missingData"

	"github.com/multiversx/mx-chain-go/txcache"

	"github.com/multiversx/mx-chain-go/process/block/headerForBlock"

	nodeFactory "github.com/multiversx/mx-chain-go/cmd/node/factory"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/common/configs"
	"github.com/multiversx/mx-chain-go/common/enablers"
	"github.com/multiversx/mx-chain-go/common/errChan"
	"github.com/multiversx/mx-chain-go/common/forking"
	"github.com/multiversx/mx-chain-go/common/graceperiod"
	"github.com/multiversx/mx-chain-go/common/ordering"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/consensus"
	"github.com/multiversx/mx-chain-go/consensus/spos/sposFactory"
	"github.com/multiversx/mx-chain-go/dataRetriever"
	"github.com/multiversx/mx-chain-go/dataRetriever/blockchain"
	proofscache "github.com/multiversx/mx-chain-go/dataRetriever/dataPool/proofsCache"
	"github.com/multiversx/mx-chain-go/dataRetriever/factory/containers"
	requesterscontainer "github.com/multiversx/mx-chain-go/dataRetriever/factory/requestersContainer"
	"github.com/multiversx/mx-chain-go/dataRetriever/factory/resolverscontainer"
	"github.com/multiversx/mx-chain-go/dataRetriever/requestHandlers"
	"github.com/multiversx/mx-chain-go/dblookupext"
	"github.com/multiversx/mx-chain-go/epochStart/metachain"
	"github.com/multiversx/mx-chain-go/epochStart/notifier"
	"github.com/multiversx/mx-chain-go/epochStart/shardchain"
	hdrFactory "github.com/multiversx/mx-chain-go/factory/block"
	heartbeatComp "github.com/multiversx/mx-chain-go/factory/heartbeat"
	"github.com/multiversx/mx-chain-go/factory/peerSignatureHandler"
	"github.com/multiversx/mx-chain-go/genesis"
	"github.com/multiversx/mx-chain-go/genesis/parsing"
	"github.com/multiversx/mx-chain-go/genesis/process/disabled"
	"github.com/multiversx/mx-chain-go/integrationTests/mock"
	"github.com/multiversx/mx-chain-go/node"
	"github.com/multiversx/mx-chain-go/node/external"
	"github.com/multiversx/mx-chain-go/node/nodeDebugFactory"
	disabledOutport "github.com/multiversx/mx-chain-go/outport/disabled"
	"github.com/multiversx/mx-chain-go/p2p"
	p2pFactory "github.com/multiversx/mx-chain-go/p2p/factory"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/accountAuthentication"
	"github.com/multiversx/mx-chain-go/process/block"
	"github.com/multiversx/mx-chain-go/process/block/bootstrapStorage"
	"github.com/multiversx/mx-chain-go/process/block/postprocess"
	"github.com/multiversx/mx-chain-go/process/block/preprocess"
	"github.com/multiversx/mx-chain-go/process/block/processedMb"
	"github.com/multiversx/mx-chain-go/process/coordinator"
	"github.com/multiversx/mx-chain-go/process/economics"
	procFactory "github.com/multiversx/mx-chain-go/process/factory"
	"github.com/multiversx/mx-chain-go/process/factory/interceptorscontainer"
	metaProcess "github.com/multiversx/mx-chain-go/process/factory/metachain"
	"github.com/multiversx/mx-chain-go/process/factory/shard"
	"github.com/multiversx/mx-chain-go/process/heartbeat/validator"
	"github.com/multiversx/mx-chain-go/process/interceptors"
	interceptorsFactory "github.com/multiversx/mx-chain-go/process/interceptors/factory"
	processMock "github.com/multiversx/mx-chain-go/process/mock"
	"github.com/multiversx/mx-chain-go/process/peer"
	"github.com/multiversx/mx-chain-go/process/rating"
	"github.com/multiversx/mx-chain-go/process/rewardTransaction"
	"github.com/multiversx/mx-chain-go/process/scToProtocol"
	"github.com/multiversx/mx-chain-go/process/smartContract"
	"github.com/multiversx/mx-chain-go/process/smartContract/builtInFunctions"
	"github.com/multiversx/mx-chain-go/process/smartContract/hooks"
	"github.com/multiversx/mx-chain-go/process/smartContract/hooks/counters"
	"github.com/multiversx/mx-chain-go/process/smartContract/processProxy"
	"github.com/multiversx/mx-chain-go/process/smartContract/scrCommon"
	processSync "github.com/multiversx/mx-chain-go/process/sync"
	"github.com/multiversx/mx-chain-go/process/track"
	"github.com/multiversx/mx-chain-go/process/transaction"
	"github.com/multiversx/mx-chain-go/process/transactionLog"
	"github.com/multiversx/mx-chain-go/process/txsSender"
	"github.com/multiversx/mx-chain-go/sharding"
	"github.com/multiversx/mx-chain-go/sharding/nodesCoordinator"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/state/blockInfoProviders"
	stateDisabled "github.com/multiversx/mx-chain-go/state/disabled"
	"github.com/multiversx/mx-chain-go/storage"
	"github.com/multiversx/mx-chain-go/storage/cache"
	"github.com/multiversx/mx-chain-go/storage/storageunit"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/bootstrapMocks"
	cacheMocks "github.com/multiversx/mx-chain-go/testscommon/cache"
	"github.com/multiversx/mx-chain-go/testscommon/chainParameters"
	consensusMocks "github.com/multiversx/mx-chain-go/testscommon/consensus"
	"github.com/multiversx/mx-chain-go/testscommon/cryptoMocks"
	dataRetrieverMock "github.com/multiversx/mx-chain-go/testscommon/dataRetriever"
	dblookupextMock "github.com/multiversx/mx-chain-go/testscommon/dblookupext"
	"github.com/multiversx/mx-chain-go/testscommon/economicsmocks"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	testFactory "github.com/multiversx/mx-chain-go/testscommon/factory"
	"github.com/multiversx/mx-chain-go/testscommon/genesisMocks"
	"github.com/multiversx/mx-chain-go/testscommon/guardianMocks"
	"github.com/multiversx/mx-chain-go/testscommon/mainFactoryMocks"
	"github.com/multiversx/mx-chain-go/testscommon/outport"
	"github.com/multiversx/mx-chain-go/testscommon/p2pmocks"
	"github.com/multiversx/mx-chain-go/testscommon/shardingMocks"
	"github.com/multiversx/mx-chain-go/testscommon/stakingcommon"
	stateMock "github.com/multiversx/mx-chain-go/testscommon/state"
	statusHandlerMock "github.com/multiversx/mx-chain-go/testscommon/statusHandler"
	storageStubs "github.com/multiversx/mx-chain-go/testscommon/storage"
	"github.com/multiversx/mx-chain-go/testscommon/storageManager"
	trieMock "github.com/multiversx/mx-chain-go/testscommon/trie"
	"github.com/multiversx/mx-chain-go/update"
	"github.com/multiversx/mx-chain-go/update/trigger"
	"github.com/multiversx/mx-chain-go/vm"
	vmProcess "github.com/multiversx/mx-chain-go/vm/process"
	"github.com/multiversx/mx-chain-go/vm/systemSmartContracts/defaults"
)

var zero = big.NewInt(0)

var hardforkPubKey = "153dae6cb3963260f309959bf285537b77ae16d82e9933147be7827f7394de8dc97d9d9af41e970bc72aecb44b77e819621081658c37f7000d21e2d0e8963df83233407bde9f46369ba4fcd03b57f40b80b06c191a428cfb5c447ec510e79307"

// TestHasher represents a sha256 hasher
var TestHasher = sha256.NewSha256()

// TestEpochChangeGracePeriod represents the grace period for epoch change handler
var TestEpochChangeGracePeriod, _ = graceperiod.NewEpochChangeGracePeriod([]config.EpochChangeGracePeriodByEpoch{{EnableEpoch: 0, GracePeriodInRounds: 1}})

// TestEpochChangeGracePeriod represents the grace period for epoch change handler
var TestProcessConfigsHandler, _ = configs.NewProcessConfigsHandler([]config.ProcessConfigByEpoch{{
	EnableEpoch:                       0,
	MaxMetaNoncesBehind:               15,
	MaxMetaNoncesBehindForGlobalStuck: 30,
	MaxShardNoncesBehind:              15,
}},
	[]config.ProcessConfigByRound{
		{
			EnableRound:                            0,
			MaxRoundsWithoutNewBlockReceived:       10,
			MaxRoundsWithoutCommittedBlock:         10,
			RoundModulusTriggerWhenSyncIsStuck:     20,
			MaxRoundsToKeepUnprocessedTransactions: 50,
			MaxRoundsToKeepUnprocessedMiniBlocks:   50,
			NumFloodingRoundsSlowReacting:          20,
			NumFloodingRoundsFastReacting:          30,
			NumFloodingRoundsOutOfSpecs:            40,
			MaxConsecutiveRoundsOfRatingDecrease:   600,
			MaxBlockProcessingTimeMs:               1000,
			ExtraDelayForRequestBlockInfoMs:        1,
		},
	},
	forking.NewGenericRoundNotifier(),
)

// TestTxSignHasher represents a sha3 legacy keccak 256 hasher
var TestTxSignHasher = keccak.NewKeccak()

// TestMarshalizer represents the main marshalizer
var TestMarshalizer = &marshal.GogoProtoMarshalizer{}

// TestVmMarshalizer represents the marshalizer used in vm communication
var TestVmMarshalizer = &marshal.JsonMarshalizer{}

// TestTxSignMarshalizer represents the marshalizer used in vm communication
var TestTxSignMarshalizer = &marshal.JsonMarshalizer{}

// TestAddressPubkeyConverter represents an address public key converter
var TestAddressPubkeyConverter, _ = pubkeyConverter.NewBech32PubkeyConverter(32, AddressHrp)

// TestValidatorPubkeyConverter represents an address public key converter
var TestValidatorPubkeyConverter, _ = pubkeyConverter.NewHexPubkeyConverter(96)

// TestMultiSig represents a mock multisig
var TestMultiSig = cryptoMocks.NewMultiSigner()

// TestKeyGenForAccounts represents a mock key generator for balances
var TestKeyGenForAccounts = signing.NewKeyGenerator(ed25519.NewEd25519())

// TestBlsKeyGen represents a mock key generator for pub keys
var TestBlsKeyGen = signing.NewKeyGenerator(mcl.NewSuiteBLS12())

// TestUint64Converter represents an uint64 to byte slice converter
var TestUint64Converter = uint64ByteSlice.NewBigEndianConverter()

// TestBuiltinFunctions is an additional map of builtin functions to be added
// to the scProcessor
var TestBuiltinFunctions = make(map[string]vmcommon.BuiltinFunction)

// TestBlockSizeThrottler represents a block size throttler used in adaptive block size computation
var TestBlockSizeThrottler = &mock.BlockSizeThrottlerStub{}

// TestBlockSizeComputation represents a block size computation handler
var TestBlockSizeComputationHandler, _ = preprocess.NewBlockSizeComputation(TestMarshalizer, TestBlockSizeThrottler, uint32(core.MegabyteSize*90/100))

// TestBalanceComputationHandler represents a balance computation handler
var TestBalanceComputationHandler, _ = preprocess.NewBalanceComputation()

// TestAppStatusHandler represents an AppStatusHandler
var TestAppStatusHandler = &statusHandlerMock.AppStatusHandlerStub{}

// MinTxGasPrice defines minimum gas price required by a transaction
var MinTxGasPrice = uint64(100)

// MinTxGasLimit defines minimum gas limit required by a transaction
var MinTxGasLimit = uint64(1000)

// MaxGasLimitPerBlock defines maximum gas limit allowed per one block
const MaxGasLimitPerBlock = uint64(3000000)

const minConnectedPeers = 0

// OpGasValueForMockVm represents the gas value that it consumed by each operation called on the mock VM
// By operation, we mean each go function that is called on the VM implementation
const OpGasValueForMockVm = uint64(50)

// TimeSpanForBadHeaders is the expiry time for an added block header hash
var TimeSpanForBadHeaders = time.Second * 30

// roundDuration defines the duration of the round
const roundDuration = 5 * time.Second

// whiteListRequestTTL defines the lifespan of a whitelist entry added by a data request
var whiteListRequestTTL = interceptors.WhiteListRequestTTL(roundDuration)

// ChainID is the chain ID identifier used in integration tests, processing nodes
var ChainID = []byte("integration tests chain ID")

// MinTransactionVersion is the minimum transaction version used in integration tests, processing nodes
var MinTransactionVersion = uint32(1)

// SoftwareVersion is the software version identifier used in integration tests, processing nodes
var SoftwareVersion = []byte("intT")

var testProtocolSustainabilityAddress = "erd1932eft30w753xyvme8d49qejgkjc09n5e49w4mwdjtm0neld797su0dlxp"

// DelegationManagerConfigChangeAddress represents the address that can change the config parameters of the
// delegation manager system smartcontract
var DelegationManagerConfigChangeAddress = "erd1vxy22x0fj4zv6hktmydg8vpfh6euv02cz4yg0aaws6rrad5a5awqgqky80"

// sizeCheckDelta the maximum allowed bufer overhead (p2p unmarshalling)
const sizeCheckDelta = 100

// UnreachableEpoch defines an unreachable epoch for integration tests
const UnreachableEpoch = uint32(1000000)

// StakingV4Step1EnableEpoch defines the epoch for integration tests when stakingV4 init is enabled
const StakingV4Step1EnableEpoch = 4443

// StakingV4Step2EnableEpoch defines the epoch for integration tests when stakingV4 is enabled; should be greater than StakingV2Epoch
const StakingV4Step2EnableEpoch = 4444

// StakingV4Step3EnableEpoch defines the epoch for integration tests when nodes distribution from auction to waiting list is enabled in staking v4
const StakingV4Step3EnableEpoch = 4445

// ScheduledMiniBlocksEnableEpoch defines the epoch for integration tests when scheduled nini blocks are enabled
const ScheduledMiniBlocksEnableEpoch = 1000

// TestSingleSigner defines a Ed25519Signer
var TestSingleSigner = &ed25519SingleSig.Ed25519Signer{}

// TestSingleBlsSigner defines a BlsSingleSigner
var TestSingleBlsSigner = &mclsig.BlsSingleSigner{}

// TestKeyPair holds a pair of private/public Keys
type TestKeyPair struct {
	Sk crypto.PrivateKey
	Pk crypto.PublicKey
}

// TestNodeKeys will hold the main key along the handled keys of a node
type TestNodeKeys struct {
	MainKey     *TestKeyPair
	HandledKeys []*TestKeyPair
}

// CryptoParams holds crypto parameters
type CryptoParams struct {
	KeyGen       crypto.KeyGenerator
	P2PKeyGen    crypto.KeyGenerator
	NodesKeys    map[uint32][]*TestNodeKeys
	SingleSigner crypto.SingleSigner
	TxKeyGen     crypto.KeyGenerator
	TxKeys       map[uint32][]*TestKeyPair
}

// Connectable defines the operations for a struct to become connectable by other struct
// In other words, all instances that implement this interface are able to connect with each other
type Connectable interface {
	ConnectOnMain(connectable Connectable) error
	ConnectOnFullArchive(connectable Connectable) error
	GetMainConnectableAddress() string
	GetFullArchiveConnectableAddress() string
	IsInterfaceNil() bool
}

// ArgTestProcessorNode represents the DTO used to create a new TestProcessorNode
type ArgTestProcessorNode struct {
	MaxShards               uint32
	NodeShardId             uint32
	TxSignPrivKeyShardId    uint32
	WithBLSSigVerifier      bool
	WithSync                bool
	GasScheduleMap          GasScheduleMap
	RoundsConfig            *config.RoundConfig
	EpochsConfig            *config.EnableEpochs
	VMConfig                *config.VirtualMachineConfig
	EconomicsConfig         *config.EconomicsConfig
	DataPool                dataRetriever.PoolsHolder
	TrieStore               storage.Storer
	SkipFullSCQueryService  bool
	HardforkPk              crypto.PublicKey
	GenesisFile             string
	NodeKeys                *TestNodeKeys
	NodesSetup              sharding.GenesisNodesSetupHandler
	NodesCoordinator        nodesCoordinator.NodesCoordinator
	MultiSigner             crypto.MultiSignerV2
	RatingsData             *rating.RatingsData
	HeaderSigVerifier       process.InterceptedHeaderSigVerifier
	HeaderIntegrityVerifier process.HeaderIntegrityVerifier
	OwnAccount              *TestWalletAccount
	EpochStartSubscriber    notifier.EpochStartNotifier
	AppStatusHandler        core.AppStatusHandler
	StatusMetrics           external.StatusMetricsHandler
	WithPeersRatingHandler  bool
	NodeOperationMode       common.NodeOperation
	Proofs                  dataRetriever.ProofsPool
	TxPoolConfig            *config.CacheConfig
}

// TestProcessorNode represents a container type of class used in integration tests
// with all its fields exported
type TestProcessorNode struct {
	ShardCoordinator           sharding.Coordinator
	NodesCoordinator           nodesCoordinator.NodesCoordinator
	MainPeerShardMapper        process.PeerShardMapper
	FullArchivePeerShardMapper process.PeerShardMapper
	NodesSetup                 sharding.GenesisNodesSetupHandler
	MainMessenger              p2p.Messenger
	FullArchiveMessenger       p2p.Messenger
	NodeOperationMode          common.NodeOperation

	OwnAccount *TestWalletAccount
	NodeKeys   *TestNodeKeys

	ExportFolder        string
	DataPool            dataRetriever.PoolsHolder
	Storage             dataRetriever.StorageService
	PeerState           state.AccountsAdapter
	AccntState          state.AccountsAdapter
	AccntStateProposal  state.AccountsAdapter
	TrieStorageManagers map[string]common.StorageManager
	TrieContainer       common.TriesHolder
	BlockChain          data.ChainHandler
	GenesisBlocks       map[uint32]data.HeaderHandler
	ProofsPool          dataRetriever.ProofsPool

	EconomicsData *economics.TestEconomicsData
	RatingsData   *rating.RatingsData

	BlockBlackListHandler            process.TimeCacher
	HeaderValidator                  process.HeaderConstructionValidator
	BlockTracker                     process.BlockTracker
	MainInterceptorsContainer        process.InterceptorsContainer
	FullArchiveInterceptorsContainer process.InterceptorsContainer
	ResolversContainer               dataRetriever.ResolversContainer
	RequestersContainer              dataRetriever.RequestersContainer
	RequestersFinder                 dataRetriever.RequestersFinder
	RequestHandler                   process.RequestHandler
	WasmVMChangeLocker               common.Locker

	InterimProcContainer   process.IntermediateProcessorContainer
	TxProcessor            process.TransactionProcessor
	TxCoordinator          process.TransactionCoordinator
	ScrForwarder           process.IntermediateTransactionHandler
	BlockchainHook         *hooks.BlockChainHookImpl
	VMFactory              process.VirtualMachinesContainerFactory
	VMContainer            process.VirtualMachinesContainer
	ArgsParser             process.ArgumentsParser
	ScProcessor            process.SmartContractProcessorFacade
	RewardsProcessor       process.RewardTransactionProcessor
	PreProcessorsFactory   process.PreProcessorsContainerFactory
	PreProcessorsProposal  process.PreProcessorsContainer
	PreProcessorsContainer process.PreProcessorsContainer
	GasHandler             process.GasHandler
	FeeAccumulator         process.TransactionFeeHandler
	SmartContractParser    genesis.InitialSmartContractParser
	SystemSCFactory        vm.SystemSCContainerFactory

	ForkDetector             process.ForkDetector
	BlockProcessor           process.BlockProcessor
	BlocksCache              process.BlocksCache
	ExecutionManager         process.ExecutionManager
	BroadcastMessenger       consensus.BroadcastMessenger
	MiniblocksProvider       process.MiniBlockProvider
	Bootstrapper             TestBootstrapper
	RoundHandler             *mock.RoundHandlerMock
	BootstrapStorer          *mock.BoostrapStorerMock
	StorageBootstrapper      *mock.StorageBootstrapperMock
	RequestedItemsHandler    dataRetriever.RequestedItemsHandler
	WhiteListHandler         process.WhiteListHandler
	WhiteListerVerifiedTxs   process.WhiteListHandler
	NetworkShardingCollector consensus.NetworkShardingCollector

	EpochStartTrigger  TestEpochStartTrigger
	EpochStartNotifier notifier.EpochStartNotifier
	EpochProvider      dataRetriever.CurrentNetworkEpochProviderHandler

	MultiSigner             crypto.MultiSignerV2
	HeaderSigVerifier       process.InterceptedHeaderSigVerifier
	HeaderIntegrityVerifier process.HeaderIntegrityVerifier
	GuardedAccountHandler   process.GuardedAccountHandler

	ValidatorStatisticsProcessor process.ValidatorStatisticsProcessor
	Rater                        sharding.PeerAccountListAndRatingHandler

	EpochStartSystemSCProcessor process.EpochStartSystemSCProcessor
	TxExecutionOrderHandler     common.TxExecutionOrderHandler

	// Node is used to call the functionality already implemented in it
	Node           *node.Node
	SCQueryService external.SCQueryService

	CounterHdrRecv       int32
	CounterMbRecv        int32
	CounterTxRecv        int32
	CounterMetaRcv       int32
	ReceivedTransactions sync.Map

	InitialNodes []*sharding.InitialNode

	ChainID               []byte
	MinTransactionVersion uint32

	ExportHandler                 update.ExportHandler
	WaitTime                      time.Duration
	HistoryRepository             dblookupext.HistoryRepository
	EpochNotifier                 process.EpochNotifier
	RoundNotifier                 process.RoundNotifier
	EnableEpochs                  config.EnableEpochs
	EnableRoundsHandler           common.EnableRoundsHandler
	EnableEpochsHandler           common.EnableEpochsHandler
	EpochChangeGracePeriodHandler common.EpochChangeGracePeriodHandler
	ProcessConfigsHandler         common.ProcessConfigsHandler
	UseValidVmBlsSigVerifier      bool

	TransactionLogProcessor process.TransactionLogProcessor
	PeersRatingHandler      p2p.PeersRatingHandler
	PeersRatingMonitor      p2p.PeersRatingMonitor
	HardforkTrigger         node.HardforkTrigger
	AppStatusHandler        core.AppStatusHandler
	StatusMetrics           external.StatusMetricsHandler
	ChainParametersHandler  common.ChainParametersHandler
}

// CreatePkBytes creates 'numShards' public key-like byte slices
func CreatePkBytes(numShards uint32) map[uint32][]byte {
	pk := []byte("afafafafafafafafafafafafafafafafafafafafafafafafafafafafafafafafafafafafafafafafafafafafafafafaf")
	pksbytes := make(map[uint32][]byte, numShards+1)
	for i := uint32(0); i < numShards; i++ {
		pksbytes[i] = make([]byte, len(pk))
		copy(pksbytes[i], pk)
		pksbytes[i][0] = byte(i)
	}

	pksbytes[core.MetachainShardId] = make([]byte, 128)
	pksbytes[core.MetachainShardId] = pk
	pksbytes[core.MetachainShardId][0] = byte(numShards)

	return pksbytes
}

func newBaseTestProcessorNode(args ArgTestProcessorNode) *TestProcessorNode {
	shardCoordinator, _ := sharding.NewMultiShardCoordinator(args.MaxShards, args.NodeShardId)

	pksBytes := CreatePkBytes(args.MaxShards)
	address := []byte("afafafafafafafafafafafafafafafaf")
	numNodes := uint32(len(pksBytes))

	nodesSetup := args.NodesSetup
	if check.IfNil(nodesSetup) {
		nodesSetup = getDefaultNodesSetup(args.MaxShards, numNodes, address, pksBytes)
	}

	nodesCoordinatorInstance := args.NodesCoordinator
	if check.IfNil(nodesCoordinatorInstance) {
		nodesCoordinatorInstance = getDefaultNodesCoordinator(args.MaxShards, pksBytes)
	}

	appStatusHandler := args.AppStatusHandler
	if check.IfNil(args.AppStatusHandler) {
		appStatusHandler = TestAppStatusHandler
	}

	var peersRatingHandler p2p.PeersRatingHandler
	peersRatingHandler = &p2pmocks.PeersRatingHandlerStub{}
	var peersRatingMonitor p2p.PeersRatingMonitor
	peersRatingMonitor = &p2pmocks.PeersRatingMonitorStub{}
	if args.WithPeersRatingHandler {
		topRatedCache := cacheMocks.NewCacherMock()
		badRatedCache := cacheMocks.NewCacherMock()
		peersRatingHandler, _ = p2pFactory.NewPeersRatingHandler(
			p2pFactory.ArgPeersRatingHandler{
				TopRatedCache: topRatedCache,
				BadRatedCache: badRatedCache,
				Logger:        &testscommon.LoggerStub{},
			})
		peersRatingMonitor, _ = p2pFactory.NewPeersRatingMonitor(
			p2pFactory.ArgPeersRatingMonitor{
				TopRatedCache: topRatedCache,
				BadRatedCache: badRatedCache,
			})
	}

	p2pKey := mock.NewPrivateKeyMock()
	messenger := CreateMessengerWithNoDiscoveryAndPeersRatingHandler(peersRatingHandler, p2pKey)
	fullArchiveMessenger := CreateMessengerWithNoDiscoveryAndPeersRatingHandler(peersRatingHandler, p2pKey)

	genericEpochNotifier := forking.NewGenericEpochNotifier()
	var epochsConfig config.EnableEpochs
	if args.EpochsConfig == nil {
		epochsConfig = *GetDefaultEnableEpochsConfig()
	} else {
		epochsConfig = withAccountAuthenticationDefaults(*args.EpochsConfig)
	}
	enableEpochsHandler, _ := enablers.NewEnableEpochsHandler(epochsConfig, genericEpochNotifier)

	nodeOperationMode := common.NormalOperation
	if len(args.NodeOperationMode) != 0 {
		nodeOperationMode = args.NodeOperationMode
	}

	if args.RoundsConfig == nil {
		defaultRoundsConfig := testscommon.GetDefaultRoundsConfig()
		args.RoundsConfig = &defaultRoundsConfig
	}
	genericRoundNotifier := forking.NewGenericRoundNotifier()
	enableRoundsHandler, _ := enablers.NewEnableRoundsHandler(*args.RoundsConfig, genericRoundNotifier)

	logsProcessor, _ := transactionLog.NewTxLogProcessor(transactionLog.ArgTxLogProcessor{Marshalizer: TestMarshalizer})
	tpn := &TestProcessorNode{
		ShardCoordinator:              shardCoordinator,
		MainMessenger:                 messenger,
		FullArchiveMessenger:          fullArchiveMessenger,
		NodeOperationMode:             nodeOperationMode,
		NodesCoordinator:              nodesCoordinatorInstance,
		ChainID:                       ChainID,
		MinTransactionVersion:         MinTransactionVersion,
		NodesSetup:                    nodesSetup,
		HistoryRepository:             &dblookupextMock.HistoryRepositoryStub{},
		EpochNotifier:                 genericEpochNotifier,
		RoundNotifier:                 genericRoundNotifier,
		EnableRoundsHandler:           enableRoundsHandler,
		EnableEpochsHandler:           enableEpochsHandler,
		EpochChangeGracePeriodHandler: TestEpochChangeGracePeriod,
		ProcessConfigsHandler:         TestProcessConfigsHandler,
		EpochProvider:                 &mock.CurrentNetworkEpochProviderStub{},
		WasmVMChangeLocker:            &sync.RWMutex{},
		TransactionLogProcessor:       logsProcessor,
		Bootstrapper:                  mock.NewTestBootstrapperMock(),
		PeersRatingHandler:            peersRatingHandler,
		MainPeerShardMapper:           mock.NewNetworkShardingCollectorMock(),
		FullArchivePeerShardMapper:    mock.NewNetworkShardingCollectorMock(),
		EnableEpochs:                  epochsConfig,
		UseValidVmBlsSigVerifier:      args.WithBLSSigVerifier,
		StorageBootstrapper:           &mock.StorageBootstrapperMock{},
		BootstrapStorer:               &mock.BoostrapStorerMock{},
		RatingsData:                   args.RatingsData,
		EpochStartNotifier:            args.EpochStartSubscriber,
		GuardedAccountHandler:         &guardianMocks.GuardedAccountHandlerStub{},
		AppStatusHandler:              appStatusHandler,
		PeersRatingMonitor:            peersRatingMonitor,
		TxExecutionOrderHandler:       ordering.NewOrderedCollection(),
		EpochStartTrigger:             &mock.EpochStartTriggerStub{},
	}

	tpn.NodeKeys = args.NodeKeys
	if tpn.NodeKeys == nil {
		kg := &mock.KeyGenMock{}
		kp := &TestKeyPair{}
		kp.Sk, kp.Pk = kg.GeneratePair()
		tpn.NodeKeys = &TestNodeKeys{
			MainKey: kp,
		}
	}

	tpn.MultiSigner = TestMultiSig
	if !check.IfNil(args.MultiSigner) {
		tpn.MultiSigner = args.MultiSigner
	}

	tpn.OwnAccount = args.OwnAccount
	if tpn.OwnAccount == nil {
		tpn.OwnAccount = CreateTestWalletAccount(shardCoordinator, args.TxSignPrivKeyShardId)
	}

	tpn.HeaderIntegrityVerifier = args.HeaderIntegrityVerifier
	if check.IfNil(tpn.HeaderIntegrityVerifier) {
		tpn.HeaderIntegrityVerifier = CreateHeaderIntegrityVerifier()
	}

	tpn.initDataPools()

	if !check.IfNil(args.DataPool) {
		tpn.DataPool = args.DataPool
		tpn.ProofsPool = tpn.DataPool.Proofs()
		_ = messenger.SetThresholdMinConnectedPeers(minConnectedPeers)
	}

	tpn.HeaderSigVerifier = args.HeaderSigVerifier
	if check.IfNil(tpn.HeaderSigVerifier) {
		tpn.HeaderSigVerifier = &consensusMocks.HeaderSigVerifierMock{
			VerifyHeaderProofCalled: func(proofHandler data.HeaderProofHandler) error {
				return nil
			},
		}
	}

	return tpn
}

// NewTestProcessorNode returns a new TestProcessorNode instance with a libp2p messenger and the provided arguments
func NewTestProcessorNode(args ArgTestProcessorNode) *TestProcessorNode {
	tpn := newBaseTestProcessorNode(args)
	tpn.initTestNodeWithArgs(args)

	return tpn
}

// ConnectOnMain will try to initiate a connection to the provided parameter on the main messenger
func (tpn *TestProcessorNode) ConnectOnMain(connectable Connectable) error {
	if check.IfNil(connectable) {
		return fmt.Errorf("trying to connect to a nil Connectable parameter")
	}

	return tpn.MainMessenger.ConnectToPeer(connectable.GetMainConnectableAddress())
}

// ConnectOnFullArchive will try to initiate a connection to the provided parameter on the full archive messenger
func (tpn *TestProcessorNode) ConnectOnFullArchive(connectable Connectable) error {
	if check.IfNil(connectable) {
		return fmt.Errorf("trying to connect to a nil Connectable parameter")
	}

	return tpn.FullArchiveMessenger.ConnectToPeer(connectable.GetFullArchiveConnectableAddress())
}

// GetMainConnectableAddress returns a non circuit, non windows default connectable p2p address main network
func (tpn *TestProcessorNode) GetMainConnectableAddress() string {
	if tpn == nil {
		return "nil"
	}

	return GetConnectableAddress(tpn.MainMessenger)
}

// GetFullArchiveConnectableAddress returns a non circuit, non windows default connectable p2p address of the full archive network
func (tpn *TestProcessorNode) GetFullArchiveConnectableAddress() string {
	if tpn == nil {
		return "nil"
	}

	return GetConnectableAddress(tpn.FullArchiveMessenger)
}

// Close -
func (tpn *TestProcessorNode) Close() {
	_ = tpn.MainMessenger.Close()
	_ = tpn.FullArchiveMessenger.Close()
	_ = tpn.VMContainer.Close()
	_ = tpn.ExecutionManager.Close()
	if !check.IfNil(tpn.BlockTracker) {
		_ = tpn.BlockTracker.Close()
	}
}

func (tpn *TestProcessorNode) initAccountDBsWithPruningStorer() {
	if check.IfNil(tpn.EpochStartNotifier) {
		tpn.EpochStartNotifier = notifier.NewEpochStartSubscriptionHandler()
	}
	trieStorageManager := CreateTrieStorageManagerWithPruningStorer(tpn.ShardCoordinator, tpn.EpochStartNotifier)
	tpn.TrieContainer = state.NewDataTriesHolder()
	var stateTrie common.Trie
	tpn.AccntState, stateTrie = CreateAccountsDBWithEnableEpochsHandler(UserAccount, trieStorageManager, tpn.EnableEpochsHandler)
	tpn.AccntStateProposal, _ = CreateAccountsDBWithEnableEpochsHandler(UserAccount, trieStorageManager, tpn.EnableEpochsHandler)
	tpn.TrieContainer.Put([]byte(dataRetriever.UserAccountsUnit.String()), stateTrie)

	peerState, peerTrie := CreateAccountsDBWithEnableEpochsHandler(ValidatorAccount, trieStorageManager, tpn.EnableEpochsHandler)
	tpn.PeerState = &state.PeerAccountsDB{AccountsDB: peerState}
	tpn.TrieContainer.Put([]byte(dataRetriever.PeerAccountsUnit.String()), peerTrie)

	tpn.TrieStorageManagers = make(map[string]common.StorageManager)
	tpn.TrieStorageManagers[dataRetriever.UserAccountsUnit.String()] = trieStorageManager
	tpn.TrieStorageManagers[dataRetriever.PeerAccountsUnit.String()] = trieStorageManager
}

func (tpn *TestProcessorNode) initAccountDBs(store storage.Storer) {
	trieStorageManager, _ := CreateTrieStorageManager(store)
	tpn.TrieContainer = state.NewDataTriesHolder()
	var stateTrie common.Trie
	tpn.AccntState, stateTrie = CreateAccountsDBWithEnableEpochsHandler(UserAccount, trieStorageManager, tpn.EnableEpochsHandler)
	tpn.AccntStateProposal, _ = CreateAccountsDBWithEnableEpochsHandler(UserAccount, trieStorageManager, tpn.EnableEpochsHandler)
	tpn.TrieContainer.Put([]byte(dataRetriever.UserAccountsUnit.String()), stateTrie)

	peerState, peerTrie := CreateAccountsDBWithEnableEpochsHandler(ValidatorAccount, trieStorageManager, tpn.EnableEpochsHandler)
	tpn.PeerState = &state.PeerAccountsDB{AccountsDB: peerState}
	tpn.TrieContainer.Put([]byte(dataRetriever.PeerAccountsUnit.String()), peerTrie)

	tpn.TrieStorageManagers = make(map[string]common.StorageManager)
	tpn.TrieStorageManagers[dataRetriever.UserAccountsUnit.String()] = trieStorageManager
	tpn.TrieStorageManagers[dataRetriever.PeerAccountsUnit.String()] = trieStorageManager
}

func (tpn *TestProcessorNode) initValidatorStatistics() {
	rater, _ := rating.NewBlockSigningRater(tpn.RatingsData, tpn.EnableEpochsHandler)

	if check.IfNil(tpn.NodesSetup) {
		tpn.NodesSetup = &genesisMocks.NodesSetupStub{
			MinNumberOfNodesCalled: func() uint32 {
				return tpn.ShardCoordinator.NumberOfShards() * 2
			},
		}
	}

	arguments := peer.ArgValidatorStatisticsProcessor{
		PeerAdapter:           tpn.PeerState,
		PubkeyConv:            TestValidatorPubkeyConverter,
		NodesCoordinator:      tpn.NodesCoordinator,
		ShardCoordinator:      tpn.ShardCoordinator,
		DataPool:              tpn.DataPool,
		StorageService:        tpn.Storage,
		Marshalizer:           TestMarshalizer,
		Rater:                 rater,
		MaxComputableRounds:   1000,
		RewardsHandler:        tpn.EconomicsData,
		NodesSetup:            tpn.NodesSetup,
		GenesisNonce:          tpn.BlockChain.GetGenesisHeader().GetNonce(),
		EnableEpochsHandler:   tpn.EnableEpochsHandler,
		ProcessConfigsHandler: tpn.ProcessConfigsHandler,
	}

	tpn.ValidatorStatisticsProcessor, _ = peer.NewValidatorStatisticsProcessor(arguments)
}

func (tpn *TestProcessorNode) initGenesisBlocks(args ArgTestProcessorNode) {
	if args.GenesisFile != "" {
		tpn.SmartContractParser, _ = parsing.NewSmartContractsParser(
			args.GenesisFile,
			TestAddressPubkeyConverter,
			&mock.KeyGenMock{},
		)
		tpn.GenesisBlocks = CreateFullGenesisBlocks(
			tpn.AccntState,
			tpn.PeerState,
			tpn.TrieStorageManagers,
			tpn.NodesSetup,
			tpn.ShardCoordinator,
			tpn.Storage,
			tpn.BlockChain,
			tpn.DataPool,
			tpn.EconomicsData,
			&genesisMocks.AccountsParserStub{},
			tpn.SmartContractParser,
			tpn.EnableEpochs,
		)

		err := OnGenesisExecutedBlock(tpn)
		if err != nil {
			log.Error("tpn.initGenesisBlocks: OnGenesisExecutedBlock(tpn)", "err", err)
		}

		return
	}

	if args.WithSync {
		rootHash, err := tpn.AccntState.RootHash()
		if err != nil {
			log.Error("tpn.initGenesisBlocks: AccntState.RootHash()", "err", err)
		}

		tpn.GenesisBlocks = CreateSimpleGenesisBlocks(tpn.ShardCoordinator, rootHash)
		err = OnGenesisExecutedBlock(tpn)
		if err != nil {
			log.Error("tpn.initGenesisBlocks: OnGenesisExecutedBlock(tpn)", "err", err)
		}

		return
	}

	tpn.GenesisBlocks = CreateGenesisBlocks(
		tpn.AccntState,
		tpn.PeerState,
		tpn.TrieStorageManagers,
		TestAddressPubkeyConverter,
		tpn.NodesSetup,
		tpn.ShardCoordinator,
		tpn.Storage,
		tpn.BlockChain,
		TestMarshalizer,
		TestHasher,
		TestUint64Converter,
		tpn.DataPool,
		tpn.EconomicsData,
		tpn.EnableEpochs,
		tpn.ChainParametersHandler,
	)

	err := OnGenesisExecutedBlock(tpn)
	if err != nil {
		log.Error("tpn.initGenesisBlocks: OnGenesisExecutedBlock(tpn)", "err", err)
	}
}

func (tpn *TestProcessorNode) initTestNodeWithArgs(args ArgTestProcessorNode) {
	tpn.AppStatusHandler = args.AppStatusHandler
	if check.IfNil(args.AppStatusHandler) {
		tpn.AppStatusHandler = TestAppStatusHandler
	}

	tpn.StatusMetrics = args.StatusMetrics
	if check.IfNil(args.StatusMetrics) {
		args.StatusMetrics = &testscommon.StatusMetricsStub{}
	}

	roundTime := time.Millisecond * time.Duration(5000)

	tpn.initChainHandler()
	tpn.initHeaderValidator()
	tpn.initRoundHandler(roundTime)

	chainParam := config.ChainParametersByEpochConfig{
		RoundDuration:          uint64(roundTime.Milliseconds()),
		RoundsPerEpoch:         1000,
		MinRoundsBetweenEpochs: 1,
	}
	tpn.ChainParametersHandler = &chainParameters.ChainParametersHandlerStub{
		ChainParametersForEpochCalled: func(_ uint32) (config.ChainParametersByEpochConfig, error) {
			return chainParam, nil
		},
		CurrentChainParametersCalled: func() config.ChainParametersByEpochConfig {
			return chainParam
		},
		AllChainParametersCalled: func() []config.ChainParametersByEpochConfig {
			return []config.ChainParametersByEpochConfig{chainParam}
		},
	}

	tpn.NetworkShardingCollector = mock.NewNetworkShardingCollectorMock()
	if check.IfNil(tpn.EpochNotifier) {
		tpn.EpochStartNotifier = notifier.NewEpochStartSubscriptionHandler()
	}
	tpn.initStorage()
	if check.IfNil(args.TrieStore) {
		tpn.initAccountDBsWithPruningStorer()
	} else {
		tpn.initAccountDBs(args.TrieStore)
	}

	economicsConfig := args.EconomicsConfig
	if economicsConfig == nil {
		economicsConfig = createDefaultEconomicsConfig()
	}

	tpn.initEconomicsData(economicsConfig)
	tpn.initRatingsData()
	tpn.initRequestedItemsHandler()
	tpn.initResolvers()
	tpn.initRequesters()
	tpn.initValidatorStatistics()
	tpn.initGenesisBlocks(args)
	tpn.initBlockTracker()

	strPk := ""
	if !check.IfNil(args.HardforkPk) {
		buff, err := args.HardforkPk.ToByteArray()
		log.LogIfError(err)

		strPk = hex.EncodeToString(buff)
	}
	tpn.initInterceptors(strPk)

	gasMap := wasmConfig.MakeGasMapForTests()
	defaults.FillGasMapInternal(gasMap, 1)
	if args.GasScheduleMap != nil {
		gasMap = args.GasScheduleMap
	}
	vmConfig := getDefaultVMConfig()
	if args.VMConfig != nil {
		vmConfig = args.VMConfig
	}
	tpn.initInnerProcessors(gasMap, vmConfig)

	if check.IfNil(args.TrieStore) {
		var apiBlockchain data.ChainHandler
		if tpn.ShardCoordinator.SelfId() == core.MetachainShardId {
			apiBlockchain, _ = blockchain.NewMetaChain(statusHandlerMock.NewAppStatusHandlerMock())
		} else {
			apiBlockchain, _ = blockchain.NewBlockChain(statusHandlerMock.NewAppStatusHandlerMock())
		}
		argsNewScQueryService := smartContract.ArgsNewSCQueryService{
			VmContainer:              tpn.VMContainer,
			EconomicsFee:             tpn.EconomicsData,
			BlockChainHook:           tpn.BlockchainHook,
			MainBlockChain:           tpn.BlockChain,
			APIBlockChain:            apiBlockchain,
			WasmVMChangeLocker:       tpn.WasmVMChangeLocker,
			Bootstrapper:             tpn.Bootstrapper,
			AllowExternalQueriesChan: common.GetClosedUnbufferedChannel(),
			HistoryRepository:        tpn.HistoryRepository,
			ShardCoordinator:         tpn.ShardCoordinator,
			StorageService:           tpn.Storage,
			Marshaller:               TestMarshaller,
			Hasher:                   TestHasher,
			Uint64ByteSliceConverter: TestUint64Converter,
		}
		tpn.SCQueryService, _ = smartContract.NewSCQueryService(argsNewScQueryService)
	} else if !args.SkipFullSCQueryService {
		log.LogIfError(tpn.createFullSCQueryService(gasMap, vmConfig))
	}

	if args.WithSync {
		tpn.initBlockProcessorWithSync()
	} else {
		tpn.initBlockProcessor()
	}

	tpn.BroadcastMessenger, _ = sposFactory.GetBroadcastMessenger(
		TestMarshalizer,
		TestHasher,
		tpn.MainMessenger,
		tpn.ShardCoordinator,
		tpn.OwnAccount.PeerSigHandler,
		tpn.DataPool.Headers(),
		tpn.DataPool.Proofs(),
		&enableEpochsHandlerMock.EnableEpochsHandlerStub{},
		tpn.ProcessConfigsHandler,
		tpn.MainInterceptorsContainer,
		&testscommon.AlarmSchedulerStub{},
		testscommon.NewKeysHandlerSingleSignerMock(
			tpn.NodeKeys.MainKey.Sk,
			tpn.MainMessenger.ID(),
		),
	)

	if args.WithSync {
		tpn.initBootstrapper()
	}
	tpn.setGenesisBlock()
	tpn.initNode()
	tpn.addHandlersForCounters()
	tpn.addGenesisBlocksIntoStorage()

	if args.GenesisFile != "" {
		tpn.createHeartbeatWithHardforkTrigger()
	}
}

func (tpn *TestProcessorNode) createFullSCQueryService(gasMap map[string]map[string]uint64, vmConfig *config.VirtualMachineConfig) error {
	var vmFactory process.VirtualMachinesContainerFactory

	// Queries must load committed roots independently of in-flight transactions.
	storageManager := tpn.TrieStorageManagers[dataRetriever.UserAccountsUnit.String()]
	queryAccounts, _ := CreateAccountsDBWithEnableEpochsHandler(UserAccount, storageManager, tpn.EnableEpochsHandler)
	gasSchedule := mock.NewGasScheduleNotifierMock(gasMap)
	argsBuiltIn := builtInFunctions.ArgsCreateBuiltInFunctionContainer{
		GasSchedule:               gasSchedule,
		MapDNSAddresses:           make(map[string]struct{}),
		MapDNSV2Addresses:         make(map[string]struct{}),
		Marshalizer:               TestMarshalizer,
		Accounts:                  queryAccounts,
		ShardCoordinator:          tpn.ShardCoordinator,
		EpochNotifier:             tpn.EpochNotifier,
		EnableEpochsHandler:       tpn.EnableEpochsHandler,
		MaxNumNodesInTransferRole: 100,
		GuardedAccountHandler:     tpn.GuardedAccountHandler,
	}
	argsBuiltIn.AutomaticCrawlerAddresses = GenerateOneAddressPerShard(argsBuiltIn.ShardCoordinator)
	builtInFuncFactory, err := builtInFunctions.CreateBuiltInFunctionsFactory(argsBuiltIn)
	if err != nil {
		return err
	}

	smartContractsCache := cacheMocks.NewCacherMock()

	argsHook := hooks.ArgBlockChainHook{
		Accounts:                 queryAccounts,
		PubkeyConv:               TestAddressPubkeyConverter,
		StorageService:           tpn.Storage,
		ShardCoordinator:         tpn.ShardCoordinator,
		Marshalizer:              TestMarshalizer,
		Uint64Converter:          TestUint64Converter,
		BuiltInFunctions:         builtInFuncFactory.BuiltInFunctionContainer(),
		NFTStorageHandler:        builtInFuncFactory.NFTStorageHandler(),
		GlobalSettingsHandler:    builtInFuncFactory.ESDTGlobalSettingsHandler(),
		DataPool:                 tpn.DataPool,
		CompiledSCPool:           smartContractsCache,
		EpochNotifier:            tpn.EpochNotifier,
		EnableEpochsHandler:      tpn.EnableEpochsHandler,
		NilCompiledSCStore:       true,
		GasSchedule:              gasSchedule,
		Counter:                  counters.NewDisabledCounter(),
		MissingTrieNodesNotifier: &testscommon.MissingTrieNodesNotifierStub{},
		EpochStartTrigger:        tpn.EpochStartTrigger,
		RoundHandler:             tpn.RoundHandler,
	}

	isMeta := tpn.ShardCoordinator.SelfId() == core.MetachainShardId
	if isMeta {
		argsHook.BlockChain, err = blockchain.NewMetaChain(statusHandlerMock.NewAppStatusHandlerMock())
	} else {
		argsHook.BlockChain, err = blockchain.NewBlockChain(statusHandlerMock.NewAppStatusHandlerMock())
	}
	if err != nil {
		return err
	}
	blockChainHookImpl, err := hooks.NewBlockChainHookImpl(argsHook)
	if err != nil {
		return err
	}

	if isMeta {
		tpn.EnableEpochs = config.EnableEpochs{}
		sigVerifier, verifierErr := disabled.NewMessageSignVerifier(&mock.KeyGenMock{})
		if verifierErr != nil {
			return verifierErr
		}
		argsNewVmFactory := metaProcess.ArgsNewVMContainerFactory{
			BlockChainHook:      blockChainHookImpl,
			PubkeyConv:          argsHook.PubkeyConv,
			Economics:           tpn.EconomicsData,
			MessageSignVerifier: sigVerifier,
			GasSchedule:         gasSchedule,
			NodesConfigProvider: tpn.NodesSetup,
			Hasher:              TestHasher,
			Marshalizer:         TestMarshalizer,
			SystemSCConfig: &config.SystemSmartContractsConfig{
				ESDTSystemSCConfig: config.ESDTSystemSCConfig{
					BaseIssuingCost: "1000",
					OwnerAddress:    "aaaaaa",
				},
				GovernanceSystemSCConfig: config.GovernanceSystemSCConfig{
					V1: config.GovernanceSystemSCConfigV1{
						ProposalCost:     "500",
						NumNodes:         100,
						MinQuorum:        50,
						MinPassThreshold: 50,
						MinVetoThreshold: 50,
					},
					Active: config.GovernanceSystemSCConfigActive{
						ProposalCost:     "500",
						MinQuorum:        0.5,
						MinPassThreshold: 0.5,
						MinVetoThreshold: 0.5,
						LostProposalFee:  "1",
					},
					OwnerAddress:                 DelegationManagerConfigChangeAddress,
					MaxVotingDelayPeriodInEpochs: 30,
				},
				StakingSystemSCConfig: config.StakingSystemSCConfig{
					GenesisNodePrice:                     "1000",
					UnJailValue:                          "10",
					MinStepValue:                         "10",
					MinStakeValue:                        "1",
					UnBondPeriod:                         1,
					UnBondPeriodSupernova:                2,
					UnBondPeriodInEpochs:                 1,
					NumRoundsWithoutBleed:                1,
					MaximumPercentageToBleed:             1,
					BleedPercentagePerRound:              1,
					MaxNumberOfNodesForStake:             100,
					ActivateBLSPubKeyMessageVerification: false,
					MinUnstakeTokensValue:                "1",
					StakeLimitPercentage:                 100.0,
					NodeLimitPercentage:                  100.0,
				},
				DelegationManagerSystemSCConfig: config.DelegationManagerSystemSCConfig{
					MinCreationDeposit:  "100",
					MinStakeAmount:      "100",
					ConfigChangeAddress: DelegationManagerConfigChangeAddress,
				},
				DelegationSystemSCConfig: config.DelegationSystemSCConfig{
					MinServiceFee: 0,
					MaxServiceFee: 100000,
				},
				SoftAuctionConfig: config.SoftAuctionConfig{
					TopUpStep:             "10",
					MinTopUp:              "1",
					MaxTopUp:              "32000000",
					MaxNumberOfIterations: 100000,
				},
			},
			ValidatorAccountsDB: tpn.PeerState,
			UserAccountsDB:      queryAccounts,
			ChanceComputer:      tpn.NodesCoordinator,
			ShardCoordinator:    tpn.ShardCoordinator,
			EnableEpochsHandler: tpn.EnableEpochsHandler,
			EnableRoundsHandler: tpn.EnableRoundsHandler,
			NodesCoordinator:    tpn.NodesCoordinator,
		}
		tpn.EpochNotifier.CheckEpoch(&testscommon.HeaderHandlerStub{
			EpochField: tpn.EnableEpochs.DelegationSmartContractEnableEpoch,
		})
		vmFactory, err = metaProcess.NewVMContainerFactory(argsNewVmFactory)
	} else {
		esdtTransferParser, parserErr := parsers.NewESDTTransferParserWithEnableEpochs(TestMarshalizer, tpn.EnableEpochsHandler)
		if parserErr != nil {
			return parserErr
		}
		argsNewVMFactory := shard.ArgVMContainerFactory{
			Config:              *vmConfig,
			BlockChainHook:      blockChainHookImpl,
			BuiltInFunctions:    argsHook.BuiltInFunctions,
			BlockGasLimit:       tpn.EconomicsData.MaxGasLimitPerBlock(tpn.ShardCoordinator.SelfId()),
			GasSchedule:         gasSchedule,
			EpochNotifier:       tpn.EpochNotifier,
			EnableEpochsHandler: tpn.EnableEpochsHandler,
			WasmVMChangeLocker:  tpn.WasmVMChangeLocker,
			ESDTTransferParser:  esdtTransferParser,
			Hasher:              TestHasher,
			PubKeyConverter:     TestAddressPubkeyConverter,
		}
		vmFactory, err = shard.NewVMContainerFactory(argsNewVMFactory)
	}
	if err != nil {
		return err
	}
	vmContainer, err := vmFactory.Create()
	if err != nil {
		return err
	}
	err = builtInFuncFactory.SetPayableHandler(vmFactory.BlockChainHookImpl())
	if err != nil {
		return errors.Join(err, vmContainer.Close())
	}

	argsNewScQueryService := smartContract.ArgsNewSCQueryService{
		VmContainer:              vmContainer,
		EconomicsFee:             tpn.EconomicsData,
		BlockChainHook:           vmFactory.BlockChainHookImpl(),
		MainBlockChain:           tpn.BlockChain,
		APIBlockChain:            argsHook.BlockChain,
		WasmVMChangeLocker:       tpn.WasmVMChangeLocker,
		Bootstrapper:             tpn.Bootstrapper,
		AllowExternalQueriesChan: common.GetClosedUnbufferedChannel(),
		HistoryRepository:        tpn.HistoryRepository,
		ShardCoordinator:         tpn.ShardCoordinator,
		StorageService:           tpn.Storage,
		Marshaller:               TestMarshaller,
		Hasher:                   TestHasher,
		Uint64ByteSliceConverter: TestUint64Converter,
	}
	service, err := smartContract.NewSCQueryService(argsNewScQueryService)
	if err != nil {
		return errors.Join(err, vmContainer.Close())
	}
	tpn.SCQueryService = service
	return nil
}

// InitializeProcessors will reinitialize processors
func (tpn *TestProcessorNode) InitializeProcessors(gasMap map[string]map[string]uint64) {
	tpn.initValidatorStatistics()
	tpn.initBlockTracker()
	tpn.initInnerProcessors(gasMap, getDefaultVMConfig())
	var apiBlockchain data.ChainHandler
	if tpn.ShardCoordinator.SelfId() == core.MetachainShardId {
		apiBlockchain, _ = blockchain.NewMetaChain(statusHandlerMock.NewAppStatusHandlerMock())
	} else {
		apiBlockchain, _ = blockchain.NewBlockChain(statusHandlerMock.NewAppStatusHandlerMock())
	}
	argsNewScQueryService := smartContract.ArgsNewSCQueryService{
		VmContainer:              tpn.VMContainer,
		EconomicsFee:             tpn.EconomicsData,
		BlockChainHook:           tpn.BlockchainHook,
		MainBlockChain:           tpn.BlockChain,
		APIBlockChain:            apiBlockchain,
		WasmVMChangeLocker:       tpn.WasmVMChangeLocker,
		Bootstrapper:             tpn.Bootstrapper,
		AllowExternalQueriesChan: common.GetClosedUnbufferedChannel(),
		HistoryRepository:        tpn.HistoryRepository,
		ShardCoordinator:         tpn.ShardCoordinator,
		StorageService:           tpn.Storage,
		Marshaller:               TestMarshaller,
		Hasher:                   TestHasher,
		Uint64ByteSliceConverter: TestUint64Converter,
	}
	tpn.SCQueryService, _ = smartContract.NewSCQueryService(argsNewScQueryService)
	tpn.initBlockProcessor()
	tpn.BroadcastMessenger, _ = sposFactory.GetBroadcastMessenger(
		TestMarshalizer,
		TestHasher,
		tpn.MainMessenger,
		tpn.ShardCoordinator,
		tpn.OwnAccount.PeerSigHandler,
		tpn.DataPool.Headers(),
		tpn.DataPool.Proofs(),
		&enableEpochsHandlerMock.EnableEpochsHandlerStub{},
		tpn.ProcessConfigsHandler,
		tpn.MainInterceptorsContainer,
		&testscommon.AlarmSchedulerStub{},
		testscommon.NewKeysHandlerSingleSignerMock(
			tpn.NodeKeys.MainKey.Sk,
			tpn.MainMessenger.ID(),
		),
	)
	tpn.setGenesisBlock()
	tpn.initNode()
	tpn.addHandlersForCounters()
	tpn.addGenesisBlocksIntoStorage()
}

func (tpn *TestProcessorNode) initDataPools() {
	tpn.ProofsPool = proofscache.NewProofsPool(3, 100)
	tpn.DataPool = dataRetrieverMock.CreatePoolsHolderWithProofsPool(1, tpn.ShardCoordinator.SelfId(), tpn.ProofsPool)
	cacherCfg := storageunit.CacheConfig{Capacity: 10000, Type: storageunit.LRUCache, Shards: 1}
	suCache, _ := storageunit.NewCache(cacherCfg)
	tpn.WhiteListHandler, _ = interceptors.NewWhiteListDataVerifier(suCache, whiteListRequestTTL)

	cacherVerifiedCfg := storageunit.CacheConfig{Capacity: 5000, Type: storageunit.LRUCache, Shards: 1}
	cacheVerified, _ := storageunit.NewCache(cacherVerifiedCfg)
	tpn.WhiteListerVerifiedTxs, _ = interceptors.NewWhiteListDataVerifier(cacheVerified, 0)
}

func (tpn *TestProcessorNode) initStorage() {
	tpn.Storage = CreateStore(tpn.ShardCoordinator.NumberOfShards())
}

func (tpn *TestProcessorNode) initChainHandler() {
	if tpn.ShardCoordinator.SelfId() == core.MetachainShardId {
		tpn.BlockChain = CreateMetaChain()
	} else {
		tpn.BlockChain = CreateShardChain()
	}
}

func (tpn *TestProcessorNode) initEconomicsData(economicsConfig *config.EconomicsConfig) {
	tpn.EnableEpochs.PenalizedTooMuchGasEnableEpoch = 0
	pubKeyConv, _ := pubkeyConverter.NewBech32PubkeyConverter(32, "erd")
	argsNewEconomicsData := economics.ArgsNewEconomicsData{
		Economics:           economicsConfig,
		ChainParamsHandler:  tpn.ChainParametersHandler,
		EpochNotifier:       tpn.EpochNotifier,
		EnableEpochsHandler: tpn.EnableEpochsHandler,
		TxVersionChecker:    &testscommon.TxVersionCheckerStub{},
		PubkeyConverter:     pubKeyConv,
		ShardCoordinator:    tpn.ShardCoordinator,
	}
	economicsData, _ := economics.NewEconomicsData(argsNewEconomicsData)
	tpn.EconomicsData = economics.NewTestEconomicsData(economicsData)
}

func createDefaultEconomicsConfig() *config.EconomicsConfig {
	maxGasLimitPerBlock := strconv.FormatUint(MaxGasLimitPerBlock, 10)
	minGasPrice := strconv.FormatUint(MinTxGasPrice, 10)
	minGasLimit := strconv.FormatUint(MinTxGasLimit, 10)

	return &config.EconomicsConfig{
		GlobalSettings: config.GlobalSettings{
			GenesisTotalSupply: "2000000000000000000000",
			MinimumInflation:   0,
			YearSettings: []*config.YearSetting{
				{
					Year:             1,
					MaximumInflation: 0.01,
				},
			},
		},
		RewardsSettings: config.RewardsSettings{
			RewardsConfigByEpoch: []config.EpochRewardSettings{
				{
					LeaderPercentage:                 0.1,
					DeveloperPercentage:              0.1,
					ProtocolSustainabilityAddress:    testProtocolSustainabilityAddress,
					TopUpFactor:                      0.25,
					TopUpGradientPoint:               "300000000000000000000",
					ProtocolSustainabilityPercentage: 0.1,
					EcosystemGrowthPercentage:        0.0,
					EcosystemGrowthAddress:           testProtocolSustainabilityAddress,
					GrowthDividendPercentage:         0.0,
					GrowthDividendAddress:            testProtocolSustainabilityAddress,
				},
			},
		},
		FeeSettings: config.FeeSettings{
			GasLimitSettings: []config.GasLimitSetting{
				{
					MaxGasLimitPerBlock:         maxGasLimitPerBlock,
					MaxGasLimitPerMiniBlock:     maxGasLimitPerBlock,
					MaxGasLimitPerMetaBlock:     maxGasLimitPerBlock,
					MaxGasLimitPerMetaMiniBlock: maxGasLimitPerBlock,
					MaxGasLimitPerTx:            maxGasLimitPerBlock,
					MinGasLimit:                 minGasLimit,
					ExtraGasLimitGuardedTx:      "50000",
					MaxGasHigherFactorAccepted:  "10",
				},
			},
			MinGasPrice:                       minGasPrice,
			GasPerDataByte:                    "1",
			GasPriceModifier:                  0.01,
			MaxGasPriceSetGuardian:            "2000000000",
			BlockCapacityOverestimationFactor: 200,
		},
	}
}

func (tpn *TestProcessorNode) initRatingsData() {
	if tpn.RatingsData == nil {
		tpn.RatingsData = CreateRatingsData()
	}
}

// CreateRatingsData creates a mock RatingsData object
func CreateRatingsData() *rating.RatingsData {
	ratingsConfig := config.RatingsConfig{
		ShardChain: config.ShardChain{
			RatingStepsByEpoch: []config.RatingSteps{
				{
					HoursToMaxRatingFromStartRating: 50,
					ProposerValidatorImportance:     1,
					ProposerDecreaseFactor:          -4,
					ValidatorDecreaseFactor:         -4,
					ConsecutiveMissedBlocksPenalty:  1.1,
				},
			},
		},
		MetaChain: config.MetaChain{
			RatingStepsByEpoch: []config.RatingSteps{
				{
					HoursToMaxRatingFromStartRating: 50,
					ProposerValidatorImportance:     1,
					ProposerDecreaseFactor:          -4,
					ValidatorDecreaseFactor:         -4,
					ConsecutiveMissedBlocksPenalty:  1.1,
				},
			},
		},
		General: config.General{
			StartRating:           500000,
			MaxRating:             1000000,
			MinRating:             1,
			SignedBlocksThreshold: 0.025,
			SelectionChances: []*config.SelectionChance{
				{
					MaxThreshold:  0,
					ChancePercent: 5,
				},
				{
					MaxThreshold:  100000,
					ChancePercent: 0,
				},
				{
					MaxThreshold:  200000,
					ChancePercent: 16,
				},
				{
					MaxThreshold:  300000,
					ChancePercent: 17,
				},
				{
					MaxThreshold:  400000,
					ChancePercent: 18,
				},
				{
					MaxThreshold:  500000,
					ChancePercent: 19,
				},
				{
					MaxThreshold:  600000,
					ChancePercent: 20,
				},
				{
					MaxThreshold:  700000,
					ChancePercent: 21,
				},
				{
					MaxThreshold:  800000,
					ChancePercent: 22,
				},
				{
					MaxThreshold:  900000,
					ChancePercent: 23,
				},
				{
					MaxThreshold:  1000000,
					ChancePercent: 24,
				},
			},
		},
	}

	ratingDataArgs := rating.RatingsDataArg{
		Config:                ratingsConfig,
		ChainParametersHolder: &chainParameters.ChainParametersHolderMock{},
		EpochNotifier:         &epochNotifier.EpochNotifierStub{},
	}

	ratingsData, _ := rating.NewRatingsData(ratingDataArgs)
	return ratingsData
}

func (tpn *TestProcessorNode) initInterceptors(heartbeatPk string) {
	var err error
	tpn.BlockBlackListHandler = cache.NewTimeCache(TimeSpanForBadHeaders)
	if check.IfNil(tpn.EpochStartNotifier) {
		tpn.EpochStartNotifier = notifier.NewEpochStartSubscriptionHandler()
	}

	if tpn.EpochNotifier == nil {
		tpn.EpochNotifier = forking.NewGenericEpochNotifier()
	}
	if tpn.EnableEpochsHandler == nil {
		tpn.EnableEpochsHandler, _ = enablers.NewEnableEpochsHandler(CreateEnableEpochsConfig(), tpn.EpochNotifier)
	}
	coreComponents := getDefaultCoreComponents(tpn.EnableEpochsHandler, tpn.EnableRoundsHandler, tpn.EpochNotifier)
	coreComponents.InternalMarshalizerField = TestMarshalizer
	coreComponents.TxMarshalizerField = TestTxSignMarshalizer
	coreComponents.HasherField = TestHasher
	coreComponents.Uint64ByteSliceConverterField = TestUint64Converter
	coreComponents.ChainIdCalled = func() string {
		return string(tpn.ChainID)
	}
	coreComponents.MinTransactionVersionCalled = func() uint32 {
		return tpn.MinTransactionVersion
	}
	coreComponents.TxVersionCheckField = versioning.NewTxVersionChecker(tpn.MinTransactionVersion)
	coreComponents.EnableEpochsHandlerField = tpn.EnableEpochsHandler
	coreComponents.EpochNotifierField = tpn.EpochNotifier
	coreComponents.RoundNotifierField = tpn.RoundNotifier
	coreComponents.EconomicsDataField = tpn.EconomicsData

	cryptoComponents := GetDefaultCryptoComponents()
	cryptoComponents.PubKey = nil
	cryptoComponents.BlockSig = tpn.OwnAccount.BlockSingleSigner
	cryptoComponents.TxSig = tpn.OwnAccount.SingleSigner
	cryptoComponents.MultiSigContainer = cryptoMocks.NewMultiSignerContainerMock(TestMultiSig)
	cryptoComponents.BlKeyGen = tpn.OwnAccount.KeygenBlockSign
	cryptoComponents.TxKeyGen = tpn.OwnAccount.KeygenTxSign
	accountAuthorizer, authErr := accountAuthentication.NewAuthorizer(cryptoComponents.AccountSignatureRegistry(), tpn.EnableEpochsHandler, tpn.GuardedAccountHandler, tpn.ChainID)
	if authErr != nil {
		log.Error("cannot create account authorizer", "error", authErr)
		return
	}

	interceptorDataVerifierArgs := interceptorsFactory.InterceptedDataVerifierFactoryArgs{
		InterceptedDataVerifierConfig: config.InterceptedDataVerifierConfig{
			EnableCaching: false,
		},
	}

	if tpn.ShardCoordinator.SelfId() == core.MetachainShardId {
		argsEpochStart := &metachain.ArgsNewMetaEpochStartTrigger{
			GenesisTime:            tpn.RoundHandler.TimeStamp(),
			Settings:               &config.EpochStartConfig{},
			Epoch:                  0,
			EpochStartNotifier:     tpn.EpochStartNotifier,
			Storage:                tpn.Storage,
			Marshalizer:            TestMarshalizer,
			Hasher:                 TestHasher,
			AppStatusHandler:       &statusHandlerMock.AppStatusHandlerStub{},
			DataPool:               tpn.DataPool,
			ChainParametersHandler: tpn.ChainParametersHandler,
		}
		epochStartTrigger, _ := metachain.NewEpochStartTrigger(argsEpochStart)
		tpn.EpochStartTrigger = &metachain.TestTrigger{}
		tpn.EpochStartTrigger.SetTrigger(epochStartTrigger)
		providedHardforkPk := tpn.createHardforkTrigger(heartbeatPk)
		coreComponents.HardforkTriggerPubKeyField = providedHardforkPk

		metaInterceptorContainerFactoryArgs := interceptorscontainer.CommonInterceptorsContainerFactoryArgs{
			AccountAuthorizer:                       accountAuthorizer,
			CoreComponents:                          coreComponents,
			CryptoComponents:                        cryptoComponents,
			Accounts:                                tpn.AccntState,
			ShardCoordinator:                        tpn.ShardCoordinator,
			NodesCoordinator:                        tpn.NodesCoordinator,
			MainMessenger:                           tpn.MainMessenger,
			FullArchiveMessenger:                    tpn.FullArchiveMessenger,
			Store:                                   tpn.Storage,
			DataPool:                                tpn.DataPool,
			MaxTxNonceDeltaAllowed:                  common.MaxTxNonceDeltaAllowed,
			TxFeeHandler:                            tpn.EconomicsData,
			BlockBlackList:                          tpn.BlockBlackListHandler,
			HeaderSigVerifier:                       tpn.HeaderSigVerifier,
			HeaderIntegrityVerifier:                 tpn.HeaderIntegrityVerifier,
			ValidityAttester:                        tpn.BlockTracker,
			EpochStartTrigger:                       tpn.EpochStartTrigger,
			WhiteListHandler:                        tpn.WhiteListHandler,
			WhiteListerVerifiedTxs:                  tpn.WhiteListerVerifiedTxs,
			AntifloodHandler:                        &mock.NilAntifloodHandler{},
			ArgumentsParser:                         smartContract.NewArgumentParser(),
			PreferredPeersHolder:                    &p2pmocks.PeersHolderStub{},
			SizeCheckDelta:                          sizeCheckDelta,
			RequestHandler:                          tpn.RequestHandler,
			PeerSignatureHandler:                    &processMock.PeerSignatureHandlerStub{},
			SignaturesHandler:                       &processMock.SignaturesHandlerStub{},
			HeartbeatExpiryTimespanInSec:            30,
			PeerAuthenticationTimeBetweenSendsInSec: 60,
			MaxAllowedTrieNodeChunks:                10,
			TrieNodeChunksInactivityTimeout:         10 * time.Second,
			MainPeerShardMapper:                     tpn.MainPeerShardMapper,
			FullArchivePeerShardMapper:              tpn.FullArchivePeerShardMapper,
			HardforkTrigger:                         tpn.HardforkTrigger,
			NodeOperationMode:                       tpn.NodeOperationMode,
			InterceptedDataVerifierFactory:          interceptorsFactory.NewInterceptedDataVerifierFactory(interceptorDataVerifierArgs),
			Config: config.Config{
				InterceptedDataVerifier: config.InterceptedDataVerifierConfig{
					CacheSpanInSec:   1,
					CacheExpiryInSec: 1,
				},
			},
		}
		interceptorContainerFactory, _ := interceptorscontainer.NewMetaInterceptorsContainerFactory(metaInterceptorContainerFactoryArgs)

		tpn.MainInterceptorsContainer, tpn.FullArchiveInterceptorsContainer, err = interceptorContainerFactory.Create()
		if err != nil {
			log.Debug("interceptor container factory Create", "error", err.Error())
		}
	} else {
		argsPeerMiniBlocksSyncer := shardchain.ArgPeerMiniBlockSyncer{
			MiniBlocksPool:     tpn.DataPool.MiniBlocks(),
			ValidatorsInfoPool: tpn.DataPool.ValidatorsInfo(),
			RequestHandler:     tpn.RequestHandler,
		}
		peerMiniBlockSyncer, _ := shardchain.NewPeerMiniBlockSyncer(argsPeerMiniBlocksSyncer)
		argsShardEpochStart := &shardchain.ArgsShardEpochStartTrigger{
			Marshalizer:           TestMarshalizer,
			Hasher:                TestHasher,
			HeaderValidator:       tpn.HeaderValidator,
			Uint64Converter:       TestUint64Converter,
			DataPool:              tpn.DataPool,
			Storage:               tpn.Storage,
			RequestHandler:        tpn.RequestHandler,
			ShardID:               tpn.ShardCoordinator.SelfId(),
			Epoch:                 0,
			Validity:              1,
			Finality:              1,
			EpochStartNotifier:    tpn.EpochStartNotifier,
			PeerMiniBlocksSyncer:  peerMiniBlockSyncer,
			RoundHandler:          tpn.RoundHandler,
			AppStatusHandler:      &statusHandlerMock.AppStatusHandlerStub{},
			EnableEpochsHandler:   tpn.EnableEpochsHandler,
			ProcessConfigsHandler: &testscommon.ProcessConfigsHandlerStub{},
		}
		epochStartTrigger, _ := shardchain.NewEpochStartTrigger(argsShardEpochStart)
		tpn.EpochStartTrigger = &shardchain.TestTrigger{}
		tpn.EpochStartTrigger.SetTrigger(epochStartTrigger)
		providedHardforkPk := tpn.createHardforkTrigger(heartbeatPk)
		coreComponents.HardforkTriggerPubKeyField = providedHardforkPk

		shardIntereptorContainerFactoryArgs := interceptorscontainer.CommonInterceptorsContainerFactoryArgs{
			AccountAuthorizer:                       accountAuthorizer,
			CoreComponents:                          coreComponents,
			CryptoComponents:                        cryptoComponents,
			Accounts:                                tpn.AccntState,
			ShardCoordinator:                        tpn.ShardCoordinator,
			NodesCoordinator:                        tpn.NodesCoordinator,
			MainMessenger:                           tpn.MainMessenger,
			FullArchiveMessenger:                    tpn.FullArchiveMessenger,
			Store:                                   tpn.Storage,
			DataPool:                                tpn.DataPool,
			MaxTxNonceDeltaAllowed:                  common.MaxTxNonceDeltaAllowed,
			TxFeeHandler:                            tpn.EconomicsData,
			BlockBlackList:                          tpn.BlockBlackListHandler,
			HeaderSigVerifier:                       tpn.HeaderSigVerifier,
			HeaderIntegrityVerifier:                 tpn.HeaderIntegrityVerifier,
			ValidityAttester:                        tpn.BlockTracker,
			EpochStartTrigger:                       tpn.EpochStartTrigger,
			WhiteListHandler:                        tpn.WhiteListHandler,
			WhiteListerVerifiedTxs:                  tpn.WhiteListerVerifiedTxs,
			AntifloodHandler:                        &mock.NilAntifloodHandler{},
			ArgumentsParser:                         smartContract.NewArgumentParser(),
			PreferredPeersHolder:                    &p2pmocks.PeersHolderStub{},
			SizeCheckDelta:                          sizeCheckDelta,
			RequestHandler:                          tpn.RequestHandler,
			PeerSignatureHandler:                    &processMock.PeerSignatureHandlerStub{},
			SignaturesHandler:                       &processMock.SignaturesHandlerStub{},
			HeartbeatExpiryTimespanInSec:            30,
			PeerAuthenticationTimeBetweenSendsInSec: 60,
			MaxAllowedTrieNodeChunks:                10,
			TrieNodeChunksInactivityTimeout:         10 * time.Second,
			MainPeerShardMapper:                     tpn.MainPeerShardMapper,
			FullArchivePeerShardMapper:              tpn.FullArchivePeerShardMapper,
			HardforkTrigger:                         tpn.HardforkTrigger,
			NodeOperationMode:                       tpn.NodeOperationMode,
			InterceptedDataVerifierFactory:          interceptorsFactory.NewInterceptedDataVerifierFactory(interceptorDataVerifierArgs),
			Config: config.Config{
				InterceptedDataVerifier: config.InterceptedDataVerifierConfig{
					CacheSpanInSec:   1,
					CacheExpiryInSec: 1,
				},
			},
		}

		interceptorContainerFactory, _ := interceptorscontainer.NewShardInterceptorsContainerFactory(shardIntereptorContainerFactoryArgs)

		tpn.MainInterceptorsContainer, tpn.FullArchiveInterceptorsContainer, err = interceptorContainerFactory.Create()
		if err != nil {
			fmt.Println(err.Error())
		}
	}
}

func (tpn *TestProcessorNode) createHardforkTrigger(heartbeatPk string) []byte {
	pkBytes, _ := tpn.NodeKeys.MainKey.Pk.ToByteArray()
	argHardforkTrigger := trigger.ArgHardforkTrigger{
		TriggerPubKeyBytes:        pkBytes,
		Enabled:                   true,
		EnabledAuthenticated:      true,
		ArgumentParser:            smartContract.NewArgumentParser(),
		EpochProvider:             tpn.EpochStartTrigger,
		ExportFactoryHandler:      &mock.ExportFactoryHandlerStub{},
		CloseAfterExportInMinutes: 5,
		ChanStopNodeProcess:       make(chan endProcess.ArgEndProcess),
		EpochConfirmedNotifier:    tpn.EpochStartNotifier,
		SelfPubKeyBytes:           pkBytes,
		ImportStartHandler:        &mock.ImportStartHandlerStub{},
		RoundHandler:              &mock.RoundHandlerMock{},
		EnableEpochsHandler:       &enableEpochsHandlerMock.EnableEpochsHandlerStub{},
		EnableRoundsHandler:       &testscommon.EnableRoundsHandlerStub{},
	}

	var err error
	if len(heartbeatPk) > 0 {
		argHardforkTrigger.TriggerPubKeyBytes, err = hex.DecodeString(heartbeatPk)
		log.LogIfError(err)
	}
	tpn.HardforkTrigger, err = trigger.NewTrigger(argHardforkTrigger)
	log.LogIfError(err)

	return argHardforkTrigger.TriggerPubKeyBytes
}

func (tpn *TestProcessorNode) initResolvers() {
	dataPacker, _ := partitioning.NewSimpleDataPacker(TestMarshalizer)

	consensusTopic := common.ConsensusTopic + tpn.ShardCoordinator.CommunicationIdentifier(tpn.ShardCoordinator.SelfId())
	_ = tpn.MainMessenger.CreateTopic(consensusTopic, true)
	_ = tpn.FullArchiveMessenger.CreateTopic(consensusTopic, true)
	payloadValidator, _ := validator.NewPeerAuthenticationPayloadValidator(60)
	preferredPeersHolder, _ := p2pFactory.NewPeersHolder([]string{})
	fullArchivePreferredPeersHolder, _ := p2pFactory.NewPeersHolder([]string{})

	resolverContainerFactory := resolverscontainer.FactoryArgs{
		ShardCoordinator:                tpn.ShardCoordinator,
		MainMessenger:                   tpn.MainMessenger,
		FullArchiveMessenger:            tpn.FullArchiveMessenger,
		Store:                           tpn.Storage,
		Marshalizer:                     TestMarshalizer,
		DataPools:                       tpn.DataPool,
		Uint64ByteSliceConverter:        TestUint64Converter,
		DataPacker:                      dataPacker,
		TriesContainer:                  tpn.TrieContainer,
		SizeCheckDelta:                  100,
		InputAntifloodHandler:           &mock.NilAntifloodHandler{},
		OutputAntifloodHandler:          &mock.NilAntifloodHandler{},
		MainPreferredPeersHolder:        preferredPeersHolder,
		FullArchivePreferredPeersHolder: fullArchivePreferredPeersHolder,
		PayloadValidator:                payloadValidator,
		AntifloodConfigsHandler: &testscommon.AntifloodConfigsHandlerStub{
			GetCurrentConfigCalled: func() config.AntifloodConfigByRound {
				return config.AntifloodConfigByRound{
					NumConcurrentResolverJobs:           10,
					NumConcurrentResolvingTrieNodesJobs: 3,
				}
			},
		},
	}

	var err error
	if tpn.ShardCoordinator.SelfId() == core.MetachainShardId {
		resolversContainerFactory, _ := resolverscontainer.NewMetaResolversContainerFactory(resolverContainerFactory)

		tpn.ResolversContainer, err = resolversContainerFactory.Create()
		log.LogIfError(err)
	} else {
		resolversContainerFactory, _ := resolverscontainer.NewShardResolversContainerFactory(resolverContainerFactory)

		tpn.ResolversContainer, err = resolversContainerFactory.Create()
		log.LogIfError(err)
	}
}

func (tpn *TestProcessorNode) initRequesters() {
	requestersContainerFactoryArgs := requesterscontainer.FactoryArgs{
		RequesterConfig: config.RequesterConfig{
			NumCrossShardPeers:  2,
			NumTotalPeers:       3,
			NumFullHistoryPeers: 3,
		},
		ShardCoordinator:                tpn.ShardCoordinator,
		MainMessenger:                   tpn.MainMessenger,
		FullArchiveMessenger:            tpn.FullArchiveMessenger,
		Marshaller:                      TestMarshaller,
		Uint64ByteSliceConverter:        TestUint64Converter,
		OutputAntifloodHandler:          &mock.NilAntifloodHandler{},
		CurrentNetworkEpochProvider:     tpn.EpochProvider,
		MainPreferredPeersHolder:        &p2pmocks.PeersHolderStub{},
		FullArchivePreferredPeersHolder: &p2pmocks.PeersHolderStub{},
		PeersRatingHandler:              tpn.PeersRatingHandler,
		SizeCheckDelta:                  0,
		EnableEpochsHandler:             tpn.EnableEpochsHandler,
	}

	if tpn.ShardCoordinator.SelfId() == core.MetachainShardId {
		tpn.createMetaRequestersContainer(requestersContainerFactoryArgs)
	} else {
		tpn.createShardRequestersContainer(requestersContainerFactoryArgs)
	}

	tpn.RequestersFinder, _ = containers.NewRequestersFinder(tpn.RequestersContainer, tpn.ShardCoordinator)
	tpn.RequestHandler, _ = requestHandlers.NewResolverRequestHandler(
		tpn.RequestersFinder,
		tpn.RequestedItemsHandler,
		tpn.WhiteListHandler,
		100,
		tpn.ShardCoordinator.SelfId(),
		time.Second,
		time.Millisecond,
	)
}

func (tpn *TestProcessorNode) createMetaRequestersContainer(args requesterscontainer.FactoryArgs) {
	requestersContainerFactory, _ := requesterscontainer.NewMetaRequestersContainerFactory(args)

	var err error
	tpn.RequestersContainer, err = requestersContainerFactory.Create()
	log.LogIfError(err)
}

func (tpn *TestProcessorNode) createShardRequestersContainer(args requesterscontainer.FactoryArgs) {
	requestersContainerFactory, _ := requesterscontainer.NewShardRequestersContainerFactory(args)

	var err error
	tpn.RequestersContainer, err = requestersContainerFactory.Create()
	log.LogIfError(err)
}

func (tpn *TestProcessorNode) initInnerProcessors(gasMap map[string]map[string]uint64, vmConfig *config.VirtualMachineConfig) {
	if tpn.ShardCoordinator.SelfId() == core.MetachainShardId {
		tpn.initMetaInnerProcessors(gasMap)
		return
	}

	if tpn.ValidatorStatisticsProcessor == nil {
		tpn.ValidatorStatisticsProcessor = &testscommon.ValidatorStatisticsProcessorStub{
			UpdatePeerStateCalled: func(header data.MetaHeaderHandler) ([]byte, error) {
				return []byte("validator statistics root hash"), nil
			},
		}
	}

	argsFactory := shard.ArgsNewIntermediateProcessorsContainerFactory{
		ShardCoordinator:        tpn.ShardCoordinator,
		Marshalizer:             TestMarshalizer,
		Hasher:                  TestHasher,
		PubkeyConverter:         TestAddressPubkeyConverter,
		Store:                   tpn.Storage,
		PoolsHolder:             tpn.DataPool,
		EconomicsFee:            tpn.EconomicsData,
		EnableEpochsHandler:     tpn.EnableEpochsHandler,
		TxExecutionOrderHandler: tpn.TxExecutionOrderHandler,
	}
	interimProcFactory, _ := shard.NewIntermediateProcessorsContainerFactory(argsFactory)

	tpn.InterimProcContainer, _ = interimProcFactory.Create()
	argsNewIntermediateResultsProc := postprocess.ArgsNewIntermediateResultsProcessor{
		Hasher:                  TestHasher,
		Marshalizer:             TestMarshalizer,
		Coordinator:             tpn.ShardCoordinator,
		PubkeyConv:              TestAddressPubkeyConverter,
		Store:                   tpn.Storage,
		BlockType:               dataBlock.SmartContractResultBlock,
		CurrTxs:                 tpn.DataPool.CurrentBlockTxs(),
		EconomicsFee:            tpn.EconomicsData,
		EnableEpochsHandler:     tpn.EnableEpochsHandler,
		TxExecutionOrderHandler: tpn.TxExecutionOrderHandler,
	}
	tpn.ScrForwarder, _ = postprocess.NewTestIntermediateResultsProcessor(argsNewIntermediateResultsProc)

	tpn.InterimProcContainer.Remove(dataBlock.SmartContractResultBlock)
	_ = tpn.InterimProcContainer.Add(dataBlock.SmartContractResultBlock, tpn.ScrForwarder)

	tpn.RewardsProcessor, _ = rewardTransaction.NewRewardTxProcessor(
		tpn.AccntState,
		TestAddressPubkeyConverter,
		tpn.ShardCoordinator,
		TestMarshalizer,
		TestHasher,
	)

	mapDNSAddresses := make(map[string]struct{})
	if !check.IfNil(tpn.SmartContractParser) {
		mapDNSAddresses, _ = tpn.SmartContractParser.GetDeployedSCAddresses(genesis.DNSType)
	}

	gasSchedule := mock.NewGasScheduleNotifierMock(gasMap)
	argsBuiltIn := builtInFunctions.ArgsCreateBuiltInFunctionContainer{
		GasSchedule:               gasSchedule,
		MapDNSAddresses:           mapDNSAddresses,
		MapDNSV2Addresses:         mapDNSAddresses,
		Marshalizer:               TestMarshalizer,
		Accounts:                  tpn.AccntState,
		ShardCoordinator:          tpn.ShardCoordinator,
		EpochNotifier:             tpn.EpochNotifier,
		EnableEpochsHandler:       tpn.EnableEpochsHandler,
		MaxNumNodesInTransferRole: 100,
		GuardedAccountHandler:     tpn.GuardedAccountHandler,
	}
	argsBuiltIn.AutomaticCrawlerAddresses = GenerateOneAddressPerShard(argsBuiltIn.ShardCoordinator)
	builtInFuncFactory, _ := builtInFunctions.CreateBuiltInFunctionsFactory(argsBuiltIn)

	for name, function := range TestBuiltinFunctions {
		err := builtInFuncFactory.BuiltInFunctionContainer().Add(name, function)
		log.LogIfError(err)
	}

	esdtTransferParser, _ := parsers.NewESDTTransferParserWithEnableEpochs(TestMarshalizer, tpn.EnableEpochsHandler)
	counter, err := counters.NewUsageCounter(esdtTransferParser, tpn.EnableEpochsHandler)
	log.LogIfError(err)

	argsHook := hooks.ArgBlockChainHook{
		Accounts:                 tpn.AccntState,
		PubkeyConv:               TestAddressPubkeyConverter,
		StorageService:           tpn.Storage,
		BlockChain:               tpn.BlockChain,
		ShardCoordinator:         tpn.ShardCoordinator,
		Marshalizer:              TestMarshalizer,
		Uint64Converter:          TestUint64Converter,
		BuiltInFunctions:         builtInFuncFactory.BuiltInFunctionContainer(),
		NFTStorageHandler:        builtInFuncFactory.NFTStorageHandler(),
		GlobalSettingsHandler:    builtInFuncFactory.ESDTGlobalSettingsHandler(),
		DataPool:                 tpn.DataPool,
		CompiledSCPool:           tpn.DataPool.SmartContracts(),
		EpochNotifier:            tpn.EpochNotifier,
		EnableEpochsHandler:      tpn.EnableEpochsHandler,
		NilCompiledSCStore:       true,
		GasSchedule:              gasSchedule,
		Counter:                  counter,
		MissingTrieNodesNotifier: &testscommon.MissingTrieNodesNotifierStub{},
		EpochStartTrigger:        tpn.EpochStartTrigger,
		RoundHandler:             tpn.RoundHandler,
	}

	maxGasLimitPerBlock := uint64(0xFFFFFFFFFFFFFFFF)
	blockChainHookImpl, _ := hooks.NewBlockChainHookImpl(argsHook)
	tpn.EnableEpochs.FailExecutionOnEveryAPIErrorEnableEpoch = 1
	argsNewVMFactory := shard.ArgVMContainerFactory{
		Config:              *vmConfig,
		BlockGasLimit:       maxGasLimitPerBlock,
		GasSchedule:         gasSchedule,
		BlockChainHook:      blockChainHookImpl,
		BuiltInFunctions:    argsHook.BuiltInFunctions,
		EpochNotifier:       tpn.EpochNotifier,
		EnableEpochsHandler: tpn.EnableEpochsHandler,
		WasmVMChangeLocker:  tpn.WasmVMChangeLocker,
		ESDTTransferParser:  esdtTransferParser,
		Hasher:              TestHasher,
		PubKeyConverter:     TestAddressPubkeyConverter,
	}
	vmFactory, _ := shard.NewVMContainerFactory(argsNewVMFactory)

	tpn.VMFactory, _ = shard.NewVMContainerFactory(argsNewVMFactory)
	tpn.VMContainer, err = vmFactory.Create()
	if err != nil {
		panic(err)
	}

	tpn.BlockchainHook, _ = vmFactory.BlockChainHookImpl().(*hooks.BlockChainHookImpl)
	_ = builtInFuncFactory.SetPayableHandler(tpn.BlockchainHook)

	mockVM, _ := mock.NewOneSCExecutorMockVM(tpn.BlockchainHook, TestHasher)
	mockVM.GasForOperation = OpGasValueForMockVm
	_ = tpn.VMContainer.Add(procFactory.InternalTestingVM, mockVM)

	tpn.FeeAccumulator = postprocess.NewFeeAccumulator()
	tpn.ArgsParser = smartContract.NewArgumentParser()

	argsTxTypeHandler := coordinator.ArgNewTxTypeHandler{
		PubkeyConverter:     TestAddressPubkeyConverter,
		ShardCoordinator:    tpn.ShardCoordinator,
		BuiltInFunctions:    builtInFuncFactory.BuiltInFunctionContainer(),
		ArgumentParser:      parsers.NewCallArgsParser(),
		ESDTTransferParser:  esdtTransferParser,
		EnableEpochsHandler: tpn.EnableEpochsHandler,
	}
	txTypeHandler, _ := coordinator.NewTxTypeHandler(argsTxTypeHandler)
	tpn.GasHandler, _ = preprocess.NewGasComputation(tpn.EconomicsData, txTypeHandler, tpn.EnableEpochsHandler)
	badBlocksHandler, _ := tpn.InterimProcContainer.Get(dataBlock.InvalidBlock)
	guardianChecker := &guardianMocks.GuardedAccountHandlerStub{}

	argsNewScProcessor := scrCommon.ArgsNewSmartContractProcessor{
		VmContainer:         tpn.VMContainer,
		ArgsParser:          tpn.ArgsParser,
		Hasher:              TestHasher,
		Marshalizer:         TestMarshalizer,
		AccountsDB:          tpn.AccntState,
		BlockChainHook:      vmFactory.BlockChainHookImpl(),
		BuiltInFunctions:    builtInFuncFactory.BuiltInFunctionContainer(),
		PubkeyConv:          TestAddressPubkeyConverter,
		ShardCoordinator:    tpn.ShardCoordinator,
		ScrForwarder:        tpn.ScrForwarder,
		TxFeeHandler:        tpn.FeeAccumulator,
		EconomicsFee:        tpn.EconomicsData,
		TxTypeHandler:       txTypeHandler,
		GasHandler:          tpn.GasHandler,
		GasSchedule:         gasSchedule,
		TxLogsProcessor:     tpn.TransactionLogProcessor,
		BadTxForwarder:      badBlocksHandler,
		EnableRoundsHandler: tpn.EnableRoundsHandler,
		EnableEpochsHandler: tpn.EnableEpochsHandler,
		VMOutputCacher:      txcache.NewDisabledCache(),
		WasmVMChangeLocker:  tpn.WasmVMChangeLocker,
	}

	tpn.ScProcessor, _ = processProxy.NewTestSmartContractProcessorProxy(argsNewScProcessor, tpn.EpochNotifier)

	receiptsHandler, _ := tpn.InterimProcContainer.Get(dataBlock.ReceiptBlock)
	argsNewTxProcessor := transaction.ArgsNewTxProcessor{
		AccountAuthorizer:   &testscommon.AccountAuthorizerStub{},
		Accounts:            tpn.AccntState,
		Hasher:              TestHasher,
		PubkeyConv:          TestAddressPubkeyConverter,
		Marshalizer:         TestMarshalizer,
		SignMarshalizer:     TestTxSignMarshalizer,
		ShardCoordinator:    tpn.ShardCoordinator,
		ScProcessor:         tpn.ScProcessor,
		TxFeeHandler:        tpn.FeeAccumulator,
		TxTypeHandler:       txTypeHandler,
		EconomicsFee:        tpn.EconomicsData,
		ReceiptForwarder:    receiptsHandler,
		BadTxForwarder:      badBlocksHandler,
		ArgsParser:          tpn.ArgsParser,
		ScrForwarder:        tpn.ScrForwarder,
		EnableRoundsHandler: tpn.EnableRoundsHandler,
		EnableEpochsHandler: tpn.EnableEpochsHandler,
		GuardianChecker:     guardianChecker,
		TxVersionChecker:    &testscommon.TxVersionCheckerStub{},
		TxLogsProcessor:     tpn.TransactionLogProcessor,
	}
	argsNewTxProcessor.AccountAuthenticationEpoch = argsNewTxProcessor.EnableEpochsHandler.GetCurrentEpoch

	tpn.TxProcessor, _ = transaction.NewTxProcessor(argsNewTxProcessor)
	scheduledSCRsStorer, _ := tpn.Storage.GetStorer(dataRetriever.ScheduledSCRsUnit)
	scheduledTxsExecutionHandler, _ := preprocess.NewScheduledTxsExecution(
		tpn.TxProcessor,
		&mock.TransactionCoordinatorMock{},
		scheduledSCRsStorer,
		TestMarshalizer,
		TestHasher,
		tpn.ShardCoordinator,
		tpn.TxExecutionOrderHandler,
	)
	processedMiniBlocksTracker := processedMb.NewProcessedMiniBlocksTracker()

	argsGasConsumption := block.ArgsGasConsumption{
		EconomicsFee:                      tpn.EconomicsData,
		ShardCoordinator:                  tpn.ShardCoordinator,
		GasHandler:                        tpn.GasHandler,
		BlockCapacityOverestimationFactor: 200,
		PercentDecreaseLimitsStep:         10,
		BlockSizeComputation:              &testscommon.BlockSizeComputationStub{},
		BlockTracker:                      &mock.BlockTrackerStub{},
	}
	gasConsumption, err := block.NewGasConsumption(argsGasConsumption)
	if err != nil {
		panic(err.Error())
	}

	args := shard.ArgsPreProcessorsContainerFactory{
		ShardCoordinator:             tpn.ShardCoordinator,
		Store:                        tpn.Storage,
		Marshalizer:                  TestMarshalizer,
		Hasher:                       TestHasher,
		DataPool:                     tpn.DataPool,
		PubkeyConverter:              TestAddressPubkeyConverter,
		Accounts:                     tpn.AccntState,
		AccountsProposal:             tpn.AccntStateProposal,
		RequestHandler:               tpn.RequestHandler,
		TxProcessor:                  tpn.TxProcessor,
		ScProcessor:                  tpn.ScProcessor,
		ScResultProcessor:            tpn.ScProcessor,
		RewardsTxProcessor:           tpn.RewardsProcessor,
		EconomicsFee:                 tpn.EconomicsData,
		GasHandler:                   tpn.GasHandler,
		BlockTracker:                 tpn.BlockTracker,
		BlockSizeComputation:         TestBlockSizeComputationHandler,
		BalanceComputation:           TestBalanceComputationHandler,
		EnableEpochsHandler:          tpn.EnableEpochsHandler,
		EpochNotifier:                tpn.EpochNotifier,
		EnableRoundsHandler:          tpn.EnableRoundsHandler,
		RoundNotifier:                tpn.RoundNotifier,
		TxTypeHandler:                txTypeHandler,
		ScheduledTxsExecutionHandler: scheduledTxsExecutionHandler,
		ProcessedMiniBlocksTracker:   processedMiniBlocksTracker,
		TxExecutionOrderHandler:      tpn.TxExecutionOrderHandler,
		TxCacheSelectionConfig: config.TxCacheSelectionConfig{
			SelectionGasBandwidthIncreasePercent:          400,
			SelectionGasBandwidthIncreaseScheduledPercent: 260,
			SelectionGasRequested:                         10_000_000_000,
			SelectionMaxNumTxs:                            30000,
			SelectionLoopDurationCheckInterval:            10,
		},
		TxVersionChecker: versioning.NewTxVersionChecker(tpn.MinTransactionVersion),
	}
	fact, err := shard.NewPreProcessorsContainerFactory(args)
	if err != nil {
		panic(err.Error())
	}
	tpn.PreProcessorsFactory = fact
	tpn.PreProcessorsContainer, _ = fact.Create()
	tpn.PreProcessorsProposal, _ = fact.Create()

	blockDataRequesterArgs := coordinator.BlockDataRequestArgs{
		RequestHandler:      tpn.RequestHandler,
		MiniBlockPool:       tpn.DataPool.MiniBlocks(),
		PreProcessors:       tpn.PreProcessorsContainer,
		ShardCoordinator:    tpn.ShardCoordinator,
		EnableEpochsHandler: tpn.EnableEpochsHandler,
	}

	blockDataRequester, err := coordinator.NewBlockDataRequester(blockDataRequesterArgs)
	if err != nil {
		panic(err.Error())
	}

	blockDataRequesterProposalArgs := coordinator.BlockDataRequestArgs{
		RequestHandler:      tpn.RequestHandler,
		MiniBlockPool:       tpn.DataPool.MiniBlocks(),
		PreProcessors:       tpn.PreProcessorsProposal,
		ShardCoordinator:    tpn.ShardCoordinator,
		EnableEpochsHandler: tpn.EnableEpochsHandler,
	}

	blockDataRequesterProposal, err := coordinator.NewBlockDataRequester(blockDataRequesterProposalArgs)
	if err != nil {
		panic(err.Error())
	}

	argsTransactionCoordinator := coordinator.ArgTransactionCoordinator{
		Hasher:                       TestHasher,
		Marshalizer:                  TestMarshalizer,
		ShardCoordinator:             tpn.ShardCoordinator,
		Accounts:                     tpn.AccntState,
		DataPool:                     tpn.DataPool,
		PreProcessors:                tpn.PreProcessorsContainer,
		PreProcessorsProposal:        tpn.PreProcessorsProposal,
		InterProcessors:              tpn.InterimProcContainer,
		GasHandler:                   tpn.GasHandler,
		FeeHandler:                   tpn.FeeAccumulator,
		BlockSizeComputation:         TestBlockSizeComputationHandler,
		BalanceComputation:           TestBalanceComputationHandler,
		EconomicsFee:                 tpn.EconomicsData,
		TxTypeHandler:                txTypeHandler,
		TransactionsLogProcessor:     tpn.TransactionLogProcessor,
		EnableEpochsHandler:          tpn.EnableEpochsHandler,
		EnableRoundsHandler:          tpn.EnableRoundsHandler,
		ScheduledTxsExecutionHandler: scheduledTxsExecutionHandler,
		DoubleTransactionsDetector:   &testscommon.DoubleTransactionsDetector{},
		ProcessedMiniBlocksTracker:   processedMiniBlocksTracker,
		TxExecutionOrderHandler:      tpn.TxExecutionOrderHandler,
		BlockDataRequester:           blockDataRequester,
		BlockDataRequesterProposal:   blockDataRequesterProposal,
		GasComputation:               gasConsumption,
		AOTSelector:                  aotSelection.NewDisabledAOTSelector(),
	}
	tpn.TxCoordinator, _ = coordinator.NewTransactionCoordinator(argsTransactionCoordinator)
	scheduledTxsExecutionHandler.SetTransactionCoordinator(tpn.TxCoordinator)
}

func (tpn *TestProcessorNode) initMetaInnerProcessors(gasMap map[string]map[string]uint64) {
	argsFactory := metaProcess.ArgsNewIntermediateProcessorsContainerFactory{
		ShardCoordinator:        tpn.ShardCoordinator,
		Marshalizer:             TestMarshalizer,
		Hasher:                  TestHasher,
		PubkeyConverter:         TestAddressPubkeyConverter,
		Store:                   tpn.Storage,
		PoolsHolder:             tpn.DataPool,
		EconomicsFee:            tpn.EconomicsData,
		EnableEpochsHandler:     tpn.EnableEpochsHandler,
		TxExecutionOrderHandler: tpn.TxExecutionOrderHandler,
	}
	interimProcFactory, _ := metaProcess.NewIntermediateProcessorsContainerFactory(argsFactory)

	tpn.InterimProcContainer, _ = interimProcFactory.Create()
	argsNewIntermediateResultsProc := postprocess.ArgsNewIntermediateResultsProcessor{
		Hasher:                  TestHasher,
		Marshalizer:             TestMarshalizer,
		Coordinator:             tpn.ShardCoordinator,
		PubkeyConv:              TestAddressPubkeyConverter,
		Store:                   tpn.Storage,
		BlockType:               dataBlock.SmartContractResultBlock,
		CurrTxs:                 tpn.DataPool.CurrentBlockTxs(),
		EconomicsFee:            tpn.EconomicsData,
		EnableEpochsHandler:     tpn.EnableEpochsHandler,
		TxExecutionOrderHandler: tpn.TxExecutionOrderHandler,
	}
	tpn.ScrForwarder, _ = postprocess.NewTestIntermediateResultsProcessor(argsNewIntermediateResultsProc)

	tpn.InterimProcContainer.Remove(dataBlock.SmartContractResultBlock)
	_ = tpn.InterimProcContainer.Add(dataBlock.SmartContractResultBlock, tpn.ScrForwarder)

	gasSchedule := mock.NewGasScheduleNotifierMock(gasMap)
	argsBuiltIn := builtInFunctions.ArgsCreateBuiltInFunctionContainer{
		GasSchedule:               gasSchedule,
		MapDNSAddresses:           make(map[string]struct{}),
		MapDNSV2Addresses:         make(map[string]struct{}),
		Marshalizer:               TestMarshalizer,
		Accounts:                  tpn.AccntState,
		ShardCoordinator:          tpn.ShardCoordinator,
		EpochNotifier:             tpn.EpochNotifier,
		EnableEpochsHandler:       tpn.EnableEpochsHandler,
		MaxNumNodesInTransferRole: 100,
		GuardedAccountHandler:     tpn.GuardedAccountHandler,
	}
	argsBuiltIn.AutomaticCrawlerAddresses = GenerateOneAddressPerShard(argsBuiltIn.ShardCoordinator)
	builtInFuncFactory, _ := builtInFunctions.CreateBuiltInFunctionsFactory(argsBuiltIn)
	argsHook := hooks.ArgBlockChainHook{
		Accounts:                 tpn.AccntState,
		PubkeyConv:               TestAddressPubkeyConverter,
		StorageService:           tpn.Storage,
		BlockChain:               tpn.BlockChain,
		ShardCoordinator:         tpn.ShardCoordinator,
		Marshalizer:              TestMarshalizer,
		Uint64Converter:          TestUint64Converter,
		BuiltInFunctions:         builtInFuncFactory.BuiltInFunctionContainer(),
		NFTStorageHandler:        builtInFuncFactory.NFTStorageHandler(),
		GlobalSettingsHandler:    builtInFuncFactory.ESDTGlobalSettingsHandler(),
		DataPool:                 tpn.DataPool,
		CompiledSCPool:           tpn.DataPool.SmartContracts(),
		EpochNotifier:            tpn.EpochNotifier,
		EnableEpochsHandler:      tpn.EnableEpochsHandler,
		NilCompiledSCStore:       true,
		GasSchedule:              gasSchedule,
		Counter:                  counters.NewDisabledCounter(),
		MissingTrieNodesNotifier: &testscommon.MissingTrieNodesNotifierStub{},
		EpochStartTrigger:        tpn.EpochStartTrigger,
		RoundHandler:             tpn.RoundHandler,
	}

	var signVerifier vm.MessageSignVerifier
	if tpn.UseValidVmBlsSigVerifier {
		signVerifier, _ = vmProcess.NewMessageSigVerifier(
			signing.NewKeyGenerator(mcl.NewSuiteBLS12()),
			mclsig.NewBlsSigner(),
		)
	} else {
		signVerifier, _ = disabled.NewMessageSignVerifier(&mock.KeyGenMock{})
	}
	blockChainHookImpl, _ := hooks.NewBlockChainHookImpl(argsHook)
	argsVMContainerFactory := metaProcess.ArgsNewVMContainerFactory{
		BlockChainHook:      blockChainHookImpl,
		PubkeyConv:          argsHook.PubkeyConv,
		Economics:           tpn.EconomicsData,
		MessageSignVerifier: signVerifier,
		GasSchedule:         gasSchedule,
		NodesConfigProvider: tpn.NodesSetup,
		Hasher:              TestHasher,
		Marshalizer:         TestMarshalizer,
		SystemSCConfig: &config.SystemSmartContractsConfig{
			ESDTSystemSCConfig: config.ESDTSystemSCConfig{
				BaseIssuingCost: "1000",
				OwnerAddress:    "aaaaaa",
			},
			GovernanceSystemSCConfig: config.GovernanceSystemSCConfig{
				V1: config.GovernanceSystemSCConfigV1{
					ProposalCost: "500",
				},
				Active: config.GovernanceSystemSCConfigActive{
					ProposalCost:     "500",
					MinQuorum:        0.5,
					MinPassThreshold: 0.5,
					MinVetoThreshold: 0.5,
					LostProposalFee:  "1",
				},
				OwnerAddress:                 DelegationManagerConfigChangeAddress,
				MaxVotingDelayPeriodInEpochs: 30,
			},
			StakingSystemSCConfig: config.StakingSystemSCConfig{
				GenesisNodePrice:                     "1000",
				UnJailValue:                          "10",
				MinStepValue:                         "10",
				MinStakeValue:                        "1",
				UnBondPeriod:                         1,
				UnBondPeriodSupernova:                2,
				UnBondPeriodInEpochs:                 1,
				NumRoundsWithoutBleed:                1,
				MaximumPercentageToBleed:             1,
				BleedPercentagePerRound:              1,
				MaxNumberOfNodesForStake:             100,
				ActivateBLSPubKeyMessageVerification: false,
				MinUnstakeTokensValue:                "1",
				StakeLimitPercentage:                 100.0,
				NodeLimitPercentage:                  100.0,
			},
			DelegationManagerSystemSCConfig: config.DelegationManagerSystemSCConfig{
				MinCreationDeposit:  "100",
				MinStakeAmount:      "100",
				ConfigChangeAddress: DelegationManagerConfigChangeAddress,
			},
			DelegationSystemSCConfig: config.DelegationSystemSCConfig{
				MinServiceFee: 0,
				MaxServiceFee: 100000,
			},
			SoftAuctionConfig: config.SoftAuctionConfig{
				TopUpStep:             "10",
				MinTopUp:              "1",
				MaxTopUp:              "32000000",
				MaxNumberOfIterations: 100000,
			},
		},
		ValidatorAccountsDB: tpn.PeerState,
		UserAccountsDB:      tpn.AccntState,
		ChanceComputer:      &mock.RaterMock{},
		ShardCoordinator:    tpn.ShardCoordinator,
		EnableEpochsHandler: tpn.EnableEpochsHandler,
		EnableRoundsHandler: tpn.EnableRoundsHandler,
		NodesCoordinator:    tpn.NodesCoordinator,
	}
	vmFactory, _ := metaProcess.NewVMContainerFactory(argsVMContainerFactory)

	tpn.VMFactory, _ = metaProcess.NewVMContainerFactory(argsVMContainerFactory)
	tpn.VMContainer, _ = vmFactory.Create()
	tpn.BlockchainHook, _ = vmFactory.BlockChainHookImpl().(*hooks.BlockChainHookImpl)
	tpn.SystemSCFactory = vmFactory.SystemSmartContractContainerFactory()
	tpn.addMockVm(tpn.BlockchainHook)

	tpn.FeeAccumulator = postprocess.NewFeeAccumulator()
	tpn.ArgsParser = smartContract.NewArgumentParser()
	esdtTransferParser, _ := parsers.NewESDTTransferParserWithEnableEpochs(TestMarshalizer, tpn.EnableEpochsHandler)
	argsTxTypeHandler := coordinator.ArgNewTxTypeHandler{
		PubkeyConverter:     TestAddressPubkeyConverter,
		ShardCoordinator:    tpn.ShardCoordinator,
		BuiltInFunctions:    builtInFuncFactory.BuiltInFunctionContainer(),
		ArgumentParser:      parsers.NewCallArgsParser(),
		ESDTTransferParser:  esdtTransferParser,
		EnableEpochsHandler: tpn.EnableEpochsHandler,
	}
	txTypeHandler, _ := coordinator.NewTxTypeHandler(argsTxTypeHandler)
	tpn.GasHandler, _ = preprocess.NewGasComputation(tpn.EconomicsData, txTypeHandler, tpn.EnableEpochsHandler)
	badBlocksHandler, _ := tpn.InterimProcContainer.Get(dataBlock.InvalidBlock)
	argsNewScProcessor := scrCommon.ArgsNewSmartContractProcessor{
		VmContainer:         tpn.VMContainer,
		ArgsParser:          tpn.ArgsParser,
		Hasher:              TestHasher,
		Marshalizer:         TestMarshalizer,
		AccountsDB:          tpn.AccntState,
		BlockChainHook:      vmFactory.BlockChainHookImpl(),
		BuiltInFunctions:    builtInFuncFactory.BuiltInFunctionContainer(),
		PubkeyConv:          TestAddressPubkeyConverter,
		ShardCoordinator:    tpn.ShardCoordinator,
		ScrForwarder:        tpn.ScrForwarder,
		TxFeeHandler:        tpn.FeeAccumulator,
		EconomicsFee:        tpn.EconomicsData,
		TxTypeHandler:       txTypeHandler,
		GasHandler:          tpn.GasHandler,
		GasSchedule:         gasSchedule,
		TxLogsProcessor:     tpn.TransactionLogProcessor,
		BadTxForwarder:      badBlocksHandler,
		EnableRoundsHandler: tpn.EnableRoundsHandler,
		EnableEpochsHandler: tpn.EnableEpochsHandler,
		VMOutputCacher:      txcache.NewDisabledCache(),
		WasmVMChangeLocker:  tpn.WasmVMChangeLocker,
	}

	tpn.ScProcessor, _ = processProxy.NewTestSmartContractProcessorProxy(argsNewScProcessor, tpn.EpochNotifier)

	argsNewMetaTxProc := transaction.ArgsNewMetaTxProcessor{
		Hasher:              TestHasher,
		Marshalizer:         TestMarshalizer,
		Accounts:            tpn.AccntState,
		PubkeyConv:          TestAddressPubkeyConverter,
		ShardCoordinator:    tpn.ShardCoordinator,
		ScProcessor:         tpn.ScProcessor,
		TxTypeHandler:       txTypeHandler,
		EconomicsFee:        tpn.EconomicsData,
		EnableEpochsHandler: tpn.EnableEpochsHandler,
		GuardianChecker:     &guardianMocks.GuardedAccountHandlerStub{},
		TxVersionChecker:    &testscommon.TxVersionCheckerStub{},
	}
	tpn.TxProcessor, _ = transaction.NewMetaTxProcessor(argsNewMetaTxProc)
	scheduledSCRsStorer, _ := tpn.Storage.GetStorer(dataRetriever.ScheduledSCRsUnit)
	scheduledTxsExecutionHandler, _ := preprocess.NewScheduledTxsExecution(
		tpn.TxProcessor,
		&mock.TransactionCoordinatorMock{},
		scheduledSCRsStorer,
		TestMarshalizer,
		TestHasher,
		tpn.ShardCoordinator,
		tpn.TxExecutionOrderHandler,
	)
	processedMiniBlocksTracker := processedMb.NewProcessedMiniBlocksTracker()

	argsGasConsumption := block.ArgsGasConsumption{
		EconomicsFee:                      tpn.EconomicsData,
		ShardCoordinator:                  tpn.ShardCoordinator,
		GasHandler:                        tpn.GasHandler,
		BlockCapacityOverestimationFactor: 200,
		PercentDecreaseLimitsStep:         10,
		BlockSizeComputation:              &testscommon.BlockSizeComputationStub{},
		BlockTracker:                      &mock.BlockTrackerStub{},
	}
	gasConsumption, err := block.NewGasConsumption(argsGasConsumption)
	if err != nil {
		panic(err.Error())
	}

	args := metaProcess.ArgsPreProcessorsContainerFactory{
		ShardCoordinator:             tpn.ShardCoordinator,
		Store:                        tpn.Storage,
		Marshalizer:                  TestMarshalizer,
		Hasher:                       TestHasher,
		DataPool:                     tpn.DataPool,
		Accounts:                     tpn.AccntState,
		AccountsProposal:             tpn.AccntStateProposal,
		RequestHandler:               tpn.RequestHandler,
		TxProcessor:                  tpn.TxProcessor,
		ScResultProcessor:            tpn.ScProcessor,
		EconomicsFee:                 tpn.EconomicsData,
		GasHandler:                   tpn.GasHandler,
		BlockTracker:                 tpn.BlockTracker,
		PubkeyConverter:              TestAddressPubkeyConverter,
		BlockSizeComputation:         TestBlockSizeComputationHandler,
		BalanceComputation:           TestBalanceComputationHandler,
		EnableEpochsHandler:          tpn.EnableEpochsHandler,
		EpochNotifier:                tpn.EpochNotifier,
		EnableRoundsHandler:          tpn.EnableRoundsHandler,
		RoundNotifier:                tpn.RoundNotifier,
		TxTypeHandler:                txTypeHandler,
		ScheduledTxsExecutionHandler: scheduledTxsExecutionHandler,
		ProcessedMiniBlocksTracker:   processedMiniBlocksTracker,
		TxExecutionOrderHandler:      tpn.TxExecutionOrderHandler,
		TxCacheSelectionConfig: config.TxCacheSelectionConfig{
			SelectionGasBandwidthIncreasePercent:          400,
			SelectionGasBandwidthIncreaseScheduledPercent: 260,
			SelectionGasRequested:                         10_000_000_000,
			SelectionMaxNumTxs:                            30000,
			SelectionLoopDurationCheckInterval:            10,
		},
		TxVersionCheckerHandler: versioning.NewTxVersionChecker(tpn.MinTransactionVersion),
	}
	fact, _ := metaProcess.NewPreProcessorsContainerFactory(args)
	tpn.PreProcessorsContainer, _ = fact.Create()
	tpn.PreProcessorsProposal, _ = fact.Create()

	blockDataRequesterArgs := coordinator.BlockDataRequestArgs{
		RequestHandler:      tpn.RequestHandler,
		MiniBlockPool:       tpn.DataPool.MiniBlocks(),
		PreProcessors:       tpn.PreProcessorsContainer,
		ShardCoordinator:    tpn.ShardCoordinator,
		EnableEpochsHandler: tpn.EnableEpochsHandler,
	}

	blockDataRequester, err := coordinator.NewBlockDataRequester(blockDataRequesterArgs)
	if err != nil {
		panic(err.Error())
	}

	blockDataRequesterProposalArgs := coordinator.BlockDataRequestArgs{
		RequestHandler:      tpn.RequestHandler,
		MiniBlockPool:       tpn.DataPool.MiniBlocks(),
		PreProcessors:       tpn.PreProcessorsProposal,
		ShardCoordinator:    tpn.ShardCoordinator,
		EnableEpochsHandler: tpn.EnableEpochsHandler,
	}

	blockDataRequesterProposal, err := coordinator.NewBlockDataRequester(blockDataRequesterProposalArgs)
	if err != nil {
		panic(err.Error())
	}

	argsTransactionCoordinator := coordinator.ArgTransactionCoordinator{
		Hasher:                       TestHasher,
		Marshalizer:                  TestMarshalizer,
		ShardCoordinator:             tpn.ShardCoordinator,
		Accounts:                     tpn.AccntState,
		DataPool:                     tpn.DataPool,
		PreProcessors:                tpn.PreProcessorsContainer,
		PreProcessorsProposal:        tpn.PreProcessorsProposal,
		InterProcessors:              tpn.InterimProcContainer,
		GasHandler:                   tpn.GasHandler,
		FeeHandler:                   tpn.FeeAccumulator,
		BlockSizeComputation:         TestBlockSizeComputationHandler,
		BalanceComputation:           TestBalanceComputationHandler,
		EconomicsFee:                 tpn.EconomicsData,
		TxTypeHandler:                txTypeHandler,
		TransactionsLogProcessor:     tpn.TransactionLogProcessor,
		EnableEpochsHandler:          tpn.EnableEpochsHandler,
		EnableRoundsHandler:          tpn.EnableRoundsHandler,
		ScheduledTxsExecutionHandler: scheduledTxsExecutionHandler,
		DoubleTransactionsDetector:   &testscommon.DoubleTransactionsDetector{},
		ProcessedMiniBlocksTracker:   processedMiniBlocksTracker,
		TxExecutionOrderHandler:      tpn.TxExecutionOrderHandler,
		BlockDataRequester:           blockDataRequester,
		BlockDataRequesterProposal:   blockDataRequesterProposal,
		GasComputation:               gasConsumption,
		AOTSelector:                  aotSelection.NewDisabledAOTSelector(),
	}
	tpn.TxCoordinator, _ = coordinator.NewTransactionCoordinator(argsTransactionCoordinator)
	scheduledTxsExecutionHandler.SetTransactionCoordinator(tpn.TxCoordinator)
}

// InitDelegationManager will initialize the delegation manager whenever required
func (tpn *TestProcessorNode) InitDelegationManager() {
	if tpn.ShardCoordinator.SelfId() != core.MetachainShardId {
		return
	}

	systemVM, err := tpn.VMContainer.Get(procFactory.SystemVirtualMachine)
	log.LogIfError(err)

	codeMetaData := &vmcommon.CodeMetadata{
		Upgradeable: false,
		Payable:     false,
		Readable:    true,
	}

	vmInput := &vmcommon.ContractCreateInput{
		VMInput: vmcommon.VMInput{
			CallerAddr: vm.DelegationManagerSCAddress,
			Arguments:  [][]byte{},
			CallValue:  zero,
		},
		ContractCode:         vm.DelegationManagerSCAddress,
		ContractCodeMetadata: codeMetaData.ToBytes(),
	}

	vmOutput, err := systemVM.RunSmartContractCreate(vmInput)
	log.LogIfError(err)
	if vmOutput.ReturnCode != vmcommon.Ok {
		log.Error("error while initializing system SC", "return code", vmOutput.ReturnCode)
	}

	err = ProcessSCOutputAccounts(vmOutput, tpn.AccntState)
	log.LogIfError(err)

	err = tpn.updateSystemSCContractsCode(vmInput.ContractCodeMetadata, vm.DelegationManagerSCAddress)
	log.LogIfError(err)

	_, err = tpn.AccntState.Commit()
	log.LogIfError(err)
}

func (tpn *TestProcessorNode) updateSystemSCContractsCode(contractMetadata []byte, scAddress []byte) error {
	userAcc, err := tpn.getUserAccount(scAddress)
	if err != nil {
		return err
	}

	userAcc.SetOwnerAddress(scAddress)
	userAcc.SetCodeMetadata(contractMetadata)
	userAcc.SetCode(scAddress)

	return tpn.AccntState.SaveAccount(userAcc)
}

func (tpn *TestProcessorNode) getUserAccount(address []byte) (state.UserAccountHandler, error) {
	acnt, err := tpn.AccntState.LoadAccount(address)
	if err != nil {
		return nil, err
	}

	stAcc, ok := acnt.(state.UserAccountHandler)
	if !ok {
		return nil, process.ErrWrongTypeAssertion
	}

	return stAcc, nil
}

func (tpn *TestProcessorNode) addMockVm(blockchainHook vmcommon.BlockchainHook) {
	mockVM, _ := mock.NewOneSCExecutorMockVM(blockchainHook, TestHasher)
	mockVM.GasForOperation = OpGasValueForMockVm

	_ = tpn.VMContainer.Add(procFactory.InternalTestingVM, mockVM)
}

func (tpn *TestProcessorNode) initBlockProcessor() {
	var err error

	accountsDb := make(map[state.AccountsDbIdentifier]state.AccountsAdapter)
	accountsDb[state.UserAccountsState] = tpn.AccntState
	accountsDb[state.PeerAccountsState] = tpn.PeerState

	if tpn.EpochNotifier == nil {
		tpn.EpochNotifier = forking.NewGenericEpochNotifier()
	}
	if tpn.EnableEpochsHandler == nil {
		tpn.EnableEpochsHandler, _ = enablers.NewEnableEpochsHandler(CreateEnableEpochsConfig(), tpn.EpochNotifier)
	}
	coreComponents := getDefaultCoreComponents(tpn.EnableEpochsHandler, tpn.EnableRoundsHandler, tpn.EpochNotifier)
	coreComponents.InternalMarshalizerField = TestMarshalizer
	coreComponents.HasherField = TestHasher
	coreComponents.Uint64ByteSliceConverterField = TestUint64Converter
	coreComponents.RoundHandlerField = tpn.RoundHandler
	coreComponents.EconomicsDataField = tpn.EconomicsData
	coreComponents.RoundNotifierField = tpn.RoundNotifier
	coreComponents.ChainParametersHandlerField = tpn.ChainParametersHandler

	dataComponents := GetDefaultDataComponents()
	dataComponents.Store = tpn.Storage
	dataComponents.DataPool = tpn.DataPool
	dataComponents.BlockChain = tpn.BlockChain

	if tpn.ShardCoordinator.SelfId() != core.MetachainShardId {
		tpn.ForkDetector, _ = processSync.NewShardForkDetector(
			tpn.RoundHandler,
			tpn.BlockBlackListHandler,
			tpn.BlockTracker,
			tpn.NodesSetup.GetStartTime(),
			tpn.NodesSetup.GetStartTime()*1000,
			tpn.EnableEpochsHandler,
			tpn.EnableRoundsHandler,
			tpn.DataPool.Proofs(),
			tpn.ChainParametersHandler,
			tpn.ProcessConfigsHandler,
			tpn.ShardCoordinator.SelfId(),
		)
	} else {
		tpn.ForkDetector, _ = processSync.NewMetaForkDetector(
			tpn.RoundHandler,
			tpn.BlockBlackListHandler,
			tpn.BlockTracker,
			tpn.NodesSetup.GetStartTime(),
			tpn.NodesSetup.GetStartTime()*1000,
			tpn.EnableEpochsHandler,
			tpn.EnableRoundsHandler,
			tpn.DataPool.Proofs(),
			tpn.ChainParametersHandler,
			tpn.ProcessConfigsHandler,
		)
	}

	bootstrapComponents := getDefaultBootstrapComponents(tpn.ShardCoordinator, tpn.EnableEpochsHandler, tpn.EnableRoundsHandler)
	bootstrapComponents.HdrIntegrityVerifier = tpn.HeaderIntegrityVerifier

	statusComponents := GetDefaultStatusComponents()

	statusCoreComponents := &testFactory.StatusCoreComponentsStub{
		AppStatusHandlerField: &statusHandlerMock.AppStatusHandlerStub{},
	}

	argsHeadersForBlock := headerForBlock.ArgHeadersForBlock{
		DataPool:              tpn.DataPool,
		RequestHandler:        tpn.RequestHandler,
		EnableEpochsHandler:   tpn.EnableEpochsHandler,
		ShardCoordinator:      tpn.ShardCoordinator,
		BlockTracker:          tpn.BlockTracker,
		TxCoordinator:         tpn.TxCoordinator,
		RoundHandler:          tpn.RoundHandler,
		ProcessConfigsHandler: testscommon.GetProcessConfigsHandlerWithExtraDelayForRequestBlockInfo(100 * time.Millisecond),
		GenesisNonce:          tpn.GenesisBlocks[tpn.ShardCoordinator.SelfId()].GetNonce(),
	}
	hdrsForBlock, err := headerForBlock.NewHeadersForBlock(argsHeadersForBlock)
	if err != nil {
		log.Error("initBlockProcessor NewHeadersForBlock", "error", err)
	}

	blockDataRequesterArgs := coordinator.BlockDataRequestArgs{
		RequestHandler:      tpn.RequestHandler,
		MiniBlockPool:       tpn.DataPool.MiniBlocks(),
		PreProcessors:       tpn.PreProcessorsProposal,
		ShardCoordinator:    tpn.ShardCoordinator,
		EnableEpochsHandler: tpn.EnableEpochsHandler,
	}
	// second instance for proposal missing data fetching to avoid interferences
	proposalBlockDataRequester, err := coordinator.NewBlockDataRequester(blockDataRequesterArgs)
	if err != nil {
		log.LogIfError(err)
	}

	mbSelectionSession, err := block.NewMiniBlocksSelectionSession(
		tpn.ShardCoordinator.SelfId(),
		TestMarshalizer,
		TestHasher,
	)
	if err != nil {
		log.LogIfError(err)
	}

	executionResultsTracker, _ := executionTrack.NewExecutionResultsTracker(stateDisabled.NewDisabledStateAccessesCollector())
	tpn.BlocksCache = headersCache.NewHeaderBodyCache(config.HeaderBodyCacheConfig{})

	argsExecutionManager := executionManager.ArgsExecutionManager{
		BlocksCache:             tpn.BlocksCache,
		ExecutionResultsTracker: executionResultsTracker,
		BlockChain:              tpn.BlockChain,
		Headers:                 tpn.DataPool.Headers(),
		PostProcessTransactions: tpn.DataPool.PostProcessTransactions(),
		ExecutedMiniBlocks:      tpn.DataPool.ExecutedMiniBlocks(),
		StorageService:          &storageStubs.ChainStorerStub{},
		Marshaller:              TestMarshaller,
		ShardCoordinator:        &testscommon.ShardsCoordinatorMock{},
	}
	tpn.ExecutionManager, err = executionManager.NewExecutionManager(argsExecutionManager)
	if err != nil {
		log.LogIfError(err)
	}
	err = process.SetBaseExecutionResult(tpn.ExecutionManager, tpn.BlockChain)
	if err != nil {
		log.LogIfError(err)
	}

	execResultsVerifier, err := block.NewExecutionResultsVerifier(tpn.BlockChain, tpn.ExecutionManager)
	if err != nil {
		log.LogIfError(err)
	}

	inclusionEstimator, err := estimator.NewExecutionResultInclusionEstimator(
		config.ExecutionResultInclusionEstimatorConfig{
			SafetyMargin:       110,
			MaxResultsPerBlock: 20,
		},
		tpn.RoundHandler,
		&testscommon.ExecResSizeComputationStub{},
	)
	if err != nil {
		log.LogIfError(err)
	}

	missingDataArgs := missingData.ResolverArgs{
		HeadersPool:         tpn.DataPool.Headers(),
		ProofsPool:          tpn.DataPool.Proofs(),
		RequestHandler:      tpn.RequestHandler,
		BlockDataRequester:  proposalBlockDataRequester,
		EnableEpochsHandler: tpn.EnableEpochsHandler,
	}
	missingDataResolver, err := missingData.NewMissingDataResolver(missingDataArgs)
	if err != nil {
		log.LogIfError(err)
	}

	argsGasConsumption := block.ArgsGasConsumption{
		EconomicsFee:                      tpn.EconomicsData,
		ShardCoordinator:                  tpn.ShardCoordinator,
		GasHandler:                        tpn.GasHandler,
		BlockCapacityOverestimationFactor: 200,
		PercentDecreaseLimitsStep:         10,
		BlockSizeComputation:              &testscommon.BlockSizeComputationStub{},
		BlockTracker:                      &mock.BlockTrackerStub{},
	}
	gasConsumption, err := block.NewGasConsumption(argsGasConsumption)
	if err != nil {
		log.LogIfError(err)
	}

	argumentsBase := block.ArgBaseProcessor{
		CoreComponents:       coreComponents,
		DataComponents:       dataComponents,
		BootstrapComponents:  bootstrapComponents,
		StatusComponents:     statusComponents,
		StatusCoreComponents: statusCoreComponents,
		Config:               config.Config{},
		AccountsDB:           accountsDb,
		AccountsProposal:     tpn.AccntStateProposal,
		ForkDetector:         tpn.ForkDetector,
		NodesCoordinator:     tpn.NodesCoordinator,
		FeeHandler:           tpn.FeeAccumulator,
		RequestHandler:       tpn.RequestHandler,
		BlockChainHook:       tpn.BlockchainHook,
		HeaderValidator:      tpn.HeaderValidator,
		BootStorer: &mock.BoostrapStorerMock{
			PutCalled: func(round int64, bootData bootstrapStorage.BootstrapData) error {
				return nil
			},
		},
		BlockTracker:                       tpn.BlockTracker,
		MiniBlockTracker:                   &testscommon.MiniBlockTrackerStub{},
		BlockSizeThrottler:                 TestBlockSizeThrottler,
		HistoryRepository:                  tpn.HistoryRepository,
		GasHandler:                         tpn.GasHandler,
		ScheduledTxsExecutionHandler:       &testscommon.ScheduledTxsExecutionStub{},
		ProcessedMiniBlocksTracker:         &testscommon.ProcessedMiniBlocksTrackerStub{},
		ReceiptsRepository:                 &testscommon.ReceiptsRepositoryStub{},
		OutportDataProvider:                &outport.OutportDataProviderStub{},
		BlockProcessingCutoffHandler:       &testscommon.BlockProcessingCutoffStub{},
		ManagedPeersHolder:                 &testscommon.ManagedPeersHolderStub{},
		SentSignaturesTracker:              &testscommon.SentSignatureTrackerStub{},
		StateAccessesCollector:             &stateMock.StateAccessesCollectorStub{},
		HeadersForBlock:                    hdrsForBlock,
		MiniBlocksSelectionSession:         mbSelectionSession,
		ExecutionResultsVerifier:           execResultsVerifier,
		MissingDataResolver:                missingDataResolver,
		ExecutionResultsInclusionEstimator: inclusionEstimator,
		GasComputation:                     gasConsumption,
		ExecutionManager:                   tpn.ExecutionManager,
		TxExecutionOrderHandler:            tpn.TxExecutionOrderHandler,
		AOTSelector:                        aotSelection.NewDisabledAOTSelector(),
	}

	if check.IfNil(tpn.EpochStartNotifier) {
		tpn.EpochStartNotifier = notifier.NewEpochStartSubscriptionHandler()
	}

	if tpn.ShardCoordinator.SelfId() == core.MetachainShardId {
		if check.IfNil(tpn.EpochStartTrigger) {
			argsEpochStart := &metachain.ArgsNewMetaEpochStartTrigger{
				GenesisTime:            argumentsBase.CoreComponents.RoundHandler().TimeStamp(),
				Settings:               &config.EpochStartConfig{},
				Epoch:                  0,
				EpochStartNotifier:     tpn.EpochStartNotifier,
				Storage:                tpn.Storage,
				Marshalizer:            TestMarshalizer,
				Hasher:                 TestHasher,
				AppStatusHandler:       &statusHandlerMock.AppStatusHandlerStub{},
				DataPool:               tpn.DataPool,
				ChainParametersHandler: tpn.ChainParametersHandler,
			}
			epochStartTrigger, _ := metachain.NewEpochStartTrigger(argsEpochStart)
			tpn.EpochStartTrigger = &metachain.TestTrigger{}
			tpn.EpochStartTrigger.SetTrigger(epochStartTrigger)
		}

		argumentsBase.EpochStartTrigger = tpn.EpochStartTrigger
		argumentsBase.TxCoordinator = tpn.TxCoordinator

		argsStakingToPeer := scToProtocol.ArgStakingToPeer{
			PubkeyConv:          TestValidatorPubkeyConverter,
			Hasher:              TestHasher,
			Marshalizer:         TestMarshalizer,
			PeerState:           tpn.PeerState,
			BaseState:           tpn.AccntState,
			ArgParser:           tpn.ArgsParser,
			CurrTxs:             tpn.DataPool.CurrentBlockTxs(),
			RatingsData:         tpn.RatingsData,
			EnableEpochsHandler: tpn.EnableEpochsHandler,
		}
		scToProtocolInstance, _ := scToProtocol.NewStakingToPeer(argsStakingToPeer)

		argsEpochStartData := metachain.ArgsNewEpochStartData{
			Marshalizer:         TestMarshalizer,
			Hasher:              TestHasher,
			Store:               tpn.Storage,
			DataPool:            tpn.DataPool,
			BlockTracker:        tpn.BlockTracker,
			ShardCoordinator:    tpn.ShardCoordinator,
			EpochStartTrigger:   tpn.EpochStartTrigger,
			RequestHandler:      tpn.RequestHandler,
			EnableEpochsHandler: tpn.EnableEpochsHandler,
		}
		epochStartDataCreator, _ := metachain.NewEpochStartData(argsEpochStartData)

		economicsDataProvider := metachain.NewEpochEconomicsStatistics()
		argsEpochEconomics := metachain.ArgsNewEpochEconomics{
			Marshalizer:           TestMarshalizer,
			Hasher:                TestHasher,
			Store:                 tpn.Storage,
			Headers:               tpn.DataPool.Headers(),
			ShardCoordinator:      tpn.ShardCoordinator,
			RewardsHandler:        tpn.EconomicsData,
			RoundTime:             tpn.RoundHandler,
			GenesisTotalSupply:    tpn.EconomicsData.GenesisTotalSupply(),
			EconomicsDataNotified: economicsDataProvider,
			StakingV2EnableEpoch:  tpn.EnableEpochs.StakingV2EnableEpoch,
			EnableEpochsHandler:   tpn.EnableEpochsHandler,
			ChainParamsHandler:    tpn.ChainParametersHandler,
		}
		epochEconomics, _ := metachain.NewEndOfEpochEconomicsDataCreator(argsEpochEconomics)

		systemVM, errGet := tpn.VMContainer.Get(procFactory.SystemVirtualMachine)
		if errGet != nil {
			log.Error("initBlockProcessor tpn.VMContainer.Get", "error", errGet)
		}

		argsStakingDataProvider := metachain.StakingDataProviderArgs{
			EnableEpochsHandler: coreComponents.EnableEpochsHandler(),
			SystemVM:            systemVM,
			MinNodePrice:        "1000",
		}
		stakingDataProvider, errRsp := metachain.NewStakingDataProvider(argsStakingDataProvider)
		if errRsp != nil {
			log.Error("initBlockProcessor NewRewardsStakingProvider", "error", errRsp)
		}

		rewardsStorage, _ := tpn.Storage.GetStorer(dataRetriever.RewardTransactionUnit)
		miniBlockStorage, _ := tpn.Storage.GetStorer(dataRetriever.MiniBlockUnit)
		argsEpochRewards := metachain.RewardsCreatorProxyArgs{
			BaseRewardsCreatorArgs: metachain.BaseRewardsCreatorArgs{
				ShardCoordinator:      tpn.ShardCoordinator,
				PubkeyConverter:       TestAddressPubkeyConverter,
				RewardsStorage:        rewardsStorage,
				MiniBlockStorage:      miniBlockStorage,
				Hasher:                TestHasher,
				Marshalizer:           TestMarshalizer,
				DataPool:              tpn.DataPool,
				NodesConfigProvider:   tpn.NodesCoordinator,
				UserAccountsDB:        tpn.AccntState,
				EnableEpochsHandler:   tpn.EnableEpochsHandler,
				ExecutionOrderHandler: tpn.TxExecutionOrderHandler,
				RewardsHandler:        tpn.EconomicsData,
			},
			StakingDataProvider:   stakingDataProvider,
			EconomicsDataProvider: economicsDataProvider,
		}
		epochStartRewards, _ := metachain.NewRewardsCreatorProxy(argsEpochRewards)

		validatorInfoStorage, _ := tpn.Storage.GetStorer(dataRetriever.UnsignedTransactionUnit)
		argsEpochValidatorInfo := metachain.ArgsNewValidatorInfoCreator{
			ShardCoordinator:     tpn.ShardCoordinator,
			ValidatorInfoStorage: validatorInfoStorage,
			MiniBlockStorage:     miniBlockStorage,
			Hasher:               TestHasher,
			Marshalizer:          TestMarshalizer,
			DataPool:             tpn.DataPool,
			EnableEpochsHandler:  tpn.EnableEpochsHandler,
		}
		epochStartValidatorInfo, _ := metachain.NewValidatorInfoCreator(argsEpochValidatorInfo)

		maxNodesChangeConfigProvider, _ := notifier.NewNodesConfigProvider(
			tpn.EpochNotifier,
			nil,
		)
		auctionCfg := config.SoftAuctionConfig{
			TopUpStep:             "10",
			MinTopUp:              "1",
			MaxTopUp:              "32000000",
			MaxNumberOfIterations: 100000,
		}
		ald, _ := metachain.NewAuctionListDisplayer(metachain.ArgsAuctionListDisplayer{
			TableDisplayHandler:      metachain.NewTableDisplayer(),
			ValidatorPubKeyConverter: &testscommon.PubkeyConverterMock{},
			AddressPubKeyConverter:   &testscommon.PubkeyConverterMock{},
			AuctionConfig:            auctionCfg,
		})

		argsAuctionListSelector := metachain.AuctionListSelectorArgs{
			ShardCoordinator:             tpn.ShardCoordinator,
			StakingDataProvider:          stakingDataProvider,
			MaxNodesChangeConfigProvider: maxNodesChangeConfigProvider,
			AuctionListDisplayHandler:    ald,
			SoftAuctionConfig:            auctionCfg,
		}
		auctionListSelector, _ := metachain.NewAuctionListSelector(argsAuctionListSelector)

		argsEpochSystemSC := metachain.ArgsNewEpochStartSystemSCProcessing{
			SystemVM:                     systemVM,
			UserAccountsDB:               tpn.AccntState,
			PeerAccountsDB:               tpn.PeerState,
			Marshalizer:                  TestMarshalizer,
			StartRating:                  tpn.RatingsData.StartRating(),
			ValidatorInfoCreator:         tpn.ValidatorStatisticsProcessor,
			EndOfEpochCallerAddress:      vm.EndOfEpochAddress,
			StakingSCAddress:             vm.StakingSCAddress,
			ChanceComputer:               tpn.NodesCoordinator,
			EpochNotifier:                tpn.EpochNotifier,
			GenesisNodesConfig:           tpn.NodesSetup,
			StakingDataProvider:          stakingDataProvider,
			NodesConfigProvider:          tpn.NodesCoordinator,
			ShardCoordinator:             tpn.ShardCoordinator,
			ESDTOwnerAddressBytes:        vm.EndOfEpochAddress,
			EnableEpochsHandler:          tpn.EnableEpochsHandler,
			AuctionListSelector:          auctionListSelector,
			MaxNodesChangeConfigProvider: maxNodesChangeConfigProvider,
		}
		epochStartSystemSCProcessor, _ := metachain.NewSystemSCProcessor(argsEpochSystemSC)
		tpn.EpochStartSystemSCProcessor = epochStartSystemSCProcessor

		shardInfoCreateDataArgs := block.ShardInfoCreateDataArgs{
			EnableEpochsHandler:      tpn.EnableEpochsHandler,
			HeadersPool:              tpn.DataPool.Headers(),
			ProofsPool:               tpn.DataPool.Proofs(),
			PendingMiniBlocksHandler: &mock.PendingMiniBlocksHandlerStub{},
			BlockTracker:             argumentsBase.BlockTracker,
			Storage:                  tpn.Storage,
			Marshaller:               TestMarshalizer,
		}
		shardInfoCreator, errShardInfoCreate := block.NewShardInfoCreateData(shardInfoCreateDataArgs)
		log.LogIfError(errShardInfoCreate)

		arguments := block.ArgMetaProcessor{
			ArgBaseProcessor:             argumentsBase,
			SCToProtocol:                 scToProtocolInstance,
			PendingMiniBlocksHandler:     &mock.PendingMiniBlocksHandlerStub{},
			EpochEconomics:               epochEconomics,
			EpochStartDataCreator:        epochStartDataCreator,
			EpochRewardsCreator:          epochStartRewards,
			EpochValidatorInfoCreator:    epochStartValidatorInfo,
			ValidatorStatisticsProcessor: tpn.ValidatorStatisticsProcessor,
			EpochSystemSCProcessor:       epochStartSystemSCProcessor,
			ShardInfoCreator:             shardInfoCreator,
		}

		tpn.BlockProcessor, err = block.NewMetaProcessor(arguments)
	} else {
		if check.IfNil(tpn.EpochStartTrigger) {
			argsPeerMiniBlocksSyncer := shardchain.ArgPeerMiniBlockSyncer{
				MiniBlocksPool:     tpn.DataPool.MiniBlocks(),
				ValidatorsInfoPool: tpn.DataPool.ValidatorsInfo(),
				RequestHandler:     tpn.RequestHandler,
			}
			peerMiniBlocksSyncer, _ := shardchain.NewPeerMiniBlockSyncer(argsPeerMiniBlocksSyncer)
			argsShardEpochStart := &shardchain.ArgsShardEpochStartTrigger{
				Marshalizer:           TestMarshalizer,
				Hasher:                TestHasher,
				HeaderValidator:       tpn.HeaderValidator,
				Uint64Converter:       TestUint64Converter,
				DataPool:              tpn.DataPool,
				Storage:               tpn.Storage,
				RequestHandler:        tpn.RequestHandler,
				ShardID:               tpn.ShardCoordinator.SelfId(),
				Epoch:                 0,
				Validity:              1,
				Finality:              1,
				EpochStartNotifier:    tpn.EpochStartNotifier,
				PeerMiniBlocksSyncer:  peerMiniBlocksSyncer,
				RoundHandler:          tpn.RoundHandler,
				AppStatusHandler:      &statusHandlerMock.AppStatusHandlerStub{},
				EnableEpochsHandler:   tpn.EnableEpochsHandler,
				ProcessConfigsHandler: &testscommon.ProcessConfigsHandlerStub{},
			}
			epochStartTrigger, _ := shardchain.NewEpochStartTrigger(argsShardEpochStart)
			tpn.EpochStartTrigger = &shardchain.TestTrigger{}
			tpn.EpochStartTrigger.SetTrigger(epochStartTrigger)
		}

		argumentsBase.EpochStartTrigger = tpn.EpochStartTrigger
		argumentsBase.BlockChainHook = tpn.BlockchainHook
		argumentsBase.TxCoordinator = tpn.TxCoordinator
		argumentsBase.ScheduledTxsExecutionHandler = &testscommon.ScheduledTxsExecutionStub{}

		arguments := block.ArgShardProcessor{
			ArgBaseProcessor: argumentsBase,
		}

		tpn.BlockProcessor, err = block.NewShardProcessor(arguments)
	}

	if err != nil {
		panic(fmt.Sprintf("error creating blockprocessor: %s", err.Error()))
	}

	argsHeadersExecutor := asyncExecution.ArgsHeadersExecutor{
		BlocksCache:           tpn.BlocksCache,
		ExecutionTracker:      executionResultsTracker,
		BlockProcessor:        tpn.BlockProcessor,
		BlockChain:            tpn.BlockChain,
		ProcessConfigsHandler: tpn.ProcessConfigsHandler,
	}
	headerExecutor, err := asyncExecution.NewHeadersExecutor(argsHeadersExecutor)
	log.LogIfError(err)

	err = tpn.ExecutionManager.SetHeadersExecutor(headerExecutor)
	log.LogIfError(err)
}

func (tpn *TestProcessorNode) setGenesisBlock() {
	genesisBlock := tpn.GenesisBlocks[tpn.ShardCoordinator.SelfId()]
	_ = tpn.BlockChain.SetGenesisHeader(genesisBlock)
	hash, _ := core.CalculateHash(TestMarshalizer, TestHasher, genesisBlock)
	tpn.BlockChain.SetGenesisHeaderHash(hash)
	log.Info("set genesis",
		"shard ID", tpn.ShardCoordinator.SelfId(),
		"hash", hex.EncodeToString(hash),
	)
}

func (tpn *TestProcessorNode) initNode() {
	var err error

	statusCoreComponents := &testFactory.StatusCoreComponentsStub{
		StatusMetricsField:    tpn.StatusMetrics,
		AppStatusHandlerField: tpn.AppStatusHandler,
	}
	if tpn.EpochNotifier == nil {
		tpn.EpochNotifier = forking.NewGenericEpochNotifier()
	}
	if tpn.EnableEpochsHandler == nil {
		tpn.EnableEpochsHandler, _ = enablers.NewEnableEpochsHandler(CreateEnableEpochsConfig(), tpn.EpochNotifier)
	}
	coreComponents := getDefaultCoreComponents(tpn.EnableEpochsHandler, tpn.EnableRoundsHandler, tpn.EpochNotifier)
	coreComponents.InternalMarshalizerField = TestMarshalizer
	coreComponents.VmMarshalizerField = TestVmMarshalizer
	coreComponents.TxMarshalizerField = TestTxSignMarshalizer
	coreComponents.HasherField = TestHasher
	coreComponents.AddressPubKeyConverterField = TestAddressPubkeyConverter
	coreComponents.ValidatorPubKeyConverterField = TestValidatorPubkeyConverter
	coreComponents.ChainIdCalled = func() string {
		return string(tpn.ChainID)
	}
	coreComponents.MinTransactionVersionCalled = func() uint32 {
		return tpn.MinTransactionVersion
	}
	coreComponents.TxVersionCheckField = versioning.NewTxVersionChecker(tpn.MinTransactionVersion)
	coreComponents.Uint64ByteSliceConverterField = TestUint64Converter
	coreComponents.EconomicsDataField = tpn.EconomicsData
	coreComponents.APIEconomicsHandler = tpn.EconomicsData
	coreComponents.SyncTimerField = &mock.SyncTimerMock{}
	coreComponents.EnableEpochsHandlerField = tpn.EnableEpochsHandler
	coreComponents.EpochNotifierField = tpn.EpochNotifier
	coreComponents.RoundNotifierField = tpn.RoundNotifier
	coreComponents.WasmVMChangeLockerInternal = tpn.WasmVMChangeLocker
	hardforkPubKeyBytes, _ := coreComponents.ValidatorPubKeyConverterField.Decode(hardforkPubKey)
	coreComponents.HardforkTriggerPubKeyField = hardforkPubKeyBytes

	coreComponents.ChainParametersHandlerField = tpn.ChainParametersHandler

	dataComponents := GetDefaultDataComponents()
	dataComponents.BlockChain = tpn.BlockChain
	dataComponents.DataPool = tpn.DataPool
	dataComponents.Store = tpn.Storage

	bootstrapComponents := getDefaultBootstrapComponents(tpn.ShardCoordinator, tpn.EnableEpochsHandler, tpn.EnableRoundsHandler)

	processComponents := GetDefaultProcessComponents()
	processComponents.BlockProcess = tpn.BlockProcessor
	processComponents.ReqFinder = tpn.RequestersFinder
	processComponents.HeaderIntegrVerif = tpn.HeaderIntegrityVerifier
	processComponents.HeaderSigVerif = tpn.HeaderSigVerifier
	processComponents.BlackListHdl = tpn.BlockBlackListHandler
	processComponents.NodesCoord = tpn.NodesCoordinator
	processComponents.ShardCoord = tpn.ShardCoordinator
	processComponents.IntContainer = tpn.MainInterceptorsContainer
	processComponents.FullArchiveIntContainer = tpn.FullArchiveInterceptorsContainer
	processComponents.HistoryRepositoryInternal = tpn.HistoryRepository
	processComponents.WhiteListHandlerInternal = tpn.WhiteListHandler
	processComponents.WhiteListerVerifiedTxsInternal = tpn.WhiteListerVerifiedTxs
	processComponents.TxsSenderHandlerField = createTxsSender(tpn.ShardCoordinator, tpn.MainMessenger)
	processComponents.HardforkTriggerField = tpn.HardforkTrigger

	cryptoComponents := GetDefaultCryptoComponents()
	cryptoComponents.PrivKey = tpn.NodeKeys.MainKey.Sk
	cryptoComponents.PubKey = tpn.NodeKeys.MainKey.Pk
	cryptoComponents.TxSig = tpn.OwnAccount.SingleSigner
	cryptoComponents.BlockSig = tpn.OwnAccount.SingleSigner
	cryptoComponents.MultiSigContainer = cryptoMocks.NewMultiSignerContainerMock(tpn.MultiSigner)
	cryptoComponents.BlKeyGen = tpn.OwnAccount.KeygenTxSign
	cryptoComponents.TxKeyGen = TestKeyGenForAccounts

	stateComponents := GetDefaultStateComponents()
	stateComponents.Accounts = tpn.AccntState
	stateComponents.AccountsAPI = tpn.AccntState

	finalProvider, _ := blockInfoProviders.NewFinalBlockInfo(dataComponents.BlockChain)
	finalAccountsApi, _ := state.NewAccountsDBApi(tpn.AccntState, finalProvider)

	currentProvider, _ := blockInfoProviders.NewCurrentBlockInfo(dataComponents.BlockChain)
	currentAccountsApi, _ := state.NewAccountsDBApi(tpn.AccntState, currentProvider)

	historicalAccountsApi, _ := state.NewAccountsDBApiWithHistory(tpn.AccntState)

	argsAccountsRepo := state.ArgsAccountsRepository{
		FinalStateAccountsWrapper:      finalAccountsApi,
		CurrentStateAccountsWrapper:    currentAccountsApi,
		HistoricalStateAccountsWrapper: historicalAccountsApi,
	}
	stateComponents.AccountsRepo, _ = state.NewAccountsRepository(argsAccountsRepo)

	networkComponents := GetDefaultNetworkComponents()
	networkComponents.Messenger = tpn.MainMessenger
	networkComponents.FullArchiveNetworkMessengerField = tpn.FullArchiveMessenger
	networkComponents.PeersRatingHandlerField = tpn.PeersRatingHandler
	networkComponents.PeersRatingMonitorField = tpn.PeersRatingMonitor

	tpn.Node, err = node.NewNode(
		node.WithAddressSignatureSize(64),
		node.WithValidatorSignatureSize(48),
		node.WithBootstrapComponents(bootstrapComponents),
		node.WithCoreComponents(coreComponents),
		node.WithDataComponents(dataComponents),
		node.WithProcessComponents(processComponents),
		node.WithCryptoComponents(cryptoComponents),
		node.WithNetworkComponents(networkComponents),
		node.WithStateComponents(stateComponents),
		node.WithPeerDenialEvaluator(&mock.PeerDenialEvaluatorStub{}),
		node.WithStatusCoreComponents(statusCoreComponents),
	)
	log.LogIfError(err)

	err = nodeDebugFactory.CreateInterceptedDebugHandler(
		tpn.Node,
		tpn.MainInterceptorsContainer,
		tpn.ResolversContainer,
		tpn.RequestersFinder,
		config.InterceptorResolverDebugConfig{
			Enabled:                    true,
			CacheSize:                  1000,
			EnablePrint:                true,
			IntervalAutoPrintInSeconds: 1,
			NumRequestsThreshold:       1,
			NumResolveFailureThreshold: 1,
			DebugLineExpiration:        1000,
		},
		tpn.EpochStartNotifier,
		coreComponents.SyncTimer(),
	)
	log.LogIfError(err)
}

// SendTransaction can send a transaction (it does the dispatching)
func (tpn *TestProcessorNode) SendTransaction(tx *dataTransaction.Transaction) (string, error) {
	encodedRcvAddr, err := TestAddressPubkeyConverter.Encode(tx.RcvAddr)
	if err != nil {
		return "", err
	}

	encodedSndAddr, err := TestAddressPubkeyConverter.Encode(tx.SndAddr)
	if err != nil {
		return "", err
	}

	guardianAddress := ""
	if len(tx.GuardianAddr) == TestAddressPubkeyConverter.Len() {
		guardianAddress = TestAddressPubkeyConverter.SilentEncode(tx.GuardianAddr, log)
	}

	relayerAddress := ""
	if len(tx.RelayerAddr) == TestAddressPubkeyConverter.Len() {
		relayerAddress = TestAddressPubkeyConverter.SilentEncode(tx.RelayerAddr, log)
	}
	createTxArgs := &external.ArgsCreateTransaction{
		Nonce:               tx.Nonce,
		Value:               tx.Value.String(),
		Receiver:            encodedRcvAddr,
		ReceiverUsername:    nil,
		Sender:              encodedSndAddr,
		SenderUsername:      nil,
		GasPrice:            tx.GasPrice,
		GasLimit:            tx.GasLimit,
		DataField:           tx.Data,
		SignatureHex:        hex.EncodeToString(tx.Signature),
		ChainID:             string(tx.ChainID),
		Version:             tx.Version,
		Options:             tx.Options,
		Guardian:            guardianAddress,
		GuardianSigHex:      hex.EncodeToString(tx.GuardianSignature),
		Relayer:             relayerAddress,
		RelayerSignatureHex: hex.EncodeToString(tx.RelayerSignature),
	}
	tx, txHash, err := tpn.Node.CreateTransaction(createTxArgs)
	if err != nil {
		return "", err
	}

	err = tpn.Node.ValidateTransaction(tx)
	if err != nil {
		return "", err
	}

	_, err = tpn.Node.SendBulkTransactions([]*dataTransaction.Transaction{tx})
	if err != nil {
		return "", err
	}

	return hex.EncodeToString(txHash), err
}

func (tpn *TestProcessorNode) addHandlersForCounters() {
	hdrHandlers := func(header data.HeaderHandler, key []byte) {
		atomic.AddInt32(&tpn.CounterHdrRecv, 1)
	}

	if tpn.ShardCoordinator.SelfId() == core.MetachainShardId {
		tpn.DataPool.Headers().RegisterHandler(hdrHandlers)
	} else {
		txHandler := func(key []byte, value interface{}) {
			tx, _ := tpn.DataPool.Transactions().SearchFirstData(key)
			tpn.ReceivedTransactions.Store(string(key), tx)
			atomic.AddInt32(&tpn.CounterTxRecv, 1)
		}
		mbHandlers := func(key []byte, value interface{}) {
			atomic.AddInt32(&tpn.CounterMbRecv, 1)
		}

		tpn.DataPool.UnsignedTransactions().RegisterOnAdded(txHandler)
		tpn.DataPool.Transactions().RegisterOnAdded(txHandler)
		tpn.DataPool.RewardTransactions().RegisterOnAdded(txHandler)
		tpn.DataPool.Headers().RegisterHandler(hdrHandlers)
		tpn.DataPool.MiniBlocks().RegisterHandler(mbHandlers, core.UniqueIdentifier())
	}
}

// StartSync calls Bootstrapper.StartSync. Errors if bootstrapper is not set
func (tpn *TestProcessorNode) StartSync() error {
	if tpn.Bootstrapper == nil || fmt.Sprintf("%T", tpn.Bootstrapper) == "*mock.testBootstrapperMock" {
		return errors.New("no bootstrapper available")
	}

	return tpn.Bootstrapper.StartSyncingBlocks()
}

// LoadTxSignSkBytes alters the already generated sk/pk pair
func (tpn *TestProcessorNode) LoadTxSignSkBytes(skBytes []byte) {
	tpn.OwnAccount.LoadTxSignSkBytes(skBytes)
}

// ProposeBlock proposes a new block
func (tpn *TestProcessorNode) ProposeBlock(
	round uint64,
	nonce uint64,
) (data.BodyHandler, data.HeaderHandler, [][]byte) {
	startTime := time.Now()
	maxTime := time.Second * 2

	haveTime := func() bool {
		elapsedTime := time.Since(startTime)
		remainingTime := maxTime - elapsedTime
		return remainingTime > 0
	}

	var blockHeader data.HeaderHandler
	var err error
	if tpn.EnableRoundsHandler.IsFlagEnabledInRound(common.SupernovaRoundFlag, round) {
		blockHeader, err = tpn.BlockProcessor.CreateNewHeaderProposal(round, nonce)
	} else {
		blockHeader, err = tpn.BlockProcessor.CreateNewHeader(round, nonce)
	}
	if err != nil {
		log.Warn("blockHeader.CreateNewHeader", "error", err.Error())
		return nil, nil, nil
	}

	err = blockHeader.SetShardID(tpn.ShardCoordinator.SelfId())
	if err != nil {
		log.Warn("blockHeader.SetShardID", "error", err.Error())
		return nil, nil, nil
	}

	currHdr := tpn.BlockChain.GetCurrentBlockHeader()
	currHdrHash := tpn.BlockChain.GetCurrentBlockHeaderHash()
	if check.IfNil(currHdr) {
		currHdr = tpn.BlockChain.GetGenesisHeader()
		currHdrHash = tpn.BlockChain.GetGenesisHeaderHash()
	}

	err = blockHeader.SetPrevHash(currHdrHash)
	if err != nil {
		log.Warn("blockHeader.SetPrevHash", "error", err.Error())
		return nil, nil, nil
	}

	err = blockHeader.SetPrevRandSeed(currHdr.GetRandSeed())
	if err != nil {
		log.Warn("blockHeader.SetPrevRandSeed", "error", err.Error())
		return nil, nil, nil
	}

	err = tpn.setBlockSignatures(blockHeader)
	if err != nil {
		log.Warn("setBlockSignatures", "error", err.Error())
		return nil, nil, nil
	}

	err = blockHeader.SetChainID(tpn.ChainID)
	if err != nil {
		log.Warn("blockHeader.SetChainID", "error", err.Error())
		return nil, nil, nil
	}

	err = blockHeader.SetSoftwareVersion(SoftwareVersion)
	if err != nil {
		log.Warn("blockHeader.SetSoftwareVersion", "error", err.Error())
		return nil, nil, nil
	}

	genesisRound := tpn.BlockChain.GetGenesisHeader().GetRound()

	if tpn.EnableEpochsHandler.IsFlagEnabledInEpoch(common.SupernovaFlag, blockHeader.GetEpoch()) {
		err = blockHeader.SetTimeStamp((round - genesisRound) * uint64(tpn.RoundHandler.TimeDuration().Milliseconds()))
	} else {
		err = blockHeader.SetTimeStamp((round - genesisRound) * uint64(tpn.RoundHandler.TimeDuration().Seconds()))
	}
	if err != nil {
		log.Warn("blockHeader.SetTimeStamp", "error", err.Error())
		return nil, nil, nil
	}

	var blockBody data.BodyHandler
	if blockHeader.IsHeaderV3() {
		blockHeader, blockBody, err = tpn.BlockProcessor.CreateBlockProposal(blockHeader, haveTime)
	} else {
		blockHeader, blockBody, err = tpn.BlockProcessor.CreateBlock(blockHeader, haveTime)
	}
	if err != nil {
		log.Warn("createBlockBody", "error", err.Error())
		return nil, nil, nil
	}

	shardBlockBody, ok := blockBody.(*dataBlock.Body)
	txHashes := make([][]byte, 0)
	if !ok {
		return blockBody, blockHeader, txHashes
	}

	for _, mb := range shardBlockBody.MiniBlocks {
		if mb.Type == dataBlock.PeerBlock {
			continue
		}
		for _, hash := range mb.TxHashes {
			copiedHash := make([]byte, len(hash))
			copy(copiedHash, hash)
			txHashes = append(txHashes, copiedHash)
		}
	}

	return blockBody, blockHeader, txHashes
}

func (tpn *TestProcessorNode) setBlockSignatures(
	blockHeader data.HeaderHandler,
) error {
	sig := []byte("aggregated signature")
	pubKeysBitmap := []byte{1}

	err := blockHeader.SetRandSeed(sig)
	if err != nil {
		log.Warn("blockHeader.SetRandSeed", "error", err.Error())
		return err
	}

	leaderSignature := []byte("leader signature")
	err = blockHeader.SetLeaderSignature(leaderSignature)
	if err != nil {
		log.Warn("blockHeader.SetLeaderSignature", "error", err.Error())
		return err
	}

	if blockHeader.IsHeaderV3() {
		// v3 headers carry no aggregated signature fields; the proof does
		return nil
	}

	err = blockHeader.SetPubKeysBitmap(pubKeysBitmap)
	if err != nil {
		log.Warn("blockHeader.SetPubKeysBitmap", "error", err.Error())
		return err
	}

	err = blockHeader.SetSignature(sig)
	if err != nil {
		log.Warn("blockHeader.SetSignature", "error", err.Error())
		return err
	}

	return nil
}

// BroadcastBlock broadcasts the block and body to the connected peers
func (tpn *TestProcessorNode) BroadcastBlock(body data.BodyHandler, header data.HeaderHandler, publicKey crypto.PublicKey) {
	_ = tpn.BroadcastMessenger.BroadcastBlock(body, header)

	time.Sleep(tpn.WaitTime)

	pkBytes, _ := publicKey.ToByteArray()

	hash, _ := core.CalculateHash(TestMarshalizer, TestHasher, header)

	miniBlocks, transactions, _ := tpn.BlockProcessor.MarshalizedDataToBroadcast(hash, header, body)
	_ = tpn.BroadcastMessenger.BroadcastMiniBlocks(miniBlocks, pkBytes)
	_ = tpn.BroadcastMessenger.BroadcastTransactions(transactions, pkBytes)
}

// BroadcastProof broadcasts the proof to the connected peers
func (tpn *TestProcessorNode) BroadcastProof(
	proof data.HeaderProofHandler,
	publicKey crypto.PublicKey,
) {
	pkBytes, _ := publicKey.ToByteArray()
	_ = tpn.BroadcastMessenger.BroadcastEquivalentProof(proof, pkBytes)
}

// WhiteListBody will whitelist all miniblocks from the given body for all the given nodes
func (tpn *TestProcessorNode) WhiteListBody(nodes []*TestProcessorNode, bodyHandler data.BodyHandler) {
	body, ok := bodyHandler.(*dataBlock.Body)
	if !ok {
		return
	}

	mbHashes := make([][]byte, 0)
	txHashes := make([][]byte, 0)
	for _, miniBlock := range body.MiniBlocks {
		mbHash, err := core.CalculateHash(TestMarshalizer, TestHasher, miniBlock)
		if err != nil {
			continue
		}

		mbHashes = append(mbHashes, mbHash)
		txHashes = append(txHashes, miniBlock.TxHashes...)
	}

	if len(mbHashes) > 0 {
		for _, n := range nodes {
			n.WhiteListHandler.Add(mbHashes)
			n.WhiteListHandler.Add(txHashes)
		}
	}
}

// CommitBlock commits the block and body.
// This isn't entirely correct, since there's not state rollback if the commit fails.
func (tpn *TestProcessorNode) CommitBlock(body data.BodyHandler, header data.HeaderHandler) {
	err := tpn.BlockProcessor.CommitBlock(header, body)
	if err != nil {
		log.Error("TestProcessorNode.CommitBlock", "error", err.Error())
	}
}

// VerifyBlockProposalAndAddToExecutionQueue verifies a v3 block proposal and queues it for async
// execution; it stands in for the process step of the propose-process-commit loop for v3 headers
func (tpn *TestProcessorNode) VerifyBlockProposalAndAddToExecutionQueue(body data.BodyHandler, header data.HeaderHandler) error {
	err := tpn.BlockProcessor.VerifyBlockProposal(header, body, func() time.Duration {
		return time.Second
	})
	if err != nil {
		log.Error("TestProcessorNode.VerifyBlockProposalAndAddToExecutionQueue VerifyBlockProposal", "error", err.Error())
		return err
	}

	headerHash, err := core.CalculateHash(TestMarshalizer, TestHasher, header)
	if err != nil {
		log.Error("TestProcessorNode.VerifyBlockProposalAndAddToExecutionQueue CalculateHash", "error", err.Error())
		return err
	}

	err = tpn.ExecutionManager.AddPairForExecution(headersCache.HeaderBodyPair{
		Header:     header,
		Body:       body,
		HeaderHash: headerHash,
	})
	if err != nil {
		log.Error("TestProcessorNode.VerifyBlockProposalAndAddToExecutionQueue AddPairForExecution", "error", err.Error())
		return err
	}

	return nil
}

// GetShardHeader returns the first *dataBlock.Header stored in datapools having the nonce provided as parameter
func (tpn *TestProcessorNode) GetShardHeader(nonce uint64) (data.HeaderHandler, error) {
	invalidCachers := tpn.DataPool == nil || tpn.DataPool.Headers() == nil
	if invalidCachers {
		return nil, errors.New("invalid data pool")
	}

	headerObjects, _, err := tpn.DataPool.Headers().GetHeadersByNonceAndShardId(nonce, tpn.ShardCoordinator.SelfId())
	if err != nil {
		return nil, fmt.Errorf("%w no headers found for nonce %d and shard id %d", err, nonce, tpn.ShardCoordinator.SelfId())
	}

	headerObject := headerObjects[len(headerObjects)-1]

	header, ok := headerObject.(*dataBlock.Header)
	if !ok {
		return nil, fmt.Errorf("not a *dataBlock.Header stored in headers found for nonce and shard id %d %d", nonce, tpn.ShardCoordinator.SelfId())
	}

	return header, nil
}

// GetBlockBody returns the body for provided header parameter
func (tpn *TestProcessorNode) GetBlockBody(header data.HeaderHandler) (*dataBlock.Body, error) {
	invalidCachers := tpn.DataPool == nil || tpn.DataPool.MiniBlocks() == nil
	if invalidCachers {
		return nil, errors.New("invalid data pool")
	}

	body := &dataBlock.Body{}
	for _, miniBlockHeader := range header.GetMiniBlockHeaderHandlers() {
		miniBlockHash := miniBlockHeader.GetHash()

		mbObject, ok := tpn.DataPool.MiniBlocks().Get(miniBlockHash)
		if !ok {
			return nil, fmt.Errorf("no miniblock found for hash %s", hex.EncodeToString(miniBlockHash))
		}

		mb, ok := mbObject.(*dataBlock.MiniBlock)
		if !ok {
			return nil, fmt.Errorf("not a *dataBlock.MiniBlock stored in miniblocks found for hash %s", hex.EncodeToString(miniBlockHash))
		}

		body.MiniBlocks = append(body.MiniBlocks, mb)
	}

	return body, nil
}

// GetMetaBlockBody returns the body for provided header parameter
func (tpn *TestProcessorNode) GetMetaBlockBody(header *dataBlock.MetaBlock) (*dataBlock.Body, error) {
	invalidCachers := tpn.DataPool == nil || tpn.DataPool.MiniBlocks() == nil
	if invalidCachers {
		return nil, errors.New("invalid data pool")
	}

	body := &dataBlock.Body{}
	for _, miniBlockHeader := range header.MiniBlockHeaders {
		miniBlockHash := miniBlockHeader.Hash

		mbObject, ok := tpn.DataPool.MiniBlocks().Get(miniBlockHash)
		if !ok {
			return nil, fmt.Errorf("no miniblock found for hash %s", hex.EncodeToString(miniBlockHash))
		}

		mb, ok := mbObject.(*dataBlock.MiniBlock)
		if !ok {
			return nil, fmt.Errorf("not a *dataBlock.MiniBlock stored in miniblocks found for hash %s", hex.EncodeToString(miniBlockHash))
		}

		body.MiniBlocks = append(body.MiniBlocks, mb)
	}

	return body, nil
}

// GetMetaHeader returns the first *dataBlock.MetaBlock stored in datapools having the nonce provided as parameter
func (tpn *TestProcessorNode) GetMetaHeader(nonce uint64) (*dataBlock.MetaBlock, error) {
	invalidCachers := tpn.DataPool == nil || tpn.DataPool.Headers() == nil
	if invalidCachers {
		return nil, errors.New("invalid data pool")
	}

	headerObjects, _, err := tpn.DataPool.Headers().GetHeadersByNonceAndShardId(nonce, core.MetachainShardId)
	if err != nil {
		return nil, fmt.Errorf("%w no headers found for nonce and shard id %d %d", err, nonce, core.MetachainShardId)
	}

	headerObject := headerObjects[len(headerObjects)-1]

	header, ok := headerObject.(*dataBlock.MetaBlock)
	if !ok {
		return nil, fmt.Errorf("not a *dataBlock.MetaBlock stored in headers found for nonce and shard id %d %d", nonce, core.MetachainShardId)
	}

	return header, nil
}

// SyncNode tries to process and commit a block already stored in data pool with provided nonce
func (tpn *TestProcessorNode) SyncNode(nonce uint64) error {
	if tpn.ShardCoordinator.SelfId() == core.MetachainShardId {
		return tpn.syncMetaNode(nonce)
	}
	return tpn.syncShardNode(nonce)
}

func (tpn *TestProcessorNode) syncShardNode(nonce uint64) error {
	header, err := tpn.GetShardHeader(nonce)
	if err != nil {
		return err
	}

	body, err := tpn.GetBlockBody(header)
	if err != nil {
		return err
	}

	if header.IsHeaderV3() {
		err = tpn.VerifyBlockProposalAndAddToExecutionQueue(body, header)
	} else {
		err = tpn.BlockProcessor.ProcessBlock(
			header,
			body,
			func() time.Duration {
				return time.Second * 5
			},
		)
	}
	if err != nil {
		return err
	}

	err = tpn.BlockProcessor.CommitBlock(header, body)
	if err != nil {
		return err
	}

	return nil
}

func (tpn *TestProcessorNode) syncMetaNode(nonce uint64) error {
	header, err := tpn.GetMetaHeader(nonce)
	if err != nil {
		return err
	}

	body, err := tpn.GetMetaBlockBody(header)
	if err != nil {
		return err
	}

	if header.IsHeaderV3() {
		err = tpn.VerifyBlockProposalAndAddToExecutionQueue(body, header)
	} else {
		err = tpn.BlockProcessor.ProcessBlock(
			header,
			body,
			func() time.Duration {
				return time.Second * 2
			},
		)
	}
	if err != nil {
		return err
	}

	err = tpn.BlockProcessor.CommitBlock(header, body)
	if err != nil {
		return err
	}

	return nil
}

// SetAccountNonce sets the account nonce with journal
func (tpn *TestProcessorNode) SetAccountNonce(nonce uint64) error {
	nodeAccount, _ := tpn.AccntState.LoadAccount(tpn.OwnAccount.Address)
	nodeAccount.(state.UserAccountHandler).IncreaseNonce(nonce)

	err := tpn.AccntState.SaveAccount(nodeAccount)
	if err != nil {
		return err
	}

	_, err = tpn.AccntState.Commit()
	if err != nil {
		return err
	}

	return nil
}

// MiniBlocksPresent checks if the all the miniblocks are present in the pool
func (tpn *TestProcessorNode) MiniBlocksPresent(hashes [][]byte) bool {
	mbCacher := tpn.DataPool.MiniBlocks()
	for i := 0; i < len(hashes); i++ {
		ok := mbCacher.Has(hashes[i])
		if !ok {
			return false
		}
	}

	return true
}

func (tpn *TestProcessorNode) initRoundHandler(roundTime time.Duration) {
	tpn.RoundHandler = &mock.RoundHandlerMock{TimeDurationField: roundTime}
}

func (tpn *TestProcessorNode) initRequestedItemsHandler() {
	tpn.RequestedItemsHandler = cache.NewTimeCache(time.Second)
}

func (tpn *TestProcessorNode) initBlockTracker() {
	argBaseTracker := track.ArgBaseTracker{
		Hasher:                        TestHasher,
		HeaderValidator:               tpn.HeaderValidator,
		Marshalizer:                   TestMarshalizer,
		RequestHandler:                tpn.RequestHandler,
		RoundHandler:                  tpn.RoundHandler,
		ShardCoordinator:              tpn.ShardCoordinator,
		Store:                         tpn.Storage,
		StartHeaders:                  tpn.GenesisBlocks,
		PoolsHolder:                   tpn.DataPool,
		WhitelistHandler:              tpn.WhiteListHandler,
		FeeHandler:                    tpn.EconomicsData,
		EnableEpochsHandler:           tpn.EnableEpochsHandler,
		EnableRoundsHandler:           tpn.EnableRoundsHandler,
		EpochChangeGracePeriodHandler: TestEpochChangeGracePeriod,
		ProcessConfigsHandler:         TestProcessConfigsHandler,
		ProofsPool:                    tpn.DataPool.Proofs(),
	}

	var err error
	if tpn.ShardCoordinator.SelfId() != core.MetachainShardId {
		arguments := track.ArgShardTracker{
			ArgBaseTracker: argBaseTracker,
		}

		tpn.BlockTracker, err = track.NewShardBlockTrack(arguments)
		if err != nil {
			panic(err.Error())
		}
	} else {
		arguments := track.ArgMetaTracker{
			ArgBaseTracker: argBaseTracker,
		}

		tpn.BlockTracker, err = track.NewMetaBlockTrack(arguments)
		if err != nil {
			panic(err.Error())
		}
	}
}

func (tpn *TestProcessorNode) initHeaderValidator() {
	argsHeaderValidator := block.ArgsHeaderValidator{
		Hasher:              TestHasher,
		Marshalizer:         TestMarshalizer,
		EnableEpochsHandler: tpn.EnableEpochsHandler,
	}

	tpn.HeaderValidator, _ = block.NewHeaderValidator(argsHeaderValidator)
}

func (tpn *TestProcessorNode) createHeartbeatWithHardforkTrigger() {
	cacher := cacheMocks.NewCacherMock()
	psh, err := peerSignatureHandler.NewPeerSignatureHandler(
		cacher,
		tpn.OwnAccount.BlockSingleSigner,
		tpn.OwnAccount.KeygenBlockSign,
	)
	log.LogIfError(err)

	cryptoComponents := GetDefaultCryptoComponents()
	cryptoComponents.PrivKey = tpn.NodeKeys.MainKey.Sk
	cryptoComponents.PubKey = tpn.NodeKeys.MainKey.Pk
	cryptoComponents.TxSig = tpn.OwnAccount.SingleSigner
	cryptoComponents.BlockSig = tpn.OwnAccount.SingleSigner
	cryptoComponents.MultiSigContainer = cryptoMocks.NewMultiSignerContainerMock(tpn.MultiSigner)
	cryptoComponents.BlKeyGen = tpn.OwnAccount.KeygenTxSign
	cryptoComponents.TxKeyGen = TestKeyGenForAccounts
	cryptoComponents.PeerSignHandler = psh

	networkComponents := GetDefaultNetworkComponents()
	networkComponents.Messenger = tpn.MainMessenger
	networkComponents.FullArchiveNetworkMessengerField = tpn.FullArchiveMessenger
	networkComponents.InputAntiFlood = &mock.NilAntifloodHandler{}

	processComponents := GetDefaultProcessComponents()
	processComponents.BlockProcess = tpn.BlockProcessor
	processComponents.ReqFinder = tpn.RequestersFinder
	processComponents.HeaderIntegrVerif = tpn.HeaderIntegrityVerifier
	processComponents.HeaderSigVerif = tpn.HeaderSigVerifier
	processComponents.BlackListHdl = tpn.BlockBlackListHandler
	processComponents.NodesCoord = tpn.NodesCoordinator
	processComponents.ShardCoord = tpn.ShardCoordinator
	processComponents.IntContainer = tpn.MainInterceptorsContainer
	processComponents.FullArchiveIntContainer = tpn.FullArchiveInterceptorsContainer
	processComponents.ValidatorStatistics = &testscommon.ValidatorStatisticsProcessorStub{
		GetValidatorInfoForRootHashCalled: func(_ []byte) (state.ShardValidatorsInfoMapHandler, error) {
			ret := state.NewShardValidatorsInfoMap()
			_ = ret.Add(&state.ValidatorInfo{PublicKey: []byte("pk0")})
			return ret, nil
		},
	}
	processComponents.ValidatorProvider = &stakingcommon.ValidatorsProviderStub{}
	processComponents.EpochTrigger = tpn.EpochStartTrigger
	processComponents.EpochNotifier = tpn.EpochStartNotifier
	processComponents.WhiteListerVerifiedTxsInternal = tpn.WhiteListerVerifiedTxs
	processComponents.WhiteListHandlerInternal = tpn.WhiteListHandler
	processComponents.HistoryRepositoryInternal = tpn.HistoryRepository
	processComponents.TxsSenderHandlerField = createTxsSender(tpn.ShardCoordinator, tpn.MainMessenger)

	processComponents.HardforkTriggerField = tpn.HardforkTrigger

	statusCoreComponents := &testFactory.StatusCoreComponentsStub{
		AppStatusHandlerField: tpn.AppStatusHandler,
	}

	err = tpn.Node.ApplyOptions(
		node.WithStatusCoreComponents(statusCoreComponents),
		node.WithCryptoComponents(cryptoComponents),
		node.WithProcessComponents(processComponents),
	)
	log.LogIfError(err)

	// ============== HeartbeatV2 ============= //
	hbv2Config := config.HeartbeatV2Config{
		PeerAuthenticationTimeBetweenSendsInSec:          10,
		PeerAuthenticationTimeBetweenSendsWhenErrorInSec: 1,
		PeerAuthenticationTimeThresholdBetweenSends:      0.1,
		HeartbeatTimeBetweenSendsInSec:                   2,
		HeartbeatTimeBetweenSendsDuringBootstrapInSec:    1,
		HeartbeatTimeBetweenSendsWhenErrorInSec:          1,
		HeartbeatTimeThresholdBetweenSends:               0.1,
		HeartbeatExpiryTimespanInSec:                     300,
		MinPeersThreshold:                                0.8,
		DelayBetweenPeerAuthenticationRequestsInSec:      10,
		PeerAuthenticationMaxTimeoutForRequestsInSec:     60,
		PeerShardTimeBetweenSendsInSec:                   5,
		PeerShardTimeThresholdBetweenSends:               0.1,
		MaxMissingKeysInRequest:                          100,
		MaxDurationPeerUnresponsiveInSec:                 10,
		HideInactiveValidatorIntervalInSec:               60,
		HardforkTimeBetweenSendsInSec:                    2,
		TimeBetweenConnectionsMetricsUpdateInSec:         10,
		PeerAuthenticationTimeBetweenChecksInSec:         1,
		HeartbeatPool: config.CacheConfig{
			Type:     "LRU",
			Capacity: 1000,
			Shards:   1,
		},
		TimeToReadDirectConnectionsInSec: 5,
	}

	hbv2FactoryArgs := heartbeatComp.ArgHeartbeatV2ComponentsFactory{
		Config: config.Config{
			HeartbeatV2: hbv2Config,
			Hardfork: config.HardforkConfig{
				PublicKeyToListenFrom: hardforkPubKey,
			},
		},
		BootstrapComponents:  tpn.Node.GetBootstrapComponents(),
		CoreComponents:       tpn.Node.GetCoreComponents(),
		DataComponents:       tpn.Node.GetDataComponents(),
		NetworkComponents:    tpn.Node.GetNetworkComponents(),
		CryptoComponents:     tpn.Node.GetCryptoComponents(),
		ProcessComponents:    tpn.Node.GetProcessComponents(),
		StatusCoreComponents: tpn.Node.GetStatusCoreComponents(),
	}

	heartbeatV2Factory, err := heartbeatComp.NewHeartbeatV2ComponentsFactory(hbv2FactoryArgs)
	log.LogIfError(err)

	managedHeartbeatV2Components, err := heartbeatComp.NewManagedHeartbeatV2Components(heartbeatV2Factory)
	log.LogIfError(err)

	err = managedHeartbeatV2Components.Create()
	log.LogIfError(err)

	err = tpn.Node.ApplyOptions(
		node.WithHeartbeatV2Components(managedHeartbeatV2Components),
	)
	log.LogIfError(err)
}

func withAccountAuthenticationDefaults(cfg config.EnableEpochs) config.EnableEpochs {
	if cfg.AccountSignatureSchemesByEpoch == nil && cfg.AccountKeyRegistrationEnableEpoch == 0 && cfg.AccountConfiguredKeyEnforceEpoch == 0 {
		cfg.AccountKeyRegistrationEnableEpoch = config.AccountAuthenticationDisabledEpoch
		cfg.AccountConfiguredKeyEnforceEpoch = config.AccountAuthenticationDisabledEpoch
		cfg.AccountSignatureSchemesByEpoch = []config.AccountSignatureSchemesConfig{{EnableEpoch: 0}}
	}
	return cfg
}

// CreateEnableEpochsConfig creates enable epochs definitions to be used in tests
func CreateEnableEpochsConfig() config.EnableEpochs {
	return withAccountAuthenticationDefaults(config.EnableEpochs{
		SCDeployEnableEpoch:                               1,
		BuiltInFunctionsEnableEpoch:                       0,
		RelayedTransactionsEnableEpoch:                    UnreachableEpoch,
		PenalizedTooMuchGasEnableEpoch:                    UnreachableEpoch,
		SwitchJailWaitingEnableEpoch:                      UnreachableEpoch,
		SwitchHysteresisForMinNodesEnableEpoch:            UnreachableEpoch,
		BelowSignedThresholdEnableEpoch:                   UnreachableEpoch,
		TransactionSignedWithTxHashEnableEpoch:            UnreachableEpoch,
		MetaProtectionEnableEpoch:                         UnreachableEpoch,
		AheadOfTimeGasUsageEnableEpoch:                    UnreachableEpoch,
		GasPriceModifierEnableEpoch:                       UnreachableEpoch,
		RepairCallbackEnableEpoch:                         UnreachableEpoch,
		BlockGasAndFeesReCheckEnableEpoch:                 UnreachableEpoch,
		StakingV2EnableEpoch:                              1,
		StakeEnableEpoch:                                  0,
		DoubleKeyProtectionEnableEpoch:                    0,
		ESDTEnableEpoch:                                   UnreachableEpoch,
		GovernanceEnableEpoch:                             UnreachableEpoch,
		GovernanceDisableProposeEnableEpoch:               UnreachableEpoch,
		GovernanceFixesEnableEpoch:                        UnreachableEpoch,
		DelegationManagerEnableEpoch:                      UnreachableEpoch,
		DelegationSmartContractEnableEpoch:                UnreachableEpoch,
		CorrectLastUnjailedEnableEpoch:                    UnreachableEpoch,
		BalanceWaitingListsEnableEpoch:                    UnreachableEpoch,
		ReturnDataToLastTransferEnableEpoch:               UnreachableEpoch,
		SenderInOutTransferEnableEpoch:                    UnreachableEpoch,
		RelayedTransactionsV2EnableEpoch:                  UnreachableEpoch,
		UnbondTokensV2EnableEpoch:                         UnreachableEpoch,
		SaveJailedAlwaysEnableEpoch:                       UnreachableEpoch,
		ValidatorToDelegationEnableEpoch:                  UnreachableEpoch,
		ReDelegateBelowMinCheckEnableEpoch:                UnreachableEpoch,
		IncrementSCRNonceInMultiTransferEnableEpoch:       UnreachableEpoch,
		ESDTMultiTransferEnableEpoch:                      UnreachableEpoch,
		GlobalMintBurnDisableEpoch:                        UnreachableEpoch,
		ESDTTransferRoleEnableEpoch:                       UnreachableEpoch,
		ComputeRewardCheckpointEnableEpoch:                UnreachableEpoch,
		SCRSizeInvariantCheckEnableEpoch:                  UnreachableEpoch,
		BackwardCompSaveKeyValueEnableEpoch:               UnreachableEpoch,
		ESDTNFTCreateOnMultiShardEnableEpoch:              UnreachableEpoch,
		MetaESDTSetEnableEpoch:                            UnreachableEpoch,
		AddTokensToDelegationEnableEpoch:                  UnreachableEpoch,
		MultiESDTTransferFixOnCallBackOnEnableEpoch:       UnreachableEpoch,
		OptimizeGasUsedInCrossMiniBlocksEnableEpoch:       UnreachableEpoch,
		CorrectFirstQueuedEpoch:                           UnreachableEpoch,
		CorrectJailedNotUnstakedEmptyQueueEpoch:           UnreachableEpoch,
		FixOOGReturnCodeEnableEpoch:                       UnreachableEpoch,
		RemoveNonUpdatedStorageEnableEpoch:                UnreachableEpoch,
		DeleteDelegatorAfterClaimRewardsEnableEpoch:       UnreachableEpoch,
		OptimizeNFTStoreEnableEpoch:                       UnreachableEpoch,
		CreateNFTThroughExecByCallerEnableEpoch:           UnreachableEpoch,
		StopDecreasingValidatorRatingWhenStuckEnableEpoch: UnreachableEpoch,
		FrontRunningProtectionEnableEpoch:                 UnreachableEpoch,
		IsPayableBySCEnableEpoch:                          UnreachableEpoch,
		CleanUpInformativeSCRsEnableEpoch:                 UnreachableEpoch,
		StorageAPICostOptimizationEnableEpoch:             UnreachableEpoch,
		ESDTRegisterAndSetAllRolesEnableEpoch:             UnreachableEpoch,
		ScheduledMiniBlocksEnableEpoch:                    UnreachableEpoch,
		FailExecutionOnEveryAPIErrorEnableEpoch:           UnreachableEpoch,
		AddFailedRelayedTxToInvalidMBsDisableEpoch:        UnreachableEpoch,
		SCRSizeInvariantOnBuiltInResultEnableEpoch:        UnreachableEpoch,
		CheckCorrectTokenIDForTransferRoleEnableEpoch:     UnreachableEpoch,
		MiniBlockPartialExecutionEnableEpoch:              UnreachableEpoch,
		RefactorPeersMiniBlocksEnableEpoch:                UnreachableEpoch,
		SCProcessorV2EnableEpoch:                          UnreachableEpoch,
		FixRelayedBaseCostEnableEpoch:                     UnreachableEpoch,
		FixRelayedMoveBalanceToNonPayableSCEnableEpoch:    UnreachableEpoch,
	})
}

// GetDefaultCoreComponents -
func GetDefaultCoreComponents(
	enableEpochsHandler common.EnableEpochsHandler,
	epochNotifier process.EpochNotifier,
) *mock.CoreComponentsStub {
	return getDefaultCoreComponents(enableEpochsHandler, &testscommon.EnableRoundsHandlerStub{}, epochNotifier)
}

func getDefaultCoreComponents(
	enableEpochsHandler common.EnableEpochsHandler,
	enableRoundsHandler common.EnableRoundsHandler,
	epochNotifier process.EpochNotifier,
) *mock.CoreComponentsStub {
	return &mock.CoreComponentsStub{
		InternalMarshalizerField:      TestMarshalizer,
		TxMarshalizerField:            TestTxSignMarshalizer,
		VmMarshalizerField:            TestVmMarshalizer,
		HasherField:                   TestHasher,
		TxSignHasherField:             TestTxSignHasher,
		Uint64ByteSliceConverterField: TestUint64Converter,
		AddressPubKeyConverterField:   TestAddressPubkeyConverter,
		ValidatorPubKeyConverterField: TestValidatorPubkeyConverter,
		PathHandlerField:              &testscommon.PathManagerStub{},
		ChainIdCalled: func() string {
			return string(ChainID)
		},
		MinTransactionVersionCalled: func() uint32 {
			return 1
		},
		StatusHandlerField:                 &statusHandlerMock.AppStatusHandlerStub{},
		WatchdogField:                      &testscommon.WatchdogMock{},
		AlarmSchedulerField:                &testscommon.AlarmSchedulerStub{},
		SyncTimerField:                     &testscommon.SyncTimerStub{},
		RoundHandlerField:                  &testscommon.RoundHandlerMock{},
		EconomicsDataField:                 &economicsmocks.EconomicsHandlerMock{},
		RatingsDataField:                   &testscommon.RatingsInfoMock{},
		RaterField:                         &testscommon.RaterMock{},
		GenesisNodesSetupField:             &genesisMocks.NodesSetupStub{},
		GenesisTimeField:                   time.Time{},
		SupernovaGenesisTimeField:          time.Time{},
		EpochNotifierField:                 epochNotifier,
		EnableRoundsHandlerField:           enableRoundsHandler,
		TxVersionCheckField:                versioning.NewTxVersionChecker(MinTransactionVersion),
		ProcessStatusHandlerInternal:       &testscommon.ProcessStatusHandlerStub{},
		EnableEpochsHandlerField:           enableEpochsHandler,
		EpochChangeGracePeriodHandlerField: TestEpochChangeGracePeriod,
		ProcessConfigsHandlerField:         TestProcessConfigsHandler,
		FieldsSizeCheckerField:             &testscommon.FieldsSizeCheckerMock{},
		ChainParametersHandlerField:        &chainParameters.ChainParametersHandlerStub{},
		CommonConfigsHandlerField:          testscommon.GetDefaultCommonConfigsHandler(),
		AntifloodConfigsHandlerField:       &testscommon.AntifloodConfigsHandlerStub{},
		RoundNotifierField:                 forking.NewGenericRoundNotifier(),
	}
}

// GetDefaultProcessComponents -
func GetDefaultProcessComponents() *mock.ProcessComponentsStub {
	return &mock.ProcessComponentsStub{
		NodesCoord: &shardingMocks.NodesCoordinatorMock{},
		ShardCoord: &testscommon.ShardsCoordinatorMock{
			NoShards:     1,
			CurrentShard: 0,
		},
		IntContainer:             &testscommon.InterceptorsContainerStub{},
		ReqFinder:                &dataRetrieverMock.RequestersFinderStub{},
		RoundHandlerField:        &testscommon.RoundHandlerMock{},
		EpochTrigger:             &testscommon.EpochStartTriggerStub{},
		EpochNotifier:            &mock.EpochStartNotifierStub{},
		ForkDetect:               &mock.ForkDetectorStub{},
		BlockProcess:             &mock.BlockProcessorMock{},
		BlackListHdl:             &testscommon.TimeCacheStub{},
		BootSore:                 &mock.BoostrapStorerMock{},
		HeaderSigVerif:           &consensusMocks.HeaderSigVerifierMock{},
		HeaderIntegrVerif:        &mock.HeaderIntegrityVerifierStub{},
		ValidatorStatistics:      &testscommon.ValidatorStatisticsProcessorStub{},
		ValidatorProvider:        &stakingcommon.ValidatorsProviderStub{},
		BlockTrack:               &mock.BlockTrackerStub{},
		PendingMiniBlocksHdl:     &mock.PendingMiniBlocksHandlerStub{},
		ReqHandler:               &testscommon.RequestHandlerStub{},
		TxLogsProcess:            &mock.TxLogProcessorMock{},
		HeaderConstructValidator: &mock.HeaderValidatorStub{},
		MainPeerMapper:           &p2pmocks.NetworkShardingCollectorStub{},
		FullArchivePeerMapper:    &p2pmocks.NetworkShardingCollectorStub{},
		FallbackHdrValidator:     &testscommon.FallBackHeaderValidatorStub{},
		NodeRedundancyHandlerInternal: &mock.RedundancyHandlerStub{
			IsRedundancyNodeCalled: func() bool {
				return false
			},
			IsMainMachineActiveCalled: func() bool {
				return false
			},
			ObserverPrivateKeyCalled: func() crypto.PrivateKey {
				return &mock.PrivateKeyMock{}
			},
		},
		CurrentEpochProviderInternal: &testscommon.CurrentEpochProviderStub{},
		HistoryRepositoryInternal:    &dblookupextMock.HistoryRepositoryStub{},
		HardforkTriggerField:         &testscommon.HardforkTriggerStub{},
		WhiteListHandlerInternal:     &testscommon.WhiteListHandlerStub{},
	}
}

// GetDefaultDataComponents -
func GetDefaultDataComponents() *mock.DataComponentsStub {
	return &mock.DataComponentsStub{
		BlockChain: &testscommon.ChainHandlerMock{},
		Store:      &storageStubs.ChainStorerStub{},
		DataPool:   &dataRetrieverMock.PoolsHolderMock{},
		MbProvider: &mock.MiniBlocksProviderStub{},
	}
}

// GetDefaultCryptoComponents -
func GetDefaultCryptoComponents() *mock.CryptoComponentsStub {
	return &mock.CryptoComponentsStub{
		AccountRegistry:         &cryptoMocks.AccountSignatureRegistryStub{},
		PubKey:                  &mock.PublicKeyMock{},
		PrivKey:                 &mock.PrivateKeyMock{},
		PubKeyString:            "pubKey",
		PubKeyBytes:             []byte("pubKey"),
		BlockSig:                &mock.SignerMock{},
		TxSig:                   &mock.SignerMock{},
		MultiSigContainer:       cryptoMocks.NewMultiSignerContainerMock(TestMultiSig),
		PeerSignHandler:         &mock.PeerSignatureHandler{},
		BlKeyGen:                &mock.KeyGenMock{},
		TxKeyGen:                &mock.KeyGenMock{},
		MsgSigVerifier:          &testscommon.MessageSignVerifierMock{},
		ManagedPeersHolderField: &testscommon.ManagedPeersHolderStub{},
		KeysHandlerField:        &testscommon.KeysHandlerStub{},
	}
}

// GetDefaultStateComponents -
func GetDefaultStateComponents() *testFactory.StateComponentsMock {
	return &testFactory.StateComponentsMock{
		PeersAcc:         &stateMock.AccountsStub{},
		Accounts:         &stateMock.AccountsStub{},
		AccountsProposal: &stateMock.AccountsStub{},
		AccountsRepo:     &stateMock.AccountsRepositoryStub{},
		Tries:            &trieMock.TriesHolderStub{},
		StorageManagers: map[string]common.StorageManager{
			"0":                                     &storageManager.StorageManagerStub{},
			dataRetriever.UserAccountsUnit.String(): &storageManager.StorageManagerStub{},
			dataRetriever.PeerAccountsUnit.String(): &storageManager.StorageManagerStub{},
		},
		MissingNodesNotifier: &testscommon.MissingTrieNodesNotifierStub{},
		ChangesCollector:     &stateMock.StateAccessesCollectorStub{},
	}
}

// GetDefaultNetworkComponents -
func GetDefaultNetworkComponents() *mock.NetworkComponentsStub {
	return &mock.NetworkComponentsStub{
		Messenger:                        &p2pmocks.MessengerStub{},
		InputAntiFlood:                   &mock.P2PAntifloodHandlerStub{},
		OutputAntiFlood:                  &mock.P2PAntifloodHandlerStub{},
		PeerBlackList:                    &mock.PeerBlackListCacherStub{},
		PeersRatingHandlerField:          &p2pmocks.PeersRatingHandlerStub{},
		PeersRatingMonitorField:          &p2pmocks.PeersRatingMonitorStub{},
		FullArchiveNetworkMessengerField: &p2pmocks.MessengerStub{},
		PreferredPeersHolder:             &p2pmocks.PeersHolderStub{},
		FullArchivePreferredPeersHolder:  &p2pmocks.PeersHolderStub{},
	}
}

// GetDefaultStatusComponents -
func GetDefaultStatusComponents() *mock.StatusComponentsStub {
	return &mock.StatusComponentsStub{
		Outport:              disabledOutport.NewDisabledOutport(),
		SoftwareVersionCheck: &mock.SoftwareVersionCheckerMock{},
	}
}

// getDefaultBootstrapComponents -
func getDefaultBootstrapComponents(shardCoordinator sharding.Coordinator, handler common.EnableEpochsHandler, roundsHandler common.EnableRoundsHandler) *mainFactoryMocks.BootstrapComponentsStub {
	var versionedHeaderFactory nodeFactory.VersionedHeaderFactory

	headerVersionHandler := &testscommon.HeaderVersionHandlerStub{
		GetVersionCalled: func(epoch uint32, round uint64) string {
			if handler.IsFlagEnabledInEpoch(common.SupernovaFlag, epoch) &&
				roundsHandler.IsFlagEnabledInRound(common.SupernovaRoundFlag, round) {
				return "3"
			}
			if handler.IsFlagEnabledInEpoch(common.AndromedaFlag, epoch) {
				return "2"
			}
			return "1"
		},
	}
	versionedHeaderFactory, _ = hdrFactory.NewShardHeaderFactory(headerVersionHandler)
	if shardCoordinator.SelfId() == core.MetachainShardId {
		versionedHeaderFactory, _ = hdrFactory.NewMetaHeaderFactory(headerVersionHandler)
	}

	return &mainFactoryMocks.BootstrapComponentsStub{
		Bootstrapper: &bootstrapMocks.EpochStartBootstrapperStub{
			TrieHolder:      &trieMock.TriesHolderStub{},
			StorageManagers: map[string]common.StorageManager{"0": &storageManager.StorageManagerStub{}},
			BootstrapCalled: nil,
		},
		BootstrapParams:            &bootstrapMocks.BootstrapParamsHandlerMock{},
		NodeRole:                   "",
		ShCoordinator:              shardCoordinator,
		HdrVersionHandler:          headerVersionHandler,
		VersionedHdrFactory:        versionedHeaderFactory,
		HdrIntegrityVerifier:       &mock.HeaderIntegrityVerifierStub{},
		GuardedAccountHandlerField: &guardianMocks.GuardedAccountHandlerStub{},
	}
}

// IsInterfaceNil returns true if there is no value under the interface
func (tpn *TestProcessorNode) IsInterfaceNil() bool {
	return tpn == nil
}

// GetTokenIdentifier returns the token identifier from the metachain for the given ticker
func GetTokenIdentifier(nodes []*TestProcessorNode, ticker []byte) []byte {
	for _, n := range nodes {
		if n.ShardCoordinator.SelfId() != core.MetachainShardId {
			continue
		}

		acc, _ := n.AccntState.LoadAccount(vm.ESDTSCAddress)
		userAcc, _ := acc.(state.UserAccountHandler)

		chLeaves := &common.TrieIteratorChannels{
			LeavesChan: make(chan core.KeyValueHolder, common.TrieLeavesChannelDefaultCapacity),
			ErrChan:    errChan.NewErrChanWrapper(),
		}
		_ = userAcc.GetAllLeaves(chLeaves, context.Background())
		for leaf := range chLeaves.LeavesChan {
			if !bytes.HasPrefix(leaf.Key(), ticker) {
				continue
			}

			return leaf.Key()
		}

		err := chLeaves.ErrChan.ReadFromChanNonBlocking()
		if err != nil {
			log.Error("error getting all leaves from channel", "err", err)
		}
	}

	return nil
}

func createTxsSender(shardCoordinator storage.ShardCoordinator, messenger txsSender.NetworkMessenger) process.TxsSenderHandler {
	txAccumulatorConfig := config.TxAccumulatorConfig{
		MaxAllowedTimeInMilliseconds:   10,
		MaxDeviationTimeInMilliseconds: 1,
	}
	dataPacker, err := partitioning.NewSimpleDataPacker(TestMarshalizer)
	log.LogIfError(err)

	argsTxsSender := txsSender.ArgsTxsSenderWithAccumulator{
		Marshaller:       TestMarshalizer,
		ShardCoordinator: shardCoordinator,
		NetworkMessenger: messenger,
		DataPacker:       dataPacker,
		AntifloodConfigHandler: &testscommon.AntifloodConfigsHandlerStub{
			GetCurrentConfigCalled: func() config.AntifloodConfigByRound {
				return config.AntifloodConfigByRound{
					TxAccumulator: txAccumulatorConfig,
				}
			},
		},
	}
	txsSenderHandler, err := txsSender.NewTxsSenderWithAccumulator(argsTxsSender)
	log.LogIfError(err)

	return txsSenderHandler
}

func getDefaultVMConfig() *config.VirtualMachineConfig {
	return &config.VirtualMachineConfig{
		WasmVMVersions: []config.WasmVMVersionByEpoch{
			{StartEpoch: 0, Version: "*"},
		},
		TransferAndExecuteByUserAddresses: []string{"erd1qqqqqqqqqqqqqpgqr46jrxr6r2unaqh75ugd308dwx5vgnhwh47qtvepe3"},
	}
}

func getDefaultNodesSetup(maxShards, numNodes uint32, address []byte, pksBytes map[uint32][]byte) sharding.GenesisNodesSetupHandler {
	return &genesisMocks.NodesSetupStub{
		InitialNodesInfoCalled: func() (m map[uint32][]nodesCoordinator.GenesisNodeInfoHandler, m2 map[uint32][]nodesCoordinator.GenesisNodeInfoHandler) {
			oneMap := make(map[uint32][]nodesCoordinator.GenesisNodeInfoHandler)
			for i := uint32(0); i < maxShards; i++ {
				oneMap[i] = append(oneMap[i], mock.NewNodeInfo(address, pksBytes[i], i, InitialRating))
			}
			oneMap[core.MetachainShardId] = append(oneMap[core.MetachainShardId],
				mock.NewNodeInfo(address, pksBytes[core.MetachainShardId], core.MetachainShardId, InitialRating))
			return oneMap, nil
		},
		InitialNodesInfoForShardCalled: func(shardId uint32) (handlers []nodesCoordinator.GenesisNodeInfoHandler, handlers2 []nodesCoordinator.GenesisNodeInfoHandler, err error) {
			list := make([]nodesCoordinator.GenesisNodeInfoHandler, 0)
			list = append(list, mock.NewNodeInfo(address, pksBytes[shardId], shardId, InitialRating))
			return list, nil, nil
		},
		MinNumberOfNodesCalled: func() uint32 {
			return numNodes
		},
	}
}

func getDefaultNodesCoordinator(maxShards uint32, pksBytes map[uint32][]byte) nodesCoordinator.NodesCoordinator {
	return &shardingMocks.NodesCoordinatorStub{
		ComputeConsensusGroupCalled: func(randomness []byte, round uint64, shardId uint32, epoch uint32) (leader nodesCoordinator.Validator, validators []nodesCoordinator.Validator, err error) {
			v, _ := nodesCoordinator.NewValidator(pksBytes[shardId], 1, defaultChancesSelection)
			return v, []nodesCoordinator.Validator{v}, nil
		},
		GetAllValidatorsPublicKeysCalled: func() (map[uint32][][]byte, error) {
			keys := make(map[uint32][][]byte)
			for shardID := uint32(0); shardID < maxShards; shardID++ {
				keys[shardID] = append(keys[shardID], pksBytes[shardID])
			}

			shardID := core.MetachainShardId
			keys[shardID] = append(keys[shardID], pksBytes[shardID])

			return keys, nil
		},
		GetValidatorWithPublicKeyCalled: func(publicKey []byte) (nodesCoordinator.Validator, uint32, error) {
			validatorInstance, _ := nodesCoordinator.NewValidator(publicKey, defaultChancesSelection, 1)
			return validatorInstance, 0, nil
		},
	}
}

// GetDefaultEnableEpochsConfig returns a default EnableEpochs config
func GetDefaultEnableEpochsConfig() *config.EnableEpochs {
	cfg := withAccountAuthenticationDefaults(config.EnableEpochs{
		OptimizeGasUsedInCrossMiniBlocksEnableEpoch:     UnreachableEpoch,
		ScheduledMiniBlocksEnableEpoch:                  UnreachableEpoch,
		MiniBlockPartialExecutionEnableEpoch:            UnreachableEpoch,
		FailExecutionOnEveryAPIErrorEnableEpoch:         UnreachableEpoch,
		DynamicGasCostForDataTrieStorageLoadEnableEpoch: UnreachableEpoch,
		StakingV4Step1EnableEpoch:                       UnreachableEpoch,
		StakingV4Step2EnableEpoch:                       UnreachableEpoch,
		StakingV4Step3EnableEpoch:                       UnreachableEpoch,
		AndromedaEnableEpoch:                            UnreachableEpoch,
		SupernovaEnableEpoch:                            UnreachableEpoch,
	})
	return &cfg
}

// GetDefaultRoundsConfig -
func GetDefaultRoundsConfig() config.RoundConfig {
	return config.RoundConfig{
		RoundActivations: map[string]config.ActivationRoundByName{
			"DisableAsyncCallV1": {
				Round: "9999999",
			},
			"SupernovaEnableRound": {
				Round: "9999999",
			},
		},
	}
}
