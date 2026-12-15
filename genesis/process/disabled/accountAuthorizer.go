package disabled

import (
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-go/state"
)

// AccountAuthorizer accepts only the legacy internal transactions used to construct genesis.
type AccountAuthorizer struct{}

func (a *AccountAuthorizer) Authorize(tx *transaction.Transaction, _ state.UserAccountHandler, epoch uint32) ([]byte, error) {
	_, err := a.CheckPolicy(tx, epoch)
	return nil, err
}

func (a *AccountAuthorizer) IsInterfaceNil() bool { return a == nil }

func (a *AccountAuthorizer) CheckAuthority(tx *transaction.Transaction, account state.UserAccountHandler, epoch uint32) ([]byte, error) {
	return a.Authorize(tx, account, epoch)
}

func (a *AccountAuthorizer) VerifySignatures(_ *transaction.Transaction) error {
	return transaction.ErrInvalidAccountAuthentication
}

func (a *AccountAuthorizer) CheckPolicy(tx *transaction.Transaction, _ uint32) (bool, error) {
	if tx == nil || tx.Authentication != nil {
		return false, transaction.ErrInvalidAccountAuthentication
	}
	return false, nil
}
