package transactionAPI

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/pubkeyConverter"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/batch"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-core-go/data/rewardTx"
	"github.com/multiversx/mx-chain-core-go/data/smartContractResult"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-core-go/data/vm"
	"github.com/multiversx/mx-chain-core-go/marshal"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	datafield "github.com/multiversx/mx-chain-vm-common-go/parsers/dataField"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/common/holders"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/dataRetriever"
	"github.com/multiversx/mx-chain-go/dblookupext"
	"github.com/multiversx/mx-chain-go/node/mock"
	"github.com/multiversx/mx-chain-go/process"
	processMocks "github.com/multiversx/mx-chain-go/process/mock"
	"github.com/multiversx/mx-chain-go/storage"
	"github.com/multiversx/mx-chain-go/testscommon"
	dataRetrieverMock "github.com/multiversx/mx-chain-go/testscommon/dataRetriever"
	dblookupextMock "github.com/multiversx/mx-chain-go/testscommon/dblookupext"
	"github.com/multiversx/mx-chain-go/testscommon/enableEpochsHandlerMock"
	"github.com/multiversx/mx-chain-go/testscommon/genericMocks"
	"github.com/multiversx/mx-chain-go/testscommon/marshallerMock"
	stateMock "github.com/multiversx/mx-chain-go/testscommon/state"
	storageStubs "github.com/multiversx/mx-chain-go/testscommon/storage"
	"github.com/multiversx/mx-chain-go/testscommon/txcachemocks/mempool"
	"github.com/multiversx/mx-chain-go/txcache"
)

const maxTrackedBlocks = 100
const numTxsSelected = 30_000
const gasRequested = 10_000_000_000
const loopDurationCheckInterval = 10

func haveTimeTrueForSelection() bool {
	return true
}

var oneEGLD = big.NewInt(1000000000000000000)
var expectedErr = errors.New("expected error")

func createMockArgAPITransactionProcessor() *ArgAPITransactionProcessor {
	emptyExclusionHandler := createEmptyRoundExclusionHandler()
	return &ArgAPITransactionProcessor{
		RoundHandler:             &mock.RoundHandlerMock{},
		Marshalizer:              &mock.MarshalizerFake{},
		AddressPubKeyConverter:   &testscommon.PubkeyConverterMock{},
		ShardCoordinator:         createShardCoordinator(),
		HistoryRepository:        &dblookupextMock.HistoryRepositoryStub{},
		StorageService:           &storageStubs.ChainStorerStub{},
		DataPool:                 dataRetrieverMock.NewPoolsHolderMock(),
		Uint64ByteSliceConverter: mock.NewNonceHashConverterMock(),
		FeeComputer:              &testscommon.FeeComputerStub{},
		TxTypeHandler:            &testscommon.TxTypeHandlerMock{},
		LogsFacade:               &testscommon.LogsFacadeStub{},
		DataFieldParser: &testscommon.DataFieldParserStub{
			ParseCalled: func(dataField []byte, sender, receiver []byte, _ uint32, _ uint32) *datafield.ResponseParseData {
				return &datafield.ResponseParseData{}
			},
		},
		TxMarshaller:          &marshallerMock.MarshalizerMock{},
		EnableEpochsHandler:   enableEpochsHandlerMock.NewEnableEpochsHandlerStub(),
		EnableRoundsHandler:   &testscommon.EnableRoundsHandlerStub{},
		TxVersionChecker:      &testscommon.TxVersionCheckerStub{},
		ChainHandler:          &testscommon.ChainHandlerMock{},
		TxProcessor:           &testscommon.TxProcessorMock{},
		RoundExclusionHandler: emptyExclusionHandler,
	}
}

func createEmptyRoundExclusionHandler() common.RoundExclusionHandler {
	handler, err := common.NewRoundExclusionHandler(nil)
	if err != nil {
		panic(err)
	}
	return handler
}

func TestNewAPITransactionProcessor(t *testing.T) {
	t.Parallel()

	t.Run("NilArg", func(t *testing.T) {
		t.Parallel()

		_, err := NewAPITransactionProcessor(nil)
		require.Equal(t, ErrNilAPITransactionProcessorArg, err)
	})

	t.Run("NilMarshalizer", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()
		arguments.Marshalizer = nil

		_, err := NewAPITransactionProcessor(arguments)
		require.Equal(t, process.ErrNilMarshalizer, err)
	})

	t.Run("NilDataPool", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()
		arguments.DataPool = nil

		_, err := NewAPITransactionProcessor(arguments)
		require.Equal(t, process.ErrNilDataPoolHolder, err)
	})

	t.Run("NilHistoryRepository", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()
		arguments.HistoryRepository = nil

		_, err := NewAPITransactionProcessor(arguments)
		require.Equal(t, process.ErrNilHistoryRepository, err)
	})

	t.Run("NilShardCoordinator", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()
		arguments.ShardCoordinator = nil

		_, err := NewAPITransactionProcessor(arguments)
		require.Equal(t, process.ErrNilShardCoordinator, err)
	})

	t.Run("NilPubKeyConverter", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()
		arguments.AddressPubKeyConverter = nil

		_, err := NewAPITransactionProcessor(arguments)
		require.Equal(t, process.ErrNilPubkeyConverter, err)
	})

	t.Run("NilStorageService", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()
		arguments.StorageService = nil

		_, err := NewAPITransactionProcessor(arguments)
		require.Equal(t, process.ErrNilStorage, err)
	})

	t.Run("NilUint64Converter", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()
		arguments.Uint64ByteSliceConverter = nil

		_, err := NewAPITransactionProcessor(arguments)
		require.Equal(t, process.ErrNilUint64Converter, err)
	})

	t.Run("NilTxFeeComputer", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()
		arguments.FeeComputer = nil

		_, err := NewAPITransactionProcessor(arguments)
		require.Equal(t, ErrNilFeeComputer, err)
	})

	t.Run("NilTypeHandler", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()
		arguments.TxTypeHandler = nil

		_, err := NewAPITransactionProcessor(arguments)
		require.Equal(t, process.ErrNilTxTypeHandler, err)
	})

	t.Run("NilRoundHandler", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()
		arguments.RoundHandler = nil

		_, err := NewAPITransactionProcessor(arguments)
		require.Equal(t, process.ErrNilRoundHandler, err)
	})

	t.Run("NilLogsFacade", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()
		arguments.LogsFacade = nil

		_, err := NewAPITransactionProcessor(arguments)
		require.Equal(t, ErrNilLogsFacade, err)
	})

	t.Run("NilDataFieldParser", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()
		arguments.DataFieldParser = nil

		_, err := NewAPITransactionProcessor(arguments)
		require.Equal(t, ErrNilDataFieldParser, err)
	})
	t.Run("NilTxMarshaller", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()
		arguments.TxMarshaller = nil

		_, err := NewAPITransactionProcessor(arguments)
		require.True(t, strings.Contains(err.Error(), process.ErrNilMarshalizer.Error()))
	})
	t.Run("NilEnableEpochsHandler", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()
		arguments.EnableEpochsHandler = nil

		_, err := NewAPITransactionProcessor(arguments)
		require.Equal(t, process.ErrNilEnableEpochsHandler, err)
	})
	t.Run("NilEnableRoundsHandler", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()
		arguments.EnableRoundsHandler = nil

		_, err := NewAPITransactionProcessor(arguments)
		require.Equal(t, process.ErrNilEnableRoundsHandler, err)
	})
	t.Run("NilTransactionVersionChecker", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()
		arguments.TxVersionChecker = nil

		_, err := NewAPITransactionProcessor(arguments)
		require.Equal(t, process.ErrNilTransactionVersionChecker, err)
	})
	t.Run("NilChainHandler", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()
		arguments.ChainHandler = nil

		_, err := NewAPITransactionProcessor(arguments)
		require.Equal(t, process.ErrNilBlockChain, err)
	})
	t.Run("NilRoundExclusionHandler", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()
		arguments.RoundExclusionHandler = nil

		_, err := NewAPITransactionProcessor(arguments)
		require.Equal(t, ErrNilRoundExclusionHandler, err)
	})
}

func TestNode_GetTransactionInvalidHashShouldErr(t *testing.T) {
	t.Parallel()

	n, _, _, _ := createAPITransactionProc(t, 0, false)
	_, err := n.GetTransaction("zzz", false)
	assert.Error(t, err)
}

func TestNode_GetTransactionFoundInPoolAndStorageShouldReturnFromStorage(t *testing.T) {
	n, chainStorer, dataPool, _ := createAPITransactionProc(t, 42, false)

	txA := &transaction.Transaction{Nonce: 7, SndAddr: []byte("bob"), RcvAddr: []byte("alice")}
	dataPool.Transactions().AddData([]byte("a"), txA, 42, "1")

	internalMarshalizer := &mock.MarshalizerFake{}
	_ = chainStorer.Transactions.PutWithMarshalizer([]byte("a"), txA, internalMarshalizer)

	actualA, err := n.GetTransaction(hex.EncodeToString([]byte("a")), false)
	require.Nil(t, err)
	require.Equal(t, transaction.TxStatusSuccess, actualA.Status)
}

func TestUnmarshalTransactionUnsupportedType(t *testing.T) {
	t.Parallel()

	proc, _, _, _ := createAPITransactionProc(t, 0, false)
	for _, txType := range []transaction.TxType{"", "unknown"} {
		result, err := proc.UnmarshalTransaction(nil, txType, 0)
		require.ErrorIs(t, err, process.ErrWrongTransactionType)
		require.Nil(t, result)
	}
}

func TestGetTransactionAuthentication(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		auth *transaction.AccountAuthentication
		want *transaction.FrontendAccountAuthentication
	}{
		{name: "legacy"},
		{
			name: "payment",
			auth: &transaction.AccountAuthentication{
				FormatVersion: 1, SchemeID: 2, PublicKey: []byte{0, 0xab}, Operation: transaction.AccountOperationNormal,
			},
			want: &transaction.FrontendAccountAuthentication{
				FormatVersion: 1, SchemeID: 2, PublicKey: "00ab", Operation: transaction.AccountOperationNormal,
			},
		},
		{
			name: "registration",
			auth: &transaction.AccountAuthentication{
				FormatVersion: 1, SchemeID: 1, PublicKey: []byte{0xab}, Operation: transaction.AccountOperationUpdate,
				RequestedSchemeID: 2, RequestedPublicKey: []byte{0xcd}, PossessionSignature: []byte{0, 0xef},
			},
			want: &transaction.FrontendAccountAuthentication{
				FormatVersion: 1, SchemeID: 1, PublicKey: "ab", Operation: transaction.AccountOperationUpdate,
				RequestedSchemeID: 2, RequestedPublicKey: "cd", PossessionSignature: "00ef",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proc, store, pool, _ := createAPITransactionProc(t, 0, false)
			tx := &transaction.Transaction{
				SndAddr: []byte("alice"), RcvAddr: []byte("alice"), Value: big.NewInt(0),
				Signature: []byte{0, 0xff}, Authentication: tc.auth,
			}
			check := func(result *transaction.ApiTransactionResult, kind transaction.TxType) {
				t.Helper()
				require.Equal(t, string(kind), result.Type)
				require.Equal(t, "00ff", result.Signature)
				require.Equal(t, tc.want, result.Authentication)
			}

			pool.Transactions().AddData([]byte{1}, tx, tx.Size(), "1")
			pending, err := proc.GetTransaction("01", false)
			require.NoError(t, err)
			check(pending, transaction.TxTypeNormal)

			proc.txUnmarshaller.marshalizer = &marshal.GogoProtoMarshalizer{}
			wire, err := tx.Marshal()
			require.NoError(t, err)
			require.NoError(t, store.Transactions.Put([]byte{2}, wire))
			stored, err := proc.GetTransaction("02", false)
			require.NoError(t, err)
			check(stored, transaction.TxTypeNormal)

			invalid, err := proc.UnmarshalTransaction(wire, transaction.TxTypeInvalid, 0)
			require.NoError(t, err)
			check(invalid, transaction.TxTypeInvalid)
		})
	}
}

func TestNode_GetTransactionFromPool(t *testing.T) {
	t.Parallel()

	n, _, dataPool, _ := createAPITransactionProc(t, 42, false)

	// Normal transactions

	// Cross-shard, we are source
	txA := &transaction.Transaction{Nonce: 7, SndAddr: []byte("alice"), RcvAddr: []byte("bob")}
	dataPool.Transactions().AddData([]byte("a"), txA, 42, "1")
	// Cross-shard, we are destination
	txB := &transaction.Transaction{Nonce: 7, SndAddr: []byte("bob"), RcvAddr: []byte("alice")}
	dataPool.Transactions().AddData([]byte("b"), txB, 42, "1")
	// Intra-shard
	txC := &transaction.Transaction{Nonce: 7, SndAddr: []byte("alice"), RcvAddr: []byte("alice")}
	dataPool.Transactions().AddData([]byte("c"), txC, 42, "1")

	actualA, err := n.GetTransaction(hex.EncodeToString([]byte("a")), false)
	require.Nil(t, err)
	actualB, err := n.GetTransaction(hex.EncodeToString([]byte("b")), false)
	require.Nil(t, err)
	actualC, err := n.GetTransaction(hex.EncodeToString([]byte("c")), false)
	require.Nil(t, err)

	require.Equal(t, txA.Nonce, actualA.Nonce)
	require.Equal(t, uint32(1), actualA.SourceShard)
	require.Equal(t, uint32(2), actualA.DestinationShard)

	require.Equal(t, txB.Nonce, actualB.Nonce)
	require.Equal(t, uint32(2), actualB.SourceShard)
	require.Equal(t, uint32(1), actualB.DestinationShard)

	require.Equal(t, txC.Nonce, actualC.Nonce)
	require.Equal(t, uint32(1), actualC.SourceShard)
	require.Equal(t, uint32(1), actualC.DestinationShard)

	require.Equal(t, transaction.TxStatusPending, actualA.Status)
	require.Equal(t, transaction.TxStatusPending, actualB.Status)
	require.Equal(t, transaction.TxStatusPending, actualC.Status)

	// Reward transactions

	txD := &rewardTx.RewardTx{Round: 42, RcvAddr: []byte("alice")}
	dataPool.RewardTransactions().AddData([]byte("d"), txD, 42, "foo")

	actualD, err := n.GetTransaction(hex.EncodeToString([]byte("d")), false)
	require.Nil(t, err)
	require.Equal(t, txD.Round, actualD.Round)
	require.Equal(t, transaction.TxStatusPending, actualD.Status)

	// Unsigned transactions

	// Cross-shard, we are source
	txE := &smartContractResult.SmartContractResult{GasLimit: 15, SndAddr: []byte("alice"), RcvAddr: []byte("bob")}
	dataPool.UnsignedTransactions().AddData([]byte("e"), txE, 42, "foo")
	// Cross-shard, we are destination
	txF := &smartContractResult.SmartContractResult{GasLimit: 15, SndAddr: []byte("bob"), RcvAddr: []byte("alice")}
	dataPool.UnsignedTransactions().AddData([]byte("f"), txF, 42, "foo")
	// Intra-shard
	txG := &smartContractResult.SmartContractResult{GasLimit: 15, SndAddr: []byte("alice"), RcvAddr: []byte("alice")}
	dataPool.UnsignedTransactions().AddData([]byte("g"), txG, 42, "foo")

	actualE, err := n.GetTransaction(hex.EncodeToString([]byte("e")), false)
	require.Nil(t, err)
	actualF, err := n.GetTransaction(hex.EncodeToString([]byte("f")), false)
	require.Nil(t, err)
	actualG, err := n.GetTransaction(hex.EncodeToString([]byte("g")), false)
	require.Nil(t, err)

	require.Equal(t, txE.GasLimit, actualE.GasLimit)
	require.Equal(t, txF.GasLimit, actualF.GasLimit)
	require.Equal(t, txG.GasLimit, actualG.GasLimit)
	require.Equal(t, transaction.TxStatusPending, actualE.Status)
	require.Equal(t, transaction.TxStatusPending, actualF.Status)
	require.Equal(t, transaction.TxStatusPending, actualG.Status)
}

