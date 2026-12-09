package state_test

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/common/holders"
	"github.com/multiversx/mx-chain-go/common/statistics/disabled"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/process/mock"
	"github.com/multiversx/mx-chain-go/state"
	stateDisabled "github.com/multiversx/mx-chain-go/state/disabled"
	"github.com/multiversx/mx-chain-go/state/iteratorChannelsProvider"
	"github.com/multiversx/mx-chain-go/storage"
	"github.com/multiversx/mx-chain-go/storage/pruning"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	"github.com/multiversx/mx-chain-go/testscommon/hashingMocks"
	"github.com/multiversx/mx-chain-go/testscommon/marshallerMock"
	stateMocks "github.com/multiversx/mx-chain-go/testscommon/state"
	storageMocks "github.com/multiversx/mx-chain-go/testscommon/storage"
	"github.com/multiversx/mx-chain-go/testscommon/storageManager"
	trieMocks "github.com/multiversx/mx-chain-go/testscommon/trie"
	"github.com/multiversx/mx-chain-go/trie"
	"github.com/stretchr/testify/require"
)

func newImportPeerFixture(t *testing.T, interval uint64, copy func([]byte, uint32, common.StorageManager, func()) bool, bootstrap ...storage.Storer) (*state.PeerAccountsDB, common.Trie, storageMocks.ImportDBPeerStorer) {
	t.Helper()
	var source storage.Storer
	if len(bootstrap) > 0 {
		source = bootstrap[0]
	}
	store := pruning.NewImportDBPeerPruningStorer(7, source)
	msh, hsh := &marshallerMock.MarshalizerMock{}, &hashingMocks.HasherMock{}
	manager, err := trie.NewTrieStorageManager(trie.NewTrieStorageManagerArgs{
		MainStorer: store, Marshalizer: msh, Hasher: hsh, Identifier: "peer",
		GeneralConfig: config.TrieStorageManagerConfig{SnapshotsGoroutinesPerCore: 1},
		IdleProvider:  &testscommon.ProcessStatusHandlerStub{}, StatsCollector: disabled.NewStateStatistics(),
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, manager.Close()) })
	tr, err := trie.NewTrie(manager, msh, hsh, enableEpochsHandlerMock.NewEnableEpochsHandlerStub(), 1)
	require.NoError(t, err)
	argsSnapshot := getDefaultSnapshotManagerArgs()
	argsSnapshot.ProcessingMode = common.ImportDb
	argsSnapshot.ChannelsProvider = iteratorChannelsProvider.NewPeerStateIteratorChannelsProvider()
	snapshots, err := state.NewSnapshotsManager(argsSnapshot)
	require.NoError(t, err)
	require.NoError(t, snapshots.SetSyncer(&mock.AccountsDBSyncerStub{}))
	args := createMockAccountsDBArgs()
	args.Trie, args.SnapshotsManager = tr, snapshots
	if copy != nil {
		args.SnapshotsManager = &stateMocks.SnapshotsManagerStub{SnapshotPeerStateCalled: copy}
	}
	peer, err := state.NewPeerAccountsDB(args)
	require.NoError(t, err)
	require.NoError(t, peer.EnableImportDBPeerSnapshots(store, interval))
	return peer, tr, store
}

func TestImportDBPeerStartupSnapshotCopiesWholeTrieBeforeDroppingSource(t *testing.T) {
	sourcePeer, sourceTrie, source := newImportPeerFixture(t, 100, nil)
	for i := 0; i < 64; i++ {
		require.NoError(t, sourceTrie.Update([]byte(fmt.Sprintf("peer-%02d", i)), []byte(fmt.Sprintf("value-%02d", i))))
	}
	root, err := sourcePeer.Commit()
	require.NoError(t, err)
	require.NoError(t, source.Put([]byte(common.TrieSyncedKey), []byte(common.TrieSyncedVal)))
	require.NoError(t, source.Put([]byte("obsolete-history"), []byte("not-reachable")))

	peer, tr, memory := newImportPeerFixture(t, 100, nil, source)
	// Restoring the root alone does not load its collapsed descendants.
	require.NoError(t, peer.RecreateTrie(holders.NewDefaultRootHashesHolder(root)))
	_, err = memory.GetFromCurrentEpoch(root)
	require.Error(t, err)
	require.NoError(t, peer.InitializeImportDBPeerState())
	require.False(t, peer.IsSnapshotInProgress())
	_, err = source.Get(root)
	require.Error(t, err, "startup snapshot must close the source only after the copy completes")
	_, err = memory.Get([]byte("obsolete-history"))
	require.Error(t, err, "copy the live trie, not the entire database")
	recreated, err := tr.Recreate(holders.NewDefaultRootHashesHolder(root))
	require.NoError(t, err)
	for i := 0; i < 64; i++ {
		value, _, getErr := recreated.Get([]byte(fmt.Sprintf("peer-%02d", i)))
		require.NoError(t, getErr)
		require.Equal(t, fmt.Sprintf("value-%02d", i), string(value))
	}
	require.NoError(t, peer.InitializeImportDBPeerState(), "startup initialization must be idempotent")
}

