//go:build accountcryptotest

package node_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/sha256"
	"math/big"
	"strings"
	"testing"

	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	coreHash "github.com/multiversx/mx-chain-core-go/hashing/sha256"
	"github.com/multiversx/mx-chain-core-go/marshal"
	"github.com/multiversx/mx-chain-crypto-go/signing"
	cryptoEd "github.com/multiversx/mx-chain-crypto-go/signing/ed25519"
	"github.com/multiversx/mx-chain-crypto-go/signing/ed25519/singlesig"
	"github.com/multiversx/mx-chain-go/common"
	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/config"
	cryptoFactory "github.com/multiversx/mx-chain-go/factory/crypto"
	"github.com/multiversx/mx-chain-go/node"
	"github.com/multiversx/mx-chain-go/node/mock"
	nodeMockFactory "github.com/multiversx/mx-chain-go/node/mock/factory"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/accountAuthentication"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/state/accounts"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	stateMock "github.com/multiversx/mx-chain-go/testscommon/state"
	"github.com/multiversx/mx-chain-go/testscommon/trie"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/stretchr/testify/require"
)

type admissionFixture struct {
	node         *node.Node
	components   *nodeMockFactory.CoreComponentsMock
	shard        *mock.ShardCoordinatorMock
	account      state.AccountAuthenticationHandler
	epoch        uint32
	lookupErr    error
	legacy       ed25519.PrivateKey
	unregistered ed25519.PrivateKey
	registration *transaction.Transaction
}

type admissionKey struct {
	profile string
	scheme  cryptoCommon.SignatureSchemeID
	public  []byte
	sign    func([]byte) []byte
}

func secpAdmissionKey(seed byte) *admissionKey {
	key := secp.PrivKeyFromBytes([]byte{seed})
	return &admissionKey{
		profile: "account-secp256k1-test-v1", scheme: cryptoCommon.AccountSecp256k1TestScheme,
		public: key.PubKey().SerializeCompressed(), sign: func(msg []byte) []byte { return signAccountMessage(key, msg) },
	}
}

func mlDSA44AdmissionKey(t *testing.T) *admissionKey {
	t.Helper()
	key, err := mldsa.GenerateKey(mldsa.MLDSA44())
	require.NoError(t, err)
	return &admissionKey{
		profile: "account-mldsa44-test-v1", scheme: cryptoCommon.AccountMLDSA44TestScheme,
		public: key.PublicKey().Bytes(), sign: func(msg []byte) []byte {
			signature, signErr := key.Sign(nil, msg, nil)
			require.NoError(t, signErr)
			return signature
		},
	}
}

