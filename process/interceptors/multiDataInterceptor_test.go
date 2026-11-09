package interceptors_test

import (
	"bytes"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data/batch"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/multiversx/mx-chain-go/p2p"

	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/interceptors"
	"github.com/multiversx/mx-chain-go/process/mock"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/p2pmocks"
)

var fromConnectedPeerId = core.PeerID("from connected peer Id")

func createMockArgMultiDataInterceptor() interceptors.ArgMultiDataInterceptor {
	return interceptors.ArgMultiDataInterceptor{
		Topic:       "test topic",
		Marshalizer: &mock.MarshalizerMock{},
		Hasher: &mock.HasherStub{
			ComputeCalled: func(s string) []byte {
				return []byte("hash")
			},
		},
		DataFactory:             &mock.InterceptedDataFactoryStub{},
		Processor:               &mock.InterceptorProcessorStub{},
		Throttler:               createMockThrottler(),
		AntifloodHandler:        &mock.P2PAntifloodHandlerStub{},
		WhiteListRequest:        &testscommon.WhiteListHandlerStub{},
		PreferredPeersHolder:    &p2pmocks.PeersHolderStub{},
		CurrentPeerId:           "pid",
		InterceptedDataVerifier: &mock.InterceptedDataVerifierMock{},
		ManagedPeersHolder:      &testscommon.ManagedPeersHolderStub{},
	}
}

func TestNewMultiDataInterceptor_EmptyTopicShouldErr(t *testing.T) {
	t.Parallel()

	arg := createMockArgMultiDataInterceptor()
	arg.Topic = ""
	mdi, err := interceptors.NewMultiDataInterceptor(arg)

	assert.True(t, check.IfNil(mdi))
	assert.Equal(t, process.ErrEmptyTopic, err)
}

func TestNewMultiDataInterceptor_NilMarshalizerShouldErr(t *testing.T) {
	t.Parallel()

	arg := createMockArgMultiDataInterceptor()
	arg.Marshalizer = nil
	mdi, err := interceptors.NewMultiDataInterceptor(arg)

	assert.True(t, check.IfNil(mdi))
	assert.Equal(t, process.ErrNilMarshalizer, err)
}

func TestNewMultiDataInterceptor_NilInterceptedDataFactoryShouldErr(t *testing.T) {
	t.Parallel()

	arg := createMockArgMultiDataInterceptor()
	arg.DataFactory = nil
	mdi, err := interceptors.NewMultiDataInterceptor(arg)

	assert.True(t, check.IfNil(mdi))
	assert.Equal(t, process.ErrNilInterceptedDataFactory, err)
}

func TestNewMultiDataInterceptor_NilInterceptedDataVerifierShouldErr(t *testing.T) {
	t.Parallel()

	arg := createMockArgMultiDataInterceptor()
	arg.InterceptedDataVerifier = nil
	mdi, err := interceptors.NewMultiDataInterceptor(arg)

	assert.True(t, check.IfNil(mdi))
	assert.Equal(t, process.ErrNilInterceptedDataVerifier, err)
}

func TestNewMultiDataInterceptor_NilInterceptedDataProcessorShouldErr(t *testing.T) {
	t.Parallel()

	arg := createMockArgMultiDataInterceptor()
	arg.Processor = nil
	mdi, err := interceptors.NewMultiDataInterceptor(arg)

	assert.True(t, check.IfNil(mdi))
	assert.Equal(t, process.ErrNilInterceptedDataProcessor, err)
}

func TestNewMultiDataInterceptor_NilInterceptorThrottlerShouldErr(t *testing.T) {
	t.Parallel()

	arg := createMockArgMultiDataInterceptor()
	arg.Throttler = nil
	mdi, err := interceptors.NewMultiDataInterceptor(arg)

	assert.True(t, check.IfNil(mdi))
	assert.Equal(t, process.ErrNilInterceptorThrottler, err)
}

func TestNewMultiDataInterceptor_NilAntifloodHandlerShouldErr(t *testing.T) {
	t.Parallel()

	arg := createMockArgMultiDataInterceptor()
	arg.AntifloodHandler = nil
	mdi, err := interceptors.NewMultiDataInterceptor(arg)

	assert.True(t, check.IfNil(mdi))
	assert.Equal(t, process.ErrNilAntifloodHandler, err)
}

func TestNewMultiDataInterceptor_NilPreferredPeersHolderShouldErr(t *testing.T) {
	t.Parallel()

	arg := createMockArgMultiDataInterceptor()
	arg.PreferredPeersHolder = nil
	mdi, err := interceptors.NewMultiDataInterceptor(arg)

	assert.Nil(t, mdi)
	assert.Equal(t, process.ErrNilPreferredPeersHolder, err)
}

func TestNewMultiDataInterceptor_NilWhiteListHandlerShouldErr(t *testing.T) {
	t.Parallel()

	arg := createMockArgMultiDataInterceptor()
	arg.WhiteListRequest = nil
	mdi, err := interceptors.NewMultiDataInterceptor(arg)

	assert.True(t, check.IfNil(mdi))
	assert.Equal(t, process.ErrNilWhiteListHandler, err)
}

