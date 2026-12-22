package executionManager

import (
	"bytes"
	"fmt"
	"sync"

	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/marshal"
	logger "github.com/multiversx/mx-chain-logger-go"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/dataRetriever"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/asyncExecution/cache"
	"github.com/multiversx/mx-chain-go/process/asyncExecution/disabled"
	"github.com/multiversx/mx-chain-go/process/asyncExecution/executionTrack"
	"github.com/multiversx/mx-chain-go/sharding"
	"github.com/multiversx/mx-chain-go/storage"
)

var log = logger.GetOrCreate("process/asyncExecution/executionManager")

// ArgsExecutionManager holds all the components needed to create a new instance of executionManager
type ArgsExecutionManager struct {
	BlocksCache             process.BlocksCache
	ExecutionResultsTracker process.ExecutionResultsTracker
	BlockChain              data.ChainHandler
	Headers                 dataRetriever.HeadersPool
	PostProcessTransactions storage.Cacher
	ExecutedMiniBlocks      storage.Cacher
	StorageService          dataRetriever.StorageService
	Marshaller              marshal.Marshalizer
	ShardCoordinator        sharding.Coordinator
}

type executionManager struct {
	mut                     sync.RWMutex
	closed                  bool
	headersExecutor         process.HeadersExecutor
	blocksCache             process.BlocksCache
	executionResultsTracker process.ExecutionResultsTracker
	blockChain              data.ChainHandler
	headers                 dataRetriever.HeadersPool
	postProcessTransactions storage.Cacher
	executedMiniBlocks      storage.Cacher
	storageService          dataRetriever.StorageService
	marshaller              marshal.Marshalizer
	shardCoordinator        sharding.Coordinator
}

// NewExecutionManager creates a new instance of executionManager
func NewExecutionManager(args ArgsExecutionManager) (*executionManager, error) {
	if check.IfNil(args.BlocksCache) {
		return nil, ErrNilBlocksCache
	}
	if check.IfNil(args.ExecutionResultsTracker) {
		return nil, ErrNilExecutionResultsTracker
	}
	if check.IfNil(args.BlockChain) {
		return nil, ErrNilBlockchain
	}
	if check.IfNil(args.Headers) {
		return nil, ErrNilHeadersPool
	}
	if check.IfNil(args.PostProcessTransactions) {
		return nil, process.ErrNilPostProcessTransactionsCache
	}
	if check.IfNil(args.ExecutedMiniBlocks) {
		return nil, process.ErrNilExecutedMiniBlocksCache
	}
	if check.IfNil(args.StorageService) {
		return nil, process.ErrNilStorage
	}
	if check.IfNil(args.Marshaller) {
		return nil, process.ErrNilMarshalizer
	}
	if check.IfNil(args.ShardCoordinator) {
		return nil, process.ErrNilShardCoordinator
	}

	instance := &executionManager{
		headersExecutor:         disabled.NewHeadersExecutor(),
		blocksCache:             args.BlocksCache,
		executionResultsTracker: args.ExecutionResultsTracker,
		blockChain:              args.BlockChain,
		headers:                 args.Headers,
		postProcessTransactions: args.PostProcessTransactions,
		executedMiniBlocks:      args.ExecutedMiniBlocks,
		storageService:          args.StorageService,
		marshaller:              args.Marshaller,
		shardCoordinator:        args.ShardCoordinator,
	}

	return instance, nil
}

// StartExecution starts the executor to begin processing blocks from the queue
func (em *executionManager) StartExecution() {
	em.mut.Lock()
	defer em.mut.Unlock()

	if em.closed {
		return
	}

	log.Debug("starting headers execution...")
	em.headersExecutor.StartExecution()
}

// PauseExecution pauses execution and waits for the current operation to finish
func (em *executionManager) PauseExecution() {
	em.mut.RLock()
	if em.closed {
		em.mut.RUnlock()
		return
	}
	headersExecutor := em.headersExecutor
	em.mut.RUnlock()

	headersExecutor.PauseExecution()
}

// SetHeadersExecutor sets the headers executor
func (em *executionManager) SetHeadersExecutor(executor process.HeadersExecutor) error {
	if check.IfNil(executor) {
		return ErrNilHeadersExecutor
	}

	em.mut.Lock()
	defer em.mut.Unlock()

	if em.closed {
		return process.ErrProcessClosed
	}

	em.headersExecutor = executor

	return nil
}

