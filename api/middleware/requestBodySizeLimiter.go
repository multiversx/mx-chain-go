package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type requestBodySizeLimiter struct {
	maxSizeBytes int64
}

// NewRequestBodySizeLimiter creates a new requestBodySizeLimiter
func NewRequestBodySizeLimiter(maxSizeBytes uint32) *requestBodySizeLimiter {
	return &requestBodySizeLimiter{
		maxSizeBytes: int64(maxSizeBytes),
	}
}

// MiddlewareHandlerFunc returns the handler func used by the gin server
func (rbsl *requestBodySizeLimiter) MiddlewareHandlerFunc() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request != nil && c.Request.Body != nil && rbsl.maxSizeBytes > 0 {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, rbsl.maxSizeBytes)
		}
		c.Next()
	}
}

// IsInterfaceNil returns true if there is no value under the interface
func (rbsl *requestBodySizeLimiter) IsInterfaceNil() bool {
	return rbsl == nil
}