func TestNewMultiDataInterceptor_EmptyPeerIDShouldErr(t *testing.T) {
	t.Parallel()

	arg := createMockArgMultiDataInterceptor()
	arg.CurrentPeerId = ""
	mdi, err := interceptors.NewMultiDataInterceptor(arg)

	assert.True(t, check.IfNil(mdi))
	assert.Equal(t, process.ErrEmptyPeerID, err)
}

func TestNewMultiDataInterceptor_NilManagedPeersHolderShouldErr(t *testing.T) {
	t.Parallel()

	arg := createMockArgMultiDataInterceptor()
	arg.ManagedPeersHolder = nil
	mdi, err := interceptors.NewMultiDataInterceptor(arg)

	assert.True(t, check.IfNil(mdi))
	assert.Equal(t, process.ErrNilManagedPeersHolder, err)
}

func TestNewMultiDataInterceptor(t *testing.T) {
	t.Parallel()

	arg := createMockArgMultiDataInterceptor()
	mdi, err := interceptors.NewMultiDataInterceptor(arg)

	require.False(t, check.IfNil(mdi))
	require.Nil(t, err)
	assert.Equal(t, arg.Topic, mdi.Topic())
}

// ------- ProcessReceivedMessage

func TestMultiDataInterceptor_ProcessReceivedMessageNilMessageShouldErr(t *testing.T) {
	t.Parallel()

	arg := createMockArgMultiDataInterceptor()
	mdi, _ := interceptors.NewMultiDataInterceptor(arg)

	msgID, err := mdi.ProcessReceivedMessage(nil, fromConnectedPeerId, &p2pmocks.MessengerStub{})

	assert.Equal(t, process.ErrNilMessage, err)
	assert.Nil(t, msgID)
}

func TestMultiDataInterceptor_ProcessReceivedMessageUnmarshalFailsShouldErr(t *testing.T) {
	t.Parallel()

	errExpeced := errors.New("expected error")
	originatorPid := core.PeerID("originator")
	originatorBlackListed := false
	fromConnectedPeerBlackListed := false
	arg := createMockArgMultiDataInterceptor()
	arg.Marshalizer = &mock.MarshalizerStub{
		UnmarshalCalled: func(obj interface{}, buff []byte) error {
			return errExpeced
		},
	}
	arg.AntifloodHandler = &mock.P2PAntifloodHandlerStub{
		BlacklistPeerCalled: func(peer core.PeerID, reason string, duration time.Duration) {
			if peer == originatorPid {
				originatorBlackListed = true
			}
			if peer == fromConnectedPeerId {
				fromConnectedPeerBlackListed = true
			}
		},
	}

	mdi, _ := interceptors.NewMultiDataInterceptor(arg)

	msg := &p2pmocks.P2PMessageMock{
		DataField: []byte("data to be processed"),
		PeerField: originatorPid,
	}
	msgID, err := mdi.ProcessReceivedMessage(msg, fromConnectedPeerId, &p2pmocks.MessengerStub{})

	assert.Equal(t, errExpeced, err)
	assert.True(t, originatorBlackListed)
	assert.True(t, fromConnectedPeerBlackListed)
	assert.Nil(t, msgID)
}

func TestMultiDataInterceptor_ProcessReceivedMessageUnmarshalReturnsEmptySliceShouldErr(t *testing.T) {
	t.Parallel()

	arg := createMockArgMultiDataInterceptor()
	arg.Marshalizer = &mock.MarshalizerStub{
		UnmarshalCalled: func(obj interface{}, buff []byte) error {
			return nil
		},
	}
	mdi, _ := interceptors.NewMultiDataInterceptor(arg)

	msg := &p2pmocks.P2PMessageMock{
		DataField: []byte("data to be processed"),
	}
	msgID, err := mdi.ProcessReceivedMessage(msg, fromConnectedPeerId, &p2pmocks.MessengerStub{})

	assert.Equal(t, process.ErrNoDataInMessage, err)
	assert.Nil(t, msgID)
}

func TestMultiDataInterceptor_ProcessReceivedCreateFailsShouldErr(t *testing.T) {
	t.Parallel()

	buffData := [][]byte{[]byte("buff1"), []byte("buff2")}

	checkCalledNum := int32(0)
	processCalledNum := int32(0)
	throttler := createMockThrottler()
	errExpected := errors.New("expected err")
	originatorPid := core.PeerID("originator")
	originatorBlackListed := false
	fromConnectedPeerBlackListed := false
	arg := createMockArgMultiDataInterceptor()
	arg.DataFactory = &mock.InterceptedDataFactoryStub{
		CreateCalled: func(buff []byte) (data process.InterceptedData, e error) {
			return nil, errExpected
		},
	}
	arg.Throttler = throttler
	arg.Processor = createMockInterceptorStub(&checkCalledNum, &processCalledNum)
	arg.AntifloodHandler = &mock.P2PAntifloodHandlerStub{
		BlacklistPeerCalled: func(peer core.PeerID, reason string, duration time.Duration) {
			if peer == originatorPid {
				originatorBlackListed = true
			}
			if peer == fromConnectedPeerId {
				fromConnectedPeerBlackListed = true
			}
		},
	}
	mdi, _ := interceptors.NewMultiDataInterceptor(arg)

	dataField, _ := arg.Marshalizer.Marshal(&batch.Batch{Data: buffData})
	msg := &p2pmocks.P2PMessageMock{
		DataField: dataField,
		PeerField: originatorPid,
	}
	msgID, err := mdi.ProcessReceivedMessage(msg, fromConnectedPeerId, &p2pmocks.MessengerStub{})

	time.Sleep(time.Second)

	assert.Equal(t, errExpected, err)
	assert.Equal(t, int32(0), atomic.LoadInt32(&checkCalledNum))
	assert.Equal(t, int32(0), atomic.LoadInt32(&processCalledNum))
	assert.Equal(t, int32(1), throttler.StartProcessingCount())
	assert.Equal(t, int32(1), throttler.EndProcessingCount())
	assert.True(t, originatorBlackListed)
	assert.True(t, fromConnectedPeerBlackListed)
	assert.Nil(t, msgID)
}

