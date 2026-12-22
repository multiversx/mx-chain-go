package requestHandlers

// SetRecoveryTrieRequests includes regular peers while checkpoint tries are restored.
func (rrh *resolverRequestHandler) SetRecoveryTrieRequests(enabled bool) {
	rrh.recoveryTrieRequests.Store(enabled)
}

type trieRequester interface {
	HashSliceRequester
	RequestDataFromHashArrayForRecovery(hashes [][]byte, epoch uint32) error
}

type recoveryTrieRequesterAdapter struct {
	trieRequester
}

func (requester *recoveryTrieRequesterAdapter) RequestDataFromHashArray(hashes [][]byte, epoch uint32) error {
	return requester.RequestDataFromHashArrayForRecovery(hashes, epoch)
}

func (requester *recoveryTrieRequesterAdapter) IsInterfaceNil() bool {
	return requester == nil
}
