package testscommon

import (
	"github.com/multiversx/mx-chain-core-go/data"
)

// GasComputationMock -
type GasComputationMock struct {
	AddIncomingMiniBlocksCalled func(
		miniBlocks []data.MiniBlockHeaderHandler,
		transactions map[string][]data.TransactionHandler,
	) (int, int, error)
	AddOutgoingTransactionsCalled func(
		txHashes [][]byte,
		transactions []data.TransactionHandler,
		epoch uint32,
		isProposer bool,
	) ([][]byte, []data.MiniBlockHeaderHandler, error)
	GetBandwidthForTransactionsCalled     func() uint64
	TotalGasConsumedInSelfShardCalled     func() uint64
	TotalGasConsumedInShardCalled         func(shard uint32) uint64
	DecreaseIncomingLimitCalled           func()
	DecreaseOutgoingLimitCalled           func()
	ZeroIncomingLimitCalled               func()
	ZeroOutgoingLimitCalled               func()
	ResetIncomingLimitCalled              func()
	ResetOutgoingLimitCalled              func()
	ResetCalled                           func()
	RevertIncomingMiniBlocksCalled        func(miniBlockHashes [][]byte)
	CanAddPendingIncomingMiniBlocksCalled func() bool
}

// AddIncomingMiniBlocks -
func (mock *GasComputationMock) AddIncomingMiniBlocks(
	miniBlocks []data.MiniBlockHeaderHandler,
	transactions map[string][]data.TransactionHandler,
) (int, int, error) {
	if mock.AddIncomingMiniBlocksCalled != nil {
		return mock.AddIncomingMiniBlocksCalled(miniBlocks, transactions)
	}
	return 0, 0, nil
}

// AddOutgoingTransactions -
func (mock *GasComputationMock) AddOutgoingTransactions(
	txHashes [][]byte,
	transactions []data.TransactionHandler,
	epoch uint32,
	isProposer bool,
) ([][]byte, []data.MiniBlockHeaderHandler, error) {
	if mock.AddOutgoingTransactionsCalled != nil {
		return mock.AddOutgoingTransactionsCalled(txHashes, transactions, epoch, isProposer)
	}
	return nil, nil, nil
}

// RevertIncomingMiniBlocks -
func (mock *GasComputationMock) RevertIncomingMiniBlocks(miniBlockHashes [][]byte) {
	if mock.RevertIncomingMiniBlocksCalled != nil {
		mock.RevertIncomingMiniBlocksCalled(miniBlockHashes)
	}
}

// GetBandwidthForTransactions -
func (mock *GasComputationMock) GetBandwidthForTransactions() uint64 {
	if mock.GetBandwidthForTransactionsCalled != nil {
		return mock.GetBandwidthForTransactionsCalled()
	}
	return 0
}

// TotalGasConsumedInSelfShard -
func (mock *GasComputationMock) TotalGasConsumedInSelfShard() uint64 {
	if mock.TotalGasConsumedInSelfShardCalled != nil {
		return mock.TotalGasConsumedInSelfShardCalled()
	}
	return 0
}

// TotalGasConsumedInShard -
func (mock *GasComputationMock) TotalGasConsumedInShard(shard uint32) uint64 {
	if mock.TotalGasConsumedInShardCalled != nil {
		return mock.TotalGasConsumedInShardCalled(shard)
	}
	return 0
}

// DecreaseIncomingLimit -
func (mock *GasComputationMock) DecreaseIncomingLimit() {
	if mock.DecreaseIncomingLimitCalled != nil {
		mock.DecreaseIncomingLimitCalled()
	}
}

// DecreaseOutgoingLimit -
func (mock *GasComputationMock) DecreaseOutgoingLimit() {
	if mock.DecreaseOutgoingLimitCalled != nil {
		mock.DecreaseOutgoingLimitCalled()
	}
}

// ZeroIncomingLimit -
func (mock *GasComputationMock) ZeroIncomingLimit() {
	if mock.ZeroIncomingLimitCalled != nil {
		mock.ZeroIncomingLimitCalled()
	}
}

// ZeroOutgoingLimit -
func (mock *GasComputationMock) ZeroOutgoingLimit() {
	if mock.ZeroOutgoingLimitCalled != nil {
		mock.ZeroOutgoingLimitCalled()
	}
}

// ResetIncomingLimit -
func (mock *GasComputationMock) ResetIncomingLimit() {
	if mock.ResetIncomingLimitCalled != nil {
		mock.ResetIncomingLimitCalled()
	}
}

// ResetOutgoingLimit -
func (mock *GasComputationMock) ResetOutgoingLimit() {
	if mock.ResetOutgoingLimitCalled != nil {
		mock.ResetOutgoingLimitCalled()
	}
}

// CanAddPendingIncomingMiniBlocks -
func (mock *GasComputationMock) CanAddPendingIncomingMiniBlocks() bool {
	if mock.CanAddPendingIncomingMiniBlocksCalled != nil {
		return mock.CanAddPendingIncomingMiniBlocksCalled()
	}
	return true
}

// Reset -
func (mock *GasComputationMock) Reset() {
	if mock.ResetCalled != nil {
		mock.ResetCalled()
	}
}

// IsInterfaceNil -
func (mock *GasComputationMock) IsInterfaceNil() bool {
	return mock == nil
}
