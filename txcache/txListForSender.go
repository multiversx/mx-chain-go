package txcache

import (
	"sync"

	"github.com/multiversx/mx-chain-core-go/core/atomic"
)

// txListForSender represents a sorted list of transactions of a particular sender
type txListForSender struct {
	sender          string
	list            *orderedTransactionsList
	totalBytes      atomic.Counter
	constraints     *senderConstraints
	selectionOffset int  // Index from which selection should start (transactions before are in proposed blocks)
	isDetached      bool // Set before the list is removed from the cache; nothing is added to it afterwards

	mutex sync.RWMutex
}

// newTxListForSender creates a new (sorted) list of transactions
func newTxListForSender(sender string, constraints *senderConstraints) *txListForSender {
	return &txListForSender{
		list:        newOrderedTransactionsList(),
		sender:      sender,
		constraints: constraints,
	}
}

// AddTx adds a transaction in sender's list
// This is a "sorted" insert. The last returned value is true if the list is detached, in which case nothing is added.
func (listForSender *txListForSender) AddTx(tx *WrappedTransaction, tracker *selectionTracker) (bool, []*WrappedTransaction, bool) {
	listForSender.mutex.Lock()
	defer listForSender.mutex.Unlock()

	if tracker == nil {
		return false, nil, false
	}
	if listForSender.isDetached {
		return false, nil, true
	}

	insertionIndex := listForSender.list.findInsertionIndex(tx)
	added := listForSender.list.insertAt(tx, insertionIndex)
	if !added {
		return false, nil, false
	}

	// If transaction was inserted before the selection offset, increment offset to maintain position
	if insertionIndex < listForSender.selectionOffset {
		listForSender.selectionOffset++
	}

	listForSender.onAddedTransaction(tx)

	evicted := listForSender.applySizeConstraints(tracker)
	return true, evicted, false
}

// This function should only be used in critical section (listForSender.mutex)
func (listForSender *txListForSender) applySizeConstraints(tracker *selectionTracker) []*WrappedTransaction {
	evicted := make([]*WrappedTransaction, 0)

	// Iterate back to front
	for i := listForSender.list.len() - 1; i >= 0; i-- {
		if !listForSender.isCapacityExceeded() {
			break
		}

		tx := listForSender.list.get(i)
		if !tracker.IsTransactionTracked(tx) {
			_ = listForSender.list.removeAt(i)
			listForSender.onRemovedTransaction(tx)
			evicted = append(evicted, tx)

			// If removal is at index < offset, decrement offset
			if i < listForSender.selectionOffset {
				listForSender.selectionOffset--
			}
		}
	}

	return evicted
}

func (listForSender *txListForSender) isCapacityExceeded() bool {
	maxBytes := int64(listForSender.constraints.maxNumBytes)
	maxNumTxs := uint64(listForSender.constraints.maxNumTxs)
	tooManyBytes := listForSender.totalBytes.Get() > maxBytes
	tooManyTxs := listForSender.countTx() > maxNumTxs

	return tooManyBytes || tooManyTxs
}

func (listForSender *txListForSender) onAddedTransaction(tx *WrappedTransaction) {
	listForSender.totalBytes.Add(tx.Size)
}

func (listForSender *txListForSender) onRemovedTransaction(tx *WrappedTransaction) {
	listForSender.totalBytes.Subtract(tx.Size)
}

// detachIfEmpty marks an empty list as detached, so that nothing is added to it anymore
func (listForSender *txListForSender) detachIfEmpty() bool {
	listForSender.mutex.Lock()
	defer listForSender.mutex.Unlock()

	if listForSender.list.len() > 0 {
		return false
	}

	listForSender.isDetached = true
	return true
}

// getTxs returns the transactions of the sender
func (listForSender *txListForSender) getTxs() []*WrappedTransaction {
	listForSender.mutex.RLock()
	defer listForSender.mutex.RUnlock()

	return listForSender.list.getAll()
}

// getTxsReversed returns the transactions of the sender, in reverse nonce order
func (listForSender *txListForSender) getTxsReversed() []*WrappedTransaction {
	listForSender.mutex.RLock()
	defer listForSender.mutex.RUnlock()

	items := listForSender.list.items
	result := make([]*WrappedTransaction, 0, len(items))
	for i := len(items) - 1; i >= 0; i-- {
		result = append(result, items[i])
	}
	return result
}

// This function should only be used in critical section (listForSender.mutex)
func (listForSender *txListForSender) countTx() uint64 {
	return uint64(listForSender.list.len())
}

