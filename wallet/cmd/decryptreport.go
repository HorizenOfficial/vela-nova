package cmd

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"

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
		Use:   "decryptreport",
		Short: "decrypt a saved deanonymization report",
		Long:  "Decrypt a report saved with downloadreport --decrypt=false. The default download is already decrypted.",
		RunE:  runWalletCommand(c.Exec),
	}
	cmd.Flags().StringVarP(&c.filePath, "path", "p", "", "The path of the file to decrypt (e.g., /path/to/file.txt).")
	return cmd
}

func (c *DecryptReportCommand) Exec(ctx context.Context) error {
	if strings.TrimSpace(c.filePath) == "" {
		return fmt.Errorf("--path is required")
	}
	data, err := os.ReadFile(c.filePath)
	if err != nil {
		return fmt.Errorf("error reading file %s: %w", c.filePath, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return fmt.Errorf("empty report file %s", c.filePath)
	}
	report, err := app.ParseDeanonymizationReport(data)
	if err != nil {
		return fmt.Errorf("error parsing report from file %s: %w", c.filePath, err)
	}
	if len(report.EncryptedReport) == 0 {
		return fmt.Errorf("missing or empty encryptedReport in %s (use downloadreport --decrypt=false to save an encrypted report)", c.filePath)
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
