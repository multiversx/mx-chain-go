package txcache

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSendersMap_AddTx_IncrementsCounter(t *testing.T) {
	txCache := newCacheToTest(maxNumBytesPerSenderUpperBoundTest, math.MaxUint32)

	myMap := newSendersMapToTest()

	myMap.addTxReturnEvicted(createTx([]byte("a"), "alice", 1), txCache.tracker)
	myMap.addTxReturnEvicted(createTx([]byte("aa"), "alice", 2), txCache.tracker)
	myMap.addTxReturnEvicted(createTx([]byte("b"), "bob", 1), txCache.tracker)

	// There are 2 senders
	require.Equal(t, int64(2), myMap.counter.Get())
}

func TestSendersMap_removeTransactionsWithLowerOrEqualNonceReturnHashes_alsoRemovesSenderWhenNoTransactionLeft(t *testing.T) {
	txCache := newCacheToTest(maxNumBytesPerSenderUpperBoundTest, math.MaxUint32)

	myMap := newSendersMapToTest()

	txAlice1 := createTx([]byte("a1"), "alice", 1)
	txAlice2 := createTx([]byte("a2"), "alice", 2)
	txBob := createTx([]byte("b"), "bob", 1)

	myMap.addTxReturnEvicted(txAlice1, txCache.tracker)
	myMap.addTxReturnEvicted(txAlice2, txCache.tracker)
	myMap.addTxReturnEvicted(txBob, txCache.tracker)
	require.Equal(t, int64(2), myMap.counter.Get())
	require.Equal(t, uint64(2), myMap.testGetListForSender("alice").countTx())
	require.Equal(t, uint64(1), myMap.testGetListForSender("bob").countTx())

	_ = myMap.removeTransactionsWithLowerOrEqualNonceReturnHashes(txAlice1)
	require.Equal(t, int64(2), myMap.counter.Get())
	require.Equal(t, uint64(1), myMap.testGetListForSender("alice").countTx())
	require.Equal(t, uint64(1), myMap.testGetListForSender("bob").countTx())

	_ = myMap.removeTransactionsWithLowerOrEqualNonceReturnHashes(txAlice2)
	// All alice's transactions have been removed now
	require.Equal(t, int64(1), myMap.counter.Get())

	_ = myMap.removeTransactionsWithLowerOrEqualNonceReturnHashes(txBob)
	// Also Bob has no more transactions
	require.Equal(t, int64(0), myMap.counter.Get())
}

func TestSendersMap_RemoveSenderIfEmpty(t *testing.T) {
	t.Parallel()

	t.Run("list with transactions is kept", func(t *testing.T) {
		t.Parallel()

		tracker := newCacheToTest(maxNumBytesPerSenderUpperBoundTest, math.MaxUint32).tracker
		myMap := newSendersMapToTest()
		myMap.addTxReturnEvicted(createTx([]byte("a"), "alice", 1), tracker)

		myMap.removeSenderIfEmpty(myMap.testGetListForSender("alice"))

		require.Equal(t, int64(1), myMap.counter.Get())
		_, ok := myMap.getListForSender("alice")
		require.True(t, ok)
	})
	t.Run("empty list is removed", func(t *testing.T) {
		t.Parallel()

		tracker := newCacheToTest(maxNumBytesPerSenderUpperBoundTest, math.MaxUint32).tracker
		myMap := newSendersMapToTest()
		tx := createTx([]byte("a"), "alice", 1)
		myMap.addTxReturnEvicted(tx, tracker)
		listForSender := myMap.testGetListForSender("alice")
		listForSender.removeTransactions([]*WrappedTransaction{tx})

		myMap.removeSenderIfEmpty(listForSender)

		require.Equal(t, int64(0), myMap.counter.Get())
		_, ok := myMap.getListForSender("alice")
		require.False(t, ok)
	})
	t.Run("newer list of the same sender is kept", func(t *testing.T) {
		t.Parallel()

		tracker := newCacheToTest(maxNumBytesPerSenderUpperBoundTest, math.MaxUint32).tracker
		myMap := newSendersMapToTest()
		tx := createTx([]byte("a"), "alice", 1)
		myMap.addTxReturnEvicted(tx, tracker)
		emptiedList := myMap.testGetListForSender("alice")
		emptiedList.removeTransactions([]*WrappedTransaction{tx})
		myMap.removeSenderIfEmpty(emptiedList)
		myMap.addTxReturnEvicted(createTx([]byte("b"), "alice", 2), tracker)
		newerList := myMap.testGetListForSender("alice")

		myMap.removeSenderIfEmpty(emptiedList)

		require.Equal(t, int64(1), myMap.counter.Get())
		require.Same(t, newerList, myMap.testGetListForSender("alice"))
	})
}

func TestSendersMap_AddTx_DetachedListStillInMapIsReplaced(t *testing.T) {
	t.Parallel()

	tracker := newCacheToTest(maxNumBytesPerSenderUpperBoundTest, math.MaxUint32).tracker
	myMap := newSendersMapToTest()
	tx := createTx([]byte("a"), "alice", 1)
	myMap.addTxReturnEvicted(tx, tracker)
	detachedList := myMap.testGetListForSender("alice")
	detachedList.removeTransactions([]*WrappedTransaction{tx})
	// a concurrent removal detached the list, but did not remove it from the map yet
	require.True(t, detachedList.detachIfEmpty())

	added, _ := myMap.addTxReturnEvicted(createTx([]byte("b"), "alice", 2), tracker)

	require.True(t, added)
	newList := myMap.testGetListForSender("alice")
	require.NotSame(t, detachedList, newList)
	require.Equal(t, []string{"b"}, newList.getTxHashesAsStrings())
	require.True(t, detachedList.IsEmpty())
	require.Equal(t, int64(1), myMap.counter.Get())

	myMap.removeSenderIfEmpty(detachedList)

	require.Same(t, newList, myMap.testGetListForSender("alice"))
	require.Equal(t, int64(1), myMap.counter.Get())
}

func newSendersMapToTest() *txListBySenderMap {
	return newTxListBySenderMap(4, senderConstraints{
		maxNumBytes: math.MaxUint32,
		maxNumTxs:   math.MaxUint32,
	})
}
