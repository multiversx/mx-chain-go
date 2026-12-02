package factory_test

import (
	"testing"

	"github.com/multiversx/mx-chain-go/process/factory"
	"github.com/stretchr/testify/require"
)

func TestGossipSubscriptionTopics(t *testing.T) {
	require.ElementsMatch(t, []string{
		"connection", "metachainBlocks", "peerAuthentication", "validatorInfo", "heartbeatV2",
		"validatorTrieNodes_META", "accountTrieNodes_META", "equivalentProofs_ALL",
		"consensus_0", "consensus_META", "heartbeatV2_0", "heartbeatV2_META",
		"shardBlocks_0_META", "rewardsTransactions_0_META", "equivalentProofs_0_META", "accountTrieNodes_0_META",
		"transactions_0", "transactions_0_META", "transactions_META",
		"unsignedTransactions_0", "unsignedTransactions_0_META", "unsignedTransactions_META",
		"txBlockBodies_0", "txBlockBodies_0_META", "txBlockBodies_META", "txBlockBodies_ALL",
	}, factory.GossipSubscriptionTopics(1))
	for _, tc := range []struct {
		shards uint32
		count  int
	}{{3, 59}, {4, 80}} {
		names := factory.GossipSubscriptionTopics(tc.shards)
		require.Len(t, names, tc.count)
		seen := make(map[string]bool)
		for _, name := range names {
			require.False(t, seen[name], name)
			seen[name] = true
		}
	}
}
