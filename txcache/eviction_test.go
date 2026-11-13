package txcache

import (
	"fmt"
	"math"
	"sync"
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data/block"

	"github.com/multiversx/mx-chain-go/testscommon/txcachemocks/mempool"

	"github.com/stretchr/testify/require"
)

// maxNumBytesPerSenderUpperBoundTest is used for setting the MaxNumBytesPerSenderUpperBoundTest from ConfigSourceMe in tests
const maxNumBytesPerSenderUpperBoundTest = 33_554_432 // 32 MB
const maxTrackedBlocks = 100

func TestTxCache_DoEviction_BecauseOfCount(t *testing.T) {
	config := ConfigSourceMe{
		Name:                        "untitled",
		NumChunks:                   16,
		NumBytesThreshold:           maxNumBytesUpperBound,
		NumBytesPerSenderThreshold:  maxNumBytesPerSenderUpperBoundTest,
		CountThreshold:              4,
		CountPerSenderThreshold:     math.MaxUint32,
		EvictionEnabled:             true,
		NumItemsToPreemptivelyEvict: 1,
		TxCacheBoundsConfig:         createMockTxBoundsConfig(),
	}

	host := mempool.NewMempoolHostMock()

	cache, err := NewTxCache(config, host, 0)
	require.Nil(t, err)
	require.NotNil(t, cache)

	cache.AddTx(createTx([]byte("hash-alice"), "alice", 1).withGasPrice(1 * oneBillion))
	cache.AddTx(createTx([]byte("hash-bob"), "bob", 1).withGasPrice(2 * oneBillion))
	cache.AddTx(createTx([]byte("hash-carol"), "carol", 1).withGasPrice(3 * oneBillion))
	cache.AddTx(createTx([]byte("hash-eve"), "eve", 1).withGasPrice(4 * oneBillion))
	cache.AddTx(createTx([]byte("hash-dan"), "dan", 1).withGasPrice(5 * oneBillion))

	journal := cache.doEviction()
	require.Equal(t, 1, journal.numEvicted)
	require.Equal(t, []int{1}, journal.numEvictedByPass)

	// Alice and Bob evicted. Carol still there (better score).
	_, ok := cache.GetByTxHash([]byte("hash-carol"))
	require.True(t, ok)
	require.Equal(t, uint64(4), cache.CountSenders())
	require.Equal(t, uint64(4), cache.CountTx())
}

func TestTxCache_DoEviction_BecauseOfSize(t *testing.T) {
	config := ConfigSourceMe{
		Name:                        "untitled",
		NumChunks:                   16,
		NumBytesThreshold:           1000,
		NumBytesPerSenderThreshold:  maxNumBytesPerSenderUpperBoundTest,
		CountThreshold:              math.MaxUint32,
		CountPerSenderThreshold:     math.MaxUint32,
		EvictionEnabled:             true,
		NumItemsToPreemptivelyEvict: 1,
		TxCacheBoundsConfig:         createMockTxBoundsConfig(),
	}

	host := mempool.NewMempoolHostMock()

	cache, err := NewTxCache(config, host, 0)
	require.Nil(t, err)
	require.NotNil(t, cache)

	cache.AddTx(createTx([]byte("hash-alice"), "alice", 1).withSize(256).withGasLimit(500000))
	cache.AddTx(createTx([]byte("hash-bob"), "bob", 1).withSize(256).withGasLimit(500000))
	cache.AddTx(createTx([]byte("hash-carol"), "carol", 1).withSize(256).withGasLimit(500000).withGasPrice(1.5 * oneBillion))
	cache.AddTx(createTx([]byte("hash-eve"), "eve", 1).withSize(256).withGasLimit(500000).withGasPrice(3 * oneBillion))

	journal := cache.doEviction()
	require.Equal(t, 1, journal.numEvicted)
	require.Equal(t, []int{1}, journal.numEvictedByPass)

	// Alice and Bob evicted (lower score). Carol and Eve still there.
	_, ok := cache.GetByTxHash([]byte("hash-carol"))
	require.True(t, ok)
	_, ok = cache.GetByTxHash([]byte("hash-eve"))
	require.True(t, ok)
	require.Equal(t, uint64(3), cache.CountSenders())
	require.Equal(t, uint64(3), cache.CountTx())
}

