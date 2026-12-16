package mock

import (
	"context"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/block"
	"github.com/multiversx/mx-chain-core-go/marshal"
)

// BlockProcessorMock mocks the implementation for a blockProcessor
type BlockProcessorMock struct {
	NumCommitBlockCalled             uint32
	Marshalizer                      marshal.Marshalizer
	ProcessBlockCalled               func(header data.HeaderHandler, body data.BodyHandler, haveTime func() time.Duration) error
	ProcessBlockProposalCalled       func(ctx context.Context, header data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error)
	CommitBlockProposalStateCalled   func(headerHandler data.HeaderHandler, headerHash []byte) error
	DiscardStateAccessesCalled       func(headerHash []byte)
	RevertBlockProposalStateCalled   func()
	ProcessScheduledBlockCalled      func(header data.HeaderHandler, body data.BodyHandler, haveTime func() time.Duration) error
	CommitBlockCalled                func(header data.HeaderHandler, body data.BodyHandler) error
	RevertCurrentBlockCalled         func()
	CreateBlockCalled                func(initialHdrData data.HeaderHandler, haveTime func() bool) (data.HeaderHandler, data.BodyHandler, error)
	CreateBlockProposalCalled        func(initialHdr data.HeaderHandler, haveTime func() bool) (data.HeaderHandler, data.BodyHandler, error)
	CreateNewHeaderProposalCalled    func(round uint64, nonce uint64) (data.HeaderHandler, error)
	RestoreBlockIntoPoolsCalled      func(header data.HeaderHandler, body data.BodyHandler) error
	RestoreBlockBodyIntoPoolsCalled  func(body data.BodyHandler) error
	MarshalizedDataToBroadcastCalled func(headerHash []byte, header data.HeaderHandler, body data.BodyHandler) (map[uint32][]byte, map[string][][]byte, error)
	CreateNewHeaderCalled            func(round uint64, nonce uint64) (data.HeaderHandler, error)
	PruneStateOnRollbackCalled       func(currHeader data.HeaderHandler, currHeaderHash []byte, prevHeader data.HeaderHandler, prevHeaderHash []byte)
	RevertStateToBlockCalled         func(header data.HeaderHandler, rootHash []byte) error
	DecodeBlockHeaderCalled          func(dta []byte) data.HeaderHandler
	RemoveHeaderFromPoolCalled       func(headerHash []byte)
	VerifyBlockProposalCalled        func(
		headerHandler data.HeaderHandler,
		bodyHandler data.BodyHandler,
		haveTime func() time.Duration,
	) error
	OnProposedBlockCalled func(
		proposedBody data.BodyHandler,
		proposedHeader data.HeaderHandler,
		proposedHash []byte,
	) error
	OnExecutedBlockCalled                           func(header data.HeaderHandler, rootHash []byte) error
	ProposedDirectSentTransactionsToBroadcastCalled func(proposedBody data.BodyHandler) map[string][][]byte
	PruneTrieAsyncHeaderCalled                      func()
}

// ProcessBlock mocks processing a block
func (bpm *BlockProcessorMock) ProcessBlock(header data.HeaderHandler, body data.BodyHandler, haveTime func() time.Duration) error {
	if bpm.ProcessBlockCalled != nil {
		return bpm.ProcessBlockCalled(header, body, haveTime)
	}

	return nil
}

// ProcessBlockProposal mocks processing a block
func (bpm *BlockProcessorMock) ProcessBlockProposal(ctx context.Context, header data.HeaderHandler, headerHash []byte, body data.BodyHandler) (data.BaseExecutionResultHandler, error) {
	if bpm.ProcessBlockProposalCalled != nil {
		return bpm.ProcessBlockProposalCalled(ctx, header, headerHash, body)
	}

	return nil, nil
}

// CommitBlockProposalState -
func (bpm *BlockProcessorMock) CommitBlockProposalState(headerHandler data.HeaderHandler, headerHash []byte) error {
	if bpm.CommitBlockProposalStateCalled != nil {
		return bpm.CommitBlockProposalStateCalled(headerHandler, headerHash)
	}

	return nil
}

