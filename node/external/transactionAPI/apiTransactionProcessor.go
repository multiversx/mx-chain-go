package transactionAPI

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/batch"
	"github.com/multiversx/mx-chain-core-go/data/block"
	rewardTxData "github.com/multiversx/mx-chain-core-go/data/rewardTx"
	"github.com/multiversx/mx-chain-core-go/data/smartContractResult"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-core-go/data/typeConverters"
	"github.com/multiversx/mx-chain-core-go/marshal"
	logger "github.com/multiversx/mx-chain-logger-go"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/common/holders"
	"github.com/multiversx/mx-chain-go/consensus"
	"github.com/multiversx/mx-chain-go/dataRetriever"
	"github.com/multiversx/mx-chain-go/dblookupext"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/block/preprocess"
	"github.com/multiversx/mx-chain-go/process/smartContract"
	"github.com/multiversx/mx-chain-go/process/txstatus"
	"github.com/multiversx/mx-chain-go/sharding"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/storage"
	"github.com/multiversx/mx-chain-go/txcache"
)

var log = logger.GetOrCreate("node/transactionAPI")

const poolSnapshotTTL = 2 * time.Second

type apiTransactionProcessor struct {
	roundHandler                consensus.RoundHandler
	marshalizer                 marshal.Marshalizer
	addressPubKeyConverter      core.PubkeyConverter
	shardCoordinator            sharding.Coordinator
	historyRepository           dblookupext.HistoryRepository
	storageService              dataRetriever.StorageService
	dataPool                    dataRetriever.PoolsHolder
	uint64ByteSliceConverter    typeConverters.Uint64ByteSliceConverter
	feeComputer                 feeComputer
	txTypeHandler               process.TxTypeHandler
	txUnmarshaller              *txUnmarshaller
	transactionResultsProcessor *apiTransactionResultsProcessor
	refundDetector              *refundDetector
	gasUsedAndFeeProcessor      *gasUsedAndFeeProcessor
	enableEpochsHandler         common.EnableEpochsHandler
	enableRoundsHandler         common.EnableRoundsHandler
	txVersionChecker            process.TxVersionCheckerHandler
	chainHandler                data.ChainHandler
	txProcessor                 process.TransactionProcessor
	roundExclusionHandler       common.RoundExclusionHandler
	maxNumTxsInPoolResponse     uint32
	maxBytesInPoolResponse      uint64
	poolSnapshotTTL             time.Duration
	mutPoolSnapshot             sync.Mutex
	poolSnapshot                *common.TransactionsPoolAPIResponse
}

// NewAPITransactionProcessor will create a new instance of apiTransactionProcessor
func NewAPITransactionProcessor(args *ArgAPITransactionProcessor) (*apiTransactionProcessor, error) {
	err := checkNilArgs(args)
	if err != nil {
		return nil, err
	}

	txUnmarshalerAndPreparer := newTransactionUnmarshaller(
		args.Marshalizer,
		args.AddressPubKeyConverter,
		args.DataFieldParser,
		args.ShardCoordinator,
		args.EnableEpochsHandler,
	)
	txResultsProc := newAPITransactionResultProcessor(
		args.AddressPubKeyConverter,
		args.HistoryRepository,
		args.StorageService,
		args.Marshalizer,
		txUnmarshalerAndPreparer,
		args.LogsFacade,
		args.ShardCoordinator,
		args.DataFieldParser,
		args.EnableRoundsHandler,
	)

	refundDetectorInstance := NewRefundDetector()
	gasUsedAndFeeProc := newGasUsedAndFeeProcessor(
		args.FeeComputer,
		args.AddressPubKeyConverter,
		smartContract.NewArgumentParser(),
		args.TxMarshaller,
		args.EnableEpochsHandler,
	)

	return &apiTransactionProcessor{
		roundHandler:                args.RoundHandler,
		marshalizer:                 args.Marshalizer,
		addressPubKeyConverter:      args.AddressPubKeyConverter,
		shardCoordinator:            args.ShardCoordinator,
		historyRepository:           args.HistoryRepository,
		storageService:              args.StorageService,
		dataPool:                    args.DataPool,
		uint64ByteSliceConverter:    args.Uint64ByteSliceConverter,
		feeComputer:                 args.FeeComputer,
		txTypeHandler:               args.TxTypeHandler,
		txUnmarshaller:              txUnmarshalerAndPreparer,
		transactionResultsProcessor: txResultsProc,
		refundDetector:              refundDetectorInstance,
		gasUsedAndFeeProcessor:      gasUsedAndFeeProc,
		enableEpochsHandler:         args.EnableEpochsHandler,
		enableRoundsHandler:         args.EnableRoundsHandler,
		txVersionChecker:            args.TxVersionChecker,
		chainHandler:                args.ChainHandler,
		txProcessor:                 args.TxProcessor,
		roundExclusionHandler:       args.RoundExclusionHandler,
		maxNumTxsInPoolResponse:     args.MaxNumTxsInPoolResponse,
		maxBytesInPoolResponse:      args.MaxBytesInPoolResponse,
		poolSnapshotTTL:             poolSnapshotTTL,
	}, nil
}

// GetSCRsByTxHash will return a list of smart contract results based on a provided tx hash and smart contract result hash
func (atp *apiTransactionProcessor) GetSCRsByTxHash(txHash string, scrHash string) ([]*transaction.ApiSmartContractResult, error) {
	decodedScrHash, err := hex.DecodeString(scrHash)
	if err != nil {
		return nil, err
	}

	decodedTxHash, err := hex.DecodeString(txHash)
	if err != nil {
		return nil, err
	}

	if !atp.historyRepository.IsEnabled() {
		return nil, fmt.Errorf("cannot return smat contract results: %w", ErrDBLookExtensionIsNotEnabled)
	}

	miniblockMetadata, err := atp.historyRepository.GetMiniblockMetadataByTxHash(decodedScrHash)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ErrTransactionNotFound.Error(), err)
	}

	if atp.isRoundExcluded(miniblockMetadata.Round) {
		return nil, ErrTransactionNotFound
	}

	resultsHashes, err := atp.historyRepository.GetResultsHashesByTxHash(decodedTxHash, miniblockMetadata.Epoch)
	if err != nil {
		// It's perfectly normal to have transactions without SCRs.
		if errors.Is(err, dblookupext.ErrNotFoundInStorage) {
			return []*transaction.ApiSmartContractResult{}, nil
		}
		return nil, err
	}

	scrsAPI := make([]*transaction.ApiSmartContractResult, 0, len(resultsHashes.ScResultsHashesAndEpoch))
	for _, scrHashesEpoch := range resultsHashes.ScResultsHashesAndEpoch {
		scrs, errGet := atp.transactionResultsProcessor.getSmartContractResultsInTransactionByHashesAndEpoch(scrHashesEpoch.ScResultsHashes, scrHashesEpoch.Epoch)
		if errGet != nil {
			return nil, errGet
		}

		scrsAPI = append(scrsAPI, scrs...)
	}

	return scrsAPI, nil
}

