package testscommon

import (
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-go/state"
)

type AccountAuthorizerStub struct {
	CheckPolicyCalled      func(*transaction.Transaction, uint32) (bool, error)
	CheckAuthorityCalled   func(*transaction.Transaction, state.UserAccountHandler, uint32) ([]byte, error)
	VerifySignaturesCalled func(*transaction.Transaction) error
	AuthorizeCalled        func(*transaction.Transaction, state.UserAccountHandler, uint32) ([]byte, error)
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

func (a *AccountAuthorizerStub) CheckAuthority(tx *transaction.Transaction, account state.UserAccountHandler, epoch uint32) ([]byte, error) {
	if a.CheckAuthorityCalled != nil {
		return a.CheckAuthorityCalled(tx, account, epoch)
	}
	return a.Authorize(tx, account, epoch)
}

func (a *AccountAuthorizerStub) VerifySignatures(tx *transaction.Transaction) error {
	if a.VerifySignaturesCalled != nil {
		return a.VerifySignaturesCalled(tx)
	}
	return transaction.ErrInvalidAccountAuthentication
}

func (a *AccountAuthorizerStub) CheckPolicy(tx *transaction.Transaction, epoch uint32) (bool, error) {
	if a.CheckPolicyCalled != nil {
		return a.CheckPolicyCalled(tx, epoch)
	}
	return true, nil
}
