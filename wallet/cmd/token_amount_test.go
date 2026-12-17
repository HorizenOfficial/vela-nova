package cmd

import (
	"context"
	"testing"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/magiconair/properties"
	"github.com/stretchr/testify/require"
)

func TestInvalidTokenAmountBeforeRPC(t *testing.T) {
	const to = "0x1111111111111111111111111111111111111111"
	props, err := properties.LoadString("token.USDC.address=0x2222222222222222222222222222222222222222\ntoken.USDC.decimals=6\n")
	require.NoError(t, err)
	tokens, err := app.LoadTokenRegistry(props)
	require.NoError(t, err)
	// No RPC endpoint is configured. Each command must fail during parsing.
	cfg := &app.Config{ApplicationID: 1, Tokens: tokens}
	deposit := NewDepositCommand(cfg, nil)
	deposit.token, deposit.depositAmount, deposit.maxFeeValue = "USDC", "-0.5", "100 wei"
	transfer := NewPrivateTransferCommand(cfg, nil)
	transfer.token, transfer.value, transfer.maxFeeValue, transfer.receiver = "USDC", "1.-5", "100 wei", to
	withdraw := NewWithdrawCommand(cfg, nil)
	withdraw.token, withdraw.value, withdraw.maxFeeValue, withdraw.receiver = "USDC", ".", "100 wei", to

	for name, exec := range map[string]func(context.Context) error{
		"deposit":         deposit.Exec,
		"privatetransfer": transfer.Exec,
		"withdraw":        withdraw.Exec,
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorContains(t, exec(context.Background()), "invalid amount: expected an unsigned decimal")
		})
	}
}
