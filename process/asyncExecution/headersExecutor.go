package asyncExecution

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"time"

	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data"
	logger "github.com/multiversx/mx-chain-logger-go"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/asyncExecution/cache"
)

var log = logger.GetOrCreate("process/asyncExecution")

const timeToSleep = time.Millisecond * 5
const timeToSleepOnError = time.Millisecond * 300
const maxRetryAttempts = 10
const maxBackoffTime = time.Second * 5

// ArgsHeadersExecutor holds all the components needed to create a new instance of *headersExecutor
type ArgsHeadersExecutor struct {
	BlocksCache                 BlocksCache
	ExecutionTracker            ExecutionResultsHandler
	BlockProcessor              BlockProcessor
	BlockChain                  data.ChainHandler
	ProcessConfigsHandler       common.ProcessConfigsHandler
	SignalProcessCompletionChan chan uint64
}

type headersExecutor struct {
	blocksCache                 BlocksCache
	executionTracker            ExecutionResultsHandler
	blockProcessor              BlockProcessor
	blockChain                  data.ChainHandler
	processConfigsHandler       common.ProcessConfigsHandler
	cancelFunc                  context.CancelFunc
	mutPaused                   sync.Mutex
	isPaused                    bool
	inFlightNonce               uint64
	inFlightRound               uint64
	cancelInFlight              context.CancelFunc
	pauseRequested              chan struct{}
	processingDone              chan struct{}
	signalProcessCompletionChan chan uint64
}

// NewHeadersExecutor will create a new instance of *headersExecutor
func NewHeadersExecutor(args ArgsHeadersExecutor) (*headersExecutor, error) {
	if check.IfNil(args.BlocksCache) {
		return nil, ErrNilHeadersCache
	}
	if check.IfNil(args.ExecutionTracker) {
		return nil, ErrNilExecutionTracker
	}
	if check.IfNil(args.BlockProcessor) {
		return nil, ErrNilBlockProcessor
	}
	if check.IfNil(args.BlockChain) {
		return nil, process.ErrNilBlockChain
	}
	if check.IfNil(args.ProcessConfigsHandler) {
		return nil, process.ErrNilProcessConfigsHandler
	}

	instance := &headersExecutor{
		blocksCache:                 args.BlocksCache,
		executionTracker:            args.ExecutionTracker,
		blockProcessor:              args.BlockProcessor,
		blockChain:                  args.BlockChain,
		processConfigsHandler:       args.ProcessConfigsHandler,
		pauseRequested:              make(chan struct{}, 1),
		signalProcessCompletionChan: args.SignalProcessCompletionChan,
	}

	return instance, nil
}

// StartExecution starts a goroutine to continuously process blocks from the queue
// and add their results to the execution tracker until cancelled or closed.
func (he *headersExecutor) StartExecution() {
	ctx, cancelFunc := context.WithCancel(context.Background())
	he.cancelFunc = cancelFunc

	go he.start(ctx)
}

// PauseExecution pauses the execution and waits for any ongoing block processing to complete.
// An in-flight block at or above fromNonce is canceled, as its result would be discarded.
// One below it is given the block budget to complete, then canceled.
// It returns only after the processing loop has acknowledged the pause, guaranteeing
// that no block execution is in flight.
func (he *headersExecutor) PauseExecution(fromNonce uint64) {
	log.Debug("headersExecutor.PauseExecution: pausing execution")

	if he.cancelFunc == nil {
		log.Debug("headersExecutor.PauseExecution: execution not started yet or already closed")
		return
	}

	he.mutPaused.Lock()
	if he.isPaused {
		he.mutPaused.Unlock()
		return
	}

	he.isPaused = true
	maxWaitForInFlight := time.Duration(0)
	if he.cancelInFlight != nil {
		if he.inFlightNonce >= fromNonce {
			he.cancelInFlight()
		} else {
			maxWaitForInFlight = he.processConfigsHandler.GetMaxBlockProcessingTime(he.inFlightRound)
		}
	}
	ch := make(chan struct{})
	he.processingDone = ch
	select {
	case he.pauseRequested <- struct{}{}:
	default:
	}
	he.mutPaused.Unlock()

	// Block until the processing loop acknowledges the pause by closing this channel.
	// This guarantees no block execution is in flight when PauseExecution returns.
	he.waitForPauseAcknowledgement(ch, maxWaitForInFlight)
}