// AddPairForExecution adds or replaces a header-body pair in the blocks queue
func (em *executionManager) AddPairForExecution(pair cache.HeaderBodyPair) error {
	// lock the internal mutex to avoid any concurrent removal requests
	em.mut.Lock()
	defer em.mut.Unlock()

	if em.closed {
		return process.ErrProcessClosed
	}
	if check.IfNil(pair.Header) {
		return common.ErrNilHeaderHandler
	}

	lastExecutedBlock := em.blockChain.GetLastExecutedBlockHeader()
	if !check.IfNil(lastExecutedBlock) &&
		lastExecutedBlock.GetNonce() >= pair.Header.GetNonce() {
		return em.addReplacementPair(pair)
	}

	previousPair, hadPreviousPair := em.blocksCache.GetByNonce(pair.Header.GetNonce())
	err := em.blocksCache.AddOrReplace(pair)
	if err != nil {
		return err
	}

	lastExecutedBlock = em.blockChain.GetLastExecutedBlockHeader()
	if check.IfNil(lastExecutedBlock) || lastExecutedBlock.GetNonce() < pair.Header.GetNonce() {
		return nil
	}

	// an executed pair needs no rewind, so the executor is not paused for it
	pairWasExecuted, err := em.wasPairExecuted(pair)
	if err == nil && pairWasExecuted {
		return nil
	}

	em.headersExecutor.PauseExecution(pair.Header.GetNonce())
	defer em.headersExecutor.ResumeExecution()

	pairWasExecuted, err = em.wasPairExecuted(pair)
	if err != nil {
		em.restoreCachedPair(previousPair, hadPreviousPair, pair.Header.GetNonce())
		return err
	}
	if pairWasExecuted {
		return nil
	}

	err = em.updateContextForReplacedHeader(pair.Header)
	if err != nil {
		em.restoreCachedPair(previousPair, hadPreviousPair, pair.Header.GetNonce())
		return err
	}

	return nil
}

func (em *executionManager) addReplacementPair(pair cache.HeaderBodyPair) error {
	em.headersExecutor.PauseExecution(pair.Header.GetNonce())
	defer em.headersExecutor.ResumeExecution()

	err := em.updateContextForReplacedHeader(pair.Header)
	if err != nil {
		return err
	}

	return em.blocksCache.AddOrReplace(pair)
}

func (em *executionManager) updateContextForReplacedHeader(header data.HeaderHandler) error {
	return process.UpdateContextForReplacedHeader(
		header,
		em,
		em.blockChain,
		em.headers,
		em.postProcessTransactions,
		em.executedMiniBlocks,
		em.storageService,
		em.marshaller,
		em.shardCoordinator.SelfId(),
	)
}

func (em *executionManager) wasPairExecuted(pair cache.HeaderBodyPair) (bool, error) {
	lastExecutionResult := em.blockChain.GetLastExecutionResult()
	if !check.IfNil(lastExecutionResult) &&
		lastExecutionResult.GetHeaderNonce() == pair.Header.GetNonce() {
		return bytes.Equal(lastExecutionResult.GetHeaderHash(), pair.HeaderHash), nil
	}

	pendingResults, err := em.executionResultsTracker.GetPendingExecutionResults()
	if err != nil {
		return false, err
	}
	for _, result := range pendingResults {
		if result.GetHeaderNonce() == pair.Header.GetNonce() {
			return bytes.Equal(result.GetHeaderHash(), pair.HeaderHash), nil
		}
	}

	return false, nil
}

func (em *executionManager) restoreCachedPair(previousPair cache.HeaderBodyPair, hadPreviousPair bool, nonce uint64) {
	if hadPreviousPair {
		err := em.blocksCache.AddOrReplace(previousPair)
		if err != nil {
			log.Warn("executionManager.restoreCachedPair - failed to restore previous pair", "error", err)
		}
		return
	}

	em.blocksCache.Remove(nonce)
}

// GetPendingExecutionResults calls the same method from executionResultsTracker
func (em *executionManager) GetPendingExecutionResults() ([]data.BaseExecutionResultHandler, error) {
	return em.executionResultsTracker.GetPendingExecutionResults()
}

