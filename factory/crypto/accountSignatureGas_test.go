package crypto

import (
	"errors"
	"math"
	"testing"

	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/process"
	"github.com/multiversx/mx-chain-go/testscommon/economicsmocks"
	"github.com/stretchr/testify/require"
)

type accountGasCheckerStub struct {
	process.EconomicsDataHandler
	check func(uint32, uint32, uint32) error
}

func (s *accountGasCheckerStub) CheckAccountSignatureGas(id, first, last uint32) error {
	return s.check(id, first, last)
}
func (s *accountGasCheckerStub) IsInterfaceNil() bool { return s == nil }

func TestAccountSignatureGasConfigurationScopeAndIntervals(t *testing.T) {
	t.Parallel()
	r := &accountSignatureRegistry{schedule: []accountSchemeEpoch{
		{epoch: 0}, {epoch: 5, schemes: []cryptoCommon.SignatureSchemeID{2}},
		{epoch: 10, schemes: []cryptoCommon.SignatureSchemeID{2}},
		{epoch: 20, schemes: []cryptoCommon.SignatureSchemeID{2}},
		{epoch: 30, schemes: []cryptoCommon.SignatureSchemeID{3}},
	}}
	cfg := config.EnableEpochs{AccountKeyRegistrationEnableEpoch: 10, AccountConfiguredKeyEnforceEpoch: 20}
	var calls [][3]uint32
	checker := &accountGasCheckerStub{check: func(id, first, last uint32) error {
		calls = append(calls, [3]uint32{id, first, last})
		return nil
	}}
	require.NoError(t, r.checkGasConfiguration(cfg, checker))
	require.Equal(t, [][3]uint32{
		{uint32(cryptoCommon.AccountEd25519ApprovalScheme), 10, 19}, {2, 10, math.MaxUint32}, {3, 30, math.MaxUint32},
	}, calls)
	cfg.AccountKeyRegistrationEnableEpoch = config.AccountAuthenticationDisabledEpoch
	require.NoError(t, r.checkGasConfiguration(cfg, nil))
}

func TestAccountSignatureGasConfigurationFailsClosed(t *testing.T) {
	t.Parallel()
	r := &accountSignatureRegistry{schedule: []accountSchemeEpoch{{epoch: 0, schemes: []cryptoCommon.SignatureSchemeID{2}}}}
	cfg := config.EnableEpochs{AccountKeyRegistrationEnableEpoch: 10, AccountConfiguredKeyEnforceEpoch: 20}
	var nilChecker *accountGasCheckerStub
	for _, checker := range []process.EconomicsDataHandler{nil, nilChecker, &economicsmocks.EconomicsHandlerMock{}} {
		require.ErrorIs(t, r.checkGasConfiguration(cfg, checker), ErrInvalidAccountSignatureConfig)
	}
	missing := errors.New("missing price")
	for _, rejected := range []uint32{uint32(cryptoCommon.AccountEd25519ApprovalScheme), 2} {
		checker := &accountGasCheckerStub{check: func(id, _, _ uint32) error {
			if id == rejected {
				return missing
			}
			return nil
		}}
		err := r.checkGasConfiguration(cfg, checker)
		require.ErrorIs(t, err, ErrInvalidAccountSignatureConfig)
		require.ErrorIs(t, err, missing)
	}
}
