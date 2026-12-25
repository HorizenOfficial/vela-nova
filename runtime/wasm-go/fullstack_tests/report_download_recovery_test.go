package main_test

import (
	"bytes"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	velacommon "github.com/HorizenOfficial/vela-common-go/common"
	"github.com/HorizenOfficial/vela-common-go/wasm/types"
	"github.com/HorizenOfficial/vela-nova/payment-app/app"
	"github.com/HorizenOfficial/vela-nova/payment-app/testhelpers"
	walletapp "github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela-nova/wallet/cmd"
	walletTestutil "github.com/HorizenOfficial/vela-nova/wallet/testutil"
	authorityapi "github.com/HorizenOfficial/vela/pkg/authorityservice/api"
	"github.com/HorizenOfficial/vela/pkg/common"
	"github.com/HorizenOfficial/vela/pkg/testutil/fullstack"
	"github.com/stretchr/testify/require"
)

// The authority processes the first download but a gateway loses the reply.
// Retrying downloadreport should only require a fresh authority nonce.
func TestReportDownloadRecoveryAfterServiceError(t *testing.T) {
	if os.Getenv("CI_FLAG") != "" {
		t.Skip("Skipping fullstack test in CI environment")
	}
	t.Setenv("MANAGER_ARTIFACTS_PATH", t.TempDir())
	suite := fullstack.NewFullStackSystemTestSuite(t, "wasmtime-payment",
		testhelpers.NewNetworkLogConfig(), testhelpers.NewNetworkLogConfig())
	defer suite.Cleanup()
	require.NoError(t, suite.StartExecutor())
	require.NoError(t, suite.StartManager())

	const fee = "100 wei"
	ctx := t.Context()
	alice := walletTestutil.NewWalletDriver(t, suite)
	auditor := walletTestutil.NewWalletDriverNoDeployerRole(t, suite)
	wasm := filepath.Join(t.TempDir(), "payment_app.wasm")
	require.NoError(t, os.WriteFile(wasm, testhelpers.BuildAndLoadWasmModule(t), 0o600))
	appID, err := alice.DeployApp(ctx, wasm, fee, nil)
	require.NoError(t, err)
	auditor.SetApplicationID(appID)
	require.NoError(t, alice.RegisterUser(ctx, fee))
	require.NoError(t, auditor.RegisterUser(ctx, fee))
	sim := suite.GetSimTestHelper()
	addr := auditor.UserAddress()
	sim.WaitMined(sim.AddAuthority(new(big.Int).SetUint64(uint64(appID)), addr))
	require.NoError(t, alice.Deposit(ctx, "1 ETH", "", fee))

	nonce := func() uint64 {
		t.Helper()
		n, err := sim.Client().NonceAt(ctx, addr, nil)
		require.NoError(t, err)
		return n
	}
	balance := func() *big.Int {
		t.Helper()
		n, err := sim.Client().BalanceAt(ctx, addr, nil)
		require.NoError(t, err)
		return n
	}
	before := nonce()
	id, err := auditor.RequestReport(ctx, "balances", fee)
	require.NoError(t, err)
	require.NotZero(t, id)
	after := balance()
	claims := sim.GetPendingClaims(velacommon.ETH_TOKEN, addr)
	checkFunds := func() {
		t.Helper()
		require.Equal(t, before+1, nonce(), "only one report transaction")
		require.Equal(t, after, balance(), "downloading must not charge the auditor again")
		require.Equal(t, claims, sim.GetPendingClaims(velacommon.ETH_TOKEN, addr))
	}
	checkFunds()

	cfg, err := walletapp.LoadConfigFromFile(auditor.ConfPath())
	require.NoError(t, err)
	upstream, err := url.Parse(cfg.AuthorityServiceURL)
	require.NoError(t, err)
	proxy := httputil.NewSingleHostReverseProxy(upstream)
	var nonces, downloads atomic.Int32
	var seenNonces sync.Map
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/nonce":
			nonces.Add(1)
			proxy.ServeHTTP(w, r)
		case "/getreport":
			body, err := io.ReadAll(r.Body)
			r.Body.Close()
			var req authorityapi.GetReportRequest
			if err != nil || json.Unmarshal(body, &req) != nil || req.ReportID != id.String() || req.AppID != uint64(appID) {
				http.Error(w, "unexpected report request", http.StatusBadRequest)
				return
			}
			if _, seen := seenNonces.LoadOrStore(req.Nonce, struct{}{}); seen || req.Nonce == "" {
				http.Error(w, "expected a fresh authority nonce", http.StatusBadRequest)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			if downloads.Add(1) == 1 {
				// Only inject the failure after the real service accepted this request.
				response := httptest.NewRecorder()
				proxy.ServeHTTP(response, r)
				if response.Code != http.StatusOK || response.Body.Len() == 0 {
					http.Error(w, "upstream did not serve the report", http.StatusBadGateway)
					return
				}
				http.Error(w, "report temporarily unavailable", http.StatusServiceUnavailable)
				return
			}
			proxy.ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer gateway.Close()
	cfg.AuthorityServiceURL = gateway.URL
	dest := filepath.Join(t.TempDir(), "balances.json")
	previous := []byte("previous report")
	require.NoError(t, os.WriteFile(dest, previous, 0o600))
	download := func() error {
		t.Helper()
		c := cmd.NewDownloadReportCommand(cfg, auditor.NewBlockchainClient())
		flags := c.Command().Flags()
		require.NoError(t, flags.Set("report-id", id.String()))
		require.NoError(t, flags.Set("dest", dest))
		return c.Exec(ctx)
	}
	require.ErrorContains(t, download(), "getreport failed: report temporarily unavailable")
	require.EqualValues(t, 1, nonces.Load())
	require.EqualValues(t, 1, downloads.Load())
	data, err := os.ReadFile(dest)
	require.NoError(t, err)
	require.Equal(t, previous, data)
	checkFunds()
	t.Log("HTTP 503 after upstream success preserved the destination, balance and pending claims")

	require.NoError(t, download())
	require.EqualValues(t, 2, nonces.Load())
	require.EqualValues(t, 2, downloads.Load())
	data, err = os.ReadFile(dest)
	require.NoError(t, err)
	var got struct {
		ApplicationID string                    `json:"applicationId"`
		RequestID     common.RequestIdType      `json:"requestId"`
		Authority     string                    `json:"authority"`
		Report        app.DeanonymizationReport `json:"reportData"`
	}
	require.NoError(t, json.Unmarshal(data, &got))
	require.Equal(t, appID.String(), got.ApplicationID)
	require.Equal(t, id, got.RequestID)
	require.Equal(t, addr.Hex(), got.Authority)
	require.Equal(t, uint64(1), got.Report.Nonce)
	a := types.BytesToAddress(alice.UserAddress().Bytes())
	require.Equal(t, map[string]*app.AccountState{
		a.Hex(): {Address: a, Balances: map[string]*types.Uint256{
			velacommon.ETH_TOKEN.Hex(): types.NewUint256(1_000_000_000_000_000_000),
		}},
	}, got.Report.Accounts)
	checkFunds()
	suite.AssertNoStateUpdateErrors(t)
	t.Log("Recovered the original 1 ETH report with two nonce requests, two downloads and one on-chain request")
}
