package asyncExecution

import (
	"context"

	"github.com/multiversx/mx-chain-core-go/data"

	"github.com/multiversx/mx-chain-go/process/asyncExecution/cache"
)

// BlocksCache defines what a block queue should be able to do
type BlocksCache interface {
	GetByNonce(nonce uint64) (cache.HeaderBodyPair, bool)
	AddOrReplace(pair cache.HeaderBodyPair) error
	Remove(nonce uint64)
	IsInterfaceNil() bool
}

// ExecutionResultsHandler defines what an execution results handler should be able to do
type ExecutionResultsHandler interface {
	AddExecutionResult(executionResult data.BaseExecutionResultHandler) (bool, error)
	IsInterfaceNil() bool
}

// BlockProcessor defines what a block processor should be able to do
type BlockProcessor interface {
	ProcessBlockProposal(ctx context.Context, header data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error)
	CommitBlockProposalState(headerHandler data.HeaderHandler, headerHash []byte) error
	DiscardStateAccessesForHeader(headerHash []byte)
	RevertBlockProposalState()
	PruneTrieAsyncHeader()
	IsInterfaceNil() bool
}
