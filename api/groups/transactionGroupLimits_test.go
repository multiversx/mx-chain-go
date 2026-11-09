package groups_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-core-go/data/smartContractResult"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	apiErrors "github.com/multiversx/mx-chain-go/api/errors"
	"github.com/multiversx/mx-chain-go/api/groups"
	"github.com/multiversx/mx-chain-go/api/mock"
	"github.com/multiversx/mx-chain-go/api/shared"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/stretchr/testify/require"
)

func TestTransactionGroup_sendMultipleTransactionsShouldRejectTooManyTxs(t *testing.T) {
	t.Parallel()

	sendCalled := false
	facade := &mock.FacadeStub{
		SendBulkTransactionsHandler: func(txs []*transaction.Transaction) (uint64, error) {
			sendCalled = true
			return uint64(len(txs)), nil
		},
	}
	transactionGroup, err := groups.NewTransactionGroup(facade)
	require.NoError(t, err)
	ws := startWebServer(transactionGroup, "transaction", getTransactionRoutesConfig())

	txs := make([]transaction.FrontendTransaction, 1001)
	body, _ := json.Marshal(txs)
	req, _ := http.NewRequest(http.MethodPost, "/transaction/send-multiple", bytes.NewBuffer(body))
	resp := httptest.NewRecorder()
	ws.ServeHTTP(resp, req)

	response := shared.GenericAPIResponse{}
	loadResponse(resp.Body, &response)
	require.Equal(t, http.StatusBadRequest, resp.Code)
	require.Contains(t, response.Error, apiErrors.ErrTooManyTransactions.Error())
	require.False(t, sendCalled)
}

func TestTransactionGroup_simulateSCRShouldRejectLongNumericFields(t *testing.T) {
	t.Parallel()

	simulateCalled := false
	facade := &mock.FacadeStub{
		SimulateSCRExecutionCostCalled: func(scr *smartContractResult.SmartContractResult) (*transaction.CostResponse, error) {
			simulateCalled = true
			return &transaction.CostResponse{GasUnits: 10}, nil
		},
	}
	transactionGroup, err := groups.NewTransactionGroup(facade)
	require.NoError(t, err)
	apiConfig, err := common.LoadApiConfig("../../cmd/node/config/api.toml")
	require.NoError(t, err)
	ws := startWebServer(transactionGroup, "transaction", *apiConfig)

	post := func(body string) (int, shared.GenericAPIResponse) {
		req, _ := http.NewRequest(http.MethodPost, "/transaction/cost-scr", bytes.NewBufferString(body))
		resp := httptest.NewRecorder()
		ws.ServeHTTP(resp, req)
		response := shared.GenericAPIResponse{}
		loadResponse(resp.Body, &response)
		return resp.Code, response
	}

	hugeNumber := strings.Repeat("9", 2*1024*1024)
	for _, field := range []string{"value", "relayedValue", "VALUE"} {
		start := time.Now()
		code, response := post(`{"nonce":1,"` + field + `":` + hugeNumber + `}`)
		require.Less(t, time.Since(start), 5*time.Second)
		require.Equal(t, http.StatusBadRequest, code, field)
		require.Contains(t, response.Error, apiErrors.ErrValueTooLong.Error())
	}
	require.False(t, simulateCalled)

	code, response := post(`{"nonce":1,"value":1000000000000000000,"relayedValue":0,"data":"dGVzdA=="}`)
	require.Equal(t, http.StatusOK, code, response.Error)
	require.True(t, simulateCalled)
}
