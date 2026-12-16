package config

import p2pConfig "github.com/multiversx/mx-chain-go/p2p/config"

// CacheConfig will map the cache configuration
type CacheConfig struct {
	Name                 string
	Type                 string
	Capacity             uint32
	SizePerSender        uint32
	SizeInBytes          uint64
	SizeInBytesPerSender uint32
	Shards               uint32
}

// TxCacheBoundsConfig will map the transactions cache bounds config
type TxCacheBoundsConfig struct {
	MaxNumBytesPerSenderUpperBound uint32
	MaxTrackedBlocks               uint32
	PropagationGracePeriodMs       uint32
	MaxTxNonceDeltaAllowed         int
}

// TxCacheSelectionConfig will map the mempool selection config
type TxCacheSelectionConfig struct {
	SelectionGasBandwidthIncreasePercent          uint32
	SelectionGasBandwidthIncreaseScheduledPercent uint32
	SelectionGasRequested                         uint64
	SelectionMaxNumTxs                            int
	SelectionLoopDurationCheckInterval            int
}

// AOTSelectionConfig will map the ahead-of-time transaction selection config
type AOTSelectionConfig struct {
	Enabled            bool
	CacheSize          int
	SelectionTimeoutMs int
}

// HeadersPoolConfig will map the headers cache configuration
type HeadersPoolConfig struct {
	MaxHeadersPerShard            int
	NumElementsToRemoveOnEviction int
}

// ProofsPoolConfig will map the proofs cache configuration
type ProofsPoolConfig struct {
	CleanupNonceDelta uint64
	BucketSize        int
}

// ExecutionResultInclusionEstimatorConfig will map the EIE configuration - supplied at construction, read-only thereafter.
type ExecutionResultInclusionEstimatorConfig struct {
	SafetyMargin       uint64
	MaxResultsPerBlock uint64
}

// DBConfig will map the database configuration
type DBConfig struct {
	FilePath            string
	Type                string
	BatchDelaySeconds   int
	MaxBatchSize        int
	MaxOpenFiles        int
	UseTmpAsFilePath    bool
	ShardIDProviderType string
	NumShards           int32
	// BloomFilterBitsPerKey == 0, the Bloom filter is disabled.
	// Otherwise, it specifies the number of bits per key used by the Bloom filter.
	BloomFilterBitsPerKey int
	// PebbleProfile selects the pebble tuning profile for the PebbleDB type; empty means the default profile
	PebbleProfile string
}

// StorageEngineConfig holds the process-wide resources shared by the pebble persisters
type StorageEngineConfig struct {
	// SharedCacheSizeMB == 0 gives each pebble persister a small private cache instead of one shared cache
	SharedCacheSizeMB   uint32
	SharedFileCacheSize uint32
}

// StorageConfig will map the storage unit configuration
type StorageConfig struct {
	Cache CacheConfig
	DB    DBConfig
}

// TrieSyncStorageConfig will map trie sync storage configuration
type TrieSyncStorageConfig struct {
	Capacity    uint32
	SizeInBytes uint64
	EnableDB    bool
	DB          DBConfig
}

// PubkeyConfig will map the public key configuration
type PubkeyConfig struct {
	Length          int
	Type            string
	SignatureLength int
	Hrp             string
}

// TypeConfig will map the string type configuration
type TypeConfig struct {
	Type string
}

// MarshalizerConfig holds the marshalizer related configuration
type MarshalizerConfig struct {
	Type string
	// TODO check if we still need this
	SizeCheckDelta uint32
}

// ConsensusConfig holds the consensus configuration parameters
type ConsensusConfig struct {
	Type string
}

// NTPConfig will hold the configuration for NTP queries
type NTPConfig struct {
	Hosts                []string
	Port                 int
	TimeoutMilliseconds  int
	SyncPeriodSeconds    int
	Version              int
	OutOfBoundsThreshold int
}

// EvictionWaitingListConfig will hold the configuration for the EvictionWaitingList
type EvictionWaitingListConfig struct {
	RootHashesSize uint
	HashesSize     uint
	DB             DBConfig
}

// EpochStartConfig will hold the configuration of EpochStart settings
type EpochStartConfig struct {
	MinShuffledOutRestartThreshold    float64
	MaxShuffledOutRestartThreshold    float64
	MinNumConnectedPeersToStart       int
	MinNumOfPeersToConsiderBlockValid int
	GenesisEpoch                      uint32
}

