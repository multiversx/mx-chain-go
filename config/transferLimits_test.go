package config

import (
	"os"
	"testing"

	"github.com/pelletier/go-toml"
	"github.com/stretchr/testify/require"
)

func TestTransferLimitsConfig_WithDefaults(t *testing.T) {
	t.Parallel()

	require.Equal(t, TransferLimitsConfig{
		BufferedRequestBodiesMaxBytes:       64 * 1024 * 1024,
		HeldResponsesMaxBytes:               256 * 1024 * 1024,
		SmallResponseMaxBytes:               16 * 1024,
		ResponseWriteMinTimeoutMilliseconds: 10000,
		ResponseWriteMinBytesPerSecond:      1024 * 1024,
	}, TransferLimitsConfig{}.WithDefaults())

	configured := TransferLimitsConfig{
		BufferedRequestBodiesMaxBytes:       1,
		HeldResponsesMaxBytes:               2,
		SmallResponseMaxBytes:               3,
		ResponseWriteMinTimeoutMilliseconds: 4,
		ResponseWriteMinBytesPerSecond:      5,
	}
	require.Equal(t, configured, configured.WithDefaults())
}

func TestTransferLimitsConfig_ShippedValuesAreTheDefaults(t *testing.T) {
	t.Parallel()

	tomlBytes, err := os.ReadFile("../cmd/node/config/config.toml")
	require.NoError(t, err)
	var cfg Config
	require.NoError(t, toml.Unmarshal(tomlBytes, &cfg))
	require.Equal(t, TransferLimitsConfig{}.WithDefaults(), cfg.WebServerAntiflood.TransferLimits)
}
