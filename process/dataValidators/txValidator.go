package dataValidators

import (
	"errors"
	"fmt"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/p2p"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/sharding"
	"github.com/multiversx/mx-chain-go/state"
	logger "github.com/multiversx/mx-chain-logger-go"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
)

var _ process.TxValidator = (*txValidator)(nil)

var log = logger.GetOrCreate("process/dataValidators")

// txValidator represents a tx handler validator that doesn't check the validity of provided txHandler
type txValidator struct {
	accountAuthorizer    process.AccountAuthorizer
	accounts             state.AccountsAdapter
	shardCoordinator     sharding.Coordinator
	whiteListHandler     process.WhiteListHandler
	pubKeyConverter      core.PubkeyConverter
	txVersionChecker     process.TxVersionCheckerHandler
	enableEpochsHandler  common.EnableEpochsHandler
	maxNonceDeltaAllowed int
}

// NewTxValidator creates a new nil tx handler validator instance
func NewTxValidator(
	accounts state.AccountsAdapter,
	shardCoordinator sharding.Coordinator,
	whiteListHandler process.WhiteListHandler,
	pubKeyConverter core.PubkeyConverter,
	txVersionChecker process.TxVersionCheckerHandler,
	enableEpochsHandler common.EnableEpochsHandler,
	maxNonceDeltaAllowed int,
	accountAuthorizer process.AccountAuthorizer,
) (*txValidator, error) {
	if check.IfNil(accounts) {
		return nil, process.ErrNilAccountsAdapter
	}
	if check.IfNil(shardCoordinator) {
		return nil, process.ErrNilShardCoordinator
	}
	if check.IfNil(whiteListHandler) {
		return nil, process.ErrNilWhiteListHandler
	}
	if check.IfNil(pubKeyConverter) {
		return nil, fmt.Errorf("%w in NewTxValidator", process.ErrNilPubkeyConverter)
	}
	if check.IfNil(txVersionChecker) {
		return nil, process.ErrNilTransactionVersionChecker
	}
	if check.IfNil(enableEpochsHandler) {
		return nil, process.ErrNilEnableEpochsHandler
	}

	if check.IfNil(accountAuthorizer) {
		return nil, process.ErrNilAccountAuthorizer
	}

	return &txValidator{
		accountAuthorizer:    accountAuthorizer,
		accounts:             accounts,
		shardCoordinator:     shardCoordinator,
		whiteListHandler:     whiteListHandler,
		maxNonceDeltaAllowed: maxNonceDeltaAllowed,
		pubKeyConverter:      pubKeyConverter,
		txVersionChecker:     txVersionChecker,
		enableEpochsHandler:  enableEpochsHandler,
	}, nil
}

// CheckTxValidity will filter transactions that needs to be added in pools
func (txv *txValidator) CheckTxValidity(interceptedTx process.InterceptedTransactionHandler) error {
	epoch := txv.enableEpochsHandler.GetCurrentEpoch()
	tx, checkAuthority := txv.accountPolicyRequired(interceptedTx, epoch)
	interceptedData, ok := interceptedTx.(process.InterceptedData)
	whitelisted := ok && txv.whiteListHandler.IsWhiteListed(interceptedData)
	if whitelisted && !checkAuthority {
		return nil
	}

	if txv.isSenderInDifferentShard(interceptedTx) {
		return nil
	}

	accountHandler, err := txv.getAccountForValidation(interceptedTx)
	if err != nil {
		return err
	}

	if checkAuthority {
		if err = txv.checkAccountAuthority(tx, accountHandler, epoch); err != nil {
			return err
		}
	}
	if whitelisted {
		return nil
	}

	return txv.checkAccount(interceptedTx, accountHandler)
}

// CheckTxValidityForReceived permits recovery only for locally requested direct data.
func (txv *txValidator) CheckTxValidityForReceived(tx process.InterceptedTransactionHandler, method p2p.BroadcastMethod) error {
	if method == p2p.Direct {
		if data, ok := tx.(process.InterceptedData); ok && txv.whiteListHandler.IsWhiteListed(data) {
			return nil
		}
	}
	typedTx, ok := tx.Transaction().(*transaction.Transaction)
	if ok && typedTx != nil && typedTx.Authentication != nil && !txv.isSenderInDifferentShard(tx) {
		// Recovery verification does not establish current fee eligibility.
		checkedTx, ok := tx.(interface{ CheckIntegrity() error })
		if !ok {
			return process.ErrWrongTypeAssertion
		}
		if err := checkedTx.CheckIntegrity(); err != nil {
			return err
		}
	}
	return txv.CheckTxValidity(tx)
}