// BlockSizeThrottleConfig will hold the configuration for adaptive block size throttle
type BlockSizeThrottleConfig struct {
	MinSizeInBytes        uint32
	MaxSizeInBytes        uint32
	MaxExecResSizeInBytes uint32
}

// SoftwareVersionConfig will hold the configuration for software version checker
type SoftwareVersionConfig struct {
	StableTagLocation        string
	PollingIntervalInMinutes int
}

// GatewayMetricsConfig will hold the configuration for gateway endpoint configuration
type GatewayMetricsConfig struct {
	URL string
}

// HeartbeatV2Config will hold the configuration for heartbeat v2
type HeartbeatV2Config struct {
	PeerAuthenticationTimeBetweenSendsInSec          int64
	PeerAuthenticationTimeBetweenSendsWhenErrorInSec int64
	PeerAuthenticationTimeThresholdBetweenSends      float64
	HeartbeatTimeBetweenSendsInSec                   int64
	HeartbeatTimeBetweenSendsDuringBootstrapInSec    int64
	HeartbeatTimeBetweenSendsWhenErrorInSec          int64
	HeartbeatTimeThresholdBetweenSends               float64
	HeartbeatExpiryTimespanInSec                     int64
	MinPeersThreshold                                float32
	DelayBetweenPeerAuthenticationRequestsInSec      int64
	PeerAuthenticationMaxTimeoutForRequestsInSec     int64
	PeerShardTimeBetweenSendsInSec                   int64
	PeerShardTimeThresholdBetweenSends               float64
	MaxMissingKeysInRequest                          uint32
	MaxDurationPeerUnresponsiveInSec                 int64
	HideInactiveValidatorIntervalInSec               int64
	HeartbeatPool                                    CacheConfig
	HardforkTimeBetweenSendsInSec                    int64
	TimeBetweenConnectionsMetricsUpdateInSec         int64
	TimeToReadDirectConnectionsInSec                 int64
	PeerAuthenticationTimeBetweenChecksInSec         int64
}

