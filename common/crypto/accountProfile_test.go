package crypto_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/sha3"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"testing"

	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"github.com/multiversx/mx-chain-crypto-go/signing"
	nodeEd25519 "github.com/multiversx/mx-chain-crypto-go/signing/ed25519"
	"github.com/multiversx/mx-chain-crypto-go/signing/ed25519/singlesig"
	"github.com/stretchr/testify/require"
)

// Test-only oracle for public interoperability fixtures. No node code uses it.
const (
	accountScope      byte   = 1
	approvalRole      byte   = 1
	possessionRole    byte   = 2
	edApprovalScheme  uint32 = 0xffff0001
	secpAccountScheme uint32 = 0xffff0002
)

var errProfileInput = errors.New("invalid account profile input")

type profileFixture struct {
	Version    uint32             `json:"version"`
	Note       string             `json:"note"`
	Chain      string             `json:"chain_hex"`
	Account    string             `json:"account_hex"`
	Intent     string             `json:"intent_digest_hex"`
	Keys       []profileKey       `json:"keys"`
	Signatures []profileSignature `json:"signatures"`
}
type profileKey struct {
	Scheme     uint32 `json:"scheme"`
	PublicKey  string `json:"public_key_hex"`
	Preimage   string `json:"commitment_preimage_hex"`
	Commitment string `json:"commitment_hex"`
}
type profileSignature struct {
	Name      string `json:"name"`
	Scheme    uint32 `json:"scheme"`
	Role      byte   `json:"role"`
	PublicKey string `json:"public_key_hex"`
	Message   string `json:"message_hex"`
	Digest    string `json:"digest_hex"`
	Signature string `json:"signature_hex"`
}

func profileHex(t testing.TB, value string) []byte {
	t.Helper()
	result, err := hex.DecodeString(value)
	require.NoError(t, err)
	return result
}

func loadProfile(t testing.TB) profileFixture {
	t.Helper()
	data, err := os.ReadFile("testdata/account-signatures-v1.json")
	require.NoError(t, err)
	var fixture profileFixture
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	require.NoError(t, decoder.Decode(&fixture))
	require.Equal(t, uint32(1), fixture.Version)
	require.Len(t, fixture.Keys, 2)
	require.Len(t, fixture.Signatures, 3)
	return fixture
}

func parseProfileSecpKey(key []byte) (*secp.PublicKey, error) {
	if len(key) != 33 || (key[0] != 2 && key[0] != 3) {
		return nil, errProfileInput
	}
	parsed, err := secp.ParsePubKey(key)
	if err != nil || !bytes.Equal(parsed.SerializeCompressed(), key) {
		return nil, errProfileInput
	}
	return parsed, nil
}

func profileKeyValid(scheme uint32, key []byte) bool {
	switch scheme {
	case edApprovalScheme:
		return len(key) == ed25519.PublicKeySize
	case secpAccountScheme:
		_, err := parseProfileSecpKey(key)
		return err == nil
	default:
		return false
	}
}

func profileCommitment(scheme uint32, chain, account, key []byte) ([]byte, []byte, error) {
	if len(chain) == 0 || len(chain) > 32 || len(account) != 32 || !profileKeyValid(scheme, key) {
		return nil, nil, errProfileInput
	}
	out := append([]byte("MX-ACCOUNT-KEY-v1"), accountScope)
	out = binary.BigEndian.AppendUint16(out, uint16(len(chain)))
	out = append(out, chain...)
	out = append(out, account...)
	out = binary.BigEndian.AppendUint32(out, scheme)
	out = binary.BigEndian.AppendUint16(out, uint16(len(key)))
	out = append(out, key...)
	digest := sha3.Sum512(out)
	return out, digest[:], nil
}

func profileMessage(scheme uint32, role byte, intent []byte) ([]byte, error) {
	if len(intent) != 64 || (role != approvalRole && role != possessionRole) ||
		(scheme != secpAccountScheme && scheme != edApprovalScheme) ||
		(scheme == edApprovalScheme && role != approvalRole) {
		return nil, errProfileInput
	}
	out := append([]byte("MX-ACCOUNT-SIGN-v1"), accountScope, role)
	out = binary.BigEndian.AppendUint32(out, scheme)
	return append(out, intent...), nil
}

