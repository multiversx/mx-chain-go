package block_test

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/multiversx/mx-chain-core-go/data"
	coreBlock "github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/stretchr/testify/require"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/process/block"
	"github.com/multiversx/mx-chain-go/process/block/preprocess"
	"github.com/multiversx/mx-chain-go/process/mock"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"

	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/testscommon/economicsmocks"
)

const (
	maxGasLimitPerBlock     = uint64(400)
	maxGasLimitPerMiniBlock = uint64(100)
	maxGasLimitPerTx        = uint64(10)
)

var expectedError = errors.New("expected error")

func getMockArgsGasConsumption() block.ArgsGasConsumption {
	return block.ArgsGasConsumption{
		EconomicsFee: &economicsmocks.EconomicsHandlerMock{
			MaxGasLimitPerBlockCalled: func(shardID uint32) uint64 {
				return maxGasLimitPerBlock
			},
			MaxGasLimitPerMiniBlockCalled: func(shardID uint32) uint64 {
				return maxGasLimitPerMiniBlock
			},
			MaxGasLimitPerTxCalled: func() uint64 {
				return maxGasLimitPerTx
			},
			MaxGasLimitPerBlockForSafeCrossShardCalled: func() uint64 {
				return maxGasLimitPerBlock
			},
		},
		ShardCoordinator: &mock.ShardCoordinatorStub{},
		GasHandler: &mock.GasHandlerMock{
			ComputeGasProvidedByTxCalled: func(txSenderShardId uint32, txReceiverSharedId uint32, txHandler data.TransactionHandler) (uint64, uint64, error) {
				return txHandler.GetGasLimit(), txHandler.GetGasLimit(), nil
			},
		},
		BlockCapacityOverestimationFactor: 200,
		PercentDecreaseLimitsStep:         10,
		BlockSizeComputation:              &testscommon.BlockSizeComputationStub{},
		BlockTracker:                      &mock.BlockTrackerMock{},
	}
}

func generateTxs(gasLimitPerTx uint64, numTxs uint32) ([][]byte, []data.TransactionHandler) {
	txs := make([]data.TransactionHandler, 0, numTxs)
	txHashes := make([][]byte, 0, numTxs)
	for i := uint32(0); i < numTxs; i++ {
		txs = append(txs, &transaction.Transaction{
			GasLimit: gasLimitPerTx,
		})
		txHashes = append(txHashes, []byte(fmt.Sprintf("hash_%d", i)))
	}

	return txHashes, txs
}

func generateTxsForMb(gasLimitPerTx uint64, numTxs uint32) []data.TransactionHandler {
	_, txs := generateTxs(gasLimitPerTx, numTxs)
	return txs
}

func generateTxsForMiniBlocks(mbs []data.MiniBlockHeaderHandler) map[string][]data.TransactionHandler {
	txs := make(map[string][]data.TransactionHandler, len(mbs))
	for _, mb := range mbs {
		_, txs[string(mb.GetHash())] = generateTxs(maxGasLimitPerTx, mb.GetTxCount())
	}

	return txs
}

func generateMiniBlocks(numOfMiniBlocks int, numTxsInMiniBlock uint32) []data.MiniBlockHeaderHandler {
	mbs := make([]data.MiniBlockHeaderHandler, numOfMiniBlocks)
	for i := 0; i < numOfMiniBlocks; i++ {
		mbs[i] = &coreBlock.MiniBlockHeader{
			Hash:    []byte(fmt.Sprintf("mb%d", i)),
			TxCount: numTxsInMiniBlock,
		}
	}
	return mbs
}

func TestNewGasConsumption(t *testing.T) {
	t.Parallel()

	t.Run("nil economics handler should error", func(t *testing.T) {
		t.Parallel()

		args := getMockArgsGasConsumption()
		args.EconomicsFee = nil
		gc, err := block.NewGasConsumption(args)
		require.Nil(t, gc)
		require.Equal(t, process.ErrNilEconomicsFeeHandler, err)
	})
	t.Run("nil shard coordinator should error", func(t *testing.T) {
		t.Parallel()

		args := getMockArgsGasConsumption()
		args.ShardCoordinator = nil
		gc, err := block.NewGasConsumption(args)
		require.Nil(t, gc)
		require.Equal(t, process.ErrNilShardCoordinator, err)
	})
	t.Run("nil gas handler should error", func(t *testing.T) {
		t.Parallel()

		args := getMockArgsGasConsumption()
		args.GasHandler = nil
		gc, err := block.NewGasConsumption(args)
		require.Nil(t, gc)
		require.Equal(t, process.ErrNilGasHandler, err)
	})
	t.Run("invalid block overestimation factor should error", func(t *testing.T) {
		t.Parallel()

		args := getMockArgsGasConsumption()
		args.BlockCapacityOverestimationFactor = 5
		gc, err := block.NewGasConsumption(args)
		require.Nil(t, gc)
		require.True(t, errors.Is(err, process.ErrInvalidValue))
	})
	t.Run("nil block tracker should error", func(t *testing.T) {
		t.Parallel()

		args := getMockArgsGasConsumption()
		args.BlockTracker = nil
		gc, err := block.NewGasConsumption(args)
		require.Nil(t, gc)
		require.True(t, errors.Is(err, process.ErrNilBlockTracker))
	})
	t.Run("should work", func(t *testing.T) {
		t.Parallel()

		gc, err := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)
		require.NoError(t, err)
	})
}

func TestGasConsumption_IsInterfaceNil(t *testing.T) {
	t.Parallel()

	args := getMockArgsGasConsumption()
	args.EconomicsFee = nil
	gc, _ := block.NewGasConsumption(args)
	require.True(t, gc.IsInterfaceNil())

	gc, _ = block.NewGasConsumption(getMockArgsGasConsumption())
	require.False(t, gc.IsInterfaceNil())
}