func TestTxCache_DoEviction_WithTrackedTxs(t *testing.T) {
	config := ConfigSourceMe{
		Name:                        "untitled",
		NumChunks:                   16,
		NumBytesThreshold:           maxNumBytesUpperBound,
		NumBytesPerSenderThreshold:  maxNumBytesPerSenderUpperBoundTest,
		CountThreshold:              4,
		CountPerSenderThreshold:     math.MaxUint32,
		EvictionEnabled:             true,
		NumItemsToPreemptivelyEvict: 1,
		TxCacheBoundsConfig:         createMockTxBoundsConfig(),
	}

	host := mempool.NewMempoolHostMock()

	cache, err := NewTxCache(config, host, 0)
	require.Nil(t, err)
	require.NotNil(t, cache)

	accountsProvider := mempool.NewAccountNonceAndBalanceProviderMock()
	accountsProvider.SetNonce([]byte("alice"), 1)
	accountsProvider.SetNonce([]byte("bob"), 1)
	accountsProvider.SetNonce([]byte("carol"), 1)
	accountsProvider.SetNonce([]byte("eve"), 1)
	accountsProvider.SetNonce([]byte("dan"), 1)

	cache.AddTx(createTx([]byte("hash-alice"), "alice", 1).withGasPrice(1 * oneBillion))
	cache.AddTx(createTx([]byte("hash-bob"), "bob", 1).withGasPrice(2 * oneBillion))
	cache.AddTx(createTx([]byte("hash-carol"), "carol", 1).withGasPrice(3 * oneBillion))
	cache.AddTx(createTx([]byte("hash-eve"), "eve", 1).withGasPrice(4 * oneBillion))
	cache.AddTx(createTx([]byte("hash-dan"), "dan", 1).withGasPrice(5 * oneBillion))

	// propose those txs
	err = cache.OnProposedBlock(
		[]byte("blockHash1"),
		&block.Body{
			MiniBlocks: []*block.MiniBlock{
				{
					TxHashes: [][]byte{
						[]byte("hash-alice"),
						[]byte("hash-bob"),
						[]byte("hash-carol"),
						[]byte("hash-dan"),
						[]byte("hash-eve"),
					},
				},
			},
		},
		&block.Header{
			Nonce:    1,
			PrevHash: []byte("blockHash0"),
		},
		accountsProvider,
		[]byte("blockHash0"),
	)
	require.Nil(t, err)

	// Because all txs are tracked, nothing is evicted.
	journal := cache.doEviction()
	require.Equal(t, 0, journal.numEvicted)
	require.Nil(t, journal.numEvictedByPass)
	require.True(t, cache.areInternalMapsConsistent())
}