// Config will hold the entire application configuration parameters
type Config struct {
	HardforkRoundExclusions    []HardforkRoundExclusionConfig
	HardforkRecoveryCheckpoint HardforkRecoveryCheckpointConfig

	MiniBlocksStorage               StorageConfig
	PeerBlockBodyStorage            StorageConfig
	BlockHeaderStorage              StorageConfig
	TxStorage                       StorageConfig
	UnsignedTransactionStorage      StorageConfig
	RewardTxStorage                 StorageConfig
	ShardHdrNonceHashStorage        StorageConfig
	MetaHdrNonceHashStorage         StorageConfig
	StatusMetricsStorage            StorageConfig
	ReceiptsStorage                 StorageConfig
	ScheduledSCRsStorage            StorageConfig
	SmartContractsStorage           StorageConfig
	SmartContractsStorageForSCQuery StorageConfig
	TrieEpochRootHashStorage        StorageConfig
	SmartContractsStorageSimulate   StorageConfig
	StateAccessesStorage            StorageConfig

	ExecutionResultInclusionEstimator ExecutionResultInclusionEstimatorConfig

	BootstrapStorage        StorageConfig
	MetaBlockStorage        StorageConfig
	ProofsStorage           StorageConfig
	ExecutionResultsStorage StorageConfig

	AccountsTrieStorage          StorageConfig
	PeerAccountsTrieStorage      StorageConfig
	EvictionWaitingList          EvictionWaitingListConfig
	StateTriesConfig             StateTriesConfig
	StateAccessesCollectorConfig StateAccessesCollectorConfig
	TrieStorageManagerConfig     TrieStorageManagerConfig
	TrieLeavesRetrieverConfig    TrieLeavesRetrieverConfig
	TrieOperations               TrieOperationsConfig
	BadBlocksCache               CacheConfig

	TxBlockBodyDataPool          CacheConfig
	PeerBlockBodyDataPool        CacheConfig
	TxDataPool                   CacheConfig
	TxCacheBounds                TxCacheBoundsConfig
	TxCacheSelection             TxCacheSelectionConfig
	AOTSelection                 AOTSelectionConfig
	UnsignedTransactionDataPool  CacheConfig
	RewardTransactionDataPool    CacheConfig
	TrieNodesChunksDataPool      CacheConfig
	WhiteListPool                CacheConfig
	WhiteListerVerifiedTxs       CacheConfig
	SmartContractDataPool        CacheConfig
	ValidatorInfoPool            CacheConfig
	ExecutedMiniBlocksCache      CacheConfig
	PostProcessTransactionsCache CacheConfig
	HeaderBodyCacheConfig        HeaderBodyCacheConfig
	TrieSyncStorage              TrieSyncStorageConfig
	EpochStartConfig             EpochStartConfig
	AddressPubkeyConverter       PubkeyConfig
	ValidatorPubkeyConverter     PubkeyConfig
	Hasher                       TypeConfig
	MultisigHasher               TypeConfig
	Marshalizer                  MarshalizerConfig
	VmMarshalizer                TypeConfig
	TxSignMarshalizer            TypeConfig
	TxSignHasher                 TypeConfig

	PublicKeyShardId      CacheConfig
	PublicKeyPeerId       CacheConfig
	PeerIdShardId         CacheConfig
	PublicKeyPIDSignature CacheConfig
	PeerHonesty           CacheConfig

	Antiflood            AntifloodConfig
	WebServerAntiflood   WebServerAntifloodConfig
	ResourceStats        ResourceStatsConfig
	HeartbeatV2          HeartbeatV2Config
	ValidatorStatistics  ValidatorStatisticsConfig
	GeneralSettings      GeneralSettingsConfig
	Consensus            ConsensusConfig
	StoragePruning       StoragePruningConfig
	StorageEngine        StorageEngineConfig
	LogsAndEvents        LogsAndEventsConfig
	HardwareRequirements HardwareRequirementsConfig

	NTPConfig               NTPConfig
	HeadersPoolConfig       HeadersPoolConfig
	ProofsPoolConfig        ProofsPoolConfig
	BlockSizeThrottleConfig BlockSizeThrottleConfig
	VirtualMachine          VirtualMachineServicesConfig
	BuiltInFunctions        BuiltInFunctionsConfig

	Hardfork HardforkConfig
	Debug    DebugConfig
	Health   HealthServiceConfig

	SoftwareVersionConfig SoftwareVersionConfig
	GatewayMetricsConfig  GatewayMetricsConfig
	DbLookupExtensions    DbLookupExtensionsConfig
	Versions              VersionsConfig
	Logs                  LogsConfig
	TrieSync              TrieSyncConfig
	Requesters            RequesterConfig
	VMOutputCacher        CacheConfig

	PeersRatingConfig PeersRatingConfig

	InterceptedDataVerifier InterceptedDataVerifierConfig
	DirectSentTransactions  DirectSentTransactionsConfig
}

// HardforkRoundExclusionConfig defines an inclusive interval of rounds which cannot be accepted.
type HardforkRoundExclusionConfig struct {
	StartRound uint64
	EndRound   uint64
}

type HardforkRecoveryCheckpointConfig struct {
	Enabled bool
	Round   uint64
	Headers []HardforkRecoveryHeaderConfig
}

type HardforkRecoveryHeaderConfig struct {
	ShardID uint32
	Hash    string
}

// PeersRatingConfig will hold settings related to peers rating
type PeersRatingConfig struct {
	TopRatedCacheCapacity int
	BadRatedCacheCapacity int
}

// LogsConfig will hold settings related to the logging sub-system
type LogsConfig struct {
	LogFileLifeSpanInSec int
	LogFileLifeSpanInMB  int
}

// StoragePruningConfig will hold settings related to storage pruning
type StoragePruningConfig struct {
	Enabled                              bool
	ValidatorCleanOldEpochsData          bool
	ObserverCleanOldEpochsData           bool
	AccountsTrieCleanOldEpochsData       bool
	AccountsTrieSkipRemovalCustomPattern string
	NumEpochsToKeep                      uint64
	NumActivePersisters                  uint64
	AssumedPeersNumActivePersisters      uint32
	FullArchiveNumActivePersisters       uint32
	FullHistoryMaxConcurrentColdOpens    uint32
	FullHistoryColdOpensPerSecond        uint32
	FullHistoryColdOpensBurst            uint32
}

// HeaderBodyCacheConfig will hold settings related with header body cache
type HeaderBodyCacheConfig struct {
	Capacity int
}

