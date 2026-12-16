package gin

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	ginFramework "github.com/gin-gonic/gin"
	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/throttler"
	"github.com/multiversx/mx-chain-go/api/middleware"
	"github.com/multiversx/mx-chain-go/api/mock"
	"github.com/multiversx/mx-chain-go/api/shared"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/stretchr/testify/require"
)

const largeResponseSize = 8 * 1024 * 1024

type transferServer struct {
	*httptest.Server
	largeServed  chan struct{}
	mediumServed atomic.Int64
	closedConns  sync.Map
}

func newTransferServer(t *testing.T, logging bool, limits config.TransferLimitsConfig) *transferServer {
	t.Helper()
	endpointThrottler, err := throttler.NewNumGoRoutinesThrottler(1)
	require.NoError(t, err)
	args := createMockArgsNewWebServer()
	args.ApiConfig.Logging.LoggingEnabled = logging
	args.AntiFloodConfig.TransferLimits = limits
	args.Facade = &mock.FacadeStub{GetThrottlerForEndpointCalled: func(string) (core.Throttler, bool) {
		return endpointThrottler, true
	}}
	getFacade := func() interface{} { return args.Facade }
	large := make([]byte, largeResponseSize)
	medium := make([]byte, 16*1024)
	server := &transferServer{largeServed: make(chan struct{}, 1)}
	server.Server = newUnstartedBodyTimeoutServer(t, args, time.Second, func(engine *ginFramework.Engine) {
		limited := middleware.CreateEndpointThrottlerFromFacade("transfer", getFacade)
		engine.GET("/large", limited, func(c *ginFramework.Context) {
			c.Data(http.StatusOK, "application/octet-stream", large)
			select {
			case server.largeServed <- struct{}{}:
			default:
			}
		})
		engine.GET("/medium", limited, func(c *ginFramework.Context) {
			c.Data(http.StatusOK, "application/octet-stream", medium)
			server.mediumServed.Add(1)
		})
		engine.GET("/small", limited, func(c *ginFramework.Context) { c.String(http.StatusOK, "small") })
	})
	server.Config.ConnState = func(conn net.Conn, state http.ConnState) {
		if state == http.StateClosed {
			server.closedConns.Store(conn.RemoteAddr().String(), time.Now())
		}
	}
	server.Start()
	return server
}

func dialWithoutReading(t *testing.T, server *transferServer) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("tcp", strings.TrimPrefix(server.URL, "http://"), time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, conn.(*net.TCPConn).SetReadBuffer(4096))
	return conn
}

func requestLargeWithoutReading(t *testing.T, server *transferServer) (net.Conn, time.Time) {
	t.Helper()
	conn := dialWithoutReading(t, server)
	_, err := io.WriteString(conn, "GET /large HTTP/1.1\r\nHost: localhost\r\n\r\n")
	require.NoError(t, err)
	select {
	case <-server.largeServed:
	case <-time.After(5 * time.Second):
		t.Fatal("large response was not produced")
	}
	return conn, time.Now()
}

func requireSmallAdmittedAgain(t *testing.T, server *transferServer) {
	t.Helper()
	require.Eventually(t, func() bool {
		response, err := server.Client().Get(server.URL + "/small")
		if err != nil {
			return false
		}
		_ = response.Body.Close()
		return response.StatusCode == http.StatusOK
	}, 3*time.Second, 10*time.Millisecond, "slots were not released while the response is sent")
}

// requireClosedByServer waits for the server to close the connection, which the client never reads, at its deadline.
func requireClosedByServer(t *testing.T, server *transferServer, conn net.Conn, deadline time.Time) {
	t.Helper()
	var closedAt time.Time
	require.Eventually(t, func() bool {
		closed, ok := server.closedConns.Load(conn.LocalAddr().String())
		if ok {
			closedAt = closed.(time.Time)
		}
		return ok
	}, time.Until(deadline.Add(2*time.Second)), 10*time.Millisecond, "the server did not close the connection")
	require.True(t, closedAt.After(deadline.Add(-500*time.Millisecond)), "closed at %v, deadline %v", closedAt, deadline)
}

