package transaction

import (
	"errors"
	"math/big"

	"github.com/multiversx/mx-chain-core-go/data/transaction"
	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/state"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
)

var ErrNilAccountAuthorizer = errors.New("nil account authorizer")

func (txProc *txProcessor) processAccountKeyUpdate(tx *transaction.Transaction, sender state.UserAccountHandler, txHash, commitment []byte) (code vmcommon.ReturnCode, err error) {
	handler, ok := sender.(state.AccountAuthenticationHandler)
	if !ok || len(commitment) != cryptoCommon.AccountKeyCommitmentSize {
		return vmcommon.UserError, state.ErrInvalidAccountAuthenticationChange
	}
	snapshot := txProc.accounts.JournalLen()
	defer func() {
		if err == nil {
			return
		}
		txProc.receiptForwarder.RemoveProcessedResults(txHash)
		err = errors.Join(err, txProc.accounts.RevertToSnapshot(snapshot))
	}()
	if err = handler.SetAccountAuthentication(tx.Authentication.PolicyVersion+1, tx.Authentication.RequestedSchemeID, commitment); err != nil {
		return vmcommon.UserError, err
	}
	fee, total, err := txProc.processTxFee(tx, sender, sender, process.MoveBalance, false)
	if err != nil {
		return vmcommon.UserError, err
	}
	sender.IncreaseNonce(1)
	if err = txProc.accounts.SaveAccount(sender); err != nil {
		return vmcommon.UserError, err
	}
	if err = txProc.createReceiptWithReturnedGas(txHash, tx, sender, fee, total, process.MoveBalance, false); err != nil {
		return vmcommon.UserError, err
	}
	txProc.txFeeHandler.ProcessTransactionFee(fee, big.NewInt(0), txHash)
	return vmcommon.Ok, nil
}