// GetTransaction gets the transaction based on the given hash. It will search in the cache and the storage and
// will return the transaction in a format which can be respected by all types of transactions (normal, reward or unsigned)
func (atp *apiTransactionProcessor) GetTransaction(txHash string, withResults bool) (*transaction.ApiTransactionResult, error) {
	hash, err := hex.DecodeString(txHash)
	if err != nil {
		return nil, err
	}

	tx, err := atp.doGetTransaction(hash, withResults)
	if err != nil {
		return nil, err
	}

	if atp.isRoundExcluded(tx.Round) {
		return nil, ErrTransactionNotFound
	}

	tx.Hash = txHash
	atp.PopulateComputedFields(tx)

	if withResults {
		atp.gasUsedAndFeeProcessor.computeAndAttachGasUsedAndFee(tx)
	}

	return tx, nil
}

func (atp *apiTransactionProcessor) doGetTransaction(hash []byte, withResults bool) (*transaction.ApiTransactionResult, error) {
	txFromPool := atp.optionallyGetTransactionFromPool(hash)
	if txFromPool != nil {
		// we don't return immediately because storage/history takes priority if it succeeds
		txFromStorage, err := atp.fetchFromStorageOrHistory(hash, withResults)
		if err == nil {
			return txFromStorage, nil
		}

		// storage/history failed, but pool has it
		return txFromPool, nil
	}

	// no pool entry - just return storage/history result
	return atp.fetchFromStorageOrHistory(hash, withResults)
}

func (atp *apiTransactionProcessor) fetchFromStorageOrHistory(hash []byte, withResults bool) (*transaction.ApiTransactionResult, error) {
	if atp.historyRepository.IsEnabled() {
		return atp.lookupHistoricalTransaction(hash, withResults)
	}

	return atp.getTransactionFromStorage(hash)
}

// PopulateComputedFields populates (computes) transaction fields such as processing type(s), initially paid fee etc.
func (atp *apiTransactionProcessor) PopulateComputedFields(tx *transaction.ApiTransactionResult) {
	atp.populateComputedFieldsProcessingType(tx)
	atp.populateComputedFieldInitiallyPaidFee(tx)
	atp.populateComputedFieldIsRefund(tx)
}

func (atp *apiTransactionProcessor) populateComputedFieldsProcessingType(tx *transaction.ApiTransactionResult) {
	typeOnSource, typeOnDestination, _ := atp.txTypeHandler.ComputeTransactionTypeInEpoch(tx.Tx, tx.Epoch)
	tx.ProcessingTypeOnSource = typeOnSource.String()
	tx.ProcessingTypeOnDestination = typeOnDestination.String()
}

func (atp *apiTransactionProcessor) populateComputedFieldInitiallyPaidFee(tx *transaction.ApiTransactionResult) {
	// Only user-initiated transactions will present an initially paid fee.
	if tx.Type != string(transaction.TxTypeNormal) && tx.Type != string(transaction.TxTypeInvalid) {
		return
	}

	fee := atp.feeComputer.ComputeTransactionFee(tx)
	// For user-initiated transactions, we can assume the fee is always strictly positive (note: BigInt(0) is stringified as "").
	tx.InitiallyPaidFee = fee.String()

	isFeeFixActive := atp.enableEpochsHandler.IsFlagEnabledInEpoch(common.FixRelayedBaseCostFlag, tx.Epoch)
	_, fee, isRelayedV1V2 := atp.gasUsedAndFeeProcessor.getFeeOfRelayedV1V2(tx)
	isRelayedAfterFix := tx.IsRelayed && isFeeFixActive && isRelayedV1V2
	if isRelayedAfterFix {
		tx.InitiallyPaidFee = fee.String()
	}
}

func (atp *apiTransactionProcessor) populateComputedFieldIsRefund(tx *transaction.ApiTransactionResult) {
	if tx.Type != string(transaction.TxTypeUnsigned) {
		return
	}

	tx.IsRefund = atp.refundDetector.IsRefund(RefundDetectorInput{
		Value:         tx.Value,
		Data:          tx.Data,
		ReturnMessage: tx.ReturnMessage,
		GasLimit:      tx.GasLimit,
	})
}

// GetTransactionsPool will return a structure containing the transactions pool fields that is to be returned on API calls
func (atp *apiTransactionProcessor) GetTransactionsPool(fields string) (*common.TransactionsPoolAPIResponse, error) {
	snapshot := atp.getPoolSnapshot()
	requestedFieldsHandler := newFieldsHandler(fields)

	return &common.TransactionsPoolAPIResponse{
		RegularTransactions:     selectTxsFields(snapshot.RegularTransactions, requestedFieldsHandler),
		SmartContractResults:    selectTxsFields(snapshot.SmartContractResults, requestedFieldsHandler),
		Rewards:                 selectTxsFields(snapshot.Rewards, requestedFieldsHandler),
		NumRegularTransactions:  snapshot.NumRegularTransactions,
		NumSmartContractResults: snapshot.NumSmartContractResults,
		NumRewards:              snapshot.NumRewards,
	}, nil
}

