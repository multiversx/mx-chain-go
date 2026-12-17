package crypto

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"sync"
	"testing"

	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/multiversx/mx-chain-go/common"
	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/stretchr/testify/require"
)

func TestAccountSignatureRegistryTestnetSchedule(t *testing.T) {
	t.Parallel()

	cfg, err := common.LoadEpochConfig("../../cmd/node/config/enableEpochs.toml")
	require.NoError(t, err)
	require.Equal(t, uint32(3), cfg.EnableEpochs.AccountKeyRegistrationEnableEpoch)
	require.Equal(t, uint32(10), cfg.EnableEpochs.AccountConfiguredKeyEnforceEpoch)

	registry, err := NewAccountSignatureRegistry(cfg.EnableEpochs)
	require.NoError(t, err)
	for _, epoch := range []uint32{0, 2, 3, 9, 10, 11} {
		require.Equal(t, epoch >= 3, registry.IsAllowedForAccounts(cryptoCommon.AccountSecp256k1TestScheme, epoch))
	}
}

func activeAccountConfig() config.EnableEpochs {
	return config.EnableEpochs{
		AccountKeyRegistrationEnableEpoch: 10,
		AccountConfiguredKeyEnforceEpoch:  20,
		AccountSignatureSchemesByEpoch: []config.AccountSignatureSchemesConfig{
			{EnableEpoch: 10, Schemes: []string{"account-secp256k1-test-v1"}},
			{EnableEpoch: 0},
			{EnableEpoch: 30},
		},
	}
}

func TestAccountSignatureRegistryActiveLookupAndOwnership(t *testing.T) {
	cfg := activeAccountConfig()
	r, err := NewAccountSignatureRegistry(cfg)
	require.NoError(t, err)
	cfg.AccountSignatureSchemesByEpoch[0].Schemes[0] = "mutated"
	cfg.AccountSignatureSchemesByEpoch[0].EnableEpoch = 100
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			for _, epoch := range []uint32{0, 9, 10, 19, 20, 29, 30, math.MaxUint32, 10} {
				want := epoch >= 10 && epoch < 30
				if r.IsAllowedForAccounts(cryptoCommon.AccountSecp256k1TestScheme, epoch) != want {
					t.Errorf("wrong result at epoch %d", epoch)
				}
				if r.IsAllowedForAccounts(0, epoch) {
					t.Error("accepted zero scheme")
				}
			}
		})
	}
	wg.Wait()
	v, err := r.GetAccountVerifier(cryptoCommon.AccountSecp256k1TestScheme)
	require.NoError(t, err)
	require.NotNil(t, v)
	_, err = r.GetAccountVerifier(42)
	require.ErrorIs(t, err, ErrUnsupportedAccountSignatureScheme)
	allocations := testing.AllocsPerRun(100, func() { r.IsAllowedForAccounts(cryptoCommon.AccountSecp256k1TestScheme, 20) })
	require.Zero(t, allocations)
}

func TestAccountSignatureRegistryRejectsUnsafeTransitions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		change func(*config.EnableEpochs)
	}{
		{"duplicate_scheme", func(c *config.EnableEpochs) {
			c.AccountSignatureSchemesByEpoch[0].Schemes = append(c.AccountSignatureSchemesByEpoch[0].Schemes, "account-secp256k1-test-v1")
		}},
		{"removed_and_restored", func(c *config.EnableEpochs) {
			c.AccountSignatureSchemesByEpoch = append(c.AccountSignatureSchemesByEpoch, config.AccountSignatureSchemesConfig{EnableEpoch: 15}, config.AccountSignatureSchemesConfig{EnableEpoch: 20, Schemes: []string{"account-secp256k1-test-v1"}})
		}},
		{"removed_at_enforcement", func(c *config.EnableEpochs) {
			c.AccountSignatureSchemesByEpoch = append(c.AccountSignatureSchemesByEpoch, config.AccountSignatureSchemesConfig{EnableEpoch: 20})
		}},
		{"added_only_at_enforcement", func(c *config.EnableEpochs) { c.AccountSignatureSchemesByEpoch[0].EnableEpoch = 20 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := activeAccountConfig()
			tc.change(&cfg)
			r, err := NewAccountSignatureRegistry(cfg)
			require.Nil(t, r)
			require.ErrorIs(t, err, ErrInvalidAccountSignatureConfig)
		})
	}
	for _, registration := range []uint32{0, 5, 10} {
		cfg := activeAccountConfig()
		cfg.AccountKeyRegistrationEnableEpoch = registration
		_, err := NewAccountSignatureRegistry(cfg)
		require.NoError(t, err)
	}
}

