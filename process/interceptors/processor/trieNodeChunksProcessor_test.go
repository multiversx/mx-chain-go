package processor

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data/batch"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/multiversx/mx-chain-go/p2p"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/mock"
	"github.com/multiversx/mx-chain-go/testscommon"
	"github.com/multiversx/mx-chain-go/testscommon/cache"
	"github.com/multiversx/mx-chain-go/testscommon/hashingMocks"
)

const chunkSize = core.MaxBufferSizeToSendTrieNodes

var reference = bytes.Repeat([]byte{1}, 32)

type peerRecorder struct {
	mut   sync.Mutex
	peers []core.PeerID
}

func (rec *peerRecorder) add(peer core.PeerID) {
	rec.mut.Lock()
	rec.peers = append(rec.peers, peer)
	rec.mut.Unlock()
}

func (rec *peerRecorder) get() []core.PeerID {
	rec.mut.Lock()
	defer rec.mut.Unlock()

	return append([]core.PeerID(nil), rec.peers...)
}

type chunkRequest struct {
	peer       core.PeerID
	hash       string
	chunkIndex uint32
}

type requestRecorder struct {
	mut      sync.Mutex
	requests []chunkRequest
}

func (rec *requestRecorder) stub() *testscommon.RequestHandlerStub {
	return &testscommon.RequestHandlerStub{
		RequestTrieNodeFromPeerCalled: func(peer core.PeerID, requestHash []byte, topic string, chunkIndex uint32) {
			rec.mut.Lock()
			rec.requests = append(rec.requests, chunkRequest{peer: peer, hash: string(requestHash), chunkIndex: chunkIndex})
			rec.mut.Unlock()
		},
	}
}

func (rec *requestRecorder) get() []chunkRequest {
	rec.mut.Lock()
	defer rec.mut.Unlock()

	return append([]chunkRequest(nil), rec.requests...)
}

// buildChunks builds numChunks chunks shaped as the resolver sends them, the last one 10 bytes long
func buildChunks(numChunks int, fill byte) [][]byte {
	chunks := make([][]byte, 0, numChunks)
	for i := 0; i < numChunks-1; i++ {
		chunks = append(chunks, bytes.Repeat([]byte{fill + byte(i)}, chunkSize))
	}

	return append(chunks, bytes.Repeat([]byte{fill + byte(numChunks)}, 10))
}

func referenceOf(chunks [][]byte) []byte {
	return (&hashingMocks.HasherMock{}).Compute(string(bytes.Join(chunks, nil)))
}

func chunkBatch(ref []byte, chunkIndex uint32, maxChunks uint32, data []byte) *batch.Batch {
	return &batch.Batch{
		Data:       [][]byte{data},
		Reference:  ref,
		ChunkIndex: chunkIndex,
		MaxChunks:  maxChunks,
	}
}

func createMockWhiteLister(isWhiteListed bool) process.WhiteListHandler {
	return &testscommon.WhiteListHandlerStub{
		IsWhiteListedAtLeastOneCalled: func(identifiers [][]byte) bool {
			return isWhiteListed
		},
	}
}

func createMockTrieNodesChunksProcessorArgs() TrieNodesChunksProcessorArgs {
	return TrieNodesChunksProcessorArgs{
		Hasher:                 &hashingMocks.HasherMock{},
		ChunksCacher:           cache.NewCacherMock(),
		RequestInterval:        time.Hour,
		RequestHandler:         &testscommon.RequestHandlerStub{},
		AntifloodHandler:       &mock.P2PAntifloodHandlerStub{},
		Topic:                  "topic",
		MaxAllowedChunks:       3,
		ChunkInactivityTimeout: 10 * time.Second,
	}
}

func createMockArgsWithRecorders() (TrieNodesChunksProcessorArgs, *peerRecorder, *requestRecorder) {
	blacklisted := &peerRecorder{}
	requests := &requestRecorder{}
	args := createMockTrieNodesChunksProcessorArgs()
	args.AntifloodHandler = &mock.P2PAntifloodHandlerStub{
		BlacklistPeerCalled: func(peer core.PeerID, reason string, duration time.Duration) {
			blacklisted.add(peer)
		},
	}
	args.RequestHandler = requests.stub()

	return args, blacklisted, requests
}

func send(t *testing.T, tncp *trieNodeChunksProcessor, b *batch.Batch, peer core.PeerID) process.CheckedChunkResult {
	result, err := tncp.CheckBatch(b, createMockWhiteLister(true), p2p.Direct, peer)
	require.Nil(t, err)
	assert.True(t, result.IsChunk)

	return result
}

