package storagerequesters

import (
	"encoding/binary"
	"fmt"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data/endProcess"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/dataRetriever"
	"github.com/multiversx/mx-chain-go/dataRetriever/mock"
	"github.com/multiversx/mx-chain-go/testscommon/genericMocks"
	"github.com/multiversx/mx-chain-go/testscommon/p2pmocks"
	storageStubs "github.com/multiversx/mx-chain-go/testscommon/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func createMockHeaderRequesterArg() ArgHeaderRequester {
	return ArgHeaderRequester{
		Messenger:         &mock.MessageHandlerStub{},
		ResponseTopicName: "",
		NonceConverter: &mock.Uint64ByteSliceConverterMock{
			ToByteSliceCalled: func(u uint64) []byte {
				return make([]byte, 0)
			},
			ToUint64Called: func(bytes []byte) (uint64, error) {
				return 0, nil
			},
		},
		HdrStorage:               genericMocks.NewStorerMock(),
		HeadersNoncesStorage:     genericMocks.NewStorerMock(),
		ManualEpochStartNotifier: &mock.ManualEpochStartNotifierStub{},
		ChanGracefullyClose:      make(chan endProcess.ArgEndProcess),
	}
}

func TestNewHeaderRequester_NilMessengerShouldErr(t *testing.T) {
	t.Parallel()

	arg := createMockHeaderRequesterArg()
	arg.Messenger = nil
	hdReq, err := NewHeaderRequester(arg)

	assert.True(t, check.IfNil(hdReq))
	assert.Equal(t, dataRetriever.ErrNilMessenger, err)
}

func TestNewHeaderRequester_NilHeaderStorageShouldErr(t *testing.T) {
	t.Parallel()

	arg := createMockHeaderRequesterArg()
	arg.HdrStorage = nil
	hdReq, err := NewHeaderRequester(arg)

	assert.True(t, check.IfNil(hdReq))
	assert.Equal(t, dataRetriever.ErrNilHeadersStorage, err)
}

func TestNewHeaderRequester_NilHeaderNonceStorageShouldErr(t *testing.T) {
	t.Parallel()

	arg := createMockHeaderRequesterArg()
	arg.HeadersNoncesStorage = nil
	hdReq, err := NewHeaderRequester(arg)

	assert.True(t, check.IfNil(hdReq))
	assert.Equal(t, dataRetriever.ErrNilHeadersNoncesStorage, err)
}

func TestNewHeaderRequester_NilNonceConverterShouldErr(t *testing.T) {
	t.Parallel()

	arg := createMockHeaderRequesterArg()
	arg.NonceConverter = nil
	hdReq, err := NewHeaderRequester(arg)

	assert.True(t, check.IfNil(hdReq))
	assert.Equal(t, dataRetriever.ErrNilUint64ByteSliceConverter, err)
}

func TestNewHeaderRequester_NilManualEpochStartNotifierShouldErr(t *testing.T) {
	t.Parallel()

	arg := createMockHeaderRequesterArg()
	arg.ManualEpochStartNotifier = nil
	hdReq, err := NewHeaderRequester(arg)

	assert.True(t, check.IfNil(hdReq))
	assert.Equal(t, dataRetriever.ErrNilManualEpochStartNotifier, err)
}

func TestNewHeaderRequester_NilChanShouldErr(t *testing.T) {
	t.Parallel()

	arg := createMockHeaderRequesterArg()
	arg.ChanGracefullyClose = nil
	hdReq, err := NewHeaderRequester(arg)

	assert.True(t, check.IfNil(hdReq))
	assert.Equal(t, dataRetriever.ErrNilGracefullyCloseChannel, err)
}

func TestNewHeaderRequester_ShouldWork(t *testing.T) {
	t.Parallel()

	arg := createMockHeaderRequesterArg()
	hdReq, err := NewHeaderRequester(arg)

	assert.False(t, check.IfNil(hdReq))
	assert.Nil(t, err)
}

func TestHeaderRequester_SetEpochHandlerNilHandlerShouldErr(t *testing.T) {
	t.Parallel()

	arg := createMockHeaderRequesterArg()
	hdReq, _ := NewHeaderRequester(arg)

	err := hdReq.SetEpochHandler(nil)

	assert.Equal(t, dataRetriever.ErrNilEpochHandler, err)
}

