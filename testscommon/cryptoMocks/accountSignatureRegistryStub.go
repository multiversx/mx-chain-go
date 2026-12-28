package cryptoMocks

import (
	"errors"

	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
)

type AccountSignatureRegistryStub struct{}

func (s *AccountSignatureRegistryStub) AccountSchemes(uint32) (cryptoCommon.SignatureSchemeID, cryptoCommon.SignatureSchemeID) {
	return cryptoCommon.AccountEd25519ApprovalScheme, 0
}
func (s *AccountSignatureRegistryStub) GetAccountVerifier(cryptoCommon.SignatureSchemeID) (cryptoCommon.AccountSignatureVerifier, error) {
	return nil, errors.New("no account schemes in this fixture")
}
func (s *AccountSignatureRegistryStub) IsInterfaceNil() bool { return s == nil }
