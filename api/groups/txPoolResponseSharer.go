package groups

import (
	"context"
	"errors"
	"sync"
	"time"

	apiErrors "github.com/multiversx/mx-chain-go/api/errors"
)

var errResponseNotComputed = errors.New("response was not computed")

type responseComputation struct {
	key      string
	done     chan struct{}
	response []byte
	err      error
}

// txPoolResponseSharer runs one computation at a time and shares it with the requests for the same key that arrive
// meanwhile
type txPoolResponseSharer struct {
	mut      sync.Mutex
	maxWait  time.Duration
	inFlight *responseComputation
}

func newTxPoolResponseSharer(maxWait time.Duration) *txPoolResponseSharer {
	return &txPoolResponseSharer{
		maxWait: maxWait,
	}
}

// get returns the response of the computation in flight for the same key or, when none is in flight, of compute.
// It returns ErrTooManyRequests when another computation keeps it waiting longer than maxWait or when ctx is done.
func (sharer *txPoolResponseSharer) get(ctx context.Context, key string, compute func() ([]byte, error)) ([]byte, error) {
	timer := time.NewTimer(sharer.maxWait)
	defer timer.Stop()

	for {
		sharer.mut.Lock()
		computation := sharer.inFlight
		if computation == nil {
			computation = &responseComputation{
				key:  key,
				done: make(chan struct{}),
				err:  errResponseNotComputed,
			}
			sharer.inFlight = computation
			sharer.mut.Unlock()

			sharer.run(computation, compute)
			return computation.response, computation.err
		}
		sharer.mut.Unlock()

		select {
		case <-computation.done:
			if computation.key == key {
				return computation.response, computation.err
			}
		case <-timer.C:
			return nil, apiErrors.ErrTooManyRequests
		case <-ctx.Done():
			return nil, apiErrors.ErrTooManyRequests
		}
	}
}

// run releases the waiters even if compute panics, they then get errResponseNotComputed
func (sharer *txPoolResponseSharer) run(computation *responseComputation, compute func() ([]byte, error)) {
	defer func() {
		sharer.mut.Lock()
		sharer.inFlight = nil
		sharer.mut.Unlock()

		close(computation.done)
	}()

	computation.response, computation.err = compute()
}
