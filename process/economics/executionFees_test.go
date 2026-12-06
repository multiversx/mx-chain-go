package economics_test

import (
	"math"
	"math/big"
	"sync"
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/smartContractResult"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/economics"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	"github.com/stretchr/testify/require"
)

func TestExecutionFeesUseIndependentEpochs(t *testing.T) {
	t.Parallel()
	args := accountGasArgs()
	later := args.Economics.FeeSettings.GasLimitSettings[0]
	later.EnableEpoch = 20
	later.AccountSignatureSurcharges = []config.AccountSignatureSurcharge{{SchemeID: configuredScheme, ExtraGas: "110000"}}
	args.Economics.FeeSettings.GasLimitSettings = append(args.Economics.FeeSettings.GasLimitSettings, later)
	global, err := economics.NewEconomicsData(args)
	require.NoError(t, err)
	invalid, err := global.WithAccountAuthenticationEpoch(nil)
	require.ErrorIs(t, err, process.ErrNilAccountAuthenticationEpoch)
	require.Nil(t, invalid)
	tx := accountGasTransaction()
	tx.GasLimit = 160000
	var wg sync.WaitGroup
	for _, epoch := range []uint32{9, 19, 20, 21} {
		fees, errFees := global.WithAccountAuthenticationEpoch(func() uint32 { return epoch })
		require.NoError(t, errFees)
		wg.Go(func() {
			for i := 0; i < 100; i++ {
				expected := global.ComputeGasLimitInEpoch(tx, epoch)
				if fees.ComputeGasLimit(tx) != expected {
					t.Error("wrong execution price")
				}
				if epoch < 10 {
					if expected != math.MaxUint64 || fees.CheckValidityTxValues(tx) == nil {
						t.Error("inactive authentication accepted")
					}
					continue
				}
				if fees.ComputeMoveBalanceFee(tx).Cmp(global.ComputeMoveBalanceFeeInEpoch(tx, epoch)) != 0 {
					t.Error("wrong execution fee")
				}
				if fees.ComputeTxFee(tx).Cmp(global.ComputeTxFeeInEpoch(tx, epoch)) != 0 {
					t.Error("wrong total fee")
				}
				gas, fee := fees.ComputeGasUsedAndFeeBasedOnRefundValue(tx, big.NewInt(0))
				expectedGas, expectedFee := global.ComputeGasUsedAndFeeBasedOnRefundValueInEpoch(tx, big.NewInt(0), epoch)
				if gas != expectedGas || fee.Cmp(expectedFee) != 0 {
					t.Error("wrong refund calculation")
				}
			}
		})
	}
	wg.Wait()
	require.Equal(t, uint64(140000), global.ComputeGasLimit(tx))
}

