//go:build accountcryptotest

package node_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/multiversx/mx-chain-core-go/data"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	apiErrors "github.com/multiversx/mx-chain-go/api/errors"
	"github.com/multiversx/mx-chain-go/api/groups"
	apiMock "github.com/multiversx/mx-chain-go/api/mock"
	"github.com/multiversx/mx-chain-go/api/shared"
	"github.com/multiversx/mx-chain-go/common/holders"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/process"
	txSimData "github.com/multiversx/mx-chain-go/process/transactionEvaluator/data"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/multiversx/mx-chain-go/testscommon/economicsmocks"
	"github.com/stretchr/testify/require"
)

func (f *admissionFixture) requestBody(t *testing.T, tx *transaction.Transaction) []byte {
	t.Helper()
	sender, err := f.components.AddressPubKeyConverter().Encode(tx.SndAddr)
	require.NoError(t, err)
	receiver, err := f.components.AddressPubKeyConverter().Encode(tx.RcvAddr)
	require.NoError(t, err)
	request := transaction.FrontendTransaction{
		Nonce: tx.Nonce, Value: tx.Value.String(), Sender: sender, Receiver: receiver,
		GasPrice: tx.GasPrice, GasLimit: tx.GasLimit, Data: tx.Data, ChainID: string(tx.ChainID), Version: tx.Version,
		Signature: hex.EncodeToString(tx.Signature),
	}
	if auth := tx.Authentication; auth != nil {
		request.Authentication = &transaction.FrontendAccountAuthentication{
			FormatVersion: auth.FormatVersion, Operation: auth.Operation,
			SchemeID: auth.SchemeID, PublicKey: hex.EncodeToString(auth.PublicKey),
			RequestedSchemeID: auth.RequestedSchemeID, RequestedPublicKey: hex.EncodeToString(auth.RequestedPublicKey),
			PossessionSignature: hex.EncodeToString(auth.PossessionSignature),
		}
	}
	body, err := json.Marshal(request)
	require.NoError(t, err)
	return body
}

func (f *admissionFixture) legacySpend(t *testing.T, key ed25519.PrivateKey) *transaction.Transaction {
	t.Helper()
	tx := *f.registration
	tx.Authentication = nil
	tx.Signature = nil
	tx.SndAddr = key.Public().(ed25519.PublicKey)
	message, err := tx.GetDataForSigning(f.components.AddressPubKeyConverter(), f.components.TxMarshalizer(), f.components.TxSignHasher())
	require.NoError(t, err)
	tx.Signature = ed25519.Sign(key, message)
	return &tx
}

func (f *admissionFixture) transactionEndpoint(t *testing.T) func(string, []byte, int, *transaction.Transaction) string {
	t.Helper()
	var dispatched []*transaction.Transaction
	facade := &apiMock.FacadeStub{
		CreateTransactionHandler:                f.node.CreateTransaction,
		ValidateTransactionHandler:              f.node.ValidateTransaction,
		ValidateTransactionForSimulationHandler: f.node.ValidateTransactionForSimulation,
		SendBulkTransactionsHandler: func(txs []*transaction.Transaction) (uint64, error) {
			dispatched = append(dispatched, txs...)
			return uint64(len(txs)), nil
		},
		ComputeTransactionGasLimitHandler: func(tx *transaction.Transaction) (*transaction.CostResponse, error) {
			dispatched = append(dispatched, tx)
			return &transaction.CostResponse{GasUnits: tx.GasLimit}, nil
		},
		SimulateTransactionExecutionHandler: func(tx *transaction.Transaction) (*txSimData.SimulationResultsWithVMOutput, error) {
			dispatched = append(dispatched, tx)
			return &txSimData.SimulationResultsWithVMOutput{}, nil
		},
	}
	group, err := groups.NewTransactionGroup(facade, groups.SendMultipleLimits{MaxTransactions: 3})
	require.NoError(t, err)
	router := gin.New()
	group.RegisterRoutes(router.Group("/transaction"), config.ApiRoutesConfig{APIPackages: map[string]config.APIPackageConfig{
		"transaction": {Routes: []config.RouteConfig{{Name: "/send", Open: true}, {Name: "/send-multiple", Open: true}, {Name: "/cost", Open: true}, {Name: "/simulate", Open: true}}},
	}})
	return func(path string, body []byte, status int, expected *transaction.Transaction) string {
		t.Helper()
		dispatched = nil
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/transaction/"+path, bytes.NewReader(body)))
		require.Equal(t, status, response.Code, "%s at epoch %d: %s", path, f.epoch, response.Body.String())
		if expected == nil {
			require.Empty(t, dispatched)
			return response.Body.String()
		}
		require.Len(t, dispatched, 1)
		want, err := expected.Marshal()
		require.NoError(t, err)
		got, err := dispatched[0].Marshal()
		require.NoError(t, err)
		require.Equal(t, want, got)
		if path != "cost" {
			digest := sha256.Sum256(want)
			require.Contains(t, response.Body.String(), hex.EncodeToString(digest[:]))
		}
		return response.Body.String()
	}
}

func TestNodeAccountAuthenticationREST(t *testing.T) {
	t.Run("secp256k1", func(t *testing.T) { testAccountREST(t, secpAdmissionKey(1), secpAdmissionKey(2)) })
	t.Run("MLDSA44", func(t *testing.T) { testAccountREST(t, mlDSA44AdmissionKey(t), mlDSA44AdmissionKey(t)) })
}

