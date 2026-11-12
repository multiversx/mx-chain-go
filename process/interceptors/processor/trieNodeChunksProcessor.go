package processor

import (
	"bytes"
	"context"
	"fmt"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data/batch"
	"github.com/multiversx/mx-chain-core-go/hashing"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/p2p"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/storage"
)

const (
	minimumRequestTimeInterval = time.Millisecond * 200
	minNumChunks               = 2
	maxClaimSetsPerReference   = 4
)

type checkRequest struct {
	batch        *batch.Batch
	originator   core.PeerID
	chanResponse chan process.CheckedChunkResult
}

// TrieNodesChunksProcessorArgs is the argument DTO used in the trieNodeChunksProcessor constructor
type TrieNodesChunksProcessorArgs struct {
	Hasher                 hashing.Hasher
	ChunksCacher           storage.Cacher
	RequestInterval        time.Duration
	RequestHandler         process.RequestHandler
	AntifloodHandler       process.P2PAntifloodHandler
	Topic                  string
	MaxAllowedChunks       uint32
	ChunkInactivityTimeout time.Duration
}

// trieNodeChunksProcessor reassembles large trie nodes received in chunks. Chunks carry no verifiable link to each
// other, so each peer's chunks are kept as its own claim set and only a single peer's chunks are ever assembled
// together. Missing chunks are requested from the peers that already answered. A complete set is delivered when it
// hashes to the reference; otherwise only that peer's set is dropped. Peers are blacklisted only for provably
// incorrect chunks.
type trieNodeChunksProcessor struct {
	hasher                 hashing.Hasher
	chunksCacher           storage.Cacher
	chanCheckRequests      chan checkRequest
	requestInterval        time.Duration
	requestHandler         process.RequestHandler
	antifloodHandler       process.P2PAntifloodHandler
	topic                  string
	maxAllowedChunks       uint32
	chunkInactivityTimeout time.Duration
	delivered              map[string]time.Time
	cancel                 func()
	chanClose              chan struct{}
}

// NewTrieNodeChunksProcessor creates a new trieNodeChunksProcessor instance
func NewTrieNodeChunksProcessor(arg TrieNodesChunksProcessorArgs) (*trieNodeChunksProcessor, error) {
	if check.IfNil(arg.Hasher) {
		return nil, fmt.Errorf("%w in NewTrieNodeChunksProcessor", process.ErrNilHasher)
	}
	if check.IfNil(arg.ChunksCacher) {
		return nil, fmt.Errorf("%w in NewTrieNodeChunksProcessor", process.ErrNilCacher)
	}
	if arg.RequestInterval < minimumRequestTimeInterval {
		return nil, fmt.Errorf("%w in NewTrieNodeChunksProcessor, minimum request interval is %v",
			process.ErrInvalidValue, minimumRequestTimeInterval)
	}
	if check.IfNil(arg.RequestHandler) {
		return nil, fmt.Errorf("%w in NewTrieNodeChunksProcessor", process.ErrNilRequestHandler)
	}
	if check.IfNil(arg.AntifloodHandler) {
		return nil, fmt.Errorf("%w in NewTrieNodeChunksProcessor", process.ErrNilAntifloodHandler)
	}
	if len(arg.Topic) == 0 {
		return nil, fmt.Errorf("%w in NewTrieNodeChunksProcessor", process.ErrEmptyTopic)
	}
	if arg.MaxAllowedChunks < minNumChunks {
		return nil, fmt.Errorf("%w in NewTrieNodeChunksProcessor, MaxAllowedChunks should be at least %v", process.ErrInvalidValue, minNumChunks)
	}
	if arg.ChunkInactivityTimeout <= 0 {
		return nil, fmt.Errorf("%w in NewTrieNodeChunksProcessor, ChunkInactivityTimeout should be greater than 0", process.ErrInvalidValue)
	}

	tncp := &trieNodeChunksProcessor{
		hasher:                 arg.Hasher,
		chunksCacher:           arg.ChunksCacher,
		chanCheckRequests:      make(chan checkRequest),
		requestInterval:        arg.RequestInterval,
		requestHandler:         arg.RequestHandler,
		antifloodHandler:       arg.AntifloodHandler,
		topic:                  arg.Topic,
		maxAllowedChunks:       arg.MaxAllowedChunks,
		chunkInactivityTimeout: arg.ChunkInactivityTimeout,
		delivered:              make(map[string]time.Time),
		chanClose:              make(chan struct{}),
	}
	var ctx context.Context
	ctx, tncp.cancel = context.WithCancel(context.Background())
	go tncp.processLoop(ctx)

	log.Debug("NewTrieNodeChunksProcessor", "key", arg.Topic)

	return tncp, nil
}