type accountVerifierVector struct{ key, message, signature []byte }

func loadAccountVerifierVectors(t testing.TB) []accountVerifierVector {
	t.Helper()
	data, err := os.ReadFile("../../common/crypto/testdata/account-signatures-v1.json")
	require.NoError(t, err)
	var fixture struct {
		Signatures []struct {
			Scheme    uint32 `json:"scheme"`
			Key       string `json:"public_key_hex"`
			Message   string `json:"message_hex"`
			Signature string `json:"signature_hex"`
		} `json:"signatures"`
	}
	require.NoError(t, json.Unmarshal(data, &fixture))
	decode := func(s string) []byte { b, e := hex.DecodeString(s); require.NoError(t, e); return b }
	var vectors []accountVerifierVector
	for _, row := range fixture.Signatures {
		if row.Scheme == uint32(cryptoCommon.AccountSecp256k1TestScheme) {
			vectors = append(vectors, accountVerifierVector{decode(row.Key), decode(row.Message), decode(row.Signature)})
		}
	}
	require.Len(t, vectors, 2)
	return vectors
}

func TestAccountSignatureVerifierVectors(t *testing.T) {
	t.Parallel()
	r, err := NewAccountSignatureRegistry(activeAccountConfig())
	require.NoError(t, err)
	v, err := r.GetAccountVerifier(cryptoCommon.AccountSecp256k1TestScheme)
	require.NoError(t, err)
	for _, row := range loadAccountVerifierVectors(t) {
		key, msg, sig := row.key, row.message, row.signature
		require.NoError(t, v.Verify(key, msg, sig))
		highS := append([]byte(nil), sig...)
		var scalar secp.ModNScalar
		require.False(t, scalar.SetByteSlice(sig[32:]))
		scalar.Negate().PutBytesUnchecked(highS[32:])
		require.Error(t, v.Verify(key, msg, highS))
		for _, invalid := range [][]byte{make([]byte, 64), bytes.Repeat([]byte{255}, 64)} {
			require.Error(t, v.Verify(key, msg, invalid))
		}
		for _, input := range [][]byte{key, msg, sig} {
			for i := range input {
				input[i] ^= 1
				require.Error(t, v.Verify(key, msg, sig))
				input[i] ^= 1
			}
		}
		require.Error(t, v.Verify(nil, msg, sig))
		require.Error(t, v.Verify(key, nil, sig))
		require.Error(t, v.Verify(key, msg, nil))
	}
}

func FuzzAccountSignatureVerifier(f *testing.F) {
	for _, row := range loadAccountVerifierVectors(f) {
		f.Add(row.key, row.message, row.signature)
	}
	f.Add(make([]byte, 33), make([]byte, 88), make([]byte, 64))
	f.Fuzz(func(t *testing.T, key, message, signature []byte) {
		err := (accountSecp256k1Verifier{}).Verify(key, message, signature)
		if err == nil {
			require.Len(t, key, 33)
			require.Len(t, message, 88)
			require.Len(t, signature, 64)
		}
	})
}

func BenchmarkAccountSignatureLookup(b *testing.B) {
	r, err := NewAccountSignatureRegistry(activeAccountConfig())
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		r.IsAllowedForAccounts(cryptoCommon.AccountSecp256k1TestScheme, 20)
	}
}
