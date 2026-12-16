package middleware

import (
	"bufio"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/multiversx/mx-chain-go/api/shared"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/stretchr/testify/require"
)

const heldTestBudget = 16

const trieListingPath = "/network/esdts"

var testTransferLimits = config.TransferLimitsConfig{
	HeldResponsesMaxBytes:               heldTestBudget,
	SmallResponseMaxBytes:               4,
	ResponseWriteMinTimeoutMilliseconds: 1000,
	ResponseWriteMinBytesPerSecond:      2,
}

const heldTestResponse = "0123456789"

func newTransferEngine() (*gin.Engine, *responseTransfer) {
	transfer := NewResponseTransfer(testTransferLimits)
	r := gin.New()
	r.Use(transfer.MiddlewareHandlerFunc())
	return r, transfer
}

func requireWriteDeadline(t *testing.T, deadline time.Time, start time.Time, timeout time.Duration) {
	t.Helper()
	require.False(t, deadline.Before(start.Add(timeout)), "deadline %v is earlier than %v", deadline, start.Add(timeout))
	require.False(t, deadline.After(time.Now().Add(timeout)), "deadline %v is later than %v", deadline, time.Now().Add(timeout))
}

func TestResponseTransferHoldsSmallResponsesWithoutReservation(t *testing.T) {
	t.Parallel()

	r, transfer := newTransferEngine()
	var recorder *deadlineRecorder
	for response, timeout := range map[string]time.Duration{"a": time.Second, "abcd": 2 * time.Second} {
		recorder = newDeadlineRecorder()
		r.GET("/"+response, func(c *gin.Context) {
			c.String(http.StatusAccepted, response)
			require.Zero(t, recorder.Body.Len())
			require.True(t, recorder.writeDeadline.IsZero())
			require.Zero(t, transfer.budget.used.Load())
		})
		start := time.Now()
		r.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/"+response, nil))
		require.Equal(t, http.StatusAccepted, recorder.Code)
		require.Equal(t, response, recorder.Body.String())
		requireWriteDeadline(t, recorder.writeDeadline, start, timeout)
	}
}

func TestResponseTransferNeverRefusesSmallResponses(t *testing.T) {
	t.Parallel()

	r, transfer := newTransferEngine()
	transfer.budget.used.Store(testTransferLimits.HeldResponsesMaxBytes)
	r.GET("/small", func(c *gin.Context) { c.String(http.StatusOK, "abcd") })
	recorder := newDeadlineRecorder()
	r.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/small", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, "abcd", recorder.Body.String())
	require.Equal(t, testTransferLimits.HeldResponsesMaxBytes, transfer.budget.used.Load())
}

func TestResponseTransferHoldsLargeResponsesUntilHandlerChainReturns(t *testing.T) {
	t.Parallel()

	writes := map[string]func(c *gin.Context){
		"render":      func(c *gin.Context) { c.String(http.StatusAccepted, heldTestResponse) },
		"Write":       func(c *gin.Context) { c.Status(http.StatusAccepted); _, _ = c.Writer.Write([]byte(heldTestResponse)) },
		"WriteString": func(c *gin.Context) { c.Status(http.StatusAccepted); _, _ = c.Writer.WriteString(heldTestResponse) },
	}
	for name, write := range writes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			transfer := NewResponseTransfer(testTransferLimits)
			recorder := newDeadlineRecorder()
			slotReleased := false
			r := gin.New()
			r.Use(transfer.MiddlewareHandlerFunc(), func(c *gin.Context) {
				c.Next()
				require.Zero(t, recorder.Body.Len())
				slotReleased = true
			})
			r.GET("/large", func(c *gin.Context) {
				write(c)
				require.Zero(t, recorder.Body.Len())
				require.Equal(t, uint64(len(heldTestResponse)), transfer.budget.used.Load())
			})
			start := time.Now()
			r.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/large", nil))
			require.True(t, slotReleased)
			require.Equal(t, http.StatusAccepted, recorder.Code)
			require.Equal(t, heldTestResponse, recorder.Body.String())
			requireWriteDeadline(t, recorder.writeDeadline, start, 5*time.Second)
			require.Zero(t, transfer.budget.used.Load())
		})
	}
}

