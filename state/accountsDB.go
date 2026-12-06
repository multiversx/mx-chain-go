//go:generate protoc -I=. -I=$GOPATH/src -I=$GOPATH/src/github.com/multiversx/protobuf/protobuf  --gogoslick_out=. codeEntry.proto
package state

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data/stateChange"
	"github.com/multiversx/mx-chain-core-go/hashing"
	"github.com/multiversx/mx-chain-core-go/marshal"
	logger "github.com/multiversx/mx-chain-logger-go"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/common/errChan"
	"github.com/multiversx/mx-chain-go/common/holders"
	"github.com/multiversx/mx-chain-go/state/parsers"
	"github.com/multiversx/mx-chain-go/trie/keyBuilder"
	"github.com/multiversx/mx-chain-go/trie/statistics"
)

const (
	leavesChannelSize       = 100
	missingNodesChannelSize = 100
)

type loadingMeasurements struct {
	sync.Mutex
	numCalls   uint64
	size       uint64
	duration   time.Duration
	identifier string
}

func (lm *loadingMeasurements) addMeasurement(size int, duration time.Duration) {
	lm.Lock()
	lm.numCalls++
	lm.size += uint64(size)
	lm.duration += duration
	lm.Unlock()
}

func (lm *loadingMeasurements) resetAndPrint() {
	lm.Lock()
	numCalls := lm.numCalls
	lm.numCalls = 0

	size := lm.size
	lm.size = 0

	duration := lm.duration
	lm.duration = 0
	lm.Unlock()

	log.Debug(lm.identifier+" time measurements",
		"num calls", numCalls,
		"total size in bytes", size,
		"total cumulated duration", duration,
	)
}

type snapshotInfo struct {
	rootHash []byte
	epoch    uint32
}

// AccountsDB is the struct used for accessing accounts. This struct is concurrent safe.
//
// Concurrency model: each instance has at most one goroutine that mutates state (SaveAccount, RemoveAccount,
// RevertToSnapshot, Commit, RecreateTrie, RecreateTrieIfNeeded). Read-only instances (the API, SC query and
// proposal adapters) are read by several goroutines at once and are recreated at a new root hash between blocks.
// Such a recreation can interleave with a concurrent LoadAccount/GetExistingAccount: the account is resolved at
// the old root hash, the holder is reset, and the old data trie is then put into the holder. This is why
// loadDataTrieConcurrentSafe reuses a cached data trie only when its root hash matches the account's root hash.
type AccountsDB struct {
	mainTrie               common.Trie
	hasher                 hashing.Hasher
	marshaller             marshal.Marshalizer
	accountFactory         AccountFactory
	storagePruningManager  StoragePruningManager
	obsoleteDataTrieHashes map[string][][]byte
	snapshotsManger        SnapshotsManager

	lastRootHash           []byte
	dataTries              common.TriesHolder
	entries                []JournalEntry
	stateAccessesCollector StateAccessesCollector
	mutOp                  sync.RWMutex
	loadCodeMeasurements   *loadingMeasurements
	addressConverter       core.PubkeyConverter
	pruningEnabled         bool
	readOnly               bool

	stackDebug []byte
}

var log = logger.GetOrCreate("state")

// ArgsAccountsDB is the arguments DTO for the AccountsDB instance
type ArgsAccountsDB struct {
	Trie                   common.Trie
	Hasher                 hashing.Hasher
	Marshaller             marshal.Marshalizer
	AccountFactory         AccountFactory
	StoragePruningManager  StoragePruningManager
	AddressConverter       core.PubkeyConverter
	SnapshotsManager       SnapshotsManager
	StateAccessesCollector StateAccessesCollector
	PruningEnabled         bool
	ReadOnly               bool
}

// NewAccountsDB creates a new account manager
func NewAccountsDB(args ArgsAccountsDB) (*AccountsDB, error) {
	err := checkArgsAccountsDB(args)
	if err != nil {
		return nil, err
	}

	return createAccountsDb(args), nil
}

func createAccountsDb(args ArgsAccountsDB) *AccountsDB {
	return &AccountsDB{
		mainTrie:               args.Trie,
		hasher:                 args.Hasher,
		marshaller:             args.Marshaller,
		accountFactory:         args.AccountFactory,
		storagePruningManager:  args.StoragePruningManager,
		entries:                make([]JournalEntry, 0),
		mutOp:                  sync.RWMutex{},
		dataTries:              NewDataTriesHolder(),
		obsoleteDataTrieHashes: make(map[string][][]byte),
		loadCodeMeasurements: &loadingMeasurements{
			identifier: "load code",
		},
		addressConverter:       args.AddressConverter,
		snapshotsManger:        args.SnapshotsManager,
		stateAccessesCollector: args.StateAccessesCollector,
		pruningEnabled:         args.PruningEnabled,
		readOnly:               args.ReadOnly,
	}
}

func checkArgsAccountsDB(args ArgsAccountsDB) error {
	if check.IfNil(args.Trie) {
		return ErrNilTrie
	}
	if check.IfNil(args.Hasher) {
		return ErrNilHasher
	}
	if check.IfNil(args.Marshaller) {
		return ErrNilMarshalizer
	}
	if check.IfNil(args.AccountFactory) {
		return ErrNilAccountFactory
	}
	if check.IfNil(args.StoragePruningManager) {
		return ErrNilStoragePruningManager
	}
	if check.IfNil(args.AddressConverter) {
		return ErrNilAddressConverter
	}
	if check.IfNil(args.SnapshotsManager) {
		return ErrNilSnapshotsManager
	}
	if check.IfNil(args.StateAccessesCollector) {
		return ErrNilStateAccessesCollector
	}

	return nil
}

func handleLoggingWhenError(message string, err error, extraArguments ...interface{}) {
	if err == nil {
		return
	}
	if core.IsClosingError(err) {
		args := []interface{}{"reason", err}
		log.Debug(message, append(args, extraArguments...)...)
		return
	}

	args := []interface{}{"error", err}
	log.Warn(message, append(args, extraArguments...)...)
}

