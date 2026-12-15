//go:build accountcryptotest

package transaction_test

import (
	"bytes"
	"crypto/ed25519"
	"math/big"
	"testing"

	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/versioning"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-crypto-go/signing"
	cryptoEd "github.com/multiversx/mx-chain-crypto-go/signing/ed25519"
	"github.com/multiversx/mx-chain-crypto-go/signing/ed25519/singlesig"
	"github.com/multiversx/mx-chain-go/common"
	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/dataRetriever/shardedData"
	cryptoFactory "github.com/multiversx/mx-chain-go/factory/crypto"
	"github.com/multiversx/mx-chain-go/integrationTests"
	"github.com/multiversx/mx-chain-go/p2p"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/accountAuthentication"
	"github.com/multiversx/mx-chain-go/process/block/preprocess"
	"github.com/multiversx/mx-chain-go/process/dataValidators"
	"github.com/multiversx/mx-chain-go/process/interceptors"
	"github.com/multiversx/mx-chain-go/process/interceptors/processor"
	"github.com/multiversx/mx-chain-go/process/mock"
	"github.com/multiversx/mx-chain-go/process/smartContract"
	txproc "github.com/multiversx/mx-chain-go/process/transaction"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/storage/storageunit"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	"github.com/stretchr/testify/require"
)

