package crypto

import (
	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/stretchr/testify/require"
	"testing"
)

func FuzzAccountSignatureRegistry(f *testing.F) {
	f.Add(uint32(10), uint32(20), []byte{0, 0, 10, 1, 30, 0})
	f.Add(config.AccountAuthenticationDisabledEpoch, config.AccountAuthenticationDisabledEpoch, []byte{0, 0})
	f.Fuzz(func(t *testing.T, registration, enforcement uint32, data []byte) {
		if len(data) > 128 {
			t.Skip()
		}
		cfg := config.EnableEpochs{AccountKeyRegistrationEnableEpoch: registration, AccountConfiguredKeyEnforceEpoch: enforcement}
		for i := 0; i+1 < len(data); i += 2 {
			entry := config.AccountSignatureSchemesConfig{EnableEpoch: uint32(data[i])}
			if data[i+1]&1 != 0 {
				entry.Schemes = []string{"account-secp256k1-test-v1"}
			}
			cfg.AccountSignatureSchemesByEpoch = append(cfg.AccountSignatureSchemesByEpoch, entry)
		}
		r, err := NewAccountSignatureRegistry(cfg)
		if err != nil {
			require.Nil(t, r)
			return
		}
		for _, epoch := range []uint32{0, 10, 20, 255, enforcement} {
			var latest uint32
			want := false
			for _, entry := range cfg.AccountSignatureSchemesByEpoch {
				if entry.EnableEpoch <= epoch && entry.EnableEpoch >= latest {
					latest = entry.EnableEpoch
					want = len(entry.Schemes) != 0
				}
			}
			require.Equal(t, want, r.IsAllowedForAccounts(cryptoCommon.AccountSecp256k1TestScheme, epoch))
		}
	})
}
