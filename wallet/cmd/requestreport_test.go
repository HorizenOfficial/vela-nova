package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"testing"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela-nova/wallet/cmd/testutil"
	"github.com/HorizenOfficial/vela/pkg/common"
	cryptotypes "github.com/HorizenOfficial/vela/pkg/common/crypto"
	"github.com/HorizenOfficial/vela/pkg/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRequestReportCmd(t *testing.T) {
	teeKey, err := crypto.GeneratePrivateKeyP521()
	require.NoError(t, err)
	testHelper := setupSimTestHelper(t, teeKey.PublicKey().Bytes())
	defer testHelper.Close()

	appID := testutil.DeployTestApplication(t, testHelper)

	Key1 := &cryptotypes.PrivateKeySecp256k1{PrivateKey: testHelper.ManagerPrivKey}
	key2, err := crypto.GeneratePrivateKeyP521()
	require.NoError(t, err)

	// Set the authority to be the testHelper manager account for the deployed app
	tx := testHelper.AddAuthority(new(big.Int).SetUint64(uint64(appID)), testHelper.ManagerAccount.From)
	testHelper.WaitMined(tx)

	t.Run("Command successful", func(t *testing.T) {
		// Redirect stdout
		old := os.Stdout
		r, w, err := os.Pipe()
		require.NoError(t, err)
		os.Stdout = w

		// Execute the command
		blockchainClient := testutil.SetupNewBlockChainClient(testHelper)
		cfg := &app.Config{
			KeySecp:                   Key1,
			KeyP521:                   key2,
			ApplicationID:             appID,
			BlockchainPollingInterval: 2,
			BlockchainPollingTimeout:  60,
		}
		testutil.WriteTempConf(t, cfg)
		reportCmd := NewRequestReportCommand(cfg, blockchainClient)
		reportCmd.SubgraphClient = testutil.SubgraphClientOK()
		cmd := reportCmd.Command()
		cmd.SetArgs([]string{"--max-value-fee", "100 wei"})

		go testutil.CompleteNextRequest(t, testHelper, big.NewInt(80), big.NewInt(20))
		runErr := cmd.Execute()

		// Restore stdout
		w.Close()
		os.Stdout = old
		require.NoError(t, runErr)

		var buf bytes.Buffer
		io.Copy(&buf, r)
		output := buf.String()

		fmt.Println(output)
		assert.Contains(t, output, "Deanonymization request completed successfully")

	})

	t.Run("Command failed", func(t *testing.T) {
		// Execute the command
		blockchainClient := testutil.SetupNewBlockChainClient(testHelper)
		cfg := &app.Config{
			KeySecp:                   Key1,
			KeyP521:                   key2,
			ApplicationID:             appID,
			BlockchainPollingInterval: 2,
			BlockchainPollingTimeout:  60,
		}
		testutil.WriteTempConf(t, cfg)
		reportCmd := NewRequestReportCommand(cfg, blockchainClient)
		reportCmd.SubgraphClient = testutil.SubgraphClientFailure()
		cmd := reportCmd.Command()
		cmd.SetArgs([]string{"--max-value-fee", "100 wei"})

		go testutil.FailNextRequest(t, testHelper)
		require.ErrorContains(t, cmd.Execute(), "Deanonymization request failed: internal error (code 2)")
	})

	t.Run("Timeout preserves the submitted report ID", func(t *testing.T) {
		cfg := &app.Config{
			KeySecp:                   Key1,
			KeyP521:                   key2,
			ApplicationID:             appID,
			BlockchainPollingInterval: 1,
			BlockchainPollingTimeout:  1,
		}
		reportCmd := NewRequestReportCommand(cfg, testutil.SetupNewBlockChainClient(testHelper))
		reportCmd.SubgraphClient = testutil.SubgraphClientEmpty()
		cmd := reportCmd.Command()
		cmd.SetArgs([]string{})
		var stderr bytes.Buffer
		cmd.SetErr(&stderr)

		// Leave the request pending. The user needs its ID even without confirmation.
		require.ErrorIs(t, cmd.Execute(), app.ErrPollingTimeout)
		client := testutil.SetupNewBlockChainClient(testHelper)
		defer client.Close()
		_, pending, _, err := client.GetPendingRequestsWithStateRoot(t.Context(), 1)
		require.NoError(t, err)
		require.Len(t, pending, 1)
		reportID := fmt.Sprintf("%d_%s", appID, pending[0].RequestID)
		require.Contains(t, stderr.String(), reportID)
		require.NotContains(t, stderr.String(), "request failed")
	})
}

func TestInterruptedReportConfirmation(t *testing.T) {
	appID := common.NewApplicationId(42)
	id := common.RequestIdType{1}
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded, app.ErrPollingTimeout} {
		t.Run(cause.Error(), func(t *testing.T) {
			err := reportConfirmationError(appID, id, fmt.Errorf("waiting: %w", cause))
			require.ErrorIs(t, err, cause)
			require.ErrorContains(t, err, "submitted but not confirmed")
			require.ErrorContains(t, err, fmt.Sprintf("Report id: 42_%s", id))
			require.NotContains(t, err.Error(), "failed")
		})
	}

	rejected := errors.New("rejected (code 2)")
	err := reportConfirmationError(appID, id, rejected)
	require.ErrorIs(t, err, rejected)
	require.EqualError(t, err, "Deanonymization request failed: rejected (code 2)")
}