func sendChunks(t *testing.T, tncp *trieNodeChunksProcessor, ref []byte, chunks [][]byte, indexes []uint32, peer core.PeerID) process.CheckedChunkResult {
	var result process.CheckedChunkResult
	for _, idx := range indexes {
		result = send(t, tncp, chunkBatch(ref, idx, uint32(len(chunks)), chunks[idx]), peer)
	}

	return result
}

func TestNewTrieNodeChunksProcessor_NilHasher(t *testing.T) {
	t.Parallel()

	args := createMockTrieNodesChunksProcessorArgs()
	args.Hasher = nil
	tncp, err := NewTrieNodeChunksProcessor(args)
	assert.True(t, check.IfNil(tncp))
	assert.True(t, errors.Is(err, process.ErrNilHasher))
}

func TestNewTrieNodeChunksProcessor_NilCacher(t *testing.T) {
	t.Parallel()

	args := createMockTrieNodesChunksProcessorArgs()
	args.ChunksCacher = nil
	tncp, err := NewTrieNodeChunksProcessor(args)
	assert.True(t, check.IfNil(tncp))
	assert.True(t, errors.Is(err, process.ErrNilCacher))
}

func TestNewTrieNodeChunksProcessor_InvalidInterval(t *testing.T) {
	t.Parallel()

	args := createMockTrieNodesChunksProcessorArgs()
	args.RequestInterval = minimumRequestTimeInterval - time.Nanosecond
	tncp, err := NewTrieNodeChunksProcessor(args)
	assert.True(t, check.IfNil(tncp))
	assert.True(t, errors.Is(err, process.ErrInvalidValue))
}

func TestNewTrieNodeChunksProcessor_NilRequestHandler(t *testing.T) {
	t.Parallel()

	args := createMockTrieNodesChunksProcessorArgs()
	args.RequestHandler = nil
	tncp, err := NewTrieNodeChunksProcessor(args)
	assert.True(t, check.IfNil(tncp))
	assert.True(t, errors.Is(err, process.ErrNilRequestHandler))
}

func TestNewTrieNodeChunksProcessor_NilAntifloodHandler(t *testing.T) {
	t.Parallel()

	args := createMockTrieNodesChunksProcessorArgs()
	args.AntifloodHandler = nil
	tncp, err := NewTrieNodeChunksProcessor(args)
	assert.True(t, check.IfNil(tncp))
	assert.True(t, errors.Is(err, process.ErrNilAntifloodHandler))
}

func TestNewTrieNodeChunksProcessor_EmptyTopic(t *testing.T) {
	t.Parallel()

	args := createMockTrieNodesChunksProcessorArgs()
	args.Topic = ""
	tncp, err := NewTrieNodeChunksProcessor(args)
	assert.True(t, check.IfNil(tncp))
	assert.True(t, errors.Is(err, process.ErrEmptyTopic))
}

func TestNewTrieNodeChunksProcessor_InvalidMaxAllowedChunks(t *testing.T) {
	t.Parallel()

	args := createMockTrieNodesChunksProcessorArgs()
	args.MaxAllowedChunks = 1
	tncp, err := NewTrieNodeChunksProcessor(args)
	assert.True(t, check.IfNil(tncp))
	assert.True(t, errors.Is(err, process.ErrInvalidValue))
}

func TestNewTrieNodeChunksProcessor_InvalidChunkInactivityTimeout(t *testing.T) {
	t.Parallel()

	args := createMockTrieNodesChunksProcessorArgs()
	args.ChunkInactivityTimeout = 0
	tncp, err := NewTrieNodeChunksProcessor(args)
	assert.True(t, check.IfNil(tncp))
	assert.True(t, errors.Is(err, process.ErrInvalidValue))
}

func TestNewTrieNodeChunksProcessor_ShouldWork(t *testing.T) {
	t.Parallel()

	args := createMockTrieNodesChunksProcessorArgs()
	tncp, err := NewTrieNodeChunksProcessor(args)
	assert.False(t, check.IfNil(tncp))
	assert.Nil(t, err)

	_ = tncp.Close()
}

