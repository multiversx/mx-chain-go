package groups

import (
	"encoding/hex"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data/smartContractResult"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-go/api/errors"
	"github.com/multiversx/mx-chain-go/api/middleware"
	"github.com/multiversx/mx-chain-go/api/shared"
	"github.com/multiversx/mx-chain-go/api/shared/logging"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/node/external"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/accountAuthentication"
	txSimData "github.com/multiversx/mx-chain-go/process/transactionEvaluator/data"
)

const (
	sendTransactionEndpoint          = "/transaction/send"
	simulateTransactionEndpoint      = "/transaction/simulate"
	simulateSCRCostEndpoint          = "/transaction/cost-scr"
	sendMultipleTransactionsEndpoint = "/transaction/send-multiple"
	getTransactionEndpoint           = "/transaction/:hash"
	getScrsByTxHashEndpoint          = "/transaction/scrs-by-tx-hash/:txhash"
	costEndpoint                     = "/transaction/cost"
	getTransactionsPoolEndpoint      = "/transaction/pool"
	getTransactionsPoolFullEndpoint  = "/transaction/pool/full"
	getSelectedTransactionsEndpoint  = "/transaction/pool/simulate-selection"
	getVirtualNonceEndpoint          = "/transaction/pool/:address/virtual-nonce"
	sendTransactionPath              = "/send"
	simulateTransactionPath          = "/simulate"
	simulateSCRCostPath              = "/cost-scr"
	costPath                         = "/cost"
	sendMultiplePath                 = "/send-multiple"
	getTransactionPath               = "/:txhash"
	getScrsByTxHashPath              = "/scrs-by-tx-hash/:txhash"
	getTransactionsPool              = "/pool"
	getSelectedTransactionsPath      = "/pool/simulate-selection"
	getVirtualNoncePath              = "/pool/:address/virtual-nonce"

	queryParamWithResults     = "withResults"
	queryParamCheckSignature  = "checkSignature"
	queryParamSender          = "by-sender"
	queryParamFields          = "fields"
	queryParamLastNonce       = "last-nonce"
	queryParamNonceGaps       = "nonce-gaps"
	queryParameterScrHash     = "scrHash"
	queryParameterWithSender  = "withSender"
	queryParameterWithRelayer = "withRelayer"
	queryParameterWithNonce   = "withNonce"

	jsonContentType       = "application/json; charset=utf-8"
	txPoolResponseMaxWait = 2 * time.Second
)

// transactionFacadeHandler defines the methods to be implemented by a facade for transaction requests
type transactionFacadeHandler interface {
	CreateTransaction(txArgs *external.ArgsCreateTransaction) (*transaction.Transaction, []byte, error)
	ValidateTransaction(tx *transaction.Transaction) error
	ValidateTransactionForSimulation(tx *transaction.Transaction, checkSignature bool) error
	SendBulkTransactions([]*transaction.Transaction) (uint64, error)
	SimulateTransactionExecution(tx *transaction.Transaction) (*txSimData.SimulationResultsWithVMOutput, error)
	SimulateSCRExecutionCost(scr *smartContractResult.SmartContractResult) (*transaction.CostResponse, error)
	GetTransaction(hash string, withResults bool) (*transaction.ApiTransactionResult, error)
	GetSCRsByTxHash(txHash string, scrHash string) ([]*transaction.ApiSmartContractResult, error)
	GetTransactionsPool(fields string) (*common.TransactionsPoolAPIResponse, error)
	GetTransactionsPoolForSender(sender, fields string) (*common.TransactionsPoolForSenderApiResponse, error)
	GetLastPoolNonceForSender(sender string) (uint64, error)
	GetTransactionsPoolNonceGapsForSender(sender string) (*common.TransactionsPoolNonceGapsForSenderApiResponse, error)
	GetSelectedTransactions(requestedFields string) (*common.TransactionsSelectionSimulationResult, error)
	GetVirtualNonce(address string) (*common.VirtualNonceOfAccountResponse, error)
	ComputeTransactionGasLimit(tx *transaction.Transaction) (*transaction.CostResponse, error)
	EncodeAddressPubkey(pk []byte) (string, error)
	GetThrottlerForEndpoint(endpoint string) (core.Throttler, bool)
	IsInterfaceNil() bool
}

