package cmd

import (
	"context"
	"fmt"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/spf13/cobra"
)

type GetAddressCommand struct {
	*app.AppCommand
}

func NewGetAddressCommand(config *app.Config) *GetAddressCommand {
	return &GetAddressCommand{
		AppCommand: app.NewAppCommand(config),
	}
}

func (c *GetAddressCommand) Command() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "getaddress",
		Args:  cobra.NoArgs,
		Short: `display Ethereum public address of this wallet`,
		Long:  `display Ethereum public address of this wallet`,
		RunE: runWalletCommand(func(context.Context) error {
			if c.Config.KeySecp == nil {
				return fmt.Errorf("Secp256k1 key not found in the wallet")
			}
			fmt.Println(c.Config.KeySecp.PublicKey().Address())
			return nil
		}),
	}
	return cmd
}