// GetLastNotarizedExecutionResult will return the last notarized execution result
func (em *executionManager) GetLastNotarizedExecutionResult() (data.BaseExecutionResultHandler, error) {
	return em.executionResultsTracker.GetLastNotarizedExecutionResult()
}

// SetLastNotarizedResult calls the same method from executionResultsTracker
func (em *executionManager) SetLastNotarizedResult(executionResult data.BaseExecutionResultHandler) error {
	return em.executionResultsTracker.SetLastNotarizedResult(executionResult)
}

// CleanConfirmedExecutionResults calls the same method from executionResultsTracker
func (em *executionManager) CleanConfirmedExecutionResults(header data.HeaderHandler) error {
	em.mut.Lock()
	defer em.mut.Unlock()

	for _, executionResult := range header.GetExecutionResultsHandlers() {
		em.blocksCache.Remove(executionResult.GetHeaderNonce())
	}

	return em.executionResultsTracker.CleanConfirmedExecutionResults(header)
}

// CleanOnConsensusReached calls the same method from executionResultsTracker
func (em *executionManager) CleanOnConsensusReached(headerHash []byte, header data.HeaderHandler) {
	if check.IfNil(header) {
		return
	}

	em.mut.Lock()
	defer em.mut.Unlock()

	em.executionResultsTracker.CleanOnConsensusReached(headerHash, header)
	em.blocksCache.RemoveAtNonceAndHigher(header.GetNonce() + 1)
}

// RemoveAtNonceAndHigher removes the header-body pair at the specified nonce
// and all pairs with higher nonces from the queue.
// if anything was processed after that nonce, remove the execution results
// and rollback blockchain state
func (em *executionManager) RemoveAtNonceAndHigher(nonce uint64) error {
	em.mut.Lock()
	defer em.mut.Unlock()

	if em.closed {
		return process.ErrProcessClosed
	}

	lastNotarizedResult, err := em.executionResultsTracker.GetLastNotarizedExecutionResult()
	if err != nil {
		return err
	}

	lastNotarizedNonce := lastNotarizedResult.GetHeaderNonce()
	nonceToRemove := nonce
	if nonce <= lastNotarizedNonce {
		nonceToRemove = lastNotarizedNonce + 1
		log.Debug("attempting to remove nonce lower than last notarized execution result, updating it",
			"nonce provided", nonce,
			"last notarized nonce", lastNotarizedNonce,
			"removing from nonce", nonceToRemove,
		)
	}

	// first pause the headers executor which will block it from popping new headers;
	// an in-flight block that is being removed is canceled, a lower one is allowed to finish
	em.headersExecutor.PauseExecution(nonceToRemove)
	defer em.headersExecutor.ResumeExecution()

	// remove from queue
	_ = em.blocksCache.RemoveAtNonceAndHigher(nonceToRemove)
	err = em.executionResultsTracker.RemoveFromNonce(nonceToRemove)
	if err != nil {
		em.resetTrackerToLastNotarized(lastNotarizedResult)
		return err
	}

	// update blockchain with the last executed header, similar to headersExecution
	err = em.updateBlockchainAfterRemoval(lastNotarizedResult)
	if err != nil {
		em.resetTrackerToLastNotarized(lastNotarizedResult)
		return err
	}

	return nil
}

// RemovePendingExecutionResultsFromNonce will remove the execution result with the provided nonce and all execution results with higher nonces
func (em *executionManager) RemovePendingExecutionResultsFromNonce(nonce uint64) error {
	return em.executionResultsTracker.RemoveFromNonce(nonce)
}