func TestGasConsumption_AddIncomingMiniBlocks(t *testing.T) {
	t.Parallel()

	t.Run("empty mini blocks should early exit", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(nil, nil)
		require.NoError(t, err)
		require.Zero(t, pendingMbs)
		require.Equal(t, -1, lastMbIndex)
	})
	t.Run("missing txs for mini block", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks([]data.MiniBlockHeaderHandler{&coreBlock.MiniBlockHeader{}}, map[string][]data.TransactionHandler{"mb1": generateTxsForMb(maxGasLimitPerTx, 1)})
		require.True(t, errors.Is(err, process.ErrInvalidValue))
		require.True(t, strings.Contains(err.Error(), "could not find mini block hash in transactions map"))
		require.Zero(t, pendingMbs)
		require.Equal(t, -1, lastMbIndex)
	})
	t.Run("number of txs for mini block differ from the ones in mini block", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		mbs := generateMiniBlocks(1, 5)
		txs := generateTxsForMiniBlocks(mbs)
		txs[string(mbs[0].GetHash())] = txs[string(mbs[0].GetHash())][1:] // remove one tx
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txs)
		require.True(t, errors.Is(err, process.ErrInvalidValue))
		require.True(t, strings.Contains(err.Error(), "the provided mini block does not match the number of transactions provided"))
		require.Zero(t, pendingMbs)
		require.Equal(t, -1, lastMbIndex)
	})
	t.Run("ComputeGasProvidedByTx fails", func(t *testing.T) {
		t.Parallel()

		args := getMockArgsGasConsumption()
		args.GasHandler = &mock.GasHandlerMock{
			ComputeGasProvidedByTxCalled: func(txSenderShardId uint32, txReceiverSharedId uint32, txHandler data.TransactionHandler) (uint64, uint64, error) {
				return 0, 0, expectedError
			},
		}
		gc, _ := block.NewGasConsumption(args)
		require.NotNil(t, gc)

		mbs := generateMiniBlocks(1, 5)
		txs := generateTxsForMiniBlocks(mbs)
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txs)
		require.Equal(t, expectedError, err)
		require.Zero(t, pendingMbs)
		require.Equal(t, -1, lastMbIndex)
	})
	t.Run("one tx exceeds the maximum gas limit per tx", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		mbs := generateMiniBlocks(1, 5)
		txs := generateTxsForMiniBlocks(mbs)
		txs[string(mbs[0].GetHash())][0] = generateTxsForMb(maxGasLimitPerTx+1, 1)[0] // overwrite first tx
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txs)
		require.Equal(t, process.ErrMaxGasLimitPerTransactionIsReached, err)
		require.Zero(t, pendingMbs)
		require.Equal(t, -1, lastMbIndex)
	})
	t.Run("mini block limit exceeded", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		mbs := generateMiniBlocks(1, 21) // too many txs
		txs := generateTxsForMiniBlocks(mbs)
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txs)
		require.Equal(t, process.ErrMaxGasLimitPerMiniBlockIsReached, err)
		require.Zero(t, pendingMbs)
		require.Equal(t, -1, lastMbIndex)
	})
	t.Run("tx limit exceeded", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		mbs := generateMiniBlocks(1, 1)
		txs := generateTxsForMiniBlocks(mbs)
		providedGasLimitForTx := maxGasLimitPerTx + 1
		_, txs[string(mbs[0].GetHash())] = generateTxs(providedGasLimitForTx, mbs[0].GetTxCount())
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txs)
		require.Equal(t, process.ErrMaxGasLimitPerTransactionIsReached, err)
		require.Zero(t, pendingMbs)
		require.Equal(t, -1, lastMbIndex)
	})
	t.Run("should work within limits and multiple calls", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		mbs := generateMiniBlocks(3, 5)
		txs := generateTxsForMiniBlocks(mbs)
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txs)
		require.NoError(t, err)
		require.Zero(t, pendingMbs) // no pending mini blocks, we are within limits
		require.Equal(t, len(mbs)-1, lastMbIndex)

		// should allow multiple calls
		lastMbIndex, pendingMbs, err = gc.AddIncomingMiniBlocks(mbs, txs)
		require.NoError(t, err)
		require.Zero(t, pendingMbs) // no pending mini blocks, we are still within limits
		require.Equal(t, len(mbs)-1, lastMbIndex)

		require.Equal(t, 30*maxGasLimitPerTx, gc.TotalGasConsumedInSelfShard()) // 3 mbs of 5 txs from 2 different calls
	})
	t.Run("should work with one tx that has more gas than max gas per mini block limit", func(t *testing.T) {
		t.Parallel()

		args := getMockArgsGasConsumption()
		args.EconomicsFee = &economicsmocks.EconomicsHandlerMock{
			MaxGasLimitPerBlockCalled: func(shardID uint32) uint64 {
				return maxGasLimitPerBlock
			},
			MaxGasLimitPerMiniBlockCalled: func(shardID uint32) uint64 {
				return maxGasLimitPerMiniBlock
			},
			MaxGasLimitPerTxCalled: func() uint64 {
				// allow txs with higher limit than one mini block
				return maxGasLimitPerMiniBlock * 2
			},
			MaxGasLimitPerBlockForSafeCrossShardCalled: func() uint64 {
				return maxGasLimitPerBlock
			},
		}
		gc, _ := block.NewGasConsumption(args)
		require.NotNil(t, gc)

		mbs := generateMiniBlocks(1, 1)
		txs := generateTxsForMiniBlocks(mbs)
		// generate one tx that exceeds the mini block limit
		providedGasLimitForTx := maxGasLimitPerMiniBlock + 1
		_, txs[string(mbs[0].GetHash())] = generateTxs(providedGasLimitForTx, mbs[0].GetTxCount())
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txs)
		require.NoError(t, err)
		require.Zero(t, pendingMbs) // no pending mini blocks, we are within limits
		require.Equal(t, len(mbs)-1, lastMbIndex)

		require.Equal(t, providedGasLimitForTx, gc.TotalGasConsumedInSelfShard()) // 1 mb of 1 tx
	})
	t.Run("should work and save pending mini blocks", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		// maxGasLimitPerBlock = 400
		// half of it * factor (200% by default) will be used for mini blocks
		// thus 400 is the total max limit for mini blocks
		// 5 txs in each mb with a gas limit of 10 => gasLimitPerMb = 50
		// so the limit will be reached after 8 mini blocks
		// calling with 10 mini blocks should add 8 to the block and save 2 as pending
		mbs := generateMiniBlocks(10, 5)
		txs := generateTxsForMiniBlocks(mbs)
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txs)
		require.NoError(t, err)
		require.Equal(t, 2, pendingMbs)  // 2 pending mini blocks
		require.Equal(t, 7, lastMbIndex) // last index saved 7

		require.Equal(t, maxGasLimitPerTx*8*5, gc.TotalGasConsumedInSelfShard()) // 8 mbs of 5 txs each

		// full space for txs left although mini blocks reached the limit
		bandwidthForTxs := gc.GetBandwidthForTransactions()
		require.Equal(t, maxGasLimitPerBlock, bandwidthForTxs)

		pending := gc.GetPendingMiniBlocks()
		require.Len(t, pending, 2)

		// calling again after already saving pending should append them as pending
		mbs = generateMiniBlocks(2, 5)
		txs = generateTxsForMiniBlocks(mbs)
		lastMbIndex, pendingMbs, err = gc.AddIncomingMiniBlocks(mbs, txs)
		require.NoError(t, err)
		require.Equal(t, len(mbs), pendingMbs) // all saved as pending
		require.Equal(t, -1, lastMbIndex)      // all saved as pending
		pending = gc.GetPendingMiniBlocks()
		require.Len(t, pending, 4)
	})
}

