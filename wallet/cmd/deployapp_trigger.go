package cmd

import (
	"context"
	"fmt"

	"github.com/HorizenOfficial/vela/pkg/blockchain"
	ethCommon "github.com/ethereum/go-ethereum/common"
)

func parseTriggerAddress(value string) (ethCommon.Address, error) {
	if !ethCommon.IsHexAddress(value) {
		return ethCommon.Address{}, fmt.Errorf("--trigger: invalid address %q", value)
	}
	addr := ethCommon.HexToAddress(value)
	if addr == (ethCommon.Address{}) {
		return ethCommon.Address{}, fmt.Errorf("--trigger: zero address is not allowed")
	}
	return addr, nil
}

// requireContract fails if no code is deployed at addr (EOA or empty account).
func requireContract(ctx context.Context, client blockchain.Client, addr ethCommon.Address) error {
	code, err := client.CodeAt(ctx, addr)
	if err != nil {
		return fmt.Errorf("--trigger: reading code at %s: %w", addr.Hex(), err)
	}
	if len(code) == 0 {
		return fmt.Errorf("--trigger: %s is not a contract (no code deployed)", addr.Hex())
	}
	return nil
}
