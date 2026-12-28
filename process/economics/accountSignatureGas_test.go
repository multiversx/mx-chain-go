package economics_test

import (
	"math"
	"math/big"
	"strconv"
	"sync"
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-go/common"
	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/common/enablers"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/economics"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const approvalScheme uint32 = 0xffff0001
const configuredScheme uint32 = 0xffff0002

func accountGasArgs() economics.ArgsNewEconomicsData {
	args := createArgsForEconomicsDataRealFees()
	args.Economics.FeeSettings.GasLimitSettings[0].AccountSignatureSurcharges = []config.AccountSignatureSurcharge{
		{SchemeID: approvalScheme, ExtraGas: "50000"},
		{SchemeID: configuredScheme, ExtraGas: "90000"},
	}
	args.EnableEpochsHandler = &enableEpochsHandlerMock.EnableEpochsHandlerStub{
		GetCurrentEpochCalled: func() uint32 { return 10 },
		IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
			return flag == common.GasPriceModifierFlag || (flag == common.AccountKeyRegistrationFlag && epoch >= 10)
		},
	}
	return args
}

func accountGasTransaction() *transaction.Transaction {
	return &transaction.Transaction{
		Value: big.NewInt(0), GasPrice: 1_000_000_000, GasLimit: 140000,
		Authentication: &transaction.AccountAuthentication{SchemeID: configuredScheme, Operation: transaction.AccountOperationNormal},
	}
}

func TestAccountSignatureGasTestnetSchedule(t *testing.T) {
	t.Parallel()
	epochs, err := common.LoadEpochConfig("../../cmd/node/config/enableEpochs.toml")
	require.NoError(t, err)
	args := createArgsForEconomicsDataRealFees()
	args.Economics, err = common.LoadEconomicsConfig("../../cmd/node/config/economics.toml")
	require.NoError(t, err)
	args.EnableEpochsHandler, err = enablers.NewEnableEpochsHandler(epochs.EnableEpochs, args.EpochNotifier)
	require.NoError(t, err)
	fees, err := economics.NewEconomicsData(args)
	require.NoError(t, err)

	const ml = uint32(cryptoCommon.AccountMLDSA44TestScheme)
	tx := accountGasTransaction()
	tx.Authentication = nil
	require.Equal(t, uint64(50_000), fees.ComputeGasLimitInEpoch(tx, 5))
	tx.Authentication = &transaction.AccountAuthentication{
		Operation: transaction.AccountOperationUpdate, SchemeID: approvalScheme, RequestedSchemeID: ml,
	}
	require.Equal(t, uint64(math.MaxUint64), fees.ComputeGasLimitInEpoch(tx, 2))
	require.Equal(t, uint64(1_300_000), fees.ComputeGasLimitInEpoch(tx, 3))
	require.Equal(t, uint64(1_300_000), fees.ComputeGasLimitInEpoch(tx, 5))
	tx.Authentication = &transaction.AccountAuthentication{Operation: transaction.AccountOperationNormal, SchemeID: ml}
	require.Equal(t, uint64(1_250_000), fees.ComputeGasLimitInEpoch(tx, 6))
	require.NoError(t, fees.CheckAccountSignatureGas(ml, 3, math.MaxUint32))
}

