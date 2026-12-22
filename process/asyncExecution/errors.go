package asyncExecution

import "errors"

// ErrNilHeadersCache signals that a nil headers cache has been provided
var ErrNilHeadersCache = errors.New("nil headers cache")

// ErrNilExecutionTracker signals that a nil execution tracker has been provided
var ErrNilExecutionTracker = errors.New("nil execution tracker")

// ErrNilBlockProcessor signals that a nil block processor has been provided
var ErrNilBlockProcessor = errors.New("nil block processor")

// ErrNilExecutionResult signals that a nil execution result has been provided
var ErrNilExecutionResult = errors.New("nil execution result")

// ErrContextMismatch signals that a block context does not match the current execution state
var ErrContextMismatch = errors.New("block context mismatch with current execution state")

// errExecutionCanceled signals that a block execution was canceled by a pause or close; it is not a block failure
var errExecutionCanceled = errors.New("block execution canceled")
