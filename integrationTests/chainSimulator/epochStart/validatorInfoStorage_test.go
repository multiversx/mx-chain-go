package epochStart

import (
	"bytes"
	"sync"
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/stretchr/testify/require"

	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/dataRetriever"
	"github.com/multiversx/mx-chain-go/node/chainSimulator"
	"github.com/multiversx/mx-chain-go/node/chainSimulator/components/api"
)

const (
	defaultPathToInitialConfig = "../../../cmd/node/config/"
	epochLength                = uint64(20)
	supernovaEpoch             = uint32(2)
	numCheckedEpochs           = uint32(3)
)

func TestChainSimulator_ValidatorInfoSavedAtEpochStartWithSupernova(t *testing.T) {
	if testing.Short() {
		t.Skip("this is not a short test")
	}

	roundsPerEpoch := core.OptionalUint64{HasValue: true, Value: epochLength}
	cs, err := chainSimulator.NewChainSimulator(chainSimulator.ArgsChainSimulator{
		BypassTxSignatureCheck:         true,
		BypassCreateBlockTimeCheck:     true,
		TempDir:                        t.TempDir(),
		PathToInitialConfig:            defaultPathToInitialConfig,
		NumOfShards:                    3,
		RoundDurationInMillis:          6000,
		SupernovaRoundDurationInMillis: 600,
		RoundsPerEpoch:                 roundsPerEpoch,
		SupernovaRoundsPerEpoch:        roundsPerEpoch,
		ApiInterface:                   api.NewNoApiInterface(),
		MinNodesPerShard:               3,
		MetaChainMinNodes:              3,
		AlterConfigsFunction: func(cfg *config.Configs) {
			cfg.EpochConfig.EnableEpochs.SupernovaEnableEpoch = supernovaEpoch
		},
	})
	require.NoError(t, err)
	defer cs.Close()

	firstCheckedEpoch := supernovaEpoch + 2
	err = cs.GenerateBlocksUntilEpochIsReached(int32(firstCheckedEpoch - 1))
	require.NoError(t, err)

	node := cs.GetNodeHandler(0)
	require.True(t, node.GetChainHandler().GetCurrentBlockHeader().IsHeaderV3())

	validatorsInfoPool := node.GetDataComponents().Datapool().ValidatorsInfo()
	mutReceived := sync.Mutex{}
	receivedEpoch := firstCheckedEpoch
	receivedByEpoch := make(map[uint32]map[string]struct{})
	validatorsInfoPool.RegisterOnAdded(func(key []byte, _ interface{}) {
		mutReceived.Lock()
		if receivedByEpoch[receivedEpoch] == nil {
			receivedByEpoch[receivedEpoch] = make(map[string]struct{})
		}
		receivedByEpoch[receivedEpoch][string(key)] = struct{}{}
		mutReceived.Unlock()

		validatorsInfoPool.RemoveDataFromAllShards(key)
	})

	receivedInEpoch := func(epoch uint32) []string {
		mutReceived.Lock()
		defer mutReceived.Unlock()

		keys := make([]string, 0, len(receivedByEpoch[epoch]))
		for key := range receivedByEpoch[epoch] {
			keys = append(keys, key)
		}
		return keys
	}

	storer, err := node.GetDataComponents().StorageService().GetStorer(dataRetriever.UnsignedTransactionUnit)
	require.NoError(t, err)
	hasher := node.GetCoreComponents().Hasher()
	lastEpoch := firstCheckedEpoch + numCheckedEpochs - 1
	for epoch := firstCheckedEpoch; epoch <= lastEpoch; epoch++ {
		mutReceived.Lock()
		receivedEpoch = epoch
		mutReceived.Unlock()

		err = cs.GenerateBlocksUntilEpochIsReached(int32(epoch))
		require.NoError(t, err)
		err = cs.GenerateBlocks(10)
		require.NoError(t, err)

		keys := receivedInEpoch(epoch)
		require.NotEmpty(t, keys, "epoch %d", epoch)
		for _, key := range keys {
			val, errGet := storer.Get([]byte(key))
			require.NoError(t, errGet, "validator info %x not saved", key)
			require.True(t, bytes.Equal([]byte(key), hasher.Compute(string(val))), "validator info %x saved with a different hash", key)
		}
	}
	require.True(t, node.GetChainHandler().GetCurrentBlockHeader().IsHeaderV3())

	currentEpochValidatorInfo := node.GetDataComponents().Datapool().CurrentEpochValidatorInfo()
	mutReceived.Lock()
	defer mutReceived.Unlock()
	numRemoved := 0
	for epoch := firstCheckedEpoch; epoch <= lastEpoch; epoch++ {
		for key := range receivedByEpoch[epoch] {
			_, errGet := currentEpochValidatorInfo.GetValidatorInfo([]byte(key))
			_, isInPreviousEpoch := receivedByEpoch[lastEpoch-1][key]
			_, isInLastEpoch := receivedByEpoch[lastEpoch][key]
			if isInPreviousEpoch || isInLastEpoch {
				require.NoError(t, errGet, "validator info %x of epoch %d not kept", key, epoch)
				continue
			}

			require.Error(t, errGet, "validator info %x of epoch %d not removed", key, epoch)
			numRemoved++
		}
	}
	require.Positive(t, numRemoved)
}