func TestAccountSignatureGasNormalUpdateAndEpochSelection(t *testing.T) {
	t.Parallel()
	args := accountGasArgs()
	later := args.Economics.FeeSettings.GasLimitSettings[0]
	later.EnableEpoch = 20
	later.AccountSignatureSurcharges = []config.AccountSignatureSurcharge{{SchemeID: configuredScheme, ExtraGas: "110000"}, {SchemeID: approvalScheme, ExtraGas: "60000"}}
	args.Economics.FeeSettings.GasLimitSettings = append([]config.GasLimitSetting{later}, args.Economics.FeeSettings.GasLimitSettings...)
	ed, err := economics.NewEconomicsData(args)
	require.NoError(t, err)
	args.Economics.FeeSettings.GasLimitSettings[0].AccountSignatureSurcharges[0].ExtraGas = "1"
	args.Economics.FeeSettings.GasLimitSettings[1].AccountSignatureSurcharges[0].SchemeID = 1
	tx := accountGasTransaction()
	for _, tc := range []struct {
		epoch    uint32
		expected uint64
	}{{10, 140000}, {19, 140000}, {20, 160000}, {21, 160000}, {10, 140000}, {math.MaxUint32, 160000}} {
		require.Equal(t, tc.expected, ed.ComputeGasLimitInEpoch(tx, tc.epoch))
	}
	require.Equal(t, uint64(math.MaxUint64), ed.ComputeGasLimitInEpoch(tx, 9))
	require.ErrorIs(t, ed.CheckValidityTxValuesInEpoch(tx, 9), economics.ErrAccountSignatureGasUnavailable)
	tx.Data = []byte("abc")
	require.Equal(t, uint64(144500), ed.ComputeGasLimit(tx))
	tx.Authentication.PublicKey = make([]byte, 33)
	tx.Signature = make([]byte, 64)
	require.Equal(t, uint64(144500), ed.ComputeGasLimit(tx))
	tx.Data = nil
	tx.Authentication.Operation = transaction.AccountOperationUpdate
	tx.Authentication.SchemeID = approvalScheme
	tx.Authentication.RequestedSchemeID = configuredScheme
	require.Equal(t, uint64(190000), ed.ComputeGasLimit(tx))
	tx.Authentication.SchemeID = configuredScheme
	require.Equal(t, uint64(230000), ed.ComputeGasLimit(tx))
	tx.Authentication = nil
	require.Equal(t, uint64(50000), ed.ComputeGasLimitInEpoch(tx, 9))
	require.Equal(t, uint64(50000), ed.ComputeGasLimit(tx))
}

func TestAccountSignatureGasFeedsFeesRefundsAndAPIValidation(t *testing.T) {
	t.Parallel()
	ed, err := economics.NewEconomicsData(accountGasArgs())
	require.NoError(t, err)
	api, err := economics.NewAPIEconomicsData(ed)
	require.NoError(t, err)
	tx := accountGasTransaction()
	tx.GasLimit--
	require.ErrorIs(t, api.CheckValidityTxValues(tx), process.ErrInsufficientGasLimitInTx)
	tx.GasLimit++
	require.NoError(t, api.CheckValidityTxValues(tx))
	expectedFee := new(big.Int).Mul(big.NewInt(140000), big.NewInt(int64(tx.GasPrice)))
	require.Equal(t, expectedFee, ed.ComputeMoveBalanceFee(tx))
	require.Equal(t, expectedFee, ed.ComputeTxFee(tx))
	tx.GasLimit += 10000
	move, execution := ed.SplitTxGasInCategories(tx)
	require.Equal(t, uint64(140000), move)
	require.Equal(t, uint64(10000), execution)
	refund := ed.ComputeFeeForProcessing(tx, 10000)
	used, fee := ed.ComputeGasUsedAndFeeBasedOnRefundValue(tx, refund)
	require.Equal(t, uint64(140000), used)
	require.Equal(t, expectedFee, fee)
}

func TestAccountSignatureGasFailsClosed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		change   func(*economics.ArgsNewEconomicsData, *transaction.Transaction)
		expected error
	}{
		{"missing_prices", func(a *economics.ArgsNewEconomicsData, _ *transaction.Transaction) {
			a.Economics.FeeSettings.GasLimitSettings[0].AccountSignatureSurcharges = nil
		}, economics.ErrAccountSignatureGasUnavailable},
		{"unknown_scheme", func(_ *economics.ArgsNewEconomicsData, tx *transaction.Transaction) { tx.Authentication.SchemeID = 42 }, economics.ErrAccountSignatureGasUnavailable},
		{"missing_possession_price", func(_ *economics.ArgsNewEconomicsData, tx *transaction.Transaction) {
			tx.Authentication.Operation = transaction.AccountOperationUpdate
			tx.Authentication.RequestedSchemeID = 42
		}, economics.ErrAccountSignatureGasUnavailable},
		{"unknown_operation", func(_ *economics.ArgsNewEconomicsData, tx *transaction.Transaction) { tx.Authentication.Operation = 99 }, transaction.ErrInvalidAccountAuthentication},
		{"data_overflow", func(a *economics.ArgsNewEconomicsData, tx *transaction.Transaction) {
			a.Economics.FeeSettings.GasPerDataByte = strconv.FormatUint(math.MaxUint64, 10)
			tx.Data = []byte{1}
		}, economics.ErrAccountSignatureGasOverflow},
		{"surcharge_overflow", func(a *economics.ArgsNewEconomicsData, tx *transaction.Transaction) {
			a.Economics.FeeSettings.GasPerDataByte = strconv.FormatUint(math.MaxUint64-50000, 10)
			tx.Data = []byte{1}
		}, economics.ErrAccountSignatureGasOverflow},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args, tx := accountGasArgs(), accountGasTransaction()
			tc.change(&args, tx)
			ed, err := economics.NewEconomicsData(args)
			require.NoError(t, err)
			require.Equal(t, uint64(math.MaxUint64), ed.ComputeGasLimit(tx))
			tx.GasLimit = math.MaxUint64
			require.ErrorIs(t, ed.CheckValidityTxValues(tx), tc.expected)
		})
	}
}