type transactionGroup struct {
	*baseGroup
	facade             transactionFacadeHandler
	mutFacade          sync.RWMutex
	txPoolResponses    *txPoolResponseSharer
	sendMultipleLimits SendMultipleLimits
}

// SendMultipleLimits holds the limits applied to a single send-multiple request; 0 means unlimited
type SendMultipleLimits struct {
	MaxTransactions uint32
	MaxBodyBytes    uint32
}

// NewTransactionGroup returns a new instance of transactionGroup
func NewTransactionGroup(facade transactionFacadeHandler, sendMultipleLimits SendMultipleLimits) (*transactionGroup, error) {
	if check.IfNil(facade) {
		return nil, fmt.Errorf("%w for transaction group", errors.ErrNilFacadeHandler)
	}

	tg := &transactionGroup{
		facade:             facade,
		baseGroup:          &baseGroup{},
		txPoolResponses:    newTxPoolResponseSharer(txPoolResponseMaxWait),
		sendMultipleLimits: sendMultipleLimits,
	}

	endpoints := []*shared.EndpointHandlerData{
		{
			Path:    sendTransactionPath,
			Method:  http.MethodPost,
			Handler: tg.sendTransaction,
			AdditionalMiddlewares: []shared.AdditionalMiddleware{
				{
					Middleware: middleware.CreateEndpointThrottlerFromFacade(sendTransactionEndpoint, func() interface{} {
						return tg.getFacade()
					}),
					Position: shared.Before,
				},
			},
		},
		{
			Path:    simulateTransactionPath,
			Method:  http.MethodPost,
			Handler: tg.simulateTransaction,
			AdditionalMiddlewares: []shared.AdditionalMiddleware{
				{
					Middleware: middleware.CreateEndpointThrottlerFromFacade(simulateTransactionEndpoint, func() interface{} {
						return tg.getFacade()
					}),
					Position: shared.Before,
				},
			},
		},
		{
			Path:    simulateSCRCostPath,
			Method:  http.MethodPost,
			Handler: tg.simulateSCR,
			AdditionalMiddlewares: []shared.AdditionalMiddleware{
				{
					Middleware: middleware.CreateEndpointThrottlerFromFacade(simulateSCRCostEndpoint, func() interface{} {
						return tg.getFacade()
					}),
					Position: shared.Before,
				},
			},
		},
		{
			Path:    costPath,
			Method:  http.MethodPost,
			Handler: tg.computeTransactionGasLimit,
			AdditionalMiddlewares: []shared.AdditionalMiddleware{
				{
					Middleware: middleware.CreateEndpointThrottlerFromFacade(costEndpoint, func() interface{} {
						return tg.getFacade()
					}),
					Position: shared.Before,
				},
			},
		},
		{
			Path:    getTransactionsPool,
			Method:  http.MethodGet,
			Handler: tg.getTransactionsPool,
			AdditionalMiddlewares: []shared.AdditionalMiddleware{
				{
					Middleware: middleware.CreateRequestThrottlerFromFacade(getTransactionsPoolThrottlerName, func() interface{} {
						return tg.getFacade()
					}),
					Position: shared.Before,
				},
			},
		},
		{
			Path:    getSelectedTransactionsPath,
			Method:  http.MethodGet,
			Handler: tg.simulateTransactionsSelection,
			AdditionalMiddlewares: []shared.AdditionalMiddleware{
				{
					Middleware: middleware.CreateEndpointThrottlerFromFacade(getSelectedTransactionsEndpoint, func() interface{} {
						return tg.getFacade()
					}),
					Position: shared.Before,
				},
			},
		},
		{
			Path:    getVirtualNoncePath,
			Method:  http.MethodGet,
			Handler: tg.getVirtualNonceByAddress,
			AdditionalMiddlewares: []shared.AdditionalMiddleware{
				{
					Middleware: middleware.CreateEndpointThrottlerFromFacade(getVirtualNonceEndpoint, func() interface{} {
						return tg.getFacade()
					}),
					Position: shared.Before,
				},
			},
		},
		{
			Path:    sendMultiplePath,
			Method:  http.MethodPost,
			Handler: tg.sendMultipleTransactions,
			AdditionalMiddlewares: []shared.AdditionalMiddleware{
				{
					Middleware: middleware.CreateEndpointThrottlerFromFacade(sendMultipleTransactionsEndpoint, func() interface{} {
						return tg.getFacade()
					}),
					Position: shared.Before,
				},
			},
		},
		{
			Path:    getTransactionPath,
			Method:  http.MethodGet,
			Handler: tg.getTransaction,
			AdditionalMiddlewares: []shared.AdditionalMiddleware{
				{
					Middleware: middleware.CreateEndpointThrottlerFromFacade(getTransactionEndpoint, func() interface{} {
						return tg.getFacade()
					}),
					Position: shared.Before,
				},
			},
		},
		{
			Path:    getScrsByTxHashPath,
			Method:  http.MethodGet,
			Handler: tg.getScrsByTxHash,
			AdditionalMiddlewares: []shared.AdditionalMiddleware{
				{
					Middleware: middleware.CreateEndpointThrottlerFromFacade(getScrsByTxHashEndpoint, func() interface{} {
						return tg.getFacade()
					}),
					Position: shared.Before,
				},
			},
		},
	}
	tg.endpoints = endpoints

	return tg, nil
}

