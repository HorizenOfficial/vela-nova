package cmd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela-nova/wallet/cmd/testutil"
	cryptotypes "github.com/HorizenOfficial/vela/pkg/common/crypto"
	"github.com/HorizenOfficial/vela/pkg/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Let commands reach the mock submission path if the preflight is missing.
type preflightClient struct {
	deployAppTestBlockchainClient
	teeKey   *cryptotypes.PublicKeyP521
	keyReads int
}

func (c *preflightClient) GetTeePublicKey(context.Context) (*cryptotypes.PublicKeyP521, error) {
	c.keyReads++
	return c.teeKey, nil
}

func TestSubgraphPreflight(t *testing.T) {
	secp, err := crypto.GeneratePrivateKeySecp256k1()
	require.NoError(t, err)
	user, err := crypto.GeneratePrivateKeyP521()
	require.NoError(t, err)
	tee, err := crypto.GeneratePrivateKeyP521()
	require.NoError(t, err)

	cfg := &app.Config{
		ApplicationID:             1,
		KeySecp:                   secp,
		KeyP521:                   user,
		BlockchainPollingInterval: 1,
		BlockchainPollingTimeout:  5,
	}
	const receiver = "0x0000000000000000000000000000000000000001"
	const fee = "100 wei"
	ctx := context.Background()

	for _, tc := range []struct {
		name string
		run  func(*preflightClient) error
	}{
		{"deposit", func(chain *preflightClient) error {
			cmd := NewDepositCommand(cfg, chain)
			cmd.depositAmount, cmd.maxFeeValue = "333 wei", fee
			return cmd.Exec(ctx)
		}},
		{"registeruser", func(chain *preflightClient) error {
			cmd := NewRegisterUserCommand(cfg, chain)
			cmd.maxFeeValue = fee
			return cmd.Exec(ctx)
		}},
		{"privatetransfer", func(chain *preflightClient) error {
			cmd := NewPrivateTransferCommand(cfg, chain)
			cmd.receiver, cmd.value, cmd.maxFeeValue = receiver, "1 wei", fee
			return cmd.Exec(ctx)
		}},
		{"withdraw", func(chain *preflightClient) error {
			cmd := NewWithdrawCommand(cfg, chain)
			cmd.receiver, cmd.value, cmd.maxFeeValue = receiver, "1 wei", fee
			return cmd.Exec(ctx)
		}},
		{"requestreport", func(chain *preflightClient) error {
			cmd := NewRequestReportCommand(cfg, chain)
			cmd.reportType, cmd.maxFeeValue = "balances", fee
			_, err := cmd.Exec(ctx)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chain := &preflightClient{teeKey: tee.PublicKey()}
			err := tc.run(chain)
			assert.Zero(t, chain.keyReads, "unexpected TEE public key lookup")
			assert.Empty(t, chain.pending, "a request was submitted without a confirmation client")
			require.ErrorContains(t, err, "SubgraphURL")
		})
	}
}

func TestSubgraphPreflightDeployApp(t *testing.T) {
	wasm := []byte("dummy-wasm-module")
	digest := shaHex(wasm)
	var uploads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		uploads.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"artifactId": "sha256:" + digest,
			"wasmSha256": digest,
		})
	}))
	defer server.Close()

	cfg := &app.Config{
		AuthorityServiceURL:       server.URL,
		BlockchainPollingInterval: 1,
		BlockchainPollingTimeout:  5,
	}
	chain := &deployAppTestBlockchainClient{}
	cmd := NewDeployAppCommand(cfg, chain, testutil.WriteTempConf(t, cfg))
	cmd.wasmPath = writeTempWASM(t, wasm)
	cmd.maxFeeValue = "100 wei"

	err := cmd.Exec(context.Background())
	assert.Zero(t, uploads.Load(), "unexpected WASM upload")
	assert.Empty(t, chain.deployPayload, "unexpected deploy request")
	require.ErrorContains(t, err, "SubgraphURL")
}

func TestSubgraphURLBeforeSubmission(t *testing.T) {
	for _, endpoint := range []string{"/graphql", "http:///graphql", "http://:8080/graphql", "ftp://index.invalid/graphql"} {
		t.Run(endpoint, func(t *testing.T) {
			cfg := &app.Config{ApplicationID: 7, SubgraphURL: endpoint, BlockchainPollingInterval: 1, BlockchainPollingTimeout: 2}
			_, err := app.LoadConfigFromFile(testutil.WriteTempConf(t, cfg))
			assert.ErrorContains(t, err, "SubgraphURL")

			chain := &preflightClient{}
			cmd := NewDepositCommand(cfg, chain)
			cmd.depositAmount, cmd.maxFeeValue = "333 wei", "100 wei"
			assert.ErrorContains(t, cmd.Exec(t.Context()), "SubgraphURL")
			require.Empty(t, chain.pending)
		})
	}

	for _, endpoint := range []string{"", "http://localhost:8000/graphql", "https://example.org/graphql?network=test"} {
		cfg, err := app.LoadConfigFromFile(testutil.WriteTempConf(t, &app.Config{SubgraphURL: endpoint}))
		require.NoError(t, err)
		cmd := NewDepositCommand(cfg, nil)
		if endpoint == "" {
			cmd.SubgraphClient = testutil.SubgraphClientOK()
		}
		require.NoError(t, cmd.RequireSubgraph())
	}
}