func TestAccountSignatureGasRejectsMalformedConfiguration(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		change func(*config.FeeSettings)
		reason string
	}{
		{"zero_scheme", func(f *config.FeeSettings) { f.GasLimitSettings[0].AccountSignatureSurcharges[0].SchemeID = 0 }, "scheme ID must be nonzero"},
		{"zero_gas", func(f *config.FeeSettings) { f.GasLimitSettings[0].AccountSignatureSurcharges[0].ExtraGas = "0" }, "surcharge must be nonzero"},
		{"invalid_gas", func(f *config.FeeSettings) { f.GasLimitSettings[0].AccountSignatureSurcharges[0].ExtraGas = "bad" }, "surcharge must be an unsigned 64-bit integer"},
		{"overflow_gas", func(f *config.FeeSettings) {
			f.GasLimitSettings[0].AccountSignatureSurcharges[0].ExtraGas = "18446744073709551616"
		}, "surcharge must be an unsigned 64-bit integer"},
		{"update_exceeds_limit", func(f *config.FeeSettings) {
			f.GasLimitSettings[0].AccountSignatureSurcharges[0].ExtraGas = "750000000"
		}, "surcharge exceeds the key-update gas budget"},
		{"duplicate_scheme", func(f *config.FeeSettings) {
			f.GasLimitSettings[0].AccountSignatureSurcharges[1].SchemeID = approvalScheme
		}, "duplicate surcharge for scheme"},
		{"too_many_schemes", func(f *config.FeeSettings) {
			f.GasLimitSettings[0].AccountSignatureSurcharges = make([]config.AccountSignatureSurcharge, config.MaxAccountSchemeTransitions+2)
		}, "at most 33 signature surcharges are allowed"},
		{"no_baseline", func(f *config.FeeSettings) { f.GasLimitSettings[0].EnableEpoch = 1 }, "missing epoch-zero gas baseline"},
		{"duplicate_epoch", func(f *config.FeeSettings) { f.GasLimitSettings = append(f.GasLimitSettings, f.GasLimitSettings[0]) }, "duplicate gas schedule epoch 0"},
		{"too_many_epochs", func(f *config.FeeSettings) {
			first := f.GasLimitSettings[0]
			f.GasLimitSettings = make([]config.GasLimitSetting, config.MaxAccountSignatureSchedules+1)
			f.GasLimitSettings[0] = first
		}, "at most 1024 gas schedule entries are allowed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := accountGasArgs()
			tc.change(&args.Economics.FeeSettings)
			ed, err := economics.NewEconomicsData(args)
			require.ErrorIs(t, err, economics.ErrInvalidAccountSignatureGasConfig)
			require.ErrorContains(t, err, tc.reason)
			require.Nil(t, ed)
		})
	}
}

