package transaction_test

import (
	"bytes"
	"errors"
	"math/big"
	"testing"

	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-go/integrationTests"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/mock"
	txproc "github.com/multiversx/mx-chain-go/process/transaction"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/economicsmocks"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	stateMock "github.com/multiversx/mx-chain-go/testscommon/state"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/stretchr/testify/require"
)

type registrationAccounts struct {
	state.AccountsAdapter
	save   func(vmcommon.AccountHandler) error
	revert func(int) error
}

func (a *registrationAccounts) SaveAccount(account vmcommon.AccountHandler) error {
	return a.save(account)
}

func (a *registrationAccounts) RevertToSnapshot(snapshot int) error {
	if a.revert != nil {
		return a.revert(snapshot)
	}
	return a.AccountsAdapter.RevertToSnapshot(snapshot)
}

func TestSelectionAuthorityBeforeRegistrationAndOnLookupFailure(t *testing.T) {
	t.Parallel()
	args := createArgsForTxProcessor()
	processor, err := txproc.NewTxProcessor(args)
	require.NoError(t, err)
	require.ErrorIs(t, processor.CheckSelectionAuthority(nil, nil, 0), process.ErrNilTransaction)
	tx := &transaction.Transaction{SndAddr: []byte("sender")}
	require.NoError(t, processor.CheckSelectionAuthority(tx, nil, 0))

	lookupErr := errors.New("account read failed")
	accounts, err := state.NewAccountsEphemeralProvider(&stateMock.AccountsStub{
		GetExistingAccountCalled: func(address []byte) (vmcommon.AccountHandler, error) {
			require.Equal(t, tx.SndAddr, address)
			return nil, lookupErr
		},
	})
	require.NoError(t, err)
	tx.Authentication = &transaction.AccountAuthentication{}
	require.ErrorIs(t, processor.CheckSelectionAuthority(tx, accounts, 10), lookupErr)
}

