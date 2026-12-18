package stateTrie

import (
	"bytes"
	"testing"

	"github.com/multiversx/mx-chain-go/common/holders"
	"github.com/multiversx/mx-chain-go/integrationTests"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/state/accounts"
	testTrie "github.com/multiversx/mx-chain-go/testscommon/trie"
	"github.com/stretchr/testify/require"
)

func TestAccountAuthenticationJournalCommitAndReload(t *testing.T) {
	address, account, adb := integrationTests.GenerateAddressJournalAccountAccountsDB()
	t.Cleanup(func() { _ = adb.Close() })
	require.NoError(t, adb.SaveAccount(account))
	legacyRoot, err := adb.Commit()
	require.NoError(t, err)
	set := func(acct state.AccountAuthenticationHandler, id uint32) {
		require.NoError(t, acct.SetAccountAuthentication(id, bytes.Repeat([]byte{byte(id)}, 64)))
	}
	roots := [][]byte{legacyRoot}
	for id := uint32(1); id <= 3; id++ {
		before, err := adb.LoadAccount(address)
		require.NoError(t, err)
		expect, err := state.GetAccountAuthentication(before)
		require.NoError(t, err)
		snapshot := adb.JournalLen()
		set(before.(state.AccountAuthenticationHandler), id)
		require.NoError(t, adb.SaveAccount(before))
		require.NoError(t, adb.RevertToSnapshot(snapshot))
		restored, err := adb.LoadAccount(address)
		require.NoError(t, err)
		keys, err := state.GetAccountAuthentication(restored)
		require.NoError(t, err)
		require.Equal(t, expect, keys)
		root, err := adb.RootHash()
		require.NoError(t, err)
		require.Equal(t, roots[id-1], root)
		set(restored.(state.AccountAuthenticationHandler), id)
		require.NoError(t, adb.SaveAccount(restored))
		root, err = adb.Commit()
		require.NoError(t, err)
		require.NotEqual(t, roots[id-1], root)
		roots = append(roots, root)
		snapshot = adb.JournalLen()
		require.ErrorIs(t, adb.RemoveAccount(address), state.ErrCannotRemoveAuthenticatedAccount)
		require.Equal(t, snapshot, adb.JournalLen())
	}
	for i, root := range roots {
		require.NoError(t, adb.RecreateTrie(holders.NewDefaultRootHashesHolder(root)))
		loaded, err := adb.LoadAccount(address)
		require.NoError(t, err)
		keys, err := state.GetAccountAuthentication(loaded)
		require.NoError(t, err)
		require.Equal(t, uint32(i), keys.Latest.SchemeID)
		require.Equal(t, uint32(max(0, i-1)), keys.Previous.SchemeID)
		require.Equal(t, bytes.Repeat([]byte{byte(i)}, 64), keys.Latest.Commitment[:])
		require.Zero(t, loaded.(state.UserAccountHandler).GetBalance().Sign())
	}
}

func TestAccountAuthenticationCannotBeOverwrittenByGenericSave(t *testing.T) {
	address, account, adb := integrationTests.GenerateAddressJournalAccountAccountsDB()
	t.Cleanup(func() { _ = adb.Close() })
	require.NoError(t, account.(state.AccountAuthenticationHandler).SetAccountAuthentication(1, bytes.Repeat([]byte{1}, 64)))
	require.NoError(t, adb.SaveAccount(account))
	root, err := adb.Commit()
	require.NoError(t, err)
	for _, replacement := range []*accounts.AccountAuthenticationData{
		nil,
		{Latest: &accounts.AccountKeyCommitment{SchemeID: 2, KeyCommitment: bytes.Repeat([]byte{2}, 64)}},
		{Latest: &accounts.AccountKeyCommitment{SchemeID: 1, KeyCommitment: bytes.Repeat([]byte{2}, 64)}},
		{},
	} {
		candidate, createErr := accounts.NewUserAccount(address, &testTrie.DataTrieTrackerStub{}, &testTrie.TrieLeafParserStub{})
		require.NoError(t, createErr)
		candidate.Authentication = replacement
		before := adb.JournalLen()
		require.ErrorIs(t, adb.SaveAccount(candidate), state.ErrInvalidAccountAuthenticationChange)
		require.Equal(t, before, adb.JournalLen())
		after, hashErr := adb.RootHash()
		require.NoError(t, hashErr)
		require.Equal(t, root, after)
	}
}

func TestAccountAuthenticationImportPreservesBothKeys(t *testing.T) {
	address, _, adb := integrationTests.GenerateAddressJournalAccountAccountsDB()
	t.Cleanup(func() { _ = adb.Close() })
	account, err := accounts.NewUserAccount(address, &testTrie.DataTrieTrackerStub{}, &testTrie.TrieLeafParserStub{})
	require.NoError(t, err)
	require.NoError(t, account.SetAccountAuthentication(1, bytes.Repeat([]byte{1}, 64)))
	require.NoError(t, account.SetAccountAuthentication(2, bytes.Repeat([]byte{2}, 64)))
	require.NoError(t, adb.ImportAccount(account))
	root, err := adb.Commit()
	require.NoError(t, err)
	require.NoError(t, adb.RecreateTrie(holders.NewDefaultRootHashesHolder(root)))
	loaded, err := adb.LoadAccount(address)
	require.NoError(t, err)
	keys, err := state.GetAccountAuthentication(loaded)
	require.NoError(t, err)
	want, err := account.GetAccountAuthentication()
	require.NoError(t, err)
	require.Equal(t, want, keys)
	require.NoError(t, adb.SaveAccount(loaded))
	after, err := adb.RootHash()
	require.NoError(t, err)
	require.Equal(t, root, after)
}
