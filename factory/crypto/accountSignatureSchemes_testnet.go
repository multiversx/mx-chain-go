//go:build accountcryptotest

package crypto

import (
	"bytes"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"

	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/config"
)

const (
	accountSecp256k1TestProfile   = "account-secp256k1-test-v1"
	accountSigningDomain          = "MX-ACCOUNT-SIGN-v1"
	accountApprovalRole           = 1
	accountPossessionRole         = 2
	accountSigningScopeOffset     = len(accountSigningDomain)
	accountSigningRoleOffset      = accountSigningScopeOffset + 1
	accountSigningSchemeOffset    = accountSigningRoleOffset + 1
	accountSigningSchemeIDBytes   = 4
	accountSigningDigestOffset    = accountSigningSchemeOffset + accountSigningSchemeIDBytes
	accountSigningMessageSize     = accountSigningDigestOffset + sha512.Size
	accountSecp256k1ScalarSize    = secp.PrivKeyBytesLen
	accountSecp256k1SignatureSize = 2 * accountSecp256k1ScalarSize
)

func accountSchemeByName(name string) (cryptoCommon.SignatureSchemeID, cryptoCommon.AccountSignatureVerifier, error) {
	if name != accountSecp256k1TestProfile {
		return 0, nil, ErrUnsupportedAccountSignatureScheme
	}
	return cryptoCommon.AccountSecp256k1TestScheme, accountSecp256k1Verifier{}, nil
}

// NewAccountSignatureRegistryForTests keeps synthetic schemes out of the node's resolver.
func NewAccountSignatureRegistryForTests(entries []config.AccountSchemeTransition, resolveExtra schemeResolver) (*accountSignatureRegistry, error) {
	return newAccountRegistry(entries, func(name string) (cryptoCommon.SignatureSchemeID, cryptoCommon.AccountSignatureVerifier, error) {
		id, verifier, err := accountSchemeByName(name)
		if err == ErrUnsupportedAccountSignatureScheme && resolveExtra != nil {
			return resolveExtra(name)
		}
		return id, verifier, err
	})
}

type accountSecp256k1Verifier struct{}

func (accountSecp256k1Verifier) Verify(key, message, signature []byte) error {
	if len(key) != secp.PubKeyBytesLenCompressed || (key[0] != secp.PubKeyFormatCompressedEven && key[0] != secp.PubKeyFormatCompressedOdd) ||
		len(signature) != accountSecp256k1SignatureSize || len(message) != accountSigningMessageSize {
		return cryptoCommon.ErrInvalidAccountSignature
	}
	if !bytes.Equal(message[:accountSigningScopeOffset], []byte(accountSigningDomain)) ||
		message[accountSigningScopeOffset] != byte(cryptoCommon.AccountSignatureScope) ||
		(message[accountSigningRoleOffset] != accountApprovalRole && message[accountSigningRoleOffset] != accountPossessionRole) ||
		binary.BigEndian.Uint32(message[accountSigningSchemeOffset:accountSigningDigestOffset]) != uint32(cryptoCommon.AccountSecp256k1TestScheme) {
		return cryptoCommon.ErrInvalidAccountSignature
	}
	public, err := secp.ParsePubKey(key)
	if err != nil || !bytes.Equal(public.SerializeCompressed(), key) {
		return cryptoCommon.ErrInvalidAccountSignature
	}
	var r, s secp.ModNScalar
	if r.SetByteSlice(signature[:accountSecp256k1ScalarSize]) || s.SetByteSlice(signature[accountSecp256k1ScalarSize:]) || r.IsZero() || s.IsZero() || s.IsOverHalfOrder() {
		return cryptoCommon.ErrInvalidAccountSignature
	}
	digest := sha256.Sum256(message)
	if !ecdsa.NewSignature(&r, &s).Verify(digest[:], public) {
		return cryptoCommon.ErrInvalidAccountSignature
	}
	return nil
}
