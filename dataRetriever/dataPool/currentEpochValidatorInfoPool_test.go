package dataPool

import (
	"fmt"
	"sync"
	"testing"

	"github.com/multiversx/mx-chain-go/dataRetriever"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/stretchr/testify/require"
)

func TestCurrentEpochValidatorInfoPool_AddGetCleanTx(t *testing.T) {
	t.Parallel()

	validatorInfoHash := []byte("hash")
	validatorInfo := &state.ShardValidatorInfo{}
	currentValidatorInfoPool := NewCurrentEpochValidatorInfoPool()
	require.False(t, currentValidatorInfoPool.IsInterfaceNil())

	currentValidatorInfoPool.AddValidatorInfo(validatorInfoHash, validatorInfo, 0)
	currentValidatorInfoPool.AddValidatorInfo(validatorInfoHash, nil, 0)

	validatorInfoFromPool, err := currentValidatorInfoPool.GetValidatorInfo([]byte("wrong hash"))
	require.Nil(t, validatorInfoFromPool)
	require.Equal(t, dataRetriever.ErrValidatorInfoNotFoundInEpochPool, err)

	validatorInfoFromPool, err = currentValidatorInfoPool.GetValidatorInfo(validatorInfoHash)
	require.Nil(t, err)
	require.Equal(t, validatorInfo, validatorInfoFromPool)

	currentValidatorInfoPool.Clean()
	validatorInfoFromPool, err = currentValidatorInfoPool.GetValidatorInfo(validatorInfoHash)
	require.Nil(t, validatorInfoFromPool)
	require.Equal(t, dataRetriever.ErrValidatorInfoNotFoundInEpochPool, err)
}

func TestCurrentEpochValidatorInfoPool_AddValidatorInfoRemovesEpochsOlderThanPrevious(t *testing.T) {
	t.Parallel()

	t.Run("older epochs should be removed", func(t *testing.T) {
		t.Parallel()

		currentValidatorInfoPool := NewCurrentEpochValidatorInfoPool()
		for epoch := uint32(0); epoch < 5; epoch++ {
			currentValidatorInfoPool.AddValidatorInfo(validatorInfoHashForEpoch(epoch), &state.ShardValidatorInfo{TempRating: epoch}, epoch)
		}

		requireValidatorInfoInPool(t, currentValidatorInfoPool, 3, 4)
		requireValidatorInfoNotInPool(t, currentValidatorInfoPool, 0, 1, 2)
	})
	t.Run("epochs 0 and 1 should be kept", func(t *testing.T) {
		t.Parallel()

		currentValidatorInfoPool := NewCurrentEpochValidatorInfoPool()
		currentValidatorInfoPool.AddValidatorInfo(validatorInfoHashForEpoch(1), &state.ShardValidatorInfo{}, 1)
		currentValidatorInfoPool.AddValidatorInfo(validatorInfoHashForEpoch(0), &state.ShardValidatorInfo{}, 0)

		requireValidatorInfoInPool(t, currentValidatorInfoPool, 0, 1)
	})
	t.Run("validator info added again for a newer epoch should be kept", func(t *testing.T) {
		t.Parallel()

		validatorInfoHash := []byte("hash")
		validatorInfo := &state.ShardValidatorInfo{}
		currentValidatorInfoPool := NewCurrentEpochValidatorInfoPool()
		currentValidatorInfoPool.AddValidatorInfo(validatorInfoHash, validatorInfo, 1)
		currentValidatorInfoPool.AddValidatorInfo(validatorInfoHash, validatorInfo, 3)
		currentValidatorInfoPool.AddValidatorInfo(validatorInfoHashForEpoch(4), &state.ShardValidatorInfo{}, 4)

		validatorInfoFromPool, err := currentValidatorInfoPool.GetValidatorInfo(validatorInfoHash)
		require.Nil(t, err)
		require.Equal(t, validatorInfo, validatorInfoFromPool)
	})
	t.Run("adding an older epoch should not remove newer epochs", func(t *testing.T) {
		t.Parallel()

		currentValidatorInfoPool := NewCurrentEpochValidatorInfoPool()
		currentValidatorInfoPool.AddValidatorInfo(validatorInfoHashForEpoch(5), &state.ShardValidatorInfo{}, 5)
		currentValidatorInfoPool.AddValidatorInfo(validatorInfoHashForEpoch(2), &state.ShardValidatorInfo{}, 2)

		requireValidatorInfoInPool(t, currentValidatorInfoPool, 2, 5)
	})
}

func TestCurrentEpochValidatorInfoPool_ConcurrentOperations(t *testing.T) {
	t.Parallel()

	currentValidatorInfoPool := NewCurrentEpochValidatorInfoPool()
	numEpochs := uint32(30)
	wg := sync.WaitGroup{}
	for epoch := uint32(0); epoch < numEpochs; epoch++ {
		wg.Add(3)
		go func(epoch uint32) {
			defer wg.Done()
			currentValidatorInfoPool.AddValidatorInfo(validatorInfoHashForEpoch(epoch), &state.ShardValidatorInfo{}, epoch)
		}(epoch)
		go func(epoch uint32) {
			defer wg.Done()
			_, _ = currentValidatorInfoPool.GetValidatorInfo(validatorInfoHashForEpoch(epoch))
		}(epoch)
		go func() {
			defer wg.Done()
			currentValidatorInfoPool.Clean()
		}()
	}
	wg.Wait()
}

func validatorInfoHashForEpoch(epoch uint32) []byte {
	return []byte(fmt.Sprintf("hash%d", epoch))
}

func requireValidatorInfoInPool(t *testing.T, pool dataRetriever.ValidatorInfoCacher, epochs ...uint32) {
	for _, epoch := range epochs {
		_, err := pool.GetValidatorInfo(validatorInfoHashForEpoch(epoch))
		require.Nil(t, err, "epoch %d", epoch)
	}
}

func requireValidatorInfoNotInPool(t *testing.T, pool dataRetriever.ValidatorInfoCacher, epochs ...uint32) {
	for _, epoch := range epochs {
		_, err := pool.GetValidatorInfo(validatorInfoHashForEpoch(epoch))
		require.Equal(t, dataRetriever.ErrValidatorInfoNotFoundInEpochPool, err, "epoch %d", epoch)
	}
}
