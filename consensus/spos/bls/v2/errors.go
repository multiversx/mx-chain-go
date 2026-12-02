package v2

import "errors"

// ErrNilSentSignatureTracker defines the error for setting a nil SentSignatureTracker
var ErrNilSentSignatureTracker = errors.New("nil sent signature tracker")

// ErrTimeOut signals that the time is out
var ErrTimeOut = errors.New("time is out")

// ErrProofAlreadyPropagated signals that the proof was already propagated
var ErrProofAlreadyPropagated = errors.New("proof already propagated")

// ErrValidSignatureFromInvalidSigner signals that a valid signature was received on invalid signers message
var ErrValidSignatureFromInvalidSigner = errors.New("valid signature from invalid sender")

// ErrHeaderHashMismatch signals that header hash does not match
var ErrHeaderHashMismatch = errors.New("header hash does not match")

// ErrNilRoundSyncController signals that a nil round sync controller has been provided
var ErrNilRoundSyncController = errors.New("nil round sync controller")

// ErrTooManyInvalidSigners signals that too many invalid signers were received
var ErrTooManyInvalidSigners = errors.New("too many invalid signers")

// ErrOutOfBoundsInvalidSignersMessage signals that an out of bounds message was received
var ErrOutOfBoundsInvalidSignersMessage = errors.New("out of bounds invalid signers message")

// ErrNilSignatureEvidence signals that a nil signature evidence handler has been provided
var ErrNilSignatureEvidence = errors.New("nil signature evidence handler")

// ErrPublicKeyMismatch signals that the BLS public key in the message does not belong to the transport sender
var ErrPublicKeyMismatch = errors.New("public key does not match the message sender")

// ErrSignerNotInConsensusGroup signals that the signer is not part of the current consensus group
var ErrSignerNotInConsensusGroup = errors.New("signer is not part of the consensus group")

// ErrDuplicatedInvalidSigner signals that an invalid signers message names the same signer more than once
var ErrDuplicatedInvalidSigner = errors.New("duplicated invalid signer")

// ErrSelfReportedInvalidSigner signals that an invalid signers message names its own sender as invalid signer
var ErrSelfReportedInvalidSigner = errors.New("invalid signers message names its own sender")
