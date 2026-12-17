package app_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HorizenOfficial/vela-common-go/subgraph"
	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela-nova/wallet/cmd/testutil"
	"github.com/HorizenOfficial/vela/pkg/common"
	"github.com/stretchr/testify/require"
)

func TestPollingConfig(t *testing.T) {
	const settings = "keySecp256k1=\nkeyP521=\nrpcUrl=\nProcessorAddress=\nTeeAuthenticatorAddress=\n"
	path := filepath.Join(t.TempDir(), "wallet.conf")
	load := func(extra string) (*app.Config, error) {
		t.Helper()
		require.NoError(t, os.WriteFile(path, []byte(settings+extra), 0o600))
		return app.LoadConfigFromFile(path)
	}
	for _, extra := range []string{"", "BlockchainPollingInterval=\nBlockchainPollingTimeout=\n"} {
		cfg, err := load(extra)
		require.NoError(t, err)
		require.EqualValues(t, 2, cfg.BlockchainPollingInterval)
		require.EqualValues(t, 60, cfg.BlockchainPollingTimeout)
	}
	for _, key := range []string{"BlockchainPollingInterval", "BlockchainPollingTimeout"} {
		for _, value := range []string{"0", "-1", "abc", "9223372037"} {
			t.Run(key+"="+value, func(t *testing.T) {
				_, err := load(key + "=" + value + "\n")
				require.ErrorContains(t, err, key)
			})
		}
	}
}

// A completion can race with caller cancellation while the lookup is in flight.
type cancelingSubgraph struct {
	testutil.StubSubgraphClient
	cancel context.CancelFunc
}

func (s cancelingSubgraph) GetRequestCompletedByID(context.Context, common.RequestIdType) (*subgraph.RequestCompleted, error) {
	s.cancel()
	return &subgraph.RequestCompleted{Status: common.RequestResultOK}, nil
}

func (s cancelingSubgraph) GetDeployRequestCompletedByID(ctx context.Context, id common.RequestIdType) (*subgraph.RequestCompleted, error) {
	return s.GetRequestCompletedByID(ctx, id)
}

func TestPollingWait(t *testing.T) {
	for name, wait := range map[string]func(*app.ChainCommand, common.RequestIdType, context.Context) error{
		"request": (*app.ChainCommand).WaitForRequestCompleted,
		"deploy":  (*app.ChainCommand).WaitForDeployRequestCompleted,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg := &app.Config{BlockchainPollingInterval: 1, BlockchainPollingTimeout: 3}
			c := app.NewChainCommand(cfg, nil)
			c.SubgraphClient = testutil.SubgraphClientOK()
			var id common.RequestIdType

			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			require.ErrorIs(t, wait(c, id, ctx), context.Canceled)

			short, stop := context.WithTimeout(t.Context(), 30*time.Millisecond)
			defer stop()
			require.ErrorIs(t, wait(c, id, short), context.DeadlineExceeded)

			ctx, cancel = context.WithCancel(t.Context())
			defer cancel()
			c.SubgraphClient = cancelingSubgraph{cancel: cancel}
			require.ErrorIs(t, wait(c, id, ctx), context.Canceled)

			cfg.BlockchainPollingTimeout = 1
			cfg.BlockchainPollingInterval = 2
			require.ErrorIs(t, wait(c, id, t.Context()), app.ErrPollingTimeout)

			cfg.BlockchainPollingInterval = 0
			require.ErrorContains(t, wait(c, id, t.Context()), "BlockchainPollingInterval")
			cfg.BlockchainPollingInterval = 1
			cfg.BlockchainPollingTimeout = -1
			require.ErrorContains(t, wait(c, id, t.Context()), "BlockchainPollingTimeout")
		})
	}
}