// TxResponse represents the structure on which the response will be validated against
type TxResponse struct {
	transaction.FrontendTransaction
	ShardID     uint32 `json:"shardId"`
	Hash        string `json:"hash"`
	BlockNumber uint64 `json:"blockNumber"`
	BlockHash   string `json:"blockHash"`
	Timestamp   uint64 `json:"timestamp"`
}

func (tg *transactionGroup) simulateSCR(c *gin.Context) {
	scr, err := decodeSCRCostRequest(c)
	if err != nil {
		shared.RespondWithValidationError(c, errors.ErrValidation, err)
		return
	}

	start := time.Now()
	executionResults, err := tg.getFacade().SimulateSCRExecutionCost(scr)
	logging.LogAPIActionDurationIfNeeded(start, "API call: SimulateSCRExecution")
	if err != nil {
		c.JSON(
			http.StatusInternalServerError,
			shared.GenericAPIResponse{
				Data:  nil,
				Error: err.Error(),
				Code:  shared.ReturnCodeInternalError,
			},
		)
		return
	}

	c.JSON(
		http.StatusOK,
		shared.GenericAPIResponse{
			Data:  executionResults,
			Error: "",
			Code:  shared.ReturnCodeSuccess,
		},
	)
}

func respondInternalTransactionError(c *gin.Context) {
	shared.RespondWith(c, http.StatusInternalServerError, nil, errors.ErrTxGenerationFailed.Error(), shared.ReturnCodeInternalError)
}

func respondTransactionError(c *gin.Context, authenticated bool, err error, legacyStatus int) {
	if authenticated {
		err = accountAuthentication.InputError(err)
		if err == nil {
			respondInternalTransactionError(c)
			return
		}
	} else if legacyStatus == http.StatusInternalServerError {
		shared.RespondWith(c, http.StatusInternalServerError, nil, err.Error(), shared.ReturnCodeInternalError)
		return
	}
	shared.RespondWithValidationError(c, errors.ErrTxGenerationFailed, err)
}

// simulateTransaction will receive a transaction from the client and will simulate its execution and return the results
func (tg *transactionGroup) simulateTransaction(c *gin.Context) {
	ftx, err := decodeTransaction(c.Request.Body)
	if err != nil {
		shared.RespondWithValidationError(c, errors.ErrValidation, err)
		return
	}

	checkSignature, err := getQueryParameterCheckSignature(c)
	if err != nil {
		c.JSON(
			http.StatusBadRequest,
			shared.GenericAPIResponse{
				Data:  nil,
				Error: errors.ErrValidation.Error(),
				Code:  shared.ReturnCodeRequestError,
			},
		)
		return
	}

	tx, txHash, err := tg.createTransaction(&ftx)
	if err != nil {
		respondTransactionError(c, ftx.Authentication != nil, err, http.StatusBadRequest)
		return
	}

	if !tg.validateForSimulation(c, tx, checkSignature) {
		return
	}

	start := time.Now()
	executionResults, err := tg.getFacade().SimulateTransactionExecution(tx)
	logging.LogAPIActionDurationIfNeeded(start, "API call: SimulateTransactionExecution")
	if err != nil {
		respondTransactionError(c, ftx.Authentication != nil, err, http.StatusInternalServerError)
		return
	}

	executionResults.Hash = hex.EncodeToString(txHash)
	c.JSON(
		http.StatusOK,
		shared.GenericAPIResponse{
			Data:  gin.H{"result": executionResults},
			Error: "",
			Code:  shared.ReturnCodeSuccess,
		},
	)
}

