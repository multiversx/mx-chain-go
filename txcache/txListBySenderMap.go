package txcache

import (
	"sync"

	"github.com/multiversx/mx-chain-core-go/core/atomic"
	"github.com/multiversx/mx-chain-go/txcache/maps"
)

// txListBySenderMap is a map-like structure for holding and accessing transactions by sender
type txListBySenderMap struct {
	backingMap        *maps.ConcurrentMap
	senderConstraints senderConstraints
	counter           atomic.Counter
	mutex             sync.Mutex
}

// newTxListBySenderMap creates a new instance of TxListBySenderMap
func newTxListBySenderMap(
	nChunksHint uint32,
	senderConstraints senderConstraints,
) *txListBySenderMap {
	backingMap := maps.NewConcurrentMap(nChunksHint)

	return &txListBySenderMap{
		backingMap:        backingMap,
		senderConstraints: senderConstraints,
	}
}

// addTxReturnEvicted adds a transaction in the map, in the corresponding list (selected by its sender).
// This function returns a boolean indicating whether the transaction was added, and the evicted transactions (upon applying sender-level constraints).
func (txMap *txListBySenderMap) addTxReturnEvicted(tx *WrappedTransaction, tracker *selectionTracker) (bool, []*WrappedTransaction) {
	sender := string(tx.Tx.GetSndAddr())
	for {
		listForSender := txMap.getOrAddListForSender(sender)
		added, evicted, isDetached := listForSender.AddTx(tx, tracker)
		if !isDetached {
			return added, evicted
		}

		// a concurrent removal detached the list, which might still be in the map
		txMap.removeDetachedList(listForSender)
	}
}

// getOrAddListForSender gets or lazily creates a list (using double-checked locking pattern)
func (txMap *txListBySenderMap) getOrAddListForSender(sender string) *txListForSender {
	listForSender, ok := txMap.getListForSender(sender)
	if ok {
		return listForSender
	}

	txMap.mutex.Lock()
	defer txMap.mutex.Unlock()

	listForSender, ok = txMap.getListForSender(sender)
	if ok {
		return listForSender
	}

	return txMap.addSender(sender)
}

func (txMap *txListBySenderMap) getListForSender(sender string) (*txListForSender, bool) {
	listForSenderUntyped, ok := txMap.backingMap.Get(sender)
	if !ok {
		return nil, false
	}

	listForSender := listForSenderUntyped.(*txListForSender)
	return listForSender, true
}

func (txMap *txListBySenderMap) addSender(sender string) *txListForSender {
	listForSender := newTxListForSender(sender, &txMap.senderConstraints)

	// counted before it is visible, so that its removal never takes the counter below zero
	txMap.counter.Increment()
	txMap.backingMap.Set(sender, listForSender)

	return listForSender
}

// removeTransactionsWithLowerOrEqualNonceReturnHashes removes transactions with nonces lower or equal to the given transaction's nonce.
func (txMap *txListBySenderMap) removeTransactionsWithLowerOrEqualNonceReturnHashes(tx *WrappedTransaction) [][]byte {
	sender := string(tx.Tx.GetSndAddr())

	listForSender, ok := txMap.getListForSender(sender)
	if !ok {
		// This happens when a sender whose transactions were selected for processing is removed from cache in the meantime.
		// When it comes to remove one if its transactions due to processing (commited / finalized block), they don't exist in cache anymore.
		log.Trace("txListBySenderMap.removeTxReturnEvicted detected slight inconsistency: sender of tx not in cache", "tx", tx.TxHash, "sender", []byte(sender))
		return nil
	}

	evicted := listForSender.removeTransactionsWithLowerOrEqualNonceReturnHashes(tx.Tx.GetNonce())
	txMap.removeSenderIfEmpty(listForSender)
	return evicted
}

// removeSenderIfEmpty detaches the list of the sender if empty, then removes it from the map
func (txMap *txListBySenderMap) removeSenderIfEmpty(listForSender *txListForSender) {
	if listForSender.detachIfEmpty() {
		txMap.removeDetachedList(listForSender)
	}
}

// removeDetachedList removes the list from the map, unless the sender has a newer list
func (txMap *txListBySenderMap) removeDetachedList(listForSender *txListForSender) {
	if txMap.backingMap.RemoveIfValue(listForSender.sender, listForSender) {
		txMap.counter.Decrement()
		logRemove.Trace("txListBySenderMap.removeDetachedList", "sender", listForSender.sender)
	}
}

// removeTransactions removes the given transactions of a sender and returns those found
func (txMap *txListBySenderMap) removeTransactions(sender string, txs []*WrappedTransaction) []*WrappedTransaction {
	listForSender, ok := txMap.getListForSender(sender)
	if !ok {
		return nil
	}

	removed := listForSender.removeTransactions(txs)
	txMap.removeSenderIfEmpty(listForSender)

	return removed
}

func (txMap *txListBySenderMap) getSenders() []*txListForSender {
	senders := make([]*txListForSender, 0, txMap.counter.Get())

	txMap.backingMap.IterCb(func(key string, item interface{}) {
		listForSender := item.(*txListForSender)
		senders = append(senders, listForSender)
	})

	return senders
}

func (txMap *txListBySenderMap) clear() {
	txMap.backingMap.Clear()
	txMap.counter.Set(0)
}