func TestTxCache_DoEviction_KeepsTrackedTxButEvictsItsSameNonceVariants(t *testing.T) {
	config := ConfigSourceMe{
		Name:                        "untitled",
		NumChunks:                   16,
		NumBytesThreshold:           maxNumBytesUpperBound,
		NumBytesPerSenderThreshold:  maxNumBytesPerSenderUpperBoundTest,
		CountThreshold:              4,
		CountPerSenderThreshold:     math.MaxUint32,
		EvictionEnabled:             false,
		NumItemsToPreemptivelyEvict: 1,
		TxCacheBoundsConfig:         createMockTxBoundsConfig(),
	}

	cache, err := NewTxCache(config, mempool.NewMempoolHostMock(), 0)
	require.Nil(t, err)

	accountsProvider := mempool.NewAccountNonceAndBalanceProviderMock()
	accountsProvider.SetNonce([]byte("alice"), 1)

	cache.AddTx(createTx([]byte("hash-alice"), "alice", 1).withGasPrice(2 * oneBillion))
	err = cache.OnProposedBlock(
		[]byte("blockHash1"),
		&block.Body{MiniBlocks: []*block.MiniBlock{{TxHashes: [][]byte{[]byte("hash-alice")}}}},
		&block.Header{Nonce: 1, PrevHash: []byte("blockHash0")},
		accountsProvider,
		[]byte("blockHash0"),
	)
	require.Nil(t, err)

	for i := 0; i < 5; i++ {
		cache.AddTx(createTx([]byte(fmt.Sprintf("hash-alice-variant-%d", i)), "alice", 1).withGasPrice(1 * oneBillion))
	}

	journal := cache.doEviction()

	require.Equal(t, 2, journal.numEvicted)
	require.Equal(t, uint64(4), cache.CountTx())
	_, ok := cache.GetByTxHash([]byte("hash-alice"))
	require.True(t, ok)
	require.True(t, cache.areInternalMapsConsistent())
}

func TestTxCache_RemoveTransactionsToEvict_KeepsTransactionReAddedAsAnotherObject(t *testing.T) {
	t.Parallel()

	cache := newUnconstrainedCacheToTest(createMockTxBoundsConfig())
	evictionCandidate := createTx([]byte("hash-alice"), "alice", 1)
	cache.AddTx(evictionCandidate)
	require.True(t, cache.RemoveTxByHash([]byte("hash-alice")))
	readded := createTx([]byte("hash-alice"), "alice", 1)
	cache.AddTx(readded)

	numEvicted := cache.removeTransactionsToEvict(bunchOfTransactions{evictionCandidate})

	require.Zero(t, numEvicted)
	tx, ok := cache.GetByTxHash([]byte("hash-alice"))
	require.True(t, ok)
	require.Same(t, readded, tx)
	txsInList := cache.getListForSender("alice").getTxs()
	require.Len(t, txsInList, 1)
	require.Same(t, readded, txsInList[0])
	require.Equal(t, uint64(1), cache.CountTx())
}

func TestTxCache_RemoveTransactionsToEvict_RemovesEmptiedSenders(t *testing.T) {
	t.Parallel()

	t.Run("emptied sender is removed", func(t *testing.T) {
		t.Parallel()

		cache := newUnconstrainedCacheToTest(createMockTxBoundsConfig())
		evictionCandidate := createTx([]byte("alice-1"), "alice", 1)
		cache.AddTx(evictionCandidate)
		cache.AddTx(createTx([]byte("bob-1"), "bob", 1))

		numEvicted := cache.removeTransactionsToEvict(bunchOfTransactions{evictionCandidate})

		require.Equal(t, 1, numEvicted)
		require.Equal(t, uint64(1), cache.CountSenders())
		_, ok := cache.txListBySender.getListForSender("alice")
		require.False(t, ok)
	})
	t.Run("removed list is detached and later additions go to a new list", func(t *testing.T) {
		t.Parallel()

		cache := newUnconstrainedCacheToTest(createMockTxBoundsConfig())
		evictionCandidate := createTx([]byte("alice-1"), "alice", 1)
		cache.AddTx(evictionCandidate)
		removedList := cache.getListForSender("alice")

		cache.removeTransactionsToEvict(bunchOfTransactions{evictionCandidate})
		_, _, isDetached := removedList.AddTx(createTx([]byte("alice-0"), "alice", 0), cache.tracker)
		cache.AddTx(createTx([]byte("alice-2"), "alice", 2))

		require.True(t, isDetached)
		require.True(t, removedList.IsEmpty())
		require.NotSame(t, removedList, cache.getListForSender("alice"))
		require.Equal(t, []string{"alice-2"}, cache.getHashesForSender("alice"))
		require.Equal(t, uint64(1), cache.CountSenders())
		require.True(t, cache.areInternalMapsConsistent())
	})
}

