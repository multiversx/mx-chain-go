package topicsender

import (
	"fmt"
	"strings"
	"sync"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/core/random"
	"github.com/multiversx/mx-chain-core-go/marshal"

	"github.com/multiversx/mx-chain-go/dataRetriever"
	"github.com/multiversx/mx-chain-go/p2p"
)

var _ dataRetriever.TopicRequestSender = (*topicRequestSender)(nil)

// ArgTopicRequestSender is the argument structure used to create new topic request sender instance
type ArgTopicRequestSender struct {
	ArgBaseTopicSender
	Marshaller                  marshal.Marshalizer
	Randomizer                  dataRetriever.IntRandomizer
	PeerListCreator             dataRetriever.PeerListCreator
	NumIntraShardPeers          int
	NumCrossShardPeers          int
	NumFullHistoryPeers         int
	CurrentNetworkEpochProvider dataRetriever.CurrentNetworkEpochProviderHandler
	SelfShardIdProvider         dataRetriever.SelfShardIDProvider
	PeersRatingHandler          dataRetriever.PeersRatingHandler
}

type topicRequestSender struct {
	*baseTopicSender
	marshaller                         marshal.Marshalizer
	peerListCreator                    dataRetriever.PeerListCreator
	randomizer                         dataRetriever.IntRandomizer
	mutNumPeersToQuery                 sync.RWMutex
	numIntraShardPeers                 int
	numCrossShardPeers                 int
	numFullHistoryPeers                int
	currentNetworkEpochProviderHandler dataRetriever.CurrentNetworkEpochProviderHandler
	peersRatingHandler                 dataRetriever.PeersRatingHandler
	selfShardId                        uint32
}

// NewTopicRequestSender returns a new topic request sender instance
func NewTopicRequestSender(args ArgTopicRequestSender) (*topicRequestSender, error) {
	err := checkArgs(args)
	if err != nil {
		return nil, err
	}

	return &topicRequestSender{
		baseTopicSender:                    createBaseTopicSender(args.ArgBaseTopicSender),
		marshaller:                         args.Marshaller,
		peerListCreator:                    args.PeerListCreator,
		randomizer:                         args.Randomizer,
		numIntraShardPeers:                 args.NumIntraShardPeers,
		numCrossShardPeers:                 args.NumCrossShardPeers,
		numFullHistoryPeers:                args.NumFullHistoryPeers,
		currentNetworkEpochProviderHandler: args.CurrentNetworkEpochProvider,
		peersRatingHandler:                 args.PeersRatingHandler,
		selfShardId:                        args.SelfShardIdProvider.SelfId(),
	}, nil
}

func checkArgs(args ArgTopicRequestSender) error {
	err := checkBaseTopicSenderArgs(args.ArgBaseTopicSender)
	if err != nil {
		return err
	}
	if check.IfNil(args.Marshaller) {
		return dataRetriever.ErrNilMarshalizer
	}
	if check.IfNil(args.Randomizer) {
		return dataRetriever.ErrNilRandomizer
	}
	if check.IfNil(args.PeerListCreator) {
		return dataRetriever.ErrNilPeerListCreator
	}
	if check.IfNil(args.CurrentNetworkEpochProvider) {
		return dataRetriever.ErrNilCurrentNetworkEpochProvider
	}
	if check.IfNil(args.PeersRatingHandler) {
		return dataRetriever.ErrNilPeersRatingHandler
	}
	if check.IfNil(args.SelfShardIdProvider) {
		return dataRetriever.ErrNilSelfShardIDProvider
	}
	if args.NumIntraShardPeers < 0 {
		return fmt.Errorf("%w for NumIntraShardPeers as the value should be greater or equal than 0",
			dataRetriever.ErrInvalidValue)
	}
	if args.NumCrossShardPeers < 0 {
		return fmt.Errorf("%w for NumCrossShardPeers as the value should be greater or equal than 0",
			dataRetriever.ErrInvalidValue)
	}
	if args.NumFullHistoryPeers < 0 {
		return fmt.Errorf("%w for NumFullHistoryPeers as the value should be greater or equal than 0",
			dataRetriever.ErrInvalidValue)
	}
	if args.NumCrossShardPeers+args.NumIntraShardPeers < minPeersToQuery {
		return fmt.Errorf("%w for NumCrossShardPeers, NumIntraShardPeers as their sum should be greater or equal than %d",
			dataRetriever.ErrInvalidValue, minPeersToQuery)
	}
	return nil
}

// SendOnRequestTopic is used to send request data over channels (topics) to other peers
// This method only sends the request, the received data should be handled by interceptors
func (trs *topicRequestSender) SendOnRequestTopic(rd *dataRetriever.RequestData, originalHashes [][]byte) error {
	return trs.sendOnRequestTopic(rd, originalHashes, false)
}