func TestHeaderRequester_SetEpochHandlerShouldWork(t *testing.T) {
	t.Parallel()

	arg := createMockHeaderRequesterArg()
	hdReq, _ := NewHeaderRequester(arg)

	handler := &mock.EpochHandlerStub{}
	err := hdReq.SetEpochHandler(handler)

	assert.Nil(t, err)
	assert.True(t, handler == hdReq.epochHandler) // pointer testing
}

func TestHeaderRequester_RequestDataFromHashNotFoundNotBufferedChannelShouldErr(t *testing.T) {
	t.Parallel()

	newEpochCalled := false
	sendCalled := false
	arg := createMockHeaderRequesterArg()
	arg.HdrStorage = &storageStubs.StorerStub{
		SearchFirstCalled: func(key []byte) ([]byte, error) {
			return nil, expectedErr
		},
	}
	arg.ManualEpochStartNotifier = &mock.ManualEpochStartNotifierStub{
		NewEpochCalled: func(epoch uint32) {
			newEpochCalled = true
		},
	}
	arg.Messenger = &p2pmocks.MessengerStub{
		SendToConnectedPeerCalled: func(topic string, buff []byte, peerID core.PeerID) error {
			sendCalled = true

			return nil
		},
	}
	hdReq, _ := NewHeaderRequester(arg)

	err := hdReq.RequestDataFromHash([]byte("hash"), 0)

	assert.Equal(t, expectedErr, err)
	assert.True(t, newEpochCalled)
	assert.False(t, sendCalled)
}

func TestHeaderRequester_RequestDataFromHashNotFoundShouldErr(t *testing.T) {
	t.Parallel()

	newEpochCalled := false
	sendCalled := false
	arg := createMockHeaderRequesterArg()
	arg.HdrStorage = &storageStubs.StorerStub{
		SearchFirstCalled: func(key []byte) ([]byte, error) {
			return nil, expectedErr
		},
	}
	arg.ManualEpochStartNotifier = &mock.ManualEpochStartNotifierStub{
		NewEpochCalled: func(epoch uint32) {
			newEpochCalled = true
		},
	}
	arg.Messenger = &p2pmocks.MessengerStub{
		SendToConnectedPeerCalled: func(topic string, buff []byte, peerID core.PeerID) error {
			sendCalled = true

			return nil
		},
	}
	arg.ChanGracefullyClose = make(chan endProcess.ArgEndProcess, 1)
	hdReq, _ := NewHeaderRequester(arg)

	err := hdReq.RequestDataFromHash([]byte("hash"), 0)

	assert.Equal(t, expectedErr, err)
	assert.True(t, newEpochCalled)
	assert.False(t, sendCalled)

	time.Sleep(time.Second)

	select {
	case argClose := <-arg.ChanGracefullyClose:
		assert.Equal(t, common.ImportComplete, argClose.Reason)
	default:
		assert.Fail(t, "did not wrote on end chan")
	}
}

func TestHeaderRequester_RequestDataFromHashShouldWork(t *testing.T) {
	t.Parallel()

	newEpochCalled := false
	sendCalled := false
	arg := createMockHeaderRequesterArg()
	arg.HdrStorage = &storageStubs.StorerStub{
		SearchFirstCalled: func(key []byte) ([]byte, error) {
			return make([]byte, 0), nil
		},
	}
	arg.ManualEpochStartNotifier = &mock.ManualEpochStartNotifierStub{
		NewEpochCalled: func(epoch uint32) {
			newEpochCalled = true
		},
	}
	arg.Messenger = &p2pmocks.MessengerStub{
		SendToConnectedPeerCalled: func(topic string, buff []byte, peerID core.PeerID) error {
			sendCalled = true

			return nil
		},
	}
	hdReq, _ := NewHeaderRequester(arg)

	err := hdReq.RequestDataFromHash([]byte("hash"), 0)

	assert.Nil(t, err)
	assert.True(t, newEpochCalled)
	assert.True(t, sendCalled)
}

