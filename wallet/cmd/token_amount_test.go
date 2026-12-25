package cmd

import (
	"context"
	"math/big"
	"testing"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/magiconair/properties"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func amountTestRegistry(t *testing.T) *app.TokenRegistry {
	t.Helper()
	props, err := properties.LoadString("token.USDC.address=0x2222222222222222222222222222222222222222\ntoken.USDC.decimals=6\n")
	require.NoError(t, err)
	tokens, err := app.LoadTokenRegistry(props)
	require.NoError(t, err)
	return tokens
}

func TestInvalidTokenAmountBeforeRPC(t *testing.T) {
	const to = "0x1111111111111111111111111111111111111111"
	tokens := amountTestRegistry(t)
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

func TestAssetAmountUint256Boundary(t *testing.T) {
	tokens := amountTestRegistry(t)
	limit := new(big.Int).Lsh(big.NewInt(1), 256)
	max := new(big.Int).Sub(limit, big.NewInt(1))
	for _, symbol := range []string{"ETH", "USDC"} {
		t.Run(symbol, func(t *testing.T) {
			info, err := tokens.ResolveToken(symbol)
			require.NoError(t, err)
			for _, want := range []*big.Int{big.NewInt(0), max} {
				input := app.FormatTokenAmount(want, info.Decimals, "")
				if symbol == "ETH" {
					input += " ETH"
				}
				got, err := parseAssetAmount(tokens, info, input)
				require.NoError(t, err)
				require.Zero(t, want.Cmp(got))
			}
		})
	}
}

func TestAssetAmountOverflowBeforeRPC(t *testing.T) {
	cfg := &app.Config{ApplicationID: 1, Tokens: amountTestRegistry(t)}
	limit := new(big.Int).Lsh(big.NewInt(1), 256)
	for _, raw := range []*big.Int{limit, new(big.Int).Add(limit, big.NewInt(1))} {
		for token, value := range map[string]string{
			"ETH":  raw.String() + " wei",
			"USDC": app.FormatTokenAmount(raw, 6, ""),
		} {
			for _, cmd := range []*cobra.Command{
				NewDepositCommand(cfg, nil).Command(),
				NewPrivateTransferCommand(cfg, nil).Command(),
				NewWithdrawCommand(cfg, nil).Command(),
			} {
				t.Run(cmd.Name()+"/"+token+"/"+value, func(t *testing.T) {
					args := []string{"--token", token, "--amount", value}
					if cmd.Name() != "deposit" {
						args = append(args, "--to", "0x1111111111111111111111111111111111111111")
					}
					cmd.SetArgs(args)
					cmd.SilenceErrors = true
					require.ErrorContains(t, cmd.Execute(), "invalid amount: value exceeds uint256 range")
				})
			}
		}
	}
}

func TestMaxFeeOverflowBeforeRPC(t *testing.T) {
	cfg := &app.Config{ApplicationID: 1, Tokens: amountTestRegistry(t)}
	limit := new(big.Int).Lsh(big.NewInt(1), 256)
	for _, fee := range []string{limit.String() + " wei", app.FormatTokenAmount(limit, 18, "ETH")} {
		for _, cmd := range []*cobra.Command{
			NewDeployAppCommand(cfg, nil, "").Command(),
			NewRegisterUserCommand(cfg, nil).Command(),
			NewDepositCommand(cfg, nil).Command(),
			NewPrivateTransferCommand(cfg, nil).Command(),
			NewWithdrawCommand(cfg, nil).Command(),
			NewRequestReportCommand(cfg, nil).Command(),
		} {
			t.Run(cmd.Name()+"/"+fee, func(t *testing.T) {
				args := []string{"--max-value-fee", fee}
				switch cmd.Name() {
				case "deployapp":
					args = append(args, "--wasm", "missing.wasm")
				case "privatetransfer", "withdraw":
					args = append(args, "--to", "0x1111111111111111111111111111111111111111")
					fallthrough
				case "deposit":
					args = append(args, "--amount", "1 wei")
				}
				cmd.SetArgs(args)
				cmd.SilenceErrors = true
				require.ErrorContains(t, cmd.Execute(), "invalid max fee amount: value exceeds uint256 range")
			})
		}
	}
}

func TestDepositValueUint256Boundary(t *testing.T) {
	cfg := &app.Config{ApplicationID: 1, Tokens: amountTestRegistry(t), SubgraphURL: "http://127.0.0.1:1"}
	max := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))
	maxWei := max.String() + " wei"
	// Valid combinations reach client initialization with an intentionally incomplete config.
	const rpc = "connecting to rpc node"
	const overflow = "deposit amount plus max fee exceeds uint256 range"
	for _, tt := range []struct {
		name, token, amount, fee, want string
	}{
		{"zero token amount", "USDC", "0", "100 wei", "ERC-20 deposit must be greater than zero"},
		{"fractional zero", "USDC", "0.000000", "0 wei", "ERC-20 deposit must be greater than zero"},
		{"smallest token unit", "USDC", "0.000001", "0 wei", rpc},
		{"zero fee", "ETH", maxWei, "0 wei", rpc},
		{"maximum fee", "ETH", "0 wei", maxWei, rpc},
		{"exact limit", "ETH", new(big.Int).Sub(max, big.NewInt(1)).String() + " wei", "1 wei", rpc},
		{"amount plus fee overflows", "ETH", maxWei, "1 wei", overflow},
		{"maximum fee plus amount overflows", "ETH", "1 wei", maxWei, overflow},
		{"separate token and fee", "USDC", app.FormatTokenAmount(max, 6, ""), maxWei, rpc},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cmd := NewDepositCommand(cfg, nil).Command()
			cmd.SetArgs([]string{"--token", tt.token, "--amount", tt.amount, "--max-value-fee", tt.fee})
			cmd.SilenceErrors = true
			require.ErrorContains(t, cmd.Execute(), tt.want)
		})
	}
}
