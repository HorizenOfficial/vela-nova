package main_test

import (
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	velacommon "github.com/HorizenOfficial/vela-common-go/common"
	"github.com/HorizenOfficial/vela-common-go/wasm/types"
	"github.com/HorizenOfficial/vela-nova/payment-app/app"
	"github.com/HorizenOfficial/vela-nova/payment-app/testhelpers"
	walletTestutil "github.com/HorizenOfficial/vela-nova/wallet/testutil"
	"github.com/HorizenOfficial/vela/pkg/common"
	"github.com/HorizenOfficial/vela/pkg/testutil/fullstack"
	"github.com/stretchr/testify/require"
)

// TestMultiAppPaymentReports uses the same WASM, wallets, auditor and token
// contract in both applications. Only the application ID separates the ledgers.
func TestMultiAppPaymentReports(t *testing.T) {
	if os.Getenv("CI_FLAG") != "" {
		t.Skip("Skipping fullstack test in CI environment")
	}
	t.Setenv("MANAGER_ARTIFACTS_PATH", t.TempDir())
	suite := fullstack.NewFullStackSystemTestSuite(t, "wasmtime-payment",
		testhelpers.NewNetworkLogConfig(), testhelpers.NewNetworkLogConfig())
	defer suite.Cleanup()
	sim := suite.GetSimTestHelper()
	usdc := sim.DeployMockERC20("Mock USDC", "USDC", 6)
	sim.WaitMined(sim.AddAllowedToken(usdc))
	require.NoError(t, suite.StartExecutor())
	require.NoError(t, suite.StartManager())

	ctx := t.Context()
	const fee = "100 wei"
	alice := walletTestutil.NewWalletDriver(t, suite)
	bob := walletTestutil.NewWalletDriverNoDeployerRole(t, suite)
	auditor := walletTestutil.NewWalletDriverNoDeployerRole(t, suite)
	alice.AddToken("USDC", usdc, 6)
	bob.AddToken("USDC", usdc, 6)
	a := types.BytesToAddress(alice.UserAddress().Bytes())
	b := types.BytesToAddress(bob.UserAddress().Bytes())
	token := types.BytesToAddress(usdc.Bytes())
	eth := types.Address{}
	wasm := filepath.Join(t.TempDir(), "payment_app.wasm")
	require.NoError(t, os.WriteFile(wasm, testhelpers.BuildAndLoadWasmModule(t), 0o600))
	deploy := func() common.ApplicationIdType {
		t.Helper()
		id, err := alice.DeployApp(ctx, wasm, fee, []string{"USDC"})
		require.NoError(t, err)
		require.NotZero(t, id)
		bob.SetApplicationID(id)
		auditor.SetApplicationID(id)
		for _, wallet := range []*walletTestutil.WalletDriver{alice, bob, auditor} {
			require.NoError(t, wallet.RegisterUser(ctx, fee))
		}
		sim.WaitMined(sim.AddAuthority(new(big.Int).SetUint64(uint64(id)), auditor.UserAddress()))
		return id
	}

	// Use fractional amounts to distinguish six-decimal base units from wei.
	minted := big.NewInt(1_234_567 + 2_000_001)
	sim.WaitMined(sim.MintERC20(alice.UserAddress(), minted))
	opts, err := suite.GetTransactOpts(alice.UserAddress())
	require.NoError(t, err)
	sim.WaitMined(sim.ApproveERC20(opts, sim.ProcessorContractAddress, minted))
	first := deploy()
	start := time.Now().Unix()
	require.NoError(t, alice.Deposit(ctx, "1 ETH", "", fee))
	require.NoError(t, alice.Deposit(ctx, "1.234567", "USDC", fee))
	require.NoError(t, alice.PrivateTransfer(ctx, b.Hex(), "0.654321", "USDC", fee))
	second := deploy()
	require.NotEqual(t, first, second)
	require.NoError(t, alice.Deposit(ctx, "2.000001", "USDC", fee))
	require.NoError(t, alice.Deposit(ctx, "0.5 ETH", "", fee))
	require.NoError(t, alice.PrivateTransfer(ctx, b.Hex(), "0.2 ETH", "", fee))
	require.NoError(t, alice.Withdraw(ctx, "0.000001", a.Hex(), "USDC", fee))
	end := time.Now().Unix()

	const oneETH = 1_000_000_000_000_000_000
	amount := types.NewUint256
	cases := []struct {
		id                                   common.ApplicationIdType
		aliceETH, aliceUSDC, bobETH, bobUSDC int64
		history                              []app.TransactionRecord
	}{
		{first, oneETH, 580_246, 0, 654_321, []app.TransactionRecord{
			{Nonce: 1, Type: "deposit", From: a, To: a, TokenAddress: eth, Amount: amount(oneETH)},
			{Nonce: 2, Type: "deposit", From: a, To: a, TokenAddress: token, Amount: amount(1_234_567)},
			{Nonce: 3, Type: "transfer", From: a, To: b, TokenAddress: token, Amount: amount(654_321)},
		}},
		{second, 3 * oneETH / 10, 2_000_000, oneETH / 5, 0, []app.TransactionRecord{
			{Nonce: 1, Type: "deposit", From: a, To: a, TokenAddress: token, Amount: amount(2_000_001)},
			{Nonce: 2, Type: "deposit", From: a, To: a, TokenAddress: eth, Amount: amount(oneETH / 2)},
			{Nonce: 3, Type: "transfer", From: a, To: b, TokenAddress: eth, Amount: amount(oneETH / 5)},
			{Nonce: 4, Type: "withdrawal", From: a, To: a, TokenAddress: token, Amount: amount(1)},
		}},
	}

	checkFunds := func() {
		t.Helper()
		require.Equal(t, big.NewInt(1), sim.GetPendingClaims(usdc, alice.UserAddress()))
		for _, tc := range cases {
			require.Equal(t, big.NewInt(tc.aliceETH+tc.bobETH), suite.GetAppCustody(tc.id, velacommon.ETH_TOKEN))
			require.Equal(t, big.NewInt(tc.aliceUSDC+tc.bobUSDC), suite.GetAppCustody(tc.id, usdc))
			check := func(w *walletTestutil.WalletDriver, symbol string, want int64) {
				t.Helper()
				w.SetApplicationID(tc.id)
				value, err := w.GetPrivateBalance(ctx, symbol)
				require.NoError(t, err)
				if want == 0 {
					require.Nil(t, value, "Bob never received this asset in this app")
				} else {
					require.Equal(t, big.NewInt(want), value)
				}
			}
			check(alice, "", tc.aliceETH)
			check(alice, "USDC", tc.aliceUSDC)
			check(bob, "", tc.bobETH)
			check(bob, "USDC", tc.bobUSDC)
		}
	}

	checkFunds()
	seen := make(map[common.RequestIdType]bool)
	for _, tc := range cases {
		auditor.SetApplicationID(tc.id)
		download := func(id common.RequestIdType, dest any) {
			t.Helper()
			require.False(t, seen[id], "duplicate report request ID")
			seen[id] = true
			downloadPaymentReport(t, auditor, tc.id, id, dest)
		}
		wantA := map[string]*types.Uint256{eth.Hex(): amount(uint64(tc.aliceETH)), token.Hex(): amount(uint64(tc.aliceUSDC))}
		wantB := map[string]*types.Uint256{}
		if tc.bobETH != 0 {
			wantB[eth.Hex()] = amount(uint64(tc.bobETH))
		} else {
			wantB[token.Hex()] = amount(uint64(tc.bobUSDC))
		}
		snapshot := func() {
			t.Helper()
			id, err := auditor.RequestReport(ctx, "balances", fee)
			require.NoError(t, err)
			var got app.DeanonymizationReport
			download(id, &got)
			require.Equal(t, uint64(len(tc.history)), got.Nonce)
			require.Equal(t, map[string]*app.AccountState{
				a.Hex(): {Address: a, Balances: wantA},
				b.Hex(): {Address: b, Balances: wantB},
			}, got.Accounts)
		}
		history := func(address types.Address, balances map[string]*types.Uint256) []app.TransactionRecord {
			t.Helper()
			id, err := auditor.RequestHistoryReport(ctx, address.Hex(), 0, 0, fee)
			require.NoError(t, err)
			var got app.TxHistoryReport
			download(id, &got)
			require.Equal(t, address, got.Address)
			require.Equal(t, balances, got.Balances)
			return got.Transactions
		}

		snapshot()
		sent := history(a, wantA)
		require.Len(t, sent, len(tc.history))
		previous := start
		for i, record := range sent {
			require.GreaterOrEqual(t, record.Timestamp, previous)
			require.LessOrEqual(t, record.Timestamp, end)
			previous = record.Timestamp
			tc.history[i].Timestamp = record.Timestamp
		}
		require.Equal(t, tc.history, sent)
		// Bob sees just the transfer, even though the same wallets traded in both apps.
		require.Equal(t, sent[2:3], history(b, wantB))
		snapshot()
		t.Logf("App %s: %d payments, Alice and Bob balances and histories verified", tc.id, len(sent))
	}
	checkFunds()
	suite.AssertNoStateUpdateErrors(t)
	t.Logf("Verified %d distinct reports across two applications", len(seen))
}
