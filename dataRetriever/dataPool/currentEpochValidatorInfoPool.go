package dataPool

import (
	"sync"

	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-go/dataRetriever"
	"github.com/multiversx/mx-chain-go/state"
)

var _ dataRetriever.ValidatorInfoCacher = (*validatorInfoMapCacher)(nil)

type validatorInfoMapCacher struct {
	mutValidatorInfo     sync.RWMutex
	validatorInfoByEpoch map[uint32]map[string]*state.ShardValidatorInfo
}

// NewCurrentEpochValidatorInfoPool returns a new validator info pool for the current epoch, which also keeps the previous epoch
func NewCurrentEpochValidatorInfoPool() *validatorInfoMapCacher {
	return &validatorInfoMapCacher{
		mutValidatorInfo:     sync.RWMutex{},
		validatorInfoByEpoch: make(map[uint32]map[string]*state.ShardValidatorInfo),
	}
}

// Clean creates a new validator info pool
func (vimc *validatorInfoMapCacher) Clean() {
	vimc.mutValidatorInfo.Lock()
	vimc.validatorInfoByEpoch = make(map[uint32]map[string]*state.ShardValidatorInfo)
	vimc.mutValidatorInfo.Unlock()
}

// GetValidatorInfo gets the validator info for the given hash
func (vimc *validatorInfoMapCacher) GetValidatorInfo(validatorInfoHash []byte) (*state.ShardValidatorInfo, error) {
	vimc.mutValidatorInfo.RLock()
	defer vimc.mutValidatorInfo.RUnlock()

	for _, validatorInfoForEpoch := range vimc.validatorInfoByEpoch {
		validatorInfo, ok := validatorInfoForEpoch[string(validatorInfoHash)]
		if ok {
			return validatorInfo, nil
		}
	}

	return nil, dataRetriever.ErrValidatorInfoNotFoundInEpochPool
}

// AddValidatorInfo adds the validator info for the given hash and epoch; the first add for an epoch removes the epochs older than epoch - 1
func (vimc *validatorInfoMapCacher) AddValidatorInfo(validatorInfoHash []byte, validatorInfo *state.ShardValidatorInfo, epoch uint32) {
	if check.IfNil(validatorInfo) {
		return
	}

	vimc.mutValidatorInfo.Lock()
	defer vimc.mutValidatorInfo.Unlock()

	validatorInfoForEpoch, ok := vimc.validatorInfoByEpoch[epoch]
	if !ok {
		vimc.removeEpochsOlderThanPrevious(epoch)
		validatorInfoForEpoch = make(map[string]*state.ShardValidatorInfo)
		vimc.validatorInfoByEpoch[epoch] = validatorInfoForEpoch
	}

	validatorInfoForEpoch[string(validatorInfoHash)] = validatorInfo
}

func (vimc *validatorInfoMapCacher) removeEpochsOlderThanPrevious(epoch uint32) {
	if epoch == 0 {
		return
	}

	for storedEpoch := range vimc.validatorInfoByEpoch {
		if storedEpoch < epoch-1 {
			delete(vimc.validatorInfoByEpoch, storedEpoch)
		}
	}
}

// IsInterfaceNil returns true if underlying object is nil
func (vimc *validatorInfoMapCacher) IsInterfaceNil() bool {
	return vimc == nil
}
