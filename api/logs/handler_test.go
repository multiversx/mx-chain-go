package logs

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/multiversx/mx-chain-core-go/marshal"
	"github.com/multiversx/mx-chain-go/api/middleware"
	"github.com/multiversx/mx-chain-go/api/mock"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/stretchr/testify/require"
)

func dialLog(t *testing.T, server *httptest.Server) *websocket.Conn {
	t.Helper()
	conn, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/log", nil)
	if response != nil && response.Body != nil {
		_ = response.Body.Close()
	}
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func TestLogSessionsHaveIndependentAdmission(t *testing.T) {
	engine := gin.New()
	source, err := middleware.NewSourceThrottler(10000)
	require.NoError(t, err)
	global, err := middleware.NewGlobalThrottler(1)
	require.NoError(t, err)
	engine.Use(source.MiddlewareHandlerFunc(), global.MiddlewareHandlerFunc())
	engine.GET("/log", NewLogHandler(&marshal.GogoProtoMarshalizer{}, &mock.LoggerStub{}))
	engine.GET("/health", func(c *gin.Context) { c.Status(http.StatusOK) })
	server := httptest.NewServer(engine)
	defer server.Close()
	conns := make([]*websocket.Conn, 0, maxConcurrentLogSessions)
	defer func() {
		for _, conn := range conns {
			_ = conn.Close()
		}
	}()
	for i := 0; i < maxConcurrentLogSessions; i++ {
		conns = append(conns, dialLog(t, server))
	}
	response, err := server.Client().Get(server.URL + "/health")
	require.NoError(t, err)
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	conn, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/log", nil)
	require.Error(t, err)
	require.Nil(t, conn)
	require.NotNil(t, response)
	_ = response.Body.Close()
	require.Equal(t, http.StatusTooManyRequests, response.StatusCode)
	require.NoError(t, conns[0].Close())
	require.Eventually(t, func() bool {
		next, dialResponse, dialErr := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/log", nil)
		if dialResponse != nil && dialResponse.Body != nil {
			_ = dialResponse.Body.Close()
		}
		if dialErr != nil {
			return false
		}
		conns = append(conns, next)
		return true
	}, time.Second, 10*time.Millisecond)
}

func TestLogSessionSourceLimitStillApplies(t *testing.T) {
	engine := gin.New()
	limiter, err := middleware.NewSourceThrottler(1)
	require.NoError(t, err)
	engine.Use(limiter.MiddlewareHandlerFunc())
	engine.GET("/log", NewLogHandler(&marshal.GogoProtoMarshalizer{}, &mock.LoggerStub{}))
	server := httptest.NewServer(engine)
	defer server.Close()
	conn := dialLog(t, server)
	defer func() { _ = conn.Close() }()
	second, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/log", nil)
	require.Error(t, err)
	require.Nil(t, second)
	require.NotNil(t, response)
	_ = response.Body.Close()
	require.Equal(t, http.StatusTooManyRequests, response.StatusCode)
}

func TestLogSessionFailuresReleaseAdmission(t *testing.T) {
	for _, invalidMarshalizer := range []bool{false, true} {
		t.Run(map[bool]string{false: "upgrade", true: "sender initialization"}[invalidMarshalizer], func(t *testing.T) {
			engine := gin.New()
			var mar marshal.Marshalizer = &marshal.GogoProtoMarshalizer{}
			if invalidMarshalizer {
				mar = nil
			}
			handler := NewLogHandler(mar, &mock.LoggerStub{})
			finished := make(chan struct{}, 1)
			engine.GET("/log", func(c *gin.Context) { handler(c); finished <- struct{}{} })
			server := httptest.NewServer(engine)
			defer server.Close()
			for i := 0; i < maxConcurrentLogSessions+1; i++ {
				if invalidMarshalizer {
					conn := dialLog(t, server)
					require.NoError(t, conn.SetReadDeadline(time.Now().Add(time.Second)))
					_, _, err := conn.ReadMessage()
					require.Error(t, err)
					_ = conn.Close()
				} else {
					response, err := server.Client().Get(server.URL + "/log")
					require.NoError(t, err)
					_ = response.Body.Close()
					require.Equal(t, http.StatusBadRequest, response.StatusCode)
				}
				select {
				case <-finished:
				case <-time.After(time.Second):
					t.Fatal("handler did not release admission")
				}
			}
		})
	}
}

func TestLogSessionProfileLifetime(t *testing.T) {
	for _, kind := range []string{"missing", "oversized", "invalid", "established"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			engine := gin.New()
			handler := NewLogHandler(&marshal.GogoProtoMarshalizer{}, &mock.LoggerStub{})
			finished := make(chan struct{})
			engine.GET("/log", func(c *gin.Context) { defer close(finished); handler(c) })
			server := httptest.NewServer(engine)
			defer server.Close()
			conn := dialLog(t, server)
			defer func() { _ = conn.Close() }()
			switch kind {
			case "oversized":
				_ = conn.WriteMessage(websocket.TextMessage, bytes.Repeat([]byte("x"), maxLogMessageSize+1))
			case "invalid":
				require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte("not a profile")))
			case "established":
				require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(common.DefaultLogProfileIdentifier)))
				select {
				case <-finished:
					t.Fatal("established viewer was closed by the handshake deadline")
				case <-time.After(profileReadTimeout + 100*time.Millisecond):
				}
				require.NoError(t, conn.Close())
			}
			select {
			case <-finished:
			case <-time.After(profileReadTimeout + 2*time.Second):
				t.Fatal("log handler did not terminate")
			}
		})
	}
}