// ResourceStatsConfig will hold all resource stats settings
type ResourceStatsConfig struct {
	Enabled              bool
	RefreshIntervalInSec int
}

// ValidatorStatisticsConfig will hold validator statistics specific settings
type ValidatorStatisticsConfig struct {
	CacheRefreshIntervalInSec uint32
}

// MaxNodesChangeConfig defines a config change tuple, with a maximum number enabled in a certain epoch number
type MaxNodesChangeConfig struct {
	EpochEnable            uint32
	MaxNumNodes            uint32
	NodesToShufflePerShard uint32
}

// MultiSignerConfig defines a config tuple for a BLS multi-signer that activates in a certain epoch
type MultiSignerConfig struct {
	EnableEpoch uint32
	Type        string
}

// EpochChangeGracePeriodByEpoch defines a config tuple for the epoch change grace period
type EpochChangeGracePeriodByEpoch struct {
	EnableEpoch         uint32
	GracePeriodInRounds uint32
}

// ConsensusConfigByEpoch defines consensus configuration parameters by epoch
type ConsensusConfigByEpoch struct {
	EnableEpoch uint32

	NumRoundsToWaitBeforeSignalingChronologyStuck uint32
}

// ConsensusConfigByRound defines consensus configuration parameters by round
type ConsensusConfigByRound struct {
	EnableRound                uint64
	SubroundsTiming            []SubroundTiming
	ProcessingThresholdPercent uint32
}

// SubroundTiming holds the start and end time ratios (of the round duration) for a single subround
type SubroundTiming struct {
	StartTime float64
	EndTime   float64
}

// EpochStartConfigByEpoch defines epoch start configuration parameters by epoch
type EpochStartConfigByEpoch struct {
	EnableEpoch uint32

	GracePeriodRounds uint32
}

// EpochStartConfigByRound defines epoch start configuration parameters by round
type EpochStartConfigByRound struct {
	EnableRound uint64

	// MaxRoundsWithoutCommittedStartInEpochBlock defines the maximum rounds to wait for start in epoch block to be committed,
	// before a special action to be applied
	MaxRoundsWithoutCommittedStartInEpochBlock uint32
}

// ProcessConfigByEpoch defines process configuration parameters by epoch
type ProcessConfigByEpoch struct {
	EnableEpoch uint32

	// MaxMetaNoncesBehind defines the maximum difference between the current meta block nonce and the processed meta block
	// nonce before a shard is considered stuck
	MaxMetaNoncesBehind uint32

	// MaxMetaNoncesBehindForGlobalStuck defines the maximum difference between the current meta block nonce and the processed
	// meta block nonce for any shard, where the chain is considered stuck and enters recovery

	MaxMetaNoncesBehindForGlobalStuck uint32

	// MaxShardNoncesBehind defines the maximum difference between the current shard block nonce and the last notarized
	// shard block nonce by meta, before meta is considered stuck
	MaxShardNoncesBehind uint32
}

// ProcessConfigByRound defines process configuration parameters by round
type ProcessConfigByRound struct {
	EnableRound uint64

	// MaxRoundsWithoutNewBlockReceived defines the maximum number of rounds to wait for a new block to be received,
	// before a special action to be applied
	MaxRoundsWithoutNewBlockReceived uint32

	// MaxRoundsWithoutCommittedBlock defines the maximum rounds to wait for a new block to be committed,
	// before a special action to be applied
	MaxRoundsWithoutCommittedBlock uint32

	// RoundModulusTriggerWhenSyncIsStuck defines a round modulus on which a trigger for an action when sync is stuck will be released
	RoundModulusTriggerWhenSyncIsStuck uint32

	// MaxSyncWithErrorsAllowed defines the maximum allowed number of sync with errors,
	// before a special action to be applied
	MaxSyncWithErrorsAllowed uint32

	// Max number of rounds unprocessed miniblocks are kept in pool
	MaxRoundsToKeepUnprocessedMiniBlocks uint64

	// Max number of rounds unprocessed transactions are kept in pool
	MaxRoundsToKeepUnprocessedTransactions uint64

	NumFloodingRoundsFastReacting uint32
	NumFloodingRoundsSlowReacting uint32
	NumFloodingRoundsOutOfSpecs   uint32

	MaxConsecutiveRoundsOfRatingDecrease uint64
	MaxRoundsOfInactivityAccepted        uint64
	MaxBlockProcessingTimeMs             uint32
	NumHeadersToRequestInAdvance         uint64

	// ExtraDelayForBroadcastBlockInfoMs defines the wait, in milliseconds, between the block broadcast and the
	// moment when its components, like mini blocks, would be broadcast too
	ExtraDelayForBroadcastBlockInfoMs uint32

	// ExtraDelayBetweenBroadcastMbsAndTxsMs defines the wait, in milliseconds, since the mini blocks have been
	// broadcast and the moment when their transactions would be broadcast too
	ExtraDelayBetweenBroadcastMbsAndTxsMs uint32

	// ExtraDelayForRequestBlockInfoMs defines the wait, in milliseconds, since a block has been observed and the
	// moment when its components, like mini blocks and transactions, would be requested too if still missing.
	// It must exceed the sender's broadcast chain (ExtraDelayForBroadcastBlockInfoMs +
	// ExtraDelayBetweenBroadcastMbsAndTxsMs) plus the gossip delivery time of the broadcast data
	ExtraDelayForRequestBlockInfoMs uint32
}