func TestHeaderRequester_RequestDataFromNonce_ZeroNonceShouldDoNothing(t *testing.T) {
	t.Parallel()

	searchCaled := false
	arg := createMockHeaderRequesterArg()
	arg.HdrStorage = &storageStubs.StorerStub{
		SearchFirstCalled: func(key []byte) ([]byte, error) {
			return make([]byte, 0), nil
		},
	}
	arg.HeadersNoncesStorage = &storageStubs.StorerStub{
		SearchFirstCalled: func(key []byte) ([]byte, error) {
			searchCaled = true
			return nil, nil
		},
	}

	hdReq, _ := NewHeaderRequester(arg)

	err := hdReq.RequestDataFromNonce(0, 0)
	assert.Nil(t, err)
	assert.False(t, searchCaled)

}

func TestHeaderRequester_RequestDataFromNonceNotFoundShouldErr(t *testing.T) {
	t.Parallel()

	newEpochCalled := false
	sendCalled := false
	arg := createMockHeaderRequesterArg()
	arg.HdrStorage = &storageStubs.StorerStub{
		SearchFirstCalled: func(key []byte) ([]byte, error) {
			return make([]byte, 0), nil
		},
	}
	arg.HeadersNoncesStorage = &storageStubs.StorerStub{
		SearchFirstCalled: func(key []byte) ([]byte, error) {
			return nil, expectedErr
		},
	}
	arg.ManualEpochStartNotifier = &mock.ManualEpochStartNotifierStub{
		NewEpochCalled: func(epoch uint32) {
			newEpochCalled = true
		},
	}
	arg.Messenger = &p2pmocks.MessengerStub{
		SendToConnectedPeerCalled: func(topic string, buff []byte, peerID core.PeerID) error {
			sendCalled = true

			return nil
		},
	}
	hdReq, _ := NewHeaderRequester(arg)

	err := hdReq.RequestDataFromNonce(1, 0)

	assert.Equal(t, expectedErr, err)
	assert.False(t, newEpochCalled)
	assert.False(t, sendCalled)
	assert.NotNil(t, hdReq.nonceMissTimer)
	assert.False(t, hdReq.signaled)
}

// nonceIndexTestEnv wires a header requester whose nonce->hash index answers every nonce except the missing ones
type nonceIndexTestEnv struct {
	requester *headerRequester
	chanClose chan endProcess.ArgEndProcess
}

func createNonceIndexTestEnv(t *testing.T, delay time.Duration, missingNonces ...uint64) *nonceIndexTestEnv {
	missing := make(map[uint64]struct{}, len(missingNonces))
	for _, nonce := range missingNonces {
		missing[nonce] = struct{}{}
	}

	arg := createMockHeaderRequesterArg()
	arg.ResponseTopicName = "headers-topic"
	arg.DelayBeforeGracefulClose = delay
	arg.ChanGracefullyClose = make(chan endProcess.ArgEndProcess, 1)
	arg.NonceConverter = &mock.Uint64ByteSliceConverterMock{
		ToByteSliceCalled: func(u uint64) []byte {
			buff := make([]byte, 8)
			binary.BigEndian.PutUint64(buff, u)
			return buff
		},
		ToUint64Called: func(buff []byte) (uint64, error) {
			return binary.BigEndian.Uint64(buff), nil
		},
	}
	arg.HeadersNoncesStorage = &storageStubs.StorerStub{
		SearchFirstCalled: func(key []byte) ([]byte, error) {
			nonce := binary.BigEndian.Uint64(key)
			if _, isMissing := missing[nonce]; isMissing {
				return nil, expectedErr
			}
			return []byte(fmt.Sprintf("hash-%d", nonce)), nil
		},
	}
	arg.HdrStorage = &storageStubs.StorerStub{
		SearchFirstCalled: func(key []byte) ([]byte, error) {
			return []byte("header"), nil
		},
	}
	arg.Messenger = &p2pmocks.MessengerStub{
		SendToConnectedPeerCalled: func(topic string, buff []byte, peerID core.PeerID) error {
			return nil
		},
	}

	hdReq, err := NewHeaderRequester(arg)
	require.Nil(t, err)
	t.Cleanup(func() {
		hdReq.mutNonceMiss.Lock()
		defer hdReq.mutNonceMiss.Unlock()
		if hdReq.nonceMissTimer != nil {
			hdReq.nonceMissTimer.Stop()
			hdReq.nonceMissTimer = nil
		}
	})

	return &nonceIndexTestEnv{
		requester: hdReq,
		chanClose: arg.ChanGracefullyClose,
	}
}

