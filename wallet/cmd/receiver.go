package cmd

import (
	"fmt"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	ethCommon "github.com/ethereum/go-ethereum/common"
)

// The zero address selects native ETH as a token, but is never a receiver.
func parseReceiver(value string) (ethCommon.Address, error) {
	addr, err := app.ValidateAndChecksumAddress(value)
	if err != nil {
		return ethCommon.Address{}, err
	}
	if addr == (ethCommon.Address{}) {
		return ethCommon.Address{}, fmt.Errorf("zero address is not allowed")
	}
	return addr, nil
}