func newAdmissionFixture(t *testing.T, key *admissionKey) *admissionFixture {
	t.Helper()
	fixture := &admissionFixture{epoch: 9, shard: &mock.ShardCoordinatorMock{}}
	flags := &enableEpochsHandlerMock.EnableEpochsHandlerStub{
		GetCurrentEpochCalled: func() uint32 { return fixture.epoch },
		IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, at uint32) bool {
			return (flag == common.AccountKeyRegistrationFlag && at >= 10) ||
				(flag == common.AccountConfiguredKeyEnforceFlag && at >= 20)
		},
	}
	coreComponents := getDefaultCoreComponents()
	coreComponents.Hash = coreHash.NewSha256()
	coreComponents.IntMarsh = &marshal.GogoProtoMarshalizer{}
	coreComponents.EnableEpochsHandlerField = flags
	cryptoComponents := getDefaultCryptoComponents()
	cryptoComponents.TxKeyGen = signing.NewKeyGenerator(cryptoEd.NewEd25519())
	cryptoComponents.TxSig = &singlesig.Ed25519Signer{}
	registry, err := cryptoFactory.NewAccountSignatureRegistry(config.EnableEpochs{
		AccountSchemeTransitions: []config.AccountSchemeTransition{{Scheme: key.profile, RegistrationEpoch: 10, EnforcementEpoch: 20}}})
	require.NoError(t, err)
	cryptoComponents.AccountRegistry = registry
	legacy := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{7}, 32))
	address := []byte(legacy.Public().(ed25519.PublicKey))
	account, err := accounts.NewUserAccount(address, &trie.DataTrieTrackerStub{}, &trie.TrieLeafParserStub{})
	require.NoError(t, err)
	require.NoError(t, account.AddToBalance(big.NewInt(1000000)))
	fixture.unregistered = ed25519.NewKeyFromSeed(bytes.Repeat([]byte{8}, ed25519.SeedSize))
	other, err := accounts.NewUserAccount(fixture.unregistered.Public().(ed25519.PublicKey), &trie.DataTrieTrackerStub{}, &trie.TrieLeafParserStub{})
	require.NoError(t, err)
	require.NoError(t, other.AddToBalance(account.GetBalance()))
	stateComponents := getDefaultStateComponents()
	stateComponents.AccountsAPI = &stateMock.AccountsStub{GetExistingAccountCalled: func(addr []byte) (vmcommon.AccountHandler, error) {
		if fixture.lookupErr != nil {
			return nil, fixture.lookupErr
		}

		if bytes.Equal(addr, other.AddressBytes()) {
			return other, nil
		}
		return account, nil
	}}
	bootstrap := getDefaultBootstrapComponents()
	bootstrap.ShCoordinator = fixture.shard
	processComponents := getDefaultProcessComponents()
	processComponents.ShardCoord = bootstrap.ShCoordinator
	n, err := node.NewNode(node.WithAddressSignatureSize(64), node.WithCoreComponents(coreComponents), node.WithCryptoComponents(cryptoComponents),
		node.WithStateComponents(stateComponents), node.WithBootstrapComponents(bootstrap), node.WithProcessComponents(processComponents))
	require.NoError(t, err)
	fixture.node, fixture.components, fixture.account = n, coreComponents, account
	fixture.legacy = legacy
	fixture.registration = fixture.signedTransaction(t, nil, key)
	return fixture
}

func (f *admissionFixture) signedTransaction(t *testing.T, current, target *admissionKey) *transaction.Transaction {
	t.Helper()
	address := []byte(f.legacy.Public().(ed25519.PublicKey))
	auth := &transaction.AccountAuthentication{
		FormatVersion: transaction.AccountAuthenticationFormatVersion,
		Operation:     transaction.AccountOperationNormal,
		SchemeID:      uint32(cryptoCommon.AccountEd25519ApprovalScheme), PublicKey: address,
	}
	tx := &transaction.Transaction{
		Value: big.NewInt(0), SndAddr: address, RcvAddr: address, ChainID: []byte(f.components.ChainID()),
		Version: transaction.AccountAuthenticationTransactionVersion, GasPrice: 1, GasLimit: 1000000, Authentication: auth,
	}
	if current != nil {
		auth.SchemeID = uint32(current.scheme)
		auth.PublicKey = current.public
	}
	if target != nil {
		auth.Operation = transaction.AccountOperationUpdate
		auth.RequestedSchemeID = uint32(target.scheme)
		auth.RequestedPublicKey = target.public
	} else {
		tx.RcvAddr = f.unregistered.Public().(ed25519.PublicKey)
		tx.Value = big.NewInt(1)
	}
	approval, possession, err := tx.AccountAuthenticationSigningData()
	require.NoError(t, err)
	if current == nil {
		tx.Signature = ed25519.Sign(f.legacy, approval)
	} else {
		tx.Signature = current.sign(approval)
	}
	if target != nil {
		auth.PossessionSignature = target.sign(possession)
	}
	return tx
}

func (f *admissionFixture) installKey(t *testing.T) {
	t.Helper()
	tx := f.registration
	scheme := tx.Authentication.RequestedSchemeID
	commitment, err := transaction.AccountKeyCommitment(tx.ChainID, tx.SndAddr, scheme, tx.Authentication.RequestedPublicKey)
	require.NoError(t, err)
	require.NoError(t, f.account.SetAccountAuthentication(scheme, commitment))
}

