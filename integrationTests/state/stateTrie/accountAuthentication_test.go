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
	auth := account.(state.AccountAuthenticationHandler)
	registrationSnapshot := adb.JournalLen()
	require.NoError(t, auth.SetAccountAuthentication(1, 0xffff0002, bytes.Repeat([]byte{1}, 64)))
	require.NoError(t, adb.SaveAccount(account))
	require.NoError(t, adb.RevertToSnapshot(registrationSnapshot))
	initialRestored, err := adb.LoadAccount(address)
	require.NoError(t, err)
	account = initialRestored.(state.UserAccountHandler)
	initialVersion, initialScheme, initialCommitment := account.(state.AccountAuthenticationHandler).GetAccountAuthentication()
	require.Zero(t, initialVersion)
	require.Zero(t, initialScheme)
	require.Nil(t, initialCommitment)
	require.NoError(t, account.(state.AccountAuthenticationHandler).SetAccountAuthentication(1, 0xffff0002, bytes.Repeat([]byte{1}, 64)))
	require.NoError(t, adb.SaveAccount(account))
	registeredRoot, err := adb.Commit()
	require.NoError(t, err)
	journalBeforeRemoval := adb.JournalLen()
	require.ErrorIs(t, adb.RemoveAccount(address), state.ErrCannotRemoveAuthenticatedAccount)
	require.Equal(t, journalBeforeRemoval, adb.JournalLen())
	require.NotEqual(t, legacyRoot, registeredRoot)
	loaded, err := adb.LoadAccount(address)
	require.NoError(t, err)
	version, _, commitment := loaded.(state.AccountAuthenticationHandler).GetAccountAuthentication()
	require.Equal(t, uint64(1), version)
	require.Equal(t, bytes.Repeat([]byte{1}, 64), commitment)
	snapshot := adb.JournalLen()
	require.NoError(t, loaded.(state.AccountAuthenticationHandler).SetAccountAuthentication(2, 0xffff0002, bytes.Repeat([]byte{2}, 64)))
	require.NoError(t, adb.SaveAccount(loaded))
	require.NoError(t, adb.RevertToSnapshot(snapshot))
	loaded, err = adb.LoadAccount(address)
	require.NoError(t, err)
	version, _, commitment = loaded.(state.AccountAuthenticationHandler).GetAccountAuthentication()
	require.Equal(t, uint64(1), version)
	require.Equal(t, bytes.Repeat([]byte{1}, 64), commitment)
	root, err := adb.RootHash()
	require.NoError(t, err)
	require.Equal(t, registeredRoot, root)
	for _, checkpoint := range []struct {
		root    []byte
		version uint64
	}{{legacyRoot, 0}, {registeredRoot, 1}} {
		require.NoError(t, adb.RecreateTrie(holders.NewDefaultRootHashesHolder(checkpoint.root)))
		restored, e := adb.LoadAccount(address)
		require.NoError(t, e)
		v, _, _ := restored.(state.AccountAuthenticationHandler).GetAccountAuthentication()
		require.Equal(t, checkpoint.version, v)
		require.Zero(t, restored.(state.UserAccountHandler).GetBalance().Sign())
	}
}

func TestAccountAuthenticationCannotBeOverwrittenByGenericSave(t *testing.T) {
	address, account, adb := integrationTests.GenerateAddressJournalAccountAccountsDB()
	t.Cleanup(func() { _ = adb.Close() })
	require.NoError(t, account.(state.AccountAuthenticationHandler).SetAccountAuthentication(1, 1, bytes.Repeat([]byte{1}, 64)))
	require.NoError(t, adb.SaveAccount(account))
	root, err := adb.Commit()
	require.NoError(t, err)
	for _, replacement := range []*accounts.AccountAuthenticationData{
		nil,
		{PolicyVersion: 1, SchemeID: 2, KeyCommitment: bytes.Repeat([]byte{2}, 64)},
		{PolicyVersion: 3, SchemeID: 2, KeyCommitment: bytes.Repeat([]byte{2}, 64)},
		{PolicyVersion: 2, SchemeID: 1, KeyCommitment: bytes.Repeat([]byte{1}, 64)},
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

func TestAccountAuthenticationImportPreservesExistingVersion(t *testing.T) {
	address, _, adb := integrationTests.GenerateAddressJournalAccountAccountsDB()
	t.Cleanup(func() { _ = adb.Close() })
	account, err := accounts.NewUserAccount(address, &testTrie.DataTrieTrackerStub{}, &testTrie.TrieLeafParserStub{})
	require.NoError(t, err)
	account.Authentication = &accounts.AccountAuthenticationData{
		PolicyVersion: 17, SchemeID: 1, KeyCommitment: bytes.Repeat([]byte{1}, 64),
	}
	require.NoError(t, adb.ImportAccount(account))
	root, err := adb.Commit()
	require.NoError(t, err)
	require.NoError(t, adb.RecreateTrie(holders.NewDefaultRootHashesHolder(root)))
	loaded, err := adb.LoadAccount(address)
	require.NoError(t, err)
	version, scheme, commitment := state.GetAccountAuthentication(loaded)
	require.Equal(t, uint64(17), version)
	require.Equal(t, uint32(1), scheme)
	require.Equal(t, account.Authentication.KeyCommitment, commitment)
	require.NoError(t, adb.SaveAccount(loaded))
	after, err := adb.RootHash()
	require.NoError(t, err)
	require.Equal(t, root, after)
}
