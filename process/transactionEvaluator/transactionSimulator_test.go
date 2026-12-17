package transactionEvaluator

import (
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-core-go/data/receipt"
	"github.com/multiversx/mx-chain-core-go/data/smartContractResult"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	datafield "github.com/multiversx/mx-chain-vm-common-go/parsers/dataField"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/accountAuthentication"
	"github.com/multiversx/mx-chain-go/process/mock"
	"github.com/multiversx/mx-chain-go/process/transactionLog"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/storage/storageunit"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/hashingMocks"
	"github.com/multiversx/mx-chain-go/txcache"
)

func TestNewTransactionSimulator(t *testing.T) {
	tests := []struct {
		name     string
		argsFunc func() ArgsTxSimulator
		exError  error
	}{
		{
			name: "NilShardCoordinator",
			argsFunc: func() ArgsTxSimulator {
				args := getTxSimulatorArgs()
				args.ShardCoordinator = nil
				return args
			},
			exError: ErrNilShardCoordinator,
		},
		{
			name: "NilTransactionProcessor",
			argsFunc: func() ArgsTxSimulator {
				args := getTxSimulatorArgs()
				args.TransactionProcessor = nil
				return args
			},
			exError: ErrNilTxSimulatorProcessor,
		},
		{
			name: "NilIntermProcessorContainer",
			argsFunc: func() ArgsTxSimulator {
				args := getTxSimulatorArgs()
				args.IntermediateProcContainer = nil
				return args
			},
			exError: ErrNilIntermediateProcessorContainer,
		},
		{
			name: "NilPubkeyConverter",
			argsFunc: func() ArgsTxSimulator {
				args := getTxSimulatorArgs()
				args.AddressPubKeyConverter = nil
				return args
			},
			exError: ErrNilPubkeyConverter,
		},
		{
			name: "NilHasher",
			argsFunc: func() ArgsTxSimulator {
				args := getTxSimulatorArgs()
				args.Hasher = nil
				return args
			},
			exError: ErrNilHasher,
		},
		{
			name: "NilBlockChainHook",
			argsFunc: func() ArgsTxSimulator {
				args := getTxSimulatorArgs()
				args.BlockChainHook = nil
				return args
			},
			exError: process.ErrNilBlockChainHook,
		},
		{
			name: "NilMarshalizer",
			argsFunc: func() ArgsTxSimulator {
				args := getTxSimulatorArgs()
				args.Marshalizer = nil
				return args
			},
			exError: ErrNilMarshalizer,
		},
		{
			name: "NilVMOutputCacher",
			argsFunc: func() ArgsTxSimulator {
				args := getTxSimulatorArgs()
				args.VMOutputCacher = nil
				return args
			},
			exError: ErrNilCacher,
		},
		{
			name: "NilSCRProcessor",
			argsFunc: func() ArgsTxSimulator {
				args := getTxSimulatorArgs()
				args.SCRProcessor = nil
				return args
			},
			exError: process.ErrNilSmartContractResultProcessor,
		},
		{
			name: "NilTxLogsProcessor",
			argsFunc: func() ArgsTxSimulator {
				args := getTxSimulatorArgs()
				args.TxLogsProcessor = nil
				return args
			},
			exError: process.ErrNilTxLogsProcessor,
		},
		{
			name: "Ok",
			argsFunc: func() ArgsTxSimulator {
				args := getTxSimulatorArgs()
				return args
			},
			exError: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewTransactionSimulator(tt.argsFunc())
			require.Equal(t, err, tt.exError)
		})
	}
}

func TestTransactionSimulator_ProcessTxProcessingErrShouldSignal(t *testing.T) {
	t.Parallel()

	expRetCode := vmcommon.Ok
	expErr := errors.New("transaction failed")
	cleanCalled := false
	args := getTxSimulatorArgs()
	args.TransactionProcessor = &testscommon.TxProcessorStub{
		ProcessTransactionCalled: func(transaction *transaction.Transaction) (vmcommon.ReturnCode, error) {
			return expRetCode, expErr
		},
	}
	args.TxLogsProcessor = &mock.TxLogsProcessorStub{
		CleanCalled: func() {
			cleanCalled = true
		},
	}
	ts, _ := NewTransactionSimulator(args)

	results, err := ts.ProcessTx(&transaction.Transaction{Nonce: 37}, &block.Header{})
	require.NoError(t, err)
	require.Equal(t, expErr.Error(), results.FailReason)
	require.True(t, cleanCalled)
}