func TestImportDBPeerStartupSnapshotKeepsSourceUntilSuccessfulCompletion(t *testing.T) {
	source := pruning.NewImportDBPeerPruningStorer(7, nil)
	require.NoError(t, source.Put([]byte("disk-node"), []byte("keep")))
	succeeded := false
	peer, _, memory := newImportPeerFixture(t, 100, func(_ []byte, epoch uint32, manager common.StorageManager, start func()) bool {
		require.Equal(t, uint32(7), epoch)
		start()
		if succeeded {
			require.NoError(t, manager.PutInEpochWithoutCache([]byte("disk-node"), []byte("copied"), epoch))
		}
		return succeeded
	}, source)
	require.NoError(t, peer.InitializeImportDBPeerState())
	value, err := memory.Get([]byte("disk-node"))
	require.NoError(t, err)
	require.Equal(t, "keep", string(value))
	succeeded = true
	require.NoError(t, peer.InitializeImportDBPeerState())
	value, err = memory.Get([]byte("disk-node"))
	require.NoError(t, err)
	require.Equal(t, "copied", string(value))
	_, err = source.Get([]byte("disk-node"))
	require.Error(t, err)
}

func commitImportPeer(t *testing.T, peer *state.PeerAccountsDB, tr common.Trie, header data.HeaderHandler) []byte {
	t.Helper()
	require.NoError(t, tr.Update([]byte("changed"), []byte(fmt.Sprint(header.GetNonce()))))
	root, err := peer.Commit()
	require.NoError(t, err)
	peer.RecordImportDBPeerCommit(header, []byte(fmt.Sprint(header.GetNonce())))
	return root
}

func TestImportDBPeerSnapshotPreservesSuccessorAndRepeatsInSameEpoch(t *testing.T) {
	peer, tr, store := newImportPeerFixture(t, 5, nil)
	require.NoError(t, tr.Update([]byte("unchanged"), []byte("live")))
	commitImportPeer(t, peer, tr, &block.MetaBlock{Nonce: 10, Round: 100, Epoch: 7})
	peer.ProcessImportDBPeerSnapshot(&block.MetaBlock{Nonce: 10, Round: 100}, []byte("10"), 10, []byte("10"))
	for cycle := uint64(0); cycle < 2; cycle++ {
		nonce, round := uint64(11)+cycle*2, uint64(105)+cycle*6
		candidate := commitImportPeer(t, peer, tr, &block.MetaBlock{Nonce: nonce, Round: round, Epoch: 7})
		require.NoError(t, store.Put([]byte("obsolete"), []byte("source-only")))
		peer.ProcessImportDBPeerSnapshot(&block.MetaBlock{Nonce: nonce, Round: round}, []byte(fmt.Sprint(nonce)), nonce, []byte(fmt.Sprint(nonce)))
		_, err := store.GetFromCurrentEpoch(candidate)
		require.Error(t, err, "the round threshold must rotate before the confirming child commits")
		child := &block.MetaBlock{Nonce: nonce + 1, Round: round + 1, Epoch: 7, PrevHash: []byte(fmt.Sprint(nonce))}
		latest := commitImportPeer(t, peer, tr, child)
		peer.ProcessImportDBPeerSnapshot(child, []byte(fmt.Sprint(nonce+1)), nonce+1, []byte(fmt.Sprint(nonce+1)))
		_, err = store.Get([]byte("obsolete"))
		require.Error(t, err, "a completed snapshot must destroy the source map")
		require.False(t, peer.IsSnapshotInProgress())
		for _, root := range [][]byte{candidate, latest} {
			recreated, recreateErr := tr.Recreate(holders.NewDefaultRootHashesHolder(root))
			require.NoError(t, recreateErr)
			value, _, getErr := recreated.Get([]byte("unchanged"))
			require.NoError(t, getErr)
			require.Equal(t, "live", string(value))
		}
		recreated, err := tr.Recreate(holders.NewDefaultRootHashesHolder(latest))
		require.NoError(t, err)
		value, _, err := recreated.Get([]byte("changed"))
		require.NoError(t, err)
		require.Equal(t, fmt.Sprint(nonce+1), string(value))
	}
}

