package accountAuthentication

import (
	"errors"
	"fmt"
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	crypto "github.com/multiversx/mx-chain-crypto-go"
	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/economics"
	"github.com/multiversx/mx-chain-go/state"
	"github.com/stretchr/testify/require"
)

func TestAccountInputError(t *testing.T) {
	t.Parallel()

	for _, reason := range []error{
		transaction.ErrInvalidAccountAuthentication, ErrInvalidAuthority, ErrConfiguredKeyRequired,
		cryptoCommon.ErrInvalidAccountSignature, crypto.ErrEd25519InvalidSignature, crypto.ErrInvalidPublicKey,
		core.ErrInvalidTransactionVersion, process.ErrInvalidChainID, process.ErrAccountNotFound,
		process.ErrInsufficientGasLimitInTx, economics.ErrAccountSignatureGasUnavailable, state.ErrAccountAddressIsReserved,
	} {
		require.Equal(t, reason, InputError(fmt.Errorf("private details: %w", reason)))
	}
	for _, err := range []error{
		nil, errors.New(ErrInvalidAuthority.Error()), ErrInvalidDependencies, crypto.ErrNilPublicKey,
		process.ErrNilEconomicsData, process.ErrWrongTypeAssertion, economics.ErrAccountSignatureGasOverflow,
	} {
		require.Nil(t, InputError(err))
	}
}