func (env *nonceIndexTestEnv) expectNoSignalFor(t *testing.T, duration time.Duration) {
	select {
	case argClose := <-env.chanClose:
		assert.Fail(t, "unexpected import completion signal", "description: %s", argClose.Description)
	case <-time.After(duration):
	}
}

func (env *nonceIndexTestEnv) expectSignalWithin(t *testing.T, duration time.Duration) endProcess.ArgEndProcess {
	select {
	case argClose := <-env.chanClose:
		return argClose
	case <-time.After(duration):
		require.Fail(t, "import completion signal did not arrive in time")
	}

	return endProcess.ArgEndProcess{}
}

func TestHeaderRequester_NonceIndexMiss_NoHigherNonceSignalsOnce(t *testing.T) {
	t.Parallel()

	delay := 200 * time.Millisecond
	env := createNonceIndexTestEnv(t, delay, 5)

	assert.Equal(t, expectedErr, env.requester.RequestDataFromNonce(5, 0))
	assert.Equal(t, expectedErr, env.requester.RequestDataFromNonce(5, 0))

	env.expectNoSignalFor(t, delay/2)
	argClose := env.expectSignalWithin(t, 2*delay)
	assert.Equal(t, common.ImportComplete, argClose.Reason)
	assert.Contains(t, argClose.Description, "nonce 5")
	assert.Contains(t, argClose.Description, "headers-topic")

	// repeated misses after the signal do not restart the timer
	assert.Equal(t, expectedErr, env.requester.RequestDataFromNonce(5, 0))
	env.expectNoSignalFor(t, 2*delay)
	assert.False(t, env.requester.signaled)
}

func TestHeaderRequester_NonceIndexMiss_RepeatedMissesDoNotRestartTimer(t *testing.T) {
	t.Parallel()

	delay := 300 * time.Millisecond
	env := createNonceIndexTestEnv(t, delay, 5)

	assert.Equal(t, expectedErr, env.requester.RequestDataFromNonce(5, 0))
	for i := 0; i < 4; i++ {
		time.Sleep(delay / 5)
		assert.Equal(t, expectedErr, env.requester.RequestDataFromNonce(5, 0))
	}

	// the timer was armed by the first miss, so the signal arrives one delay after it
	env.expectSignalWithin(t, delay/2)
}

func TestHeaderRequester_NonceIndexMiss_BelowPreviouslyFoundNonceDoesNotArmTimer(t *testing.T) {
	t.Parallel()

	env := createNonceIndexTestEnv(t, time.Hour, 5)

	require.NoError(t, env.requester.RequestDataFromNonce(6, 0))
	require.NoError(t, env.requester.RequestDataFromNonce(4, 0))
	require.ErrorIs(t, env.requester.RequestDataFromNonce(5, 0), expectedErr)
	require.Nil(t, env.requester.nonceMissTimer)
}

func TestHeaderRequester_NonceIndexMiss_HigherNonceCancelsAndNextMissRearms(t *testing.T) {
	t.Parallel()

	delay := 200 * time.Millisecond
	env := createNonceIndexTestEnv(t, delay, 5, 8)

	assert.Equal(t, expectedErr, env.requester.RequestDataFromNonce(5, 0))
	time.Sleep(delay / 2)
	assert.Nil(t, env.requester.RequestDataFromNonce(6, 0))
	assert.Nil(t, env.requester.nonceMissTimer)

	// Retrying the known gap must not start another timer.
	assert.Equal(t, expectedErr, env.requester.RequestDataFromNonce(5, 0))
	assert.Nil(t, env.requester.nonceMissTimer)
	env.expectNoSignalFor(t, 2*delay)

	// A miss beyond the highest hit can still end the import.
	assert.Equal(t, expectedErr, env.requester.RequestDataFromNonce(8, 0))
	assert.Nil(t, env.requester.RequestDataFromNonce(7, 0))
	argClose := env.expectSignalWithin(t, 2*delay)
	assert.Equal(t, common.ImportComplete, argClose.Reason)
	assert.Contains(t, argClose.Description, "nonce 8")
}

