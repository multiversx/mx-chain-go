package pruning

import (
	"github.com/multiversx/mx-chain-core-go/data"
)

type fullHistoryTriePruningStorer struct {
	*triePruningStorer
	storerWithEpochOperations storerWithEpochOperations
	args                      StorerArgs
	shardId                   string
}

// NewFullHistoryTriePruningStorer will return a new instance of PruningStorer without sharded directories' naming scheme
func NewFullHistoryTriePruningStorer(args FullHistoryStorerArgs) (*fullHistoryTriePruningStorer, error) {
	return initFullHistoryTriePruningStorer(args, "")
}

func initFullHistoryTriePruningStorer(args FullHistoryStorerArgs, shardId string) (*fullHistoryTriePruningStorer, error) {
	fhps, err := initFullHistoryPruningStorer(args, shardId)
	if err != nil {
		return nil, err
	}

	tps := &triePruningStorer{
		PruningStorer: fhps.PruningStorer,
	}
	fhps.PruningStorer.lastEpochNeededHandler = tps.lastEpochNeeded

	return &fullHistoryTriePruningStorer{
		triePruningStorer:         tps,
		storerWithEpochOperations: fhps,
		args:                      args.StorerArgs,
		shardId:                   shardId,
	}, nil
}

// GetFromEpoch will call the same function from the underlying FullHistoryPruningStorer
func (fhtps *fullHistoryTriePruningStorer) GetFromEpoch(key []byte, epoch uint32) ([]byte, error) {
	return fhtps.storerWithEpochOperations.GetFromEpoch(key, epoch)
}

// GetBulkFromEpoch will call the same function from the underlying FullHistoryPruningStorer
func (fhtps *fullHistoryTriePruningStorer) GetBulkFromEpoch(keys [][]byte, epoch uint32) ([]data.KeyValuePair, error) {
	return fhtps.storerWithEpochOperations.GetBulkFromEpoch(keys, epoch)
}

// PutInEpoch will call the same function from the underlying FullHistoryPruningStorer
func (fhtps *fullHistoryTriePruningStorer) PutInEpoch(key []byte, data []byte, epoch uint32) error {
	return fhtps.storerWithEpochOperations.PutInEpoch(key, data, epoch)
}

// PutInEpochWithoutCache will call the same function from the underlying FullHistoryPruningStorer
func (fhtps *fullHistoryTriePruningStorer) PutInEpochWithoutCache(key []byte, data []byte, epoch uint32) error {
	return fhtps.storerWithEpochOperations.PutInEpochWithoutCache(key, data, epoch)
}

// PutForRecovery will call the same function from the underlying FullHistoryPruningStorer
func (fhtps *fullHistoryTriePruningStorer) PutForRecovery(key, value []byte, epoch uint32) error {
	return fhtps.storerWithEpochOperations.PutForRecovery(key, value, epoch)
}

// DestroyUnit will call the same function from the underlying FullHistoryPruningStorer
func (fhtps *fullHistoryTriePruningStorer) DestroyUnit() error {
	return fhtps.storerWithEpochOperations.DestroyUnit()
}

// Close will call the same function from the underlying FullHistoryPruningStorer
func (fhtps *fullHistoryTriePruningStorer) Close() error {
	return fhtps.storerWithEpochOperations.Close()
}

// IsInterfaceNil returns true if there is no value under the interface
func (fhtps *fullHistoryTriePruningStorer) IsInterfaceNil() bool {
	return fhtps == nil
}
