//go:build !accountcryptotest

package crypto

import cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"

func accountSchemeByName(_ string) (cryptoCommon.SignatureSchemeID, cryptoCommon.AccountSignatureVerifier, error) {
	return 0, nil, ErrUnsupportedAccountSignatureScheme
}
