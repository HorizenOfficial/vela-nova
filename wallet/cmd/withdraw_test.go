package cmd

import (
	"bytes"
	"fmt"
	"io"
	"math/big"
	"os"
	"testing"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela-nova/wallet/cmd/testutil"
	"github.com/HorizenOfficial/vela/pkg/blockchain"
	"github.com/HorizenOfficial/vela/pkg/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWithdrawCmd(t *testing.T) {
	// Redirect stdout
	old := os.Stdout
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = w

	key1, err := crypto.GeneratePrivateKeySecp256k1()
	require.NoError(t, err)
	key2, err := crypto.GeneratePrivateKeyP521()
	require.NoError(t, err)

	teeKey, err := crypto.GeneratePrivateKeyP521()
	require.NoError(t, err)
	testHelper := setupSimTestHelper(t, teeKey.PublicKey().Bytes())
	defer testHelper.Close()

	appID := testutil.DeployTestApplication(t, testHelper)

	var blockchainClient blockchain.Client = testutil.SetupNewBlockChainClient(testHelper)
	// Execute the command
	cfg := &app.Config{
		KeySecp:                   key1,
		KeyP521:                   key2,
		ApplicationID:             appID,
		BlockchainPollingInterval: 2,
		BlockchainPollingTimeout:  10,
	}
	testutil.WriteTempConf(t, cfg)
	withdrawCmd := NewWithdrawCommand(cfg, blockchainClient)
	withdrawCmd.SubgraphClient = testutil.SubgraphClientOK()
	cmd := withdrawCmd.Command()

	cmd.Flags().Set("amount", "333 wei")
	cmd.Flags().Set("max-value-fee", "100 wei")
	cmd.Flags().Set("to", key1.PublicKey().Address())

	// To be honest, it should be a StateUpdate but the test it is enough for now
	go testutil.CompleteNextRequest(t, testHelper, big.NewInt(50), big.NewInt(50))

	cmd.Run(cmd, nil)

	// Restore stdout
	w.Close()
	os.Stdout = old

	var buf bytes.Buffer
	io.Copy(&buf, r)
	output := buf.String()

	fmt.Println(output)
	recipient, err := app.ValidateAndChecksumAddress(key1.PublicKey().Address())
	require.NoError(t, err)
	assert.Contains(t, output, "Withdrawal completed successfully,")
	assert.Contains(t, output, "Run 'claimpendingpayments --token ETH' from the recipient wallet ("+recipient.Hex()+").")
}

func TestWithdrawCmdUSDCToAnotherWallet(t *testing.T) {
	sender, err := crypto.GeneratePrivateKeySecp256k1()
	require.NoError(t, err)
	userKey, err := crypto.GeneratePrivateKeyP521()
	require.NoError(t, err)
	teeKey, err := crypto.GeneratePrivateKeyP521()
	require.NoError(t, err)
	testHelper := setupSimTestHelper(t, teeKey.PublicKey().Bytes())
	defer testHelper.Close()

	cfg := &app.Config{
		KeySecp:                   sender,
		KeyP521:                   userKey,
		ApplicationID:             testutil.DeployTestApplication(t, testHelper),
		BlockchainPollingInterval: 2,
		BlockchainPollingTimeout:  10,
		Tokens:                    makeUSDCRegistry(t),
	}
	withdraw := NewWithdrawCommand(cfg, testutil.SetupNewBlockChainClient(testHelper))
	withdraw.SubgraphClient = testutil.SubgraphClientOK()
	cmd := withdraw.Command()
	cmd.SetArgs([]string{"--amount", "1.25", "--token", "usdc", "--to", "0x52908400098527886e0f7030069857d2e4169ee7"})

	r, w, err := os.Pipe()
	require.NoError(t, err)
	defer r.Close()
	old := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = old }()

	go testutil.CompleteNextRequest(t, testHelper, big.NewInt(50), big.NewInt(50))
	runErr := cmd.Execute()
	os.Stdout = old
	require.NoError(t, w.Close())
	require.NoError(t, runErr)
	output, err := io.ReadAll(r)
	require.NoError(t, err)
	assert.Contains(t, string(output), "Run 'claimpendingpayments --token USDC' from the recipient wallet (0x52908400098527886E0F7030069857D2E4169EE7).")
}

func TestWithdrawCmdFailure(t *testing.T) {
	// Redirect stdout
	old := os.Stdout
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = w

	key1, err := crypto.GeneratePrivateKeySecp256k1()
	require.NoError(t, err)
	key2, err := crypto.GeneratePrivateKeyP521()
	require.NoError(t, err)

	teeKey, err := crypto.GeneratePrivateKeyP521()
	require.NoError(t, err)
	testHelper := setupSimTestHelper(t, teeKey.PublicKey().Bytes())
	defer testHelper.Close()

	appID := testutil.DeployTestApplication(t, testHelper)

	var blockchainClient blockchain.Client = testutil.SetupNewBlockChainClient(testHelper)
	// Execute the command
	cfg := &app.Config{
		KeySecp:                   key1,
		KeyP521:                   key2,
		ApplicationID:             appID,
		BlockchainPollingInterval: 2,
		BlockchainPollingTimeout:  10,
	}
	testutil.WriteTempConf(t, cfg)
	withdrawCmd := NewWithdrawCommand(cfg, blockchainClient)
	withdrawCmd.SubgraphClient = testutil.SubgraphClientFailure()
	cmd := withdrawCmd.Command()

	cmd.Flags().Set("amount", "333 wei")
	cmd.Flags().Set("max-value-fee", "100 wei")
	cmd.Flags().Set("to", key1.PublicKey().Address())

	go testutil.FailNextRequest(t, testHelper)

	cmd.Run(cmd, nil)

	// Restore stdout
	w.Close()
	os.Stdout = old

	var buf bytes.Buffer
	io.Copy(&buf, r)
	output := buf.String()

	fmt.Println(output)
	assert.Contains(t, output, "Withdrawal failed: internal error (code 2)")

}
