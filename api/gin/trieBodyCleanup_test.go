package gin

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	framework "github.com/gin-gonic/gin"
	"github.com/multiversx/mx-chain-go/api/groups"
	"github.com/multiversx/mx-chain-go/api/mock"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/stretchr/testify/require"
)

const iterateKeysPath = "/address/iterate-keys"

func newTrieBodyCleanupServer(t *testing.T, logging bool, readTimeout time.Duration) *httptest.Server {
	t.Helper()
	args := createMockArgsNewWebServer()
	args.ApiConfig.Logging.LoggingEnabled = logging
	args.AntiFloodConfig.SameSourceRequests = 10000
	args.TrieOperations.HTTPTimeoutMilliseconds = 100
	args.TrieOperations.MaxRequestBodyBytes = 16
	ws, err := NewGinWebServerHandler(args)
	require.NoError(t, err)
	processors, err := ws.createMiddlewareLimiters()
	require.NoError(t, err)
	t.Cleanup(ws.cancelFunc)
	engine := framework.New()
	for _, processor := range processors {
		engine.Use(processor.MiddlewareHandlerFunc())
	}
	group, err := groups.NewAddressGroup(&mock.FacadeStub{})
	require.NoError(t, err)
	group.RegisterRoutes(engine.Group("/address"), config.ApiRoutesConfig{APIPackages: map[string]config.APIPackageConfig{
		"address": {Routes: []config.RouteConfig{{Name: "/iterate-keys", Open: true}}},
	}})
	engine.GET("/health", func(c *framework.Context) {
		time.Sleep(200 * time.Millisecond)
		c.String(http.StatusOK, "healthy")
	})
	server := httptest.NewUnstartedServer(engine)
	server.Config.ReadTimeout = readTimeout
	server.Config.IdleTimeout = 5 * time.Second
	server.Start()
	t.Cleanup(server.Close)
	return server
}

func TestTrieIncompleteBodyCleanupExpires(t *testing.T) {
	for _, logging := range []bool{false, true} {
		for _, readTimeout := range []time.Duration{0, time.Second} {
			for _, framing := range []string{chunkedFraming, "oversized-length"} {
				t.Run(fmt.Sprintf("logging=%t/readTimeout=%s/%s", logging, readTimeout, framing), func(t *testing.T) {
					server := newTrieBodyCleanupServer(t, logging, readTimeout)
					conn, err := net.DialTimeout("tcp", strings.TrimPrefix(server.URL, "http://"), time.Second)
					require.NoError(t, err)
					defer func() { _ = conn.Close() }()
					require.NoError(t, conn.SetDeadline(time.Now().Add(2*time.Second)))
					headers, body := "Transfer-Encoding: chunked", "2\r\n{}\r\n"
					if framing == "oversized-length" {
						headers, body = "Content-Length: 17", ""
					}
					_, err = fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n%s\r\n\r\n%s", iterateKeysPath, headers, body)
					require.NoError(t, err)
					response, err := io.ReadAll(conn)
					require.NoError(t, err, "server must close without waiting for the client to finish the body")
					require.NotContains(t, string(response), "200 OK")
					health, err := server.Client().Get(server.URL + "/health")
					require.NoError(t, err)
					defer func() { _ = health.Body.Close() }()
					require.Equal(t, http.StatusOK, health.StatusCode)
				})
			}
		}
	}
}

func TestTrieDeadlineDoesNotLeakIntoKeepAliveRequests(t *testing.T) {
	for _, logging := range []bool{false, true} {
		t.Run(fmt.Sprint(logging), func(t *testing.T) {
			server := newTrieBodyCleanupServer(t, logging, time.Second)
			conn, err := net.DialTimeout("tcp", strings.TrimPrefix(server.URL, "http://"), time.Second)
			require.NoError(t, err)
			defer func() { _ = conn.Close() }()
			require.NoError(t, conn.SetDeadline(time.Now().Add(5*time.Second)))
			reader := bufio.NewReader(conn)
			for _, path := range []string{iterateKeysPath, "/health", iterateKeysPath} {
				method, body, status := http.MethodPost, "{}", http.StatusBadRequest
				if path == "/health" {
					method, body, status = http.MethodGet, "", http.StatusOK
				}
				_, err = fmt.Fprintf(conn, "%s %s HTTP/1.1\r\nHost: localhost\r\nContent-Length: %d\r\n\r\n%s", method, path, len(body), body)
				require.NoError(t, err)
				response, err := http.ReadResponse(reader, &http.Request{Method: method})
				require.NoError(t, err)
				_, err = io.Copy(io.Discard, response.Body)
				require.NoError(t, err)
				require.NoError(t, response.Body.Close())
				require.Equal(t, status, response.StatusCode)
				require.False(t, response.Close)
				time.Sleep(200 * time.Millisecond)
			}
		})
	}
}
