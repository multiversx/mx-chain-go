//go:build accountcryptotest

package accountAuthentication

import (
	"bytes"
	standardEd "crypto/ed25519"
	"crypto/sha256"
	"math"
	"math/big"
	"sync"
	"testing"

	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-go/common"
	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/config"
	cryptoFactory "github.com/multiversx/mx-chain-go/factory/crypto"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/state/accounts"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	"github.com/multiversx/mx-chain-go/testscommon/guardianMocks"
	testTrie "github.com/multiversx/mx-chain-go/testscommon/trie"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type authFixture struct {
	authorizer    *authorizer
	account       state.UserAccountHandler
	legacy        standardEd.PrivateKey
	first, second *secp.PrivateKey
	guardians     *guardianMocks.GuardedAccountHandlerStub
}

func newAuthFixture(t *testing.T) authFixture {
	t.Helper()
	seed := make([]byte, 32)
	for i := range seed {
		seed[i] = byte(i)
	}
	private := standardEd.NewKeyFromSeed(seed)
	address := private.Public().(standardEd.PublicKey)
	account, err := accounts.NewUserAccount(address, &testTrie.DataTrieTrackerStub{}, &testTrie.TrieLeafParserStub{})
	require.NoError(t, err)
	registry, err := cryptoFactory.NewAccountSignatureRegistry(config.EnableEpochs{
		AccountKeyRegistrationEnableEpoch: 10, AccountConfiguredKeyEnforceEpoch: 20,
		AccountSignatureSchemesByEpoch: []config.AccountSignatureSchemesConfig{{EnableEpoch: 0}, {EnableEpoch: 10, Schemes: []string{"account-secp256k1-test-v1"}}, {EnableEpoch: 30}},
	})
	require.NoError(t, err)
	flags := &enableEpochsHandlerMock.EnableEpochsHandlerStub{IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
		return (flag == common.AccountKeyRegistrationFlag && epoch >= 10) || (flag == common.AccountConfiguredKeyEnforceFlag && epoch >= 20)
	}}
	guardians := &guardianMocks.GuardedAccountHandlerStub{}
	chainID := []byte("T")
	a, err := NewAuthorizer(registry, flags, guardians, chainID)
	require.NoError(t, err)
	chainID[0] = 'X'
	return authFixture{authorizer: a, account: account, legacy: private, first: secp.PrivKeyFromBytes([]byte{1}), second: secp.PrivKeyFromBytes([]byte{2}), guardians: guardians}
}

func (f authFixture) update(t *testing.T, epoch uint32, current, target *secp.PrivateKey) *transaction.Transaction {
	t.Helper()
	version, _, _ := state.GetAccountAuthentication(f.account)
	tx := &transaction.Transaction{
		Nonce: f.account.GetNonce(), Value: big.NewInt(0), SndAddr: bytes.Clone(f.account.AddressBytes()), RcvAddr: bytes.Clone(f.account.AddressBytes()),
		ChainID: []byte("T"), Version: transaction.AccountAuthenticationTransactionVersion, GasPrice: 1000000000, GasLimit: 1000000,
		Authentication: &transaction.AccountAuthentication{
			FormatVersion: 1, PolicyVersion: version, Operation: transaction.AccountOperationUpdate,
			SchemeID: uint32(cryptoCommon.AccountEd25519ApprovalScheme), PublicKey: bytes.Clone(f.account.AddressBytes()),
			RequestedSchemeID: uint32(cryptoCommon.AccountSecp256k1TestScheme), RequestedPublicKey: target.PubKey().SerializeCompressed(),
		},
	}
	if epoch >= 20 {
		tx.Authentication.SchemeID = uint32(cryptoCommon.AccountSecp256k1TestScheme)
		tx.Authentication.PublicKey = current.PubKey().SerializeCompressed()
	}
	f.sign(t, tx, current, target)
	return tx
}

func (f authFixture) sign(t *testing.T, tx *transaction.Transaction, current, target *secp.PrivateKey) {
	t.Helper()
	approval, possession, err := tx.AccountAuthenticationSigningData()
	require.NoError(t, err)
	if tx.Authentication.SchemeID == uint32(cryptoCommon.AccountEd25519ApprovalScheme) {
		tx.Authentication.Signature = standardEd.Sign(f.legacy, approval)
	} else {
		tx.Authentication.Signature = signSecp(current, approval)
	}
	if len(possession) != 0 {
		tx.Authentication.PossessionSignature = signSecp(target, possession)
	}
}