func TestImportDBPeerSnapshotRetargetsAfterConflictingSettlement(t *testing.T) {
	var copied [][]byte
	peer, tr, store := newImportPeerFixture(t, 5, func(root []byte, _ uint32, _ common.StorageManager, start func()) bool {
		start()
		copied = append(copied, append([]byte(nil), root...))
		return true
	})
	commitImportPeer(t, peer, tr, &block.MetaBlockV3{Nonce: 10, Round: 100, Epoch: 7})
	peer.ProcessImportDBPeerSnapshot(&block.MetaBlockV3{Nonce: 10, Round: 100}, []byte("10"), 0, nil)
	first := commitImportPeer(t, peer, tr, &block.MetaBlockV3{Nonce: 11, Round: 105, Epoch: 7})
	peer.ProcessImportDBPeerSnapshot(&block.MetaBlockV3{Nonce: 11, Round: 105}, []byte("11"), 0, nil)
	require.NoError(t, store.Put([]byte("replacement"), []byte("keep")))

	// Settlement rejects the first candidate before execution has committed a replacement.
	peer.ProcessImportDBPeerSnapshot(&block.MetaBlockV3{Nonce: 12, Round: 106}, []byte("12"), 11, []byte("settled11"))
	peer.ProcessImportDBPeerSnapshot(&block.MetaBlockV3{Nonce: 13, Round: 107}, []byte("13"), 12, []byte("settled12"))
	require.Empty(t, copied, "later settlement must not revive a rejected candidate")

	newRoot := commitImportPeer(t, peer, tr, &block.MetaBlockV3{Nonce: 14, Round: 108, Epoch: 7})
	peer.ProcessImportDBPeerSnapshot(&block.MetaBlockV3{Nonce: 14, Round: 108}, []byte("14"), 12, []byte("settled12"))
	require.Empty(t, copied, "the replacement must settle before snapshotting")
	_, err := store.Get(first)
	require.NoError(t, err, "retargeting must keep the original source")
	_, err = store.GetFromCurrentEpoch([]byte("replacement"))
	require.NoError(t, err, "retargeting must reuse the replacement")

	peer.ProcessImportDBPeerSnapshot(&block.MetaBlockV3{Nonce: 18, Round: 112}, []byte("18"), 15, []byte("15"))
	require.Equal(t, [][]byte{newRoot}, copied)
	peer.ProcessImportDBPeerSnapshot(&block.MetaBlockV3{Nonce: 19, Round: 116}, []byte("19"), 15, []byte("15"))
	require.Len(t, copied, 1, "the round counter must reset on snapshot start, not initial rotation")
	peer.ProcessImportDBPeerSnapshot(&block.MetaBlockV3{Nonce: 20, Round: 117}, []byte("20"), 15, []byte("15"))
	require.Len(t, copied, 2, "a later settled execution also settles the recorded earlier canonical candidate")
}