// SetSyncer sets the given syncer as the syncer for the underlying trie
func (adb *AccountsDB) SetSyncer(syncer AccountsDBSyncer) error {
	return adb.snapshotsManger.SetSyncer(syncer)
}

// StartSnapshotIfNeeded starts the snapshot if the previous snapshot process was not fully completed
func (adb *AccountsDB) StartSnapshotIfNeeded() error {
	return adb.snapshotsManger.StartSnapshotAfterRestartIfNeeded(adb.getMainTrie().GetStorageManager())
}

// GetCode returns the code for the given account
func (adb *AccountsDB) GetCode(codeHash []byte) []byte {
	if len(codeHash) == 0 {
		return nil
	}

	var codeEntry CodeEntry

	startTime := time.Now()
	defer func() {
		duration := time.Since(startTime)
		adb.loadCodeMeasurements.addMeasurement(len(codeEntry.Code), duration)
	}()

	val, _, err := adb.getMainTrie().Get(codeHash)
	if err != nil {
		return nil
	}

	sc := &stateChange.StateAccess{
		Type:            stateChange.Read,
		MainTrieKey:     codeHash,
		MainTrieVal:     val,
		Operation:       stateChange.GetCode,
		DataTrieChanges: nil,
	}
	adb.stateAccessesCollector.AddStateAccess(sc)

	err = adb.marshaller.Unmarshal(&codeEntry, val)
	if err != nil {
		return nil
	}

	return codeEntry.Code
}

// ImportAccount saves the account in the trie. It does not modify
func (adb *AccountsDB) ImportAccount(account vmcommon.AccountHandler) error {
	if check.IfNil(account) {
		return fmt.Errorf("%w in accountsDB ImportAccount", ErrNilAccountHandler)
	}

	mainTrie := adb.getMainTrie()
	_, err := adb.saveAccountToTrie(account, mainTrie)
	return err
}

func (adb *AccountsDB) getMainTrie() common.Trie {
	adb.mutOp.RLock()
	defer adb.mutOp.RUnlock()

	return adb.mainTrie
}

// SaveAccount saves in the trie all changes made to the account.
func (adb *AccountsDB) SaveAccount(account vmcommon.AccountHandler) error {
	if check.IfNil(account) {
		return fmt.Errorf("%w in accountsDB SaveAccount", ErrNilAccountHandler)
	}

	// this is a critical section, do not remove the mutex
	adb.mutOp.Lock()
	defer adb.mutOp.Unlock()

	oldAccount, err := adb.getAccount(account.AddressBytes(), adb.mainTrie)
	if err != nil {
		return err
	}
	if err = validateAccountAuthenticationChange(oldAccount, account); err != nil {
		return err
	}

	var entry JournalEntry
	if check.IfNil(oldAccount) {
		entry, err = NewJournalEntryAccountCreation(account.AddressBytes(), adb.mainTrie, adb.dataTries)
		if err != nil {
			return err
		}
		adb.journalize(entry)
	} else {
		entry, err = NewJournalEntryAccount(oldAccount)
		if err != nil {
			return err
		}
		adb.journalize(entry)
	}

	newDataTrieValues, err := adb.saveCodeAndDataTrie(oldAccount, account)
	if err != nil {
		return err
	}

	marshalledAccount, err := adb.saveAccountToTrie(account, adb.mainTrie)
	if err != nil {
		return err
	}

	sc := &stateChange.StateAccess{
		Type:            stateChange.Write,
		MainTrieKey:     account.AddressBytes(),
		MainTrieVal:     marshalledAccount,
		DataTrieChanges: newDataTrieValues,
		Operation:       stateChange.SaveAccount,
		Index:           int32(len(adb.entries)),
		AccountChanges:  adb.stateAccessesCollector.GetAccountChanges(oldAccount, account),
	}

	adb.stateAccessesCollector.AddStateAccess(sc)

	return nil
}

func (adb *AccountsDB) saveCodeAndDataTrie(oldAcc, newAcc vmcommon.AccountHandler) ([]*stateChange.DataTrieChange, error) {
	baseNewAcc, newAccOk := newAcc.(baseAccountHandler)
	baseOldAccount, _ := oldAcc.(baseAccountHandler)

	if !newAccOk {
		return nil, nil
	}

	newValues, err := adb.saveDataTrie(baseNewAcc)
	if err != nil {
		return nil, err
	}

	err = adb.saveCode(baseNewAcc, baseOldAccount)
	if err != nil {
		return nil, err
	}

	return newValues, nil
}

func (adb *AccountsDB) saveCode(newAcc, oldAcc baseAccountHandler) error {
	// TODO when state splitting is implemented, check how the code should be copied in different shards

	if !newAcc.HasNewCode() {
		return nil
	}

	var oldCodeHash []byte
	if !check.IfNil(oldAcc) {
		oldCodeHash = oldAcc.GetCodeHash()
	}

	newCode := newAcc.GetCode()
	var newCodeHash []byte
	if len(newCode) != 0 {
		newCodeHash = adb.hasher.Compute(string(newCode))
	}

	if bytes.Equal(oldCodeHash, newCodeHash) {
		newAcc.SetCodeHash(newCodeHash)
		return nil
	}

	oldCodeEntry, err := adb.getCodeEntry(oldCodeHash)
	if err != nil {
		return err
	}

	newCodeEntry, err := adb.getCodeEntry(newCodeHash)
	if err != nil {
		return err
	}

	entry, err := NewJournalEntryCode(oldCodeEntry, oldCodeHash, newCodeEntry, newCodeHash, adb.mainTrie, adb.marshaller)
	if err != nil {
		return err
	}
	adb.journalize(entry)

	err = adb.updateOldCodeEntry(oldCodeHash, oldCodeEntry)
	if err != nil {
		return err
	}

	err = adb.updateNewCodeEntry(newCodeHash, newCodeEntry, newCode)
	if err != nil {
		return err
	}

	newAcc.SetCodeHash(newCodeHash)
	return nil
}