func signSecp(key *secp.PrivateKey, message []byte) []byte {
	digest := sha256.Sum256(message)
	signature := ecdsa.Sign(key, digest[:])
	r, s := signature.R(), signature.S()
	result := make([]byte, 64)
	r.PutBytesUnchecked(result[:32])
	s.PutBytesUnchecked(result[32:])
	return result
}

func (f authFixture) install(t *testing.T, version uint64, key *secp.PrivateKey) {
	t.Helper()
	commitment, err := transaction.AccountKeyCommitment([]byte("T"), f.account.AddressBytes(), uint32(cryptoCommon.AccountSecp256k1TestScheme), key.PubKey().SerializeCompressed())
	require.NoError(t, err)
	require.NoError(t, f.account.(state.AccountAuthenticationHandler).SetAccountAuthentication(version, uint32(cryptoCommon.AccountSecp256k1TestScheme), commitment))
}

func TestAuthorizerTransitionAndReplacement(t *testing.T) {
	t.Parallel()
	f := newAuthFixture(t)
	tx := f.update(t, 10, nil, f.first)
	_, err := f.authorizer.Authorize(tx, f.account, 9)
	require.ErrorIs(t, err, ErrAuthenticationDisabled)
	commitment, err := f.authorizer.Authorize(tx, f.account, 10)
	require.NoError(t, err)
	require.Len(t, commitment, 64)
	version, _, _ := state.GetAccountAuthentication(f.account)
	require.Zero(t, version)
	f.install(t, 1, f.first)
	_, err = f.authorizer.Authorize(tx, f.account, 10)
	require.ErrorIs(t, err, ErrInvalidAuthority)
	replacement := f.update(t, 19, nil, f.second)
	_, err = f.authorizer.Authorize(replacement, f.account, 19)
	require.NoError(t, err)
	_, err = f.authorizer.Authorize(replacement, f.account, 20)
	require.ErrorIs(t, err, ErrConfiguredKeyRequired)
	replacement = f.update(t, 20, f.first, f.second)
	_, err = f.authorizer.Authorize(replacement, f.account, 20)
	require.NoError(t, err)
	f.install(t, 2, f.second)
	stale := f.update(t, 20, f.first, f.first)
	_, err = f.authorizer.Authorize(stale, f.account, 20)
	require.ErrorIs(t, err, ErrInvalidAuthority)
	normal := f.update(t, 20, f.second, f.first)
	normal.Authentication.Operation = transaction.AccountOperationNormal
	normal.Authentication.RequestedSchemeID = 0
	normal.Authentication.RequestedPublicKey = nil
	normal.Authentication.PossessionSignature = nil
	f.sign(t, normal, f.second, nil)
	result, err := f.authorizer.Authorize(normal, f.account, 20)
	require.NoError(t, err)
	require.Nil(t, result)
	_, err = f.authorizer.Authorize(normal, f.account, 19)
	require.ErrorIs(t, err, ErrInvalidAuthority)
	_, err = f.authorizer.Authorize(normal, f.account, 30)
	require.ErrorIs(t, err, ErrConfiguredKeyRequired)
}

