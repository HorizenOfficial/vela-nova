package cmd

import (
	"testing"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela/pkg/common"
	"github.com/stretchr/testify/require"
)

func TestRequestReportValidationBeforeRPC(t *testing.T) {
	const validAddress = "0x0000000000000000000000000000000000000001"
	const zeroAddress = "0x0000000000000000000000000000000000000000"
	const rpcError = "connecting to rpc node"

	for _, tc := range []struct {
		name, reportType, address, want string
	}{
		{"unknown type", "unknown", "", "unsupported report type"},
		{"missing address", "tx_history", "", "--address is required"},
		{"malformed address", "tx_history", "bad!", "invalid address"},
		{"zero address", "tx_history", zeroAddress, "non-zero address"},
		{"valid history", "tx_history", validAddress, rpcError},
		{"balances", "balances", "", rpcError},
		{"default", "", "", rpcError},
		{"default with address", "", validAddress, "require --report-type tx_history"},
		{"balances with address", "balances", validAddress, "require --report-type tx_history"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Omit RPC settings so only valid inputs reach client initialization.
			cfg := &app.Config{ApplicationID: common.NewApplicationId(42)}
			c := NewRequestReportCommand(cfg, nil)
			cmd := c.Command()
			require.NoError(t, cmd.Flags().Set("report-type", tc.reportType))
			require.NoError(t, cmd.Flags().Set("address", tc.address))
			_, err := c.Exec(t.Context())
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestRequestReportHistoryTimeBounds(t *testing.T) {
	const rpcError = "connecting to rpc node"

	for _, tc := range []struct {
		name, from, to, want string
	}{
		{"negative start", "-1", "100", "--from-timestamp must be non-negative"},
		{"negative end", "100", "-1", "--to-timestamp must be non-negative"},
		{"reversed", "200", "100", "--from-timestamp must not exceed --to-timestamp"},
		{"equal", "100", "100", rpcError},
		{"start only", "100", "0", rpcError},
		{"end only", "0", "100", rpcError},
		{"no bounds", "0", "0", rpcError},
		{"ordered", "100", "200", rpcError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// A valid range reaches RPC initialization, which lacks configuration here.
			cfg := &app.Config{ApplicationID: common.NewApplicationId(42)}
			c := NewRequestReportCommand(cfg, nil)
			flags := c.Command().Flags()
			require.NoError(t, flags.Set("report-type", "tx_history"))
			require.NoError(t, flags.Set("address", "0x0000000000000000000000000000000000000001"))
			require.NoError(t, flags.Set("from-timestamp", tc.from))
			require.NoError(t, flags.Set("to-timestamp", tc.to))
			_, err := c.Exec(t.Context())
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestRequestReportRejectsAmbiguousArguments(t *testing.T) {
	const address = "0x0000000000000000000000000000000000000001"
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"empty type", []string{"--report-type="}, "--report-type must not be empty"},
		{"empty argument", []string{"--report-type", ""}, "--report-type must not be empty"},
		{"positional type", []string{"tx_history", "--address", address}, "--report-type"},
		{"extra argument", []string{"--report-type", "tx_history", "--address", address, "extra"}, "positional"},
		{"default with address", []string{"--address", address}, "--address requires --report-type tx_history"},
		{"balances with address", []string{"--report-type", "balances", "--address", address}, "--address requires --report-type tx_history"},
		{"default with start", []string{"--from-timestamp", "123"}, "--from-timestamp requires --report-type tx_history"},
		{"balances with end", []string{"--report-type", "balances", "--to-timestamp", "456"}, "--to-timestamp requires --report-type tx_history"},
		{"explicit zero", []string{"--to-timestamp=0"}, "--to-timestamp requires --report-type tx_history"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &app.Config{ApplicationID: common.NewApplicationId(42)}
			cmd := NewRequestReportCommand(cfg, nil).Command()
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true
			cmd.SetArgs(tc.args)
			require.ErrorContains(t, cmd.Execute(), tc.want)
		})
	}
}