// SendOnRequestTopicIncludingMainPeers also queries main peers during checkpoint trie recovery.
func (trs *topicRequestSender) SendOnRequestTopicIncludingMainPeers(rd *dataRetriever.RequestData, originalHashes [][]byte) error {
	return trs.sendOnRequestTopic(rd, originalHashes, true)
}

// SendOnRequestTopicToPeer sends the request only to the given peer, on whichever network it is connected
func (trs *topicRequestSender) SendOnRequestTopicToPeer(rd *dataRetriever.RequestData, originalHashes [][]byte, peer core.PeerID) error {
	buff, err := trs.marshaller.Marshal(rd)
	if err != nil {
		return err
	}

	messenger, isConnected := trs.messengerConnectedTo(peer)
	if !isConnected {
		return fmt.Errorf("%w, topic: %s, peer %s is not connected", dataRetriever.ErrSendRequest, trs.topicName, peer.Pretty())
	}

	trs.peersRatingHandler.DecreaseRating(peer)
	err = trs.sendToConnectedPeer(trs.topicName+core.TopicRequestSuffix, buff, peer, messenger)
	if err != nil {
		return err
	}

	trs.callDebugHandler(originalHashes, 1, 0)

	return nil
}

func (trs *topicRequestSender) messengerConnectedTo(peer core.PeerID) (p2p.MessageHandler, bool) {
	if trs.mainMessenger.IsConnected(peer) {
		return trs.mainMessenger, true
	}
	if trs.fullArchiveMessenger.IsConnected(peer) {
		return trs.fullArchiveMessenger, true
	}

	return nil, false
}

func (trs *topicRequestSender) sendOnRequestTopic(rd *dataRetriever.RequestData, originalHashes [][]byte, includeMainPeers bool) error {
	buff, err := trs.marshaller.Marshal(rd)
	if err != nil {
		return err
	}

	topicToSendRequest := trs.topicName + core.TopicRequestSuffix

	epochIsRecent := trs.currentNetworkEpochProviderHandler.EpochIsActiveInNetwork(rd.Epoch)
	epochOnMainPeers := epochIsRecent
	if !epochIsRecent {
		epochOnMainPeers = trs.currentNetworkEpochProviderHandler.EpochIsAvailableOnMainPeers(rd.Epoch)
	}
	sendToFullArchive := !epochIsRecent
	sendToMain := epochOnMainPeers || includeMainPeers

	var numSentIntra, numSentCross, numSentFullArchive int
	var intraPeers, crossPeers []core.PeerID
	fullHistoryPeers := make([]core.PeerID, 0)
	requestedNetworks := make([]string, 0)
	if sendToFullArchive {
		maxFullArchivePeersToQuery := trs.numFullHistoryPeers
		if sendToMain {
			// dual-send band: the main network is the primary source, full-archive is insurance only
			maxFullArchivePeersToQuery = min(numFullArchivePeersInDualBand, trs.numFullHistoryPeers)
		}

		numSentFullArchive, fullHistoryPeers = trs.sendOnFullArchiveNetwork(topicToSendRequest, buff, maxFullArchivePeersToQuery)

		requestedNetworks = append(requestedNetworks, "full archive network")
	}

	if sendToMain || numSentFullArchive == 0 {
		crossPeers = trs.peerListCreator.CrossShardPeerList()
		preferredPeer := trs.getPreferredPeer(trs.targetShardId)
		numSentCross = trs.sendOnTopic(
			crossPeers,
			preferredPeer,
			topicToSendRequest,
			buff,
			trs.numCrossShardPeers,
			trs.numCrossShardPeers,
			core.CrossShardPeer.String(),
			trs.mainMessenger)

		intraPeers = trs.peerListCreator.IntraShardPeerList()
		preferredPeer = trs.getPreferredPeer(trs.selfShardId)
		numSentIntra = trs.sendOnTopic(
			intraPeers,
			preferredPeer,
			topicToSendRequest,
			buff,
			trs.numIntraShardPeers,
			trs.numIntraShardPeers,
			core.IntraShardPeer.String(),
			trs.mainMessenger)

		requestedNetworks = append(requestedNetworks, "main network")
	}

	trs.callDebugHandler(originalHashes, numSentIntra+numSentFullArchive, numSentCross)

	if numSentCross+numSentIntra+numSentFullArchive == 0 {
		return fmt.Errorf("%w, topic: %s, crossPeers: %d, intraPeers: %d, fullHistoryPeers: %d, requested networks: %s",
			dataRetriever.ErrSendRequest,
			trs.topicName,
			len(crossPeers),
			len(intraPeers),
			len(fullHistoryPeers),
			strings.Join(requestedNetworks, ", "),
		)
	}

	return nil
}

