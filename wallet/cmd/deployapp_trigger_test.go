package cmd

import (
	"context"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/HorizenOfficial/vela-common-go/subgraph"
	"github.com/HorizenOfficial/vela-nova/wallet/app"
	cmdtestutil "github.com/HorizenOfficial/vela-nova/wallet/cmd/testutil"
	pestestutil "github.com/HorizenOfficial/vela/pkg/blockchain/testutil"
	"github.com/HorizenOfficial/vela/pkg/common"
	"github.com/HorizenOfficial/vela/pkg/crypto"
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

// recordingSubgraph reports every deploy as completed and records the request
// id the command waited on.
type recordingSubgraph struct {
	cmdtestutil.StubSubgraphClient
	deployRequestID common.RequestIdType
}

func (r *recordingSubgraph) GetDeployRequestCompletedByID(_ context.Context, id common.RequestIdType) (*subgraph.RequestCompleted, error) {
	r.deployRequestID = id
	return &subgraph.RequestCompleted{Status: common.RequestResultOK}, nil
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

	cmd := NewDeployAppCommand(cfg, nil, confFile)
	sg := &recordingSubgraph{}
	cmd.SubgraphClient = sg
	cmd.TriggerBackend = helper.Client()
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

	require.NoError(t, f.cmd.Exec(context.Background()))
	require.EqualValues(t, 1, f.uploads.Load())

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
	require.Zero(t, f.helper.GetTriggerAppId(eoa))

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

func TestDeployAppCommand_WithTrigger_ZeroProcessor(t *testing.T) {
	key, err := crypto.GeneratePrivateKeySecp256k1()
	require.NoError(t, err)
	for name, processor := range map[string]*ethCommon.Address{
		"blank": nil,
		"zero":  {},
	} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(http.StatusBadRequest)
			}))
			defer server.Close()

			// Load the actual wallet.conf representation of a blank or zero address.
			confFile := cmdtestutil.WriteTempConf(t, &app.Config{
				KeySecp:                  key,
				ProcessorEndpointAddress: processor,
				AuthorityServiceURL:      server.URL,
				RpcUrl:                   server.URL,
			})
			cfg, err := app.LoadConfigFromFile(confFile)
			require.NoError(t, err)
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
