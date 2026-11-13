package pruning

import (
	"testing"

	"github.com/multiversx/mx-chain-go/storage"
	"github.com/multiversx/mx-chain-go/storage/database"
	"github.com/stretchr/testify/require"
)

func openPersisterForTest(t *testing.T, pool *oldEpochPersisters, epoch uint32) *oldEpochPersister {
	entry, wait, toClose, err := pool.acquire(epoch)
	require.NoError(t, err)
	require.Nil(t, entry)
	require.Nil(t, wait)
	require.Empty(t, toClose)

	entry, toClose = pool.finishOpening(epoch, &persisterData{persister: database.NewMemDB(), epoch: epoch})
	require.Empty(t, toClose)

	return entry
}

func TestOldEpochPersisters_EvictedEntryIsClosedByItsLastReader(t *testing.T) {
	t.Parallel()

	pool := newOldEpochPersisters(1)
	first := openPersisterForTest(t, pool, 1)

	_, wait, _, _ := pool.acquire(2)
	require.Nil(t, wait)
	second, toClose := pool.finishOpening(2, &persisterData{persister: database.NewMemDB(), epoch: 2})
	require.Empty(t, toClose, "epoch 1 is still read, it must not be closed")
	require.True(t, first.evicted)

	toCloseOnRelease := pool.release(first)
	require.Equal(t, first, toCloseOnRelease)

	_, wait, _, _ = pool.acquire(1)
	require.NotNil(t, wait, "a reader must wait while the evicted persister is being closed")

	pool.finishClosing([]*oldEpochPersister{first})
	<-wait
	require.Nil(t, pool.release(second))
}

func TestOldEpochPersisters_EvictedEntryInUseIsReusedInsteadOfReopened(t *testing.T) {
	t.Parallel()

	pool := newOldEpochPersisters(1)
	first := openPersisterForTest(t, pool, 1)
	_, _, _, _ = pool.acquire(2)
	second, _ := pool.finishOpening(2, &persisterData{persister: database.NewMemDB(), epoch: 2})
	require.True(t, first.evicted)

	again, wait, toClose, err := pool.acquire(1)
	require.NoError(t, err)
	require.Nil(t, wait)
	require.Equal(t, first, again)
	require.False(t, first.evicted)
	require.Empty(t, toClose, "epoch 2 is still read, it must not be closed")
	require.True(t, second.evicted)
	require.Equal(t, 2, first.numReaders)
}

func TestOldEpochPersisters_OneOpenerPerEpoch(t *testing.T) {
	t.Parallel()

	pool := newOldEpochPersisters(2)
	_, wait, _, _ := pool.acquire(1)
	require.Nil(t, wait)

	_, wait, _, _ = pool.acquire(1)
	require.NotNil(t, wait)

	pool.finishOpening(1, nil)
	<-wait

	entry, wait, _, _ := pool.acquire(1)
	require.Nil(t, entry, "a failed open holds nothing, the next caller opens again")
	require.Nil(t, wait)
}

func TestOldEpochPersisters_ClosedPoolLeasesNothing(t *testing.T) {
	t.Parallel()

	pool := newOldEpochPersisters(2)
	entry := openPersisterForTest(t, pool, 2)
	pool.close()
	require.True(t, pool.getIsClosed())

	_, _, _, err := pool.acquire(2)
	require.ErrorIs(t, err, storage.ErrDBIsClosed)
	require.Nil(t, pool.release(entry))
}

func TestOldEpochPersisters_OpenFinishedAfterCloseIsReturnedForClosing(t *testing.T) {
	t.Parallel()

	pool := newOldEpochPersisters(2)
	_, wait, _, _ := pool.acquire(1)
	require.Nil(t, wait)
	pool.close()

	pdata := &persisterData{persister: database.NewMemDB(), epoch: 1}
	entry, toClose := pool.finishOpening(1, pdata)
	require.Nil(t, entry)
	require.Len(t, toClose, 1)
	require.Same(t, pdata, toClose[0].pdata)

	pool.finishClosing(toClose)
	select {
	case <-toClose[0].closing:
	default:
		require.Fail(t, "the closing of the returned persister must be finished")
	}
}

func TestOldEpochPersisters_EntryClosedByEpochChangeIsReopened(t *testing.T) {
	t.Parallel()

	pool := newOldEpochPersisters(2)
	entry := openPersisterForTest(t, pool, 1)
	require.Nil(t, pool.release(entry))
	entry.pdata.setIsClosed(true)

	again, wait, toClose, err := pool.acquire(1)
	require.NoError(t, err)
	require.Nil(t, again, "a closed persister must not be leased")
	require.Nil(t, wait)
	require.Empty(t, toClose)

	reopened, _ := pool.finishOpening(1, &persisterData{persister: database.NewMemDB(), epoch: 1})
	require.NotEqual(t, entry, reopened)
	require.Len(t, pool.recency, 1)
}