func TestTrieNodeChunksProcessor_CheckBatchInvalidBatch(t *testing.T) {
	t.Parallel()

	args, blacklisted, _ := createMockArgsWithRecorders()
	tncp, _ := NewTrieNodeChunksProcessor(args)
	notAChunk := process.CheckedChunkResult{}

	t.Run("max chunks below 2 is not a chunk", func(t *testing.T) {
		result, err := tncp.CheckBatch(chunkBatch(reference, 0, 1, []byte("buff")), createMockWhiteLister(true), p2p.Direct, "peer")
		assert.Nil(t, err)
		assert.Equal(t, notAChunk, result)
	})
	t.Run("max chunks above the limit", func(t *testing.T) {
		result, err := tncp.CheckBatch(chunkBatch(reference, 0, args.MaxAllowedChunks+1, []byte("buff")), createMockWhiteLister(true), p2p.Direct, "peer")
		assert.True(t, errors.Is(err, process.ErrInvalidValue))
		assert.Equal(t, notAChunk, result)
	})
	t.Run("reference of the wrong size", func(t *testing.T) {
		result, err := tncp.CheckBatch(chunkBatch([]byte("short"), 0, 2, []byte("buff")), createMockWhiteLister(true), p2p.Direct, "peer")
		assert.Equal(t, process.ErrIncompatibleReference, err)
		assert.Equal(t, notAChunk, result)
	})
	t.Run("more than one data element is not a chunk", func(t *testing.T) {
		b := chunkBatch(reference, 0, 2, []byte("buff"))
		b.Data = append(b.Data, []byte("buff2"))
		result, err := tncp.CheckBatch(b, createMockWhiteLister(true), p2p.Direct, "peer")
		assert.Nil(t, err)
		assert.Equal(t, notAChunk, result)
	})
	t.Run("nil whitelist handler", func(t *testing.T) {
		result, err := tncp.CheckBatch(chunkBatch(reference, 0, 2, []byte("buff")), nil, p2p.Direct, "peer")
		assert.Equal(t, process.ErrNilWhiteListHandler, err)
		assert.Equal(t, notAChunk, result)
	})
	t.Run("not whitelisted", func(t *testing.T) {
		chunks := buildChunks(2, 1)
		result, err := tncp.CheckBatch(chunkBatch(reference, 0, 2, chunks[0]), createMockWhiteLister(false), p2p.Direct, "peer")
		assert.Equal(t, process.ErrTrieNodeIsNotWhitelisted, err)
		assert.Equal(t, notAChunk, result)
	})

	assert.Empty(t, blacklisted.get())
	assert.Equal(t, 0, args.ChunksCacher.Len())
	_ = tncp.Close()
}

func TestTrieNodeChunksProcessor_CheckBatchRejectsAndBlacklistsMalformedChunks(t *testing.T) {
	t.Parallel()

	chunks := buildChunks(3, 1)
	ref := referenceOf(chunks)
	testCases := []struct {
		name            string
		batch           *batch.Batch
		broadcastMethod p2p.BroadcastMethod
	}{
		{name: "broadcast chunk", batch: chunkBatch(ref, 0, 3, chunks[0]), broadcastMethod: p2p.Broadcast},
		{name: "chunk index out of range", batch: chunkBatch(ref, 3, 3, chunks[2]), broadcastMethod: p2p.Direct},
		{name: "undersized middle chunk", batch: chunkBatch(ref, 1, 3, chunks[1][:chunkSize-1]), broadcastMethod: p2p.Direct},
		{name: "oversized middle chunk", batch: chunkBatch(ref, 1, 3, append(chunks[1], 1)), broadcastMethod: p2p.Direct},
		{name: "empty last chunk", batch: chunkBatch(ref, 2, 3, []byte{}), broadcastMethod: p2p.Direct},
		{name: "oversized last chunk", batch: chunkBatch(ref, 2, 3, append(chunks[0], 1)), broadcastMethod: p2p.Direct},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			args, blacklisted, _ := createMockArgsWithRecorders()
			tncp, _ := NewTrieNodeChunksProcessor(args)

			result, err := tncp.CheckBatch(tc.batch, createMockWhiteLister(true), tc.broadcastMethod, "X")
			assert.True(t, errors.Is(err, process.ErrInvalidValue))
			assert.Equal(t, process.CheckedChunkResult{}, result)
			assert.Equal(t, []core.PeerID{"X"}, blacklisted.get())
			assert.Equal(t, 0, args.ChunksCacher.Len())
			_ = tncp.Close()
		})
	}
}

func TestTrieNodeChunksProcessor_CorrectSingleResponder(t *testing.T) {
	t.Parallel()

	args, blacklisted, requests := createMockArgsWithRecorders()
	tncp, _ := NewTrieNodeChunksProcessor(args)
	chunks := buildChunks(3, 1)
	ref := referenceOf(chunks)

	result := sendChunks(t, tncp, ref, chunks, []uint32{0}, "A")
	assert.False(t, result.HaveAllChunks)
	assert.Equal(t, 1, args.ChunksCacher.Len())

	tncp.doRequests(context.Background())
	assert.Equal(t, []chunkRequest{
		{peer: "A", hash: string(ref), chunkIndex: 1},
		{peer: "A", hash: string(ref), chunkIndex: 2},
	}, requests.get())

	result = sendChunks(t, tncp, ref, chunks, []uint32{1, 2}, "A")
	assert.True(t, result.HaveAllChunks)
	assert.Equal(t, bytes.Join(chunks, nil), result.CompleteBuffer)
	assert.Equal(t, 0, args.ChunksCacher.Len())
	assert.Empty(t, blacklisted.get())

	tncp.MarkVerified(nil, p2p.Direct) // for coverage only
	_ = tncp.Close()
}