func TestNode_GetSCRs(t *testing.T) {
	scResultHash := []byte("scHash")
	txHash := []byte("txHash")

	marshalizer := &mock.MarshalizerFake{}
	scResult := &smartContractResult.SmartContractResult{
		Nonce:          1,
		SndAddr:        []byte("snd"),
		RcvAddr:        []byte("rcv"),
		OriginalTxHash: txHash,
		Data:           []byte("test"),
	}

	resultHashesByTxHash := &dblookupext.ResultsHashesByTxHash{
		ScResultsHashesAndEpoch: []*dblookupext.ScResultsHashesAndEpoch{
			{
				Epoch:           0,
				ScResultsHashes: [][]byte{scResultHash},
			},
		},
	}

	chainStorer := &storageStubs.ChainStorerStub{
		GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
			switch unitType {
			case dataRetriever.UnsignedTransactionUnit:
				return &storageStubs.StorerStub{
					GetFromEpochCalled: func(key []byte, epoch uint32) ([]byte, error) {
						return marshalizer.Marshal(scResult)
					},
				}, nil
			default:
				return nil, storage.ErrKeyNotFound
			}
		},
	}

	historyRepo := &dblookupextMock.HistoryRepositoryStub{
		GetMiniblockMetadataByTxHashCalled: func(hash []byte) (*dblookupext.MiniblockMetadata, error) {
			return &dblookupext.MiniblockMetadata{}, nil
		},
		GetEventsHashesByTxHashCalled: func(hash []byte, epoch uint32) (*dblookupext.ResultsHashesByTxHash, error) {
			return resultHashesByTxHash, nil
		},
	}

	feeComp := &testscommon.FeeComputerStub{
		ComputeTransactionFeeCalled: func(tx *transaction.ApiTransactionResult) *big.Int {
			return big.NewInt(1000)
		},
	}

	args := &ArgAPITransactionProcessor{
		RoundHandler:             &mock.RoundHandlerMock{},
		Marshalizer:              &mock.MarshalizerFake{},
		AddressPubKeyConverter:   &testscommon.PubkeyConverterMock{},
		ShardCoordinator:         &mock.ShardCoordinatorMock{},
		HistoryRepository:        historyRepo,
		StorageService:           chainStorer,
		DataPool:                 dataRetrieverMock.NewPoolsHolderMock(),
		Uint64ByteSliceConverter: mock.NewNonceHashConverterMock(),
		FeeComputer:              feeComp,
		TxTypeHandler:            &testscommon.TxTypeHandlerMock{},
		LogsFacade:               &testscommon.LogsFacadeStub{},
		DataFieldParser: &testscommon.DataFieldParserStub{
			ParseCalled: func(dataField []byte, sender, receiver []byte, _ uint32, _ uint32) *datafield.ResponseParseData {
				return &datafield.ResponseParseData{}
			},
		},
		EnableEpochsHandler:   enableEpochsHandlerMock.NewEnableEpochsHandlerStub(),
		TxMarshaller:          &mock.MarshalizerFake{},
		EnableRoundsHandler:   &testscommon.EnableRoundsHandlerStub{},
		TxVersionChecker:      &testscommon.TxVersionCheckerStub{},
		ChainHandler:          &testscommon.ChainHandlerMock{},
		TxProcessor:           &testscommon.TxProcessorMock{},
		RoundExclusionHandler: createEmptyRoundExclusionHandler(),
	}
	apiTransactionProc, _ := NewAPITransactionProcessor(args)

	scrs, err := apiTransactionProc.GetSCRsByTxHash(hex.EncodeToString(txHash), hex.EncodeToString(scResultHash))
	require.Nil(t, err)
	require.Equal(t, 1, len(scrs))
	require.Equal(t, &transaction.ApiSmartContractResult{
		Nonce:          1,
		Data:           "test",
		Hash:           "736348617368",
		RcvAddr:        "726376",
		SndAddr:        "736e64",
		OriginalTxHash: "747848617368",
		Receivers:      []string{},
	}, scrs[0])
}

func TestNode_GetTransactionFromStorage(t *testing.T) {
	t.Parallel()

	n, chainStorer, _, _ := createAPITransactionProc(t, 0, false)

	// Cross-shard, we are source
	internalMarshalizer := &mock.MarshalizerFake{}
	txA := &transaction.Transaction{Nonce: 7, SndAddr: []byte("alice"), RcvAddr: []byte("bob")}
	_ = chainStorer.Transactions.PutWithMarshalizer([]byte("a"), txA, internalMarshalizer)
	// Cross-shard, we are destination
	txB := &transaction.Transaction{Nonce: 7, SndAddr: []byte("bob"), RcvAddr: []byte("alice")}
	_ = chainStorer.Transactions.PutWithMarshalizer([]byte("b"), txB, internalMarshalizer)
	// Intra-shard
	txC := &transaction.Transaction{Nonce: 7, SndAddr: []byte("alice"), RcvAddr: []byte("alice")}
	_ = chainStorer.Transactions.PutWithMarshalizer([]byte("c"), txC, internalMarshalizer)

	actualA, err := n.GetTransaction(hex.EncodeToString([]byte("a")), false)
	require.Nil(t, err)
	actualB, err := n.GetTransaction(hex.EncodeToString([]byte("b")), false)
	require.Nil(t, err)
	actualC, err := n.GetTransaction(hex.EncodeToString([]byte("c")), false)
	require.Nil(t, err)

	require.Equal(t, txA.Nonce, actualA.Nonce)
	require.Equal(t, txB.Nonce, actualB.Nonce)
	require.Equal(t, txC.Nonce, actualC.Nonce)
	require.Equal(t, transaction.TxStatusPending, actualA.Status)
	require.Equal(t, transaction.TxStatusSuccess, actualB.Status)
	require.Equal(t, transaction.TxStatusSuccess, actualC.Status)

	// Reward transactions

	txD := &rewardTx.RewardTx{Round: 42, RcvAddr: []byte("alice")}
	_ = chainStorer.Rewards.PutWithMarshalizer([]byte("d"), txD, internalMarshalizer)

	actualD, err := n.GetTransaction(hex.EncodeToString([]byte("d")), false)
	require.Nil(t, err)
	require.Equal(t, txD.Round, actualD.Round)
	require.Equal(t, transaction.TxStatusSuccess, actualD.Status)

	// Unsigned transactions

	// Cross-shard, we are source
	txE := &smartContractResult.SmartContractResult{GasLimit: 15, SndAddr: []byte("alice"), RcvAddr: []byte("bob")}
	_ = chainStorer.Unsigned.PutWithMarshalizer([]byte("e"), txE, internalMarshalizer)
	// Cross-shard, we are destination
	txF := &smartContractResult.SmartContractResult{GasLimit: 15, SndAddr: []byte("bob"), RcvAddr: []byte("alice")}
	_ = chainStorer.Unsigned.PutWithMarshalizer([]byte("f"), txF, internalMarshalizer)
	// Intra-shard
	txG := &smartContractResult.SmartContractResult{GasLimit: 15, SndAddr: []byte("alice"), RcvAddr: []byte("alice")}
	_ = chainStorer.Unsigned.PutWithMarshalizer([]byte("g"), txG, internalMarshalizer)

	actualE, err := n.GetTransaction(hex.EncodeToString([]byte("e")), false)
	require.Nil(t, err)
	actualF, err := n.GetTransaction(hex.EncodeToString([]byte("f")), false)
	require.Nil(t, err)
	actualG, err := n.GetTransaction(hex.EncodeToString([]byte("g")), false)
	require.Nil(t, err)

	require.Equal(t, txE.GasLimit, actualE.GasLimit)
	require.Equal(t, txF.GasLimit, actualF.GasLimit)
	require.Equal(t, txG.GasLimit, actualG.GasLimit)
	require.Equal(t, transaction.TxStatusPending, actualE.Status)
	require.Equal(t, transaction.TxStatusSuccess, actualF.Status)
	require.Equal(t, transaction.TxStatusSuccess, actualG.Status)

	// Missing transaction
	tx, err := n.GetTransaction(hex.EncodeToString([]byte("missing")), false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "transaction not found")
	require.Nil(t, tx)

	// Badly serialized transaction
	_ = chainStorer.Transactions.Put([]byte("badly-serialized"), []byte("this isn't good"))
	tx, err = n.GetTransaction(hex.EncodeToString([]byte("badly-serialized")), false)
	require.NotNil(t, err)
	require.Nil(t, tx)

	// relayed after it is disabled
	relayedTx := &transaction.Transaction{Nonce: 10, SndAddr: []byte("bob"), RcvAddr: []byte("alice"), Data: []byte("relayed@test")}
	_ = chainStorer.Transactions.PutWithMarshalizer([]byte("relayed"), relayedTx, internalMarshalizer)
	tx, err = n.GetTransaction(hex.EncodeToString([]byte("relayed")), false)
	require.NoError(t, err)
	require.NotNil(t, tx)
	require.False(t, tx.IsRelayed)
}

func TestNode_GetTransactionWithResultsFromStorageMissingStorer(t *testing.T) {
	t.Parallel()

	t.Run("missing TransactionUnit", testWithMissingStorer(dataRetriever.TransactionUnit))
	t.Run("missing UnsignedTransactionUnit", testWithMissingStorer(dataRetriever.UnsignedTransactionUnit))
	t.Run("missing RewardTransactionUnit", testWithMissingStorer(dataRetriever.RewardTransactionUnit))
}
func testWithMissingStorer(missingUnit dataRetriever.UnitType) func(t *testing.T) {
	return func(t *testing.T) {
		t.Parallel()

		args := createMockArgAPITransactionProcessor()
		args.StorageService = &storageStubs.ChainStorerStub{
			GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
				if unitType == missingUnit {
					return nil, fmt.Errorf("%w for %s", storage.ErrKeyNotFound, missingUnit.String())
				}
				return &storageStubs.StorerStub{
					SearchFirstCalled: func(key []byte) ([]byte, error) {
						return nil, errors.New("dummy")
					},
				}, nil
			},
		}

		apiTransactionProc, _ := NewAPITransactionProcessor(args)
		_, err := apiTransactionProc.getTransactionFromStorage([]byte("txHash"))
		require.NotNil(t, err)
		require.True(t, strings.Contains(err.Error(), ErrTransactionNotFound.Error()))
	}
}

