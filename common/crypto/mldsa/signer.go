package mldsa

import (
	"crypto/mldsa"
	"errors"
)

var errInvalidEncodingSize = errors.New("invalid ML-DSA-44 public key or signature size")

type Signer interface {
	Sign(privateKeySeed, message []byte) ([]byte, error)
	Verify(publicKey, message, signature []byte) error
}

type MLDSA44Signer struct{}

var _ Signer = MLDSA44Signer{}

func (MLDSA44Signer) Sign(privateKeySeed, message []byte) ([]byte, error) {
	key, err := mldsa.NewPrivateKey(mldsa.MLDSA44(), privateKeySeed)
	if err != nil {
		return nil, err
	}

	return key.Sign(nil, message, nil)
}

func (MLDSA44Signer) Verify(publicKey, message, signature []byte) error {
	if len(publicKey) != mldsa.MLDSA44PublicKeySize || len(signature) != mldsa.MLDSA44SignatureSize {
		return errInvalidEncodingSize
	}

	key, err := mldsa.NewPublicKey(mldsa.MLDSA44(), publicKey)
	if err != nil {
		return err
	}

	return mldsa.Verify(key, message, signature, nil)
}
