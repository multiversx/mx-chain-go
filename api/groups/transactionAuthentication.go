package groups

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strconv"

	"github.com/multiversx/mx-chain-core-go/data/transaction"
)

const (
	requestedSchemeField = "requestedSchemeID"
	requestedKeyField    = "requestedPublicKey"
	possessionField      = "possessionSignature"
)

var errTrailingTransactionData = errors.New("unexpected data after transaction request")

// A value field sees explicit null and repeated envelopes during JSON binding.
type authenticationField struct {
	value *transaction.FrontendAccountAuthentication
}

func decodeTransaction(body io.Reader) (transaction.FrontendTransaction, error) {
	decoder := json.NewDecoder(body)
	tx, err := decodeTransactionItem(decoder)
	if err != nil {
		return transaction.FrontendTransaction{}, err
	}
	if err = checkTransactionRequestEnd(decoder); err != nil {
		return transaction.FrontendTransaction{}, err
	}
	return tx, nil
}

func checkTransactionRequestEnd(decoder *json.Decoder) error {
	_, err := decoder.Token()
	if err == io.EOF {
		return nil
	}
	if err != nil {
		return err
	}
	return errTrailingTransactionData
}

func decodeTransactionItem(decoder *json.Decoder) (transaction.FrontendTransaction, error) {
	var input struct {
		transaction.FrontendTransaction
		Authentication authenticationField `json:"authentication"`
	}
	if err := decoder.Decode(&input); err != nil {
		return transaction.FrontendTransaction{}, err
	}
	input.FrontendTransaction.Authentication = input.Authentication.value
	return input.FrontendTransaction, nil
}

func (field *authenticationField) UnmarshalJSON(data []byte) error {
	if field.value != nil {
		return transaction.ErrInvalidAccountAuthentication
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return transaction.ErrInvalidAccountAuthentication
	}

	auth := &transaction.FrontendAccountAuthentication{}
	var version string
	fields := map[string]any{
		"formatVersion":      &auth.FormatVersion,
		"policyVersion":      &version,
		"schemeID":           &auth.SchemeID,
		"publicKey":          &auth.PublicKey,
		"operation":          &auth.Operation,
		requestedSchemeField: &auth.RequestedSchemeID,
		requestedKeyField:    &auth.RequestedPublicKey,
		possessionField:      &auth.PossessionSignature,
	}
	for decoder.More() {
		key, err := decoder.Token()
		name, ok := key.(string)
		if err != nil || !ok {
			return transaction.ErrInvalidAccountAuthentication
		}
		target := fields[name]
		if target == nil || decoder.Decode(target) != nil {
			return transaction.ErrInvalidAccountAuthentication
		}
		delete(fields, name)
	}

	if _, err = decoder.Token(); err != nil {
		return transaction.ErrInvalidAccountAuthentication
	}
	if auth.FormatVersion == 0 || auth.SchemeID == 0 || auth.PublicKey == "" || !validOperationFields(auth, fields) {
		return transaction.ErrInvalidAccountAuthentication
	}
	const maxUint64Digits = 20
	if version == "" || len(version) > maxUint64Digits || (len(version) > 1 && version[0] == '0') {
		return transaction.ErrInvalidAccountAuthentication
	}
	auth.PolicyVersion, err = strconv.ParseUint(version, 10, 64)
	if err != nil {
		return transaction.ErrInvalidAccountAuthentication
	}
	field.value = auth
	return nil
}

func validOperationFields(auth *transaction.FrontendAccountAuthentication, missing map[string]any) bool {
	switch auth.Operation {
	case transaction.AccountOperationNormal:
		return missing[requestedSchemeField] != nil && missing[requestedKeyField] != nil && missing[possessionField] != nil
	case transaction.AccountOperationUpdate:
		return auth.RequestedSchemeID != 0 && auth.RequestedPublicKey != "" && auth.PossessionSignature != ""
	default:
		return false
	}
}

func decodeAuthenticationBytes(input *transaction.FrontendAccountAuthentication) (*transaction.AccountAuthentication, error) {
	if input == nil {
		return nil, nil
	}

	publicKey, err := decodeBoundedHex(input.PublicKey, transaction.MaxAccountAuthenticationKeyBytes)
	if err != nil {
		return nil, err
	}
	requestedKey, err := decodeBoundedHex(input.RequestedPublicKey, transaction.MaxAccountAuthenticationKeyBytes)
	if err != nil {
		return nil, err
	}
	possession, err := decodeBoundedHex(input.PossessionSignature, transaction.MaxAccountAuthenticationSignatureBytes)
	if err != nil {
		return nil, err
	}
	return &transaction.AccountAuthentication{
		FormatVersion:       input.FormatVersion,
		PolicyVersion:       input.PolicyVersion,
		SchemeID:            input.SchemeID,
		PublicKey:           publicKey,
		Operation:           input.Operation,
		RequestedSchemeID:   input.RequestedSchemeID,
		RequestedPublicKey:  requestedKey,
		PossessionSignature: possession,
	}, nil
}

func decodeBoundedHex(value string, maxBytes int) ([]byte, error) {
	if value == "" {
		return nil, nil
	}
	if len(value) > hex.EncodedLen(maxBytes) || len(value)%2 != 0 {
		return nil, transaction.ErrInvalidAccountAuthentication
	}
	decoded, err := hex.DecodeString(value)
	if err != nil {
		return nil, transaction.ErrInvalidAccountAuthentication
	}
	return decoded, nil
}
