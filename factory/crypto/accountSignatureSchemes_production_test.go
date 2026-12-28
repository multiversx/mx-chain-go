//go:build !accountcryptotest

package crypto

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestAccountSignatureRegistryProductionRejectsTestScheme(t *testing.T) {
	cfg := testAccountSchedule()
	r, err := NewAccountSignatureRegistry(cfg)
	require.Nil(t, r)
	require.ErrorIs(t, err, ErrUnsupportedAccountSignatureScheme)
}