func TestAccountFeeViewPreservesLegacyAndSCRContext(t *testing.T) {
	t.Parallel()
	args := accountGasArgs()
	globalEpoch := uint32(20)
	args.EnableEpochsHandler.(*enableEpochsHandlerMock.EnableEpochsHandlerStub).GetCurrentEpochCalled = func() uint32 { return globalEpoch }
	next := args.Economics.FeeSettings.GasLimitSettings[0]
	next.EnableEpoch, next.MinGasLimit = 20, "60000"
	args.Economics.FeeSettings.GasLimitSettings = append(args.Economics.FeeSettings.GasLimitSettings, next)
	original, err := economics.NewEconomicsData(args)
	require.NoError(t, err)
	reads := 0
	view, err := original.WithAccountAuthenticationEpoch(func() uint32 { reads++; return 19 })
	require.NoError(t, err)
	legacy := accountGasTransaction()
	legacy.Authentication = nil
	legacy.GasLimit = 200000
	scr := &smartContractResult.SmartContractResult{Value: big.NewInt(0), GasLimit: 200000, GasPrice: legacy.GasPrice}
	for _, tx := range []data.TransactionWithFeeHandler{legacy, scr} {
		require.Equal(t, original.ComputeGasLimit(tx), view.ComputeGasLimit(tx))
		require.Equal(t, original.ComputeMoveBalanceFee(tx), view.ComputeMoveBalanceFee(tx))
		require.Equal(t, original.ComputeTxFee(tx), view.ComputeTxFee(tx))
		require.Equal(t, original.ComputeFeeForProcessing(tx, 1234), view.ComputeFeeForProcessing(tx, 1234))
		require.Equal(t, original.GasPriceForProcessing(tx), view.GasPriceForProcessing(tx))
		move, run := original.SplitTxGasInCategories(tx)
		gotMove, gotRun := view.SplitTxGasInCategories(tx)
		require.Equal(t, move, gotMove)
		require.Equal(t, run, gotRun)
		require.Equal(t, original.CheckValidityTxValues(tx), view.CheckValidityTxValues(tx))
		refund := original.ComputeFeeForProcessing(tx, 1000)
		used, fee := original.ComputeGasUsedAndFeeBasedOnRefundValue(tx, refund)
		gotUsed, gotFee := view.ComputeGasUsedAndFeeBasedOnRefundValue(tx, refund)
		require.Equal(t, used, gotUsed)
		require.Equal(t, fee, gotFee)
		require.Equal(t, original.ComputeTxFeeBasedOnGasUsed(tx, 70000), view.ComputeTxFeeBasedOnGasUsed(tx, 70000))
		balance := big.NewInt(1000000000000000)
		limit, limitErr := original.ComputeGasLimitBasedOnBalance(tx, balance)
		gotLimit, gotErr := view.ComputeGasLimitBasedOnBalance(tx, balance)
		require.Equal(t, limit, gotLimit)
		require.Equal(t, limitErr, gotErr)
	}
	require.Equal(t, uint64(60000), view.ComputeGasLimit(legacy))
	require.Equal(t, original.MinGasLimit(), view.MinGasLimit())
	require.Equal(t, original.MaxGasLimitPerTx(), view.MaxGasLimitPerTx())
	require.Equal(t, original.DeveloperPercentage(), view.DeveloperPercentage())
	require.Zero(t, reads)
	auth := accountGasTransaction()
	require.Equal(t, uint64(150000), original.ComputeGasLimit(auth))
	require.Equal(t, uint64(140000), view.ComputeGasLimit(auth))
	require.Equal(t, 1, reads)
	globalEpoch = 9
	require.Equal(t, uint64(50000), view.ComputeGasLimit(legacy))
	require.Equal(t, uint64(math.MaxUint64), original.ComputeGasLimit(auth))
	require.Equal(t, uint64(140000), view.ComputeGasLimit(auth))
}

func TestAccountFeeViewTransactionMethodsUseHeaderEpoch(t *testing.T) {
	t.Parallel()
	args := accountGasArgs()
	later := args.Economics.FeeSettings.GasLimitSettings[0]
	later.EnableEpoch, later.MinGasLimit = 15, "60000"
	args.Economics.FeeSettings.GasLimitSettings = append(args.Economics.FeeSettings.GasLimitSettings, later)
	args.EnableEpochsHandler.(*enableEpochsHandlerMock.EnableEpochsHandlerStub).IsFlagEnabledInEpochCalled = func(flag core.EnableEpochFlag, epoch uint32) bool {
		return (flag == common.GasPriceModifierFlag && epoch >= 15) || (flag == common.AccountKeyRegistrationFlag && epoch >= 10) || flag == common.PenalizedTooMuchGasFlag
	}
	original, err := economics.NewEconomicsData(args)
	require.NoError(t, err)
	headerEpoch := uint32(19)
	view, err := original.WithAccountAuthenticationEpoch(func() uint32 { return headerEpoch })
	require.NoError(t, err)
	tx := accountGasTransaction()
	tx.GasLimit = 160000
	require.Equal(t, original.ComputeFeeForProcessingInEpoch(tx, 1000, headerEpoch), view.ComputeFeeForProcessing(tx, 1000))
	require.Equal(t, original.GasPriceForProcessingInEpoch(tx, headerEpoch), view.GasPriceForProcessing(tx))
	move, run := original.SplitTxGasInCategoriesInEpoch(tx, headerEpoch)
	gotMove, gotRun := view.SplitTxGasInCategories(tx)
	require.Equal(t, move, gotMove)
	require.Equal(t, run, gotRun)
	require.Equal(t, original.CheckValidityTxValuesInEpoch(tx, headerEpoch), view.CheckValidityTxValues(tx))
	require.Equal(t, original.ComputeTxFeeBasedOnGasUsedInEpoch(tx, 150000, headerEpoch), view.ComputeTxFeeBasedOnGasUsed(tx, 150000))
	balance := big.NewInt(1000000000000000)
	limit, limitErr := original.ComputeGasLimitBasedOnBalanceInEpoch(tx, balance, headerEpoch)
	gotLimit, gotErr := view.ComputeGasLimitBasedOnBalance(tx, balance)
	require.Equal(t, limit, gotLimit)
	require.Equal(t, limitErr, gotErr)
	headerEpoch = 9
	require.ErrorIs(t, view.CheckValidityTxValues(tx), economics.ErrAccountSignatureGasUnavailable)
}