func TestMultiDataInterceptor_ProcessReceivedPartiallyCorrectDataShouldErr(t *testing.T) {
	t.Parallel()

	correctData := []byte("buff1")
	incorrectData := []byte("buff2")
	buffData := [][]byte{incorrectData, correctData}

	checkCalledNum := int32(0)
	processCalledNum := int32(0)
	throttler := createMockThrottler()
	errExpected := errors.New("expected err")
	interceptedData := &testscommon.InterceptedDataStub{
		CheckValidityCalled: func() error {
			return nil
		},
		IsForCurrentShardCalled: func() bool {
			return true
		},
		HashCalled: func() []byte { return []byte("hash") },
	}
	arg := createMockArgMultiDataInterceptor()
	arg.DataFactory = &mock.InterceptedDataFactoryStub{
		CreateCalled: func(buff []byte) (data process.InterceptedData, e error) {
			if bytes.Equal(buff, incorrectData) {
				return nil, errExpected
			}

			return interceptedData, nil
		},
	}
	arg.Processor = createMockInterceptorStub(&checkCalledNum, &processCalledNum)
	arg.Throttler = throttler
	mdi, _ := interceptors.NewMultiDataInterceptor(arg)

	dataField, _ := arg.Marshalizer.Marshal(&batch.Batch{Data: buffData})
	msg := &p2pmocks.P2PMessageMock{
		DataField: dataField,
	}
	msgID, err := mdi.ProcessReceivedMessage(msg, fromConnectedPeerId, &p2pmocks.MessengerStub{})

	time.Sleep(time.Second)

	assert.Equal(t, errExpected, err)
	assert.Equal(t, int32(0), atomic.LoadInt32(&checkCalledNum))
	assert.Equal(t, int32(0), atomic.LoadInt32(&processCalledNum))
	assert.Equal(t, int32(1), throttler.StartProcessingCount())
	assert.Equal(t, int32(1), throttler.EndProcessingCount())
	assert.Nil(t, msgID)
}

func TestMultiDataInterceptor_ProcessReceivedMessageNotValidShouldErrAndNotProcess(t *testing.T) {
	t.Parallel()

	errExpected := errors.New("expected err")
	testProcessReceiveMessageMultiData(t, true, errExpected, 0)
}

func TestMultiDataInterceptor_ProcessReceivedMessageIsAddressedToOtherShardShouldRetNilAndNotProcess(t *testing.T) {
	t.Parallel()

	testProcessReceiveMessageMultiData(t, false, process.ErrInterceptedDataNotForCurrentShard, 0)
}

func TestMultiDataInterceptor_ProcessReceivedMessageOkMessageShouldRetNil(t *testing.T) {
	t.Parallel()

	testProcessReceiveMessageMultiData(t, true, nil, 2)
}

func TestMultiDataInterceptor_ProcessReceivedMessageMixedDuplicatesShouldProcessOnlyNewData(t *testing.T) {
	t.Parallel()

	buffData := [][]byte{[]byte("duplicate"), []byte("new")}
	marshalizer := &mock.MarshalizerMock{}
	var processed int32
	arg := createMockArgMultiDataInterceptor()
	arg.DataFactory = &mock.InterceptedDataFactoryStub{
		CreateCalled: func(buff []byte) (process.InterceptedData, error) {
			hash := bytes.Clone(buff)
			return &testscommon.InterceptedDataStub{
				HashCalled:              func() []byte { return hash },
				IsForCurrentShardCalled: func() bool { return true },
			}, nil
		},
	}
	arg.InterceptedDataVerifier = &mock.InterceptedDataVerifierMock{
		VerifyCalled: func(data process.InterceptedData, _ string, _ p2p.BroadcastMethod) error {
			if bytes.Equal(data.Hash(), []byte("duplicate")) {
				return process.ErrDuplicatedInterceptedDataNotAllowed
			}
			return nil
		},
	}
	arg.Processor = createMockInterceptorStub(nil, &processed)
	mdi, err := interceptors.NewMultiDataInterceptor(arg)
	require.NoError(t, err)
	dataField, err := marshalizer.Marshal(&batch.Batch{Data: buffData})
	require.NoError(t, err)

	messageID, err := mdi.ProcessReceivedMessage(&p2pmocks.P2PMessageMock{DataField: dataField}, fromConnectedPeerId, &p2pmocks.MessengerStub{})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return atomic.LoadInt32(&processed) == 1 }, time.Second, time.Millisecond)
	require.NotEmpty(t, messageID)
}