func (proc *trieNodeChunksProcessor) processLoop(ctx context.Context) {
	chanDoRequests := time.After(proc.requestInterval)
	for {
		select {
		case <-ctx.Done():
			log.Debug("trieNodeChunksProcessor.processLoop go routine is stopping...")
			return
		case request := <-proc.chanCheckRequests:
			proc.processCheckRequest(request)
		case <-chanDoRequests:
			proc.doRequests(ctx)
			chanDoRequests = time.After(proc.requestInterval)
		}
	}
}

// CheckBatch will check the batch returning a checked chunk result containing result processing
func (proc *trieNodeChunksProcessor) CheckBatch(b *batch.Batch, whiteListHandler process.WhiteListHandler, broadcastMethod p2p.BroadcastMethod, originator core.PeerID) (process.CheckedChunkResult, error) {
	batchValid, err := proc.batchIsValid(b, whiteListHandler, broadcastMethod, originator)
	if !batchValid {
		return process.CheckedChunkResult{
			IsChunk:        false,
			HaveAllChunks:  false,
			CompleteBuffer: nil,
		}, err
	}

	respChan := make(chan process.CheckedChunkResult, 1)
	req := checkRequest{
		batch:        b,
		originator:   originator,
		chanResponse: respChan,
	}

	select {
	case proc.chanCheckRequests <- req:
	case <-proc.chanClose:
		return process.CheckedChunkResult{}, process.ErrProcessClosed
	}

	select {
	case response := <-respChan:
		return response, nil
	case <-proc.chanClose:
		return process.CheckedChunkResult{}, process.ErrProcessClosed
	}
}

// MarkVerified does nothing
func (proc *trieNodeChunksProcessor) MarkVerified(_ *batch.Batch, _ p2p.BroadcastMethod) {
}

func (proc *trieNodeChunksProcessor) processCheckRequest(cr checkRequest) {
	result := process.CheckedChunkResult{
		IsChunk: true,
	}
	result.CompleteBuffer = proc.handleChunk(cr.batch, cr.originator)
	result.HaveAllChunks = len(result.CompleteBuffer) > 0

	proc.writeCheckedChunkResultOnChan(cr, result)
}

func (proc *trieNodeChunksProcessor) handleChunk(b *batch.Batch, peer core.PeerID) []byte {
	if _, wasDelivered := proc.delivered[string(b.Reference)]; wasDelivered {
		return nil
	}

	state := proc.getOrCreateState(b.Reference)
	if state.contradicts(peer, b.MaxChunks, b.ChunkIndex, b.Data[0]) {
		state.remove(peer)
		proc.store(state)
		proc.blacklistPeer(peer, b.Reference, "contradicting trie node chunks from the same peer")
		return nil
	}

	isNewcomerOnFullTable := !state.hasClaimSet(peer) && state.numClaimSets() >= maxClaimSetsPerReference
	// a missing chunk is asked again after one idle interval, at the next tick, then one interval for the answer
	if isNewcomerOnFullTable && !state.evictWeakestIdle(3*proc.requestInterval) {
		log.Trace("trieNodeChunksProcessor: no idle claim set to replace, chunk dropped",
			"reference", b.Reference, "peer", peer.Pretty())
		return nil
	}
	state.put(peer, b.MaxChunks, b.ChunkIndex, b.Data[0])

	buff := state.assemble(peer)
	if buff == nil {
		proc.store(state)
		return nil
	}
	if !bytes.Equal(proc.hasher.Compute(string(buff)), b.Reference) {
		state.remove(peer)
		proc.store(state)
		proc.blacklistPeer(peer, b.Reference, "trie node chunks assembled to a hash mismatch")
		return nil
	}

	proc.deliver(state, peer)

	return buff
}

