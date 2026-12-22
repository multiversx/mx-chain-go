package mock

import (
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-go/state"
)

// ValidatorInfoSyncerStub -
type ValidatorInfoSyncerStub struct {
	SyncMiniBlocksCalled     func(header data.HeaderHandler) ([][]byte, data.BodyHandler, error)
	SyncValidatorsInfoCalled func(candidateHash string, body data.BodyHandler) ([][]byte, map[string]*state.ShardValidatorInfo, error)
}

// SyncMiniBlocks -
func (vip *ValidatorInfoSyncerStub) SyncMiniBlocks(header data.HeaderHandler) ([][]byte, data.BodyHandler, error) {
	if vip.SyncMiniBlocksCalled != nil {
		return vip.SyncMiniBlocksCalled(header)
	}
	return nil, nil, nil
}

// SyncValidatorsInfo -
func (vip *ValidatorInfoSyncerStub) SyncValidatorsInfo(candidateHash string, body data.BodyHandler) ([][]byte, map[string]*state.ShardValidatorInfo, error) {
	if vip.SyncValidatorsInfoCalled != nil {
		return vip.SyncValidatorsInfoCalled(candidateHash, body)
	}
	return nil, nil, nil
}

// RetainValidatorsInfoForCandidates -
func (vip *ValidatorInfoSyncerStub) RetainValidatorsInfoForCandidates(_ map[string]struct{}) {}

// HasRetainedValidatorInfo -
func (vip *ValidatorInfoSyncerStub) HasRetainedValidatorInfo(_ string) bool { return false }

// IsInterfaceNil -
func (vip *ValidatorInfoSyncerStub) IsInterfaceNil() bool {
	return vip == nil
}