// getPoolSnapshot returns the pool with all fields, walked at most once per poolSnapshotTTL whatever fields are requested
func (atp *apiTransactionProcessor) getPoolSnapshot() *common.TransactionsPoolAPIResponse {
	atp.mutPoolSnapshot.Lock()
	defer atp.mutPoolSnapshot.Unlock()

	if atp.poolSnapshot != nil {
		return atp.poolSnapshot
	}

	snapshot := &common.TransactionsPoolAPIResponse{}
	snapshot.RegularTransactions, snapshot.NumRegularTransactions = atp.getTxsFromPool(
		atp.dataPool.Transactions(), transaction.TxTypeNormal)
	snapshot.Rewards, snapshot.NumRewards = atp.getTxsFromPool(
		atp.dataPool.RewardTransactions(), transaction.TxTypeReward)
	snapshot.SmartContractResults, snapshot.NumSmartContractResults = atp.getTxsFromPool(
		atp.dataPool.UnsignedTransactions(), transaction.TxTypeUnsigned)

	atp.poolSnapshot = snapshot
	time.AfterFunc(atp.poolSnapshotTTL, atp.releasePoolSnapshot)

	return snapshot
}

func (atp *apiTransactionProcessor) releasePoolSnapshot() {
	atp.mutPoolSnapshot.Lock()
	atp.poolSnapshot = nil
	atp.mutPoolSnapshot.Unlock()
}

func selectTxsFields(txs []common.Transaction, requestedFieldsHandler fieldsHandler) []common.Transaction {
	selected := make([]common.Transaction, 0, len(txs))
	for _, tx := range txs {
		selected = append(selected, common.Transaction{TxFields: selectFields(tx.TxFields, requestedFieldsHandler)})
	}

	return selected
}

func selectFields(fields map[string]interface{}, requestedFieldsHandler fieldsHandler) map[string]interface{} {
	selected := make(map[string]interface{})
	for field, value := range fields {
		if requestedFieldsHandler.IsFieldSet(field) {
			selected[field] = value
		}
	}

	return selected
}

// getTxsFromPool returns, with all fields, at most maxNumTxsInPoolResponse transactions whose sizes add up to at most
// maxBytesInPoolResponse (a limit of 0 disables it) and the total number of transactions in the given pool
func (atp *apiTransactionProcessor) getTxsFromPool(
	pool dataRetriever.ShardedDataCacherNotifier,
	txType transaction.TxType,
) ([]common.Transaction, uint64) {
	txKeys := pool.Keys()
	numTxsToReturn := len(txKeys)
	if atp.maxNumTxsInPoolResponse > 0 && numTxsToReturn > int(atp.maxNumTxsInPoolResponse) {
		numTxsToReturn = int(atp.maxNumTxsInPoolResponse)
	}

	txs := make([]common.Transaction, 0, numTxsToReturn)
	numBytes := uint64(0)
	for _, key := range txKeys {
		if len(txs) == numTxsToReturn {
			break
		}

		txObj, found := pool.SearchFirstData(key)
		if !found {
			continue
		}
		sizedTx, isSized := txObj.(sizedObject)
		if isSized {
			numBytes += uint64(sizedTx.Size())
		}
		if atp.maxBytesInPoolResponse > 0 && numBytes > atp.maxBytesInPoolResponse {
			break
		}

		txs = append(txs, common.Transaction{TxFields: atp.getAllFieldsFromObj(txObj, txType, key)})
	}

	return txs, uint64(len(txKeys))
}

// GetTransactionsPoolForSender will return a structure containing the transactions for sender that is to be returned on API calls
func (atp *apiTransactionProcessor) GetTransactionsPoolForSender(sender, fields string) (*common.TransactionsPoolForSenderApiResponse, error) {
	senderAddr, err := atp.addressPubKeyConverter.Decode(sender)
	if err != nil {
		return nil, fmt.Errorf("%s, %w", ErrInvalidAddress.Error(), err)
	}

	senderShard := atp.shardCoordinator.ComputeId(senderAddr)

	fields = strings.Trim(fields, " ")
	fields = strings.ToLower(fields)
	wrappedTxs := atp.fetchTxsForSender(string(senderAddr), senderShard)
	if len(wrappedTxs) == 0 {
		return &common.TransactionsPoolForSenderApiResponse{
			Transactions: []common.Transaction{},
		}, nil
	}

	requestedFieldsHandler := newFieldsHandler(fields)
	transactions := &common.TransactionsPoolForSenderApiResponse{}
	for _, wrappedTx := range wrappedTxs {
		tx := atp.extractRequestedTxInfo(wrappedTx, requestedFieldsHandler, transaction.TxTypeNormal) // use TxTypeNormal for all, only used for sender encoding

		transactions.Transactions = append(transactions.Transactions, tx)
	}

	return transactions, nil
}

// GetLastPoolNonceForSender will return the last nonce from pool for sender that is to be returned on API calls
func (atp *apiTransactionProcessor) GetLastPoolNonceForSender(sender string) (uint64, error) {
	senderAddr, err := atp.addressPubKeyConverter.Decode(sender)
	if err != nil {
		return 0, fmt.Errorf("%s, %w", ErrInvalidAddress.Error(), err)
	}

	senderShard := atp.shardCoordinator.ComputeId(senderAddr)
	lastNonce, err := atp.fetchLastNonceForSender(string(senderAddr), senderShard)
	if err != nil {
		return 0, err
	}

	return lastNonce, nil
}

// GetTransactionsPoolNonceGapsForSender will return the nonce gaps from pool for sender, if exists, that is to be returned on API calls
func (atp *apiTransactionProcessor) GetTransactionsPoolNonceGapsForSender(sender string, senderAccountNonce uint64) (*common.TransactionsPoolNonceGapsForSenderApiResponse, error) {
	senderAddr, err := atp.addressPubKeyConverter.Decode(sender)
	if err != nil {
		return nil, fmt.Errorf("%s, %w", ErrInvalidAddress.Error(), err)
	}

	senderShard := atp.shardCoordinator.ComputeId(senderAddr)
	nonceGaps, err := atp.extractNonceGaps(string(senderAddr), senderShard, senderAccountNonce)
	if err != nil {
		return nil, err
	}

	return &common.TransactionsPoolNonceGapsForSenderApiResponse{
		Sender: sender,
		Gaps:   nonceGaps,
	}, nil
}