func TestTransactionSimulator_AccountFailureCleanup(t *testing.T) {
	t.Parallel()

	args := getTxSimulatorArgs()
	intermediate := &mock.IntermProcessorContainerStub{}
	args.IntermediateProcContainer = intermediate
	failure := errors.New("private processor error")
	args.TransactionProcessor = &testscommon.TxProcessorStub{
		ProcessTransactionCalled: func(*transaction.Transaction) (vmcommon.ReturnCode, error) {
			return vmcommon.UserError, failure
		},
	}
	cleaned := 0
	args.TxLogsProcessor = &mock.TxLogsProcessorStub{CleanCalled: func() { cleaned++ }}
	cache, err := storageunit.NewCache(storageunit.CacheConfig{Type: storageunit.LRUCache, Capacity: 10})
	require.NoError(t, err)
	args.VMOutputCacher = cache
	ts, err := NewTransactionSimulator(args)
	require.NoError(t, err)
	tx := estimationAccountTransaction()
	hash, err := core.CalculateHash(args.Marshalizer, args.Hasher, tx)
	require.NoError(t, err)
	cache.Put(hash, &vmcommon.VMOutput{}, 1)

	result, err := ts.ProcessTx(tx, &block.Header{})
	require.ErrorIs(t, err, failure)
	require.Nil(t, result)
	require.False(t, cache.Has(hash))
	require.Equal(t, 1, cleaned)

	failure = errors.Join(process.ErrTransactionNotExecutable, process.ErrInsufficientFunds)
	collectionErr := errors.New("intermediate results unavailable")
	intermediate.GetCalled = func(block.Type) (process.IntermediateTransactionHandler, error) {
		return nil, collectionErr
	}
	cache.Put(hash, &vmcommon.VMOutput{}, 1)
	result, err = ts.ProcessTx(tx, &block.Header{})
	require.ErrorIs(t, err, collectionErr)
	require.Nil(t, result)
	require.False(t, cache.Has(hash))

	intermediate.GetCalled = nil
	result, err = ts.ProcessTx(tx, &block.Header{})
	require.NoError(t, err)
	require.Equal(t, transaction.TxStatusFail, result.Status)
	require.Equal(t, process.ErrInsufficientFunds.Error(), result.FailReason)
	require.Nil(t, result.VMOutput)

	failure = nil
	result, err = ts.ProcessTx(tx, &block.Header{})
	require.NoError(t, err)
	require.Equal(t, transaction.TxStatusFail, result.Status)
	require.Equal(t, vmcommon.UserError.String(), result.FailReason)
	require.Equal(t, 4, cleaned)
}

func TestTransactionSimulator_AccountRejectionCauses(t *testing.T) {
	t.Parallel()

	ts, err := NewTransactionSimulator(getTxSimulatorArgs())
	require.NoError(t, err)
	tx := estimationAccountTransaction()
	marker := process.ErrTransactionNotExecutable
	internal := errors.New("verifier unavailable")
	for _, failure := range []error{
		errors.Join(marker, internal),
		fmt.Errorf("execution: %w", errors.Join(marker, internal)),
	} {
		result, err := ts.prepareOutput(tx, vmcommon.UserError, failure)
		require.Nil(t, result)
		require.ErrorIs(t, err, internal)
		require.ErrorIs(t, err, marker)
	}

	for _, tc := range []struct{ failure, reason error }{
		{marker, marker},
		{fmt.Errorf("private details: %w", marker), marker},
		{errors.Join(marker, accountAuthentication.ErrInvalidAuthority), accountAuthentication.ErrInvalidAuthority},
		{errors.Join(marker, process.ErrHigherNonceInTransaction), process.ErrHigherNonceInTransaction},
		{state.ErrAccountAddressIsReserved, state.ErrAccountAddressIsReserved},
	} {
		result, err := ts.prepareOutput(tx, vmcommon.UserError, tc.failure)
		require.NoError(t, err)
		require.Equal(t, transaction.TxStatusFail, result.Status)
		require.Equal(t, tc.reason.Error(), result.FailReason)
	}
}

func TestTransactionSimulator_ProcessSCR(t *testing.T) {
	t.Parallel()

	expRetCode := vmcommon.Ok
	expErr := errors.New("scr failed")
	cleanCalled := false
	args := getTxSimulatorArgs()
	args.SCRProcessor = &testscommon.SCProcessorMock{
		ProcessSmartContractResultCalled: func(scr *smartContractResult.SmartContractResult) (vmcommon.ReturnCode, error) {
			return expRetCode, expErr
		},
	}
	args.TxLogsProcessor = &mock.TxLogsProcessorStub{
		CleanCalled: func() {
			cleanCalled = true
		},
	}
	ts, _ := NewTransactionSimulator(args)

	results, err := ts.ProcessSCR(&smartContractResult.SmartContractResult{Nonce: 37}, &block.Header{})
	require.NoError(t, err)
	require.Equal(t, expErr.Error(), results.FailReason)
	require.True(t, cleanCalled)
}

