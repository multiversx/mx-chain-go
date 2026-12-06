package state

import (
	"bytes"
	"errors"
	"math"

	"github.com/multiversx/mx-chain-core-go/core/check"
	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
)

var ErrCannotRemoveAuthenticatedAccount = errors.New("cannot remove an account with configured authentication")
var ErrInvalidAccountAuthenticationChange = errors.New("invalid account authentication state change")

type AccountAuthenticationHandler interface {
	GetAccountAuthentication() (policyVersion uint64, schemeID uint32, commitment []byte)
	SetAccountAuthentication(policyVersion uint64, schemeID uint32, commitment []byte) error
}

func GetAccountAuthentication(account vmcommon.AccountHandler) (uint64, uint32, []byte) {
	if check.IfNil(account) {
		return 0, 0, nil
	}
	if handler, ok := account.(AccountAuthenticationHandler); ok {
		return handler.GetAccountAuthentication()
	}
	return 0, 0, nil
}

func validateAccountAuthenticationChange(oldAccount, newAccount vmcommon.AccountHandler) error {
	oldVersion, oldScheme, oldCommitment := GetAccountAuthentication(oldAccount)
	newVersion, newScheme, newCommitment := GetAccountAuthentication(newAccount)
	if !IsValidAccountAuthentication(oldVersion, oldScheme, oldCommitment) || !IsValidAccountAuthentication(newVersion, newScheme, newCommitment) {
		return ErrInvalidAccountAuthenticationChange
	}
	sameKey := oldScheme == newScheme && bytes.Equal(oldCommitment, newCommitment)
	if oldVersion == newVersion && sameKey {
		return nil
	}
	if oldVersion == math.MaxUint64 || newVersion != oldVersion+1 || newVersion == 0 || sameKey {
		return ErrInvalidAccountAuthenticationChange
	}
	return nil
}

func IsValidAccountAuthentication(version uint64, scheme uint32, commitment []byte) bool {
	if version == 0 {
		return scheme == 0 && len(commitment) == 0
	}
	return scheme != 0 && len(commitment) == cryptoCommon.AccountKeyCommitmentSize
}
