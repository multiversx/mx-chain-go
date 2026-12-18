package preprocMocks

import (
	"time"

	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"

	"github.com/multiversx/mx-chain-go/common"

	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/storage"
)

// PreProcessorMock -
type PreProcessorMock struct {
	CreateBlockStartedCalled                           func()
	IsDataPreparedCalled                               func(requestedTxs int, haveTime func() time.Duration) error
	RemoveBlockDataFromPoolsCalled                     func(body *block.Body, miniBlockPool storage.Cacher) error
	RemoveTxsFromPoolsCalled                           func(body *block.Body, rootHashHolder common.RootHashHolder) error
	RestoreBlockDataIntoPoolsCalled                    func(body *block.Body, miniBlockPool storage.Cacher) (int, error)
	SaveTxsToStorageCalled                             func(body *block.Body) error
	ProcessBlockTransactionsCalled                     func(header data.HeaderHandler, body *block.Body, haveTime func() bool) error
	GetCreatedMiniBlocksFromMeCalled                   func() block.MiniBlockSlice
	GetUnExecutableTransactionsCalled                  func() map[string]struct{}
	RequestBlockTransactionsCalled                     func(body *block.Body) int
	CreateMarshalledDataCalled                         func(txHashes [][]byte) ([][]byte, error)
	GetTransactionsAndRequestMissingForMiniBlockCalled func(miniBlock *block.MiniBlock) ([]data.TransactionHandler, int)
	ProcessMiniBlockCalled                             func(miniBlock *block.MiniBlock, haveTime func() bool, haveAdditionalTime func() bool, scheduledMode bool, partialMbExecutionMode bool, indexOfLastTxProcessed int, preProcessorExecutionInfoHandler process.PreProcessorExecutionInfoHandler) ([][]byte, int, bool, error)
	ProcessMiniBlockWithPolicyCalled                   func(miniBlock *block.MiniBlock, haveTime func() bool, haveAdditionalTime func() bool, scheduledMode bool, partialMbExecutionMode bool, indexOfLastTxProcessed int, preProcessorExecutionInfoHandler process.PreProcessorExecutionInfoHandler, gasProcessingPolicy process.GasProcessingPolicy) ([][]byte, int, bool, error)
	CreateAndProcessMiniBlocksCalled                   func(haveTime func() bool) (block.MiniBlockSlice, error)
	SelectOutgoingTransactionsCalled                   func(bandwidth uint64, nonce uint64, epoch uint32, haveTimeForSelection func() bool) ([][]byte, []data.TransactionHandler, error)
	GetAllCurrentUsedTxsCalled                         func() map[string]data.TransactionHandler
	AddTxsFromMiniBlocksCalled                         func(miniBlocks block.MiniBlockSlice)
	AddTransactionsCalled                              func(txHandlers []data.TransactionHandler)
}

// CreateBlockStarted -
func (ppm *PreProcessorMock) CreateBlockStarted() {
	if ppm.CreateBlockStartedCalled == nil {
		return
	}
	ppm.CreateBlockStartedCalled()
}

// IsDataPrepared -
func (ppm *PreProcessorMock) IsDataPrepared(requestedTxs int, haveTime func() time.Duration) error {
	if ppm.IsDataPreparedCalled == nil {
		return nil
	}
	return ppm.IsDataPreparedCalled(requestedTxs, haveTime)
}

// RemoveBlockDataFromPools -
func (ppm *PreProcessorMock) RemoveBlockDataFromPools(body *block.Body, miniBlockPool storage.Cacher) error {
	if ppm.RemoveBlockDataFromPoolsCalled == nil {
		return nil
	}
	return ppm.RemoveBlockDataFromPoolsCalled(body, miniBlockPool)
}

// RemoveTxsFromPools -
func (ppm *PreProcessorMock) RemoveTxsFromPools(body *block.Body, rootHashHolder common.RootHashHolder) error {
	if ppm.RemoveTxsFromPoolsCalled == nil {
		return nil
	}
	return ppm.RemoveTxsFromPoolsCalled(body, rootHashHolder)
}

// RestoreBlockDataIntoPools -
func (ppm *PreProcessorMock) RestoreBlockDataIntoPools(body *block.Body, miniBlockPool storage.Cacher) (int, error) {
	if ppm.RestoreBlockDataIntoPoolsCalled == nil {
		return 0, nil
	}
	return ppm.RestoreBlockDataIntoPoolsCalled(body, miniBlockPool)
}

// SaveTxsToStorage -
func (ppm *PreProcessorMock) SaveTxsToStorage(body *block.Body) error {
	if ppm.SaveTxsToStorageCalled == nil {
		return nil
	}
	return ppm.SaveTxsToStorageCalled(body)
}

// ProcessBlockTransactions -
func (ppm *PreProcessorMock) ProcessBlockTransactions(header data.HeaderHandler, body *block.Body, haveTime func() bool) error {
	if ppm.ProcessBlockTransactionsCalled == nil {
		return nil
	}
	return ppm.ProcessBlockTransactionsCalled(header, body, haveTime)
}

