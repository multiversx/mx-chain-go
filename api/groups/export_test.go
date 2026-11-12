package groups

import (
	"testing"
	"time"

	"github.com/multiversx/mx-chain-go/process"
	"github.com/stretchr/testify/require"
)

// ExecManualTrigger -
const ExecManualTrigger = execManualTrigger

// ExecBroadcastTrigger -
const ExecBroadcastTrigger = execBroadcastTrigger

// CreateSCQuery -
func (vvg *vmValuesGroup) CreateSCQuery(request *VMValueRequest) (*process.SCQuery, error) {
	return vvg.createSCQuery(request)
}

// VmValuesFacadeHandler exported the vm values facade handler interface for testing purposes
type VmValuesFacadeHandler interface {
	vmValuesFacadeHandler
}

// SetTxPoolResponseWriteTimeout -
func (tg *transactionGroup) SetTxPoolResponseWriteTimeout(timeout time.Duration) {
	tg.txPoolResponseWriteTimeout = timeout
}

// AwaitValue fails the test if ch yields nothing within 5 seconds
func AwaitValue[T any](t *testing.T, ch <-chan T) T {
	select {
	case value := <-ch:
		return value
	case <-time.After(5 * time.Second):
		require.Fail(t, "timed out waiting for a value")
		var zero T
		return zero
	}
}
