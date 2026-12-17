package integrationTests

import (
	"testing"

	wasmConfig "github.com/multiversx/mx-chain-vm-go/config"
	"github.com/stretchr/testify/require"

	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/storage"
	"github.com/multiversx/mx-chain-go/vm/systemSmartContracts/defaults"
)

func TestFullSCQueryServiceFailedInitialization(t *testing.T) {
	store := CreateMemUnit()
	defer func(store storage.Storer) {
		_ = store.DestroyUnit()
	}(store)
	node := NewTestProcessorNode(ArgTestProcessorNode{
		MaxShards:              1,
		TrieStore:              store,
		SkipFullSCQueryService: true,
	})
	defer node.Close()
	require.Nil(t, node.SCQueryService)

	gasMap := wasmConfig.MakeGasMapForTests()
	defaults.FillGasMapInternal(gasMap, 1)
	node.HistoryRepository = nil
	err := node.createFullSCQueryService(gasMap, getDefaultVMConfig())
	require.ErrorIs(t, err, process.ErrNilHistoryRepository)
	require.Nil(t, node.SCQueryService)
}