// GetSelectedTransactions will simulate a SelectTransactions, and it will return the corresponding hash of each selected transaction
func (atp *apiTransactionProcessor) GetSelectedTransactions(selectionOptions common.TxSelectionOptionsAPI, blockchain data.ChainHandler, accountsAdapter state.AccountsAdapter) (*common.TransactionsSelectionSimulationResult, error) {
	err := atp.recreateTrie(blockchain, accountsAdapter)
	if err != nil {
		return nil, err
	}

	selectedTransactions, err := atp.selectTransactions(accountsAdapter, selectionOptions)
	if err != nil {
		return nil, err
	}

	return &common.TransactionsSelectionSimulationResult{
		Transactions: selectedTransactions,
	}, nil
}

// GetVirtualNonce will return the virtual nonce of an account
func (atp *apiTransactionProcessor) GetVirtualNonce(address string) (*common.VirtualNonceOfAccountResponse, error) {
	pubKey, err := atp.addressPubKeyConverter.Decode(address)
	if err != nil {
		return nil, fmt.Errorf("%s, %w", ErrInvalidAddress.Error(), err)
	}

	virtualNonce, latestCommittedBlockResponse, err := atp.getVirtualNonceWithBlockInfo(pubKey)
	if err != nil {
		return nil, err
	}

	return &common.VirtualNonceOfAccountResponse{
		VirtualNonce:         virtualNonce,
		LatestCommittedBlock: *latestCommittedBlockResponse,
	}, nil
}

func (atp *apiTransactionProcessor) getAllFieldsFromObj(txObj interface{}, txType transaction.TxType, txHash []byte) map[string]interface{} {
	txResult := atp.getApiResultFromObj(txObj, txType)

	wrappedTx := &txcache.WrappedTransaction{
		Tx:     txResult.Tx,
		TxHash: txHash,
	}

	return atp.getFieldGettersForTx(wrappedTx, txType)
}

func (atp *apiTransactionProcessor) extractRequestedTxInfo(
	wrappedTx *txcache.WrappedTransaction,
	requestedFieldsHandler fieldsHandler,
	txType transaction.TxType,
) common.Transaction {
	fieldGetters := atp.getFieldGettersForTx(wrappedTx, txType)

	return common.Transaction{
		TxFields: selectFields(fieldGetters, requestedFieldsHandler),
	}
}

func (atp *apiTransactionProcessor) getFieldGettersForTx(
	wrappedTx *txcache.WrappedTransaction,
	txType transaction.TxType,
) map[string]interface{} {
	senderStr := "metachain"
	if txType != transaction.TxTypeReward {
		senderStr = atp.addressPubKeyConverter.SilentEncode(wrappedTx.Tx.GetSndAddr(), log)
	}

	var fieldGetters = map[string]interface{}{
		hashField:        hex.EncodeToString(wrappedTx.TxHash),
		nonceField:       wrappedTx.Tx.GetNonce(),
		senderField:      senderStr,
		receiverField:    atp.addressPubKeyConverter.SilentEncode(wrappedTx.Tx.GetRcvAddr(), log),
		gasLimitField:    wrappedTx.Tx.GetGasLimit(),
		gasPriceField:    wrappedTx.Tx.GetGasPrice(),
		ppu:              wrappedTx.PricePerUnit,
		rcvUsernameField: wrappedTx.Tx.GetRcvUserName(),
		dataField:        wrappedTx.Tx.GetData(),
		valueField:       getTxValue(wrappedTx),
		senderShardID:    atp.shardCoordinator.ComputeId(wrappedTx.Tx.GetSndAddr()),
		receiverShardID:  atp.shardCoordinator.ComputeId(wrappedTx.Tx.GetRcvAddr()),
	}

	guardedTx, isGuardedTx := wrappedTx.Tx.(data.GuardedTransactionHandler)
	if isGuardedTx && len(guardedTx.GetGuardianAddr()) > 0 {
		fieldGetters[signatureField] = hex.EncodeToString(guardedTx.GetSignature())

		if len(guardedTx.GetGuardianAddr()) > 0 {
			fieldGetters[guardianField] = atp.addressPubKeyConverter.SilentEncode(guardedTx.GetGuardianAddr(), log)
			fieldGetters[guardianSignatureField] = hex.EncodeToString(guardedTx.GetGuardianSignature())
		}
	}

	relayedTx, ok := wrappedTx.Tx.(data.RelayedTransactionHandler)
	if ok && len(relayedTx.GetRelayerAddr()) > 0 {
		fieldGetters[signatureField] = hex.EncodeToString(relayedTx.GetSignature())
		fieldGetters[relayerField] = atp.addressPubKeyConverter.SilentEncode(relayedTx.GetRelayerAddr(), log)
		fieldGetters[relayerSignatureField] = hex.EncodeToString(relayedTx.GetRelayerSignature())
	}

	return fieldGetters
}

func (atp *apiTransactionProcessor) recreateTrie(blockchain data.ChainHandler, accountStateAPI state.AccountsAdapter) error {
	if accountStateAPI == nil {
		return ErrNilAccountStateAPI
	}

	if blockchain == nil {
		return ErrNilBlockchain
	}

	currentRootHash, err := atp.getCurrentRootHash(blockchain)
	if err != nil {
		return err
	}

	blockHeader := blockchain.GetCurrentBlockHeader()
	if blockHeader == nil {
		return ErrNilBlockHeader
	}

	epoch := blockHeader.GetEpoch()
	rootHashHolder := holders.NewRootHashHolder(currentRootHash, core.OptionalUint32{Value: epoch, HasValue: true})

	// TODO: keep in mind that the selection simulation can be affected by other API requests which might alter the trie
	err = accountStateAPI.RecreateTrie(rootHashHolder)
	if err != nil {
		return err
	}

	return nil
}

