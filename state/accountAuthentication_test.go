package state

import (
	"bytes"
	"math"
	"testing"

	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/stretchr/testify/require"
)

type authenticationTestAccount struct {
	vmcommon.AccountHandler
	version    uint64
	scheme     uint32
	commitment []byte
}

type legacyAuthenticationTestAccount struct{ vmcommon.AccountHandler }

func (a *legacyAuthenticationTestAccount) IsInterfaceNil() bool { return a == nil }

func TestAccountAuthenticationLegacyHandler(t *testing.T) {
	t.Parallel()
	version, scheme, commitment := GetAccountAuthentication(&legacyAuthenticationTestAccount{})
	require.Zero(t, version)
	require.Zero(t, scheme)
	require.Nil(t, commitment)
}

func (a *authenticationTestAccount) IsInterfaceNil() bool { return a == nil }
func (a *authenticationTestAccount) GetAccountAuthentication() (uint64, uint32, []byte) {
	return a.version, a.scheme, a.commitment
}
func (a *authenticationTestAccount) SetAccountAuthentication(uint64, uint32, []byte) error {
	return ErrInvalidAccountAuthenticationChange
}

func TestAccountAuthenticationPersistenceInvariant(t *testing.T) {
	t.Parallel()
	first := func() *authenticationTestAccount {
		return &authenticationTestAccount{version: 1, scheme: 1, commitment: make([]byte, 64)}
	}
	second := func() *authenticationTestAccount {
		return &authenticationTestAccount{version: 2, scheme: 1, commitment: bytes.Repeat([]byte{1}, 64)}
	}
	for _, tc := range []struct {
		name     string
		old, new *authenticationTestAccount
		valid    bool
	}{
		{"legacy", nil, nil, true}, {"registration", nil, first(), true}, {"unchanged", first(), first(), true},
		{"rotation", first(), second(), true}, {"removed", first(), nil, false}, {"skipped_registration", nil, second(), false},
		{"version_rollback", second(), first(), false},
		{"same_version_new_key", first(), &authenticationTestAccount{version: 1, scheme: 2, commitment: make([]byte, 64)}, false},
		{"no_op_version_bump", first(), &authenticationTestAccount{version: 2, scheme: 1, commitment: make([]byte, 64)}, false},
		{"malformed_new", nil, &authenticationTestAccount{version: 0, scheme: 1, commitment: make([]byte, 64)}, false},
		{"malformed_old", &authenticationTestAccount{version: 1}, first(), false},
		{"zero_scheme", nil, &authenticationTestAccount{version: 1, commitment: make([]byte, 64)}, false},
		{"short_commitment", nil, &authenticationTestAccount{version: 1, scheme: 1, commitment: make([]byte, 63)}, false},
		{"overflow", &authenticationTestAccount{version: math.MaxUint64, scheme: 1, commitment: make([]byte, 64)}, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateAccountAuthenticationChange(tc.old, tc.new)
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, ErrInvalidAccountAuthenticationChange)
			}
		})
	}
}
