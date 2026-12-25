package cmd

import (
	"context"
	"fmt"
	"math/big"

	velacommon "github.com/HorizenOfficial/vela-common-go/common"
	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/spf13/cobra"
)

// ETH_TOKEN is the package-local alias for the canonical native-token sentinel
// in vela-common-go. Matches Structs.sol: address constant ETH_TOKEN = address(0).
var ETH_TOKEN = velacommon.ETH_TOKEN

const PROTOCOL_VERSION uint8 = 0
const BLOCK_BATCH_SIZE = 100000

// resolveContext returns cmd.Context() when set, falling back to
// context.Background() otherwise. Cobra leaves c.ctx nil unless the caller
// went through ExecuteContext, so every command's Run handler needs this
// defense before passing ctx to downstream code that may not tolerate nil.
func resolveContext(cmd *cobra.Command) context.Context {
	if ctx := cmd.Context(); ctx != nil {
		return ctx
	}
	return context.Background()
}

func runWalletCommand(exec func(context.Context) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, _ []string) error {
		// Flag validation has passed. Runtime errors don't need the usage text.
		cmd.SilenceUsage = true
		return exec(resolveContext(cmd))
	}
}

func parseAssetAmount(tokens *app.TokenRegistry, info *app.TokenInfo, value string) (*big.Int, error) {
	if info.Address == ETH_TOKEN {
		return parseWeiAmount(value)
	}
	return checkUint256(tokens.ParseAmount(value, info))
}

func parseWeiAmount(value string) (*big.Int, error) {
	return checkUint256(app.ParseEtherValue(value))
}

// Check the uint256 limit after applying the ETH denomination or ERC-20
// decimals. SetBytes would discard high bits from an oversized value.
func checkUint256(amount *big.Int, err error) (*big.Int, error) {
	if err != nil {
		return nil, err
	}
	if amount.BitLen() > 256 {
		return nil, fmt.Errorf("value exceeds uint256 range")
	}
	return amount, nil
}