// sendTransaction will receive a transaction from the client and propagate it for processing
func (tg *transactionGroup) sendTransaction(c *gin.Context) {
	ftx, err := decodeTransaction(c.Request.Body)
	if err != nil {
		shared.RespondWithValidationError(c, errors.ErrValidation, err)
		return
	}

	tx, txHash, err := tg.createTransaction(&ftx)
	if err != nil {
		respondTransactionError(c, ftx.Authentication != nil, err, http.StatusBadRequest)
		return
	}

	start := time.Now()
	err = tg.getFacade().ValidateTransaction(tx)
	logging.LogAPIActionDurationIfNeeded(start, "API call: ValidateTransaction")
	if err != nil {
		respondTransactionError(c, ftx.Authentication != nil, err, http.StatusBadRequest)
		return
	}

	start = time.Now()
	_, err = tg.getFacade().SendBulkTransactions([]*transaction.Transaction{tx})
	logging.LogAPIActionDurationIfNeeded(start, "API call: SendBulkTransactions")
	if err != nil {
		respondTransactionError(c, ftx.Authentication != nil, err, http.StatusInternalServerError)
		return
	}

	txHexHash := hex.EncodeToString(txHash)
	c.JSON(
		http.StatusOK,
		shared.GenericAPIResponse{
			Data:  gin.H{"txHash": txHexHash},
			Error: "",
			Code:  shared.ReturnCodeSuccess,
		},
	)
}

// sendMultipleTransactions will receive a number of transactions and will propagate them for processing
func (tg *transactionGroup) sendMultipleTransactions(c *gin.Context) {
	if tg.sendMultipleLimits.MaxBodyBytes > 0 {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, int64(tg.sendMultipleLimits.MaxBodyBytes))
	}
	ftxs, err := decodeSendMultipleTransactions(c.Request.Body, tg.sendMultipleLimits.MaxTransactions)
	if err != nil {
		shared.RespondWithValidationError(c, errors.ErrValidation, err)
		return
	}

	var (
		txs    []*transaction.Transaction
		tx     *transaction.Transaction
		txHash []byte
	)

	var start time.Time
	txsHashes := make(map[int]string)
	hasAuthentication, internalFailure := false, false
	for idx, receivedTx := range ftxs {
		hasAuthentication = hasAuthentication || receivedTx.Authentication != nil
		tx, txHash, err = tg.createTransaction(&receivedTx)
		if err == nil {
			err = tg.getFacade().ValidateTransaction(tx)
		}
		if err != nil {
			if receivedTx.Authentication != nil && accountAuthentication.InputError(err) == nil {
				internalFailure = true
			}
			continue
		}

		txs = append(txs, tx)
		txsHashes[idx] = hex.EncodeToString(txHash)
	}
	if internalFailure && len(txs) == 0 {
		respondInternalTransactionError(c)
		return
	}
	if hasAuthentication && len(txs) == 0 {
		shared.RespondWithValidationError(c, errors.ErrValidation, process.ErrNoTxToProcess)
		return
	}

	start = time.Now()
	numOfSentTxs, err := tg.getFacade().SendBulkTransactions(txs)
	logging.LogAPIActionDurationIfNeeded(start, "API call: SendBulkTransactions")
	if err != nil {
		respondTransactionError(c, hasAuthentication, err, http.StatusInternalServerError)
		return
	}

	c.JSON(
		http.StatusOK,
		shared.GenericAPIResponse{
			Data: gin.H{
				"txsSent":   numOfSentTxs,
				"txsHashes": txsHashes,
			},
			Error: "",
			Code:  shared.ReturnCodeSuccess,
		},
	)
}

