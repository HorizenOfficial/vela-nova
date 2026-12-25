package cmd

import (
	"fmt"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela-nova/wallet/app/services"
	"github.com/spf13/cobra"
)

type GenerateKeysCommand struct {
	*app.AppCommand
}

func NewGenerateKeysCommand() *GenerateKeysCommand {
	return &GenerateKeysCommand{
		AppCommand: app.NewAppCommandNoConfig(),
	}
}

func (c *GenerateKeysCommand) Command() *cobra.Command {
	return newGenerateKeysCommand(services.GenerateKeysWithError)
}

func newGenerateKeysCommand(generate func() (string, string, error)) *cobra.Command {
	return &cobra.Command{
		Use:   "generatekeys",
		Args:  cobra.NoArgs,
		Short: `generate new private keys and print them on the terminal`,
		Long:  `generate new private keys and print them on the terminal`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			p521, secp, err := generate()
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "P521:\n%s\nsecp:\n%s\n", p521, secp)
			return err
		},
	}
}
