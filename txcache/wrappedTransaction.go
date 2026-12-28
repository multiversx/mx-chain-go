package txcache

import (
	"bytes"
	"math/big"
	"sync/atomic"
	"time"

	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
)

// bunchOfTransactions is a slice of WrappedTransaction pointers
type bunchOfTransactions []*WrappedTransaction

// WrappedTransaction contains a transaction, its hash and extra information
type WrappedTransaction struct {
	Tx              data.TransactionHandler
	TxHash          []byte
	SenderShardID   uint32
	ReceiverShardID uint32
	Size            int64
	ReceivedAt      time.Time

	// Cached pricing is immutable. A nil envelope fee means unavailable in feeEpoch.
	Fee              *big.Int
	PricePerUnit     uint64
	TransferredValue *big.Int
	FeePayer         []byte

	// number of tracked (proposed, not yet executed) blocks containing this exact transaction
	trackedCount atomic.Int32
	feeEpoch     uint32
}

func (wrappedTx *WrappedTransaction) isTracked() bool {
	return wrappedTx.trackedCount.Load() > 0
}

// precomputeFields computes (and caches) the (average) price per gas unit.
func (wrappedTx *WrappedTransaction) precomputeFields(host MempoolHost) {
	wrappedTx.TransferredValue = host.GetTransferredValue(wrappedTx.Tx)
	wrappedTx.FeePayer = wrappedTx.decideFeePayer()
	if wrappedTx.hasAuthentication() {
		wrappedTx.feeEpoch = host.GetCurrentEpoch()
		// Recovered bytes remain available by hash even when this epoch cannot price them.
		fee, err := host.ComputePoolFeeInEpoch(wrappedTx.Tx, wrappedTx.feeEpoch)
		if err != nil {
			wrappedTx.Fee = nil
			wrappedTx.PricePerUnit = 0
			return
		}
		wrappedTx.Fee = fee
	} else {
		wrappedTx.Fee = host.ComputeTxFee(wrappedTx.Tx)
	}
	wrappedTx.PricePerUnit = pricePerUnit(wrappedTx.Fee, wrappedTx.Tx.GetGasLimit())
}

func pricePerUnit(fee *big.Int, gasLimit uint64) uint64 {
	if gasLimit == 0 || fee == nil {
		return 0
	}
	return new(big.Int).Div(fee, new(big.Int).SetUint64(gasLimit)).Uint64()
}

func (wrappedTx *WrappedTransaction) hasAuthentication() bool {
	tx, ok := wrappedTx.Tx.(*transaction.Transaction)
	return ok && tx.Authentication != nil
}

func (wrappedTx *WrappedTransaction) updatesAccountKey() bool {
	tx, ok := wrappedTx.Tx.(*transaction.Transaction)
	return ok && tx.Authentication != nil && tx.Authentication.Operation == transaction.AccountOperationUpdate
}

func (wrappedTx *WrappedTransaction) feeInEpoch(host MempoolHost, epoch uint32) (*big.Int, error) {
	if !wrappedTx.hasAuthentication() || (wrappedTx.feeEpoch == epoch && wrappedTx.Fee != nil) {
		return wrappedTx.Fee, nil
	}
	return host.ComputePoolFeeInEpoch(wrappedTx.Tx, epoch)
}

func (wrappedTx *WrappedTransaction) forSelection(host MempoolHost, epoch uint32) *WrappedTransaction {
	if !wrappedTx.hasAuthentication() {
		return wrappedTx
	}
	if wrappedTx.feeEpoch == epoch {
		if wrappedTx.Fee == nil {
			return nil
		}
		return wrappedTx
	}
	fee, err := host.ComputePoolFeeInEpoch(wrappedTx.Tx, epoch)
	if err != nil || fee == nil {
		return nil
	}
	// Keep the cached transaction and its tracking counter intact.
	return &WrappedTransaction{
		Tx: wrappedTx.Tx, TxHash: wrappedTx.TxHash, Size: wrappedTx.Size, ReceivedAt: wrappedTx.ReceivedAt,
		SenderShardID: wrappedTx.SenderShardID, ReceiverShardID: wrappedTx.ReceiverShardID,
		TransferredValue: wrappedTx.TransferredValue, FeePayer: wrappedTx.FeePayer,
		Fee: fee, feeEpoch: epoch, PricePerUnit: pricePerUnit(fee, wrappedTx.Tx.GetGasLimit()),
	}
}

func (wrappedTx *WrappedTransaction) decideFeePayer() []byte {
	asRelayed, ok := wrappedTx.Tx.(data.RelayedTransactionHandler)
	if ok && len(asRelayed.GetRelayerAddr()) > 0 {
		return asRelayed.GetRelayerAddr()
	}

	return wrappedTx.Tx.GetSndAddr()
}

// Equality is out of scope (not possible in our case).
func (wrappedTx *WrappedTransaction) isTransactionMoreValuableForNetwork(otherTransaction *WrappedTransaction) bool {
	// First, compare by PPU (higher PPU is better).
	if wrappedTx.PricePerUnit != otherTransaction.PricePerUnit {
		return wrappedTx.PricePerUnit > otherTransaction.PricePerUnit
	}

	// If PPU is the same, compare by gas limit (higher gas limit is better, promoting less "execution fragmentation").
	gasLimit := wrappedTx.Tx.GetGasLimit()
	gasLimitOther := otherTransaction.Tx.GetGasLimit()

	if gasLimit != gasLimitOther {
		return gasLimit > gasLimitOther
	}

	// In the end, compare by transaction hash
	return bytes.Compare(wrappedTx.TxHash, otherTransaction.TxHash) < 0
}

func (wrappedTx *WrappedTransaction) isFeePayerSameAsSender() bool {
	return bytes.Equal(wrappedTx.FeePayer, wrappedTx.Tx.GetSndAddr())
}