func (atp *apiTransactionProcessor) getCurrentRootHash(
	blockchain data.ChainHandler,
) ([]byte, error) {
	blockHeader := blockchain.GetCurrentBlockHeader()
	if blockHeader == nil {
		return nil, ErrNilBlockHeader
	}

	if blockHeader.IsHeaderV3() {
		return getHeaderV3RootHash(blockchain)
	}

	currentRootHash := blockchain.GetCurrentBlockRootHash()
	if currentRootHash == nil {
		return nil, ErrNilCurrentRootHash
	}

	return currentRootHash, nil
}

func getHeaderV3RootHash(
	blockchain data.ChainHandler,
) ([]byte, error) {
	_, _, lastExecutedRootHash := blockchain.GetLastExecutedBlockInfo()
	if len(lastExecutedRootHash) != 0 {
		return lastExecutedRootHash, nil
	}

	blockHeader := blockchain.GetCurrentBlockHeader()

	// is first header v3, last executed block info might not be updated yet
	// rootHash can be taken from last execution results directly from header
	// on creation, the first header v3 has the last execution info from last header v2
	// and it should be available
	lastExecutionResult, err := common.ExtractBaseExecutionResultHandler(blockHeader.GetLastExecutionResultHandler())
	if err != nil {
		return nil, err
	}

	return lastExecutionResult.GetRootHash(), nil
}

func (atp *apiTransactionProcessor) selectTransactions(accountsAdapter state.AccountsAdapter, selectionOptions common.TxSelectionOptionsAPI) ([]common.Transaction, error) {
	cacheId := process.ShardCacherIdentifier(atp.shardCoordinator.SelfId(), atp.shardCoordinator.SelfId())
	cache := atp.dataPool.Transactions().ShardDataStore(cacheId)
	txCache, ok := cache.(*txcache.TxCache)
	if !ok {
		log.Warn("apiTransactionProcessor.selectTransactions could not cast to TxCache")
		return nil, ErrCouldNotCastToTxCache
	}

	argsSelectionSession := preprocess.ArgsSelectionSession{
		AccountsAdapter:         accountsAdapter,
		TransactionsProcessor:   atp.txProcessor,
		TxVersionCheckerHandler: atp.txVersionChecker,
	}

	selectionSession, err := preprocess.NewSelectionSession(argsSelectionSession)
	if err != nil {
		log.Warn("apiTransactionProcessor.selectTransactions could not create SelectionSession")
		return nil, err
	}

	selectedTxs, _, err := txCache.SimulateSelectTransactions(selectionSession, selectionOptions, 0)
	if err != nil {
		log.Warn("apiTransactionProcessor.selectTransactions could not SelectTransactions")
		return nil, err
	}

	// selection done from outgoing txPool
	return atp.extractTransactions(selectedTxs, selectionOptions, transaction.TxTypeNormal), nil
}

func (atp *apiTransactionProcessor) extractTransactions(txs []*txcache.WrappedTransaction, selectionOptions common.TxSelectionOptionsAPI, txType transaction.TxType) []common.Transaction {
	requestedFieldsHandler := newFieldsHandler(selectionOptions.GetRequestedFields())

	transactions := make([]common.Transaction, len(txs))
	for i, tx := range txs {
		transactions[i] = atp.extractRequestedTxInfo(tx, requestedFieldsHandler, txType)
	}

	return transactions
}

func (atp *apiTransactionProcessor) getVirtualNonceWithBlockInfo(
	address []byte,
) (uint64, *common.LatestCommittedBlockResponse, error) {
	cacheId := process.ShardCacherIdentifier(atp.shardCoordinator.SelfId(), atp.shardCoordinator.SelfId())
	cache := atp.dataPool.Transactions().ShardDataStore(cacheId)
	txCache, ok := cache.(*txcache.TxCache)
	if !ok {
		log.Warn("apiTransactionProcessor.getVirtualNonceWithBlockInfo could not cast to TxCache")
		return 0, nil, ErrCouldNotCastToTxCache
	}

	// the SelectionSession is used in this flow for fallbacks (e.g. the account does not exist in the proposed blocks, unexpected errors etc.)

	latestCommittedBlockHash := atp.chainHandler.GetCurrentBlockHeaderHash()
	currentHeader := atp.chainHandler.GetCurrentBlockHeader()
	currentNonce := uint64(0)
	if !check.IfNil(currentHeader) {
		currentNonce = currentHeader.GetNonce()
	}

	virtualNonce, rootHash, err := txCache.GetVirtualNonceAndRootHash(address)
	if err != nil {
		log.Warn("apiTransactionProcessor.getVirtualNonceWithBlockInfo could not get virtual nonce")
		return 0, nil, err
	}

	return virtualNonce, &common.LatestCommittedBlockResponse{
		Nonce:    currentNonce,
		Hash:     hex.EncodeToString(latestCommittedBlockHash),
		RootHash: hex.EncodeToString(rootHash),
	}, nil
}

func (atp *apiTransactionProcessor) fetchTxsForSender(sender string, senderShard uint32) []*txcache.WrappedTransaction {
	cacheId := process.ShardCacherIdentifier(senderShard, senderShard)
	cache := atp.dataPool.Transactions().ShardDataStore(cacheId)
	txCache, ok := cache.(*txcache.TxCache)
	if !ok {
		log.Warn("fetchTxsForSender could not cast to TxCache")
		return nil
	}

	txsForSender := txCache.GetTransactionsPoolForSender(sender)

	sort.Slice(txsForSender, func(i, j int) bool {
		return txsForSender[i].Tx.GetNonce() < txsForSender[j].Tx.GetNonce()
	})

	return txsForSender
}

func (atp *apiTransactionProcessor) fetchLastNonceForSender(sender string, senderShard uint32) (uint64, error) {
	wrappedTxs := atp.fetchTxsForSender(sender, senderShard)
	if len(wrappedTxs) == 0 {
		return 0, fmt.Errorf("%w, no transaction in pool for sender", ErrCannotRetrieveTransactions)
	}

	lastTx := wrappedTxs[len(wrappedTxs)-1]
	return lastTx.Tx.GetNonce(), nil
}

