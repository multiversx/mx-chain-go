package processMocks

// HeadersExecutorMock -
type HeadersExecutorMock struct {
	StartExecutionCalled                 func()
	PauseExecutionCalled                 func(fromNonce uint64)
	ResumeExecutionCalled                func()
	GetSignalProcessCompletionChanCalled func() chan uint64
	CloseCalled                          func() error
}

// StartExecution -
func (mock *HeadersExecutorMock) StartExecution() {
	if mock.StartExecutionCalled != nil {
		mock.StartExecutionCalled()
	}
}

// PauseExecution -
func (mock *HeadersExecutorMock) PauseExecution(fromNonce uint64) {
	if mock.PauseExecutionCalled != nil {
		mock.PauseExecutionCalled(fromNonce)
	}
}

// ResumeExecution -
func (mock *HeadersExecutorMock) ResumeExecution() {
	if mock.ResumeExecutionCalled != nil {
		mock.ResumeExecutionCalled()
	}
}

// GetSignalProcessCompletionChan -
func (mock *HeadersExecutorMock) GetSignalProcessCompletionChan() chan uint64 {
	if mock.GetSignalProcessCompletionChanCalled != nil {
		return mock.GetSignalProcessCompletionChanCalled()
	}
	return nil
}

// Close -
func (mock *HeadersExecutorMock) Close() error {
	if mock.CloseCalled != nil {
		return mock.CloseCalled()
	}
	return nil
}

// IsInterfaceNil -
func (mock *HeadersExecutorMock) IsInterfaceNil() bool {
	return mock == nil
}