func TestHeaderRequester_NonceIndexMiss_CancelledCallbackDoesNotSignal(t *testing.T) {
	t.Parallel()

	env := createNonceIndexTestEnv(t, time.Hour, 5, 8)
	require.ErrorIs(t, env.requester.RequestDataFromNonce(5, 0), expectedErr)
	require.NoError(t, env.requester.RequestDataFromNonce(6, 0))
	require.ErrorIs(t, env.requester.RequestDataFromNonce(8, 0), expectedErr)
	require.NotNil(t, env.requester.nonceMissTimer)

	// Simulate a callback which had already started when the first timer was stopped.
	env.requester.signalImportCompleteOnNonceMiss(5)
	require.Empty(t, env.chanClose)
}

func TestHeaderRequester_NonceIndexMiss_LowerNonceDoesNotCancel(t *testing.T) {
	t.Parallel()

	delay := 200 * time.Millisecond
	env := createNonceIndexTestEnv(t, delay, 10)

	assert.Equal(t, expectedErr, env.requester.RequestDataFromNonce(10, 0))
	for _, nonce := range []uint64{7, 8, 9} {
		time.Sleep(delay / 5)
		assert.Nil(t, env.requester.RequestDataFromNonce(nonce, 0))
	}
	assert.NotNil(t, env.requester.nonceMissTimer)

	env.expectSignalWithin(t, 2*delay)
}

func TestHeaderRequester_NonceIndexMiss_ConcurrentHitsAndMisses(t *testing.T) {
	t.Parallel()

	env := createNonceIndexTestEnv(t, time.Hour, 100)

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(2)
		go func(n uint64) {
			defer wg.Done()
			_ = env.requester.RequestDataFromNonce(100, 0)
		}(uint64(i))
		go func(n uint64) {
			defer wg.Done()
			_ = env.requester.RequestDataFromNonce(101+n, 0)
		}(uint64(i))
	}
	wg.Wait()

	// A higher successful lookup rules out completion at the gap regardless of request order.
	assert.Nil(t, env.requester.nonceMissTimer)
	assert.Equal(t, expectedErr, env.requester.RequestDataFromNonce(100, 0))
	assert.Nil(t, env.requester.nonceMissTimer)
	env.expectNoSignalFor(t, 50*time.Millisecond)
}

func TestHeaderRequester_HashMissArmsBaseLatchIndependentlyOfNonceTimer(t *testing.T) {
	t.Parallel()

	delay := 200 * time.Millisecond
	env := createNonceIndexTestEnv(t, delay, 5)
	headerMissing := false
	env.requester.hdrStorage = &storageStubs.StorerStub{
		SearchFirstCalled: func(key []byte) ([]byte, error) {
			if headerMissing {
				return nil, expectedErr
			}
			return []byte("header"), nil
		},
	}

	// the nonce timer gets cancelled by a higher nonce...
	assert.Equal(t, expectedErr, env.requester.RequestDataFromNonce(5, 0))
	assert.Nil(t, env.requester.RequestDataFromNonce(6, 0))
	assert.Nil(t, env.requester.nonceMissTimer)
	assert.False(t, env.requester.signaled)

	// ...but a by-hash miss still arms the base timer unconditionally
	headerMissing = true
	assert.Equal(t, expectedErr, env.requester.RequestDataFromNonce(7, 0))
	assert.True(t, env.requester.signaled)

	argClose := env.expectSignalWithin(t, 2*delay)
	assert.Equal(t, common.ImportComplete, argClose.Reason)
	assert.NotContains(t, argClose.Description, "no header found for nonce")
}

func TestHeaderRequester_HashAndEpochLookupsDoNotTouchNonceTimer(t *testing.T) {
	t.Parallel()

	env := createNonceIndexTestEnv(t, time.Hour, 5)

	assert.Equal(t, expectedErr, env.requester.RequestDataFromNonce(5, 0))
	assert.Nil(t, env.requester.RequestDataFromHash([]byte("hash"), 0))
	assert.Nil(t, env.requester.RequestDataFromEpoch([]byte(core.EpochStartIdentifier(7))))
	assert.NotNil(t, env.requester.nonceMissTimer)
	assert.False(t, env.requester.signaled)
}

