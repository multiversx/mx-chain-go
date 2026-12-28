//go:build accountcryptotest

package transaction_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/sha256"
	"errors"
	"math/big"
	"strconv"
	"testing"

	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-go/common"
	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	portable "github.com/multiversx/mx-chain-go/common/crypto/mldsa"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/factory"
	cryptoFactory "github.com/multiversx/mx-chain-go/factory/crypto"
	"github.com/multiversx/mx-chain-go/integrationTests"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/accountAuthentication"
	"github.com/multiversx/mx-chain-go/process/economics"
	"github.com/multiversx/mx-chain-go/process/mock"
	txproc "github.com/multiversx/mx-chain-go/process/transaction"
	"github.com/multiversx/mx-chain-go/process/transactionEvaluator"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/chainParameters"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	"github.com/multiversx/mx-chain-go/testscommon/epochNotifier"
	"github.com/multiversx/mx-chain-go/txcache"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	datafield "github.com/multiversx/mx-chain-vm-common-go/parsers/dataField"
	"github.com/stretchr/testify/require"
)

// Two additional test-only IDs exercise consecutive transitions without enabling network schemes.
const (
	secpProfile                                 = "account-secp256k1-test-v1"
	secondScheme cryptoCommon.SignatureSchemeID = 101
	thirdScheme  cryptoCommon.SignatureSchemeID = 102
)

func newTransitionRegistry(t testing.TB) cryptoCommon.AccountSignatureRegistry {
	t.Helper()
	return transitionRegistryWithFirst(t, secpProfile)
}

func transitionRegistryWithFirst(t testing.TB, first string) cryptoCommon.AccountSignatureRegistry {
	t.Helper()
	const second, third = "test-second", "test-third"
	entries := []config.AccountSchemeTransition{
		{Scheme: first, RegistrationEpoch: 10, EnforcementEpoch: 20},
		{Scheme: second, RegistrationEpoch: 20, EnforcementEpoch: 30},
		{Scheme: third, RegistrationEpoch: 30, EnforcementEpoch: 40},
	}
	registry, err := cryptoFactory.NewAccountSignatureRegistryForTests(entries, func(name string) (cryptoCommon.SignatureSchemeID, cryptoCommon.AccountSignatureVerifier, error) {
		switch name {
		case second:
			return secondScheme, testEdVerifier{}, nil
		case third:
			return thirdScheme, testEdVerifier{}, nil
		default:
			return 0, nil, cryptoFactory.ErrUnsupportedAccountSignatureScheme
		}
	})
	require.NoError(t, err)
	return registry
}

type testEdVerifier struct{}

func (testEdVerifier) Verify(key, msg, sig []byte) error {
	if len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, msg, sig) {
		return cryptoCommon.ErrInvalidAccountSignature
	}
	return nil
}

type transitionSigner struct {
	id     cryptoCommon.SignatureSchemeID
	public []byte
	sign   func([]byte) []byte
}

func (s transitionSigner) payment(t *testing.T, update *transaction.Transaction, fees process.EconomicsDataHandler) *transaction.Transaction {
	t.Helper()
	tx := &transaction.Transaction{
		Nonce: update.Nonce + 1, SndAddr: update.SndAddr, RcvAddr: update.SndAddr, Value: big.NewInt(1),
		ChainID: update.ChainID, Version: update.Version, GasPrice: update.GasPrice,
		Authentication: &transaction.AccountAuthentication{
			FormatVersion: 1, Operation: transaction.AccountOperationNormal, SchemeID: uint32(s.id), PublicKey: s.public,
		},
	}
	tx.GasLimit = fees.ComputeGasLimit(tx)
	message, _, err := tx.AccountAuthenticationSigningData()
	require.NoError(t, err)
	tx.Signature = s.sign(message)
	return tx
}

func signTransition(t *testing.T, tx *transaction.Transaction, current, next transitionSigner) {
	t.Helper()
	approval, possession, err := tx.AccountAuthenticationSigningData()
	require.NoError(t, err)
	tx.Signature = current.sign(approval)
	tx.Authentication.PossessionSignature = next.sign(possession)
}

