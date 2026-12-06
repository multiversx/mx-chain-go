//go:build !accountcryptotest

package crypto

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestAccountSignatureRegistryProductionRejectsTestScheme(t *testing.T) {
	cfg := disabledAccountConfig()
	cfg.AccountKeyRegistrationEnableEpoch, cfg.AccountConfiguredKeyEnforceEpoch = 0, 10
	cfg.AccountSignatureSchemesByEpoch[0].Schemes = []string{"account-secp256k1-test-v1"}
	r, err := NewAccountSignatureRegistry(cfg)
	require.Nil(t, r)
	require.ErrorIs(t, err, ErrUnsupportedAccountSignatureScheme)
}
