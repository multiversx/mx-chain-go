package enablers

import (
	"math"
	"sync"
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/testscommon/epochNotifier"
	"github.com/stretchr/testify/require"
)

func TestAccountAuthenticationEpochFlags(t *testing.T) {
	t.Parallel()
	for _, disabled := range []bool{false, true} {
		cfg := config.EnableEpochs{}
		registration, enforcement := config.AccountAuthenticationDisabledEpoch, config.AccountAuthenticationDisabledEpoch
		if !disabled {
			registration, enforcement = 10, 20
			cfg.AccountSchemeTransitions = []config.AccountSchemeTransition{{RegistrationEpoch: registration, EnforcementEpoch: enforcement}, {RegistrationEpoch: 20, EnforcementEpoch: 30}}
		}
		h, err := NewEnableEpochsHandler(cfg, &epochNotifier.EpochNotifierStub{})
		require.NoError(t, err)
		for flag, activation := range map[core.EnableEpochFlag]uint32{common.AccountKeyRegistrationFlag: registration, common.AccountConfiguredKeyEnforceFlag: enforcement} {
			require.True(t, h.IsFlagDefined(flag))
			require.Equal(t, activation, h.GetActivationEpoch(flag))
			for _, epoch := range []uint32{0, 9, 10, 19, 20, math.MaxUint32} {
				h.EpochConfirmed(epoch, 0)
				want := !disabled && epoch >= activation
				require.Equal(t, want, h.IsFlagEnabled(flag))
				require.Equal(t, want, h.IsFlagEnabledInEpoch(flag, epoch))
			}
			require.False(t, h.IsFlagEnabledInEpoch(flag, 9))
		}
		var wg sync.WaitGroup
		wg.Go(func() {
			for epoch := uint32(0); epoch < 50; epoch++ {
				h.EpochConfirmed(epoch, 0)
			}
		})
		wg.Go(func() {
			for i := 0; i < 50; i++ {
				h.IsFlagEnabled(common.AccountKeyRegistrationFlag)
				h.IsFlagEnabledInEpoch(common.AccountConfiguredKeyEnforceFlag, 19)
			}
		})
		wg.Wait()
	}
}
