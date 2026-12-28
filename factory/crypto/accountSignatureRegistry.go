package crypto

import (
	"errors"
	"fmt"
	"sort"

	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/config"
)

var ErrInvalidAccountSignatureConfig = errors.New("invalid account signature configuration")
var ErrUnsupportedAccountSignatureScheme = errors.New("unsupported account signature scheme")

type accountTransition struct {
	registration, enforcement uint32
	scheme                    cryptoCommon.SignatureSchemeID
}

type accountSignatureRegistry struct {
	schedule  []accountTransition
	verifiers map[cryptoCommon.SignatureSchemeID]cryptoCommon.AccountSignatureVerifier
}

var _ cryptoCommon.AccountSignatureRegistry = (*accountSignatureRegistry)(nil)

func NewAccountSignatureRegistry(cfg config.EnableEpochs) (*accountSignatureRegistry, error) {
	return newAccountRegistry(cfg.AccountSchemeTransitions, accountSchemeByName)
}

type schemeResolver func(string) (cryptoCommon.SignatureSchemeID, cryptoCommon.AccountSignatureVerifier, error)

func newAccountRegistry(entries []config.AccountSchemeTransition, resolve schemeResolver) (*accountSignatureRegistry, error) {
	if entries == nil || len(entries) > config.MaxAccountSchemeTransitions {
		return nil, fmt.Errorf("%w: missing or oversized transition schedule", ErrInvalidAccountSignatureConfig)
	}
	r := &accountSignatureRegistry{
		schedule:  make([]accountTransition, len(entries)),
		verifiers: make(map[cryptoCommon.SignatureSchemeID]cryptoCommon.AccountSignatureVerifier, len(entries)),
	}
	var previous uint32
	for i, entry := range entries {
		if entry.RegistrationEpoch < previous || entry.RegistrationEpoch >= entry.EnforcementEpoch || entry.EnforcementEpoch == config.AccountAuthenticationDisabledEpoch {
			return nil, fmt.Errorf("%w: invalid transition epochs at index %d", ErrInvalidAccountSignatureConfig, i)
		}
		id, verifier, err := resolve(entry.Scheme)
		if err != nil {
			return nil, err
		}
		if _, exists := r.verifiers[id]; exists || id == 0 || id == cryptoCommon.AccountEd25519ApprovalScheme || verifier == nil {
			return nil, fmt.Errorf("%w: invalid or repeated scheme %q", ErrInvalidAccountSignatureConfig, entry.Scheme)
		}
		r.schedule[i] = accountTransition{registration: entry.RegistrationEpoch, enforcement: entry.EnforcementEpoch, scheme: id}
		r.verifiers[id] = verifier
		previous = entry.EnforcementEpoch
	}
	return r, nil
}

// The first unenforced transition is the only possible registration target.
func (r *accountSignatureRegistry) AccountSchemes(epoch uint32) (active, registration cryptoCommon.SignatureSchemeID) {
	i := sort.Search(len(r.schedule), func(i int) bool { return r.schedule[i].enforcement > epoch })
	active = cryptoCommon.AccountEd25519ApprovalScheme
	if i > 0 {
		active = r.schedule[i-1].scheme
	}
	if i < len(r.schedule) && r.schedule[i].registration <= epoch {
		registration = r.schedule[i].scheme
	}
	return active, registration
}

func (r *accountSignatureRegistry) GetAccountVerifier(scheme cryptoCommon.SignatureSchemeID) (cryptoCommon.AccountSignatureVerifier, error) {
	verifier, ok := r.verifiers[scheme]
	if !ok {
		return nil, ErrUnsupportedAccountSignatureScheme
	}
	return verifier, nil
}

func (r *accountSignatureRegistry) IsInterfaceNil() bool { return r == nil }
