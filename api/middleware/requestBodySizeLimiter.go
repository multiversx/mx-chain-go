package middleware

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/multiversx/mx-chain-go/api/errors"
	"github.com/multiversx/mx-chain-go/api/shared"
)

type requestBodySizeLimiter struct {
	maxSizeBytes int64
	route        string
}

// NewRequestBodySizeLimiter creates a new requestBodySizeLimiter
func NewRequestBodySizeLimiter(maxSizeBytes uint32) *requestBodySizeLimiter {
	return &requestBodySizeLimiter{
		maxSizeBytes: int64(maxSizeBytes),
	}
}

func NewRequestBodySizeLimiterForRoute(maxSizeBytes uint32, route string) *requestBodySizeLimiter {
	limiter := NewRequestBodySizeLimiter(maxSizeBytes)
	limiter.route = route
	return limiter
}

// MiddlewareHandlerFunc returns the handler func used by the gin server
func (rbsl *requestBodySizeLimiter) MiddlewareHandlerFunc() gin.HandlerFunc {
	return func(c *gin.Context) {
		if rbsl.route != "" && c.FullPath() != rbsl.route {
			c.Next()
			return
		}
		if c.Request != nil && rbsl.maxSizeBytes > 0 {
			if c.Request.ContentLength > rbsl.maxSizeBytes {
				c.Header("Connection", "close")
				c.AbortWithStatusJSON(
					http.StatusRequestEntityTooLarge,
					shared.GenericAPIResponse{
						Data:  nil,
						Error: fmt.Sprintf("%s: request body exceeds maximum allowed size of %d bytes", errors.ErrValidation.Error(), rbsl.maxSizeBytes),
						Code:  shared.ReturnCodeRequestError,
					},
				)
				return
			}
			if c.Request.Body != nil {
				c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, rbsl.maxSizeBytes)
			}
		}
		c.Next()
	}
}

// IsInterfaceNil returns true if there is no value under the interface
func (rbsl *requestBodySizeLimiter) IsInterfaceNil() bool {
	return rbsl == nil
}