func (adb *AccountsDB) getCodeEntry(hash []byte) (*CodeEntry, error) {
	codeEntry, err := getCodeEntry(hash, adb.mainTrie, adb.marshaller)
	if err != nil {
		return nil, err
	}

	sc := &stateChange.StateAccess{
		Type:            stateChange.Read,
		MainTrieKey:     hash,
		MainTrieVal:     nil,
		Operation:       stateChange.GetCode,
		DataTrieChanges: nil,
	}
	adb.stateAccessesCollector.AddStateAccess(sc)

	return codeEntry, nil
}

func (adb *AccountsDB) updateOldCodeEntry(oldCodeHash []byte, oldCodeEntry *CodeEntry) error {
	if oldCodeEntry == nil {
		return nil
	}

	codeEntryClone := &CodeEntry{
		Code:          oldCodeEntry.Code,
		NumReferences: oldCodeEntry.NumReferences,
	}

	if codeEntryClone.NumReferences <= 1 {
		err := adb.mainTrie.Delete(oldCodeHash)
		if err != nil {
			return err
		}

		sc1 := &stateChange.StateAccess{
			Type:            stateChange.Write,
			MainTrieKey:     oldCodeHash,
			MainTrieVal:     nil,
			Operation:       stateChange.WriteCode,
			DataTrieChanges: nil,
		}
		adb.stateAccessesCollector.AddStateAccess(sc1)

		return nil
	}

	codeEntryClone.NumReferences--
	codeEntryBytes, err := saveCodeEntry(oldCodeHash, codeEntryClone, adb.mainTrie, adb.marshaller)
	if err != nil {
		return err
	}

	sc := &stateChange.StateAccess{
		Type:            stateChange.Write,
		MainTrieKey:     oldCodeHash,
		MainTrieVal:     codeEntryBytes,
		Operation:       stateChange.WriteCode,
		DataTrieChanges: nil,
	}
	adb.stateAccessesCollector.AddStateAccess(sc)

	return nil
}

func (adb *AccountsDB) updateNewCodeEntry(newCodeHash []byte, newCodeEntry *CodeEntry, newCode []byte) error {
	if len(newCode) == 0 {
		return nil
	}

	codeEntry := &CodeEntry{}
	codeEntry.Code = newCode
	if newCodeEntry != nil {
		codeEntry.NumReferences = newCodeEntry.NumReferences
	}
	codeEntry.NumReferences++

	codeEntryBytes, err := saveCodeEntry(newCodeHash, codeEntry, adb.mainTrie, adb.marshaller)
	if err != nil {
		return err
	}

	sc := &stateChange.StateAccess{
		Type:            stateChange.Write,
		MainTrieKey:     newCodeHash,
		MainTrieVal:     codeEntryBytes,
		Operation:       stateChange.WriteCode,
		DataTrieChanges: nil,
	}
	adb.stateAccessesCollector.AddStateAccess(sc)

	return nil
}

func getCodeEntry(codeHash []byte, trie Updater, marshalizer marshal.Marshalizer) (*CodeEntry, error) {
	val, _, err := trie.Get(codeHash)
	if err != nil {
		return nil, err
	}

	if len(val) == 0 {
		return nil, nil
	}

	var codeEntry CodeEntry
	err = marshalizer.Unmarshal(&codeEntry, val)
	if err != nil {
		return nil, err
	}

	return &codeEntry, nil
}

func saveCodeEntry(codeHash []byte, entry *CodeEntry, trie Updater, marshalizer marshal.Marshalizer) ([]byte, error) {
	codeEntry, err := marshalizer.Marshal(entry)
	if err != nil {
		return nil, err
	}

	err = trie.Update(codeHash, codeEntry)
	if err != nil {
		return nil, err
	}

	return codeEntry, nil
}

// loadDataTrieConcurrentSafe retrieves and saves the SC data inside accountHandler object.
// A cached data trie is reused only when its root hash matches the account's root hash. Otherwise the cached
// trie is stale (the account bytes come from another root hash, or a concurrent RecreateTrie reset the holder
// after the account was resolved) and it is replaced by a trie recreated from the account's root hash. A stale
// entry must never be left in the holder: saveDataTrie only caches a new trie when the slot is empty, so a stale
// entry would keep the account's real data trie out of the holder and out of the next Commit.
// Errors if something went wrong
func (adb *AccountsDB) loadDataTrieConcurrentSafe(accountHandler baseAccountHandler, mainTrie common.Trie) error {
	adb.mutOp.Lock()
	defer adb.mutOp.Unlock()

	address := accountHandler.AddressBytes()
	accountRootHash := accountHandler.GetRootHash()

	cachedDataTrie := adb.dataTries.Get(address)
	if cachedDataTrie != nil {
		cachedRootHash, err := cachedDataTrie.RootHash()
		if err != nil {
			return err
		}
		if isSameDataTrieRootHash(cachedRootHash, accountRootHash) {
			accountHandler.SetDataTrie(cachedDataTrie)
			return nil
		}

		adb.logDataTrieMismatch(address, cachedRootHash, accountRootHash)
	}

	// only a zero-length root hash means "no data trie". An account whose root hash is common.EmptyTrieHash
	// (its last key was deleted and committed) must still get an empty data trie attached, as on any other root hash
	if len(accountRootHash) == 0 {
		if cachedDataTrie != nil {
			adb.dataTries.Remove(address)
		}
		return nil
	}

	rootHashHolder := holders.NewDefaultRootHashesHolder(accountRootHash)
	dataTrie, err := mainTrie.Recreate(rootHashHolder)
	if err != nil {
		return fmt.Errorf("trie was not found for hash, rootHash = %s, err = %w", hex.EncodeToString(accountRootHash), err)
	}

	accountHandler.SetDataTrie(dataTrie)
	adb.dataTries.Replace(address, dataTrie)
	return nil
}