func TestAuthorizerRejectsBadRegistrationWithoutChangingState(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		change func(*authFixture, *transaction.Transaction)
	}{
		{"wrong_approval", func(_ *authFixture, tx *transaction.Transaction) { tx.Authentication.Signature[0] ^= 1 }},
		{"wrong_possession", func(_ *authFixture, tx *transaction.Transaction) { tx.Authentication.PossessionSignature[0] ^= 1 }},
		{"role_swap", func(_ *authFixture, tx *transaction.Transaction) {
			tx.Authentication.Signature, tx.Authentication.PossessionSignature = tx.Authentication.PossessionSignature, tx.Authentication.Signature
		}},
		{"network_replay", func(_ *authFixture, tx *transaction.Transaction) { tx.ChainID = []byte("X") }},
		{"wrong_account", func(_ *authFixture, tx *transaction.Transaction) {
			tx.SndAddr[0] ^= 1
			tx.RcvAddr = bytes.Clone(tx.SndAddr)
		}},
		{"wrong_public_key", func(_ *authFixture, tx *transaction.Transaction) { tx.Authentication.PublicKey[0] ^= 1 }},
		{"nonce_tamper", func(_ *authFixture, tx *transaction.Transaction) { tx.Nonce++ }},
		{"fee_tamper", func(_ *authFixture, tx *transaction.Transaction) { tx.GasLimit++ }},
		{"target_substitution", func(f *authFixture, tx *transaction.Transaction) {
			tx.Authentication.RequestedPublicKey = f.second.PubKey().SerializeCompressed()
		}},
		{"unknown_target", func(_ *authFixture, tx *transaction.Transaction) { tx.Authentication.RequestedSchemeID = 42 }},
		{"wrong_version", func(_ *authFixture, tx *transaction.Transaction) { tx.Authentication.PolicyVersion++ }},
		{"wrong_format", func(_ *authFixture, tx *transaction.Transaction) { tx.Authentication.FormatVersion++ }},
		{"legacy_signature", func(_ *authFixture, tx *transaction.Transaction) { tx.Signature = []byte{1} }},
		{"guardian", func(_ *authFixture, tx *transaction.Transaction) { tx.GuardianAddr = make([]byte, 32) }},
		{"relayer", func(_ *authFixture, tx *transaction.Transaction) { tx.RelayerAddr = make([]byte, 32) }},
		{"pending_guardian", func(f *authFixture, _ *transaction.Transaction) {
			f.guardians.HasPendingGuardianCalled = func(state.UserAccountHandler) bool { return true }
		}},
		{"active_guardian", func(f *authFixture, _ *transaction.Transaction) {
			f.guardians.HasActiveGuardianCalled = func(state.UserAccountHandler) bool { return true }
		}},
		{"guarded_account", func(f *authFixture, _ *transaction.Transaction) {
			f.account.SetCodeMetadata((&vmcommon.CodeMetadata{Guarded: true}).ToBytes())
		}},
		{"nonce_overflow", func(f *authFixture, _ *transaction.Transaction) { f.account.IncreaseNonce(math.MaxUint64) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAuthFixture(t)
			tx := f.update(t, 10, nil, f.first)
			tc.change(&f, tx)
			beforeNonce, beforeBalance := f.account.GetNonce(), f.account.GetBalance()
			result, err := f.authorizer.Authorize(tx, f.account, 10)
			require.Error(t, err)
			require.Nil(t, result)
			version, scheme, commitment := state.GetAccountAuthentication(f.account)
			require.Zero(t, version)
			require.Zero(t, scheme)
			require.Nil(t, commitment)
			require.Equal(t, beforeNonce, f.account.GetNonce())
			require.Equal(t, beforeBalance, f.account.GetBalance())
		})
	}
}

func TestAuthorizerLegacyAndUnsupportedOperations(t *testing.T) {
	t.Parallel()
	f := newAuthFixture(t)
	_, err := f.authorizer.Authorize(nil, f.account, 10)
	require.Error(t, err)
	_, err = f.authorizer.Authorize(f.update(t, 10, nil, f.first), nil, 10)
	require.ErrorIs(t, err, ErrInvalidAuthority)
	legacy := &transaction.Transaction{}
	_, err = f.authorizer.Authorize(legacy, f.account, 19)
	require.NoError(t, err)
	_, err = f.authorizer.Authorize(legacy, f.account, 20)
	require.ErrorIs(t, err, ErrConfiguredKeyRequired)
	late := f.update(t, 20, f.first, f.second)
	_, err = f.authorizer.Authorize(late, f.account, 20)
	require.ErrorIs(t, err, ErrConfiguredKeyRequired)
	f.install(t, 1, f.first)
	noOp := f.update(t, 20, f.first, f.first)
	_, err = f.authorizer.Authorize(noOp, f.account, 20)
	require.ErrorIs(t, err, ErrInvalidKeyUpdate)
	for _, name := range []string{core.BuiltInFunctionSetGuardian, core.BuiltInFunctionGuardAccount, core.BuiltInFunctionUnGuardAccount} {
		legacy.Data = []byte(name + "@01")
		_, err = f.authorizer.Authorize(legacy, f.account, 19)
		require.ErrorIs(t, err, ErrUnsupportedAccount)
	}
	for _, name := range []string{core.RelayedTransaction, core.RelayedTransactionV2, core.BuiltInFunctionGuardAccount} {
		tx := f.update(t, 20, f.first, f.second)
		tx.Authentication.Operation = transaction.AccountOperationNormal
		tx.Authentication.RequestedSchemeID = 0
		tx.Authentication.RequestedPublicKey = nil
		tx.Authentication.PossessionSignature = nil
		tx.Data = []byte(name + "@01")
		f.sign(t, tx, f.first, nil)
		_, err = f.authorizer.Authorize(tx, f.account, 20)
		require.ErrorIs(t, err, ErrUnsupportedAccount)
	}
}

