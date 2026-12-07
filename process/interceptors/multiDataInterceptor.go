package interceptors

import (
	"sync"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data/batch"
	"github.com/multiversx/mx-chain-core-go/hashing"
	"github.com/multiversx/mx-chain-core-go/marshal"
	logger "github.com/multiversx/mx-chain-logger-go"
	"github.com/pkg/errors"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/debug/handler"
	"github.com/multiversx/mx-chain-go/p2p"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/interceptors/disabled"
)

var log = logger.GetOrCreate("process/interceptors")

// ArgMultiDataInterceptor is the argument for the multi-data interceptor
type ArgMultiDataInterceptor struct {
	Topic                          string
	Marshalizer                    marshal.Marshalizer
	Hasher                         hashing.Hasher
	DataFactory                    process.InterceptedDataFactory
	Processor                      process.InterceptorProcessor
	Throttler                      process.InterceptorThrottler
	AntifloodHandler               process.P2PAntifloodHandler
	WhiteListRequest               process.WhiteListHandler
	PreferredPeersHolder           process.PreferredPeersHolderHandler
	CurrentPeerId                  core.PeerID
	InterceptedDataVerifier        process.InterceptedDataVerifier
	ManagedPeersHolder             common.ManagedPeersHolder
	SkipUnrequestedDirectTrieNodes bool
}

// MultiDataInterceptor is used for intercepting packed multi data
type MultiDataInterceptor struct {
	*baseDataInterceptor
	marshalizer                    marshal.Marshalizer
	hasher                         hashing.Hasher
	factory                        process.InterceptedDataFactory
	whiteListRequest               process.WhiteListHandler
	skipUnrequestedDirectTrieNodes bool
	mutChunksProcessor             sync.RWMutex
	chunksProcessor                process.InterceptedChunksProcessor
}

// NewMultiDataInterceptor hooks a new interceptor for packed multi data
func NewMultiDataInterceptor(arg ArgMultiDataInterceptor) (*MultiDataInterceptor, error) {
	if len(arg.Topic) == 0 {
		return nil, process.ErrEmptyTopic
	}
	if check.IfNil(arg.Marshalizer) {
		return nil, process.ErrNilMarshalizer
	}
	if check.IfNil(arg.Hasher) {
		return nil, process.ErrNilHasher
	}
	if check.IfNil(arg.DataFactory) {
		return nil, process.ErrNilInterceptedDataFactory
	}
	if check.IfNil(arg.Processor) {
		return nil, process.ErrNilInterceptedDataProcessor
	}
	if check.IfNil(arg.Throttler) {
		return nil, process.ErrNilInterceptorThrottler
	}
	if check.IfNil(arg.AntifloodHandler) {
		return nil, process.ErrNilAntifloodHandler
	}
	if check.IfNil(arg.WhiteListRequest) {
		return nil, process.ErrNilWhiteListHandler
	}
	if check.IfNil(arg.PreferredPeersHolder) {
		return nil, process.ErrNilPreferredPeersHolder
	}
	if check.IfNil(arg.InterceptedDataVerifier) {
		return nil, process.ErrNilInterceptedDataVerifier
	}
	if len(arg.CurrentPeerId) == 0 {
		return nil, process.ErrEmptyPeerID
	}
	if check.IfNil(arg.ManagedPeersHolder) {
		return nil, process.ErrNilManagedPeersHolder
	}

	multiDataIntercept := &MultiDataInterceptor{
		baseDataInterceptor: &baseDataInterceptor{
			throttler:               arg.Throttler,
			antifloodHandler:        arg.AntifloodHandler,
			topic:                   arg.Topic,
			currentPeerId:           arg.CurrentPeerId,
			processor:               arg.Processor,
			preferredPeersHolder:    arg.PreferredPeersHolder,
			debugHandler:            handler.NewDisabledInterceptorDebugHandler(),
			interceptedDataVerifier: arg.InterceptedDataVerifier,
			managedPeersHolder:      arg.ManagedPeersHolder,
		},
		marshalizer:                    arg.Marshalizer,
		hasher:                         arg.Hasher,
		factory:                        arg.DataFactory,
		whiteListRequest:               arg.WhiteListRequest,
		skipUnrequestedDirectTrieNodes: arg.SkipUnrequestedDirectTrieNodes,
		chunksProcessor:                disabled.NewDisabledInterceptedChunksProcessor(),
	}

	return multiDataIntercept, nil
}