func TestImportDBPeerSnapshotDoesNotCaptureIntermediateAccountCommit(t *testing.T) {
	var copied []byte
	peer, tr, store := newImportPeerFixture(t, 5, func(root []byte, _ uint32, _ common.StorageManager, start func()) bool {
		start()
		copied = append([]byte(nil), root...)
		return true
	})
	commitImportPeer(t, peer, tr, &block.MetaBlock{Nonce: 10, Round: 100})
	peer.ProcessImportDBPeerSnapshot(&block.MetaBlock{Nonce: 10, Round: 100}, []byte("10"), 0, nil)
	require.NoError(t, store.Put([]byte("source"), []byte("present")))
	require.NoError(t, tr.Update([]byte("intermediate"), []byte("value")))
	_, err := peer.Commit() // account commit without a successful block-commit notification
	require.NoError(t, err)
	peer.ProcessImportDBPeerSnapshot(&block.MetaBlock{Nonce: 11, Round: 105}, []byte("11"), 0, nil)
	_, err = store.GetFromCurrentEpoch([]byte("source"))
	require.NoError(t, err, "a mismatched committed root must not rotate storage")
	root := commitImportPeer(t, peer, tr, &block.MetaBlock{Nonce: 12, Round: 106})
	peer.ProcessImportDBPeerSnapshot(&block.MetaBlock{Nonce: 12, Round: 106}, []byte("12"), 0, nil)
	peer.ProcessImportDBPeerSnapshot(&block.MetaBlock{Nonce: 13, Round: 107, PrevHash: []byte("12")}, []byte("13"), 0, nil)
	require.Equal(t, root, copied)
}

func TestImportDBPeerEpochRequestCoalescesAndFailureHasNoErrorPath(t *testing.T) {
	attempts := 0
	peer, tr, store := newImportPeerFixture(t, 100, func(_ []byte, _ uint32, _ common.StorageManager, start func()) bool {
		start()
		attempts++
		return attempts > 1
	})
	root := commitImportPeer(t, peer, tr, &block.MetaBlockV3{Nonce: 10, Round: 100})
	peer.ProcessImportDBPeerSnapshot(&block.MetaBlockV3{Nonce: 10, Round: 100}, []byte("10"), 0, nil)
	require.NoError(t, store.Put([]byte("source"), []byte("present")))
	peer.SnapshotState(root, 7)
	peer.ProcessImportDBPeerSnapshot(&block.MetaBlockV3{Nonce: 11, Round: 101}, []byte("11"), 0, nil)
	peer.ProcessImportDBPeerSnapshot(&block.MetaBlockV3{Nonce: 12, Round: 102}, []byte("12"), 10, []byte("10"))
	require.Equal(t, 1, attempts)
	_, err := store.Get([]byte("source"))
	require.NoError(t, err, "an incomplete snapshot must not destroy the source")
	peer.ProcessImportDBPeerSnapshot(&block.MetaBlockV3{Nonce: 13, Round: 103}, []byte("13"), 10, []byte("10"))
	require.Equal(t, 1, attempts, "a failed snapshot must not run again on every imported block")
	peer.SnapshotState(root, 8)
	peer.ProcessImportDBPeerSnapshot(&block.MetaBlockV3{Nonce: 14, Round: 104}, []byte("14"), 10, []byte("10"))
	require.Equal(t, 2, attempts)
	_, err = store.Get([]byte("source"))
	require.Error(t, err)
}

func TestImportDBPeerSnapshotReturnWaitsForCompletion(t *testing.T) {
	args := getDefaultSnapshotManagerArgs()
	args.ProcessingMode = common.ImportDb
	args.ChannelsProvider = iteratorChannelsProvider.NewPeerStateIteratorChannelsProvider()
	sm, err := state.NewSnapshotsManager(args)
	require.NoError(t, err)
	started, unblock := make(chan struct{}), make(chan struct{})
	require.NoError(t, sm.SetSyncer(&mock.AccountsDBSyncerStub{SyncAccountsCalled: func([]byte, common.StorageMarker) error {
		close(started)
		<-unblock
		return nil
	}}))
	active := false
	manager := &storageManager.StorageManagerStub{
		TakeSnapshotCalled: func(_ string, _, _ []byte, _ *common.TrieIteratorChannels, missing chan []byte, stats common.SnapshotStatisticsHandler, _ uint32) {
			missing <- []byte("missing")
			stats.SnapshotFinished()
		},
		PutInEpochWithoutCacheCalled: func(key, _ []byte, _ uint32) error {
			if string(key) == common.ActiveDBKey {
				active = true
			}
			return nil
		},
	}
	done := make(chan bool, 1)
	go func() { done <- sm.SnapshotPeerState([]byte("root"), 7, manager, func() {}) }()
	<-started
	select {
	case <-done:
		t.Fatal("snapshot returned before completion")
	default:
	}
	close(unblock)
	require.True(t, <-done)
	require.True(t, active)
	require.False(t, sm.IsSnapshotInProgress())
	// A generation with the same root and epoch must be copied again.
	manager.TakeSnapshotCalled = func(_ string, _, _ []byte, _ *common.TrieIteratorChannels, _ chan []byte, stats common.SnapshotStatisticsHandler, _ uint32) {
		stats.SnapshotFinished()
	}
	require.True(t, sm.SnapshotPeerState([]byte("root"), 7, manager, func() {}))
	manager.ShouldTakeSnapshotCalled = func() bool { return false }
	require.False(t, sm.SnapshotPeerState([]byte("skipped"), 7, manager, func() { t.Fatal("a skipped worker must not reset rounds") }))
}

