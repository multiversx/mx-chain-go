package systemSmartContracts

import (
	"math/big"
	"testing"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	"github.com/multiversx/mx-chain-go/vm"
	"github.com/multiversx/mx-chain-go/vm/mock"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/stretchr/testify/require"
)

func TestDelegationNodeActivationRequiresOwnerFunds(t *testing.T) {
	for _, function := range []string{"stakeNodes", "reStakeUnStakedNodes"} {
		for _, tc := range []struct {
			name    string
			enabled bool
			funds   *big.Int
			missing bool
			corrupt bool
			want    vmcommon.ReturnCode
		}{
			{name: "before activation without config", want: vmcommon.Ok, missing: true},
			{name: "before activation zero funds", funds: big.NewInt(0), want: vmcommon.Ok},
			{name: "zero funds", enabled: true, funds: big.NewInt(0), want: vmcommon.UserError},
			{name: "nil funds", enabled: true, want: vmcommon.UserError},
			{name: "negative funds", enabled: true, funds: big.NewInt(-1), want: vmcommon.UserError},
			{name: "missing config", enabled: true, missing: true, want: vmcommon.UserError},
			{name: "corrupt config", enabled: true, corrupt: true, want: vmcommon.UserError},
			{name: "positive historical deposit", enabled: true, funds: big.NewInt(1), want: vmcommon.Ok},
		} {
			t.Run(function+"/"+tc.name, func(t *testing.T) {
				d, eei := createDelegationContractAndEEI()
				if tc.enabled {
					d.enableEpochsHandler.(*enableEpochsHandlerMock.EnableEpochsHandlerStub).AddActiveFlags(common.RequireDelegationOwnerFundsFlag)
				}
				eei.SetStorage([]byte(ownerKey), []byte("owner"))
				if !tc.missing {
					require.NoError(t, d.saveDelegationContractConfig(&DelegationConfig{InitialOwnerFunds: tc.funds}))
				}
				if tc.corrupt {
					eei.SetStorage([]byte(delegationConfigKey), []byte("invalid"))
				}
				node := &NodesData{BLSKey: []byte("key"), SignedMsg: []byte("signature")}
				status := &DelegationContractStatus{}
				if function == "stakeNodes" {
					status.NotStakedKeys = []*NodesData{node}
				} else {
					status.UnStakedKeys = []*NodesData{node}
				}
				require.NoError(t, d.saveDelegationStatus(status))
				require.NoError(t, d.saveGlobalFundData(&GlobalFundData{TotalActive: big.NewInt(1000)}))
				before := append([]byte(nil), eei.GetStorage([]byte(delegationStatusKey))...)
				calls := 0
				require.NoError(t, eei.SetSystemSCContainer(&mock.SystemSCContainerStub{GetCalled: func([]byte) (vm.SystemSmartContract, error) {
					return &mock.SystemSCStub{ExecuteCalled: func(*vmcommon.ContractCallInput) vmcommon.ReturnCode { calls++; return vmcommon.Ok }}, nil
				}}))
				input := getDefaultVmInputForFunc(function, [][]byte{node.BLSKey})
				code := d.Execute(input)
				require.Equal(t, tc.want, code, eei.returnMessage)
				if tc.want == vmcommon.Ok {
					require.Equal(t, 1, calls)
				} else {
					require.Zero(t, calls)
					require.Equal(t, before, eei.GetStorage([]byte(delegationStatusKey)))
				}
			})
		}
	}
}
