package common_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/multiversx/mx-chain-go/common"
	"github.com/stretchr/testify/require"
)

func TestLoadEpochConfigAccountSignatureFields(t *testing.T) {
	t.Parallel()
	const valid = `[EnableEpochs]
AccountKeyRegistrationEnableEpoch = 0
AccountConfiguredKeyEnforceEpoch = 20
AccountSignatureSchemesByEpoch = [{ EnableEpoch = 0, Schemes = [] }]
`
	for _, tc := range []struct {
		name, content string
		valid         bool
	}{
		{"explicit_zero", valid, true},
		{"missing_all", "[EnableEpochs]\n", false},
		{"missing_registration", strings.ReplaceAll(valid, "AccountKeyRegistrationEnableEpoch = 0\n", ""), false},
		{"missing_enforcement", strings.ReplaceAll(valid, "AccountConfiguredKeyEnforceEpoch = 20\n", ""), false},
		{"missing_schedule", strings.Split(valid, "AccountSignatureSchemesByEpoch")[0], false},
		{"negative_epoch", strings.ReplaceAll(valid, "EnableEpoch = 0", "EnableEpoch = -1"), false},
		{"overflow_epoch", strings.ReplaceAll(valid, "EnableEpoch = 0", "EnableEpoch = 4294967296"), false},
		{"string_epoch", strings.ReplaceAll(valid, "EnableEpoch = 0", "EnableEpoch = \"0\""), false},
		{"missing_entry_epoch", strings.ReplaceAll(valid, "{ EnableEpoch = 0,", "{"), false},
		{"missing_schemes", strings.ReplaceAll(valid, ", Schemes = []", ""), false},
		{"wrong_schemes_type", strings.ReplaceAll(valid, "Schemes = []", "Schemes = 1"), false},
		{"empty_schedule", strings.ReplaceAll(valid, "[{ EnableEpoch = 0, Schemes = [] }]", "[]"), false},
		{"too_many_schemes", strings.ReplaceAll(valid, "Schemes = []", "Schemes = ["+strings.Repeat("\"x\",", 33)+"]"), false},
		{"too_many_entries", strings.ReplaceAll(valid, "[{ EnableEpoch = 0, Schemes = [] }]", "["+strings.Repeat("{ EnableEpoch = 0, Schemes = [] },", 1025)+"]"), false},
		{"invalid_toml", "[", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "epochs.toml")
			require.NoError(t, os.WriteFile(file, []byte(tc.content), 0600))
			cfg, err := common.LoadEpochConfig(file)
			if !tc.valid {
				require.Error(t, err)
				require.Nil(t, cfg)
				return
			}
			require.NoError(t, err)
			require.Zero(t, cfg.EnableEpochs.AccountKeyRegistrationEnableEpoch)
		})
	}
	_, err := common.LoadEpochConfig("../cmd/node/config/enableEpochs.toml")
	require.NoError(t, err)
}
