package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/HorizenOfficial/vela-common-go/subgraph"
	"github.com/HorizenOfficial/vela-nova/wallet/app"
	cmdtestutil "github.com/HorizenOfficial/vela-nova/wallet/cmd/testutil"
	"github.com/HorizenOfficial/vela/pkg/blockchain"
	pestestutil "github.com/HorizenOfficial/vela/pkg/blockchain/testutil"
	"github.com/HorizenOfficial/vela/pkg/common"
	"github.com/HorizenOfficial/vela/pkg/crypto"
	"github.com/ethereum/go-ethereum/accounts/abi/bind/v2"
	ethCommon "github.com/ethereum/go-ethereum/common"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

// triggerDeployFixture wires a DeployAppCommand to a simulated chain running the
// real ProcessorEndpoint, with a fresh wallet key that is funded and holds
// DEPLOYER_ROLE.
type triggerDeployFixture struct {
	helper   *pestestutil.SimTestHelper
	cmd      *DeployAppCommand
	cobraCmd *cobra.Command
	confFile string
	wasmSHA  string
	uploads  *atomic.Int32
	subgraph *recordingSubgraph
}

// recordingSubgraph reports every deploy as completed with status (OK by
// default) and records the request id the command waited on.
type recordingSubgraph struct {
	cmdtestutil.StubSubgraphClient
	deployRequestID common.RequestIdType
	status          common.RequestResultStatus
}

func (r *recordingSubgraph) GetDeployRequestCompletedByID(_ context.Context, id common.RequestIdType) (*subgraph.RequestCompleted, error) {
	r.deployRequestID = id
	return &subgraph.RequestCompleted{Status: r.status}, nil
}

func newTriggerDeployFixture(t *testing.T) *triggerDeployFixture {
	t.Helper()
	wasmBytes := []byte("dummy-wasm-module")
	wasmPath := writeTempWASM(t, wasmBytes)
	sha := shaHex(wasmBytes)
	confFile := cmdtestutil.WriteTempConf(t, &app.Config{})

	uploads := &atomic.Int32{}
	artifactServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uploads.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"artifactId": "sha256:" + sha,
			"wasmSha256": sha,
		})
	}))
	t.Cleanup(artifactServer.Close)

	helper := setupSimTestHelper(t, nil)
	t.Cleanup(helper.Close)

	key, err := crypto.GeneratePrivateKeySecp256k1()
	require.NoError(t, err)
	walletAddr := ethCommon.HexToAddress(key.PublicKey().Address())
	helper.WaitMined(helper.TransferFunds(helper.Deployer, walletAddr, big.NewInt(1e18)))
	helper.WaitMined(helper.GrantDeployerRole(walletAddr))

	processor := helper.ProcessorContractAddress
	cfg := &app.Config{
		KeySecp:                   key,
		ProcessorEndpointAddress:  &processor,
		AuthorityServiceURL:       artifactServer.URL,
		BlockchainPollingInterval: 1,
		BlockchainPollingTimeout:  5,
	}

	chainID, err := helper.Client().ChainID(context.Background())
	require.NoError(t, err)
	walletClient := blockchain.SetupNewBlockChainClientConnected(
		helper.Client(), processor, helper.TeeSignerAddress,
		bind.NewKeyedTransactor(key.PrivateKey, chainID),
	)

	cmd := NewDeployAppCommand(cfg, walletClient, confFile)
	sg := &recordingSubgraph{status: common.RequestResultOK}
	cmd.SubgraphClient = sg
	cobraCmd := cmd.Command()
	require.NoError(t, cobraCmd.Flags().Set("wasm", wasmPath))
	require.NoError(t, cobraCmd.Flags().Set("max-value-fee", "100 wei"))

	return &triggerDeployFixture{helper: helper, cmd: cmd, cobraCmd: cobraCmd, confFile: confFile, wasmSHA: sha, uploads: uploads, subgraph: sg}
}

