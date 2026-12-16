package integrationTests

import (
	"testing"

	"github.com/multiversx/mx-chain-go/config"
	"github.com/stretchr/testify/require"
)

func TestProcessorNodeAccountAuthenticationDefaults(t *testing.T) {
	t.Parallel()

	partial := config.EnableEpochs{SupernovaEnableEpoch: 17}
	withDefaults := withAccountAuthenticationDefaults(partial)
	require.Equal(t, partial.SupernovaEnableEpoch, withDefaults.SupernovaEnableEpoch)
	require.Equal(t, config.EnableEpochs{SupernovaEnableEpoch: 17}, partial)

	for _, cfg := range []config.EnableEpochs{*GetDefaultEnableEpochsConfig(), CreateEnableEpochsConfig(), withDefaults} {
		require.Equal(t, config.AccountAuthenticationDisabledEpoch, cfg.AccountKeyRegistrationEnableEpoch)
		require.Equal(t, config.AccountAuthenticationDisabledEpoch, cfg.AccountConfiguredKeyEnforceEpoch)
		require.Equal(t, []config.AccountSignatureSchemesConfig{{EnableEpoch: 0}}, cfg.AccountSignatureSchemesByEpoch)
	}
}

func TestAccountAuthenticationDefaultsPreserveExplicitSettings(t *testing.T) {
	t.Parallel()

	for _, cfg := range []config.EnableEpochs{
		{AccountKeyRegistrationEnableEpoch: 10},
		{AccountConfiguredKeyEnforceEpoch: 20},
		{AccountSignatureSchemesByEpoch: []config.AccountSignatureSchemesConfig{}},
		{
			AccountConfiguredKeyEnforceEpoch: 20,
			AccountSignatureSchemesByEpoch: []config.AccountSignatureSchemesConfig{
				{EnableEpoch: 0, Schemes: []string{"test"}},
			},
		},
	} {
		require.Equal(t, cfg, withAccountAuthenticationDefaults(cfg))
	}
}
