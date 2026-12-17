package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HorizenOfficial/vela/pkg/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSaveApplicationID_NewEntry(t *testing.T) {
	conf := filepath.Join(t.TempDir(), "wallet.conf")
	require.NoError(t, os.WriteFile(conf, []byte("keyP521=\nkeySecp256k1=\n"), 0o644))

	err := SaveApplicationID(conf, common.NewApplicationId(42))
	require.NoError(t, err)

	data, _ := os.ReadFile(conf)
	content := string(data)
	assert.Contains(t, content, "ApplicationID=42")
	assert.Contains(t, content, "keyP521=")
}

func TestSaveApplicationID_ReplacesExisting(t *testing.T) {
	conf := filepath.Join(t.TempDir(), "wallet.conf")
	require.NoError(t, os.WriteFile(conf, []byte("keyP521=\nApplicationID=7\nkeySecp256k1=\n"), 0o644))

	err := SaveApplicationID(conf, common.NewApplicationId(42))
	require.NoError(t, err)

	data, _ := os.ReadFile(conf)
	content := string(data)
	assert.Contains(t, content, "ApplicationID=42")
	assert.Contains(t, content, "# ApplicationID=7")
	assert.Contains(t, content, "# Previous ApplicationID (replaced by deployapp on")
	// Old value should not appear as an active line
	lines := strings.Split(content, "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "ApplicationID=7" {
			t.Error("old ApplicationID=7 should be commented out, not active")
		}
	}
}

func TestSaveApplicationID_SameValueNoComment(t *testing.T) {
	conf := filepath.Join(t.TempDir(), "wallet.conf")
	require.NoError(t, os.WriteFile(conf, []byte("ApplicationID=42\n"), 0o644))

	err := SaveApplicationID(conf, common.NewApplicationId(42))
	require.NoError(t, err)

	data, _ := os.ReadFile(conf)
	content := string(data)
	assert.Contains(t, content, "ApplicationID=42")
	assert.NotContains(t, content, "# Previous ApplicationID")
}

func TestSaveApplicationID_SpacesAroundEquals(t *testing.T) {
	conf := filepath.Join(t.TempDir(), "wallet.conf")
	require.NoError(t, os.WriteFile(conf, []byte("keyP521=\nApplicationID = 7\nkeySecp256k1=\n"), 0o644))

	err := SaveApplicationID(conf, common.NewApplicationId(42))
	require.NoError(t, err)

	data, _ := os.ReadFile(conf)
	content := string(data)
	assert.Contains(t, content, "ApplicationID=42")
	assert.Contains(t, content, "# ApplicationID = 7")
	// Old value should not appear as an active line
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "ApplicationID = 7" {
			t.Error("old 'ApplicationID = 7' should be commented out, not active")
		}
	}
}

func TestSaveApplicationID_DuplicateEntries(t *testing.T) {
	const settings = "keySecp256k1=\nkeyP521=\nrpcUrl=\nProcessorAddress=\nTeeAuthenticatorAddress=\n"
	const other = "# ApplicationID=5\nApplicationIDBackup=8\n"
	for _, tc := range []struct {
		name, entries, history string
	}{
		{"stale", "ApplicationID=7\nApplicationID = 9\n", "# ApplicationID = 9"},
		{"empty", "ApplicationID=42\nApplicationID=\n", ""},
		{"identical", "ApplicationID=42\nApplicationID=42\n", ""},
		{"other separators", "ApplicationID:7\nApplicationID 9\n", "# ApplicationID 9"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conf := filepath.Join(t.TempDir(), "wallet.conf")
			require.NoError(t, os.WriteFile(conf, []byte(settings+other+tc.entries), 0o600))
			id := common.NewApplicationId(42)
			require.NoError(t, SaveApplicationID(conf, id))
			cfg, err := LoadConfigFromFile(conf)
			require.NoError(t, err)
			assert.Equal(t, id, cfg.ApplicationID)

			data, err := os.ReadFile(conf)
			require.NoError(t, err)
			assert.Contains(t, string(data), settings+other)
			if tc.history != "" {
				assert.Contains(t, string(data), tc.history)
			}
			var active []string
			for _, line := range strings.Split(string(data), "\n") {
				if strings.HasPrefix(line, "ApplicationID") && !strings.HasPrefix(line, "ApplicationIDBackup") {
					active = append(active, line)
				}
			}
			assert.Equal(t, []string{"ApplicationID=42"}, active)

			require.NoError(t, SaveApplicationID(conf, id))
			again, err := os.ReadFile(conf)
			require.NoError(t, err)
			assert.Equal(t, data, again)
		})
	}
}

func TestSaveApplicationID_EmptyValue(t *testing.T) {
	conf := filepath.Join(t.TempDir(), "wallet.conf")
	require.NoError(t, os.WriteFile(conf, []byte("ApplicationID=\n"), 0o644))

	err := SaveApplicationID(conf, common.NewApplicationId(99))
	require.NoError(t, err)

	data, _ := os.ReadFile(conf)
	content := string(data)
	assert.Contains(t, content, "ApplicationID=99")
	assert.NotContains(t, content, "# Previous ApplicationID")
}