func (txv *txValidator) accountPolicyRequired(interceptedTx process.InterceptedTransactionHandler, epoch uint32) (*transaction.Transaction, bool) {
	tx, ok := interceptedTx.Transaction().(*transaction.Transaction)
	return tx, ok && process.IsAccountPolicyRequired(tx, txv.enableEpochsHandler, epoch)
}

// CheckTxPolicy screens source authority without checking nonce, balance or signatures.
func (txv *txValidator) CheckTxPolicy(interceptedTx process.InterceptedTransactionHandler) error {
	epoch := txv.enableEpochsHandler.GetCurrentEpoch()
	tx, required := txv.accountPolicyRequired(interceptedTx, epoch)
	if !required || txv.isSenderInDifferentShard(interceptedTx) {
		return nil
	}
	requiresAccount, err := txv.accountAuthorizer.CheckPolicy(tx, epoch)
	if err != nil || !requiresAccount {
		return err
	}
	account, err := txv.getAccountForValidation(interceptedTx)
	if err != nil {
		return err
	}
	return txv.checkAccountAuthority(tx, account, epoch)
}

func (txv *txValidator) checkAccountAuthority(tx *transaction.Transaction, handler vmcommon.AccountHandler, epoch uint32) error {
	account, ok := handler.(state.UserAccountHandler)
	if !ok && !check.IfNil(handler) {
		return process.ErrWrongTypeAssertion
	}
	_, err := txv.accountAuthorizer.CheckAuthority(tx, account, epoch)
	return err
}

func (txv *txValidator) getAccountForValidation(interceptedTx process.InterceptedTransactionHandler) (vmcommon.AccountHandler, error) {
	// for relayed v3, we allow sender accounts that do not exist
	// only if the transaction is not guarded
	isRelayedV3 := common.IsRelayedTxV3(interceptedTx.Transaction())
	hasValue := hasTxValue(interceptedTx)
	isGuardedTx := txv.isGuardedTxAfterSupernova(interceptedTx.Transaction())
	shouldAllowMissingSenderAccount := isRelayedV3 && !hasValue && !isGuardedTx
	accountHandler, err := txv.getSenderAccount(interceptedTx)
	if err != nil && !shouldAllowMissingSenderAccount {
		return nil, err
	}

	return accountHandler, nil
}

func (txv *txValidator) isGuardedTxAfterSupernova(tx data.TransactionHandler) bool {
	if !txv.enableEpochsHandler.IsFlagEnabled(common.SupernovaFlag) {
		return false
	}

	txPtr, ok := tx.(*transaction.Transaction)
	if !ok {
		return false
	}

	return txv.txVersionChecker.IsGuardedTransaction(txPtr)
}

func hasTxValue(interceptedTx process.InterceptedTransactionHandler) bool {
	txValue := interceptedTx.Transaction().GetValue()
	if check.IfNilReflect(txValue) {
		return false
	}

	return txValue.Sign() > 0
}

func (txv *txValidator) checkAccount(
	interceptedTx process.InterceptedTransactionHandler,
	accountHandler vmcommon.AccountHandler,
) error {
	err := txv.checkNonce(interceptedTx, accountHandler)
	if err != nil {
		return err
	}

	feePayerAccount, err := txv.getFeePayerAccount(interceptedTx, accountHandler)
	if err != nil {
		return err
	}

	if common.IsRelayedTxV3(interceptedTx.Transaction()) && feePayerAccount.IsGuarded() {
		return process.ErrGuardedRelayerNotAllowed
	}

	return txv.checkBalance(interceptedTx, feePayerAccount)
}