func TestAuthorizerConstructorDependencies(t *testing.T) {
	t.Parallel()
	f := newAuthFixture(t)
	for _, tc := range []struct {
		registry  cryptoCommon.AccountSignatureRegistry
		epochs    common.EnableEpochsHandler
		guardians *guardianMocks.GuardedAccountHandlerStub
		chain     []byte
		reason    string
	}{
		{nil, f.authorizer.epochs, f.guardians, []byte("T"), "nil signature registry"},
		{f.authorizer.registry, nil, f.guardians, []byte("T"), "nil enable epochs handler"},
		{f.authorizer.registry, f.authorizer.epochs, nil, []byte("T"), "nil guardian checker"},
		{f.authorizer.registry, f.authorizer.epochs, f.guardians, nil, "chain ID length must be 1..32 bytes"},
		{f.authorizer.registry, f.authorizer.epochs, f.guardians, make([]byte, 33), "chain ID length must be 1..32 bytes"},
	} {
		a, err := NewAuthorizer(tc.registry, tc.epochs, tc.guardians, tc.chain)
		require.ErrorIs(t, err, ErrInvalidDependencies)
		require.ErrorContains(t, err, tc.reason)
		require.Nil(t, a)
	}
	_, err := NewAuthorizer(f.authorizer.registry, enableEpochsHandlerMock.NewEnableEpochsHandlerStubWithNoFlagsDefined(), f.guardians, []byte("T"))
	require.Error(t, err)
	var nilAuthorizer *authorizer
	require.True(t, nilAuthorizer.IsInterfaceNil())
	require.False(t, f.authorizer.IsInterfaceNil())
}

type accountWithoutAuthentication struct{ state.UserAccountHandler }

type accountWithAuthenticationRecord struct {
	state.UserAccountHandler
	version    uint64
	scheme     uint32
	commitment []byte
}

func (a *accountWithAuthenticationRecord) GetAccountAuthentication() (uint64, uint32, []byte) {
	return a.version, a.scheme, bytes.Clone(a.commitment)
}

func (a *accountWithAuthenticationRecord) SetAccountAuthentication(uint64, uint32, []byte) error {
	return state.ErrInvalidAccountAuthenticationChange
}

func TestAuthorizerRejectsUnsupportedAndCorruptAccountState(t *testing.T) {
	t.Parallel()
	f := newAuthFixture(t)
	tx := f.update(t, 10, nil, f.first)
	_, err := f.authorizer.Authorize(tx, &accountWithoutAuthentication{f.account}, 10)
	require.ErrorIs(t, err, ErrUnsupportedAccount)
	for _, tc := range []struct {
		name       string
		version    uint64
		scheme     uint32
		commitment []byte
	}{
		{"empty_version_with_key", 0, 1, make([]byte, 64)},
		{"missing_scheme", 1, 0, make([]byte, 64)},
		{"missing_commitment", 1, 1, nil},
		{"short_commitment", 1, 1, make([]byte, 63)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := &accountWithAuthenticationRecord{f.account, tc.version, tc.scheme, tc.commitment}
			tx.Authentication.PolicyVersion = tc.version
			_, err = f.authorizer.Authorize(tx, account, 10)
			require.ErrorIs(t, err, ErrInvalidAuthority)
		})
	}
	account := &accountWithAuthenticationRecord{f.account, math.MaxUint64, uint32(cryptoCommon.AccountSecp256k1TestScheme), make([]byte, 64)}
	tx.Authentication.PolicyVersion = math.MaxUint64
	_, err = f.authorizer.Authorize(tx, account, 10)
	require.ErrorIs(t, err, ErrInvalidKeyUpdate)

	scAddress := make([]byte, 32)
	scAddress[8] = 5
	sc, err := accounts.NewUserAccount(scAddress, &testTrie.DataTrieTrackerStub{}, &testTrie.TrieLeafParserStub{})
	require.NoError(t, err)
	tx.SndAddr, tx.RcvAddr = scAddress, scAddress
	tx.Authentication.PublicKey = scAddress
	tx.Authentication.PolicyVersion = 0
	_, err = f.authorizer.Authorize(tx, sc, 10)
	require.ErrorIs(t, err, ErrUnsupportedAccount)
}

