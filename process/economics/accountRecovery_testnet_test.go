//go:build accountcryptotest

package economics_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"fmt"
	"math/big"
	"testing"

	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"github.com/multiversx/mx-chain-core-go/core/versioning"
	coredata "github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-core-go/marshal"
	"github.com/multiversx/mx-chain-crypto-go/signing"
	cryptoEd "github.com/multiversx/mx-chain-crypto-go/signing/ed25519"
	"github.com/multiversx/mx-chain-crypto-go/signing/ed25519/singlesig"
	"github.com/multiversx/mx-chain-go/common/holders"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/dataRetriever"
	"github.com/multiversx/mx-chain-go/dataRetriever/txpool"
	cryptoFactory "github.com/multiversx/mx-chain-go/factory/crypto"
	"github.com/multiversx/mx-chain-go/p2p"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/accountAuthentication"
	blproc "github.com/multiversx/mx-chain-go/process/block"
	"github.com/multiversx/mx-chain-go/process/block/preprocess"
	"github.com/multiversx/mx-chain-go/process/dataValidators"
	"github.com/multiversx/mx-chain-go/process/economics"
	"github.com/multiversx/mx-chain-go/process/interceptors"
	"github.com/multiversx/mx-chain-go/process/interceptors/processor"
	"github.com/multiversx/mx-chain-go/process/mock"
	"github.com/multiversx/mx-chain-go/process/smartContract"
	txproc "github.com/multiversx/mx-chain-go/process/transaction"
	"github.com/multiversx/mx-chain-go/storage/storageunit"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	"github.com/multiversx/mx-chain-go/testscommon/guardianMocks"
	"github.com/multiversx/mx-chain-go/testscommon/hashingMocks"
	stateMock "github.com/multiversx/mx-chain-go/testscommon/state"
	"github.com/multiversx/mx-chain-go/testscommon/txcachemocks/mempool"
	"github.com/multiversx/mx-chain-go/txcache"
	"github.com/stretchr/testify/require"
)

