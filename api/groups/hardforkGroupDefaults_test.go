package groups_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/multiversx/mx-chain-go/api/groups"
	"github.com/multiversx/mx-chain-go/api/mock"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/stretchr/testify/require"
)

const (
	shippedApiConfigPath  = "../../cmd/node/config/api.toml"
	shippedMainConfigPath = "../../cmd/node/config/config.toml"
)

func TestHardforkGroup_ShippedConfigDoesNotExposeTrigger(t *testing.T) {
	t.Parallel()

	apiConfig, err := common.LoadApiConfig(shippedApiConfigPath)
	require.NoError(t, err)

	triggerCalled := false
	hardforkGroup, err := groups.NewHardforkGroup(&mock.HardforkFacade{
		TriggerCalled: func(_ uint32, _ bool) error {
			triggerCalled = true
			return nil
		},
	})
	require.NoError(t, err)

	ws := startWebServer(hardforkGroup, "hardfork", *apiConfig)

	buffHr, _ := json.Marshal(&groups.HardforkRequest{Epoch: 1})
	req, _ := http.NewRequest("POST", "/hardfork/trigger", bytes.NewBuffer(buffHr))
	resp := httptest.NewRecorder()
	ws.ServeHTTP(resp, req)

	require.Equal(t, http.StatusNotFound, resp.Code)
	require.False(t, triggerCalled)
}

func TestHardforkGroup_ShippedConfigDisablesTrigger(t *testing.T) {
	t.Parallel()

	mainConfig, err := common.LoadMainConfig(shippedMainConfigPath)
	require.NoError(t, err)

	require.False(t, mainConfig.Hardfork.EnableTrigger)
	require.False(t, mainConfig.Hardfork.EnableTriggerFromP2P)
}
