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
	cryptoFactory "github.com/multiversx/mx-chain-go/factory/crypto"
	"github.com/multiversx/mx-chain-go/integrationTests"
	"github.com/multiversx/mx-chain-go/p2p"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/accountAuthentication"
	"github.com/multiversx/mx-chain-go/process/dataValidators"
	"github.com/multiversx/mx-chain-go/process/interceptors"
	"github.com/multiversx/mx-chain-go/process/mock"
	"github.com/multiversx/mx-chain-go/process/smartContract"
	txproc "github.com/multiversx/mx-chain-go/process/transaction"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/storage/disabled"
	"github.com/multiversx/mx-chain-go/storage/storageunit"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	"github.com/stretchr/testify/require"
)

func BenchmarkAccountPolicyAdmission(b *testing.B) {
	_, _, adb := integrationTests.GenerateAddressJournalAccountAccountsDB()
	b.Cleanup(func() { require.NoError(b, adb.Close()) })
	address := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{7}, 32)).Public().(ed25519.PublicKey)
	key := secp.PrivKeyFromBytes([]byte{1})
	scheme := uint32(cryptoCommon.AccountSecp256k1TestScheme)
	commitment, err := transaction.AccountKeyCommitment([]byte("T"), address, scheme, key.PubKey().SerializeCompressed())
	require.NoError(b, err)
	account, err := adb.LoadAccount(address)
	require.NoError(b, err)
	require.NoError(b, account.(state.UserAccountHandler).AddToBalance(big.NewInt(1000000000)))
	require.NoError(b, account.(state.AccountAuthenticationHandler).SetAccountAuthentication(1, scheme, commitment))
	require.NoError(b, adb.SaveAccount(account))
	_, err = adb.Commit()
	require.NoError(b, err)
	epoch := uint32(20)
	flags := &enableEpochsHandlerMock.EnableEpochsHandlerStub{GetCurrentEpochCalled: func() uint32 { return epoch }, IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, at uint32) bool {
		return flag == common.AccountKeyRegistrationFlag && at >= 10 || flag == common.AccountConfiguredKeyEnforceFlag && at >= 20
	}}
	registry, err := cryptoFactory.NewAccountSignatureRegistry(config.EnableEpochs{AccountKeyRegistrationEnableEpoch: 10, AccountConfiguredKeyEnforceEpoch: 20, AccountSignatureSchemesByEpoch: []config.AccountSignatureSchemesConfig{{EnableEpoch: 0}, {EnableEpoch: 10, Schemes: []string{"account-secp256k1-test-v1"}}, {EnableEpoch: 30}}})
	require.NoError(b, err)
	args := createArgsForTxProcessor()
	authorizer, err := accountAuthentication.NewAuthorizer(registry, flags, args.GuardianChecker, []byte("T"))
	require.NoError(b, err)
	coordinator := mock.NewOneShardCoordinatorMock()
	whitelist := &testscommon.WhiteListHandlerStub{}
	validator, err := dataValidators.NewTxValidator(adb, coordinator, whitelist, integrationTests.TestAddressPubkeyConverter, versioning.NewTxVersionChecker(1), flags, 100, authorizer)
	require.NoError(b, err)
	tx := &transaction.Transaction{Value: big.NewInt(0), SndAddr: address, RcvAddr: address, ChainID: []byte("T"), Version: transaction.AccountAuthenticationTransactionVersion, GasPrice: 1, GasLimit: 1000000, Authentication: &transaction.AccountAuthentication{FormatVersion: 1, PolicyVersion: 1, Operation: transaction.AccountOperationNormal, SchemeID: scheme, PublicKey: key.PubKey().SerializeCompressed()}}
	message, _, err := tx.AccountAuthenticationSigningData()
	require.NoError(b, err)
	tx.Authentication.Signature = signRegistrationSecp(key, message)
	wire, err := integrationTests.TestMarshalizer.Marshal(tx)
	require.NoError(b, err)
	intercepted, err := txproc.NewInterceptedTransaction(wire, integrationTests.TestMarshalizer, integrationTests.TestTxSignMarshalizer, integrationTests.TestHasher, signing.NewKeyGenerator(cryptoEd.NewEd25519()), &singlesig.Ed25519Signer{}, integrationTests.TestAddressPubkeyConverter, coordinator, args.EconomicsFee, whitelist, smartContract.NewArgumentParser(), []byte("T"), false, integrationTests.TestHasher, versioning.NewTxVersionChecker(1), flags, authorizer)
	require.NoError(b, err)
	for _, cached := range []bool{false, true} {
		cacheName := "uncached"
		if cached {
			cacheName = "cached"
		}
		for _, invalid := range []bool{false, true} {
			status := "valid"
			if invalid {
				status = "retired_scheme"
			}
			for _, early := range []bool{false, true} {
				order := "late_policy"
				if early {
					order = "early_policy"
				}
				b.Run(cacheName+"/"+status+"/"+order, func(b *testing.B) {
					inner, createErr := interceptors.NewInterceptedDataVerifier(disabled.NewCache())
					require.NoError(b, createErr)
					if cached {
						cache, cacheErr := storageunit.NewCache(storageunit.CacheConfig{Type: storageunit.LRUCache, Capacity: 10})
						require.NoError(b, cacheErr)
						inner, createErr = interceptors.NewInterceptedDataVerifier(cache)
						require.NoError(b, createErr)
						epoch = 20
						require.NoError(b, inner.Verify(intercepted, "transactions_0", p2p.Broadcast))
						inner.MarkVerified(intercepted, p2p.Broadcast)
					}
					var verifier process.InterceptedDataVerifier = inner
					if early {
						verifier, createErr = interceptors.NewTransactionPolicyVerifier(inner, validator, whitelist, false)
						require.NoError(b, createErr)
					}
					epoch = 20
					if invalid {
						epoch = 30
					}
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						checkErr := verifier.Verify(intercepted, "transactions_0", p2p.Broadcast)
						if checkErr == nil {
							checkErr = validator.CheckTxValidityForReceived(intercepted, p2p.Broadcast)
						}
						if (checkErr != nil) != invalid {
							b.Fatalf("unexpected admission result: %v", checkErr)
						}
					}
				})
			}
		}
	}
}
