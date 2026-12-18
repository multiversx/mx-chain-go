package interceptors

import (
	"errors"

	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-go/p2p"
	"github.com/multiversx/mx-chain-go/process"
)

type recoverableTransaction interface {
	process.InterceptedData
	CheckValidityForRecovery() error
}

type transactionRecoveryData struct {
	recoverableTransaction
}

func (d transactionRecoveryData) CheckValidity() error {
	return d.CheckValidityForRecovery()
}

type transactionPolicyVerifier struct {
	verifier        process.InterceptedDataVerifier
	validator       process.TxValidator
	requested       process.WhiteListHandler
	crossShardTopic bool
}

func NewTransactionPolicyVerifier(verifier process.InterceptedDataVerifier, validator process.TxValidator, requested process.WhiteListHandler, crossShardTopic bool) (*transactionPolicyVerifier, error) {
	if check.IfNil(verifier) {
		return nil, process.ErrNilInterceptedDataVerifier
	}
	if check.IfNil(validator) {
		return nil, process.ErrNilTxValidator
	}
	if check.IfNil(requested) {
		return nil, process.ErrNilWhiteListHandler
	}
	return &transactionPolicyVerifier{verifier: verifier, validator: validator, requested: requested, crossShardTopic: crossShardTopic}, nil
}

func (v *transactionPolicyVerifier) Verify(data process.InterceptedData, topic string, method p2p.BroadcastMethod) error {
	requestedDirect := method == p2p.Direct && v.requested.IsWhiteListed(data)
	executionData := method == p2p.Broadcast && v.crossShardTopic
	if requestedDirect || executionData {
		tx, ok := data.(recoverableTransaction)
		if !ok {
			return process.ErrWrongTypeAssertion
		}
		return v.verifier.Verify(transactionRecoveryData{tx}, topic, method)
	}
	tx, ok := data.(interface {
		process.InterceptedTransactionHandler
		CheckIntegrity() error
	})
	if !ok {
		return process.ErrWrongTypeAssertion
	}
	if err := tx.CheckIntegrity(); err != nil {
		logInterceptedDataCheckValidityErr(data, err)
		return process.ErrInvalidInterceptedData
	}
	if err := v.validator.CheckTxPolicy(tx); err != nil {
		return errors.Join(p2p.ErrMessageShouldBeIgnored, err)
	}
	return v.verifier.Verify(data, topic, method)
}

func (v *transactionPolicyVerifier) MarkVerified(data process.InterceptedData, method p2p.BroadcastMethod) {
	v.verifier.MarkVerified(data, method)
}

func (v *transactionPolicyVerifier) IsInterfaceNil() bool { return v == nil }
