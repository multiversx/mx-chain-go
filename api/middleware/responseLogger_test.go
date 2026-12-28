package middleware

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/stretchr/testify/assert"
)

func startNodeServerResponseLogger(handler func(c *gin.Context), respLogMiddleware *responseLoggerMiddleware) *gin.Engine {
	ws := gin.New()
	ws.Use(cors.Default())
	ws.Use(respLogMiddleware.MiddlewareHandlerFunc())

	ginAddressRoutes := ws.Group("/address")
	ginAddressRoutes.Handle(http.MethodGet, "/:address/balance", handler)

	return ws
}

type responseLogFields struct {
	title    string
	path     string
	request  string
	duration time.Duration
	status   int
	response string
}

func TestNewResponseLoggerMiddleware(t *testing.T) {
	t.Parallel()

	rlm := NewResponseLoggerMiddleware(10)

	assert.False(t, check.IfNil(rlm))
}

func TestResponseLoggerMiddleware_DurationExceedsTimeout(t *testing.T) {
	t.Parallel()

	thresholdDuration := 10 * time.Millisecond
	addr := "testAddress"

	handlerFunc := func(c *gin.Context) {
		time.Sleep(thresholdDuration + 1*time.Millisecond)
		c.JSON(200, "ok")
	}

	rlf := responseLogFields{}
	printHandler := func(title string, path string, duration time.Duration, status int, request string, response string) {
		rlf.title = title
		rlf.path = path
		rlf.duration = duration
		rlf.status = status
		rlf.response = response
		rlf.request = request
	}

	rlm := NewResponseLoggerMiddleware(thresholdDuration)
	rlm.printRequestFunc = printHandler

	ws := startNodeServerResponseLogger(handlerFunc, rlm)

	req, _ := http.NewRequest("GET", fmt.Sprintf("/address/%s/balance", addr), nil)
	req.RemoteAddr = "bad address"
	resp := httptest.NewRecorder()
	ws.ServeHTTP(resp, req)

	assert.Equal(t, http.StatusOK, resp.Code)
	assert.True(t, strings.Contains(rlf.title, prefixDurationTooLong))
	assert.True(t, rlf.duration > thresholdDuration)
	assert.Equal(t, http.StatusOK, rlf.status)
}

func TestResponseLoggerMiddleware_BadRequest(t *testing.T) {
	t.Parallel()

	thresholdDuration := 10000 * time.Millisecond

	handlerFunc := func(c *gin.Context) {
		c.JSON(400, "bad request")
	}
	rlf := responseLogFields{}
	printHandler := func(title string, path string, duration time.Duration, status int, request string, response string) {
		rlf.title = title
		rlf.path = path
		rlf.duration = duration
		rlf.status = status
		rlf.response = response
		rlf.request = request
	}

	rlm := NewResponseLoggerMiddleware(thresholdDuration)
	rlm.printRequestFunc = printHandler

	ws := startNodeServerResponseLogger(handlerFunc, rlm)

	req, _ := http.NewRequest("GET", "/address//balance", nil)
	req.RemoteAddr = "bad address"
	resp := httptest.NewRecorder()
	ws.ServeHTTP(resp, req)

	assert.Equal(t, http.StatusBadRequest, resp.Code)
	assert.True(t, strings.Contains(rlf.title, prefixBadRequest))
	assert.True(t, rlf.duration < thresholdDuration)
	assert.Equal(t, http.StatusBadRequest, rlf.status)
}

