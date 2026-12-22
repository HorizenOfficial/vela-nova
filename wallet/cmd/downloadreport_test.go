package cmd

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela-nova/wallet/cmd/testutil"
	authorityapi "github.com/HorizenOfficial/vela/pkg/authorityservice/api"
	"github.com/HorizenOfficial/vela/pkg/common"
	"github.com/HorizenOfficial/vela/pkg/crypto"
	"github.com/stretchr/testify/require"
)

func TestDownloadReportRejectsInvalidIDBeforeNetwork(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected network call: %s %s", r.Method, r.URL.Path)
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	key, err := crypto.GeneratePrivateKeySecp256k1()
	require.NoError(t, err)
	cfg := &app.Config{ApplicationID: 1, KeySecp: key, RpcUrl: srv.URL, AuthorityServiceURL: srv.URL}

	for _, tc := range []struct {
		name, id, want string
	}{
		{"missing", "", "report id is required"},
		{"non-hex", "not-hex", "invalid report id"},
		{"too short", "01", "invalid report id"},
		{"missing suffix", "1_", "invalid report id"},
		{"invalid prefix", "app_" + strings.Repeat("01", 32), "invalid report id"},
		{"different application", "2_" + strings.Repeat("01", 32), "invalid report id: application id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := NewDownloadReportCommand(cfg, nil)
			cmd.reportID = tc.id
			require.ErrorContains(t, cmd.Exec(context.Background()), tc.want)
		})
	}
}

func TestDownloadReportWithoutDecryptSavesReport(t *testing.T) {
	// Prepare deterministic data
	reportIDBytes := bytes.Repeat([]byte{0x01}, 32)
	reportIDHex := hex.EncodeToString(reportIDBytes)
	encData := hex.EncodeToString([]byte("hello"))

	// Mock rpc chain ID endpoint
	rpcSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		var req struct {
			ID     any    `json:"id"`
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		// Return chain ID 42
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":"0x2a"}`)
	}))
	defer rpcSrv.Close()

	// Mock authority service
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/nonce":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"salt":      "00112233445566778899aabbccddeeff",
				"nonce":     hex.EncodeToString(bytes.Repeat([]byte{0x02}, 32)),
				"timestamp": 123,
			})
		case "/getreport":
			var req authorityapi.GetReportRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ReportID != reportIDHex {
				t.Errorf("expected unprefixed report ID %q, got %q (decode error: %v)", reportIDHex, req.ReportID, err)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"applicationId":   "1",
				"reportId":        reportIDHex,
				"authority":       "0x0000000000000000000000000000000000000001",
				"encryptedReport": encData,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	keySecp, err := crypto.GeneratePrivateKeySecp256k1()
	require.NoError(t, err)

	cfg := &app.Config{
		KeySecp:             keySecp,
		AuthorityServiceURL: ts.URL,
		RpcUrl:              rpcSrv.URL,
		ApplicationID:       common.ApplicationIdType(1),
	}
	testutil.WriteTempConf(t, cfg)

	for _, id := range []string{reportIDHex, "1_" + reportIDHex} {
		cmd := NewDownloadReportCommand(cfg, nil)
		cmd.reportID = id
		cmd.destPath = filepath.Join(t.TempDir(), "out.json")
		cmd.decrypt = false
		require.NoError(t, cmd.Exec(context.Background()))

		data, err := os.ReadFile(cmd.destPath)
		require.NoError(t, err)

		var report common.DeanonymizationReport
		require.NoError(t, json.Unmarshal(data, &report))
		require.Equal(t, common.ApplicationIdType(1), report.ApplicationID)
		require.Equal(t, reportIDBytes, report.ReportID[:])
		require.Equal(t, []byte("hello"), report.EncryptedReport)
	}
}
