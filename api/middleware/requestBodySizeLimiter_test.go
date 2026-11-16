package middleware_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-go/api/middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewRequestBodySizeLimiter(t *testing.T) {
	t.Parallel()

	limiter := middleware.NewRequestBodySizeLimiter(1024)
	assert.False(t, check.IfNil(limiter))
	assert.False(t, limiter.IsInterfaceNil())
}

func TestRequestBodySizeLimiter_EnforcesLimit(t *testing.T) {
	t.Parallel()

	ws := gin.New()
	limiter := middleware.NewRequestBodySizeLimiter(10)
	ws.Use(limiter.MiddlewareHandlerFunc())

	ws.POST("/test", func(c *gin.Context) {
		body, err := io.ReadAll(c.Request.Body)
		if err != nil {
			c.String(http.StatusRequestEntityTooLarge, err.Error())
			return
		}
		c.String(http.StatusOK, string(body))
	})

	// Body within limit (5 bytes <= 10)
	reqWithinLimit, _ := http.NewRequest(http.MethodPost, "/test", bytes.NewBuffer([]byte("12345")))
	wWithinLimit := httptest.NewRecorder()
	ws.ServeHTTP(wWithinLimit, reqWithinLimit)
	require.Equal(t, http.StatusOK, wWithinLimit.Code)
	require.Equal(t, "12345", wWithinLimit.Body.String())

	// Body at exact limit (10 bytes == 10) succeeds
	reqExactLimit, _ := http.NewRequest(http.MethodPost, "/test", bytes.NewBuffer([]byte("1234567890")))
	wExactLimit := httptest.NewRecorder()
	ws.ServeHTTP(wExactLimit, reqExactLimit)
	require.Equal(t, http.StatusOK, wExactLimit.Code)
	require.Equal(t, "1234567890", wExactLimit.Body.String())

	// Body exceeding limit (11 bytes > 10) is rejected
	reqOverLimit, _ := http.NewRequest(http.MethodPost, "/test", bytes.NewBuffer([]byte("12345678901")))
	wOverLimit := httptest.NewRecorder()
	ws.ServeHTTP(wOverLimit, reqOverLimit)
	require.Equal(t, http.StatusRequestEntityTooLarge, wOverLimit.Code)

	// Nil request body is handled without panic
	reqNilBody, _ := http.NewRequest(http.MethodPost, "/test", nil)
	reqNilBody.Body = nil
	wsNilBody := gin.New()
	wsNilBody.Use(limiter.MiddlewareHandlerFunc())
	wsNilBody.POST("/test", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	wNilBody := httptest.NewRecorder()
	wsNilBody.ServeHTTP(wNilBody, reqNilBody)
	require.Equal(t, http.StatusOK, wNilBody.Code)

	// maxSizeBytes == 0 imposes no limit
	wsUnlimited := gin.New()
	wsUnlimited.Use(middleware.NewRequestBodySizeLimiter(0).MiddlewareHandlerFunc())
	wsUnlimited.POST("/test", func(c *gin.Context) {
		body, err := io.ReadAll(c.Request.Body)
		require.NoError(t, err)
		c.String(http.StatusOK, string(body))
	})
	reqLarge, _ := http.NewRequest(http.MethodPost, "/test", bytes.NewBuffer([]byte("123456789012345")))
	wLarge := httptest.NewRecorder()
	wsUnlimited.ServeHTTP(wLarge, reqLarge)
	require.Equal(t, http.StatusOK, wLarge.Code)
	require.Equal(t, "123456789012345", wLarge.Body.String())
}