func TestNode_GetTransactionCheckExecutionResults(t *testing.T) {
	t.Parallel()

	t.Run("get transaction by hash, unexecutable tx", func(t *testing.T) {
		marshalizer := &mock.MarshalizerFake{}
		txHash := hex.EncodeToString([]byte("txHash"))
		tx := &transaction.Transaction{Nonce: 7, SndAddr: []byte("alice"), RcvAddr: []byte("bob")}
		scResultHash := []byte("scHash")

		resultHashesByTxHash := &dblookupext.ResultsHashesByTxHash{
			ScResultsHashesAndEpoch: []*dblookupext.ScResultsHashesAndEpoch{
				{
					Epoch:           0,
					ScResultsHashes: [][]byte{scResultHash},
				},
			},
		}

		executionResult := &block.ExecutionResult{
			BaseExecutionResult: &block.BaseExecutionResult{},
		}

		chainStorer := &storageStubs.ChainStorerStub{
			GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
				switch unitType {
				case dataRetriever.TransactionUnit:
					return &storageStubs.StorerStub{
						GetFromEpochCalled: func(key []byte, epoch uint32) ([]byte, error) {
							return marshalizer.Marshal(tx)
						},
					}, nil
				case dataRetriever.ExecutionResultsUnit:
					return &storageStubs.StorerStub{
						GetFromEpochCalled: func(key []byte, epoch uint32) ([]byte, error) {
							return marshalizer.Marshal(executionResult)
						},
					}, nil
				default:
					return nil, storage.ErrKeyNotFound
				}
			},
		}

		proposedMBHash := []byte("proposedMBHash")
		historyRepo := &dblookupextMock.HistoryRepositoryStub{
			GetMiniblockMetadataByTxHashCalled: func(hash []byte) (*dblookupext.MiniblockMetadata, error) {
				return &dblookupext.MiniblockMetadata{
					MiniblockHash: proposedMBHash,
					Round:         100,
				}, nil
			},
			GetEventsHashesByTxHashCalled: func(hash []byte, epoch uint32) (*dblookupext.ResultsHashesByTxHash, error) {
				return resultHashesByTxHash, nil
			},
		}

		args := &ArgAPITransactionProcessor{
			RoundHandler:             &mock.RoundHandlerMock{},
			Marshalizer:              &mock.MarshalizerFake{},
			AddressPubKeyConverter:   &testscommon.PubkeyConverterMock{},
			ShardCoordinator:         &mock.ShardCoordinatorMock{},
			HistoryRepository:        historyRepo,
			StorageService:           chainStorer,
			DataPool:                 dataRetrieverMock.NewPoolsHolderMock(),
			Uint64ByteSliceConverter: mock.NewNonceHashConverterMock(),
			FeeComputer:              &testscommon.FeeComputerStub{},
			TxTypeHandler:            &testscommon.TxTypeHandlerMock{},
			LogsFacade:               &testscommon.LogsFacadeStub{},
			DataFieldParser: &testscommon.DataFieldParserStub{
				ParseCalled: func(dataField []byte, sender, receiver []byte, _ uint32, _ uint32) *datafield.ResponseParseData {
					return &datafield.ResponseParseData{}
				},
			},
			TxMarshaller:        &marshallerMock.MarshalizerMock{},
			EnableEpochsHandler: enableEpochsHandlerMock.NewEnableEpochsHandlerStub(),
			EnableRoundsHandler: &testscommon.EnableRoundsHandlerStub{
				IsFlagEnabledInRoundCalled: func(flag common.EnableRoundFlag, round uint64) bool {
					return true
				},
			},
			TxVersionChecker:      &testscommon.TxVersionCheckerStub{},
			ChainHandler:          &testscommon.ChainHandlerMock{},
			TxProcessor:           &testscommon.TxProcessorMock{},
			RoundExclusionHandler: createEmptyRoundExclusionHandler(),
		}
		apiTransactionProc, _ := NewAPITransactionProcessor(args)

		apiTx, err := apiTransactionProc.GetTransaction(txHash, true)
		require.Nil(t, err)
		require.Equal(t, transaction.TxStatusNotExecutable, apiTx.Status)
	})

	t.Run("get transaction by hash, transaction settled through receipts", func(t *testing.T) {
		txHashBytes := []byte("txHash")
		txHash := hex.EncodeToString(txHashBytes)
		receiptsHash := []byte("receiptsHash")

		tests := []struct {
			name               string
			txHashesInReceipts [][]byte
			receiptsStorerErr  error
			receiptsErr        error
			expectedStatus     transaction.TxStatus
		}{
			{
				name:               "transaction is part of the receipts",
				txHashesInReceipts: [][]byte{txHashBytes},
				expectedStatus:     transaction.TxStatusSuccess,
			},
			{
				name:               "transaction is not part of the receipts",
				txHashesInReceipts: [][]byte{[]byte("otherTxHash")},
				expectedStatus:     transaction.TxStatusNotExecutable,
			},
			{
				name:           "receipts are not available",
				receiptsErr:    storage.ErrKeyNotFound,
				expectedStatus: transaction.TxStatusNotExecutable,
			},
			{
				name:              "receipts storer is not available",
				receiptsStorerErr: storage.ErrKeyNotFound,
				expectedStatus:    transaction.TxStatusNotExecutable,
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				marshalizer := &mock.MarshalizerFake{}
				tx := &transaction.Transaction{Nonce: 7, SndAddr: []byte("alice"), RcvAddr: []byte("bob")}
				executionResult := &block.ExecutionResult{
					BaseExecutionResult: &block.BaseExecutionResult{},
					ReceiptsHash:        receiptsHash,
				}
				receiptsBytes := createTestReceiptsHolderBytes(t, marshalizer, tt.txHashesInReceipts)

				chainStorer := &storageStubs.ChainStorerStub{
					GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
						switch unitType {
						case dataRetriever.TransactionUnit:
							return &storageStubs.StorerStub{
								GetFromEpochCalled: func(key []byte, epoch uint32) ([]byte, error) {
									return marshalizer.Marshal(tx)
								},
							}, nil
						case dataRetriever.ExecutionResultsUnit:
							return &storageStubs.StorerStub{
								GetFromEpochCalled: func(key []byte, epoch uint32) ([]byte, error) {
									return marshalizer.Marshal(executionResult)
								},
							}, nil
						case dataRetriever.ReceiptsUnit:
							if tt.receiptsStorerErr != nil {
								return nil, tt.receiptsStorerErr
							}

							return &storageStubs.StorerStub{
								GetFromEpochCalled: func(key []byte, epoch uint32) ([]byte, error) {
									if tt.receiptsErr != nil {
										return nil, tt.receiptsErr
									}

									return receiptsBytes, nil
								},
							}, nil
						default:
							return nil, storage.ErrKeyNotFound
						}
					},
				}

				historyRepo := &dblookupextMock.HistoryRepositoryStub{
					GetMiniblockMetadataByTxHashCalled: func(hash []byte) (*dblookupext.MiniblockMetadata, error) {
						return &dblookupext.MiniblockMetadata{
							MiniblockHash: []byte("proposedMBHash"),
							Round:         100,
						}, nil
					},
					GetEventsHashesByTxHashCalled: func(hash []byte, epoch uint32) (*dblookupext.ResultsHashesByTxHash, error) {
						return nil, dblookupext.ErrNotFoundInStorage
					},
				}

				args := &ArgAPITransactionProcessor{
					RoundHandler:             &mock.RoundHandlerMock{},
					Marshalizer:              marshalizer,
					AddressPubKeyConverter:   &testscommon.PubkeyConverterMock{},
					ShardCoordinator:         &mock.ShardCoordinatorMock{},
					HistoryRepository:        historyRepo,
					StorageService:           chainStorer,
					DataPool:                 dataRetrieverMock.NewPoolsHolderMock(),
					Uint64ByteSliceConverter: mock.NewNonceHashConverterMock(),
					FeeComputer:              &testscommon.FeeComputerStub{},
					TxTypeHandler:            &testscommon.TxTypeHandlerMock{},
					LogsFacade:               &testscommon.LogsFacadeStub{},
					DataFieldParser: &testscommon.DataFieldParserStub{
						ParseCalled: func(dataField []byte, sender, receiver []byte, _ uint32, _ uint32) *datafield.ResponseParseData {
							return &datafield.ResponseParseData{}
						},
					},
					TxMarshaller:        &marshallerMock.MarshalizerMock{},
					EnableEpochsHandler: enableEpochsHandlerMock.NewEnableEpochsHandlerStub(),
					EnableRoundsHandler: &testscommon.EnableRoundsHandlerStub{
						IsFlagEnabledInRoundCalled: func(flag common.EnableRoundFlag, round uint64) bool {
							return true
						},
					},
					TxVersionChecker:      &testscommon.TxVersionCheckerStub{},
					ChainHandler:          &testscommon.ChainHandlerMock{},
					TxProcessor:           &testscommon.TxProcessorMock{},
					RoundExclusionHandler: createEmptyRoundExclusionHandler(),
				}
				apiTransactionProc, _ := NewAPITransactionProcessor(args)

				apiTx, err := apiTransactionProc.GetTransaction(txHash, true)
				require.Nil(t, err)
				require.Equal(t, tt.expectedStatus, apiTx.Status)
			})
		}
	})

	t.Run("get transaction by hash, transaction is execution", func(t *testing.T) {
		marshalizer := &mock.MarshalizerFake{}
		txHash := hex.EncodeToString([]byte("txHash"))
		tx := &transaction.Transaction{Nonce: 7, SndAddr: []byte("alice"), RcvAddr: []byte("bob")}

		miniblockHash := []byte("mbHash")
		executionResult := &block.ExecutionResult{
			BaseExecutionResult: &block.BaseExecutionResult{},
			MiniBlockHeaders: []block.MiniBlockHeader{
				{
					Hash: []byte("h"),
				},
				{
					Hash: miniblockHash,
				},
			},
		}

		chainStorer := &storageStubs.ChainStorerStub{
			GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
				switch unitType {
				case dataRetriever.TransactionUnit:
					return &storageStubs.StorerStub{
						GetFromEpochCalled: func(key []byte, epoch uint32) ([]byte, error) {
							return marshalizer.Marshal(tx)
						},
					}, nil
				case dataRetriever.ExecutionResultsUnit:
					return &storageStubs.StorerStub{
						GetFromEpochCalled: func(key []byte, epoch uint32) ([]byte, error) {
							return marshalizer.Marshal(executionResult)
						},
					}, nil
				default:
					return nil, storage.ErrKeyNotFound
				}
			},
		}

		historyRepo := &dblookupextMock.HistoryRepositoryStub{
			GetMiniblockMetadataByTxHashCalled: func(hash []byte) (*dblookupext.MiniblockMetadata, error) {
				return &dblookupext.MiniblockMetadata{
					MiniblockHash: miniblockHash,
					Round:         100,
				}, nil
			},
			GetEventsHashesByTxHashCalled: func(hash []byte, epoch uint32) (*dblookupext.ResultsHashesByTxHash, error) {
				return nil, dblookupext.ErrNotFoundInStorage
			},
		}

		args := &ArgAPITransactionProcessor{
			RoundHandler:             &mock.RoundHandlerMock{},
			Marshalizer:              &mock.MarshalizerFake{},
			AddressPubKeyConverter:   &testscommon.PubkeyConverterMock{},
			ShardCoordinator:         &mock.ShardCoordinatorMock{},
			HistoryRepository:        historyRepo,
			StorageService:           chainStorer,
			DataPool:                 dataRetrieverMock.NewPoolsHolderMock(),
			Uint64ByteSliceConverter: mock.NewNonceHashConverterMock(),
			FeeComputer:              &testscommon.FeeComputerStub{},
			TxTypeHandler:            &testscommon.TxTypeHandlerMock{},
			LogsFacade:               &testscommon.LogsFacadeStub{},
			DataFieldParser: &testscommon.DataFieldParserStub{
				ParseCalled: func(dataField []byte, sender, receiver []byte, _ uint32, _ uint32) *datafield.ResponseParseData {
					return &datafield.ResponseParseData{}
				},
			},
			TxMarshaller:        &marshallerMock.MarshalizerMock{},
			EnableEpochsHandler: enableEpochsHandlerMock.NewEnableEpochsHandlerStub(),
			EnableRoundsHandler: &testscommon.EnableRoundsHandlerStub{
				IsFlagEnabledInRoundCalled: func(flag common.EnableRoundFlag, round uint64) bool {
					return true
				},
			},
			TxVersionChecker:      &testscommon.TxVersionCheckerStub{},
			ChainHandler:          &testscommon.ChainHandlerMock{},
			TxProcessor:           &testscommon.TxProcessorMock{},
			RoundExclusionHandler: createEmptyRoundExclusionHandler(),
		}
		apiTransactionProc, _ := NewAPITransactionProcessor(args)

		apiTx, err := apiTransactionProc.GetTransaction(txHash, true)
		require.Nil(t, err)
		require.Equal(t, transaction.TxStatusSuccess, apiTx.Status)
	})
}

func TestNode_GetTransactionWithResultsFromStorage(t *testing.T) {
	t.Parallel()

	marshalizer := &mock.MarshalizerFake{}
	txHash := hex.EncodeToString([]byte("txHash"))
	tx := &transaction.Transaction{Nonce: 7, SndAddr: []byte("alice"), RcvAddr: []byte("bob")}
	scResultHash := []byte("scHash")
	scResult := &smartContractResult.SmartContractResult{
		OriginalTxHash: []byte("txHash"),
	}

	resultHashesByTxHash := &dblookupext.ResultsHashesByTxHash{
		ScResultsHashesAndEpoch: []*dblookupext.ScResultsHashesAndEpoch{
			{
				Epoch:           0,
				ScResultsHashes: [][]byte{scResultHash},
			},
		},
	}

	chainStorer := &storageStubs.ChainStorerStub{
		GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
			switch unitType {
			case dataRetriever.TransactionUnit:
				return &storageStubs.StorerStub{
					GetFromEpochCalled: func(key []byte, epoch uint32) ([]byte, error) {
						return marshalizer.Marshal(tx)
					},
				}, nil
			case dataRetriever.UnsignedTransactionUnit:
				return &storageStubs.StorerStub{
					GetFromEpochCalled: func(key []byte, epoch uint32) ([]byte, error) {
						return marshalizer.Marshal(scResult)
					},
				}, nil
			case dataRetriever.RewardTransactionUnit:
				return &storageStubs.StorerStub{
					GetFromEpochCalled: func(key []byte, epoch uint32) ([]byte, error) {
						return nil, errors.New("dummy")
					},
				}, nil
			default:
				return nil, storage.ErrKeyNotFound
			}
		},
	}

	historyRepo := &dblookupextMock.HistoryRepositoryStub{
		GetMiniblockMetadataByTxHashCalled: func(hash []byte) (*dblookupext.MiniblockMetadata, error) {
			return &dblookupext.MiniblockMetadata{}, nil
		},
		GetEventsHashesByTxHashCalled: func(hash []byte, epoch uint32) (*dblookupext.ResultsHashesByTxHash, error) {
			return resultHashesByTxHash, nil
		},
	}

	feeComputer := &testscommon.FeeComputerStub{
		ComputeTransactionFeeCalled: func(tx *transaction.ApiTransactionResult) *big.Int {
			return big.NewInt(1000)
		},
	}

	args := &ArgAPITransactionProcessor{
		RoundHandler:             &mock.RoundHandlerMock{},
		Marshalizer:              &mock.MarshalizerFake{},
		AddressPubKeyConverter:   &testscommon.PubkeyConverterMock{},
		ShardCoordinator:         &mock.ShardCoordinatorMock{},
		HistoryRepository:        historyRepo,
		StorageService:           chainStorer,
		DataPool:                 dataRetrieverMock.NewPoolsHolderMock(),
		Uint64ByteSliceConverter: mock.NewNonceHashConverterMock(),
		FeeComputer:              feeComputer,
		TxTypeHandler:            &testscommon.TxTypeHandlerMock{},
		LogsFacade:               &testscommon.LogsFacadeStub{},
		DataFieldParser: &testscommon.DataFieldParserStub{
			ParseCalled: func(dataField []byte, sender, receiver []byte, _ uint32, _ uint32) *datafield.ResponseParseData {
				return &datafield.ResponseParseData{}
			},
		},
		TxMarshaller:          &marshallerMock.MarshalizerMock{},
		EnableEpochsHandler:   enableEpochsHandlerMock.NewEnableEpochsHandlerStub(),
		EnableRoundsHandler:   &testscommon.EnableRoundsHandlerStub{},
		TxVersionChecker:      &testscommon.TxVersionCheckerStub{},
		ChainHandler:          &testscommon.ChainHandlerMock{},
		TxProcessor:           &testscommon.TxProcessorMock{},
		RoundExclusionHandler: createEmptyRoundExclusionHandler(),
	}
	apiTransactionProc, _ := NewAPITransactionProcessor(args)

	expectedTx := &transaction.ApiTransactionResult{
		Tx:                          &transaction.Transaction{Nonce: tx.Nonce, RcvAddr: tx.RcvAddr, SndAddr: tx.SndAddr, Value: tx.Value},
		Hash:                        "747848617368",
		ProcessingTypeOnSource:      process.MoveBalance.String(),
		ProcessingTypeOnDestination: process.MoveBalance.String(),
		Nonce:                       tx.Nonce,
		Receiver:                    hex.EncodeToString(tx.RcvAddr),
		Sender:                      hex.EncodeToString(tx.SndAddr),
		Status:                      transaction.TxStatusSuccess,
		MiniBlockType:               block.TxBlock.String(),
		Type:                        string(transaction.TxTypeNormal),
		Value:                       "<nil>",
		SmartContractResults: []*transaction.ApiSmartContractResult{
			{
				Hash:           hex.EncodeToString(scResultHash),
				OriginalTxHash: txHash,
				Receivers:      []string{},
			},
		},
		InitiallyPaidFee: "1000",
		Receivers:        []string{},
		Fee:              "0",
	}

	apiTx, err := apiTransactionProc.GetTransaction(txHash, true)
	require.Nil(t, err)
	require.Equal(t, expectedTx, apiTx)
}

