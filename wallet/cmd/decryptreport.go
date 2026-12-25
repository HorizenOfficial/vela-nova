package cmd

import (
	"context"
	"fmt"
	"os"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela/pkg/blockchain"
	"github.com/spf13/cobra"
)

type DecryptReportCommand struct {
	*app.ChainCommand
	filePath string
}

func NewDecryptReportCommand(config *app.Config, blockchainClient blockchain.Client) *DecryptReportCommand {
	cmd := &DecryptReportCommand{
		ChainCommand: app.NewChainCommand(config, blockchainClient),
	}
	return cmd
}

func (c *DecryptReportCommand) Command() *cobra.Command {
	cmd := &cobra.Command{
		Args:  cobra.NoArgs,
		Use:   "decryptreport",
		Short: `decrypt a deanonymization report specifying file that contains it`,
		Long:  `decrypt a deanonymization report specifying file that contains it`,
		RunE:  runWalletCommand(c.Exec),
	}
	cmd.Flags().StringVarP(&c.filePath, "path", "p", "", "The path of the file to decrypt (e.g., /path/to/file.txt).")
	return cmd
}

func (c *DecryptReportCommand) Exec(ctx context.Context) error {
	data, err := os.ReadFile(c.filePath)
	if err != nil {
		return fmt.Errorf("error reading file %s: %w", c.filePath, err)
	}
	report, err := app.ParseDeanonymizationReport(data)
	if err != nil {
		return fmt.Errorf("error parsing report from file %s: %w", c.filePath, err)
	}
	if err := c.InitChainClient(ctx); err != nil {
		return fmt.Errorf("error connecting to rpc node: %w", err)
	}
	defer c.CloseClient()

	decrypted, err := app.DecryptReport(ctx, c.BlockchainClient, c.Config.KeyP521, report)
	if err != nil {
		return fmt.Errorf("error decrypting report: %w", err)
	}
	fmt.Println("Decrypted report:")
	fmt.Printf("Application Id: %s\n", report.ApplicationID)
	fmt.Printf("Report Id: %s\n", report.ReportID)
	fmt.Printf("Request Id: %s\n", decrypted.RequestID)
	fmt.Printf("Report Data: %s\n", string(decrypted.ReportDataBytes))
	return nil
}
