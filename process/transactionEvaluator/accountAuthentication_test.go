package transactionEvaluator

import (
	"bytes"
	"errors"
	"math"
	"math/big"
	"testing"

	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/mock"
	txSimData "github.com/multiversx/mx-chain-go/process/transactionEvaluator/data"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/economicsmocks"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	"github.com/stretchr/testify/require"
)

func estimationAccountTransaction() *transaction.Transaction {
	return &transaction.Transaction{
		Version: 3, ChainID: []byte("T"), Value: big.NewInt(0),
		SndAddr: bytes.Repeat([]byte{1}, 32), RcvAddr: bytes.Repeat([]byte{2}, 32),
		GasPrice: 1000000000, GasLimit: 1000000, Data: []byte("call"),
		Authentication: &transaction.AccountAuthentication{
			FormatVersion: 1, SchemeID: 1, Operation: transaction.AccountOperationNormal,
			PublicKey: []byte{1}, Signature: []byte{1},
		},
	}
}

func TestAccountEstimationPreservesSignedFields(t *testing.T) {
	t.Parallel()
	evaluator, err := NewAPITransactionEvaluator(createArgs())
	require.NoError(t, err)
	for _, field := range []string{"complete", "missing_price", "missing_limit", "missing_signature", "conflicting_signature"} {
		t.Run(field, func(t *testing.T) {
			tx := estimationAccountTransaction()
			switch field {
			case "missing_price":
				tx.GasPrice = 0
			case "missing_limit":
				tx.GasLimit = 0
			case "missing_signature":
				tx.Authentication.Signature = nil
			case "conflicting_signature":
				tx.Signature = []byte{1}
			}
			before, err := tx.Marshal()
			require.NoError(t, err)
			err = evaluator.addMissingFieldsIfNeeded(tx)
			switch field {
			case "complete":
				require.NoError(t, err)
			case "missing_price", "missing_limit":
				require.ErrorIs(t, err, ErrAccountAuthenticationGasFieldsRequired)
			default:
				require.ErrorIs(t, err, transaction.ErrInvalidAccountAuthentication)
			}
			after, marshalErr := tx.Marshal()
			require.NoError(t, marshalErr)
			require.Equal(t, before, after)
		})
	}
}

func TestAccountEstimationRejectsUnavailableQuote(t *testing.T) {
	t.Parallel()
	for _, kind := range []process.TransactionType{process.MoveBalance, process.SCInvoking, process.SCDeployment, process.BuiltInFunctionCall} {
		args := createArgs()
		args.FeeHandler = &economicsmocks.EconomicsHandlerMock{ComputeGasLimitCalled: func(data.TransactionWithFeeHandler) uint64 { return math.MaxUint64 }}
		args.TxTypeHandler = &testscommon.TxTypeHandlerMock{ComputeTransactionTypeCalled: func(data.TransactionHandler) (process.TransactionType, process.TransactionType, bool) {
			return kind, kind, false
		}}
		evaluator, err := NewAPITransactionEvaluator(args)
		require.NoError(t, err)
		quote, err := evaluator.ComputeTransactionGasLimit(estimationAccountTransaction())
		require.ErrorIs(t, err, ErrAccountAuthenticationGasUnavailable)
		require.Nil(t, quote)
	}
	args := createArgs()
	args.FeeHandler = &economicsmocks.EconomicsHandlerMock{ComputeGasLimitCalled: func(data.TransactionWithFeeHandler) uint64 { return 140000 }}
	evaluator, err := NewAPITransactionEvaluator(args)
	require.NoError(t, err)
	quote, err := evaluator.ComputeTransactionGasLimit(estimationAccountTransaction())
	require.NoError(t, err)
	require.Equal(t, uint64(140000), quote.GasUnits)
	quote, err = evaluator.ComputeTransactionGasLimit(nil)
	require.ErrorIs(t, err, process.ErrNilTransaction)
	require.Nil(t, quote)
}

