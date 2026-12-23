package main_test

import (
	"context"
	"math/big"
	"os"
	"path/filepath"
	"testing"

	velacommon "github.com/HorizenOfficial/vela-common-go/common"
	"github.com/HorizenOfficial/vela-common-go/subgraph"
	"github.com/HorizenOfficial/vela-nova/payment-app/testhelpers"
	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela-nova/wallet/cmd"
	walletTestutil "github.com/HorizenOfficial/vela-nova/wallet/testutil"
	"github.com/HorizenOfficial/vela/pkg/testutil/fullstack"
	"github.com/stretchr/testify/require"
)

// Delay only this wallet's view of an indexed completion. Polls before the
// manager finishes do not count toward the two deliberately hidden results.
type delayedRegistrationIndex struct {
	subgraph.Client
	polls []velacommon.RequestIdType
	hits  int
}

func (s *delayedRegistrationIndex) GetRequestCompletedByID(ctx context.Context, id velacommon.RequestIdType) (*subgraph.RequestCompleted, error) {
	s.polls = append(s.polls, id)
	result, err := s.Client.GetRequestCompletedByID(ctx, id)
	if err != nil || result == nil {
		return result, err
	}
	s.hits++
	if s.hits <= 2 {
		return nil, nil
	}
	return result, nil
}

func TestDelayedRegistrationConfirmation(t *testing.T) {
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
	wasm := filepath.Join(t.TempDir(), "payment_app.wasm")
	require.NoError(t, os.WriteFile(wasm, testhelpers.BuildAndLoadWasmModule(t), 0o600))
	appID, err := wallet.DeployApp(ctx, wasm, fee, nil)
	require.NoError(t, err)

	cfg, err := app.LoadConfigFromFile(wallet.ConfPath())
	require.NoError(t, err)
	index := &delayedRegistrationIndex{Client: suite.GetSubgraph()}
	register := cmd.NewRegisterUserCommand(cfg, wallet.NewBlockchainClient())
	register.SubgraphClient = index
	require.NoError(t, register.Command().Flags().Set("max-value-fee", fee))

	client := suite.GetSimTestHelper().Client()
	before, err := client.NonceAt(ctx, wallet.UserAddress(), nil)
	require.NoError(t, err)
	require.NoError(t, register.Exec(ctx))
	after, err := client.NonceAt(ctx, wallet.UserAddress(), nil)
	require.NoError(t, err)
	require.Equal(t, before+1, after, "polling must not resubmit the registration")
	require.Equal(t, 3, index.hits, "wait for the first visible completion")
	require.NotEmpty(t, index.polls)
	id := index.polls[0]
	require.NotZero(t, id)
	for _, polled := range index.polls {
		require.Equal(t, id, polled)
	}
	completion, err := suite.GetSubgraph().GetRequestCompletedByID(ctx, id)
	require.NoError(t, err)
	require.NotNil(t, completion)
	require.Equal(t, appID, completion.ApplicationID)
	require.Equal(t, id, completion.RequestID)
	require.Equal(t, velacommon.RequestResultOK, completion.Status)

	// A confirmed registration must let the wallet read its own deposit.
	require.NoError(t, wallet.Deposit(ctx, "1 ETH", "", fee))
	balance, err := wallet.GetPrivateBalance(ctx, "")
	require.NoError(t, err)
	require.Equal(t, big.NewInt(1_000_000_000_000_000_000), balance)
	suite.AssertNoStateUpdateErrors(t)
	t.Logf("Registration polls=%d, hidden completions=2, nonce delta=%d, private balance=1 ETH", len(index.polls), after-before)
}