func TestTrieNodeChunksProcessor_SeveralRespondersShareContentAndAreAllAsked(t *testing.T) {
	t.Parallel()

	args, _, requests := createMockArgsWithRecorders()
	tncp, _ := NewTrieNodeChunksProcessor(args)
	chunks := buildChunks(3, 1)
	ref := referenceOf(chunks)

	for _, peer := range []core.PeerID{"A", "B", "C"} {
		sendChunks(t, tncp, ref, chunks, []uint32{0}, peer)
	}

	state, found := tncp.getState(ref)
	require.True(t, found)
	assert.Equal(t, 3, state.numClaimSets())
	assert.Equal(t, chunkSize, state.size)

	tncp.doRequests(context.Background())
	sent := requests.get()
	assert.Equal(t, 6, len(sent))
	for _, peer := range []core.PeerID{"A", "B", "C"} {
		assert.Contains(t, sent, chunkRequest{peer: peer, hash: string(ref), chunkIndex: 1})
		assert.Contains(t, sent, chunkRequest{peer: peer, hash: string(ref), chunkIndex: 2})
	}

	result := sendChunks(t, tncp, ref, chunks, []uint32{1, 2}, "B")
	assert.True(t, result.HaveAllChunks)
	assert.Equal(t, 0, args.ChunksCacher.Len())
	_ = tncp.Close()
}

func TestTrieNodeChunksProcessor_IncorrectFirstChunkDoesNotBlockTheCorrectResponder(t *testing.T) {
	t.Parallel()

	args, blacklisted, _ := createMockArgsWithRecorders()
	tncp, _ := NewTrieNodeChunksProcessor(args)
	chunks := buildChunks(3, 1)
	incorrectChunks := buildChunks(3, 100)
	ref := referenceOf(chunks)

	send(t, tncp, chunkBatch(ref, 0, 3, incorrectChunks[0]), "X")
	sendChunks(t, tncp, ref, chunks, []uint32{0, 1}, "A")
	send(t, tncp, chunkBatch(ref, 0, 3, incorrectChunks[0]), "X")
	assert.Empty(t, blacklisted.get())

	result := sendChunks(t, tncp, ref, chunks, []uint32{2}, "A")
	assert.True(t, result.HaveAllChunks)
	assert.Equal(t, bytes.Join(chunks, nil), result.CompleteBuffer)
	assert.Equal(t, 0, args.ChunksCacher.Len())
	assert.Equal(t, []core.PeerID{"X"}, blacklisted.get())
	_ = tncp.Close()
}

func TestTrieNodeChunksProcessor_PeerSendingCorrectThenIncorrectChunks(t *testing.T) {
	t.Parallel()

	chunks := buildChunks(3, 1)
	incorrectChunks := buildChunks(3, 100)
	ref := referenceOf(chunks)

	t.Run("set with an incorrect chunk stays incomplete, blacklisted at delivery", func(t *testing.T) {
		t.Parallel()

		args, blacklisted, _ := createMockArgsWithRecorders()
		tncp, _ := NewTrieNodeChunksProcessor(args)

		sendChunks(t, tncp, ref, chunks, []uint32{0}, "X")
		sendChunks(t, tncp, ref, chunks, []uint32{0}, "A")
		send(t, tncp, chunkBatch(ref, 1, 3, incorrectChunks[1]), "X")
		result := sendChunks(t, tncp, ref, chunks, []uint32{1, 2}, "A")

		assert.True(t, result.HaveAllChunks)
		assert.Equal(t, bytes.Join(chunks, nil), result.CompleteBuffer)
		assert.Equal(t, []core.PeerID{"X"}, blacklisted.get())
		_ = tncp.Close()
	})
	t.Run("set with an incorrect chunk completes to a wrong hash, blacklisted at once", func(t *testing.T) {
		t.Parallel()

		args, blacklisted, _ := createMockArgsWithRecorders()
		tncp, _ := NewTrieNodeChunksProcessor(args)

		sendChunks(t, tncp, ref, chunks, []uint32{0}, "A")
		sendChunks(t, tncp, ref, chunks, []uint32{0, 2}, "X")
		result := send(t, tncp, chunkBatch(ref, 1, 3, incorrectChunks[1]), "X")

		assert.False(t, result.HaveAllChunks)
		assert.Equal(t, []core.PeerID{"X"}, blacklisted.get())
		state, found := tncp.getState(ref)
		require.True(t, found)
		assert.Equal(t, 1, state.numClaimSets())
		assert.True(t, state.hasClaimSet("A"))
		assert.Equal(t, chunkSize, state.size)

		result = sendChunks(t, tncp, ref, chunks, []uint32{1, 2}, "A")
		assert.True(t, result.HaveAllChunks)
		assert.Equal(t, 0, args.ChunksCacher.Len())
		_ = tncp.Close()
	})
}