// logDataTrieMismatch logs a cached data trie that does not match the account root hash.
func (adb *AccountsDB) logDataTrieMismatch(address []byte, cachedRootHash []byte, accountRootHash []byte) {
	logLevel := log.Warn
	if adb.readOnly {
		logLevel = log.Debug
	}

	logLevel("loadDataTrieConcurrentSafe: cached data trie does not match the account root hash, recreating it",
		"address", address,
		"cached root hash", cachedRootHash,
		"account root hash", accountRootHash,
	)
}

// isSameDataTrieRootHash treats a nil root hash and the empty trie hash as the same root: after reverting the
// writes of a data trie that was created in the current block, the account root hash is nil while the (empty)
// cached data trie reports common.EmptyTrieHash
func isSameDataTrieRootHash(cachedRootHash []byte, accountRootHash []byte) bool {
	if common.IsEmptyTrie(cachedRootHash) && common.IsEmptyTrie(accountRootHash) {
		return true
	}

	return bytes.Equal(cachedRootHash, accountRootHash)
}

// saveDataTrie is used to save the data trie (not committing it) and to recompute the new Root value
// If data is not dirtied, method will not create its JournalEntries to keep track of data modification
func (adb *AccountsDB) saveDataTrie(accountHandler baseAccountHandler) ([]*stateChange.DataTrieChange, error) {
	newValues, oldValues, err := accountHandler.SaveDirtyData(adb.mainTrie)
	if err != nil {
		return nil, err
	}
	if len(oldValues) == 0 {
		return nil, nil
	}

	entry, err := NewJournalEntryDataTrieUpdates(oldValues, accountHandler)
	if err != nil {
		return nil, err
	}
	adb.journalize(entry)

	rootHash, err := accountHandler.DataTrie().RootHash()
	if err != nil {
		return nil, err
	}
	accountHandler.SetRootHash(rootHash)
	log.Trace("saveDataTrie: rootHash changed", "address", accountHandler.AddressBytes(), "rootHash", rootHash)

	if check.IfNil(adb.dataTries.Get(accountHandler.AddressBytes())) {
		trie, ok := accountHandler.DataTrie().(common.Trie)
		if !ok {
			log.Warn("wrong type conversion", "trie type", fmt.Sprintf("%T", accountHandler.DataTrie()))
			return nil, nil
		}

		adb.dataTries.Put(accountHandler.AddressBytes(), trie)
	}

	return newValues, nil
}

func (adb *AccountsDB) saveAccountToTrie(accountHandler vmcommon.AccountHandler, mainTrie common.Trie) ([]byte, error) {
	log.Trace("accountsDB.saveAccountToTrie", "address", accountHandler.AddressBytes())

	// pass the reference to marshaller, otherwise it will fail marshalling balance
	buff, err := adb.marshaller.Marshal(accountHandler)
	if err != nil {
		return nil, err
	}

	err = mainTrie.Update(accountHandler.AddressBytes(), buff)
	if err != nil {
		return nil, err
	}

	return buff, nil
}

// RemoveAccount removes the account data from underlying trie.
// It basically calls Update with empty slice
func (adb *AccountsDB) RemoveAccount(address []byte) error {
	if len(address) == 0 {
		return fmt.Errorf("%w in RemoveAccount", ErrNilAddress)
	}

	// this is a critical section, do not remove the mutex
	adb.mutOp.Lock()
	defer adb.mutOp.Unlock()

	acnt, err := adb.getAccount(address, adb.mainTrie)
	if err != nil {
		return err
	}
	if check.IfNil(acnt) {
		return fmt.Errorf("%w in RemoveAccount for address %s", ErrAccNotFound, address)
	}
	version, scheme, commitment := GetAccountAuthentication(acnt)
	if version != 0 || scheme != 0 || len(commitment) != 0 {
		return ErrCannotRemoveAuthenticatedAccount
	}

	entry, err := NewJournalEntryAccount(acnt)
	if err != nil {
		return err
	}
	adb.journalize(entry)

	// Preserve the cached pointer for rollback before indexing the removal accesses, so the last access index
	// matches the journal length after removal. There is nothing to restore when no trie is cached.
	if !check.IfNil(adb.dataTries.Get(address)) {
		evictionEntry, err := NewJournalEntryDataTrieEviction(address, adb.dataTries)
		if err != nil {
			return err
		}
		adb.journalize(evictionEntry)
	}

	err = adb.removeCodeAndDataTrie(acnt)
	if err != nil {
		return err
	}

	log.Trace("accountsDB.RemoveAccount",
		"address", hex.EncodeToString(address),
	)

	err = adb.mainTrie.Delete(address)
	if err != nil {
		return err
	}

	// Do not reuse or commit the removed account's data trie. In the rare case where committed storage was
	// cleared before removal, evicting this trie also discards its obsolete hashes; those nodes will not be pruned.
	adb.dataTries.Remove(address)

	return nil
}

func (adb *AccountsDB) removeCodeAndDataTrie(acnt vmcommon.AccountHandler) error {
	baseAcc, ok := acnt.(baseAccountHandler)
	if !ok {
		return nil
	}

	err := adb.removeCode(baseAcc)
	if err != nil {
		return err
	}

	err = adb.removeDataTrie(baseAcc)
	if err != nil {
		return err
	}

	return nil
}