func (tg *transactionGroup) getScrsByTxHash(c *gin.Context) {
	txhash := c.Param("txhash")
	if txhash == "" {
		c.JSON(
			http.StatusBadRequest,
			shared.GenericAPIResponse{
				Data:  nil,
				Error: fmt.Sprintf("%s: %s", errors.ErrValidation.Error(), errors.ErrValidationEmptyTxHash.Error()),
				Code:  shared.ReturnCodeRequestError,
			},
		)
		return
	}
	scrHashStr := c.Request.URL.Query().Get(queryParameterScrHash)
	if scrHashStr == "" {
		c.JSON(
			http.StatusBadRequest,
			shared.GenericAPIResponse{
				Data:  nil,
				Error: fmt.Sprintf("%s: %s", errors.ErrValidation.Error(), errors.ErrValidationEmptySCRHash.Error()),
				Code:  shared.ReturnCodeRequestError,
			},
		)
		return
	}

	start := time.Now()
	scrs, err := tg.getFacade().GetSCRsByTxHash(txhash, scrHashStr)
	if err != nil {
		c.JSON(
			http.StatusInternalServerError,
			shared.GenericAPIResponse{
				Data:  nil,
				Error: fmt.Sprintf("%s: %s", errors.ErrGetSmartContractResults.Error(), err.Error()),
				Code:  shared.ReturnCodeInternalError,
			},
		)
		return
	}
	logging.LogAPIActionDurationIfNeeded(start, "API call: GetSCRsByTxHash")

	c.JSON(
		http.StatusOK,
		shared.GenericAPIResponse{
			Data:  gin.H{"scrs": scrs},
			Error: "",
			Code:  shared.ReturnCodeSuccess,
		},
	)
}

func (tg *transactionGroup) getVirtualNonceByAddress(c *gin.Context) {
	address := c.Param("address")
	if address == "" {
		c.JSON(
			http.StatusBadRequest,
			shared.GenericAPIResponse{
				Data:  nil,
				Error: fmt.Sprintf("%s: %s", errors.ErrValidation.Error(), errors.ErrEmptyAddress.Error()),
				Code:  shared.ReturnCodeRequestError,
			},
		)
		return
	}

	start := time.Now()
	virtualNonce, err := tg.getFacade().GetVirtualNonce(address)
	if err != nil {
		c.JSON(
			http.StatusInternalServerError,
			shared.GenericAPIResponse{
				Data:  nil,
				Error: fmt.Sprintf("%s: %s", errors.ErrGetVirtualNonce.Error(), err.Error()),
				Code:  shared.ReturnCodeInternalError,
			},
		)
		return
	}
	logging.LogAPIActionDurationIfNeeded(start, "API call: GetVirtualNonce")

	c.JSON(
		http.StatusOK,
		shared.GenericAPIResponse{
			Data:  gin.H{"virtualNonce": virtualNonce},
			Error: "",
			Code:  shared.ReturnCodeSuccess,
		},
	)
}

// getTransaction returns transaction details for a given txhash
func (tg *transactionGroup) getTransaction(c *gin.Context) {
	txhash := c.Param("txhash")
	if txhash == "" {
		c.JSON(
			http.StatusBadRequest,
			shared.GenericAPIResponse{
				Data:  nil,
				Error: fmt.Sprintf("%s: %s", errors.ErrValidation.Error(), errors.ErrValidationEmptyTxHash.Error()),
				Code:  shared.ReturnCodeRequestError,
			},
		)
		return
	}

	withResults, err := getQueryParamWithResults(c)
	if err != nil {
		c.JSON(
			http.StatusBadRequest,
			shared.GenericAPIResponse{
				Data:  nil,
				Error: errors.ErrValidation.Error(),
				Code:  shared.ReturnCodeRequestError,
			},
		)
		return
	}

	start := time.Now()
	tx, err := tg.getFacade().GetTransaction(txhash, withResults)
	logging.LogAPIActionDurationIfNeeded(start, "API call: GetTransaction")
	if err != nil {
		c.JSON(
			http.StatusInternalServerError,
			shared.GenericAPIResponse{
				Data:  nil,
				Error: fmt.Sprintf("%s: %s", errors.ErrGetTransaction.Error(), err.Error()),
				Code:  shared.ReturnCodeInternalError,
			},
		)
		return
	}

	c.JSON(
		http.StatusOK,
		shared.GenericAPIResponse{
			Data:  gin.H{"transaction": tx},
			Error: "",
			Code:  shared.ReturnCodeSuccess,
		},
	)
}

func (tg *transactionGroup) validateForSimulation(c *gin.Context, tx *transaction.Transaction, checkSignature bool) bool {
	start := time.Now()
	err := tg.getFacade().ValidateTransactionForSimulation(tx, checkSignature)
	logging.LogAPIActionDurationIfNeeded(start, "API call: ValidateTransactionForSimulation")
	if err != nil {
		respondTransactionError(c, tx != nil && tx.Authentication != nil, err, http.StatusBadRequest)
		return false
	}
	if c.Request.Context().Err() != nil {
		c.AbortWithStatus(http.StatusRequestTimeout)
		return false
	}
	return true
}

