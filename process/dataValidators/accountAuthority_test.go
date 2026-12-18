package dataValidators_test

import (
	"errors"
	"math/big"
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/p2p"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/dataValidators"
	"github.com/multiversx/mx-chain-go/process/mock"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	stateMock "github.com/multiversx/mx-chain-go/testscommon/state"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/stretchr/testify/require"
)

type admissionTransaction struct {
	integrity func() error
	*mock.InterceptedTxHandlerStub
	*testscommon.InterceptedDataStub
}

func (tx *admissionTransaction) CheckIntegrity() error {
	if tx.integrity != nil {
		return tx.integrity()
	}
	return nil
}

func TestTxValidatorAccountAuthorityBeforeWhitelist(t *testing.T) {
	for _, test := range []struct {
		name                                                                   string
		envelope, registration, enforcement, whitelisted, destination, checked bool
	}{
		{name: "legacy before activation"},
		{name: "legacy whitelist before activation", whitelisted: true},
		{name: "new envelope before activation", envelope: true, checked: true},
		{name: "registration phase", registration: true, checked: true},
		{name: "enforcement phase", enforcement: true, checked: true},
		{name: "registration whitelist", registration: true, whitelisted: true, checked: true},
		{name: "enforcement whitelist", enforcement: true, whitelisted: true, checked: true},
		{name: "envelope whitelist", envelope: true, whitelisted: true, checked: true},
		{name: "destination", envelope: true, enforcement: true, destination: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			tx := &transaction.Transaction{Value: big.NewInt(0)}
			if test.envelope {
				tx.Authentication = &transaction.AccountAuthentication{}
			}
			intercepted := &admissionTransaction{
				InterceptedTxHandlerStub: getInterceptedTxHandler(0, 1, 0, []byte("sender"), big.NewInt(0)).(*mock.InterceptedTxHandlerStub),
				InterceptedDataStub:      &testscommon.InterceptedDataStub{},
			}
			intercepted.TransactionCalled = func() data.TransactionHandler { return tx }
			shard := uint32(0)
			if test.destination {
				shard = 1
			}
			flags := &enableEpochsHandlerMock.EnableEpochsHandlerStub{
				GetCurrentEpochCalled: func() uint32 { return 25 },
				IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
					require.Equal(t, uint32(25), epoch)
					return (flag == common.AccountKeyRegistrationFlag && test.registration) ||
						(flag == common.AccountConfiguredKeyEnforceFlag && test.enforcement)
				},
			}
			calls := 0
			sentinel := errors.New("authority rejected")
			authorizer := &testscommon.AccountAuthorizerStub{CheckAuthorityCalled: func(got *transaction.Transaction, account state.UserAccountHandler, epoch uint32) ([]byte, error) {
				calls++
				require.Same(t, tx, got)
				require.NotNil(t, account)
				require.Equal(t, uint32(25), epoch)
				return nil, sentinel
			}}
			accounts := getAccAdapter(0, big.NewInt(100))
			if test.destination || (test.whitelisted && !test.checked) {
				accounts.GetExistingAccountCalled = func([]byte) (vmcommon.AccountHandler, error) {
					t.Fatal("unexpected source state lookup")
					return nil, nil
				}
			}
			validator, err := dataValidators.NewTxValidator(accounts, createMockCoordinator("_", shard),
				&testscommon.WhiteListHandlerStub{IsWhiteListedCalled: func(process.InterceptedData) bool { return test.whitelisted }},
				testscommon.NewPubkeyConverterMock(32), &testscommon.TxVersionCheckerStub{}, flags, 100, authorizer)
			require.NoError(t, err)
			err = validator.CheckTxValidity(intercepted)
			if test.checked {
				require.ErrorIs(t, err, sentinel)
				require.Equal(t, 1, calls)
			} else {
				require.NoError(t, err)
				require.Zero(t, calls)
			}
		})
	}
}

