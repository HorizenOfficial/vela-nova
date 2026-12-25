package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HorizenOfficial/vela-common-go/wasm/types"
	payment "github.com/HorizenOfficial/vela-nova/payment-app/app"
	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela-nova/wallet/cmd/testutil"
	"github.com/HorizenOfficial/vela/pkg/authorityservice"
	"github.com/HorizenOfficial/vela/pkg/blockchain"
	"github.com/HorizenOfficial/vela/pkg/common"
	cryptotypes "github.com/HorizenOfficial/vela/pkg/common/crypto"
	"github.com/HorizenOfficial/vela/pkg/crypto"
	"github.com/HorizenOfficial/vela/pkg/logger"
	ethCommon "github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

// Use the native payment app to control transaction times without changing the
// system clock used by the real authority service for its nonce challenges.
func TestDownloadHistoryAfterClockAdjustment(t *testing.T) {
	const appID = 42
	alice, bob := types.BytesToAddress([]byte{1}), types.BytesToAddress([]byte{2})
	eth := types.Address{}
	oldNow := payment.Now
	t.Cleanup(func() { payment.Now = oldNow })
	now := int64(100)
	payment.Now = func() int64 { return now }

	deployed := payment.Deploy(appID, "")
	require.Empty(t, deployed.Error)
	deposit := payment.DepositFunds(&alice, &eth, types.NewUint256(100), string(deployed.State))
	require.Empty(t, deposit.Error)
	state := deposit.State
	apply := func(at int64, user types.Address, instruction payment.PayloadInstructions) {
		t.Helper()
		now = at
		payload, err := json.Marshal(instruction)
		require.NoError(t, err)
		result := payment.ProcessRequest(&user, int32(common.Process), string(payload), string(state))
		require.Empty(t, result.Error)
		state = result.State
	}
	apply(102, alice, payment.PayloadInstructions{Type: "transfer", Transfer: &payment.TransferInstruction{To: bob, Amount: types.NewUint256(60)}})
	apply(101, bob, payment.PayloadInstructions{Type: "withdraw", Withdraw: &payment.WithdrawInstruction{To: bob, Amount: types.NewUint256(40)}})
	apply(101, bob, payment.PayloadInstructions{Type: "transfer", Transfer: &payment.TransferInstruction{To: alice, Amount: types.NewUint256(5)}})
	payment.Now = oldNow

	// The chain and its completion event are simulated. Both commands and
	// the authority's signed /nonce + /getreport flow run without HTTP stubs.
	reports := t.TempDir()
	sg := testutil.SubgraphClientOK()
	log := logger.NewLogger(&logger.Config{Kind: "zerolog", Console: true, ConsoleLevel: "error"})
	svc, err := authorityservice.NewAuthorityService(42, time.Minute, reports, t.TempDir(), 0, sg, log)
	require.NoError(t, err)
	server := httptest.NewServer(svc.Handler())
	defer server.Close()
	key, err := crypto.GeneratePrivateKeySecp256k1()
	require.NoError(t, err)
	recipient, err := crypto.GeneratePrivateKeyP521()
	require.NoError(t, err)
	tee, err := crypto.GeneratePrivateKeyP521()
	require.NoError(t, err)
	cfg := &app.Config{KeySecp: key, KeyP521: recipient, ApplicationID: appID,
		AuthorityServiceURL: server.URL, BlockchainPollingInterval: 1, BlockchainPollingTimeout: 10}
	client := &historyReportClient{MockClient: blockchain.NewMockClient(), tee: tee, cfg: cfg, state: string(state), reports: reports, t: t}
	client.SetChainID(big.NewInt(42))
	seen := make(map[common.RequestIdType]bool)

	download := func(t *testing.T, dst any, args ...string) {
		t.Helper()
		client.t = t
		request := NewRequestReportCommand(cfg, client)
		request.SubgraphClient = sg
		require.NoError(t, request.Command().ParseFlags(args))
		id, err := request.Exec(t.Context())
		require.NoError(t, err)
		require.NotZero(t, id)
		require.False(t, seen[id])
		seen[id] = true
		path := filepath.Join(t.TempDir(), "report.json")
		download := NewDownloadReportCommand(cfg, client).Command()
		download.SetArgs([]string{"--report-id", fmt.Sprintf("%x", id[:]), "--dest", path})
		require.NoError(t, download.ExecuteContext(t.Context()))
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		var report struct {
			ApplicationID string          `json:"applicationId"`
			RequestID     string          `json:"requestId"`
			ReportData    json.RawMessage `json:"reportData"`
		}
		require.NoError(t, json.Unmarshal(data, &report))
		require.Equal(t, cfg.ApplicationID.String(), report.ApplicationID)
		require.Equal(t, "0x"+id.String(), report.RequestID)
		require.NoError(t, json.Unmarshal(report.ReportData, dst))
	}

	balances := func() {
		t.Helper()
		var got payment.DeanonymizationReport
		download(t, &got, "--report-type", "balances")
		require.Equal(t, uint64(4), got.Nonce)
		require.Len(t, got.Accounts, 2)
		require.Equal(t, types.NewUint256(45), got.Accounts[alice.Hex()].Balances[eth.Hex()])
		require.Equal(t, types.NewUint256(15), got.Accounts[bob.Hex()].Balances[eth.Hex()])
	}
	balances()
	tx := []payment.TransactionRecord{
		{Type: "deposit", From: alice, To: alice, Amount: types.NewUint256(100), Nonce: 1, Timestamp: 100},
		{Type: "transfer", From: alice, To: bob, Amount: types.NewUint256(60), Nonce: 2, Timestamp: 102},
		{Type: "withdrawal", From: bob, To: bob, Amount: types.NewUint256(40), Nonce: 3, Timestamp: 101},
		{Type: "transfer", From: bob, To: alice, Amount: types.NewUint256(5), Nonce: 4, Timestamp: 101},
	}
	for _, tc := range []struct {
		name     string
		user     types.Address
		from, to string
		want     []payment.TransactionRecord
	}{
		{"nonce order", bob, "0", "0", tx[1:]},
		{"upper bound", alice, "0", "101", []payment.TransactionRecord{tx[0], tx[3]}},
		{"same second", bob, "101", "101", tx[2:]},
		{"lower bound", bob, "102", "0", tx[1:2]},
		{"empty window", alice, "0", "99", []payment.TransactionRecord{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got payment.TxHistoryReport
			download(t, &got, "--report-type", "tx_history", "--address", tc.user.Hex(), "--from-timestamp", tc.from, "--to-timestamp", tc.to)
			require.Equal(t, tc.user, got.Address)
			want := types.NewUint256(15)
			if tc.user == alice {
				want = types.NewUint256(45)
			}
			require.Equal(t, want, got.Balances[eth.Hex()])
			require.Equal(t, tc.want, got.Transactions)
		})
	}
	balances()
	require.Len(t, seen, 7)
}