func (adb *AccountsDB) removeDataTrie(baseAcc baseAccountHandler) error {
	rootHash := baseAcc.GetRootHash()
	if len(rootHash) == 0 {
		return nil
	}

	rootHashHolder := holders.NewDefaultRootHashesHolder(rootHash)
	dataTrie, err := adb.mainTrie.Recreate(rootHashHolder)
	if err != nil {
		return err
	}

	hashes, err := dataTrie.GetAllHashes()
	if err != nil {
		return err
	}

	adb.obsoleteDataTrieHashes[string(rootHash)] = hashes

	sc := &stateChange.StateAccess{
		Type:            stateChange.Write,
		MainTrieKey:     baseAcc.AddressBytes(),
		Operation:       stateChange.RemoveDataTrie,
		DataTrieChanges: nil,
	}
	adb.stateAccessesCollector.AddStateAccess(sc)
	entry, err := NewJournalEntryDataTrieRemove(rootHash, adb.obsoleteDataTrieHashes)
	if err != nil {
		return err
	}
	adb.journalize(entry)

	return nil
}

func (adb *AccountsDB) removeCode(baseAcc baseAccountHandler) error {
	oldCodeHash := baseAcc.GetCodeHash()

	oldCodeEntry, err := adb.getCodeEntry(oldCodeHash)
	if err != nil {
		return err
	}

	entry, err := NewJournalEntryCode(oldCodeEntry, oldCodeHash, nil, nil, adb.mainTrie, adb.marshaller)
	if err != nil {
		return err
	}
	adb.journalize(entry)

	return adb.updateOldCodeEntry(oldCodeHash, oldCodeEntry)
}

// LoadAccount fetches the account based on the address. Creates an empty account if the account is missing.
func (adb *AccountsDB) LoadAccount(address []byte) (vmcommon.AccountHandler, error) {
	if len(address) == 0 {
		return nil, fmt.Errorf("%w in LoadAccount", ErrNilAddress)
	}

	log.Trace("accountsDB.LoadAccount", "address", address)

	mainTrie := adb.getMainTrie()
	acnt, err := adb.getAccount(address, mainTrie)
	if err != nil {
		return nil, err
	}
	if check.IfNil(acnt) {
		return adb.accountFactory.CreateAccount(address)
	}

	baseAcc, ok := acnt.(baseAccountHandler)
	if ok {
		err = adb.loadDataTrieConcurrentSafe(baseAcc, mainTrie)
		if err != nil {
			return nil, err
		}
	}

	return acnt, nil
}

func (adb *AccountsDB) getAccount(address []byte, mainTrie common.Trie) (vmcommon.AccountHandler, error) {
	val, _, err := mainTrie.Get(address)
	if err != nil {
		return nil, err
	}
	if val == nil {
		return nil, nil
	}

	sc := &stateChange.StateAccess{
		Type:            stateChange.Read,
		MainTrieKey:     address,
		MainTrieVal:     val,
		Operation:       stateChange.GetAccount,
		DataTrieChanges: nil,
	}
	adb.stateAccessesCollector.AddStateAccess(sc)

	acnt, err := adb.accountFactory.CreateAccount(address)
	if err != nil {
		return nil, err
	}

	err = adb.marshaller.Unmarshal(acnt, val)
	if err != nil {
		if adb.isReservedAccountAddress(address, val) {
			return nil, ErrAccountAddressIsReserved
		}

		return nil, err
	}

	return acnt, nil
}

func (adb *AccountsDB) isReservedAccountAddress(address []byte, value []byte) bool {
	var codeEntry CodeEntry
	err := adb.marshaller.Unmarshal(&codeEntry, value)
	if err != nil || len(codeEntry.Code) == 0 {
		return false
	}

	computedHash := adb.hasher.Compute(string(codeEntry.Code))
	return bytes.Equal(computedHash, address)
}

// GetExistingAccount returns an existing account if exists or nil if missing
func (adb *AccountsDB) GetExistingAccount(address []byte) (vmcommon.AccountHandler, error) {
	if len(address) == 0 {
		return nil, fmt.Errorf("%w in GetExistingAccount", ErrNilAddress)
	}

	log.Trace("accountsDB.GetExistingAccount", "address", address)

	mainTrie := adb.getMainTrie()
	acnt, err := adb.getAccount(address, mainTrie)
	if err != nil {
		return nil, err
	}
	if check.IfNil(acnt) {
		return nil, ErrAccNotFound
	}

	baseAcc, ok := acnt.(baseAccountHandler)
	if ok {
		err = adb.loadDataTrieConcurrentSafe(baseAcc, mainTrie)
		if err != nil {
			return nil, err
		}
	}

	return acnt, nil
}

// GetAccountFromBytes returns an account from the given bytes
func (adb *AccountsDB) GetAccountFromBytes(address []byte, accountBytes []byte) (vmcommon.AccountHandler, error) {
	if len(address) == 0 {
		return nil, fmt.Errorf("%w in GetAccountFromBytes", ErrNilAddress)
	}

	acnt, err := adb.accountFactory.CreateAccount(address)
	if err != nil {
		return nil, err
	}

	err = adb.marshaller.Unmarshal(acnt, accountBytes)
	if err != nil {
		return nil, err
	}

	baseAcc, ok := acnt.(baseAccountHandler)
	if !ok {
		return acnt, nil
	}

	err = adb.loadDataTrieConcurrentSafe(baseAcc, adb.getMainTrie())
	if err != nil {
		return nil, err
	}

	return acnt, nil
}

// loadCode retrieves and saves the SC code inside AccountState object. Errors if something went wrong
func (adb *AccountsDB) loadCode(accountHandler baseAccountHandler) error {
	if len(accountHandler.GetCodeHash()) == 0 {
		return nil
	}

	val, _, err := adb.mainTrie.Get(accountHandler.GetCodeHash())
	if err != nil {
		return err
	}

	var codeEntry CodeEntry
	err = adb.marshaller.Unmarshal(&codeEntry, val)
	if err != nil {
		return err
	}

	accountHandler.SetCode(codeEntry.Code)
	return nil
}