func TestTransactionSimulator_getVMOutputComputeHashFails(t *testing.T) {
	t.Parallel()

	args := getTxSimulatorArgs()
	args.Marshalizer = &mock.MarshalizerMock{
		Fail: true,
	}
	ts, _ := NewTransactionSimulator(args)
	require.False(t, ts.IsInterfaceNil())

	require.Nil(t, ts.getVMOutput(nil))
}

func TestTransactionSimulator_getVMOutput(t *testing.T) {
	t.Parallel()

	args := getTxSimulatorArgs()
	args.VMOutputCacher, _ = storageunit.NewCache(storageunit.CacheConfig{
		Type:     storageunit.LRUCache,
		Capacity: 100,
	})

	ts, _ := NewTransactionSimulator(args)
	require.False(t, ts.IsInterfaceNil())

	tx := &transaction.Transaction{}
	require.Nil(t, ts.getVMOutput(tx))
	txHash, err := core.CalculateHash(args.Marshalizer, args.Hasher, tx)
	require.NoError(t, err)
	for _, invalid := range []interface{}{1, (*vmcommon.VMOutput)(nil)} {
		args.VMOutputCacher.Put(txHash, invalid, 0)
		require.Nil(t, ts.getVMOutput(tx))
		require.False(t, args.VMOutputCacher.Has(txHash))
	}

	output := &vmcommon.VMOutput{}
	args.VMOutputCacher.Put(txHash, output, 0)
	require.Same(t, output, ts.getVMOutput(tx))
	require.Nil(t, ts.getVMOutput(tx))
}

func TestTransactionSimulator_ProcessTxShouldIncludeScrsAndReceipts(t *testing.T) {
	t.Parallel()

	expectedSCr := map[string]data.TransactionHandler{
		"keySCr": &smartContractResult.SmartContractResult{
			RcvAddr:        []byte("rcvr"),
			RelayerAddr:    []byte("relayer"),
			OriginalSender: []byte("original"),
		},
	}
	expectedReceipts := map[string]data.TransactionHandler{
		"keyReceipt": &receipt.Receipt{SndAddr: []byte("sndr")},
	}

	args := getTxSimulatorArgs()
	args.VMOutputCacher, _ = storageunit.NewCache(storageunit.CacheConfig{
		Type:     storageunit.LRUCache,
		Capacity: 100,
	})

	args.IntermediateProcContainer = &mock.IntermProcessorContainerStub{
		GetCalled: func(key block.Type) (process.IntermediateTransactionHandler, error) {
			return &mock.IntermediateTransactionHandlerStub{
				GetAllCurrentFinishedTxsCalled: func() map[string]data.TransactionHandler {
					if key == block.SmartContractResultBlock {
						return expectedSCr
					}
					return expectedReceipts
				},
			}, nil
		},
		KeysCalled: nil,
	}
	ts, _ := NewTransactionSimulator(args)

	tx := &transaction.Transaction{Nonce: 37}
	txHash, _ := core.CalculateHash(args.Marshalizer, args.Hasher, tx)
	args.VMOutputCacher.Put(txHash, &vmcommon.VMOutput{}, 0)

	results, err := ts.ProcessTx(tx, &block.Header{})
	require.NoError(t, err)
	require.Equal(
		t,
		hex.EncodeToString(expectedSCr["keySCr"].GetRcvAddr()),
		results.ScResults[hex.EncodeToString([]byte("keySCr"))].RcvAddr,
	)
	require.Equal(
		t,
		hex.EncodeToString(expectedReceipts["keyReceipt"].GetSndAddr()),
		results.Receipts[hex.EncodeToString([]byte("keyReceipt"))].SndAddr,
	)
}