// RewindExecutionStateToTip realigns the tracker's notarized watermark and the blockchain last-executed
// marker to the rolled-back tip; unlike RemoveAtNonceAndHigher it can lower the watermark
func (em *executionManager) RewindExecutionStateToTip(newTip data.HeaderHandler, newTipHash []byte) error {
	if check.IfNil(newTip) {
		return process.ErrNilHeaderHandler
	}

	em.mut.RLock()
	closed := em.closed
	em.mut.RUnlock()
	if closed {
		return process.ErrProcessClosed
	}

	newLastNotarized, lastExecutedHeader, err := em.getRewindExecutionAnchor(newTip, newTipHash)
	if err != nil {
		return err
	}

	em.mut.Lock()
	defer em.mut.Unlock()

	if em.closed {
		return process.ErrProcessClosed
	}

	// the whole queue is dropped, so any in-flight block is stale
	em.headersExecutor.PauseExecution(0)
	defer em.headersExecutor.ResumeExecution()

	// the tracker reset empties the pending results, so the tip's own result is the last executed one
	em.executionResultsTracker.Rewind(newLastNotarized, newTip.GetNonce())
	em.blocksCache.Clean()
	em.blockChain.SetLastExecutionInfo(lastExecutedHeader, newLastNotarized)

	return nil
}

func (em *executionManager) getRewindExecutionAnchor(
	newTip data.HeaderHandler,
	newTipHash []byte,
) (data.BaseExecutionResultHandler, data.HeaderHandler, error) {
	if !newTip.IsHeaderV3() {
		newLastNotarized, err := common.GetOrCreateLastExecutionResultForPrevHeader(newTip, newTipHash)
		return newLastNotarized, newTip, err
	}

	lastExecutionResultInfo := newTip.GetLastExecutionResultHandler()
	newLastNotarized, err := common.ExtractBaseExecutionResultHandler(lastExecutionResultInfo)
	if err != nil {
		return nil, nil, err
	}

	// resolved before any mutation: the tracker reset below cannot be undone, so a rewind that
	// fails has to leave the state untouched for the caller to retry
	shardID := newTip.GetShardID()
	lastExecutedHeader, err := process.GetHeader(newLastNotarized.GetHeaderHash(), em.headers, em.storageService, em.marshaller, shardID)
	if err != nil {
		log.Debug("executionManager.RewindExecutionStateToTip: could not find header in pool or storage",
			"hash", newLastNotarized.GetHeaderHash(),
			"nonce", newLastNotarized.GetHeaderNonce(),
			"error", err,
		)
		return nil, nil, err
	}

	if check.IfNil(lastExecutedHeader) {
		return nil, nil, process.ErrNilHeaderHandler
	}
	if lastExecutedHeader.GetShardID() != shardID || lastExecutedHeader.GetNonce() != newLastNotarized.GetHeaderNonce() {
		return nil, nil, fmt.Errorf(
			"%w: execution anchor header does not match the last execution result info",
			process.ErrInvalidLastExecutionResult,
		)
	}

	// At the header V3 activation boundary there is no full asynchronous execution result
	// for the legacy header. Processing the first V3 header explicitly supports this case.
	if !lastExecutedHeader.IsHeaderV3() {
		return newLastNotarized, lastExecutedHeader, nil
	}

	fullExecutionResult, err := em.findFullExecutionResult(newTip, lastExecutionResultInfo, newLastNotarized.GetHeaderNonce())
	if err != nil {
		return nil, nil, err
	}

	return fullExecutionResult, lastExecutedHeader, nil
}

func (em *executionManager) findFullExecutionResult(
	startHeader data.HeaderHandler,
	expectedInfo data.LastExecutionResultHandler,
	expectedNonce uint64,
) (data.BaseExecutionResultHandler, error) {
	if expectedNonce >= startHeader.GetNonce() {
		return nil, fmt.Errorf(
			"%w: execution result nonce %d is not before tip nonce %d",
			process.ErrInvalidLastExecutionResult,
			expectedNonce,
			startHeader.GetNonce(),
		)
	}

	shardID := startHeader.GetShardID()
	currentHeader := startHeader
	for currentHeader.GetNonce() > expectedNonce {
		result, found, err := findExecutionResultMatchingInfo(currentHeader, expectedInfo, expectedNonce, shardID)
		if err != nil {
			return nil, err
		}
		if found {
			return result, nil
		}

		prevHash := currentHeader.GetPrevHash()
		if len(prevHash) == 0 {
			break
		}

		previousHeader, err := process.GetHeader(prevHash, em.headers, em.storageService, em.marshaller, shardID)
		if err != nil {
			return nil, err
		}
		if check.IfNil(previousHeader) {
			return nil, process.ErrNilHeaderHandler
		}
		if previousHeader.GetShardID() != shardID || previousHeader.GetNonce()+1 != currentHeader.GetNonce() {
			return nil, fmt.Errorf(
				"%w: invalid header lineage while resolving execution result for nonce %d",
				process.ErrInvalidLastExecutionResult,
				expectedNonce,
			)
		}

		currentHeader = previousHeader
	}

	return nil, fmt.Errorf(
		"%w: full execution result for nonce %d",
		process.ErrExecutionResultNotFound,
		expectedNonce,
	)
}

