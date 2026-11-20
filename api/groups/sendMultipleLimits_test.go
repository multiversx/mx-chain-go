package groups_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	dataTx "github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-go/api/groups"
	"github.com/multiversx/mx-chain-go/api/mock"
	"github.com/multiversx/mx-chain-go/node/external"
	"github.com/stretchr/testify/require"
)

// maxSendMultipleTransactions mirrors the limit enforced by the send-multiple handler
const maxSendMultipleTransactions = 100

// maxSendMultipleBodyBytes mirrors the body limit enforced by the send-multiple handler
const maxSendMultipleBodyBytes = 16 << 20

// postSendMultiple posts the body to /transaction/send-multiple and returns the response together with the number
// of transactions the handler tried to create
func postSendMultiple(t *testing.T, body string) (*httptest.ResponseRecorder, int) {
	createCalls := 0
	facade := &mock.FacadeStub{
		CreateTransactionHandler: func(_ *external.ArgsCreateTransaction) (*dataTx.Transaction, []byte, error) {
			createCalls++
			return &dataTx.Transaction{}, []byte("hash"), nil
		},
		ValidateTransactionHandler: func(_ *dataTx.Transaction) error {
			return nil
		},
		SendBulkTransactionsHandler: func(txs []*dataTx.Transaction) (uint64, error) {
			return uint64(len(txs)), nil
		},
	}

	transactionGroup, err := groups.NewTransactionGroup(facade, groups.SendMultipleLimits{
		MaxTransactions: maxSendMultipleTransactions,
		MaxBodyBytes:    maxSendMultipleBodyBytes,
	})
	require.NoError(t, err)

	ws := startWebServer(transactionGroup, "transaction", getTransactionRoutesConfig())
	req, _ := http.NewRequest(http.MethodPost, "/transaction/send-multiple", strings.NewReader(body))
	resp := httptest.NewRecorder()
	ws.ServeHTTP(resp, req)

	return resp, createCalls
}

func TestTransactionGroup_sendMultipleTransactions_BatchLimits(t *testing.T) {
	t.Parallel()

	t.Run("batch at the maximum size is accepted", func(t *testing.T) {
		t.Parallel()

		body := "[" + strings.TrimSuffix(strings.Repeat("{},", maxSendMultipleTransactions), ",") + "]"
		resp, createCalls := postSendMultiple(t, body)

		require.Equal(t, http.StatusOK, resp.Code)
		require.Equal(t, maxSendMultipleTransactions, createCalls)
	})

	t.Run("batch above the maximum size is rejected before any transaction is created", func(t *testing.T) {
		t.Parallel()

		body := "[" + strings.TrimSuffix(strings.Repeat("{},", maxSendMultipleTransactions+1), ",") + "]"
		resp, createCalls := postSendMultiple(t, body)

		require.Equal(t, http.StatusBadRequest, resp.Code)
		require.Equal(t, 0, createCalls)
	})

	t.Run("body above the size limit is rejected with 413", func(t *testing.T) {
		t.Parallel()

		body := "[" + strings.Repeat(" ", maxSendMultipleBodyBytes) + "]"
		resp, createCalls := postSendMultiple(t, body)

		require.Equal(t, http.StatusRequestEntityTooLarge, resp.Code)
		require.Equal(t, 0, createCalls)
	})

	t.Run("empty array is accepted with no transactions", func(t *testing.T) {
		t.Parallel()

		resp, createCalls := postSendMultiple(t, "[]")

		require.Equal(t, http.StatusOK, resp.Code)
		require.Equal(t, 0, createCalls)
	})

	t.Run("body that is not an array is rejected", func(t *testing.T) {
		t.Parallel()

		resp, createCalls := postSendMultiple(t, "{}")

		require.Equal(t, http.StatusBadRequest, resp.Code)
		require.Equal(t, 0, createCalls)
	})

	t.Run("truncated array is rejected", func(t *testing.T) {
		t.Parallel()

		resp, createCalls := postSendMultiple(t, "[{}")

		require.Equal(t, http.StatusBadRequest, resp.Code)
		require.Equal(t, 0, createCalls)
	})
}