// sendOnFullArchiveNetwork queries the topic subscribers first, then explores the rest of the
// connected peers with the leftover capacity; the topic view is a cached gossip-mesh snapshot that
// can be incomplete, so one exploration slot is always reserved while unexplored peers exist
func (trs *topicRequestSender) sendOnFullArchiveNetwork(topicToSendRequest string, buff []byte, maxPeersToQuery int) (int, []core.PeerID) {
	topicPeers := trs.fullArchiveMessenger.ConnectedPeersOnTopic(trs.topicName)
	allConnectedPeers := trs.fullArchiveMessenger.ConnectedPeers()
	fillPeers := peersNotIn(allConnectedPeers, topicPeers)
	preferredPeer := trs.getPreferredFullArchivePeer()

	pass1MaxPeers := maxPeersToQuery
	if len(fillPeers) > 0 && maxPeersToQuery > 1 {
		pass1MaxPeers = maxPeersToQuery - 1
	}

	numSent := trs.sendFullArchivePass(topicPeers, preferredPeer, topicToSendRequest, buff, pass1MaxPeers)

	remaining := maxPeersToQuery - numSent
	if remaining > 0 {
		numSent += trs.sendFullArchivePass(fillPeers, preferredPeer, topicToSendRequest, buff, remaining)
	}

	return numSent, allConnectedPeers
}

func (trs *topicRequestSender) sendFullArchivePass(
	peers []core.PeerID,
	preferredPeer core.PeerID,
	topicToSendRequest string,
	buff []byte,
	maxToSend int,
) int {
	if len(peers) == 0 || maxToSend <= 0 {
		return 0
	}

	candidates, preferred := splitPreferred(peers, preferredPeer, maxToSend)

	// full coverage on every full-archive pass: a coverage below the candidate count would let the
	// rating tiers exclude bad-rated capable peers from the shuffle indefinitely
	ratingCoverage := len(candidates)

	return trs.sendOnTopic(
		candidates,
		preferred,
		topicToSendRequest,
		buff,
		maxToSend,
		ratingCoverage,
		core.FullHistoryPeer.String(),
		trs.fullArchiveMessenger)
}

// splitPreferred prevents a double send: sendOnTopic prepends the preferred peer without removing
// it from the ordinary candidate list, so a preferred peer that is also a candidate could be
// contacted twice and consume two send slots
func splitPreferred(peers []core.PeerID, preferredPeer core.PeerID, maxToSend int) ([]core.PeerID, core.PeerID) {
	// with a single slot sendOnTopic does not inject the preferred peer; keep it an ordinary candidate
	if len(preferredPeer) == 0 || maxToSend <= 1 {
		return peers, ""
	}

	filtered := make([]core.PeerID, 0, len(peers))
	found := false
	for _, peer := range peers {
		if peer == preferredPeer {
			found = true
			continue
		}
		filtered = append(filtered, peer)
	}
	if !found {
		// the preferred peer belongs to the other pass
		return peers, ""
	}
	if len(filtered) == 0 {
		// sole candidate: keep it ordinary, an empty list would skip the pass entirely
		return peers, ""
	}

	return filtered, preferredPeer
}

func peersNotIn(allPeers []core.PeerID, excludedPeers []core.PeerID) []core.PeerID {
	excluded := make(map[core.PeerID]struct{}, len(excludedPeers))
	for _, peer := range excludedPeers {
		excluded[peer] = struct{}{}
	}

	remaining := make([]core.PeerID, 0, len(allPeers))
	for _, peer := range allPeers {
		_, isExcluded := excluded[peer]
		if !isExcluded {
			remaining = append(remaining, peer)
		}
	}

	return remaining
}

func (trs *topicRequestSender) callDebugHandler(originalHashes [][]byte, numSentIntra int, numSentCross int) {
	trs.mutDebugHandler.RLock()
	defer trs.mutDebugHandler.RUnlock()

	trs.debugHandler.LogRequestedData(trs.topicName, originalHashes, numSentIntra, numSentCross)
}

func createIndexList(listLength int) []int {
	indexes := make([]int, listLength)
	for i := 0; i < listLength; i++ {
		indexes[i] = i
	}

	return indexes
}