func TestImportDBPeerSnapshotDoesNotHoldAccountCommitLock(t *testing.T) {
	started, unblock := make(chan struct{}), make(chan struct{})
	peer, tr, store := newImportPeerFixture(t, 5, func(_ []byte, _ uint32, _ common.StorageManager, start func()) bool {
		start()
		close(started)
		<-unblock
		return false
	})
	commitImportPeer(t, peer, tr, &block.MetaBlock{Nonce: 10, Round: 100})
	peer.ProcessImportDBPeerSnapshot(&block.MetaBlock{Nonce: 10, Round: 100}, []byte("10"), 0, nil)
	commitImportPeer(t, peer, tr, &block.MetaBlock{Nonce: 11, Round: 105})
	peer.ProcessImportDBPeerSnapshot(&block.MetaBlock{Nonce: 11, Round: 105}, []byte("11"), 0, nil)
	done := make(chan struct{})
	go func() {
		peer.ProcessImportDBPeerSnapshot(&block.MetaBlock{Nonce: 12, Round: 106, PrevHash: []byte("11")}, []byte("12"), 0, nil)
		close(done)
	}()
	<-started
	committed := make(chan []byte, 1)
	go func() {
		commitImportPeer(t, peer, tr, &block.MetaBlock{Nonce: 13, Round: 107})
		root, err := peer.RootHash()
		require.NoError(t, err)
		committed <- root
	}()
	select {
	case root := <-committed:
		_, err := store.GetFromCurrentEpoch(root)
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		close(unblock)
		<-done
		t.Fatal("snapshot blocked execution account commits")
	}
	close(unblock)
	<-done
}

func TestImportDBPeerLegacySnapshotRetargetsAfterFiveDistinctCommits(t *testing.T) {
	var copied []byte
	peer, tr, _ := newImportPeerFixture(t, 5, func(root []byte, _ uint32, _ common.StorageManager, start func()) bool {
		start()
		copied = append([]byte(nil), root...)
		return true
	})
	commitImportPeer(t, peer, tr, &block.MetaBlock{Nonce: 10, Round: 100})
	peer.ProcessImportDBPeerSnapshot(&block.MetaBlock{Nonce: 10, Round: 100}, []byte("10"), 0, nil)
	commitImportPeer(t, peer, tr, &block.MetaBlock{Nonce: 11, Round: 105})
	peer.ProcessImportDBPeerSnapshot(&block.MetaBlock{Nonce: 11, Round: 105}, []byte("11"), 0, nil)

	prevHash := []byte("alternate11")
	var replacement []byte
	for nonce := uint64(12); nonce <= 16; nonce++ {
		header := &block.MetaBlock{Nonce: nonce, Round: nonce + 94, PrevHash: prevHash}
		hash := []byte(fmt.Sprint(nonce))
		replacement = commitImportPeer(t, peer, tr, header)
		for duplicate := 0; duplicate < 3; duplicate++ {
			peer.ProcessImportDBPeerSnapshot(header, hash, 0, nil)
		}
		require.Empty(t, copied)
		prevHash = hash
	}

	child := &block.MetaBlock{Nonce: 17, Round: 111, PrevHash: prevHash}
	peer.ProcessImportDBPeerSnapshot(child, []byte("17"), 0, nil)
	require.Equal(t, replacement, copied)
}