func signAccountMessage(key *secp.PrivateKey, message []byte) []byte {
	digest := sha256.Sum256(message)
	signature := ecdsa.Sign(key, digest[:])
	r, s := signature.R(), signature.S()
	result := make([]byte, 64)
	r.PutBytesUnchecked(result[:32])
	s.PutBytesUnchecked(result[32:])
	return result
}

func TestNodeAccountAuthenticationAdmissionAndSimulation(t *testing.T) {
	fixture := newAdmissionFixture(t, secpAdmissionKey(1))
	n, tx, coreComponents := fixture.node, fixture.registration, fixture.components
	require.ErrorIs(t, n.ValidateTransaction(nil), process.ErrNilTransaction)
	require.ErrorIs(t, n.ValidateTransactionForSimulation(nil, false), process.ErrNilTransaction)
	address, legacy := tx.SndAddr, fixture.legacy
	require.ErrorIs(t, n.ValidateTransaction(tx), accountAuthentication.ErrAuthenticationDisabled)
	fixture.epoch = 10
	require.NoError(t, n.ValidateTransaction(tx))
	require.NoError(t, n.ValidateTransactionForSimulation(tx, false))
	tx.Signature[0] ^= 1
	require.Error(t, n.ValidateTransactionForSimulation(tx, false))
	tx.Signature[0] ^= 1
	tx.Authentication.PossessionSignature[0] ^= 1
	require.Error(t, n.ValidateTransactionForSimulation(tx, false))
	tx.Authentication.PossessionSignature[0] ^= 1
	fixture.lookupErr = state.ErrAccNotFound
	require.ErrorIs(t, n.ValidateTransactionForSimulation(tx, false), process.ErrAccountNotFound)
	require.ErrorIs(t, n.ValidateTransaction(tx), process.ErrAccountNotFound)
	legacyTx := &transaction.Transaction{Value: big.NewInt(0), SndAddr: address, RcvAddr: address, ChainID: tx.ChainID,
		Version: 1, Signature: []byte("simulation signature")}
	require.NoError(t, n.ValidateTransactionForSimulation(legacyTx, false))
	legacyTx.Data = []byte(core.BuiltInFunctionSetGuardian + "@" + strings.Repeat("01", 32) + "@01")
	legacyMessage, err := legacyTx.GetDataForSigning(coreComponents.AddressPubKeyConverter(), coreComponents.TxMarshalizer(), coreComponents.TxSignHasher())
	require.NoError(t, err)
	legacyTx.Signature = ed25519.Sign(legacy, legacyMessage)
	for _, at := range []uint32{9, 10, 19} {
		fixture.epoch = at
		require.NoError(t, n.ValidateTransactionForSimulation(legacyTx, false))
		require.NoError(t, n.ValidateTransactionForSimulation(legacyTx, true))
		require.ErrorIs(t, n.ValidateTransaction(legacyTx), process.ErrInsufficientFunds)
		legacyTx.Signature[0] ^= 1
		require.Error(t, n.ValidateTransactionForSimulation(legacyTx, true))
		require.NoError(t, n.ValidateTransactionForSimulation(legacyTx, false))
		legacyTx.Signature[0] ^= 1
	}
	fixture.lookupErr = nil
	fixture.installKey(t)
	require.ErrorIs(t, n.ValidateTransactionForSimulation(legacyTx, false), accountAuthentication.ErrUnsupportedAccount)
	require.ErrorIs(t, n.ValidateTransactionForSimulation(legacyTx, true), accountAuthentication.ErrUnsupportedAccount)
	fixture.lookupErr = state.ErrAccNotFound
	fixture.epoch = 20
	require.ErrorIs(t, n.ValidateTransactionForSimulation(legacyTx, false), accountAuthentication.ErrConfiguredKeyRequired)
	fixture.lookupErr = nil
	require.ErrorIs(t, n.ValidateTransactionForSimulation(legacyTx, false), accountAuthentication.ErrConfiguredKeyRequired)
	require.ErrorIs(t, n.ValidateTransaction(tx), accountAuthentication.ErrConfiguredKeyRequired)
}
