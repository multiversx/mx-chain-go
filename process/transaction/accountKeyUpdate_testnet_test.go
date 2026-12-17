//go:build accountcryptotest

package transaction_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"errors"
	"math/big"
	"testing"

	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-go/common"
	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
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

func TestAccountKeyUpdateRealSignaturesFeesAndReplacement(t *testing.T) {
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
	registry, err := cryptoFactory.NewAccountSignatureRegistry(config.EnableEpochs{
		AccountKeyRegistrationEnableEpoch: 10, AccountConfiguredKeyEnforceEpoch: 20,
		AccountSignatureSchemesByEpoch: []config.AccountSignatureSchemesConfig{{EnableEpoch: 0}, {EnableEpoch: 10, Schemes: []string{"account-secp256k1-test-v1"}}, {EnableEpoch: 30}},
	})
	require.NoError(t, err)
	args.AccountAuthorizer, err = accountAuthentication.NewAuthorizer(registry, flags, args.GuardianChecker, []byte("T"))
	require.NoError(t, err)
	feesConfig, err := common.LoadEconomicsConfig("../../cmd/node/config/economics.toml")
	require.NoError(t, err)
	for i := range feesConfig.FeeSettings.GasLimitSettings {
		feesConfig.FeeSettings.GasLimitSettings[i].AccountSignatureSurcharges = []config.AccountSignatureSurcharge{
			{SchemeID: uint32(cryptoCommon.AccountEd25519ApprovalScheme), ExtraGas: "50000"},
			{SchemeID: uint32(cryptoCommon.AccountSecp256k1TestScheme), ExtraGas: "90000"},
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
	keys := []*secp.PrivateKey{secp.PrivKeyFromBytes([]byte{1}), secp.PrivKeyFromBytes([]byte{2}), secp.PrivKeyFromBytes([]byte{3})}
	for step, at := range []uint32{10, 19, 20} {
		epoch = at
		tx := &transaction.Transaction{
			Nonce: uint64(step), SndAddr: address, RcvAddr: address, Value: big.NewInt(0), ChainID: []byte("T"),
			Version: transaction.AccountAuthenticationTransactionVersion, GasPrice: 1_000_000_000,
			Authentication: &transaction.AccountAuthentication{
				FormatVersion: 1, PolicyVersion: uint64(step), Operation: transaction.AccountOperationUpdate,
				SchemeID: uint32(cryptoCommon.AccountEd25519ApprovalScheme), PublicKey: address,
				RequestedSchemeID: uint32(cryptoCommon.AccountSecp256k1TestScheme), RequestedPublicKey: keys[step].PubKey().SerializeCompressed(),
			},
		}
		if epoch >= 20 {
			tx.Authentication.SchemeID = uint32(cryptoCommon.AccountSecp256k1TestScheme)
			tx.Authentication.PublicKey = keys[step-1].PubKey().SerializeCompressed()
		}
		tx.GasLimit = fees.ComputeGasLimit(tx)
		if step < 2 {
			require.Equal(t, uint64(190000), tx.GasLimit)
		} else {
			require.Equal(t, uint64(230000), tx.GasLimit)
		}
		approval, possession, signingErr := tx.AccountAuthenticationSigningData()
		require.NoError(t, signingErr)
		if epoch < 20 {
			tx.Signature = ed25519.Sign(legacyKey, approval)
		} else {
			tx.Signature = signRegistrationSecp(keys[step-1], approval)
		}
		tx.Authentication.PossessionSignature = signRegistrationSecp(keys[step], possession)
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
		version, _, commitment := state.GetAccountAuthentication(loaded)
		require.Equal(t, uint64(step+1), version)
		require.Equal(t, uint64(step+1), loaded.GetNonce())
		expected, commitmentErr := transaction.AccountKeyCommitment(tx.ChainID, address, tx.Authentication.RequestedSchemeID, tx.Authentication.RequestedPublicKey)
		require.NoError(t, commitmentErr)
		require.Equal(t, expected, commitment)
		require.Equal(t, new(big.Int).Sub(initialBalance, totalCharged), loaded.(state.UserAccountHandler).GetBalance())
		_, err = processor.ProcessTransaction(tx)
		require.Error(t, err)
	}
	require.Equal(t, big.NewInt(610_000_000_000_000), totalCharged)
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
	version, scheme, commitment := state.GetAccountAuthentication(before)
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
		v, s, c := state.GetAccountAuthentication(actual)
		require.Equal(t, version, v)
		require.Equal(t, scheme, s)
		require.Equal(t, commitment, c)
		after, err := db.RootHash()
		require.NoError(t, err)
		require.Equal(t, root, after)
		wire, err := tx.Marshal()
		require.NoError(t, err)
		require.Equal(t, signed, wire)
	}

	rejectedEpoch := uint32(20)
	if epoch >= 20 {
		rejectedEpoch = 30
	}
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