func (proc *trieNodeChunksProcessor) deliver(state *referenceState, verifiedPeer core.PeerID) {
	incorrect := state.incorrectPeers(verifiedPeer)
	proc.chunksCacher.Remove(proc.cacheKey(state.reference))
	proc.delivered[string(state.reference)] = time.Now()

	for _, peer := range incorrect {
		proc.blacklistPeer(peer, state.reference, "trie node chunks differ from the verified node")
	}
}

func (proc *trieNodeChunksProcessor) getOrCreateState(reference []byte) *referenceState {
	state, found := proc.getState(reference)
	if !found {
		state = newReferenceState(reference)
	}

	return state
}

func (proc *trieNodeChunksProcessor) getState(reference []byte) (*referenceState, bool) {
	obj, found := proc.chunksCacher.Get(proc.cacheKey(reference))
	if !found {
		return nil, false
	}

	state, ok := obj.(*referenceState)
	return state, ok
}

// store writes the state back so the cache sees its current size, or removes it when nothing is left
func (proc *trieNodeChunksProcessor) store(state *referenceState) {
	if state.isEmpty() {
		proc.chunksCacher.Remove(proc.cacheKey(state.reference))
		return
	}

	proc.chunksCacher.Put(proc.cacheKey(state.reference), state, state.size)
}

// cacheKey prefixes the reference with the topic: all trie node topics share one chunks cache and each
// processor's loop must only touch its own states
func (proc *trieNodeChunksProcessor) cacheKey(reference []byte) []byte {
	return []byte(proc.topic + string(reference))
}

func (proc *trieNodeChunksProcessor) referenceOf(cacheKey []byte) ([]byte, bool) {
	isOwn := len(cacheKey) == len(proc.topic)+proc.hasher.Size() && bytes.HasPrefix(cacheKey, []byte(proc.topic))
	if !isOwn {
		return nil, false
	}

	return cacheKey[len(proc.topic):], true
}

func (proc *trieNodeChunksProcessor) blacklistPeer(peer core.PeerID, reference []byte, reason string) {
	reason = reason + " on topic " + proc.topic
	log.Debug("trieNodeChunksProcessor: blacklisting peer", "reason", reason, "reference", reference, "peer", peer.Pretty())
	proc.antifloodHandler.BlacklistPeer(peer, reason, common.InvalidMessageBlacklistDuration)
}

func (proc *trieNodeChunksProcessor) writeCheckedChunkResultOnChan(cr checkRequest, result process.CheckedChunkResult) {
	select {
	case cr.chanResponse <- result:
	default:
		log.Trace("trieNodeChunksProcessor.processCheckRequest - no one is listening on the end chan")
	}
}

