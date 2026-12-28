package preprocess

import (
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/dataRetriever"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/sharding"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/storage"
)

var _ process.DataMarshalizer = (*validatorInfoPreprocessor)(nil)
var _ process.PreProcessor = (*validatorInfoPreprocessor)(nil)

// ValidatorInfoPreProcessorArgs is the struct that groups all arguments needed for creating a validatorInfo preprocessor
type ValidatorInfoPreProcessorArgs struct {
	BasePreProcessorArgs
}

type validatorInfoPreprocessor struct {
	*basePreProcess
	chReceivedAllValidatorsInfo chan bool
	validatorsInfoForBlock      TxsForBlockHandler
	validatorsInfoPool          dataRetriever.ShardedDataCacherNotifier
	storage                     dataRetriever.StorageService
	shardCoordinator            sharding.Coordinator
}

// NewValidatorInfoPreprocessor creates a new validatorInfo preprocessor object
func NewValidatorInfoPreprocessor(
	args ValidatorInfoPreProcessorArgs,
) (*validatorInfoPreprocessor, error) {
	err := checkBasePreProcessArgs(args.BasePreProcessorArgs)
	if err != nil {
		return nil, err
	}

	err = core.CheckHandlerCompatibility(args.EnableEpochsHandler, []core.EnableEpochFlag{
		common.RefactorPeersMiniBlocksFlag,
	})
	if err != nil {
		return nil, err
	}

	bpp := &basePreProcess{
		hasher:               args.Hasher,
		marshalizer:          args.Marshalizer,
		blockSizeComputation: args.BlockSizeComputation,
		enableEpochsHandler:  args.EnableEpochsHandler,
		enableRoundsHandler:  args.EnableRoundsHandler,
		feeHandler:           args.EconomicsFee,
	}

	vip := &validatorInfoPreprocessor{
		basePreProcess:     bpp,
		storage:            args.Store,
		validatorsInfoPool: args.DataPool,
		shardCoordinator:   args.ShardCoordinator,
	}

	vip.chReceivedAllValidatorsInfo = make(chan bool)

	vip.validatorsInfoForBlock, err = NewTxsForBlock(args.ShardCoordinator)
	if err != nil {
		return nil, err
	}

	return vip, nil
}

// IsDataPrepared returns non error if all the requested validators info arrived and were saved into the pool
func (vip *validatorInfoPreprocessor) IsDataPrepared(_ int, _ func() time.Duration) error {
	return nil
}

// RemoveBlockDataFromPools removes the peer miniblocks from pool
func (vip *validatorInfoPreprocessor) RemoveBlockDataFromPools(body *block.Body, miniBlockPool storage.Cacher) error {
	return vip.removeBlockDataFromPools(body, miniBlockPool, vip.validatorsInfoPool, vip.isMiniBlockCorrect)
}

// RemoveTxsFromPools removes validators info from associated pools
func (vip *validatorInfoPreprocessor) RemoveTxsFromPools(body *block.Body, _ common.RootHashHolder) error {
	return vip.removeTxsFromPools(body, vip.validatorsInfoPool, vip.isMiniBlockCorrect)
}

// RestoreBlockDataIntoPools restores the peer miniblocks to the pool
func (vip *validatorInfoPreprocessor) RestoreBlockDataIntoPools(
	body *block.Body,
	miniBlockPool storage.Cacher,
) (int, error) {
	if check.IfNil(body) {
		return 0, process.ErrNilBlockBody
	}
	if check.IfNil(miniBlockPool) {
		return 0, process.ErrNilMiniBlockPool
	}

	validatorsInfoRestored := 0
	for i := 0; i < len(body.MiniBlocks); i++ {
		miniBlock := body.MiniBlocks[i]
		if miniBlock.Type != block.PeerBlock {
			continue
		}

		if vip.enableEpochsHandler.IsFlagEnabled(common.RefactorPeersMiniBlocksFlag) {
			err := vip.restoreValidatorsInfo(miniBlock)
			if err != nil {
				return validatorsInfoRestored, err
			}
		}

		miniBlockHash, err := core.CalculateHash(vip.marshalizer, vip.hasher, miniBlock)
		if err != nil {
			return validatorsInfoRestored, err
		}

		miniBlockPool.Put(miniBlockHash, miniBlock, miniBlock.Size())

		validatorsInfoRestored += len(miniBlock.TxHashes)
	}

	return validatorsInfoRestored, nil
}