// ProcessReceivedMessage is the callback func from the p2p.Messenger and will be called each time a new message was received
// (for the topic this validator was registered to)
func (mdi *MultiDataInterceptor) ProcessReceivedMessage(message p2p.MessageP2P, fromConnectedPeer core.PeerID, _ p2p.MessageHandler) ([]byte, error) {
	err := mdi.preProcessMesage(message, fromConnectedPeer)
	if err != nil {
		return nil, err
	}

	b := batch.Batch{}
	err = mdi.marshalizer.Unmarshal(&b, message.Data())
	if err != nil {
		mdi.throttler.EndProcessing()

		// this situation is so severe that we need to black list de peers
		reason := "unmarshalable data got on topic " + mdi.topic
		mdi.antifloodHandler.BlacklistPeer(message.Peer(), reason, common.InvalidMessageBlacklistDuration)
		mdi.antifloodHandler.BlacklistPeer(fromConnectedPeer, reason, common.InvalidMessageBlacklistDuration)

		return nil, err
	}
	multiDataBuff := b.Data
	lenMultiData := len(multiDataBuff)
	if lenMultiData == 0 {
		mdi.throttler.EndProcessing()
		return nil, process.ErrNoDataInMessage
	}

	err = mdi.antifloodHandler.CanProcessMessagesOnTopic(
		fromConnectedPeer,
		mdi.topic,
		uint32(lenMultiData),
		uint64(len(message.Data())),
		message.SeqNo(),
	)
	if err != nil {
		mdi.throttler.EndProcessing()
		return nil, err
	}

	mdi.mutChunksProcessor.RLock()
	checkChunksRes, err := mdi.chunksProcessor.CheckBatch(&b, mdi.whiteListRequest, message.BroadcastMethod(), message.Peer())
	mdi.mutChunksProcessor.RUnlock()
	if err != nil {
		mdi.throttler.EndProcessing()
		if errors.Is(err, process.ErrDuplicatedInterceptedDataNotAllowed) {
			return nil, p2p.ErrMessageShouldBeIgnored
		}

		return nil, err
	}

	isIncompleteChunk := checkChunksRes.IsChunk && !checkChunksRes.HaveAllChunks
	if isIncompleteChunk {
		mdi.throttler.EndProcessing()
		return nil, nil
	}
	isCompleteChunk := checkChunksRes.IsChunk && checkChunksRes.HaveAllChunks
	if isCompleteChunk {
		multiDataBuff = [][]byte{checkChunksRes.CompleteBuffer}
	}

	allInterceptedData := make([]process.InterceptedData, 0, len(multiDataBuff))
	newInterceptedData := make([]process.InterceptedData, 0, len(multiDataBuff))
	errOriginator := mdi.antifloodHandler.IsOriginatorEligibleForTopic(message.Peer(), mdi.topic)
	var isWhiteListed bool
	for _, dataBuff := range multiDataBuff {
		var interceptedData process.InterceptedData
		interceptedData, isWhiteListed, err = mdi.interceptedData(
			dataBuff,
			message,
			fromConnectedPeer,
			errOriginator)

		if err == nil {
			allInterceptedData = append(allInterceptedData, interceptedData)
			newInterceptedData = append(newInterceptedData, interceptedData)
			continue
		}
		if errors.Is(err, process.ErrDuplicatedInterceptedDataNotAllowed) {
			allInterceptedData = append(allInterceptedData, interceptedData)
			continue
		}
		if mdi.skipUnrequestedDirectTrieNodes && message.BroadcastMethod() == p2p.Direct &&
			!isWhiteListed && errors.Is(err, process.ErrOnlyValidatorsCanUseThisTopic) {
			continue
		}

		if isWhiteListed && message.BroadcastMethod() == p2p.Direct {
			continue
		}

		mdi.throttler.EndProcessing()
		return nil, err
	}

	messageID := mdi.createInterceptedMultiDataMsgID(allInterceptedData)
	if len(newInterceptedData) == 0 {
		mdi.chunksProcessor.MarkVerified(&b, message.BroadcastMethod())
		mdi.throttler.EndProcessing()
		return messageID, p2p.ErrMessageShouldBeIgnored
	}

	go func() {
		cntSaves := 0
		for _, interceptedData := range newInterceptedData {
			dataSaved := mdi.processInterceptedData(interceptedData, message, fromConnectedPeer)
			if dataSaved {
				cntSaves++
			}
		}

		allInfoSaved := cntSaves == len(newInterceptedData)
		if allInfoSaved {
			mdi.chunksProcessor.MarkVerified(&b, message.BroadcastMethod())
		}
		mdi.throttler.EndProcessing()
	}()

	return messageID, nil
}

