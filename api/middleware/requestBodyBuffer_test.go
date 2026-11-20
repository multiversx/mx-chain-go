package middleware

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/multiversx/mx-chain-go/api/shared"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/stretchr/testify/require"
)

// chunkedBody returns each chunk in one Read, the last one together with err.
type chunkedBody struct {
	chunks []string
	err    error
}

func (b *chunkedBody) Read(p []byte) (int, error) {
	if len(b.chunks) == 0 {
		return 0, b.err
	}
	n := copy(p, b.chunks[0])
	b.chunks = b.chunks[1:]
	if len(b.chunks) == 0 {
		return n, b.err
	}
	return n, nil
}

func (b *chunkedBody) Close() error { return nil }

type stalledBody struct {
	received []byte
	sent     bool
	reading  chan struct{}
	release  chan struct{}
	once     sync.Once
}

func (b *stalledBody) Read(p []byte) (int, error) {
	if !b.sent && len(b.received) > 0 {
		b.sent = true
		return copy(p, b.received), nil
	}
	b.once.Do(func() { close(b.reading) })
	<-b.release
	return 0, io.EOF
}

func (b *stalledBody) Close() error { return nil }

func newBodyBufferEngine(cfg config.TransferLimitsConfig) (*gin.Engine, *requestBodyBuffer) {
	buffer := NewRequestBodyBuffer(cfg)
	r := gin.New()
	r.Use(buffer.MiddlewareHandlerFunc())
	return r, buffer
}

func newBodyRequest(body io.ReadCloser, contentLength int64) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/body", nil)
	req.Body = body
	req.ContentLength = contentLength
	return req
}

func TestRequestBodyBufferPassesRequestsWithoutBody(t *testing.T) {
	t.Parallel()

	r, buffer := newBodyBufferEngine(config.TransferLimitsConfig{})
	called := false
	r.GET("/health", func(c *gin.Context) {
		called = true
		require.Equal(t, http.NoBody, c.Request.Body)
	})
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/health", nil))
	require.True(t, called)
	require.Zero(t, buffer.budget.used.Load())
}

func TestRequestBodyBufferReplaysBodyAndReadError(t *testing.T) {
	t.Parallel()

	maxBytesErr := &http.MaxBytesError{Limit: 3}
	for _, readErr := range []error{io.EOF, io.ErrUnexpectedEOF, os.ErrDeadlineExceeded, maxBytesErr} {
		for _, reading := range []string{"ReadAll", "Copy"} {
			for _, contentLength := range []int64{5, -1} {
				r, buffer := newBodyBufferEngine(config.TransferLimitsConfig{})
				var data []byte
				var err error
				r.POST("/body", func(c *gin.Context) {
					require.GreaterOrEqual(t, buffer.budget.used.Load(), uint64(5))
					if reading == "ReadAll" {
						data, err = io.ReadAll(c.Request.Body)
					} else {
						var builder strings.Builder
						_, err = io.Copy(&builder, c.Request.Body)
						data = []byte(builder.String())
					}
					require.NoError(t, c.Request.Body.Close())
				})
				r.ServeHTTP(httptest.NewRecorder(), newBodyRequest(&chunkedBody{chunks: []string{"abc", "de"}, err: readErr}, contentLength))
				require.Equal(t, "abcde", string(data))
				if errors.Is(readErr, io.EOF) {
					require.NoError(t, err)
				} else {
					require.ErrorIs(t, err, readErr)
				}
				require.Zero(t, buffer.budget.used.Load())
			}
		}
	}
}

func TestRequestBodyBufferReadsLargeBodies(t *testing.T) {
	t.Parallel()

	r, buffer := newBodyBufferEngine(config.TransferLimitsConfig{})
	body := strings.Repeat("x", 3*requestBodyReadChunkSize+1)
	var data []byte
	r.POST("/body", func(c *gin.Context) {
		require.GreaterOrEqual(t, buffer.budget.used.Load(), uint64(len(body)))
		data, _ = io.ReadAll(c.Request.Body)
	})
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/body", strings.NewReader(body)))
	require.Equal(t, body, string(data))
	require.Zero(t, buffer.budget.used.Load())
}