func TestNode_lookupHistoricalTransaction(t *testing.T) {
	t.Parallel()

	n, chainStorer, _, historyRepo := createAPITransactionProc(t, 42, true)

	// Normal transactions

	// Cross-shard, we are source
	internalMarshalizer := n.marshalizer
	txA := &transaction.Transaction{Nonce: 7, SndAddr: []byte("alice"), RcvAddr: []byte("bob")}
	_ = chainStorer.Transactions.PutWithMarshalizer([]byte("a"), txA, internalMarshalizer)
	setupGetMiniblockMetadataByTxHash(historyRepo, block.TxBlock, 1, 2, 42, nil, 0)

	actualA, err := n.GetTransaction(hex.EncodeToString([]byte("a")), false)
	require.Nil(t, err)
	require.Equal(t, txA.Nonce, actualA.Nonce)
	require.Equal(t, 42, int(actualA.Epoch))
	require.Equal(t, transaction.TxStatusPending, actualA.Status)

	// Cross-shard, we are destination
	txB := &transaction.Transaction{Nonce: 7, SndAddr: []byte("bob"), RcvAddr: []byte("alice")}
	_ = chainStorer.Transactions.PutWithMarshalizer([]byte("b"), txB, internalMarshalizer)
	setupGetMiniblockMetadataByTxHash(historyRepo, block.TxBlock, 2, 1, 42, nil, 0)

	actualB, err := n.GetTransaction(hex.EncodeToString([]byte("b")), false)
	require.Nil(t, err)
	require.Equal(t, txB.Nonce, actualB.Nonce)
	require.Equal(t, 42, int(actualB.Epoch))
	require.Equal(t, transaction.TxStatusSuccess, actualB.Status)

	// Intra-shard
	txC := &transaction.Transaction{Nonce: 7, SndAddr: []byte("alice"), RcvAddr: []byte("alice")}
	_ = chainStorer.Transactions.PutWithMarshalizer([]byte("c"), txC, internalMarshalizer)
	setupGetMiniblockMetadataByTxHash(historyRepo, block.TxBlock, 1, 1, 42, nil, 0)

	actualC, err := n.GetTransaction(hex.EncodeToString([]byte("c")), false)
	require.Nil(t, err)
	require.Equal(t, txC.Nonce, actualC.Nonce)
	require.Equal(t, 42, int(actualC.Epoch))
	require.Equal(t, transaction.TxStatusSuccess, actualC.Status)

	// Invalid transaction
	txInvalid := &transaction.Transaction{Nonce: 7, SndAddr: []byte("alice"), RcvAddr: []byte("alice")}
	_ = chainStorer.Transactions.PutWithMarshalizer([]byte("invalid"), txInvalid, n.marshalizer)
	setupGetMiniblockMetadataByTxHash(historyRepo, block.InvalidBlock, 1, 1, 42, nil, 0)

	actualInvalid, err := n.GetTransaction(hex.EncodeToString([]byte("invalid")), false)
	require.Nil(t, err)
	require.Equal(t, txInvalid.Nonce, actualInvalid.Nonce)
	require.Equal(t, 42, int(actualInvalid.Epoch))
	require.Equal(t, string(transaction.TxTypeInvalid), actualInvalid.Type)
	require.Equal(t, transaction.TxStatusInvalid, actualInvalid.Status)

	// Reward transactions
	headerHash := []byte("hash")
	headerNonce := uint64(1)
	nonceBytes := n.uint64ByteSliceConverter.ToByteSlice(headerNonce)
	_ = chainStorer.MetaHdrNonce.Put(nonceBytes, headerHash)
	txD := &rewardTx.RewardTx{Round: 42, RcvAddr: []byte("alice")}
	_ = chainStorer.Rewards.PutWithMarshalizer([]byte("d"), txD, internalMarshalizer)
	setupGetMiniblockMetadataByTxHash(historyRepo, block.RewardsBlock, core.MetachainShardId, 1, 42, headerHash, headerNonce)

	actualD, err := n.GetTransaction(hex.EncodeToString([]byte("d")), false)
	require.Nil(t, err)
	require.Equal(t, 42, int(actualD.Epoch))
	require.Equal(t, string(transaction.TxTypeReward), actualD.Type)
	require.Equal(t, transaction.TxStatusSuccess, actualD.Status)

	// Unsigned transactions

	// Cross-shard, we are source
	txE := &smartContractResult.SmartContractResult{GasLimit: 15, SndAddr: []byte("alice"), RcvAddr: []byte("bob")}
	_ = chainStorer.Unsigned.PutWithMarshalizer([]byte("e"), txE, internalMarshalizer)
	setupGetMiniblockMetadataByTxHash(historyRepo, block.SmartContractResultBlock, 1, 2, 42, nil, 0)

	actualE, err := n.GetTransaction(hex.EncodeToString([]byte("e")), false)
	require.Nil(t, err)
	require.Equal(t, 42, int(actualE.Epoch))
	require.Equal(t, txE.GasLimit, actualE.GasLimit)
	require.Equal(t, string(transaction.TxTypeUnsigned), actualE.Type)
	require.Equal(t, transaction.TxStatusPending, actualE.Status)

	// Cross-shard, we are destination
	txF := &smartContractResult.SmartContractResult{GasLimit: 15, SndAddr: []byte("bob"), RcvAddr: []byte("alice")}
	_ = chainStorer.Unsigned.PutWithMarshalizer([]byte("f"), txF, internalMarshalizer)
	setupGetMiniblockMetadataByTxHash(historyRepo, block.SmartContractResultBlock, 2, 1, 42, nil, 0)

	actualF, err := n.GetTransaction(hex.EncodeToString([]byte("f")), false)
	require.Nil(t, err)
	require.Equal(t, 42, int(actualF.Epoch))
	require.Equal(t, txF.GasLimit, actualF.GasLimit)
	require.Equal(t, string(transaction.TxTypeUnsigned), actualF.Type)
	require.Equal(t, transaction.TxStatusSuccess, actualF.Status)

	// Intra-shard
	txG := &smartContractResult.SmartContractResult{GasLimit: 15, SndAddr: []byte("alice"), RcvAddr: []byte("alice")}
	_ = chainStorer.Unsigned.PutWithMarshalizer([]byte("g"), txG, internalMarshalizer)
	setupGetMiniblockMetadataByTxHash(historyRepo, block.SmartContractResultBlock, 1, 1, 42, nil, 0)

	actualG, err := n.GetTransaction(hex.EncodeToString([]byte("g")), false)
	require.Nil(t, err)
	require.Equal(t, 42, int(actualG.Epoch))
	require.Equal(t, txG.GasLimit, actualG.GasLimit)
	require.Equal(t, string(transaction.TxTypeUnsigned), actualG.Type)
	require.Equal(t, transaction.TxStatusSuccess, actualG.Status)

	// Missing transaction
	historyRepo.GetMiniblockMetadataByTxHashCalled = func(hash []byte) (*dblookupext.MiniblockMetadata, error) {
		return nil, fmt.Errorf("fooError")
	}
	tx, err := n.GetTransaction(hex.EncodeToString([]byte("g")), false)
	require.Nil(t, tx)
	require.Error(t, err)
	require.Contains(t, err.Error(), "transaction not found")
	require.Contains(t, err.Error(), "fooError")

	// Badly serialized transaction
	_ = chainStorer.Transactions.Put([]byte("badly-serialized"), []byte("this isn't good"))
	historyRepo.GetMiniblockMetadataByTxHashCalled = func(hash []byte) (*dblookupext.MiniblockMetadata, error) {
		return &dblookupext.MiniblockMetadata{}, nil
	}
	tx, err = n.GetTransaction(hex.EncodeToString([]byte("badly-serialized")), false)
	require.NotNil(t, err)
	require.Nil(t, tx)

	// Reward reverted transaction
	wrongHeaderHash := []byte("wrong-hash")
	headerHash = []byte("hash")
	headerNonce = uint64(1)
	nonceBytes = n.uint64ByteSliceConverter.ToByteSlice(headerNonce)
	_ = chainStorer.MetaHdrNonce.Put(nonceBytes, headerHash)
	txH := &rewardTx.RewardTx{Round: 50, RcvAddr: []byte("alice")}
	_ = chainStorer.Rewards.PutWithMarshalizer([]byte("h"), txH, n.marshalizer)
	setupGetMiniblockMetadataByTxHash(historyRepo, block.RewardsBlock, core.MetachainShardId, 1, 42, wrongHeaderHash, headerNonce)

	actualH, err := n.GetTransaction(hex.EncodeToString([]byte("h")), false)
	require.Nil(t, err)
	require.Equal(t, 42, int(actualD.Epoch))
	require.Equal(t, string(transaction.TxTypeReward), actualH.Type)
	require.Equal(t, transaction.TxStatusRewardReverted, actualH.Status)
}

func TestNode_PutHistoryFieldsInTransaction(t *testing.T) {
	tx := &transaction.ApiTransactionResult{}
	metadata := &dblookupext.MiniblockMetadata{
		Epoch:                             42,
		Round:                             4321,
		MiniblockHash:                     []byte{15},
		DestinationShardID:                12,
		SourceShardID:                     11,
		HeaderNonce:                       4300,
		HeaderHash:                        []byte{14},
		NotarizedAtSourceInMetaNonce:      4250,
		NotarizedAtSourceInMetaHash:       []byte{13},
		NotarizedAtDestinationInMetaNonce: 4253,
		NotarizedAtDestinationInMetaHash:  []byte{12},
	}

	putMiniblockFieldsInTransaction(tx, metadata)

	require.Equal(t, 42, int(tx.Epoch))
	require.Equal(t, 4321, int(tx.Round))
	require.Equal(t, "0f", tx.MiniBlockHash)
	require.Equal(t, 12, int(tx.DestinationShard))
	require.Equal(t, 11, int(tx.SourceShard))
	require.Equal(t, 4300, int(tx.BlockNonce))
	require.Equal(t, "0e", tx.BlockHash)
	require.Equal(t, 4250, int(tx.NotarizedAtSourceInMetaNonce))
	require.Equal(t, "0d", tx.NotarizedAtSourceInMetaHash)
	require.Equal(t, 4253, int(tx.NotarizedAtDestinationInMetaNonce))
	require.Equal(t, "0c", tx.NotarizedAtDestinationInMetaHash)
}

func TestApiTransactionProcessor_GetTransactionsPool(t *testing.T) {
	t.Parallel()

	txHash0, txHash1, txHash2, txHash3 := []byte("txHash0"), []byte("txHash1"), []byte("txHash2"), []byte("txHash3")
	expectedTxs := [][]byte{txHash0, txHash1}
	expectedScrs := [][]byte{txHash2}
	expectedRwds := [][]byte{txHash3}
	args := createMockArgAPITransactionProcessor()
	args.DataPool = &dataRetrieverMock.PoolsHolderStub{
		TransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
			return &testscommon.ShardedDataStub{
				KeysCalled: func() [][]byte {
					return expectedTxs
				},
				SearchFirstDataCalled: func(key []byte) (value interface{}, ok bool) {
					return createTx(key, "alice", 1).Tx, true
				},
			}
		},
		UnsignedTransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
			return &testscommon.ShardedDataStub{
				KeysCalled: func() [][]byte {
					return expectedScrs
				},
				SearchFirstDataCalled: func(key []byte) (value interface{}, ok bool) {
					return &smartContractResult.SmartContractResult{}, true
				},
			}
		},
		RewardTransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
			return &testscommon.ShardedDataStub{
				KeysCalled: func() [][]byte {
					return expectedRwds
				},
				SearchFirstDataCalled: func(key []byte) (value interface{}, ok bool) {
					return &rewardTx.RewardTx{}, true
				},
			}
		},
	}
	atp, err := NewAPITransactionProcessor(args)
	require.NoError(t, err)
	require.NotNil(t, atp)

	res, err := atp.GetTransactionsPool("")
	require.NoError(t, err)

	regularTxs := []common.Transaction{
		{
			TxFields: map[string]interface{}{
				"hash": hex.EncodeToString(txHash0),
			},
		},
		{
			TxFields: map[string]interface{}{
				"hash": hex.EncodeToString(txHash1),
			},
		},
	}
	require.Equal(t, regularTxs, res.RegularTransactions)

	scrTxs := []common.Transaction{
		{
			TxFields: map[string]interface{}{
				"hash": hex.EncodeToString(txHash2),
			},
		},
	}
	require.Equal(t, scrTxs, res.SmartContractResults)

	rewardTxs := []common.Transaction{
		{
			TxFields: map[string]interface{}{
				"hash": hex.EncodeToString(txHash3),
			},
		},
	}
	require.Equal(t, rewardTxs, res.Rewards)
	require.Equal(t, uint64(2), res.NumRegularTransactions)
	require.Equal(t, uint64(1), res.NumSmartContractResults)
	require.Equal(t, uint64(1), res.NumRewards)
}

func TestApiTransactionProcessor_GetTransactionsPoolShouldLimitTheNumberOfReturnedTxs(t *testing.T) {
	t.Parallel()

	txHashes := [][]byte{[]byte("txHash0"), []byte("txHash1"), []byte("txHash2")}
	args := createMockArgAPITransactionProcessor()
	args.MaxNumTxsInPoolResponse = 2
	args.DataPool = &dataRetrieverMock.PoolsHolderStub{
		TransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
			return &testscommon.ShardedDataStub{
				KeysCalled: func() [][]byte {
					return txHashes
				},
				SearchFirstDataCalled: func(key []byte) (value interface{}, ok bool) {
					if string(key) == "txHash1" {
						return nil, false
					}
					return createTx(key, "alice", 1).Tx, true
				},
			}
		},
		UnsignedTransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
			return &testscommon.ShardedDataStub{
				KeysCalled: func() [][]byte {
					return txHashes
				},
				SearchFirstDataCalled: func(key []byte) (value interface{}, ok bool) {
					return &smartContractResult.SmartContractResult{}, true
				},
			}
		},
		RewardTransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
			return &testscommon.ShardedDataStub{
				KeysCalled: func() [][]byte {
					return [][]byte{}
				},
			}
		},
	}
	atp, err := NewAPITransactionProcessor(args)
	require.NoError(t, err)

	res, err := atp.GetTransactionsPool("")
	require.NoError(t, err)

	// txHash1 is missing from the pool, so the 2 returned regular txs are txHash0 and txHash2
	require.Equal(t, []common.Transaction{
		{TxFields: map[string]interface{}{"hash": hex.EncodeToString(txHashes[0])}},
		{TxFields: map[string]interface{}{"hash": hex.EncodeToString(txHashes[2])}},
	}, res.RegularTransactions)
	require.Equal(t, uint64(3), res.NumRegularTransactions)

	require.Len(t, res.SmartContractResults, 2)
	require.Equal(t, uint64(3), res.NumSmartContractResults)

	require.Empty(t, res.Rewards)
	require.Equal(t, uint64(0), res.NumRewards)
}

func TestApiTransactionProcessor_GetTransactionsPoolShouldLimitTheSizeOfReturnedTxs(t *testing.T) {
	t.Parallel()

	txHashes := [][]byte{[]byte("txHash0"), []byte("txHash1"), []byte("txHash2")}
	txs := make(map[string]*transaction.Transaction)
	for i, hash := range txHashes {
		tx := createTx(hash, "alice", uint64(i)).Tx.(*transaction.Transaction)
		tx.Data = bytes.Repeat([]byte{'a'}, 100*(i+1))
		txs[string(hash)] = tx
	}
	scr := &smartContractResult.SmartContractResult{Data: bytes.Repeat([]byte{'b'}, 150)}
	reward := &rewardTx.RewardTx{Value: big.NewInt(10), RcvAddr: []byte("bob")}
	poolOf := func(obj func(key []byte) interface{}) dataRetriever.ShardedDataCacherNotifier {
		return &testscommon.ShardedDataStub{
			KeysCalled: func() [][]byte {
				return txHashes
			},
			SearchFirstDataCalled: func(key []byte) (value interface{}, ok bool) {
				return obj(key), true
			},
		}
	}

	args := createMockArgAPITransactionProcessor()
	args.MaxBytesInPoolResponse = uint64(txs["txHash0"].Size() + txs["txHash1"].Size())
	args.DataPool = &dataRetrieverMock.PoolsHolderStub{
		TransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
			return poolOf(func(key []byte) interface{} { return txs[string(key)] })
		},
		UnsignedTransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
			return poolOf(func(_ []byte) interface{} { return scr })
		},
		RewardTransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
			return poolOf(func(_ []byte) interface{} { return reward })
		},
	}
	atp, err := NewAPITransactionProcessor(args)
	require.NoError(t, err)

	res, err := atp.GetTransactionsPool("")
	require.NoError(t, err)
	require.Equal(t, []common.Transaction{
		{TxFields: map[string]interface{}{"hash": hex.EncodeToString(txHashes[0])}},
		{TxFields: map[string]interface{}{"hash": hex.EncodeToString(txHashes[1])}},
	}, res.RegularTransactions)
	require.Equal(t, uint64(3), res.NumRegularTransactions)
	require.Len(t, res.SmartContractResults, int(args.MaxBytesInPoolResponse)/scr.Size())
	require.Less(t, len(res.SmartContractResults), len(txHashes))
	require.Equal(t, uint64(3), res.NumSmartContractResults)
	require.Len(t, res.Rewards, 3)
	require.Equal(t, uint64(3), res.NumRewards)
}