// TestDeployAppCommand_WithTrigger_RegistersTrigger deploys through
// submitDeployRequestWithTrigger and checks that the contract registered the
// trigger for the assigned ApplicationID, which is persisted to wallet.conf.
func TestDeployAppCommand_WithTrigger_RegistersTrigger(t *testing.T) {
	f := newTriggerDeployFixture(t)
	trigger := f.helper.DeployTestTrigger(false, false)
	require.NoError(t, f.cobraCmd.Flags().Set("trigger", trigger.Hex()))

	out, err := execCapturingOutput(f.cmd)
	require.NoError(t, err)
	require.EqualValues(t, 1, f.uploads.Load())

	// The trigger is reported as registered only once the deploy has completed.
	completed := strings.Index(out, "Deploy app completed successfully")
	registered := strings.Index(out, "Trigger contract "+trigger.Hex()+" registered")
	require.NotEqual(t, -1, completed, out)
	require.Greater(t, registered, completed, out)

	savedCfg, err := app.LoadConfigFromFile(f.confFile)
	require.NoError(t, err)
	require.NotEqual(t, common.ApplicationIdType(0), savedCfg.ApplicationID)

	require.Equal(t, trigger, f.helper.GetTriggerContract(savedCfg.ApplicationID))
	require.Equal(t, uint64(savedCfg.ApplicationID), f.helper.GetTriggerAppId(trigger))

	// The deploy payload must still be the artifact descriptor.
	require.NotEqual(t, common.RequestIdType{}, f.subgraph.deployRequestID)
	req := f.helper.GetRequest(f.subgraph.deployRequestID)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(req.Payload, &payload))
	require.Equal(t, "artifact_ref", payload["mode"])
	require.Equal(t, "sha256:"+f.wasmSHA, payload["artifactId"])
}

// TestDeployAppCommand_WithTrigger_DeployFails_NotReportedRegistered: the
// contract rolls the trigger back when the deploy fails, so the wallet must not
// report it as registered.
func TestDeployAppCommand_WithTrigger_DeployFails_NotReportedRegistered(t *testing.T) {
	f := newTriggerDeployFixture(t)
	f.subgraph.status = common.RequestResultFailed
	trigger := f.helper.DeployTestTrigger(false, false)
	require.NoError(t, f.cobraCmd.Flags().Set("trigger", trigger.Hex()))

	out, err := execCapturingOutput(f.cmd)
	require.ErrorContains(t, err, "deploy app failed")
	require.NotContains(t, out, "registered")
}

// execCapturingOutput runs cmd.Exec and returns what it printed.
func execCapturingOutput(cmd *DeployAppCommand) (string, error) {
	var out bytes.Buffer
	cmd.out = &out
	err := cmd.Exec(context.Background())
	return out.String(), err
}

// TestDeployAppCommand_WithTrigger_FailsForEOA: an address with no code must be
// rejected client-side, before the WASM upload and before any transaction.
func TestDeployAppCommand_WithTrigger_FailsForEOA(t *testing.T) {
	f := newTriggerDeployFixture(t)
	eoa := f.helper.GenerateNewUser().From
	require.NoError(t, f.cobraCmd.Flags().Set("trigger", eoa.Hex()))

	err := f.cmd.Exec(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "is not a contract")
	require.EqualValues(t, 0, f.uploads.Load(), "wasm must not be uploaded when the trigger is invalid")

	// The fresh wallet key never sent a transaction.
	walletAddr := ethCommon.HexToAddress(f.cmd.Config.KeySecp.PublicKey().Address())
	nonce, err := f.helper.Client().PendingNonceAt(context.Background(), walletAddr)
	require.NoError(t, err)
	require.Zero(t, nonce, "no transaction must be sent when the trigger is invalid")

	savedCfg, err := app.LoadConfigFromFile(f.confFile)
	require.NoError(t, err)
	require.Equal(t, common.ApplicationIdType(0), savedCfg.ApplicationID)
}

// TestDeployAppCommand_WithTrigger_AlreadyRegistered surfaces the contract revert
// when the trigger is already bound to another application.
func TestDeployAppCommand_WithTrigger_AlreadyRegistered(t *testing.T) {
	f := newTriggerDeployFixture(t)
	trigger := f.helper.DeployTestTrigger(false, false)
	f.helper.WaitMined(f.helper.SubmitDeployRequestWithTrigger(nil, big.NewInt(100), trigger))
	require.NoError(t, f.cobraCmd.Flags().Set("trigger", trigger.Hex()))

	err := f.cmd.Exec(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "TriggerAlreadyRegistered")
}

func TestDeployAppCommand_WithTrigger_InvalidAddress(t *testing.T) {
	for name, value := range map[string]string{
		"empty":        "",
		"not hex":      "0xzz",
		"too short":    "0x1234",
		"no prefix":    "notanaddress",
		"zero address": "0x0000000000000000000000000000000000000000",
	} {
		t.Run(name, func(t *testing.T) {
			uploads := &atomic.Int32{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				uploads.Add(1)
			}))
			defer server.Close()

			cmd := NewDeployAppCommand(&app.Config{AuthorityServiceURL: server.URL}, nil, "")
			cobraCmd := cmd.Command()
			require.NoError(t, cobraCmd.Flags().Set("wasm", writeTempWASM(t, []byte("dummy-wasm-module"))))
			require.NoError(t, cobraCmd.Flags().Set("trigger", value))

			err := cmd.Exec(context.Background())
			require.Error(t, err)
			require.Contains(t, err.Error(), "--trigger")
			require.EqualValues(t, 0, uploads.Load())
		})
	}
}

