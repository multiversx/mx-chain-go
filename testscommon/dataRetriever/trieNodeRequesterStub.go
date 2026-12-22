package dataRetriever

import "github.com/multiversx/mx-chain-core-go/core"

type TrieNodeRequesterStub struct {
	RequesterStub
	RequestDataFromHashArrayCalled                 func([][]byte, uint32) error
	RequestDataFromReferenceAndChunkFromPeerCalled func([]byte, uint32, core.PeerID) error
	RequestDataFromHashArrayForRecoveryCalled      func([][]byte, uint32) error
}

func (stub *TrieNodeRequesterStub) RequestDataFromReferenceAndChunkFromPeer(hash []byte, chunk uint32, peer core.PeerID) error {
	if stub.RequestDataFromReferenceAndChunkFromPeerCalled != nil {
		return stub.RequestDataFromReferenceAndChunkFromPeerCalled(hash, chunk, peer)
	}
	return nil
}

func (stub *TrieNodeRequesterStub) RequestDataFromHashArray(hashes [][]byte, epoch uint32) error {
	if stub.RequestDataFromHashArrayCalled != nil {
		return stub.RequestDataFromHashArrayCalled(hashes, epoch)
	}
	return nil
}

func (stub *TrieNodeRequesterStub) RequestDataFromHashArrayForRecovery(hashes [][]byte, epoch uint32) error {
	if stub.RequestDataFromHashArrayForRecoveryCalled != nil {
		return stub.RequestDataFromHashArrayForRecoveryCalled(hashes, epoch)
	}
	return nil
}

func (stub *TrieNodeRequesterStub) IsInterfaceNil() bool {
	return stub == nil
}