func TestGasConsumption_ProposalEpochDeterminesPendingCapacity(t *testing.T) {
	t.Parallel()
	args := getMockArgsGasConsumption()
	fees := args.EconomicsFee.(*economicsmocks.EconomicsHandlerMock)
	fees.ComputeGasLimitCalled = func(tx data.TransactionWithFeeHandler) uint64 { return tx.GetGasLimit() }
	fees.ComputeGasLimitInEpochCalled = func(tx data.TransactionWithFeeHandler, epoch uint32) uint64 {
		require.Equal(t, uint32(17), epoch)
		return 10
	}
	fees.MaxGasLimitPerTxInEpochCalled = func(epoch uint32) uint64 {
		require.Equal(t, uint32(17), epoch)
		return 11
	}
	handler, err := preprocess.NewGasComputation(fees, &testscommon.TxTypeHandlerMock{}, enableEpochsHandlerMock.NewEnableEpochsHandlerStub(common.SCDeployFlag))
	require.NoError(t, err)
	args.GasHandler = handler
	gc, err := block.NewGasConsumption(args)
	require.NoError(t, err)
	mbs := generateMiniBlocks(9, 5)
	_, pending, err := gc.AddIncomingMiniBlocks(mbs, generateTxsForMiniBlocks(mbs))
	require.NoError(t, err)
	require.Equal(t, 1, pending)

	// The last 50-gas miniblock fits only if the envelope uses 10 of its declared 11 gas.
	hashes, txs := generateTxs(10, 35)
	tx := txs[34].(*transaction.Transaction)
	tx.Authentication = &transaction.AccountAuthentication{}
	tx.GasLimit = 11
	added, extra, err := gc.AddOutgoingTransactions(hashes, txs, 17, false)
	require.NoError(t, err)
	require.Equal(t, hashes, added)
	require.Equal(t, mbs[8:], extra)
	require.Equal(t, 2*maxGasLimitPerBlock, gc.TotalGasConsumedInSelfShard())

	gc.Reset()
	tx.GasLimit = 12
	added, _, err = gc.AddOutgoingTransactions(hashes[34:], txs[34:], 17, false)
	require.NoError(t, err)
	require.Empty(t, added)
	_, _, err = gc.AddOutgoingTransactions(hashes[:1], []data.TransactionHandler{nil}, 17, false)
	require.ErrorIs(t, err, process.ErrNilTransaction)
}