func TestAccountKeyUpdateAtomicPersistence(t *testing.T) {
	for _, failure := range []string{"none", "authorization", "nonce", "first_save", "second_save", "receipt", "rollback", "empty_commitment", "invalid_scheme"} {
		t.Run(failure, func(t *testing.T) {
			address, account, adb := integrationTests.GenerateAddressJournalAccountAccountsDB()
			t.Cleanup(func() { require.NoError(t, adb.Close()) })
			require.NoError(t, account.AddToBalance(big.NewInt(1000)))
			require.NoError(t, adb.SaveAccount(account))
			originalRoot, err := adb.Commit()
			require.NoError(t, err)
			injected := errors.New("injected registration failure")
			rollbackErr := errors.New("injected rollback failure")
			writes := 0
			accounts := &registrationAccounts{AccountsAdapter: adb}
			accounts.save = func(account vmcommon.AccountHandler) error {
				writes++
				if err := adb.SaveAccount(account); err != nil {
					return err
				}
				if (failure == "first_save" && writes == 1) || (failure == "second_save" && writes == 2) || failure == "rollback" {
					return injected
				}
				return nil
			}
			if failure == "rollback" {
				accounts.revert = func(int) error { return rollbackErr }
			}
			args := createArgsForTxProcessor()
			args.Accounts = accounts
			flags := args.EnableEpochsHandler.(*enableEpochsHandlerMock.EnableEpochsHandlerStub)
			flags.GetCurrentEpochCalled = func() uint32 { return 20 }
			args.AccountAuthenticationEpoch = func() uint32 { return 10 }
			commitment := bytes.Repeat([]byte{1}, 64)
			args.AccountAuthorizer = &testscommon.AccountAuthorizerStub{AuthorizeCalled: func(_ *transaction.Transaction, current state.UserAccountHandler, epoch uint32) ([]byte, error) {
				require.Equal(t, uint32(10), epoch)
				require.Zero(t, current.GetNonce())
				require.Equal(t, big.NewInt(1000), current.GetBalance())
				if failure == "authorization" {
					return nil, injected
				}
				if failure == "empty_commitment" {
					return nil, nil
				}
				return commitment, nil
			}}
			fees := args.EconomicsFee.(*economicsmocks.EconomicsHandlerMock)
			fees.ComputeMoveBalanceFeeCalled = func(data.TransactionWithFeeHandler) *big.Int { return big.NewInt(100) }
			fees.ComputeTxFeeCalled = func(data.TransactionWithFeeHandler) *big.Int { return big.NewInt(150) }
			charged := 0
			args.TxFeeHandler = &mock.FeeAccumulatorStub{ProcessTransactionFeeCalled: func(cost, _ *big.Int, _ []byte) {
				charged++
				require.Equal(t, big.NewInt(100), cost)
			}}
			receipts, removed := 0, 0
			args.ReceiptForwarder = &mock.IntermediateTransactionHandlerMock{
				AddIntermediateTransactionsCalled: func([]data.TransactionHandler, []byte) error {
					receipts++
					if failure == "receipt" {
						return injected
					}
					return nil
				},
				RemoveProcessedResultsCalled: func([]byte) [][]byte { removed++; receipts = 0; return nil },
			}
			processor, err := txproc.NewTxProcessor(args)
			require.NoError(t, err)
			tx := &transaction.Transaction{SndAddr: address, RcvAddr: address, Value: big.NewInt(0), GasPrice: 1, GasLimit: 150,
				Authentication: &transaction.AccountAuthentication{Operation: transaction.AccountOperationUpdate, RequestedSchemeID: 2},
			}
			if failure == "nonce" {
				tx.Nonce = 1
			}
			if failure == "invalid_scheme" {
				tx.Authentication.RequestedSchemeID = 0
			}
			code, err := processor.ProcessTransaction(tx)
			if failure == "none" {
				require.NoError(t, err)
				require.Equal(t, vmcommon.Ok, code)
				require.Equal(t, 1, charged)
				require.Equal(t, 1, receipts)
				require.Zero(t, removed)
				loaded, loadErr := adb.LoadAccount(address)
				require.NoError(t, loadErr)
				keys, keyErr := state.GetAccountAuthentication(loaded)
				require.NoError(t, keyErr)
				require.Equal(t, uint32(2), keys.Latest.SchemeID)
				require.Equal(t, commitment, keys.Latest.Commitment[:])
				require.Equal(t, uint64(1), loaded.GetNonce())
				require.Equal(t, big.NewInt(900), loaded.(state.UserAccountHandler).GetBalance())
				return
			}
			require.Equal(t, vmcommon.UserError, code)
			switch failure {
			case "nonce":
				require.ErrorIs(t, err, process.ErrHigherNonceInTransaction)
			case "empty_commitment", "invalid_scheme":
				require.Error(t, err)
			default:
				require.ErrorIs(t, err, injected)
			}
			require.Zero(t, charged)
			require.Zero(t, receipts)
			if failure == "rollback" {
				require.ErrorIs(t, err, rollbackErr)
				return
			}
			root, rootErr := adb.RootHash()
			require.NoError(t, rootErr)
			require.Equal(t, originalRoot, root)
			if failure == "authorization" {
				require.ErrorIs(t, err, process.ErrTransactionNotExecutable)
			}
			if failure == "authorization" || failure == "nonce" {
				require.Zero(t, writes)
			}
		})
	}
}

func TestNewTxProcessorRequiresAccountAuthorizer(t *testing.T) {
	t.Parallel()
	args := createArgsForTxProcessor()
	args.AccountAuthorizer = nil
	processor, err := txproc.NewTxProcessor(args)
	require.ErrorIs(t, err, txproc.ErrNilAccountAuthorizer)
	require.Nil(t, processor)
}

func TestNewTxProcessorRequiresAuthenticationEpoch(t *testing.T) {
	t.Parallel()
	args := createArgsForTxProcessor()
	args.AccountAuthenticationEpoch = nil
	processor, err := txproc.NewTxProcessor(args)
	require.ErrorIs(t, err, process.ErrNilAccountAuthenticationEpoch)
	require.Nil(t, processor)
}