func TestLargeResponseToNonReadingClientDoesNotHoldAdmission(t *testing.T) {
	for _, logging := range []bool{false, true} {
		t.Run(fmt.Sprint(logging), func(t *testing.T) {
			t.Parallel()
			server := newTransferServer(t, logging, config.TransferLimitsConfig{})
			_, _ = requestLargeWithoutReading(t, server)
			requireSmallAdmittedAgain(t, server)
			requireOKWhile(t, 300*time.Millisecond, getStatus(server.Server, "/small"))
		})
	}
}

func TestPipelinedResponsesToNonReadingClientDoNotHoldAdmission(t *testing.T) {
	t.Parallel()
	server := newTransferServer(t, false, config.TransferLimitsConfig{})
	conn := dialWithoutReading(t, server)
	_, err := io.WriteString(conn, strings.Repeat("GET /medium HTTP/1.1\r\nHost: localhost\r\n\r\n", 1024))
	require.NoError(t, err)
	served := int64(-1)
	require.Eventually(t, func() bool {
		previous := served
		served = server.mediumServed.Load()
		return served > 0 && served == previous
	}, 5*time.Second, 100*time.Millisecond, "pipelined responses did not block")
	require.Less(t, served, int64(1024))
	requireOKWhile(t, 300*time.Millisecond, getStatus(server.Server, "/small"))
}

func TestHeldResponseSendEndsAtWriteDeadline(t *testing.T) {
	t.Parallel()
	server := newTransferServer(t, false, config.TransferLimitsConfig{
		ResponseWriteMinTimeoutMilliseconds: 500,
		ResponseWriteMinBytesPerSecond:      1024 * 1024 * 1024,
	})
	conn, sendStart := requestLargeWithoutReading(t, server)
	requireClosedByServer(t, server, conn, sendStart.Add(time.Second))
}

func TestHeldResponsesBudgetRefusesThenRecovers(t *testing.T) {
	t.Parallel()
	server := newTransferServer(t, false, config.TransferLimitsConfig{
		HeldResponsesMaxBytes:               largeResponseSize,
		ResponseWriteMinTimeoutMilliseconds: 2000,
		ResponseWriteMinBytesPerSecond:      1024 * 1024 * 1024,
	})
	conn, sendStart := requestLargeWithoutReading(t, server)
	var refused, contentType string
	require.Eventually(t, func() bool {
		response, err := server.Client().Get(server.URL + "/large")
		if err != nil {
			return false
		}
		defer func() { _ = response.Body.Close() }()
		body, _ := io.ReadAll(response.Body)
		if response.StatusCode != http.StatusServiceUnavailable {
			return false
		}
		refused, contentType = string(body), response.Header.Get("Content-Type")
		return true
	}, 1500*time.Millisecond, 10*time.Millisecond)
	require.Equal(t, "application/json; charset=utf-8", contentType)
	require.Contains(t, refused, middleware.ErrHeldResponsesBudgetExhausted.Error())
	require.Contains(t, refused, string(shared.ReturnCodeSystemBusy))
	requireOKWhile(t, 50*time.Millisecond, getStatus(server.Server, "/small"))

	requireClosedByServer(t, server, conn, sendStart.Add(2*time.Second))
	response, err := server.Client().Get(server.URL + "/large")
	require.NoError(t, err)
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.Len(t, body, largeResponseSize)
}

func TestKeepAliveAfterHeldResponse(t *testing.T) {
	t.Parallel()
	server := newTransferServer(t, true, config.TransferLimitsConfig{})
	conn, err := net.DialTimeout("tcp", strings.TrimPrefix(server.URL, "http://"), time.Second)
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()
	require.NoError(t, conn.SetDeadline(time.Now().Add(5*time.Second)))
	reader := bufio.NewReader(conn)
	for _, path := range []string{"/large", "/small", "/large"} {
		_, err = fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: localhost\r\n\r\n", path)
		require.NoError(t, err)
		response, err := http.ReadResponse(reader, &http.Request{Method: http.MethodGet})
		require.NoError(t, err)
		received, err := io.Copy(io.Discard, response.Body)
		require.NoError(t, err)
		require.NoError(t, response.Body.Close())
		require.Equal(t, http.StatusOK, response.StatusCode, path)
		size := largeResponseSize
		if path == "/small" {
			size = len("small")
		}
		require.Equal(t, int64(size), received, path)
		require.False(t, response.Close, path)
	}
}
