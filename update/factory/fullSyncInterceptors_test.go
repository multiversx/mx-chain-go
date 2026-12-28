package factory

import (
	"bytes"
	"errors"
	"github.com/multiversx/mx-chain-core-go/core/versioning"
	"github.com/multiversx/mx-chain-core-go/data/batch"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-core-go/marshal"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/dataRetriever"
	"github.com/multiversx/mx-chain-go/p2p"
	interceptorFactory "github.com/multiversx/mx-chain-go/process/interceptors/factory"
	processMock "github.com/multiversx/mx-chain-go/process/mock"
	"github.com/multiversx/mx-chain-go/storage"
	"github.com/multiversx/mx-chain-go/testscommon/cache"
	dataRetrieverMock "github.com/multiversx/mx-chain-go/testscommon/dataRetriever"
	"github.com/multiversx/mx-chain-go/testscommon/economicsmocks"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	"github.com/multiversx/mx-chain-go/testscommon/hashingMocks"
	"github.com/multiversx/mx-chain-go/testscommon/p2pmocks"
	stateMock "github.com/multiversx/mx-chain-go/testscommon/state"
	"math/big"
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-go/process"
	processFactory "github.com/multiversx/mx-chain-go/process/factory"
	"github.com/multiversx/mx-chain-go/sharding"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/stretchr/testify/require"
)

func TestFullSyncExistingSubscriptions(t *testing.T) {
	for _, shard := range []uint32{1, core.MetachainShardId} {
		coordinator, err := sharding.NewMultiShardCoordinator(2, shard)
		require.NoError(t, err)
		var topics []string
		container := &testscommon.InterceptorsContainerStub{
			GetCalled: func(topic string) (process.Interceptor, error) {
				topics = append(topics, topic)
				return nil, nil
			},
		}
		f := &fullSyncInterceptorsContainerFactory{shardCoordinator: coordinator, mainContainer: container}
		_, _, err = f.Create()
		require.NoError(t, err)
		var expected []string
		for _, prefix := range []string{"transactions", "unsignedTransactions"} {
			for _, dest := range []uint32{0, 1, core.MetachainShardId} {
				expected = append(expected, prefix+coordinator.CommunicationIdentifier(dest))
			}
		}
		expected = append(expected, "rewardsTransactions_0_META")
		for _, dest := range []uint32{0, 1, core.MetachainShardId} {
			expected = append(expected, "txBlockBodies"+coordinator.CommunicationIdentifier(dest))
		}
		expected = append(expected, "metachainBlocks", "shardBlocks_0_META", "shardBlocks_1_META",
			"accountTrieNodes_0_META", "accountTrieNodes_1_META", "validatorTrieNodes_META", "accountTrieNodes_META")
		require.Equal(t, expected, topics)
		require.Subset(t, processFactory.GossipSubscriptionTopics(2), topics)
	}
}

func TestFullSyncTransactionFilterUsesCoreDependencies(t *testing.T) {
	coordinator, err := sharding.NewMultiShardCoordinator(2, 0)
	require.NoError(t, err)
	flags := &enableEpochsHandlerMock.EnableEpochsHandlerStub{IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, _ uint32) bool { return flag == common.AccountConfiguredKeyEnforceFlag }}
	coreComponents := &processMock.CoreComponentsMock{
		IntMarsh: &marshal.GogoProtoMarshalizer{}, TxMarsh: &processMock.MarshalizerMock{}, Hash: &hashingMocks.HasherMock{}, TxSignHasherField: &hashingMocks.HasherMock{}, AddrPubKeyConv: testscommon.NewPubkeyConverterMock(32),
		ChainIdCalled: func() string { return "T" }, MinTransactionVersionCalled: func() uint32 { return 1 }, TxVersionCheckField: versioning.NewTxVersionChecker(1), EnableEpochsHandlerField: flags,
	}
	denied := errors.New("policy rejected")
	calls := 0
	authorizer := &testscommon.AccountAuthorizerStub{CheckPolicyCalled: func(*transaction.Transaction, uint32) (bool, error) { calls++; return false, denied }}
	whitelist := &testscommon.WhiteListHandlerStub{}
	f := &fullSyncInterceptorsContainerFactory{
		accounts: &stateMock.AccountsStub{}, shardCoordinator: coordinator, whiteListHandler: whitelist, enableEpochsHandler: flags,
		dataPool: &dataRetrieverMock.PoolsHolderStub{
			TransactionsCalled:           func() dataRetriever.ShardedDataCacherNotifier { return testscommon.NewShardedDataStub() },
			DirectSentTransactionsCalled: func() storage.Cacher { return &cache.CacherStub{} },
		},
		argInterceptorFactory: &interceptorFactory.ArgInterceptedDataFactory{
			AccountAuthorizer: authorizer, CoreComponents: coreComponents,
			CryptoComponents: &processMock.CryptoComponentsMock{TxKeyGen: &processMock.SingleSignKeyGenMock{}, TxSig: &processMock.SignerMock{}, ManagedPeers: &testscommon.ManagedPeersHolderStub{}},
			ShardCoordinator: coordinator, FeeHandler: &economicsmocks.EconomicsHandlerMock{}, WhiteListerVerifiedTxs: whitelist, ArgsParser: &testscommon.ArgumentParserMock{}, EpochStartTrigger: &processMock.EpochStartTriggerStub{},
		},
		interceptedDataVerifierFactory: &processMock.InterceptedDataVerifierFactoryMock{CreateCalled: func(string) (process.InterceptedDataVerifier, error) {
			return &processMock.InterceptedDataVerifierMock{VerifyCalled: func(process.InterceptedData, string, p2p.BroadcastMethod) error {
				t.Fatal("signature verification before policy rejection")
				return nil
			}}, nil
		}},
		mainMessenger: &processMock.TopicHandlerStub{}, globalThrottler: &processMock.InterceptorThrottlerStub{CanProcessCalled: func() bool { return true }}, antifloodHandler: &processMock.P2PAntifloodHandlerStub{}, preferredPeersHolder: &p2pmocks.PeersHolderStub{},
	}
	topic := processFactory.GossipTopics().Transactions.To(coordinator, 0)
	handler, err := f.createOneTxInterceptor(topic, false)
	require.NoError(t, err)
	tx := &transaction.Transaction{Value: big.NewInt(0), SndAddr: bytes.Repeat([]byte{2}, 32), RcvAddr: bytes.Repeat([]byte{1}, 32), ChainID: []byte("T"), Version: 1, Signature: bytes.Repeat([]byte{3}, 64)}
	require.Equal(t, coordinator.SelfId(), coordinator.ComputeId(tx.SndAddr))
	encoded, err := coreComponents.IntMarsh.Marshal(tx)
	require.NoError(t, err)
	payload, err := coreComponents.IntMarsh.Marshal(&batch.Batch{Data: [][]byte{encoded}})
	require.NoError(t, err)
	_, err = handler.ProcessReceivedMessage(&p2pmocks.P2PMessageMock{DataField: payload, TopicField: topic, BroadcastMethodField: p2p.Broadcast}, "peer", &p2pmocks.MessengerStub{})
	require.ErrorIs(t, err, p2p.ErrMessageShouldBeIgnored)
	require.ErrorIs(t, err, denied)
	require.Equal(t, 1, calls)
}
