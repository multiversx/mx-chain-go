package testscommon

import (
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-go/state"
)

type AccountAuthorizerStub struct {
	AuthorizeCalled func(*transaction.Transaction, state.UserAccountHandler, uint32) ([]byte, error)
}

func (a *AccountAuthorizerStub) Authorize(tx *transaction.Transaction, account state.UserAccountHandler, epoch uint32) ([]byte, error) {
	if a.AuthorizeCalled != nil {
		return a.AuthorizeCalled(tx, account, epoch)
	}
	if tx == nil || tx.Authentication != nil {
		return nil, transaction.ErrInvalidAccountAuthentication
	}
	return nil, nil
}

func (a *AccountAuthorizerStub) IsInterfaceNil() bool { return a == nil }