// GetCreatedMiniBlocksFromMe -
func (ppm *PreProcessorMock) GetCreatedMiniBlocksFromMe() block.MiniBlockSlice {
	if ppm.GetCreatedMiniBlocksFromMeCalled == nil {
		return nil
	}
	return ppm.GetCreatedMiniBlocksFromMeCalled()
}

// GetUnExecutableTransactions -
func (ppm *PreProcessorMock) GetUnExecutableTransactions() map[string]struct{} {
	if ppm.GetUnExecutableTransactionsCalled == nil {
		return nil
	}
	return ppm.GetUnExecutableTransactionsCalled()
}

// RequestBlockTransactions -
func (ppm *PreProcessorMock) RequestBlockTransactions(body *block.Body) int {
	if ppm.RequestBlockTransactionsCalled == nil {
		return 0
	}
	return ppm.RequestBlockTransactionsCalled(body)
}

// CreateMarshalledData -
func (ppm *PreProcessorMock) CreateMarshalledData(txHashes [][]byte) ([][]byte, error) {
	if ppm.CreateMarshalledDataCalled == nil {
		return nil, nil
	}
	return ppm.CreateMarshalledDataCalled(txHashes)
}

// GetTransactionsAndRequestMissingForMiniBlock -
func (ppm *PreProcessorMock) GetTransactionsAndRequestMissingForMiniBlock(miniBlock *block.MiniBlock) ([]data.TransactionHandler, int) {
	if ppm.GetTransactionsAndRequestMissingForMiniBlockCalled == nil {
		return make([]data.TransactionHandler, 0), 0
	}
	return ppm.GetTransactionsAndRequestMissingForMiniBlockCalled(miniBlock)
}

// ProcessMiniBlock -
func (ppm *PreProcessorMock) ProcessMiniBlock(
	miniBlock *block.MiniBlock,
	haveTime func() bool,
	haveAdditionalTime func() bool,
	scheduledMode bool,
	partialMbExecutionMode bool,
	indexOfLastTxProcessed int,
	preProcessorExecutionInfoHandler process.PreProcessorExecutionInfoHandler,
	gasProcessingPolicy process.GasProcessingPolicy,
) ([][]byte, int, bool, error) {
	if ppm.ProcessMiniBlockWithPolicyCalled != nil {
		return ppm.ProcessMiniBlockWithPolicyCalled(miniBlock, haveTime, haveAdditionalTime, scheduledMode, partialMbExecutionMode, indexOfLastTxProcessed, preProcessorExecutionInfoHandler, gasProcessingPolicy)
	}
	if ppm.ProcessMiniBlockCalled == nil {
		return nil, 0, false, nil
	}
	return ppm.ProcessMiniBlockCalled(miniBlock, haveTime, haveAdditionalTime, scheduledMode, partialMbExecutionMode, indexOfLastTxProcessed, preProcessorExecutionInfoHandler)
}

// SelectOutgoingTransactions selects the outgoing transactions
func (ppm *PreProcessorMock) SelectOutgoingTransactions(
	bandwidth uint64,
	nonce uint64,
	epoch uint32,
	haveTimeForSelection func() bool,
) ([][]byte, []data.TransactionHandler, error) {
	if ppm.SelectOutgoingTransactionsCalled == nil {
		return nil, nil, nil
	}
	return ppm.SelectOutgoingTransactionsCalled(bandwidth, nonce, epoch, haveTimeForSelection)
}

// CreateAndProcessMiniBlocks creates miniblocks from storage and processes the reward transactions added into the miniblocks
// as long as it has time
func (ppm *PreProcessorMock) CreateAndProcessMiniBlocks(haveTime func() bool, _ []byte) (block.MiniBlockSlice, error) {
	if ppm.CreateAndProcessMiniBlocksCalled == nil {
		return nil, nil
	}
	return ppm.CreateAndProcessMiniBlocksCalled(haveTime)
}

// GetAllCurrentUsedTxs -
func (ppm *PreProcessorMock) GetAllCurrentUsedTxs() map[string]data.TransactionHandler {
	if ppm.GetAllCurrentUsedTxsCalled == nil {
		return nil
	}
	return ppm.GetAllCurrentUsedTxsCalled()
}

// AddTxsFromMiniBlocks -
func (ppm *PreProcessorMock) AddTxsFromMiniBlocks(miniBlocks block.MiniBlockSlice) {
	if ppm.AddTxsFromMiniBlocksCalled == nil {
		return
	}
	ppm.AddTxsFromMiniBlocksCalled(miniBlocks)
}

// AddTransactions -
func (ppm *PreProcessorMock) AddTransactions(txHandlers []data.TransactionHandler) {
	if ppm.AddTransactionsCalled == nil {
		return
	}
	ppm.AddTransactionsCalled(txHandlers)
}

// IsInterfaceNil returns true if there is no value under the interface
func (ppm *PreProcessorMock) IsInterfaceNil() bool {
	return ppm == nil
}
