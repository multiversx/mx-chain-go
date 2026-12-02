package txcache

import (
	"container/heap"

	"github.com/multiversx/mx-chain-core-go/core"
)

// evictionJournal keeps a short journal about the eviction process
// This is useful for debugging and reasoning about the eviction
type evictionJournal struct {
	numEvicted       int
	numEvictedByPass []int
}

// doEviction does cache eviction.
// We do not allow more evictions to start concurrently.
func (cache *TxCache) doEviction() *evictionJournal {
	if cache.isEvictionInProgress.IsSet() {
		return nil
	}

	if !cache.isCapacityExceeded() {
		return nil
	}

	cache.evictionMutex.Lock()
	defer cache.evictionMutex.Unlock()

	_ = cache.isEvictionInProgress.SetReturningPrevious()
	defer cache.isEvictionInProgress.Reset()

	if !cache.isCapacityExceeded() {
		return nil
	}

	logRemove.Debug("doEviction: before eviction",
		"num bytes", cache.NumBytes(),
		"num txs", cache.CountTx(),
		"num senders", cache.CountSenders(),
	)

	stopWatch := core.NewStopWatch()
	stopWatch.Start("eviction")

	evictionJournal := cache.evictLeastLikelyToSelectTransactions()

	stopWatch.Stop("eviction")

	logRemove.Debug(
		"doEviction: after eviction",
		"num bytes", cache.NumBytes(),
		"num now", cache.CountTx(),
		"num senders", cache.CountSenders(),
		"duration", stopWatch.GetMeasurement("eviction"),
		"evicted txs", evictionJournal.numEvicted,
	)

	return evictionJournal
}

func (cache *TxCache) isCapacityExceeded() bool {
	exceeded := cache.areThereTooManyBytes() || cache.areThereTooManySenders() || cache.areThereTooManyTxs()
	return exceeded
}

func (cache *TxCache) areThereTooManyBytes() bool {
	numBytes := cache.NumBytes()
	tooManyBytes := numBytes > int(cache.config.NumBytesThreshold)
	return tooManyBytes
}

func (cache *TxCache) areThereTooManySenders() bool {
	numSenders := cache.CountSenders()
	tooManySenders := numSenders > uint64(cache.config.CountThreshold)
	return tooManySenders
}

func (cache *TxCache) areThereTooManyTxs() bool {
	numTxs := cache.CountTx()
	tooManyTxs := numTxs > uint64(cache.config.CountThreshold)
	return tooManyTxs
}

// Eviction tolerates concurrent transaction additions / removals.
func (cache *TxCache) evictLeastLikelyToSelectTransactions() *evictionJournal {
	senders := cache.getSenders()
	bunches := make([]bunchOfTransactions, 0, len(senders))

	for _, sender := range senders {
		// Include transactions after gaps, as well (important), unlike when selecting transactions for processing.
		// Reverse the order of transactions (will come in handy later, when creating the min-heap).
		bunch := sender.getTxsReversed()
		bunches = append(bunches, bunch)
	}

	journal := &evictionJournal{}

	// Heap is reused among passes.
	// Items popped from the heap are added to "transactionsToEvict" (slice is re-created in each pass).
	transactionsHeap := newMinTransactionsHeap(len(bunches))
	heap.Init(transactionsHeap)

	// Initialize the heap with the first transaction of each bunch
	for _, bunch := range bunches {
		item, err := newTransactionsHeapItem(bunch)
		if err != nil {
			continue
		}

		// Items will be reused (see below). Each sender gets one (and only one) item in the heap.
		heap.Push(transactionsHeap, item)
	}

	for pass := 0; cache.isCapacityExceeded(); pass++ {
		transactionsToEvict := make(bunchOfTransactions, 0, cache.config.NumItemsToPreemptivelyEvict)

		// Select transactions (sorted), until we have enough for this pass.
		for transactionsHeap.Len() > 0 && len(transactionsToEvict) < int(cache.config.NumItemsToPreemptivelyEvict) {
			// Always pick the "worst" transaction.
			item := heap.Pop(transactionsHeap).(*transactionsHeapItem)

			if !cache.tracker.IsTransactionTracked(item.currentTransaction) {
				transactionsToEvict = append(transactionsToEvict, item.currentTransaction)
			}

			// If there are more transactions in the same bunch (same sender as the popped item),
			// add the next one to the heap (to compete with the others in being "the worst").
			// Item is reused (same originating sender), pushed back on the heap.
			if item.gotoNextTransaction() {
				heap.Push(transactionsHeap, item)
			}
		}

		if len(transactionsToEvict) == 0 {
			// No more transactions to evict.
			break
		}

		numEvicted := cache.removeTransactionsToEvict(transactionsToEvict)
		journal.numEvictedByPass = append(journal.numEvictedByPass, numEvicted)
		journal.numEvicted += numEvicted

		logRemove.Debug("evictLeastLikelyToSelectTransactions", "pass", pass, "num evicted", numEvicted)
	}

	return journal
}

// removeTransactionsToEvict removes exactly the given transactions from "txListBySender" (tracked ones with the same
// nonce are kept), then removes from "txByHash" only the ones removed from the lists, as the others were removed or
// replaced meanwhile. It returns the number of evicted transactions.
func (cache *TxCache) removeTransactionsToEvict(transactionsToEvict bunchOfTransactions) int {
	toEvictBySender := make(map[string][]*WrappedTransaction)
	for _, tx := range transactionsToEvict {
		sender := string(tx.Tx.GetSndAddr())
		toEvictBySender[sender] = append(toEvictBySender[sender], tx)
	}

	numEvicted := 0
	for sender, txs := range toEvictBySender {
		removed := cache.txListBySender.removeTransactions(sender, txs)
		cache.txByHash.removeTxsIfUnchanged(removed)
		numEvicted += len(removed)
	}

	return numEvicted
}
