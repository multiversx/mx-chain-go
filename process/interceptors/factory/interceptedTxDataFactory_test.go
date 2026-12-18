package factory

import (
	"bytes"
	"errors"
	"math/big"
	"testing"

	dataTransaction "github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-core-go/marshal"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/mock"
	"github.com/multiversx/mx-chain-go/process/transaction"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewInterceptedTxDataFactory_NilArgumentShouldErr(t *testing.T) {
	t.Parallel()

	imh, err := NewInterceptedTxDataFactory(nil)

	assert.Nil(t, imh)
	assert.Equal(t, process.ErrNilArgumentStruct, err)
}

func TestNewInterceptedTxDataFactory_NilMarshalizerShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, cryptoComponents := createMockComponentHolders()
	coreComponents.IntMarsh = nil
	arg := createMockArgument(coreComponents, cryptoComponents)

	imh, err := NewInterceptedTxDataFactory(arg)
	assert.Nil(t, imh)
	assert.Equal(t, process.ErrNilMarshalizer, err)
}

func TestNewInterceptedTxDataFactory_NilSignMarshalizerShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, cryptoComponents := createMockComponentHolders()
	coreComponents.TxMarsh = nil
	arg := createMockArgument(coreComponents, cryptoComponents)

	imh, err := NewInterceptedTxDataFactory(arg)
	assert.Nil(t, imh)
	assert.Equal(t, process.ErrNilMarshalizer, err)
}

func TestNewInterceptedTxDataFactory_NilTxSignHasherShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, cryptoComponents := createMockComponentHolders()
	coreComponents.TxSignHasherField = nil
	arg := createMockArgument(coreComponents, cryptoComponents)

	imh, err := NewInterceptedTxDataFactory(arg)
	assert.Nil(t, imh)
	assert.Equal(t, process.ErrNilHasher, err)
}

func TestNewInterceptedTxDataFactory_NilEpochStartTriggerShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, cryptoComponents := createMockComponentHolders()
	arg := createMockArgument(coreComponents, cryptoComponents)
	arg.EpochStartTrigger = nil

	imh, err := NewInterceptedTxDataFactory(arg)
	assert.Nil(t, imh)
	assert.Equal(t, process.ErrNilEpochStartTrigger, err)
}

func TestNewInterceptedTxDataFactory_NilHasherShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, cryptoComponents := createMockComponentHolders()
	coreComponents.Hash = nil
	arg := createMockArgument(coreComponents, cryptoComponents)

	imh, err := NewInterceptedTxDataFactory(arg)
	assert.Nil(t, imh)
	assert.Equal(t, process.ErrNilHasher, err)
}

func TestNewInterceptedTxDataFactory_InvalidChainIDShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, cryptoComponents := createMockComponentHolders()
	coreComponents.ChainIdCalled = func() string {
		return ""
	}
	arg := createMockArgument(coreComponents, cryptoComponents)

	imh, err := NewInterceptedTxDataFactory(arg)
	assert.Nil(t, imh)
	assert.Equal(t, process.ErrInvalidChainID, err)
}

func TestNewInterceptedTxDataFactory_InvalidMinTransactionVersionShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, cryptoComponents := createMockComponentHolders()
	coreComponents.MinTransactionVersionCalled = func() uint32 {
		return 0
	}
	arg := createMockArgument(coreComponents, cryptoComponents)

	imh, err := NewInterceptedTxDataFactory(arg)
	assert.Nil(t, imh)
	assert.Equal(t, process.ErrInvalidTransactionVersion, err)
}

func TestNewInterceptedTxDataFactory_NilShardCoordinatorShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, cryptoComponents := createMockComponentHolders()
	arg := createMockArgument(coreComponents, cryptoComponents)
	arg.ShardCoordinator = nil

	imh, err := NewInterceptedTxDataFactory(arg)
	assert.Nil(t, imh)
	assert.Equal(t, process.ErrNilShardCoordinator, err)
}

func TestNewInterceptedTxDataFactory_NilKeyGenShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, cryptoComponents := createMockComponentHolders()
	cryptoComponents.TxKeyGen = nil
	arg := createMockArgument(coreComponents, cryptoComponents)

	imh, err := NewInterceptedTxDataFactory(arg)
	assert.Nil(t, imh)
	assert.Equal(t, process.ErrNilKeyGen, err)
}

func TestNewInterceptedTxDataFactory_NilAdrConvShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, cryptoComponents := createMockComponentHolders()
	coreComponents.AddrPubKeyConv = nil
	arg := createMockArgument(coreComponents, cryptoComponents)

	imh, err := NewInterceptedTxDataFactory(arg)
	assert.Nil(t, imh)
	assert.Equal(t, process.ErrNilPubkeyConverter, err)
}

