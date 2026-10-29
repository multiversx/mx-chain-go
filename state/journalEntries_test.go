package state_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/state/accounts"
	"github.com/multiversx/mx-chain-go/testscommon/marshallerMock"
	stateMock "github.com/multiversx/mx-chain-go/testscommon/state"
	trieMock "github.com/multiversx/mx-chain-go/testscommon/trie"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewJournalEntryDataTrieEviction_InvalidArguments(t *testing.T) {
	t.Parallel()

	_, err := state.NewJournalEntryDataTrieEviction([]byte("address"), nil)
	require.ErrorIs(t, err, state.ErrNilTriesHolder)
	_, err = state.NewJournalEntryDataTrieEviction(nil, state.NewDataTriesHolder())
	require.ErrorIs(t, err, state.ErrInvalidAddressLength)
}

func TestJournalEntryDataTrieEviction_Revert(t *testing.T) {
	t.Parallel()

	for _, hadPreviousTrie := range []bool{false, true} {
		name := "absent"
		if hadPreviousTrie {
			name = "cached"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			address := []byte("address")
			originalAddress := bytes.Clone(address)
			holder := state.NewDataTriesHolder()
			previousTrie := &trieMock.TrieStub{}
			if hadPreviousTrie {
				holder.Put(address, previousTrie)
			}
			entry, err := state.NewJournalEntryDataTrieEviction(address, holder)
			require.NoError(t, err)
			require.False(t, check.IfNil(entry))
			holder.Remove(address)
			holder.Put(address, &trieMock.TrieStub{})
			address[0]++ // Undo information must not retain the caller's mutable address slice.

			for range 2 {
				account, revertErr := entry.Revert()
				require.NoError(t, revertErr)
				require.Nil(t, account)
				if hadPreviousTrie {
					require.Same(t, previousTrie, holder.Get(originalAddress))
				} else {
					require.Nil(t, holder.Get(originalAddress))
					require.Empty(t, holder.GetAll())
				}
			}
		})
	}
}

func TestNewJournalEntryCode_NilUpdaterShouldErr(t *testing.T) {
	t.Parallel()

	entry, err := state.NewJournalEntryCode(&state.CodeEntry{}, []byte("code hash"), &state.CodeEntry{}, []byte("code hash"), nil, &marshallerMock.MarshalizerMock{})
	assert.True(t, check.IfNil(entry))
	assert.Equal(t, state.ErrNilUpdater, err)
}

func TestNewJournalEntryCode_NilMarshalizerShouldErr(t *testing.T) {
	t.Parallel()

	entry, err := state.NewJournalEntryCode(&state.CodeEntry{}, []byte("code hash"), &state.CodeEntry{}, []byte("code hash"), &trieMock.TrieStub{}, nil)
	assert.True(t, check.IfNil(entry))
	assert.Equal(t, state.ErrNilMarshalizer, err)
}

func TestNewJournalEntryCode_OkParams(t *testing.T) {
	t.Parallel()

	entry, err := state.NewJournalEntryCode(&state.CodeEntry{}, []byte("code hash"), &state.CodeEntry{}, []byte("code hash"), &trieMock.TrieStub{}, &marshallerMock.MarshalizerMock{})
	assert.Nil(t, err)
	assert.False(t, check.IfNil(entry))
}

func TestJournalEntryCode_OldHashAndNewHashAreNil(t *testing.T) {
	t.Parallel()

	trieStub := &trieMock.TrieStub{}
	entry, _ := state.NewJournalEntryCode(&state.CodeEntry{}, nil, &state.CodeEntry{}, nil, trieStub, &marshallerMock.MarshalizerMock{})

	acc, err := entry.Revert()
	assert.Nil(t, err)
	assert.Nil(t, acc)
}

func TestJournalEntryCode_OldHashIsNilAndNewHashIsNotNil(t *testing.T) {
	t.Parallel()

	codeEntry := &state.CodeEntry{
		Code:          []byte("newCode"),
		NumReferences: 1,
	}
	marshalizer := &marshallerMock.MarshalizerMock{}

	updateCalled := false
	trieStub := &trieMock.TrieStub{
		GetCalled: func(_ []byte) ([]byte, uint32, error) {
			serializedCodeEntry, err := marshalizer.Marshal(codeEntry)
			return serializedCodeEntry, 0, err
		},
		UpdateCalled: func(key, value []byte) error {
			updateCalled = true
			return nil
		},
	}
	entry, _ := state.NewJournalEntryCode(
		&state.CodeEntry{},
		nil,
		&state.CodeEntry{},
		[]byte("newHash"),
		trieStub,
		marshalizer,
	)

	acc, err := entry.Revert()
	assert.Nil(t, err)
	assert.Nil(t, acc)
	assert.True(t, updateCalled)
}