func TestTransactionSimulator_ProcessTxShouldCleanLogsAfterPreparingOutput(t *testing.T) {
	t.Parallel()

	txLogsProcessor, err := transactionLog.NewTxLogProcessor(transactionLog.ArgTxLogProcessor{
		Marshalizer:          &mock.MarshalizerMock{},
		SaveInStorageEnabled: false,
	})
	require.NoError(t, err)

	logEntry := &vmcommon.LogEntry{
		Identifier: []byte("event"),
		Address:    make([]byte, 32),
	}
	tx := &transaction.Transaction{Nonce: 37}
	args := getTxSimulatorArgs()
	args.TxLogsProcessor = txLogsProcessor
	args.TransactionProcessor = &testscommon.TxProcessorStub{
		ProcessTransactionCalled: func(transaction *transaction.Transaction) (vmcommon.ReturnCode, error) {
			errSave := txLogsProcessor.SaveLog([]byte("txHash"), transaction, []*vmcommon.LogEntry{logEntry})
			return vmcommon.Ok, errSave
		},
	}
	args.VMOutputCacher, err = storageunit.NewCache(storageunit.CacheConfig{
		Type:     storageunit.LRUCache,
		Capacity: 100,
	})
	require.NoError(t, err)

	txHash, err := core.CalculateHash(args.Marshalizer, args.Hasher, tx)
	require.NoError(t, err)
	args.VMOutputCacher.Put(txHash, &vmcommon.VMOutput{
		Logs: []*vmcommon.LogEntry{logEntry},
	}, 0)

	ts, err := NewTransactionSimulator(args)
	require.NoError(t, err)
	results, err := ts.ProcessTx(tx, &block.Header{})
	require.NoError(t, err)
	require.Len(t, results.Logs.Events, 1)
	require.Equal(t, "event", results.Logs.Events[0].Identifier)
	require.Empty(t, txLogsProcessor.GetAllCurrentLogs())
}

func TestTransactionSimulator_ProcessTxShouldCleanLogsOnEarlyError(t *testing.T) {
	t.Parallel()

	expectedErr := errors.New("cannot set current header")
	cleanCalls := 0
	args := getTxSimulatorArgs()
	args.BlockChainHook = &testscommon.BlockChainHookStub{
		SetCurrentHeaderCalled: func(_ data.HeaderHandler) error {
			return expectedErr
		},
	}
	args.TxLogsProcessor = &mock.TxLogsProcessorStub{
		CleanCalled: func() {
			cleanCalls++
		},
	}

	ts, err := NewTransactionSimulator(args)
	require.NoError(t, err)
	results, err := ts.ProcessTx(&transaction.Transaction{}, &block.Header{})
	require.Nil(t, results)
	require.ErrorIs(t, err, expectedErr)
	require.Equal(t, 1, cleanCalls)
}

func getTxSimulatorArgs() ArgsTxSimulator {
	pubKeyConverter := testscommon.NewPubkeyConverterMock(32)
	dataFieldParser, _ := datafield.NewOperationDataFieldParser(&datafield.ArgsOperationDataFieldParser{
		AddressLength: pubKeyConverter.Len(),
		Marshalizer:   &mock.MarshalizerMock{},
	})
	return ArgsTxSimulator{
		TransactionProcessor:      &testscommon.TxProcessorStub{},
		IntermediateProcContainer: &mock.IntermProcessorContainerStub{},
		AddressPubKeyConverter:    pubKeyConverter,
		ShardCoordinator:          mock.NewMultiShardsCoordinatorMock(2),
		VMOutputCacher:            txcache.NewDisabledCache(),
		Marshalizer:               &mock.MarshalizerMock{},
		Hasher:                    &hashingMocks.HasherMock{},
		DataFieldParser:           dataFieldParser,
		BlockChainHook:            &testscommon.BlockChainHookStub{},
		SCRProcessor:              &testscommon.SCProcessorMock{},
		TxLogsProcessor:           &mock.TxLogsProcessorStub{},
	}
}

func TestTransactionSimulator_ProcessTxConcurrentCalls(t *testing.T) {
	t.Parallel()

	numTransactionProcessorCalls := 0
	numCleanCalls := 0
	args := getTxSimulatorArgs()
	args.TransactionProcessor = &testscommon.TxProcessorStub{
		ProcessTransactionCalled: func(transaction *transaction.Transaction) (vmcommon.ReturnCode, error) {
			// deliberately not used a mutex here as to catch race conditions
			numTransactionProcessorCalls++

			return vmcommon.Ok, nil
		},
	}
	args.TxLogsProcessor = &mock.TxLogsProcessorStub{
		CleanCalled: func() {
			numCleanCalls++
		},
	}
	txSimulator, _ := NewTransactionSimulator(args)
	tx := &transaction.Transaction{Nonce: 37}

	numCalls := 100
	wg := sync.WaitGroup{}
	wg.Add(numCalls)
	for i := 0; i < numCalls; i++ {
		go func(idx int) {
			time.Sleep(time.Millisecond * 10)
			_, _ = txSimulator.ProcessTx(tx, &block.Header{})
			wg.Done()
		}(i)
	}

	wg.Wait()
	assert.Equal(t, numCalls, numTransactionProcessorCalls)
	assert.Equal(t, numCalls, numCleanCalls)
}
