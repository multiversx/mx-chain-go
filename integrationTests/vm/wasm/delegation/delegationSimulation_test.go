package delegation

import (
	"errors"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/dataRetriever/blockchain"
	"github.com/multiversx/mx-chain-go/integrationTests"
	"github.com/multiversx/mx-chain-go/node/mock"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/testscommon/state"
	"github.com/multiversx/mx-chain-go/testscommon/statusHandler"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/stretchr/testify/require"
)

func TestSimulateExecutionOfStakeTransaction(t *testing.T) {
	if testing.Short() {
		t.Skip("this is not a short test")
	}

	runDelegationExecutionSimulate(t, 2, 10, 100, 0)
}

func TestSimulateExecutionOfStakeTransactionAndQueries(t *testing.T) {
	if testing.Short() {
		t.Skip("this is not a short test")
	}

	runDelegationExecutionSimulate(t, 2, 10, 100, 100)
}

func runDelegationExecutionSimulate(t *testing.T, numRuns uint32, numBatches uint32, numTxPerBatch uint32, numQueriesPerBatch uint32) {
	gasMapFilename := integrationTests.GasSchedulePath
	gasSchedule, err := common.LoadGasScheduleConfig(gasMapFilename)
	require.NoError(t, err)
	gasSchedule[common.MaxPerTransaction]["MaxBuiltInCallsPerTx"] = 100000
	gasSchedule[common.MaxPerTransaction]["MaxNumberOfTransfersPerTx"] = 100000
	gasSchedule[common.MaxPerTransaction]["MaxNumberOfTrieReadsPerTx"] = 100000

	delegationScFilename := "../testdata/delegation/delegation_v0_5_2_full.wasm"
	benchmarks, err := RunDelegationStressTest(delegationScFilename, numRuns, numBatches, numTxPerBatch, numQueriesPerBatch, gasSchedule)
	require.NoError(t, err)
	require.NotEmpty(t, benchmarks)
	require.Len(t, benchmarks, int(numRuns)*int(numBatches))

	minTime := time.Hour
	maxTime := time.Duration(0)
	sumTime := time.Duration(0)
	for _, d := range benchmarks {
		sumTime += d
		if minTime > d {
			minTime = d
		}
		if maxTime < d {
			maxTime = d
		}
	}

	log.Info("execution complete",
		"total time", sumTime,
		"average time", sumTime/time.Duration(len(benchmarks)),
		"total stake execution", len(benchmarks),
		"min time", minTime,
		"max time", maxTime,
	)
}

func TestCommitDelegationState(t *testing.T) {
	t.Parallel()

	chain, err := blockchain.NewBlockChain(statusHandler.NewAppStatusHandlerMock())
	require.NoError(t, err)
	root := []byte("deployed")
	accounts := &state.AccountsStub{
		CommitCalled: func() ([]byte, error) {
			return root, nil
		},
	}
	node := &integrationTests.TestProcessorNode{BlockChain: chain, AccntState: accounts}

	require.NoError(t, commitDelegationState(node, false))
	require.Empty(t, chain.GetCurrentBlockRootHash())
	require.ErrorIs(t, commitDelegationState(node, true), process.ErrNilBlockHeader)

	require.NoError(t, chain.SetGenesisHeader(&block.Header{RootHash: []byte("genesis")}))
	require.NoError(t, commitDelegationState(node, true))
	require.Equal(t, root, chain.GetCurrentBlockRootHash())

	root = []byte("staked")
	require.NoError(t, commitDelegationState(node, true))
	require.Equal(t, root, chain.GetCurrentBlockRootHash())
	require.Equal(t, root, chain.GetCurrentBlockHeader().GetRootHash())
	require.Equal(t, []byte("genesis"), chain.GetGenesisHeader().GetRootHash())

	commitErr := errors.New("commit failed")
	accounts.CommitCalled = func() ([]byte, error) { return nil, commitErr }
	require.ErrorIs(t, commitDelegationState(node, true), commitErr)
	require.Equal(t, root, chain.GetCurrentBlockRootHash())
}

func TestRunDelegationQueries(t *testing.T) {
	t.Parallel()

	queryErr := errors.New("query failed")
	tests := []struct {
		name            string
		output          *vmcommon.VMOutput
		err             error
		expectedErr     error
		expectedMessage string
	}{
		{name: "success", output: &vmcommon.VMOutput{ReturnCode: vmcommon.Ok}},
		{name: "service error", err: queryErr, expectedErr: queryErr},
		{name: "missing output", expectedErr: process.ErrNilVMOutput},
		{name: "VM error", output: &vmcommon.VMOutput{ReturnCode: vmcommon.ExecutionFailed, ReturnMessage: "missing trie"}, expectedMessage: "missing trie"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var calls []string
			service := &mock.SCQueryServiceStub{
				ExecuteQueryCalled: func(query *process.SCQuery) (*vmcommon.VMOutput, common.BlockInfo, error) {
					calls = append(calls, query.FuncName)
					if query.FuncName == "getClaimableRewards" {
						return &vmcommon.VMOutput{ReturnCode: vmcommon.Ok}, nil, nil
					}
					return test.output, nil, test.err
				},
			}

			err := runDelegationQueries(service, []byte("contract"), [][]byte{[]byte("user")}, 1, 1, common.GetClosedUnbufferedChannel())
			require.Equal(t, []string{"getClaimableRewards", "getUserStakeByType"}, calls)
			if test.expectedMessage != "" {
				require.ErrorContains(t, err, "getUserStakeByType")
				require.ErrorContains(t, err, test.expectedMessage)
				return
			}
			require.ErrorIs(t, err, test.expectedErr)
		})
	}
}
