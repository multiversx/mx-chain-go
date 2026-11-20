package p2p_test

import (
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/factory/network"
	"github.com/multiversx/mx-chain-go/integrationTests"
	"github.com/multiversx/mx-chain-go/p2p"
	"github.com/multiversx/mx-chain-go/testscommon/components"
	"github.com/stretchr/testify/require"
)

func TestNetworkMessengersFilterRemoteTopicsBeforeJoin(t *testing.T) {
	args := components.GetNetworkFactoryArgs()
	coreComponents, ok := args.CoreComponents.(io.Closer)
	require.True(t, ok)
	t.Cleanup(func() { require.NoError(t, coreComponents.Close()) })
	args.NodeOperationMode = common.FullArchiveMode
	args.FullArchiveP2pConfig = args.MainP2pConfig
	networkFactory, err := network.NewNetworkComponentsFactory(args)
	require.NoError(t, err)
	holder, err := network.NewManagedNetworkComponents(networkFactory)
	require.NoError(t, err)
	require.NoError(t, holder.Create())
	t.Cleanup(func() { require.NoError(t, holder.Close()) })

	shards := args.CoreComponents.GenesisNodesSetup().NumberOfShards()
	require.Positive(t, shards)
	allowed := fmt.Sprintf("transactions_%d_META", shards-1)
	unknown := fmt.Sprintf("transactions_%d_META", shards)
	receivers := []p2p.Messenger{holder.NetworkMessenger(), holder.FullArchiveNetworkMessenger()}
	for _, receiver := range receivers {
		sender := integrationTests.CreateMessengerWithNoDiscovery()
		require.NotNil(t, sender)
		t.Cleanup(func() { require.NoError(t, sender.Close()) })
		require.NoError(t, sender.CreateTopic(unknown, false))
		require.NoError(t, sender.CreateTopic(allowed, false))
		require.NoError(t, receiver.ConnectToPeer(integrationTests.GetConnectableAddress(sender)))
	}

	// Both names arrive in the same hello. Wait for the allowed name before checking the other one.
	require.Eventually(t, func() bool {
		return len(receivers[0].ConnectedPeersOnTopic(allowed)) == 1 &&
			len(receivers[1].ConnectedPeersOnTopic(allowed)) == 1
	}, 35*time.Second, 100*time.Millisecond)
	for _, receiver := range receivers {
		require.Empty(t, receiver.ConnectedPeersOnTopic(unknown))
	}
}