func TestNewInterceptedTxDataFactory_NilSignerShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, cryptoComponents := createMockComponentHolders()
	cryptoComponents.TxSig = nil
	arg := createMockArgument(coreComponents, cryptoComponents)

	imh, err := NewInterceptedTxDataFactory(arg)
	assert.Nil(t, imh)
	assert.Equal(t, process.ErrNilSingleSigner, err)
}

func TestNewInterceptedTxDataFactory_NilEconomicsFeeHandlerShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, cryptoComponents := createMockComponentHolders()
	arg := createMockArgument(coreComponents, cryptoComponents)
	arg.FeeHandler = nil

	imh, err := NewInterceptedTxDataFactory(arg)
	assert.Nil(t, imh)
	assert.Equal(t, process.ErrNilEconomicsFeeHandler, err)
}

func TestNewInterceptedTxDataFactory_NilEnableEpochsHandlerShouldErr(t *testing.T) {
	t.Parallel()

	coreComponents, cryptoComponents := createMockComponentHolders()
	coreComponents.EnableEpochsHandlerField = nil
	arg := createMockArgument(coreComponents, cryptoComponents)

	imh, err := NewInterceptedTxDataFactory(arg)
	assert.Nil(t, imh)
	assert.Equal(t, process.ErrNilEnableEpochsHandler, err)
}

func TestInterceptedTxDataFactory_ShouldWorkAndCreate(t *testing.T) {
	t.Parallel()

	coreComponents, cryptoComponents := createMockComponentHolders()
	arg := createMockArgument(coreComponents, cryptoComponents)

	imh, err := NewInterceptedTxDataFactory(arg)
	assert.NotNil(t, imh)
	assert.Nil(t, err)
	assert.False(t, imh.IsInterfaceNil())

	marshalizer := &mock.MarshalizerMock{}
	emptyTx := &dataTransaction.Transaction{
		Value: big.NewInt(0),
	}
	emptyTxBuff, _ := marshalizer.Marshal(emptyTx)
	interceptedData, err := imh.Create(emptyTxBuff, "")
	assert.Nil(t, err)

	_, ok := interceptedData.(*transaction.InterceptedTransaction)
	assert.True(t, ok)
}

func TestNewInterceptedTxDataFactory_NilAccountAuthorizer(t *testing.T) {
	coreComponents, cryptoComponents := createMockComponentHolders()
	args := createMockArgument(coreComponents, cryptoComponents)
	args.AccountAuthorizer = nil
	factory, err := NewInterceptedTxDataFactory(args)
	assert.ErrorIs(t, err, process.ErrNilAccountAuthorizer)
	assert.Nil(t, factory)
}

func TestInterceptedTxDataFactoryUsesAccountAuthorizer(t *testing.T) {
	coreComponents, cryptoComponents := createMockComponentHolders()
	coreComponents.IntMarsh = &marshal.GogoProtoMarshalizer{}
	args := createMockArgument(coreComponents, cryptoComponents)
	calls := 0
	signatureError := errors.New("signature rejected")
	args.AccountAuthorizer = &testscommon.AccountAuthorizerStub{VerifySignaturesCalled: func(*dataTransaction.Transaction) error {
		calls++
		return signatureError
	}}
	args.WhiteListerVerifiedTxs = &testscommon.WhiteListHandlerStub{IsWhiteListedCalled: func(process.InterceptedData) bool { return true }}
	factory, err := NewInterceptedTxDataFactory(args)
	require.NoError(t, err)
	tx := &dataTransaction.Transaction{Value: big.NewInt(0), SndAddr: bytes.Repeat([]byte{1}, 32), RcvAddr: bytes.Repeat([]byte{2}, 32),
		ChainID: []byte(coreComponents.ChainID()), Version: dataTransaction.AccountAuthenticationTransactionVersion,
		Signature: []byte("signature"),
		Authentication: &dataTransaction.AccountAuthentication{FormatVersion: 1, Operation: dataTransaction.AccountOperationNormal,
			SchemeID: 1, PublicKey: []byte("key")},
	}
	wire, err := coreComponents.IntMarsh.Marshal(tx)
	require.NoError(t, err)
	intercepted, err := factory.Create(wire, "peer")
	require.NoError(t, err)
	require.ErrorIs(t, intercepted.CheckValidity(), signatureError)
	require.Equal(t, 1, calls)

	_, err = factory.Create(wire[:len(wire)-1], "peer")
	require.Error(t, err)
	_, err = factory.Create(bytes.Repeat(wire, 2), "peer")
	require.ErrorIs(t, err, process.ErrNonCanonicalTransactionEncoding)

	tx.Signature = nil
	wire, err = coreComponents.IntMarsh.Marshal(tx)
	require.NoError(t, err)
	intercepted, err = factory.Create(wire, "peer")
	require.NoError(t, err)
	require.ErrorIs(t, intercepted.CheckValidity(), dataTransaction.ErrInvalidAccountAuthentication)
	require.Equal(t, 1, calls)
}
