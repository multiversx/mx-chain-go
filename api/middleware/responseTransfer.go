package middleware

import (
	"math"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/multiversx/mx-chain-go/api/shared"
	"github.com/multiversx/mx-chain-go/config"
)

// maxWriteTimeoutSeconds keeps the size-based timeout within time.Duration
const maxWriteTimeoutSeconds = math.MaxInt64 / uint64(time.Second)

// representationHeaders describe the response body, so they are removed when the body is replaced.
var representationHeaders = []string{"Content-Type", "Content-Length", "Content-Encoding", "Content-Disposition"}

type responseTransfer struct {
	budget          *byteBudget
	smallMaxBytes   uint64
	minWriteTimeout time.Duration
	minBytesPerSec  uint64
}

// NewResponseTransfer sends responses after the throttlers release their slots, so a slow download holds no slot.
func NewResponseTransfer(cfg config.TransferLimitsConfig) *responseTransfer {
	cfg = cfg.WithDefaults()
	return &responseTransfer{
		budget:          newByteBudget(cfg.HeldResponsesMaxBytes),
		smallMaxBytes:   uint64(cfg.SmallResponseMaxBytes),
		minWriteTimeout: time.Duration(cfg.ResponseWriteMinTimeoutMilliseconds) * time.Millisecond,
		minBytesPerSec:  cfg.ResponseWriteMinBytesPerSecond,
	}
}

// MiddlewareHandlerFunc returns the handler func used by the gin server when processing requests
func (rt *responseTransfer) MiddlewareHandlerFunc() gin.HandlerFunc {
	return func(c *gin.Context) {
		writer := &transferWriter{
			ResponseWriter:   c.Writer,
			transfer:         rt,
			hasRouteDeadline: isTrieOperation(c),
			held:             budgetedBuffer{budget: rt.budget, unreservedBytes: rt.smallMaxBytes},
		}
		c.Writer = writer
		defer func() {
			writer.held.release()
			c.Writer = writer.ResponseWriter
		}()

		c.Next()

		writer.finish(c)
	}
}

// IsInterfaceNil returns true if there is no value under the interface
func (rt *responseTransfer) IsInterfaceNil() bool {
	return rt == nil
}

// transferWriter holds the response until the handler chain returns and every throttler has released its slot.
type transferWriter struct {
	gin.ResponseWriter
	transfer         *responseTransfer
	hasRouteDeadline bool
	refused          bool
	held             budgetedBuffer
}

// Write holds the data; a response that does not fit the budget is replaced by a 503 when the handler chain returns
func (w *transferWriter) Write(data []byte) (int, error) {
	if !w.refused && !w.held.append(data) {
		w.held.release()
		w.refused = true
	}
	return len(data), nil
}

// WriteString goes through Write, so string responses are held the same way
func (w *transferWriter) WriteString(s string) (int, error) {
	return w.Write([]byte(s))
}

// Flush does nothing, the response is sent when the handler chain returns
func (w *transferWriter) Flush() {
}

// WriteHeaderNow does nothing, so the status can still change until the handler chain returns
func (w *transferWriter) WriteHeaderNow() {
}

// Unwrap lets http.ResponseController reach the connection
func (w *transferWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *transferWriter) finish(c *gin.Context) {
	// written only after a hijack, which owns the connection from then on
	if w.Written() {
		return
	}
	w.setWriteDeadline(w.held.size)
	if w.refused {
		c.Writer = w.ResponseWriter
		for _, name := range representationHeaders {
			w.Header().Del(name)
		}
		shared.RespondWith(c, http.StatusServiceUnavailable, nil, ErrHeldResponsesBudgetExhausted.Error(), shared.ReturnCodeSystemBusy)
		return
	}
	_ = w.held.writeTo(w.ResponseWriter)
}

func (w *transferWriter) setWriteDeadline(size int) {
	if w.hasRouteDeadline {
		return
	}
	seconds := uint64(size) / w.transfer.minBytesPerSec
	if uint64(size)%w.transfer.minBytesPerSec != 0 {
		seconds++
	}
	seconds = min(seconds, maxWriteTimeoutSeconds)
	timeout := max(w.transfer.minWriteTimeout, time.Duration(seconds)*time.Second)
	_ = http.NewResponseController(w.ResponseWriter).SetWriteDeadline(time.Now().Add(timeout))
}