func TestAccountRecoveryWithRealFees(t *testing.T) {
	args := accountGasArgs()
	enforced := args.Economics.FeeSettings.GasLimitSettings[0]
	enforced.EnableEpoch = 20
	enforced.AccountSignatureSurcharges = []config.AccountSignatureSurcharge{{SchemeID: configuredScheme, ExtraGas: "90000"}}
	args.Economics.FeeSettings.GasLimitSettings = append(args.Economics.FeeSettings.GasLimitSettings, enforced)
	epoch := uint32(9)
	args.EnableEpochsHandler.(*enableEpochsHandlerMock.EnableEpochsHandlerStub).GetCurrentEpochCalled = func() uint32 { return epoch }
	fees, err := economics.NewEconomicsData(args)
	require.NoError(t, err)
	registry, err := cryptoFactory.NewAccountSignatureRegistry(config.EnableEpochs{
		AccountKeyRegistrationEnableEpoch: 10, AccountConfiguredKeyEnforceEpoch: 20,
		AccountSignatureSchemesByEpoch: []config.AccountSignatureSchemesConfig{{EnableEpoch: 0}, {EnableEpoch: 10, Schemes: []string{"account-secp256k1-test-v1"}}},
	})
	require.NoError(t, err)
	authorizer, err := accountAuthentication.NewAuthorizer(registry, args.EnableEpochsHandler, &guardianMocks.GuardedAccountHandlerStub{}, []byte("T"))
	require.NoError(t, err)
	legacy := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{7}, 32))
	address := []byte(legacy.Public().(ed25519.PublicKey))
	key := secp.PrivKeyFromBytes([]byte{1})
	tx := &transaction.Transaction{Value: big.NewInt(0), SndAddr: address, RcvAddr: address, ChainID: []byte("T"),
		Version: transaction.AccountAuthenticationTransactionVersion, GasPrice: 1_000_000_000, GasLimit: 190000,
		Authentication: &transaction.AccountAuthentication{FormatVersion: 1, Operation: transaction.AccountOperationUpdate,
			SchemeID: approvalScheme, PublicKey: address, RequestedSchemeID: configuredScheme, RequestedPublicKey: key.PubKey().SerializeCompressed()},
	}
	sign := func(tx *transaction.Transaction) {
		t.Helper()
		approval, possession, err := tx.AccountAuthenticationSigningData()
		require.NoError(t, err)
		tx.Authentication.Signature = ed25519.Sign(legacy, approval)
		digest := sha256.Sum256(possession)
		sig := ecdsa.Sign(key, digest[:])
		r, s := sig.R(), sig.S()
		tx.Authentication.PossessionSignature = make([]byte, 64)
		r.PutBytesUnchecked(tx.Authentication.PossessionSignature[:32])
		s.PutBytesUnchecked(tx.Authentication.PossessionSignature[32:])
	}
	sign(tx)
	require.NoError(t, authorizer.VerifySignatures(tx))
	require.NoError(t, fees.CheckValidityTxValuesInEpoch(tx, 10))
	proto := &marshal.GogoProtoMarshalizer{}
	hash := &hashingMocks.HasherMock{}
	coordinator := mock.NewOneShardCoordinatorMock()
	requested := true
	whitelist := &testscommon.WhiteListHandlerStub{IsWhiteListedCalled: func(process.InterceptedData) bool { return requested }}
	intercept := func(tx *transaction.Transaction) *txproc.InterceptedTransaction {
		t.Helper()
		wire, marshalErr := proto.Marshal(tx)
		require.NoError(t, marshalErr)
		data, createErr := txproc.NewInterceptedTransaction(wire, proto, proto, hash, signing.NewKeyGenerator(cryptoEd.NewEd25519()),
			&singlesig.Ed25519Signer{}, args.PubkeyConverter, coordinator, fees, whitelist, smartContract.NewArgumentParser(),
			[]byte("T"), false, hash, versioning.NewTxVersionChecker(1), args.EnableEpochsHandler, authorizer)
		require.NoError(t, createErr)
		return data
	}
	cache, err := storageunit.NewCache(storageunit.CacheConfig{Type: storageunit.LRUCache, Capacity: 100})
	require.NoError(t, err)
	inner, err := interceptors.NewInterceptedDataVerifier(cache)
	require.NoError(t, err)
	policyCalls := 0
	validator := &mock.TxValidatorStub{CheckTxPolicyCalled: func(process.InterceptedTransactionHandler) error {
		policyCalls++
		return nil
	}}
	source, err := interceptors.NewTransactionPolicyVerifier(inner, validator, whitelist, false)
	require.NoError(t, err)
	cross, err := interceptors.NewTransactionPolicyVerifier(inner, validator, whitelist, true)
	require.NoError(t, err)
	data := intercept(tx)
	for _, at := range []uint32{9, 10, 20} {
		for _, cached := range []bool{false, true} {
			t.Run(fmt.Sprintf("epoch_%d/cached_%t", at, cached), func(t *testing.T) {
				epoch = at
				requested = true
				cache.Clear()
				if cached {
					require.NoError(t, cross.Verify(data, "transactions_0_1", p2p.Broadcast))
				}
				policyCalls = 0
				require.NoError(t, source.Verify(data, "transactions_0", p2p.Direct))
				require.NoError(t, cross.Verify(data, "transactions_0_1", p2p.Broadcast))
				require.Zero(t, policyCalls)
				freshErr := source.Verify(data, "transactions_0", p2p.Broadcast)
				if at == 10 {
					require.NoError(t, freshErr)
					require.Equal(t, 1, policyCalls)
				} else {
					require.ErrorIs(t, freshErr, process.ErrInvalidInterceptedData)
					require.ErrorIs(t, data.CheckIntegrity(), economics.ErrAccountSignatureGasUnavailable)
					require.Zero(t, policyCalls)
				}
				requested = false
				directErr := cross.Verify(data, "transactions_0_1", p2p.Direct)
				if at == 10 {
					require.NoError(t, directErr)
				} else {
					require.ErrorIs(t, directErr, process.ErrInvalidInterceptedData)
				}
			})
		}
	}
	t.Run("concurrent_recovery_does_not_change_fresh_validation", func(t *testing.T) {
		epoch = 20
		requested = true
		cache.Clear()
		require.NoError(t, cross.Verify(data, "transactions_0_1", p2p.Broadcast))
		const workers = 8
		type result struct{ recovery, admission error }
		results := make(chan result, workers)
		for i := 0; i < workers; i++ {
			go func() {
				results <- result{
					recovery:  source.Verify(data, "transactions_0", p2p.Direct),
					admission: source.Verify(data, "transactions_0", p2p.Broadcast),
				}
			}()
		}
		collected := make([]result, 0, workers)
		for i := 0; i < workers; i++ {
			collected = append(collected, <-results)
		}
		for _, got := range collected {
			require.NoError(t, got.recovery)
			require.ErrorIs(t, got.admission, process.ErrInvalidInterceptedData)
		}
	})
	require.NoError(t, fees.CheckAccountSignatureGas(approvalScheme, 10, 19))
	require.NoError(t, fees.CheckAccountSignatureGas(configuredScheme, 10, ^uint32(0)))

	clone := func() *transaction.Transaction {
		t.Helper()
		wire, marshalErr := proto.Marshal(tx)
		require.NoError(t, marshalErr)
		result := &transaction.Transaction{}
		require.NoError(t, proto.Unmarshal(result, wire))
		return result
	}
	for _, tc := range []struct {
		name   string
		change func(*transaction.Transaction)
	}{
		{"low_gas_price", func(tx *transaction.Transaction) { tx.GasPrice--; sign(tx) }},
		{"invalid_approval", func(tx *transaction.Transaction) { tx.Authentication.Signature[0] ^= 1 }},
		{"invalid_possession", func(tx *transaction.Transaction) { tx.Authentication.PossessionSignature[0] ^= 1 }},
		{"unknown_approval_scheme", func(tx *transaction.Transaction) { tx.Authentication.SchemeID = 42 }},
		{"unknown_possession_scheme", func(tx *transaction.Transaction) { tx.Authentication.RequestedSchemeID = 42 }},
		{"wrong_chain", func(tx *transaction.Transaction) { tx.ChainID = []byte("other") }},
		{"short_address", func(tx *transaction.Transaction) { tx.SndAddr = tx.SndAddr[:31] }},
		{"wrong_version", func(tx *transaction.Transaction) { tx.Version = 1 }},
		{"oversized_value", func(tx *transaction.Transaction) { tx.Value = new(big.Int).Lsh(big.NewInt(1), 256) }},
		{"negative_value", func(tx *transaction.Transaction) { tx.Value = big.NewInt(-1) }},
		{"legacy_signature", func(tx *transaction.Transaction) { tx.Signature = []byte{1} }},
		{"invalid_format", func(tx *transaction.Transaction) { tx.Authentication.FormatVersion++ }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cache.Clear()
			requested = true
			changed := clone()
			tc.change(changed)
			invalid := intercept(changed)
			require.ErrorIs(t, source.Verify(invalid, "transactions_0", p2p.Direct), process.ErrInvalidInterceptedData)
			require.ErrorIs(t, cross.Verify(invalid, "transactions_0_1", p2p.Broadcast), process.ErrInvalidInterceptedData)
		})
	}
	t.Run("proposal gas follows registration epoch", func(t *testing.T) {
		registration := clone()
		registration.GasLimit = 200_000
		sign(registration)
		require.NoError(t, authorizer.VerifySignatures(registration))
		require.NoError(t, fees.CheckValidityTxValuesInEpoch(registration, 10))
		handler, err := preprocess.NewGasComputation(fees, &testscommon.TxTypeHandlerMock{}, args.EnableEpochsHandler)
		require.NoError(t, err)
		gas, err := blproc.NewGasConsumption(blproc.ArgsGasConsumption{
			EconomicsFee: fees, ShardCoordinator: coordinator, GasHandler: handler,
			BlockCapacityOverestimationFactor: 100, BlockSizeComputation: &testscommon.BlockSizeComputationStub{},
			BlockTracker: &mock.BlockTrackerMock{},
		})
		require.NoError(t, err)
		hashes := [][]byte{intercept(registration).Hash()}
		txs := []coredata.TransactionHandler{registration}
		for _, local := range []uint32{9, 10, 19, 20} {
			epoch = local
			for _, proposer := range []bool{true, false} {
				for _, proposal := range []uint32{9, 10, 19, 20} {
					gas.Reset()
					added, _, err := gas.AddOutgoingTransactions(hashes, txs, proposal, proposer)
					require.NoError(t, err)
					if proposal == 9 || proposal == 20 {
						require.Empty(t, added)
						require.Zero(t, gas.TotalGasConsumedInSelfShard())
						continue
					}
					require.Equal(t, hashes, added)
					require.Equal(t, uint64(190_000), gas.TotalGasConsumedInSelfShard())
				}
			}
		}
	})
	for _, receiptEpoch := range []uint32{9, 10, 20} {
		t.Run(fmt.Sprintf("pool_receipt_epoch_%d", receiptEpoch), func(t *testing.T) {
			epoch = receiptEpoch
			requested = true
			cache.Clear()
			pool, poolErr := txpool.NewShardedTxPool(txpool.ArgShardedTxPool{
				Config:       storageunit.CacheConfig{Capacity: 1000, SizeInBytes: 16 << 20, SizePerSender: 100, SizeInBytesPerSender: 1 << 20, Shards: 16},
				TxGasHandler: fees, Marshalizer: proto, NumberOfShards: 1,
				TxCacheBoundsConfig: config.TxCacheBoundsConfig{MaxNumBytesPerSenderUpperBound: 32 << 20, MaxTrackedBlocks: 100},
			})
			require.NoError(t, poolErr)
			admission, admissionErr := dataValidators.NewTxValidator(&stateMock.AccountsStub{}, coordinator, whitelist, args.PubkeyConverter,
				versioning.NewTxVersionChecker(1), args.EnableEpochsHandler, 100, authorizer)
			require.NoError(t, admissionErr)
			directCache, cacheErr := storageunit.NewCache(storageunit.CacheConfig{Type: storageunit.LRUCache, Capacity: 10})
			require.NoError(t, cacheErr)
			receiver, receiverErr := processor.NewTxInterceptorProcessor(&processor.ArgTxInterceptorProcessor{
				ShardedDataCache: pool, TxValidator: admission, DirectSentTransactionsCache: directCache,
			})
			require.NoError(t, receiverErr)
			received := intercept(tx)
			require.NoError(t, source.Verify(received, "transactions_0", p2p.Direct))
			require.NoError(t, receiver.Validate(received, "peer", p2p.Direct))
			saved, saveErr := receiver.Save(received, "peer", "transactions_0", p2p.Direct)
			require.NoError(t, saveErr)
			require.True(t, saved)
			_, found := pool.SearchFirstData(received.Hash())
			require.True(t, found)

			checkRecoveredRegistration(t, pool, tx, received.Hash(), &epoch)
		})
	}
	t.Run("recovery_cache_does_not_authorize_underpriced_admission", func(t *testing.T) {
		epoch = 10
		requested = true
		cache.Clear()
		underpriced := clone()
		underpriced.GasLimit--
		sign(underpriced)
		recovered := intercept(underpriced)
		require.NoError(t, cross.Verify(recovered, "transactions_0_1", p2p.Broadcast))
		require.ErrorIs(t, source.Verify(recovered, "transactions_0", p2p.Broadcast), process.ErrInvalidInterceptedData)
		require.ErrorIs(t, recovered.CheckValidity(), process.ErrInsufficientGasLimitInTx)
		admission, admissionErr := dataValidators.NewTxValidator(&stateMock.AccountsStub{}, coordinator, whitelist, args.PubkeyConverter,
			versioning.NewTxVersionChecker(1), args.EnableEpochsHandler, 100, authorizer)
		require.NoError(t, admissionErr)
		require.ErrorIs(t, admission.CheckTxValidityForReceived(recovered, p2p.Broadcast), process.ErrInsufficientGasLimitInTx)
		require.NoError(t, admission.CheckTxValidityForReceived(recovered, p2p.Direct))
		requested = false
		require.ErrorIs(t, admission.CheckTxValidityForReceived(recovered, p2p.Direct), process.ErrInsufficientGasLimitInTx)
		executionFees, viewErr := fees.WithAccountAuthenticationEpoch(func() uint32 { return 10 })
		require.NoError(t, viewErr)
		epoch = 20
		require.NoError(t, executionFees.CheckValidityTxValues(tx))
		require.ErrorIs(t, executionFees.CheckValidityTxValues(underpriced), process.ErrInsufficientGasLimitInTx)
	})
}

