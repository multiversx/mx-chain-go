package disabled

import (
	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestGenesisAccountAuthorizerRejectsExternalAuthentication(t *testing.T) {
	t.Parallel()
	a := &AccountAuthorizer{}
	commitment, err := a.Authorize(&transaction.Transaction{}, nil, 0)
	require.NoError(t, err)
	require.Nil(t, commitment)
	for _, tx := range []*transaction.Transaction{nil, {Authentication: &transaction.AccountAuthentication{}}} {
		_, err = a.Authorize(tx, nil, 0)
		require.ErrorIs(t, err, transaction.ErrInvalidAccountAuthentication)
	}
	require.False(t, a.IsInterfaceNil())
	var missing *AccountAuthorizer
	require.True(t, missing.IsInterfaceNil())
}
