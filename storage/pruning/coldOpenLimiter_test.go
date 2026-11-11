package pruning

import (
	"testing"
	"time"

	"github.com/multiversx/mx-chain-go/storage"
	"github.com/stretchr/testify/require"
)

func TestNewColdOpenLimiter(t *testing.T) {
	t.Parallel()

	_, err := NewColdOpenLimiter(0, 1, 1)
	require.ErrorIs(t, err, storage.ErrInvalidColdOpenLimits)
	_, err = NewColdOpenLimiter(1, 0, 1)
	require.ErrorIs(t, err, storage.ErrInvalidColdOpenLimits)
	_, err = NewColdOpenLimiter(1, 1, 0)
	require.ErrorIs(t, err, storage.ErrInvalidColdOpenLimits)

	limiter, err := NewColdOpenLimiter(1, 1, 1)
	require.NoError(t, err)
	require.False(t, limiter.IsInterfaceNil())
}

func TestColdOpenLimiter_BoundsConcurrentOpens(t *testing.T) {
	t.Parallel()

	limiter, _ := NewColdOpenLimiter(2, 1000, 1000)
	require.True(t, limiter.TryAcquire())
	require.True(t, limiter.TryAcquire())
	require.False(t, limiter.TryAcquire())

	limiter.Release()
	require.True(t, limiter.TryAcquire())
}

func TestColdOpenLimiter_BoundsOpenRate(t *testing.T) {
	t.Parallel()

	limiter, _ := NewColdOpenLimiter(100, 1, 2)
	for i := 0; i < 2; i++ {
		require.True(t, limiter.TryAcquire())
		limiter.Release()
	}
	require.False(t, limiter.TryAcquire(), "burst used up")

	limiter.lastRefill = limiter.lastRefill.Add(-time.Second)
	require.True(t, limiter.TryAcquire())
}

func TestColdOpenLimiter_RefusalsAreLoggedAtMostOncePerInterval(t *testing.T) {
	t.Parallel()

	limiter, _ := NewColdOpenLimiter(1, 0.001, 1)
	require.True(t, limiter.TryAcquire())

	require.False(t, limiter.TryAcquire())
	require.Zero(t, limiter.numRefused, "the first refusal is logged")
	loggedAt := limiter.lastRefusalLog

	require.False(t, limiter.TryAcquire())
	require.False(t, limiter.TryAcquire())
	require.Equal(t, 2, limiter.numRefused, "refusals within the interval are only counted")
	require.Equal(t, loggedAt, limiter.lastRefusalLog)

	limiter.lastRefusalLog = loggedAt.Add(-refusalLogInterval)
	require.False(t, limiter.TryAcquire())
	require.Zero(t, limiter.numRefused, "the count is logged once the interval passed")
}