func TestHeaderRequester_RequestDataFromNonceShouldWork(t *testing.T) {
	t.Parallel()

	epochsCalled := make(map[uint32]struct{})
	sendCalled := false
	arg := createMockHeaderRequesterArg()
	arg.HdrStorage = &storageStubs.StorerStub{
		SearchFirstCalled: func(key []byte) ([]byte, error) {
			return make([]byte, 0), nil
		},
	}
	arg.HeadersNoncesStorage = &storageStubs.StorerStub{
		SearchFirstCalled: func(key []byte) ([]byte, error) {
			return make([]byte, 0), nil
		},
	}
	arg.ManualEpochStartNotifier = &mock.ManualEpochStartNotifierStub{
		NewEpochCalled: func(epoch uint32) {
			epochsCalled[epoch] = struct{}{}
		},
	}
	arg.Messenger = &p2pmocks.MessengerStub{
		SendToConnectedPeerCalled: func(topic string, buff []byte, peerID core.PeerID) error {
			sendCalled = true

			return nil
		},
	}
	hdReq, _ := NewHeaderRequester(arg)

	err := hdReq.RequestDataFromNonce(1, 0)

	assert.Nil(t, err)
	assert.Equal(t, 2, len(epochsCalled))
	_, found := epochsCalled[1]
	assert.True(t, found)
	_, found = epochsCalled[2]
	assert.True(t, found)
	assert.True(t, sendCalled)
}

func TestHeaderRequester_RequestDataFromEpoch(t *testing.T) {
	t.Parallel()

	t.Run("unknown epoch should error", func(t *testing.T) {
		t.Parallel()

		epochIdentifier := []byte("unknown epoch")
		arg := createMockHeaderRequesterArg()
		arg.HdrStorage = &storageStubs.StorerStub{
			SearchFirstCalled: func(key []byte) ([]byte, error) {
				assert.Fail(t, "should not have been called")
				return make([]byte, 0), nil
			},
		}
		hdReq, _ := NewHeaderRequester(arg)

		err := hdReq.RequestDataFromEpoch(epochIdentifier)
		assert.Equal(t, core.ErrInvalidIdentifierForEpochStartBlockRequest, err)
	})
	t.Run("identifier not found should error without signaling import completion", func(t *testing.T) {
		t.Parallel()

		epochIdentifier := []byte(core.EpochStartIdentifier(100))
		arg := createMockHeaderRequesterArg()
		arg.HdrStorage = &storageStubs.StorerStub{
			SearchFirstCalled: func(key []byte) ([]byte, error) {
				return make([]byte, 0), expectedErr
			},
		}
		arg.Messenger = &p2pmocks.MessengerStub{
			SendToConnectedPeerCalled: func(topic string, buff []byte, peerID core.PeerID) error {
				assert.Fail(t, "should not have been called")
				return nil
			},
		}
		hdReq, _ := NewHeaderRequester(arg)

		err := hdReq.RequestDataFromEpoch(epochIdentifier)
		assert.Equal(t, expectedErr, err)
		assert.False(t, hdReq.signaled)
	})
	t.Run("should work", func(t *testing.T) {
		t.Parallel()

		sendCalled := false
		epochIdentifier := []byte(core.EpochStartIdentifier(math.MaxUint32))
		arg := createMockHeaderRequesterArg()
		arg.HdrStorage = &storageStubs.StorerStub{
			SearchFirstCalled: func(key []byte) ([]byte, error) {
				assert.Equal(t, epochIdentifier, key)
				return make([]byte, 0), nil
			},
		}
		arg.Messenger = &p2pmocks.MessengerStub{
			SendToConnectedPeerCalled: func(topic string, buff []byte, peerID core.PeerID) error {
				sendCalled = true

				return nil
			},
		}
		hdReq, _ := NewHeaderRequester(arg)

		err := hdReq.RequestDataFromEpoch(epochIdentifier)

		assert.Nil(t, err)
		assert.True(t, sendCalled)
	})
}

func TestHeaderRequester_Close(t *testing.T) {
	t.Parallel()

	arg := createMockHeaderRequesterArg()
	closeCalled := 0
	arg.HdrStorage = &storageStubs.StorerStub{
		CloseCalled: func() error {
			closeCalled++
			return nil
		},
	}
	arg.HeadersNoncesStorage = &storageStubs.StorerStub{
		CloseCalled: func() error {
			closeCalled++
			return nil
		},
	}
	hdReq, _ := NewHeaderRequester(arg)

	assert.Nil(t, hdReq.Close())
	assert.Equal(t, 2, closeCalled)
}
