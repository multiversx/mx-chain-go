package transaction

import (
	"bytes"
	"math/big"
	"testing"

	coreTransaction "github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/multiversx/mx-chain-core-go/marshal"
	"github.com/multiversx/mx-chain-go/testscommon/marshallerMock"
	"github.com/stretchr/testify/require"
)

func TestAccountAuthenticationOversizedWireRejectedBeforeDecode(t *testing.T) {
	t.Parallel()
	wire := make([]byte, coreTransaction.MaxAccountAuthenticationTransactionBytes+1)
	wire[0], wire[1] = 0x92, 0x01
	decoder := &marshallerMock.MarshalizerStub{UnmarshalCalled: func(_ interface{}, _ []byte) error {
		t.Fatal("oversized envelope reached the decoder")
		return nil
	}}
	tx, err := createProtoTx(decoder, wire)
	require.ErrorIs(t, err, coreTransaction.ErrInvalidAccountAuthentication)
	require.Nil(t, tx)
}

func TestAccountAuthenticationPreflightPreservesLegacyJSON(t *testing.T) {
	t.Parallel()
	codec := &marshal.JsonMarshalizer{}
	original := &coreTransaction.Transaction{Value: big.NewInt(0), Data: bytes.Repeat([]byte{'A'}, 100<<10), Signature: []byte{1}}
	wire, err := codec.Marshal(original)
	require.NoError(t, err)
	require.Greater(t, len(wire), coreTransaction.MaxAccountAuthenticationTransactionBytes)
	decoded, err := createTx(codec, wire)
	require.NoError(t, err)
	require.Equal(t, original, decoded)
}