func TestTxValidatorNilAccountAuthorizer(t *testing.T) {
	validator, err := dataValidators.NewTxValidator(&stateMock.AccountsStub{}, createMockCoordinator("_", 0),
		&testscommon.WhiteListHandlerStub{}, testscommon.NewPubkeyConverterMock(32), &testscommon.TxVersionCheckerStub{},
		&enableEpochsHandlerMock.EnableEpochsHandlerStub{}, 100, nil)
	require.ErrorIs(t, err, process.ErrNilAccountAuthorizer)
	require.Nil(t, validator)
}

func TestTxValidatorAuthenticatedSenderLookup(t *testing.T) {
	t.Parallel()

	tx := &transaction.Transaction{Value: big.NewInt(0), Authentication: &transaction.AccountAuthentication{}}
	intercepted := getInterceptedTxHandler(0, 0, 0, []byte("sender"), big.NewInt(0)).(*mock.InterceptedTxHandlerStub)
	intercepted.TransactionCalled = func() data.TransactionHandler { return tx }
	lookupErr := errors.New("account storage unavailable")
	accounts := &stateMock.AccountsStub{GetExistingAccountCalled: func([]byte) (vmcommon.AccountHandler, error) {
		return nil, lookupErr
	}}
	validator, err := dataValidators.NewTxValidator(accounts, createMockCoordinator("_", 0), &testscommon.WhiteListHandlerStub{},
		testscommon.NewPubkeyConverterMock(32), &testscommon.TxVersionCheckerStub{}, &enableEpochsHandlerMock.EnableEpochsHandlerStub{},
		100, &testscommon.AccountAuthorizerStub{})
	require.NoError(t, err)
	require.ErrorIs(t, validator.CheckTxPolicy(intercepted), lookupErr)
	require.ErrorIs(t, validator.CheckTxValidity(intercepted), lookupErr)
	lookupErr = state.ErrAccNotFound
	require.ErrorIs(t, validator.CheckTxPolicy(intercepted), process.ErrAccountNotFound)
	require.ErrorIs(t, validator.CheckTxValidity(intercepted), process.ErrAccountNotFound)
}

func TestTxValidatorRegistrationPreservesMissingRelayedV3Sender(t *testing.T) {
	flags := &enableEpochsHandlerMock.EnableEpochsHandlerStub{IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
		return flag == common.AccountKeyRegistrationFlag
	}}
	tx := &transaction.Transaction{Value: big.NewInt(0), SndAddr: []byte("sender"), RelayerAddr: []byte("relayer"), RelayerSignature: []byte("signature")}
	intercepted := getInterceptedTxHandler(0, 0, 0, tx.SndAddr, big.NewInt(0)).(*mock.InterceptedTxHandlerStub)
	intercepted.TransactionCalled = func() data.TransactionHandler { return tx }
	accounts := getAccAdapter(0, big.NewInt(100))
	getAccount := accounts.GetExistingAccountCalled
	accounts.GetExistingAccountCalled = func(address []byte) (vmcommon.AccountHandler, error) {
		if string(address) == "sender" {
			return nil, errors.New("missing sender")
		}
		return getAccount(address)
	}
	called := false
	authorizer := &testscommon.AccountAuthorizerStub{CheckAuthorityCalled: func(got *transaction.Transaction, account state.UserAccountHandler, _ uint32) ([]byte, error) {
		called = true
		require.Same(t, tx, got)
		require.Nil(t, account)
		return nil, nil
	}}
	validator, err := dataValidators.NewTxValidator(accounts, createMockCoordinator("_", 0), &testscommon.WhiteListHandlerStub{},
		testscommon.NewPubkeyConverterMock(32), &testscommon.TxVersionCheckerStub{}, flags, 100, authorizer)
	require.NoError(t, err)
	require.NoError(t, validator.CheckTxValidity(intercepted))
	require.True(t, called)
}