func TestAccountKeyUpdateThreeTransitionsAndFees(t *testing.T) {
	t.Run("secp256k1", func(t *testing.T) {
		key := secp.PrivKeyFromBytes([]byte{1})
		first := transitionSigner{cryptoCommon.AccountSecp256k1TestScheme, key.PubKey().SerializeCompressed(), func(msg []byte) []byte { return signRegistrationSecp(key, msg) }}
		testTransitionsAndFees(t, secpProfile, first, 90_000)
	})
	t.Run("MLDSA44", func(t *testing.T) {
		key, err := mldsa.GenerateKey(mldsa.MLDSA44())
		require.NoError(t, err)
		var signer portable.Signer = portable.MLDSA44Signer{}
		first := transitionSigner{cryptoCommon.AccountMLDSA44TestScheme, key.PublicKey().Bytes(), func(msg []byte) []byte {
			signature, signErr := signer.Sign(key.Bytes(), msg)
			require.NoError(t, signErr)
			return signature
		}}
		testTransitionsAndFees(t, "account-mldsa44-test-v1", first, 1_200_000)
	})
}

func testTransitionsAndFees(t *testing.T, profile string, first transitionSigner, surcharge uint64) {
	_, _, adb := integrationTests.GenerateAddressJournalAccountAccountsDB()
	t.Cleanup(func() { require.NoError(t, adb.Close()) })
	legacyKey := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{7}, 32))
	address := []byte(legacyKey.Public().(ed25519.PublicKey))
	account, err := adb.LoadAccount(address)
	require.NoError(t, err)
	initialBalance := big.NewInt(1_000_000_000_000_000_000)
	require.NoError(t, account.(state.UserAccountHandler).AddToBalance(initialBalance))
	require.NoError(t, adb.SaveAccount(account))
	_, err = adb.Commit()
	require.NoError(t, err)
	epoch := uint32(10)
	args := createArgsForTxProcessor()
	args.Accounts = adb
	args.PubkeyConv = integrationTests.TestAddressPubkeyConverter
	flags := &enableEpochsHandlerMock.EnableEpochsHandlerStub{
		GetCurrentEpochCalled: func() uint32 { return epoch },
		IsFlagEnabledCalled:   func(flag core.EnableEpochFlag) bool { return flag == common.PenalizedTooMuchGasFlag },
		IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, at uint32) bool {
			return (flag == common.AccountKeyRegistrationFlag && at >= 10) || (flag == common.AccountConfiguredKeyEnforceFlag && at >= 20) || flag == common.PenalizedTooMuchGasFlag || flag == common.GasPriceModifierFlag
		},
	}
	args.EnableEpochsHandler = flags
	args.AccountAuthenticationEpoch = flags.GetCurrentEpoch
	args.AccountAuthorizer, err = accountAuthentication.NewAuthorizer(transitionRegistryWithFirst(t, profile), flags, args.GuardianChecker, []byte("T"))
	require.NoError(t, err)
	feesConfig, err := common.LoadEconomicsConfig("../../cmd/node/config/economics.toml")
	require.NoError(t, err)
	for i := range feesConfig.FeeSettings.GasLimitSettings {
		feesConfig.FeeSettings.GasLimitSettings[i].AccountSignatureSurcharges = []config.AccountSignatureSurcharge{
			{SchemeID: uint32(cryptoCommon.AccountEd25519ApprovalScheme), ExtraGas: "50000"},
			{SchemeID: uint32(first.id), ExtraGas: strconv.FormatUint(surcharge, 10)},
			{SchemeID: uint32(secondScheme), ExtraGas: "80000"},
			{SchemeID: uint32(thirdScheme), ExtraGas: "70000"},
		}
	}
	fees, err := economics.NewEconomicsData(economics.ArgsNewEconomicsData{
		Economics: feesConfig, ChainParamsHandler: &chainParameters.ChainParametersHolderMock{},
		EpochNotifier: &epochNotifier.EpochNotifierStub{}, EnableEpochsHandler: flags,
		TxVersionChecker: args.TxVersionChecker, PubkeyConverter: args.PubkeyConv, ShardCoordinator: args.ShardCoordinator,
	})
	require.NoError(t, err)
	args.EconomicsFee = fees
	totalCharged := new(big.Int)
	args.TxFeeHandler = &mock.FeeAccumulatorStub{ProcessTransactionFeeCalled: func(cost, _ *big.Int, _ []byte) { totalCharged.Add(totalCharged, cost) }}
	processor, err := txproc.NewTxProcessor(args)
	require.NoError(t, err)
	chain := &testscommon.ChainHandlerMock{}
	simulationDB := &simulationAccountSource{AccountsAdapter: adb}
	simulationArgs := args
	simulationArgs.Accounts = simulationDB
	evaluator := accountUpdateEvaluator(t, simulationArgs, fees, chain)
	second := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{2}, 32))
	third := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{3}, 32))
	edSigner := func(id cryptoCommon.SignatureSchemeID, key ed25519.PrivateKey) transitionSigner {
		return transitionSigner{id, key.Public().(ed25519.PublicKey), func(msg []byte) []byte { return ed25519.Sign(key, msg) }}
	}
	signers := []transitionSigner{
		edSigner(cryptoCommon.AccountEd25519ApprovalScheme, legacyKey),
		first,
		edSigner(secondScheme, second), edSigner(thirdScheme, third),
	}
	for step, at := range []uint32{10, 20, 30} {
		epoch = at
		current, next := signers[step], signers[step+1]
		tx := &transaction.Transaction{
			Nonce: uint64(step), SndAddr: address, RcvAddr: address, Value: big.NewInt(0), ChainID: []byte("T"),
			Version: transaction.AccountAuthenticationTransactionVersion, GasPrice: 1_000_000_000,
			Authentication: &transaction.AccountAuthentication{
				FormatVersion: 1, Operation: transaction.AccountOperationUpdate,
				SchemeID: uint32(current.id), PublicKey: current.public,
				RequestedSchemeID: uint32(next.id), RequestedPublicKey: next.public,
			},
		}
		tx.GasLimit = fees.ComputeGasLimit(tx)
		require.Equal(t, []uint64{100_000 + surcharge, 130_000 + surcharge, 200_000}[step], tx.GasLimit)
		signTransition(t, tx, current, next)
		var payment, nextPayment *transaction.Transaction
		if step > 0 {
			_, err = args.AccountAuthorizer.Authorize(tx, account.(state.UserAccountHandler), at)
			require.ErrorIs(t, err, accountAuthentication.ErrConfiguredKeyRequired)
			payment = current.payment(t, tx, fees)
			nextPayment = next.payment(t, tx, fees)
		}
		checkUpdateSimulation(t, evaluator, chain, simulationDB, tx, at)
		before, rootErr := adb.RootHash()
		require.NoError(t, rootErr)
		beforeFees := new(big.Int).Set(totalCharged)
		tx.Authentication.PossessionSignature[0] ^= 1
		_, err = processor.ProcessTransaction(tx)
		require.Error(t, err)
		after, rootErr := adb.RootHash()
		require.NoError(t, rootErr)
		require.Equal(t, before, after)
		require.Equal(t, beforeFees, totalCharged)
		tx.Authentication.PossessionSignature[0] ^= 1
		code, processErr := processor.ProcessTransaction(tx)
		require.NoError(t, processErr)
		require.Equal(t, vmcommon.Ok, code)
		loaded, loadErr := adb.LoadAccount(address)
		require.NoError(t, loadErr)
		keys, keyErr := state.GetAccountAuthentication(loaded)
		require.NoError(t, keyErr)
		require.Equal(t, uint32(next.id), keys.Latest.SchemeID)
		if step > 0 {
			require.Equal(t, uint32(current.id), keys.Previous.SchemeID)
		}
		require.Equal(t, uint64(step+1), loaded.GetNonce())
		expected, commitmentErr := transaction.AccountKeyCommitment(tx.ChainID, address, tx.Authentication.RequestedSchemeID, tx.Authentication.RequestedPublicKey)
		require.NoError(t, commitmentErr)
		require.Equal(t, expected, keys.Latest.Commitment[:])
		require.Equal(t, new(big.Int).Sub(initialBalance, totalCharged), loaded.(state.UserAccountHandler).GetBalance())
		_, err = processor.ProcessTransaction(tx)
		require.Error(t, err)
		tx.Nonce++
		signTransition(t, tx, current, next)
		_, err = processor.ProcessTransaction(tx)
		require.ErrorIs(t, err, accountAuthentication.ErrInvalidKeyUpdate)
		unchanged, loadErr := adb.LoadAccount(address)
		require.NoError(t, loadErr)
		require.Equal(t, tx.Nonce, unchanged.GetNonce())
		afterKeys, keyErr := state.GetAccountAuthentication(unchanged)
		require.NoError(t, keyErr)
		require.Equal(t, keys, afterKeys)

		if payment != nil {
			epoch = at + 9
			checkPaymentAuthority(t, processor, adb, totalCharged, payment, nextPayment)
			epoch = at + 10
			checkPaymentAuthority(t, processor, adb, totalCharged, nextPayment, payment)
		}
	}
	require.Equal(t, new(big.Int).SetUint64((430_000+2*surcharge)*1_000_000_000), totalCharged)
}