func TestAccountSignatureGasChecksEntireActivationInterval(t *testing.T) {
	t.Parallel()
	args := accountGasArgs()
	withoutApproval := args.Economics.FeeSettings.GasLimitSettings[0]
	withoutApproval.EnableEpoch = 20
	withoutApproval.AccountSignatureSurcharges = []config.AccountSignatureSurcharge{{SchemeID: configuredScheme, ExtraGas: "90000"}}
	withoutConfigured := withoutApproval
	withoutConfigured.EnableEpoch = 30
	withoutConfigured.AccountSignatureSurcharges = nil
	args.Economics.FeeSettings.GasLimitSettings = append(args.Economics.FeeSettings.GasLimitSettings, withoutApproval, withoutConfigured)
	ed, err := economics.NewEconomicsData(args)
	require.NoError(t, err)
	require.NoError(t, ed.CheckAccountSignatureGas(approvalScheme, 10, 19))
	require.ErrorIs(t, ed.CheckAccountSignatureGas(approvalScheme, 10, 20), economics.ErrAccountSignatureGasUnavailable)
	require.ErrorIs(t, ed.CheckAccountSignatureGas(approvalScheme, 20, 21), economics.ErrAccountSignatureGasUnavailable)
	require.NoError(t, ed.CheckAccountSignatureGas(configuredScheme, 10, 29))
	require.ErrorIs(t, ed.CheckAccountSignatureGas(configuredScheme, 10, math.MaxUint32), economics.ErrAccountSignatureGasUnavailable)
	require.ErrorIs(t, ed.CheckAccountSignatureGas(configuredScheme, 20, 10), economics.ErrAccountSignatureGasUnavailable)
	require.ErrorIs(t, ed.CheckAccountSignatureGas(0, 0, 0), economics.ErrAccountSignatureGasUnavailable)
}

func TestAccountSignatureGasConcurrentImmutableReads(t *testing.T) {
	t.Parallel()
	ed, err := economics.NewEconomicsData(accountGasArgs())
	require.NoError(t, err)
	tx := accountGasTransaction()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 100 {
				assert.Equal(t, uint64(140000), ed.ComputeGasLimitInEpoch(tx, 10))
				assert.NoError(t, ed.CheckAccountSignatureGas(configuredScheme, 10, math.MaxUint32))
			}
		})
	}
	wg.Wait()
}

func TestAccountSignatureGasRejectsRepricingWithinInterval(t *testing.T) {
	t.Parallel()
	for _, price := range []string{"80000", "110000"} {
		args := accountGasArgs()
		changed := args.Economics.FeeSettings.GasLimitSettings[0]
		changed.EnableEpoch = 30
		changed.AccountSignatureSurcharges = []config.AccountSignatureSurcharge{{SchemeID: configuredScheme, ExtraGas: price}}
		args.Economics.FeeSettings.GasLimitSettings = append(args.Economics.FeeSettings.GasLimitSettings, changed)
		fees, err := economics.NewEconomicsData(args)
		require.NoError(t, err)
		require.NoError(t, fees.CheckAccountSignatureGas(configuredScheme, 10, 29))
		require.ErrorIs(t, fees.CheckAccountSignatureGas(configuredScheme, 10, 30), economics.ErrAccountSignatureGasChanged)
		require.ErrorIs(t, fees.CheckAccountSignatureGas(configuredScheme, 10, math.MaxUint32), economics.ErrAccountSignatureGasChanged)
		require.NoError(t, fees.CheckAccountSignatureGas(configuredScheme, 30, math.MaxUint32))
	}
}

func TestRecoveryAndPoolFeeBounds(t *testing.T) {
	t.Parallel()
	args := accountGasArgs()
	args.Economics.FeeSettings.GasLimitSettings[0].MaxGasLimitPerTx = "1000000"
	fees, err := economics.NewEconomicsData(args)
	require.NoError(t, err)
	tx := accountGasTransaction()
	require.NoError(t, fees.CheckRecoveryTxValues(tx))
	_, err = fees.ComputePoolFeeInEpoch(tx, 9)
	require.ErrorIs(t, err, economics.ErrAccountSignatureGasUnavailable)
	tx.GasLimit = 1000001
	_, err = fees.ComputePoolFeeInEpoch(tx, 10)
	require.ErrorIs(t, err, process.ErrMaxGasLimitPerTransactionIsReached)
	tx.Value = new(big.Int).Lsh(big.NewInt(1), 200)
	require.ErrorIs(t, fees.CheckRecoveryTxValues(tx), process.ErrTxValueOutOfBounds)
	tx.Value = big.NewInt(0)
	tx.GasPrice--
	require.ErrorIs(t, fees.CheckRecoveryTxValues(tx), process.ErrInsufficientGasPriceInTx)
}