func TestTrieNodeChunksProcessor_WrongMaxChunksIsNeverMerged(t *testing.T) {
	t.Parallel()

	chunks := buildChunks(3, 1)
	ref := referenceOf(chunks)

	t.Run("complete set with wrong chunk count fails its own hash", func(t *testing.T) {
		t.Parallel()

		args, blacklisted, _ := createMockArgsWithRecorders()
		tncp, _ := NewTrieNodeChunksProcessor(args)

		sendChunks(t, tncp, ref, chunks, []uint32{0, 1}, "A")
		send(t, tncp, chunkBatch(ref, 0, 2, chunks[0]), "X")
		result := send(t, tncp, chunkBatch(ref, 1, 2, chunks[2]), "X")
		assert.False(t, result.HaveAllChunks)
		assert.Equal(t, []core.PeerID{"X"}, blacklisted.get())

		result = sendChunks(t, tncp, ref, chunks, []uint32{2}, "A")
		assert.True(t, result.HaveAllChunks)
		assert.Equal(t, bytes.Join(chunks, nil), result.CompleteBuffer)
		_ = tncp.Close()
	})
	t.Run("incomplete set with wrong chunk count is blacklisted at delivery", func(t *testing.T) {
		t.Parallel()

		args, blacklisted, _ := createMockArgsWithRecorders()
		tncp, _ := NewTrieNodeChunksProcessor(args)

		send(t, tncp, chunkBatch(ref, 0, 2, chunks[0]), "X")
		result := sendChunks(t, tncp, ref, chunks, []uint32{0, 1, 2}, "A")
		assert.True(t, result.HaveAllChunks)
		assert.Equal(t, []core.PeerID{"X"}, blacklisted.get())
		assert.Equal(t, 0, args.ChunksCacher.Len())
		_ = tncp.Close()
	})
}

func TestTrieNodeChunksProcessor_SelfContradictingPeerIsDropped(t *testing.T) {
	t.Parallel()

	chunks := buildChunks(3, 1)
	incorrectChunks := buildChunks(3, 100)
	ref := referenceOf(chunks)

	t.Run("different bytes for the same index", func(t *testing.T) {
		t.Parallel()

		args, blacklisted, _ := createMockArgsWithRecorders()
		tncp, _ := NewTrieNodeChunksProcessor(args)

		sendChunks(t, tncp, ref, chunks, []uint32{0}, "A")
		sendChunks(t, tncp, ref, chunks, []uint32{0, 1}, "X")
		sendChunks(t, tncp, ref, chunks, []uint32{1}, "X") // the same chunk twice is fine
		assert.Empty(t, blacklisted.get())

		send(t, tncp, chunkBatch(ref, 1, 3, incorrectChunks[1]), "X")
		assert.Equal(t, []core.PeerID{"X"}, blacklisted.get())
		state, found := tncp.getState(ref)
		require.True(t, found)
		assert.Equal(t, []core.PeerID{"A"}, state.peers())
		assert.Equal(t, chunkSize, state.size)
		_ = tncp.Close()
	})
	t.Run("different chunk count for the same reference", func(t *testing.T) {
		t.Parallel()

		args, blacklisted, _ := createMockArgsWithRecorders()
		tncp, _ := NewTrieNodeChunksProcessor(args)

		sendChunks(t, tncp, ref, chunks, []uint32{0}, "X")
		send(t, tncp, chunkBatch(ref, 1, 2, chunks[2]), "X")
		assert.Equal(t, []core.PeerID{"X"}, blacklisted.get())
		assert.Equal(t, 0, args.ChunksCacher.Len())
		_ = tncp.Close()
	})
}

func ageClaimSet(t *testing.T, tncp *trieNodeChunksProcessor, ref []byte, peer core.PeerID, age time.Duration) {
	state, found := tncp.getState(ref)
	require.True(t, found)
	set, found := state.claims[peer]
	require.True(t, found)
	set.lastUpdated = set.lastUpdated.Add(-age)
}