// DiscardStateAccessesForHeader -
func (bpm *BlockProcessorMock) DiscardStateAccessesForHeader(headerHash []byte) {
	if bpm.DiscardStateAccessesCalled != nil {
		bpm.DiscardStateAccessesCalled(headerHash)
	}
}

// RevertBlockProposalState -
func (bpm *BlockProcessorMock) RevertBlockProposalState() {
	if bpm.RevertBlockProposalStateCalled != nil {
		bpm.RevertBlockProposalStateCalled()
	}
}

// ProcessScheduledBlock mocks processing a scheduled block
func (bpm *BlockProcessorMock) ProcessScheduledBlock(header data.HeaderHandler, body data.BodyHandler, haveTime func() time.Duration) error {
	if bpm.ProcessScheduledBlockCalled != nil {
		return bpm.ProcessScheduledBlockCalled(header, body, haveTime)
	}

	return nil
}

// CommitBlock mocks the commit of a block
func (bpm *BlockProcessorMock) CommitBlock(header data.HeaderHandler, body data.BodyHandler) error {
	if bpm.CommitBlockCalled != nil {
		return bpm.CommitBlockCalled(header, body)
	}

	return nil
}

// RevertCurrentBlock mocks revert of the current block
func (bpm *BlockProcessorMock) RevertCurrentBlock() {
	if bpm.RevertCurrentBlockCalled != nil {
		bpm.RevertCurrentBlockCalled()
	}
}

// CreateNewHeader -
func (bpm *BlockProcessorMock) CreateNewHeader(round uint64, nonce uint64) (data.HeaderHandler, error) {
	if bpm.CreateNewHeaderCalled != nil {
		return bpm.CreateNewHeaderCalled(round, nonce)
	}

	return nil, nil
}

// CreateNewHeaderProposal -
func (bpm *BlockProcessorMock) CreateNewHeaderProposal(round uint64, nonce uint64) (data.HeaderHandler, error) {
	if bpm.CreateNewHeaderProposalCalled != nil {
		return bpm.CreateNewHeaderProposalCalled(round, nonce)
	}

	return nil, nil
}

// CreateBlock -
func (bpm *BlockProcessorMock) CreateBlock(initialHdrData data.HeaderHandler, haveTime func() bool) (data.HeaderHandler, data.BodyHandler, error) {
	if bpm.CreateBlockCalled != nil {
		return bpm.CreateBlockCalled(initialHdrData, haveTime)
	}

	return nil, nil, nil
}

// CreateBlockProposal -
func (bpm *BlockProcessorMock) CreateBlockProposal(initialHdr data.HeaderHandler, haveTime func() bool) (data.HeaderHandler, data.BodyHandler, error) {
	if bpm.CreateBlockProposalCalled != nil {
		return bpm.CreateBlockProposalCalled(initialHdr, haveTime)
	}

	return nil, nil, nil
}

// RestoreBlockIntoPools -
func (bpm *BlockProcessorMock) RestoreBlockIntoPools(header data.HeaderHandler, body data.BodyHandler) error {
	if bpm.RestoreBlockIntoPoolsCalled != nil {
		return bpm.RestoreBlockIntoPoolsCalled(header, body)
	}

	return nil
}

// RestoreBlockBodyIntoPools -
func (bpm *BlockProcessorMock) RestoreBlockBodyIntoPools(body data.BodyHandler) error {
	if bpm.RestoreBlockBodyIntoPoolsCalled != nil {
		return bpm.RestoreBlockBodyIntoPoolsCalled(body)
	}
	return nil
}

// RevertStateToBlock recreates the state tries to the root hashes indicated by the provided header
func (bpm *BlockProcessorMock) RevertStateToBlock(header data.HeaderHandler, rootHash []byte) error {
	if bpm.RevertStateToBlockCalled != nil {
		return bpm.RevertStateToBlockCalled(header, rootHash)
	}
	return nil
}

// PruneStateOnRollback recreates the state tries to the root hashes indicated by the provided header
func (bpm *BlockProcessorMock) PruneStateOnRollback(currHeader data.HeaderHandler, currHeaderHash []byte, prevHeader data.HeaderHandler, prevHeaderHash []byte) {
	if bpm.PruneStateOnRollbackCalled != nil {
		bpm.PruneStateOnRollbackCalled(currHeader, currHeaderHash, prevHeader, prevHeaderHash)
	}
}

