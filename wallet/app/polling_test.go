package app_test

import (
	"context"
	"errors"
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
	return s.Result, s.Err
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
			c.SubgraphClient = cancelingSubgraph{
				StubSubgraphClient: testutil.StubSubgraphClient{Result: &subgraph.RequestCompleted{Status: common.RequestResultOK}},
				cancel:             cancel,
			}
			require.ErrorIs(t, wait(c, id, ctx), context.Canceled)

			cfg.BlockchainPollingTimeout = 1
			cfg.BlockchainPollingInterval = 2
			timeoutErr := wait(c, id, t.Context())
			require.ErrorIs(t, timeoutErr, app.ErrPollingTimeout)
			require.NotErrorIs(t, timeoutErr, context.DeadlineExceeded)

			cfg.BlockchainPollingInterval = 0
			require.ErrorContains(t, wait(c, id, t.Context()), "BlockchainPollingInterval")
			cfg.BlockchainPollingInterval = 1
			cfg.BlockchainPollingTimeout = -1
			require.ErrorContains(t, wait(c, id, t.Context()), "BlockchainPollingTimeout")
		})
	}
}

func TestPollingCallerCancellation(t *testing.T) {
	for name, wait := range map[string]func(*app.ChainCommand, common.RequestIdType, context.Context) error{
		"request": (*app.ChainCommand).WaitForRequestCompleted,
		"deploy":  (*app.ChainCommand).WaitForDeployRequestCompleted,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := app.NewChainCommand(&app.Config{BlockchainPollingInterval: 1, BlockchainPollingTimeout: 10}, nil)
			var id common.RequestIdType
			cause := errors.New("caller stopped waiting")
			for _, stage := range []string{"before polling", "during lookup", "deadline"} {
				t.Run(stage, func(t *testing.T) {
					ctx, cancel := context.WithCancelCause(t.Context())
					defer cancel(nil)
					c.SubgraphClient = cancelingSubgraph{cancel: func() { cancel(cause) }}
					want := context.Canceled
					parent := ctx
					switch stage {
					case "before polling":
						cancel(cause)
					case "deadline":
						short, stop := context.WithTimeoutCause(ctx, 30*time.Millisecond, cause)
						defer stop()
						parent, want = short, context.DeadlineExceeded
					}
					err := wait(c, id, parent)
					require.ErrorIs(t, err, want)
					require.ErrorIs(t, err, cause)
					require.NotErrorIs(t, err, app.ErrPollingTimeout)
				})
			}

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			c.SubgraphClient = cancelingSubgraph{
				StubSubgraphClient: testutil.StubSubgraphClient{Result: &subgraph.RequestCompleted{
					Status: common.RequestResultFailed, ErrorCode: 2, ErrorMessage: "rejected",
				}},
				cancel: cancel,
			}
			require.EqualError(t, wait(c, id, ctx), "rejected (code 2)")
		})
	}
}
