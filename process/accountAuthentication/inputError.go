package accountAuthentication

import (
	"errors"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	crypto "github.com/multiversx/mx-chain-crypto-go"
	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/process/economics"
	"github.com/multiversx/mx-chain-go/state"
)

// InputError returns the public rejection reason without exposing wrapped details.
func InputError(err error) error {
	for _, reason := range [...]error{
		transaction.ErrInvalidAccountAuthentication,
		ErrAuthenticationDisabled, ErrConfiguredKeyRequired, ErrUnsupportedAccount, ErrInvalidAuthority, ErrInvalidKeyUpdate,
		cryptoCommon.ErrInvalidAccountSignature, crypto.ErrEd25519InvalidSignature, crypto.ErrInvalidPublicKey,
		core.ErrInvalidTransactionVersion, process.ErrInvalidChainID, process.ErrInvalidSndAddr, process.ErrInvalidRcvAddr,
		process.ErrAccountNotFound, state.ErrAccountAddressIsReserved, process.ErrWrongTransaction, process.ErrInsufficientFunds,
		process.ErrGasPriceTooHigh, process.ErrInsufficientGasPriceInTx, process.ErrInsufficientGasLimitInTx,
		process.ErrMoreGasThanGasLimitPerBlock, process.ErrMoreGasThanGasLimitPerMiniBlockForSafeCrossShard,
		process.ErrTxValueOutOfBounds, process.ErrTxValueTooBig, economics.ErrAccountSignatureGasUnavailable,
	} {
		if errors.Is(err, reason) {
			return reason
		}
	}
	return nil
}