// GeneralSettingsConfig will hold the general settings for a node
type GeneralSettingsConfig struct {
	StatusPollingIntervalSec int
	// TODO: add config per epoch for supernova
	MaxComputableRounds              uint64
	StartInEpochEnabled              bool
	ChainID                          string
	MinTransactionVersion            uint32
	GenesisString                    string
	GenesisMaxNumberOfShards         uint32
	SyncProcessTimeInMillis          uint32
	SyncProcessTimeSupernovaInMillis uint32
	SetGuardianEpochsDelay           uint32
	MaxProposalNonceGap              uint64
	ChainParametersByEpoch           []ChainParametersByEpochConfig
	EpochChangeGracePeriodByEpoch    []EpochChangeGracePeriodByEpoch
	ProcessConfigsByEpoch            []ProcessConfigByEpoch
	ProcessConfigsByRound            []ProcessConfigByRound `toml:"ProcessConfigsByRound"`
	EpochStartConfigsByEpoch         []EpochStartConfigByEpoch
	EpochStartConfigsByRound         []EpochStartConfigByRound
	ConsensusConfigsByEpoch          []ConsensusConfigByEpoch
	ConsensusConfigsByRound          []ConsensusConfigByRound
}

// HardwareRequirementsConfig will hold the hardware requirements config
type HardwareRequirementsConfig struct {
	CPUFlags []string
}

// FacadeConfig will hold different configuration option that will be passed to the node facade
type FacadeConfig struct {
	RestApiInterface            string
	PprofEnabled                bool
	P2PPrometheusMetricsEnabled bool
	TxCacheSelectionConfig      TxCacheSelectionConfig
}

// StateTriesConfig will hold information about state tries
type StateTriesConfig struct {
	SnapshotsEnabled            bool
	AccountsStatePruningEnabled bool
	PeerStatePruningEnabled     bool
	MaxStateTrieLevelInMemory   uint
	MaxPeerTrieLevelInMemory    uint
	StateStatisticsEnabled      bool
}

// StateAccessesCollectorConfig will hold information about state accesses collector
type StateAccessesCollectorConfig struct {
	TypesToCollect     []string
	SaveToStorage      bool
	WithAccountChanges bool
}

// TrieStorageManagerConfig will hold config information about trie storage manager
type TrieStorageManagerConfig struct {
	PruningBufferLen           uint32
	SnapshotsBufferLen         uint32
	SnapshotsGoroutinesPerCore uint32
}

// EndpointsThrottlersConfig holds a pair of an endpoint and its maximum number of simultaneous go routines
type EndpointsThrottlersConfig struct {
	Endpoint         string
	MaxNumGoRoutines int32
}

// WebServerAntifloodConfig will hold the anti-flooding parameters for the web server
type WebServerAntifloodConfig struct {
	WebServerAntifloodEnabled          bool
	SimultaneousRequests               uint32
	SameSourceRequests                 uint32
	SameSourceResetIntervalInSec       uint32
	TrieOperationsDeadlineMilliseconds uint32
	GetAddressesBulkMaxSize            uint32
	MaxNumTxsInPoolResponse            uint32
	MaxBytesInPoolResponse             uint64
	VMQueryMaxNumArgs                  uint32
	MaxRequestBodySizeInBytes          uint32
	MaxTransactionsPerSendMultiple     uint32
	MaxSendMultipleBodyBytes           uint32
	VmQueryDelayAfterStartInSec        uint32
	EndpointsThrottlers                []EndpointsThrottlersConfig
	TransferLimits                     TransferLimitsConfig
}

