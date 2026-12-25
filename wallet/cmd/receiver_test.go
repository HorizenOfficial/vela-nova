package cmd

import (
	"context"
	"strings"
	"testing"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/stretchr/testify/require"
)

func TestZeroReceiverBeforeRPC(t *testing.T) {
	// No RPC endpoint is configured. Check every accepted spelling after normalization.
	cfg := &app.Config{ApplicationID: 1}
	zero := strings.Repeat("0", 40)
	for _, receiver := range []string{"0x" + zero, zero, "  0X" + zero + "  "} {
		transfer := NewPrivateTransferCommand(cfg, nil)
		transfer.receiver, transfer.value, transfer.maxFeeValue = receiver, "1 ETH", "100 wei"
		withdraw := NewWithdrawCommand(cfg, nil)
		withdraw.receiver, withdraw.value, withdraw.maxFeeValue = receiver, "1 ETH", "100 wei"

		for name, exec := range map[string]func(context.Context) error{
			"privatetransfer": transfer.Exec,
			"withdraw":        withdraw.Exec,
		} {
			t.Run(name+"/"+receiver, func(t *testing.T) {
				require.ErrorContains(t, exec(context.Background()), "invalid receiver address: zero address is not allowed")
			})
		}
	}
}