func (vip *validatorInfoPreprocessor) restoreValidatorsInfo(miniBlock *block.MiniBlock) error {
	strCache := process.ShardCacherIdentifier(miniBlock.SenderShardID, miniBlock.ReceiverShardID)
	validatorsInfoBuff, err := vip.storage.GetAll(dataRetriever.UnsignedTransactionUnit, miniBlock.TxHashes)
	if err != nil {
		log.Debug("validators info from mini block were not found in UnsignedTransactionUnit",
			"sender shard ID", miniBlock.SenderShardID,
			"receiver shard ID", miniBlock.ReceiverShardID,
			"num txs", len(miniBlock.TxHashes),
		)

		return err
	}

	for validatorInfoHash, validatorInfoBuff := range validatorsInfoBuff {
		shardValidatorInfo := &state.ShardValidatorInfo{}
		err = vip.marshalizer.Unmarshal(shardValidatorInfo, validatorInfoBuff)
		if err != nil {
			return err
		}

		vip.validatorsInfoPool.AddData([]byte(validatorInfoHash), shardValidatorInfo, shardValidatorInfo.Size(), strCache)
	}

	return nil
}

// ProcessBlockTransactions does nothing
func (vip *validatorInfoPreprocessor) ProcessBlockTransactions(
	_ data.HeaderHandler,
	_ *block.Body,
	_ func() bool,
) error {
	return nil
}

// GetCreatedMiniBlocksFromMe returns nil as this preprocessor does not create any mini blocks
func (vip *validatorInfoPreprocessor) GetCreatedMiniBlocksFromMe() block.MiniBlockSlice {
	return make(block.MiniBlockSlice, 0)
}

// GetUnExecutableTransactions returns an empty map as validator info are always executable
func (vip *validatorInfoPreprocessor) GetUnExecutableTransactions() map[string]struct{} {
	return make(map[string]struct{})
}

// SaveTxsToStorage saves validator info from body into storage
func (vip *validatorInfoPreprocessor) SaveTxsToStorage(body *block.Body) error {
	if check.IfNil(body) {
		return process.ErrNilBlockBody
	}

	for i := 0; i < len(body.MiniBlocks); i++ {
		miniBlock := body.MiniBlocks[i]
		if miniBlock.Type != block.PeerBlock {
			continue
		}

		vip.saveValidatorInfoToStorage(miniBlock)
	}

	return nil
}

func (vip *validatorInfoPreprocessor) saveValidatorInfoToStorage(miniBlock *block.MiniBlock) {
	for _, txHash := range miniBlock.TxHashes {
		val, ok := vip.validatorsInfoPool.SearchFirstData(txHash)
		if !ok {
			log.Debug("validatorInfoPreprocessor.saveValidatorInfoToStorage: SearchFirstData: tx not found in validator info pool", "txHash", txHash)
			continue
		}

		validatorInfo, ok := val.(*state.ShardValidatorInfo)
		if !ok {
			log.Warn("validatorInfoPreprocessor.saveValidatorInfoToStorage: wrong type assertion", "txHash", txHash)
			continue
		}

		buff, err := vip.marshalizer.Marshal(validatorInfo)
		if err != nil {
			log.Warn("validatorInfoPreprocessor.saveValidatorInfoToStorage: Marshal", "txHash", txHash, "error", err)
			continue
		}

		err = vip.storage.Put(dataRetriever.UnsignedTransactionUnit, txHash, buff)
		if err != nil {
			log.Debug("validatorInfoPreprocessor.saveValidatorInfoToStorage: Put",
				"txHash", txHash,
				"dataUnit", dataRetriever.UnsignedTransactionUnit,
				"error", err,
			)
		}
	}
}