func TestNewJournalEntryAccount_NilAccountShouldErr(t *testing.T) {
	t.Parallel()

	entry, err := state.NewJournalEntryAccount(nil)
	assert.True(t, check.IfNil(entry))
	assert.True(t, errors.Is(err, state.ErrNilAccountHandler))
}

func TestNewJournalEntryAccount_OkParams(t *testing.T) {
	t.Parallel()

	entry, err := state.NewJournalEntryAccount(&stateMock.AccountWrapMock{})
	assert.Nil(t, err)
	assert.False(t, check.IfNil(entry))
}

func TestJournalEntryAccount_Revert(t *testing.T) {
	t.Parallel()

	expectedAcc := &stateMock.AccountWrapMock{}
	entry, _ := state.NewJournalEntryAccount(expectedAcc)

	acc, err := entry.Revert()
	assert.Nil(t, err)
	assert.Equal(t, expectedAcc, acc)
}

func TestNewJournalEntryAccountCreation_InvalidAddressShouldErr(t *testing.T) {
	t.Parallel()

	entry, err := state.NewJournalEntryAccountCreation([]byte{}, &trieMock.TrieStub{}, state.NewDataTriesHolder())
	assert.True(t, check.IfNil(entry))
	assert.Equal(t, state.ErrInvalidAddressLength, err)
}

func TestNewJournalEntryAccountCreation_NilUpdaterShouldErr(t *testing.T) {
	t.Parallel()

	entry, err := state.NewJournalEntryAccountCreation([]byte("address"), nil, state.NewDataTriesHolder())
	assert.True(t, check.IfNil(entry))
	assert.Equal(t, state.ErrNilUpdater, err)
}

func TestNewJournalEntryAccountCreation_OkParams(t *testing.T) {
	t.Parallel()

	entry, err := state.NewJournalEntryAccountCreation([]byte("address"), &trieMock.TrieStub{}, state.NewDataTriesHolder())
	assert.Nil(t, err)
	assert.False(t, check.IfNil(entry))
}

func TestNewJournalEntryAccountCreation_NilTriesHolderShouldErr(t *testing.T) {
	t.Parallel()

	entry, err := state.NewJournalEntryAccountCreation([]byte("address"), &trieMock.TrieStub{}, nil)
	assert.True(t, check.IfNil(entry))
	assert.Equal(t, state.ErrNilTriesHolder, err)
}

func TestJournalEntryAccountCreation_RevertEvictsDataTrieFromHolder(t *testing.T) {
	t.Parallel()

	address := []byte("address")
	otherAddress := []byte("other address")
	holder := state.NewDataTriesHolder()
	holder.Put(address, &trieMock.TrieStub{})
	otherTrie := &trieMock.TrieStub{}
	holder.Put(otherAddress, otherTrie)

	ts := &trieMock.TrieStub{
		UpdateCalled: func(key, value []byte) error {
			return nil
		},
	}
	entry, _ := state.NewJournalEntryAccountCreation(address, ts, holder)
	acc, err := entry.Revert()
	assert.Nil(t, err)
	assert.Nil(t, acc)
	assert.Nil(t, holder.Get(address))
	assert.True(t, holder.Get(otherAddress) == otherTrie)
}

func TestJournalEntryAccountCreation_RevertErr(t *testing.T) {
	t.Parallel()

	updateErr := errors.New("update error")
	address := []byte("address")
	ts := &trieMock.TrieStub{
		UpdateCalled: func(key, value []byte) error {
			return updateErr
		},
	}
	holder := state.NewDataTriesHolder()
	cachedTrie := &trieMock.TrieStub{}
	holder.Put(address, cachedTrie)
	entry, _ := state.NewJournalEntryAccountCreation(address, ts, holder)

	acc, err := entry.Revert()
	assert.Equal(t, updateErr, err)
	assert.Nil(t, acc)
	// the leaf is still in the main trie, so its data trie must still be in the holder
	assert.True(t, holder.Get(address) == cachedTrie)
}

func TestJournalEntryAccountCreation_RevertUpdatesTheTrie(t *testing.T) {
	t.Parallel()

	updateCalled := false
	address := []byte("address")
	ts := &trieMock.TrieStub{
		UpdateCalled: func(key, value []byte) error {
			assert.Equal(t, address, key)
			assert.Nil(t, value)
			updateCalled = true
			return nil
		},
	}
	entry, _ := state.NewJournalEntryAccountCreation(address, ts, state.NewDataTriesHolder())

	acc, err := entry.Revert()
	assert.Nil(t, err)
	assert.Nil(t, acc)
	assert.True(t, updateCalled)
}