// RevertToSnapshot apply Revert method over accounts object and removes entries from the list
// Calling with 0 will revert everything. If the snapshot value is out of bounds, an err will be returned
func (adb *AccountsDB) RevertToSnapshot(snapshot int) error {
	log.Trace("accountsDB.RevertToSnapshot started",
		"snapshot", snapshot,
	)

	adb.mutOp.Lock()

	defer func() {
		log.Trace("accountsDB.RevertToSnapshot ended")
		adb.mutOp.Unlock()
	}()

	if snapshot > len(adb.entries) || snapshot < 0 {
		return ErrSnapshotValueOutOfBounds
	}

	if snapshot == 0 {
		log.Trace("revert snapshot to adb.lastRootHash", "hash", adb.lastRootHash)
		return adb.recreateTrie(holders.NewDefaultRootHashesHolder(adb.lastRootHash))
	}

	for i := len(adb.entries) - 1; i >= snapshot; i-- {
		account, err := adb.entries[i].Revert()
		if err != nil {
			adb.entries = adb.entries[:i+1]
			return err
		}

		if !check.IfNil(account) {
			_, err = adb.saveAccountToTrie(account, adb.mainTrie)
			if err != nil {
				adb.entries = adb.entries[:i+1]
				return err
			}
		}
	}

	adb.entries = adb.entries[:snapshot]

	return adb.stateAccessesCollector.RevertToIndex(snapshot)
}

// JournalLen will return the number of entries
func (adb *AccountsDB) JournalLen() int {
	adb.mutOp.Lock()
	defer adb.mutOp.Unlock()

	length := len(adb.entries)
	log.Trace("accountsDB.JournalLen",
		"length", length,
	)

	return length
}

// CommitInEpoch will commit the current trie state in the given epoch
func (adb *AccountsDB) CommitInEpoch(currentEpoch uint32, epochToCommit uint32) ([]byte, error) {
	adb.mutOp.Lock()
	defer func() {
		adb.mainTrie.GetStorageManager().SetEpochForPutOperation(currentEpoch)
		adb.mainTrie.GetStorageManager().GetStateStatsHandler().Reset()
		adb.mutOp.Unlock()
		adb.loadCodeMeasurements.resetAndPrint()
	}()

	adb.mainTrie.GetStorageManager().SetEpochForPutOperation(epochToCommit)

	return adb.commit()
}

func (adb *AccountsDB) printTrieStorageStatistics() {
	stats := adb.mainTrie.GetStorageManager().GetStateStatsHandler().ProcessingStats()
	if stats != nil {
		log.Debug("trie storage statistics",
			"stats", stats,
		)
	}

}

// Commit will persist all data inside the trie
func (adb *AccountsDB) Commit() ([]byte, error) {
	adb.mutOp.Lock()
	defer func() {
		adb.mutOp.Unlock()
		adb.loadCodeMeasurements.resetAndPrint()
	}()

	return adb.commit()
}

func (adb *AccountsDB) commit() ([]byte, error) {
	log.Trace("accountsDB.Commit started")
	adb.entries = make([]JournalEntry, 0)

	oldHashes := make(common.ModifiedHashes)
	newHashes := make(common.ModifiedHashes)
	// Step 1. commit all data tries
	dataTries := adb.dataTries.GetAll()
	for i := 0; i < len(dataTries); i++ {
		err := adb.commitTrie(dataTries[i], oldHashes, newHashes)
		if err != nil {
			return nil, err
		}
	}
	adb.dataTries.Reset()

	oldRoot := adb.mainTrie.GetOldRoot()

	// Step 2. commit main trie
	err := adb.commitTrie(adb.mainTrie, oldHashes, newHashes)
	if err != nil {
		return nil, err
	}

	newRoot, err := adb.mainTrie.RootHash()
	if err != nil {
		log.Trace("accountsDB.Commit ended", "error", err.Error())
		return nil, err
	}

	err = adb.stateAccessesCollector.CommitCollectedAccesses(newRoot)
	if err != nil {
		return nil, err
	}

	err = adb.markForEviction(oldRoot, newRoot, oldHashes, newHashes)
	if err != nil {
		return nil, err
	}

	adb.lastRootHash = newRoot
	adb.obsoleteDataTrieHashes = make(map[string][][]byte)

	log.Trace("accountsDB.Commit ended", "root hash", newRoot)

	adb.printTrieStorageStatistics()

	return newRoot, nil
}

func (adb *AccountsDB) markForEviction(
	oldRoot []byte,
	newRoot []byte,
	oldHashes common.ModifiedHashes,
	newHashes common.ModifiedHashes,
) error {
	if !adb.pruningEnabled {
		return nil
	}

	for _, hashes := range adb.obsoleteDataTrieHashes {
		for _, hash := range hashes {
			oldHashes[string(hash)] = struct{}{}
		}
	}

	return adb.storagePruningManager.MarkForEviction(oldRoot, newRoot, oldHashes, newHashes)
}

func (adb *AccountsDB) commitTrie(tr common.Trie, oldHashes common.ModifiedHashes, newHashes common.ModifiedHashes) error {
	if adb.pruningEnabled {
		oldTrieHashes := tr.GetObsoleteHashes()
		newTrieHashes, err := tr.GetDirtyHashes()
		if err != nil {
			return err
		}

		for _, hash := range oldTrieHashes {
			oldHashes[string(hash)] = struct{}{}
		}

		for hash := range newTrieHashes {
			newHashes[hash] = struct{}{}
		}
	}

	return tr.Commit()
}

// RootHash returns the main trie's root hash
func (adb *AccountsDB) RootHash() ([]byte, error) {
	rootHash, err := adb.getMainTrie().RootHash()
	log.Trace("accountsDB.RootHash",
		"root hash", rootHash,
		"err", err,
	)

	return rootHash, err
}

// RecreateTrie is used to reload the trie based on the provided options
func (adb *AccountsDB) RecreateTrie(options common.RootHashHolder) error {
	adb.mutOp.Lock()
	defer adb.mutOp.Unlock()

	err := adb.recreateTrie(options)
	if err != nil {
		return err
	}
	adb.lastRootHash = options.GetRootHash()

	return nil
}