func TestTxCache_AddTxConcurrentWithEviction_KeepsInternalMapsConsistent(t *testing.T) {
	t.Parallel()

	distinctHash := func(worker int, i int) []byte {
		return []byte(fmt.Sprintf("hash-%d-%d", worker, i))
	}
	sameHashForEveryWorker := func(_ int, i int) []byte {
		return []byte(fmt.Sprintf("hash-%d", i))
	}

	t.Run("distinct transactions", func(t *testing.T) {
		t.Parallel()

		testAddTxConcurrentWithEviction(t, concurrentEvictionTestArgs{
			createHash:              distinctHash,
			countPerSenderThreshold: math.MaxUint32,
		})
	})
	t.Run("same transactions added by every worker", func(t *testing.T) {
		t.Parallel()

		testAddTxConcurrentWithEviction(t, concurrentEvictionTestArgs{
			createHash:              sameHashForEveryWorker,
			countPerSenderThreshold: math.MaxUint32,
		})
	})
	t.Run("same transactions with sender limits and cleanup", func(t *testing.T) {
		t.Parallel()

		testAddTxConcurrentWithEviction(t, concurrentEvictionTestArgs{
			createHash:              sameHashForEveryWorker,
			countPerSenderThreshold: 8,
			cleanupAccountNonce:     250,
		})
	})
}

type concurrentEvictionTestArgs struct {
	createHash              func(worker int, i int) []byte
	countPerSenderThreshold uint32
	cleanupAccountNonce     uint64 // zero means no concurrent cleanup
}

func testAddTxConcurrentWithEviction(t *testing.T, args concurrentEvictionTestArgs) {
	cache, err := NewTxCache(ConfigSourceMe{
		Name:                        "concurrentAddAndEviction",
		NumChunks:                   16,
		NumBytesThreshold:           maxNumBytesUpperBound,
		NumBytesPerSenderThreshold:  maxNumBytesPerSenderUpperBoundTest,
		CountThreshold:              20,
		CountPerSenderThreshold:     args.countPerSenderThreshold,
		EvictionEnabled:             true,
		NumItemsToPreemptivelyEvict: 5,
		TxCacheBoundsConfig:         createMockTxBoundsConfig(),
	}, mempool.NewMempoolHostMock(), 0)
	require.Nil(t, err)

	numWorkers := 8
	numTxsPerWorker := 500
	numSenders := 4
	var wg sync.WaitGroup
	wg.Add(numWorkers)
	for worker := 0; worker < numWorkers; worker++ {
		go func(worker int) {
			defer wg.Done()

			for i := 0; i < numTxsPerWorker; i++ {
				hash := args.createHash(worker, i)
				cache.AddTx(createTx(hash, fmt.Sprintf("sender-%d", i%numSenders), uint64(i)))
				if i%7 == 0 {
					_ = cache.RemoveTxByHash(hash)
				}
			}
		}(worker)
	}
	stopCleanup := func() {}
	if args.cleanupAccountNonce > 0 {
		stopCleanup = runCleanupUntilStopped(cache, numSenders, args.cleanupAccountNonce)
	}
	wg.Wait()
	stopCleanup()

	require.True(t, cache.areInternalMapsConsistent())
	senders := cache.txListBySender.getSenders()
	require.Equal(t, uint64(len(senders)), cache.CountSenders())
	numTxs := 0
	numBytes := 0
	for _, listForSender := range senders {
		require.False(t, listForSender.IsEmpty())
		for _, tx := range listForSender.getTxs() {
			txInHashMap, ok := cache.GetByTxHash(tx.TxHash)
			require.True(t, ok)
			require.Same(t, tx, txInHashMap)
			numTxs++
			numBytes += int(tx.Size)
		}
	}
	require.Equal(t, uint64(numTxs), cache.CountTx())
	require.Equal(t, numBytes, cache.NumBytes())
}