func (atp *apiTransactionProcessor) extractNonceGaps(sender string, senderShard uint32, senderAccountNonce uint64) ([]common.NonceGapApiResponse, error) {
	wrappedTxs := atp.fetchTxsForSender(sender, senderShard)
	if len(wrappedTxs) == 0 {
		return []common.NonceGapApiResponse{}, nil
	}

	nonceGaps := make([]common.NonceGapApiResponse, 0)
	firstNonceInPool := wrappedTxs[0].Tx.GetNonce()
	atp.appendGapFromAccountNonceIfNeeded(senderAccountNonce, firstNonceInPool, senderShard, &nonceGaps)

	for i := 0; i < len(wrappedTxs)-1; i++ {
		nextNonce := wrappedTxs[i+1].Tx.GetNonce()
		currentNonce := wrappedTxs[i].Tx.GetNonce()
		nonceDiff := nextNonce - currentNonce
		if nonceDiff > 1 {
			nonceGap := common.NonceGapApiResponse{
				From: currentNonce + 1,
				To:   nextNonce - 1,
			}
			nonceGaps = append(nonceGaps, nonceGap)
		}
	}

	return nonceGaps, nil
}

func (atp *apiTransactionProcessor) appendGapFromAccountNonceIfNeeded(
	senderAccountNonce uint64,
	firstNonceInPool uint64,
	senderShard uint32,
	nonceGaps *[]common.NonceGapApiResponse,
) {
	if atp.shardCoordinator.SelfId() != senderShard {
		return
	}

	nonceDif := firstNonceInPool - senderAccountNonce
	if nonceDif >= 1 {
		nonceGap := common.NonceGapApiResponse{
			From: senderAccountNonce,
			To:   firstNonceInPool - 1,
		}
		*nonceGaps = append(*nonceGaps, nonceGap)
	}
}

func (atp *apiTransactionProcessor) optionallyGetTransactionFromPool(hash []byte) *transaction.ApiTransactionResult {
	txObj, txType, found := atp.getTxObjFromDataPool(hash)
	if !found {
		return nil
	}

	return atp.getApiResultFromObj(txObj, txType)
}

func (atp *apiTransactionProcessor) getApiResultFromObj(txObj interface{}, txType transaction.TxType) *transaction.ApiTransactionResult {
	tx := atp.castObjToTransaction(txObj, txType)

	tx.SourceShard = atp.shardCoordinator.ComputeId(tx.Tx.GetSndAddr())
	tx.DestinationShard = atp.shardCoordinator.ComputeId(tx.Tx.GetRcvAddr())
	tx.Status = transaction.TxStatusPending

	return tx
}

func (atp *apiTransactionProcessor) computeTimestampsForRound(round uint64) (int64, int64) {
	if round == 0 {
		return 0, 0
	}

	timestampMs := int64(atp.roundHandler.GetTimeStampForRound(round))
	timestampSec := timestampMs / 1000

	return timestampSec, timestampMs
}

func (atp *apiTransactionProcessor) checkExecutionResultAndTx(txHash []byte, miniblockMetadata *dblookupext.MiniblockMetadata) (bool, error) {
	isSupernovaEnabled := atp.enableRoundsHandler.IsFlagEnabledInRound(common.SupernovaRoundFlag, miniblockMetadata.Round)
	if !isSupernovaEnabled {
		return true, nil
	}

	headerHash := miniblockMetadata.GetHeaderHash()
	executionResultsStorer, errG := atp.storageService.GetStorer(dataRetriever.ExecutionResultsUnit)
	if errG != nil {
		return false, errG
	}

	executionResultsBytes, err := executionResultsStorer.GetFromEpoch(headerHash, miniblockMetadata.GetEpoch())
	if err != nil {
		return false, err
	}

	if atp.shardCoordinator.SelfId() == core.MetachainShardId {
		// we cannot have unexecutable txs on metachain
		return true, nil
	}
	executionResult, err := atp.getExecutionResultFromBytes(executionResultsBytes)
	if err != nil {
		return false, err
	}

	// check if the transaction miniblock metadata has a mb header on execution result
	// if yes - the transaction was executed
	// if no  - the transaction was proposed but not executed, unless it was settled through receipts
	for _, mbHeader := range executionResult.GetMiniBlockHeaders() {
		if bytes.Equal(mbHeader.Hash, miniblockMetadata.MiniblockHash) {
			return true, nil
		}
	}

	return atp.isTxSettledThroughReceipts(txHash, executionResult)
}

// isTxSettledThroughReceipts checks whether the transaction is part of a receipt of the block, that is of an
// intra-shard miniblock created and settled during the execution of the block (for example, an in-shard refund).
// Such miniblocks are not part of the execution result's miniblock headers, but their transactions were settled
// during the execution of the parent transaction, so they must not be reported as not executed.
func (atp *apiTransactionProcessor) isTxSettledThroughReceipts(txHash []byte, executionResult *block.ExecutionResult) (bool, error) {
	receiptsHash := executionResult.GetReceiptsHash()
	if len(receiptsHash) == 0 {
		return false, nil
	}

	receiptsStorer, err := atp.storageService.GetStorer(dataRetriever.ReceiptsUnit)
	if err != nil {
		log.Debug("isTxSettledThroughReceipts(): cannot get the receipts storer", "error", err.Error())
		return false, nil
	}

	receiptsBytes, err := receiptsStorer.GetFromEpoch(receiptsHash, executionResult.GetHeaderEpoch())
	if err != nil {
		if storage.IsNotFoundInStorageErr(err) {
			return false, nil
		}

		return false, err
	}

	if len(receiptsBytes) == 0 {
		return false, nil
	}

	receiptsBatch := &batch.Batch{}
	err = atp.marshalizer.Unmarshal(receiptsBatch, receiptsBytes)
	if err != nil {
		return false, err
	}

	for _, miniBlockBytes := range receiptsBatch.Data {
		miniBlock := &block.MiniBlock{}
		err = atp.marshalizer.Unmarshal(miniBlock, miniBlockBytes)
		if err != nil {
			return false, err
		}

		for _, txHashInMiniBlock := range miniBlock.TxHashes {
			if bytes.Equal(txHashInMiniBlock, txHash) {
				return true, nil
			}
		}
	}

	return false, nil
}

