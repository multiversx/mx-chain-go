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
		require.Equal(t, []config.AccountSchemeTransition{}, cfg.AccountSchemeTransitions)
	}
}

func TestAccountAuthenticationDefaultsPreserveExplicitSettings(t *testing.T) {
	t.Parallel()
	cfg := config.EnableEpochs{AccountSchemeTransitions: []config.AccountSchemeTransition{{Scheme: "test", RegistrationEpoch: 0, EnforcementEpoch: 20}}}
	require.Equal(t, cfg, withAccountAuthenticationDefaults(cfg))
}