func TestImportDBPeerSnapshotsRejectInvalidDependencies(t *testing.T) {
	for _, name := range []string{"nil storer", "typed nil storer", "unsupported storer", "unsupported snapshots", "zero interval", "peer pruning", "snapshots disabled"} {
		t.Run(name, func(t *testing.T) {
			args := createMockAccountsDBArgs()
			args.SnapshotsManager = &stateMocks.SnapshotsManagerStub{}
			manager := &storageManager.StorageManagerStub{}
			args.Trie = &trieMocks.TrieStub{GetStorageManagerCalled: func() common.StorageManager { return manager }}
			memory := pruning.NewImportDBPeerPruningStorer(7, nil)
			t.Cleanup(func() { require.NoError(t, memory.Close()) })
			var store storage.Storer = memory
			interval := uint64(5)
			switch name {
			case "nil storer":
				store = nil
			case "typed nil storer":
				store = reflect.Zero(reflect.TypeOf(memory)).Interface().(storage.Storer)
			case "unsupported storer":
				store = &storageMocks.StorerStub{}
			case "unsupported snapshots":
				args.SnapshotsManager = stateDisabled.NewDisabledSnapshotsManager()
			case "zero interval":
				interval = 0
			case "peer pruning":
				args.PruningEnabled = true
			case "snapshots disabled":
				manager.IsSnapshotSupportedCalled = func() bool { return false }
			}
			peer, err := state.NewPeerAccountsDB(args)
			require.NoError(t, err)
			err = peer.EnableImportDBPeerSnapshots(store, interval)
			require.Error(t, err)
			require.ErrorIs(t, err, state.ErrInvalidImportDBPeerSnapshotConfig)
		})
	}
}

func TestImportDBPeerSnapshotsContinueAcrossLagAndDuplicateCommits(t *testing.T) {
	const (
		interval        = 5
		settlementLag   = 7
		firstCapture    = 1 + interval
		firstCompletion = firstCapture + settlementLag
		cycle           = interval + settlementLag
	)
	peer, tr, store := newImportPeerFixture(t, interval, nil)
	require.NoError(t, tr.Update([]byte("unchanged"), []byte("live")))
	completed := 0
	for nonce := uint64(1); nonce <= 65; nonce++ {
		header := &block.MetaBlockV3{Nonce: nonce, Round: nonce, Epoch: 7}
		root := commitImportPeer(t, peer, tr, header)
		// Keep settling behind the tip for longer than the legacy timeout.
		if nonce >= firstCapture && (nonce-firstCapture)%cycle == 0 {
			require.NoError(t, store.Put([]byte("obsolete"), []byte("source-only")))
		}
		finalNonce := uint64(0)
		if nonce > settlementLag {
			finalNonce = nonce - settlementLag
		}
		for duplicate := 0; duplicate < 3; duplicate++ {
			peer.ProcessImportDBPeerSnapshot(header, []byte(fmt.Sprint(nonce)), finalNonce, []byte(fmt.Sprint(finalNonce)))
		}
		if nonce >= firstCompletion && (nonce-firstCompletion)%cycle == 0 {
			completed++
			_, err := store.Get([]byte("obsolete"))
			require.Error(t, err, "each successful snapshot must retire the old generation")
			recreated, err := tr.Recreate(holders.NewDefaultRootHashesHolder(root))
			require.NoError(t, err)
			value, _, err := recreated.Get([]byte("unchanged"))
			require.NoError(t, err)
			require.Equal(t, "live", string(value))
		}
	}
	require.Equal(t, 5, completed)
}

func TestImportDBPeerSnapshotSkipsUnpreparedWorker(t *testing.T) {
	args := getDefaultSnapshotManagerArgs()
	args.ProcessingMode = common.ImportDb
	sm, err := state.NewSnapshotsManager(args)
	require.NoError(t, err)
	manager := &storageManager.StorageManagerStub{
		EnterPruningBufferingModeCalled: func() { t.Fatal("a skipped snapshot must not enter buffering mode") },
		TakeSnapshotCalled: func(string, []byte, []byte, *common.TrieIteratorChannels, chan []byte, common.SnapshotStatisticsHandler, uint32) {
			t.Fatal("a skipped snapshot must not start its worker")
		},
	}
	// The normal preparation logic skips the initial empty root/epoch tuple.
	// Its nil statistics must never be handed to an asynchronous worker.
	require.False(t, sm.SnapshotPeerState(nil, 0, manager, func() { t.Fatal("must not report a skipped snapshot as started") }))
	require.False(t, sm.IsSnapshotInProgress())
}
