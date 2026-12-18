//go:build accountcryptotest

package crypto_test

import (
	"testing"

	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/factory"
	coreComp "github.com/multiversx/mx-chain-go/factory/core"
	cryptoComp "github.com/multiversx/mx-chain-go/factory/crypto"
	componentsMock "github.com/multiversx/mx-chain-go/testscommon/components"
	"github.com/stretchr/testify/require"
)

func TestAccountRegistryNeverUsesDisabledImportSigner(t *testing.T) {
	t.Parallel()
	coreArgs := componentsMock.GetCoreArgs()
	for i := range coreArgs.EconomicsConfig.FeeSettings.GasLimitSettings {
		coreArgs.EconomicsConfig.FeeSettings.GasLimitSettings[i].AccountSignatureSurcharges = []config.AccountSignatureSurcharge{
			{SchemeID: uint32(cryptoCommon.AccountEd25519ApprovalScheme), ExtraGas: "50000"},
			{SchemeID: uint32(cryptoCommon.AccountSecp256k1TestScheme), ExtraGas: "90000"},
		}
	}
	coreComponents := createAccountRegistryCore(t, coreArgs)
	args := componentsMock.GetCryptoArgs(coreComponents)
	args.ImportModeNoSigCheck = true
	args.EnableEpochs.AccountSchemeTransitions = []config.AccountSchemeTransition{{Scheme: "account-secp256k1-test-v1", RegistrationEpoch: 10, EnforcementEpoch: 20}}
	f, err := cryptoComp.NewCryptoComponentsFactory(args)
	require.NoError(t, err)
	m, err := cryptoComp.NewManagedCryptoComponents(f)
	require.NoError(t, err)
	require.NoError(t, m.Create())
	t.Cleanup(func() { require.NoError(t, m.Close()) })
	r := m.AccountSignatureRegistry()
	_, target := r.AccountSchemes(9)
	require.Zero(t, target)
	_, target = r.AccountSchemes(10)
	require.Equal(t, cryptoCommon.AccountSecp256k1TestScheme, target)
	v, err := r.GetAccountVerifier(cryptoCommon.AccountSecp256k1TestScheme)
	require.NoError(t, err)
	require.Error(t, v.Verify(nil, nil, nil))
}

func TestAccountRegistryFactoryRejectsMissingPrices(t *testing.T) {
	t.Parallel()
	coreComponents := createAccountRegistryCore(t, componentsMock.GetCoreArgs())
	args := componentsMock.GetCryptoArgs(coreComponents)
	args.EnableEpochs.AccountSchemeTransitions = []config.AccountSchemeTransition{{Scheme: "account-secp256k1-test-v1", RegistrationEpoch: 10, EnforcementEpoch: 20}}
	factory, err := cryptoComp.NewCryptoComponentsFactory(args)
	require.ErrorIs(t, err, cryptoComp.ErrInvalidAccountSignatureConfig)
	require.Nil(t, factory)
}

func createAccountRegistryCore(t *testing.T, coreArgs coreComp.CoreComponentsFactoryArgs) factory.CoreComponentsHandler {
	t.Helper()
	coreFactory, err := coreComp.NewCoreComponentsFactory(coreArgs)
	require.NoError(t, err)
	coreComponents, err := coreComp.NewManagedCoreComponents(coreFactory)
	require.NoError(t, err)
	require.NoError(t, coreComponents.Create())
	t.Cleanup(func() { require.NoError(t, coreComponents.Close()) })
	return coreComponents
}
