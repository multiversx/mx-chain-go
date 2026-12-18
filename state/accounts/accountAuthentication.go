package accounts

import (
	"bytes"
	"errors"

	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/state"
)

var ErrInvalidAccountAuthentication = errors.New("invalid account authentication record")

var _ state.AccountAuthenticationHandler = (*userAccount)(nil)

func (a *userAccount) GetAccountAuthentication() (state.AccountAuthentication, error) {
	var keys state.AccountAuthentication
	record := a.Authentication
	if record == nil {
		return keys, nil
	}
	if !readAccountKey(record.Latest, &keys.Latest) {
		return state.AccountAuthentication{}, ErrInvalidAccountAuthentication
	}
	if record.Previous != nil && (!readAccountKey(record.Previous, &keys.Previous) || keys.Previous.SchemeID == keys.Latest.SchemeID) {
		return state.AccountAuthentication{}, ErrInvalidAccountAuthentication
	}
	return keys, nil
}

func readAccountKey(key *AccountKeyCommitment, out *state.AccountKey) bool {
	if key == nil || key.SchemeID == 0 || len(key.KeyCommitment) != len(out.Commitment) {
		return false
	}
	out.SchemeID = key.SchemeID
	copy(out.Commitment[:], key.KeyCommitment)
	return true
}

func (a *userAccount) SetAccountAuthentication(scheme uint32, commitment []byte) error {
	keys, err := a.GetAccountAuthentication()
	if err != nil || scheme == 0 || keys.HasScheme(scheme) || len(commitment) != cryptoCommon.AccountKeyCommitmentSize {
		return ErrInvalidAccountAuthentication
	}
	next := &AccountAuthenticationData{Latest: &AccountKeyCommitment{SchemeID: scheme, KeyCommitment: bytes.Clone(commitment)}}
	if a.Authentication != nil {
		next.Previous = &AccountKeyCommitment{SchemeID: keys.Latest.SchemeID, KeyCommitment: bytes.Clone(keys.Latest.Commitment[:])}
	}
	a.Authentication = next
	return nil
}