// Stand in for the executor and manager: process the submitted encrypted
// request with the payment app and persist its encrypted result for the service.
type historyReportClient struct {
	*blockchain.MockClient
	tee            *cryptotypes.PrivateKeyP521
	cfg            *app.Config
	state, reports string
	t              *testing.T
}

func (c *historyReportClient) GetTeePublicKey(context.Context) (*cryptotypes.PublicKeyP521, error) {
	return c.tee.PublicKey(), nil
}

func (c *historyReportClient) SubmitRequest(ctx context.Context, version uint8, appID common.ApplicationIdType, kind common.RequestType, payload []byte, token ethCommon.Address, amount, fee *big.Int) (common.RequestIdType, uint64, error) {
	t := c.t
	t.Helper()
	require.Equal(t, c.cfg.ApplicationID, appID)
	require.Equal(t, common.Deanonymize, kind)
	id, block, err := c.MockClient.SubmitRequest(ctx, version, appID, kind, payload, token, amount, fee)
	require.NoError(t, err)
	recipient := c.cfg.KeyP521.PublicKey()
	plain, err := crypto.Decrypt(recipient, c.tee, payload)
	require.NoError(t, err)
	authority := ethCommon.HexToAddress(c.cfg.KeySecp.PublicKey().Address())
	caller := types.BytesToAddress(authority.Bytes())
	result := payment.ProcessRequest(&caller, int32(kind), string(plain), c.state)
	require.Empty(t, result.Error)
	require.Equal(t, c.state, string(result.State))
	report, err := json.Marshal(common.DecryptedReport{ApplicationID: appID, RequestID: id, ReportDataBytes: result.Report})
	require.NoError(t, err)
	encrypted, err := crypto.Encrypt(c.tee, recipient, report)
	require.NoError(t, err)
	raw, err := json.Marshal(common.DeanonymizationReport{ApplicationID: appID, ReportID: id, Authority: authority, EncryptedReport: encrypted})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(c.reports, common.ReportFilename(appID, id)), raw, 0600))
	return id, block, nil
}
