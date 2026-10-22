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

	ginFramework "github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/multiversx/mx-chain-core-go/marshal"
	"github.com/multiversx/mx-chain-go/api/logs"
	"github.com/multiversx/mx-chain-go/api/mock"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/stretchr/testify/require"
)

func newBodyTimeoutServer(t *testing.T, logging, antiflood bool, timeout time.Duration, handler ginFramework.HandlerFunc) *httptest.Server {
	t.Helper()
	args := createMockArgsNewWebServer()
	args.ApiConfig.Logging.LoggingEnabled = logging
	args.AntiFloodConfig.WebServerAntifloodEnabled = antiflood
	args.AntiFloodConfig.SameSourceRequests = 10000
	ws, err := NewGinWebServerHandler(args)
	require.NoError(t, err)
	processors, err := ws.createMiddlewareLimiters()
	require.NoError(t, err)
	if ws.cancelFunc != nil {
		t.Cleanup(ws.cancelFunc)
	}
	engine := ginFramework.New()
	for _, processor := range processors {
		engine.Use(processor.MiddlewareHandlerFunc())
	}
	engine.POST("/body", handler)
	engine.GET("/health", func(c *ginFramework.Context) { c.Status(http.StatusOK) })
	engine.GET("/log", logs.NewLogHandler(&marshal.GogoProtoMarshalizer{}, &mock.LoggerStub{}))
	server := httptest.NewUnstartedServer(engine)
	server.Config.ReadHeaderTimeout = readHeaderTimeout
	server.Config.ReadTimeout = timeout
	server.Config.IdleTimeout = readHeaderTimeout
	server.Start()
	t.Cleanup(server.Close)
	return server
}

func sendIncompleteBody(t *testing.T, server *httptest.Server, headers, body string) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("tcp", strings.TrimPrefix(server.URL, "http://"), time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, conn.SetDeadline(time.Now().Add(3*time.Second)))
	_, err = fmt.Fprintf(conn, "POST /body HTTP/1.1\r\nHost: localhost\r\n%s\r\n%s", headers, body)
	require.NoError(t, err)
	return conn
}

func TestSlowRequestBodiesReleaseAdmission(t *testing.T) {
	for _, logging := range []bool{false, true} {
		for _, framing := range []string{"length", "chunked", "expect", "diagnostics"} {
			if framing == "diagnostics" && !logging {
				continue
			}
			t.Run(fmt.Sprintf("logging=%t/%s", logging, framing), func(t *testing.T) {
				t.Parallel()
				entered := make(chan struct{})
				server := newBodyTimeoutServer(t, logging, true, 500*time.Millisecond, func(c *ginFramework.Context) {
					close(entered)
					if framing == "diagnostics" {
						c.Status(http.StatusBadRequest)
						return
					}
					_, err := io.ReadAll(c.Request.Body)
					if err != nil {
						c.Status(http.StatusRequestTimeout)
						return
					}
					c.Status(http.StatusOK)
				})
				headers, body := "Content-Length: 100\r\n", "{"
				if framing == "chunked" {
					headers, body = "Transfer-Encoding: chunked\r\n", "4\r\n{"
				}
				if framing == "expect" {
					headers, body = "Content-Length: 100\r\nExpect: 100-continue\r\n", ""
				}
				conn := sendIncompleteBody(t, server, headers, body)
				select {
				case <-entered:
				case <-time.After(time.Second):
					t.Fatal("handler was not entered")
				}
				response, err := server.Client().Get(server.URL + "/health")
				require.NoError(t, err)
				_ = response.Body.Close()
				require.Equal(t, http.StatusTooManyRequests, response.StatusCode)
				reader := bufio.NewReader(conn)
				for {
					response, err = http.ReadResponse(reader, &http.Request{Method: http.MethodPost})
					require.NoError(t, err)
					_, err = io.Copy(io.Discard, response.Body)
					_ = response.Body.Close()
					require.NoError(t, err)
					if response.StatusCode != http.StatusContinue {
						break
					}
				}
				require.NotEqual(t, http.StatusOK, response.StatusCode)
				_, err = reader.ReadByte()
				require.ErrorIs(t, err, io.EOF)
				require.Eventually(t, func() bool {
					response, err := server.Client().Get(server.URL + "/health")
					if err != nil {
						return false
					}
					_ = response.Body.Close()
					return response.StatusCode == http.StatusOK
				}, time.Second, 10*time.Millisecond)
			})
		}
	}
}

