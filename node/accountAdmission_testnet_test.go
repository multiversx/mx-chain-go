//go:build accountcryptotest

package node_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"errors"
	"math/big"
	"strings"
	"testing"

	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-core-go/marshal"
	"github.com/multiversx/mx-chain-crypto-go/signing"
	cryptoEd "github.com/multiversx/mx-chain-crypto-go/signing/ed25519"
	"github.com/multiversx/mx-chain-crypto-go/signing/ed25519/singlesig"
	"github.com/multiversx/mx-chain-go/common"
	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/config"
	cryptoFactory "github.com/multiversx/mx-chain-go/factory/crypto"
	"github.com/multiversx/mx-chain-go/node"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/accountAuthentication"
	"github.com/multiversx/mx-chain-go/state/accounts"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	stateMock "github.com/multiversx/mx-chain-go/testscommon/state"
	"github.com/multiversx/mx-chain-go/testscommon/trie"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/stretchr/testify/require"
)

func TestNodeAccountAuthenticationAdmissionAndSimulation(t *testing.T) {
	epoch := uint32(9)
	flags := &enableEpochsHandlerMock.EnableEpochsHandlerStub{
		GetCurrentEpochCalled: func() uint32 { return epoch },
		IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, at uint32) bool {
			return (flag == common.AccountKeyRegistrationFlag && at >= 10) ||
				(flag == common.AccountConfiguredKeyEnforceFlag && at >= 20)
		},
	}
	coreComponents := getDefaultCoreComponents()
	coreComponents.IntMarsh = &marshal.GogoProtoMarshalizer{}
	coreComponents.EnableEpochsHandlerField = flags
	cryptoComponents := getDefaultCryptoComponents()
	cryptoComponents.TxKeyGen = signing.NewKeyGenerator(cryptoEd.NewEd25519())
	cryptoComponents.TxSig = &singlesig.Ed25519Signer{}
	registry, err := cryptoFactory.NewAccountSignatureRegistry(config.EnableEpochs{
		AccountKeyRegistrationEnableEpoch: 10, AccountConfiguredKeyEnforceEpoch: 20,
		AccountSignatureSchemesByEpoch: []config.AccountSignatureSchemesConfig{{EnableEpoch: 0},
			{EnableEpoch: 10, Schemes: []string{"account-secp256k1-test-v1"}}},
	})
	require.NoError(t, err)
	cryptoComponents.AccountRegistry = registry
	legacy := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{7}, 32))
	address := []byte(legacy.Public().(ed25519.PublicKey))
	key := secp.PrivKeyFromBytes([]byte{1})
	account, err := accounts.NewUserAccount(address, &trie.DataTrieTrackerStub{}, &trie.TrieLeafParserStub{})
	require.NoError(t, err)
	require.NoError(t, account.AddToBalance(big.NewInt(1000000)))
	missing := false
	stateComponents := getDefaultStateComponents()
	stateComponents.AccountsAPI = &stateMock.AccountsStub{GetExistingAccountCalled: func([]byte) (vmcommon.AccountHandler, error) {
		if missing {
			return nil, errors.New("missing account")
		}
		return account, nil
	}}
	bootstrap := getDefaultBootstrapComponents()
	processComponents := getDefaultProcessComponents()
	processComponents.ShardCoord = bootstrap.ShCoordinator
	n, err := node.NewNode(node.WithCoreComponents(coreComponents), node.WithCryptoComponents(cryptoComponents),
		node.WithStateComponents(stateComponents), node.WithBootstrapComponents(bootstrap), node.WithProcessComponents(processComponents))
	require.NoError(t, err)
	tx := &transaction.Transaction{Value: big.NewInt(0), SndAddr: address, RcvAddr: address, ChainID: []byte(coreComponents.ChainID()),
		Version: transaction.AccountAuthenticationTransactionVersion, GasPrice: 1, GasLimit: 1000000,
		Authentication: &transaction.AccountAuthentication{FormatVersion: 1, Operation: transaction.AccountOperationUpdate,
			SchemeID: uint32(cryptoCommon.AccountEd25519ApprovalScheme), PublicKey: address,
			RequestedSchemeID: uint32(cryptoCommon.AccountSecp256k1TestScheme), RequestedPublicKey: key.PubKey().SerializeCompressed()},
	}
	approval, possession, err := tx.AccountAuthenticationSigningData()
	require.NoError(t, err)
	tx.Authentication.Signature = ed25519.Sign(legacy, approval)
	digest := sha256.Sum256(possession)
	signature := ecdsa.Sign(key, digest[:])
	r, s := signature.R(), signature.S()
	tx.Authentication.PossessionSignature = make([]byte, 64)
	r.PutBytesUnchecked(tx.Authentication.PossessionSignature[:32])
	s.PutBytesUnchecked(tx.Authentication.PossessionSignature[32:])
	require.ErrorIs(t, n.ValidateTransaction(tx), accountAuthentication.ErrAuthenticationDisabled)
	epoch = 10
	require.NoError(t, n.ValidateTransaction(tx))
	require.NoError(t, n.ValidateTransactionForSimulation(tx, false))
	tx.Authentication.Signature[0] ^= 1
	require.Error(t, n.ValidateTransactionForSimulation(tx, false))
	tx.Authentication.Signature[0] ^= 1
	tx.Authentication.PossessionSignature[0] ^= 1
	require.Error(t, n.ValidateTransactionForSimulation(tx, false))
	tx.Authentication.PossessionSignature[0] ^= 1
	missing = true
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
		epoch = at
		require.NoError(t, n.ValidateTransactionForSimulation(legacyTx, false))
		require.NoError(t, n.ValidateTransactionForSimulation(legacyTx, true))
		require.ErrorIs(t, n.ValidateTransaction(legacyTx), process.ErrInsufficientFunds)
		legacyTx.Signature[0] ^= 1
		require.Error(t, n.ValidateTransactionForSimulation(legacyTx, true))
		require.NoError(t, n.ValidateTransactionForSimulation(legacyTx, false))
		legacyTx.Signature[0] ^= 1
	}
	missing = false
	commitment, err := transaction.AccountKeyCommitment(tx.ChainID, address, uint32(cryptoCommon.AccountSecp256k1TestScheme), key.PubKey().SerializeCompressed())
	require.NoError(t, err)
	require.NoError(t, account.SetAccountAuthentication(1, uint32(cryptoCommon.AccountSecp256k1TestScheme), commitment))
	require.ErrorIs(t, n.ValidateTransactionForSimulation(legacyTx, false), accountAuthentication.ErrUnsupportedAccount)
	require.ErrorIs(t, n.ValidateTransactionForSimulation(legacyTx, true), accountAuthentication.ErrUnsupportedAccount)
	missing = true
	epoch = 20
	require.ErrorIs(t, n.ValidateTransactionForSimulation(legacyTx, false), accountAuthentication.ErrConfiguredKeyRequired)
	missing = false
	require.ErrorIs(t, n.ValidateTransactionForSimulation(legacyTx, false), accountAuthentication.ErrConfiguredKeyRequired)
	require.ErrorIs(t, n.ValidateTransaction(tx), accountAuthentication.ErrConfiguredKeyRequired)
}
