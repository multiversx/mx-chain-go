package disabled

import (
	"time"

	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"

	"github.com/multiversx/mx-chain-go/common"

	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/block/processedMb"
)

// TxCoordinator implements the TransactionCoordinator interface but does nothing as it is disabled
type TxCoordinator struct {
}

// CreatePostProcessMiniBlocks does nothing as it is disabled
func (txCoordinator *TxCoordinator) CreatePostProcessMiniBlocks() block.MiniBlockSlice {
	return make(block.MiniBlockSlice, 0)
}

// GetUnExecutableTransactions does nothing as it is disabled
func (txCoordinator *TxCoordinator) GetUnExecutableTransactions() map[string]struct{} {
	return make(map[string]struct{})
}

// CreateReceiptsHash does nothing as it is disabled
func (txCoordinator *TxCoordinator) CreateReceiptsHash() ([]byte, error) {
	return nil, nil
}

// ComputeTransactionType does nothing as it is disabled
func (txCoordinator *TxCoordinator) ComputeTransactionType(_ data.TransactionHandler) (process.TransactionType, process.TransactionType, bool) {
	return 0, 0, false
}

// ComputeTransactionTypeInEpoch does nothing as it is disabled
func (txCoordinator *TxCoordinator) ComputeTransactionTypeInEpoch(_ data.TransactionHandler, _ uint32) (process.TransactionType, process.TransactionType, bool) {
	return 0, 0, false
}

// RequestMiniBlocksAndTransactions does nothing as it is disabled
func (txCoordinator *TxCoordinator) RequestMiniBlocksAndTransactions(_ data.HeaderHandler) {
}

// RequestBlockTransactions does nothing as it is disabled
func (txCoordinator *TxCoordinator) RequestBlockTransactions(_ *block.Body) {
}

// IsDataPreparedForProcessing does nothing as it is disabled
func (txCoordinator *TxCoordinator) IsDataPreparedForProcessing(_ func() time.Duration) error {
	return nil
}

// SaveTxsToStorage does nothing as it is disabled
func (txCoordinator *TxCoordinator) SaveTxsToStorage(_ *block.Body) {
}

// RestoreBlockDataFromStorage does nothing as it is disabled
func (txCoordinator *TxCoordinator) RestoreBlockDataFromStorage(_ *block.Body) (int, error) {
	return 0, nil
}

// RemoveBlockDataFromPool does nothing as it is disabled
func (txCoordinator *TxCoordinator) RemoveBlockDataFromPool(_ *block.Body) error {
	return nil
}

// RemoveTxsFromPool does nothing as it is disabled
func (txCoordinator *TxCoordinator) RemoveTxsFromPool(_ *block.Body, _ common.RootHashHolder) error {
	return nil
}

// ProcessBlockTransaction does nothing as it is disabled
func (txCoordinator *TxCoordinator) ProcessBlockTransaction(_ data.HeaderHandler, _ *block.Body, _ func() time.Duration) error {
	return nil
}

// GetCreatedMiniBlocksFromMe does nothing as it is disabled
func (txCoordinator *TxCoordinator) GetCreatedMiniBlocksFromMe() block.MiniBlockSlice {
	return make(block.MiniBlockSlice, 0)
}

// CreateBlockStarted does nothing as it is disabled
func (txCoordinator *TxCoordinator) CreateBlockStarted() {
}

// CreateMbsCrossShardDstMe does nothing as it is disabled
func (txCoordinator *TxCoordinator) CreateMbsCrossShardDstMe(
	_ data.HeaderHandler,
	_ map[string]*processedMb.ProcessedMiniBlockInfo,
) ([]block.MiniblockAndHash, []block.MiniblockAndHash, uint32, bool, bool, error) {
	return make([]block.MiniblockAndHash, 0), make([]block.MiniblockAndHash, 0), 0, false, false, nil
}