func (atp *apiTransactionProcessor) getExecutionResultFromBytes(executionResultBytes []byte) (*block.ExecutionResult, error) {
	executionResult := &block.ExecutionResult{}
	err := atp.marshalizer.Unmarshal(executionResult, executionResultBytes)
	if err != nil {
		return nil, err
	}

	return executionResult, nil
}

func (atp *apiTransactionProcessor) lookupHistoricalTransaction(hash []byte, withResults bool) (*transaction.ApiTransactionResult, error) {
	miniblockMetadata, err := atp.historyRepository.GetMiniblockMetadataByTxHash(hash)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ErrTransactionNotFound.Error(), err)
	}

	if atp.isRoundExcluded(miniblockMetadata.Round) {
		return nil, ErrTransactionNotFound
	}

	isExecuted, err := atp.checkExecutionResultAndTx(hash, miniblockMetadata)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ErrTransactionNotFound.Error(), err)
	}

	txBytes, txType, found := atp.getTxBytesFromStorageByEpoch(hash, miniblockMetadata.Epoch)
	if !found {
		log.Warn("lookupHistoricalTransaction(): unexpected condition, cannot find transaction in storage")
		return nil, ErrCannotRetrieveTransaction
	}

	// After looking up a transaction from storage, it's impossible to say whether it was successful or invalid
	// (since both successful and invalid transactions are kept in the same storage unit),
	// so we have to use our extra information from the "miniblockMetadata" to correct the txType if appropriate
	if block.Type(miniblockMetadata.Type) == block.InvalidBlock {
		txType = transaction.TxTypeInvalid
	}

	tx, err := atp.txUnmarshaller.unmarshalTransaction(txBytes, txType, miniblockMetadata.Epoch)
	if err != nil {
		log.Warn("lookupHistoricalTransaction(): unexpected condition, cannot unmarshal transaction")
		return nil, fmt.Errorf("%s: %w", ErrCannotRetrieveTransaction.Error(), err)
	}

	putMiniblockFieldsInTransaction(tx, miniblockMetadata)
	tx.Timestamp, tx.TimestampMs = atp.computeTimestampsForRound(tx.Round)
	statusComputer, err := txstatus.NewStatusComputer(atp.shardCoordinator.SelfId(), atp.uint64ByteSliceConverter, atp.storageService)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ErrNilStatusComputer.Error(), err)
	}

	if !isExecuted {
		tx.Status = transaction.TxStatusNotExecutable
		return tx, nil
	}

	if ok, _ := statusComputer.SetStatusIfIsRewardReverted(
		tx,
		block.Type(miniblockMetadata.Type),
		miniblockMetadata.HeaderNonce,
		miniblockMetadata.HeaderHash); ok {
		return tx, nil
	}

	tx.Status, _ = statusComputer.ComputeStatusWhenInStorageKnowingMiniblock(
		block.Type(miniblockMetadata.Type), tx)

	if withResults {
		err = atp.transactionResultsProcessor.putResultsInTransaction(hash, tx, miniblockMetadata.Epoch, miniblockMetadata.Round)
		if err != nil {
			return nil, err
		}
	}

	return tx, nil
}

func putMiniblockFieldsInTransaction(tx *transaction.ApiTransactionResult, miniblockMetadata *dblookupext.MiniblockMetadata) *transaction.ApiTransactionResult {
	tx.Epoch = miniblockMetadata.Epoch
	tx.Round = miniblockMetadata.Round

	tx.MiniBlockType = block.Type(miniblockMetadata.Type).String()
	tx.MiniBlockHash = hex.EncodeToString(miniblockMetadata.MiniblockHash)
	tx.DestinationShard = miniblockMetadata.DestinationShardID
	tx.SourceShard = miniblockMetadata.SourceShardID

	tx.BlockNonce = miniblockMetadata.HeaderNonce
	tx.BlockHash = hex.EncodeToString(miniblockMetadata.HeaderHash)
	tx.NotarizedAtSourceInMetaNonce = miniblockMetadata.NotarizedAtSourceInMetaNonce
	tx.NotarizedAtSourceInMetaHash = hex.EncodeToString(miniblockMetadata.NotarizedAtSourceInMetaHash)
	tx.NotarizedAtDestinationInMetaNonce = miniblockMetadata.NotarizedAtDestinationInMetaNonce
	tx.NotarizedAtDestinationInMetaHash = hex.EncodeToString(miniblockMetadata.NotarizedAtDestinationInMetaHash)

	return tx
}

func (atp *apiTransactionProcessor) getTransactionFromStorage(hash []byte) (*transaction.ApiTransactionResult, error) {
	txBytes, txType, found := atp.getTxBytesFromStorage(hash)
	if !found {
		return nil, ErrTransactionNotFound
	}

	// will use the current epoch here as it is unknown at this point
	// considering that this epoch will be used for relayed v1/v2, this may lead
	// to inconsistent responses for relayed v1/v2 that will be returned from storage
	// that were executed before deactivation and the request is made after
	currentEpoch := atp.enableEpochsHandler.GetCurrentEpoch()
	tx, err := atp.txUnmarshaller.unmarshalTransaction(txBytes, txType, currentEpoch)
	if err != nil {
		return nil, err
	}

	tx.Timestamp, tx.TimestampMs = atp.computeTimestampsForRound(tx.Round)

	// TODO: take care of this when integrating the adaptivity
	statusComputer, err := txstatus.NewStatusComputer(atp.shardCoordinator.SelfId(), atp.uint64ByteSliceConverter, atp.storageService)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ErrNilStatusComputer.Error(), err)
	}
	tx.Status, _ = statusComputer.ComputeStatusWhenInStorageNotKnowingMiniblock(
		atp.shardCoordinator.ComputeId(tx.Tx.GetRcvAddr()), tx)

	return tx, nil
}

func (atp *apiTransactionProcessor) getTxObjFromDataPool(hash []byte) (interface{}, transaction.TxType, bool) {
	txObj, found := atp.getRegularTxObjFromDataPool(hash)
	if found && txObj != nil {
		return txObj, transaction.TxTypeNormal, true
	}

	txObj, found = atp.getRewardTxObjFromDataPool(hash)
	if found && txObj != nil {
		return txObj, transaction.TxTypeReward, true
	}

	txObj, found = atp.getUnsignedTxObjFromDataPool(hash)
	if found && txObj != nil {
		return txObj, transaction.TxTypeUnsigned, true
	}

	return nil, transaction.TxTypeInvalid, false
}

