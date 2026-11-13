package pruning

import (
	"slices"
	"sync"

	"github.com/multiversx/mx-chain-go/storage"
)

type oldEpochPersister struct {
	pdata      *persisterData
	numReaders int
	evicted    bool
	// non-nil while the persister is being closed; closed when done
	closing chan struct{}
}

// oldEpochPersisters holds the databases opened for epochs outside the active window. Entries are leased:
// an evicted entry is closed once its last reader is done. The mutex is never held during disk operations.
type oldEpochPersisters struct {
	mut      sync.Mutex
	capacity int
	byEpoch  map[uint32]*oldEpochPersister
	recency  []uint32
	opening  map[uint32]chan struct{}
	isClosed bool
}

func newOldEpochPersisters(capacity int) *oldEpochPersisters {
	return &oldEpochPersisters{
		capacity: capacity,
		byEpoch:  make(map[uint32]*oldEpochPersister),
		opening:  make(map[uint32]chan struct{}),
	}
}

// acquire leases the held persister of the epoch. Otherwise, it either returns a channel to wait on before retrying
// (the epoch is being opened or closed by another goroutine), or makes the caller the opener, who must call finishOpening.
// The returned entries must be closed by the caller, then passed to finishClosing.
func (p *oldEpochPersisters) acquire(epoch uint32) (*oldEpochPersister, <-chan struct{}, []*oldEpochPersister, error) {
	p.mut.Lock()
	defer p.mut.Unlock()

	if p.isClosed {
		return nil, nil, nil, storage.ErrDBIsClosed
	}

	entry, ok := p.byEpoch[epoch]
	if ok && entry.closing != nil {
		return nil, entry.closing, nil, nil
	}
	if ok && entry.pdata.getIsClosed() {
		// closed by the epoch change logic, which may reopen and close the same persister data
		p.forgetUnprotected(epoch)
		ok = false
	}
	if ok {
		entry.numReaders++
		if entry.evicted {
			entry.evicted = false
			p.recency = slices.Insert(p.recency, 0, epoch)
			return entry, nil, p.evictOverCapacityUnprotected(), nil
		}

		p.markAsRecentUnprotected(epoch)
		return entry, nil, nil, nil
	}

	wait, isOpening := p.opening[epoch]
	if isOpening {
		return nil, wait, nil, nil
	}

	p.opening[epoch] = make(chan struct{})
	return nil, nil, nil, nil
}

// finishOpening ends an open started by acquire. A nil pdata means the open failed or the persister is not owned here.
// If the pool was closed meanwhile, no entry is returned and the persister data is returned for closing.
func (p *oldEpochPersisters) finishOpening(epoch uint32, pdata *persisterData) (*oldEpochPersister, []*oldEpochPersister) {
	p.mut.Lock()
	defer p.mut.Unlock()

	close(p.opening[epoch])
	delete(p.opening, epoch)

	if pdata == nil {
		return nil, nil
	}
	if p.isClosed {
		return nil, []*oldEpochPersister{{pdata: pdata, closing: make(chan struct{})}}
	}

	entry := &oldEpochPersister{pdata: pdata, numReaders: 1}
	p.byEpoch[epoch] = entry
	p.recency = slices.Insert(p.recency, 0, epoch)

	return entry, p.evictOverCapacityUnprotected()
}

// release ends a lease and returns the entry, if it must now be closed by the caller
func (p *oldEpochPersisters) release(entry *oldEpochPersister) *oldEpochPersister {
	p.mut.Lock()
	defer p.mut.Unlock()

	entry.numReaders--
	if entry.numReaders > 0 || !entry.evicted || entry.closing != nil || p.byEpoch[entry.pdata.epoch] != entry {
		return nil
	}

	entry.closing = make(chan struct{})
	return entry
}

// finishClosing removes the entries returned for closing, once their persisters were closed
func (p *oldEpochPersisters) finishClosing(entries []*oldEpochPersister) {
	p.mut.Lock()
	defer p.mut.Unlock()

	for _, entry := range entries {
		if p.byEpoch[entry.pdata.epoch] == entry {
			delete(p.byEpoch, entry.pdata.epoch)
		}
		close(entry.closing)
	}
}

// getIsClosed returns true if the pool was closed
func (p *oldEpochPersisters) getIsClosed() bool {
	p.mut.Lock()
	defer p.mut.Unlock()

	return p.isClosed
}

// close stops leasing and drops all entries, returning the ones the caller must close
func (p *oldEpochPersisters) close() []*oldEpochPersister {
	p.mut.Lock()
	defer p.mut.Unlock()

	toClose := make([]*oldEpochPersister, 0, len(p.byEpoch))
	for _, entry := range p.byEpoch {
		if entry.closing == nil {
			toClose = append(toClose, entry)
		}
	}
	p.isClosed = true
	clear(p.byEpoch)
	p.recency = nil

	return toClose
}

func (p *oldEpochPersisters) evictOverCapacityUnprotected() []*oldEpochPersister {
	var toClose []*oldEpochPersister
	for len(p.recency) > p.capacity {
		epoch := p.recency[len(p.recency)-1]
		p.recency = p.recency[:len(p.recency)-1]

		entry := p.byEpoch[epoch]
		entry.evicted = true
		if entry.numReaders == 0 {
			entry.closing = make(chan struct{})
			toClose = append(toClose, entry)
		}
	}

	return toClose
}

func (p *oldEpochPersisters) markAsRecentUnprotected(epoch uint32) {
	idx := slices.Index(p.recency, epoch)
	p.recency = slices.Insert(slices.Delete(p.recency, idx, idx+1), 0, epoch)
}

func (p *oldEpochPersisters) forgetUnprotected(epoch uint32) {
	delete(p.byEpoch, epoch)
	idx := slices.Index(p.recency, epoch)
	if idx >= 0 {
		p.recency = slices.Delete(p.recency, idx, idx+1)
	}
}