func TestResponseTransferSetsOneRoundedUpDeadlineWhenSending(t *testing.T) {
	t.Parallel()

	r, transfer := newTransferEngine()
	recorder := newDeadlineRecorder()
	r.GET("/parts", func(c *gin.Context) {
		_, _ = c.Writer.Write([]byte("a"))
		_, _ = c.Writer.Write([]byte(heldTestResponse))
		require.True(t, recorder.writeDeadline.IsZero())
		require.Equal(t, uint64(1+len(heldTestResponse)), transfer.budget.used.Load())
	})
	start := time.Now()
	r.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/parts", nil))
	require.Equal(t, "a"+heldTestResponse, recorder.Body.String())
	requireWriteDeadline(t, recorder.writeDeadline, start, 6*time.Second)
	require.Zero(t, transfer.budget.used.Load())
}

func TestResponseTransferWriteTimeoutDoesNotOverflow(t *testing.T) {
	t.Parallel()

	recorder := newDeadlineRecorder()
	c, _ := gin.CreateTestContext(recorder)
	writer := &transferWriter{
		ResponseWriter: c.Writer,
		transfer:       &responseTransfer{minWriteTimeout: time.Second, minBytesPerSec: 1},
	}
	writer.setWriteDeadline(math.MaxInt)
	require.True(t, recorder.writeDeadline.After(time.Now().Add(100*365*24*time.Hour)), recorder.writeDeadline)
}

func TestResponseTransferRefusesResponsesAboveHeldBudget(t *testing.T) {
	t.Parallel()

	r, transfer := newTransferEngine()
	r.GET("/single", func(c *gin.Context) {
		c.Header("Content-Length", "17")
		c.Header("Content-Encoding", "gzip")
		c.Header("Content-Disposition", "attachment")
		c.Header("X-Kept", "kept")
		c.Data(http.StatusOK, "application/octet-stream", make([]byte, testTransferLimits.HeldResponsesMaxBytes+1))
	})
	r.GET("/parts", func(c *gin.Context) {
		c.Header("X-Kept", "kept")
		c.Header("Content-Type", "application/octet-stream")
		_, _ = c.Writer.Write([]byte(heldTestResponse))
		require.Equal(t, uint64(len(heldTestResponse)), transfer.budget.used.Load())
		_, _ = c.Writer.Write([]byte(heldTestResponse))
		require.Zero(t, transfer.budget.used.Load())
		n, err := c.Writer.Write([]byte("x"))
		require.NoError(t, err)
		require.Equal(t, 1, n)
		require.Zero(t, transfer.budget.used.Load())
	})
	for _, path := range []string{"/single", "/parts"} {
		recorder := newDeadlineRecorder()
		start := time.Now()
		r.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusServiceUnavailable, recorder.Code, path)
		require.Equal(t, "application/json; charset=utf-8", recorder.Header().Get("Content-Type"))
		require.Empty(t, recorder.Header().Get("Content-Length"))
		require.Empty(t, recorder.Header().Get("Content-Encoding"))
		require.Empty(t, recorder.Header().Get("Content-Disposition"))
		require.Equal(t, "kept", recorder.Header().Get("X-Kept"))
		require.Contains(t, recorder.Body.String(), ErrHeldResponsesBudgetExhausted.Error())
		require.Contains(t, recorder.Body.String(), string(shared.ReturnCodeSystemBusy))
		require.NotContains(t, recorder.Body.String(), heldTestResponse)
		requireWriteDeadline(t, recorder.writeDeadline, start, time.Second)
		require.Zero(t, transfer.budget.used.Load())
	}

	recorder := newDeadlineRecorder()
	r.GET("/exact", func(c *gin.Context) {
		c.String(http.StatusOK, strings.Repeat("x", heldTestBudget))
	})
	r.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/exact", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, heldTestBudget, recorder.Body.Len())
	require.Zero(t, transfer.budget.used.Load())
}

