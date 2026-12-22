package groups

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	apiErrors "github.com/multiversx/mx-chain-go/api/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type blockingComputation struct {
	numCalls atomic.Int32
	started  chan struct{}
	release  chan struct{}
	response []byte
	err      error
}

func newBlockingComputation(response []byte, err error) *blockingComputation {
	return &blockingComputation{
		started:  make(chan struct{}, 100),
		release:  make(chan struct{}),
		response: response,
		err:      err,
	}
}

func (bc *blockingComputation) compute() ([]byte, error) {
	bc.numCalls.Add(1)
	bc.started <- struct{}{}
	<-bc.release

	return bc.response, bc.err
}

func instant(numCalls *atomic.Int32, response []byte) func() ([]byte, error) {
	return func() ([]byte, error) {
		numCalls.Add(1)
		return response, nil
	}
}

type getResult struct {
	response []byte
	err      error
}

func getAsync(sharer *txPoolResponseSharer, ctx context.Context, key string, compute func() ([]byte, error)) chan getResult {
	chResult := make(chan getResult, 1)
	go func() {
		response, err := sharer.get(ctx, key, compute)
		chResult <- getResult{response: response, err: err}
	}()

	return chResult
}

func requireStillWaiting(t *testing.T, chResult chan getResult) {
	select {
	case result := <-chResult:
		require.Fail(t, "get returned while it should still wait", "%v", result)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestTxPoolResponseSharer_ConcurrentRequestsForTheSameKeyShareOneComputation(t *testing.T) {
	t.Parallel()

	sharer := newTxPoolResponseSharer(5 * time.Second)
	computation := newBlockingComputation([]byte("pool"), nil)

	first := getAsync(sharer, context.Background(), "fields", computation.compute)
	AwaitValue(t, computation.started)
	waiters := make([]chan getResult, 0, 10)
	for i := 0; i < 10; i++ {
		waiters = append(waiters, getAsync(sharer, context.Background(), "fields", computation.compute))
	}
	for _, waiter := range waiters {
		requireStillWaiting(t, waiter)
	}

	close(computation.release)
	for _, chResult := range append(waiters, first) {
		result := AwaitValue(t, chResult)
		require.NoError(t, result.err)
		require.Equal(t, []byte("pool"), result.response)
	}
	require.Equal(t, int32(1), computation.numCalls.Load())
}

func TestTxPoolResponseSharer_ADifferentKeyWaitsForTheComputationInFlight(t *testing.T) {
	t.Parallel()

	sharer := newTxPoolResponseSharer(5 * time.Second)
	computationA := newBlockingComputation([]byte("a"), nil)
	computationB := newBlockingComputation([]byte("b"), nil)
	close(computationB.release)

	chA := getAsync(sharer, context.Background(), "a", computationA.compute)
	AwaitValue(t, computationA.started)
	chB := getAsync(sharer, context.Background(), "b", computationB.compute)
	requireStillWaiting(t, chB)
	require.Equal(t, int32(0), computationB.numCalls.Load())

	close(computationA.release)
	require.Equal(t, []byte("a"), AwaitValue(t, chA).response)
	resultB := AwaitValue(t, chB)
	require.NoError(t, resultB.err)
	require.Equal(t, []byte("b"), resultB.response)
	require.Equal(t, int32(1), computationB.numCalls.Load())
}

func TestTxPoolResponseSharer_WaiterGivesUpAfterMaxWait(t *testing.T) {
	t.Parallel()

	maxWait := 100 * time.Millisecond
	sharer := newTxPoolResponseSharer(maxWait)
	computation := newBlockingComputation([]byte("pool"), nil)
	defer close(computation.release)

	_ = getAsync(sharer, context.Background(), "fields", computation.compute)
	AwaitValue(t, computation.started)
	start := time.Now()
	sameKey := getAsync(sharer, context.Background(), "fields", computation.compute)
	otherKey := getAsync(sharer, context.Background(), "other", computation.compute)

	for _, chResult := range []chan getResult{sameKey, otherKey} {
		result := AwaitValue(t, chResult)
		require.Equal(t, apiErrors.ErrTooManyRequests, result.err)
		require.Nil(t, result.response)
	}
	require.GreaterOrEqual(t, time.Since(start), maxWait)
	require.Equal(t, int32(1), computation.numCalls.Load())
}

func TestTxPoolResponseSharer_WaiterGivesUpWhenTheClientIsGone(t *testing.T) {
	t.Parallel()

	sharer := newTxPoolResponseSharer(time.Minute)
	computation := newBlockingComputation([]byte("pool"), nil)
	defer close(computation.release)

	_ = getAsync(sharer, context.Background(), "fields", computation.compute)
	AwaitValue(t, computation.started)
	ctx, cancel := context.WithCancel(context.Background())
	waiter := getAsync(sharer, ctx, "fields", computation.compute)
	requireStillWaiting(t, waiter)

	cancel()
	require.Equal(t, apiErrors.ErrTooManyRequests, AwaitValue(t, waiter).err)
}

func TestTxPoolResponseSharer_ErrorsAreShared(t *testing.T) {
	t.Parallel()

	expectedErr := errors.New("expected error")
	sharer := newTxPoolResponseSharer(5 * time.Second)
	computation := newBlockingComputation(nil, expectedErr)

	first := getAsync(sharer, context.Background(), "fields", computation.compute)
	AwaitValue(t, computation.started)
	waiter := getAsync(sharer, context.Background(), "fields", computation.compute)
	requireStillWaiting(t, waiter)
	close(computation.release)

	require.Equal(t, expectedErr, AwaitValue(t, first).err)
	require.Equal(t, expectedErr, AwaitValue(t, waiter).err)

	numCalls := &atomic.Int32{}
	result := AwaitValue(t, getAsync(sharer, context.Background(), "fields", instant(numCalls, []byte("pool"))))
	require.NoError(t, result.err)
	require.Equal(t, []byte("pool"), result.response)
	require.Equal(t, int32(1), numCalls.Load())
}

func TestTxPoolResponseSharer_APanickingComputationReleasesTheWaiters(t *testing.T) {
	t.Parallel()

	sharer := newTxPoolResponseSharer(5 * time.Second)
	started := make(chan struct{})
	release := make(chan struct{})
	panicked := make(chan interface{}, 1)
	go func() {
		defer func() {
			panicked <- recover()
		}()
		_, _ = sharer.get(context.Background(), "fields", func() ([]byte, error) {
			close(started)
			<-release
			panic("computation failed")
		})
	}()
	AwaitValue(t, started)
	waiter := getAsync(sharer, context.Background(), "fields", instant(&atomic.Int32{}, []byte("wrong")))
	requireStillWaiting(t, waiter)

	close(release)
	require.Equal(t, "computation failed", AwaitValue(t, panicked))
	require.Equal(t, errResponseNotComputed, AwaitValue(t, waiter).err)

	result := AwaitValue(t, getAsync(sharer, context.Background(), "fields", instant(&atomic.Int32{}, []byte("pool"))))
	require.NoError(t, result.err)
	require.Equal(t, []byte("pool"), result.response)
}

func TestTxPoolResponseSharer_ConcurrentMixedKeys(t *testing.T) {
	t.Parallel()

	sharer := newTxPoolResponseSharer(time.Minute)
	keys := []string{"a", "b", "c"}
	wg := sync.WaitGroup{}
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(key string) {
			defer wg.Done()
			response, err := sharer.get(context.Background(), key, func() ([]byte, error) {
				time.Sleep(time.Millisecond)
				return []byte(key), nil
			})
			assert.NoError(t, err)
			assert.Equal(t, []byte(key), response)
		}(keys[i%len(keys)])
	}
	allDone := make(chan struct{})
	go func() {
		wg.Wait()
		close(allDone)
	}()
	AwaitValue(t, allDone)
}

func TestTxPoolResponseSharer_ARequestAfterTheComputationComputesAgain(t *testing.T) {
	t.Parallel()

	sharer := newTxPoolResponseSharer(time.Second)
	numCalls := &atomic.Int32{}
	_ = AwaitValue(t, getAsync(sharer, context.Background(), "fields", instant(numCalls, []byte("first"))))
	result := AwaitValue(t, getAsync(sharer, context.Background(), "fields", instant(numCalls, []byte("second"))))
	require.NoError(t, result.err)
	require.Equal(t, []byte("second"), result.response)
	require.Equal(t, int32(2), numCalls.Load())
}
