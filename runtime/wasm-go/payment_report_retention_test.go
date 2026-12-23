package main_test

import (
	"encoding/json"
	"math/big"
	"testing"

	"github.com/HorizenOfficial/vela-common-go/wasm/types"
	"github.com/HorizenOfficial/vela-nova/payment-app/app"
	"github.com/HorizenOfficial/vela/pkg/common"
	"github.com/HorizenOfficial/vela/pkg/wasm"
	ethCommon "github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

// The history limit applies to the whole app before filtering by address.
// Bob's deposits can evict Alice's only entry without changing her balance.
func TestIntegration_PaymentReportRetention(t *testing.T) {
	module := readWasm(t)
	runtime := wasm.NewWasmtimeRuntime(newTestLogger(), 0)
	defer runtime.Close()

	ctx := t.Context()
	appID := common.NewApplicationId(1)
	state := deployWithTokens(t, runtime, appID, module)
	alice := ethCommon.HexToAddress("0x01")
	bob := ethCommon.HexToAddress("0x02")
	auditor := ethCommon.HexToAddress("0x03")

	report := func(instruction app.DeanonymizeInstruction, dest any) {
		t.Helper()
		payload, err := json.Marshal(app.PayloadInstructions{Deanonymize: &instruction})
		require.NoError(t, err)
		next, events, appEvents, withdrawals, data, _, failure := runtime.ProcessRequest(
			ctx, appID, auditor, common.Deanonymize, payload, state, module)
		require.Nil(t, failure)
		require.Equal(t, state, next, "reporting must not advance the nonce or consume a history slot")
		require.Empty(t, events)
		require.Empty(t, appEvents)
		require.Empty(t, withdrawals)
		require.NoError(t, json.Unmarshal(data, dest))
	}

	checkHistory := func(account ethCommon.Address, balance int, firstNonce uint64, count int) {
		t.Helper()
		address := types.BytesToAddress(account.Bytes())
		var history app.TxHistoryReport
		report(app.DeanonymizeInstruction{ReportType: "tx_history", Address: address}, &history)
		require.Equal(t, address, history.Address)
		require.Equal(t, types.NewUint256(uint64(balance)), history.Balances[ethAddressHex()])
		require.Len(t, history.Transactions, count)
		for i, tx := range history.Transactions {
			require.Equal(t, firstNonce+uint64(i), tx.Nonce)
			require.Equal(t, "deposit", tx.Type)
			require.Equal(t, address, tx.From)
			require.Equal(t, address, tx.To)
			require.Equal(t, types.Address{}, tx.TokenAddress)
			require.Equal(t, types.NewUint256(1), tx.Amount)
		}
	}

	const limit = app.MaxTransactions
	for n := 1; n <= limit+1; n++ {
		sender := bob
		if n == 1 {
			sender = alice
		}
		next, _, _, _, failure := runtime.Deposit(ctx, appID, sender, ethToken, big.NewInt(1), state, module)
		require.Nil(t, failure, "deposit %d", n)
		state = next
		if n < limit-1 {
			continue
		}

		var balances app.DeanonymizationReport
		report(app.DeanonymizeInstruction{ReportType: "balances"}, &balances)
		require.Equal(t, uint64(n), balances.Nonce)
		require.Len(t, balances.Accounts, 2)
		require.NotNil(t, balances.Accounts[alice.Hex()])
		require.NotNil(t, balances.Accounts[bob.Hex()])
		require.Equal(t, types.NewUint256(1), balances.Accounts[alice.Hex()].Balances[ethAddressHex()])
		require.Equal(t, types.NewUint256(uint64(n-1)), balances.Accounts[bob.Hex()].Balances[ethAddressHex()])

		aliceEntries := 1
		if n > limit {
			aliceEntries = 0
		}
		checkHistory(alice, 1, 1, aliceEntries)
		checkHistory(bob, n-1, 2, n-1)
		t.Logf("deposits=%d Alice(history=%d, balance=1 wei) Bob(history=%d, balance=%d wei)", n, aliceEntries, n-1, n-1)
	}
}