func verifyProfile(scheme uint32, role byte, key, intent, signature []byte) bool {
	if len(signature) != 64 {
		return false
	}
	message, err := profileMessage(scheme, role, intent)
	if err != nil {
		return false
	}
	if scheme == edApprovalScheme {
		if len(key) != ed25519.PublicKeySize {
			return false
		}
		public, keyErr := signing.NewKeyGenerator(nodeEd25519.NewEd25519()).PublicKeyFromByteArray(key)
		if keyErr != nil {
			return false
		}
		return (&singlesig.Ed25519Signer{}).Verify(public, message, signature) == nil
	}
	var r, s secp.ModNScalar
	if r.SetByteSlice(signature[:32]) || s.SetByteSlice(signature[32:]) || r.IsZero() || s.IsZero() || s.IsOverHalfOrder() {
		return false
	}
	public, err := parseProfileSecpKey(key)
	if err != nil {
		return false
	}
	digest := sha256.Sum256(message)
	return ecdsa.NewSignature(&r, &s).Verify(digest[:], public)
}

func TestAccountProfileVectors(t *testing.T) {
	t.Parallel()
	fixture := loadProfile(t)
	chain, account := profileHex(t, fixture.Chain), profileHex(t, fixture.Account)
	for _, key := range fixture.Keys {
		preimage, digest, err := profileCommitment(key.Scheme, chain, account, profileHex(t, key.PublicKey))
		require.NoError(t, err)
		require.Equal(t, profileHex(t, key.Preimage), preimage)
		require.Equal(t, profileHex(t, key.Commitment), digest)
	}
	for _, vector := range fixture.Signatures {
		t.Run(vector.Name, func(t *testing.T) {
			intent := profileHex(t, fixture.Intent)
			message, err := profileMessage(vector.Scheme, vector.Role, intent)
			require.NoError(t, err)
			require.Equal(t, profileHex(t, vector.Message), message)
			if vector.Scheme == secpAccountScheme {
				digest := sha256.Sum256(message)
				require.Equal(t, profileHex(t, vector.Digest), digest[:])
			} else {
				require.Empty(t, vector.Digest)
				require.True(t, ed25519.Verify(profileHex(t, vector.PublicKey), message, profileHex(t, vector.Signature)))
			}
			require.True(t, verifyProfile(vector.Scheme, vector.Role, profileHex(t, vector.PublicKey), intent, profileHex(t, vector.Signature)))
		})
	}
}

func TestAccountProfileRejections(t *testing.T) {
	t.Parallel()
	fixture := loadProfile(t)
	vector := fixture.Signatures[1]
	require.Equal(t, secpAccountScheme, vector.Scheme)
	key, intent, signature := profileHex(t, vector.PublicKey), profileHex(t, fixture.Intent), profileHex(t, vector.Signature)
	order := secp.Params().N.FillBytes(make([]byte, 32))
	changed := append([]byte(nil), intent...)
	changed[0] ^= 1
	highS := append([]byte(nil), signature...)
	var scalar secp.ModNScalar
	require.False(t, scalar.SetByteSlice(signature[32:]))
	scalar.Negate()
	scalar.PutBytesUnchecked(highS[32:])
	var r, lowS secp.ModNScalar
	require.False(t, r.SetByteSlice(signature[:32]))
	require.False(t, lowS.SetByteSlice(signature[32:]))
	parsed, err := secp.ParsePubKey(key)
	require.NoError(t, err)
	cases := []struct {
		name                   string
		scheme                 uint32
		role                   byte
		key, intent, signature []byte
	}{
		{"unknown_scheme", 42, vector.Role, key, intent, signature},
		{"wrong_scheme", edApprovalScheme, vector.Role, key, intent, signature},
		{"wrong_role", secpAccountScheme, possessionRole, key, intent, signature},
		{"unknown_role", secpAccountScheme, 0, key, intent, signature},
		{"changed_intent", secpAccountScheme, vector.Role, key, changed, signature},
		{"short_intent", secpAccountScheme, vector.Role, key, intent[:63], signature},
		{"long_intent", secpAccountScheme, vector.Role, key, append(append([]byte(nil), intent...), 0), signature},
		{"nil_key", secpAccountScheme, vector.Role, nil, intent, signature},
		{"different_key", secpAccountScheme, vector.Role, secp.PrivKeyFromBytes([]byte{2}).PubKey().SerializeCompressed(), intent, signature},
		{"nil_signature", secpAccountScheme, vector.Role, key, intent, nil},
		{"uncompressed_key", secpAccountScheme, vector.Role, parsed.SerializeUncompressed(), intent, signature},
		{"invalid_point", secpAccountScheme, vector.Role, append([]byte{2}, bytes.Repeat([]byte{255}, 32)...), intent, signature},
		{"invalid_prefix", secpAccountScheme, vector.Role, append([]byte{4}, key[1:]...), intent, signature},
		{"zero_r", secpAccountScheme, vector.Role, key, intent, append(make([]byte, 32), signature[32:]...)},
		{"zero_s", secpAccountScheme, vector.Role, key, intent, append(append([]byte(nil), signature[:32]...), make([]byte, 32)...)},
		{"r_equals_order", secpAccountScheme, vector.Role, key, intent, append(append([]byte(nil), order...), signature[32:]...)},
		{"s_equals_order", secpAccountScheme, vector.Role, key, intent, append(append([]byte(nil), signature[:32]...), order...)},
		{"high_s", secpAccountScheme, vector.Role, key, intent, highS},
		{"der_signature", secpAccountScheme, vector.Role, key, intent, ecdsa.NewSignature(&r, &lowS).Serialize()},
		{"short_signature", secpAccountScheme, vector.Role, key, intent, signature[:63]},
		{"long_signature", secpAccountScheme, vector.Role, key, intent, append(append([]byte(nil), signature...), 0)},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			require.False(t, verifyProfile(test.scheme, test.role, test.key, test.intent, test.signature))
		})
	}
	// The mathematically valid high-S twin is rejected by the profile, not by ECDSA.
	message, err := profileMessage(secpAccountScheme, vector.Role, intent)
	require.NoError(t, err)
	digest := sha256.Sum256(message)
	require.True(t, ecdsa.NewSignature(&r, &scalar).Verify(digest[:], parsed))
	ed := fixture.Signatures[0]
	require.False(t, verifyProfile(ed.Scheme, possessionRole, profileHex(t, ed.PublicKey), intent, profileHex(t, ed.Signature)))
	require.False(t, verifyProfile(ed.Scheme, ed.Role, profileHex(t, ed.PublicKey), changed, profileHex(t, ed.Signature)))
}