type poolForSnapshotTests struct {
	numWalks atomic.Int32
	keys     map[transaction.TxType][][]byte
	objs     map[string]interface{}
}

func newPoolForSnapshotTests() *poolForSnapshotTests {
	guardedTx := &transaction.Transaction{Nonce: 1, SndAddr: []byte("alice"), RcvAddr: []byte("bob"), Value: big.NewInt(1),
		Data: []byte("data"), Signature: []byte("sig"), GuardianAddr: []byte("guardian"), GuardianSignature: []byte("gsig")}
	relayedTx := &transaction.Transaction{Nonce: 2, SndAddr: []byte("alice"), RcvAddr: []byte("carol"), Value: big.NewInt(2),
		Signature: []byte("sig"), RelayerAddr: []byte("relayer"), RelayerSignature: []byte("rsig")}

	return &poolForSnapshotTests{
		keys: map[transaction.TxType][][]byte{
			transaction.TxTypeNormal:   {[]byte("tx0"), []byte("tx1")},
			transaction.TxTypeUnsigned: {[]byte("scr0")},
			transaction.TxTypeReward:   {[]byte("reward0")},
		},
		objs: map[string]interface{}{
			"tx0":     guardedTx,
			"tx1":     relayedTx,
			"scr0":    &smartContractResult.SmartContractResult{Nonce: 3, SndAddr: []byte("dave"), RcvAddr: []byte("erin"), Value: big.NewInt(3)},
			"reward0": &rewardTx.RewardTx{Value: big.NewInt(4), RcvAddr: []byte("frank")},
		},
	}
}

func (pool *poolForSnapshotTests) category(txType transaction.TxType) dataRetriever.ShardedDataCacherNotifier {
	return &testscommon.ShardedDataStub{
		KeysCalled: func() [][]byte {
			pool.numWalks.Add(1)
			return pool.keys[txType]
		},
		SearchFirstDataCalled: func(key []byte) (value interface{}, ok bool) {
			obj, found := pool.objs[string(key)]
			return obj, found
		},
	}
}

func (pool *poolForSnapshotTests) holder() dataRetriever.PoolsHolder {
	return &dataRetrieverMock.PoolsHolderStub{
		TransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
			return pool.category(transaction.TxTypeNormal)
		},
		UnsignedTransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
			return pool.category(transaction.TxTypeUnsigned)
		},
		RewardTransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
			return pool.category(transaction.TxTypeReward)
		},
	}
}

func (pool *poolForSnapshotTests) args() *ArgAPITransactionProcessor {
	args := createMockArgAPITransactionProcessor()
	args.DataPool = pool.holder()
	args.ShardCoordinator = &processMocks.ShardCoordinatorStub{}

	return args
}

func (pool *poolForSnapshotTests) extract(atp *apiTransactionProcessor, txType transaction.TxType, fields string) []common.Transaction {
	txs := make([]common.Transaction, 0, len(pool.keys[txType]))
	for _, key := range pool.keys[txType] {
		wrappedTx := &txcache.WrappedTransaction{Tx: atp.getApiResultFromObj(pool.objs[string(key)], txType).Tx, TxHash: key}
		txs = append(txs, atp.extractRequestedTxInfo(wrappedTx, newFieldsHandler(fields), txType))
	}

	return txs
}

func TestApiTransactionProcessor_GetTransactionsPoolWalksThePoolOncePerSnapshot(t *testing.T) {
	t.Parallel()

	pool := newPoolForSnapshotTests()
	atp, err := NewAPITransactionProcessor(pool.args())
	require.NoError(t, err)
	atp.poolSnapshotTTL = time.Hour

	for _, fields := range []string{"", "sender", "*", "hash,guardian,relayer,data", "SENDER,Nonce"} {
		res, errGet := atp.GetTransactionsPool(fields)
		require.NoError(t, errGet)
		require.Equal(t, pool.extract(atp, transaction.TxTypeNormal, fields), res.RegularTransactions, fields)
		require.Equal(t, pool.extract(atp, transaction.TxTypeUnsigned, fields), res.SmartContractResults, fields)
		require.Equal(t, pool.extract(atp, transaction.TxTypeReward, fields), res.Rewards, fields)
		require.Equal(t, uint64(2), res.NumRegularTransactions)
		require.Equal(t, uint64(1), res.NumSmartContractResults)
		require.Equal(t, uint64(1), res.NumRewards)
	}
	require.Equal(t, int32(3), pool.numWalks.Load())

	res, _ := atp.GetTransactionsPool("*")
	delete(res.RegularTransactions[0].TxFields, "sender")
	res, _ = atp.GetTransactionsPool("*")
	require.Contains(t, res.RegularTransactions[0].TxFields, "sender", "a response must not share its fields with the snapshot")
}

func TestApiTransactionProcessor_GetTransactionsPoolSnapshotExpires(t *testing.T) {
	t.Parallel()

	pool := newPoolForSnapshotTests()
	atp, err := NewAPITransactionProcessor(pool.args())
	require.NoError(t, err)
	atp.poolSnapshotTTL = 50 * time.Millisecond

	_, _ = atp.GetTransactionsPool("")
	require.Eventually(t, func() bool {
		atp.mutPoolSnapshot.Lock()
		defer atp.mutPoolSnapshot.Unlock()
		return atp.poolSnapshot == nil
	}, 5*time.Second, 10*time.Millisecond, "an expired snapshot must not stay in memory")

	pool.objs["tx0"] = &transaction.Transaction{Nonce: 7, SndAddr: []byte("alice")}
	res, err := atp.GetTransactionsPool("nonce")
	require.NoError(t, err)
	require.Equal(t, uint64(7), res.RegularTransactions[0].TxFields["nonce"])
	require.Equal(t, int32(6), pool.numWalks.Load())
}

func createTx(hash []byte, sender string, nonce uint64) *txcache.WrappedTransaction {
	tx := &transaction.Transaction{
		SndAddr:  []byte(sender),
		Nonce:    nonce,
		Value:    big.NewInt(100000 + int64(nonce)),
		GasLimit: 50000,
	}

	return &txcache.WrappedTransaction{
		Tx:     tx,
		TxHash: hash,
		Size:   128,
	}
}

func TestApiTransactionProcessor_GetTransactionsPoolForSender(t *testing.T) {
	t.Parallel()

	txHash0, txHash1, txHash2 := []byte("txHash0"), []byte("txHash1"), []byte("txHash2")
	sender := "alice"
	txCacheIntraShard, err := txcache.NewTxCache(txcache.ConfigSourceMe{
		Name:                        "test",
		NumChunks:                   4,
		NumBytesThreshold:           1_048_576, // 1 MB
		NumBytesPerSenderThreshold:  1_048_576, // 1 MB
		CountThreshold:              math.MaxUint32,
		CountPerSenderThreshold:     math.MaxUint32,
		NumItemsToPreemptivelyEvict: 1,
		TxCacheBoundsConfig: config.TxCacheBoundsConfig{
			MaxNumBytesPerSenderUpperBound: 33_554_432,
			MaxTrackedBlocks:               maxTrackedBlocks,
		},
	}, mempool.NewMempoolHostMock(), 0)

	require.NoError(t, err)

	txCacheIntraShard.AddTx(createTx(txHash2, sender, 3))
	txCacheIntraShard.AddTx(createTx(txHash0, sender, 1))
	txCacheIntraShard.AddTx(createTx(txHash1, sender, 2))

	txHash3, txHash4 := []byte("txHash3"), []byte("txHash4")
	txCacheWithMeta, err := txcache.NewTxCache(txcache.ConfigSourceMe{
		Name:                        "test-meta",
		NumChunks:                   4,
		NumBytesThreshold:           1_048_576, // 1 MB
		NumBytesPerSenderThreshold:  1_048_576, // 1 MB
		CountThreshold:              math.MaxUint32,
		CountPerSenderThreshold:     math.MaxUint32,
		NumItemsToPreemptivelyEvict: 1,
		TxCacheBoundsConfig: config.TxCacheBoundsConfig{
			MaxNumBytesPerSenderUpperBound: 33_554_432,
			MaxTrackedBlocks:               maxTrackedBlocks,
		},
	}, mempool.NewMempoolHostMock(), 0)
	require.NoError(t, err)

	txCacheWithMeta.AddTx(createTx(txHash3, sender, 4))
	txCacheWithMeta.AddTx(createTx(txHash4, sender, 5))

	require.NoError(t, err)

	args := createMockArgAPITransactionProcessor()
	args.DataPool = &dataRetrieverMock.PoolsHolderStub{
		TransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
			return &testscommon.ShardedDataStub{
				ShardDataStoreCalled: func(cacheID string) storage.Cacher {
					if len(cacheID) == 1 { // self shard
						return txCacheIntraShard
					}

					return txCacheWithMeta
				},
			}
		},
	}
	args.AddressPubKeyConverter = &testscommon.PubkeyConverterStub{
		DecodeCalled: func(humanReadable string) ([]byte, error) {
			return []byte(humanReadable), nil
		},
		EncodeCalled: func(pkBytes []byte) (string, error) {
			return string(pkBytes), nil
		},
		SilentEncodeCalled: func(pkBytes []byte, log core.Logger) string {
			return string(pkBytes)
		},
	}
	args.ShardCoordinator = &processMocks.ShardCoordinatorStub{
		NumberOfShardsCalled: func() uint32 {
			return 1
		},
		ComputeIdCalled: func(address []byte) uint32 {
			return 1 // force to return different from 0
		},
	}
	atp, err := NewAPITransactionProcessor(args)
	require.NoError(t, err)
	require.NotNil(t, atp)

	res, err := atp.GetTransactionsPoolForSender(sender, "*")
	require.NoError(t, err)
	expectedHashes := []string{hex.EncodeToString(txHash0), hex.EncodeToString(txHash1), hex.EncodeToString(txHash2), hex.EncodeToString(txHash3), hex.EncodeToString(txHash4)}
	expectedValues := []string{"100001", "100002", "100003", "100004", "100005"}
	for i, tx := range res.Transactions {
		require.Equal(t, expectedHashes[i], tx.TxFields[hashField])
		require.Equal(t, expectedValues[i], tx.TxFields[valueField])
		require.Equal(t, sender, tx.TxFields[senderField])
		require.Equal(t, uint32(1), tx.TxFields[senderShardID])
		require.Equal(t, uint32(1), tx.TxFields[senderShardID])
	}

	res, err = atp.GetTransactionsPoolForSender(sender, "sender,value") // no hash, should be by default
	require.NoError(t, err)
	for i, tx := range res.Transactions {
		require.Equal(t, expectedHashes[i], tx.TxFields[hashField])
		require.Equal(t, expectedValues[i], tx.TxFields[valueField])
		require.Equal(t, sender, tx.TxFields[senderField])
	}

	// if no tx is found in pool for a sender, it isn't an error, but return empty slice
	newSender := "new-sender"
	res, err = atp.GetTransactionsPoolForSender(newSender, "")
	require.NoError(t, err)
	require.Equal(t, &common.TransactionsPoolForSenderApiResponse{
		Transactions: []common.Transaction{},
	}, res)
}

func TestApiTransactionProcessor_GetLastPoolNonceForSender(t *testing.T) {
	t.Parallel()

	txHash0, txHash1, txHash2, txHash3, txHash4 := []byte("txHash0"), []byte("txHash1"), []byte("txHash2"), []byte("txHash3"), []byte("txHash4")
	sender := "alice"
	lastNonce := uint64(10)
	txCacheIntraShard, _ := txcache.NewTxCache(txcache.ConfigSourceMe{
		Name:                        "test",
		NumChunks:                   4,
		NumBytesThreshold:           1_048_576, // 1 MB
		NumBytesPerSenderThreshold:  1_048_576, // 1 MB
		CountThreshold:              math.MaxUint32,
		CountPerSenderThreshold:     math.MaxUint32,
		NumItemsToPreemptivelyEvict: 1,
		TxCacheBoundsConfig: config.TxCacheBoundsConfig{
			MaxNumBytesPerSenderUpperBound: 33_554_432,
			MaxTrackedBlocks:               maxTrackedBlocks,
		},
	}, mempool.NewMempoolHostMock(), 0)

	txCacheIntraShard.AddTx(createTx(txHash2, sender, 3))
	txCacheIntraShard.AddTx(createTx(txHash0, sender, 1))
	txCacheIntraShard.AddTx(createTx(txHash1, sender, 2))
	txCacheIntraShard.AddTx(createTx(txHash3, sender, lastNonce))
	txCacheIntraShard.AddTx(createTx(txHash4, sender, 5))

	args := createMockArgAPITransactionProcessor()
	args.DataPool = &dataRetrieverMock.PoolsHolderStub{
		TransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
			return &testscommon.ShardedDataStub{
				ShardDataStoreCalled: func(cacheID string) storage.Cacher {
					return txCacheIntraShard
				},
			}
		},
	}
	args.AddressPubKeyConverter = &testscommon.PubkeyConverterStub{
		DecodeCalled: func(humanReadable string) ([]byte, error) {
			return []byte(humanReadable), nil
		},
		EncodeCalled: func(pkBytes []byte) (string, error) {
			return string(pkBytes), nil
		},
	}
	args.ShardCoordinator = &processMocks.ShardCoordinatorStub{
		NumberOfShardsCalled: func() uint32 {
			return 1
		},
	}
	atp, err := NewAPITransactionProcessor(args)
	require.NoError(t, err)
	require.NotNil(t, atp)

	res, err := atp.GetLastPoolNonceForSender(sender)
	require.NoError(t, err)
	require.Equal(t, lastNonce, res)
}

