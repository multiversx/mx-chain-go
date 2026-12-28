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
	const entry = `{ Scheme = "test", RegistrationEpoch = 0, EnforcementEpoch = 20 }`
	const prefix = "[EnableEpochs]\nAccountSchemeTransitions = "
	const valid = prefix + "[" + entry + "]"
	for _, tc := range []struct {
		name, content string
		valid         bool
	}{
		{"explicit_zero", valid, true},
		{"disabled", prefix + "[]", true},
		{"missing", "[EnableEpochs]\n", false},
		{"missing_registration", strings.ReplaceAll(valid, "RegistrationEpoch = 0, ", ""), false},
		{"missing_enforcement", strings.ReplaceAll(valid, ", EnforcementEpoch = 20", ""), false},
		{"negative", strings.ReplaceAll(valid, "= 0", "= -1"), false},
		{"overflow", strings.ReplaceAll(valid, "= 20", "= 4294967296"), false},
		{"wrong_type", strings.ReplaceAll(valid, "= 0", `= "0"`), false},
		{"empty_scheme", strings.ReplaceAll(valid, "test", ""), false},
		{"bad_array", prefix + "[1]", false},
		{"too_many", prefix + "[" + strings.Repeat(entry+",", 33) + "]", false},
		{"invalid_other_epoch", valid + "\nSCDeployEnableEpoch = []", false},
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
			require.NotNil(t, cfg.EnableEpochs.AccountSchemeTransitions)
			if tc.name == "explicit_zero" {
				require.Equal(t, "test", cfg.EnableEpochs.AccountSchemeTransitions[0].Scheme)
			}
		})
	}
	_, err := common.LoadEpochConfig("../cmd/node/config/enableEpochs.toml")
	require.NoError(t, err)
}

func TestLoadEpochConfigRejectsObsoleteAccountSettings(t *testing.T) {
	t.Parallel()
	for field, value := range map[string]string{
		"AccountKeyRegistrationEnableEpoch": "3",
		"AccountConfiguredKeyEnforceEpoch":  "10",
		"AccountSignatureSchemesByEpoch":    `[{ EnableEpoch = 3, Schemes = ["account-secp256k1-test-v1"] }]`,
	} {
		t.Run(field, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "epochs.toml")
			for _, schedule := range []string{"[]", `[{ Scheme = "test", RegistrationEpoch = 3, EnforcementEpoch = 10 }]`} {
				content := "[EnableEpochs]\nAccountSchemeTransitions = " + schedule + "\n" + field + " = " + value
				require.NoError(t, os.WriteFile(file, []byte(content), 0600))
				cfg, err := common.LoadEpochConfig(file)
				require.ErrorContains(t, err, field)
				require.Nil(t, cfg)
			}
		})
	}
}