// CreateMbsAndProcessCrossShardTransactionsDstMe does nothing as it is disabled
func (txCoordinator *TxCoordinator) CreateMbsAndProcessCrossShardTransactionsDstMe(
	_ data.HeaderHandler,
	_ map[string]*processedMb.ProcessedMiniBlockInfo,
	_ func() bool,
	_ func() bool,
	_ bool,
	_ bool,
	_ process.GasProcessingPolicy,
) (block.MiniBlockSlice, uint32, bool, error) {
	return make(block.MiniBlockSlice, 0), 0, false, nil
}

// SelectOutgoingTransactions does nothing as it is disabled
func (txCoordinator *TxCoordinator) SelectOutgoingTransactions(_ uint64, _ uint32, _ func() bool) ([][]byte, []data.MiniBlockHeaderHandler) {
	return make([][]byte, 0), make([]data.MiniBlockHeaderHandler, 0)
}

// CreateMbsAndProcessTransactionsFromMe does nothing as it is disabled
func (txCoordinator *TxCoordinator) CreateMbsAndProcessTransactionsFromMe(_ func() bool, _ []byte) block.MiniBlockSlice {
	return make(block.MiniBlockSlice, 0)
}

// CreateMarshalizedData does nothing as it is disabled
func (txCoordinator *TxCoordinator) CreateMarshalizedData(_ *block.Body) map[string][][]byte {
	return make(map[string][][]byte)
}

// CreateMarshalledDataForHeader does nothing as it is disabled
func (txCoordinator *TxCoordinator) CreateMarshalledDataForHeader(_ data.HeaderHandler, _ *block.Body, _ map[string]block.MiniBlockSlice) map[string][][]byte {
	return make(map[string][][]byte)
}

// GetAllCurrentUsedTxs does nothing as it is disabled
func (txCoordinator *TxCoordinator) GetAllCurrentUsedTxs(_ block.Type) map[string]data.TransactionHandler {
	return make(map[string]data.TransactionHandler)
}

// VerifyCreatedBlockTransactions does nothing as it is disabled
func (txCoordinator *TxCoordinator) VerifyCreatedBlockTransactions(_ data.HeaderHandler, _ *block.Body) error {
	return nil
}

// GetCreatedInShardMiniBlocks returns nil as is it disabled
func (txCoordinator *TxCoordinator) GetCreatedInShardMiniBlocks() []*block.MiniBlock {
	return nil
}

// VerifyCreatedMiniBlocks does nothing as it is disabled
func (txCoordinator *TxCoordinator) VerifyCreatedMiniBlocks(_ data.HeaderHandler, _ *block.Body) error {
	return nil
}

// AddIntermediateTransactions does nothing as it is disabled
func (txCoordinator *TxCoordinator) AddIntermediateTransactions(_ map[block.Type][]data.TransactionHandler, _ []byte) error {
	return nil
}

// GetAllIntermediateTxs does nothing as it is disabled
func (txCoordinator *TxCoordinator) GetAllIntermediateTxs() map[block.Type]map[string]data.TransactionHandler {
	return make(map[block.Type]map[string]data.TransactionHandler)
}

// AddTxsFromMiniBlocks does nothing as it is disabled
func (txCoordinator *TxCoordinator) AddTxsFromMiniBlocks(_ block.MiniBlockSlice) {
}

// AddTransactions does nothing as it is disabled
func (txCoordinator *TxCoordinator) AddTransactions(_ []data.TransactionHandler, _ block.Type) {
}

// GetAllCurrentLogs returns empty logs map
func (txCoordinator *TxCoordinator) GetAllCurrentLogs() []data.LogDataHandler {
	return make([]data.LogDataHandler, 0)
}

// ProposedDirectSentTransactionsToBroadcast returns an empty map
func (txCoordinator *TxCoordinator) ProposedDirectSentTransactionsToBroadcast(_ data.BodyHandler) map[string][][]byte {
	return make(map[string][][]byte)
}

// IsInterfaceNil returns true if there is no value under the interface
func (txCoordinator *TxCoordinator) IsInterfaceNil() bool {
	return txCoordinator == nil
}
