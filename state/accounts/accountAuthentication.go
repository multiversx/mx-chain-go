package accounts

import (
	"bytes"
	"errors"
	"math"

	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/state"
)

var ErrInvalidAccountAuthentication = errors.New("invalid account authentication record")

var _ state.AccountAuthenticationHandler = (*userAccount)(nil)

func (a *userAccount) GetAccountAuthentication() (uint64, uint32, []byte) {
	if a.Authentication == nil {
		return 0, 0, nil
	}
	return a.Authentication.PolicyVersion, a.Authentication.SchemeID, bytes.Clone(a.Authentication.KeyCommitment)
}

func (a *userAccount) SetAccountAuthentication(version uint64, scheme uint32, commitment []byte) error {
	previous := uint64(0)
	if a.Authentication != nil {
		previous = a.Authentication.PolicyVersion
	}
	if previous == math.MaxUint64 || version != previous+1 || scheme == 0 || len(commitment) != cryptoCommon.AccountKeyCommitmentSize {
		return ErrInvalidAccountAuthentication
	}
	a.Authentication = &AccountAuthenticationData{PolicyVersion: version, SchemeID: scheme, KeyCommitment: bytes.Clone(commitment)}
	return nil
}