func (trs *topicRequestSender) sendOnTopic(
	peerList []core.PeerID,
	preferredPeer core.PeerID,
	topicToSendRequest string,
	buff []byte,
	maxToSend int,
	ratingCoverage int,
	peerType string,
	messenger p2p.MessageHandler,
) int {
	if len(peerList) == 0 || maxToSend == 0 {
		return 0
	}

	histogramMap := make(map[string]int)

	topRatedPeersList := trs.peersRatingHandler.GetTopRatedPeersFromList(peerList, ratingCoverage)

	indexes := createIndexList(len(topRatedPeersList))
	shuffledIndexes := random.FisherYatesShuffle(indexes, trs.randomizer)
	logData := make([]interface{}, 0)
	msgSentCounter := 0
	shouldSendToPreferredPeer := preferredPeer != "" && maxToSend > 1
	if shouldSendToPreferredPeer {
		shuffledIndexes = append([]int{preferredPeerIndex}, shuffledIndexes...)
	}

	for idx := 0; idx < len(shuffledIndexes); idx++ {
		peer := getPeerID(shuffledIndexes[idx], topRatedPeersList, preferredPeer, peerType, topicToSendRequest, histogramMap)

		// no matter the outcome of sendToConnectedPeer, decrease the peer's rating
		// this way we avoid(decreasing) peers with invalid connections or blacklisted by antiflooder
		trs.peersRatingHandler.DecreaseRating(peer)

		err := trs.sendToConnectedPeer(topicToSendRequest, buff, peer, messenger)
		if err != nil {
			log.Trace("sendToConnectedPeer failed",
				"topic", topicToSendRequest,
				"peer", peer.Pretty(),
				"peer type", peerType,
				"error", err.Error())
			continue
		}

		logData = append(logData, peerType)
		logData = append(logData, peer.Pretty())
		msgSentCounter++
		if msgSentCounter == maxToSend {
			break
		}
	}
	log.Trace("requests are sent to", logData...)
	log.Trace("request peers histogram", "max peers to send", maxToSend, "topic", topicToSendRequest, "histogram", histogramMap)

	return msgSentCounter
}

func getPeerID(index int, peersList []core.PeerID, preferredPeer core.PeerID, peerType string, topic string, histogramMap map[string]int) core.PeerID {
	if index == preferredPeerIndex {
		histogramMap["preferred"]++
		log.Trace("sending request to preferred peer", "peer", preferredPeer.Pretty(), "topic", topic, "peer type", peerType)

		return preferredPeer
	}

	histogramMap[peerType]++
	return peersList[index]
}

func (trs *topicRequestSender) getPreferredPeer(shardID uint32) core.PeerID {
	peersInShard, found := trs.getPreferredPeersInShard(shardID)
	if !found {
		return ""
	}

	return trs.getRandomPeerID(peersInShard)
}

func (trs *topicRequestSender) getPreferredPeersInShard(shardID uint32) ([]core.PeerID, bool) {
	preferredPeers := trs.mainPreferredPeersHolderHandler.Get()

	peers, found := preferredPeers[shardID]
	if !found || len(peers) == 0 {
		return nil, false
	}

	return peers, true
}

func (trs *topicRequestSender) getPreferredFullArchivePeer() core.PeerID {
	preferredPeersMap := trs.fullArchivePreferredPeersHolderHandler.Get()
	preferredPeersSlice := mapToSlice(preferredPeersMap)

	if len(preferredPeersSlice) == 0 {
		return ""
	}

	return trs.getRandomPeerID(preferredPeersSlice)
}

func (trs *topicRequestSender) getRandomPeerID(peerIDs []core.PeerID) core.PeerID {
	randomIdx := trs.randomizer.Intn(len(peerIDs))

	return peerIDs[randomIdx]
}

func mapToSlice(initialMap map[uint32][]core.PeerID) []core.PeerID {
	newSlice := make([]core.PeerID, 0, len(initialMap))

	for _, peerIDsOnShard := range initialMap {
		newSlice = append(newSlice, peerIDsOnShard...)
	}

	return newSlice
}

// SetNumPeersToQuery will set the number of intra shard and cross shard number of peers to query
func (trs *topicRequestSender) SetNumPeersToQuery(intra int, cross int) {
	trs.mutNumPeersToQuery.Lock()
	trs.numIntraShardPeers = intra
	trs.numCrossShardPeers = cross
	trs.mutNumPeersToQuery.Unlock()
}

// NumPeersToQuery will return the number of intra shard and cross shard number of peer to query
func (trs *topicRequestSender) NumPeersToQuery() (int, int) {
	trs.mutNumPeersToQuery.RLock()
	defer trs.mutNumPeersToQuery.RUnlock()

	return trs.numIntraShardPeers, trs.numCrossShardPeers
}

// IsInterfaceNil returns true if there is no value under the interface
func (trs *topicRequestSender) IsInterfaceNil() bool {
	return trs == nil
}