// BlackListConfig will hold the p2p peer black list threshold values
type BlackListConfig struct {
	ThresholdNumMessagesPerInterval uint32
	ThresholdSizePerInterval        uint64
	NumFloodingRounds               uint32
	PeerBanDurationInSeconds        uint32
}

// TopicMaxMessagesConfig will hold the maximum number of messages/sec per topic value
type TopicMaxMessagesConfig struct {
	Topic             string
	NumMessagesPerSec uint32
}

// TopicAntifloodConfig will hold the maximum values per second to be used in certain topics
type TopicAntifloodConfig struct {
	DefaultMaxMessagesPerSec uint32
	MaxMessages              []TopicMaxMessagesConfig
}

// TxAccumulatorConfig will hold the tx accumulator config values
type TxAccumulatorConfig struct {
	MaxAllowedTimeInMilliseconds   uint32
	MaxDeviationTimeInMilliseconds uint32
}

// AntifloodConfig will hold all p2p antiflood parameters
type AntifloodConfig struct {
	Enabled                              bool
	MaxAllowedTrieNodeChunks             uint32
	TrieNodeChunksInactivityTimeoutInSec int64
	ConfigsByRound                       []AntifloodConfigByRound
}

// AntifloodConfigByRound will hold antiflood parameters by round
type AntifloodConfigByRound struct {
	Round                               uint64
	NumConcurrentResolverJobs           int32
	NumConcurrentResolvingTrieNodesJobs int32
	OutOfSpecs                          FloodPreventerConfig
	FastReacting                        FloodPreventerConfig
	SlowReacting                        FloodPreventerConfig
	PeerMaxOutput                       FloodPreventerConfig
	Cache                               CacheConfig
	Topic                               TopicAntifloodConfig
	TxAccumulator                       TxAccumulatorConfig
}

// FloodPreventerConfig will hold all flood preventer parameters
type FloodPreventerConfig struct {
	IntervalInSeconds uint32
	ReservedPercent   float32
	PeerMaxInput      AntifloodLimitsConfig
	BlackList         BlackListConfig
}

// AntifloodLimitsConfig will hold the maximum antiflood limits in both number of messages and total
// size of the messages
type AntifloodLimitsConfig struct {
	BaseMessagesPerInterval uint32
	TotalSizePerInterval    uint64
	IncreaseFactor          IncreaseFactorConfig
}

// IncreaseFactorConfig defines the configurations used to increase the set values of a flood preventer
type IncreaseFactorConfig struct {
	Threshold uint32
	Factor    float32
}

// VirtualMachineServicesConfig holds configuration for the Virtual Machine(s): both querying and execution services.
type VirtualMachineServicesConfig struct {
	Execution VirtualMachineConfig
	Querying  QueryVirtualMachineConfig
	GasConfig VirtualMachineGasConfig
}

// VirtualMachineConfig holds configuration for a Virtual Machine service
type VirtualMachineConfig struct {
	WasmVMVersions                      []WasmVMVersionByEpoch
	TimeOutForSCExecutionInMilliseconds uint32
	WasmerSIGSEGVPassthrough            bool
	TransferAndExecuteByUserAddresses   []string
}

// WasmVMVersionByEpoch represents the Wasm VM version to be used starting with an epoch
type WasmVMVersionByEpoch struct {
	StartEpoch uint32
	Version    string
}

// QueryVirtualMachineConfig holds the configuration for the virtual machine(s) used in query process
type QueryVirtualMachineConfig struct {
	VirtualMachineConfig
	NumConcurrentVMs int
}

// VirtualMachineGasConfig holds the configuration for the virtual machine(s) gas operations
type VirtualMachineGasConfig struct {
	ShardMaxGasPerVmQuery uint64
	MetaMaxGasPerVmQuery  uint64
}

// BuiltInFunctionsConfig holds the configuration for the built-in functions
type BuiltInFunctionsConfig struct {
	AutomaticCrawlerAddresses     []string
	MaxNumAddressesInTransferRole uint32
	DNSV2Addresses                []string
}