func (atp *apiTransactionProcessor) getRegularTxObjFromDataPool(hash []byte) (interface{}, bool) {
	txsPool := atp.dataPool.Transactions()
	txObj, found := txsPool.SearchFirstData(hash)
	return txObj, found
}

func (atp *apiTransactionProcessor) getRewardTxObjFromDataPool(hash []byte) (interface{}, bool) {
	rewardTxsPool := atp.dataPool.RewardTransactions()
	txObj, found := rewardTxsPool.SearchFirstData(hash)
	return txObj, found
}

func (atp *apiTransactionProcessor) getUnsignedTxObjFromDataPool(hash []byte) (interface{}, bool) {
	unsignedTxsPool := atp.dataPool.UnsignedTransactions()
	txObj, found := unsignedTxsPool.SearchFirstData(hash)
	return txObj, found
}

func (atp *apiTransactionProcessor) getTxBytesFromStorage(hash []byte) ([]byte, transaction.TxType, bool) {
	store := atp.storageService
	txsStorer, err := store.GetStorer(dataRetriever.TransactionUnit)
	if err != nil {
		return nil, transaction.TxTypeInvalid, false
	}

	txBytes, err := txsStorer.SearchFirst(hash)
	if err == nil {
		return txBytes, transaction.TxTypeNormal, true
	}

	rewardTxsStorer, err := store.GetStorer(dataRetriever.RewardTransactionUnit)
	if err != nil {
		return nil, transaction.TxTypeInvalid, false
	}

	txBytes, err = rewardTxsStorer.SearchFirst(hash)
	if err == nil {
		return txBytes, transaction.TxTypeReward, true
	}

	unsignedTxsStorer, err := store.GetStorer(dataRetriever.UnsignedTransactionUnit)
	if err != nil {
		return nil, transaction.TxTypeInvalid, false
	}

	txBytes, err = unsignedTxsStorer.SearchFirst(hash)
	if err == nil {
		return txBytes, transaction.TxTypeUnsigned, true
	}

	return nil, transaction.TxTypeInvalid, false
}

func (atp *apiTransactionProcessor) getTxBytesFromStorageByEpoch(hash []byte, epoch uint32) ([]byte, transaction.TxType, bool) {
	store := atp.storageService
	txsStorer, err := store.GetStorer(dataRetriever.TransactionUnit)
	if err != nil {
		return nil, transaction.TxTypeInvalid, false
	}

	txBytes, err := txsStorer.GetFromEpoch(hash, epoch)
	if err == nil {
		return txBytes, transaction.TxTypeNormal, true
	}

	rewardTxsStorer, err := store.GetStorer(dataRetriever.RewardTransactionUnit)
	if err != nil {
		return nil, transaction.TxTypeInvalid, false
	}

	txBytes, err = rewardTxsStorer.GetFromEpoch(hash, epoch)
	if err == nil {
		return txBytes, transaction.TxTypeReward, true
	}

	unsignedTxsStorer, err := store.GetStorer(dataRetriever.UnsignedTransactionUnit)
	if err != nil {
		return nil, transaction.TxTypeInvalid, false
	}

	txBytes, err = unsignedTxsStorer.GetFromEpoch(hash, epoch)
	if err == nil {
		return txBytes, transaction.TxTypeUnsigned, true
	}

	return nil, transaction.TxTypeInvalid, false
}

func (atp *apiTransactionProcessor) castObjToTransaction(txObj interface{}, txType transaction.TxType) *transaction.ApiTransactionResult {
	switch txType {
	case transaction.TxTypeNormal:
		if tx, ok := txObj.(*transaction.Transaction); ok {
			return atp.txUnmarshaller.prepareNormalTx(tx)
		}
	case transaction.TxTypeInvalid:
		if tx, ok := txObj.(*transaction.Transaction); ok {
			return atp.txUnmarshaller.prepareInvalidTx(tx)
		}
	case transaction.TxTypeReward:
		if tx, ok := txObj.(*rewardTxData.RewardTx); ok {
			return atp.txUnmarshaller.prepareRewardTx(tx)
		}
	case transaction.TxTypeUnsigned:
		if tx, ok := txObj.(*smartContractResult.SmartContractResult); ok {
			return atp.txUnmarshaller.prepareUnsignedTx(tx)
		}
	}

	log.Warn("castObjToTransaction() unexpected: unknown txType", "txType", txType)
	return &transaction.ApiTransactionResult{Type: string(transaction.TxTypeInvalid)}
}

func getTxValue(wrappedTx *txcache.WrappedTransaction) string {
	txValue := wrappedTx.Tx.GetValue()
	if txValue != nil {
		return txValue.String()
	}
	return "0"
}

// UnmarshalTransaction will try to unmarshal the transaction bytes based on the transaction type
func (atp *apiTransactionProcessor) UnmarshalTransaction(txBytes []byte, txType transaction.TxType, epoch uint32) (*transaction.ApiTransactionResult, error) {
	tx, err := atp.txUnmarshaller.unmarshalTransaction(txBytes, txType, epoch)
	if err != nil {
		return nil, err
	}

	return tx, nil
}

// UnmarshalReceipt will try to unmarshal the provided receipts bytes
func (atp *apiTransactionProcessor) UnmarshalReceipt(receiptBytes []byte) (*transaction.ApiReceipt, error) {
	return atp.txUnmarshaller.unmarshalReceipt(receiptBytes)
}

func (atp *apiTransactionProcessor) isRoundExcluded(round uint64) bool {
	if check.IfNil(atp.roundExclusionHandler) {
		return false
	}

	return atp.roundExclusionHandler.IsRoundExcluded(round)
}

// IsInterfaceNil returns true if underlying object is nil
func (atp *apiTransactionProcessor) IsInterfaceNil() bool {
	return atp == nil
}
