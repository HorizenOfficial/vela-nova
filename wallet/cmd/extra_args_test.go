package cmd

import (
	"errors"
	"testing"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestWalletCommandsRejectExtraArgs(t *testing.T) {
	// Stop before configuration loading, key generation, file access or RPC.
	stop := errors.New("reached pre-run")
	for _, tc := range []struct {
		name  string
		extra []string
	}{
		{"valid", nil},
		{"positional", []string{"42"}},
		{"after_separator", []string{"--", "42"}},
	} {
		cfg := &app.Config{}
		for _, c := range []struct {
			cmd   *cobra.Command
			flags []string
		}{
			{NewGetAddressCommand(cfg).Command(), nil},
			{NewListPubKeysCommand(cfg).Command(), nil},
			{NewGenerateKeysCommand().Command(), nil},
			{NewRegisterUserCommand(cfg, nil).Command(), []string{"--max-value-fee", "1 wei"}},
			{NewDecryptReportCommand(cfg, nil).Command(), []string{"--path", "my report.json"}},
		} {
			t.Run(c.cmd.Name()+"/"+tc.name, func(t *testing.T) {
				root := &cobra.Command{Use: "novaw", SilenceErrors: true, SilenceUsage: true}
				c.cmd.PreRunE = func(*cobra.Command, []string) error { return stop }
				root.AddCommand(c.cmd)
				args := append([]string{c.cmd.Name()}, c.flags...)
				root.SetArgs(append(args, tc.extra...))
				err := root.Execute()
				if len(tc.extra) == 0 {
					require.ErrorIs(t, err, stop)
					return
				}
				require.ErrorContains(t, err, "42")
			})
		}
	}
}