func TestTxValidatorAccountAuthoritySuccessAndInvalidAccountType(t *testing.T) {
	intercepted := &admissionTransaction{
		InterceptedTxHandlerStub: getInterceptedTxHandler(0, 0, 0, []byte("sender"), big.NewInt(0)).(*mock.InterceptedTxHandlerStub),
		InterceptedDataStub:      &testscommon.InterceptedDataStub{},
	}
	flags := &enableEpochsHandlerMock.EnableEpochsHandlerStub{IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool {
		return flag == common.AccountKeyRegistrationFlag
	}}
	accounts := getAccAdapter(0, big.NewInt(100))
	validator, err := dataValidators.NewTxValidator(accounts, createMockCoordinator("_", 0),
		&testscommon.WhiteListHandlerStub{IsWhiteListedCalled: func(process.InterceptedData) bool { return true }},
		testscommon.NewPubkeyConverterMock(32), &testscommon.TxVersionCheckerStub{}, flags, 100, &testscommon.AccountAuthorizerStub{})
	require.NoError(t, err)
	require.NoError(t, validator.CheckTxValidity(intercepted))
	accounts.GetExistingAccountCalled = func([]byte) (vmcommon.AccountHandler, error) {
		return &stateMock.PeerAccountHandlerMock{}, nil
	}
	require.ErrorIs(t, validator.CheckTxValidity(intercepted), process.ErrWrongTypeAssertion)
}

func TestTxPolicyRejectsBeforeAccountLookup(t *testing.T) {
	for _, test := range []struct {
		name            string
		requiresAccount bool
		policyErr       error
	}{
		{name: "rejected epoch", policyErr: errors.New("disabled")},
		{name: "legacy without account policy"},
		{name: "account binding required", requiresAccount: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			tx := &transaction.Transaction{Value: big.NewInt(0), Authentication: &transaction.AccountAuthentication{}}
			intercepted := &admissionTransaction{InterceptedTxHandlerStub: getInterceptedTxHandler(0, 1, 0, []byte("sender"), big.NewInt(0)).(*mock.InterceptedTxHandlerStub), InterceptedDataStub: &testscommon.InterceptedDataStub{}}
			intercepted.TransactionCalled = func() data.TransactionHandler { return tx }
			sequence := []string{}
			accounts := getAccAdapter(0, big.NewInt(100))
			getAccount := accounts.GetExistingAccountCalled
			accounts.GetExistingAccountCalled = func(address []byte) (vmcommon.AccountHandler, error) {
				sequence = append(sequence, "account")
				return getAccount(address)
			}
			authorizer := &testscommon.AccountAuthorizerStub{
				CheckPolicyCalled: func(*transaction.Transaction, uint32) (bool, error) {
					sequence = append(sequence, "policy")
					return test.requiresAccount, test.policyErr
				},
				CheckAuthorityCalled: func(*transaction.Transaction, state.UserAccountHandler, uint32) ([]byte, error) {
					sequence = append(sequence, "authority")
					return nil, nil
				},
			}
			validator, err := dataValidators.NewTxValidator(accounts, createMockCoordinator("_", 0), &testscommon.WhiteListHandlerStub{}, testscommon.NewPubkeyConverterMock(32), &testscommon.TxVersionCheckerStub{}, &enableEpochsHandlerMock.EnableEpochsHandlerStub{}, 100, authorizer)
			require.NoError(t, err)
			require.Equal(t, test.policyErr, validator.CheckTxPolicy(intercepted))
			expected := []string{"policy"}
			if test.requiresAccount {
				expected = append(expected, "account", "authority")
			}
			require.Equal(t, expected, sequence)
		})
	}
}

