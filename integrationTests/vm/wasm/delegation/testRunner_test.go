package delegation

import (
	"errors"
	"math"
	"sync/atomic"
	"testing"

	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/common/holders"
	"github.com/multiversx/mx-chain-go/integrationTests"
	"github.com/multiversx/mx-chain-go/node/mock"
	"github.com/multiversx/mx-chain-go/process"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/stretchr/testify/require"
)

func TestDelegationQueriesUseOneCommittedRootPerPair(t *testing.T) {
	t.Parallel()

	first := &block.Header{RootHash: []byte("first")}
	second := &block.Header{RootHash: []byte("second")}
	var latest atomic.Pointer[block.Header]
	latest.Store(first)
	chain := integrationTests.CreateShardChain()
	stop := make(chan struct{})
	var roots [][]byte
	var names []string
	service := &mock.SCQueryServiceStub{
		ExecuteQueryCalled: func(query *process.SCQuery) (*vmcommon.VMOutput, common.BlockInfo, error) {
			names = append(names, query.FuncName)
			header := chain.GetCurrentBlockHeader()
			switch len(names) {
			case 1:
				latest.Store(second)
			case 3:
				close(stop)
			}
			root := chain.GetCurrentBlockRootHash()
			require.Equal(t, header.GetRootHash(), root)
			roots = append(roots, root)
			return &vmcommon.VMOutput{ReturnCode: vmcommon.Ok}, holders.NewBlockInfo(chain.GetCurrentBlockHeaderHash(), header.GetNonce(), root), nil
		},
	}
	node := &integrationTests.TestProcessorNode{BlockChain: chain, SCQueryService: service}
	err := runDelegationQueries(node, &latest, [][]byte{[]byte("user")}, []byte("contract"), 3, stop)
	require.NoError(t, err)
	require.Equal(t, []string{"getClaimableRewards", "getUserStakeByType", "getClaimableRewards", "getUserStakeByType"}, names)
	require.Equal(t, [][]byte{first.RootHash, first.RootHash, second.RootHash, second.RootHash}, roots)
}

func TestExecuteDelegationQueryRejectsInvalidResults(t *testing.T) {
	t.Parallel()

	hash, root := []byte("hash"), []byte("root")
	expected := holders.NewBlockInfo(hash, 0, root)
	success := &vmcommon.VMOutput{ReturnCode: vmcommon.Ok}
	for _, tc := range []struct {
		name   string
		output *vmcommon.VMOutput
		info   common.BlockInfo
		err    error
	}{
		{"query error", success, expected, errors.New("query failed")},
		{"missing output", nil, expected, nil},
		{"VM failure", &vmcommon.VMOutput{ReturnCode: vmcommon.UserError}, expected, nil},
		{"missing block", success, nil, nil},
		{"wrong header", success, holders.NewBlockInfo([]byte("other"), 0, root), nil},
		{"wrong root", success, holders.NewBlockInfo(hash, 0, []byte("other")), nil},
		{"wrong nonce", success, holders.NewBlockInfo(hash, 1, root), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &mock.SCQueryServiceStub{
				ExecuteQueryCalled: func(*process.SCQuery) (*vmcommon.VMOutput, common.BlockInfo, error) {
					return tc.output, tc.info, tc.err
				},
			}
			err := executeDelegationQuery(service, &process.SCQuery{FuncName: "getClaimableRewards"}, expected)
			require.Error(t, err)
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err)
			}
		})
	}
}

func TestDelegationStressTestRejectsOutOfRangeBatches(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ batches, transactions, queries uint32 }{
		{2, numAccounts, 0},
		{math.MaxUint32, math.MaxUint32, 0},
		{numAccounts + 1, 0, 1},
	} {
		_, err := RunDelegationStressTest("", 1, tc.batches, tc.transactions, tc.queries, nil)
		require.ErrorContains(t, err, "delegation batches exceed")
	}
}