func TestGasConsumption_AddOutgoingTransactions(t *testing.T) {
	t.Parallel()

	t.Run("different lengths should error", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		txHashes, txs := generateTxs(maxGasLimitPerTx, 10)
		txHashes = txHashes[:len(txs)-1]
		_, _, err := gc.AddOutgoingTransactions(txHashes, txs, 0, true)
		require.Equal(t, process.ErrInvalidValue, err)
	})
	t.Run("ComputeGasProvidedByTx fails", func(t *testing.T) {
		t.Parallel()

		args := getMockArgsGasConsumption()
		args.GasHandler = &mock.GasHandlerMock{
			ComputeGasProvidedByTxCalled: func(txSenderShardId uint32, txReceiverSharedId uint32, txHandler data.TransactionHandler) (uint64, uint64, error) {
				return 0, 0, expectedError
			},
		}
		gc, _ := block.NewGasConsumption(args)
		require.NotNil(t, gc)

		txHashes, txs := generateTxs(maxGasLimitPerTx, 1)
		addedTxs, addedPendingMbs, err := gc.AddOutgoingTransactions(txHashes, txs, 0, true)
		require.NoError(t, err)
		require.Zero(t, len(addedTxs))
		require.Zero(t, len(addedPendingMbs))
	})
	t.Run("one tx exceeds the maximum gas limit per tx", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		txHashes, txs := generateTxs(maxGasLimitPerTx+1, 1)
		addedTxs, addedPendingMbs, err := gc.AddOutgoingTransactions(txHashes, txs, 0, true)
		require.NoError(t, err)
		require.Zero(t, len(addedTxs))
		require.Zero(t, len(addedPendingMbs))
	})
	t.Run("should work within limits, no pending mbs, multiple calls", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		txHashes, txs := generateTxs(maxGasLimitPerTx, 10)
		addedTxs, addedPendingMbs, err := gc.AddOutgoingTransactions(txHashes, txs, 0, true)
		require.NoError(t, err)
		require.Equal(t, len(txs), len(addedTxs))
		require.Zero(t, len(addedPendingMbs))

		require.Equal(t, 10*maxGasLimitPerTx, gc.TotalGasConsumedInSelfShard())

		addedTxs, addedPendingMbs, err = gc.AddOutgoingTransactions(txHashes, txs, 0, true)
		require.NoError(t, err)
		require.Equal(t, len(txs), len(addedTxs))

		require.Equal(t, 20*maxGasLimitPerTx, gc.TotalGasConsumedInSelfShard())
		require.Zero(t, len(addedPendingMbs))
	})
	t.Run("should work within limits and continue adding pending mini blocks to fill the block", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		// maxGasLimitPerBlock = 400
		// half of it * factor (200% by default) will be used for mini blocks
		// thus 400 is the total max limit for mini blocks
		// 5 txs in each mb with a gas limit of 10 => gasLimitPerMb = 50
		// adding 11 mbs will lead to adding 8 and saving 3 as pending
		mbs := generateMiniBlocks(11, 5)
		txsInMBs := generateTxsForMiniBlocks(mbs)
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txsInMBs)
		require.NoError(t, err)
		require.Equal(t, 3, pendingMbs)  // 3 pending mini blocks
		require.Equal(t, 7, lastMbIndex) // last index saved 7

		pending := gc.GetPendingMiniBlocks()
		require.Len(t, pending, 3)

		// maxGasLimitPerBlock = 400
		// half of it * factor (200% by default) will be used for txs
		// thus 400 is the total max limit for transactions
		// will add all as there is space left from mini blocks
		// adding 30 txs will lead to an empty space of 100 worth of gas (enough only for 2 more blocks)
		txHashes, txs := generateTxs(maxGasLimitPerTx, 30)
		addedTxs, addedPendingMbs, err := gc.AddOutgoingTransactions(txHashes, txs, 0, true)
		require.NoError(t, err)
		require.Equal(t, len(txs), len(addedTxs)) // added all
		require.Equal(t, 2, len(addedPendingMbs)) // added 2 pending mbs

		require.Equal(t, maxGasLimitPerBlock*2, gc.TotalGasConsumedInSelfShard()) // *2 due to the 200% factor

		pending = gc.GetPendingMiniBlocks()
		require.Len(t, pending, 1) // one mb was saved as pending, not enough space
	})
	t.Run("should work with empty transactions and continue adding pending mini blocks to fill the block", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		// maxGasLimitPerBlock = 400
		// half of it * factor (200% by default) will be used for mini blocks
		// thus 400 is the total max limit for mini blocks
		// 5 txs in each mb with a gas limit of 10 => gasLimitPerMb = 50
		// adding 10 mbs will lead to adding 8 and saving 2 as pending
		mbs := generateMiniBlocks(10, 5)
		txsInMBs := generateTxsForMiniBlocks(mbs)
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txsInMBs)
		require.NoError(t, err)
		require.Equal(t, 2, pendingMbs)  // 2 pending mini blocks
		require.Equal(t, 7, lastMbIndex) // last index saved 7

		pending := gc.GetPendingMiniBlocks()
		require.Len(t, pending, 2)

		addedTxs, addedPendingMbs, err := gc.AddOutgoingTransactions(nil, nil, 0, true)
		require.NoError(t, err)
		require.Zero(t, len(addedTxs))
		require.Equal(t, 2, len(addedPendingMbs)) // added the 2 pending mini blocks

		expectedTotalConsumed := 5 * 10 * maxGasLimitPerTx // initial 10 blocks of 5 txs
		require.Equal(t, expectedTotalConsumed, gc.TotalGasConsumedInSelfShard())

		pending = gc.GetPendingMiniBlocks()
		require.Len(t, pending, 0)
	})
	t.Run("first pending mini block that does not fit remains pending", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		miniBlocks := generateMiniBlocks(9, 5)
		transactionsInMiniBlocks := generateTxsForMiniBlocks(miniBlocks)
		lastMiniBlockIndex, pendingMiniBlocks, err := gc.AddIncomingMiniBlocks(miniBlocks, transactionsInMiniBlocks)
		require.NoError(t, err)
		require.Equal(t, 7, lastMiniBlockIndex)
		require.Equal(t, 1, pendingMiniBlocks)

		txHashes, transactions := generateTxs(maxGasLimitPerTx, 40)
		_, addedPendingMiniBlocks, err := gc.AddOutgoingTransactions(txHashes, transactions, 0, true)
		require.NoError(t, err)
		require.Empty(t, addedPendingMiniBlocks)
		require.Equal(t, []data.MiniBlockHeaderHandler{miniBlocks[8]}, gc.GetPendingMiniBlocks())
	})
	t.Run("should work with multiple destination shards", func(t *testing.T) {
		t.Parallel()

		cnt := uint64(0)
		increaseCnt := func() {
			cnt++
		}
		numCrossShardTxs := uint64(30)
		args := getMockArgsGasConsumption()
		args.ShardCoordinator = &mock.ShardCoordinatorStub{
			ComputeIdCalled: func(address []byte) uint32 {
				defer increaseCnt()
				if cnt < numCrossShardTxs {
					return 1 // first 40 txs going to shard 1, won't exceed the limit
				}

				return 0
			},
		}
		args.GasHandler = &mock.GasHandlerMock{
			ComputeGasProvidedByTxCalled: func(txSenderShardId uint32, txReceiverSharedId uint32, txHandler data.TransactionHandler) (uint64, uint64, error) {
				if txSenderShardId == txReceiverSharedId {
					return maxGasLimitPerTx, maxGasLimitPerTx, nil
				}

				return maxGasLimitPerTx / 2, maxGasLimitPerTx / 2, nil
			},
		}
		gc, _ := block.NewGasConsumption(args)
		require.NotNil(t, gc)

		// maxGasLimitPerBlock = 400
		// half of it * factor (200% by default) will be used for txs
		// thus 400 is the total max limit for transactions
		// will add all as there is space left from mini blocks
		totalTxs := uint64(50)
		numIntraTxs := totalTxs - numCrossShardTxs
		txHashes, txs := generateTxs(maxGasLimitPerTx, uint32(totalTxs))
		addedTxs, _, err := gc.AddOutgoingTransactions(txHashes, txs, 0, true)
		require.NoError(t, err)
		require.Equal(t, len(txs), len(addedTxs))

		gasConsumedInSelf := numCrossShardTxs*maxGasLimitPerTx/2 + numIntraTxs*maxGasLimitPerTx
		require.Equal(t, gasConsumedInSelf, gc.TotalGasConsumedInSelfShard())
		require.Equal(t, numCrossShardTxs*maxGasLimitPerTx/2, gc.TotalGasConsumedInShard(1))
	})
	t.Run("should work with max limits", func(t *testing.T) {
		t.Parallel()

		args := getMockArgsGasConsumption()
		rcvAddress := []byte("receiver")
		args.ShardCoordinator = &mock.ShardCoordinatorStub{
			ComputeIdCalled: func(address []byte) uint32 {
				if string(address) == string(rcvAddress) {
					return 1
				}

				return 0
			},
		}
		economicsFeeMock, ok := args.EconomicsFee.(*economicsmocks.EconomicsHandlerMock)
		require.True(t, ok)
		economicsFeeMock.MaxGasLimitPerTxCalled = func() uint64 {
			return maxGasLimitPerBlock
		}

		args.GasHandler = &mock.GasHandlerMock{
			ComputeGasProvidedByTxCalled: func(txSenderShardId uint32, txReceiverSharedId uint32, txHandler data.TransactionHandler) (uint64, uint64, error) {
				return maxGasLimitPerTx, maxGasLimitPerBlock, nil
			},
		}
		gc, _ := block.NewGasConsumption(args)
		require.NotNil(t, gc)

		// maxGasLimitPerBlock = 400
		// half of it * factor (200% by default) will be used for txs
		// thus 400 is the total max limit for block
		// will add both transactions
		txHashes, txs := generateTxs(maxGasLimitPerBlock, 2)
		txs[0].SetRcvAddr(rcvAddress)
		txs[1].SetRcvAddr(rcvAddress)
		addedTxs, _, err := gc.AddOutgoingTransactions(txHashes, txs, 0, true)
		require.NoError(t, err)
		require.Equal(t, len(txs), len(addedTxs))

		require.Equal(t, 2*maxGasLimitPerTx, gc.TotalGasConsumedInSelfShard())
		require.Equal(t, 2*maxGasLimitPerBlock, gc.TotalGasConsumedInShard(1))
	})
}

