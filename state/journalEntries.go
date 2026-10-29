package state

import (
	"bytes"
	"fmt"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/marshal"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"

	"github.com/multiversx/mx-chain-go/common"
)

type journalEntryCode struct {
	oldCodeEntry *CodeEntry
	oldCodeHash  []byte
	newCodeEntry *CodeEntry
	newCodeHash  []byte
	trie         Updater
	marshalizer  marshal.Marshalizer
}

// NewJournalEntryCode creates a new instance of JournalEntryCode
func NewJournalEntryCode(
	oldCodeEntry *CodeEntry,
	oldCodeHash []byte,
	newCodeEntry *CodeEntry,
	newCodeHash []byte,
	trie Updater,
	marshalizer marshal.Marshalizer,
) (*journalEntryCode, error) {
	if check.IfNil(trie) {
		return nil, ErrNilUpdater
	}
	if check.IfNil(marshalizer) {
		return nil, ErrNilMarshalizer
	}

	return &journalEntryCode{
		oldCodeEntry: oldCodeEntry,
		oldCodeHash:  oldCodeHash,
		newCodeEntry: newCodeEntry,
		newCodeHash:  newCodeHash,
		trie:         trie,
		marshalizer:  marshalizer,
	}, nil
}

// Revert applies undo operation
func (jea *journalEntryCode) Revert() (vmcommon.AccountHandler, error) {
	if bytes.Equal(jea.oldCodeHash, jea.newCodeHash) {
		return nil, nil
	}

	err := jea.revertCodeEntry(jea.oldCodeHash, jea.oldCodeEntry)
	if err != nil {
		return nil, err
	}

	err = jea.revertCodeEntry(jea.newCodeHash, jea.newCodeEntry)
	if err != nil {
		return nil, err
	}

	return nil, nil
}

func (jea *journalEntryCode) revertCodeEntry(
	codeHash []byte,
	codeEntry *CodeEntry,
) error {
	if len(codeHash) == 0 {
		return nil
	}

	if codeEntry == nil {
		return jea.trie.Update(codeHash, nil)
	}

	_, err := saveCodeEntry(
		codeHash,
		codeEntry,
		jea.trie,
		jea.marshalizer,
	)

	return err
}

// IsInterfaceNil returns true if there is no value under the interface
func (jea *journalEntryCode) IsInterfaceNil() bool {
	return jea == nil
}

// journalEntryAccount represents a journal entry for account fields change
type journalEntryAccount struct {
	account vmcommon.AccountHandler
}

// NewJournalEntryAccount creates a new instance of JournalEntryAccount
func NewJournalEntryAccount(account vmcommon.AccountHandler) (*journalEntryAccount, error) {
	if check.IfNil(account) {
		return nil, fmt.Errorf("%w in NewJournalEntryAccount", ErrNilAccountHandler)
	}

	return &journalEntryAccount{
		account: account,
	}, nil
}

// Revert applies undo operation
func (jea *journalEntryAccount) Revert() (vmcommon.AccountHandler, error) {
	return jea.account, nil
}

// IsInterfaceNil returns true if there is no value under the interface
func (jea *journalEntryAccount) IsInterfaceNil() bool {
	return jea == nil
}

// journalEntryAccountCreation represents a journal entry for account creation
type journalEntryAccountCreation struct {
	address   []byte
	updater   Updater
	dataTries common.TriesHolder
}

// NewJournalEntryAccountCreation creates a new instance of JournalEntryAccountCreation
func NewJournalEntryAccountCreation(address []byte, updater Updater, dataTries common.TriesHolder) (*journalEntryAccountCreation, error) {
	if check.IfNil(updater) {
		return nil, ErrNilUpdater
	}
	if check.IfNil(dataTries) {
		return nil, ErrNilTriesHolder
	}
	if len(address) == 0 {
		return nil, ErrInvalidAddressLength
	}

	return &journalEntryAccountCreation{
		address:   address,
		updater:   updater,
		dataTries: dataTries,
	}, nil
}

// Revert applies undo operation
func (jea *journalEntryAccountCreation) Revert() (vmcommon.AccountHandler, error) {
	err := jea.updater.Update(jea.address, nil)
	if err != nil {
		return nil, err
	}

	// the account did not exist before this entry, so any data trie cached for its address was created along with
	// the account. Once the creation is reverted, nothing references that trie: it must not be reused by a later
	// re-creation of the account (which would leave the re-created account's own trie uncommitted) nor committed
	jea.dataTries.Remove(jea.address)

	return nil, nil
}

// IsInterfaceNil returns true if there is no value under the interface
func (jea *journalEntryAccountCreation) IsInterfaceNil() bool {
	return jea == nil
}

