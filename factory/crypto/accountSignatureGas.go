package crypto

import (
	"fmt"
	"math"

	"github.com/multiversx/mx-chain-core-go/core/check"
	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/process"
)

type accountSignatureGasChecker interface {
	CheckAccountSignatureGas(scheme uint32, firstEpoch, lastEpoch uint32) error
}

func (r *accountSignatureRegistry) checkGasConfiguration(cfg config.EnableEpochs, economics process.EconomicsDataHandler) error {
	if cfg.AccountKeyRegistrationEnableEpoch == config.AccountAuthenticationDisabledEpoch {
		return nil
	}
	checker, ok := economics.(accountSignatureGasChecker)
	if check.IfNil(economics) || !ok {
		return fmt.Errorf("%w: missing account signature gas checker", ErrInvalidAccountSignatureConfig)
	}
	err := checker.CheckAccountSignatureGas(uint32(cryptoCommon.AccountEd25519ApprovalScheme), cfg.AccountKeyRegistrationEnableEpoch, cfg.AccountConfiguredKeyEnforceEpoch-1)
	if err != nil {
		return fmt.Errorf("%w: implicit Ed25519 approval: %w", ErrInvalidAccountSignatureConfig, err)
	}
	checked := make(map[cryptoCommon.SignatureSchemeID]bool)
	for i, entry := range r.schedule {
		first := max(entry.epoch, cfg.AccountKeyRegistrationEnableEpoch)
		last := uint32(math.MaxUint32)
		if i+1 < len(r.schedule) {
			last = r.schedule[i+1].epoch - 1
		}
		if first > last {
			continue
		}
		for _, scheme := range entry.schemes {
			if checked[scheme] {
				continue
			}
			checked[scheme] = true
			if err = checker.CheckAccountSignatureGas(uint32(scheme), first, math.MaxUint32); err != nil {
				return fmt.Errorf("%w: scheme %d epochs %d..%d: %w", ErrInvalidAccountSignatureConfig, scheme, first, uint32(math.MaxUint32), err)
			}
		}
	}
	return nil
}
