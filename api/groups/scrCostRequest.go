package groups

import (
	"encoding/json"
	"fmt"
	"math/big"

	"github.com/gin-gonic/gin"
	"github.com/multiversx/mx-chain-core-go/data/smartContractResult"
	apiErrors "github.com/multiversx/mx-chain-go/api/errors"
)

// scrCostRequest is the body of the SCR cost request. Value and RelayedValue are decoded as json.Number, which keeps
// the literal as text, so their length can be checked before it is converted to a big.Int. The outer fields shadow
// the embedded ones with the same JSON names.
type scrCostRequest struct {
	smartContractResult.SmartContractResult
	Value        json.Number `json:"value"`
	RelayedValue json.Number `json:"relayedValue"`
}

// decodeSCRCostRequest binds the request body and converts it into a smart contract result
func decodeSCRCostRequest(c *gin.Context) (*smartContractResult.SmartContractResult, error) {
	var request scrCostRequest
	err := c.ShouldBindJSON(&request)
	if err != nil {
		return nil, err
	}

	return request.toSmartContractResult()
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
	if len(num) > maxNumericValueLength {
		return nil, apiErrors.ErrNumericValueTooLong
	}

	value, ok := new(big.Int).SetString(string(num), 10)
	if !ok {
		return nil, apiErrors.ErrInvalidNumericValue
	}

	return value, nil
}