func TestAccountAdmissionRegistrationActivationAndCachedAuthority(t *testing.T) {
	_, _, adb := integrationTests.GenerateAddressJournalAccountAccountsDB()
	t.Cleanup(func() { require.NoError(t, adb.Close()) })
	legacy := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{7}, 32))
	unregistered := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{8}, 32))
	for _, key := range []ed25519.PrivateKey{legacy, unregistered} {
		account, err := adb.LoadAccount(key.Public().(ed25519.PublicKey))
		require.NoError(t, err)
		require.NoError(t, account.(state.UserAccountHandler).AddToBalance(big.NewInt(1_000_000_000)))
		require.NoError(t, adb.SaveAccount(account))
	}
	_, err := adb.Commit()
	require.NoError(t, err)
	epoch := uint32(9)
	flags := &enableEpochsHandlerMock.EnableEpochsHandlerStub{
		GetCurrentEpochCalled: func() uint32 { return epoch },
		IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, at uint32) bool {
			return (flag == common.AccountKeyRegistrationFlag && at >= 10) ||
				(flag == common.AccountConfiguredKeyEnforceFlag && at >= 20)
		},
	}
	registry, err := cryptoFactory.NewAccountSignatureRegistry(config.EnableEpochs{
		AccountKeyRegistrationEnableEpoch: 10, AccountConfiguredKeyEnforceEpoch: 20,
		AccountSignatureSchemesByEpoch: []config.AccountSignatureSchemesConfig{
			{EnableEpoch: 0}, {EnableEpoch: 10, Schemes: []string{"account-secp256k1-test-v1"}}, {EnableEpoch: 30},
		},
	})
	require.NoError(t, err)
	args := createArgsForTxProcessor()
	args.Accounts = adb
	args.EnableEpochsHandler = flags
	args.AccountAuthenticationEpoch = flags.GetCurrentEpoch
	args.PubkeyConv = integrationTests.TestAddressPubkeyConverter
	args.TxVersionChecker = versioning.NewTxVersionChecker(1)
	args.AccountAuthorizer, err = accountAuthentication.NewAuthorizer(registry, flags, args.GuardianChecker, []byte("T"))
	require.NoError(t, err)
	executor, err := txproc.NewTxProcessor(args)
	require.NoError(t, err)
	canSelect := func(tx *transaction.Transaction, proposalEpoch uint32) bool {
		t.Helper()
		session, sessionErr := preprocess.NewSelectionSession(preprocess.ArgsSelectionSession{
			AccountsAdapter: adb, TransactionsProcessor: executor, TxVersionCheckerHandler: args.TxVersionChecker,
		})
		require.NoError(t, sessionErr)
		return session.IsAuthorizedForSelection(tx, proposalEpoch)
	}
	requested := false
	whitelist := &testscommon.WhiteListHandlerStub{
		IsWhiteListedCalled:           func(process.InterceptedData) bool { return requested },
		IsWhiteListedAtLeastOneCalled: func([][]byte) bool { return requested },
	}
	coordinator := mock.NewMultipleShardsCoordinatorMock()
	coordinator.CurrentShard = 0
	coordinator.ComputeIdCalled = func(address []byte) uint32 {
		if bytes.Equal(address, recvAddress) {
			return 1
		}
		return 0
	}
	validator, err := dataValidators.NewTxValidator(adb, coordinator, whitelist, args.PubkeyConv,
		args.TxVersionChecker, flags, 100, args.AccountAuthorizer)
	require.NoError(t, err)
	pool, err := shardedData.NewShardedData("account-admission", storageunit.CacheConfig{Capacity: 100, SizeInBytes: 1 << 20, Shards: 1})
	require.NoError(t, err)
	cache, err := storageunit.NewCache(storageunit.CacheConfig{Type: storageunit.LRUCache, Capacity: 100})
	require.NoError(t, err)
	verifier, err := interceptors.NewInterceptedDataVerifier(cache)
	require.NoError(t, err)
	directCache, err := storageunit.NewCache(storageunit.CacheConfig{Type: storageunit.LRUCache, Capacity: 100})
	require.NoError(t, err)
	admission, err := processor.NewTxInterceptorProcessor(&processor.ArgTxInterceptorProcessor{
		ShardedDataCache: pool, TxValidator: validator, DirectSentTransactionsCache: directCache,
	})
	require.NoError(t, err)
	intercept := func(tx *transaction.Transaction) *txproc.InterceptedTransaction {
		t.Helper()
		wire, marshalErr := integrationTests.TestMarshalizer.Marshal(tx)
		require.NoError(t, marshalErr)
		result, createErr := txproc.NewInterceptedTransaction(wire, integrationTests.TestMarshalizer,
			integrationTests.TestTxSignMarshalizer, integrationTests.TestHasher,
			signing.NewKeyGenerator(cryptoEd.NewEd25519()), &singlesig.Ed25519Signer{},
			args.PubkeyConv, coordinator, args.EconomicsFee, whitelist, smartContract.NewArgumentParser(),
			[]byte("T"), false, integrationTests.TestHasher, args.TxVersionChecker, flags, args.AccountAuthorizer)
		require.NoError(t, createErr)
		return result
	}
	policyVerifier, err := interceptors.NewTransactionPolicyVerifier(verifier, validator, whitelist, false)
	require.NoError(t, err)
	accept := func(tx *transaction.Transaction) error {
		intercepted := intercept(tx)
		if verifyErr := policyVerifier.Verify(intercepted, "transactions_0", p2p.Broadcast); verifyErr != nil {
			return verifyErr
		}
		if validateErr := admission.Validate(intercepted, "peer", p2p.Broadcast); validateErr != nil {
			return validateErr
		}
		saved, saveErr := admission.Save(intercepted, "peer", "transactions_0", p2p.Broadcast)
		if saveErr == nil && saved {
			verifier.MarkVerified(intercepted, p2p.Broadcast)
			require.True(t, pool.ShardDataStore(process.ShardCacherIdentifier(intercepted.SenderShardId(), intercepted.ReceiverShardId())).Has(intercepted.Hash()))
		}
		return saveErr
	}
	base := func(key ed25519.PrivateKey, nonce uint64) *transaction.Transaction {
		address := []byte(key.Public().(ed25519.PublicKey))
		return &transaction.Transaction{Nonce: nonce, SndAddr: address, RcvAddr: address, Value: big.NewInt(0),
			ChainID: []byte("T"), Version: 1, GasPrice: 1, GasLimit: 1000000}
	}
	legacyTx := func(key ed25519.PrivateKey, nonce uint64) *transaction.Transaction {
		tx := base(key, nonce)
		message, signErr := tx.GetDataForSigning(args.PubkeyConv, integrationTests.TestTxSignMarshalizer, integrationTests.TestHasher)
		require.NoError(t, signErr)
		tx.Signature = ed25519.Sign(key, message)
		return tx
	}
	first := secp.PrivKeyFromBytes([]byte{1})
	second := secp.PrivKeyFromBytes([]byte{2})
	update := func(key ed25519.PrivateKey, nonce, policy uint64) *transaction.Transaction {
		tx := base(key, nonce)
		tx.Version = transaction.AccountAuthenticationTransactionVersion
		tx.Authentication = &transaction.AccountAuthentication{FormatVersion: 1, PolicyVersion: policy,
			Operation: transaction.AccountOperationUpdate, SchemeID: uint32(cryptoCommon.AccountEd25519ApprovalScheme),
			PublicKey: tx.SndAddr, RequestedSchemeID: uint32(cryptoCommon.AccountSecp256k1TestScheme), RequestedPublicKey: first.PubKey().SerializeCompressed()}
		approval, possession, signErr := tx.AccountAuthenticationSigningData()
		require.NoError(t, signErr)
		tx.Authentication.Signature = ed25519.Sign(key, approval)
		tx.Authentication.PossessionSignature = signRegistrationSecp(first, possession)
		return tx
	}
	registration := update(legacy, 0, 0)
	require.False(t, canSelect(registration, 9))
	require.True(t, canSelect(registration, 10))
	require.ErrorIs(t, accept(registration), accountAuthentication.ErrAuthenticationDisabled)
	requested = true
	registrationData := intercept(registration)
	require.NoError(t, policyVerifier.Verify(registrationData, "transactions_0", p2p.Direct))
	require.NoError(t, admission.Validate(registrationData, "peer", p2p.Direct))
	savedRegistration, saveErr := admission.Save(registrationData, "peer", "transactions_0", p2p.Direct)
	require.NoError(t, saveErr)
	require.True(t, savedRegistration)
	_, err = executor.ProcessTransaction(registration)
	require.ErrorIs(t, err, accountAuthentication.ErrAuthenticationDisabled)
	require.ErrorIs(t, accept(registration), accountAuthentication.ErrAuthenticationDisabled)
	requested = false

	epoch = 10
	require.NoError(t, accept(registration))
	_, err = executor.ProcessTransaction(registration)
	require.NoError(t, err)
	registeredAccount, err := adb.GetExistingAccount(registration.SndAddr)
	require.NoError(t, err)
	policy, _, _ := state.GetAccountAuthentication(registeredAccount)
	require.Equal(t, uint64(1), policy)
	epoch = 19
	queuedRegistered := legacyTx(legacy, 1)
	queuedUnregistered := legacyTx(unregistered, 0)
	require.NoError(t, accept(queuedRegistered))
	require.NoError(t, accept(queuedUnregistered))
	epoch = 20
	requested = true
	for _, tx := range []*transaction.Transaction{queuedRegistered, queuedUnregistered} {
		require.NoError(t, executor.CheckSelectionAuthority(tx, nil, 19))
		require.ErrorIs(t, executor.CheckSelectionAuthority(tx, nil, 20), accountAuthentication.ErrConfiguredKeyRequired)
		require.True(t, canSelect(tx, 19))
		require.False(t, canSelect(tx, 20))
		require.NoError(t, verifier.Verify(intercept(tx), "transactions_0", p2p.Broadcast))
		require.ErrorIs(t, accept(tx), accountAuthentication.ErrConfiguredKeyRequired)
		_, err = executor.ProcessTransaction(tx)
		require.ErrorIs(t, err, accountAuthentication.ErrConfiguredKeyRequired)
		require.True(t, process.IsNotExecutableTransactionError(err))
	}
	require.Error(t, accept(update(unregistered, 0, 0)))
	requested = false
	configured := base(legacy, 1)
	configured.Version = transaction.AccountAuthenticationTransactionVersion
	configured.Authentication = &transaction.AccountAuthentication{FormatVersion: 1, PolicyVersion: 1,
		Operation: transaction.AccountOperationNormal, SchemeID: uint32(cryptoCommon.AccountSecp256k1TestScheme), PublicKey: first.PubKey().SerializeCompressed()}
	signConfigured := func(tx *transaction.Transaction) {
		approval, _, signErr := tx.AccountAuthenticationSigningData()
		require.NoError(t, signErr)
		tx.Authentication.Signature = signRegistrationSecp(first, approval)
	}
	signConfigured(configured)
	configured.Authentication.Signature[0] ^= 1
	require.Error(t, intercept(configured).CheckValidity())
	require.Error(t, accept(configured))
	configured.Authentication.Signature[0] ^= 1
	configured.SndAddr = unregistered.Public().(ed25519.PublicKey)
	configured.RcvAddr = configured.SndAddr
	configured.Authentication.PolicyVersion = 0
	signConfigured(configured)
	require.ErrorIs(t, accept(configured), accountAuthentication.ErrConfiguredKeyRequired)
	configured.SndAddr = legacy.Public().(ed25519.PublicKey)
	configured.RcvAddr = configured.SndAddr
	configured.Authentication.PolicyVersion = 1
	signConfigured(configured)
	require.ErrorIs(t, executor.CheckSelectionAuthority(configured, nil, 20), process.ErrNilAccountsAdapter)
	require.True(t, canSelect(configured, 20))
	require.NoError(t, accept(configured))
	_, err = executor.ProcessTransaction(configured)
	require.NoError(t, err)
	stale := base(legacy, 2)
	stale.Version = configured.Version
	stale.Authentication = &transaction.AccountAuthentication{FormatVersion: 1, PolicyVersion: 1,
		Operation: transaction.AccountOperationNormal, SchemeID: configured.Authentication.SchemeID, PublicKey: first.PubKey().SerializeCompressed()}
	stale.RcvAddr = recvAddress
	signConfigured(stale)
	require.NoError(t, accept(stale))
	_, err = executor.ProcessTransaction(stale)
	require.NoError(t, err)
	rotation := update(legacy, 3, 1)
	rotation.Authentication.SchemeID = uint32(cryptoCommon.AccountSecp256k1TestScheme)
	rotation.Authentication.PublicKey = first.PubKey().SerializeCompressed()
	rotation.Authentication.RequestedPublicKey = second.PubKey().SerializeCompressed()
	approval, possession, err := rotation.AccountAuthenticationSigningData()
	require.NoError(t, err)
	rotation.Authentication.Signature = signRegistrationSecp(first, approval)
	rotation.Authentication.PossessionSignature = signRegistrationSecp(second, possession)
	require.NoError(t, accept(rotation))
	_, err = executor.ProcessTransaction(rotation)
	require.NoError(t, err)
	requested = true
	require.ErrorIs(t, accept(stale), accountAuthentication.ErrInvalidAuthority)
	require.False(t, canSelect(stale, 20))
	recovered := intercept(stale)
	require.NoError(t, policyVerifier.Verify(recovered, "transactions_0", p2p.Direct))
	require.NoError(t, admission.Validate(recovered, "peer", p2p.Direct))
	_, err = admission.Save(recovered, "peer", "transactions_0", p2p.Direct)
	require.NoError(t, err)
	_, err = executor.ProcessTransaction(stale)
	require.ErrorIs(t, err, accountAuthentication.ErrInvalidAuthority)
	require.ErrorIs(t, accept(stale), accountAuthentication.ErrInvalidAuthority)
	crossCache, err := storageunit.NewCache(storageunit.CacheConfig{Type: storageunit.LRUCache, Capacity: 100})
	require.NoError(t, err)
	crossSignatures, err := interceptors.NewInterceptedDataVerifier(crossCache)
	require.NoError(t, err)
	crossVerifier, err := interceptors.NewTransactionPolicyVerifier(crossSignatures, validator, whitelist, true)
	require.NoError(t, err)
	require.NoError(t, crossVerifier.Verify(recovered, "transactions_0_1", p2p.Broadcast))
	require.ErrorIs(t, admission.Validate(recovered, "peer", p2p.Broadcast), accountAuthentication.ErrInvalidAuthority)
	requested = false
	require.ErrorIs(t, policyVerifier.Verify(recovered, "transactions_0", p2p.Direct), accountAuthentication.ErrInvalidAuthority)
	require.ErrorIs(t, admission.Validate(recovered, "peer", p2p.Direct), accountAuthentication.ErrInvalidAuthority)

	epoch = 30
	coordinator.CurrentShard = 1
	destinationTx := intercept(stale)
	require.NoError(t, destinationTx.CheckValidity())
	require.NoError(t, admission.Validate(destinationTx, "peer", p2p.Broadcast))
	pool.Clear()
	requested = false
	saved, err := admission.Save(destinationTx, "peer", "transactions_0_1", p2p.Broadcast)
	require.NoError(t, err)
	require.False(t, saved)
	requested = true
	saved, err = admission.Save(destinationTx, "peer", "transactions_0_1", p2p.Broadcast)
	require.NoError(t, err)
	require.True(t, saved)
}