func (mdi *MultiDataInterceptor) createInterceptedMultiDataMsgID(interceptedMultiData []process.InterceptedData) []byte {
	if len(interceptedMultiData) == 0 {
		return nil
	}
	if len(interceptedMultiData) == 1 {
		return interceptedMultiData[0].Hash()
	}

	lenOneID := len(interceptedMultiData[0].Hash())
	data := make([]byte, 0, lenOneID*len(interceptedMultiData))
	for _, id := range interceptedMultiData {
		data = append(data, id.Hash()...)
	}
	if len(data) == 0 {
		return []byte{}
	}

	return mdi.hasher.Compute(string(data))
}

func (mdi *MultiDataInterceptor) interceptedData(
	dataBuff []byte,
	message p2p.MessageP2P,
	fromConnectedPeer core.PeerID,
	errOriginator error,
) (process.InterceptedData, bool, error) {
	originator := message.Peer()
	interceptedData, err := mdi.factory.Create(dataBuff, originator)
	if err != nil {
		// this situation is so severe that we need to black list de peers
		reason := "can not create object from received bytes, topic " + mdi.topic + ", error " + err.Error()
		mdi.antifloodHandler.BlacklistPeer(originator, reason, common.InvalidMessageBlacklistDuration)
		mdi.antifloodHandler.BlacklistPeer(fromConnectedPeer, reason, common.InvalidMessageBlacklistDuration)

		return nil, false, err
	}

	mdi.receivedDebugInterceptedData(interceptedData)

	isWhiteListed := mdi.whiteListRequest.IsWhiteListed(interceptedData)
	if !isWhiteListed && errOriginator != nil {
		log.Trace("got message from peer on topic only for validators", "originator",
			p2p.PeerIdToShortString(originator),
			"topic", mdi.topic,
			"err", errOriginator)
		return nil, isWhiteListed, errOriginator
	}

	isForCurrentShard := interceptedData.IsForCurrentShard()
	if !isForCurrentShard {
		log.Trace("intercepted data should not be processed",
			"pid", p2p.MessageOriginatorPid(message),
			"seq no", p2p.MessageOriginatorSeq(message),
			"topic", message.Topic(),
			"hash", interceptedData.Hash(),
			"is for this shard", isForCurrentShard,
		)
		return nil, isWhiteListed, process.ErrInterceptedDataNotForCurrentShard
	}

	err = mdi.interceptedDataVerifier.Verify(interceptedData, message.Topic(), message.BroadcastMethod())
	if err != nil {
		mdi.processDebugInterceptedData(interceptedData, err)

		isWrongVersion := errors.Is(err, process.ErrInvalidTransactionVersion) || errors.Is(err, process.ErrInvalidChainID)
		if isWrongVersion {
			// this situation is so severe that we need to black list de peers
			reason := "wrong version of received intercepted data, topic " + mdi.topic + ", error " + err.Error()
			mdi.antifloodHandler.BlacklistPeer(originator, reason, common.InvalidMessageBlacklistDuration)
			mdi.antifloodHandler.BlacklistPeer(fromConnectedPeer, reason, common.InvalidMessageBlacklistDuration)
		}

		return interceptedData, isWhiteListed, err
	}

	return interceptedData, isWhiteListed, nil
}

// RegisterHandler registers a callback function to be notified on received data
func (mdi *MultiDataInterceptor) RegisterHandler(handler func(topic string, hash []byte, data interface{})) {
	mdi.processor.RegisterHandler(handler)
}

// SetChunkProcessor sets the intercepted chunks processor
func (mdi *MultiDataInterceptor) SetChunkProcessor(processor process.InterceptedChunksProcessor) error {
	if check.IfNil(processor) {
		return process.ErrNilChunksProcessor
	}

	mdi.mutChunksProcessor.Lock()
	mdi.chunksProcessor = processor
	mdi.mutChunksProcessor.Unlock()

	return nil
}

// Close will call the chunk processor's close method
func (mdi *MultiDataInterceptor) Close() error {
	mdi.mutChunksProcessor.RLock()
	defer mdi.mutChunksProcessor.RUnlock()

	return mdi.chunksProcessor.Close()
}

// IsInterfaceNil returns true if there is no value under the interface
func (mdi *MultiDataInterceptor) IsInterfaceNil() bool {
	return mdi == nil
}
