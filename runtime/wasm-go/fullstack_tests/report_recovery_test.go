package main_test

import (
	"math/big"
	"os"
	"path/filepath"
	"testing"

	velacommon "github.com/HorizenOfficial/vela-common-go/common"
	"github.com/HorizenOfficial/vela-common-go/wasm/types"
	"github.com/HorizenOfficial/vela-nova/payment-app/app"
	"github.com/HorizenOfficial/vela-nova/payment-app/testhelpers"
	walletapp "github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela-nova/wallet/cmd"
	cmdtestutil "github.com/HorizenOfficial/vela-nova/wallet/cmd/testutil"
	walletTestutil "github.com/HorizenOfficial/vela-nova/wallet/testutil"
	"github.com/HorizenOfficial/vela/pkg/testutil/fullstack"
	"github.com/stretchr/testify/require"
)

// TestReportRecoveryAfterTimeout uses the ID returned by the wallet to
// recover a submitted report when the auditor misses the confirmation.
func TestReportRecoveryAfterTimeout(t *testing.T) {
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
	sim.WaitMined(sim.AddAuthority(new(big.Int).SetUint64(uint64(appID)), auditor.UserAddress()))
	require.NoError(t, alice.Deposit(ctx, "1 ETH", "", fee))

	nonce := func() uint64 {
		t.Helper()
		n, err := sim.Client().NonceAt(ctx, auditor.UserAddress(), nil)
		require.NoError(t, err)
		return n
	}
	before := nonce()
	cfg, err := walletapp.LoadConfigFromFile(auditor.ConfPath())
	require.NoError(t, err)
	timeout := cfg.BlockchainPollingTimeout
	cfg.BlockchainPollingTimeout = 2
	request := cmd.NewRequestReportCommand(cfg, auditor.NewBlockchainClient())
	// Only the submitting wallet sees an empty index. The manager, executor
	// and authority service keep processing the actual on-chain request.
	request.SubgraphClient = cmdtestutil.SubgraphClientEmpty()
	flags := request.Command().Flags()
	require.NoError(t, flags.Set("report-type", "balances"))
	require.NoError(t, flags.Set("max-value-fee", fee))
	id, err := request.Exec(ctx)
	require.ErrorIs(t, err, walletapp.ErrPollingTimeout)
	require.NotZero(t, id)
	require.Equal(t, before+1, nonce(), "a single request must have been submitted")

	// Restore visibility and wait for the original ID without resubmitting.
	cfg.BlockchainPollingTimeout = timeout
	request.SubgraphClient = suite.GetSubgraphClient()
	require.NoError(t, request.WaitForRequestCompleted(id, ctx))
	var got app.DeanonymizationReport
	downloadPaymentReport(t, auditor, appID, id, &got)
	a := types.BytesToAddress(alice.UserAddress().Bytes())
	require.Equal(t, uint64(1), got.Nonce)
	require.Equal(t, map[string]*app.AccountState{
		a.Hex(): {Address: a, Balances: map[string]*types.Uint256{
			velacommon.ETH_TOKEN.Hex(): types.NewUint256(1_000_000_000_000_000_000),
		}},
	}, got.Accounts)
	require.Equal(t, before+1, nonce(), "recovery must not submit another transaction")
	suite.AssertNoStateUpdateErrors(t)
}
