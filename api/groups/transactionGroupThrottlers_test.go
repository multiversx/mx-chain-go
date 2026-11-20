package groups_test

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/throttler"
	"github.com/multiversx/mx-chain-go/api/groups"
	"github.com/multiversx/mx-chain-go/api/mock"
	"github.com/multiversx/mx-chain-go/api/shared"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/stretchr/testify/require"
)

func TestTransactionGroup_ThrottledRoutesAreConfiguredInShippedConfig(t *testing.T) {
	t.Parallel()

	mainConfig, err := common.LoadMainConfig("../../cmd/node/config/config.toml")
	require.NoError(t, err)
	configuredThrottlers := make(map[string]struct{})
	for _, throttlerConfig := range mainConfig.WebServerAntiflood.EndpointsThrottlers {
		configuredThrottlers[throttlerConfig.Endpoint] = struct{}{}
	}

	mut := sync.Mutex{}
	requestedThrottlers := make(map[string]struct{})
	facade := &mock.FacadeStub{
		GetThrottlerForEndpointCalled: func(endpoint string) (core.Throttler, bool) {
			mut.Lock()
			requestedThrottlers[endpoint] = struct{}{}
			mut.Unlock()

			return &mock.ThrottlerStub{CanProcessCalled: func() bool { return false }}, true
		},
	}
	transactionGroup, err := groups.NewTransactionGroup(facade, groups.SendMultipleLimits{})
	require.NoError(t, err)
	apiConfig, err := common.LoadApiConfig("../../cmd/node/config/api.toml")
	require.NoError(t, err)
	ws := startWebServer(transactionGroup, "transaction", *apiConfig)

	throttledRoutes := []struct {
		method string
		url    string
	}{
		{http.MethodPost, "/transaction/send"},
		{http.MethodPost, "/transaction/simulate"},
		{http.MethodPost, "/transaction/send-multiple"},
		{http.MethodPost, "/transaction/cost"},
		{http.MethodPost, "/transaction/cost-scr"},
		{http.MethodGet, "/transaction/pool"},
		{http.MethodGet, "/transaction/pool?by-sender=erd1address"},
		{http.MethodGet, "/transaction/pool/simulate-selection"},
		{http.MethodGet, "/transaction/pool/erd1address/virtual-nonce"},
		{http.MethodGet, "/transaction/aabbcc"},
		{http.MethodGet, "/transaction/scrs-by-tx-hash/aabbcc"},
	}
	for _, route := range throttledRoutes {
		req, _ := http.NewRequest(route.method, route.url, bytes.NewBuffer([]byte("{}")))
		resp := httptest.NewRecorder()
		ws.ServeHTTP(resp, req)
		require.Equal(t, http.StatusTooManyRequests, resp.Code, route.url)
	}

	require.Len(t, requestedThrottlers, len(throttledRoutes))
	require.Contains(t, requestedThrottlers, "/transaction/pool/full")
	require.Contains(t, requestedThrottlers, "/transaction/pool")
	for endpoint := range requestedThrottlers {
		_, isConfigured := configuredThrottlers[endpoint]
		require.True(t, isConfigured, "throttler %s is not configured in the shipped config.toml", endpoint)
	}
}

func TestTransactionGroup_ShippedConfigLimitsThePoolAndCostEndpoints(t *testing.T) {
	t.Parallel()

	mainConfig, err := common.LoadMainConfig("../../cmd/node/config/config.toml")
	require.NoError(t, err)
	require.Equal(t, uint32(10000), mainConfig.WebServerAntiflood.MaxNumTxsInPoolResponse)
	require.Equal(t, uint64(20971520), mainConfig.WebServerAntiflood.MaxBytesInPoolResponse)

	expectedNumGoRoutines := map[string]int32{
		"/transaction/cost":      10,
		"/transaction/cost-scr":  10,
		"/transaction/pool":      10,
		"/transaction/pool/full": 5,
	}
	numGoRoutines := make(map[string]int32)
	for _, throttlerConfig := range mainConfig.WebServerAntiflood.EndpointsThrottlers {
		_, isChecked := expectedNumGoRoutines[throttlerConfig.Endpoint]
		if isChecked {
			numGoRoutines[throttlerConfig.Endpoint] = throttlerConfig.MaxNumGoRoutines
		}
	}
	require.Equal(t, expectedNumGoRoutines, numGoRoutines)
}

func TestTransactionGroup_FullPoolResponseIsWhatGinWouldRender(t *testing.T) {
	t.Parallel()

	txPool := &common.TransactionsPoolAPIResponse{
		RegularTransactions: []common.Transaction{
			{TxFields: map[string]interface{}{"hash": "aa", "data": "<script>&"}},
		},
		NumRegularTransactions: 7,
	}
	facade := &mock.FacadeStub{
		GetTransactionsPoolCalled: func(fields string) (*common.TransactionsPoolAPIResponse, error) {
			return txPool, nil
		},
	}
	transactionGroup, err := groups.NewTransactionGroup(facade, groups.SendMultipleLimits{})
	require.NoError(t, err)
	ws := startWebServer(transactionGroup, "transaction", getTransactionRoutesConfig())

	req, _ := http.NewRequest(http.MethodGet, "/transaction/pool?fields=hash,data", nil)
	resp := httptest.NewRecorder()
	ws.ServeHTTP(resp, req)

	expected := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(expected)
	c.JSON(http.StatusOK, shared.GenericAPIResponse{
		Data:  gin.H{"txPool": txPool},
		Error: "",
		Code:  shared.ReturnCodeSuccess,
	})
	require.Equal(t, http.StatusOK, resp.Code)
	require.Equal(t, expected.Header().Get("Content-Type"), resp.Header().Get("Content-Type"))
	require.Equal(t, expected.Body.String(), resp.Body.String())
}

