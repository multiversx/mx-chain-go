package groups

import (
	"encoding/json"
	stderrors "errors"
	"fmt"
	"io"
	"net/http"

	"github.com/multiversx/mx-chain-core-go/data/transaction"
)

var (
	errTooManyTransactionsInBatch = stderrors.New("too many transactions in the request")
	errNotATransactionsArray      = stderrors.New("request body must be a JSON array of transactions")
)

// decodeSendMultipleTransactions decodes the send-multiple request body one element at a time, rejecting the
// batch as soon as it exceeds maxTransactions (0 means unlimited). Memory is therefore bounded by the element limit,
// not by the size of the array in the request. It returns the HTTP status code to use when err is not nil.
func decodeSendMultipleTransactions(body io.Reader, maxTransactions uint32) ([]transaction.FrontendTransaction, int, error) {
	decoder := json.NewDecoder(body)

	token, err := decoder.Token()
	if err != nil {
		return nil, statusForDecodeError(err), err
	}
	if delim, ok := token.(json.Delim); !ok || delim != '[' {
		return nil, http.StatusBadRequest, errNotATransactionsArray
	}

	var ftxs []transaction.FrontendTransaction
	for decoder.More() {
		if maxTransactions > 0 && uint64(len(ftxs)) >= uint64(maxTransactions) {
			return nil, http.StatusBadRequest, fmt.Errorf("%w: maximum is %d", errTooManyTransactionsInBatch, maxTransactions)
		}

		var ftx transaction.FrontendTransaction
		err = decoder.Decode(&ftx)
		if err != nil {
			return nil, statusForDecodeError(err), err
		}
		ftxs = append(ftxs, ftx)
	}

	// consume the closing bracket so that a truncated body is reported as an error
	token, err = decoder.Token()
	if err != nil {
		return nil, statusForDecodeError(err), err
	}
	if delim, ok := token.(json.Delim); !ok || delim != ']' {
		return nil, http.StatusBadRequest, errNotATransactionsArray
	}

	return ftxs, http.StatusOK, nil
}

func statusForDecodeError(err error) int {
	var maxBytesErr *http.MaxBytesError
	if stderrors.As(err, &maxBytesErr) {
		return http.StatusRequestEntityTooLarge
	}

	return http.StatusBadRequest
}