func TestTrieNodeChunksProcessor_FullTableAdmitsNewcomerByEvictingTheWeakestIdle(t *testing.T) {
	t.Parallel()

	args, _, _ := createMockArgsWithRecorders()
	args.MaxAllowedChunks = 4
	tncp, _ := NewTrieNodeChunksProcessor(args)
	chunks := buildChunks(4, 1)
	ref := referenceOf(chunks)

	claims := []struct {
		numChunks int
		age       time.Duration
	}{
		{numChunks: 3, age: 6 * args.RequestInterval},
		{numChunks: 1, age: 0},
		{numChunks: 2, age: 4 * args.RequestInterval},
		{numChunks: 2, age: 5 * args.RequestInterval},
	}
	for i, claim := range claims {
		peer := core.PeerID("X" + string(rune('0'+i)))
		incorrectChunks := buildChunks(4, byte(50+10*i))
		for idx := 0; idx < claim.numChunks; idx++ {
			send(t, tncp, chunkBatch(ref, uint32(idx), 4, incorrectChunks[idx]), peer)
		}
		ageClaimSet(t, tncp, ref, peer, claim.age)
	}

	sendChunks(t, tncp, ref, chunks, []uint32{1}, "A")
	state, found := tncp.getState(ref)
	require.True(t, found)
	assert.Equal(t, maxClaimSetsPerReference, state.numClaimSets())
	assert.True(t, state.hasClaimSet("A"))
	assert.True(t, state.hasClaimSet("X1"), "a recent set must stay")
	assert.True(t, state.hasClaimSet("X0"))
	assert.True(t, state.hasClaimSet("X2"))
	assert.False(t, state.hasClaimSet("X3"), "the oldest idle set with the fewest chunks is evicted")

	result := sendChunks(t, tncp, ref, chunks, []uint32{0, 2, 3}, "A")
	assert.True(t, result.HaveAllChunks)
	assert.Equal(t, 0, args.ChunksCacher.Len())
	_ = tncp.Close()
}

func TestTrieNodeChunksProcessor_FullTableOfRecentClaimsDropsTheNewcomer(t *testing.T) {
	t.Parallel()

	args, blacklisted, _ := createMockArgsWithRecorders()
	tncp, _ := NewTrieNodeChunksProcessor(args)
	chunks := buildChunks(3, 1)
	ref := referenceOf(chunks)

	for i := 0; i < maxClaimSetsPerReference; i++ {
		incorrectChunks := buildChunks(3, byte(50+10*i))
		send(t, tncp, chunkBatch(ref, 0, 3, incorrectChunks[0]), core.PeerID("X"+string(rune('0'+i))))
	}
	ageClaimSet(t, tncp, ref, "X0", args.RequestInterval*5/2)

	result := sendChunks(t, tncp, ref, chunks, []uint32{0}, "A")
	assert.False(t, result.HaveAllChunks)
	state, found := tncp.getState(ref)
	require.True(t, found)
	assert.Equal(t, maxClaimSetsPerReference, state.numClaimSets())
	assert.False(t, state.hasClaimSet("A"))
	assert.True(t, state.hasClaimSet("X0"))
	assert.Empty(t, blacklisted.get())

	ageClaimSet(t, tncp, ref, "X0", args.RequestInterval)
	sendChunks(t, tncp, ref, chunks, []uint32{0}, "A")
	state, _ = tncp.getState(ref)
	assert.True(t, state.hasClaimSet("A"))
	assert.False(t, state.hasClaimSet("X0"))
	_ = tncp.Close()
}

func TestTrieNodeChunksProcessor_NewPeersSendingOnlyTheLastChunkDoNotBlockTheCorrectResponder(t *testing.T) {
	t.Parallel()

	args, blacklisted, _ := createMockArgsWithRecorders()
	args.MaxAllowedChunks = 5
	tncp, _ := NewTrieNodeChunksProcessor(args)
	chunks := buildChunks(5, 1)
	ref := referenceOf(chunks)

	for i := 0; i < maxClaimSetsPerReference-1; i++ {
		incorrectChunks := buildChunks(5, byte(50+10*i))
		sendChunks(t, tncp, ref, incorrectChunks, []uint32{0, 1, 2, 3}, core.PeerID("X"+string(rune('0'+i))))
	}

	result := sendChunks(t, tncp, ref, chunks, []uint32{0}, "A")
	for i := uint32(1); i < 5; i++ {
		newPeer := core.PeerID("Y" + string(rune('0'+i)))
		send(t, tncp, chunkBatch(ref, 4, 5, []byte{1}), newPeer)
		result = sendChunks(t, tncp, ref, chunks, []uint32{i}, "A")
	}

	assert.True(t, result.HaveAllChunks)
	assert.Equal(t, bytes.Join(chunks, nil), result.CompleteBuffer)
	assert.ElementsMatch(t, []core.PeerID{"X0", "X1", "X2"}, blacklisted.get())
	_ = tncp.Close()
}

