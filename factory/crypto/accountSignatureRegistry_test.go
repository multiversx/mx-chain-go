package crypto

import (
	"math"
	"testing"

	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/stretchr/testify/require"
)

func testAccountSchedule() config.EnableEpochs {
	return config.EnableEpochs{AccountSchemeTransitions: []config.AccountSchemeTransition{{Scheme: "account-secp256k1-test-v1", RegistrationEpoch: 10, EnforcementEpoch: 20}}}
}

type scheduleVerifier struct{}

func (scheduleVerifier) Verify([]byte, []byte, []byte) error {
	return cryptoCommon.ErrInvalidAccountSignature
}

func resolveTestScheme(name string) (cryptoCommon.SignatureSchemeID, cryptoCommon.AccountSignatureVerifier, error) {
	if len(name) != 1 {
		return 0, nil, ErrUnsupportedAccountSignatureScheme
	}
	return cryptoCommon.SignatureSchemeID(name[0]), scheduleVerifier{}, nil
}

func TestAccountSchemeTransitions(t *testing.T) {
	const ed = cryptoCommon.AccountEd25519ApprovalScheme
	entries := []config.AccountSchemeTransition{
		{Scheme: "A", RegistrationEpoch: 3, EnforcementEpoch: 10},
		{Scheme: "B", RegistrationEpoch: 10, EnforcementEpoch: 30},
		{Scheme: "C", RegistrationEpoch: 40, EnforcementEpoch: 50},
	}
	r, err := newAccountRegistry(entries, resolveTestScheme)
	require.NoError(t, err)
	entries[0].EnforcementEpoch = 100
	for _, tc := range []struct {
		epoch          uint32
		active, target cryptoCommon.SignatureSchemeID
	}{
		{0, ed, 0}, {2, ed, 0}, {3, ed, 'A'}, {9, ed, 'A'}, {10, 'A', 'B'}, {29, 'A', 'B'}, {30, 'B', 0}, {39, 'B', 0}, {40, 'B', 'C'}, {49, 'B', 'C'}, {50, 'C', 0}, {math.MaxUint32, 'C', 0}, {9, ed, 'A'},
	} {
		active, target := r.AccountSchemes(tc.epoch)
		require.Equal(t, tc.active, active)
		require.Equal(t, tc.target, target)
	}
	_, err = r.GetAccountVerifier('A')
	require.NoError(t, err)
	require.Zero(t, testing.AllocsPerRun(100, func() { r.AccountSchemes(30) }))
}

func TestAccountSignatureRegistryInvalidConfig(t *testing.T) {
	t.Parallel()
	a := config.AccountSchemeTransition{Scheme: "A", RegistrationEpoch: 3, EnforcementEpoch: 10}
	b := config.AccountSchemeTransition{Scheme: "B", RegistrationEpoch: 15, EnforcementEpoch: 20}
	for name, entries := range map[string][]config.AccountSchemeTransition{
		"nil": nil, "oversized": make([]config.AccountSchemeTransition, config.MaxAccountSchemeTransitions+1),
		"reversed": {b, a}, "equal": {{Scheme: "A", RegistrationEpoch: 3, EnforcementEpoch: 3}},
		"overlap":           {a, {Scheme: "B", RegistrationEpoch: 9, EnforcementEpoch: 11}},
		"reused":            {a, b, {Scheme: "A", RegistrationEpoch: 20, EnforcementEpoch: 30}},
		"disabled_sentinel": {{Scheme: "A", RegistrationEpoch: 0, EnforcementEpoch: math.MaxUint32}},
	} {
		t.Run(name, func(t *testing.T) {
			r, err := newAccountRegistry(entries, resolveTestScheme)
			require.ErrorIs(t, err, ErrInvalidAccountSignatureConfig)
			require.Nil(t, r)
		})
	}
	for _, name := range []string{"", "ed25519", "p2p-secp256k1", "validator-bls", "unknown"} {
		cfg := testAccountSchedule()
		cfg.AccountSchemeTransitions[0].Scheme = name
		_, err := NewAccountSignatureRegistry(cfg)
		require.ErrorIs(t, err, ErrUnsupportedAccountSignatureScheme)
	}
}

func TestAccountSignatureRegistryDisabled(t *testing.T) {
	r, err := NewAccountSignatureRegistry(config.EnableEpochs{AccountSchemeTransitions: []config.AccountSchemeTransition{}})
	require.NoError(t, err)
	for _, epoch := range []uint32{0, math.MaxUint32} {
		active, target := r.AccountSchemes(epoch)
		require.Equal(t, cryptoCommon.AccountEd25519ApprovalScheme, active)
		require.Zero(t, target)
	}
	for _, id := range []cryptoCommon.SignatureSchemeID{0, cryptoCommon.AccountSecp256k1TestScheme, cryptoCommon.AccountMLDSA44TestScheme} {
		_, err = r.GetAccountVerifier(id)
		require.ErrorIs(t, err, ErrUnsupportedAccountSignatureScheme)
	}
	require.False(t, r.IsInterfaceNil())
	var nilRegistry *accountSignatureRegistry
	require.True(t, nilRegistry.IsInterfaceNil())
}
