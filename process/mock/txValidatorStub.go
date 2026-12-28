package mock

import (
	"github.com/multiversx/mx-chain-go/p2p"
	"github.com/multiversx/mx-chain-go/process"
)

// TxValidatorStub -
type TxValidatorStub struct {
	CheckTxPolicyCalled              func(process.InterceptedTransactionHandler) error
	CheckTxValidityForReceivedCalled func(process.InterceptedTransactionHandler, p2p.BroadcastMethod) error
	CheckTxValidityCalled            func(interceptedTx process.InterceptedTransactionHandler) error
	CheckTxWhiteListCalled           func(data process.InterceptedData) error
	RejectedTxsCalled                func() uint64
}

// CheckTxValidity -
func (t *TxValidatorStub) CheckTxValidity(interceptedTx process.InterceptedTransactionHandler) error {
	return t.CheckTxValidityCalled(interceptedTx)
}

// CheckTxWhiteList -
func (t *TxValidatorStub) CheckTxWhiteList(data process.InterceptedData) error {
	if t.CheckTxWhiteListCalled != nil {
		return t.CheckTxWhiteListCalled(data)
	}

	return nil
}

// IsInterfaceNil returns true if there is no value under the interface
func (t *TxValidatorStub) IsInterfaceNil() bool {
	return t == nil
}

func (t *TxValidatorStub) CheckTxPolicy(tx process.InterceptedTransactionHandler) error {
	if t.CheckTxPolicyCalled != nil {
		return t.CheckTxPolicyCalled(tx)
	}
	return nil
}
func (t *TxValidatorStub) CheckTxValidityForReceived(tx process.InterceptedTransactionHandler, method p2p.BroadcastMethod) error {
	if t.CheckTxValidityForReceivedCalled != nil {
		return t.CheckTxValidityForReceivedCalled(tx, method)
	}
	return t.CheckTxValidity(tx)
}