func (he *headersExecutor) waitForPauseAcknowledgement(acknowledged chan struct{}, maxWaitForInFlight time.Duration) {
	if maxWaitForInFlight > 0 {
		timer := time.NewTimer(maxWaitForInFlight)
		defer timer.Stop()

		select {
		case <-acknowledged:
			return
		case <-timer.C:
			he.cancelInFlightAttempt()
		}
	}

	<-acknowledged
}

func (he *headersExecutor) cancelInFlightAttempt() {
	he.mutPaused.Lock()
	defer he.mutPaused.Unlock()

	if he.cancelInFlight == nil {
		return
	}

	log.Debug("headersExecutor: canceling the in-flight block, the pause waited for its whole budget", "nonce", he.inFlightNonce)
	he.cancelInFlight()
}

// ResumeExecution resumes the execution
func (he *headersExecutor) ResumeExecution() {
	log.Debug("headersExecutor.ResumeExecution: resuming execution")

	he.mutPaused.Lock()
	defer he.mutPaused.Unlock()

	he.isPaused = false
	select {
	case <-he.pauseRequested:
	default:
	}

	// If PauseExecution is waiting for acknowledgement but we're resuming first,
	// close the channel to unblock it.
	if he.processingDone != nil {
		close(he.processingDone)
		he.processingDone = nil
	}
}

// acknowledgePause checks if a pause has been requested and, if so, closes the
// processingDone channel to unblock PauseExecution. This must only be called
// between block processing iterations, ensuring no execution is in flight.
func (he *headersExecutor) acknowledgePause() {
	he.mutPaused.Lock()
	defer he.mutPaused.Unlock()

	if !he.isPaused {
		return
	}

	if he.processingDone != nil {
		close(he.processingDone)
		he.processingDone = nil
	}
}

func (he *headersExecutor) start(ctx context.Context) {
	log.Debug("headersExecutor.start: starting execution")

	for {
		select {
		case <-ctx.Done():
			he.acknowledgePause()
			return
		default:
		}

		he.acknowledgePause()
		he.mutPaused.Lock()
		isPaused := he.isPaused
		he.mutPaused.Unlock()

		if isPaused {
			time.Sleep(timeToSleep)
			continue
		}

		lastExecutedNonce, lastExecutedHeaderHash, _ := he.blockChain.GetLastExecutedBlockInfo()
		if len(lastExecutedHeaderHash) == 0 {
			he.acknowledgePause()
			time.Sleep(timeToSleep)
			continue
		}

		// check if we need to execute another block for the same nonce (replacement block)
		headerBodyPair, ok := he.blocksCache.GetByNonce(lastExecutedNonce)
		if !ok {
			// Either block not in cache (genesis or cleaned) or same hash (already executed)
			// Try to get the next block to execute
			headerBodyPair, ok = he.blocksCache.GetByNonce(lastExecutedNonce + 1)
			if !ok {
				he.acknowledgePause()
				time.Sleep(timeToSleep)
				continue
			}
		}

		if headerBodyPair.Header.GetNonce() == lastExecutedNonce && !bytes.Equal(lastExecutedHeaderHash, headerBodyPair.HeaderHash) {
			// Different block at same nonce - this is a replacement block and needs to be executed
			log.Debug("headersExecutor.start: detected replacement block at same nonce",
				"nonce", lastExecutedNonce,
				"executed_hash", lastExecutedHeaderHash,
				"replacement_hash", headerBodyPair.HeaderHash,
			)
		}

		if bytes.Equal(lastExecutedHeaderHash, headerBodyPair.HeaderHash) {
			// Already executed this block, try to get the next one
			headerBodyPair, ok = he.blocksCache.GetByNonce(lastExecutedNonce + 1)
			if !ok {
				he.acknowledgePause()
				time.Sleep(timeToSleep)
				continue
			}
		}

		err := he.process(ctx, headerBodyPair)
		if err != nil {
			if errors.Is(err, ErrContextMismatch) {
				he.acknowledgePause()
				time.Sleep(timeToSleep)
				continue
			}
			if errors.Is(err, errExecutionCanceled) {
				continue
			}
			he.handleProcessError(ctx, headerBodyPair)
		}
	}
}

