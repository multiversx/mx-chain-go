package disabled

import (
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-go/state"
)

// AccountAuthorizer accepts only the legacy internal transactions used to construct genesis.
type AccountAuthorizer struct{}

func (a *AccountAuthorizer) Authorize(tx *transaction.Transaction, _ state.UserAccountHandler, _ uint32) ([]byte, error) {
	if tx == nil || tx.Authentication != nil {
		return nil, transaction.ErrInvalidAccountAuthentication
	}
	return nil, nil
}

func (a *AccountAuthorizer) IsInterfaceNil() bool { return a == nil }
