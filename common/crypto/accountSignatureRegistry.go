package crypto

import "errors"

var ErrInvalidAccountSignature = errors.New("invalid account signature")

type SignatureScope uint8
type SignatureSchemeID uint32

const (
	AccountKeyCommitmentSize                       = 64
	AccountSignatureScope        SignatureScope    = 1
	ValidatorSignatureScope      SignatureScope    = 2
	CommunicationSignatureScope  SignatureScope    = 3
	AccountEd25519ApprovalScheme SignatureSchemeID = 0xffff0001
	AccountSecp256k1TestScheme   SignatureSchemeID = 0xffff0002
	AccountMLDSA44TestScheme     SignatureSchemeID = 0xffff0003
)

type AccountSignatureVerifier interface {
	Verify(publicKey, signingMessage, signature []byte) error
}

type AccountSignatureRegistry interface {
	AccountSchemes(sourceEpoch uint32) (active, registration SignatureSchemeID)
	GetAccountVerifier(scheme SignatureSchemeID) (AccountSignatureVerifier, error)
	IsInterfaceNil() bool
}