func TestApiTransactionProcessor_GetTransactionsPoolNonceGapsForSender(t *testing.T) {
	t.Parallel()

	txHash1, txHash2, txHash3, txHash4 := []byte("txHash1"), []byte("txHash2"), []byte("txHash3"), []byte("txHash4")
	sender := "alice"
	txCacheIntraShard, err := txcache.NewTxCache(txcache.ConfigSourceMe{
		Name:                        "test",
		NumChunks:                   4,
		NumBytesThreshold:           1_048_576, // 1 MB
		NumBytesPerSenderThreshold:  1_048_576, // 1 MB
		CountThreshold:              math.MaxUint32,
		CountPerSenderThreshold:     math.MaxUint32,
		NumItemsToPreemptivelyEvict: 1,
		TxCacheBoundsConfig: config.TxCacheBoundsConfig{
			MaxNumBytesPerSenderUpperBound: 33_554_432,
			MaxTrackedBlocks:               maxTrackedBlocks,
		},
	}, mempool.NewMempoolHostMock(), 0)

	require.NoError(t, err)

	txCacheWithMeta, err := txcache.NewTxCache(txcache.ConfigSourceMe{
		Name:                        "test-meta",
		NumChunks:                   4,
		NumBytesThreshold:           1_048_576, // 1 MB
		NumBytesPerSenderThreshold:  1_048_576, // 1 MB
		CountThreshold:              math.MaxUint32,
		CountPerSenderThreshold:     math.MaxUint32,
		NumItemsToPreemptivelyEvict: 1,
		TxCacheBoundsConfig: config.TxCacheBoundsConfig{
			MaxNumBytesPerSenderUpperBound: 33_554_432,
			MaxTrackedBlocks:               maxTrackedBlocks,
		},
	}, mempool.NewMempoolHostMock(), 0)

	require.NoError(t, err)

	accountNonce := uint64(20)
	// expected nonce gaps: 21-31, 33-33, 36-38
	firstNonceInPool := uint64(32)
	firstNonceAfterGap1 := uint64(34)
	lastNonceBeforeGap2 := uint64(35)
	firstNonceAfterGap2 := uint64(39)
	txCacheIntraShard.AddTx(createTx(txHash1, sender, firstNonceInPool))
	txCacheIntraShard.AddTx(createTx(txHash2, sender, firstNonceAfterGap1))
	txCacheIntraShard.AddTx(createTx(txHash3, sender, lastNonceBeforeGap2))
	txCacheIntraShard.AddTx(createTx(txHash4, sender, firstNonceAfterGap2))

	args := createMockArgAPITransactionProcessor()
	args.DataPool = &dataRetrieverMock.PoolsHolderStub{
		TransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
			return &testscommon.ShardedDataStub{
				ShardDataStoreCalled: func(cacheID string) storage.Cacher {
					if len(cacheID) == 1 { // self shard
						return txCacheIntraShard
					}

					return txCacheWithMeta
				},
			}
		},
	}
	args.AddressPubKeyConverter = &testscommon.PubkeyConverterStub{
		DecodeCalled: func(humanReadable string) ([]byte, error) {
			return []byte(humanReadable), nil
		},
		EncodeCalled: func(pkBytes []byte) (string, error) {
			return string(pkBytes), nil
		},
	}
	args.ShardCoordinator = &processMocks.ShardCoordinatorStub{
		NumberOfShardsCalled: func() uint32 {
			return 1
		},
	}
	atp, err := NewAPITransactionProcessor(args)
	require.NoError(t, err)
	require.NotNil(t, atp)

	expectedResponse := &common.TransactionsPoolNonceGapsForSenderApiResponse{
		Sender: sender,
		Gaps: []common.NonceGapApiResponse{
			{
				From: accountNonce,
				To:   firstNonceInPool - 1,
			},
			{
				From: firstNonceInPool + 1,
				To:   firstNonceAfterGap1 - 1,
			},
			{
				From: lastNonceBeforeGap2 + 1,
				To:   firstNonceAfterGap2 - 1,
			},
		},
	}
	res, err := atp.GetTransactionsPoolNonceGapsForSender(sender, accountNonce)
	require.NoError(t, err)
	require.Equal(t, expectedResponse, res)

	// if no tx is found in pool for a sender, it isn't an error, but return empty slice
	newSender := "new-sender"
	res, err = atp.GetTransactionsPoolNonceGapsForSender(newSender, 0)
	require.NoError(t, err)
	require.Equal(t, &common.TransactionsPoolNonceGapsForSenderApiResponse{
		Sender: newSender,
		Gaps:   []common.NonceGapApiResponse{},
	}, res)
}

func TestApiTransactionProcessor_GetSelectedTransactions(t *testing.T) {
	t.Parallel()

	cache, err := txcache.NewTxCache(txcache.ConfigSourceMe{
		Name:                        "test",
		NumChunks:                   4,
		NumBytesThreshold:           1_048_576, // 1 MB
		NumBytesPerSenderThreshold:  1_048_576, // 1 MB
		CountThreshold:              math.MaxUint32,
		CountPerSenderThreshold:     math.MaxUint32,
		NumItemsToPreemptivelyEvict: 1,
		TxCacheBoundsConfig: config.TxCacheBoundsConfig{
			MaxNumBytesPerSenderUpperBound: 33_554_432,
			MaxTrackedBlocks:               maxTrackedBlocks,
		},
	}, mempool.NewMempoolHostMock(), 0)

	require.NoError(t, err)

	cache.AddTx(createTx([]byte("hash1"), "alice", 0))
	cache.AddTx(createTx([]byte("hash2"), "bob", 0))
	cache.AddTx(createTx([]byte("hash3"), "alice", 1))
	cache.AddTx(createTx([]byte("hash4"), "bob", 1))

	require.Equal(t, uint64(4), cache.CountTx())

	err = cache.OnExecutedBlock(&block.Header{}, []byte("rootHash"))
	require.NoError(t, err)

	t.Run("should work", func(t *testing.T) {
		t.Parallel()

		args := createMockArgAPITransactionProcessor()
		args.DataPool = &dataRetrieverMock.PoolsHolderStub{
			TransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
				return &testscommon.ShardedDataStub{
					ShardDataStoreCalled: func(cacheID string) storage.Cacher {
						if cacheID == "1" { // self shard
							return cache
						}
						return nil
					},
				}
			},
		}
		atp, err := NewAPITransactionProcessor(args)
		require.NoError(t, err)
		require.NotNil(t, atp)

		accountsAdapter := &stateMock.AccountsStub{
			RootHashCalled: func() ([]byte, error) {
				return []byte("rootHash"), nil
			},
			GetExistingAccountCalled: func(addressContainer []byte) (vmcommon.AccountHandler, error) {
				if bytes.Equal(addressContainer, []byte("alice")) {
					return &stateMock.AccountWrapMock{
						Balance: oneEGLD,
					}, nil
				}
				if bytes.Equal(addressContainer, []byte("bob")) {
					return &stateMock.AccountWrapMock{
						Balance: oneEGLD,
					}, nil
				}

				return nil, nil
			},
			RecreateTrieCalled: func(options common.RootHashHolder) error {
				return nil
			},
		}

		blockchainMock := &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return &block.Header{}
			},
			GetCurrentBlockRootHashCalled: func() []byte {
				return []byte("root hash")
			},
		}

		options, _ := holders.NewTxSelectionOptions(
			gasRequested,
			numTxsSelected,
			loopDurationCheckInterval,
			haveTimeTrueForSelection,
		)

		selectionOptionsAPI := holders.NewTxSelectionOptionsAPI(
			options,
			"hash",
		)

		selectedTxs, err := atp.GetSelectedTransactions(selectionOptionsAPI, blockchainMock, accountsAdapter)
		require.NoError(t, err)
		require.Len(t, selectedTxs.Transactions, 4)
	})

	t.Run("should work and contain requested fields", func(t *testing.T) {
		t.Parallel()

		args := createMockArgAPITransactionProcessor()
		args.DataPool = &dataRetrieverMock.PoolsHolderStub{
			TransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
				return &testscommon.ShardedDataStub{
					ShardDataStoreCalled: func(cacheID string) storage.Cacher {
						if cacheID == "1" { // self shard
							return cache
						}
						return nil
					},
				}
			},
		}

		atp, err := NewAPITransactionProcessor(args)
		require.NoError(t, err)
		require.NotNil(t, atp)

		accountsAdapter := &stateMock.AccountsStub{
			RootHashCalled: func() ([]byte, error) {
				return []byte("rootHash"), nil
			},
			GetExistingAccountCalled: func(addressContainer []byte) (vmcommon.AccountHandler, error) {
				if bytes.Equal(addressContainer, []byte("alice")) {
					return &stateMock.AccountWrapMock{
						Balance: oneEGLD,
					}, nil
				}
				if bytes.Equal(addressContainer, []byte("bob")) {
					return &stateMock.AccountWrapMock{
						Balance: oneEGLD,
					}, nil
				}

				return nil, nil
			},
			RecreateTrieCalled: func(options common.RootHashHolder) error {
				return nil
			},
		}

		blockchainMock := &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return &block.Header{}
			},
			GetCurrentBlockRootHashCalled: func() []byte {
				return []byte("root hash")
			},
		}

		options, _ := holders.NewTxSelectionOptions(
			gasRequested,
			numTxsSelected,
			loopDurationCheckInterval,
			haveTimeTrueForSelection,
		)

		selectionOptionsAPI := holders.NewTxSelectionOptionsAPI(
			options,
			"hash,sender,relayer,nonce,ppu",
		)

		selectedTxs, err := atp.GetSelectedTransactions(selectionOptionsAPI, blockchainMock, accountsAdapter)
		require.NoError(t, err)
		require.Len(t, selectedTxs.Transactions, 4)

		for _, tx := range selectedTxs.Transactions {
			_, ok := tx.TxFields["sender"]
			require.True(t, ok)

			_, ok = tx.TxFields["relayer"]
			require.False(t, ok)

			_, ok = tx.TxFields["nonce"]
			require.True(t, ok)

			_, ok = tx.TxFields["ppu"]
			require.True(t, ok)
		}
	})

	t.Run("should return error from SelectTransactions", func(t *testing.T) {
		t.Parallel()

		args := createMockArgAPITransactionProcessor()
		args.DataPool = &dataRetrieverMock.PoolsHolderStub{
			TransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
				return &testscommon.ShardedDataStub{
					ShardDataStoreCalled: func(cacheID string) storage.Cacher {
						if cacheID == "1" { // self shard
							return cache
						}
						return nil
					},
				}
			},
		}

		atp, err := NewAPITransactionProcessor(args)
		require.NoError(t, err)
		require.NotNil(t, atp)

		accountsAdapter := &stateMock.AccountsStub{
			RootHashCalled: func() ([]byte, error) {
				return nil, expectedErr
			},
		}

		options, _ := holders.NewTxSelectionOptions(
			gasRequested,
			numTxsSelected,
			loopDurationCheckInterval,
			haveTimeTrueForSelection,
		)

		selectionOptionsAPI := holders.NewTxSelectionOptionsAPI(
			options,
			"hash",
		)

		_, err = atp.GetSelectedTransactions(selectionOptionsAPI, nil, accountsAdapter)
		require.Equal(t, ErrNilBlockchain, err)
	})

	t.Run("should return ErrNilAccountsAdapter error", func(t *testing.T) {
		t.Parallel()

		args := createMockArgAPITransactionProcessor()
		args.DataPool = &dataRetrieverMock.PoolsHolderStub{
			TransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
				return &testscommon.ShardedDataStub{
					ShardDataStoreCalled: func(cacheID string) storage.Cacher {
						if cacheID == "1" { // self shard
							return cache
						}
						return nil
					},
				}
			},
		}

		blockchainMock := &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return &block.Header{}
			},
			GetCurrentBlockRootHashCalled: func() []byte {
				return []byte("root hash")
			},
		}

		atp, err := NewAPITransactionProcessor(args)
		require.NoError(t, err)
		require.NotNil(t, atp)

		options, _ := holders.NewTxSelectionOptions(
			gasRequested,
			numTxsSelected,
			loopDurationCheckInterval,
			haveTimeTrueForSelection,
		)

		selectionOptionsAPI := holders.NewTxSelectionOptionsAPI(
			options,
			"hash",
		)

		selectedTxs, err := atp.GetSelectedTransactions(selectionOptionsAPI, blockchainMock, nil)
		require.Equal(t, ErrNilAccountStateAPI, err)
		require.Nil(t, selectedTxs)
	})

	t.Run("should return ErrCouldNotCastToTxCache error", func(t *testing.T) {
		t.Parallel()

		args := createMockArgAPITransactionProcessor()
		args.DataPool = &dataRetrieverMock.PoolsHolderStub{
			TransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
				return &testscommon.ShardedDataStub{
					ShardDataStoreCalled: func(cacheID string) storage.Cacher {
						return nil
					},
				}
			},
		}

		accountsAdapter := &stateMock.AccountsStub{
			RootHashCalled: func() ([]byte, error) {
				return []byte("rootHash"), nil
			},
			GetExistingAccountCalled: func(addressContainer []byte) (vmcommon.AccountHandler, error) {
				if bytes.Equal(addressContainer, []byte("alice")) {
					return &stateMock.AccountWrapMock{
						Balance: oneEGLD,
					}, nil
				}
				if bytes.Equal(addressContainer, []byte("bob")) {
					return &stateMock.AccountWrapMock{
						Balance: oneEGLD,
					}, nil
				}

				return nil, nil
			},
			RecreateTrieCalled: func(options common.RootHashHolder) error {
				return nil
			},
		}

		atp, err := NewAPITransactionProcessor(args)
		require.NoError(t, err)
		require.NotNil(t, atp)

		options, _ := holders.NewTxSelectionOptions(
			gasRequested,
			numTxsSelected,
			loopDurationCheckInterval,
			haveTimeTrueForSelection,
		)

		blockchainMock := &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return &block.Header{}
			},
			GetCurrentBlockRootHashCalled: func() []byte {
				return []byte("root hash")
			},
		}

		selectionOptionsAPI := holders.NewTxSelectionOptionsAPI(
			options,
			"hash",
		)

		selectedTxs, err := atp.GetSelectedTransactions(selectionOptionsAPI, blockchainMock, accountsAdapter)
		require.Equal(t, ErrCouldNotCastToTxCache, err)
		require.Nil(t, selectedTxs)
	})
}

func TestApiTransactionProcessor_GetVirtualNonce(t *testing.T) {
	t.Parallel()

	cache, err := txcache.NewTxCache(txcache.ConfigSourceMe{
		Name:                        "test",
		NumChunks:                   4,
		NumBytesThreshold:           1_048_576, // 1 MB
		NumBytesPerSenderThreshold:  1_048_576, // 1 MB
		CountThreshold:              math.MaxUint32,
		CountPerSenderThreshold:     math.MaxUint32,
		NumItemsToPreemptivelyEvict: 1,
		TxCacheBoundsConfig: config.TxCacheBoundsConfig{
			MaxNumBytesPerSenderUpperBound: 33_554_432,
			MaxTrackedBlocks:               maxTrackedBlocks,
		},
	}, mempool.NewMempoolHostMock(), 0)

	require.NoError(t, err)

	t.Run("should return ErrCouldNotCastToTxCache error", func(t *testing.T) {
		t.Parallel()

		args := createMockArgAPITransactionProcessor()
		args.DataPool = &dataRetrieverMock.PoolsHolderStub{
			TransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
				return &testscommon.ShardedDataStub{
					ShardDataStoreCalled: func(cacheID string) storage.Cacher {
						return nil
					},
				}
			},
		}
		args.AddressPubKeyConverter = &testscommon.PubkeyConverterMock{
			DecodeCalled: func(humanReadable string) ([]byte, error) {
				return []byte(humanReadable), nil
			},
		}

		atp, err := NewAPITransactionProcessor(args)
		require.NoError(t, err)
		require.NotNil(t, atp)

		virtualNonce, err := atp.GetVirtualNonce("alice")
		require.Equal(t, ErrCouldNotCastToTxCache, err)
		require.Nil(t, virtualNonce)
	})

	t.Run("should return error from decoding", func(t *testing.T) {
		t.Parallel()

		args := createMockArgAPITransactionProcessor()
		args.DataPool = &dataRetrieverMock.PoolsHolderStub{
			TransactionsCalled: func() dataRetriever.ShardedDataCacherNotifier {
				return &testscommon.ShardedDataStub{
					ShardDataStoreCalled: func(cacheID string) storage.Cacher {
						return cache
					},
				}
			},
		}
		args.AddressPubKeyConverter = &testscommon.PubkeyConverterMock{
			DecodeCalled: func(humanReadable string) ([]byte, error) {
				return nil, expectedErr
			},
		}

		atp, err := NewAPITransactionProcessor(args)
		require.NoError(t, err)
		require.NotNil(t, atp)

		virtualNonce, err := atp.GetVirtualNonce("alice")
		require.ErrorContains(t, err, expectedErr.Error())
		require.Nil(t, virtualNonce)
	})
}

