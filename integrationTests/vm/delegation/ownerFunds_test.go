package delegation

import (
	"bytes"
	"encoding/hex"
	"math/big"
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/integrationTests"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/vm"
	sc "github.com/multiversx/mx-chain-go/vm/systemSmartContracts"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/stretchr/testify/require"
)

func TestDelegationOwnerFundsActivationAndRestoration(t *testing.T) {
	if testing.Short() {
		t.Skip("this is not a short test")
	}
	node := integrationTests.NewTestProcessorNode(integrationTests.ArgTestProcessorNode{
		MaxShards: 1, NodeShardId: core.MetachainShardId, TxSignPrivKeyShardId: 0,
		EpochsConfig: &config.EnableEpochs{RequireDelegationOwnerFundsEnableEpoch: 20},
	})
	defer node.Close()
	advance := func(epoch uint32) {
		addEpochStartHeader(t, node, epoch, 0)
		header := &block.MetaBlockV3{Epoch: epoch, Nonce: uint64(epoch) * 100}
		node.EpochNotifier.CheckEpoch(header)
		require.NoError(t, node.BlockchainHook.SetCurrentHeader(header))
	}
	advance(10)
	node.InitDelegationManager()
	owner := node.OwnAccount.Address
	delegator := bytes.Repeat([]byte{0x21}, 32)
	addr := deployNewSc(t, node, big.NewInt(10000), big.NewInt(1000), big.NewInt(100), owner)
	require.Len(t, addr, 32)
	call := func(caller []byte, function string, value int64, expected vmcommon.ReturnCode) {
		code, err := processTransaction(node, caller, addr, function, big.NewInt(value))
		require.NoError(t, err, function)
		require.Equal(t, expected, code, function)
	}
	registration := func() *sc.ValidatorDataV2 {
		account, err := node.AccntState.LoadAccount(vm.ValidatorSCAddress)
		require.NoError(t, err)
		data, _, err := account.(state.UserAccountHandler).RetrieveValue(addr)
		require.NoError(t, err)
		result := &sc.ValidatorDataV2{}
		require.NoError(t, integrationTests.TestMarshalizer.Unmarshal(result, data))
		return result
	}
	call(delegator, "delegate", 2000, vmcommon.Ok)
	call(owner, "unDelegate@"+hex.EncodeToString(big.NewInt(100).Bytes()), 0, vmcommon.Ok)
	advance(11)
	call(owner, "withdraw", 0, vmcommon.Ok)
	keys, signatures := getBlsKeysAndSignatures(addr, 2)
	call(owner, addNodesTxData(keys, signatures), 0, vmcommon.Ok)
	call(owner, txDataForFunc("stakeNodes", keys[:1]), 0, vmcommon.Ok)
	call(owner, txDataForFunc("unStakeNodes", keys[:1]), 0, vmcommon.Ok)
	advance(19)
	call(owner, txDataForFunc("reStakeUnStakedNodes", keys[:1]), 0, vmcommon.Ok)
	call(owner, txDataForFunc("unStakeNodes", keys[:1]), 0, vmcommon.Ok)
	advance(20)
	before := registration()
	call(owner, txDataForFunc("stakeNodes", keys[1:]), 0, vmcommon.UserError)
	call(owner, txDataForFunc("reStakeUnStakedNodes", keys[:1]), 0, vmcommon.UserError)
	require.Equal(t, before, registration())
	call(delegator, txDataForFunc("unBondNodes", keys[:1]), 0, vmcommon.UserError)
	call(bytes.Repeat([]byte{0x31}, 32), txDataForFunc("unBondNodes", keys[:1]), 0, vmcommon.UserError)
	call(delegator, "delegate", 100, vmcommon.UserError)
	call(owner, "delegate", 100, vmcommon.Ok)
	call(owner, txDataForFunc("reStakeUnStakedNodes", keys[:1]), 0, vmcommon.Ok)
	call(owner, txDataForFunc("stakeNodes", keys[1:]), 0, vmcommon.Ok)
	require.Equal(t, uint32(2), registration().NumRegistered)
	require.Equal(t, "2100", registration().TotalStakeValue.String())
}