func TestMultiDataInterceptor_ProcessReceivedMessageAllDuplicatesShouldBeIgnored(t *testing.T) {
	t.Parallel()

	marshalizer := &mock.MarshalizerMock{}
	arg := createMockArgMultiDataInterceptor()
	arg.DataFactory = &mock.InterceptedDataFactoryStub{
		CreateCalled: func(buff []byte) (process.InterceptedData, error) {
			hash := bytes.Clone(buff)
			return &testscommon.InterceptedDataStub{
				HashCalled:              func() []byte { return hash },
				IsForCurrentShardCalled: func() bool { return true },
			}, nil
		},
	}
	arg.InterceptedDataVerifier = &mock.InterceptedDataVerifierMock{
		VerifyCalled: func(_ process.InterceptedData, _ string, _ p2p.BroadcastMethod) error {
			return process.ErrDuplicatedInterceptedDataNotAllowed
		},
	}
	var processed int32
	arg.Processor = createMockInterceptorStub(nil, &processed)
	mdi, err := interceptors.NewMultiDataInterceptor(arg)
	require.NoError(t, err)
	dataField, err := marshalizer.Marshal(&batch.Batch{Data: [][]byte{[]byte("first"), []byte("second")}})
	require.NoError(t, err)

	messageID, err := mdi.ProcessReceivedMessage(&p2pmocks.P2PMessageMock{DataField: dataField}, fromConnectedPeerId, &p2pmocks.MessengerStub{})
	require.ErrorIs(t, err, p2p.ErrMessageShouldBeIgnored)
	require.NotEmpty(t, messageID)
	require.Zero(t, atomic.LoadInt32(&processed))
}

func TestMultiDataInterceptor_ProcessReceivedMessageDuplicateBatchShouldBeIgnored(t *testing.T) {
	t.Parallel()

	arg := createMockArgMultiDataInterceptor()
	mdi, err := interceptors.NewMultiDataInterceptor(arg)
	require.NoError(t, err)
	require.NoError(t, mdi.SetChunkProcessor(&mock.ChunkProcessorStub{
		CheckBatchCalled: func(_ *batch.Batch, _ process.WhiteListHandler, _ p2p.BroadcastMethod, _ core.PeerID) (process.CheckedChunkResult, error) {
			return process.CheckedChunkResult{}, process.ErrDuplicatedInterceptedDataNotAllowed
		},
	}))
	dataField, err := arg.Marshalizer.Marshal(&batch.Batch{Data: [][]byte{[]byte("duplicate")}})
	require.NoError(t, err)

	messageID, err := mdi.ProcessReceivedMessage(&p2pmocks.P2PMessageMock{DataField: dataField}, fromConnectedPeerId, &p2pmocks.MessengerStub{})

	require.ErrorIs(t, err, p2p.ErrMessageShouldBeIgnored)
	require.Nil(t, messageID)
}

func testProcessReceiveMessageMultiData(t *testing.T, isForCurrentShard bool, expectedErr error, calledNum int) {
	buffData := [][]byte{[]byte("buff1"), []byte("buff2")}

	marshalizer := &mock.MarshalizerMock{}
	checkCalledNum := int32(0)
	processCalledNum := int32(0)
	throttler := createMockThrottler()
	interceptedData := &testscommon.InterceptedDataStub{
		CheckValidityCalled: func() error {
			return expectedErr
		},
		IsForCurrentShardCalled: func() bool {
			return isForCurrentShard
		},
	}
	arg := createMockArgMultiDataInterceptor()
	arg.DataFactory = &mock.InterceptedDataFactoryStub{
		CreateCalled: func(buff []byte) (data process.InterceptedData, e error) {
			return interceptedData, nil
		},
	}
	arg.Processor = createMockInterceptorStub(&checkCalledNum, &processCalledNum)
	arg.Throttler = throttler
	arg.InterceptedDataVerifier = &mock.InterceptedDataVerifierMock{
		VerifyCalled: func(interceptedData process.InterceptedData, topic string, broadcastMethod p2p.BroadcastMethod) error {
			return interceptedData.CheckValidity()
		},
	}
	mdi, _ := interceptors.NewMultiDataInterceptor(arg)

	dataField, _ := marshalizer.Marshal(&batch.Batch{Data: buffData})
	msg := &p2pmocks.P2PMessageMock{
		DataField: dataField,
	}
	msgID, err := mdi.ProcessReceivedMessage(msg, fromConnectedPeerId, &p2pmocks.MessengerStub{})

	time.Sleep(time.Second)

	assert.Equal(t, expectedErr, err)
	assert.Equal(t, int32(calledNum), atomic.LoadInt32(&checkCalledNum))
	assert.Equal(t, int32(calledNum), atomic.LoadInt32(&processCalledNum))
	assert.Equal(t, int32(1), throttler.StartProcessingCount())
	assert.Equal(t, int32(1), throttler.EndProcessingCount())
	assert.Len(t, msgID, 0)
}