// CreateBlockStarted cleans the local cache map for processed/created validators info at this round
func (vip *validatorInfoPreprocessor) CreateBlockStarted() {
	vip.validatorsInfoForBlock.Reset()
}

// RequestBlockTransactions does nothing
func (vip *validatorInfoPreprocessor) RequestBlockTransactions(_ *block.Body) int {
	return 0
}

// GetTransactionsAndRequestMissingForMiniBlock does nothing
func (vip *validatorInfoPreprocessor) GetTransactionsAndRequestMissingForMiniBlock(_ *block.MiniBlock) ([]data.TransactionHandler, int) {
	return nil, 0
}

// SelectOutgoingTransactions does nothing
func (vip *validatorInfoPreprocessor) SelectOutgoingTransactions(_ uint64, _ uint64, _ uint32, _ func() bool) ([][]byte, []data.TransactionHandler, error) {
	return make([][]byte, 0), make([]data.TransactionHandler, 0), nil
}

// CreateAndProcessMiniBlocks does nothing
func (vip *validatorInfoPreprocessor) CreateAndProcessMiniBlocks(_ func() bool, _ []byte) (block.MiniBlockSlice, error) {
	// validatorsInfo are created only by meta
	return make(block.MiniBlockSlice, 0), nil
}

// ProcessMiniBlock does nothing
func (vip *validatorInfoPreprocessor) ProcessMiniBlock(
	miniBlock *block.MiniBlock,
	_ func() bool,
	_ func() bool,
	_ bool,
	_ bool,
	indexOfLastTxProcessed int,
	_ process.PreProcessorExecutionInfoHandler,
	_ process.GasProcessingPolicy,
) ([][]byte, int, bool, error) {
	if miniBlock.Type != block.PeerBlock {
		return nil, indexOfLastTxProcessed, false, process.ErrWrongTypeInMiniBlock
	}
	if miniBlock.SenderShardID != core.MetachainShardId || miniBlock.ReceiverShardID != core.AllShardId {
		return nil, indexOfLastTxProcessed, false, process.ErrValidatorInfoMiniBlockNotFromMeta
	}

	if vip.isMaxBlockSizeWithoutThrottleReached(1, len(miniBlock.TxHashes)) {
		return nil, indexOfLastTxProcessed, false, process.ErrMaxBlockSizeReached
	}

	vip.addNumMiniBlocks(1)
	vip.addNumTxs(len(miniBlock.TxHashes))

	return nil, len(miniBlock.TxHashes) - 1, false, nil
}

// CreateMarshalledData does nothing
func (vip *validatorInfoPreprocessor) CreateMarshalledData(_ [][]byte) ([][]byte, error) {
	return make([][]byte, 0), nil
}

// GetAllCurrentUsedTxs does nothing
func (vip *validatorInfoPreprocessor) GetAllCurrentUsedTxs() map[string]data.TransactionHandler {
	return make(map[string]data.TransactionHandler)
}

// AddTxsFromMiniBlocks does nothing
func (vip *validatorInfoPreprocessor) AddTxsFromMiniBlocks(_ block.MiniBlockSlice) {
}

// AddTransactions does nothing
func (vip *validatorInfoPreprocessor) AddTransactions(_ []data.TransactionHandler) {
}

// IsInterfaceNil returns true if there is no value under the interface
func (vip *validatorInfoPreprocessor) IsInterfaceNil() bool {
	return vip == nil
}

func (vip *validatorInfoPreprocessor) isMiniBlockCorrect(mbType block.Type) bool {
	return mbType == block.PeerBlock
}
