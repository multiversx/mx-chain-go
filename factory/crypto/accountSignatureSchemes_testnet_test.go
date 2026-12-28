package crypto

import (
	"bytes"
	"crypto/mldsa"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"sync"
	"testing"

	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/multiversx/mx-chain-go/common"
	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/stretchr/testify/require"
)

func TestAccountSignatureRegistryIsolatesTestSchemes(t *testing.T) {
	t.Parallel()
	cfg := testAccountSchedule()
	cfg.AccountSchemeTransitions[0].Scheme = "A"
	_, err := NewAccountSignatureRegistryForTests(cfg.AccountSchemeTransitions, resolveTestScheme)
	require.NoError(t, err)
	_, err = NewAccountSignatureRegistryForTests(cfg.AccountSchemeTransitions, nil)
	require.ErrorIs(t, err, ErrUnsupportedAccountSignatureScheme)
	_, err = NewAccountSignatureRegistry(cfg)
	require.ErrorIs(t, err, ErrUnsupportedAccountSignatureScheme)
}

func TestAccountSignatureRegistryTestnetSchedule(t *testing.T) {
	t.Parallel()

	cfg, err := common.LoadEpochConfig("../../cmd/node/config/enableEpochs.toml")
	require.NoError(t, err)
	registry, err := NewAccountSignatureRegistry(cfg.EnableEpochs)
	require.NoError(t, err)
	require.Len(t, cfg.EnableEpochs.AccountSchemeTransitions, 1)
	const ed = cryptoCommon.AccountEd25519ApprovalScheme
	const ml = cryptoCommon.AccountMLDSA44TestScheme
	for _, tc := range []struct {
		epoch          uint32
		active, target cryptoCommon.SignatureSchemeID
	}{
		{0, ed, 0}, {2, ed, 0}, {3, ed, ml}, {5, ed, ml}, {6, ml, 0}, {7, ml, 0},
	} {
		active, target := registry.AccountSchemes(tc.epoch)
		require.Equal(t, tc.active, active, "approval at epoch %d", tc.epoch)
		require.Equal(t, tc.target, target, "registration at epoch %d", tc.epoch)
	}
}

func TestAccountSignatureRegistryActiveLookupAndOwnership(t *testing.T) {
	cfg := testAccountSchedule()
	r, err := NewAccountSignatureRegistry(cfg)
	require.NoError(t, err)
	cfg.AccountSchemeTransitions[0].Scheme = "mutated"
	cfg.AccountSchemeTransitions[0].RegistrationEpoch = 100
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			for _, epoch := range []uint32{0, 9, 10, 19, 20, 29, 30, math.MaxUint32, 10} {
				active, target := r.AccountSchemes(epoch)
				if (active == cryptoCommon.AccountSecp256k1TestScheme) != (epoch >= 20) || (target == cryptoCommon.AccountSecp256k1TestScheme) != (epoch >= 10 && epoch < 20) {
					t.Errorf("wrong result at epoch %d", epoch)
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
	allocations := testing.AllocsPerRun(100, func() { r.AccountSchemes(20) })
	require.Zero(t, allocations)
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
	r, err := NewAccountSignatureRegistry(testAccountSchedule())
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
	r, err := NewAccountSignatureRegistry(testAccountSchedule())
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		r.AccountSchemes(20)
	}
}

func TestAccountMLDSA44Transition(t *testing.T) {
	t.Parallel()
	cfg := testAccountSchedule()
	entry := &cfg.AccountSchemeTransitions[0]
	entry.Scheme, entry.RegistrationEpoch, entry.EnforcementEpoch = accountMLDSA44TestProfile, 3, 6
	registry, err := NewAccountSignatureRegistry(cfg)
	require.NoError(t, err)
	const scheme = cryptoCommon.AccountMLDSA44TestScheme
	for _, epoch := range []uint32{0, 2, 3, 5, 6, 7} {
		active, target := registry.AccountSchemes(epoch)
		require.Equal(t, epoch >= 6, active == scheme)
		require.Equal(t, epoch >= 3 && epoch < 6, target == scheme)
	}
	_, err = registry.GetAccountVerifier(cryptoCommon.AccountSecp256k1TestScheme)
	require.ErrorIs(t, err, ErrUnsupportedAccountSignatureScheme)
	verifier, err := registry.GetAccountVerifier(scheme)
	require.NoError(t, err)
	key, err := mldsa.GenerateKey(mldsa.MLDSA44())
	require.NoError(t, err)
	public := key.PublicKey().Bytes()
	verifySigned := func(message []byte) error {
		t.Helper()
		signature, signErr := key.Sign(nil, message, nil)
		require.NoError(t, signErr)
		return verifier.Verify(public, message, signature)
	}
	for _, row := range loadAccountVerifierVectors(t) {
		msg := row.message
		require.ErrorIs(t, verifySigned(msg), cryptoCommon.ErrInvalidAccountSignature)
		binary.BigEndian.PutUint32(msg[accountSigningSchemeOffset:], uint32(scheme))
		require.NoError(t, verifySigned(msg))
		require.ErrorIs(t, verifySigned(msg[:len(msg)-1]), cryptoCommon.ErrInvalidAccountSignature)
		for _, offset := range []int{0, accountSigningScopeOffset, accountSigningRoleOffset} {
			wrong := bytes.Clone(msg)
			wrong[offset] = 0
			require.ErrorIs(t, verifySigned(wrong), cryptoCommon.ErrInvalidAccountSignature)
		}
		require.ErrorIs(t, verifier.Verify(public, msg, row.signature), cryptoCommon.ErrInvalidAccountSignature)
	}
}
