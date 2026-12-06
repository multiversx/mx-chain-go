package crypto

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestManagedComponentsRequireAccountRegistry(t *testing.T) {
	m := &managedCryptoComponents{cryptoComponents: &cryptoComponents{}}
	require.ErrorIs(t, m.CheckSubcomponents(), ErrNilAccountSignatureRegistry)
}