func TestGasConsumption_Reset(t *testing.T) {
	t.Parallel()

	gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
	require.NotNil(t, gc)

	// maxGasLimitPerBlock = 400
	// half of it * factor (200% by default) will be used for mini blocks
	// thus 400 is the total max limit for mini blocks
	// 5 txs in each mb with a gas limit of 10 => gasLimitPerMb = 50
	// adding 10 mbs will lead to adding 8 and saving 2 as pending
	mbs := generateMiniBlocks(10, 5)
	txsInMBs := generateTxsForMiniBlocks(mbs)
	lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txsInMBs)
	require.NoError(t, err)
	require.Equal(t, 2, pendingMbs)  // 2 pending mini blocks
	require.Equal(t, 7, lastMbIndex) // last index saved 7

	// maxGasLimitPerBlock = 400
	// half of it * factor (200% by default) will be used for txs
	// thus 400 is the total max limit for transactions
	// will add all as there is space left from mini blocks
	// adding 30 txs will lead to an empty space of 100 worth of gas (enough for 2 more blocks)
	txHashes, txs := generateTxs(maxGasLimitPerTx, 30)
	addedTxs, _, err := gc.AddOutgoingTransactions(txHashes, txs, 0, true)
	require.NoError(t, err)
	require.Equal(t, len(txs), len(addedTxs)) // added all

	// call reset, block is full
	gc.Reset()
	require.Equal(t, uint64(0), gc.TotalGasConsumedInSelfShard())
}

func TestGasConsumption_DecreaseOutgoingLimit(t *testing.T) {
	t.Parallel()

	gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
	require.NotNil(t, gc)

	// calling a lot of times to reach min limit and simulate possible overflow
	for i := 0; i < 100; i++ {
		gc.DecreaseOutgoingLimit()
	}

	// outgoing limit should be at lowest, 0
	txHashes, txs := generateTxs(maxGasLimitPerTx, 3)
	addedTxs, _, err := gc.AddOutgoingTransactions(txHashes, txs, 0, true)
	require.NoError(t, err)
	require.Zero(t, len(addedTxs)) // nothing added

	// calling reset should not reset the block limit
	gc.Reset()

	// calling reset should reset the limit
	gc.ResetOutgoingLimit()
	gc.Reset() // required to reset the state

	txHashes, txs = generateTxs(maxGasLimitPerTx, 30)
	addedTxs, _, err = gc.AddOutgoingTransactions(txHashes, txs, 0, true)
	require.NoError(t, err)
	require.Equal(t, len(txs), len(addedTxs)) // added all
}

func TestGasConsumption_DecreaseIncomingLimit(t *testing.T) {
	t.Parallel()

	gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
	require.NotNil(t, gc)

	// calling a lot of times to reach min limit and simulate possible overflow
	for i := 0; i < 100; i++ {
		gc.DecreaseIncomingLimit()
	}

	// incoming limit should be at lowest, 0
	mbs := generateMiniBlocks(2, 2)
	txsForMBs := generateTxsForMiniBlocks(mbs)
	lastMBIndex, pendingMBs, err := gc.AddIncomingMiniBlocks(mbs, txsForMBs)
	require.NoError(t, err)
	require.Equal(t, -1, lastMBIndex) // nothing added
	require.Zero(t, pendingMBs)       // nothing pending

	// calling reset should not reset the block limit
	gc.Reset()

	// should be ok to add txs, only the limit for incoming was decreased
	txHashes, txs := generateTxs(maxGasLimitPerTx, 30)
	addedTxs, _, err := gc.AddOutgoingTransactions(txHashes, txs, 0, true)
	require.NoError(t, err)
	require.Equal(t, len(txs), len(addedTxs)) // added all

	// calling reset should reset the limit
	gc.ResetIncomingLimit()
	gc.Reset() // required to reset the state

	mbs = generateMiniBlocks(10, 5)
	txsForMBs = generateTxsForMiniBlocks(mbs)
	lastMBIndex, pendingMBs, err = gc.AddIncomingMiniBlocks(mbs, txsForMBs)
	require.NoError(t, err)
	require.Equal(t, 7, lastMBIndex) // added 7
	require.Equal(t, 2, pendingMBs)  // 2 pending

	// zeroing the limit should not allow adding more pending mini blocks after transactions
	gc.ZeroIncomingLimit()
	txHashes, txs = generateTxs(maxGasLimitPerTx, 30)
	addedTxs, _, err = gc.AddOutgoingTransactions(txHashes, txs, 0, true)
	require.NoError(t, err)
	require.Equal(t, len(txs), len(addedTxs))           // added all
	require.Equal(t, 2, len(gc.GetPendingMiniBlocks())) // still have the 2 mini blocks as pending
}

func TestGasConsumption_ZeroOutgoingLimit(t *testing.T) {
	t.Parallel()

	gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
	require.NotNil(t, gc)

	// set the outgoing limit to zero
	gc.ZeroOutgoingLimit()

	// outgoing limit should be at 0, no txs should be added
	txHashes, txs := generateTxs(maxGasLimitPerTx, 3)
	addedTxs, _, err := gc.AddOutgoingTransactions(txHashes, txs, 0, true)
	require.NoError(t, err)
	require.Equal(t, 0, len(addedTxs)) // no txs added

	// calling reset should not reset the block limit
	gc.Reset()

	// adding txs should still not be allowed
	txHashes, txs = generateTxs(maxGasLimitPerTx, 3)
	addedTxs, _, err = gc.AddOutgoingTransactions(txHashes, txs, 0, true)
	require.NoError(t, err)
	require.Equal(t, 0, len(addedTxs)) // no txs added

	// calling ResetOutgoingLimit should restore the limit
	gc.ResetOutgoingLimit()
	gc.Reset() // required to reset the state

	txHashes, txs = generateTxs(maxGasLimitPerTx, 30)
	addedTxs, _, err = gc.AddOutgoingTransactions(txHashes, txs, 0, true)
	require.NoError(t, err)
	require.Equal(t, len(txs), len(addedTxs)) // added all
}