func TestMultiDataInterceptor_ProcessReceivedMessageCheckBatchErrors(t *testing.T) {
	buffData := [][]byte{[]byte("buff1"), []byte("buff2")}

	marshalizer := &mock.MarshalizerMock{}
	checkCalledNum := int32(0)
	processCalledNum := int32(0)
	throttler := createMockThrottler()
	arg := createMockArgMultiDataInterceptor()
	arg.DataFactory = &mock.InterceptedDataFactoryStub{
		CreateCalled: func(buff []byte) (data process.InterceptedData, e error) {
			assert.Fail(t, "should have not called create intercepted data")
			return nil, nil
		},
	}
	arg.Processor = createMockInterceptorStub(&checkCalledNum, &processCalledNum)
	arg.Throttler = throttler
	mdi, _ := interceptors.NewMultiDataInterceptor(arg)
	expectedErr := errors.New("expected error")
	_ = mdi.SetChunkProcessor(
		&mock.ChunkProcessorStub{
			CheckBatchCalled: func(b *batch.Batch, w process.WhiteListHandler, _ p2p.BroadcastMethod, _ core.PeerID) (process.CheckedChunkResult, error) {
				return process.CheckedChunkResult{}, expectedErr
			},
		},
	)

	dataField, _ := marshalizer.Marshal(&batch.Batch{Data: buffData})
	msg := &p2pmocks.P2PMessageMock{
		DataField: dataField,
	}
	msgID, err := mdi.ProcessReceivedMessage(msg, fromConnectedPeerId, &p2pmocks.MessengerStub{})

	time.Sleep(time.Second)

	assert.Equal(t, expectedErr, err)
	assert.Equal(t, int32(1), throttler.StartProcessingCount())
	assert.Equal(t, int32(1), throttler.EndProcessingCount())
	assert.Nil(t, msgID)
}

func TestMultiDataInterceptor_ProcessReceivedMessageCheckBatchIsIncomplete(t *testing.T) {
	buffData := [][]byte{[]byte("buff1"), []byte("buff2")}

	marshalizer := &mock.MarshalizerMock{}
	checkCalledNum := int32(0)
	processCalledNum := int32(0)
	throttler := createMockThrottler()
	arg := createMockArgMultiDataInterceptor()
	arg.DataFactory = &mock.InterceptedDataFactoryStub{
		CreateCalled: func(buff []byte) (data process.InterceptedData, e error) {
			assert.Fail(t, "should have not called create intercepted data")
			return nil, nil
		},
	}
	arg.Processor = createMockInterceptorStub(&checkCalledNum, &processCalledNum)
	arg.Throttler = throttler
	mdi, _ := interceptors.NewMultiDataInterceptor(arg)
	_ = mdi.SetChunkProcessor(
		&mock.ChunkProcessorStub{
			CheckBatchCalled: func(b *batch.Batch, w process.WhiteListHandler, _ p2p.BroadcastMethod, _ core.PeerID) (process.CheckedChunkResult, error) {
				return process.CheckedChunkResult{
					IsChunk:        true,
					HaveAllChunks:  false,
					CompleteBuffer: nil,
				}, nil
			},
		},
	)

	dataField, _ := marshalizer.Marshal(&batch.Batch{Data: buffData})
	msg := &p2pmocks.P2PMessageMock{
		DataField: dataField,
	}
	msgID, err := mdi.ProcessReceivedMessage(msg, fromConnectedPeerId, &p2pmocks.MessengerStub{})

	time.Sleep(time.Second)

	assert.Nil(t, err)
	assert.Equal(t, int32(1), throttler.StartProcessingCount())
	assert.Equal(t, int32(1), throttler.EndProcessingCount())
	assert.Nil(t, msgID)
}

func TestMultiDataInterceptor_ProcessReceivedMessageCheckBatchIsComplete(t *testing.T) {
	buffData := [][]byte{[]byte("buff1")}
	newBuffData := []byte("new buff")

	createCalled := false
	marshalizer := &mock.MarshalizerMock{}
	checkCalledNum := int32(0)
	processCalledNum := int32(0)
	throttler := createMockThrottler()
	arg := createMockArgMultiDataInterceptor()
	msgHash := []byte("hash")
	interceptedData := &testscommon.InterceptedDataStub{
		CheckValidityCalled: func() error {
			return nil
		},
		IsForCurrentShardCalled: func() bool {
			return true
		},
		HashCalled: func() []byte { return msgHash },
	}
	arg.DataFactory = &mock.InterceptedDataFactoryStub{
		CreateCalled: func(buff []byte) (data process.InterceptedData, e error) {
			assert.Equal(t, newBuffData, buff) // chunk processor switched the buffer
			createCalled = true
			return interceptedData, nil
		},
	}
	arg.Processor = createMockInterceptorStub(&checkCalledNum, &processCalledNum)
	arg.Throttler = throttler
	mdi, _ := interceptors.NewMultiDataInterceptor(arg)
	_ = mdi.SetChunkProcessor(
		&mock.ChunkProcessorStub{
			CheckBatchCalled: func(b *batch.Batch, w process.WhiteListHandler, _ p2p.BroadcastMethod, _ core.PeerID) (process.CheckedChunkResult, error) {
				return process.CheckedChunkResult{
					IsChunk:        true,
					HaveAllChunks:  true,
					CompleteBuffer: newBuffData,
				}, nil
			},
		},
	)

	dataField, _ := marshalizer.Marshal(&batch.Batch{Data: buffData})
	msg := &p2pmocks.P2PMessageMock{
		DataField: dataField,
	}
	msgID, err := mdi.ProcessReceivedMessage(msg, fromConnectedPeerId, &p2pmocks.MessengerStub{})

	time.Sleep(time.Second)

	assert.Nil(t, err)
	assert.True(t, createCalled)
	assert.Equal(t, int32(1), throttler.StartProcessingCount())
	assert.Equal(t, int32(1), throttler.EndProcessingCount())
	assert.Equal(t, msgHash, msgID)
}