func testAccountREST(t *testing.T, key, second *admissionKey) {
	f := newAdmissionFixture(t, key)
	post := f.transactionEndpoint(t)
	check := func(tx *transaction.Transaction, accepted bool) {
		t.Helper()
		body := f.requestBody(t, tx)
		for _, path := range []string{"send", "cost", "simulate?checkSignature=false"} {
			if accepted {
				post(path, body, http.StatusOK, tx)
			} else {
				post(path, body, http.StatusBadRequest, nil)
			}
		}
	}

	check(f.registration, false)
	f.epoch = 10
	check(f.registration, true)
	wrongChain := *f.registration
	wrongChain.ChainID = []byte("other")
	check(&wrongChain, false)
	wrongChain.ChainID = nil
	check(&wrongChain, false)
	f.shard.SelfShardId = 1
	check(f.registration, false)
	f.shard.SelfShardId = 0
	f.lookupErr = state.ErrAccNotFound
	check(f.registration, false)
	f.lookupErr = nil
	for _, signature := range [][]byte{f.registration.Signature, f.registration.Authentication.PossessionSignature} {
		signature[0] ^= 1
		check(f.registration, false)
		signature[0] ^= 1
	}
	f.installKey(t)
	check(f.registration, false)
	f.epoch = 19
	registered := f.legacySpend(t, f.legacy)
	unregistered := f.legacySpend(t, f.unregistered)
	check(registered, true)
	check(unregistered, true)
	duplicate := f.signedTransaction(t, nil, second)
	check(duplicate, false)
	spend := f.signedTransaction(t, key, nil)
	check(spend, false)
	f.epoch = 20
	for _, legacy := range []*transaction.Transaction{registered, unregistered} {
		body := f.requestBody(t, legacy)
		post("send", body, http.StatusBadRequest, nil)
		post("simulate?checkSignature=false", body, http.StatusBadRequest, nil)
	}
	check(duplicate, false)
	check(spend, true)
	spend.Signature[0] ^= 1
	check(spend, false)
	spend.Signature[0] ^= 1
	wrong := f.signedTransaction(t, second, nil)
	check(wrong, false)
	check(f.signedTransaction(t, key, second), false)
	oldBody := f.requestBody(t, wrong)
	newBody := f.requestBody(t, spend)
	badHex := bytes.Replace(newBody, []byte(`"publicKey":"`), []byte(`"publicKey":"zz`), 1)
	batch := func(items ...[]byte) []byte {
		return bytes.Join([][]byte{[]byte("["), bytes.Join(items, []byte(",")), []byte("]")}, nil)
	}
	result := post("send-multiple", batch(oldBody, badHex, newBody), http.StatusOK, spend)
	require.Contains(t, result, `"txsHashes":{"2":`)
	post("send-multiple", batch(newBody, []byte(`{"authentication":null}`)), http.StatusBadRequest, nil)
	post("send-multiple", batch(oldBody, badHex), http.StatusBadRequest, nil)
}

func TestNodeAccountAuthenticationRESTErrors(t *testing.T) {
	f := newAdmissionFixture(t, secpAdmissionKey(1))
	f.epoch = 10
	post := f.transactionEndpoint(t)
	body := f.requestBody(t, f.registration)
	check := func(status int) {
		t.Helper()
		for _, path := range []string{"send", "cost", "simulate", "send-multiple"} {
			payload := body
			if path == "send-multiple" {
				payload = []byte("[" + string(body) + "]")
			}
			response := post(path, payload, status, nil)
			require.NotContains(t, response, "private storage error")
			require.NotContains(t, response, "private fee error")
			require.NotContains(t, response, hex.EncodeToString(f.registration.Signature))
			if status == http.StatusInternalServerError {
				var result shared.GenericAPIResponse
				require.NoError(t, json.Unmarshal([]byte(response), &result))
				require.Equal(t, shared.ReturnCodeInternalError, result.Code)
				require.Equal(t, apiErrors.ErrTxGenerationFailed.Error(), result.Error)
				require.Nil(t, result.Data)
			}
		}
	}
	f.lookupErr = state.NewErrAccountNotFoundAtBlock(holders.NewBlockInfo(nil, 0, nil))
	check(http.StatusBadRequest)
	f.lookupErr = fmt.Errorf("private storage error: %w", state.ErrAccountAddressIsReserved)
	check(http.StatusBadRequest)
	f.lookupErr = errors.New("private storage error")
	require.ErrorIs(t, f.node.ValidateTransaction(f.registration), f.lookupErr)
	check(http.StatusInternalServerError)
	f.lookupErr = nil
	feeErr := errors.New("private fee error")
	f.components.APIEconomicsHandler = &economicsmocks.EconomicsHandlerMock{
		CheckValidityTxValuesCalled: func(data.TransactionWithFeeHandler) error { return feeErr },
	}
	require.ErrorIs(t, f.node.ValidateTransaction(f.registration), feeErr)
	require.NotErrorIs(t, f.node.ValidateTransactionForSimulation(f.registration, true), transaction.ErrInvalidAccountAuthentication)
	check(http.StatusInternalServerError)
	feeChecks := 0
	f.components.APIEconomicsHandler = &economicsmocks.EconomicsHandlerMock{
		CheckValidityTxValuesCalled: func(data.TransactionWithFeeHandler) error {
			feeChecks++
			if feeChecks%2 == 0 {
				return feeErr
			}
			return nil
		},
	}
	check(http.StatusInternalServerError)
	feeErr = fmt.Errorf("private fee error: %w", process.ErrInsufficientGasLimitInTx)
	check(http.StatusBadRequest)
	f.components.APIEconomicsHandler = &economicsmocks.EconomicsHandlerMock{}
	f.components.Hash = nil
	check(http.StatusInternalServerError)
}