func TestGasConsumption_ZeroIncomingLimit(t *testing.T) {
	t.Parallel()

	gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
	require.NotNil(t, gc)

	// set the incoming limit to zero
	gc.ZeroIncomingLimit()

	// incoming limit should be at 0, no mini blocks should be added
	mbs := generateMiniBlocks(2, 2)
	txsForMBs := generateTxsForMiniBlocks(mbs)
	lastMBIndex, pendingMBs, err := gc.AddIncomingMiniBlocks(mbs, txsForMBs)
	require.NoError(t, err)
	require.Equal(t, -1, lastMBIndex) // no mbs added
	require.Zero(t, pendingMBs)       // no pending mbs

	// calling reset should not reset the block limit
	gc.Reset()

	// adding mbs should still not be allowed
	mbs = generateMiniBlocks(2, 2)
	txsForMBs = generateTxsForMiniBlocks(mbs)
	lastMBIndex, pendingMBs, err = gc.AddIncomingMiniBlocks(mbs, txsForMBs)
	require.NoError(t, err)
	require.Equal(t, -1, lastMBIndex) // no mbs added
	require.Zero(t, pendingMBs)       // no pending mbs

	// should be ok to add txs, only the limit for incoming was zeroed
	txHashes, txs := generateTxs(maxGasLimitPerTx, 30)
	addedTxs, _, err := gc.AddOutgoingTransactions(txHashes, txs, 0, true)
	require.NoError(t, err)
	require.Equal(t, len(txs), len(addedTxs)) // added all

	// calling ResetIncomingLimit should restore the limit
	gc.ResetIncomingLimit()
	gc.Reset() // required to reset the state

	mbs = generateMiniBlocks(2, 10)
	txsForMBs = generateTxsForMiniBlocks(mbs)
	lastMBIndex, pendingMBs, err = gc.AddIncomingMiniBlocks(mbs, txsForMBs)
	require.NoError(t, err)
	require.Equal(t, 1, lastMBIndex) // added all
	require.Zero(t, pendingMBs)      // added all
}

func TestGasConsumption_CrossShardStuck(t *testing.T) {
	t.Parallel()

	args := getMockArgsGasConsumption()

	stuckShard := uint32(2)
	notStuckShard := uint32(1)

	args.BlockTracker = &mock.BlockTrackerMock{
		IsShardStuckCalled: func(shardId uint32) bool {
			return shardId == stuckShard
		},
	}

	rcvAddr1 := []byte("rcv1")

	args.ShardCoordinator = &mock.ShardCoordinatorStub{
		ComputeIdCalled: func(address []byte) uint32 {
			if bytes.Equal(address, rcvAddr1) {
				return stuckShard
			}

			return notStuckShard
		},
		SelfIdCalled: func() uint32 {
			return notStuckShard
		},
	}

	gc, _ := block.NewGasConsumption(args)
	require.NotNil(t, gc)

	txs := make([]data.TransactionHandler, 0)
	txHashes := make([][]byte, 0)
	txs = append(txs, &transaction.Transaction{
		GasLimit: maxGasLimitPerTx,
	})
	txHashes = append(txHashes, []byte(fmt.Sprintf("hash_%d", 0)))

	txs = append(txs, &transaction.Transaction{
		GasLimit: maxGasLimitPerTx,
		RcvAddr:  rcvAddr1,
	})
	txHashes = append(txHashes, []byte(fmt.Sprintf("hash_%d", 1)))

	addedTxs, _, err := gc.AddOutgoingTransactions(txHashes, txs, 0, true)
	require.NoError(t, err)
	require.Equal(t, 1, len(addedTxs)) // added only one
}

