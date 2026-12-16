package middleware

import (
	"io"
	"sync/atomic"
)

const maxBufferSegmentSize = 1024 * 1024

// byteBudget limits the total size of the buffers held by concurrent requests.
type byteBudget struct {
	used  atomic.Uint64
	limit uint64
}

func newByteBudget(limit uint64) *byteBudget {
	return &byteBudget{limit: limit}
}

func (b *byteBudget) reserve(size uint64) bool {
	for {
		used := b.used.Load()
		if size > b.limit-used {
			return false
		}
		if b.used.CompareAndSwap(used, used+size) {
			return true
		}
	}
}

func (b *byteBudget) release(size uint64) {
	// subtracts size
	b.used.Add(^(size - 1))
}

// budgetedBuffer never moves its segments; above unreservedBytes its whole capacity is reserved.
type budgetedBuffer struct {
	budget          *byteBudget
	unreservedBytes uint64
	segments        [][]byte
	size            int
	capacity        uint64
	reserved        uint64
}

func (b *budgetedBuffer) append(p []byte) bool {
	if last := len(b.segments) - 1; last >= 0 {
		segment := b.segments[last]
		copied := copy(segment[len(segment):cap(segment)], p)
		b.segments[last] = segment[:len(segment)+copied]
		b.size += copied
		p = p[copied:]
	}
	if len(p) == 0 {
		return true
	}

	segmentSize := max(len(p), min(b.size, maxBufferSegmentSize))
	if !b.reserveCapacity(uint64(segmentSize)) {
		segmentSize = len(p)
		if !b.reserveCapacity(uint64(segmentSize)) {
			return false
		}
	}
	// copied right after make, so only the tail beyond p is zeroed
	segment := make([]byte, segmentSize)
	copy(segment, p)
	b.segments = append(b.segments, segment[:len(p)])
	b.size += len(p)
	return true
}

// spareCapacity returns the reserved but unused tail of the last segment
func (b *budgetedBuffer) spareCapacity() []byte {
	if len(b.segments) == 0 {
		return nil
	}
	last := b.segments[len(b.segments)-1]
	return last[len(last):cap(last)]
}

func (b *budgetedBuffer) extend(n int) {
	last := len(b.segments) - 1
	b.segments[last] = b.segments[last][:len(b.segments[last])+n]
	b.size += n
}

func (b *budgetedBuffer) reserveCapacity(size uint64) bool {
	capacity := b.capacity + size
	required := uint64(0)
	if capacity > b.unreservedBytes {
		required = capacity
	}
	if required > b.reserved && !b.budget.reserve(required-b.reserved) {
		return false
	}
	b.capacity = capacity
	b.reserved = required
	return true
}

func (b *budgetedBuffer) writeTo(w io.Writer) error {
	for _, segment := range b.segments {
		_, err := w.Write(segment)
		if err != nil {
			return err
		}
	}
	return nil
}

func (b *budgetedBuffer) release() {
	if b.reserved > 0 {
		b.budget.release(b.reserved)
	}
	b.segments = nil
	b.size = 0
	b.capacity = 0
	b.reserved = 0
}