func TestRequestBodyBufferRefusesBodiesAboveBudget(t *testing.T) {
	t.Parallel()

	r, buffer := newBodyBufferEngine(config.TransferLimitsConfig{BufferedRequestBodiesMaxBytes: 8})
	var data []byte
	called := false
	r.POST("/body", func(c *gin.Context) {
		called = true
		data, _ = io.ReadAll(c.Request.Body)
	})
	for _, chunks := range [][]string{{"123456789"}, {"12345", "6789"}} {
		called = false
		recorder := httptest.NewRecorder()
		r.ServeHTTP(recorder, newBodyRequest(&chunkedBody{chunks: chunks, err: io.EOF}, 9))
		require.False(t, called)
		require.Equal(t, http.StatusTooManyRequests, recorder.Code)
		require.Equal(t, "close", recorder.Header().Get("Connection"))
		require.Contains(t, recorder.Body.String(), ErrRequestBodiesBudgetExhausted.Error())
		require.Contains(t, recorder.Body.String(), string(shared.ReturnCodeSystemBusy))
		require.Zero(t, buffer.budget.used.Load())
	}

	recorder := httptest.NewRecorder()
	r.ServeHTTP(recorder, newBodyRequest(&chunkedBody{chunks: []string{"1234", "5678"}, err: io.EOF}, 8))
	require.True(t, called)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, "12345678", string(data))
	require.Zero(t, buffer.budget.used.Load())
}

func TestRequestBodyBufferReservesOnlyReceivedBytes(t *testing.T) {
	t.Parallel()

	for _, received := range []string{"", "abc"} {
		r, buffer := newBodyBufferEngine(config.TransferLimitsConfig{})
		var data []byte
		r.POST("/body", func(c *gin.Context) { data, _ = io.ReadAll(c.Request.Body) })
		body := &stalledBody{received: []byte(received), reading: make(chan struct{}), release: make(chan struct{})}
		done := make(chan struct{})
		go func() {
			defer close(done)
			r.ServeHTTP(httptest.NewRecorder(), newBodyRequest(body, 100))
		}()
		select {
		case <-body.reading:
		case <-time.After(5 * time.Second):
			t.Fatal("body was not read")
		}
		require.Equal(t, uint64(len(received)), buffer.budget.used.Load())
		close(body.release)
		<-done
		require.Equal(t, received, string(data))
		require.Zero(t, buffer.budget.used.Load())
	}
}

func TestRequestBodyBufferReleasesBudgetOnPanic(t *testing.T) {
	t.Parallel()

	r, buffer := newBodyBufferEngine(config.TransferLimitsConfig{})
	r.POST("/body", func(c *gin.Context) {
		require.NotZero(t, buffer.budget.used.Load())
		panic("handler failure")
	})
	require.Panics(t, func() {
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/body", strings.NewReader("{}")))
	})
	require.Zero(t, buffer.budget.used.Load())
}

func TestRequestBodyBufferDetachesBodyBeforeResponseIsSent(t *testing.T) {
	t.Parallel()

	limits := config.TransferLimitsConfig{SmallResponseMaxBytes: 4}
	buffer := NewRequestBodyBuffer(limits)
	r := gin.New()
	r.Use(NewResponseTransfer(limits).MiddlewareHandlerFunc(), buffer.MiddlewareHandlerFunc())
	var body io.Reader
	r.POST("/body", func(c *gin.Context) {
		body = c.Request.Body
		c.String(http.StatusOK, heldTestResponse)
	})
	sent := false
	recorder := &checkedDeadlineRecorder{deadlineRecorder: newDeadlineRecorder()}
	recorder.check = func() {
		sent = true
		require.Zero(t, buffer.budget.used.Load())
		n, err := body.Read(make([]byte, 16))
		require.Zero(t, n)
		require.ErrorIs(t, err, io.EOF)
	}
	r.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/body", strings.NewReader("request body")))
	require.True(t, sent)
	require.Equal(t, heldTestResponse, recorder.Body.String())
}

func TestBufferedBodyEmptyReadKeepsTheData(t *testing.T) {
	t.Parallel()

	buffer := &budgetedBuffer{budget: newByteBudget(100)}
	require.True(t, buffer.append([]byte("ab")))
	body := &bufferedBody{data: buffer, readErr: io.ErrUnexpectedEOF}
	n, err := body.Read(nil)
	require.Zero(t, n)
	require.NoError(t, err)
	data, err := io.ReadAll(body)
	require.Equal(t, "ab", string(data))
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
}
