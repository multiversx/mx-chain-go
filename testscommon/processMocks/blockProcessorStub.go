package processMocks

import (
	"context"

	"github.com/multiversx/mx-chain-core-go/data"
)

// BlockProcessorStub -
type BlockProcessorStub struct {
	ProcessBlockProposalCalled     func(ctx context.Context, handler data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error)
	CommitBlockProposalStateCalled func(headerHandler data.HeaderHandler, headerHash []byte) error
	DiscardStateAccessesCalled     func(headerHash []byte)
	RevertBlockProposalStateCalled func()
	PruneTrieAsyncHeaderCalled     func()
}

// ProcessBlockProposal -
func (bp *BlockProcessorStub) ProcessBlockProposal(ctx context.Context, header data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
	if bp.ProcessBlockProposalCalled != nil {
		return bp.ProcessBlockProposalCalled(ctx, header, headerHash, body)
	}

	return nil, nil
}

// CommitBlockProposalState -
func (bp *BlockProcessorStub) CommitBlockProposalState(headerHandler data.HeaderHandler, headerHash []byte) error {
	if bp.CommitBlockProposalStateCalled != nil {
		return bp.CommitBlockProposalStateCalled(headerHandler, headerHash)
	}

	return nil
}

// DiscardStateAccessesForHeader -
func (bp *BlockProcessorStub) DiscardStateAccessesForHeader(headerHash []byte) {
	if bp.DiscardStateAccessesCalled != nil {
		bp.DiscardStateAccessesCalled(headerHash)
	}
}

// RevertBlockProposalState -
func (bp *BlockProcessorStub) RevertBlockProposalState() {
	if bp.RevertBlockProposalStateCalled != nil {
		bp.RevertBlockProposalStateCalled()
	}
}

// PruneTrieAsyncHeader -
func (bp *BlockProcessorStub) PruneTrieAsyncHeader() {
	if bp.PruneTrieAsyncHeaderCalled != nil {
		bp.PruneTrieAsyncHeaderCalled()
	}
}

// IsInterfaceNil -
func (bp *BlockProcessorStub) IsInterfaceNil() bool {
	return bp == nil
}