func TestTransactionGroup_FullPoolClientThatIsGoneGets429WhileAComputationRuns(t *testing.T) {
	t.Parallel()

	started := make(chan struct{}, 10)
	release := make(chan struct{})
	facade := &mock.FacadeStub{
		GetTransactionsPoolCalled: func(fields string) (*common.TransactionsPoolAPIResponse, error) {
			started <- struct{}{}
			<-release
			return &common.TransactionsPoolAPIResponse{NumRegularTransactions: 3}, nil
		},
	}
	transactionGroup, err := groups.NewTransactionGroup(facade, groups.SendMultipleLimits{})
	require.NoError(t, err)
	ws := startWebServer(transactionGroup, "transaction", getTransactionRoutesConfig())
	serveAsync := func(ctx context.Context, url string) chan *httptest.ResponseRecorder {
		chResponse := make(chan *httptest.ResponseRecorder, 1)
		go func() {
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
			resp := httptest.NewRecorder()
			ws.ServeHTTP(resp, req)
			chResponse <- resp
		}()
		return chResponse
	}

	first := serveAsync(context.Background(), "/transaction/pool?fields=sender")
	groups.AwaitValue(t, started)
	waiters := make([]chan *httptest.ResponseRecorder, 0, 4)
	for i := 0; i < 4; i++ {
		waiters = append(waiters, serveAsync(context.Background(), "/transaction/pool?fields=SENDER"))
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	gone := groups.AwaitValue(t, serveAsync(ctx, "/transaction/pool?fields=sender"))
	require.Equal(t, http.StatusTooManyRequests, gone.Code)
	require.Contains(t, gone.Body.String(), "too many requests for endpoint /transaction/pool/full")

	close(release)
	firstResponse := groups.AwaitValue(t, first)
	require.Equal(t, http.StatusOK, firstResponse.Code)
	for _, waiter := range waiters {
		resp := groups.AwaitValue(t, waiter)
		require.Equal(t, http.StatusOK, resp.Code)
		require.Equal(t, firstResponse.Body.String(), resp.Body.String())
	}
}

func TestTransactionGroup_APoolClientThatDoesNotReadReleasesItsSlot(t *testing.T) {
	t.Parallel()

	t.Run("full pool", func(t *testing.T) {
		t.Parallel()
		testPoolClientThatDoesNotReadReleasesItsSlot(t, "/transaction/pool", "/transaction/pool/full")
	})
	t.Run("pool for sender", func(t *testing.T) {
		t.Parallel()
		testPoolClientThatDoesNotReadReleasesItsSlot(t, "/transaction/pool?by-sender=erd1address", "/transaction/pool")
	})
}

func testPoolClientThatDoesNotReadReleasesItsSlot(t *testing.T, url string, throttlerName string) {
	largeTxs := []common.Transaction{{TxFields: map[string]interface{}{"data": strings.Repeat("a", 16<<20)}}}
	poolThrottler, err := throttler.NewNumGoRoutinesThrottler(1)
	require.NoError(t, err)
	facade := &mock.FacadeStub{
		GetTransactionsPoolCalled: func(fields string) (*common.TransactionsPoolAPIResponse, error) {
			return &common.TransactionsPoolAPIResponse{RegularTransactions: largeTxs}, nil
		},
		GetTransactionsPoolForSenderCalled: func(sender, fields string) (*common.TransactionsPoolForSenderApiResponse, error) {
			return &common.TransactionsPoolForSenderApiResponse{Transactions: largeTxs}, nil
		},
		GetThrottlerForEndpointCalled: func(endpoint string) (core.Throttler, bool) {
			return poolThrottler, endpoint == throttlerName
		},
	}
	transactionGroup, err := groups.NewTransactionGroup(facade, groups.SendMultipleLimits{})
	require.NoError(t, err)
	transactionGroup.SetTxPoolResponseWriteTimeout(200 * time.Millisecond)
	server := httptest.NewServer(startWebServer(transactionGroup, "transaction", getTransactionRoutesConfig()))
	defer server.Close()

	conn, err := net.Dial("tcp", server.Listener.Addr().String())
	require.NoError(t, err)
	defer func() {
		_ = conn.Close()
	}()
	_, err = conn.Write([]byte("GET " + url + " HTTP/1.1\r\nHost: node\r\n\r\n"))
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		return !poolThrottler.CanProcess()
	}, 20*time.Second, 10*time.Millisecond, "the unread request must hold the slot")

	require.Eventually(t, func() bool {
		resp, errGet := http.Get(server.URL + url)
		if errGet != nil {
			return false
		}
		defer func() {
			_ = resp.Body.Close()
		}()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode == http.StatusOK
	}, 20*time.Second, 50*time.Millisecond, "the slot must be released once the write deadline passes")
}
