package groups

import (
	"encoding/json"
	stderrors "errors"
	"fmt"
	"io"
	"net/http"

	"github.com/multiversx/mx-chain-core-go/data/transaction"
)

// defaultSendMultipleCapacity bounds the initial allocation, so that a large limit does not preallocate memory for
// transactions that were never sent
const defaultSendMultipleCapacity = 64

var (
	errTooManyTransactionsInBatch = stderrors.New("too many transactions in the request")
	errNotATransactionsArray      = stderrors.New("request body must be a JSON array of transactions")
)

// decodeSendMultipleTransactions decodes the send-multiple request body one element at a time, rejecting the
// batch as soon as it exceeds maxTransactions (0 means unlimited). Memory is therefore bounded by the element limit,
// not by the size of the array in the request.
func decodeSendMultipleTransactions(body io.Reader, maxTransactions uint32) ([]transaction.FrontendTransaction, error) {
	decoder := json.NewDecoder(body)

	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := token.(json.Delim); !ok || delim != '[' {
		return nil, errNotATransactionsArray
	}

	ftxs := make([]transaction.FrontendTransaction, 0, initialSendMultipleCapacity(maxTransactions))
	for decoder.More() {
		if maxTransactions > 0 && len(ftxs) >= int(maxTransactions) {
			return nil, fmt.Errorf("%w: maximum is %d", errTooManyTransactionsInBatch, maxTransactions)
		}

		var ftx transaction.FrontendTransaction
		err = decoder.Decode(&ftx)
		if err != nil {
			return nil, err
		}
		ftxs = append(ftxs, ftx)
	}

	// consume the closing bracket so that a truncated body is reported as an error. Once More() returned false,
	// Token() either returns the closing bracket or an error
	_, err = decoder.Token()
	if err != nil {
		return nil, err
	}

	return ftxs, nil
}

func initialSendMultipleCapacity(maxTransactions uint32) int {
	if maxTransactions == 0 {
		return defaultSendMultipleCapacity
	}

	return int(min(maxTransactions, defaultSendMultipleCapacity))
}

func statusForDecodeError(err error) int {
	var maxBytesErr *http.MaxBytesError
	if stderrors.As(err, &maxBytesErr) {
		return http.StatusRequestEntityTooLarge
	}

	return http.StatusBadRequest
}
