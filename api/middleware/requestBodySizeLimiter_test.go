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

	// Body exceeding limit (15 bytes > 10)
	reqOverLimit, _ := http.NewRequest(http.MethodPost, "/test", bytes.NewBuffer([]byte("123456789012345")))
	wOverLimit := httptest.NewRecorder()
	ws.ServeHTTP(wOverLimit, reqOverLimit)
	require.Equal(t, http.StatusRequestEntityTooLarge, wOverLimit.Code)
}