func checkPaymentAuthority(t *testing.T, processor process.TransactionProcessor, adb state.AccountsAdapter, totalCharged *big.Int, active, inactive *transaction.Transaction) {
	t.Helper()
	before, err := adb.RootHash()
	require.NoError(t, err)
	snapshot := adb.JournalLen()
	fees := new(big.Int).Set(totalCharged)

	_, err = processor.ProcessTransaction(inactive)
	require.ErrorIs(t, err, accountAuthentication.ErrConfiguredKeyRequired)
	require.Equal(t, snapshot, adb.JournalLen())
	require.Equal(t, fees, totalCharged)
	rejectedRoot, err := adb.RootHash()
	require.NoError(t, err)
	require.Equal(t, before, rejectedRoot)

	expectedGas := map[uint32]uint64{
		uint32(cryptoCommon.AccountSecp256k1TestScheme): 140_000,
		uint32(cryptoCommon.AccountMLDSA44TestScheme):   1_250_000,
		uint32(secondScheme):                            130_000,
		uint32(thirdScheme):                             120_000,
	}[active.Authentication.SchemeID]
	require.Equal(t, expectedGas, active.GasLimit)
	expectedFee := new(big.Int).SetUint64(expectedGas * active.GasPrice)
	code, err := processor.ProcessTransaction(active)
	require.NoError(t, err)
	require.Equal(t, vmcommon.Ok, code)
	account, err := adb.GetExistingAccount(active.SndAddr)
	require.NoError(t, err)
	require.Equal(t, active.Nonce+1, account.GetNonce())
	require.Equal(t, expectedFee, new(big.Int).Sub(totalCharged, fees))

	// Replay the same nonce on the other side of activation.
	require.NoError(t, adb.RevertToSnapshot(snapshot))
	totalCharged.Set(fees)
	after, err := adb.RootHash()
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func signRegistrationSecp(key *secp.PrivateKey, message []byte) []byte {
	digest := sha256.Sum256(message)
	signature := ecdsa.Sign(key, digest[:])
	r, s := signature.R(), signature.S()
	result := make([]byte, 64)
	r.PutBytesUnchecked(result[:32])
	s.PutBytesUnchecked(result[32:])
	return result
}

func accountUpdateEvaluator(t *testing.T, args txproc.ArgsNewTxProcessor, fees process.EconomicsDataHandler, chain *testscommon.ChainHandlerMock) factory.TransactionEvaluator {
	t.Helper()
	accounts, err := transactionEvaluator.NewSimulationAccountsDB(args.Accounts)
	require.NoError(t, err)
	var epoch uint32
	hook := &testscommon.BlockChainHookStub{
		SetCurrentHeaderCalled: func(header data.HeaderHandler) error { epoch = header.GetEpoch(); return nil },
		CurrentEpochCalled:     func() uint32 { return epoch },
	}
	args.Accounts = accounts
	args.AccountAuthenticationEpoch = hook.CurrentEpoch
	args.EconomicsFee, err = fees.WithAccountAuthenticationEpoch(hook.CurrentEpoch)
	require.NoError(t, err)
	args.TxFeeHandler = &mock.FeeAccumulatorStub{}
	processor, err := txproc.NewTxProcessor(args)
	require.NoError(t, err)
	parser, err := datafield.NewOperationDataFieldParser(&datafield.ArgsOperationDataFieldParser{
		AddressLength: args.PubkeyConv.Len(), Marshalizer: args.Marshalizer, EnableEpochsHandler: args.EnableEpochsHandler,
	})
	require.NoError(t, err)
	simulator, err := transactionEvaluator.NewTransactionSimulator(transactionEvaluator.ArgsTxSimulator{
		TransactionProcessor: processor, IntermediateProcContainer: &mock.IntermProcessorContainerStub{},
		AddressPubKeyConverter: args.PubkeyConv, ShardCoordinator: args.ShardCoordinator,
		VMOutputCacher: txcache.NewDisabledCache(), Marshalizer: args.Marshalizer, Hasher: args.Hasher,
		DataFieldParser: parser, BlockChainHook: hook, SCRProcessor: &testscommon.SCProcessorMock{}, TxLogsProcessor: args.TxLogsProcessor,
	})
	require.NoError(t, err)
	evaluator, err := transactionEvaluator.NewAPITransactionEvaluator(transactionEvaluator.ArgsApiTransactionEvaluator{
		AccountAuthorizer: args.AccountAuthorizer, TxTypeHandler: args.TxTypeHandler, FeeHandler: args.EconomicsFee,
		TxSimulator: simulator, Accounts: accounts, ShardCoordinator: args.ShardCoordinator,
		EnableEpochsHandler: args.EnableEpochsHandler, BlockChain: chain, BlockChainHook: hook,
	})
	require.NoError(t, err)
	return evaluator
}

type simulationAccountSource struct {
	state.AccountsAdapter
	loadErr error
}

func (db *simulationAccountSource) LoadAccount(address []byte) (vmcommon.AccountHandler, error) {
	if db.loadErr != nil {
		return nil, db.loadErr
	}
	return db.AccountsAdapter.LoadAccount(address)
}

func checkUpdateSimulation(t *testing.T, evaluator factory.TransactionEvaluator, chain *testscommon.ChainHandlerMock, db *simulationAccountSource, tx *transaction.Transaction, epoch uint32) {
	t.Helper()
	before, err := db.GetExistingAccount(tx.SndAddr)
	require.NoError(t, err)
	balance := new(big.Int).Set(before.(state.UserAccountHandler).GetBalance())
	nonce := before.GetNonce()
	beforeKeys, keyErr := state.GetAccountAuthentication(before)
	require.NoError(t, keyErr)
	root, err := db.RootHash()
	require.NoError(t, err)
	signed, err := tx.Marshal()
	require.NoError(t, err)
	checkUnchanged := func() {
		t.Helper()
		actual, err := db.GetExistingAccount(tx.SndAddr)
		require.NoError(t, err)
		require.Equal(t, nonce, actual.GetNonce())
		require.Equal(t, balance, actual.(state.UserAccountHandler).GetBalance())
		actualKeys, keyErr := state.GetAccountAuthentication(actual)
		require.NoError(t, keyErr)
		require.Equal(t, beforeKeys, actualKeys)
		after, err := db.RootHash()
		require.NoError(t, err)
		require.Equal(t, root, after)
		wire, err := tx.Marshal()
		require.NoError(t, err)
		require.Equal(t, signed, wire)
	}

	rejectedEpoch := epoch + 10
	require.NoError(t, chain.SetCurrentBlockHeaderAndRootHash(&block.Header{Epoch: rejectedEpoch}, nil))
	quote, err := evaluator.ComputeTransactionGasLimit(tx)
	require.ErrorIs(t, err, accountAuthentication.ErrConfiguredKeyRequired)
	require.Nil(t, quote)
	checkUnchanged()
	result, err := evaluator.SimulateTransactionExecution(tx)
	require.NoError(t, err)
	require.Equal(t, transaction.TxStatusFail, result.Status)
	checkUnchanged()

	require.NoError(t, chain.SetCurrentBlockHeaderAndRootHash(&block.Header{Epoch: epoch}, nil))
	db.loadErr = errors.New("simulation account read failed")
	result, err = evaluator.SimulateTransactionExecution(tx)
	require.ErrorIs(t, err, db.loadErr)
	require.Nil(t, result)
	db.loadErr = nil
	checkUnchanged()
	quote, err = evaluator.ComputeTransactionGasLimit(tx)
	require.NoError(t, err)
	require.Equal(t, tx.GasLimit, quote.GasUnits)
	checkUnchanged()
	for range 2 {
		result, err = evaluator.SimulateTransactionExecution(tx)
		require.NoError(t, err)
		require.Equal(t, transaction.TxStatusSuccess, result.Status, result.FailReason)
		checkUnchanged()
	}
}