func TestTxRecoveryNeedsRequestedDirectDelivery(t *testing.T) {
	for _, method := range []p2p.BroadcastMethod{p2p.Broadcast, p2p.Direct} {
		for _, requested := range []bool{false, true} {
			tx := &admissionTransaction{InterceptedTxHandlerStub: getInterceptedTxHandler(0, 1, 0, []byte("sender"), big.NewInt(0)).(*mock.InterceptedTxHandlerStub), InterceptedDataStub: &testscommon.InterceptedDataStub{}}
			tx.TransactionCalled = func() data.TransactionHandler {
				return &transaction.Transaction{Value: big.NewInt(0), Authentication: &transaction.AccountAuthentication{}}
			}
			accountReads := 0
			accounts := getAccAdapter(0, big.NewInt(100))
			getAccount := accounts.GetExistingAccountCalled
			accounts.GetExistingAccountCalled = func(address []byte) (vmcommon.AccountHandler, error) { accountReads++; return getAccount(address) }
			reject := errors.New("stale policy")
			authorizer := &testscommon.AccountAuthorizerStub{CheckAuthorityCalled: func(*transaction.Transaction, state.UserAccountHandler, uint32) ([]byte, error) { return nil, reject }}
			whitelist := &testscommon.WhiteListHandlerStub{IsWhiteListedCalled: func(process.InterceptedData) bool { return requested }}
			validator, err := dataValidators.NewTxValidator(accounts, createMockCoordinator("_", 0), whitelist, testscommon.NewPubkeyConverterMock(32), &testscommon.TxVersionCheckerStub{}, &enableEpochsHandlerMock.EnableEpochsHandlerStub{}, 100, authorizer)
			require.NoError(t, err)
			err = validator.CheckTxValidityForReceived(tx, method)
			if requested && method == p2p.Direct {
				require.NoError(t, err)
				require.Zero(t, accountReads)
			} else {
				require.ErrorIs(t, err, reject)
				require.Equal(t, 1, accountReads)
			}
			require.ErrorIs(t, validator.CheckTxValidity(tx), reject)
		}
	}
}

func TestReceivedAccountFeesBeforeSourcePoolAdmission(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		destination, legacy, requested bool
		method                         p2p.BroadcastMethod
		check                          bool
	}{
		{name: "fresh source", method: p2p.Broadcast, check: true},
		{name: "requested gossip", requested: true, method: p2p.Broadcast, check: true},
		{name: "unsolicited direct", method: p2p.Direct, check: true},
		{name: "requested direct", requested: true, method: p2p.Direct},
		{name: "destination", destination: true, method: p2p.Broadcast},
		{name: "legacy", legacy: true, method: p2p.Broadcast},
	} {
		t.Run(tc.name, func(t *testing.T) {
			feeErr := errors.New("current fees rejected")
			calls := 0
			intercepted := &admissionTransaction{
				InterceptedTxHandlerStub: getInterceptedTxHandler(0, 0, 0, []byte("sender"), big.NewInt(0)).(*mock.InterceptedTxHandlerStub),
				InterceptedDataStub:      &testscommon.InterceptedDataStub{},
				integrity:                func() error { calls++; return feeErr },
			}
			tx := &transaction.Transaction{Value: big.NewInt(0)}
			if !tc.legacy {
				tx.Authentication = &transaction.AccountAuthentication{}
			}
			intercepted.TransactionCalled = func() data.TransactionHandler { return tx }
			shard := uint32(0)
			if tc.destination {
				shard = 1
			}
			accounts := getAccAdapter(0, big.NewInt(100))
			if tc.check {
				accounts.GetExistingAccountCalled = func([]byte) (vmcommon.AccountHandler, error) {
					t.Fatal("fee rejection must precede account reads")
					return nil, nil
				}
			}
			validator, err := dataValidators.NewTxValidator(accounts, createMockCoordinator("_", shard),
				&testscommon.WhiteListHandlerStub{IsWhiteListedCalled: func(process.InterceptedData) bool { return tc.requested }},
				testscommon.NewPubkeyConverterMock(32), &testscommon.TxVersionCheckerStub{},
				&enableEpochsHandlerMock.EnableEpochsHandlerStub{}, 100, &testscommon.AccountAuthorizerStub{})
			require.NoError(t, err)
			err = validator.CheckTxValidityForReceived(intercepted, tc.method)
			if tc.check {
				require.ErrorIs(t, err, feeErr)
				require.Equal(t, 1, calls)
				require.ErrorIs(t, validator.CheckTxValidityForReceived(intercepted.InterceptedTxHandlerStub, tc.method), process.ErrWrongTypeAssertion)
			} else {
				require.NoError(t, err)
				require.Zero(t, calls)
			}
		})
	}
}