func TestTrieNodeChunksProcessor_SilentResponderDoesNotDelayTheOthers(t *testing.T) {
	t.Parallel()

	args, blacklisted, _ := createMockArgsWithRecorders()
	tncp, _ := NewTrieNodeChunksProcessor(args)
	chunks := buildChunks(3, 1)
	ref := referenceOf(chunks)

	sendChunks(t, tncp, ref, chunks, []uint32{0}, "silent")
	sendChunks(t, tncp, ref, chunks, []uint32{0}, "B")
	result := sendChunks(t, tncp, ref, chunks, []uint32{1, 2}, "B")

	assert.True(t, result.HaveAllChunks)
	assert.Equal(t, 0, args.ChunksCacher.Len())
	assert.Empty(t, blacklisted.get())
	_ = tncp.Close()
}

func TestTrieNodeChunksProcessor_InactiveClaimsAndDeliveredMarksExpire(t *testing.T) {
	t.Parallel()

	args, _, requests := createMockArgsWithRecorders()
	args.ChunkInactivityTimeout = 50 * time.Millisecond
	tncp, _ := NewTrieNodeChunksProcessor(args)
	chunks := buildChunks(3, 1)
	ref := referenceOf(chunks)

	sendChunks(t, tncp, ref, chunks, []uint32{0}, "A")
	time.Sleep(2 * args.ChunkInactivityTimeout)
	tncp.doRequests(context.Background())
	assert.Equal(t, 0, args.ChunksCacher.Len())
	assert.Empty(t, requests.get())

	result := sendChunks(t, tncp, ref, chunks, []uint32{0, 1, 2}, "A")
	assert.True(t, result.HaveAllChunks)
	assert.Contains(t, tncp.delivered, string(ref))

	result = sendChunks(t, tncp, ref, chunks, []uint32{1}, "B") // late chunk for a delivered node
	assert.False(t, result.HaveAllChunks)
	assert.Equal(t, 0, args.ChunksCacher.Len())

	time.Sleep(2 * args.ChunkInactivityTimeout)
	tncp.doRequests(context.Background())
	assert.Empty(t, tncp.delivered)
	_ = tncp.Close()
}

func TestTrieNodeChunksProcessor_AnyChunkIndexStartsAClaimSet(t *testing.T) {
	t.Parallel()

	args, _, requests := createMockArgsWithRecorders()
	tncp, _ := NewTrieNodeChunksProcessor(args)
	chunks := buildChunks(3, 1)
	ref := referenceOf(chunks)

	tncp.chunksCacher.Put(tncp.cacheKey(ref), "wrong object", 0)
	result := sendChunks(t, tncp, ref, chunks, []uint32{1}, "A")
	assert.False(t, result.HaveAllChunks)
	assert.Equal(t, 1, args.ChunksCacher.Len())

	tncp.doRequests(context.Background())
	assert.Equal(t, []chunkRequest{
		{peer: "A", hash: string(ref), chunkIndex: 0},
		{peer: "A", hash: string(ref), chunkIndex: 2},
	}, requests.get())
	_ = tncp.Close()
}

func TestTrieNodeChunksProcessor_RequestsRunOnTheInterval(t *testing.T) {
	t.Parallel()

	args, _, requests := createMockArgsWithRecorders()
	args.RequestInterval = minimumRequestTimeInterval
	tncp, _ := NewTrieNodeChunksProcessor(args)
	chunks := buildChunks(3, 1)
	ref := referenceOf(chunks)

	sendChunks(t, tncp, ref, chunks, []uint32{0}, "A")
	time.Sleep(3 * minimumRequestTimeInterval)

	sent := requests.get()
	assert.True(t, len(sent) >= 2)
	for _, req := range sent {
		assert.Equal(t, core.PeerID("A"), req.peer)
		assert.Equal(t, string(ref), req.hash)
		assert.True(t, req.chunkIndex == 1 || req.chunkIndex == 2)
	}
	_ = tncp.Close()
}