// SetNumProcessedObj -
func (bpm *BlockProcessorMock) SetNumProcessedObj(_ uint64) {
}

// MarshalizedDataToBroadcast -
func (bpm *BlockProcessorMock) MarshalizedDataToBroadcast(headerHash []byte, header data.HeaderHandler, body data.BodyHandler) (map[uint32][]byte, map[string][][]byte, error) {
	return bpm.MarshalizedDataToBroadcastCalled(headerHash, header, body)
}

// DecodeBlockBody method decodes block body from a given byte array
func (bpm *BlockProcessorMock) DecodeBlockBody(dta []byte) data.BodyHandler {
	if dta == nil {
		return &block.Body{}
	}

	var body block.Body

	err := bpm.Marshalizer.Unmarshal(&body, dta)
	if err != nil {
		return nil
	}

	return &body
}

// DecodeBlockHeader method decodes block header from a given byte array
func (bpm *BlockProcessorMock) DecodeBlockHeader(dta []byte) data.HeaderHandler {
	if bpm.DecodeBlockHeaderCalled != nil {
		return bpm.DecodeBlockHeaderCalled(dta)
	}

	if dta == nil {
		return nil
	}

	var header block.Header

	err := bpm.Marshalizer.Unmarshal(&header, dta)
	if err != nil {
		return nil
	}

	return &header
}

// NonceOfFirstCommittedBlock -
func (bpm *BlockProcessorMock) NonceOfFirstCommittedBlock() core.OptionalUint64 {
	return core.OptionalUint64{
		HasValue: false,
	}
}

// RemoveHeaderFromPool -
func (bpm *BlockProcessorMock) RemoveHeaderFromPool(headerHash []byte) {
	if bpm.RemoveHeaderFromPoolCalled != nil {
		bpm.RemoveHeaderFromPoolCalled(headerHash)
	}
}

// PruneTrieAsyncHeader -
func (bpm *BlockProcessorMock) PruneTrieAsyncHeader() {
	if bpm.PruneTrieAsyncHeaderCalled != nil {
		bpm.PruneTrieAsyncHeaderCalled()
	}
}

// VerifyBlockProposal -
func (bpm *BlockProcessorMock) VerifyBlockProposal(
	headerHandler data.HeaderHandler,
	bodyHandler data.BodyHandler,
	haveTime func() time.Duration,
) error {
	if bpm.VerifyBlockProposalCalled != nil {
		return bpm.VerifyBlockProposalCalled(headerHandler, bodyHandler, haveTime)
	}
	return nil
}

// OnProposedBlock -
func (bpm *BlockProcessorMock) OnProposedBlock(
	proposedBody data.BodyHandler,
	proposedHeader data.HeaderHandler,
	proposedHash []byte,
) error {
	if bpm.OnProposedBlockCalled != nil {
		return bpm.OnProposedBlockCalled(proposedBody, proposedHeader, proposedHash)
	}
	return nil
}

// OnBackfilledBlock -
func (bpm *BlockProcessorMock) OnBackfilledBlock(
	_ data.BodyHandler,
	_ data.HeaderHandler,
	_ []byte,
) error {
	return nil
}

// OnExecutedBlock -
func (bpm *BlockProcessorMock) OnExecutedBlock(header data.HeaderHandler, rootHash []byte) error {
	if bpm.OnExecutedBlockCalled != nil {
		return bpm.OnExecutedBlockCalled(header, rootHash)
	}
	return nil
}

// ProposedDirectSentTransactionsToBroadcast -
func (bpm *BlockProcessorMock) ProposedDirectSentTransactionsToBroadcast(proposedBody data.BodyHandler) map[string][][]byte {
	if bpm.ProposedDirectSentTransactionsToBroadcastCalled != nil {
		return bpm.ProposedDirectSentTransactionsToBroadcastCalled(proposedBody)
	}
	return nil
}

// Close -
func (bpm *BlockProcessorMock) Close() error {
	return nil
}

// IsInterfaceNil returns true if there is no value under the interface
func (bpm *BlockProcessorMock) IsInterfaceNil() bool {
	return bpm == nil
}
