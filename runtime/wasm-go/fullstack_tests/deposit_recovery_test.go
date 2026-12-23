package main_test

import (
	"bytes"
	"encoding/hex"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	velacommon "github.com/HorizenOfficial/vela-common-go/common"
	"github.com/HorizenOfficial/vela-nova/payment-app/testhelpers"
	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela-nova/wallet/cmd"
	cmdTestutil "github.com/HorizenOfficial/vela-nova/wallet/cmd/testutil"
	walletTestutil "github.com/HorizenOfficial/vela-nova/wallet/testutil"
	"github.com/HorizenOfficial/vela/pkg/blockchain/contracts/processorendpoint"
	"github.com/HorizenOfficial/vela/pkg/testutil/fullstack"
	"github.com/ethereum/go-ethereum"
	ethCommon "github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

func TestDepositRecoveryAfterConfirmationTimeout(t *testing.T) {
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
	wallet := walletTestutil.NewWalletDriver(t, suite)
	user := wallet.UserAddress()
	wasm := filepath.Join(t.TempDir(), "payment_app.wasm")
	require.NoError(t, os.WriteFile(wasm, testhelpers.BuildAndLoadWasmModule(t), 0o600))
	appID, err := wallet.DeployApp(ctx, wasm, fee, nil)
	require.NoError(t, err)
	require.NoError(t, wallet.RegisterUser(ctx, fee))

	// Exclude the setup transactions and their fee refunds.
	chain := suite.GetSimTestHelper().Client()
	start, err := chain.BlockNumber(ctx)
	require.NoError(t, err)
	nonce, err := chain.NonceAt(ctx, user, nil)
	require.NoError(t, err)
	publicBefore, err := chain.BalanceAt(ctx, user, nil)
	require.NoError(t, err)
	pendingBefore, err := wallet.GetPendingPayments(ctx, "")
	require.NoError(t, err)
	require.Zero(t, suite.GetAppCustody(appID, velacommon.ETH_TOKEN).Sign())

	// Only the submitting wallet sees a stale index. The real manager,
	// executor, processor and indexer keep processing the deposit.
	cfg, err := app.LoadConfigFromFile(wallet.ConfPath())
	require.NoError(t, err)
	cfg.BlockchainPollingInterval = 1
	cfg.BlockchainPollingTimeout = 2
	deposit := cmd.NewDepositCommand(cfg, wallet.NewBlockchainClient())
	deposit.SubgraphClient = cmdTestutil.SubgraphClientEmpty()
	command := deposit.Command()
	command.SetArgs([]string{"--amount", "1 ETH", "--max-value-fee", fee})
	var stderr bytes.Buffer
	command.SetErr(&stderr)
	require.ErrorIs(t, command.ExecuteContext(ctx), app.ErrPollingTimeout)

	// Recover using only the ID printed to the user. Rechecking the same
	// request must be safe even after confirmation.
	match := regexp.MustCompile(`Request ID: ([0-9a-f]{64})\b`).FindStringSubmatch(stderr.String())
	require.Len(t, match, 2)
	raw, err := hex.DecodeString(match[1])
	require.NoError(t, err)
	id := velacommon.RequestIdType(raw)
	require.NotZero(t, id)
	fresh, err := app.LoadConfigFromFile(wallet.ConfPath())
	require.NoError(t, err)
	reader := app.NewChainCommand(fresh, nil)
	reader.SubgraphClient = suite.GetSubgraphClient()
	require.NoError(t, reader.WaitForRequestCompleted(id, ctx))
	root := suite.GetStateRoot(appID)
	require.NoError(t, reader.WaitForRequestCompleted(id, ctx))
	require.Equal(t, root, suite.GetStateRoot(appID))

	// Check the processor logs independently of the wallet and indexer.
	abi, err := processorendpoint.ProcessorEndpointMetaData.ParseABI()
	require.NoError(t, err)
	logs, err := chain.FilterLogs(ctx, ethereum.FilterQuery{
		FromBlock: new(big.Int).SetUint64(start + 1),
		Addresses: []ethCommon.Address{*cfg.ProcessorEndpointAddress},
		Topics: [][]ethCommon.Hash{{
			abi.Events[processorendpoint.ProcessorEndpointRequestSubmittedEventName].ID,
			abi.Events[processorendpoint.ProcessorEndpointRequestCompletedEventName].ID,
		}},
	})
	require.NoError(t, err)
	require.Len(t, logs, 2, "one submission and one completion")
	processor := processorendpoint.NewProcessorEndpoint()
	submitted, err := processor.UnpackRequestSubmittedEvent(&logs[0])
	require.NoError(t, err)
	completed, err := processor.UnpackRequestCompletedEvent(&logs[1])
	require.NoError(t, err)
	require.Equal(t, user, submitted.Sender)
	require.Equal(t, uint64(appID), submitted.ApplicationId)
	require.Equal(t, submitted.ApplicationId, completed.ApplicationId)
	require.Equal(t, [32]byte(id), submitted.RequestId)
	require.Equal(t, submitted.RequestId, completed.RequestId)
	require.Equal(t, uint8(velacommon.RequestResultOK), completed.Status)
	after, err := chain.NonceAt(ctx, user, nil)
	require.NoError(t, err)
	require.Equal(t, nonce+1, after, "only the deposit should consume a nonce")

	events, err := reader.SubgraphClient.GetUserEventsBySubTypes(ctx, appID, nil, 2, nil)
	require.NoError(t, err)
	require.Len(t, events, 1, "exactly one credit")
	require.Equal(t, id, events[0].RequestID)
	oneETH := big.NewInt(1_000_000_000_000_000_000)
	private, err := wallet.GetPrivateBalance(ctx, "")
	require.NoError(t, err)
	require.Equal(t, oneETH, private)
	require.Equal(t, oneETH, suite.GetAppCustody(appID, velacommon.ETH_TOKEN))

	// The wallet prepays the fee cap. Only the unused part becomes claimable.
	pendingAfter, err := wallet.GetPendingPayments(ctx, "")
	require.NoError(t, err)
	refund := new(big.Int).Sub(pendingAfter, pendingBefore)
	require.Positive(t, refund.Sign())
	require.Positive(t, completed.ApplicationFees.Sign())
	capWei := big.NewInt(100)
	require.Equal(t, capWei, new(big.Int).Add(completed.ApplicationFees, refund))
	receipt, err := chain.TransactionReceipt(ctx, logs[0].TxHash)
	require.NoError(t, err)
	gas := new(big.Int).Mul(new(big.Int).SetUint64(receipt.GasUsed), receipt.EffectiveGasPrice)
	require.Positive(t, gas.Sign())
	publicAfter, err := chain.BalanceAt(ctx, user, nil)
	require.NoError(t, err)
	debit := new(big.Int).Sub(publicBefore, publicAfter)
	require.Equal(t, new(big.Int).Add(oneETH, capWei), new(big.Int).Sub(debit, gas))
	suite.AssertNoStateUpdateErrors(t)
	t.Logf("Deposit recovered twice by ID: nonce delta=%d, credits=%d, private=custody=%s, fee=%s, refund=%s, gas=%s, debit=%s wei",
		after-nonce, len(events), private, completed.ApplicationFees, refund, gas, debit)
}
