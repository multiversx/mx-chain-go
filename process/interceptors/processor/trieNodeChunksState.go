package processor

import (
	"bytes"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
)

type chunkContent struct {
	data []byte
	refs int
}

// claimSet is what one peer sent for one reference. Only the peer's own chunks are ever assembled together.
type claimSet struct {
	maxChunks     uint32
	slots         map[uint32]*chunkContent
	lastUpdated   time.Time
	lastRequested time.Time
}

// referenceState holds the chunks received for one trie node reference: the distinct contents seen per chunk
// index, stored once, and per peer which of them that peer sent
type referenceState struct {
	reference []byte
	contents  map[uint32][]*chunkContent
	claims    map[core.PeerID]*claimSet
	size      int
}

func newReferenceState(reference []byte) *referenceState {
	return &referenceState{
		reference: reference,
		contents:  make(map[uint32][]*chunkContent),
		claims:    make(map[core.PeerID]*claimSet),
	}
}

func (rs *referenceState) hasClaimSet(peer core.PeerID) bool {
	_, found := rs.claims[peer]
	return found
}

func (rs *referenceState) numClaimSets() int {
	return len(rs.claims)
}

func (rs *referenceState) contradicts(peer core.PeerID, maxChunks uint32, chunkIndex uint32, buff []byte) bool {
	set, found := rs.claims[peer]
	if !found {
		return false
	}
	if set.maxChunks != maxChunks {
		return true
	}

	content, found := set.slots[chunkIndex]
	return found && !bytes.Equal(content.data, buff)
}

func (rs *referenceState) put(peer core.PeerID, maxChunks uint32, chunkIndex uint32, buff []byte) {
	set, found := rs.claims[peer]
	if !found {
		set = &claimSet{
			maxChunks: maxChunks,
			slots:     make(map[uint32]*chunkContent),
		}
		rs.claims[peer] = set
	}
	if _, alreadyReceived := set.slots[chunkIndex]; alreadyReceived {
		return
	}

	content := rs.findOrAddContent(chunkIndex, buff)
	content.refs++
	set.slots[chunkIndex] = content
	set.lastUpdated = time.Now()
}

func (rs *referenceState) findOrAddContent(chunkIndex uint32, buff []byte) *chunkContent {
	for _, content := range rs.contents[chunkIndex] {
		if bytes.Equal(content.data, buff) {
			return content
		}
	}

	content := &chunkContent{data: buff}
	rs.contents[chunkIndex] = append(rs.contents[chunkIndex], content)
	rs.size += len(buff)

	return content
}

func (rs *referenceState) remove(peer core.PeerID) {
	set, found := rs.claims[peer]
	if !found {
		return
	}

	for chunkIndex, content := range set.slots {
		content.refs--
		if content.refs == 0 {
			rs.dropContent(chunkIndex, content)
		}
	}
	delete(rs.claims, peer)
}

func (rs *referenceState) dropContent(chunkIndex uint32, content *chunkContent) {
	remaining := make([]*chunkContent, 0, len(rs.contents[chunkIndex]))
	for _, existing := range rs.contents[chunkIndex] {
		if existing != content {
			remaining = append(remaining, existing)
		}
	}
	if len(remaining) == 0 {
		delete(rs.contents, chunkIndex)
	} else {
		rs.contents[chunkIndex] = remaining
	}
	rs.size -= len(content.data)
}

// evictWeakestIdle removes, among the claim sets that received no chunk within the protection window, the one with
// the fewest chunks, the least recently updated one on a tie. It returns false if every claim set is recent.
func (rs *referenceState) evictWeakestIdle(protection time.Duration) bool {
	var weakestPeer core.PeerID
	var weakest *claimSet
	for peer, set := range rs.claims {
		if time.Since(set.lastUpdated) < protection {
			continue
		}
		isWeaker := weakest == nil ||
			len(set.slots) < len(weakest.slots) ||
			len(set.slots) == len(weakest.slots) && set.lastUpdated.Before(weakest.lastUpdated)
		if isWeaker {
			weakestPeer = peer
			weakest = set
		}
	}

	if weakest == nil {
		return false
	}

	rs.remove(weakestPeer)
	return true
}

// assemble returns the peer's chunks concatenated, nil while any is missing
func (rs *referenceState) assemble(peer core.PeerID) []byte {
	set, found := rs.claims[peer]
	if !found || len(set.slots) < int(set.maxChunks) {
		return nil
	}

	totalSize := 0
	for _, content := range set.slots {
		totalSize += len(content.data)
	}
	buff := make([]byte, 0, totalSize)
	for i := uint32(0); i < set.maxChunks; i++ {
		buff = append(buff, set.slots[i].data...)
	}

	return buff
}

func (rs *referenceState) missing(peer core.PeerID) []uint32 {
	set, found := rs.claims[peer]
	if !found {
		return nil
	}

	missing := make([]uint32, 0, int(set.maxChunks)-len(set.slots))
	for i := uint32(0); i < set.maxChunks; i++ {
		if _, received := set.slots[i]; !received {
			missing = append(missing, i)
		}
	}

	return missing
}

// isDueForRequest is true on the first pass and then only after a full interval without a new chunk from the peer,
// so a peer still streaming its chunks is not asked twice
func (rs *referenceState) isDueForRequest(peer core.PeerID, interval time.Duration) bool {
	set, found := rs.claims[peer]
	if !found {
		return false
	}

	return set.lastRequested.IsZero() || time.Since(set.lastUpdated) >= interval
}

func (rs *referenceState) markRequested(peer core.PeerID) {
	set, found := rs.claims[peer]
	if found {
		set.lastRequested = time.Now()
	}
}

func (rs *referenceState) peers() []core.PeerID {
	peers := make([]core.PeerID, 0, len(rs.claims))
	for peer := range rs.claims {
		peers = append(peers, peer)
	}

	return peers
}

// incorrectPeers returns the peers whose chunks cannot belong to the verified node: a different chunk count or, since
// contents are stored once per index, a slot pointing to a different content than the verified peer's
func (rs *referenceState) incorrectPeers(verifiedPeer core.PeerID) []core.PeerID {
	incorrect := make([]core.PeerID, 0)
	verified, found := rs.claims[verifiedPeer]
	if !found {
		return incorrect
	}
	for peer, set := range rs.claims {
		if peer == verifiedPeer {
			continue
		}
		if set.maxChunks != verified.maxChunks {
			incorrect = append(incorrect, peer)
			continue
		}
		for chunkIndex, content := range set.slots {
			if content != verified.slots[chunkIndex] {
				incorrect = append(incorrect, peer)
				break
			}
		}
	}

	return incorrect
}

func (rs *referenceState) prune(inactivityTimeout time.Duration, maxAllowedChunks uint32) bool {
	pruned := false
	for peer, set := range rs.claims {
		isStale := time.Since(set.lastUpdated) > inactivityTimeout
		if isStale || set.maxChunks > maxAllowedChunks {
			rs.remove(peer)
			pruned = true
		}
	}

	return pruned
}

func (rs *referenceState) isEmpty() bool {
	return len(rs.claims) == 0
}
