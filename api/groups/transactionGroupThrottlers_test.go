package groups_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-go/api/groups"
	"github.com/multiversx/mx-chain-go/api/mock"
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
	transactionGroup, err := groups.NewTransactionGroup(facade)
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
	for endpoint := range requestedThrottlers {
		_, isConfigured := configuredThrottlers[endpoint]
		require.True(t, isConfigured, "throttler %s is not configured in the shipped config.toml", endpoint)
	}
}
