package accountAuthentication

import (
	"bytes"
	"errors"
	"fmt"
	"math"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	crypto "github.com/multiversx/mx-chain-crypto-go"
	"github.com/multiversx/mx-chain-crypto-go/signing"
	"github.com/multiversx/mx-chain-crypto-go/signing/ed25519"
	"github.com/multiversx/mx-chain-crypto-go/signing/ed25519/singlesig"
	"github.com/multiversx/mx-chain-go/common"
	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/state"
)

const maxAccountAuthenticationChainIDBytes = 32

var ErrInvalidDependencies = errors.New("invalid account authorizer dependencies")
var ErrAuthenticationDisabled = errors.New("account authentication is not enabled")
var ErrConfiguredKeyRequired = errors.New("configured account key is required")
var ErrUnsupportedAccount = errors.New("account authentication does not support this account or operation")
var ErrInvalidAuthority = errors.New("invalid account signing authority")
var ErrInvalidKeyUpdate = errors.New("invalid account key update")

type authorizer struct {
	registry   cryptoCommon.AccountSignatureRegistry
	epochs     common.EnableEpochsHandler
	guardians  process.GuardianChecker
	chainID    []byte
	legacyKeys crypto.KeyGenerator
}

var _ process.AccountAuthorizer = (*authorizer)(nil)

func NewAuthorizer(registry cryptoCommon.AccountSignatureRegistry, epochs common.EnableEpochsHandler, guardians process.GuardianChecker, chainID []byte) (*authorizer, error) {
	if check.IfNil(registry) {
		return nil, fmt.Errorf("%w: nil signature registry", ErrInvalidDependencies)
	}
	if check.IfNil(epochs) {
		return nil, fmt.Errorf("%w: nil enable epochs handler", ErrInvalidDependencies)
	}
	if check.IfNil(guardians) {
		return nil, fmt.Errorf("%w: nil guardian checker", ErrInvalidDependencies)
	}
	if len(chainID) == 0 || len(chainID) > maxAccountAuthenticationChainIDBytes {
		return nil, fmt.Errorf("%w: chain ID length must be 1..%d bytes", ErrInvalidDependencies, maxAccountAuthenticationChainIDBytes)
	}
	if err := core.CheckHandlerCompatibility(epochs, []core.EnableEpochFlag{common.AccountKeyRegistrationFlag, common.AccountConfiguredKeyEnforceFlag}); err != nil {
		return nil, err
	}
	return &authorizer{
		registry:   registry,
		epochs:     epochs,
		guardians:  guardians,
		chainID:    bytes.Clone(chainID),
		legacyKeys: signing.NewKeyGenerator(ed25519.NewEd25519()),
	}, nil
}

func (a *authorizer) Authorize(tx *transaction.Transaction, account state.UserAccountHandler, epoch uint32) ([]byte, error) {
	target, err := a.CheckAuthority(tx, account, epoch)
	if err != nil {
		return nil, err
	}
	if tx.Authentication != nil {
		if err = a.VerifySignatures(tx); err != nil {
			return nil, err
		}
	}
	return target, nil
}

// CheckPolicy checks epoch/scheme rules and reports whether account state is needed.
func (a *authorizer) CheckPolicy(tx *transaction.Transaction, epoch uint32) (bool, error) {
	if tx == nil {
		return false, transaction.ErrInvalidAccountAuthentication
	}
	enforced := a.epochs.IsFlagEnabledInEpoch(common.AccountConfiguredKeyEnforceFlag, epoch)
	if tx.Authentication == nil {
		if enforced {
			return false, ErrConfiguredKeyRequired
		}
		return isGuardianOperation(tx.Data), nil
	}
	if !a.epochs.IsFlagEnabledInEpoch(common.AccountKeyRegistrationFlag, epoch) {
		return false, ErrAuthenticationDisabled
	}
	if err := tx.CheckAccountAuthenticationIntegrity(); err != nil {
		return false, err
	}
	if !bytes.Equal(tx.ChainID, a.chainID) {
		return false, ErrInvalidAuthority
	}
	auth := tx.Authentication
	if !enforced {
		if auth.Operation != transaction.AccountOperationUpdate || auth.SchemeID != uint32(cryptoCommon.AccountEd25519ApprovalScheme) || !bytes.Equal(auth.PublicKey, tx.SndAddr) {
			return false, ErrInvalidAuthority
		}
	} else if auth.PolicyVersion == 0 || !a.registry.IsAllowedForAccounts(cryptoCommon.SignatureSchemeID(auth.SchemeID), epoch) {
		return false, ErrConfiguredKeyRequired
	}
	if auth.Operation == transaction.AccountOperationUpdate && (auth.PolicyVersion == math.MaxUint64 || !a.registry.IsAllowedForAccounts(cryptoCommon.SignatureSchemeID(auth.RequestedSchemeID), epoch)) {
		return false, ErrInvalidKeyUpdate
	}
	return true, nil
}