func (txv *txValidator) getFeePayerAccount(
	interceptedTx process.InterceptedTransactionHandler,
	accountHandler vmcommon.AccountHandler,
) (state.UserAccountHandler, error) {
	payerAddress := interceptedTx.SenderAddress()
	payerAccount := accountHandler

	tx := interceptedTx.Transaction()
	if common.IsRelayedTxV3(tx) {
		relayedTx := tx.(data.RelayedTransactionHandler)
		payerAddress = relayedTx.GetRelayerAddr()
		relayerAccount, err := txv.accounts.GetExistingAccount(payerAddress)
		if err != nil {
			return nil, fmt.Errorf("%w for address %s and shard %d, err: %s",
				process.ErrAccountNotFound,
				txv.pubKeyConverter.SilentEncode(payerAddress, log),
				txv.shardCoordinator.SelfId(),
				err.Error(),
			)
		}
		payerAccount = relayerAccount
	}
	account, ok := payerAccount.(state.UserAccountHandler)
	if !ok {
		return nil, fmt.Errorf("%w, account is not of type *state.Account, address: %s",
			process.ErrWrongTypeAssertion,
			txv.pubKeyConverter.SilentEncode(payerAddress, log),
		)
	}
	return account, nil
}

func (txv *txValidator) checkBalance(interceptedTx process.InterceptedTransactionHandler, account state.UserAccountHandler) error {
	accountBalance := account.GetBalance()
	txFee := interceptedTx.Fee()
	if accountBalance.Cmp(txFee) < 0 {
		return fmt.Errorf("%w, for address: %s, wanted %v, have %v",
			process.ErrInsufficientFunds,
			txv.pubKeyConverter.SilentEncode(account.AddressBytes(), log),
			txFee,
			accountBalance,
		)
	}

	return nil
}

func (txv *txValidator) checkNonce(interceptedTx process.InterceptedTransactionHandler, accountHandler vmcommon.AccountHandler) error {
	accountNonce := uint64(0)
	if !check.IfNil(accountHandler) {
		accountNonce = accountHandler.GetNonce()
	}

	txNonce := interceptedTx.Nonce()
	lowerNonceInTx := txNonce < accountNonce
	veryHighNonceInTx := txNonce > accountNonce+uint64(txv.maxNonceDeltaAllowed)
	if lowerNonceInTx || veryHighNonceInTx {
		return fmt.Errorf("%w lowerNonceInTx: %v, veryHighNonceInTx: %v",
			process.ErrWrongTransaction,
			lowerNonceInTx,
			veryHighNonceInTx,
		)
	}
	return nil
}

func (txv *txValidator) isSenderInDifferentShard(interceptedTx process.InterceptedTransactionHandler) bool {
	shardID := txv.shardCoordinator.SelfId()
	txShardID := interceptedTx.SenderShardId()
	return shardID != txShardID
}

func (txv *txValidator) getSenderAccount(interceptedTx process.InterceptedTransactionHandler) (vmcommon.AccountHandler, error) {
	senderAddress := interceptedTx.SenderAddress()
	accountHandler, err := txv.accounts.GetExistingAccount(senderAddress)
	if err != nil {
		if tx, ok := interceptedTx.Transaction().(*transaction.Transaction); ok && tx != nil && tx.Authentication != nil {
			var missing *state.ErrAccountNotFoundAtBlock
			if !errors.Is(err, state.ErrAccNotFound) && !errors.As(err, &missing) {
				return nil, err
			}
			return nil, process.ErrAccountNotFound
		}
		return nil, fmt.Errorf("%w for address %s and shard %d, err: %s",
			process.ErrAccountNotFound,
			txv.pubKeyConverter.SilentEncode(senderAddress, log),
			txv.shardCoordinator.SelfId(),
			err.Error(),
		)
	}

	return accountHandler, nil
}

func getTxData(interceptedTx process.InterceptedTransactionHandler) ([]byte, error) {
	tx := interceptedTx.Transaction()
	if tx == nil {
		return nil, process.ErrNilTransaction
	}

	return tx.GetData(), nil
}

// CheckTxWhiteList will check if the cross shard transactions are whitelisted and could be added in pools
func (txv *txValidator) CheckTxWhiteList(data process.InterceptedData) error {
	interceptedTx, ok := data.(process.InterceptedTransactionHandler)
	if !ok {
		return process.ErrWrongTypeAssertion
	}

	isTxCrossShardDestMe := interceptedTx.SenderShardId() != txv.shardCoordinator.SelfId() &&
		interceptedTx.ReceiverShardId() == txv.shardCoordinator.SelfId()
	if !isTxCrossShardDestMe {
		return nil
	}

	if txv.whiteListHandler.IsWhiteListed(data) {
		return nil
	}

	return process.ErrTransactionIsNotWhitelisted
}

// IsInterfaceNil returns true if there is no value under the interface
func (txv *txValidator) IsInterfaceNil() bool {
	return txv == nil
}