func TestMultiDataInterceptor_ProcessReceivedMessageWhitelistedShouldRetNil(t *testing.T) {
	t.Parallel()

	buffData := [][]byte{[]byte("buff1"), []byte("buff2")}

	checkCalledNum := int32(0)
	processCalledNum := int32(0)
	throttler := createMockThrottler()
	msgHash := []byte("hash")
	interceptedData := &testscommon.InterceptedDataStub{
		CheckValidityCalled: func() error {
			return nil
		},
		IsForCurrentShardCalled: func() bool {
			return true
		},
		HashCalled: func() []byte {
			return msgHash
		},
	}
	arg := createMockArgMultiDataInterceptor()
	arg.DataFactory = &mock.InterceptedDataFactoryStub{
		CreateCalled: func(buff []byte) (data process.InterceptedData, e error) {
			return interceptedData, nil
		},
	}
	arg.Processor = createMockInterceptorStub(&checkCalledNum, &processCalledNum)
	arg.Throttler = throttler
	arg.WhiteListRequest = &testscommon.WhiteListHandlerStub{
		IsWhiteListedCalled: func(interceptedData process.InterceptedData) bool {
			return true
		},
	}
	mdi, _ := interceptors.NewMultiDataInterceptor(arg)

	dataField, _ := arg.Marshalizer.Marshal(&batch.Batch{Data: buffData})
	msg := &p2pmocks.P2PMessageMock{
		DataField: dataField,
	}
	msgID, err := mdi.ProcessReceivedMessage(msg, fromConnectedPeerId, &p2pmocks.MessengerStub{})

	time.Sleep(time.Second)

	assert.Nil(t, err)
	assert.Equal(t, int32(2), atomic.LoadInt32(&checkCalledNum))
	assert.Equal(t, int32(2), atomic.LoadInt32(&processCalledNum))
	assert.Equal(t, int32(1), throttler.StartProcessingCount())
	assert.Equal(t, int32(1), throttler.EndProcessingCount())
	assert.Equal(t, msgHash, msgID)
}

func TestMultiDataInterceptor_InvalidTxVersionShouldBackList(t *testing.T) {
	t.Parallel()

	processReceivedMessageMultiDataInvalidVersion(t, process.ErrInvalidTransactionVersion)
}

func TestMultiDataInterceptor_InvalidTxChainIDShouldBackList(t *testing.T) {
	t.Parallel()

	processReceivedMessageMultiDataInvalidVersion(t, process.ErrInvalidChainID)
}

func processReceivedMessageMultiDataInvalidVersion(t *testing.T, expectedErr error) {
	buffData := [][]byte{[]byte("buff1"), []byte("buff2")}
	marshalizer := &mock.MarshalizerMock{}
	checkCalledNum := int32(0)
	processCalledNum := int32(0)
	msgHash := []byte("hash")
	interceptedData := &testscommon.InterceptedDataStub{
		HashCalled: func() []byte {
			return msgHash
		},
		CheckValidityCalled: func() error {
			return expectedErr
		},
		IsForCurrentShardCalled: func() bool {
			return true
		},
	}

	isOriginatorBlackListed := false
	isFromConnectedPeerBlackListed := false
	originator := core.PeerID("originator")
	arg := createMockArgMultiDataInterceptor()
	arg.DataFactory = &mock.InterceptedDataFactoryStub{
		CreateCalled: func(buff []byte) (data process.InterceptedData, e error) {
			return interceptedData, nil
		},
	}
	arg.Processor = createMockInterceptorStub(&checkCalledNum, &processCalledNum)
	arg.AntifloodHandler = &mock.P2PAntifloodHandlerStub{
		BlacklistPeerCalled: func(peer core.PeerID, reason string, duration time.Duration) {
			switch string(peer) {
			case string(originator):
				isOriginatorBlackListed = true
			case string(fromConnectedPeerId):
				isFromConnectedPeerBlackListed = true
			}
		},
	}
	arg.WhiteListRequest = &testscommon.WhiteListHandlerStub{
		IsWhiteListedCalled: func(interceptedData process.InterceptedData) bool {
			return true
		},
	}
	arg.InterceptedDataVerifier = &mock.InterceptedDataVerifierMock{
		VerifyCalled: func(interceptedData process.InterceptedData, topic string, broadcastMethod p2p.BroadcastMethod) error {
			return interceptedData.CheckValidity()
		},
	}
	mdi, _ := interceptors.NewMultiDataInterceptor(arg)

	dataField, _ := marshalizer.Marshal(&batch.Batch{Data: buffData})
	msg := &p2pmocks.P2PMessageMock{
		DataField: dataField,
		PeerField: originator,
	}

	msgID, err := mdi.ProcessReceivedMessage(msg, fromConnectedPeerId, &p2pmocks.MessengerStub{})
	assert.Equal(t, expectedErr, err)
	assert.True(t, isFromConnectedPeerBlackListed)
	assert.True(t, isOriginatorBlackListed)
	assert.Nil(t, msgID)
}

