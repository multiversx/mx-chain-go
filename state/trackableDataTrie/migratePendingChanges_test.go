package trackableDataTrie_test

import (
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data/stateChange"
	"github.com/multiversx/mx-chain-core-go/hashing/blake2b"
	"github.com/multiversx/mx-chain-core-go/marshal"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/multiversx/mx-chain-vm-common-go/dataTrieMigrator"
	"github.com/stretchr/testify/require"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/state/trackableDataTrie"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	stateMock "github.com/multiversx/mx-chain-go/testscommon/state"
	"github.com/multiversx/mx-chain-go/testscommon/storageManager"
	"github.com/multiversx/mx-chain-go/trie"
)

type migrationTracker interface {
	RetrieveValue(key []byte) ([]byte, uint32, error)
	SaveKeyValue(key []byte, value []byte) error
	MigrateDataTrieLeaves(args vmcommon.ArgsMigrateDataTrieLeaves) error
	SaveDirtyData(mainTrie common.Trie) ([]*stateChange.DataTrieChange, []core.TrieData, error)
}

type migrationTrie interface {
	common.Trie
	UpdateWithVersion(key []byte, value []byte, version core.TrieNodeVersion) error
}

var migrationTestAddress = []byte("account")

func newLegacyTrie(t *testing.T, entries map[string]string) (migrationTrie, migrationTracker) {
	flags := enableEpochsHandlerMock.NewEnableEpochsHandlerStub(common.AutoBalanceDataTriesFlag)
	hasher := blake2b.NewBlake2b()
	codec := &marshal.GogoProtoMarshalizer{}
	tr, err := trie.NewTrie(&storageManager.StorageManagerStub{}, codec, hasher, flags, 10)
	require.NoError(t, err)
	for key, value := range entries {
		stored := append(append([]byte(value), key...), migrationTestAddress...)
		require.NoError(t, tr.UpdateWithVersion([]byte(key), stored, core.NotSpecified))
	}

	tdt, err := trackableDataTrie.NewTrackableDataTrie(migrationTestAddress, hasher, codec, flags, &stateMock.StateAccessesCollectorStub{})
	require.NoError(t, err)
	tdt.SetDataTrie(tr)

	return tr, tdt
}

func migrate(t *testing.T, tdt migrationTracker, gas uint64) int {
	dtm := dataTrieMigrator.NewDataTrieMigrator(dataTrieMigrator.ArgsNewDataTrieMigrator{
		GasProvided:     gas,
		DataTrieGasCost: dataTrieMigrator.DataTrieGasCost{TrieLoadPerNode: 1, TrieStorePerNode: 1},
	})
	require.NoError(t, tdt.MigrateDataTrieLeaves(vmcommon.ArgsMigrateDataTrieLeaves{
		OldVersion:   core.NotSpecified,
		NewVersion:   core.AutoBalanceEnabled,
		TrieMigrator: dtm,
	}))

	return len(dtm.GetLeavesToBeMigrated())
}

// requireMigrated checks the key lives only at its hashed position, in the new format, with the expected value
func requireMigrated(t *testing.T, tr migrationTrie, tdt migrationTracker, key string, expected []byte) {
	raw, _, err := tr.Get([]byte(key))
	require.NoError(t, err)
	require.Empty(t, raw, "legacy leaf must be removed for key %s", key)

	hashed, _, version, err := tr.GetWithVersion(blake2b.NewBlake2b().Compute(key))
	require.NoError(t, err)
	require.NotEmpty(t, hashed, "hashed leaf must exist for key %s", key)
	require.Equal(t, uint32(core.AutoBalanceEnabled), version)

	got, _, err := tdt.RetrieveValue([]byte(key))
	require.NoError(t, err)
	require.Equal(t, expected, got)
}

func requireAbsent(t *testing.T, tr migrationTrie, tdt migrationTracker, key string) {
	raw, _, err := tr.Get([]byte(key))
	require.NoError(t, err)
	require.Empty(t, raw)
	hashed, _, err := tr.Get(blake2b.NewBlake2b().Compute(key))
	require.NoError(t, err)
	require.Empty(t, hashed)
	got, _, err := tdt.RetrieveValue([]byte(key))
	require.NoError(t, err)
	require.Empty(t, got)
}