func TestRequestReadDeadlineCoversUnreadBodyCleanup(t *testing.T) {
	for _, antiflood := range []bool{false, true} {
		t.Run(fmt.Sprint(antiflood), func(t *testing.T) {
			t.Parallel()
			entered := make(chan struct{}, 2)
			server := newBodyTimeoutServer(t, false, antiflood, 500*time.Millisecond, func(c *ginFramework.Context) {
				entered <- struct{}{}
				c.Status(http.StatusBadRequest)
			})
			conn := sendIncompleteBody(t, server, "Content-Length: 1\r\n", "")
			select {
			case <-entered:
			case <-time.After(time.Second):
				t.Fatal("handler was not entered")
			}
			reader := bufio.NewReader(conn)
			response, err := http.ReadResponse(reader, &http.Request{Method: http.MethodPost})
			require.NoError(t, err)
			_, err = io.Copy(io.Discard, response.Body)
			_ = response.Body.Close()
			require.NoError(t, err)
			require.Equal(t, http.StatusBadRequest, response.StatusCode)
			_, err = reader.ReadByte()
			require.ErrorIs(t, err, io.EOF)
		})
	}
}

func TestRequestReadDeadlineResetsForKeepAlive(t *testing.T) {
	server := newBodyTimeoutServer(t, false, true, 200*time.Millisecond, func(c *ginFramework.Context) {
		_, err := io.Copy(io.Discard, c.Request.Body)
		if err != nil {
			c.Status(http.StatusRequestTimeout)
			return
		}
		c.Status(http.StatusOK)
	})
	conn, err := net.Dial("tcp", strings.TrimPrefix(server.URL, "http://"))
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.SetDeadline(time.Now().Add(3*time.Second)))
	reader := bufio.NewReader(conn)
	for i := 0; i < 2; i++ {
		if i > 0 {
			time.Sleep(300 * time.Millisecond)
		}
		_, err = io.WriteString(conn, "POST /body HTTP/1.1\r\nHost: localhost\r\nContent-Length: 2\r\n\r\n{}")
		require.NoError(t, err)
		response, err := http.ReadResponse(reader, &http.Request{Method: http.MethodPost})
		require.NoError(t, err)
		_, err = io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, response.StatusCode)
	}
}

func TestHTTPReadDeadlineDoesNotExpireLogViewer(t *testing.T) {
	server := newBodyTimeoutServer(t, true, true, 100*time.Millisecond, func(c *ginFramework.Context) { c.Status(http.StatusOK) })
	conn, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/log", nil)
	if response != nil {
		_ = response.Body.Close()
	}
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(common.DefaultLogProfileIdentifier)))
	pong := make(chan struct{}, 1)
	conn.SetPongHandler(func(string) error {
		select {
		case pong <- struct{}{}:
		default:
		}
		return nil
	})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()
	defer func() { _ = conn.Close(); <-finished }()
	time.Sleep(200 * time.Millisecond)
	require.NoError(t, conn.WriteControl(websocket.PingMessage, []byte("alive"), time.Now().Add(time.Second)))
	select {
	case <-pong:
	case <-finished:
		t.Fatal("HTTP deadline closed established viewer")
	case <-time.After(time.Second):
		t.Fatal("viewer did not answer ping")
	}
}

func TestRejectedRequestBodyStillExpires(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	server := newBodyTimeoutServer(t, true, true, 500*time.Millisecond, func(c *ginFramework.Context) {
		close(entered)
		<-release
		c.Status(http.StatusOK)
	})
	defer close(release)
	firstDone := make(chan struct{})
	go func() {
		defer close(firstDone)
		response, err := server.Client().Post(server.URL+"/body", "application/json", strings.NewReader("{}"))
		if err == nil {
			_ = response.Body.Close()
		}
	}()
	t.Cleanup(func() { <-firstDone })
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("first request did not acquire admission")
	}
	conn := sendIncompleteBody(t, server, "Content-Length: 1\r\n", "")
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, &http.Request{Method: http.MethodPost})
	require.NoError(t, err)
	_, err = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()
	require.NoError(t, err)
	require.Equal(t, http.StatusTooManyRequests, response.StatusCode)
	_, err = reader.ReadByte()
	require.ErrorIs(t, err, io.EOF)
}

func TestTrickledBodyDoesNotExtendReadDeadline(t *testing.T) {
	entered := make(chan struct{})
	readDone := make(chan error, 1)
	server := newBodyTimeoutServer(t, false, true, 500*time.Millisecond, func(c *ginFramework.Context) {
		close(entered)
		_, err := io.Copy(io.Discard, c.Request.Body)
		readDone <- err
		c.Status(http.StatusRequestTimeout)
	})
	conn := sendIncompleteBody(t, server, "Content-Length: 1000000\r\n", "")
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("handler did not acquire admission")
	}
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	limit := time.NewTimer(2 * time.Second)
	defer limit.Stop()
	for {
		select {
		case err := <-readDone:
			require.Error(t, err)
			var netErr net.Error
			require.ErrorAs(t, err, &netErr)
			require.True(t, netErr.Timeout())
			return
		case <-ticker.C:
			_, _ = conn.Write([]byte("x"))
		case <-limit.C:
			t.Fatal("trickled body extended the read deadline")
		}
	}
}