func (he *headersExecutor) handleProcessError(ctx context.Context, pair cache.HeaderBodyPair) {
	retryCount := 0
	backoffTime := timeToSleepOnError
	var lastErr error

	for retryCount < maxRetryAttempts {
		he.mutPaused.Lock()
		isPaused := he.isPaused
		he.mutPaused.Unlock()

		if isPaused {
			return
		}

		pairFromQueue, ok := he.blocksCache.GetByNonce(pair.Header.GetNonce())
		if ok && !bytes.Equal(pair.HeaderHash, pairFromQueue.HeaderHash) {
			// continue the processing (pop the next header from queue)
			return
		}

		select {
		case <-ctx.Done():
			return
		default:
			he.mutPaused.Lock()
			isPausedRetry := he.isPaused
			he.mutPaused.Unlock()

			if isPausedRetry {
				return
			}

			// Exponential backoff with maximum limit
			timer := time.NewTimer(backoffTime)
			shouldRetry := he.waitForRetry(ctx, timer.C)
			if !shouldRetry {
				timer.Stop()
				return
			}
			backoffTime = backoffTime * 2
			if backoffTime > maxBackoffTime {
				backoffTime = maxBackoffTime
			}

			he.mutPaused.Lock()
			isPausedRetry = he.isPaused
			he.mutPaused.Unlock()

			if isPausedRetry {
				return
			}

			// retry with the same pair
			err := he.process(ctx, pair)
			if errors.Is(err, errExecutionCanceled) {
				return
			}
			if err == nil {
				log.Debug("headersExecutor.handleProcessError - retry succeeded",
					"nonce", pair.Header.GetNonce(),
					"retry_count", retryCount)
				return
			}

			retryCount++
			lastErr = err
			log.Warn("headersExecutor.handleProcessError - retry failed",
				"nonce", pair.Header.GetNonce(),
				"retry_count", retryCount,
				"max_retries", maxRetryAttempts,
				"err", err)
		}
	}

	log.Error("headersExecutor.handleProcessError - max retries exceeded, execution blocked at nonce, the same block will be retried",
		"nonce", pair.Header.GetNonce(),
		"max_retries", maxRetryAttempts,
		"last_error", lastErr)
}

func (he *headersExecutor) waitForRetry(ctx context.Context, retryTimer <-chan time.Time) bool {
	select {
	case <-ctx.Done():
		return false
	case <-he.pauseRequested:
		return false
	case <-retryTimer:
		return true
	}
}

func (he *headersExecutor) process(ctx context.Context, pair cache.HeaderBodyPair) error {
	ok := he.checkLastExecutionResultContext(pair.Header, pair.HeaderHash)
	if !ok {
		return ErrContextMismatch
	}

	attemptCtx, endAttempt := he.startAttempt(ctx, pair.Header)
	executionResult, err := he.blockProcessor.ProcessBlockProposal(attemptCtx, pair.Header, pair.HeaderHash, pair.Body)
	isCanceled := attemptCtx.Err() != nil
	endAttempt()
	if err != nil && isCanceled {
		log.Debug("headersExecutor.process block execution canceled", "nonce", pair.Header.GetNonce(), "err", err)
		return errExecutionCanceled
	}
	if err != nil {
		log.Warn("headersExecutor.process process block failed",
			"nonce", pair.Header.GetNonce(),
			"prevHash", pair.Header.GetPrevHash(),
			"err", err,
		)
		return err
	}

	// Validate execution result
	if check.IfNil(executionResult) {
		log.Warn("headersExecutor.process - nil execution result received",
			"nonce", pair.Header.GetNonce())
		he.blockProcessor.RevertBlockProposalState()
		return ErrNilExecutionResult
	}

	ok = he.checkLastExecutionResultContext(pair.Header, pair.HeaderHash)
	if !ok {
		he.blockProcessor.RevertBlockProposalState()
		return nil
	}

	lastCommittedBlockHeader, lastCommittedBlockHash := he.blockChain.GetCurrentBlockHeaderAndHash()
	if !check.IfNil(lastCommittedBlockHeader) &&
		executionResult.GetHeaderNonce() == lastCommittedBlockHeader.GetNonce() &&
		!bytes.Equal(executionResult.GetHeaderHash(), lastCommittedBlockHash) {
		log.Debug("headersExecutor.process - execution result header hash does not match last committed block hash",
			"nonce", pair.Header.GetNonce(),
			"exec_header_hash", executionResult.GetHeaderHash(),
			"committed_block_hash", lastCommittedBlockHash,
		)
		he.blockProcessor.RevertBlockProposalState()
		return nil
	}

	lastExecutionResult := he.blockChain.GetLastExecutionResult()
	if !check.IfNil(lastExecutionResult) {
		if !bytes.Equal(lastExecutionResult.GetHeaderHash(), pair.Header.GetPrevHash()) {
			log.Error("headersExecutor.process - header hash mismatch")
			he.blockProcessor.RevertBlockProposalState()
			return nil
		}
	}

	// All post-execution checks passed, commit the state now
	err = he.blockProcessor.CommitBlockProposalState(pair.Header, executionResult.GetHeaderHash())
	if err != nil {
		log.Warn("headersExecutor.process commit block proposal state failed",
			"nonce", pair.Header.GetNonce(),
			"err", err,
		)
		he.blockProcessor.RevertBlockProposalState()
		return err
	}

	// Add to execution tracker only after state is committed, so the tracker never
	// holds a result whose state was not persisted.
	added, err := he.executionTracker.AddExecutionResult(executionResult)
	if err != nil {
		he.blockProcessor.DiscardStateAccessesForHeader(executionResult.GetHeaderHash())
		log.Warn("headersExecutor.process add execution result failed",
			"nonce", pair.Header.GetNonce(),
			"err", err,
		)
		return err
	}
	if !added {
		he.blockProcessor.DiscardStateAccessesForHeader(executionResult.GetHeaderHash())
		// Result was rejected because consensus already committed a different block for this nonce.
		// State was already committed but the corrective flow on the next processing iteration
		// will recreate the trie from the expected root hash.
		log.Debug("headersExecutor.process execution result not added, skipping blockchain updates",
			"nonce", pair.Header.GetNonce(),
		)
		return nil
	}

	he.blockProcessor.PruneTrieAsyncHeader()

	he.blockChain.SetLastExecutionInfo(pair.Header, executionResult)

	he.signalProcessCompletion(pair.Header.GetNonce())

	log.Debug("headersExecutor.process completed",
		"nonce", pair.Header.GetNonce(),
		"exec nonce", executionResult.GetHeaderNonce(),
		"exec rootHash", executionResult.GetRootHash(),
	)

	return nil
}