func TestMigrateDataTrieLeaves_PendingWriteIsKeptAndMigrated(t *testing.T) {
	tr, tdt := newLegacyTrie(t, map[string]string{"k1": "old1", "k2": "old2"})

	require.NoError(t, tdt.SaveKeyValue([]byte("k1"), []byte("new1")))
	require.Equal(t, 2, migrate(t, tdt, 1_000_000))
	changes, _, err := tdt.SaveDirtyData(tr)
	require.NoError(t, err)

	requireMigrated(t, tr, tdt, "k1", []byte("new1"))
	requireMigrated(t, tr, tdt, "k2", []byte("old2"))

	// same state changes as for a plain write over a legacy key: one write per key plus the legacy deletes
	writes, deletes := 0, 0
	for _, change := range changes {
		if change.Operation == uint32(stateChange.Delete) {
			deletes++
			continue
		}
		writes++
		require.Equal(t, uint32(core.AutoBalanceEnabled), change.Version)
		if string(change.Key) == "k1" {
			require.Equal(t, []byte("new1"), change.Val)
		}
	}
	require.Equal(t, 2, writes)
	require.Equal(t, 2, deletes)
}

func TestMigrateDataTrieLeaves_PendingDeleteIsKept(t *testing.T) {
	tr, tdt := newLegacyTrie(t, map[string]string{"k1": "old1", "k2": "old2"})

	require.NoError(t, tdt.SaveKeyValue([]byte("k1"), nil))
	require.Equal(t, 2, migrate(t, tdt, 1_000_000))
	_, _, err := tdt.SaveDirtyData(tr)
	require.NoError(t, err)

	requireAbsent(t, tr, tdt, "k1")
	requireMigrated(t, tr, tdt, "k2", []byte("old2"))
}

func TestMigrateDataTrieLeaves_MatchesWriteOnlyOutcome(t *testing.T) {
	// write+migrate must produce exactly the trie of migrate-then-write
	trA, tdtA := newLegacyTrie(t, map[string]string{"k1": "old1", "k2": "old2", "k3": "old3"})
	require.NoError(t, tdtA.SaveKeyValue([]byte("k2"), []byte("new2")))
	require.NoError(t, tdtA.SaveKeyValue([]byte("k3"), nil))
	migrate(t, tdtA, 1_000_000)
	_, oldValuesA, err := tdtA.SaveDirtyData(trA)
	require.NoError(t, err)

	trB, tdtB := newLegacyTrie(t, map[string]string{"k1": "old1", "k2": "old2", "k3": "old3"})
	before, err := trB.RootHash()
	require.NoError(t, err)
	migrate(t, tdtB, 1_000_000)
	require.NoError(t, tdtB.SaveKeyValue([]byte("k2"), []byte("new2")))
	require.NoError(t, tdtB.SaveKeyValue([]byte("k3"), nil))
	_, _, err = tdtB.SaveDirtyData(trB)
	require.NoError(t, err)

	rootA, err := trA.RootHash()
	require.NoError(t, err)
	rootB, err := trB.RootHash()
	require.NoError(t, err)
	require.Equal(t, rootB, rootA)

	// the journal still reverts the whole flush
	for i := len(oldValuesA) - 1; i >= 0; i-- {
		old := oldValuesA[i]
		require.NoError(t, trA.UpdateWithVersion(old.Key, old.Value, old.Version))
	}
	reverted, err := trA.RootHash()
	require.NoError(t, err)
	require.Equal(t, before, reverted)
}

func TestMigrateDataTrieLeaves_RepeatedMigrationInSameWindow(t *testing.T) {
	tr, tdt := newLegacyTrie(t, map[string]string{"k1": "old1"})

	require.Equal(t, 1, migrate(t, tdt, 1_000_000))
	// the trie is not flushed yet, so the same leaf is collected (and paid for) again, then skipped
	require.Equal(t, 1, migrate(t, tdt, 1_000_000))
	_, _, err := tdt.SaveDirtyData(tr)
	require.NoError(t, err)

	requireMigrated(t, tr, tdt, "k1", []byte("old1"))
}

func TestMigrateDataTrieLeaves_PendingWriteOnNonCollectedKey(t *testing.T) {
	entries := map[string]string{}
	for _, k := range []string{"a", "b", "c", "d", "e", "f"} {
		entries[k] = "old-" + k
	}
	tr, tdt := newLegacyTrie(t, entries)

	for k := range entries {
		require.NoError(t, tdt.SaveKeyValue([]byte(k), []byte("new-"+k)))
	}
	// little gas: only some leaves get collected, the pending writes migrate the rest on their own
	collected := migrate(t, tdt, 6)
	require.Less(t, collected, len(entries))
	_, _, err := tdt.SaveDirtyData(tr)
	require.NoError(t, err)

	for k := range entries {
		requireMigrated(t, tr, tdt, k, []byte("new-"+k))
	}
}
