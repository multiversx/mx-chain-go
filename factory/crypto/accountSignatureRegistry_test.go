package crypto

import (
	"math"
	"sync"
	"testing"

	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/stretchr/testify/require"
)

func disabledAccountConfig() config.EnableEpochs {
	return config.EnableEpochs{
		AccountKeyRegistrationEnableEpoch: config.AccountAuthenticationDisabledEpoch,
		AccountConfiguredKeyEnforceEpoch:  config.AccountAuthenticationDisabledEpoch,
		AccountSignatureSchemesByEpoch:    []config.AccountSignatureSchemesConfig{{EnableEpoch: 0}},
	}
}

func TestAccountSignatureRegistryInvalidConfig(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		change func(*config.EnableEpochs)
	}{
		{"missing_schedule", func(c *config.EnableEpochs) { c.AccountSignatureSchemesByEpoch = nil }},
		{"too_many_entries", func(c *config.EnableEpochs) {
			c.AccountSignatureSchemesByEpoch = make([]config.AccountSignatureSchemesConfig, config.MaxAccountSignatureSchedules+1)
		}},
		{"missing_zero", func(c *config.EnableEpochs) { c.AccountSignatureSchemesByEpoch[0].EnableEpoch = 1 }},
		{"duplicate_epoch", func(c *config.EnableEpochs) {
			c.AccountSignatureSchemesByEpoch = append(c.AccountSignatureSchemesByEpoch, c.AccountSignatureSchemesByEpoch[0])
		}},
		{"too_many_schemes", func(c *config.EnableEpochs) {
			c.AccountSignatureSchemesByEpoch[0].Schemes = make([]string, config.MaxAccountSchemesPerEpoch+1)
		}},
		{"disabled_with_scheme", func(c *config.EnableEpochs) {
			c.AccountSignatureSchemesByEpoch[0].Schemes = []string{"account-secp256k1-test-v1"}
		}},
		{"only_enforcement_disabled", func(c *config.EnableEpochs) { c.AccountKeyRegistrationEnableEpoch = 10 }},
		{"only_registration_disabled", func(c *config.EnableEpochs) { c.AccountConfiguredKeyEnforceEpoch = 10 }},
		{"equal_epochs", func(c *config.EnableEpochs) {
			c.AccountKeyRegistrationEnableEpoch = 10
			c.AccountConfiguredKeyEnforceEpoch = 10
		}},
		{"reversed_epochs", func(c *config.EnableEpochs) {
			c.AccountKeyRegistrationEnableEpoch = 11
			c.AccountConfiguredKeyEnforceEpoch = 10
		}},
		{"empty_at_enforcement", func(c *config.EnableEpochs) {
			c.AccountKeyRegistrationEnableEpoch = 0
			c.AccountConfiguredKeyEnforceEpoch = 10
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := disabledAccountConfig()
			tc.change(&cfg)
			r, err := NewAccountSignatureRegistry(cfg)
			require.ErrorIs(t, err, ErrInvalidAccountSignatureConfig)
			require.Nil(t, r)
		})
	}
}

func TestAccountSignatureRegistryDisabledAndOwnedConfig(t *testing.T) {
	t.Parallel()
	cfg := disabledAccountConfig()
	cfg.AccountSignatureSchemesByEpoch = append([]config.AccountSignatureSchemesConfig{{EnableEpoch: 20}}, cfg.AccountSignatureSchemesByEpoch...)
	r, err := NewAccountSignatureRegistry(cfg)
	require.NoError(t, err)
	require.Equal(t, uint32(20), cfg.AccountSignatureSchemesByEpoch[0].EnableEpoch)
	cfg.AccountSignatureSchemesByEpoch[1].Schemes = []string{"account-secp256k1-test-v1"}
	cfg.AccountSignatureSchemesByEpoch[1].EnableEpoch = 50
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			for _, epoch := range []uint32{0, 19, 20, math.MaxUint32} {
				if r.IsAllowedForAccounts(cryptoCommon.AccountSecp256k1TestScheme, epoch) {
					t.Error("disabled registry accepted scheme")
				}
			}
		})
	}
	wg.Wait()
	_, err = r.GetAccountVerifier(0)
	require.ErrorIs(t, err, ErrUnsupportedAccountSignatureScheme)
	require.False(t, r.IsInterfaceNil())
	var nilRegistry *accountSignatureRegistry
	require.True(t, nilRegistry.IsInterfaceNil())
}

func TestAccountSignatureRegistryRejectsOtherScopesAndUnknownNames(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"", "ed25519", "p2p-secp256k1", "validator-bls", "unknown"} {
		cfg := disabledAccountConfig()
		cfg.AccountKeyRegistrationEnableEpoch, cfg.AccountConfiguredKeyEnforceEpoch = 0, 10
		cfg.AccountSignatureSchemesByEpoch[0].Schemes = []string{name}
		r, err := NewAccountSignatureRegistry(cfg)
		require.Nil(t, r)
		require.ErrorIs(t, err, ErrUnsupportedAccountSignatureScheme)
	}
}