func TestGasConsumption_RevertIncomingMiniBlocks(t *testing.T) {
	t.Parallel()

	t.Run("empty mini block hashes should early exit", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		gc.RevertIncomingMiniBlocks(nil)
	})

	t.Run("revert non-pending mini block should decrease total gas consumed", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		// add mini blocks that will be within limits
		mbs := generateMiniBlocks(3, 5)
		txs := generateTxsForMiniBlocks(mbs)
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txs)
		require.NoError(t, err)
		require.Equal(t, 2, lastMbIndex)
		require.Zero(t, pendingMbs)

		totalGasBeforeRevert := gc.TotalGasConsumedInSelfShard()
		expectedGasPerMb := maxGasLimitPerTx * 5 // 5 txs per mini block

		// revert the first mini block and one none existing for coverage
		gc.RevertIncomingMiniBlocks([][]byte{mbs[0].GetHash(), []byte("non-existent-hash")})

		// total gas should decrease by the gas consumed by the first mini block
		require.Equal(t, totalGasBeforeRevert-expectedGasPerMb, gc.TotalGasConsumedInSelfShard())

		// revert the second and third mini blocks
		gc.RevertIncomingMiniBlocks([][]byte{mbs[1].GetHash(), mbs[2].GetHash()})

		// total gas should be zero now
		require.Equal(t, uint64(0), gc.TotalGasConsumedInSelfShard())
	})

	t.Run("revert pending mini block at first position", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		// add more mini blocks than the limit to create pending ones
		mbs := generateMiniBlocks(10, 5)
		txs := generateTxsForMiniBlocks(mbs)
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txs)
		require.NoError(t, err)
		require.Equal(t, 7, lastMbIndex)
		require.Equal(t, 2, pendingMbs)

		// get pending mini blocks
		pendingMiniBlocks := gc.GetPendingMiniBlocks()
		require.Len(t, pendingMiniBlocks, 2)

		totalGasBeforeRevert := gc.TotalGasConsumedInSelfShard()

		// revert the first pending mini block
		firstPendingHash := mbs[8].GetHash()
		gc.RevertIncomingMiniBlocks([][]byte{firstPendingHash})

		// total gas should stay the same, only a pending mini block was removed
		require.Equal(t, totalGasBeforeRevert, gc.TotalGasConsumedInSelfShard())

		// check that pending mini blocks were updated
		updatedPendingMiniBlocks := gc.GetPendingMiniBlocks()
		require.Len(t, updatedPendingMiniBlocks, 1)
		require.Equal(t, mbs[9].GetHash(), updatedPendingMiniBlocks[0].GetHash())
	})

	t.Run("revert pending mini block at last position", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		// add more mini blocks than the limit to create pending ones
		mbs := generateMiniBlocks(10, 5)
		txs := generateTxsForMiniBlocks(mbs)
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txs)
		require.NoError(t, err)
		require.Equal(t, 7, lastMbIndex)
		require.Equal(t, 2, pendingMbs)

		// get pending mini blocks
		pendingMiniBlocks := gc.GetPendingMiniBlocks()
		require.Len(t, pendingMiniBlocks, 2)

		totalGasBeforeRevert := gc.TotalGasConsumedInSelfShard()

		// revert the last pending mini block (index 9, which is the last in pending)
		lastPendingHash := mbs[9].GetHash()
		gc.RevertIncomingMiniBlocks([][]byte{lastPendingHash})

		// total gas should stay the same, only a pending mini block was removed
		require.Equal(t, totalGasBeforeRevert, gc.TotalGasConsumedInSelfShard())

		// check that pending mini blocks were updated
		updatedPendingMiniBlocks := gc.GetPendingMiniBlocks()
		require.Len(t, updatedPendingMiniBlocks, 1)
		require.Equal(t, mbs[8].GetHash(), updatedPendingMiniBlocks[0].GetHash())
	})

	t.Run("revert pending mini block at middle position", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		// add more mini blocks than the limit to create 3 pending ones
		mbs := generateMiniBlocks(11, 5)
		txs := generateTxsForMiniBlocks(mbs)
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txs)
		require.NoError(t, err)
		require.Equal(t, 7, lastMbIndex)
		require.Equal(t, 3, pendingMbs)

		// get pending mini blocks
		pendingMiniBlocks := gc.GetPendingMiniBlocks()
		require.Len(t, pendingMiniBlocks, 3)

		totalGasBeforeRevert := gc.TotalGasConsumedInSelfShard()

		// revert the middle pending mini block (index 9, which is the middle in pending)
		middlePendingHash := mbs[9].GetHash()
		gc.RevertIncomingMiniBlocks([][]byte{middlePendingHash})

		// total gas should stay the same, only a pending mini block was removed
		require.Equal(t, totalGasBeforeRevert, gc.TotalGasConsumedInSelfShard())

		// check that pending mini blocks were updated
		updatedPendingMiniBlocks := gc.GetPendingMiniBlocks()
		require.Len(t, updatedPendingMiniBlocks, 2)
		require.Equal(t, mbs[8].GetHash(), updatedPendingMiniBlocks[0].GetHash())
		require.Equal(t, mbs[10].GetHash(), updatedPendingMiniBlocks[1].GetHash())
	})

	t.Run("revert multiple mini blocks with mixed pending and non-pending", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		// add mini blocks, some will be pending
		mbs := generateMiniBlocks(10, 5)
		txs := generateTxsForMiniBlocks(mbs)
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txs)
		require.NoError(t, err)
		require.Equal(t, 7, lastMbIndex)
		require.Equal(t, 2, pendingMbs)

		totalGasBeforeRevert := gc.TotalGasConsumedInSelfShard()
		expectedGasPerMb := maxGasLimitPerTx * 5

		// revert both a non-pending mini block (index 0) and a pending one (index 8)
		hashesToRevert := [][]byte{
			mbs[0].GetHash(), // non-pending
			mbs[8].GetHash(), // pending (first in pending)
		}
		gc.RevertIncomingMiniBlocks(hashesToRevert)

		// total gas should decrease only by the non-pending mini block
		require.Equal(t, totalGasBeforeRevert-expectedGasPerMb, gc.TotalGasConsumedInSelfShard())

		// pending mini blocks should be reduced by one
		updatedPendingMiniBlocks := gc.GetPendingMiniBlocks()
		require.Len(t, updatedPendingMiniBlocks, 1)
		require.Equal(t, mbs[9].GetHash(), updatedPendingMiniBlocks[0].GetHash())
	})

	t.Run("revert all pending mini blocks", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		// add mini blocks with pending ones
		mbs := generateMiniBlocks(10, 5)
		txs := generateTxsForMiniBlocks(mbs)
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txs)
		require.NoError(t, err)
		require.Equal(t, 7, lastMbIndex)
		require.Equal(t, 2, pendingMbs)

		totalGasBeforeRevert := gc.TotalGasConsumedInSelfShard()

		// revert all pending mini blocks
		hashesToRevert := [][]byte{
			mbs[8].GetHash(),
			mbs[9].GetHash(),
		}
		gc.RevertIncomingMiniBlocks(hashesToRevert)

		// total gas should stay the same, only pending mini blocks were removed
		require.Equal(t, totalGasBeforeRevert, gc.TotalGasConsumedInSelfShard())

		// no pending mini blocks should remain
		updatedPendingMiniBlocks := gc.GetPendingMiniBlocks()
		require.Len(t, updatedPendingMiniBlocks, 0)
	})
}

func TestGasConsumption_ConcurrentOps(t *testing.T) {
	if testing.Short() {
		t.Skip("this is not a short test")
	}

	require.NotPanics(t, func() {
		mbs := generateMiniBlocks(1, 2)
		mbsHashes := make([][]byte, len(mbs))
		for _, mb := range mbs {
			mbsHashes = append(mbsHashes, mb.GetHash())
		}
		txsInMBs := generateTxsForMiniBlocks(mbs)

		txHashes, txs := generateTxs(maxGasLimitPerTx, 3)

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		numCalls := 1000
		wg := sync.WaitGroup{}
		wg.Add(numCalls)

		for i := 0; i < numCalls; i++ {
			go func(idx int) {
				switch idx % 12 {
				case 0:
					_, _, _ = gc.AddOutgoingTransactions(txHashes, txs, 0, true)
				case 1:
					_, _, _ = gc.AddIncomingMiniBlocks(mbs, txsInMBs)
				case 2:
					gc.Reset()
				case 3:
					gc.DecreaseOutgoingLimit()
				case 4:
					gc.DecreaseIncomingLimit()
				case 5:
					gc.ResetOutgoingLimit()
				case 6:
					gc.ResetIncomingLimit()
				case 7:
					gc.TotalGasConsumedInSelfShard()
				case 8:
					_ = gc.GetPendingMiniBlocks()
				case 9:
					gc.ZeroIncomingLimit()
				case 10:
					gc.ZeroOutgoingLimit()
				case 11:
					gc.RevertIncomingMiniBlocks(mbsHashes)
				default:
					require.Fail(t, "should have not been called")
				}

				wg.Done()
			}(i)
		}

		wg.Wait()
	})
}