// RecreateTrieIfNeeded is used to reload the trie based on the provided options if the root hash is different than the current one
func (adb *AccountsDB) RecreateTrieIfNeeded(options common.RootHashHolder) error {
	err := adb.recreateTrieIfNeeded(options)
	if err != nil {
		return err
	}

	adb.mutOp.Lock()
	adb.lastRootHash = options.GetRootHash()
	adb.mutOp.Unlock()

	return nil
}

func (adb *AccountsDB) recreateTrie(options common.RootHashHolder) error {
	log.Trace("accountsDB.RecreateTrie", "root hash holder", options.String())
	defer func() {
		log.Trace("accountsDB.RecreateTrie ended")
	}()

	adb.obsoleteDataTrieHashes = make(map[string][][]byte)
	adb.dataTries.Reset()
	adb.entries = make([]JournalEntry, 0)

	adb.stateAccessesCollector.Reset()
	newTrie, err := adb.mainTrie.Recreate(options)
	if err != nil {
		return err
	}
	if check.IfNil(newTrie) {
		return ErrNilTrie
	}

	adb.mainTrie = newTrie
	return nil
}

func (adb *AccountsDB) recreateTrieIfNeeded(options common.RootHashHolder) error {
	currentRootHash, err := adb.getMainTrie().RootHash()
	if err != nil {
		return err
	}

	if bytes.Equal(currentRootHash, options.GetRootHash()) {
		log.Trace("accountsDB.RecreateTrieIfNeeded - no need to recreate", "root hash", currentRootHash)
		return nil
	}

	adb.mutOp.Lock()
	defer adb.mutOp.Unlock()

	return adb.recreateTrie(options)
}

// RecreateAllTries recreates all the tries from the accounts DB
func (adb *AccountsDB) RecreateAllTries(rootHash []byte) (map[string]common.Trie, error) {
	leavesChannels := &common.TrieIteratorChannels{
		LeavesChan: make(chan core.KeyValueHolder, leavesChannelSize),
		ErrChan:    errChan.NewErrChanWrapper(),
	}
	mainTrie := adb.getMainTrie()
	err := mainTrie.GetAllLeavesOnChannel(
		leavesChannels,
		context.Background(),
		rootHash,
		keyBuilder.NewKeyBuilder(),
		parsers.NewMainTrieLeafParser(),
	)
	if err != nil {
		return nil, err
	}

	allTries, err := adb.recreateMainTrie(rootHash)
	if err != nil {
		return nil, err
	}

	for leaf := range leavesChannels.LeavesChan {
		userAccount, skipAccount, err := getUserAccountFromBytes(adb.accountFactory, adb.marshaller, leaf.Key(), leaf.Value())
		if err != nil {
			return nil, err
		}
		if skipAccount {
			continue
		}

		userAccountRootHash := userAccount.GetRootHash()
		if len(userAccountRootHash) > 0 {
			rootHashHolder := holders.NewDefaultRootHashesHolder(userAccountRootHash)
			dataTrie, errRecreate := mainTrie.Recreate(rootHashHolder)
			if errRecreate != nil {
				return nil, errRecreate
			}

			allTries[string(userAccountRootHash)] = dataTrie
		}
	}

	err = leavesChannels.ErrChan.ReadFromChanNonBlocking()
	if err != nil {
		return nil, err
	}

	return allTries, nil
}

func getUserAccountFromBytes(accountFactory AccountFactory, marshaller marshal.Marshalizer, address []byte, accountBytes []byte) (UserAccountHandler, bool, error) {
	account, err := accountFactory.CreateAccount(address)
	if err != nil {
		return nil, true, err
	}

	err = marshaller.Unmarshal(account, accountBytes)
	if err != nil {
		log.Trace("this must be a leaf with code", "err", err)
		return nil, true, nil
	}

	userAccount, ok := account.(UserAccountHandler)
	if !ok {
		return nil, true, nil
	}

	return userAccount, false, nil
}

func (adb *AccountsDB) recreateMainTrie(rootHash []byte) (map[string]common.Trie, error) {
	rootHashHolder := holders.NewDefaultRootHashesHolder(rootHash)
	recreatedTrie, err := adb.getMainTrie().Recreate(rootHashHolder)
	if err != nil {
		return nil, err
	}

	allTries := make(map[string]common.Trie)
	allTries[string(rootHash)] = recreatedTrie

	return allTries, nil
}

// GetTrie returns the trie that has the given rootHash
func (adb *AccountsDB) GetTrie(rootHash []byte) (common.Trie, error) {
	rootHashHolder := holders.NewDefaultRootHashesHolder(rootHash)
	return adb.getMainTrie().Recreate(rootHashHolder)
}

// journalize adds a new object to entries list.
func (adb *AccountsDB) journalize(entry JournalEntry) {
	if check.IfNil(entry) {
		return
	}

	adb.entries = append(adb.entries, entry)
	log.Trace("accountsDB.Journalize",
		"new length", len(adb.entries),
		"entry type", fmt.Sprintf("%T", entry),
	)

	err := adb.stateAccessesCollector.SetIndexToLatestStateAccesses(len(adb.entries))
	if err != nil {
		log.Trace("failed to set index to latest state accesses",
			"num journal entries", len(adb.entries),
			"error", err.Error(),
		)
	}

	if len(adb.entries) == 1 {
		adb.stackDebug = debug.Stack()
	}
}

// GetStackDebugFirstEntry will return the debug.Stack for the first entry from the adb.entries
func (adb *AccountsDB) GetStackDebugFirstEntry() []byte {
	adb.mutOp.RLock()
	defer adb.mutOp.RUnlock()

	return adb.stackDebug
}