func TestAuthorizerRejectsConfiguredSignatureForgery(t *testing.T) {
	t.Parallel()
	f := newAuthFixture(t)
	f.install(t, 1, f.first)
	tx := f.update(t, 20, f.first, f.second)
	approval, _, err := tx.AccountAuthenticationSigningData()
	require.NoError(t, err)
	tx.Authentication.Signature = signSecp(f.second, approval)
	_, err = f.authorizer.Authorize(tx, f.account, 20)
	require.Error(t, err)
	require.Error(t, f.authorizer.verify(42, nil, nil, nil))
}

func TestAuthorizerConcurrentReadOnlyVerification(t *testing.T) {
	t.Parallel()
	f := newAuthFixture(t)
	f.install(t, 1, f.first)
	tx := f.update(t, 20, f.first, f.second)
	var workers sync.WaitGroup
	for range 8 {
		workers.Go(func() {
			for range 10 {
				commitment, err := f.authorizer.Authorize(tx, f.account, 20)
				assert.NoError(t, err)
				assert.Len(t, commitment, 64)
			}
		})
	}
	workers.Wait()
	version, _, _ := state.GetAccountAuthentication(f.account)
	require.Equal(t, uint64(1), version)
}

func TestVerifySignaturesIndependentOfSourcePolicy(t *testing.T) {
	f := newAuthFixture(t)
	registration := f.update(t, 10, nil, f.first)
	require.NoError(t, f.authorizer.VerifySignatures(registration))
	_, err := f.authorizer.CheckAuthority(registration, f.account, 9)
	require.ErrorIs(t, err, ErrAuthenticationDisabled)
	require.NoError(t, f.authorizer.VerifySignatures(registration))
	f.install(t, 1, f.first)
	rotation := f.update(t, 20, f.first, f.second)
	require.NoError(t, f.authorizer.VerifySignatures(rotation))
	_, err = f.authorizer.CheckAuthority(rotation, f.account, 30)
	require.ErrorIs(t, err, ErrConfiguredKeyRequired)
	require.NoError(t, f.authorizer.VerifySignatures(rotation))
	rotation.Authentication.Signature[0] ^= 1
	require.Error(t, f.authorizer.VerifySignatures(rotation))
	rotation.Authentication.Signature[0] ^= 1
	rotation.Authentication.PossessionSignature[0] ^= 1
	require.Error(t, f.authorizer.VerifySignatures(rotation))
	require.Error(t, f.authorizer.VerifySignatures(nil))
	require.Error(t, f.authorizer.VerifySignatures(&transaction.Transaction{}))
	registration.ChainID = []byte("X")
	require.ErrorIs(t, f.authorizer.VerifySignatures(registration), ErrInvalidAuthority)
}

func TestCheckAuthorityLegacyMissingSenderAtActivation(t *testing.T) {
	f := newAuthFixture(t)
	tx := &transaction.Transaction{RelayerAddr: []byte("relayer")}
	_, err := f.authorizer.CheckAuthority(tx, nil, 19)
	require.NoError(t, err)
	_, err = f.authorizer.CheckAuthority(tx, nil, 20)
	require.ErrorIs(t, err, ErrConfiguredKeyRequired)
}

func TestPolicyPreflightAccountRequirement(t *testing.T) {
	f := newAuthFixture(t)
	registration := f.update(t, 10, nil, f.first)
	required, err := f.authorizer.CheckPolicy(registration, 9)
	require.False(t, required)
	require.ErrorIs(t, err, ErrAuthenticationDisabled)
	required, err = f.authorizer.CheckPolicy(registration, 10)
	require.True(t, required)
	require.NoError(t, err)
	legacy := &transaction.Transaction{}
	required, err = f.authorizer.CheckPolicy(legacy, 19)
	require.False(t, required)
	require.NoError(t, err)
	legacy.Data = []byte("SetGuardian@key")
	required, err = f.authorizer.CheckPolicy(legacy, 19)
	require.True(t, required)
	require.NoError(t, err)
	required, err = f.authorizer.CheckPolicy(legacy, 20)
	require.False(t, required)
	require.ErrorIs(t, err, ErrConfiguredKeyRequired)
	_, err = f.authorizer.CheckPolicy(nil, 20)
	require.ErrorIs(t, err, transaction.ErrInvalidAccountAuthentication)
}

func TestUnsupportedPossessionSchemeRejectedBeforeApprovalSignature(t *testing.T) {
	f := newAuthFixture(t)
	tx := f.update(t, 10, nil, f.first)
	tx.Authentication.Signature[0] ^= 1
	tx.Authentication.RequestedSchemeID = 123
	require.ErrorIs(t, f.authorizer.VerifySignatures(tx), cryptoFactory.ErrUnsupportedAccountSignatureScheme)
}