func TestGasConsumption_CanAddPendingIncomingMiniBlocks(t *testing.T) {
	t.Parallel()

	t.Run("no pending mini blocks, block partially filled should return true", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		// add some mini blocks but no pending ones
		mbs := generateMiniBlocks(3, 5)
		txs := generateTxsForMiniBlocks(mbs)
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txs)
		require.NoError(t, err)
		require.Equal(t, 2, lastMbIndex)
		require.Zero(t, pendingMbs)

		// no pending mini blocks, enough space left, should return true
		require.True(t, gc.CanAddPendingIncomingMiniBlocks())
	})

	t.Run("pending mini blocks can fit in remaining space", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		// add mini blocks to create some pending ones
		// maxGasLimitPerBlock = 400, half * 200% = 400 for incoming
		// 5 txs * 10 gas = 50 per mb
		// 8 mbs will consume 400, leaving 2 as pending with total 100 gas
		mbs := generateMiniBlocks(10, 5)
		txs := generateTxsForMiniBlocks(mbs)
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txs)
		require.NoError(t, err)
		require.Equal(t, 7, lastMbIndex)
		require.Equal(t, 2, pendingMbs)

		// pending mini blocks consume 100 gas (2 mbs * 5 txs * 10 gas)
		// max limit is 400, consumed is 400, but we have the full tx space available (400)
		require.True(t, gc.CanAddPendingIncomingMiniBlocks())
	})

	t.Run("pending mini blocks cannot fit in remaining space", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		// add mini blocks to create pending ones
		mbs := generateMiniBlocks(10, 5)
		txs := generateTxsForMiniBlocks(mbs)
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txs)
		require.NoError(t, err)
		require.Equal(t, 7, lastMbIndex)
		require.Equal(t, 2, pendingMbs)

		// now fill the transaction space to leave very little room
		// maxGasLimitPerBlock = 400, half * 200% = 400 for txs
		// add 39 txs (390 gas), leaving only 10 gas available
		// already pending mbs need 100 gas, so one more mini block won't fit
		txHashes, txsOutgoing := generateTxs(maxGasLimitPerTx, 39)
		_, _, err = gc.AddOutgoingTransactions(txHashes, txsOutgoing, 0, true)
		require.NoError(t, err)

		// pending mini blocks consume 100 gas
		// total consumed = 400 (incoming) + 390 (outgoing) = 790
		// total block limit is 400 * 2 = 800
		// gasLeft = 800 - 790 = 10
		// maxGasLimitPerMiniBlock (100) > gasLeft (10)
		require.False(t, gc.CanAddPendingIncomingMiniBlocks())
	})

	t.Run("block is full, no space for pending", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		// add mini blocks to create pending ones
		mbs := generateMiniBlocks(10, 5)
		txs := generateTxsForMiniBlocks(mbs)
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txs)
		require.NoError(t, err)
		require.Equal(t, 7, lastMbIndex)
		require.Equal(t, 2, pendingMbs)

		// fill the transaction space completely
		txHashes, txsOutgoing := generateTxs(maxGasLimitPerTx, 40)
		_, _, err = gc.AddOutgoingTransactions(txHashes, txsOutgoing, 0, true)
		require.NoError(t, err)

		require.False(t, gc.CanAddPendingIncomingMiniBlocks())
	})

	t.Run("pending mini blocks exactly fit in remaining space", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		// add mini blocks to create pending ones
		mbs := generateMiniBlocks(10, 5)
		txs := generateTxsForMiniBlocks(mbs)
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txs)
		require.NoError(t, err)
		require.Equal(t, 7, lastMbIndex)
		require.Equal(t, 2, pendingMbs)

		// add 30 txs (300 gas) to leave exactly 100 gas
		txHashes, txsOutgoing := generateTxs(maxGasLimitPerTx, 30)
		_, _, err = gc.AddOutgoingTransactions(txHashes, txsOutgoing, 0, true)
		require.NoError(t, err)

		// pending mini blocks consume 100 gas
		// total consumed = 400 (incoming) + 300 (outgoing) = 700
		// total block limit = 800
		// gasLeft = 800 - 700 = 100
		// space enough for already added pending mini blocks
		require.False(t, gc.CanAddPendingIncomingMiniBlocks())
	})

	t.Run("after incoming limit is zeroed, should return false", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		// add mini blocks to create pending ones
		mbs := generateMiniBlocks(10, 5)
		txs := generateTxsForMiniBlocks(mbs)
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txs)
		require.NoError(t, err)
		require.Equal(t, 7, lastMbIndex)
		require.Equal(t, 2, pendingMbs)

		// zero the incoming limit
		gc.ZeroIncomingLimit()

		require.False(t, gc.CanAddPendingIncomingMiniBlocks())
	})

	t.Run("with transactions added leaving enough space for pending", func(t *testing.T) {
		t.Parallel()

		gc, _ := block.NewGasConsumption(getMockArgsGasConsumption())
		require.NotNil(t, gc)

		// add mini blocks to create pending ones
		mbs := generateMiniBlocks(10, 5)
		txs := generateTxsForMiniBlocks(mbs)
		lastMbIndex, pendingMbs, err := gc.AddIncomingMiniBlocks(mbs, txs)
		require.NoError(t, err)
		require.Equal(t, 7, lastMbIndex)
		require.Equal(t, 2, pendingMbs)

		// add only 10 txs (100 gas), leaving 300 gas available
		txHashes, txsOutgoing := generateTxs(maxGasLimitPerTx, 10)
		_, _, err = gc.AddOutgoingTransactions(txHashes, txsOutgoing, 0, true)
		require.NoError(t, err)

		// pending mini blocks consume 100 gas
		// total consumed = 400 (incoming) + 100 (outgoing) = 500
		// total block limit = 800
		// gasLeft = 800 - 500 = 300
		// should allow 2 more mini blocks
		require.True(t, gc.CanAddPendingIncomingMiniBlocks())
	})
}
