package middleware

import "errors"

// ErrInvalidMaxNumRequests signals that a provided number of requests is invalid
var ErrInvalidMaxNumRequests = errors.New("max number of requests value is invalid")

// ErrTooManyRequests signals that too many requests were simultaneously received
var ErrTooManyRequests = errors.New("too many requests")

// ErrRequestBodiesBudgetExhausted signals that the request bodies being read already use the whole budget
var ErrRequestBodiesBudgetExhausted = errors.New("too many request bodies in progress")

// ErrHeldResponsesBudgetExhausted signals that the responses being sent already use the whole budget
var ErrHeldResponsesBudgetExhausted = errors.New("too many large responses in progress")