// startAttempt registers the block execution as in flight, so that a pause can cancel it.
// The attempt starts canceled if a pause is already pending.
func (he *headersExecutor) startAttempt(ctx context.Context, header data.HeaderHandler) (context.Context, func()) {
	attemptCtx, cancel := context.WithCancel(ctx)

	he.mutPaused.Lock()
	if he.isPaused {
		cancel()
	}
	he.inFlightNonce = header.GetNonce()
	he.inFlightRound = header.GetRound()
	he.cancelInFlight = cancel
	he.mutPaused.Unlock()

	return attemptCtx, func() {
		he.mutPaused.Lock()
		he.cancelInFlight = nil
		he.mutPaused.Unlock()
		cancel()
	}
}

func (he *headersExecutor) signalProcessCompletion(currentNonce uint64) {
	if he.signalProcessCompletionChan == nil {
		return
	}

	select {
	case he.signalProcessCompletionChan <- currentNonce:
	default:
	}
}

func (he *headersExecutor) checkLastExecutionResultContext(
	currentHeader data.HeaderHandler,
	currentHeaderHash []byte,
) bool {
	if check.IfNil(currentHeader) {
		return false
	}

	lastExecutionResult := he.blockChain.GetLastExecutionResult()
	if check.IfNil(lastExecutionResult) {
		return true
	}

	if process.IsReplacementBlockForExecution(currentHeader, currentHeaderHash, lastExecutionResult) {
		return true
	}

	if currentHeader.GetNonce() != lastExecutionResult.GetHeaderNonce()+1 {
		log.Debug("headersExecutor.process: concurrent revert event",
			"previous nonce", lastExecutionResult.GetHeaderNonce(),
			"current nonce", currentHeader.GetNonce(),
			"err", process.ErrWrongNonceInBlock,
		)
		return false
	}

	lastExecResultHeaderHash := lastExecutionResult.GetHeaderHash()

	if !bytes.Equal(lastExecResultHeaderHash, currentHeader.GetPrevHash()) {
		log.Debug("headersExecutor.process: concurrent revert event",
			"header previous hash", currentHeader.GetPrevHash(),
			"last execution result hash", lastExecResultHeaderHash,
			"err", process.ErrBlockHashDoesNotMatch,
		)
		return false
	}

	return true
}

// GetSignalProcessCompletionChan returns the channel used to signal the sync loop after execution completes
func (he *headersExecutor) GetSignalProcessCompletionChan() chan uint64 {
	return he.signalProcessCompletionChan
}

// Close will close the blocks execution loop
func (he *headersExecutor) Close() error {
	if he.cancelFunc != nil {
		he.cancelFunc()
	}

	return nil
}

// IsInterfaceNil returns true if there is no value under the interface
func (he *headersExecutor) IsInterfaceNil() bool {
	return he == nil
}
