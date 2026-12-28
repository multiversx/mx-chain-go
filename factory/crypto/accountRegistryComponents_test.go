package crypto_test

import (
	"sync"
	"testing"

	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/factory"
	cryptoComp "github.com/multiversx/mx-chain-go/factory/crypto"
	componentsMock "github.com/multiversx/mx-chain-go/testscommon/components"
	"github.com/stretchr/testify/require"
)

func TestCryptoComponentsRejectInvalidAccountSchedule(t *testing.T) {
	t.Parallel()
	args := componentsMock.GetCryptoArgs(componentsMock.GetCoreComponents())
	args.EnableEpochs.AccountSchemeTransitions = nil
	f, err := cryptoComp.NewCryptoComponentsFactory(args)
	require.Nil(t, f)
	require.ErrorIs(t, err, cryptoComp.ErrInvalidAccountSignatureConfig)
}

func TestAccountRegistryComponentLifecycle(t *testing.T) {
	t.Parallel()
	args := componentsMock.GetCryptoArgs(componentsMock.GetCoreComponents())
	f, err := cryptoComp.NewCryptoComponentsFactory(args)
	require.NoError(t, err)
	m, err := cryptoComp.NewManagedCryptoComponents(f)
	require.NoError(t, err)
	require.Nil(t, m.AccountSignatureRegistry())
	require.Nil(t, m.Clone().(factory.CryptoComponentsHolder).AccountSignatureRegistry())
	require.NoError(t, m.Create())
	require.NoError(t, m.CheckSubcomponents())
	r := m.AccountSignatureRegistry()
	require.NotNil(t, r)
	active, target := r.AccountSchemes(0)
	require.Equal(t, cryptoCommon.AccountEd25519ApprovalScheme, active)
	require.Zero(t, target)
	clone := m.Clone().(factory.CryptoComponentsHolder)
	require.Same(t, r, clone.AccountSignatureRegistry())
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := 0; i < 50; i++ {
			m.Clone()
			m.AccountSignatureRegistry()
		}
	})
	wg.Go(func() {
		for i := 0; i < 50; i++ {
			if e := m.Close(); e != nil {
				t.Error(e)
			}
		}
	})
	wg.Wait()
	require.Nil(t, m.AccountSignatureRegistry())
	require.Same(t, r, clone.AccountSignatureRegistry())
	_, target = r.AccountSchemes(20)
	require.Zero(t, target)
	require.NoError(t, m.Create())
	require.Same(t, r, m.AccountSignatureRegistry())
	require.NoError(t, m.Close())
}

func TestAccountRegistryFailedCreationDoesNotPublish(t *testing.T) {
	t.Parallel()
	args := componentsMock.GetCryptoArgs(componentsMock.GetCoreComponents())
	args.Config.Consensus.Type = "invalid"
	f, err := cryptoComp.NewCryptoComponentsFactory(args)
	require.NoError(t, err)
	m, err := cryptoComp.NewManagedCryptoComponents(f)
	require.NoError(t, err)
	require.Error(t, m.Create())
	require.Nil(t, m.AccountSignatureRegistry())
}
