package cmd

import (
	"testing"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestBalanceAndPaymentTokenArgs(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		token   string
		amount  string
		invalid bool
	}{
		{name: "positional", args: []string{"USDC"}, invalid: true},
		{name: "extra", args: []string{"--token", "USDC", "ETH"}, invalid: true},
		{name: "after_separator", args: []string{"--", "USDC"}, invalid: true},
		{name: "default", args: []string{}},
		{name: "long_flag", args: []string{"--token", "USDC"}, token: "USDC"},
		{name: "short_flag", args: []string{"-k", "USDC"}, token: "USDC"},
		{name: "extra_unit", args: []string{"-k", "USDC", "-a", "1", "ETH"}, amount: "1", invalid: true},
		{name: "unit_after_separator", args: []string{"-k", "USDC", "-a", "1", "--", "ETH"}, amount: "1", invalid: true},
		{name: "token_amount", args: []string{"-k", "USDC", "-a", "1"}, token: "USDC", amount: "1"},
		{name: "native_amount", args: []string{"--amount", "1 ETH"}, amount: "1 ETH"},
	} {
		cfg := &app.Config{}
		for _, cmd := range []*cobra.Command{
			NewGetPublicBalanceCommand(cfg).Command(),
			NewGetPrivateBalanceCommand(cfg, nil).Command(),
			NewGetPendingPaymentsCommand(cfg, nil).Command(),
			NewClaimPendingPaymentsCommand(cfg, nil).Command(),
			NewDepositCommand(cfg, nil).Command(),
			NewPrivateTransferCommand(cfg, nil).Command(),
			NewWithdrawCommand(cfg, nil).Command(),
		} {
			if tc.amount != "" && cmd.Flags().Lookup("amount") == nil {
				continue
			}
			t.Run(cmd.Name()+"/"+tc.name, func(t *testing.T) {
				cmd.SetArgs(tc.args)
				cmd.SilenceUsage = true
				cmd.SilenceErrors = true
				// Exercise Cobra parsing and validation without contacting RPC.
				ran := false
				cmd.RunE = func(cmd *cobra.Command, _ []string) error {
					ran = true
					return nil
				}
				err := cmd.Execute()
				if tc.invalid {
					require.False(t, ran)
					require.ErrorContains(t, err, "--token")
					require.ErrorContains(t, err, "-k")
					return
				}
				require.NoError(t, err)
				require.True(t, ran)
				token, err := cmd.Flags().GetString("token")
				require.NoError(t, err)
				require.Equal(t, tc.token, token)
				if tc.amount != "" {
					amount, err := cmd.Flags().GetString("amount")
					require.NoError(t, err)
					require.Equal(t, tc.amount, amount)
				}
			})
		}
	}
}
