package consensus

// InvalidSignersCacheMock -
type InvalidSignersCacheMock struct {
	AddInvalidSignersCalled        func(headerHash []byte, invalidSigners []byte, invalidPublicKeys []string)
	CheckKnownInvalidSignersCalled func(headerHash []byte, invalidSigners []byte) bool
	IsKnownInvalidSignerCalled     func(headerHash []byte, pubKey string) bool
	ResetCalled                    func()
}

// AddInvalidSigners -
func (mock *InvalidSignersCacheMock) AddInvalidSigners(headerHash []byte, invalidSigners []byte, invalidPublicKeys []string) {
	if mock.AddInvalidSignersCalled != nil {
		mock.AddInvalidSignersCalled(headerHash, invalidSigners, invalidPublicKeys)
	}
}

// CheckKnownInvalidSigners -
func (mock *InvalidSignersCacheMock) CheckKnownInvalidSigners(headerHash []byte, invalidSigners []byte) bool {
	if mock.CheckKnownInvalidSignersCalled != nil {
		return mock.CheckKnownInvalidSignersCalled(headerHash, invalidSigners)
	}
	return false
}

// IsKnownInvalidSigner -
func (mock *InvalidSignersCacheMock) IsKnownInvalidSigner(headerHash []byte, pubKey string) bool {
	if mock.IsKnownInvalidSignerCalled != nil {
		return mock.IsKnownInvalidSignerCalled(headerHash, pubKey)
	}
	return false
}

// Reset -
func (mock *InvalidSignersCacheMock) Reset() {
	if mock.ResetCalled != nil {
		mock.ResetCalled()
	}
}

// IsInterfaceNil -
func (mock *InvalidSignersCacheMock) IsInterfaceNil() bool {
	return mock == nil
}
