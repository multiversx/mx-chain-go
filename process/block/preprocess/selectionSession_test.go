package preprocess

import (
	"bytes"
	"fmt"
	"math/big"
	"testing"

	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/testscommon"
	stateMock "github.com/multiversx/mx-chain-go/testscommon/state"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/stretchr/testify/require"
)

func TestNewSelectionSession(t *testing.T) {
	t.Parallel()

	session, err := NewSelectionSession(ArgsSelectionSession{
		AccountsAdapter:         nil,
		TransactionsProcessor:   &testscommon.TxProcessorStub{},
		TxVersionCheckerHandler: &testscommon.TxVersionCheckerStub{},
	})
	require.Nil(t, session)
	require.ErrorIs(t, err, state.ErrNilAccountsAdapter)

	session, err = NewSelectionSession(ArgsSelectionSession{
		AccountsAdapter:         &stateMock.AccountsStub{},
		TransactionsProcessor:   nil,
		TxVersionCheckerHandler: &testscommon.TxVersionCheckerStub{},
	})
	require.Nil(t, session)
	require.ErrorIs(t, err, process.ErrNilTxProcessor)

	session, err = NewSelectionSession(ArgsSelectionSession{
		AccountsAdapter:         &stateMock.AccountsStub{},
		TransactionsProcessor:   &testscommon.TxProcessorStub{},
		TxVersionCheckerHandler: nil,
	})
	require.Nil(t, session)
	require.ErrorIs(t, err, process.ErrNilTransactionVersionChecker)

	session, err = NewSelectionSession(ArgsSelectionSession{
		AccountsAdapter:         &stateMock.AccountsStub{},
		TransactionsProcessor:   &testscommon.TxProcessorStub{},
		TxVersionCheckerHandler: &testscommon.TxVersionCheckerStub{},
	})
	require.NoError(t, err)
	require.NotNil(t, session)
}

func TestSelectionSession_GetAccountNonceAndBalance(t *testing.T) {
	t.Parallel()

	accounts := &stateMock.AccountsStub{}
	processor := &testscommon.TxProcessorStub{}

	accounts.GetExistingAccountCalled = func(address []byte) (vmcommon.AccountHandler, error) {
		if bytes.Equal(address, []byte("alice")) {
			return &stateMock.UserAccountStub{
				Address: []byte("alice"),
				Nonce:   42,
				Balance: big.NewInt(3000000000000000000),
			}, nil
		}

		if bytes.Equal(address, []byte("bob")) {
			return &stateMock.UserAccountStub{
				Address: []byte("bob"),
				Nonce:   7,
				Balance: big.NewInt(1000000000000000000),
			}, nil
		}

		return nil, state.ErrAccNotFound
	}

	session, err := NewSelectionSession(ArgsSelectionSession{
		AccountsAdapter:         accounts,
		TransactionsProcessor:   processor,
		TxVersionCheckerHandler: &testscommon.TxVersionCheckerStub{},
	})
	require.NoError(t, err)
	require.NotNil(t, session)

	nonce, balance, existing, err := session.GetAccountNonceAndBalance([]byte("alice"))
	require.NoError(t, err)
	require.Equal(t, uint64(42), nonce)
	require.Equal(t, "3000000000000000000", balance.String())
	require.True(t, existing)

	nonce, balance, existing, err = session.GetAccountNonceAndBalance([]byte("bob"))
	require.NoError(t, err)
	require.Equal(t, uint64(7), nonce)
	require.Equal(t, "1000000000000000000", balance.String())
	require.True(t, existing)

	nonce, balance, existing, err = session.GetAccountNonceAndBalance([]byte("carol"))
	require.NoError(t, err)
	require.Equal(t, uint64(0), nonce)
	require.Equal(t, "0", balance.String())
	require.False(t, existing)
}

func TestSelectionSession_GetRootHash(t *testing.T) {
	t.Parallel()

	processor := &testscommon.TxProcessorStub{}
	accounts := &stateMock.AccountsStub{}

	accounts.RootHashCalled = func() ([]byte, error) {
		return []byte("rootHash1"), nil
	}

	session, err := NewSelectionSession(ArgsSelectionSession{
		AccountsAdapter:         accounts,
		TransactionsProcessor:   processor,
		TxVersionCheckerHandler: &testscommon.TxVersionCheckerStub{},
	})
	require.NoError(t, err)
	require.NotNil(t, session)

	rootHash, err := session.GetRootHash()
	require.NoError(t, err)
	require.Equal(t, []byte("rootHash1"), rootHash)
}

func TestSelectionSession_IsIncorrectlyGuarded(t *testing.T) {
	t.Parallel()

	accounts := &stateMock.AccountsStub{}
	processor := &testscommon.TxProcessorStub{}

	accounts.GetExistingAccountCalled = func(address []byte) (vmcommon.AccountHandler, error) {
		if bytes.Equal(address, []byte("bob")) {
			// Bad account type (programming error).
			return &stateMock.BaseAccountMock{}, nil
		}

		return &stateMock.UserAccountStub{}, nil
	}

	processor.VerifyGuardianCalled = func(tx *transaction.Transaction, account state.UserAccountHandler) error {
		if tx.Nonce == 43 {
			return process.ErrTransactionNotExecutable
		}
		if tx.Nonce == 44 {
			return fmt.Errorf("arbitrary processing error")
		}

		return nil
	}

	session, err := NewSelectionSession(ArgsSelectionSession{
		AccountsAdapter:         accounts,
		TransactionsProcessor:   processor,
		TxVersionCheckerHandler: &testscommon.TxVersionCheckerStub{},
	})
	require.NoError(t, err)
	require.NotNil(t, session)

	isIncorrectlyGuarded := session.IsIncorrectlyGuarded(&transaction.Transaction{Nonce: 42, SndAddr: []byte("alice")})
	require.False(t, isIncorrectlyGuarded)

	isIncorrectlyGuarded = session.IsIncorrectlyGuarded(&transaction.Transaction{Nonce: 43, SndAddr: []byte("alice")})
	require.True(t, isIncorrectlyGuarded)

	isIncorrectlyGuarded = session.IsIncorrectlyGuarded(&transaction.Transaction{Nonce: 44, SndAddr: []byte("alice")})
	require.False(t, isIncorrectlyGuarded)

	// Bad account type (programming error).
	isIncorrectlyGuarded = session.IsIncorrectlyGuarded(&transaction.Transaction{Nonce: 45, SndAddr: []byte("bob")})
	require.False(t, isIncorrectlyGuarded)
}

func TestSelectionAuthorityDelegatesToProcessor(t *testing.T) {
	t.Parallel()
	tx := &transaction.Transaction{SndAddr: []byte("sender")}
	session, err := NewSelectionSession(ArgsSelectionSession{
		AccountsAdapter: &stateMock.AccountsStub{},
		TransactionsProcessor: &testscommon.TxProcessorStub{
			CheckSelectionAuthorityCalled: func(candidate *transaction.Transaction, accounts *state.AccountsEphemeralProvider, epoch uint32) error {
				require.Same(t, tx, candidate)
				require.NotNil(t, accounts)
				require.Equal(t, uint32(10), epoch)
				return process.ErrWrongTypeAssertion
			},
		},
		TxVersionCheckerHandler: &testscommon.TxVersionCheckerStub{},
	})
	require.NoError(t, err)
	require.False(t, session.IsAuthorizedForSelection(nil, 10))
	require.False(t, session.IsAuthorizedForSelection(tx, 10))
}
