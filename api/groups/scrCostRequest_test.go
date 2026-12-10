package groups_test

import (
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/multiversx/mx-chain-core-go/data/smartContractResult"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-go/api/groups"
	"github.com/multiversx/mx-chain-go/api/mock"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/stretchr/testify/require"
)

// postSCRCost posts the body to /transaction/cost-scr and returns the response together with the smart contract
// result handed to the facade, or nil when the facade was not called
func postSCRCost(t *testing.T, body string) (*httptest.ResponseRecorder, *smartContractResult.SmartContractResult) {
	var received *smartContractResult.SmartContractResult
	facade := &mock.FacadeStub{
		SimulateSCRExecutionCostCalled: func(scr *smartContractResult.SmartContractResult) (*transaction.CostResponse, error) {
			received = scr
			return &transaction.CostResponse{}, nil
		},
	}

	transactionGroup, err := groups.NewTransactionGroup(facade, groups.SendMultipleLimits{})
	require.NoError(t, err)

	routesConfig := getTransactionRoutesConfig()
	transactionPackage := routesConfig.APIPackages["transaction"]
	transactionPackage.Routes = append(transactionPackage.Routes, config.RouteConfig{Name: "/cost-scr", Open: true})
	routesConfig.APIPackages["transaction"] = transactionPackage

	ws := startWebServer(transactionGroup, "transaction", routesConfig)
	req, _ := http.NewRequest(http.MethodPost, "/transaction/cost-scr", strings.NewReader(body))
	resp := httptest.NewRecorder()
	ws.ServeHTTP(resp, req)

	return resp, received
}

func TestTransactionGroup_simulateSCR_NumericFields(t *testing.T) {
	t.Parallel()

	t.Run("valid numeric values are passed to the facade as big integers", func(t *testing.T) {
		t.Parallel()

		resp, received := postSCRCost(t, `{"nonce":1,"value":12345678901234567890,"relayedValue":42,"sender":"","receiver":""}`)

		require.Equal(t, http.StatusOK, resp.Code)
		require.NotNil(t, received)
		require.Equal(t, uint64(1), received.Nonce)
		require.Equal(t, 0, received.Value.Cmp(mustBigInt(t, "12345678901234567890")))
		require.Equal(t, 0, received.RelayedValue.Cmp(big.NewInt(42)))
	})

	t.Run("absent numeric fields are passed as nil", func(t *testing.T) {
		t.Parallel()

		resp, received := postSCRCost(t, `{"nonce":1}`)

		require.Equal(t, http.StatusOK, resp.Code)
		require.NotNil(t, received)
		require.Nil(t, received.Value)
		require.Nil(t, received.RelayedValue)
	})

	t.Run("value longer than the maximum number of digits is rejected before conversion", func(t *testing.T) {
		t.Parallel()

		resp, received := postSCRCost(t, `{"value":`+strings.Repeat("9", 100)+`}`)

		require.Equal(t, http.StatusBadRequest, resp.Code)
		require.Nil(t, received)
	})

	t.Run("very large value literal is rejected quickly", func(t *testing.T) {
		t.Parallel()

		resp, received := postSCRCost(t, `{"relayedValue":`+strings.Repeat("9", 2_000_000)+`}`)

		require.Equal(t, http.StatusBadRequest, resp.Code)
		require.Nil(t, received)
	})

	t.Run("non-integer value is rejected", func(t *testing.T) {
		t.Parallel()

		resp, received := postSCRCost(t, `{"value":1.5}`)

		require.Equal(t, http.StatusBadRequest, resp.Code)
		require.Nil(t, received)
	})
}

func mustBigInt(t *testing.T, s string) *big.Int {
	value, ok := new(big.Int).SetString(s, 10)
	require.True(t, ok)

	return value
}