func (tg *transactionGroup) computeTransactionGasLimit(c *gin.Context) {
	ftx, err := decodeTransaction(c.Request.Body)
	if err != nil {
		shared.RespondWithValidationError(c, errors.ErrValidation, err)
		return
	}

	tx, _, err := tg.createTransaction(&ftx)
	if err != nil {
		respondTransactionError(c, ftx.Authentication != nil, err, http.StatusInternalServerError)
		return
	}
	if ftx.Authentication != nil && !tg.validateForSimulation(c, tx, true) {
		return
	}

	start := time.Now()
	cost, err := tg.getFacade().ComputeTransactionGasLimit(tx)
	logging.LogAPIActionDurationIfNeeded(start, "API call: ComputeTransactionGasLimit")
	if err != nil {
		respondTransactionError(c, ftx.Authentication != nil, err, http.StatusInternalServerError)
		return
	}

	c.JSON(
		http.StatusOK,
		shared.GenericAPIResponse{
			Data:  cost,
			Error: "",
			Code:  shared.ReturnCodeSuccess,
		},
	)
}

// getTransactionsPool returns the transactions details in the pool
func (tg *transactionGroup) getTransactionsPool(c *gin.Context) {
	// extract and validate query parameters
	sender, fields, lastNonce, nonceGaps, err := tg.extractQueryParameters(c)
	if err != nil {
		c.JSON(
			http.StatusBadRequest,
			shared.GenericAPIResponse{
				Data:  nil,
				Error: errors.ErrValidation.Error(),
				Code:  shared.ReturnCodeRequestError,
			},
		)
		return
	}

	err = validateQuery(sender, fields, lastNonce, nonceGaps)
	if err != nil {
		c.JSON(
			http.StatusBadRequest,
			shared.GenericAPIResponse{
				Data:  nil,
				Error: fmt.Sprintf("%s: %s", errors.ErrValidation.Error(), err.Error()),
				Code:  shared.ReturnCodeRequestError,
			},
		)
		return
	}

	// if no sender was provided, the fields for all transactions from pool should be returned in response
	if sender == "" {
		tg.getTxPool(fields, c)
		return
	}

	if lastNonce {
		tg.getLastPoolNonceForSender(sender, c)
		return
	}

	if nonceGaps {
		tg.getTransactionsPoolNonceGapsForSender(sender, c)
		return
	}

	tg.getTxPoolForSender(sender, fields, c)
}

func (tg *transactionGroup) extractQueryParameters(c *gin.Context) (string, string, bool, bool, error) {
	senderAddress := getQueryParameterSender(c)
	fields := getQueryParameterFields(c)
	lastNonce, err := getQueryParameterLastNonce(c)
	if err != nil {
		return "", "", false, false, err
	}

	nonceGaps, err := getQueryParameterNonceGaps(c)
	if err != nil {
		return "", "", false, false, err
	}

	return senderAddress, fields, lastNonce, nonceGaps, nil
}

// getTxPool returns the fields for all txs in pool
func (tg *transactionGroup) getTxPool(fields string, c *gin.Context) {
	response, err := tg.txPoolResponses.get(c.Request.Context(), strings.ToLower(fields), func() ([]byte, error) {
		start := time.Now()
		txPool, err := tg.getFacade().GetTransactionsPool(fields)
		logging.LogAPIActionDurationIfNeeded(start, "API call: GetTransactionsPool")
		if err != nil {
			return nil, err
		}

		return json.Marshal(shared.GenericAPIResponse{
			Data:  gin.H{"txPool": txPool},
			Error: "",
			Code:  shared.ReturnCodeSuccess,
		})
	})
	if stderrors.Is(err, errors.ErrTooManyRequests) {
		c.JSON(
			http.StatusTooManyRequests,
			shared.GenericAPIResponse{
				Data:  nil,
				Error: fmt.Sprintf("%s for endpoint %s", errors.ErrTooManyRequests.Error(), getTransactionsPoolFullEndpoint),
				Code:  shared.ReturnCodeSystemBusy,
			},
		)
		return
	}
	if err != nil {
		c.JSON(
			http.StatusInternalServerError,
			shared.GenericAPIResponse{
				Data:  nil,
				Error: err.Error(),
				Code:  shared.ReturnCodeInternalError,
			},
		)
		return
	}

	c.Data(http.StatusOK, jsonContentType, response)
}

