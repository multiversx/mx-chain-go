package accounts_test

import (
	"bytes"
	"encoding/hex"
	"testing"

	"github.com/multiversx/mx-chain-go/state/accounts"
	testTrie "github.com/multiversx/mx-chain-go/testscommon/trie"
	"github.com/stretchr/testify/require"
)

func TestAccountAuthenticationPersistenceAndOwnership(t *testing.T) {
	t.Parallel()
	acc, err := accounts.NewUserAccount(make([]byte, 32), &testTrie.DataTrieTrackerStub{}, &testTrie.TrieLeafParserStub{})
	require.NoError(t, err)
	legacy, err := acc.Marshal()
	require.NoError(t, err)
	expected, err := hex.DecodeString("120200002a20" + hex.EncodeToString(make([]byte, 32)) + "32020000")
	require.NoError(t, err)
	require.Equal(t, expected, legacy)
	keys, err := acc.GetAccountAuthentication()
	require.NoError(t, err)
	require.Zero(t, keys)
	for id := uint32(1); id <= 3; id++ {
		input := bytes.Repeat([]byte{byte(id)}, 64)
		previous := acc.Authentication
		require.NoError(t, acc.SetAccountAuthentication(id, input))
		if previous != nil {
			previous.Latest.KeyCommitment[0] = 97
		}
		input[0] = 99
		keys, err = acc.GetAccountAuthentication()
		require.NoError(t, err)
		require.Equal(t, id, keys.Latest.SchemeID)
		require.Equal(t, id-1, keys.Previous.SchemeID)
		require.Equal(t, byte(id), keys.Latest.Commitment[0])
		require.Equal(t, byte(id-1), keys.Previous.Commitment[0])
		keys.Latest.Commitment[0] = 98
		again, err := acc.GetAccountAuthentication()
		require.NoError(t, err)
		require.Equal(t, byte(id), again.Latest.Commitment[0])
		encoded, err := acc.Marshal()
		require.NoError(t, err)
		var restored accounts.UserAccountData
		require.NoError(t, restored.Unmarshal(encoded))
		require.Equal(t, acc.UserAccountData, restored)
	}
}

func TestAccountAuthenticationRejectsInvalidUpdates(t *testing.T) {
	t.Parallel()
	acc, err := accounts.NewUserAccount(make([]byte, 32), &testTrie.DataTrieTrackerStub{}, &testTrie.TrieLeafParserStub{})
	require.NoError(t, err)
	require.NoError(t, acc.SetAccountAuthentication(1, make([]byte, 64)))
	require.NoError(t, acc.SetAccountAuthentication(2, make([]byte, 64)))
	for _, tc := range []struct {
		scheme uint32
		length int
	}{{0, 64}, {1, 64}, {2, 64}, {3, 0}, {3, 63}, {3, 65}} {
		before, err := acc.Marshal()
		require.NoError(t, err)
		require.ErrorIs(t, acc.SetAccountAuthentication(tc.scheme, bytes.Repeat([]byte{1}, tc.length)), accounts.ErrInvalidAccountAuthentication)
		after, err := acc.Marshal()
		require.NoError(t, err)
		require.Equal(t, before, after)
	}
	valid := acc.Authentication.Latest
	for _, bad := range []*accounts.AccountAuthenticationData{
		{}, {Previous: valid}, {Latest: valid, Previous: valid},
		{Latest: &accounts.AccountKeyCommitment{SchemeID: 1}},
		{Latest: valid, Previous: &accounts.AccountKeyCommitment{KeyCommitment: make([]byte, 64)}},
	} {
		acc.Authentication = bad
		_, err = acc.GetAccountAuthentication()
		require.ErrorIs(t, err, accounts.ErrInvalidAccountAuthentication)
		require.ErrorIs(t, acc.SetAccountAuthentication(3, make([]byte, 64)), accounts.ErrInvalidAccountAuthentication)
	}
}
