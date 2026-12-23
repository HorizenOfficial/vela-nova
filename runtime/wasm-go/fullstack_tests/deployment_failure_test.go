package main_test

import (
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"testing"

	velacommon "github.com/HorizenOfficial/vela-common-go/common"
	"github.com/HorizenOfficial/vela-nova/payment-app/testhelpers"
	walletapp "github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela-nova/wallet/cmd"
	walletTestutil "github.com/HorizenOfficial/vela-nova/wallet/testutil"
	"github.com/HorizenOfficial/vela/pkg/blockchain/contracts/processorendpoint"
	"github.com/HorizenOfficial/vela/pkg/common"
	"github.com/HorizenOfficial/vela/pkg/common/apperrors"
	"github.com/HorizenOfficial/vela/pkg/testutil/fullstack"
	"github.com/ethereum/go-ethereum"
	ethCommon "github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

// Assignment of an application ID at submission does not imply a successful deploy.
// If the WASM constructor rejects the request, keep using the previous application.
func TestFailedDeployPreservesActiveApp(t *testing.T) {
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
	driver := walletTestutil.NewWalletDriver(t, suite)
	wasm := filepath.Join(t.TempDir(), "payment_app.wasm")
	require.NoError(t, os.WriteFile(wasm, testhelpers.BuildAndLoadWasmModule(t), 0o600))
	active, err := driver.DeployApp(ctx, wasm, fee, nil)
	require.NoError(t, err)
	require.NotZero(t, active)
	require.NoError(t, driver.RegisterUser(ctx, fee))
	require.NoError(t, driver.Deposit(ctx, "1 ETH", "", fee))
	root := suite.GetStateRoot(active)
	require.NotZero(t, root)

	// A valid JSON payload reaches the executor, where the payment app checks
	// token addresses. Use the same wallet, WASM and fee as the successful deploy.
	cfg, err := walletapp.LoadConfigFromFile(driver.ConfPath())
	require.NoError(t, err)
	deploy := cmd.NewDeployAppCommand(cfg, driver.NewBlockchainClient(), driver.ConfPath())
	deploy.SubgraphClient = suite.GetSubgraphClient()
	flags := deploy.Command().Flags()
	require.NoError(t, flags.Set("wasm", wasm))
	require.NoError(t, flags.Set("max-value-fee", fee))
	require.NoError(t, flags.Set("deploy-payload", `{"allowedTokens":["not-a-token-address"]}`))

	chain := suite.GetSimTestHelper().Client()
	before, err := chain.BlockNumber(ctx)
	require.NoError(t, err)
	deployErr := deploy.Exec(ctx)
	require.Error(t, deployErr)
	require.NotErrorIs(t, deployErr, walletapp.ErrPollingTimeout)

	// Read both events from the processor independently of wallet polling.
	abi, err := processorendpoint.ProcessorEndpointMetaData.ParseABI()
	require.NoError(t, err)
	logs, err := chain.FilterLogs(ctx, ethereum.FilterQuery{
		FromBlock: new(big.Int).SetUint64(before + 1),
		Addresses: []ethCommon.Address{*cfg.ProcessorEndpointAddress},
		Topics: [][]ethCommon.Hash{{
			abi.Events[processorendpoint.ProcessorEndpointDeployRequestSubmittedEventName].ID,
			abi.Events[processorendpoint.ProcessorEndpointDeployRequestCompletedEventName].ID,
		}},
	})
	require.NoError(t, err)
	require.Len(t, logs, 2, "one deployment submission and one completion")
	processor := processorendpoint.NewProcessorEndpoint()
	submitted, err := processor.UnpackDeployRequestSubmittedEvent(&logs[0])
	require.NoError(t, err)
	completed, err := processor.UnpackDeployRequestCompletedEvent(&logs[1])
	require.NoError(t, err)
	require.Equal(t, driver.UserAddress(), submitted.Sender)
	require.NotZero(t, submitted.RequestId)
	require.Equal(t, submitted.RequestId, completed.RequestId)
	require.Equal(t, submitted.ApplicationId, completed.ApplicationId)
	require.Equal(t, uint8(common.RequestResultFailed), completed.Status)
	require.Equal(t, uint8(apperrors.CategoryWasmInternalMeta.Category), completed.ErrorCode)
	require.Contains(t, completed.ErrorMessage, "invalid token address")
	require.ErrorContains(t, deployErr, fmt.Sprintf("(code %d)", completed.ErrorCode))

	rejected := common.NewApplicationId(submitted.ApplicationId)
	require.NotZero(t, rejected)
	require.NotEqual(t, active, rejected)
	require.Zero(t, suite.GetStateRoot(rejected))
	require.Equal(t, active, driver.ApplicationID())
	require.Equal(t, root, suite.GetStateRoot(active))
	balance, err := driver.GetPrivateBalance(ctx, "")
	require.NoError(t, err)
	oneETH := big.NewInt(1_000_000_000_000_000_000)
	require.Equal(t, oneETH, balance)
	require.Equal(t, oneETH, suite.GetAppCustody(active, velacommon.ETH_TOKEN))
	suite.AssertNoStateUpdateErrors(t)
	t.Logf("Rejected deployment (status=%d, code=%d) preserved the active app, state root and 1 ETH", completed.Status, completed.ErrorCode)
}