func getTransactionsPoolThrottlerName(c *gin.Context) string {
	if getQueryParameterSender(c) == "" {
		return getTransactionsPoolFullEndpoint
	}

	return getTransactionsPoolEndpoint
}

// getTxPoolForSender returns the fields for all txs in pool for the sender
func (tg *transactionGroup) getTxPoolForSender(sender, fields string, c *gin.Context) {
	start := time.Now()
	txPool, err := tg.getFacade().GetTransactionsPoolForSender(sender, fields)
	logging.LogAPIActionDurationIfNeeded(start, "API call: GetTransactionsPoolForSender")
	if err != nil {
		c.JSON(
			http.StatusInternalServerError,
			shared.GenericAPIResponse{
				Data:  nil,
				Error: err.Error(),
				Code:  shared.ReturnCodeInternalError,
			},
		)
		return
	}

	c.JSON(
		http.StatusOK,
		shared.GenericAPIResponse{
			Data:  gin.H{"txPool": txPool},
			Error: "",
			Code:  shared.ReturnCodeSuccess,
		},
	)
}

// getLastPoolNonceForSender returns the last nonce in pool for sender
func (tg *transactionGroup) getLastPoolNonceForSender(sender string, c *gin.Context) {
	start := time.Now()
	nonce, err := tg.getFacade().GetLastPoolNonceForSender(sender)
	logging.LogAPIActionDurationIfNeeded(start, "API call: GetLastPoolNonceForSender")
	if err != nil {
		c.JSON(
			http.StatusInternalServerError,
			shared.GenericAPIResponse{
				Data:  nil,
				Error: err.Error(),
				Code:  shared.ReturnCodeInternalError,
			},
		)
		return
	}

	c.JSON(
		http.StatusOK,
		shared.GenericAPIResponse{
			Data:  gin.H{"nonce": nonce},
			Error: "",
			Code:  shared.ReturnCodeSuccess,
		},
	)
}

// getTransactionsPoolNonceGapsForSender returns the nonce gaps in pool for sender
func (tg *transactionGroup) getTransactionsPoolNonceGapsForSender(sender string, c *gin.Context) {
	start := time.Now()
	gaps, err := tg.getFacade().GetTransactionsPoolNonceGapsForSender(sender)
	logging.LogAPIActionDurationIfNeeded(start, "API call: GetTransactionsPoolNonceGapsForSender")
	if err != nil {
		c.JSON(
			http.StatusInternalServerError,
			shared.GenericAPIResponse{
				Data:  nil,
				Error: err.Error(),
				Code:  shared.ReturnCodeInternalError,
			},
		)
		return
	}

	c.JSON(
		http.StatusOK,
		shared.GenericAPIResponse{
			Data:  gin.H{"nonceGaps": gaps},
			Error: "",
			Code:  shared.ReturnCodeSuccess,
		},
	)
}

// simulateTransactionsSelection simulates a selection and returns the requested fields of each selected transaction
func (tg *transactionGroup) simulateTransactionsSelection(c *gin.Context) {
	start := time.Now()

	selectionSimulationFields := getQueryParameterFields(c)
	transactions, err := tg.getFacade().GetSelectedTransactions(selectionSimulationFields)
	logging.LogAPIActionDurationIfNeeded(start, "API call: GetSelectedTransactions")
	if err != nil {
		c.JSON(
			http.StatusInternalServerError,
			shared.GenericAPIResponse{
				Data:  nil,
				Error: err.Error(),
				Code:  shared.ReturnCodeInternalError,
			},
		)
		return
	}

	c.JSON(
		http.StatusOK,
		shared.GenericAPIResponse{
			Data:  gin.H{"transactions": transactions},
			Error: "",
			Code:  shared.ReturnCodeSuccess,
		},
	)
}

