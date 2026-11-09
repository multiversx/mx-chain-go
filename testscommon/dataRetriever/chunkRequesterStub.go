package dataRetriever

import "github.com/multiversx/mx-chain-core-go/core"

// ChunkRequesterStub -
type ChunkRequesterStub struct {
	RequesterStub
	RequestDataFromReferenceAndChunkCalled         func(reference []byte, chunkIndex uint32) error
	RequestDataFromReferenceAndChunkFromPeerCalled func(reference []byte, chunkIndex uint32, peer core.PeerID) error
}

// RequestDataFromReferenceAndChunkFromPeer -
func (stub *ChunkRequesterStub) RequestDataFromReferenceAndChunkFromPeer(reference []byte, chunkIndex uint32, peer core.PeerID) error {
	if stub.RequestDataFromReferenceAndChunkFromPeerCalled != nil {
		return stub.RequestDataFromReferenceAndChunkFromPeerCalled(reference, chunkIndex, peer)
	}
	return nil
}

// RequestDataFromReferenceAndChunk -
func (stub *ChunkRequesterStub) RequestDataFromReferenceAndChunk(reference []byte, chunkIndex uint32) error {
	if stub.RequestDataFromReferenceAndChunkCalled != nil {
		return stub.RequestDataFromReferenceAndChunkCalled(reference, chunkIndex)
	}
	return nil
}