// ------- debug

func TestMultiDataInterceptor_SetInterceptedDebugHandlerNilShouldErr(t *testing.T) {
	t.Parallel()

	arg := createMockArgMultiDataInterceptor()
	mdi, _ := interceptors.NewMultiDataInterceptor(arg)

	err := mdi.SetInterceptedDebugHandler(nil)

	assert.Equal(t, process.ErrNilDebugger, err)
}

func TestMultiDataInterceptor_SetInterceptedDebugHandlerShouldWork(t *testing.T) {
	t.Parallel()

	arg := createMockArgMultiDataInterceptor()
	mdi, _ := interceptors.NewMultiDataInterceptor(arg)

	debugger := &mock.InterceptedDebugHandlerStub{}
	err := mdi.SetInterceptedDebugHandler(debugger)

	assert.Nil(t, err)
	assert.True(t, debugger == mdi.InterceptedDebugHandler()) // pointer testing
}

func TestMultiDataInterceptor_ProcessReceivedMessageIsOriginatorNotOkButWhiteListed(t *testing.T) {
	t.Parallel()

	buffData := [][]byte{[]byte("buff1"), []byte("buff2")}

	checkCalledNum := int32(0)
	processCalledNum := int32(0)
	throttler := createMockThrottler()
	msgHash := []byte("hash")
	interceptedData := &testscommon.InterceptedDataStub{
		CheckValidityCalled: func() error {
			return nil
		},
		IsForCurrentShardCalled: func() bool {
			return true
		},
		HashCalled: func() []byte {
			return msgHash
		},
	}

	whiteListHandler := &testscommon.WhiteListHandlerStub{
		IsWhiteListedCalled: func(interceptedData process.InterceptedData) bool {
			return true
		},
	}
	errOriginator := process.ErrOnlyValidatorsCanUseThisTopic
	arg := createMockArgMultiDataInterceptor()
	arg.DataFactory = &mock.InterceptedDataFactoryStub{
		CreateCalled: func(buff []byte) (data process.InterceptedData, e error) {
			return interceptedData, nil
		},
	}
	arg.Processor = createMockInterceptorStub(&checkCalledNum, &processCalledNum)
	arg.Throttler = throttler
	arg.AntifloodHandler = &mock.P2PAntifloodHandlerStub{
		IsOriginatorEligibleForTopicCalled: func(pid core.PeerID, topic string) error {
			return errOriginator
		},
	}
	arg.WhiteListRequest = whiteListHandler
	mdi, _ := interceptors.NewMultiDataInterceptor(arg)

	dataField, _ := arg.Marshalizer.Marshal(&batch.Batch{Data: buffData})
	msg := &p2pmocks.P2PMessageMock{
		DataField: dataField,
	}
	msgID, err := mdi.ProcessReceivedMessage(msg, fromConnectedPeerId, &p2pmocks.MessengerStub{})

	time.Sleep(time.Second)

	assert.Nil(t, err)
	assert.Equal(t, int32(2), atomic.LoadInt32(&checkCalledNum))
	assert.Equal(t, int32(2), atomic.LoadInt32(&processCalledNum))
	assert.Equal(t, int32(1), throttler.StartProcessingCount())
	assert.Equal(t, int32(1), throttler.EndProcessingCount())
	assert.Equal(t, msgHash, msgID)

	whiteListHandler.IsWhiteListedCalled = func(interceptedData process.InterceptedData) bool {
		return false
	}
	msgID, err = mdi.ProcessReceivedMessage(msg, fromConnectedPeerId, &p2pmocks.MessengerStub{})
	time.Sleep(time.Second)

	assert.Equal(t, err, errOriginator)
	assert.Equal(t, int32(2), atomic.LoadInt32(&checkCalledNum))
	assert.Equal(t, int32(2), atomic.LoadInt32(&processCalledNum))
	assert.Equal(t, int32(2), throttler.StartProcessingCount())
	assert.Equal(t, int32(2), throttler.EndProcessingCount())
	assert.Nil(t, msgID)
}