func (tg *transactionGroup) createTransaction(receivedTx *transaction.FrontendTransaction) (*transaction.Transaction, []byte, error) {
	authentication, err := decodeAuthenticationBytes(receivedTx.Authentication)
	if err != nil {
		return nil, nil, err
	}
	txArgs := &external.ArgsCreateTransaction{
		Authentication:      authentication,
		Nonce:               receivedTx.Nonce,
		Value:               receivedTx.Value,
		Receiver:            receivedTx.Receiver,
		ReceiverUsername:    receivedTx.ReceiverUsername,
		Sender:              receivedTx.Sender,
		SenderUsername:      receivedTx.SenderUsername,
		GasPrice:            receivedTx.GasPrice,
		GasLimit:            receivedTx.GasLimit,
		DataField:           receivedTx.Data,
		SignatureHex:        receivedTx.Signature,
		ChainID:             receivedTx.ChainID,
		Version:             receivedTx.Version,
		Options:             receivedTx.Options,
		Guardian:            receivedTx.GuardianAddr,
		GuardianSigHex:      receivedTx.GuardianSignature,
		Relayer:             receivedTx.RelayerAddr,
		RelayerSignatureHex: receivedTx.RelayerSignature,
	}
	start := time.Now()
	tx, txHash, err := tg.getFacade().CreateTransaction(txArgs)
	logging.LogAPIActionDurationIfNeeded(start, "API call: CreateTransaction")

	return tx, txHash, err
}

func validateQuery(sender, fields string, lastNonce, nonceGaps bool) error {
	if fields != "" && lastNonce {
		return errors.ErrFetchingLatestNonceCannotIncludeFields
	}

	if fields != "" && nonceGaps {
		return errors.ErrFetchingNonceGapsCannotIncludeFields
	}

	if sender == "" && lastNonce {
		return errors.ErrEmptySenderToGetLatestNonce
	}

	if sender == "" && nonceGaps {
		return errors.ErrEmptySenderToGetNonceGaps
	}

	if fields == "*" {
		return nil
	}

	if fields != "" {
		return validateFields(fields)
	}

	return nil
}

func validateFields(fields string) error {
	for _, c := range fields {
		if c == ',' {
			continue
		}

		isLowerLetter := c >= 'a' && c <= 'z'
		isUpperLetter := c >= 'A' && c <= 'Z'
		if !isLowerLetter && !isUpperLetter {
			return errors.ErrInvalidFields
		}
	}

	return nil
}

func getQueryParamWithResults(c *gin.Context) (bool, error) {
	withResultsStr := c.Request.URL.Query().Get(queryParamWithResults)
	if withResultsStr == "" {
		return false, nil
	}

	return strconv.ParseBool(withResultsStr)
}

func getQueryParameterCheckSignature(c *gin.Context) (bool, error) {
	bypassSignatureStr := c.Request.URL.Query().Get(queryParamCheckSignature)
	if bypassSignatureStr == "" {
		return true, nil
	}

	return strconv.ParseBool(bypassSignatureStr)
}

func getQueryParameterSender(c *gin.Context) string {
	senderAddress := c.Request.URL.Query().Get(queryParamSender)
	return senderAddress
}

func getQueryParameterFields(c *gin.Context) string {
	fieldsStr := c.Request.URL.Query().Get(queryParamFields)
	return fieldsStr
}

func getQueryParameterLastNonce(c *gin.Context) (bool, error) {
	lastNonceStr := c.Request.URL.Query().Get(queryParamLastNonce)
	if lastNonceStr == "" {
		return false, nil
	}

	return strconv.ParseBool(lastNonceStr)
}

func getQueryParameterNonceGaps(c *gin.Context) (bool, error) {
	nonceGapsStr := c.Request.URL.Query().Get(queryParamNonceGaps)
	if nonceGapsStr == "" {
		return false, nil
	}

	return strconv.ParseBool(nonceGapsStr)
}

func (tg *transactionGroup) getFacade() transactionFacadeHandler {
	tg.mutFacade.RLock()
	defer tg.mutFacade.RUnlock()

	return tg.facade
}

// UpdateFacade will update the facade
func (tg *transactionGroup) UpdateFacade(newFacade interface{}) error {
	if newFacade == nil {
		return errors.ErrNilFacadeHandler
	}
	castFacade, ok := newFacade.(transactionFacadeHandler)
	if !ok {
		return errors.ErrFacadeWrongTypeAssertion
	}

	tg.mutFacade.Lock()
	tg.facade = castFacade
	tg.mutFacade.Unlock()

	return nil
}

// IsInterfaceNil returns true if there is no value under the interface
func (tg *transactionGroup) IsInterfaceNil() bool {
	return tg == nil
}