func TestLogSenderSlowReaderWriteDeadline(t *testing.T) {
	finished := make(chan struct{})
	queued := make(chan struct{})
	startWriting := make(chan struct{})
	var startOnce sync.Once
	releaseWriter := func() { startOnce.Do(func() { close(startWriting) }) }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(finished)
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		sender, err := NewLogSender(&marshal.GogoProtoMarshalizer{}, conn, &mock.LoggerStub{})
		if err != nil {
			t.Error(err)
			return
		}
		<-startWriting
		_, err = sender.writer.Write(bytes.Repeat([]byte("x"), 8*1024*1024))
		if err != nil {
			t.Error(err)
		}
		close(queued)
		sender.StartSendingBlocking()
	}))
	defer server.Close()
	defer releaseWriter()
	conn := dialLog(t, server)
	defer func() { _ = conn.Close() }()
	tcp, ok := conn.UnderlyingConn().(*net.TCPConn)
	require.True(t, ok)
	require.NoError(t, tcp.SetReadBuffer(1024))
	require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(common.DefaultLogProfileIdentifier)))
	releaseWriter()
	select {
	case <-queued:
	case <-time.After(time.Second):
		t.Fatal("log was not queued")
	}
	select {
	case <-finished:
	case <-time.After(logWriteTimeout + 2*time.Second):
		t.Fatal("slow reader retained the log sender")
	}
}

func TestLogRequestsWithBodiesDoNotRetainAdmission(t *testing.T) {
	for _, full := range []bool{false, true} {
		t.Run(fmt.Sprintf("full=%t", full), func(t *testing.T) {
			engine := gin.New()
			source, err := middleware.NewSourceThrottler(10000)
			require.NoError(t, err)
			global, err := middleware.NewGlobalThrottler(1)
			require.NoError(t, err)
			engine.Use(source.MiddlewareHandlerFunc(), global.MiddlewareHandlerFunc(), middleware.NewResponseLoggerMiddleware(0).MiddlewareHandlerFunc())
			engine.GET("/log", NewLogHandler(&marshal.GogoProtoMarshalizer{}, &mock.LoggerStub{}))
			engine.GET("/health", func(c *gin.Context) { c.Status(http.StatusOK) })
			server := httptest.NewServer(engine)
			defer server.Close()
			if full {
				for i := 0; i < maxConcurrentLogSessions; i++ {
					conn := dialLog(t, server)
					defer func() { _ = conn.Close() }()
					require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(common.DefaultLogProfileIdentifier)))
				}
			}
			for _, bodyHeader := range []string{
				"Content-Length: 1\r\n",
				"Content-Length: 1048576\r\n",
				"Transfer-Encoding: chunked\r\n",
				"Content-Length: 1\r\nExpect: 100-continue\r\n",
			} {
				for i := 0; i < maxConcurrentLogSessions+1; i++ {
					checkLogBodyRejected(t, server, bodyHeader, i%2 == 0)
				}
			}
			response, err := server.Client().Get(server.URL + "/health")
			require.NoError(t, err)
			_ = response.Body.Close()
			require.Equal(t, http.StatusOK, response.StatusCode)
			if !full {
				conn := dialLog(t, server)
				defer func() { _ = conn.Close() }()
				require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(common.DefaultLogProfileIdentifier)))
			}
		})
	}
}

func checkLogBodyRejected(t *testing.T, server *httptest.Server, bodyHeader string, validUpgrade bool) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", strings.TrimPrefix(server.URL, "http://"), time.Second)
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()
	require.NoError(t, conn.SetDeadline(time.Now().Add(time.Second)))
	upgradeHeaders := ""
	if validUpgrade {
		upgradeHeaders = "Connection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n"
	}
	_, err = fmt.Fprintf(conn, "GET /log HTTP/1.1\r\nHost: localhost\r\n%s%s\r\n", upgradeHeaders, bodyHeader)
	require.NoError(t, err)
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, &http.Request{Method: http.MethodGet})
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	require.Equal(t, http.StatusBadRequest, response.StatusCode)
	require.True(t, response.Close)
	_, err = io.ReadAll(response.Body)
	require.NoError(t, err)
	_, err = reader.ReadByte()
	require.ErrorIs(t, err, io.EOF)
}