// HardforkConfig holds the configuration for the hardfork trigger
type HardforkConfig struct {
	ExportStateStorageConfig     StorageConfig
	ExportKeysStorageConfig      StorageConfig
	ExportTriesStorageConfig     StorageConfig
	ImportStateStorageConfig     StorageConfig
	ImportKeysStorageConfig      StorageConfig
	PublicKeyToListenFrom        string
	ImportFolder                 string
	GenesisTime                  int64
	StartRound                   uint64
	StartNonce                   uint64
	CloseAfterExportInMinutes    uint32
	StartEpoch                   uint32
	ValidatorGracePeriodInEpochs uint32
	EnableTrigger                bool
	EnableTriggerFromP2P         bool
	MustImport                   bool
	AfterHardFork                bool
}

// LogsAndEventsConfig hold the configuration for the logs and events
type LogsAndEventsConfig struct {
	SaveInStorageEnabled bool
	TxLogsStorage        StorageConfig
}

// DbLookupExtensionsConfig holds the configuration for the db lookup extensions
type DbLookupExtensionsConfig struct {
	Enabled                            bool
	DbLookupMaxActivePersisters        uint32
	MiniblocksMetadataStorageConfig    StorageConfig
	MiniblockHashByTxHashStorageConfig StorageConfig
	EpochByHashStorageConfig           StorageConfig
	ResultsHashesByTxHashStorageConfig StorageConfig
	ESDTSuppliesStorageConfig          StorageConfig
	RoundHashStorageConfig             StorageConfig
}

// DebugConfig will hold debugging configuration
type DebugConfig struct {
	InterceptorResolver InterceptorResolverDebugConfig
	Antiflood           AntifloodDebugConfig
	ShuffleOut          ShuffleOutDebugConfig
	EpochStart          EpochStartDebugConfig
	Process             ProcessDebugConfig
}

// HealthServiceConfig will hold health service (monitoring) configuration
type HealthServiceConfig struct {
	IntervalVerifyMemoryInSeconds             int
	IntervalDiagnoseComponentsInSeconds       int
	IntervalDiagnoseComponentsDeeplyInSeconds int
	MemoryUsageToCreateProfiles               int
	NumMemoryUsageRecordsToKeep               int
	FolderPath                                string
}

// InterceptorResolverDebugConfig will hold the interceptor-resolver debug configuration
type InterceptorResolverDebugConfig struct {
	Enabled                    bool
	EnablePrint                bool
	CacheSize                  int
	IntervalAutoPrintInSeconds int
	NumRequestsThreshold       int
	NumResolveFailureThreshold int
	DebugLineExpiration        int
	BroadcastStatistics        BroadcastStatisticsConfig
}

// BroadcastStatisticsConfig holds configuration for broadcast statistics collection
type BroadcastStatisticsConfig struct {
	Enabled  bool
	Messages []string
}

// AntifloodDebugConfig will hold the antiflood debug configuration
type AntifloodDebugConfig struct {
	Enabled                    bool
	CacheSize                  int
	IntervalAutoPrintInSeconds int
}

// ShuffleOutDebugConfig will hold the shuffle out debug configuration
type ShuffleOutDebugConfig struct {
	CallGCWhenShuffleOut    bool
	ExtraPrintsOnShuffleOut bool
	DoProfileOnShuffleOut   bool
}

// EpochStartDebugConfig will hold the epoch debug configuration
type EpochStartDebugConfig struct {
	GoRoutineAnalyserEnabled     bool
	ProcessDataTrieOnCommitEpoch bool
}

// ProcessDebugConfig will hold the process debug configuration
type ProcessDebugConfig struct {
	Enabled                     bool
	GoRoutinesDump              bool
	DebuggingLogLevel           string
	PollingTimeInSeconds        int
	RevertLogLevelTimeInSeconds int
}

// ApiRoutesConfig holds the configuration related to Rest API routes
type ApiRoutesConfig struct {
	Logging     ApiLoggingConfig
	APIPackages map[string]APIPackageConfig
}

// ApiLoggingConfig holds the configuration related to API requests logging
type ApiLoggingConfig struct {
	LoggingEnabled          bool
	ThresholdInMicroSeconds int
}

// APIPackageConfig holds the configuration for the routes of each package
type APIPackageConfig struct {
	Routes []RouteConfig
}

