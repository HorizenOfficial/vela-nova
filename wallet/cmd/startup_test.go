package cmd

import (
	"bytes"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/stretchr/testify/require"
)

func TestWalletChainConfig(t *testing.T) {
	deposit := NewDepositCommand(&app.Config{}, nil)
	require.Nil(t, deposit.SubgraphClient)

	cfg := &app.Config{SubgraphURL: "http://localhost:8000"}
	deposit.SetConfig(cfg)
	require.Same(t, cfg, deposit.Config)
	require.NotNil(t, deposit.SubgraphClient)

	deposit.SetConfig(&app.Config{})
	require.Nil(t, deposit.SubgraphClient)
}

func TestWalletStartup(t *testing.T) {
	// Execute can call os.Exit. Run each invocation in its own working directory.
	if os.Getenv("NOVAW_TEST_STARTUP") == "1" {
		os.Args = append([]string{"novaw"}, flag.Args()...)
		Execute()
		return
	}

	const settings = "keySecp256k1=\nkeyP521=\nrpcUrl=\nProcessorAddress=\nTeeAuthenticatorAddress=\n"
	for _, cfg := range []struct {
		name, content, wantError string
	}{
		{"missing", "", "wallet.conf not found"},
		{"invalid", settings + "ApplicationID=bad\n", "invalid ApplicationID"},
		{"valid", settings, ""},
	} {
		for _, args := range [][]string{
			{"help"}, {"--help"}, {"deposit", "--help"}, {"generatekeys"}, {"listpubkeys"},
		} {
			t.Run(cfg.name+"/"+strings.Join(args, "_"), func(t *testing.T) {
				dir := t.TempDir()
				if cfg.content != "" {
					require.NoError(t, os.WriteFile(filepath.Join(dir, app.ConfFileName), []byte(cfg.content), 0o600))
				}
				argv := append([]string{"-test.run=^TestWalletStartup$", "--"}, args...)
				cmd := exec.CommandContext(t.Context(), os.Args[0], argv...)
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), "NOVAW_TEST_STARTUP=1")
				var stderr bytes.Buffer
				cmd.Stderr = &stderr
				stdout, err := cmd.Output()
				if args[0] == "listpubkeys" && cfg.wantError != "" {
					var exitErr *exec.ExitError
					require.ErrorAs(t, err, &exitErr)
					require.Equal(t, 1, exitErr.ExitCode())
					require.Contains(t, stderr.String(), cfg.wantError)
					require.Empty(t, stdout)
					return
				}
				require.NoError(t, err)
				require.Empty(t, stderr.String())
				switch args[0] {
				case "generatekeys":
					// Never include generated key material in assertion output.
					require.True(t, bytes.Contains(stdout, []byte("P521:")))
					require.True(t, bytes.Contains(stdout, []byte("secp:")))
				case "listpubkeys":
					require.Contains(t, string(stdout), "not set")
				default:
					require.Contains(t, string(stdout), "Usage:")
				}
			})
		}
	}
}
