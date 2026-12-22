package cmd

import (
	"bytes"
	"io"
	"os"
	"testing"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela-nova/wallet/cmd/testutil"
	"github.com/HorizenOfficial/vela/pkg/blockchain"
	"github.com/HorizenOfficial/vela/pkg/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClaimPendingPaymentsCmd(t *testing.T) {
	// Redirect stdout
	old := os.Stdout
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = w

	key1, err := crypto.GeneratePrivateKeySecp256k1()
	require.NoError(t, err)

	testHelper := setupSimTestHelper(t, nil)
	defer testHelper.Close()

	var blockchainClient blockchain.Client = testutil.SetupNewBlockChainClient(testHelper)

	cfg := &app.Config{KeySecp: key1}
	testutil.WriteTempConf(t, cfg)
	claimPendingCmd := NewClaimPendingPaymentsCommand(cfg, blockchainClient)
	cmd := claimPendingCmd.Command()

	cmd.SetArgs([]string{})
	runErr := cmd.Execute()

	// Restore stdout
	w.Close()
	os.Stdout = old
	require.NoError(t, runErr)

	var buf bytes.Buffer
	io.Copy(&buf, r)
	output := buf.String()

	assert.Contains(t, output, "Nothing to claim")
}

func TestClaimPendingPaymentsCmdNoKey(t *testing.T) {
	cmd := NewClaimPendingPaymentsCommand(&app.Config{}, nil).Command()
	cmd.SetArgs([]string{})
	require.ErrorContains(t, cmd.Execute(), "Secp256k1 key not found")
}
