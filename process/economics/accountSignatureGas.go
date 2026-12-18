package economics

import (
	"errors"
	"fmt"
	"math"
	"strconv"

	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-go/common"
	"github.com/multiversx/mx-chain-go/config"
)

var ErrInvalidAccountSignatureGasConfig = errors.New("invalid account signature gas configuration")
var ErrAccountSignatureGasUnavailable = errors.New("account signature gas unavailable")
var ErrAccountSignatureGasChanged = errors.New("account signature gas must remain fixed")
var ErrAccountSignatureGasOverflow = errors.New("account signature gas overflow")

func (ed *economicsData) CheckAccountSignatureGas(scheme uint32, firstEpoch, lastEpoch uint32) error {
	if firstEpoch > lastEpoch {
		return ErrAccountSignatureGasUnavailable
	}
	price := ed.getGasConfigForEpoch(firstEpoch).accountSignatureSurcharges[scheme]
	if price == 0 {
		return ErrAccountSignatureGasUnavailable
	}
	for _, gc := range ed.gasLimitSettings {
		if gc.gasLimitSettingEpoch <= firstEpoch || gc.gasLimitSettingEpoch > lastEpoch {
			continue
		}
		next := gc.accountSignatureSurcharges[scheme]
		if next == 0 {
			return ErrAccountSignatureGasUnavailable
		}
		if next != price {
			return ErrAccountSignatureGasChanged
		}
	}
	return nil
}

func validateAccountSignatureGasEpochs(settings []config.GasLimitSetting) error {
	hasPrices := false
	for _, entry := range settings {
		hasPrices = hasPrices || len(entry.AccountSignatureSurcharges) != 0
	}
	if !hasPrices {
		return nil
	}
	if len(settings) > config.MaxAccountSignatureSchedules {
		return fmt.Errorf("%w: at most %d gas schedule entries are allowed", ErrInvalidAccountSignatureGasConfig, config.MaxAccountSignatureSchedules)
	}
	seen := make(map[uint32]bool, len(settings))
	for _, entry := range settings {
		if seen[entry.EnableEpoch] {
			return fmt.Errorf("%w: duplicate gas schedule epoch %d", ErrInvalidAccountSignatureGasConfig, entry.EnableEpoch)
		}
		seen[entry.EnableEpoch] = true
	}
	if !seen[0] {
		return fmt.Errorf("%w: missing epoch-zero gas baseline", ErrInvalidAccountSignatureGasConfig)
	}
	return nil
}

func parseAccountSignatureSurcharges(entries []config.AccountSignatureSurcharge, gc *gasConfig) (map[uint32]uint64, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	if len(entries) > config.MaxAccountSchemeTransitions+1 {
		return nil, fmt.Errorf("%w: at most %d signature surcharges are allowed", ErrInvalidAccountSignatureGasConfig, config.MaxAccountSchemeTransitions+1)
	}
	prices := make(map[uint32]uint64, len(entries))
	maxGas := min(gc.maxGasLimitPerTx, gc.maxGasLimitPerBlock, gc.maxGasLimitPerMiniBlock, gc.maxGasLimitPerMetaBlock, gc.maxGasLimitPerMetaMiniBlock)
	for _, entry := range entries {
		gas, err := strconv.ParseUint(entry.ExtraGas, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%w: scheme %d surcharge must be an unsigned 64-bit integer", ErrInvalidAccountSignatureGasConfig, entry.SchemeID)
		}
		if entry.SchemeID == 0 {
			return nil, fmt.Errorf("%w: scheme ID must be nonzero", ErrInvalidAccountSignatureGasConfig)
		}
		if gas == 0 {
			return nil, fmt.Errorf("%w: scheme %d surcharge must be nonzero", ErrInvalidAccountSignatureGasConfig, entry.SchemeID)
		}
		if prices[entry.SchemeID] != 0 {
			return nil, fmt.Errorf("%w: duplicate surcharge for scheme %d", ErrInvalidAccountSignatureGasConfig, entry.SchemeID)
		}
		// Two signature charges and the base cost must fit a key update.
		if gas > (maxGas-gc.minGasLimit)/2 {
			return nil, fmt.Errorf("%w: scheme %d surcharge exceeds the key-update gas budget", ErrInvalidAccountSignatureGasConfig, entry.SchemeID)
		}
		prices[entry.SchemeID] = gas
	}
	return prices, nil
}

func (ed *economicsData) accountAuthenticationGasLimit(tx *transaction.Transaction, epoch uint32) (uint64, error) {
	if !ed.enableEpochsHandler.IsFlagEnabledInEpoch(common.AccountKeyRegistrationFlag, epoch) {
		return 0, ErrAccountSignatureGasUnavailable
	}
	auth := tx.Authentication
	gc := ed.getGasConfigForEpoch(epoch)
	surcharge := gc.accountSignatureSurcharges[auth.SchemeID]
	if surcharge == 0 {
		return 0, ErrAccountSignatureGasUnavailable
	}
	switch auth.Operation {
	case transaction.AccountOperationNormal:
	case transaction.AccountOperationUpdate:
		possessionGas := gc.accountSignatureSurcharges[auth.RequestedSchemeID]
		if possessionGas == 0 {
			return 0, ErrAccountSignatureGasUnavailable
		}
		surcharge += possessionGas
	default:
		return 0, transaction.ErrInvalidAccountAuthentication
	}
	dataLen := uint64(len(tx.Data))
	if dataLen != 0 && ed.gasPerDataByte > (math.MaxUint64-gc.minGasLimit)/dataLen {
		return 0, ErrAccountSignatureGasOverflow
	}
	gas := gc.minGasLimit + dataLen*ed.gasPerDataByte
	if surcharge > math.MaxUint64-gas {
		return 0, ErrAccountSignatureGasOverflow
	}
	return gas + surcharge, nil
}
