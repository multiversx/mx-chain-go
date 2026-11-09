package groups

import (
	"encoding/json"
	"fmt"
	"math/big"

	"github.com/multiversx/mx-chain-core-go/data/smartContractResult"
	apiErrors "github.com/multiversx/mx-chain-go/api/errors"
)

// maxSCRNumericDigits is the maximum number of decimal digits of the value and relayedValue fields. EGLD amounts
// have at most 27 digits (the genesis supply has 26), so longer literals are rejected before any big.Int conversion
const maxSCRNumericDigits = 40

// scrCostRequest is the body of the SCR cost request. Value and RelayedValue are decoded as json.Number, which keeps
// the literal as text, so their length can be checked before it is converted to a big.Int. The outer fields shadow
// the embedded ones with the same JSON names.
type scrCostRequest struct {
	smartContractResult.SmartContractResult
	Value        json.Number `json:"value"`
	RelayedValue json.Number `json:"relayedValue"`
}

// toSmartContractResult converts the request into a smart contract result, parsing the numeric fields only after
// checking their length
func (r *scrCostRequest) toSmartContractResult() (*smartContractResult.SmartContractResult, error) {
	scr := r.SmartContractResult

	value, err := parseSCRNumericField(r.Value)
	if err != nil {
		return nil, fmt.Errorf("value: %w", err)
	}
	relayedValue, err := parseSCRNumericField(r.RelayedValue)
	if err != nil {
		return nil, fmt.Errorf("relayedValue: %w", err)
	}

	scr.Value = value
	scr.RelayedValue = relayedValue

	return &scr, nil
}

// parseSCRNumericField returns nil for an absent or null field, as the previous decoding did
func parseSCRNumericField(num json.Number) (*big.Int, error) {
	if num == "" {
		return nil, nil
	}
	if len(num) > maxSCRNumericDigits {
		return nil, apiErrors.ErrNumericValueTooLong
	}

	value, ok := new(big.Int).SetString(string(num), 10)
	if !ok {
		return nil, apiErrors.ErrInvalidNumericValue
	}

	return value, nil
}
