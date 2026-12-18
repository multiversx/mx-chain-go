package crypto

import (
	"errors"
	"math"
	"testing"

	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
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
	r := &accountSignatureRegistry{schedule: []accountTransition{{10, 20, 2}, {30, 40, 3}}}
	var calls [][3]uint32
	checker := &accountGasCheckerStub{check: func(id, first, last uint32) error {
		calls = append(calls, [3]uint32{id, first, last})
		return nil
	}}
	require.NoError(t, r.checkGasConfiguration(checker))
	require.Equal(t, [][3]uint32{
		{uint32(cryptoCommon.AccountEd25519ApprovalScheme), 10, 19}, {2, 10, math.MaxUint32}, {3, 30, math.MaxUint32},
	}, calls)
	r.schedule = nil
	require.NoError(t, r.checkGasConfiguration(nil))
}

func TestAccountSignatureGasConfigurationFailsClosed(t *testing.T) {
	t.Parallel()
	r := &accountSignatureRegistry{schedule: []accountTransition{{10, 20, 2}}}
	var nilChecker *accountGasCheckerStub
	for _, checker := range []process.EconomicsDataHandler{nil, nilChecker, &economicsmocks.EconomicsHandlerMock{}} {
		require.ErrorIs(t, r.checkGasConfiguration(checker), ErrInvalidAccountSignatureConfig)
	}
	missing := errors.New("missing price")
	for _, rejected := range []uint32{uint32(cryptoCommon.AccountEd25519ApprovalScheme), 2} {
		checker := &accountGasCheckerStub{check: func(id, _, _ uint32) error {
			if id == rejected {
				return missing
			}
			return nil
		}}
		err := r.checkGasConfiguration(checker)
		require.ErrorIs(t, err, ErrInvalidAccountSignatureConfig)
		require.ErrorIs(t, err, missing)
	}
}
