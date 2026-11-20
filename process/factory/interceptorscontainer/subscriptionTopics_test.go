package interceptorscontainer_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/factory"
	"github.com/multiversx/mx-chain-go/process/factory/interceptorscontainer"
	"github.com/multiversx/mx-chain-go/process/mock"
	"github.com/multiversx/mx-chain-go/sharding"
	"github.com/stretchr/testify/require"
)

func TestInterceptorRegistrationsUseAllowedTopics(t *testing.T) {
	for _, numShards := range []uint32{1, 3, 4} {
		t.Run(strconv.Itoa(int(numShards)), func(t *testing.T) {
			allowed := factory.GossipSubscriptionTopics(numShards)
			record := func(shard uint32, args interceptorscontainer.CommonInterceptorsContainerFactoryArgs) {
				t.Helper()
				coordinator, err := sharding.NewMultiShardCoordinator(numShards, shard)
				require.NoError(t, err)
				args.ShardCoordinator = coordinator
				var mainRoutes, archiveRoutes []string
				recorder := func(routes *[]string) *mock.TopicHandlerStub {
					return &mock.TopicHandlerStub{CreateTopicCalled: func(name string, withChannel bool) error {
						require.Contains(t, allowed, name)
						require.True(t, withChannel, name)
						if strings.HasPrefix(name, factory.MiniBlocksTopic) || strings.HasPrefix(name, common.EquivalentProofsTopic) {
							*routes = append(*routes, name)
						}
						return nil
					}}
				}
				args.MainMessenger = recorder(&mainRoutes)
				args.FullArchiveMessenger = recorder(&archiveRoutes)
				args.NodeOperationMode = common.FullArchiveMode
				args.InterceptedDataVerifierFactory = &mock.InterceptedDataVerifierFactoryMock{}
				var instance process.InterceptorsContainerFactory
				if shard == core.MetachainShardId {
					instance, err = interceptorscontainer.NewMetaInterceptorsContainerFactory(args)
				} else {
					instance, err = interceptorscontainer.NewShardInterceptorsContainerFactory(args)
				}
				require.NoError(t, err)
				main, _, err := instance.Create()
				require.NoError(t, err)
				defer func() { _ = main.Close() }()
				if shard == core.MetachainShardId {
					require.NoError(t, instance.AddShardTrieNodeInterceptors(main))
				}
				var expected []string
				for dest := range numShards {
					expected = append(expected, "txBlockBodies"+coordinator.CommunicationIdentifier(dest))
				}
				expected = append(expected, "txBlockBodies"+coordinator.CommunicationIdentifier(core.MetachainShardId), "txBlockBodies_ALL")
				if shard == core.MetachainShardId {
					for dest := range numShards {
						expected = append(expected, "equivalentProofs"+coordinator.CommunicationIdentifier(dest))
					}
				} else {
					expected = append(expected, "equivalentProofs"+coordinator.CommunicationIdentifier(core.MetachainShardId))
				}
				expected = append(expected, "equivalentProofs_ALL")
				require.Equal(t, expected, mainRoutes)
				require.Equal(t, expected, archiveRoutes)
			}
			for shard := range numShards {
				coreComps, cryptoComps := createMockComponentHolders()
				record(shard, getArgumentsShard(coreComps, cryptoComps))
			}
			coreComps, cryptoComps := createMockComponentHolders()
			record(core.MetachainShardId, getArgumentsMeta(coreComps, cryptoComps))
		})
	}
}