func TestResponseTransferSendsNothingBeforeHandlerChainReturns(t *testing.T) {
	t.Parallel()

	r, _ := newTransferEngine()
	var recorder *deadlineRecorder
	requireNothingSent := func(c *gin.Context) {
		c.Writer.WriteHeaderNow()
		c.Writer.Flush()
		require.NoError(t, http.NewResponseController(c.Writer).Flush())
		require.False(t, recorder.Flushed)
		require.Equal(t, http.StatusOK, recorder.Code)
		require.Zero(t, recorder.Body.Len())
		require.True(t, recorder.writeDeadline.IsZero())
	}
	r.GET("/body", func(c *gin.Context) {
		c.Status(http.StatusAccepted)
		requireNothingSent(c)
		_, _ = c.Writer.Write([]byte("ab"))
		requireNothingSent(c)
		c.Status(http.StatusCreated)
	})
	r.GET("/empty", func(c *gin.Context) {
		c.Status(http.StatusAccepted)
		requireNothingSent(c)
	})
	for _, expected := range []struct {
		path   string
		status int
		body   string
	}{{"/body", http.StatusCreated, "ab"}, {"/empty", http.StatusAccepted, ""}} {
		recorder = newDeadlineRecorder()
		start := time.Now()
		r.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, expected.path, nil))
		require.Equal(t, expected.status, recorder.Code, expected.path)
		require.Equal(t, expected.body, recorder.Body.String(), expected.path)
		requireWriteDeadline(t, recorder.writeDeadline, start, time.Second)
	}
}

func TestResponseTransferReleasesBudgetOnPanic(t *testing.T) {
	t.Parallel()

	r, transfer := newTransferEngine()
	r.GET("/large", func(c *gin.Context) {
		c.String(http.StatusOK, heldTestResponse)
		require.NotZero(t, transfer.budget.used.Load())
		panic("handler failure")
	})
	require.Panics(t, func() {
		r.ServeHTTP(newDeadlineRecorder(), httptest.NewRequest(http.MethodGet, "/large", nil))
	})
	require.Zero(t, transfer.budget.used.Load())
}

func TestResponseTransferKeepsTrieRouteDeadlines(t *testing.T) {
	t.Parallel()

	for _, response := range []string{"a", heldTestResponse} {
		r, _ := newTransferEngine()
		r.GET(trieListingPath, func(c *gin.Context) { c.String(http.StatusOK, response) })
		r.GET("/address/:address", func(c *gin.Context) { c.String(http.StatusOK, response) })
		for path, trieListing := range map[string]bool{trieListingPath: true, "/address/erd1?withKeys=true": true, "/address/erd1": false} {
			recorder := newDeadlineRecorder()
			r.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
			require.Equal(t, response, recorder.Body.String())
			require.Equal(t, trieListing, recorder.writeDeadline.IsZero(), path)
		}
	}
}

func TestResponseTransferRestoresWriterForOuterMiddlewares(t *testing.T) {
	t.Parallel()

	transfer := NewResponseTransfer(testTransferLimits)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		original := c.Writer
		c.Next()
		require.True(t, original == c.Writer)
		_, _ = c.Writer.Write([]byte(heldTestResponse))
	}, transfer.MiddlewareHandlerFunc())
	r.GET("/large", func(c *gin.Context) { c.String(http.StatusOK, heldTestResponse) })
	recorder := newDeadlineRecorder()
	r.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/large", nil))
	require.Equal(t, heldTestResponse+heldTestResponse, recorder.Body.String())
	require.Zero(t, transfer.budget.used.Load())
}

func TestResponseTransferLetsResponseControllerReachTheConnection(t *testing.T) {
	t.Parallel()

	r, _ := newTransferEngine()
	recorder := newDeadlineRecorder()
	deadline := time.Now().Add(time.Hour)
	r.GET("/deadline", func(c *gin.Context) {
		require.NoError(t, http.NewResponseController(c.Writer).SetWriteDeadline(deadline))
		require.Equal(t, deadline, recorder.writeDeadline)
	})
	r.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/deadline", nil))
	require.False(t, recorder.writeDeadline.IsZero())
}

type hijackRecorder struct {
	*deadlineRecorder
	conn net.Conn
}

func (w *hijackRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return w.conn, bufio.NewReadWriter(bufio.NewReader(w.conn), bufio.NewWriter(w.conn)), nil
}

func TestResponseTransferLeavesHijackedConnections(t *testing.T) {
	t.Parallel()

	r, transfer := newTransferEngine()
	server, client := net.Pipe()
	defer func() { _ = client.Close() }()
	r.GET("/log", func(c *gin.Context) {
		conn, _, err := c.Writer.Hijack()
		require.NoError(t, err)
		require.NoError(t, conn.Close())
		c.String(http.StatusOK, heldTestResponse)
	})
	recorder := &hijackRecorder{deadlineRecorder: newDeadlineRecorder(), conn: server}
	r.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/log", nil))
	require.Zero(t, recorder.Body.Len())
	require.True(t, recorder.writeDeadline.IsZero())
	require.Zero(t, transfer.budget.used.Load())
}
