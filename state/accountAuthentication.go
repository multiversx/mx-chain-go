package state

import (
	"errors"

	"github.com/multiversx/mx-chain-core-go/core/check"
	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
)

var ErrCannotRemoveAuthenticatedAccount = errors.New("cannot remove an account with configured authentication")
var ErrInvalidAccountAuthenticationChange = errors.New("invalid account authentication state change")

type AccountKey struct {
	SchemeID   uint32
	Commitment [cryptoCommon.AccountKeyCommitmentSize]byte
}

// Registration order is stable. The source epoch determines which key can sign.
type AccountAuthentication struct {
	Latest   AccountKey
	Previous AccountKey
}

func (a AccountAuthentication) HasScheme(scheme uint32) bool {
	return scheme != 0 && (a.Latest.SchemeID == scheme || a.Previous.SchemeID == scheme)
}

type AccountAuthenticationHandler interface {
	GetAccountAuthentication() (AccountAuthentication, error)
	SetAccountAuthentication(schemeID uint32, commitment []byte) error
}

func GetAccountAuthentication(account vmcommon.AccountHandler) (AccountAuthentication, error) {
	if !check.IfNil(account) {
		if handler, ok := account.(AccountAuthenticationHandler); ok {
			return handler.GetAccountAuthentication()
		}
	}
	return AccountAuthentication{}, nil
}

func validateAccountAuthenticationChange(oldAccount, newAccount vmcommon.AccountHandler) error {
	oldKeys, oldErr := GetAccountAuthentication(oldAccount)
	newKeys, newErr := GetAccountAuthentication(newAccount)
	if oldErr != nil || newErr != nil {
		return ErrInvalidAccountAuthenticationChange
	}
	if oldKeys == newKeys {
		return nil
	}
	if newKeys.Latest.SchemeID == 0 || oldKeys.HasScheme(newKeys.Latest.SchemeID) || newKeys.Previous != oldKeys.Latest {
		return ErrInvalidAccountAuthenticationChange
	}
	return nil
}
