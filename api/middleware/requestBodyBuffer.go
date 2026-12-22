package middleware

import (
	"errors"
	"io"
	"net/http"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/multiversx/mx-chain-go/api/shared"
	"github.com/multiversx/mx-chain-go/config"
)

const requestBodyReadChunkSize = 32 * 1024

var requestBodyReadChunks = sync.Pool{New: func() any {
	chunk := make([]byte, requestBodyReadChunkSize)
	return &chunk
}}

type requestBodyBuffer struct {
	budget *byteBudget
}

// NewRequestBodyBuffer reads request bodies before the throttlers admit the request, so a slow upload holds no slot.
func NewRequestBodyBuffer(cfg config.TransferLimitsConfig) *requestBodyBuffer {
	return &requestBodyBuffer{
		budget: newByteBudget(cfg.WithDefaults().BufferedRequestBodiesMaxBytes),
	}
}

// MiddlewareHandlerFunc returns the handler func used by the gin server when processing requests
func (rbb *requestBodyBuffer) MiddlewareHandlerFunc() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.ContentLength == 0 {
			c.Next()
			return
		}

		buffer := &budgetedBuffer{budget: rbb.budget}
		defer buffer.release()

		fits, readErr := readBody(buffer, c.Request.Body)
		if !fits {
			c.Header("Connection", "close")
			shared.RespondWith(c, http.StatusTooManyRequests, nil, ErrRequestBodiesBudgetExhausted.Error(), shared.ReturnCodeSystemBusy)
			c.Abort()
			return
		}

		c.Request.Body = &bufferedBody{data: buffer, readErr: readErr}
		c.Next()
	}
}

func readBody(buffer *budgetedBuffer, body io.Reader) (bool, error) {
	pooled := requestBodyReadChunks.Get().(*[]byte)
	defer requestBodyReadChunks.Put(pooled)
	chunk := *pooled
	for {
		spare := buffer.spareCapacity()
		target := chunk
		if len(spare) > 0 {
			target = spare
		}
		n, err := body.Read(target)
		if len(spare) > 0 {
			buffer.extend(n)
		} else if !buffer.append(chunk[:n]) {
			return false, nil
		}
		if errors.Is(err, io.EOF) {
			return true, nil
		}
		if err != nil {
			return true, err
		}
	}
}

// bufferedBody reads through its buffer, so releasing the buffer detaches the body bytes.
type bufferedBody struct {
	data    *budgetedBuffer
	segment int
	offset  int
	readErr error
}

// Read returns the buffered bytes, then the original read error instead of io.EOF
func (b *bufferedBody) Read(p []byte) (int, error) {
	segments := b.data.segments
	n := 0
	for n < len(p) && b.segment < len(segments) {
		copied := copy(p[n:], segments[b.segment][b.offset:])
		n += copied
		b.offset += copied
		if b.offset == len(segments[b.segment]) {
			b.segment++
			b.offset = 0
		}
	}
	if n > 0 || len(p) == 0 {
		return n, nil
	}
	if b.readErr != nil {
		return 0, b.readErr
	}
	return 0, io.EOF
}

// Close does nothing, the server closes the original body
func (b *bufferedBody) Close() error {
	return nil
}

// IsInterfaceNil returns true if there is no value under the interface
func (rbb *requestBodyBuffer) IsInterfaceNil() bool {
	return rbb == nil
}