func TestResponseLoggerMiddleware_InternalError(t *testing.T) {
	t.Parallel()

	expectedErr := errors.New("internal err")
	thresholdDuration := 10000 * time.Millisecond

	handlerFunc := func(c *gin.Context) {
		c.JSON(500, expectedErr.Error())
	}

	rlf := responseLogFields{}
	printHandler := func(title string, path string, duration time.Duration, status int, request string, response string) {
		rlf.title = title
		rlf.path = path
		rlf.duration = duration
		rlf.status = status
		rlf.response = response
		rlf.request = request
	}

	rlm := NewResponseLoggerMiddleware(thresholdDuration)
	rlm.printRequestFunc = printHandler

	ws := startNodeServerResponseLogger(handlerFunc, rlm)

	req, _ := http.NewRequest("GET", "/address/addr/balance", nil)
	req.RemoteAddr = "bad address"
	resp := httptest.NewRecorder()
	ws.ServeHTTP(resp, req)

	assert.Equal(t, http.StatusInternalServerError, resp.Code)
	assert.True(t, strings.Contains(rlf.title, prefixInternalError))
	assert.True(t, rlf.duration < thresholdDuration)
	assert.Equal(t, http.StatusInternalServerError, rlf.status)
	assert.True(t, strings.Contains(rlf.response, removeWhitespacesFromString(expectedErr.Error())))
}

func TestResponseLoggerMiddleware_ShouldNotCallHandler(t *testing.T) {
	t.Parallel()

	thresholdDuration := 10000 * time.Millisecond

	handlerWasCalled := false
	printHandler := func(title string, path string, duration time.Duration, status int, request string, response string) {
		handlerWasCalled = true
	}

	rlm := NewResponseLoggerMiddleware(thresholdDuration)
	rlm.printRequestFunc = printHandler

	ws := startNodeServerResponseLogger(func(c *gin.Context) {}, rlm)

	req, _ := http.NewRequest("GET", "/address/addr/balance", nil)
	req.RemoteAddr = "bad address"
	resp := httptest.NewRecorder()
	ws.ServeHTTP(resp, req)

	assert.Equal(t, http.StatusOK, resp.Code)
	assert.False(t, handlerWasCalled)
}

func TestResponseLoggerMiddleware_WriteDeadlineReachesTheConnection(t *testing.T) {
	t.Parallel()

	chDeadlineErr := make(chan error, 1)
	handler := func(c *gin.Context) {
		chDeadlineErr <- http.NewResponseController(c.Writer).SetWriteDeadline(time.Now().Add(time.Minute))
		c.JSON(http.StatusOK, "ok")
	}
	server := httptest.NewServer(startNodeServerResponseLogger(handler, NewResponseLoggerMiddleware(time.Hour)))
	defer server.Close()

	resp, err := http.Get(server.URL + "/address/addr/balance")
	assert.Nil(t, err)
	_ = resp.Body.Close()
	assert.Nil(t, <-chDeadlineErr)
}

func TestResponseLoggerMiddleware_RequestBody(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		method   string
		path     string
		expected string
		status   int
	}{
		{http.MethodGet, "/log", "n/a", http.StatusBadRequest},
		{http.MethodPost, "/transaction/send", "n/a", http.StatusBadRequest},
		{http.MethodPost, "/transaction/send-multiple", "n/a", http.StatusBadRequest},
		{http.MethodPost, "/transaction/simulate", "n/a", http.StatusBadRequest},
		{http.MethodPost, "/transaction/cost", "n/a", http.StatusBadRequest},
		{http.MethodPost, "/transaction/closed", "n/a", http.StatusNotFound},
		{http.MethodPost, "/address/bulk", "unconsumed", http.StatusBadRequest},
	} {
		t.Run(tc.path, func(t *testing.T) {
			middleware := NewResponseLoggerMiddleware(0)
			var logged bool
			middleware.printRequestFunc = func(_ string, path string, _ time.Duration, status int, request string, _ string) {
				logged = true
				assert.Equal(t, tc.path, path)
				assert.Equal(t, tc.status, status)
				assert.Equal(t, tc.expected, request)
			}
			engine := gin.New()
			engine.Use(middleware.MiddlewareHandlerFunc())
			if tc.status != http.StatusNotFound {
				engine.Handle(tc.method, tc.path, func(c *gin.Context) { c.Status(http.StatusBadRequest) })
			}
			body := strings.NewReader("unconsumed")
			request := httptest.NewRequest(tc.method, tc.path, body)
			engine.ServeHTTP(httptest.NewRecorder(), request)
			assert.True(t, logged)
			if tc.expected == "n/a" {
				assert.Equal(t, len("unconsumed"), body.Len())
			}
		})
	}
}
