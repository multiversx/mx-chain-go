package logs

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/multiversx/mx-chain-core-go/marshal"
	"github.com/multiversx/mx-chain-go/api/shared"
	logger "github.com/multiversx/mx-chain-logger-go"
)

const maxConcurrentLogSessions = 10

// NewLogHandler gives long-lived log sessions their own admission limit.
func NewLogHandler(marshalizer marshal.Marshalizer, log logger.Logger) gin.HandlerFunc {
	slots := make(chan struct{}, maxConcurrentLogSessions)
	upgrader := websocket.Upgrader{
		HandshakeTimeout: profileReadTimeout,
		CheckOrigin:      func(_ *http.Request) bool { return true },
	}

	return func(c *gin.Context) {
		if c.Request.ContentLength != 0 || len(c.Request.TransferEncoding) != 0 {
			// Bound the HTTP server's body drain after rejecting the upgrade.
			c.Header("Connection", "close")
			if err := http.NewResponseController(c.Writer).SetReadDeadline(time.Now()); err != nil {
				log.Error(err.Error())
				c.AbortWithStatus(http.StatusServiceUnavailable)
				return
			}
			c.AbortWithStatus(http.StatusBadRequest)
			return
		}

		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			shared.RespondWith(c, http.StatusTooManyRequests, nil, "too many log sessions", shared.ReturnCodeSystemBusy)
			return
		}

		conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
		if err != nil {
			log.Error(err.Error())
			return
		}
		defer func() { _ = conn.Close() }()

		sender, err := NewLogSender(marshalizer, conn, log)
		if err != nil {
			log.Error(err.Error())
			return
		}
		sender.StartSendingBlocking()
	}
}