// CheckAuthority applies source-shard policy without verifying signatures.
func (a *authorizer) CheckAuthority(tx *transaction.Transaction, account state.UserAccountHandler, epoch uint32) ([]byte, error) {
	if _, err := a.CheckPolicy(tx, epoch); err != nil {
		return nil, err
	}
	if tx.Authentication == nil {
		version, _, _ := state.GetAccountAuthentication(account)
		if version != 0 && isGuardianOperation(tx.Data) {
			return nil, ErrUnsupportedAccount
		}
		return nil, nil
	}
	if check.IfNil(account) || !bytes.Equal(account.AddressBytes(), tx.SndAddr) {
		return nil, ErrInvalidAuthority
	}
	if core.IsSmartContractAddress(tx.SndAddr) || account.IsGuarded() ||
		a.guardians.HasActiveGuardian(account) || a.guardians.HasPendingGuardian(account) || unsupportedOperation(tx.Data) {
		return nil, ErrUnsupportedAccount
	}
	auth := tx.Authentication
	if account.GetNonce() == math.MaxUint64 {
		return nil, ErrInvalidAuthority
	}
	if _, ok := account.(state.AccountAuthenticationHandler); !ok {
		return nil, ErrUnsupportedAccount
	}
	version, scheme, commitment := state.GetAccountAuthentication(account)
	if auth.PolicyVersion != version || !state.IsValidAccountAuthentication(version, scheme, commitment) {
		return nil, ErrInvalidAuthority
	}
	if err := a.validateCurrentAuthority(tx, epoch, scheme, commitment); err != nil {
		return nil, err
	}
	return a.validateKeyUpdate(tx, scheme, commitment)
}

// VerifySignatures is independent of the current epoch and account state.
func (a *authorizer) VerifySignatures(tx *transaction.Transaction) error {
	if err := tx.CheckAccountAuthenticationIntegrity(); err != nil {
		return err
	}
	if !bytes.Equal(tx.ChainID, a.chainID) {
		return ErrInvalidAuthority
	}
	auth := tx.Authentication
	var possessionVerifier cryptoCommon.AccountSignatureVerifier
	if auth.Operation == transaction.AccountOperationUpdate {
		var err error
		possessionVerifier, err = a.registry.GetAccountVerifier(cryptoCommon.SignatureSchemeID(auth.RequestedSchemeID))
		if err != nil {
			return err
		}
	}
	approval, possession, err := tx.AccountAuthenticationSigningData()
	if err != nil {
		return err
	}
	if err = a.verifyApproval(tx, approval); err != nil {
		return err
	}
	if auth.Operation == transaction.AccountOperationUpdate {
		return possessionVerifier.Verify(auth.RequestedPublicKey, possession, auth.PossessionSignature)
	}
	return nil
}

func (a *authorizer) validateCurrentAuthority(tx *transaction.Transaction, epoch uint32, scheme uint32, commitment []byte) error {
	if !a.epochs.IsFlagEnabledInEpoch(common.AccountConfiguredKeyEnforceFlag, epoch) {
		return nil
	}
	auth := tx.Authentication
	if scheme != auth.SchemeID {
		return ErrConfiguredKeyRequired
	}
	provided, err := transaction.AccountKeyCommitment(tx.ChainID, tx.SndAddr, scheme, auth.PublicKey)
	if err != nil || !bytes.Equal(provided, commitment) {
		return ErrInvalidAuthority
	}
	return nil
}

func (a *authorizer) validateKeyUpdate(tx *transaction.Transaction, scheme uint32, commitment []byte) ([]byte, error) {
	auth := tx.Authentication
	if auth.Operation != transaction.AccountOperationUpdate {
		return nil, nil
	}
	target, err := transaction.AccountKeyCommitment(tx.ChainID, tx.SndAddr, auth.RequestedSchemeID, auth.RequestedPublicKey)
	if err != nil || (scheme == auth.RequestedSchemeID && bytes.Equal(target, commitment)) {
		return nil, ErrInvalidKeyUpdate
	}
	return target, nil
}

func (a *authorizer) verifyApproval(tx *transaction.Transaction, approval []byte) error {
	auth := tx.Authentication
	if auth.SchemeID != uint32(cryptoCommon.AccountEd25519ApprovalScheme) {
		return a.verify(auth.SchemeID, auth.PublicKey, approval, tx.Signature)
	}
	public, err := a.legacyKeys.PublicKeyFromByteArray(auth.PublicKey)
	if err != nil {
		return err
	}
	return (&singlesig.Ed25519Signer{}).Verify(public, approval, tx.Signature)
}

func (a *authorizer) verify(scheme uint32, key, message, signature []byte) error {
	verifier, err := a.registry.GetAccountVerifier(cryptoCommon.SignatureSchemeID(scheme))
	if err != nil {
		return err
	}
	return verifier.Verify(key, message, signature)
}

func isGuardianOperation(data []byte) bool {
	name, _, _ := bytes.Cut(data, []byte{'@'})
	return isGuardianOperationName(name)
}

func isGuardianOperationName(name []byte) bool {
	return string(name) == core.BuiltInFunctionSetGuardian || string(name) == core.BuiltInFunctionGuardAccount || string(name) == core.BuiltInFunctionUnGuardAccount
}

func unsupportedOperation(data []byte) bool {
	name, _, _ := bytes.Cut(data, []byte{'@'})
	return isGuardianOperationName(name) || string(name) == core.RelayedTransaction || string(name) == core.RelayedTransactionV2
}

func (a *authorizer) IsInterfaceNil() bool { return a == nil }