func createAPITransactionProc(t *testing.T, epoch uint32, withDbLookupExt bool) (*apiTransactionProcessor, *genericMocks.ChainStorerMock, *dataRetrieverMock.PoolsHolderMock, *dblookupextMock.HistoryRepositoryStub) {
	chainStorer := genericMocks.NewChainStorerMock(epoch)
	dataPool := dataRetrieverMock.NewPoolsHolderMock()

	historyRepo := &dblookupextMock.HistoryRepositoryStub{
		IsEnabledCalled: func() bool {
			return withDbLookupExt
		},
	}
	dataFieldParser := &testscommon.DataFieldParserStub{
		ParseCalled: func(dataField []byte, sender, receiver []byte, _ uint32, _ uint32) *datafield.ResponseParseData {
			if strings.Contains(string(dataField), "relayed") {
				return &datafield.ResponseParseData{
					IsRelayed: true,
				}
			}
			return &datafield.ResponseParseData{}
		},
	}

	args := &ArgAPITransactionProcessor{
		RoundHandler:             &mock.RoundHandlerMock{},
		Marshalizer:              &mock.MarshalizerFake{},
		AddressPubKeyConverter:   &testscommon.PubkeyConverterMock{},
		ShardCoordinator:         createShardCoordinator(),
		HistoryRepository:        historyRepo,
		StorageService:           chainStorer,
		DataPool:                 dataPool,
		Uint64ByteSliceConverter: mock.NewNonceHashConverterMock(),
		FeeComputer:              &testscommon.FeeComputerStub{},
		TxTypeHandler:            &testscommon.TxTypeHandlerMock{},
		LogsFacade:               &testscommon.LogsFacadeStub{},
		DataFieldParser:          dataFieldParser,
		TxMarshaller:             &marshallerMock.MarshalizerMock{},
		EnableEpochsHandler: &enableEpochsHandlerMock.EnableEpochsHandlerStub{
			IsFlagEnabledInEpochCalled: func(flag core.EnableEpochFlag, epoch uint32) bool {
				return flag == common.RelayedTransactionsV1V2DisableFlag
			},
		},
		EnableRoundsHandler:   &testscommon.EnableRoundsHandlerStub{},
		TxVersionChecker:      &testscommon.TxVersionCheckerStub{},
		ChainHandler:          &testscommon.ChainHandlerMock{},
		TxProcessor:           &testscommon.TxProcessorMock{},
		RoundExclusionHandler: createEmptyRoundExclusionHandler(),
	}
	apiTransactionProc, err := NewAPITransactionProcessor(args)
	require.Nil(t, err)

	return apiTransactionProc, chainStorer, dataPool, historyRepo
}

func createShardCoordinator() *mock.ShardCoordinatorMock {
	shardCoordinator := &mock.ShardCoordinatorMock{
		SelfShardId: 1,
		ComputeIdCalled: func(address []byte) uint32 {
			if address == nil {
				return core.MetachainShardId
			}
			if bytes.Equal(address, []byte("alice")) {
				return 1
			}
			if bytes.Equal(address, []byte("bob")) {
				return 2
			}
			panic("bad test")
		},
	}

	return shardCoordinator
}

func setupGetMiniblockMetadataByTxHash(
	historyRepo *dblookupextMock.HistoryRepositoryStub,
	blockType block.Type,
	sourceShard uint32,
	destinationShard uint32,
	epoch uint32,
	headerHash []byte,
	headerNonce uint64,
) {
	historyRepo.GetMiniblockMetadataByTxHashCalled = func(hash []byte) (*dblookupext.MiniblockMetadata, error) {
		return &dblookupext.MiniblockMetadata{
			Type:               int32(blockType),
			SourceShardID:      sourceShard,
			DestinationShardID: destinationShard,
			Epoch:              epoch,
			HeaderNonce:        headerNonce,
			HeaderHash:         headerHash,
		}, nil
	}
}

func TestPrepareUnsignedTx(t *testing.T) {
	t.Parallel()
	addrSize := 32
	scr1 := &smartContractResult.SmartContractResult{
		Nonce:          1,
		Value:          big.NewInt(2),
		SndAddr:        bytes.Repeat([]byte{0}, addrSize),
		RcvAddr:        bytes.Repeat([]byte{1}, addrSize),
		OriginalSender: []byte("invalid original sender"),
	}

	n, _, _, _ := createAPITransactionProc(t, 0, true)
	n.txUnmarshaller.addressPubKeyConverter, _ = pubkeyConverter.NewBech32PubkeyConverter(addrSize, "erd")
	n.addressPubKeyConverter, _ = pubkeyConverter.NewBech32PubkeyConverter(addrSize, "erd")

	scrResult1 := n.txUnmarshaller.prepareUnsignedTx(scr1)
	expectedScr1 := &transaction.ApiTransactionResult{
		Tx:             scr1,
		Nonce:          1,
		Type:           string(transaction.TxTypeUnsigned),
		Value:          "2",
		Receiver:       "erd1qyqszqgpqyqszqgpqyqszqgpqyqszqgpqyqszqgpqyqszqgpqyqsl6e0p7",
		Sender:         "erd1qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqq6gq4hu",
		OriginalSender: "",
		CallType:       vm.DirectCallStr,
	}
	assert.Equal(t, scrResult1, expectedScr1)

	scr2 := &smartContractResult.SmartContractResult{
		Nonce:          3,
		Value:          big.NewInt(4),
		SndAddr:        bytes.Repeat([]byte{5}, addrSize),
		RcvAddr:        bytes.Repeat([]byte{6}, addrSize),
		OriginalSender: bytes.Repeat([]byte{7}, addrSize),
	}

	scrResult2 := n.txUnmarshaller.prepareUnsignedTx(scr2)
	expectedScr2 := &transaction.ApiTransactionResult{
		Tx:             scr2,
		Nonce:          3,
		Type:           string(transaction.TxTypeUnsigned),
		Value:          "4",
		Receiver:       "erd1qcrqvpsxqcrqvpsxqcrqvpsxqcrqvpsxqcrqvpsxqcrqvpsxqcrqwkh39e",
		Sender:         "erd1q5zs2pg9q5zs2pg9q5zs2pg9q5zs2pg9q5zs2pg9q5zs2pg9q5zsrqsks3",
		OriginalSender: "erd1qurswpc8qurswpc8qurswpc8qurswpc8qurswpc8qurswpc8qurstywtnm",
		CallType:       vm.DirectCallStr,
	}
	assert.Equal(t, scrResult2, expectedScr2)
}

func TestNode_ComputeTimestampForRound(t *testing.T) {
	n, _, _, _ := createAPITransactionProc(t, 0, false)
	n.roundHandler = &mock.RoundHandlerMock{
		GetTimeStampForRoundCalled: func(round uint64) uint64 {
			require.Equal(t, uint64(4837403), round)
			return 1625142018000
		},
	}

	timestampSec, timestampMs := n.computeTimestampsForRound(0)
	require.Equal(t, int64(0), timestampSec)
	require.Equal(t, int64(0), timestampMs)

	timestampSec, timestampMs = n.computeTimestampsForRound(4837403)

	require.Equal(t, int64(1625142018), timestampSec)
	require.Equal(t, int64(1625142018000), timestampMs)
}

func TestApiTransactionProcessor_GetTransactionPopulatesComputedFields(t *testing.T) {
	dataPool := dataRetrieverMock.NewPoolsHolderMock()
	feeComputer := &testscommon.FeeComputerStub{}
	txTypeHandler := &testscommon.TxTypeHandlerMock{}

	arguments := createMockArgAPITransactionProcessor()
	arguments.DataPool = dataPool
	arguments.FeeComputer = feeComputer
	arguments.TxTypeHandler = txTypeHandler

	processor, err := NewAPITransactionProcessor(arguments)
	require.Nil(t, err)
	require.NotNil(t, processor)

	t.Run("InitiallyPaidFee", func(t *testing.T) {
		feeComputer.ComputeTransactionFeeCalled = func(tx *transaction.ApiTransactionResult) *big.Int {
			return big.NewInt(1000)
		}

		dataPool.Transactions().AddData([]byte{0, 0}, &transaction.Transaction{Nonce: 7, SndAddr: []byte("alice"), RcvAddr: []byte("bob")}, 42, "1")
		tx, err := processor.GetTransaction("0000", true)

		require.Nil(t, err)
		require.Equal(t, "1000", tx.InitiallyPaidFee)
	})

	t.Run("InitiallyPaidFee (missing on unsigned transaction)", func(t *testing.T) {
		feeComputer.ComputeTransactionFeeCalled = func(tx *transaction.ApiTransactionResult) *big.Int {
			return big.NewInt(1000)
		}

		scr := &smartContractResult.SmartContractResult{GasLimit: 0, Data: []byte("@ok"), Value: big.NewInt(0)}
		dataPool.UnsignedTransactions().AddData([]byte{0, 1}, scr, 42, "foo")
		tx, err := processor.GetTransaction("0001", true)

		require.Nil(t, err)
		require.Equal(t, "", tx.InitiallyPaidFee)
	})

	t.Run("ProcessingType", func(t *testing.T) {
		txTypeHandler.ComputeTransactionTypeInEpochCalled = func(data.TransactionHandler, uint32) (process.TransactionType, process.TransactionType, bool) {
			return process.MoveBalance, process.SCDeployment, false
		}

		dataPool.Transactions().AddData([]byte{0, 2}, &transaction.Transaction{Nonce: 7, SndAddr: []byte("alice"), RcvAddr: []byte("bob")}, 42, "1")
		tx, err := processor.GetTransaction("0002", true)

		require.Nil(t, err)
		require.Equal(t, process.MoveBalance.String(), tx.ProcessingTypeOnSource)
		require.Equal(t, process.SCDeployment.String(), tx.ProcessingTypeOnDestination)
	})

	t.Run("ProcessingType (with relayed v3)", func(t *testing.T) {
		txTypeHandler.ComputeTransactionTypeInEpochCalled = func(data.TransactionHandler, uint32) (process.TransactionType, process.TransactionType, bool) {
			return process.MoveBalance, process.SCDeployment, true
		}

		dataPool.Transactions().AddData([]byte{0, 3}, &transaction.Transaction{Nonce: 7, SndAddr: []byte("alice"), RcvAddr: []byte("bob")}, 42, "1")
		tx, err := processor.GetTransaction("0003", true)

		require.Nil(t, err)
		require.Equal(t, process.MoveBalance.String(), tx.ProcessingTypeOnSource)
		require.Equal(t, process.SCDeployment.String(), tx.ProcessingTypeOnDestination)
	})

	t.Run("IsRefund (false)", func(t *testing.T) {
		scr := &smartContractResult.SmartContractResult{GasLimit: 0, Data: []byte("@ok"), Value: big.NewInt(0)}
		dataPool.UnsignedTransactions().AddData([]byte{0, 4}, scr, 42, "foo")
		tx, err := processor.GetTransaction("0004", true)

		require.Nil(t, err)
		require.Equal(t, false, tx.IsRefund)
	})

	t.Run("IsRefund (true)", func(t *testing.T) {
		scr := &smartContractResult.SmartContractResult{GasLimit: 0, Data: []byte("@6f6b"), Value: big.NewInt(500)}
		dataPool.UnsignedTransactions().AddData([]byte{0, 5}, scr, 42, "foo")
		tx, err := processor.GetTransaction("0005", true)

		require.Nil(t, err)
		require.Equal(t, true, tx.IsRefund)
	})
}

func TestApiTransactionProcessor_PopulateComputedFields(t *testing.T) {
	feeComputer := &testscommon.FeeComputerStub{}
	txTypeHandler := &testscommon.TxTypeHandlerMock{}

	arguments := createMockArgAPITransactionProcessor()
	arguments.Marshalizer = &marshal.GogoProtoMarshalizer{}
	arguments.FeeComputer = feeComputer
	arguments.TxTypeHandler = txTypeHandler

	processor, err := NewAPITransactionProcessor(arguments)
	require.Nil(t, err)
	require.NotNil(t, processor)

	txTypeHandler.ComputeTransactionTypeInEpochCalled = func(data.TransactionHandler, uint32) (process.TransactionType, process.TransactionType, bool) {
		return process.MoveBalance, process.SCDeployment, false
	}

	feeComputer.ComputeTransactionFeeCalled = func(tx *transaction.ApiTransactionResult) *big.Int {
		return big.NewInt(1000)
	}

	apiTx := &transaction.ApiTransactionResult{Type: string(transaction.TxTypeNormal)}
	processor.PopulateComputedFields(apiTx)

	require.Equal(t, "MoveBalance", apiTx.ProcessingTypeOnSource)
	require.Equal(t, "SCDeployment", apiTx.ProcessingTypeOnDestination)
	require.Equal(t, "1000", apiTx.InitiallyPaidFee)
}

func Test_GetCurrentRootHash(t *testing.T) {
	t.Parallel()

	t.Run("should fail if nil current header", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()

		processor, _ := NewAPITransactionProcessor(arguments)

		chainHandler := &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return nil
			},
		}

		retRootHash, err := processor.getCurrentRootHash(chainHandler)
		require.Equal(t, ErrNilBlockHeader, err)
		require.Nil(t, retRootHash)
	})

	t.Run("before header v3, should fail if not able to get current root hash", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()

		processor, _ := NewAPITransactionProcessor(arguments)

		header := &block.HeaderV2{}

		chainHandler := &testscommon.ChainHandlerStub{
			GetCurrentBlockRootHashCalled: func() []byte {
				return nil
			},
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return header
			},
		}

		retRootHash, err := processor.getCurrentRootHash(chainHandler)
		require.Equal(t, ErrNilCurrentRootHash, err)
		require.Nil(t, retRootHash)
	})

	t.Run("before header v3 should get root hash from current chain handler root hash", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()

		processor, _ := NewAPITransactionProcessor(arguments)

		expRootHash := []byte("expRootHash")

		header := &block.HeaderV2{}

		chainHandler := &testscommon.ChainHandlerStub{
			GetCurrentBlockRootHashCalled: func() []byte {
				return expRootHash
			},
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return header
			},
			GetLastExecutedBlockInfoCalled: func() (uint64, []byte, []byte) {
				return 0, []byte{}, []byte{}
			},
		}

		retRootHash, err := processor.getCurrentRootHash(chainHandler)
		require.Nil(t, err)
		require.Equal(t, expRootHash, retRootHash)
	})

	t.Run("on header v3 should get root hash from last executed block info", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()

		processor, _ := NewAPITransactionProcessor(arguments)

		expRootHash := []byte("expRootHash")

		header := &block.HeaderV3{
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{
					HeaderHash: []byte("headerHash1"),
					RootHash:   []byte("rootHash1"),
				},
			},
		}

		chainHandler := &testscommon.ChainHandlerStub{
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return header
			},
			GetLastExecutedBlockInfoCalled: func() (uint64, []byte, []byte) {
				return 0, []byte{}, expRootHash
			},
		}

		retRootHash, err := processor.getCurrentRootHash(chainHandler)
		require.Nil(t, err)
		require.Equal(t, expRootHash, retRootHash)
	})

	t.Run("on first header v3 should get root hash from last execution result", func(t *testing.T) {
		t.Parallel()

		arguments := createMockArgAPITransactionProcessor()

		processor, _ := NewAPITransactionProcessor(arguments)

		expRootHash := []byte("rootHash1")

		header := &block.HeaderV3{
			LastExecutionResult: &block.ExecutionResultInfo{
				ExecutionResult: &block.BaseExecutionResult{
					HeaderHash: []byte("headerHash1"),
					RootHash:   expRootHash,
				},
			},
		}

		chainHandler := &testscommon.ChainHandlerStub{
			GetLastExecutedBlockInfoCalled: func() (uint64, []byte, []byte) {
				return 0, []byte{}, []byte{} // root hash not set
			},
			GetCurrentBlockHeaderCalled: func() data.HeaderHandler {
				return header
			},
		}

		retRootHash, err := processor.getCurrentRootHash(chainHandler)
		require.Nil(t, err)
		require.Equal(t, expRootHash, retRootHash)
	})
}

