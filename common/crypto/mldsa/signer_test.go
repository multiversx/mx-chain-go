package mldsa

import (
	"bytes"
	"crypto/mldsa"
	"testing"
)

func testKey(t testing.TB) *mldsa.PrivateKey {
	t.Helper()
	key, err := mldsa.GenerateKey(mldsa.MLDSA44())
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestMLDSA44Interoperability(t *testing.T) {
	t.Parallel()
	var signer Signer = MLDSA44Signer{}
	key := testKey(t)
	message := []byte("account signature test")
	sig, err := signer.Sign(key.Bytes(), message)
	if err != nil {
		t.Fatal(err)
	}
	if err = mldsa.Verify(key.PublicKey(), message, sig, nil); err != nil {
		t.Fatal(err)
	}
	sig, err = key.Sign(nil, message, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = signer.Verify(key.PublicKey().Bytes(), message, sig); err != nil {
		t.Fatal(err)
	}
}

func TestMLDSA44InvalidInputs(t *testing.T) {
	t.Parallel()
	signer := MLDSA44Signer{}
	key := testKey(t)
	public := key.PublicKey().Bytes()
	msg := []byte("account signature test")
	for _, size := range []int{0, mldsa.PrivateKeySize - 1, mldsa.PrivateKeySize + 1} {
		if _, err := signer.Sign(make([]byte, size), msg); err == nil {
			t.Fatalf("accepted %d-byte seed", size)
		}
	}
	sig, err := signer.Sign(key.Bytes(), msg)
	if err != nil {
		t.Fatal(err)
	}
	changed := bytes.Clone(sig)
	changed[0] ^= 1
	for name, tc := range map[string]struct{ key, message, signature []byte }{
		"short key":           {public[1:], msg, sig},
		"long key":            {append(bytes.Clone(public), 0), msg, sig},
		"different key":       {testKey(t).PublicKey().Bytes(), msg, sig},
		"different message":   {public, msg[1:], sig},
		"short signature":     {public, msg, sig[1:]},
		"long signature":      {public, msg, append(bytes.Clone(sig), 0)},
		"different signature": {public, msg, changed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if signer.Verify(tc.key, tc.message, tc.signature) == nil {
				t.Fatal("unexpected success")
			}
		})
	}
}

func BenchmarkMLDSA44(b *testing.B) {
	signer := MLDSA44Signer{}
	key := testKey(b)
	seed, public := key.Bytes(), key.PublicKey().Bytes()
	message := make([]byte, 88)
	signature, err := signer.Sign(seed, message)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("SignFromSeed", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := signer.Sign(seed, message); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Verify", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := signer.Verify(public, message, signature); err != nil {
				b.Fatal(err)
			}
		}
	})
}
