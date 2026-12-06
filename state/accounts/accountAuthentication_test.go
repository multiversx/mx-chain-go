package accounts_test

import (
	"bytes"
	"encoding/hex"
	"math"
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
	version, scheme, commitment := acc.GetAccountAuthentication()
	require.Zero(t, version)
	require.Zero(t, scheme)
	require.Nil(t, commitment)
	input := bytes.Repeat([]byte{1}, 64)
	require.NoError(t, acc.SetAccountAuthentication(1, 0xffff0002, input))
	input[0] = 2
	version, scheme, commitment = acc.GetAccountAuthentication()
	require.Equal(t, uint64(1), version)
	require.Equal(t, uint32(0xffff0002), scheme)
	require.Equal(t, byte(1), commitment[0])
	commitment[0] = 3
	_, _, again := acc.GetAccountAuthentication()
	require.Equal(t, byte(1), again[0])
	encoded, err := acc.Marshal()
	require.NoError(t, err)
	var restored accounts.UserAccountData
	require.NoError(t, restored.Unmarshal(encoded))
	require.Equal(t, acc.UserAccountData, restored)
	require.NoError(t, acc.SetAccountAuthentication(2, 0xffff0002, bytes.Repeat([]byte{2}, 64)))
	version, _, _ = acc.GetAccountAuthentication()
	require.Equal(t, uint64(2), version)
}

func TestAccountAuthenticationRejectsInvalidUpdates(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name              string
		previous, version uint64
		scheme            uint32
		length            int
	}{
		{"zero_version", 0, 0, 1, 64}, {"skipped_version", 0, 2, 1, 64}, {"deletion", 1, 0, 0, 0},
		{"same_version", 1, 1, 1, 64}, {"unknown_zero_scheme", 0, 1, 0, 64},
		{"short_commitment", 0, 1, 1, 63}, {"long_commitment", 0, 1, 1, 65}, {"overflow", math.MaxUint64, 0, 1, 64},
	} {
		t.Run(tc.name, func(t *testing.T) {
			acc, err := accounts.NewUserAccount(make([]byte, 32), &testTrie.DataTrieTrackerStub{}, &testTrie.TrieLeafParserStub{})
			require.NoError(t, err)
			if tc.previous != 0 {
				acc.Authentication = &accounts.AccountAuthenticationData{PolicyVersion: tc.previous, SchemeID: 1, KeyCommitment: make([]byte, 64)}
			}
			before, err := acc.Marshal()
			require.NoError(t, err)
			require.ErrorIs(t, acc.SetAccountAuthentication(tc.version, tc.scheme, make([]byte, tc.length)), accounts.ErrInvalidAccountAuthentication)
			after, err := acc.Marshal()
			require.NoError(t, err)
			require.Equal(t, before, after)
		})
	}
}
