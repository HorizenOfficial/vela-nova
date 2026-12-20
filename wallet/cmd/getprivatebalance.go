package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math/big"
	"strings"

	"github.com/HorizenOfficial/vela-common-go/subgraph"
	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela/pkg/blockchain"
	"github.com/HorizenOfficial/vela/pkg/common"
	cryptotypes "github.com/HorizenOfficial/vela/pkg/common/crypto"
	"github.com/spf13/cobra"
)

const defaultScanDepth = 200

type GetPrivateBalanceCommand struct {
	*app.ChainCommand
	token string
}

func NewGetPrivateBalanceCommand(config *app.Config, customClient blockchain.Client) *GetPrivateBalanceCommand {
	chainCmd := app.NewChainCommand(config, customClient)
	return &GetPrivateBalanceCommand{
		ChainCommand: chainCmd,
	}
}

// findTokenBalance scans decrypted events backwards (most recent first) looking for
// an event whose tokenAddress matches the requested token. Returns the balance hex
// string, or "" if not found within the scan depth.
func findTokenBalance(
	ctx context.Context,
	subgraphClient subgraph.Client,
	teePubKey *cryptotypes.PublicKeyP521,
	privKey *cryptotypes.PrivateKeyP521,
	applicationID common.ApplicationIdType,
	seedSubTypes [][32]byte,
	tokenHex string,
	maxEvents int,
) (string, error) {
	if subgraphClient == nil {
		return "", fmt.Errorf("subgraph client not initialized")
	}
	if teePubKey == nil || privKey == nil {
		return "", fmt.Errorf("missing keys to decrypt user events")
	}

	if maxEvents <= 0 {
		return "", nil
	}

	var balance string
	scanned := 0
	err := walkUserEvents(ctx, subgraphClient, teePubKey, *privKey, applicationID, seedSubTypes, func(plain []byte) bool {
		var event map[string]any
		if err := json.Unmarshal(plain, &event); err != nil || event["balance"] == nil {
			return true
		}
		// Count balance events for all tokens, preserving the configured depth.
		scanned++
		rawAddr, present := event["tokenAddress"]
		if !present {
			// Only legacy ETH events omit the address. An explicit null is invalid.
			rawAddr = ETH_TOKEN.Hex()
		}
		if addr, ok := rawAddr.(string); ok && strings.EqualFold(addr, tokenHex) {
			if value, ok := event["balance"].(string); ok {
				balance = value
				return false
			}
		}
		return scanned < maxEvents
	})
	if err != nil {
		return "", fmt.Errorf("can't retrieve events: %w", err)
	}
	return balance, nil
}

// Exec runs the getprivatebalance flow outside of the Cobra wrapper. Returns
// (balance, tokenInfo, scanDepth, err). A nil balance with nil err means
// "no balance found within scanDepth events" — callers should communicate this
// distinctly from a zero balance. Exported so test drivers can invoke it
// directly after setting flag-bound struct fields.
func (c *GetPrivateBalanceCommand) Exec(ctx context.Context) (*big.Int, *app.TokenInfo, int, error) {
	if err := c.RequireApplicationID(); err != nil {
		return nil, nil, 0, err
	}

	tokenInfo, err := c.Config.Tokens.ResolveToken(c.token)
	if err != nil {
		return nil, nil, 0, err
	}

	if err := c.InitChainClient(ctx); err != nil {
		return nil, tokenInfo, 0, fmt.Errorf("connecting to rpc node: %w", err)
	}
	defer c.CloseClient()

	if c.SubgraphClient == nil {
		return nil, tokenInfo, 0, fmt.Errorf("subgraph client not initialized (missing SubgraphURL)")
	}

	teePubKey, err := c.BlockchainClient.GetTeePublicKey(ctx)
	if err != nil {
		return nil, tokenInfo, 0, fmt.Errorf("failed to get TEE public key: %w", err)
	}

	if c.Config.KeySecp == nil {
		return nil, tokenInfo, 0, fmt.Errorf("secp256k1 key not found in the wallet (required to derive event subtypes)")
	}
	seed, err := GenerateSeed(c.Config.KeySecp)
	if err != nil {
		return nil, tokenInfo, 0, fmt.Errorf("failed to generate seed: %w", err)
	}
	seedSubTypes := EventSubTypesFromSeed(seed, DefaultSubtypeN)

	tokenHex := strings.ToLower(tokenInfo.Address.Hex())

	scanDepth := c.Config.PrivateBalanceScanDepth
	if scanDepth <= 0 {
		scanDepth = defaultScanDepth
	}

	balanceHex, err := findTokenBalance(ctx, c.SubgraphClient, teePubKey, c.Config.KeyP521, c.Config.ApplicationID, seedSubTypes, tokenHex, scanDepth)
	if err != nil {
		return nil, tokenInfo, scanDepth, fmt.Errorf("failed to find balance: %w", err)
	}

	if balanceHex == "" {
		return nil, tokenInfo, scanDepth, nil
	}

	var balance common.Big
	if err := json.Unmarshal([]byte(`"`+balanceHex+`"`), &balance); err != nil {
		return nil, tokenInfo, scanDepth, fmt.Errorf("failed to parse balance: %w", err)
	}

	return balance.ToInt(), tokenInfo, scanDepth, nil
}

func (c *GetPrivateBalanceCommand) Command() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "getprivatebalance",
		Short: `get private balance associated to the wallet address`,
		Long:  `get private balance associated to the wallet address`,
		Run: func(cmd *cobra.Command, args []string) {
			balance, tokenInfo, scanDepth, err := c.Exec(resolveContext(cmd))
			if err != nil {
				log.Fatalf("Error: %v", err)
			}
			if balance == nil {
				fmt.Printf("No %s balance found in the last %d events.\n", tokenInfo.Symbol, scanDepth)
				fmt.Println("For an authoritative balance, use: requestreport --report-type balances")
				return
			}
			fmt.Println(c.Config.Tokens.FormatAmount(balance, tokenInfo))
		},
	}
	cmd.Flags().StringVarP(&c.token, "token", "k", "", "Token symbol or address (default: ETH)")
	return cmd
}
