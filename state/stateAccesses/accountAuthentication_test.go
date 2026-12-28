package stateAccesses

import (
	"bytes"
	"testing"

	"github.com/multiversx/mx-chain-core-go/data/stateChange"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/state/accounts"
	testTrie "github.com/multiversx/mx-chain-go/testscommon/trie"
	"github.com/stretchr/testify/require"
)

func TestAuthenticationChangeIsCollected(t *testing.T) {
	t.Parallel()
	newAccount := func() state.UserAccountHandler {
		a, err := accounts.NewUserAccount(make([]byte, 32), &testTrie.DataTrieTrackerStub{}, &testTrie.TrieLeafParserStub{})
		require.NoError(t, err)
		return a
	}
	oldAccount, newAcc := newAccount(), newAccount()
	require.Equal(t, stateChange.NoChange, getAccountChanges(oldAccount, newAcc))
	require.NoError(t, newAcc.(state.AccountAuthenticationHandler).SetAccountAuthentication(1, make([]byte, 64)))
	require.Equal(t, stateChange.AccountAuthenticationChanged, getAccountChanges(oldAccount, newAcc))
	require.NoError(t, oldAccount.(state.AccountAuthenticationHandler).SetAccountAuthentication(1, make([]byte, 64)))
	require.Equal(t, stateChange.NoChange, getAccountChanges(oldAccount, newAcc))
	require.NoError(t, newAcc.(state.AccountAuthenticationHandler).SetAccountAuthentication(2, bytes.Repeat([]byte{1}, 64)))
	require.Equal(t, stateChange.AccountAuthenticationChanged, getAccountChanges(oldAccount, newAcc))

	sameLatest := newAccount()
	require.NoError(t, sameLatest.(state.AccountAuthenticationHandler).SetAccountAuthentication(2, bytes.Repeat([]byte{1}, 64)))
	require.Equal(t, stateChange.AccountAuthenticationChanged, getAccountChanges(sameLatest, newAcc))
}