func TestAccountProfileCommitmentBinding(t *testing.T) {
	t.Parallel()
	f := loadProfile(t)
	key := profileHex(t, f.Keys[1].PublicKey)
	chain, account := profileHex(t, f.Chain), profileHex(t, f.Account)
	_, original, err := profileCommitment(secpAccountScheme, chain, account, key)
	require.NoError(t, err)
	changedAccount := append([]byte(nil), account...)
	changedAccount[0] ^= 1
	otherKey := secp.PrivKeyFromBytes([]byte{2}).PubKey().SerializeCompressed()
	for _, c := range []struct{ chain, account, key []byte }{{[]byte("other-chain"), account, key}, {chain, changedAccount, key}, {chain, account, otherKey}} {
		_, digest, err := profileCommitment(secpAccountScheme, c.chain, c.account, c.key)
		require.NoError(t, err)
		require.NotEqual(t, original, digest)
	}
	for _, c := range []struct {
		scheme              uint32
		chain, account, key []byte
	}{
		{0, chain, account, key}, {secpAccountScheme, nil, account, key},
		{secpAccountScheme, make([]byte, 33), account, key}, {secpAccountScheme, chain, account[:31], key},
		{secpAccountScheme, chain, append(append([]byte(nil), account...), 0), key},
		{secpAccountScheme, chain, account, nil}, {edApprovalScheme, chain, account, nil},
	} {
		_, _, err := profileCommitment(c.scheme, c.chain, c.account, c.key)
		require.ErrorIs(t, err, errProfileInput)
	}
	for _, size := range []int{1, 32} {
		_, digest, err := profileCommitment(secpAccountScheme, bytes.Repeat([]byte{'a'}, size), account, key)
		require.NoError(t, err)
		require.Len(t, digest, 64)
	}
}