func TestDeployAppCommand_WithTrigger_InvalidProcessor(t *testing.T) {
	key, err := crypto.GeneratePrivateKeySecp256k1()
	require.NoError(t, err)
	for _, name := range []string{"nil", "blank", "zero"} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(http.StatusBadRequest)
			}))
			defer server.Close()

			config := &app.Config{
				KeySecp:             key,
				AuthorityServiceURL: server.URL,
				RpcUrl:              server.URL,
			}
			if name == "zero" {
				config.ProcessorEndpointAddress = &ethCommon.Address{}
			}
			// Loading a blank ProcessorAddress also produces a non-nil zero address.
			confFile := cmdtestutil.WriteTempConf(t, config)
			cfg, err := app.LoadConfigFromFile(confFile)
			require.NoError(t, err)
			if name == "nil" {
				cfg.ProcessorEndpointAddress = nil
			}
			cmd := NewDeployAppCommand(cfg, nil, confFile)
			flags := cmd.Command().Flags()
			require.NoError(t, flags.Set("wasm", writeTempWASM(t, []byte("dummy-wasm-module"))))
			require.NoError(t, flags.Set("trigger", "0x1111111111111111111111111111111111111111"))
			err = cmd.Exec(context.Background())
			require.ErrorContains(t, err, "ProcessorAddress")
			require.Zero(t, calls.Load(), "invalid configuration must fail before RPC or upload")
		})
	}
}

// newMockTriggerDeploy wires a DeployAppCommand with --trigger to the mock chain
// client and an artifact server that counts uploads.
func newMockTriggerDeploy(t *testing.T, mockBC *deployAppTestBlockchainClient, trigger ethCommon.Address) (*DeployAppCommand, *atomic.Int32) {
	t.Helper()
	mockBC.expectTrigger = true
	wasmBytes := []byte("dummy-wasm-module")
	sha := shaHex(wasmBytes)

	uploads := &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		uploads.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"artifactId": "sha256:" + sha,
			"wasmSha256": sha,
		})
	}))
	t.Cleanup(server.Close)

	cfg := &app.Config{
		AuthorityServiceURL:       server.URL,
		BlockchainPollingInterval: 1,
		BlockchainPollingTimeout:  1,
	}
	cmd := NewDeployAppCommand(cfg, mockBC, cmdtestutil.WriteTempConf(t, &app.Config{}))
	cmd.out = &bytes.Buffer{}
	cobraCmd := cmd.Command()
	require.NoError(t, cobraCmd.Flags().Set("wasm", writeTempWASM(t, wasmBytes)))
	require.NoError(t, cobraCmd.Flags().Set("max-value-fee", "100 wei"))
	require.NoError(t, cobraCmd.Flags().Set("trigger", trigger.Hex()))
	return cmd, uploads
}

// TestDeployAppCommand_WithTrigger_CodeAtError: an RPC error while reading the
// trigger's code fails the deploy before the upload.
func TestDeployAppCommand_WithTrigger_CodeAtError(t *testing.T) {
	trigger := ethCommon.HexToAddress("0x00000000000000000000000000000000000000aa")
	rpcErr := errors.New("rpc unavailable")
	cmd, uploads := newMockTriggerDeploy(t, &deployAppTestBlockchainClient{codeErr: rpcErr}, trigger)

	err := cmd.Exec(context.Background())
	require.ErrorIs(t, err, rpcErr)
	require.ErrorContains(t, err, "--trigger: reading code at "+trigger.Hex())
	require.EqualValues(t, 0, uploads.Load(), "wasm must not be uploaded when the trigger cannot be checked")
}

// TestDeployAppCommand_WithTrigger_Timeout_MentionsTrigger: on a confirmation
// timeout the trigger's fate is unknown, so the error must say so.
func TestDeployAppCommand_WithTrigger_Timeout_MentionsTrigger(t *testing.T) {
	trigger := ethCommon.HexToAddress("0x00000000000000000000000000000000000000aa")
	cmd, _ := newMockTriggerDeploy(t, &deployAppTestBlockchainClient{code: []byte{0x60}}, trigger)
	cmd.SubgraphClient = cmdtestutil.StubSubgraphClient{} // never reports completion

	err := cmd.Exec(context.Background())
	require.ErrorIs(t, err, app.ErrPollingTimeout)
	require.ErrorContains(t, err, "trigger "+trigger.Hex()+" stays registered only if the deploy succeeds")
	require.NotContains(t, cmd.out.(*bytes.Buffer).String(), "registered")
}