func TestAccountEstimationExecutionHeaderAndSignedIntent(t *testing.T) {
	t.Parallel()
	for _, kind := range []process.TransactionType{process.MoveBalance, process.SCInvoking} {
		args := createArgs()
		chain := args.BlockChain.(*testscommon.ChainHandlerMock)
		header := &block.Header{Epoch: 19}
		require.NoError(t, chain.SetCurrentBlockHeaderAndRootHash(header, nil))
		currentEpoch := uint32(0)
		args.BlockChainHook = &testscommon.BlockChainHookStub{SetCurrentHeaderCalled: func(hdr data.HeaderHandler) error { currentEpoch = hdr.GetEpoch(); return nil }}
		global := &enableEpochsHandlerMock.EnableEpochsHandlerStub{GetCurrentEpochCalled: func() uint32 { return 20 }}
		args.EnableEpochsHandler = global
		args.FeeHandler = &economicsmocks.EconomicsHandlerMock{ComputeGasLimitCalled: func(data.TransactionWithFeeHandler) uint64 {
			require.Equal(t, uint32(19), currentEpoch)
			require.NoError(t, chain.SetCurrentBlockHeaderAndRootHash(&block.Header{Epoch: 20}, nil))
			return 140000
		}}
		args.TxTypeHandler = &testscommon.TxTypeHandlerMock{ComputeTransactionTypeCalled: func(data.TransactionHandler) (process.TransactionType, process.TransactionType, bool) {
			return kind, kind, false
		}}
		tx := estimationAccountTransaction()
		before, err := tx.Marshal()
		require.NoError(t, err)
		simulated := false
		args.TxSimulator = &mock.TransactionSimulatorStub{ProcessTxCalled: func(actual *transaction.Transaction, hdr data.HeaderHandler) (*txSimData.SimulationResultsWithVMOutput, error) {
			simulated = true
			require.Same(t, header, hdr)
			require.Equal(t, uint32(19), currentEpoch)
			after, marshalErr := actual.Marshal()
			require.NoError(t, marshalErr)
			require.Equal(t, before, after)
			return &txSimData.SimulationResultsWithVMOutput{SimulationResults: transaction.SimulationResults{FailReason: "test stops after checking signed intent"}}, nil
		}}
		evaluator, err := NewAPITransactionEvaluator(args)
		require.NoError(t, err)
		quote, err := evaluator.ComputeTransactionGasLimit(tx)
		require.NoError(t, err)
		require.NotNil(t, quote)
		require.Equal(t, kind == process.SCInvoking, simulated)
		require.Equal(t, uint32(20), global.GetCurrentEpoch())
	}
}

func TestAccountEstimationRejectsHeaderFailure(t *testing.T) {
	t.Parallel()
	args := createArgs()
	args.BlockChainHook = nil
	evaluator, err := NewAPITransactionEvaluator(args)
	require.ErrorIs(t, err, process.ErrNilBlockChainHook)
	require.Nil(t, evaluator)
	expected := errors.New("invalid execution header")
	args.BlockChainHook = &testscommon.BlockChainHookStub{SetCurrentHeaderCalled: func(data.HeaderHandler) error { return expected }}
	args.FeeHandler = &economicsmocks.EconomicsHandlerMock{ComputeGasLimitCalled: func(data.TransactionWithFeeHandler) uint64 { t.Fatal("priced before establishing context"); return 0 }}
	evaluator, err = NewAPITransactionEvaluator(args)
	require.NoError(t, err)
	quote, err := evaluator.ComputeTransactionGasLimit(estimationAccountTransaction())
	require.ErrorIs(t, err, expected)
	require.Nil(t, quote)
}

func TestLegacyFixedQuoteDoesNotSetExecutionHeader(t *testing.T) {
	t.Parallel()
	args := createArgs()
	args.BlockChainHook = &testscommon.BlockChainHookStub{SetCurrentHeaderCalled: func(data.HeaderHandler) error { t.Fatal("legacy fixed quote changed execution context"); return nil }}
	args.FeeHandler = &economicsmocks.EconomicsHandlerMock{ComputeGasLimitCalled: func(data.TransactionWithFeeHandler) uint64 { return 60000 }}
	evaluator, err := NewAPITransactionEvaluator(args)
	require.NoError(t, err)
	tx := estimationAccountTransaction()
	tx.Authentication = nil
	quote, err := evaluator.ComputeTransactionGasLimit(tx)
	require.NoError(t, err)
	require.Equal(t, uint64(60000), quote.GasUnits)
}
