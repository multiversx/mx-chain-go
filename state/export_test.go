package state

import (
	data "github.com/multiversx/mx-chain-core-go/data/stateChange"
	"github.com/multiversx/mx-chain-core-go/marshal"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"

	"github.com/multiversx/mx-chain-go/common"
)

// LoadCode -
func (adb *AccountsDB) LoadCode(accountHandler baseAccountHandler) error {
	return adb.loadCode(accountHandler)
}

// LoadDataTrieConcurrentSafe -
func (adb *AccountsDB) LoadDataTrieConcurrentSafe(accountHandler baseAccountHandler) error {
	return adb.loadDataTrieConcurrentSafe(accountHandler, adb.getMainTrie())
}

// GetAccount -
func (adb *AccountsDB) GetAccount(address []byte) (vmcommon.AccountHandler, error) {
	return adb.getAccount(address, adb.getMainTrie())
}

// GetDataTrieFromHolder -
func (adb *AccountsDB) GetDataTrieFromHolder(address []byte) common.Trie {
	return adb.dataTries.Get(address)
}

// GetAllDataTriesFromHolder -
func (adb *AccountsDB) GetAllDataTriesFromHolder() []common.Trie {
	return adb.dataTries.GetAll()
}

// GetObsoleteHashes -
func (adb *AccountsDB) GetObsoleteHashes() map[string][][]byte {
	return adb.obsoleteDataTrieHashes
}

// CommitWithStateAccessesForHeader -
func (adb *AccountsDB) CommitWithStateAccessesForHeader(headerHash []byte) ([]byte, error) {
	adb.stateAccessesCollector.BeginExecution(headerHash)
	defer adb.stateAccessesCollector.EndExecution(headerHash)

	return adb.Commit()
}

// TakeStateAccessesForHeader -
func (adb *AccountsDB) TakeStateAccessesForHeader(headerHash, rootHash []byte) (map[string]*data.StateAccesses, error) {
	return adb.stateAccessesCollector.TakeStateAccessesForHeader(headerHash, rootHash)
}

// ResetStateAccessesCollector -
func (adb *AccountsDB) ResetStateAccessesCollector() {
	adb.stateAccessesCollector.Reset()
}

// GetCode -
func GetCode(account baseAccountHandler) []byte {
	return account.GetCodeHash()
}

// GetCodeEntry -
func GetCodeEntry(codeHash []byte, trie Updater, marshalizer marshal.Marshalizer) (*CodeEntry, error) {
	return getCodeEntry(codeHash, trie, marshalizer)
}

// RecreateTrieIfNecessary -
func (accountsDB *accountsDBApi) RecreateTrieIfNecessary() error {
	_, err := accountsDB.recreateTrieIfNecessary()

	return err
}

// DoRecreateTrieWithBlockInfo -
func (accountsDB *accountsDBApi) DoRecreateTrieWithBlockInfo(blockInfo common.BlockInfo) error {
	_, err := accountsDB.doRecreateTrieWithBlockInfo(blockInfo)

	return err
}

// SetCurrentBlockInfo -
func (accountsDB *accountsDBApi) SetCurrentBlockInfo(blockInfo common.BlockInfo) {
	accountsDB.mutRecreatedTrieBlockInfo.Lock()
	accountsDB.blockInfo = blockInfo
	accountsDB.mutRecreatedTrieBlockInfo.Unlock()
}

// EmptyErrChanReturningHadContained -
func EmptyErrChanReturningHadContained(errChan chan error) bool {
	return emptyErrChanReturningHadContained(errChan)
}

// SetSnapshotInProgress -
func (sm *snapshotsManager) SetSnapshotInProgress() {
	sm.isSnapshotInProgress.SetValue(true)
}

// SetLastSnapshotInfo -
func (sm *snapshotsManager) SetLastSnapshotInfo(rootHash []byte, epoch uint32) {
	sm.mutex.Lock()
	defer sm.mutex.Unlock()

	sm.lastSnapshot = &snapshotInfo{
		rootHash: rootHash,
		epoch:    epoch,
	}
}

// GetLastSnapshotInfo -
func (sm *snapshotsManager) GetLastSnapshotInfo() ([]byte, uint32) {
	sm.mutex.RLock()
	defer sm.mutex.RUnlock()

	return sm.lastSnapshot.rootHash, sm.lastSnapshot.epoch
}

// NewNilSnapshotsManager -
func NewNilSnapshotsManager() *snapshotsManager {
	return nil
}

// AccountHandlerWithDataTrieMigrationStatus -
type AccountHandlerWithDataTrieMigrationStatus interface {
	vmcommon.AccountHandler
	IsDataTrieMigrated() (bool, error)
}

// Journalize exposes journalize for tests.
func (adb *AccountsDB) Journalize(entry JournalEntry) {
	adb.journalize(entry)
}