func TestMultiDataInterceptor_DirectTrieResponseFromUnclassifiedPeer(t *testing.T) {
	tests := []struct {
		name          string
		data          []string
		method        p2p.BroadcastMethod
		allowPartial  bool
		originatorErr error
		wantSaved     []string
		wantError     error
	}{
		{
			name:          "requested node after prefetched node",
			data:          []string{"child", "root"},
			method:        p2p.Direct,
			allowPartial:  true,
			originatorErr: process.ErrOnlyValidatorsCanUseThisTopic,
			wantSaved:     []string{"root"},
		},
		{
			name:          "requested node before prefetched node",
			data:          []string{"root", "child"},
			method:        p2p.Direct,
			allowPartial:  true,
			originatorErr: process.ErrOnlyValidatorsCanUseThisTopic,
			wantSaved:     []string{"root"},
		},
		{
			name:          "no requested node",
			data:          []string{"child"},
			method:        p2p.Direct,
			allowPartial:  true,
			originatorErr: process.ErrOnlyValidatorsCanUseThisTopic,
			wantError:     p2p.ErrMessageShouldBeIgnored,
		},
		{
			name:          "broadcast remains restricted",
			data:          []string{"child", "root"},
			method:        p2p.Broadcast,
			allowPartial:  true,
			originatorErr: process.ErrOnlyValidatorsCanUseThisTopic,
			wantError:     process.ErrOnlyValidatorsCanUseThisTopic,
		},
		{
			name:          "other multi-data interceptors remain restricted",
			data:          []string{"child", "root"},
			method:        p2p.Direct,
			originatorErr: process.ErrOnlyValidatorsCanUseThisTopic,
			wantError:     process.ErrOnlyValidatorsCanUseThisTopic,
		},
		{
			name:         "eligible peer retains prefetch",
			data:         []string{"child", "root"},
			method:       p2p.Direct,
			allowPartial: true,
			wantSaved:    []string{"child", "root"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			arg := createMockArgMultiDataInterceptor()
			throttler := createMockThrottler()
			arg.Throttler = throttler
			arg.SkipUnrequestedDirectTrieNodes = tt.allowPartial
			arg.AntifloodHandler = &mock.P2PAntifloodHandlerStub{
				IsOriginatorEligibleForTopicCalled: func(_ core.PeerID, _ string) error {
					return tt.originatorErr
				},
			}
			arg.DataFactory = &mock.InterceptedDataFactoryStub{
				CreateCalled: func(buff []byte) (process.InterceptedData, error) {
					hash := bytes.Clone(buff)
					return &testscommon.InterceptedDataStub{
						HashCalled:              func() []byte { return hash },
						IsForCurrentShardCalled: func() bool { return true },
					}, nil
				},
			}
			arg.WhiteListRequest = &testscommon.WhiteListHandlerStub{
				IsWhiteListedCalled: func(data process.InterceptedData) bool {
					return bytes.Equal(data.Hash(), []byte("root"))
				},
			}
			var mut sync.Mutex
			saved := make([]string, 0)
			arg.Processor = &mock.InterceptorProcessorStub{
				ValidateCalled: func(_ process.InterceptedData) error { return nil },
				SaveCalled: func(data process.InterceptedData) (bool, error) {
					mut.Lock()
					saved = append(saved, string(data.Hash()))
					mut.Unlock()
					return true, nil
				},
			}
			mdi, err := interceptors.NewMultiDataInterceptor(arg)
			require.NoError(t, err)

			data := make([][]byte, len(tt.data))
			for i, item := range tt.data {
				data[i] = []byte(item)
			}
			buff, err := arg.Marshalizer.Marshal(&batch.Batch{Data: data})
			require.NoError(t, err)
			msg := &p2pmocks.P2PMessageMock{DataField: buff, BroadcastMethodField: tt.method}
			_, err = mdi.ProcessReceivedMessage(msg, fromConnectedPeerId, &p2pmocks.MessengerStub{})
			require.ErrorIs(t, err, tt.wantError)

			if len(tt.wantSaved) > 0 {
				require.Eventually(t, func() bool {
					return throttler.EndProcessingCount() == 1
				}, time.Second, time.Millisecond)
			}
			mut.Lock()
			assert.ElementsMatch(t, tt.wantSaved, saved)
			mut.Unlock()
		})
	}
}

func TestMultiDataInterceptor_RegisterHandler(t *testing.T) {
	t.Parallel()

	arg := createMockArgMultiDataInterceptor()
	wasCalled := false
	arg.Processor = &mock.InterceptorProcessorStub{
		RegisterHandlerCalled: func(handler func(topic string, hash []byte, data interface{})) {
			wasCalled = true
		},
	}

	mdi, _ := interceptors.NewMultiDataInterceptor(arg)
	mdi.RegisterHandler(nil)

	assert.True(t, wasCalled)
}

func TestMultiDataInterceptor_SetChunkProcessor(t *testing.T) {
	t.Parallel()

	arg := createMockArgMultiDataInterceptor()
	mdi, _ := interceptors.NewMultiDataInterceptor(arg)
	err := mdi.SetChunkProcessor(nil)
	assert.Equal(t, process.ErrNilChunksProcessor, err)

	cps := &mock.ChunkProcessorStub{}
	err = mdi.SetChunkProcessor(cps)
	assert.Nil(t, err)
	assert.Equal(t, cps, mdi.ChunksProcessor())
}

func TestMultiDataInterceptor_Close(t *testing.T) {
	t.Parallel()

	closeCalled := false
	arg := createMockArgMultiDataInterceptor()
	mdi, _ := interceptors.NewMultiDataInterceptor(arg)
	cps := &mock.ChunkProcessorStub{
		CloseCalled: func() error {
			closeCalled = true
			return nil
		},
	}
	_ = mdi.SetChunkProcessor(cps)

	err := mdi.Close()

	assert.Nil(t, err)
	assert.True(t, closeCalled)
}
