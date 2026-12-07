package middleware

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestByteBudgetReservesUpToLimit(t *testing.T) {
	t.Parallel()

	budget := newByteBudget(10)
	require.True(t, budget.reserve(4))
	require.True(t, budget.reserve(6))
	require.False(t, budget.reserve(1))
	budget.release(6)
	require.False(t, budget.reserve(7))
	require.True(t, budget.reserve(6))
	budget.release(10)
	require.Zero(t, budget.used.Load())
	require.False(t, budget.reserve(11))
	require.Zero(t, budget.used.Load())
}

func TestByteBudgetConcurrentReserveAndRelease(t *testing.T) {
	t.Parallel()

	const holders = 4
	const size = 16
	budget := newByteBudget(holders * size)
	var current, highest atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 2*holders; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 1000; j++ {
				if !budget.reserve(size) {
					continue
				}
				count := current.Add(1)
				for {
					seen := highest.Load()
					if count <= seen || highest.CompareAndSwap(seen, count) {
						break
					}
				}
				current.Add(-1)
				budget.release(size)
			}
		}()
	}
	wg.Wait()
	assert.LessOrEqual(t, highest.Load(), int64(holders))
	require.Zero(t, budget.used.Load())
}

func segmentSizes(buffer *budgetedBuffer) []int {
	sizes := make([]int, 0, len(buffer.segments))
	for _, segment := range buffer.segments {
		sizes = append(sizes, cap(segment))
	}
	return sizes
}

func bufferedData(buffer *budgetedBuffer) string {
	var data strings.Builder
	for _, segment := range buffer.segments {
		data.Write(segment)
	}
	return data.String()
}

func TestBudgetedBufferGrowth(t *testing.T) {
	t.Parallel()

	t.Run("segments grow with the data held, fill up and are never copied", func(t *testing.T) {
		t.Parallel()

		budget := newByteBudget(100)
		buffer := &budgetedBuffer{budget: budget}
		require.True(t, buffer.append([]byte("abcd")))
		first := &buffer.segments[0][0]
		require.True(t, buffer.append([]byte("efg")))
		require.True(t, buffer.append([]byte("hijklm")))
		require.True(t, buffer.append(nil))
		require.Equal(t, []int{4, 4, 8}, segmentSizes(buffer))
		require.Equal(t, "abcdefghijklm", bufferedData(buffer))
		require.Equal(t, 13, buffer.size)
		require.Equal(t, uint64(16), budget.used.Load())
		require.True(t, first == &buffer.segments[0][0])
		buffer.release()
		require.Nil(t, buffer.segments)
		require.Zero(t, buffer.size)
		require.Zero(t, budget.used.Load())
	})
	t.Run("segments stop growing at the maximum segment size", func(t *testing.T) {
		t.Parallel()

		budget := newByteBudget(16 * maxBufferSegmentSize)
		buffer := &budgetedBuffer{budget: budget}
		chunk := make([]byte, 64*1024)
		for buffer.size < 4*maxBufferSegmentSize {
			require.True(t, buffer.append(chunk))
		}
		sizes := segmentSizes(buffer)
		require.Equal(t, maxBufferSegmentSize, sizes[len(sizes)-1])
		require.LessOrEqual(t, budget.used.Load(), uint64(buffer.size+maxBufferSegmentSize))
		buffer.release()
		require.Zero(t, budget.used.Load())
	})
	t.Run("falls back to an exact segment without copying when the budget is short", func(t *testing.T) {
		t.Parallel()

		budget := newByteBudget(11)
		buffer := &budgetedBuffer{budget: budget}
		require.True(t, buffer.append([]byte("abcd")))
		require.True(t, buffer.append([]byte("efgh")))
		require.True(t, buffer.append([]byte("ij")))
		require.Equal(t, []int{4, 4, 2}, segmentSizes(buffer))
		require.Equal(t, uint64(10), budget.used.Load())
		require.False(t, buffer.append([]byte("kl")))
		require.Equal(t, uint64(10), budget.used.Load())
		buffer.release()
		require.Zero(t, budget.used.Load())
	})
	t.Run("an empty buffer reserves nothing and can be released twice", func(t *testing.T) {
		t.Parallel()

		budget := newByteBudget(10)
		buffer := &budgetedBuffer{budget: budget}
		require.True(t, buffer.append(nil))
		require.Nil(t, buffer.segments)
		require.Zero(t, budget.used.Load())
		buffer.release()
		buffer.release()
		require.Zero(t, budget.used.Load())
	})
	t.Run("spare capacity is filled in place", func(t *testing.T) {
		t.Parallel()

		budget := newByteBudget(100)
		buffer := &budgetedBuffer{budget: budget}
		require.Empty(t, buffer.spareCapacity())
		require.True(t, buffer.append([]byte("abcd")))
		require.Empty(t, buffer.spareCapacity())
		require.True(t, buffer.append([]byte("e")))
		spare := buffer.spareCapacity()
		require.Len(t, spare, 3)
		copy(spare, "fg")
		buffer.extend(2)
		require.Equal(t, "abcdefg", bufferedData(buffer))
		require.Equal(t, 7, buffer.size)
		require.Len(t, buffer.spareCapacity(), 1)
		require.Equal(t, uint64(8), budget.used.Load())
		buffer.release()
		require.Zero(t, budget.used.Load())
	})
	t.Run("capacity up to the unreserved size needs no reservation, above it all capacity is reserved", func(t *testing.T) {
		t.Parallel()

		budget := newByteBudget(10)
		budget.used.Store(10)
		buffer := &budgetedBuffer{budget: budget, unreservedBytes: 4}
		require.True(t, buffer.append([]byte("abcd")))
		require.False(t, buffer.append([]byte("e")))
		budget.used.Store(0)
		require.True(t, buffer.append([]byte("e")))
		require.Equal(t, []int{4, 4}, segmentSizes(buffer))
		require.Equal(t, uint64(8), budget.used.Load())
		buffer.release()
		require.Zero(t, budget.used.Load())
	})
}

func TestBudgetedBufferWritesSegmentsInOrder(t *testing.T) {
	t.Parallel()

	buffer := &budgetedBuffer{budget: newByteBudget(100)}
	for _, part := range []string{"ab", "cdef", "g"} {
		require.True(t, buffer.append([]byte(part)))
	}
	var output strings.Builder
	require.NoError(t, buffer.writeTo(&output))
	require.Equal(t, "abcdefg", output.String())

	expectedErr := errors.New("write failed")
	writes := 0
	require.ErrorIs(t, buffer.writeTo(writerFunc(func(p []byte) (int, error) {
		writes++
		return 0, expectedErr
	})), expectedErr)
	require.Equal(t, 1, writes)
}

type writerFunc func(p []byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func BenchmarkBudgetedBufferUnderBudgetPressure(b *testing.B) {
	chunk := make([]byte, requestBodyReadChunkSize)
	for _, occupied := range []uint64{0, 1} {
		b.Run(fmt.Sprintf("occupied=%d", occupied), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				budget := newByteBudget(4 * maxBufferSegmentSize)
				budget.reserve(occupied)
				buffer := &budgetedBuffer{budget: budget}
				for buffer.size < 3*maxBufferSegmentSize {
					if !buffer.append(chunk) {
						b.Fatal("unexpected refusal")
					}
				}
				buffer.release()
			}
		})
	}
}
