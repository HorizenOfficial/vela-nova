package main_test

import (
	"context"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"testing"

	"github.com/HorizenOfficial/vela-nova/payment-app/testhelpers"
	walletapp "github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela-nova/wallet/cmd"
	walletTestutil "github.com/HorizenOfficial/vela-nova/wallet/testutil"
	"github.com/HorizenOfficial/vela/pkg/blockchain"
	"github.com/HorizenOfficial/vela/pkg/common"
	"github.com/HorizenOfficial/vela/pkg/common/apperrors"
	"github.com/HorizenOfficial/vela/pkg/testutil/fullstack"
	ethCommon "github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

// Substitute an invalid registration payload at submission. Keeping its length
// lets the contract enqueue the request so the executor decides its outcome.
type invalidRegistrationClient struct {
	blockchain.Client
	id common.RequestIdType
}

func (c *invalidRegistrationClient) SubmitRequest(
	ctx context.Context, version uint8, appID common.ApplicationIdType, kind common.RequestType,
	payload []byte, token ethCommon.Address, amount, fee *big.Int,
) (common.RequestIdType, uint64, error) {
	if kind != common.AssociateKey {
		return common.RequestIdType{}, 0, fmt.Errorf("unexpected request type %v", kind)
	}
	id, block, err := c.Client.SubmitRequest(ctx, version, appID, kind, make([]byte, len(payload)), token, amount, fee)
	c.id = id
	return id, block, err
}

func TestRegistrationRejectedAfterSubmission(t *testing.T) {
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
	user := walletTestutil.NewWalletDriver(t, suite)
	wasm := filepath.Join(t.TempDir(), "payment_app.wasm")
	require.NoError(t, os.WriteFile(wasm, testhelpers.BuildAndLoadWasmModule(t), 0o600))
	appID, err := user.DeployApp(ctx, wasm, fee, nil)
	require.NoError(t, err)
	root := suite.GetStateRoot(appID)
	require.NotZero(t, root)

	nonce := func() uint64 {
		t.Helper()
		n, err := suite.GetSimTestHelper().Client().NonceAt(ctx, user.UserAddress(), nil)
		require.NoError(t, err)
		return n
	}
	before := nonce()
	cfg, err := walletapp.LoadConfigFromFile(user.ConfPath())
	require.NoError(t, err)
	client := &invalidRegistrationClient{Client: user.NewBlockchainClient()}
	register := cmd.NewRegisterUserCommand(cfg, client)
	register.SubgraphClient = suite.GetSubgraphClient()
	command := register.Command()
	command.SetArgs([]string{"--max-value-fee", fee})
	command.SilenceErrors = true
	code := apperrors.New(apperrors.CodeParsingKeyError, "").Category()
	require.ErrorContains(t, command.ExecuteContext(ctx), fmt.Sprintf("code %d", code))
	require.NotZero(t, client.id)
	require.Equal(t, before+1, nonce(), "a rejected registration must not be resubmitted")

	result, err := suite.GetSubgraphClient().GetRequestCompletedByID(ctx, client.id)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, appID, result.ApplicationID)
	require.Equal(t, client.id, result.RequestID)
	require.Equal(t, common.RequestResultFailed, result.Status)
	require.Equal(t, code, result.ErrorCode)
	events, err := suite.GetSubgraphClient().GetUserEventsBySubTypes(ctx, appID, nil, 1, nil)
	require.NoError(t, err)
	require.Empty(t, events)
	withdrawals, err := suite.GetSubgraphClient().GetWithdrawals(ctx, appID, &client.id, 1)
	require.NoError(t, err)
	require.Empty(t, withdrawals)
	require.Equal(t, root, suite.GetStateRoot(appID))

	// A fresh, explicit registration by the same wallet must still work.
	require.NoError(t, user.RegisterUser(ctx, fee))
	require.Equal(t, before+2, nonce())
	require.NotEqual(t, root, suite.GetStateRoot(appID))
	require.NoError(t, user.Deposit(ctx, "1 ETH", "", fee))
	balance, err := user.GetPrivateBalance(ctx, "")
	require.NoError(t, err)
	require.Equal(t, big.NewInt(1_000_000_000_000_000_000), balance)
	suite.AssertNoStateUpdateErrors(t)
	t.Logf("Registration rejected with code %d, state unchanged, valid retry and 1 ETH deposit verified", code)
}
