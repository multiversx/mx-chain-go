//go:build accountcryptotest

package crypto

import (
	"testing"

	"github.com/multiversx/mx-chain-core-go/core/pubkeyConverter"
	"github.com/multiversx/mx-chain-go/common"
	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/process/economics"
	"github.com/multiversx/mx-chain-go/sharding"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/chainParameters"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	"github.com/multiversx/mx-chain-go/testscommon/epochNotifier"
	"github.com/stretchr/testify/require"
)

func TestAccountRegistryRequiresRetiredSchemePriceContinuity(t *testing.T) {
	t.Parallel()
	scheme := uint32(cryptoCommon.AccountSecp256k1TestScheme)
	epochs := config.EnableEpochs{
		AccountKeyRegistrationEnableEpoch: 10, AccountConfiguredKeyEnforceEpoch: 20,
		AccountSignatureSchemesByEpoch: []config.AccountSignatureSchemesConfig{
			{EnableEpoch: 0}, {EnableEpoch: 10, Schemes: []string{"account-secp256k1-test-v1"}}, {EnableEpoch: 30},
		},
	}
	registry, err := NewAccountSignatureRegistry(epochs)
	require.NoError(t, err)
	require.True(t, registry.IsAllowedForAccounts(cryptoCommon.SignatureSchemeID(scheme), 29))
	require.False(t, registry.IsAllowedForAccounts(cryptoCommon.SignatureSchemeID(scheme), 30))
	for _, tc := range []struct {
		name, price string
		restore     bool
		expected    error
	}{
		{"retained", "90000", false, nil},
		{"removed", "", false, economics.ErrAccountSignatureGasUnavailable},
		{"increased", "110000", false, economics.ErrAccountSignatureGasChanged},
		{"decreased", "80000", false, economics.ErrAccountSignatureGasChanged},
		{"temporary_removal", "", true, economics.ErrAccountSignatureGasUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, loadErr := common.LoadEconomicsConfig("../../cmd/node/config/economics.toml")
			require.NoError(t, loadErr)
			initial := cfg.FeeSettings.GasLimitSettings[0]
			initial.EnableEpoch = 0
			initial.AccountSignatureSurcharges = []config.AccountSignatureSurcharge{{SchemeID: scheme, ExtraGas: "70000"}}
			admitted := initial
			admitted.EnableEpoch = 10
			admitted.AccountSignatureSurcharges = []config.AccountSignatureSurcharge{{SchemeID: scheme, ExtraGas: "90000"}, {SchemeID: uint32(cryptoCommon.AccountEd25519ApprovalScheme), ExtraGas: "50000"}}
			retired := admitted
			retired.EnableEpoch = 30
			retired.AccountSignatureSurcharges = nil
			if tc.price != "" {
				retired.AccountSignatureSurcharges = []config.AccountSignatureSurcharge{{SchemeID: scheme, ExtraGas: tc.price}}
			}
			cfg.FeeSettings.GasLimitSettings = []config.GasLimitSetting{initial, admitted, retired}
			if tc.restore {
				restored := admitted
				restored.EnableEpoch = 40
				cfg.FeeSettings.GasLimitSettings = append(cfg.FeeSettings.GasLimitSettings, restored)
			}
			converter, converterErr := pubkeyConverter.NewBech32PubkeyConverter(32, "erd")
			require.NoError(t, converterErr)
			coordinator, shardErr := sharding.NewMultiShardCoordinator(2, 0)
			require.NoError(t, shardErr)
			fees, feeErr := economics.NewEconomicsData(economics.ArgsNewEconomicsData{
				Economics: cfg, PubkeyConverter: converter, ShardCoordinator: coordinator,
				TxVersionChecker: &testscommon.TxVersionCheckerStub{}, ChainParamsHandler: &chainParameters.ChainParametersHolderMock{},
				EnableEpochsHandler: &enableEpochsHandlerMock.EnableEpochsHandlerStub{}, EpochNotifier: &epochNotifier.EpochNotifierStub{},
			})
			require.NoError(t, feeErr)
			validationErr := registry.checkGasConfiguration(epochs, fees)
			if tc.expected == nil {
				require.NoError(t, validationErr)
			} else {
				require.ErrorIs(t, validationErr, ErrInvalidAccountSignatureConfig)
				require.ErrorIs(t, validationErr, tc.expected)
			}
		})
	}
}