func checkRecoveredRegistration(t *testing.T, pool dataRetriever.ShardedDataCacherNotifier, tx *transaction.Transaction, hash []byte, epoch *uint32) {
	t.Helper()
	receivedAt := *epoch
	expectedFee := new(big.Int).Mul(new(big.Int).SetUint64(tx.GasLimit), new(big.Int).SetUint64(tx.GasPrice))
	cacheID := process.ShardCacherIdentifier(0, 0)
	sourcePool := pool.ShardDataStore(cacheID).(*txcache.TxCache)
	options, optionsErr := holders.NewTxSelectionOptions(300000, 10, 10, func() bool { return true })
	require.NoError(t, optionsErr)
	session := mempool.NewSelectionSessionMock()
	session.SetBalance(tx.SndAddr, expectedFee)
	checkSelection := func(expected bool) {
		t.Helper()
		selected, gas, selectErr := sourcePool.SelectTransactions(session, options, 1)
		require.NoError(t, selectErr)
		if !expected {
			require.Empty(t, selected)
			require.Zero(t, gas)
			return
		}
		require.Len(t, selected, 1)
		require.Equal(t, tx.GasLimit, gas)
		require.Equal(t, expectedFee, selected[0].Fee)
		require.Equal(t, tx.GasPrice, selected[0].PricePerUnit)
	}
	checkSelection(receivedAt == 10)
	options.SetProposalEpoch(10)
	checkSelection(true)
	options.SetProposalEpoch(9)
	checkSelection(false)
	options.SetProposalEpoch(10)
	*epoch = 10
	checkSelection(true)
	pool.AddData(hash, tx, tx.Size(), cacheID)
	checkSelection(true)
	*epoch = 20
	options.SetProposalEpoch(20)
	checkSelection(false)
	cached, ok := sourcePool.GetByTxHash(hash)
	require.True(t, ok)
	if receivedAt != 10 {
		require.Nil(t, cached.Fee)
	}
	header := &block.Header{Nonce: 1, Epoch: 10, PrevHash: []byte("parent")}
	body := &block.Body{MiniBlocks: block.MiniBlockSlice{&block.MiniBlock{Type: block.TxBlock, TxHashes: [][]byte{hash}}}}
	session.SetBalance(tx.SndAddr, new(big.Int).Sub(expectedFee, big.NewInt(1)))
	require.ErrorContains(t, pool.OnProposedBlock([]byte("registration"), body, header, session, header.PrevHash), "exceeded balance")
	session.SetBalance(tx.SndAddr, expectedFee)
	require.NoError(t, pool.OnProposedBlock([]byte("registration"), body, header, session, header.PrevHash))
	pool.ResetTracker()
	require.NoError(t, pool.OnBackfilledBlock([]byte("registration"), body, header))
	pool.ResetTracker()
	header.Epoch = 20
	*epoch = 10
	require.ErrorIs(t, pool.OnProposedBlock([]byte("invalid"), body, header, session, header.PrevHash), economics.ErrAccountSignatureGasUnavailable)
	require.ErrorIs(t, pool.OnBackfilledBlock([]byte("invalid"), body, header), economics.ErrAccountSignatureGasUnavailable)
}