func (proc *trieNodeChunksProcessor) batchIsValid(
	b *batch.Batch,
	whiteListHandler process.WhiteListHandler,
	broadcastMethod p2p.BroadcastMethod,
	originator core.PeerID,
) (bool, error) {
	if b.MaxChunks < 2 {
		return false, nil
	}
	if b.MaxChunks > proc.maxAllowedChunks {
		return false, fmt.Errorf("%w, trie node batch max chunks %d exceeds configured limit %d",
			process.ErrInvalidValue, b.MaxChunks, proc.maxAllowedChunks)
	}
	if len(b.Reference) != proc.hasher.Size() {
		return false, process.ErrIncompatibleReference
	}
	if len(b.Data) != 1 {
		return false, nil
	}
	if check.IfNil(whiteListHandler) {
		return false, process.ErrNilWhiteListHandler
	}

	err := checkChunkShape(b, broadcastMethod)
	if err != nil {
		proc.blacklistPeer(originator, b.Reference, err.Error())
		return false, err
	}

	identifier := proc.requestHandler.CreateTrieNodeIdentifier(b.Reference, b.ChunkIndex)
	isWhiteListed := whiteListHandler.IsWhiteListedAtLeastOne([][]byte{identifier}) ||
		whiteListHandler.IsWhiteListedAtLeastOne([][]byte{b.Reference})

	if !isWhiteListed {
		return false, process.ErrTrieNodeIsNotWhitelisted
	}

	return true, nil
}

// checkChunkShape enforces what the resolver guarantees for every chunk: a direct message, an index below the
// chunk count, full size for every chunk but the last, 1 to full size for the last
func checkChunkShape(b *batch.Batch, broadcastMethod p2p.BroadcastMethod) error {
	if broadcastMethod != p2p.Direct {
		return fmt.Errorf("%w, trie node chunk received as %s message", process.ErrInvalidValue, broadcastMethod)
	}
	if b.ChunkIndex >= b.MaxChunks {
		return fmt.Errorf("%w, trie node chunk index %d out of range for %d chunks",
			process.ErrInvalidValue, b.ChunkIndex, b.MaxChunks)
	}

	size := len(b.Data[0])
	isLast := b.ChunkIndex == b.MaxChunks-1
	sizeIsValid := size == core.MaxBufferSizeToSendTrieNodes || isLast && size > 0 && size < core.MaxBufferSizeToSendTrieNodes
	if !sizeIsValid {
		return fmt.Errorf("%w, trie node chunk %d of %d has %d bytes", process.ErrInvalidValue, b.ChunkIndex, b.MaxChunks, size)
	}

	return nil
}

func (proc *trieNodeChunksProcessor) doRequests(ctx context.Context) {
	for reference, deliveredAt := range proc.delivered {
		if time.Since(deliveredAt) > proc.chunkInactivityTimeout {
			delete(proc.delivered, reference)
		}
	}

	for _, key := range proc.chunksCacher.Keys() {
		select {
		case <-ctx.Done():
			return
		default:
		}

		reference, isOwn := proc.referenceOf(key)
		if !isOwn {
			continue
		}
		state, found := proc.getState(reference)
		if !found {
			continue
		}

		proc.requestMissing(ctx, state)
	}
}

func (proc *trieNodeChunksProcessor) requestMissing(ctx context.Context, state *referenceState) {
	if state.prune(proc.chunkInactivityTimeout, proc.maxAllowedChunks) {
		log.Debug("trieNodeChunksProcessor: dropped inactive trie node chunk claims", "reference", state.reference)
		proc.store(state)
	}

	for _, peer := range state.peers() {
		if !state.isDueForRequest(peer, proc.requestInterval) {
			continue
		}
		for _, chunkIndex := range state.missing(peer) {
			select {
			case <-ctx.Done():
				return
			default:
			}

			proc.requestHandler.RequestTrieNodeFromPeer(peer, state.reference, proc.topic, chunkIndex)
		}
		state.markRequested(peer)
	}
}

// Close will close the process go routine
func (proc *trieNodeChunksProcessor) Close() error {
	log.Debug("trieNodeChunkProcessor.Close()", "key", proc.topic)
	defer func() {
		// this instruction should be called last as to release hanging go routines
		close(proc.chanClose)
	}()

	proc.cancel()
	return nil
}

// IsInterfaceNil returns true if there is no value under the interface
func (proc *trieNodeChunksProcessor) IsInterfaceNil() bool {
	return proc == nil
}