func TestAccountProfileEd25519Rejections(t *testing.T) {
	t.Parallel()
	fixture := loadProfile(t)
	v := fixture.Signatures[0]
	key, intent, signature := profileHex(t, v.PublicKey), profileHex(t, fixture.Intent), profileHex(t, v.Signature)
	noncanonicalS := append([]byte(nil), signature...)
	copy(noncanonicalS[32:], bytes.Repeat([]byte{255}, 32))
	for _, test := range []struct {
		name           string
		key, signature []byte
	}{
		{"empty_key", nil, signature},
		{"short_key", key[:31], signature},
		{"long_key", append(append([]byte(nil), key...), 0), signature},
		{"small_order_key", make([]byte, 32), signature},
		{"noncanonical_key", bytes.Repeat([]byte{255}, 32), signature},
		{"empty_signature", key, nil},
		{"short_signature", key, signature[:63]},
		{"long_signature", key, append(append([]byte(nil), signature...), 0)},
		{"noncanonical_s", key, noncanonicalS},
	} {
		t.Run(test.name, func(t *testing.T) {
			require.False(t, verifyProfile(v.Scheme, v.Role, test.key, intent, test.signature))
		})
	}
}

func TestAccountProfileSecpPrehashAndRole(t *testing.T) {
	t.Parallel()
	fixture := loadProfile(t)
	intent := profileHex(t, fixture.Intent)
	private := secp.PrivKeyFromBytes([]byte{6})
	key := private.PubKey().SerializeCompressed()
	require.Equal(t, byte(3), key[0])
	message, err := profileMessage(secpAccountScheme, approvalRole, intent)
	require.NoError(t, err)
	digest := sha256.Sum256(message)
	doubleHash := sha256.Sum256(digest[:])
	for _, test := range []struct {
		name   string
		input  []byte
		accept bool
	}{
		{"single_hash_odd_key", digest[:], true},
		{"missing_hash", message, false},
		{"double_hash", doubleHash[:], false},
	} {
		t.Run(test.name, func(t *testing.T) {
			sig := ecdsa.Sign(private, test.input)
			r, s := sig.R(), sig.S()
			rBytes, sBytes := r.Bytes(), s.Bytes()
			encoded := append(rBytes[:], sBytes[:]...)
			require.Equal(t, test.accept, verifyProfile(secpAccountScheme, approvalRole, key, intent, encoded))
		})
	}
	possession := fixture.Signatures[2]
	require.False(t, verifyProfile(possession.Scheme, approvalRole, profileHex(t, possession.PublicKey), intent, profileHex(t, possession.Signature)))
}

func TestAccountProfileMessageMutations(t *testing.T) {
	t.Parallel()
	fixture := loadProfile(t)
	for _, v := range fixture.Signatures {
		t.Run(v.Name, func(t *testing.T) {
			key, intent, signature := profileHex(t, v.PublicKey), profileHex(t, fixture.Intent), profileHex(t, v.Signature)
			for i := range intent {
				changed := append([]byte(nil), intent...)
				changed[i] ^= 1
				require.False(t, verifyProfile(v.Scheme, v.Role, key, changed, signature), "intent byte %d", i)
			}
			for i := range signature {
				changed := append([]byte(nil), signature...)
				changed[i] ^= 1
				require.False(t, verifyProfile(v.Scheme, v.Role, key, intent, changed), "signature byte %d", i)
			}
			message, err := profileMessage(v.Scheme, v.Role, intent)
			require.NoError(t, err)
			for i := 0; i < len(message)-64; i++ {
				changed := append([]byte(nil), message...)
				changed[i] ^= 1
				if v.Scheme == edApprovalScheme {
					require.False(t, ed25519.Verify(key, changed, signature), "prefix byte %d", i)
				} else {
					var r, scalar secp.ModNScalar
					require.False(t, r.SetByteSlice(signature[:32]))
					require.False(t, scalar.SetByteSlice(signature[32:]))
					public, err := secp.ParsePubKey(key)
					require.NoError(t, err)
					digest := sha256.Sum256(changed)
					require.False(t, ecdsa.NewSignature(&r, &scalar).Verify(digest[:], public), "prefix byte %d", i)
				}
			}
		})
	}
}

func FuzzAccountProfileRejectionSafety(f *testing.F) {
	fixture := loadProfile(f)
	for _, v := range fixture.Signatures {
		f.Add(v.Scheme, v.Role, profileHex(f, v.PublicKey), profileHex(f, fixture.Intent), profileHex(f, v.Signature))
	}
	f.Add(uint32(0), byte(0), []byte{}, []byte{}, []byte{})
	f.Fuzz(func(t *testing.T, scheme uint32, role byte, key, intent, signature []byte) {
		accepted := verifyProfile(scheme, role, key, intent, signature)
		if accepted {
			require.Len(t, signature, 64)
			require.Len(t, intent, 64)
			require.True(t, profileKeyValid(scheme, key))
		}
	})
}
