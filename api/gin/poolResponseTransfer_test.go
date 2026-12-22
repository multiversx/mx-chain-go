package gin

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	ginFramework "github.com/gin-gonic/gin"
	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/throttler"
	"github.com/multiversx/mx-chain-go/api/groups"
	"github.com/multiversx/mx-chain-go/api/mock"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/stretchr/testify/require"
)

func TestPoolResponseTransferReleasesSlotsBeforeDownload(t *testing.T) {
	for _, bySender := range []bool{false, true} {
		for _, logging := range []bool{false, true} {
			t.Run(fmt.Sprintf("sender=%t/logging=%t", bySender, logging), func(t *testing.T) {
				t.Parallel()
				poolThrottler, err := throttler.NewNumGoRoutinesThrottler(1)
				require.NoError(t, err)
				entered := make(chan struct{}, 1)
				largeTxs := []common.Transaction{{TxFields: map[string]interface{}{"data": strings.Repeat("a", largeResponseSize)}}}
				transactions := func(fields string) []common.Transaction {
					if fields == "nonce" {
						return nil
					}
					entered <- struct{}{}
					return largeTxs
				}
				facade := &mock.FacadeStub{
					GetTransactionsPoolCalled: func(fields string) (*common.TransactionsPoolAPIResponse, error) {
						return &common.TransactionsPoolAPIResponse{RegularTransactions: transactions(fields)}, nil
					},
					GetTransactionsPoolForSenderCalled: func(_ string, fields string) (*common.TransactionsPoolForSenderApiResponse, error) {
						return &common.TransactionsPoolForSenderApiResponse{Transactions: transactions(fields)}, nil
					},
					GetThrottlerForEndpointCalled: func(endpoint string) (core.Throttler, bool) {
						return poolThrottler, endpoint == "/transaction/pool" || endpoint == "/transaction/pool/full"
					},
				}
				group, err := groups.NewTransactionGroup(facade, groups.SendMultipleLimits{})
				require.NoError(t, err)
				args := createMockArgsNewWebServer()
				args.Facade = facade
				args.ApiConfig.Logging.LoggingEnabled = logging
				args.AntiFloodConfig.TransferLimits = config.TransferLimitsConfig{
					ResponseWriteMinTimeoutMilliseconds: 10000,
					ResponseWriteMinBytesPerSecond:      1 << 30,
				}
				server := &transferServer{}
				server.Server = newUnstartedBodyTimeoutServer(t, args, time.Second, func(engine *ginFramework.Engine) {
					group.RegisterRoutes(engine.Group("/transaction"), config.ApiRoutesConfig{
						APIPackages: map[string]config.APIPackageConfig{
							"transaction": {Routes: []config.RouteConfig{{Name: "/pool", Open: true}}},
						},
					})
				})
				server.Config.ConnState = func(conn net.Conn, state http.ConnState) {
					if state == http.StateClosed {
						server.closedConns.Store(conn.RemoteAddr().String(), time.Now())
					}
				}
				server.Start()
				conn := dialWithoutReading(t, server)
				path := "/transaction/pool?fields=data"
				if bySender {
					path += "&by-sender=erd1address"
				}
				_, err = io.WriteString(conn, "GET "+path+" HTTP/1.1\r\nHost: localhost\r\n\r\n")
				require.NoError(t, err)
				select {
				case <-entered:
				case <-time.After(5 * time.Second):
					t.Fatal("pool handler was not called")
				}
				require.Eventually(t, poolThrottler.CanProcess, 3*time.Second, 10*time.Millisecond)
				server.Client().Timeout = time.Second
				require.Eventually(t, func() bool {
					status, requestErr := readStatus(server.Client().Get(server.URL + strings.Replace(path, "fields=data", "fields=nonce", 1)))
					return requestErr == nil && status == http.StatusOK
				}, 3*time.Second, 10*time.Millisecond)
				_, closed := server.closedConns.Load(conn.LocalAddr().String())
				require.False(t, closed, "admission must recover before the unread download closes")
				require.Eventually(t, func() bool {
					_, closed := server.closedConns.Load(conn.LocalAddr().String())
					return closed
				}, 12*time.Second, 10*time.Millisecond, "the transfer deadline must close the unread connection")
			})
		}
	}
}
