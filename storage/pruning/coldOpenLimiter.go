package pruning

import (
	"sync"
	"time"

	"github.com/multiversx/mx-chain-go/storage"
)

const refusalLogInterval = time.Minute

type coldOpenLimiter struct {
	mut            sync.Mutex
	maxInFlight    int
	inFlight       int
	opensPerSecond float64
	burst          float64
	tokens         float64
	lastRefill     time.Time
	numRefused     int
	lastRefusalLog time.Time
}

// NewColdOpenLimiter bounds the old epoch databases opened on behalf of untrusted reads, node-wide:
// at most maxInFlight opens at once and opensPerSecond on average, with the given burst
func NewColdOpenLimiter(maxInFlight int, opensPerSecond float64, burst int) (*coldOpenLimiter, error) {
	if maxInFlight < 1 || opensPerSecond <= 0 || burst < 1 {
		return nil, storage.ErrInvalidColdOpenLimits
	}

	return &coldOpenLimiter{
		maxInFlight:    maxInFlight,
		opensPerSecond: opensPerSecond,
		burst:          float64(burst),
		tokens:         float64(burst),
		lastRefill:     time.Now(),
	}, nil
}

// TryAcquire reserves an open without waiting; Release must be called when the open is done
func (l *coldOpenLimiter) TryAcquire() bool {
	l.mut.Lock()
	defer l.mut.Unlock()

	now := time.Now()
	l.tokens = min(l.burst, l.tokens+now.Sub(l.lastRefill).Seconds()*l.opensPerSecond)
	l.lastRefill = now

	if l.inFlight >= l.maxInFlight || l.tokens < 1 {
		l.logRefusalThrottled(now)
		return false
	}

	l.tokens--
	l.inFlight++

	return true
}

func (l *coldOpenLimiter) logRefusalThrottled(now time.Time) {
	l.numRefused++
	if now.Sub(l.lastRefusalLog) < refusalLogInterval {
		return
	}

	log.Warn("cold open limit reached, old epoch reads were refused",
		"num refused", l.numRefused,
		"max concurrent", l.maxInFlight,
		"opens per second", l.opensPerSecond,
		"burst", l.burst,
	)
	l.numRefused = 0
	l.lastRefusalLog = now
}

// Release ends an open reserved by TryAcquire
func (l *coldOpenLimiter) Release() {
	l.mut.Lock()
	l.inFlight--
	l.mut.Unlock()
}

// IsInterfaceNil returns true if there is no value under the interface
func (l *coldOpenLimiter) IsInterfaceNil() bool {
	return l == nil
}