func TestNewJournalEntryDataTrieUpdates_NilAccountShouldErr(t *testing.T) {
	t.Parallel()

	trieUpdates := make([]core.TrieData, 0)
	trieUpdates = append(trieUpdates, core.TrieData{
		Key:     []byte("a"),
		Value:   []byte("b"),
		Version: 0,
	})
	entry, err := state.NewJournalEntryDataTrieUpdates(trieUpdates, nil)

	assert.True(t, check.IfNil(entry))
	assert.True(t, errors.Is(err, state.ErrNilAccountHandler))
}

func TestNewJournalEntryDataTrieUpdates_EmptyTrieUpdatesShouldErr(t *testing.T) {
	t.Parallel()

	trieUpdates := make([]core.TrieData, 0)
	accnt, _ := accounts.NewUserAccount(make([]byte, 32), &trieMock.DataTrieTrackerStub{}, &trieMock.TrieLeafParserStub{})
	entry, err := state.NewJournalEntryDataTrieUpdates(trieUpdates, accnt)

	assert.True(t, check.IfNil(entry))
	assert.Equal(t, state.ErrNilOrEmptyDataTrieUpdates, err)
}

func TestNewJournalEntryDataTrieUpdates_OkValsShouldWork(t *testing.T) {
	t.Parallel()

	trieUpdates := make([]core.TrieData, 0)
	trieUpdates = append(trieUpdates, core.TrieData{
		Key:     []byte("a"),
		Value:   []byte("b"),
		Version: 0,
	})

	accnt, _ := accounts.NewUserAccount(make([]byte, 32), &trieMock.DataTrieTrackerStub{}, &trieMock.TrieLeafParserStub{})
	entry, err := state.NewJournalEntryDataTrieUpdates(trieUpdates, accnt)

	assert.Nil(t, err)
	assert.False(t, check.IfNil(entry))
}

func TestJournalEntryDataTrieUpdates_RevertFailsWhenUpdateFails(t *testing.T) {
	t.Parallel()

	expectedErr := errors.New("error")

	trieUpdates := make([]core.TrieData, 0)
	trieUpdates = append(trieUpdates, core.TrieData{
		Key:     []byte("a"),
		Value:   []byte("b"),
		Version: 0,
	})
	accnt := stateMock.NewAccountWrapMock(nil)

	tr := &trieMock.TrieStub{
		UpdateWithVersionCalled: func(key, value []byte, version core.TrieNodeVersion) error {
			return expectedErr
		},
	}

	accnt.SetDataTrie(tr)
	entry, _ := state.NewJournalEntryDataTrieUpdates(trieUpdates, accnt)

	acc, err := entry.Revert()
	assert.Nil(t, acc)
	assert.Equal(t, expectedErr, err)
}

func TestJournalEntryDataTrieUpdates_RevertFailsWhenAccountRootFails(t *testing.T) {
	t.Parallel()

	expectedErr := errors.New("error")

	trieUpdates := make([]core.TrieData, 0)
	trieUpdates = append(trieUpdates, core.TrieData{
		Key:     []byte("a"),
		Value:   []byte("b"),
		Version: 0,
	})
	accnt := stateMock.NewAccountWrapMock(nil)

	tr := &trieMock.TrieStub{
		UpdateWithVersionCalled: func(key, value []byte, version core.TrieNodeVersion) error {
			return nil
		},
		RootCalled: func() ([]byte, error) {
			return nil, expectedErr
		},
	}

	accnt.SetDataTrie(tr)
	entry, _ := state.NewJournalEntryDataTrieUpdates(trieUpdates, accnt)

	acc, err := entry.Revert()
	assert.Nil(t, acc)
	assert.Equal(t, expectedErr, err)
}

func TestJournalEntryDataTrieUpdates_RevertShouldWork(t *testing.T) {
	t.Parallel()

	updateWasCalled := false
	rootWasCalled := false

	trieUpdates := make([]core.TrieData, 0)
	trieUpdates = append(trieUpdates, core.TrieData{
		Key:     []byte("a"),
		Value:   []byte("b"),
		Version: 0,
	})
	accnt := stateMock.NewAccountWrapMock(nil)

	tr := &trieMock.TrieStub{
		UpdateWithVersionCalled: func(key, value []byte, version core.TrieNodeVersion) error {
			updateWasCalled = true
			return nil
		},
		RootCalled: func() ([]byte, error) {
			rootWasCalled = true
			return []byte{}, nil
		},
	}

	accnt.SetDataTrie(tr)
	entry, _ := state.NewJournalEntryDataTrieUpdates(trieUpdates, accnt)

	acc, err := entry.Revert()
	assert.NotNil(t, acc)
	assert.Nil(t, err)
	assert.True(t, updateWasCalled)
	assert.True(t, rootWasCalled)
}
