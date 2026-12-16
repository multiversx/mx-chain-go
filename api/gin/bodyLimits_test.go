package gin

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	ginFramework "github.com/gin-gonic/gin"
	apiErrors "github.com/multiversx/mx-chain-go/api/errors"
	"github.com/multiversx/mx-chain-go/api/shared"
	"github.com/stretchr/testify/require"
)

const (
	bodyLimitTestPath    = "/body"
	sendMultipleTestPath = "/transaction/send-multiple"
)

type countedRequestBody struct {
	io.Reader
	bytesRead int
}

func (body *countedRequestBody) Read(data []byte) (int, error) {
	n, err := body.Reader.Read(data)
	body.bytesRead += n
	return n, err
}

func (body *countedRequestBody) Close() error { return nil }

func TestWebServer_BodyLimitsApplyBeforeBuffering(t *testing.T) {
	for _, tc := range []struct {
		name           string
		antiflood      bool
		globalLimit    uint32
		batchLimit     uint32
		path           string
		effectiveLimit int
	}{
		{"global", true, 1024, 0, bodyLimitTestPath, 1024},
		{"batch without global cap", true, 0, 1024, sendMultipleTestPath, 1024},
		{"batch without antiflood", false, 512, 1024, sendMultipleTestPath, 1024},
		{"global is tighter", true, 512, 1024, sendMultipleTestPath, 512},
		{"batch is tighter", true, 2048, 1024, sendMultipleTestPath, 1024},
		{"batch cap does not affect other routes", true, 0, 64, bodyLimitTestPath, 0},
		{"disabled global cap", false, 64, 0, bodyLimitTestPath, 0},
	} {
		for _, declaredLength := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/declared=%t", tc.name, declaredLength), func(t *testing.T) {
				t.Parallel()
				args := createMockArgsNewWebServer()
				args.ApiConfig.Logging.LoggingEnabled = false
				args.AntiFloodConfig.WebServerAntifloodEnabled = tc.antiflood
				args.AntiFloodConfig.MaxRequestBodySizeInBytes = tc.globalLimit
				args.AntiFloodConfig.MaxSendMultipleBodyBytes = tc.batchLimit
				args.AntiFloodConfig.TransferLimits.BufferedRequestBodiesMaxBytes = 8192
				ws, err := NewGinWebServerHandler(args)
				require.NoError(t, err)
				processors, err := ws.createMiddlewareLimiters()
				require.NoError(t, err)
				if ws.cancelFunc != nil {
					t.Cleanup(ws.cancelFunc)
				}
				engine := ginFramework.New()
				for _, processor := range processors {
					engine.Use(processor.MiddlewareHandlerFunc())
				}
				engine.POST(tc.path, func(c *ginFramework.Context) {
					_, readErr := io.ReadAll(c.Request.Body)
					if readErr != nil {
						shared.RespondWithValidationError(c, apiErrors.ErrValidation, readErr)
						return
					}
					c.Status(http.StatusOK)
				})
				size := 32 * 1024
				if tc.effectiveLimit == 0 {
					size = 512
				}
				body := &countedRequestBody{Reader: strings.NewReader(strings.Repeat("x", size))}
				request := httptest.NewRequest(http.MethodPost, tc.path, body)
				request.ContentLength = -1
				if declaredLength {
					request.ContentLength = int64(size)
				}
				response := httptest.NewRecorder()
				engine.ServeHTTP(response, request)
				if tc.effectiveLimit == 0 {
					require.Equal(t, http.StatusOK, response.Code)
					require.Equal(t, size, body.bytesRead)
					return
				}
				require.Equal(t, http.StatusRequestEntityTooLarge, response.Code)
				if declaredLength {
					require.Zero(t, body.bytesRead)
				} else {
					require.Equal(t, tc.effectiveLimit+1, body.bytesRead)
				}
			})
		}
	}
}

func TestWebServer_DeclaredOversizedUploadDoesNotWaitForBody(t *testing.T) {
	for _, antiflood := range []bool{true, false} {
		t.Run(fmt.Sprint(antiflood), func(t *testing.T) {
			t.Parallel()
			args := createMockArgsNewWebServer()
			args.AntiFloodConfig.WebServerAntifloodEnabled = antiflood
			args.AntiFloodConfig.MaxRequestBodySizeInBytes = 32
			if !antiflood {
				args.AntiFloodConfig.MaxSendMultipleBodyBytes = 32
			}
			path := sendMultipleTestPath
			server := newBodyTimeoutServerWithArgs(t, args, 5*time.Second, func(engine *ginFramework.Engine) {
				engine.POST(path, func(c *ginFramework.Context) { c.Status(http.StatusOK) })
			})
			conn, err := net.DialTimeout("tcp", server.Listener.Addr().String(), time.Second)
			require.NoError(t, err)
			defer func() { _ = conn.Close() }()
			require.NoError(t, conn.SetDeadline(time.Now().Add(2*time.Second)))
			_, err = fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: localhost\r\nContent-Length: 33\r\n\r\n", path)
			require.NoError(t, err)
			response, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodPost})
			require.NoError(t, err)
			defer func() { _ = response.Body.Close() }()
			require.Equal(t, http.StatusRequestEntityTooLarge, response.StatusCode)
			require.True(t, response.Close)
			_, err = io.Copy(io.Discard, response.Body)
			require.NoError(t, err)
		})
	}
}
