package processorV2

import (
	"math"
	"math/big"
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/pubkeyConverter"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/process/economics"
	"github.com/multiversx/mx-chain-go/sharding"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/chainParameters"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	"github.com/multiversx/mx-chain-go/testscommon/epochNotifier"
	"github.com/stretchr/testify/require"
)

func TestRetainedSignaturePricePreservesDestinationGasAndRefund(t *testing.T) {
	t.Parallel()
	const scheme uint32 = 0xffff0002
	cfg, err := common.LoadEconomicsConfig("../../../cmd/node/config/economics.toml")
	require.NoError(t, err)
	first := cfg.FeeSettings.GasLimitSettings[0]
	first.EnableEpoch, first.MinGasLimit = 0, "50000"
	first.AccountSignatureSurcharges = []config.AccountSignatureSurcharge{{SchemeID: scheme, ExtraGas: "90000"}}
	retired := first
	retired.EnableEpoch = 30
	cfg.FeeSettings.GasLimitSettings = []config.GasLimitSetting{first, retired}
	cfg.FeeSettings.GasPerDataByte = "1500"
	flags := &enableEpochsHandlerMock.EnableEpochsHandlerStub{
		GetCurrentEpochCalled: func() uint32 { return 31 },
		IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
			return flag == common.GasPriceModifierFlag || flag == common.PenalizedTooMuchGasFlag || (flag == common.AccountKeyRegistrationFlag && epoch >= 10)
		},
	}
	converter, err := pubkeyConverter.NewBech32PubkeyConverter(32, "erd")
	require.NoError(t, err)
	coordinator, err := sharding.NewMultiShardCoordinator(2, 1)
	require.NoError(t, err)
	fees, err := economics.NewEconomicsData(economics.ArgsNewEconomicsData{
		Economics: cfg, EnableEpochsHandler: flags, EpochNotifier: &epochNotifier.EpochNotifierStub{},
		ChainParamsHandler: &chainParameters.ChainParametersHolderMock{}, TxVersionChecker: &testscommon.TxVersionCheckerStub{},
		PubkeyConverter: converter, ShardCoordinator: coordinator,
	})
	require.NoError(t, err)
	require.NoError(t, fees.CheckAccountSignatureGas(scheme, 10, math.MaxUint32))
	tx := &transaction.Transaction{Value: big.NewInt(0), SndAddr: make([]byte, 32), Data: []byte("call"), GasPrice: 1000000000,
		Authentication: &transaction.AccountAuthentication{SchemeID: scheme, Operation: transaction.AccountOperationNormal},
	}
	tx.GasLimit = fees.ComputeGasLimitInEpoch(tx, 29) + 10000
	require.NoError(t, fees.CheckValidityTxValuesInEpoch(tx, 29))
	sourceRefund := fees.ComputeFeeForProcessingInEpoch(tx, 4000, 29)
	sourceUsed, sourceFee := fees.ComputeGasUsedAndFeeBasedOnRefundValueInEpoch(tx, sourceRefund, 29)
	epoch := uint32(29)
	view, err := fees.WithAccountAuthenticationEpoch(func() uint32 { return epoch })
	require.NoError(t, err)
	processor := &scProcessor{economicsFee: view, shardCoordinator: coordinator}
	for _, at := range []uint32{29, 30, 31, 29} {
		epoch = at
		provided, gasErr := processor.prepareGasProvided(tx)
		require.NoError(t, gasErr)
		require.Equal(t, uint64(10000), provided)
		used, fee := view.ComputeGasUsedAndFeeBasedOnRefundValue(tx, sourceRefund)
		require.Equal(t, sourceUsed, used)
		require.Equal(t, sourceFee, fee)
	}
}
