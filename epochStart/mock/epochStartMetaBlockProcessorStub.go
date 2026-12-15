package mock

import (
	"context"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-go/p2p"
	"github.com/multiversx/mx-chain-go/process"
)

// EpochStartMetaBlockProcessorStub -
type EpochStartMetaBlockProcessorStub struct {
	ValidateCalled func(data process.InterceptedData, fromConnectedPeer core.PeerID) error
	SaveCalled     func(
		data process.InterceptedData,
		fromConnectedPeer core.PeerID,
		topic string,
		broadcastMethod p2p.BroadcastMethod,
	) (bool, error)
	RegisterHandlerCalled        func(handler func(topic string, hash []byte, data interface{}))
	GetEpochStartMetaBlockCalled func(ctx context.Context) (data.MetaHeaderHandler, error)
}

// Validate -
func (esmbps *EpochStartMetaBlockProcessorStub) Validate(data process.InterceptedData, fromConnectedPeer core.PeerID, _ p2p.BroadcastMethod) error {
	if esmbps.ValidateCalled != nil {
		return esmbps.ValidateCalled(data, fromConnectedPeer)
	}

	return nil
}

// Save -
func (esmbps *EpochStartMetaBlockProcessorStub) Save(data process.InterceptedData, fromConnectedPeer core.PeerID, topic string, broadcastMethod p2p.BroadcastMethod) (bool, error) {
	if esmbps.SaveCalled != nil {
		return esmbps.SaveCalled(data, fromConnectedPeer, topic, broadcastMethod)
	}

	return true, nil
}

// RegisterHandler -
func (esmbps *EpochStartMetaBlockProcessorStub) RegisterHandler(handler func(topic string, hash []byte, data interface{})) {
	if esmbps.RegisterHandlerCalled != nil {
		esmbps.RegisterHandlerCalled(handler)
	}
}

// IsInterfaceNil -
func (esmbps *EpochStartMetaBlockProcessorStub) IsInterfaceNil() bool {
	return esmbps == nil
}

// GetEpochStartMetaBlock -
func (esmbps *EpochStartMetaBlockProcessorStub) GetEpochStartMetaBlock(ctx context.Context) (data.MetaHeaderHandler, error) {
	if esmbps.GetEpochStartMetaBlockCalled != nil {
		return esmbps.GetEpochStartMetaBlockCalled(ctx)
	}

	return nil, nil
}