// runCleanupUntilStopped runs Cleanup in a loop until the returned function is called
func runCleanupUntilStopped(cache *TxCache, numSenders int, accountNonce uint64) func() {
	accountsProvider := mempool.NewAccountNonceAndBalanceProviderMock()
	for sender := 0; sender < numSenders; sender++ {
		accountsProvider.SetNonce([]byte(fmt.Sprintf("sender-%d", sender)), accountNonce)
	}

	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)

		for randomness := uint64(0); ; randomness++ {
			select {
			case <-stop:
				return
			default:
				cache.Cleanup(accountsProvider, randomness, math.MaxInt, cleanupLoopMaximumDuration)
			}
		}
	}()

	return func() {
		close(stop)
		<-done
	}
}

func TestTxCache_AddTxToInternalMaps_AddsNothingForHashOfTransactionUnderEviction(t *testing.T) {
	t.Parallel()

	cache := newUnconstrainedCacheToTest(createMockTxBoundsConfig())
	evictionCandidate := createTx([]byte("hash-alice"), "alice", 1)
	cache.AddTx(evictionCandidate)
	// eviction removes from the sender list, then from the hash map
	removed := cache.txListBySender.removeTransactions("alice", []*WrappedTransaction{evictionCandidate})
	require.Len(t, removed, 1)

	added, evicted := cache.addTxToInternalMaps(createTx([]byte("hash-alice"), "alice", 1))
	cache.txByHash.removeTxsIfUnchanged(removed)

	require.False(t, added)
	require.Empty(t, evicted)
	require.Zero(t, cache.CountTx())
	require.Zero(t, cache.CountSenders())
	require.True(t, cache.areInternalMapsConsistent())
}

func TestTxCache_DoEviction_DoesNothingWhenAlreadyInProgress(t *testing.T) {
	config := ConfigSourceMe{
		Name:                        "untitled",
		NumChunks:                   1,
		NumBytesThreshold:           maxNumBytesUpperBound,
		NumBytesPerSenderThreshold:  maxNumBytesPerSenderUpperBoundTest,
		CountThreshold:              4,
		CountPerSenderThreshold:     math.MaxUint32,
		EvictionEnabled:             true,
		NumItemsToPreemptivelyEvict: 1,
		TxCacheBoundsConfig:         createMockTxBoundsConfig(),
	}

	host := mempool.NewMempoolHostMock()

	cache, err := NewTxCache(config, host, 0)
	require.Nil(t, err)
	require.NotNil(t, cache)

	_ = cache.isEvictionInProgress.SetReturningPrevious()

	cache.AddTx(createTx([]byte("hash-alice-1"), "alice", uint64(1)))
	cache.AddTx(createTx([]byte("hash-alice-2"), "alice", uint64(2)))
	cache.AddTx(createTx([]byte("hash-alice-3"), "alice", uint64(3)))
	cache.AddTx(createTx([]byte("hash-alice-4"), "alice", uint64(4)))
	cache.AddTx(createTx([]byte("hash-alice-5"), "alice", uint64(5)))

	// Nothing is evicted because eviction is already in progress.
	journal := cache.doEviction()
	require.Nil(t, journal)
	require.Equal(t, uint64(5), cache.CountTx())

	cache.isEvictionInProgress.Reset()

	// Now eviction can happen.
	journal = cache.doEviction()
	require.NotNil(t, journal)
	require.Equal(t, 1, journal.numEvicted)
	require.Equal(t, 4, int(cache.CountTx()))
}