// JournalEntryDataTrieUpdates stores all the updates done to the account's data trie,
// so it can be reverted in case of rollback
type journalEntryDataTrieUpdates struct {
	trieUpdates []core.TrieData
	account     baseAccountHandler
}

// NewJournalEntryDataTrieUpdates outputs a new JournalEntryDataTrieUpdates implementation used to revert an account's data trie
func NewJournalEntryDataTrieUpdates(trieUpdates []core.TrieData, account baseAccountHandler) (*journalEntryDataTrieUpdates, error) {
	if check.IfNil(account) {
		return nil, fmt.Errorf("%w in NewJournalEntryDataTrieUpdates", ErrNilAccountHandler)
	}
	if len(trieUpdates) == 0 {
		return nil, ErrNilOrEmptyDataTrieUpdates
	}

	return &journalEntryDataTrieUpdates{
		trieUpdates: trieUpdates,
		account:     account,
	}, nil
}

// Revert applies undo operation
func (jedtu *journalEntryDataTrieUpdates) Revert() (vmcommon.AccountHandler, error) {
	trie, ok := jedtu.account.DataTrie().(DataTrie)
	if !ok {
		return nil, fmt.Errorf("invalid trie, type is %T", jedtu.account.DataTrie())
	}

	for i := len(jedtu.trieUpdates) - 1; i >= 0; i-- {
		trieUpdate := jedtu.trieUpdates[i]
		err := trie.UpdateWithVersion(trieUpdate.Key, trieUpdate.Value, trieUpdate.Version)
		if err != nil {
			return nil, err
		}

		log.Trace("revert data trie update",
			"address", jedtu.account.AddressBytes(),
			"key", trieUpdate.Key,
			"val", trieUpdate.Value,
			"version", trieUpdate.Version,
		)
	}

	rootHash, err := trie.RootHash()
	if err != nil {
		return nil, err
	}

	jedtu.account.SetRootHash(rootHash)

	return jedtu.account, nil
}

// IsInterfaceNil returns true if there is no value under the interface
func (jedtu *journalEntryDataTrieUpdates) IsInterfaceNil() bool {
	return jedtu == nil
}

// journalEntryDataTrieEviction restores the cached trie pointer evicted during account removal.
type journalEntryDataTrieEviction struct {
	address      []byte
	dataTries    common.TriesHolder
	previousTrie common.Trie
}

// NewJournalEntryDataTrieEviction captures the holder entry before it is evicted.
func NewJournalEntryDataTrieEviction(address []byte, dataTries common.TriesHolder) (*journalEntryDataTrieEviction, error) {
	if check.IfNil(dataTries) {
		return nil, ErrNilTriesHolder
	}
	if len(address) == 0 {
		return nil, ErrInvalidAddressLength
	}

	return &journalEntryDataTrieEviction{
		address:      bytes.Clone(address),
		dataTries:    dataTries,
		previousTrie: dataTries.Get(address),
	}, nil
}

// Revert restores holder membership without changing the trie or adding journal entries.
func (entry *journalEntryDataTrieEviction) Revert() (vmcommon.AccountHandler, error) {
	if check.IfNil(entry.previousTrie) {
		entry.dataTries.Remove(entry.address)
	} else {
		entry.dataTries.Put(entry.address, entry.previousTrie)
	}

	return nil, nil
}

// IsInterfaceNil returns true if the underlying pointer is nil.
func (entry *journalEntryDataTrieEviction) IsInterfaceNil() bool {
	return entry == nil
}

// journalEntryDataTrieRemove cancels the eviction of the hashes from the data trie with the given root hash
type journalEntryDataTrieRemove struct {
	rootHash               []byte
	obsoleteDataTrieHashes map[string][][]byte
}

// NewJournalEntryDataTrieRemove outputs a new journalEntryDataTrieRemove implementation used to cancel
// the eviction of the hashes from the data trie with the given root hash
func NewJournalEntryDataTrieRemove(rootHash []byte, obsoleteDataTrieHashes map[string][][]byte) (*journalEntryDataTrieRemove, error) {
	if obsoleteDataTrieHashes == nil {
		return nil, fmt.Errorf("%w in NewJournalEntryDataTrieRemove", ErrNilMapOfHashes)
	}
	if len(rootHash) == 0 {
		return nil, ErrInvalidRootHash
	}

	return &journalEntryDataTrieRemove{
		rootHash:               rootHash,
		obsoleteDataTrieHashes: obsoleteDataTrieHashes,
	}, nil
}

// Revert applies undo operation
func (jedtr *journalEntryDataTrieRemove) Revert() (vmcommon.AccountHandler, error) {
	delete(jedtr.obsoleteDataTrieHashes, string(jedtr.rootHash))

	return nil, nil
}

// IsInterfaceNil returns true if there is no value under the interface
func (jedtr *journalEntryDataTrieRemove) IsInterfaceNil() bool {
	return jedtr == nil
}
