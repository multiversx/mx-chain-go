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
	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/throttler"
	"github.com/multiversx/mx-chain-core-go/marshal"
	"github.com/multiversx/mx-chain-go/api/logs"
	"github.com/multiversx/mx-chain-go/api/middleware"
	"github.com/multiversx/mx-chain-go/api/mock"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/stretchr/testify/require"
)

const (
	chunkedFraming     = "chunked"
	diagnosticsFraming = "diagnostics"
)

func newBodyTimeoutServer(t *testing.T, logging, antiflood bool, timeout time.Duration, handler ginFramework.HandlerFunc) *httptest.Server {
	t.Helper()
	args := createMockArgsNewWebServer()
	args.ApiConfig.Logging.LoggingEnabled = logging
	args.AntiFloodConfig.WebServerAntifloodEnabled = antiflood
	return newBodyTimeoutServerWithArgs(t, args, timeout, func(engine *ginFramework.Engine) {
		engine.POST("/body", handler)
	})
}

func newBodyTimeoutServerWithArgs(t *testing.T, args ArgsNewWebServer, timeout time.Duration, registerRoutes func(engine *ginFramework.Engine)) *httptest.Server {
	t.Helper()
	server := newUnstartedBodyTimeoutServer(t, args, timeout, registerRoutes)
	server.Start()
	return server
}

func newUnstartedBodyTimeoutServer(t *testing.T, args ArgsNewWebServer, timeout time.Duration, registerRoutes func(engine *ginFramework.Engine)) *httptest.Server {
	t.Helper()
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
	registerRoutes(engine)
	engine.GET("/health", func(c *ginFramework.Context) { c.Status(http.StatusOK) })
	engine.GET("/log", logs.NewLogHandler(&marshal.GogoProtoMarshalizer{}, &mock.LoggerStub{}))
	server := httptest.NewUnstartedServer(engine)
	server.Config.ReadHeaderTimeout = readHeaderTimeout
	server.Config.ReadTimeout = timeout
	server.Config.IdleTimeout = readHeaderTimeout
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

func requireOKWhile(t *testing.T, duration time.Duration, send func() (int, error)) {
	t.Helper()
	for end := time.Now().Add(duration); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		status, err := send()
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, status)
	}
}

func readStatus(response *http.Response, err error) (int, error) {
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, response.Body)
	return response.StatusCode, response.Body.Close()
}

func getStatus(server *httptest.Server, path string) func() (int, error) {
	return func() (int, error) {
		return readStatus(server.Client().Get(server.URL + path))
	}
}

func readFinalStatus(t *testing.T, reader *bufio.Reader, method string) int {
	t.Helper()
	for {
		response, err := http.ReadResponse(reader, &http.Request{Method: method})
		require.NoError(t, err)
		_, err = io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
		require.NoError(t, err)
		if response.StatusCode != http.StatusContinue {
			return response.StatusCode
		}
	}
}

func TestStalledRequestBodiesDoNotHoldAdmission(t *testing.T) {
	for _, logging := range []bool{false, true} {
		for _, framing := range []string{"length", chunkedFraming, "expect", diagnosticsFraming} {
			if framing == diagnosticsFraming && !logging {
				continue
			}
			t.Run(fmt.Sprintf("logging=%t/%s", logging, framing), func(t *testing.T) {
				t.Parallel()
				entered := make(chan struct{}, 3)
				server := newBodyTimeoutServer(t, logging, true, 500*time.Millisecond, func(c *ginFramework.Context) {
					entered <- struct{}{}
					if framing == diagnosticsFraming {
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
				if framing == chunkedFraming {
					headers, body = "Transfer-Encoding: chunked\r\n", "4\r\n{"
				}
				if framing == "expect" {
					headers, body = "Content-Length: 100\r\nExpect: 100-continue\r\n", ""
				}
				conns := make([]net.Conn, 0, cap(entered))
				for len(conns) < cap(conns) {
					conns = append(conns, sendIncompleteBody(t, server, headers, body))
				}
				requireOKWhile(t, 300*time.Millisecond, getStatus(server, "/health"))
				require.Empty(t, entered, "handler entered before the body phase ended")
				for _, conn := range conns {
					reader := bufio.NewReader(conn)
					require.NotEqual(t, http.StatusOK, readFinalStatus(t, reader, http.MethodPost))
					_, err := reader.ReadByte()
					require.ErrorIs(t, err, io.EOF)
				}
				require.NotEmpty(t, entered)
				requireOKWhile(t, 50*time.Millisecond, getStatus(server, "/health"))
			})
		}
	}
}

func TestStalledRequestBodiesDoNotHoldEndpointThrottler(t *testing.T) {
	t.Parallel()
	endpointThrottler, err := throttler.NewNumGoRoutinesThrottler(1)
	require.NoError(t, err)
	args := createMockArgsNewWebServer()
	args.ApiConfig.Logging.LoggingEnabled = false
	args.AntiFloodConfig.WebServerAntifloodEnabled = false
	args.Facade = &mock.FacadeStub{GetThrottlerForEndpointCalled: func(string) (core.Throttler, bool) {
		return endpointThrottler, true
	}}
	getFacade := func() interface{} { return args.Facade }
	server := newBodyTimeoutServerWithArgs(t, args, 500*time.Millisecond, func(engine *ginFramework.Engine) {
		engine.POST("/body", middleware.CreateEndpointThrottlerFromFacade("/body", getFacade), func(c *ginFramework.Context) {
			_, err := io.ReadAll(c.Request.Body)
			if err != nil {
				c.Status(http.StatusRequestTimeout)
				return
			}
			c.Status(http.StatusOK)
		})
	})
	// Wait for both body reads before testing the single endpoint slot.
	startUpload := func() (net.Conn, *bufio.Reader) {
		conn := sendIncompleteBody(t, server, "Content-Length: 2\r\nExpect: 100-continue\r\n", "")
		reader := bufio.NewReader(conn)
		response, err := http.ReadResponse(reader, &http.Request{Method: http.MethodPost})
		require.NoError(t, err)
		_ = response.Body.Close()
		require.Equal(t, http.StatusContinue, response.StatusCode)
		return conn, reader
	}
	first, firstReader := startUpload()
	_, secondReader := startUpload()

	status, err := readStatus(server.Client().Post(server.URL+"/body", "application/json", strings.NewReader("{}")))
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status)
	_, err = io.WriteString(first, "{}")
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, readFinalStatus(t, firstReader, http.MethodPost))
	require.Equal(t, http.StatusRequestTimeout, readFinalStatus(t, secondReader, http.MethodPost))
	require.True(t, endpointThrottler.CanProcess())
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
	defer func() { _ = conn.Close() }()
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
	defer func() { _ = conn.Close() }()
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
	readDone := make(chan error, 1)
	server := newBodyTimeoutServer(t, false, true, 500*time.Millisecond, func(c *ginFramework.Context) {
		_, err := io.Copy(io.Discard, c.Request.Body)
		readDone <- err
		c.Status(http.StatusRequestTimeout)
	})
	conn := sendIncompleteBody(t, server, "Content-Length: 1000000\r\n", "")
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	limit := time.NewTimer(2 * time.Second)
	defer limit.Stop()
	sent := 0
	for {
		select {
		case err := <-readDone:
			var netErr net.Error
			require.ErrorAs(t, err, &netErr)
			require.True(t, netErr.Timeout())
			require.GreaterOrEqual(t, sent, 5)
			return
		case <-ticker.C:
			if _, err := conn.Write([]byte("x")); err == nil {
				sent++
			}
		case <-limit.C:
			t.Fatal("trickled body extended the read deadline")
		}
	}
}