func TestNewAPITransactionProcessor_NilRoundExclusionHandlerShouldErr(t *testing.T) {
	t.Parallel()

	arguments := createMockArgAPITransactionProcessor()
	arguments.RoundExclusionHandler = nil

	_, err := NewAPITransactionProcessor(arguments)
	require.Equal(t, ErrNilRoundExclusionHandler, err)
}

func createHistoryProcessorForExclusionTest(
	t *testing.T,
	intervals []config.HardforkRoundExclusionConfig,
	historyRound uint64,
) (*apiTransactionProcessor, string) {
	t.Helper()

	marshalizer := &mock.MarshalizerFake{}
	tx := &transaction.Transaction{Nonce: 7, SndAddr: []byte("alice"), RcvAddr: []byte("bob")}
	txHash := hex.EncodeToString([]byte("txHash"))

	chainStorer := &storageStubs.ChainStorerStub{
		GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
			if unitType == dataRetriever.TransactionUnit {
				return &storageStubs.StorerStub{
					GetFromEpochCalled: func(key []byte, epoch uint32) ([]byte, error) {
						return marshalizer.Marshal(tx)
					},
				}, nil
			}
			return nil, storage.ErrKeyNotFound
		},
	}

	historyRepo := &dblookupextMock.HistoryRepositoryStub{
		IsEnabledCalled: func() bool {
			return true
		},
		GetMiniblockMetadataByTxHashCalled: func(hash []byte) (*dblookupext.MiniblockMetadata, error) {
			return &dblookupext.MiniblockMetadata{
				Round: historyRound,
				Type:  int32(block.TxBlock),
			}, nil
		},
	}

	exclusionHandler, err := common.NewRoundExclusionHandler(intervals)
	require.Nil(t, err)

	args := createMockArgAPITransactionProcessor()
	args.Marshalizer = marshalizer
	args.HistoryRepository = historyRepo
	args.StorageService = chainStorer
	args.DataPool = dataRetrieverMock.NewPoolsHolderMock()
	args.RoundExclusionHandler = exclusionHandler

	processor, err := NewAPITransactionProcessor(args)
	require.Nil(t, err)

	return processor, txHash
}

func TestApiTransactionProcessor_GetTransactionRoundExclusion(t *testing.T) {
	t.Parallel()

	excludedIntervals := []config.HardforkRoundExclusionConfig{{StartRound: 100, EndRound: 199}}

	t.Run("excluded round from history is not returned", func(t *testing.T) {
		t.Parallel()

		processor, txHash := createHistoryProcessorForExclusionTest(t, excludedIntervals, 150)
		_, err := processor.GetTransaction(txHash, false)
		require.Equal(t, ErrTransactionNotFound, err)
	})

	t.Run("interval bounds are inclusive", func(t *testing.T) {
		t.Parallel()

		for _, round := range []uint64{100, 199} {
			processor, txHash := createHistoryProcessorForExclusionTest(t, excludedIntervals, round)
			_, err := processor.GetTransaction(txHash, false)
			require.Equal(t, ErrTransactionNotFound, err)
		}
	})

	t.Run("non-excluded round from history is returned", func(t *testing.T) {
		t.Parallel()

		processor, txHash := createHistoryProcessorForExclusionTest(t, excludedIntervals, 50)
		apiTx, err := processor.GetTransaction(txHash, false)
		require.Nil(t, err)
		require.Equal(t, uint64(50), apiTx.Round)
	})

	t.Run("empty exclusion handler returns transaction even for otherwise excluded round", func(t *testing.T) {
		t.Parallel()

		processor, txHash := createHistoryProcessorForExclusionTest(t, nil, 150)
		// empty intervals never exclude
		require.False(t, processor.isRoundExcluded(150))

		args := createMockArgAPITransactionProcessor()
		args.RoundExclusionHandler = createEmptyRoundExclusionHandler()
		args.DataPool = dataRetrieverMock.NewPoolsHolderMock()
		// reuse history returning round 150
		marshalizer := &mock.MarshalizerFake{}
		tx := &transaction.Transaction{Nonce: 7, SndAddr: []byte("alice"), RcvAddr: []byte("bob")}
		args.Marshalizer = marshalizer
		args.HistoryRepository = &dblookupextMock.HistoryRepositoryStub{
			IsEnabledCalled: func() bool { return true },
			GetMiniblockMetadataByTxHashCalled: func(hash []byte) (*dblookupext.MiniblockMetadata, error) {
				return &dblookupext.MiniblockMetadata{Round: 150, Type: int32(block.TxBlock)}, nil
			},
		}
		args.StorageService = &storageStubs.ChainStorerStub{
			GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
				if unitType == dataRetriever.TransactionUnit {
					return &storageStubs.StorerStub{
						GetFromEpochCalled: func(key []byte, epoch uint32) ([]byte, error) {
							return marshalizer.Marshal(tx)
						},
					}, nil
				}
				return nil, storage.ErrKeyNotFound
			},
		}
		procNoExclusion, err := NewAPITransactionProcessor(args)
		require.Nil(t, err)

		apiTx, err := procNoExclusion.GetTransaction(txHash, false)
		require.Nil(t, err)
		require.Equal(t, uint64(150), apiTx.Round)
	})

	t.Run("excluded round from pool reward is not returned", func(t *testing.T) {
		t.Parallel()

		dataPool := dataRetrieverMock.NewPoolsHolderMock()
		rewardKey := []byte("rewardHash")
		rewardTxObj := &rewardTx.RewardTx{Round: 150, RcvAddr: []byte("alice")}
		dataPool.RewardTransactions().AddData(rewardKey, rewardTxObj, 42, "foo")

		exclusionHandler, err := common.NewRoundExclusionHandler(excludedIntervals)
		require.Nil(t, err)

		args := createMockArgAPITransactionProcessor()
		args.DataPool = dataPool
		args.HistoryRepository = &dblookupextMock.HistoryRepositoryStub{
			IsEnabledCalled: func() bool { return false },
		}
		args.RoundExclusionHandler = exclusionHandler

		processor, err := NewAPITransactionProcessor(args)
		require.Nil(t, err)

		_, err = processor.GetTransaction(hex.EncodeToString(rewardKey), false)
		require.Equal(t, ErrTransactionNotFound, err)
	})

	t.Run("non-excluded round from pool reward is returned", func(t *testing.T) {
		t.Parallel()

		dataPool := dataRetrieverMock.NewPoolsHolderMock()
		rewardKey := []byte("rewardHash")
		rewardTxObj := &rewardTx.RewardTx{Round: 50, RcvAddr: []byte("alice")}
		dataPool.RewardTransactions().AddData(rewardKey, rewardTxObj, 42, "foo")

		exclusionHandler, err := common.NewRoundExclusionHandler(excludedIntervals)
		require.Nil(t, err)

		args := createMockArgAPITransactionProcessor()
		args.DataPool = dataPool
		args.HistoryRepository = &dblookupextMock.HistoryRepositoryStub{
			IsEnabledCalled: func() bool { return false },
		}
		args.RoundExclusionHandler = exclusionHandler

		processor, err := NewAPITransactionProcessor(args)
		require.Nil(t, err)

		apiTx, err := processor.GetTransaction(hex.EncodeToString(rewardKey), false)
		require.Nil(t, err)
		require.Equal(t, uint64(50), apiTx.Round)
	})
}

func TestApiTransactionProcessor_GetSCRsByTxHashRoundExclusion(t *testing.T) {
	t.Parallel()

	excludedIntervals := []config.HardforkRoundExclusionConfig{{StartRound: 100, EndRound: 199}}

	t.Run("excluded round hides SCRs", func(t *testing.T) {
		t.Parallel()

		txHash := hex.EncodeToString([]byte("txHash"))
		scrHash := hex.EncodeToString([]byte("scHash"))

		historyRepo := &dblookupextMock.HistoryRepositoryStub{
			IsEnabledCalled: func() bool { return true },
			GetMiniblockMetadataByTxHashCalled: func(hash []byte) (*dblookupext.MiniblockMetadata, error) {
				return &dblookupext.MiniblockMetadata{Round: 150}, nil
			},
		}

		exclusionHandler, err := common.NewRoundExclusionHandler(excludedIntervals)
		require.Nil(t, err)

		args := createMockArgAPITransactionProcessor()
		args.HistoryRepository = historyRepo
		args.RoundExclusionHandler = exclusionHandler

		processor, err := NewAPITransactionProcessor(args)
		require.Nil(t, err)

		_, err = processor.GetSCRsByTxHash(txHash, scrHash)
		require.Equal(t, ErrTransactionNotFound, err)
	})

	t.Run("non-excluded round still returns SCRs", func(t *testing.T) {
		t.Parallel()

		marshalizer := &mock.MarshalizerFake{}
		txHash := []byte("txHash")
		scResultHash := []byte("scHash")
		scResult := &smartContractResult.SmartContractResult{
			Nonce:          1,
			SndAddr:        []byte("snd"),
			RcvAddr:        []byte("rcv"),
			OriginalTxHash: txHash,
			Data:           []byte("test"),
		}
		resultHashesByTxHash := &dblookupext.ResultsHashesByTxHash{
			ScResultsHashesAndEpoch: []*dblookupext.ScResultsHashesAndEpoch{
				{
					Epoch:           0,
					ScResultsHashes: [][]byte{scResultHash},
				},
			},
		}
		chainStorer := &storageStubs.ChainStorerStub{
			GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
				if unitType == dataRetriever.UnsignedTransactionUnit {
					return &storageStubs.StorerStub{
						GetFromEpochCalled: func(key []byte, epoch uint32) ([]byte, error) {
							return marshalizer.Marshal(scResult)
						},
					}, nil
				}
				return nil, storage.ErrKeyNotFound
			},
		}
		historyRepo := &dblookupextMock.HistoryRepositoryStub{
			IsEnabledCalled: func() bool { return true },
			GetMiniblockMetadataByTxHashCalled: func(hash []byte) (*dblookupext.MiniblockMetadata, error) {
				return &dblookupext.MiniblockMetadata{Round: 50}, nil
			},
			GetEventsHashesByTxHashCalled: func(hash []byte, epoch uint32) (*dblookupext.ResultsHashesByTxHash, error) {
				return resultHashesByTxHash, nil
			},
		}

		exclusionHandler, err := common.NewRoundExclusionHandler(excludedIntervals)
		require.Nil(t, err)

		args := createMockArgAPITransactionProcessor()
		args.Marshalizer = &mock.MarshalizerFake{}
		args.HistoryRepository = historyRepo
		args.StorageService = chainStorer
		args.RoundExclusionHandler = exclusionHandler

		processor, err := NewAPITransactionProcessor(args)
		require.Nil(t, err)

		scrs, err := processor.GetSCRsByTxHash(hex.EncodeToString(txHash), hex.EncodeToString(scResultHash))
		require.Nil(t, err)
		require.Len(t, scrs, 1)
	})
}

func TestApiTransactionProcessor_isTxSettledThroughReceipts(t *testing.T) {
	marshaller := &marshal.GogoProtoMarshalizer{}
	marshalObject := func(value interface{}) []byte {
		data, err := marshaller.Marshal(value)
		require.NoError(t, err)
		return data
	}
	txHash := []byte("txHash")
	matchingMiniBlock := marshalObject(&block.MiniBlock{TxHashes: [][]byte{txHash}})
	otherMiniBlock := marshalObject(&block.MiniBlock{TxHashes: [][]byte{[]byte("otherTxHash")}})
	malformed := []byte{0xff}
	executionResult := &block.ExecutionResult{
		BaseExecutionResult: &block.BaseExecutionResult{HeaderEpoch: 42},
		ReceiptsHash:        []byte("receiptsHash"),
	}

	tests := []struct {
		name          string
		receiptsBytes []byte
		expectedMatch bool
		expectedError bool
	}{
		{name: "empty receipts"},
		{name: "malformed batch", receiptsBytes: malformed, expectedError: true},
		{
			name:          "malformed miniblock before a match",
			receiptsBytes: marshalObject(&batch.Batch{Data: [][]byte{malformed, matchingMiniBlock}}),
			expectedError: true,
		},
		{
			name:          "first miniblock matches without decoding the rest",
			receiptsBytes: marshalObject(&batch.Batch{Data: [][]byte{matchingMiniBlock, malformed}}),
			expectedMatch: true,
		},
		{
			name:          "later miniblock matches without decoding the rest",
			receiptsBytes: marshalObject(&batch.Batch{Data: [][]byte{otherMiniBlock, matchingMiniBlock, malformed}}),
			expectedMatch: true,
		},
		{
			name:          "no matching miniblock",
			receiptsBytes: marshalObject(&batch.Batch{Data: [][]byte{otherMiniBlock, otherMiniBlock}}),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			processor := &apiTransactionProcessor{
				marshalizer: marshaller,
				storageService: &storageStubs.ChainStorerStub{
					GetStorerCalled: func(unitType dataRetriever.UnitType) (storage.Storer, error) {
						require.Equal(t, dataRetriever.ReceiptsUnit, unitType)
						return &storageStubs.StorerStub{
							GetFromEpochCalled: func(key []byte, epoch uint32) ([]byte, error) {
								require.Equal(t, executionResult.ReceiptsHash, key)
								require.Equal(t, uint32(42), epoch)
								return tt.receiptsBytes, nil
							},
						}, nil
					},
				},
			}
			found, err := processor.isTxSettledThroughReceipts(txHash, executionResult)
			require.Equal(t, tt.expectedMatch, found)
			if tt.expectedError {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func createTestReceiptsHolderBytes(t *testing.T, marshaller marshal.Marshalizer, txHashes [][]byte) []byte {
	receiptsMiniBlockBytes, err := marshaller.Marshal(&block.MiniBlock{
		Type:     block.SmartContractResultBlock,
		TxHashes: txHashes,
	})
	require.Nil(t, err)

	receiptsBytes, err := marshaller.Marshal(&batch.Batch{Data: [][]byte{receiptsMiniBlockBytes}})
	require.Nil(t, err)

	return receiptsBytes
}
