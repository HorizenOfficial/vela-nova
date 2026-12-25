package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela-nova/wallet/cmd/testutil"
	"github.com/HorizenOfficial/vela/pkg/common"
	"github.com/HorizenOfficial/vela/pkg/crypto"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestSubmittedRequestTimeout(t *testing.T) {
	for _, name := range []string{"registeruser", "deposit", "privatetransfer", "withdraw"} {
		t.Run(name, func(t *testing.T) {
			key, err := crypto.GeneratePrivateKeySecp256k1()
			require.NoError(t, err)
			userKey, err := crypto.GeneratePrivateKeyP521()
			require.NoError(t, err)
			teeKey, err := crypto.GeneratePrivateKeyP521()
			require.NoError(t, err)
			chain := setupSimTestHelper(t, teeKey.PublicKey().Bytes())
			defer chain.Close()
			cfg := &app.Config{
				KeySecp:                   key,
				KeyP521:                   userKey,
				ApplicationID:             testutil.DeployTestApplication(t, chain),
				BlockchainPollingInterval: 1,
				BlockchainPollingTimeout:  1,
			}
			client := testutil.SetupNewBlockChainClient(chain)
			// Submit to the simulated chain but never expose a completion.
			index := testutil.SubgraphClientEmpty()
			var command *cobra.Command
			args := []string{"--max-value-fee", "100 wei"}
			if name != "registeruser" {
				args = append(args, "--amount", "333 wei")
			}
			if name == "privatetransfer" || name == "withdraw" {
				args = append(args, "--to", key.PublicKey().Address())
			}
			switch name {
			case "registeruser":
				c := NewRegisterUserCommand(cfg, client)
				c.SubgraphClient = index
				command = c.Command()
			case "deposit":
				c := NewDepositCommand(cfg, client)
				c.SubgraphClient = index
				command = c.Command()
			case "privatetransfer":
				c := NewPrivateTransferCommand(cfg, client)
				c.SubgraphClient = index
				command = c.Command()
			case "withdraw":
				c := NewWithdrawCommand(cfg, client)
				c.SubgraphClient = index
				command = c.Command()
			}

			var stderr bytes.Buffer
			command.SetErr(&stderr)
			command.SetArgs(args)
			runErr := command.ExecuteContext(t.Context())
			require.ErrorIs(t, runErr, app.ErrPollingTimeout)

			// Check the returned error and Cobra's diagnostic against the actual submission.
			reader := testutil.SetupNewBlockChainClient(chain)
			defer reader.Close()
			_, pending, _, err := reader.GetPendingRequestsWithStateRoot(t.Context(), 2)
			require.NoError(t, err)
			require.Len(t, pending, 1)
			require.NotZero(t, pending[0].RequestID)
			require.ErrorContains(t, runErr, fmt.Sprintf("Request ID: %s", pending[0].RequestID))
			require.ErrorContains(t, runErr, "submitted but not confirmed")
			require.NotContains(t, runErr.Error(), "failed")
			require.Contains(t, stderr.String(), runErr.Error())
		})
	}
}

func TestInterruptedConfirmation(t *testing.T) {
	id := common.RequestIdType{1}
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded, app.ErrPollingTimeout} {
		t.Run(cause.Error(), func(t *testing.T) {
			err := confirmationError("Deposit", id, fmt.Errorf("waiting: %w", cause))
			require.ErrorIs(t, err, cause)
			require.ErrorContains(t, err, "submitted but not confirmed")
			require.ErrorContains(t, err, fmt.Sprintf("Request ID: %s", id))
			require.ErrorContains(t, err, "Check its status before retrying")
			require.NotContains(t, err.Error(), "failed")
		})
	}

	rejected := errors.New("rejected (code 2)")
	err := confirmationError("Deposit", id, rejected)
	require.ErrorIs(t, err, rejected)
	require.EqualError(t, err, "Deposit failed: rejected (code 2)")
}
