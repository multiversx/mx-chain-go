package crypto

import (
	"errors"
	"fmt"
	"slices"
	"sort"

	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/config"
)

var ErrInvalidAccountSignatureConfig = errors.New("invalid account signature configuration")
var ErrUnsupportedAccountSignatureScheme = errors.New("unsupported account signature scheme")

type accountSchemeEpoch struct {
	epoch   uint32
	schemes []cryptoCommon.SignatureSchemeID
}

type accountSignatureRegistry struct {
	schedule  []accountSchemeEpoch
	verifiers map[cryptoCommon.SignatureSchemeID]cryptoCommon.AccountSignatureVerifier
}

var _ cryptoCommon.AccountSignatureRegistry = (*accountSignatureRegistry)(nil)

func NewAccountSignatureRegistry(cfg config.EnableEpochs) (*accountSignatureRegistry, error) {
	entries := cfg.AccountSignatureSchemesByEpoch
	if len(entries) == 0 || len(entries) > config.MaxAccountSignatureSchedules {
		return nil, fmt.Errorf("%w: expected 1..%d schedule entries", ErrInvalidAccountSignatureConfig, config.MaxAccountSignatureSchedules)
	}
	registration, enforcement := cfg.AccountKeyRegistrationEnableEpoch, cfg.AccountConfiguredKeyEnforceEpoch
	disabled := registration == config.AccountAuthenticationDisabledEpoch && enforcement == config.AccountAuthenticationDisabledEpoch
	if !disabled && (registration >= enforcement || enforcement == config.AccountAuthenticationDisabledEpoch) {
		return nil, fmt.Errorf("%w: registration must precede enforcement; both disabled epochs are required to disable", ErrInvalidAccountSignatureConfig)
	}
	registry := &accountSignatureRegistry{
		schedule:  make([]accountSchemeEpoch, len(entries)),
		verifiers: make(map[cryptoCommon.SignatureSchemeID]cryptoCommon.AccountSignatureVerifier),
	}
	for i, entry := range entries {
		if len(entry.Schemes) > config.MaxAccountSchemesPerEpoch || (disabled && len(entry.Schemes) != 0) {
			return nil, fmt.Errorf("%w: invalid scheme list at epoch %d", ErrInvalidAccountSignatureConfig, entry.EnableEpoch)
		}
		ids := make([]cryptoCommon.SignatureSchemeID, 0, len(entry.Schemes))
		for _, name := range entry.Schemes {
			id, verifier, err := accountSchemeByName(name)
			if err != nil {
				return nil, err
			}
			if slices.Contains(ids, id) {
				return nil, fmt.Errorf("%w: duplicate scheme at epoch %d", ErrInvalidAccountSignatureConfig, entry.EnableEpoch)
			}
			ids = append(ids, id)
			registry.verifiers[id] = verifier
		}
		registry.schedule[i] = accountSchemeEpoch{epoch: entry.EnableEpoch, schemes: ids}
	}
	sort.Slice(registry.schedule, func(i, j int) bool { return registry.schedule[i].epoch < registry.schedule[j].epoch })
	if registry.schedule[0].epoch != 0 {
		return nil, fmt.Errorf("%w: missing epoch-zero baseline", ErrInvalidAccountSignatureConfig)
	}
	for i := 1; i < len(registry.schedule); i++ {
		if registry.schedule[i-1].epoch == registry.schedule[i].epoch {
			return nil, fmt.Errorf("%w: duplicate epoch %d", ErrInvalidAccountSignatureConfig, registry.schedule[i].epoch)
		}
	}
	if !disabled {
		if err := registry.validatePreparationContinuity(registration, enforcement); err != nil {
			return nil, err
		}
	}
	return registry, nil
}

func (r *accountSignatureRegistry) validatePreparationContinuity(registration, enforcement uint32) error {
	if len(r.schemesAt(enforcement)) == 0 {
		return fmt.Errorf("%w: no scheme allowed at enforcement", ErrInvalidAccountSignatureConfig)
	}
	// A preparation-period target must remain usable until initial enforcement.
	admitted := make(map[cryptoCommon.SignatureSchemeID]bool)
	for _, id := range r.schemesAt(registration) {
		admitted[id] = true
	}
	for _, entry := range r.schedule {
		if entry.epoch <= registration || entry.epoch > enforcement {
			continue
		}
		for id := range admitted {
			if !slices.Contains(entry.schemes, id) {
				return fmt.Errorf("%w: preparation scheme removed before enforcement", ErrInvalidAccountSignatureConfig)
			}
		}
		for _, id := range entry.schemes {
			if entry.epoch < enforcement {
				admitted[id] = true
			}
		}
	}
	if len(admitted) == 0 {
		return fmt.Errorf("%w: no registration-period scheme", ErrInvalidAccountSignatureConfig)
	}
	return nil
}

func (r *accountSignatureRegistry) schemesAt(epoch uint32) []cryptoCommon.SignatureSchemeID {
	for i := len(r.schedule) - 1; i >= 0; i-- {
		if r.schedule[i].epoch <= epoch {
			return r.schedule[i].schemes
		}
	}
	return nil
}

func (r *accountSignatureRegistry) IsAllowedForAccounts(scheme cryptoCommon.SignatureSchemeID, sourceEpoch uint32) bool {
	for _, id := range r.schemesAt(sourceEpoch) {
		if id == scheme {
			return true
		}
	}
	return false
}

func (r *accountSignatureRegistry) GetAccountVerifier(scheme cryptoCommon.SignatureSchemeID) (cryptoCommon.AccountSignatureVerifier, error) {
	verifier, ok := r.verifiers[scheme]
	if !ok {
		return nil, ErrUnsupportedAccountSignatureScheme
	}
	return verifier, nil
}

func (r *accountSignatureRegistry) IsInterfaceNil() bool { return r == nil }