func TestTrieNodeChunksProcessor_StreamingResponderIsNotAskedAgain(t *testing.T) {
	t.Parallel()

	args, _, requests := createMockArgsWithRecorders()
	args.ChunkInactivityTimeout = 2 * args.RequestInterval
	tncp, _ := NewTrieNodeChunksProcessor(args)
	chunks := buildChunks(3, 1)
	ref := referenceOf(chunks)

	sendChunks(t, tncp, ref, chunks, []uint32{0}, "A")
	tncp.doRequests(context.Background())
	assert.Equal(t, 2, len(requests.get()))

	sendChunks(t, tncp, ref, chunks, []uint32{1}, "A")
	tncp.doRequests(context.Background())
	assert.Equal(t, 2, len(requests.get()))

	state, found := tncp.getState(ref)
	require.True(t, found)
	state.claims["A"].lastUpdated = time.Now().Add(-args.RequestInterval) // idle for one interval
	tncp.doRequests(context.Background())
	assert.Equal(t, []chunkRequest{
		{peer: "A", hash: string(ref), chunkIndex: 1},
		{peer: "A", hash: string(ref), chunkIndex: 2},
		{peer: "A", hash: string(ref), chunkIndex: 2},
	}, requests.get())
	_ = tncp.Close()
}

func TestTrieNodeChunksProcessor_ProcessorsSharingTheCacheKeepToTheirOwnTopic(t *testing.T) {
	t.Parallel()

	argsA, _, requestsA := createMockArgsWithRecorders()
	argsA.Topic = "topicA"
	argsB, _, requestsB := createMockArgsWithRecorders()
	argsB.Topic = "topicB"
	argsB.ChunksCacher = argsA.ChunksCacher
	tncpA, _ := NewTrieNodeChunksProcessor(argsA)
	tncpB, _ := NewTrieNodeChunksProcessor(argsB)
	chunksA := buildChunks(3, 1)
	refA := referenceOf(chunksA)
	chunksB := buildChunks(2, 50)
	refB := referenceOf(chunksB)

	sendChunks(t, tncpA, refA, chunksA, []uint32{0}, "A")
	sendChunks(t, tncpB, refB, chunksB, []uint32{0}, "B")
	assert.Equal(t, 2, argsA.ChunksCacher.Len())

	tncpA.doRequests(context.Background())
	tncpB.doRequests(context.Background())
	assert.Equal(t, []chunkRequest{
		{peer: "A", hash: string(refA), chunkIndex: 1},
		{peer: "A", hash: string(refA), chunkIndex: 2},
	}, requestsA.get())
	assert.Equal(t, []chunkRequest{{peer: "B", hash: string(refB), chunkIndex: 1}}, requestsB.get())

	result := sendChunks(t, tncpA, refA, chunksA, []uint32{1, 2}, "A")
	assert.True(t, result.HaveAllChunks)
	assert.Equal(t, 1, argsA.ChunksCacher.Len())
	_, found := tncpB.getState(refB)
	assert.True(t, found)
	_ = tncpA.Close()
	_ = tncpB.Close()
}

func TestTrieNodeChunksProcessor_ClaimsAboveTheConfiguredLimitAreDropped(t *testing.T) {
	t.Parallel()

	args, _, requests := createMockArgsWithRecorders()
	tncp, _ := NewTrieNodeChunksProcessor(args)

	state := newReferenceState(reference)
	state.put("A", args.MaxAllowedChunks+1, 0, []byte("buff"))
	tncp.chunksCacher.Put(tncp.cacheKey(reference), state, state.size)

	tncp.doRequests(context.Background())
	assert.Equal(t, 0, args.ChunksCacher.Len())
	assert.Empty(t, requests.get())
	_ = tncp.Close()
}

func TestTrieNodeChunksProcessor_CheckBatchComponentClosed(t *testing.T) {
	t.Parallel()

	args := createMockTrieNodesChunksProcessorArgs()
	tncp, _ := NewTrieNodeChunksProcessor(args)
	_ = tncp.Close()

	chunks := buildChunks(2, 1)
	result, err := tncp.CheckBatch(chunkBatch(referenceOf(chunks), 0, 2, chunks[0]), createMockWhiteLister(true), p2p.Direct, "A")
	assert.Equal(t, process.ErrProcessClosed, err)
	assert.Equal(t, process.CheckedChunkResult{}, result)
}

func TestReferenceState_ContentIsSharedAndReleased(t *testing.T) {
	t.Parallel()

	state := newReferenceState(reference)
	state.put("A", 2, 0, []byte("same"))
	state.put("B", 2, 0, []byte("same"))
	state.put("C", 2, 0, []byte("other"))
	assert.Equal(t, 9, state.size)
	assert.Equal(t, 2, len(state.contents[0]))

	state.remove("A")
	assert.Equal(t, 9, state.size)
	state.remove("B")
	assert.Equal(t, 5, state.size)
	assert.Equal(t, 1, len(state.contents[0]))
	state.remove("C")
	assert.Equal(t, 0, state.size)
	assert.Empty(t, state.contents)
	assert.True(t, state.isEmpty())

	assert.Nil(t, state.assemble("A"))
	assert.Nil(t, state.missing("A"))
}
