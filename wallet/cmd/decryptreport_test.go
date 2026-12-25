package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela-nova/wallet/cmd/testutil"
	"github.com/HorizenOfficial/vela/pkg/blockchain"
	"github.com/HorizenOfficial/vela/pkg/common"
	commontestutil "github.com/HorizenOfficial/vela/pkg/common/testutil"
	"github.com/HorizenOfficial/vela/pkg/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecryptReportRequiresPath(t *testing.T) {
	for name, args := range map[string][]string{
		"missing":    {},
		"empty":      {"--path", ""},
		"whitespace": {"-p", " \t\n"},
	} {
		t.Run(name, func(t *testing.T) {
			cmd := NewDecryptReportCommand(&app.Config{}, nil).Command()
			cmd.SetArgs(args)
			cmd.SilenceErrors = true
			require.EqualError(t, cmd.Execute(), "--path is required")
		})
	}
}

func TestDecryptReportRejectsInvalidFileBeforeRPC(t *testing.T) {
	for _, tt := range []struct {
		name string
		data string
		want string
	}{
		{"empty file", "", "empty report file"},
		{"whitespace", " \t\n", "empty report file"},
		{"null", `null`, "missing or empty encryptedReport"},
		{"empty object", `{}`, "missing or empty encryptedReport"},
		{"empty payload", `{"encryptedReport":""}`, "missing or empty encryptedReport"},
		{"null payload", `{"encryptedReport":null}`, "missing or empty encryptedReport"},
		{"decrypted JSON", `{"applicationId":"1","reportData":{"accounts":{}}}`, "downloadreport --decrypt=false"},
		{"decrypted bytes", `{"applicationId":"1","reportDataBase64":"AQ=="}`, "downloadreport --decrypt=false"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "report.json")
			require.NoError(t, os.WriteFile(path, []byte(tt.data), 0600))
			// A client initialization attempt would return a configuration error.
			cmd := NewDecryptReportCommand(&app.Config{}, nil).Command()
			require.NoError(t, cmd.Flags().Set("path", path))
			require.ErrorContains(t, cmd.RunE(cmd, nil), tt.want)
		})
	}
}

func TestDecryptReportMissingKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"encryptedReport":"AQ=="}`), 0600))
	cmd := NewDecryptReportCommand(&app.Config{}, blockchain.NewMockClient()).Command()
	require.NoError(t, cmd.Flags().Set("path", path))
	require.ErrorContains(t, cmd.RunE(cmd, nil), "P521 key not configured")
}

func TestDecryptReport(t *testing.T) {
	// create keys
	var key1, _ = crypto.GeneratePrivateKeySecp256k1()
	var key2, _ = crypto.GeneratePrivateKeyP521()
	teeKey, _ := crypto.GeneratePrivateKeyP521()

	// create report
	reportFinalJson := "{'accounts': ['0x1111']}"
	//create json object to encrypt
	RequestID := commontestutil.GenerateRandomRequestID()
	payload, err := json.Marshal(
		common.DecryptedReport{
			ApplicationID:   common.NewApplicationId(1),
			RequestID:       RequestID,
			ReportDataBytes: []byte(reportFinalJson),
		},
	)
	require.NoError(t, err)

	encrypted, err := crypto.Encrypt(teeKey, key2.PublicKey(), []byte(payload))
	require.NoError(t, err)

	// write to file as json
	tmpFile, err := os.CreateTemp("", "testreport-*.txt")
	require.NoError(t, err)
	filePath := tmpFile.Name()
	defer os.Remove(filePath)

	jsonData, err := json.Marshal(
		common.DeanonymizationReport{
			ApplicationID:   common.NewApplicationId(1),
			ReportID:        RequestID,
			EncryptedReport: encrypted,
		},
	)

	require.NoError(t, err)
	err = os.WriteFile(filePath, jsonData, 0644)
	require.NoError(t, err)

	// Redirect stdout
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	//create client
	testHelper := setupSimTestHelper(t, teeKey.PublicKey().Bytes())
	defer testHelper.Close()
	client := testutil.SetupNewBlockChainClient(testHelper)

	// Execute the command
	cfg := &app.Config{
		KeySecp:                   key1,
		KeyP521:                   key2,
		BlockchainPollingInterval: 2,
		BlockchainPollingTimeout:  10,
	}
	testutil.WriteTempConf(t, cfg)
	cmd := NewDecryptReportCommand(cfg, client).Command()
	cmd.Flags().Set("path", filePath)
	runErr := cmd.RunE(cmd, nil)

	// Restore stdout
	w.Close()
	os.Stdout = old
	require.NoError(t, runErr)

	var buf bytes.Buffer
	io.Copy(&buf, r)
	output := buf.String()

	assert.Contains(t, output, reportFinalJson)
}
