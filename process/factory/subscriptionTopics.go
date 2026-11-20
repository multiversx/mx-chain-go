package factory

import (
	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-go/common"
)

type GossipTopicNames struct {
	Connection         string
	MetachainBlocks    string
	PeerAuthentication string
	ValidatorInfo      string
	BareHeartbeat      string
	MetaValidatorTrie  string
	MetaAccountTrie    string

	Consensus            topicPrefix
	Heartbeat            topicPrefix
	Transactions         topicPrefix
	UnsignedTransactions topicPrefix
	MiniBlocks           topicPrefix
	ShardHeaders         topicPrefix
	Rewards              topicPrefix
	ShardAccountTrie     topicPrefix
	ShardProofsToMeta    topicPrefix
	MiniBlocksToAll      topicPrefix
	MetaProofsToAll      topicPrefix
}

type topicPrefix string

type communicationIdentifierProvider interface {
	CommunicationIdentifier(destination uint32) string
}

func (prefix topicPrefix) To(sc communicationIdentifierProvider, destination uint32) string {
	return string(prefix) + sc.CommunicationIdentifier(destination)
}

func (prefix topicPrefix) Between(source, destination uint32) string {
	return string(prefix) + core.CommunicationIdentifierBetweenShards(source, destination)
}

type topicGroup []string

func (group *topicGroup) define(prefix string) string {
	*group = append(*group, prefix)
	return prefix
}

func (group *topicGroup) prefix(name string) topicPrefix {
	return topicPrefix(group.define(name))
}

type topicGroups struct {
	fixed, local, pair, shardMeta, all topicGroup
}

func defineGossipTopics() (GossipTopicNames, topicGroups) {
	var groups topicGroups
	meta := core.ShardIdToString(core.MetachainShardId)
	names := GossipTopicNames{
		Connection:           groups.fixed.define(common.ConnectionTopic),
		MetachainBlocks:      groups.fixed.define(MetachainBlocksTopic),
		PeerAuthentication:   groups.fixed.define(common.PeerAuthenticationTopic),
		ValidatorInfo:        groups.fixed.define(common.ValidatorInfoTopic),
		BareHeartbeat:        groups.fixed.define(common.HeartbeatV2Topic),
		MetaValidatorTrie:    groups.fixed.define(ValidatorTrieNodesTopic + meta),
		MetaAccountTrie:      groups.fixed.define(AccountTrieNodesTopic + meta),
		Consensus:            groups.local.prefix(common.ConsensusTopic),
		Heartbeat:            groups.local.prefix(common.HeartbeatV2Topic),
		Transactions:         groups.pair.prefix(TransactionTopic),
		UnsignedTransactions: groups.pair.prefix(UnsignedTransactionTopic),
		MiniBlocks:           groups.pair.prefix(MiniBlocksTopic),
		ShardHeaders:         groups.shardMeta.prefix(ShardBlocksTopic),
		Rewards:              groups.shardMeta.prefix(RewardsTransactionTopic),
		ShardAccountTrie:     groups.shardMeta.prefix(AccountTrieNodesTopic),
		ShardProofsToMeta:    groups.shardMeta.prefix(common.EquivalentProofsTopic),
		MiniBlocksToAll:      groups.all.prefix(MiniBlocksTopic),
		MetaProofsToAll:      groups.all.prefix(common.EquivalentProofsTopic),
	}
	return names, groups
}

var gossipNames, subscriptionGroups = defineGossipTopics()

func GossipTopics() GossipTopicNames {
	return gossipNames
}

// GossipSubscriptionTopics includes every role because remote announcements can precede a local join.
func GossipSubscriptionTopics(numShards uint32) []string {
	var names []string
	add := func(group topicGroup, suffix string) {
		for _, prefix := range group {
			names = append(names, prefix+suffix)
		}
	}

	add(subscriptionGroups.fixed, "")
	add(subscriptionGroups.all, core.ShardIdToString(core.AllShardId))
	meta := core.MetachainShardId
	add(subscriptionGroups.local, core.ShardIdToString(meta))
	add(subscriptionGroups.pair, core.ShardIdToString(meta))
	for shard := range numShards {
		add(subscriptionGroups.local, core.ShardIdToString(shard))
		toMeta := core.CommunicationIdentifierBetweenShards(shard, meta)
		add(subscriptionGroups.shardMeta, toMeta)
		add(subscriptionGroups.pair, toMeta)
		for other := shard; other < numShards; other++ {
			add(subscriptionGroups.pair, core.CommunicationIdentifierBetweenShards(shard, other))
		}
	}
	return names
}
