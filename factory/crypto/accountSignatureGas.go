package crypto

import (
	"fmt"
	"math"

	"github.com/multiversx/mx-chain-core-go/core/check"
	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/process"
)

type accountSignatureGasChecker interface {
	CheckAccountSignatureGas(scheme uint32, firstEpoch, lastEpoch uint32) error
}

func (r *accountSignatureRegistry) checkGasConfiguration(economics process.EconomicsDataHandler) error {
	if len(r.schedule) == 0 {
		return nil
	}
	checker, ok := economics.(accountSignatureGasChecker)
	if check.IfNil(economics) || !ok {
		return fmt.Errorf("%w: missing account signature gas checker", ErrInvalidAccountSignatureConfig)
	}
	err := checker.CheckAccountSignatureGas(uint32(cryptoCommon.AccountEd25519ApprovalScheme), r.schedule[0].registration, r.schedule[0].enforcement-1)
	if err != nil {
		return fmt.Errorf("%w: implicit Ed25519 approval: %w", ErrInvalidAccountSignatureConfig, err)
	}
	for _, entry := range r.schedule {
		if err = checker.CheckAccountSignatureGas(uint32(entry.scheme), entry.registration, math.MaxUint32); err != nil {
			return fmt.Errorf("%w: scheme %d from epoch %d: %w", ErrInvalidAccountSignatureConfig, entry.scheme, entry.registration, err)
		}
	}
	return nil
}