// RouteConfig holds the configuration for a single route
type RouteConfig struct {
	Name string
	Open bool
}

// VersionByEpochs represents a version entry that will be applied between the provided epochs
type VersionByEpochs struct {
	StartEpoch uint32
	StartRound uint64
	Version    string
}

// VersionsConfig represents the versioning config area
type VersionsConfig struct {
	DefaultVersion   string
	VersionsByEpochs []VersionByEpochs
}

// Configs is a holder for the node configuration parameters
type Configs struct {
	GeneralConfig            *Config
	ApiRoutesConfig          *ApiRoutesConfig
	EconomicsConfig          *EconomicsConfig
	SystemSCConfig           *SystemSmartContractsConfig
	RatingsConfig            *RatingsConfig
	PreferencesConfig        *Preferences
	ExternalConfig           *ExternalConfig
	MainP2pConfig            *p2pConfig.P2PConfig
	FullArchiveP2pConfig     *p2pConfig.P2PConfig
	FlagsConfig              *ContextFlagsConfig
	ImportDbConfig           *ImportDbConfig
	ConfigurationPathsHolder *ConfigurationPathsHolder
	EpochConfig              *EpochConfig
	RoundConfig              *RoundConfig
	NodesConfig              *NodesConfig
}

// NodesConfig is the data transfer object used to map the nodes' configuration in regard to the genesis nodes setup
type NodesConfig struct {
	StartTime    int64                `json:"startTime"`
	InitialNodes []*InitialNodeConfig `json:"initialNodes"`
}

// InitialNodeConfig holds data about a genesis node
type InitialNodeConfig struct {
	PubKey        string `json:"pubkey"`
	Address       string `json:"address"`
	InitialRating uint32 `json:"initialRating"`
}

// ConfigurationPathsHolder holds all configuration filenames and configuration paths used to start the node
type ConfigurationPathsHolder struct {
	MainConfig               string
	ApiRoutes                string
	Economics                string
	SystemSC                 string
	Ratings                  string
	Preferences              string
	External                 string
	MainP2p                  string
	FullArchiveP2p           string
	GasScheduleDirectoryName string
	Nodes                    string
	Genesis                  string
	SmartContracts           string
	ValidatorKey             string
	AllValidatorKeys         string
	Epoch                    string
	RoundActivation          string
	P2pKey                   string
}

// TrieSyncConfig represents the trie synchronization configuration area
type TrieSyncConfig struct {
	NumConcurrentTrieSyncers  int
	MaxHardCapForMissingNodes int
	TrieSyncerVersion         int
	CheckNodesOnDisk          bool
}

// RequesterConfig represents the config options to be used when setting up the requester instances
type RequesterConfig struct {
	NumCrossShardPeers         uint32
	NumTotalPeers              uint32
	NumFullHistoryPeers        uint32
	RequestProofByNonceDelayMs uint32
}

// ChainParametersByEpochConfig holds chain parameters that are configurable based on epochs
type ChainParametersByEpochConfig struct {
	RoundDuration               uint64
	RoundsPerEpoch              int64
	MinRoundsBetweenEpochs      int64
	Hysteresis                  float32
	EnableEpoch                 uint32
	ShardConsensusGroupSize     uint32
	ShardMinNumNodes            uint32
	MetachainConsensusGroupSize uint32
	MetachainMinNumNodes        uint32
	Adaptivity                  bool
	Offset                      uint16
}

// IndexBroadcastDelay holds a pair of starting consensus index and the delay the nodes should wait before broadcasting final info
type IndexBroadcastDelay struct {
	EndIndex            int
	DelayInMilliseconds uint64
}

// InterceptedDataVerifierConfig holds the configuration for the intercepted data verifier
type InterceptedDataVerifierConfig struct {
	EnableCaching    bool
	CacheSpanInSec   uint64
	CacheExpiryInSec uint64
}

// DirectSentTransactionsConfig holds the configuration for the direct-sent transactions
type DirectSentTransactionsConfig struct {
	CacheSpanInSec   uint64
	CacheExpiryInSec uint64
}

// TrieLeavesRetrieverConfig represents the config options to be used when setting up the trie leaves retriever
type TrieLeavesRetrieverConfig struct {
	Enabled        bool
	MaxSizeInBytes uint64
}
