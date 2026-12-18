package crypto

import (
	"testing"

	cryptoCommon "github.com/multiversx/mx-chain-go/common/crypto"
	"github.com/multiversx/mx-chain-go/config"
	"github.com/stretchr/testify/require"
)

func FuzzAccountSignatureRegistry(f *testing.F) {
	f.Add([]byte{0, 10, 10, 20, 25, 30}, uint32(10))
	f.Add([]byte{1, 1}, uint32(1))
	f.Fuzz(func(t *testing.T, data []byte, epoch uint32) {
		if len(data) > config.MaxAccountSchemeTransitions*2 {
			return
		}
		entries := make([]config.AccountSchemeTransition, 0, len(data)/2)
		active := cryptoCommon.AccountEd25519ApprovalScheme
		var target cryptoCommon.SignatureSchemeID
		valid := true
		for i := 0; i+1 < len(data); i += 2 {
			start, end := uint32(data[i]), uint32(data[i+1])
			if start >= end || (i > 0 && data[i-1] > data[i]) {
				valid = false
			}
			id := byte(i + 1)
			entries = append(entries, config.AccountSchemeTransition{Scheme: string([]byte{id}), RegistrationEpoch: start, EnforcementEpoch: end})
			if epoch >= end {
				active = cryptoCommon.SignatureSchemeID(id)
			} else if epoch >= start {
				target = cryptoCommon.SignatureSchemeID(id)
			}
		}
		r, err := newAccountRegistry(entries, resolveTestScheme)
		if !valid {
			require.Error(t, err)
			return
		}
		require.NoError(t, err)
		got, requested := r.AccountSchemes(epoch)
		require.Equal(t, active, got)
		require.Equal(t, target, requested)
	})
}
