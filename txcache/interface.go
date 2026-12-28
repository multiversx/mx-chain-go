package txcache

import (
	"math/big"

	"github.com/multiversx/mx-chain-core-go/data"
)

// MempoolHost provides blockchain information for mempool operations
type MempoolHost interface {
	ComputeTxFee(tx data.TransactionWithFeeHandler) *big.Int
	GetCurrentEpoch() uint32
	ComputePoolFeeInEpoch(tx data.TransactionWithFeeHandler, epoch uint32) (*big.Int, error)
	GetTransferredValue(tx data.TransactionHandler) *big.Int
	IsInterfaceNil() bool
}

// SelectionSession provides blockchain information for transaction selection
type SelectionSession interface {
	IsAuthorizedForSelection(tx data.TransactionHandler, epoch uint32) bool
	GetAccountNonceAndBalance(accountKey []byte) (uint64, *big.Int, bool, error)
	GetRootHash() ([]byte, error)
	IsIncorrectlyGuarded(tx data.TransactionHandler) bool
	IsGuarded(tx data.TransactionHandler) bool
	IsInterfaceNil() bool
}

// ForEachTransaction is an iterator callback
type ForEachTransaction func(txHash []byte, value *WrappedTransaction)

// txCacheForSelectionTracker provides the TxCache methods used in SelectionTracker
type txCacheForSelectionTracker interface {
	mempoolHost() MempoolHost
	GetByTxHash(txHash []byte) (*WrappedTransaction, bool)
	SetSelectionOffsetsByLastNonce(lastNoncePerSender map[string]uint64)
	ResetSelectionOffsetsToNonce(sendersWithFirstNonce map[string]uint64)
	ResetAllSelectionOffsets()
	IsInterfaceNil() bool
}

// TrackerDiagnosis provides the methods for a tracker diagnosis
type TrackerDiagnosis interface {
	GetNumTrackedBlocks() uint64
	GetNumTrackedAccounts() uint64
	IsInterfaceNil() bool
}