// PruneTrie removes old values from the trie database
func (adb *AccountsDB) PruneTrie(rootHash []byte, identifier TriePruningIdentifier, handler PruningHandler) {
	log.Trace("accountsDB.PruneTrie", "root hash", rootHash)

	adb.mutOp.Lock()
	defer adb.mutOp.Unlock()

	adb.storagePruningManager.PruneTrie(rootHash, identifier, adb.mainTrie.GetStorageManager(), handler)
}

// CancelPrune clears the trie's evictionWaitingList
func (adb *AccountsDB) CancelPrune(rootHash []byte, identifier TriePruningIdentifier) {
	log.Trace("accountsDB.CancelPrune", "root hash", rootHash)

	adb.mutOp.Lock()
	defer adb.mutOp.Unlock()

	adb.storagePruningManager.CancelPrune(rootHash, identifier, adb.mainTrie.GetStorageManager())
}

// GetEvictionWaitingListSize returns the number of entries in the eviction waiting list cache
func (adb *AccountsDB) GetEvictionWaitingListSize() int {
	adb.mutOp.RLock()
	defer adb.mutOp.RUnlock()
	return adb.storagePruningManager.EvictionWaitingListCacheLen()
}

// ResetPruning will reset all collected data needed for pruning
func (adb *AccountsDB) ResetPruning() {
	adb.mutOp.Lock()
	defer adb.mutOp.Unlock()

	adb.storagePruningManager.Reset()
}

// SnapshotState triggers the snapshotting process of the state trie
func (adb *AccountsDB) SnapshotState(rootHash []byte, epoch uint32) {
	adb.snapshotsManger.SnapshotState(rootHash, epoch, adb.getMainTrie().GetStorageManager())
}

func (adb *AccountsDB) getTrieStorageManagerAndLatestEpoch(mainTrie common.Trie) (common.StorageManager, uint32, error) {
	trieStorageManager := mainTrie.GetStorageManager()
	epoch, err := trieStorageManager.GetLatestStorageEpoch()
	if err != nil {
		return nil, 0, fmt.Errorf("%w while getting the latest storage epoch", err)
	}

	return trieStorageManager, epoch, nil
}

func emptyErrChanReturningHadContained(errChan chan error) bool {
	contained := false
	for {
		select {
		case <-errChan:
			contained = true
		default:
			return contained
		}
	}
}

// IsPruningEnabled returns true if state pruning is enabled
func (adb *AccountsDB) IsPruningEnabled() bool {
	return adb.pruningEnabled
}

// GetAllLeaves returns all the leaves from a given rootHash
func (adb *AccountsDB) GetAllLeaves(leavesChannels *common.TrieIteratorChannels, ctx context.Context, rootHash []byte, trieLeafParser common.TrieLeafParser) error {
	return adb.getMainTrie().GetAllLeavesOnChannel(leavesChannels, ctx, rootHash, keyBuilder.NewKeyBuilder(), trieLeafParser)
}

// Close will handle the closing of the underlying components
func (adb *AccountsDB) Close() error {
	adb.mutOp.Lock()
	defer adb.mutOp.Unlock()

	_ = adb.mainTrie.Close()
	return adb.storagePruningManager.Close()
}

// GetStatsForRootHash will get trie statistics for the given rootHash
func (adb *AccountsDB) GetStatsForRootHash(rootHash []byte) (common.TriesStatisticsCollector, error) {
	stats := statistics.NewTrieStatisticsCollector()
	mainTrie := adb.getMainTrie()

	tr, ok := mainTrie.(common.TrieStats)
	if !ok {
		return nil, fmt.Errorf("invalid trie, type is %T", mainTrie)
	}

	collectStats(tr, stats, rootHash, "", common.MainTrie)

	iteratorChannels := &common.TrieIteratorChannels{
		LeavesChan: make(chan core.KeyValueHolder, leavesChannelSize),
		ErrChan:    errChan.NewErrChanWrapper(),
	}
	err := mainTrie.GetAllLeavesOnChannel(
		iteratorChannels,
		context.Background(),
		rootHash,
		keyBuilder.NewKeyBuilder(),
		parsers.NewMainTrieLeafParser(),
	)
	if err != nil {
		return nil, err
	}

	for leaf := range iteratorChannels.LeavesChan {
		userAccount, skipAccount, err := getUserAccountFromBytes(adb.accountFactory, adb.marshaller, leaf.Key(), leaf.Value())
		if err != nil {
			return nil, err
		}
		if skipAccount {
			continue
		}

		if common.IsEmptyTrie(userAccount.GetRootHash()) {
			continue
		}

		accountAddress, err := adb.addressConverter.Encode(userAccount.AddressBytes())
		if err != nil {
			return nil, err
		}

		collectStats(tr, stats, userAccount.GetRootHash(), accountAddress, common.DataTrie)
	}

	err = iteratorChannels.ErrChan.ReadFromChanNonBlocking()
	if err != nil {
		return nil, err
	}

	return stats, nil
}

func collectStats(
	tr common.TrieStats,
	stats common.TriesStatisticsCollector,
	rootHash []byte,
	address string,
	trieType common.TrieType,
) {
	trieStats, err := tr.GetTrieStats(address, rootHash)
	if err != nil {
		log.Error(err.Error())
		return
	}
	stats.Add(trieStats, trieType)

	log.Debug(strings.Join(trieStats.ToString(), " "))
}

// SetTxHashForLatestStateAccesses will return the state changes since the last call of this method
func (adb *AccountsDB) SetTxHashForLatestStateAccesses(txHash []byte) {
	adb.stateAccessesCollector.AddTxHashToCollectedStateAccesses(txHash)
}

// IsSnapshotInProgress returns true if there is a snapshot in progress
func (adb *AccountsDB) IsSnapshotInProgress() bool {
	return adb.snapshotsManger.IsSnapshotInProgress()
}

// IsInterfaceNil returns true if there is no value under the interface
func (adb *AccountsDB) IsInterfaceNil() bool {
	return adb == nil
}
