package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	cmdtestutil "github.com/HorizenOfficial/vela-nova/wallet/cmd/testutil"
	"github.com/HorizenOfficial/vela/pkg/common"
	ethCommon "github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

func TestDeployAppConfirmationTimeout(t *testing.T) {
	wasm := []byte("dummy-wasm-module")
	path := writeTempWASM(t, wasm)
	sha := shaHex(wasm)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"artifactId": "sha256:" + sha,
			"wasmSha256": sha,
		})
	}))
	t.Cleanup(server.Close)

	const trigger = "0x1111111111111111111111111111111111111111"
	for _, tc := range []struct {
		name      string
		trigger   bool
		saveFails bool
	}{
		{name: "plain"},
		{name: "trigger", trigger: true},
		{name: "plain/save failure", saveFails: true},
		{name: "trigger/save failure", trigger: true, saveFails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := &app.Config{
				AuthorityServiceURL:       server.URL,
				BlockchainPollingInterval: 1,
				BlockchainPollingTimeout:  1,
			}
			conf := cmdtestutil.WriteTempConf(t, &app.Config{})
			if tc.saveFails {
				// A missing parent directory also fails when the tests run as root.
				conf = filepath.Join(t.TempDir(), "missing", "wallet.conf")
			}
			client := &deployAppTestBlockchainClient{expectTrigger: tc.trigger, code: []byte{0x60}}
			deploy := NewDeployAppCommand(cfg, client, conf)
			deploy.SubgraphClient = cmdtestutil.SubgraphClientEmpty()
			var stdout, stderr bytes.Buffer
			deploy.out = &stdout
			command := deploy.Command()
			command.SetErr(&stderr)
			args := []string{"--wasm", path}
			if tc.trigger {
				args = append(args, "--trigger", trigger)
			}
			command.SetArgs(args)
			err := command.ExecuteContext(t.Context())

			require.Equal(t, byte(1), client.nextID, "submit the deployment exactly once")
			require.ErrorIs(t, err, app.ErrPollingTimeout)
			require.Contains(t, stderr.String(), "ApplicationID 42")
			require.Contains(t, stderr.String(), "Request ID: "+strings.Repeat("0", 63)+"1")
			require.Contains(t, stderr.String(), "Check its status before retrying")
			require.NotContains(t, stdout.String(), "completed successfully")
			require.NotContains(t, stdout.String(), "registered")
			if tc.trigger {
				require.Equal(t, 1, client.triggerCalls)
				require.Contains(t, stderr.String(), "trigger "+trigger+" stays registered only if the deploy succeeds")
			}
			if tc.saveFails {
				require.ErrorIs(t, err, os.ErrNotExist)
				require.Contains(t, stderr.String(), "failed to save ApplicationID to "+conf)
				require.NotContains(t, stdout.String()+stderr.String(), "saved to")
			} else {
				require.Contains(t, stderr.String(), "saved to "+conf)
				saved, err := app.LoadConfigFromFile(conf)
				require.NoError(t, err)
				require.Equal(t, common.NewApplicationId(42), saved.ApplicationID)
			}
		})
	}
}

func TestDeploymentWaitInterrupted(t *testing.T) {
	conf := cmdtestutil.WriteTempConf(t, &app.Config{ApplicationID: common.NewApplicationId(17)})
	before, err := os.ReadFile(conf)
	require.NoError(t, err)
	var output bytes.Buffer
	command := &DeployAppCommand{confFile: conf, out: &output}
	id := common.RequestIdType{1}
	trigger := ethCommon.HexToAddress("0x1234")
	cause := errors.New("user stopped waiting")

	for _, stop := range []error{context.Canceled, context.DeadlineExceeded} {
		err := command.finishDeployment(42, id, trigger, errors.Join(stop, cause))
		require.ErrorIs(t, err, stop)
		require.ErrorIs(t, err, cause)
		require.ErrorContains(t, err, "deploy confirmation interrupted")
		require.ErrorContains(t, err, "ApplicationID 42")
		require.ErrorContains(t, err, "Request ID: "+id.String())
		require.ErrorContains(t, err, "Check its status before retrying")
		require.ErrorContains(t, err, "trigger "+trigger.Hex()+" stays registered only if the deploy succeeds")
		require.NotContains(t, err.Error(), "saved to")
		require.NotContains(t, err.Error(), "timed out")
	}

	rejected := errors.New("executor rejected the deployment")
	err = command.finishDeployment(42, id, trigger, rejected)
	require.EqualError(t, err, "deploy app failed: executor rejected the deployment")
	require.ErrorIs(t, err, rejected)
	after, err := os.ReadFile(conf)
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.Empty(t, output.String())
}
