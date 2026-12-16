package factory

import (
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
