package cmd

import (
	"bytes"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela-nova/wallet/cmd/testutil"
	"github.com/stretchr/testify/require"
)

func TestWalletCommandExitStatus(t *testing.T) {
	// Execute calls os.Exit on failure, so run it in a child process.
	if os.Getenv("NOVAW_TEST_CLI") == "1" {
		os.Args = append([]string{"novaw"}, flag.Args()...)
		Execute()
		return
	}

	dir := filepath.Dir(testutil.WriteTempConf(t, &app.Config{}))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "report.json"), []byte("{}"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "invalid.json"), []byte("{"), 0600))
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"deployapp", "--wasm", "dummy.wasm", "--max-value-fee", "invalid"}, "invalid max fee amount"},
		{[]string{"deposit", "--amount", "1 ETH"}, "ApplicationID is not configured"},
		{[]string{"deposit", "--token="}, "--token cannot be empty"},
		{[]string{"deposit", "-k", ""}, "--token cannot be empty"},
		{[]string{"privatetransfer", "--token", ""}, "--token cannot be empty"},
		{[]string{"withdraw", "--token="}, "--token cannot be empty"},
		{[]string{"getpublicbalance", "--token="}, "--token cannot be empty"},
		{[]string{"getprivatebalance", "--token="}, "--token cannot be empty"},
		{[]string{"getpendingpayments", "--token="}, "--token cannot be empty"},
		{[]string{"claimpendingpayments", "--token="}, "--token cannot be empty"},
		{[]string{"registeruser"}, "ApplicationID is not configured"},
		{[]string{"privatetransfer", "--amount", "1 ETH"}, "ApplicationID is not configured"},
		{[]string{"withdraw", "--amount", "1 ETH"}, "ApplicationID is not configured"},
		{[]string{"requestreport"}, "ApplicationID is not configured"},
		{[]string{"downloadreport"}, "ApplicationID is not configured"},
		{[]string{"decryptreport", "--path", "report.json"}, "error connecting to rpc node: missing required configuration"},
		{[]string{"decryptreport", "--path", "missing.json"}, "error reading file missing.json"},
		{[]string{"decryptreport", "--path", "invalid.json"}, "error parsing report from file invalid.json"},
		{[]string{"getaddress"}, "Secp256k1 key not found"},
		{[]string{"getpublicbalance"}, "Secp256k1 key not found"},
		{[]string{"getprivatebalance"}, "ApplicationID is not configured"},
		{[]string{"getpendingpayments"}, "Secp256k1 key not found"},
		{[]string{"claimpendingpayments"}, "Secp256k1 key not found"},
	} {
		t.Run(tt.args[0], func(t *testing.T) {
			args := append([]string{"-test.run=^TestWalletCommandExitStatus$", "--"}, tt.args...)
			cmd := exec.CommandContext(t.Context(), os.Args[0], args...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "NOVAW_TEST_CLI=1")
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			stdout, err := cmd.Output()
			var exitErr *exec.ExitError
			require.ErrorAs(t, err, &exitErr)
			require.Equal(t, 1, exitErr.ExitCode())
			require.Empty(t, stdout)
			// A timestamped log.Fatal line also contains "Error: ", but Cobra starts with it.
			require.True(t, bytes.HasPrefix(stderr.Bytes(), []byte("Error: "+tt.want)), "unexpected stderr: %q", stderr.String())
			require.Equal(t, 1, bytes.Count(stderr.Bytes(), []byte("\n")))
		})
	}
}
