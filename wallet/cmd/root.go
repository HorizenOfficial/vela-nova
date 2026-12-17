package cmd

import (
	"fmt"
	"os"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:  "novaw",
	Long: `NovaWallet is a simple command line wallet for the Horizen Nova application`,
	Run: func(cmd *cobra.Command, args []string) {
	},
}

type walletCommand interface {
	Command() *cobra.Command
	SetConfig(*app.Config)
}

func addWalletCommand(c walletCommand) {
	cmd := c.Command()
	// Cobra handles help before running this hook.
	cmd.PreRunE = func(cmd *cobra.Command, args []string) error {
		config, err := app.LoadConfigFromFile(app.ConfFileName)
		if err != nil {
			cmd.SilenceUsage = true
			return fmt.Errorf("loading configuration from file: %w", err)
		}
		c.SetConfig(config)
		return nil
	}
	rootCmd.AddCommand(cmd)
}

func Execute() {
	rootCmd.AddCommand(NewGenerateKeysCommand().Command())

	// Register flags without triggering the constructors' nil-config fallback.
	config := &app.Config{}
	addWalletCommand(NewGetAddressCommand(config))
	addWalletCommand(NewListPubKeysCommand(config))
	addWalletCommand(NewGetPublicBalanceCommand(config))
	addWalletCommand(NewRegisterUserCommand(config, nil))
	addWalletCommand(NewDepositCommand(config, nil))
	addWalletCommand(NewPrivateTransferCommand(config, nil))
	addWalletCommand(NewGetPrivateBalanceCommand(config, nil))
	addWalletCommand(NewDecryptReportCommand(config, nil))
	addWalletCommand(NewWithdrawCommand(config, nil))
	addWalletCommand(NewRequestReportCommand(config, nil))
	addWalletCommand(NewDownloadReportCommand(config, nil))
	addWalletCommand(NewDeployAppCommand(config, nil, app.ConfFileName))
	addWalletCommand(NewGetPendingPaymentsCommand(config, nil))
	addWalletCommand(NewClaimPendingPaymentsCommand(config, nil))
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}
