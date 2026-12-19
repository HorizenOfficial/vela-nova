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