func TestBenchmarkTxCache_DoEviction(t *testing.T) {
	config := ConfigSourceMe{
		Name:                        "untitled",
		NumChunks:                   16,
		NumBytesThreshold:           1000000000,
		NumBytesPerSenderThreshold:  maxNumBytesPerSenderUpperBoundTest,
		CountThreshold:              300000,
		CountPerSenderThreshold:     math.MaxUint32,
		NumItemsToPreemptivelyEvict: 50000,
		TxCacheBoundsConfig:         createMockTxBoundsConfig(),
	}

	host := mempool.NewMempoolHostMock()

	sw := core.NewStopWatch()

	t.Run("numSenders = 35000, numTransactions = 10", func(t *testing.T) {
		cache, err := NewTxCache(config, host, 0)
		require.Nil(t, err)

		cache.config.EvictionEnabled = false
		addManyTransactionsWithUniformDistribution(cache, 35000, 10)
		cache.config.EvictionEnabled = true

		require.Equal(t, uint64(350000), cache.CountTx())

		sw.Start(t.Name())
		journal := cache.doEviction()
		sw.Stop(t.Name())

		require.Equal(t, 50000, journal.numEvicted)
		require.Equal(t, 1, len(journal.numEvictedByPass))
	})

	t.Run("numSenders = 100000, numTransactions = 5", func(t *testing.T) {
		cache, err := NewTxCache(config, host, 0)
		require.Nil(t, err)

		cache.config.EvictionEnabled = false
		addManyTransactionsWithUniformDistribution(cache, 100000, 5)
		cache.config.EvictionEnabled = true

		require.Equal(t, uint64(500000), cache.CountTx())

		sw.Start(t.Name())
		journal := cache.doEviction()
		sw.Stop(t.Name())

		require.Equal(t, 200000, journal.numEvicted)
		require.Equal(t, 4, len(journal.numEvictedByPass))
	})

	t.Run("numSenders = 400000, numTransactions = 1", func(t *testing.T) {
		cache, err := NewTxCache(config, host, 0)
		require.Nil(t, err)

		cache.config.EvictionEnabled = false
		addManyTransactionsWithUniformDistribution(cache, 400000, 1)
		cache.config.EvictionEnabled = true

		require.Equal(t, uint64(400000), cache.CountTx())

		sw.Start(t.Name())
		journal := cache.doEviction()
		sw.Stop(t.Name())

		require.Equal(t, 100000, journal.numEvicted)
		require.Equal(t, 2, len(journal.numEvictedByPass))
	})

	t.Run("numSenders = 10000, numTransactions = 100", func(t *testing.T) {
		cache, err := NewTxCache(config, host, 0)
		require.Nil(t, err)

		cache.config.EvictionEnabled = false
		addManyTransactionsWithUniformDistribution(cache, 10000, 100)
		cache.config.EvictionEnabled = true

		require.Equal(t, uint64(1000000), cache.CountTx())

		sw.Start(t.Name())
		journal := cache.doEviction()
		sw.Stop(t.Name())

		require.Equal(t, 700000, journal.numEvicted)
		require.Equal(t, 14, len(journal.numEvictedByPass))
	})

	for name, measurement := range sw.GetMeasurementsMap() {
		fmt.Printf("%fs (%s)\n", measurement, name)
	}

	// (1)
	// Vendor ID:                GenuineIntel
	//   Model name:             11th Gen Intel(R) Core(TM) i7-1165G7 @ 2.80GHz
	//     CPU family:           6
	//     Model:                140
	//     Thread(s) per core:   2
	//     Core(s) per socket:   4
	//
	// 0.092625s (TestBenchmarkTxCache_DoEviction/numSenders_=_35000,_numTransactions_=_10)
	// 0.426718s (TestBenchmarkTxCache_DoEviction/numSenders_=_100000,_numTransactions_=_5)
	// 0.546757s (TestBenchmarkTxCache_DoEviction/numSenders_=_10000,_numTransactions_=_100)
	// 0.542678s (TestBenchmarkTxCache_DoEviction/numSenders_=_400000,_numTransactions_=_1)
}
