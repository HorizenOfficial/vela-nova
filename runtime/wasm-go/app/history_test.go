package app

import (
	"encoding/json"
	"testing"

	"github.com/HorizenOfficial/vela-common-go/wasm/types"
	"github.com/HorizenOfficial/vela/pkg/common"
	"github.com/stretchr/testify/require"
)

func TestHistoryAfterClockAdjustment(t *testing.T) {
	original := Now
	t.Cleanup(func() { Now = original })

	user := types.BytesToAddress([]byte{1})
	token := types.Address{}
	deployed := Deploy(1, "")
	require.Empty(t, deployed.Error)
	state := deployed.State
	// Nonces increase, but the clock moves back and two deposits share a second.
	for _, timestamp := range []int64{100, 102, 101, 101} {
		Now = func() int64 { return timestamp }
		deposit := DepositFunds(&user, &token, types.NewUint256(1), string(state))
		require.Empty(t, deposit.Error)
		state = deposit.State
	}

	for _, tc := range []struct {
		name     string
		from, to int64
		nonces   []uint64
	}{
		{"unfiltered", 0, 0, []uint64{1, 2, 3, 4}},
		{"lower bound", 101, 0, []uint64{2, 3, 4}},
		{"upper bound", 0, 101, []uint64{1, 3, 4}},
		{"single second", 101, 101, []uint64{3, 4}},
		{"no matches", 0, 99, []uint64{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			params := DeanonymizeInstruction{
				ReportType: "tx_history", Address: user,
				FromTimestamp: tc.from, ToTimestamp: tc.to,
			}
			payload, err := json.Marshal(PayloadInstructions{Deanonymize: &params})
			require.NoError(t, err)
			result := ProcessRequest(&user, int32(common.Deanonymize), string(payload), string(state))
			require.Empty(t, result.Error)
			require.Equal(t, state, result.State)

			var report TxHistoryReport
			require.NoError(t, json.Unmarshal(result.Report, &report))
			require.Equal(t, types.NewUint256(4), report.Balances[token.Hex()])
			got := make([]uint64, 0, len(report.Transactions))
			for _, tx := range report.Transactions {
				got = append(got, tx.Nonce)
			}
			require.Equal(t, tc.nonces, got)
		})
	}
}
