package state

import (
	"testing"

	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/stretchr/testify/require"
)

type legacyAuthenticationTestAccount struct{ vmcommon.AccountHandler }

func (a *legacyAuthenticationTestAccount) IsInterfaceNil() bool { return a == nil }

func TestAccountAuthenticationLegacyHandler(t *testing.T) {
	t.Parallel()
	keys, err := GetAccountAuthentication(&legacyAuthenticationTestAccount{})
	require.NoError(t, err)
	require.Zero(t, keys)
}

type authenticationTestAccount struct {
	vmcommon.AccountHandler
	keys    AccountAuthentication
	readErr error
}

func (a *authenticationTestAccount) IsInterfaceNil() bool { return a == nil }
func (a *authenticationTestAccount) GetAccountAuthentication() (AccountAuthentication, error) {
	return a.keys, a.readErr
}
func (a *authenticationTestAccount) SetAccountAuthentication(uint32, []byte) error {
	return ErrInvalidAccountAuthenticationChange
}

func TestAccountAuthenticationPersistenceInvariant(t *testing.T) {
	t.Parallel()
	a, b, c := AccountKey{SchemeID: 1}, AccountKey{SchemeID: 2}, AccountKey{SchemeID: 3}
	changed := a
	changed.Commitment[0] = 1
	pair := func(previous, latest AccountKey) *authenticationTestAccount {
		return &authenticationTestAccount{keys: AccountAuthentication{Previous: previous, Latest: latest}}
	}
	unreadable := &authenticationTestAccount{readErr: ErrInvalidAccountAuthenticationChange}
	first := pair(AccountKey{}, a)
	second := pair(a, b)
	for _, tc := range []struct {
		name     string
		old, new *authenticationTestAccount
		valid    bool
	}{
		{"empty", nil, nil, true}, {"registration", nil, first, true}, {"unchanged", second, second, true},
		{"second", first, second, true}, {"third", second, pair(b, c), true},
		{"invalid_previous", unreadable, first, false}, {"invalid_next", first, unreadable, false},
		{"removed", first, nil, false}, {"skip", nil, second, false}, {"overwrite", first, pair(AccountKey{}, changed), false},
		{"modified_previous", first, pair(changed, b), false}, {"wrong_slot", second, pair(a, c), false},
		{"repeated", second, pair(b, a), false}, {"duplicate", first, pair(a, changed), false},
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