func findExecutionResultMatchingInfo(
	carrierHeader data.HeaderHandler,
	expectedInfo data.LastExecutionResultHandler,
	expectedNonce uint64,
	shardID uint32,
) (data.BaseExecutionResultHandler, bool, error) {
	for _, executionResult := range carrierHeader.GetExecutionResultsHandlers() {
		if check.IfNil(executionResult) || executionResult.GetHeaderNonce() != expectedNonce {
			continue
		}

		actualInfo, err := process.CreateLastExecutionResultInfoFromExecutionResult(
			carrierHeader.GetRound(),
			executionResult,
			shardID,
		)
		if err != nil {
			return nil, false, err
		}
		if !expectedInfo.Equal(actualInfo) {
			return nil, false, fmt.Errorf(
				"%w: full execution result for nonce %d does not match the last execution result info",
				process.ErrInvalidLastExecutionResult,
				expectedNonce,
			)
		}

		return executionResult, true, nil
	}

	return nil, false, nil
}

// PopDismissedResults returns all batches of dismissed execution results and clears the internal queue
func (em *executionManager) PopDismissedResults() []executionTrack.DismissedBatch {
	return em.executionResultsTracker.PopDismissedResults()
}

// caller must hold em.mut with the executor paused
func (em *executionManager) resetTrackerToLastNotarized(lastNotarizedResult data.BaseExecutionResultHandler) {
	em.executionResultsTracker.Clean(lastNotarizedResult)
	em.blocksCache.Clean()
}

func (em *executionManager) updateBlockchainAfterRemoval(lastNotarizedResult data.BaseExecutionResultHandler) error {
	lastExecutedHeaderHash := lastNotarizedResult.GetHeaderHash()
	lastExecutedHeaderNonce := lastNotarizedResult.GetHeaderNonce()
	pendingExecutionResults, err := em.executionResultsTracker.GetPendingExecutionResults()
	if err != nil {
		return err
	}

	// if there are still pending execution results, use the last one that was executed
	lastExecutionResult := lastNotarizedResult
	if len(pendingExecutionResults) > 0 {
		lastPending := pendingExecutionResults[len(pendingExecutionResults)-1]
		lastExecutedHeaderHash = lastPending.GetHeaderHash()
		lastExecutedHeaderNonce = lastPending.GetHeaderNonce()

		lastExecutionResult = lastPending
	}

	header, err := process.GetHeader(lastExecutedHeaderHash, em.headers, em.storageService, em.marshaller, em.shardCoordinator.SelfId())
	if err != nil {
		log.Debug("executionmanager.updateBlockchainAfterRemoval: could not find header in pool or storage",
			"hash", lastExecutedHeaderHash,
			"nonce", lastExecutedHeaderNonce,
			"error", err,
		)
		return err
	}

	// update blockchain
	em.blockChain.SetLastExecutionInfo(header, lastExecutionResult)

	return nil
}

// GetSignalProcessCompletionChan returns the channel used to signal the sync loop after execution completes
func (em *executionManager) GetSignalProcessCompletionChan() chan uint64 {
	em.mut.RLock()
	defer em.mut.RUnlock()

	return em.headersExecutor.GetSignalProcessCompletionChan()
}

// Close closes the execution manager and all its components
func (em *executionManager) Close() error {
	log.Debug("closing execution manager")

	em.mut.Lock()
	defer em.mut.Unlock()

	if em.closed {
		return nil
	}
	em.closed = true

	err := em.headersExecutor.Close()
	if err != nil {
		log.Warn("executionManager.Close - failed to close headers executor", "error", err)
	}

	return nil
}

// IsInterfaceNil returns true if there is no value under the interface
func (em *executionManager) IsInterfaceNil() bool {
	return em == nil
}