// removeTransactionsWithLowerOrEqualNonceReturnHashes removes transactions with nonces lower or equal to the given nonce
func (listForSender *txListForSender) removeTransactionsWithLowerOrEqualNonceReturnHashes(targetNonce uint64) [][]byte {
	listForSender.mutex.Lock()
	defer listForSender.mutex.Unlock()

	removed := listForSender.list.removeBeforeNonce(targetNonce)
	evictedTxHashes := make([][]byte, len(removed))

	for i, tx := range removed {
		listForSender.onRemovedTransaction(tx)
		evictedTxHashes[i] = tx.TxHash
	}

	// Decrement offset by number of removed transactions (clamped to 0)
	listForSender.decrementSelectionOffset(len(removed))

	return evictedTxHashes
}

// removeTransactions removes exactly the given transactions, keeping the order of the others, and returns those found.
// Used by eviction, which must not remove tracked transactions sharing a nonce with evicted ones.
func (listForSender *txListForSender) removeTransactions(txs []*WrappedTransaction) []*WrappedTransaction {
	toRemove := make(map[*WrappedTransaction]struct{}, len(txs))
	for _, tx := range txs {
		toRemove[tx] = struct{}{}
	}

	listForSender.mutex.Lock()
	defer listForSender.mutex.Unlock()

	return listForSender.removeWhereNoLock(listForSender.list.len(), func(tx *WrappedTransaction) bool {
		_, ok := toRemove[tx]
		return ok
	})
}

// removeWhereNoLock removes the transactions in [0, end) matching shouldRemove, keeping the order of the others,
// and keeps the selection offset pointing to the same transaction.
// This function should only be used in critical section (listForSender.mutex)
func (listForSender *txListForSender) removeWhereNoLock(end int, shouldRemove func(tx *WrappedTransaction) bool) []*WrappedTransaction {
	items := listForSender.list.items
	kept := items[:0]
	var removed []*WrappedTransaction
	numRemovedBeforeOffset := 0

	for i, tx := range items {
		if i < end && shouldRemove(tx) {
			removed = append(removed, tx)
			listForSender.onRemovedTransaction(tx)
			if i < listForSender.selectionOffset {
				numRemovedBeforeOffset++
			}
			continue
		}
		kept = append(kept, tx)
	}

	clear(items[len(kept):])
	listForSender.list.items = kept
	listForSender.decrementSelectionOffset(numRemovedBeforeOffset)

	return removed
}

// getTxsForSelection returns the transactions of the sender starting from the selection offset.
// Transactions before the offset are already in proposed blocks and should be skipped during selection.
func (listForSender *txListForSender) getTxsForSelection() []*WrappedTransaction {
	listForSender.mutex.RLock()
	defer listForSender.mutex.RUnlock()

	return listForSender.list.getAllFromIndex(listForSender.selectionOffset)
}

// incrementSelectionOffset increases the selection offset by the given count.
// This is called during OnProposed to skip transactions that are now in a proposed block.
// This function should only be used in critical section (listForSender.mutex)
func (listForSender *txListForSender) incrementSelectionOffset(count int) {
	listForSender.selectionOffset += count
	// Clamp to list length to avoid going beyond available transactions
	if listForSender.selectionOffset > listForSender.list.len() {
		listForSender.selectionOffset = listForSender.list.len()
	}
}

// decrementSelectionOffset decreases the selection offset by the given count.
// This is called when transactions are removed from the front of the list (executed).
// This function should only be used in critical section (listForSender.mutex)
func (listForSender *txListForSender) decrementSelectionOffset(count int) {
	listForSender.selectionOffset -= count
	// Clamp to 0 to avoid negative offset
	if listForSender.selectionOffset < 0 {
		listForSender.selectionOffset = 0
	}
}

// resetSelectionOffset makes all transactions of the sender selectable again.
// This is called when the tracked proposed blocks are dropped (rollback / sync reset).
func (listForSender *txListForSender) resetSelectionOffset() {
	listForSender.mutex.Lock()
	defer listForSender.mutex.Unlock()

	listForSender.selectionOffset = 0
}

// resetSelectionOffsetByNonce resets the selection offset to point to the first transaction
// with nonce >= startNonce. Uses binary search for efficiency.
// This is called during block replacement to re-enable transactions for selection.
func (listForSender *txListForSender) resetSelectionOffsetByNonce(startNonce uint64) {
	listForSender.mutex.Lock()
	defer listForSender.mutex.Unlock()

	listForSender.selectionOffset = listForSender.list.findIndexByNonce(startNonce)
}

// getSelectionOffset returns the current selection offset.
// This is primarily used for testing.
func (listForSender *txListForSender) getSelectionOffset() int {
	listForSender.mutex.RLock()
	defer listForSender.mutex.RUnlock()

	return listForSender.selectionOffset
}
