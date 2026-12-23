package cmd

import (
	"bytes"
	"context"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/HorizenOfficial/vela-common-go/subgraph"
	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela-nova/wallet/cmd/testutil"
	"github.com/HorizenOfficial/vela/pkg/blockchain"
	"github.com/HorizenOfficial/vela/pkg/common"
	cryptotypes "github.com/HorizenOfficial/vela/pkg/common/crypto"
	"github.com/HorizenOfficial/vela/pkg/crypto"
	"github.com/magiconair/properties"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var testAppID = common.NewApplicationId(1)

// Test blockchain client that returns a fixed TEE public key.
type TestGetPrivateBalanceBlockChainClient struct {
	*blockchain.MockClient
	teePub *cryptotypes.PublicKeyP521
}

func (c *TestGetPrivateBalanceBlockChainClient) GetTeePublicKey(ctx context.Context) (*cryptotypes.PublicKeyP521, error) {
	return c.teePub, nil
}

func TestGetPrivateBalance_HexEncodedBalance(t *testing.T) {
	// Redirect stdout
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	var key1, _ = crypto.GeneratePrivateKeySecp256k1()
	var key2, _ = crypto.GeneratePrivateKeyP521()
	teeKey, _ := crypto.GeneratePrivateKeyP521()
	teePub := teeKey.PublicKey()

	seed, _ := GenerateSeed(key1)
	subtypesList := EventSubTypesFromSeed(seed, DefaultSubtypeN)

	// Balance must be hex-encoded with 0x prefix for common.Big unmarshaling
	// 12345 decimal = 0x3039 hex
	mockEvent := []byte(`{"balance": "0x3039"}`)
	encrypted, _ := crypto.Encrypt(teeKey, key2.PublicKey(), mockEvent)

	client := &TestGetPrivateBalanceBlockChainClient{
		MockClient: blockchain.NewMockClient(),
		teePub:     teePub,
	}

	sgClient := subgraph.NewMockClient().WithUserEvents(testAppID, []subgraph.UserEvent{
		{
			ApplicationID: testAppID,
			EncryptedData: encrypted,
			EventSubType:  subtypesList[0],
		},
	})
	// Execute the command
	cfg := &app.Config{
		KeySecp:       key1,
		KeyP521:       key2,
		ApplicationID: testAppID,
	}
	testutil.WriteTempConf(t, cfg)
	getPrivateBalanceCmd := NewGetPrivateBalanceCommand(cfg, client)
	getPrivateBalanceCmd.SubgraphClient = sgClient
	cmd := getPrivateBalanceCmd.Command()
	runErr := cmd.RunE(cmd, nil)

	// Restore stdout
	w.Close()
	os.Stdout = old
	require.NoError(t, runErr)

	var buf bytes.Buffer
	io.Copy(&buf, r)
	output := buf.String()

	assert.Contains(t, output, "0.000000000000012345")
}

func TestGetPrivateBalance_NoEventsReportsNoBalance(t *testing.T) {
	// Redirect stdout
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	var key1, _ = crypto.GeneratePrivateKeySecp256k1()
	var key2, _ = crypto.GeneratePrivateKeyP521()
	teeKey, _ := crypto.GeneratePrivateKeyP521()
	teePub := teeKey.PublicKey()

	client := &TestGetPrivateBalanceBlockChainClient{
		MockClient: blockchain.NewMockClient(),
		teePub:     teePub,
	}

	// Empty events - no user events returned from subgraph
	sgClient := subgraph.NewMockClient().WithUserEvents(testAppID, []subgraph.UserEvent{})

	cfg := &app.Config{
		KeySecp:       key1,
		KeyP521:       key2,
		ApplicationID: testAppID,
	}
	testutil.WriteTempConf(t, cfg)
	getPrivateBalanceCmd := NewGetPrivateBalanceCommand(cfg, client)
	getPrivateBalanceCmd.SubgraphClient = sgClient
	cmd := getPrivateBalanceCmd.Command()
	runErr := cmd.RunE(cmd, nil)

	// Restore stdout
	w.Close()
	os.Stdout = old
	require.NoError(t, runErr)

	var buf bytes.Buffer
	io.Copy(&buf, r)
	output := buf.String()

	assert.Contains(t, output, "No ETH balance found")
}

func TestGetPrivateBalance_InvalidEventFilteredOut(t *testing.T) {
	// An event without a balance is treated like an empty history.
	// Redirect stdout
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	var key1, _ = crypto.GeneratePrivateKeySecp256k1()
	var key2, _ = crypto.GeneratePrivateKeyP521()
	teeKey, _ := crypto.GeneratePrivateKeyP521()
	teePub := teeKey.PublicKey()

	// Event without Balance key - will be filtered out
	mockEvent := []byte(`{"other_field": "value"}`)
	encrypted, _ := crypto.Encrypt(teeKey, key2.PublicKey(), mockEvent)

	client := &TestGetPrivateBalanceBlockChainClient{
		MockClient: blockchain.NewMockClient(),
		teePub:     teePub,
	}

	sgClient := subgraph.NewMockClient().WithUserEvents(testAppID, []subgraph.UserEvent{
		{
			ApplicationID: testAppID,
			EncryptedData: encrypted,
		},
	})

	cfg := &app.Config{
		KeySecp:       key1,
		KeyP521:       key2,
		ApplicationID: testAppID,
	}
	testutil.WriteTempConf(t, cfg)
	getPrivateBalanceCmd := NewGetPrivateBalanceCommand(cfg, client)
	getPrivateBalanceCmd.SubgraphClient = sgClient
	cmd := getPrivateBalanceCmd.Command()
	runErr := cmd.RunE(cmd, nil)

	// Restore stdout
	w.Close()
	os.Stdout = old
	require.NoError(t, runErr)

	var buf bytes.Buffer
	io.Copy(&buf, r)
	output := buf.String()

	assert.Contains(t, output, "No ETH balance found")
}

// ---------- ERC-20 (USDC) coverage for findTokenBalance ----------

// testUSDCAddrHex is a synthetic test-only token address used for the USDC
// coverage below. The CAFEBABE prefix makes intent unambiguous.
const testUSDCAddrHex = "0xcafeBABE00000000000000000000000000000001"

// ethZeroAddrHex is the ETH (zero-address) hex form, as the WASM module emits
// it in deposit/transfer/withdraw events.
const ethZeroAddrHex = "0x0000000000000000000000000000000000000000"

// makeUSDCRegistry returns a TokenRegistry with USDC (6 decimals) registered.
func makeUSDCRegistry(t *testing.T) *app.TokenRegistry {
	t.Helper()
	p, err := properties.LoadString("token.USDC.address=" + testUSDCAddrHex + "\n" +
		"token.USDC.decimals=6\n")
	require.NoError(t, err)
	r, err := app.LoadTokenRegistry(p)
	require.NoError(t, err)
	return r
}

// privateBalanceCase bundles the inputs needed to drive a getprivatebalance
// invocation: the JSON event payloads to seed into the mock subgraph (in
// newest-first order) and the value of the --token flag ("" = default ETH).
type privateBalanceCase struct {
	events []string
	token  string
}

// run executes the case end-to-end: generates fresh keys, encrypts each event
// from a simulated TEE to the user, wires up a mock subgraph + blockchain
// client, runs `getprivatebalance` with the requested --token, and returns
// captured stdout.
func (c privateBalanceCase) run(t *testing.T, tokens *app.TokenRegistry) string {
	t.Helper()

	userSecp, err := crypto.GeneratePrivateKeySecp256k1()
	require.NoError(t, err)
	userKey, err := crypto.GeneratePrivateKeyP521()
	require.NoError(t, err)
	teeKey, err := crypto.GeneratePrivateKeyP521()
	require.NoError(t, err)

	seed, err := GenerateSeed(userSecp)
	require.NoError(t, err)
	subtypesList := EventSubTypesFromSeed(seed, DefaultSubtypeN)

	var sgEvents []subgraph.UserEvent
	for i, payload := range c.events {
		enc, err := crypto.Encrypt(teeKey, userKey.PublicKey(), []byte(payload))
		require.NoError(t, err)
		sgEvents = append(sgEvents, subgraph.UserEvent{
			BlockNumber:   uint64(len(c.events) - i),
			ApplicationID: testAppID,
			EncryptedData: enc,
			EventSubType:  subtypesList[0],
		})
	}
	sg := subgraph.NewMockClient().WithUserEvents(testAppID, sgEvents)

	client := &TestGetPrivateBalanceBlockChainClient{
		MockClient: blockchain.NewMockClient(),
		teePub:     teeKey.PublicKey(),
	}

	cfg := &app.Config{
		KeySecp:       userSecp,
		KeyP521:       userKey,
		ApplicationID: testAppID,
		Tokens:        tokens,
		// RpcUrl deliberately left empty: the blockchain client is injected
		// below, so InitChainClient (the only consumer of RpcUrl) is bypassed.
	}
	testutil.WriteTempConf(t, cfg)

	old := os.Stdout
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = w

	cmd := NewGetPrivateBalanceCommand(cfg, client)
	cmd.SubgraphClient = sg
	cobraCmd := cmd.Command()
	if c.token != "" {
		require.NoError(t, cobraCmd.Flags().Set("token", c.token))
	}
	runErr := cobraCmd.RunE(cobraCmd, nil)

	w.Close()
	os.Stdout = old
	require.NoError(t, runErr)

	var buf bytes.Buffer
	io.Copy(&buf, r)
	return buf.String()
}

// TestGetPrivateBalance_USDC_FormatsWithCorrectDecimals exercises both the
// per-token filter and the decimals-aware formatting path: a single USDC
// balance event of 100_000_000 raw units (= 100 USDC at 6 decimals) must be
// rendered as "100 USDC" — *not* the 18-decimal ETH formatting that would
// produce a near-zero string.
func TestGetPrivateBalance_USDC_FormatsWithCorrectDecimals(t *testing.T) {
	out := privateBalanceCase{
		// 100 USDC = 100_000_000 raw units = 0x5F5E100.
		events: []string{
			`{"tokenAddress":"` + strings.ToLower(testUSDCAddrHex) + `","balance":"0x5f5e100"}`,
		},
		token: "USDC",
	}.run(t, makeUSDCRegistry(t))

	assert.Contains(t, out, "100 USDC")
}

// TestGetPrivateBalance_USDC_FilteredFromMixedStream verifies that the
// per-token filter actually skips ETH events when USDC is requested. The ETH
// event is placed FIRST in the stream so the only way the test can return
// "100 USDC" is for findTokenBalance to recognize the tokenAddress mismatch
// and continue scanning to the USDC event behind it.
func TestGetPrivateBalance_USDC_FilteredFromMixedStream(t *testing.T) {
	out := privateBalanceCase{
		events: []string{
			// ETH event with explicit zero tokenAddress (current WASM emits this
			// shape for ETH deposits/transfers/withdrawals).
			`{"tokenAddress":"` + ethZeroAddrHex + `","balance":"0x3039"}`,
			// USDC event further back in the stream.
			`{"tokenAddress":"` + strings.ToLower(testUSDCAddrHex) + `","balance":"0x5f5e100"}`,
		},
		token: "USDC",
	}.run(t, makeUSDCRegistry(t))

	assert.Contains(t, out, "100 USDC")
	// Sanity: the ETH balance (12345 raw / 6 decimals = 0.012345 USDC) must NOT
	// have leaked through as if it were a USDC value.
	assert.NotContains(t, out, "0.012345")
}

func TestGetPrivateBalance_MissingOrInvalidTokenAddress(t *testing.T) {
	const legacy = `{"balance":"0x3039"}`
	const usdc = `{"tokenAddress":"` + testUSDCAddrHex + `","balance":"0x5f5e100"}`
	const nullAddress = `{"tokenAddress":null,"balance":"0x3039"}`
	const numericAddress = `{"tokenAddress":0,"balance":"0x3039"}`

	for _, tc := range []struct {
		name   string
		token  string
		events []string
		want   string
	}{
		{"legacy_eth", "ETH", []string{legacy}, "0.000000000000012345 ETH"},
		{"legacy_is_not_usdc", "USDC", []string{legacy}, "No USDC balance found"},
		{"older_usdc", "USDC", []string{legacy, nullAddress, numericAddress, usdc}, "100 USDC"},
		{"invalid_is_not_eth", "ETH", []string{nullAddress, numericAddress}, "No ETH balance found"},
		{"invalid_is_not_usdc", "USDC", []string{nullAddress, numericAddress}, "No USDC balance found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := privateBalanceCase{events: tc.events, token: tc.token}.run(t, makeUSDCRegistry(t))
			assert.Contains(t, out, tc.want)
		})
	}
}

func TestFindTokenBalanceScanDepth(t *testing.T) {
	// Force multiple subgraph pages even within the default scan depth.
	withUserEventsPageSize(t, 50)
	user, err := crypto.GeneratePrivateKeyP521()
	require.NoError(t, err)
	tee, err := crypto.GeneratePrivateKeyP521()
	require.NoError(t, err)
	encrypt := func(address, balance string) []byte {
		payload := `{"tokenAddress":"` + address + `","balance":"` + balance + `"}`
		data, err := crypto.Encrypt(tee, user.PublicKey(), []byte(payload))
		require.NoError(t, err)
		return data
	}
	eth := encrypt(ethZeroAddrHex, "0x1")
	usdc := encrypt(testUSDCAddrHex, "0x2")
	older := encrypt(testUSDCAddrHex, "0x3")

	for _, tc := range []struct {
		name     string
		position int // One-based, newest event first.
		depth    int
		want     string
	}{
		{"first", 1, 200, "0x2"},
		{"hundredth", 100, 200, "0x2"},
		{"past_first_batch", 101, 200, "0x2"},
		{"custom_depth", 150, 150, "0x2"},
		{"at_limit", 200, 200, "0x2"},
		{"past_limit", 201, 200, ""},
		{"small_limit", 3, 2, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := []subgraph.UserEvent{
				{ApplicationID: testAppID, BlockNumber: 1, EncryptedData: older},
				{ApplicationID: testAppID, BlockNumber: 2, EncryptedData: usdc},
			}
			for i := 1; i < tc.position; i++ {
				events = append(events, subgraph.UserEvent{
					ApplicationID: testAppID, BlockNumber: uint64(i + 2), EncryptedData: eth,
				})
			}
			sg := subgraph.NewMockClient().WithUserEvents(testAppID, events)
			got, err := findTokenBalance(context.Background(), sg, tee.PublicKey(), user,
				testAppID, nil, testUSDCAddrHex, tc.depth)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

// TestGetPrivateBalance_USDC_OnlyETHEventsReturnsNoBalance ensures the filter
// never falls back to ETH when USDC is requested: even if the user has an
// active ETH balance, asking for USDC must report "No USDC balance found" so
// the user is not misled into thinking they hold USDC.
func TestGetPrivateBalance_USDC_OnlyETHEventsReturnsNoBalance(t *testing.T) {
	out := privateBalanceCase{
		events: []string{
			`{"tokenAddress":"` + ethZeroAddrHex + `","balance":"0x3039"}`,
		},
		token: "USDC",
	}.run(t, makeUSDCRegistry(t))

	assert.Contains(t, out, "No USDC balance found")
}

// TestGetPrivateBalance_USDC_CaseInsensitiveTokenAddressMatch pins the
// EqualFold path in findTokenBalance: the on-chain emitter may produce the
// tokenAddress in EIP-55 mixed case, while the wallet derives a lowercased
// hex for comparison. The two forms must still be recognized as the same
// token.
func TestGetPrivateBalance_USDC_CaseInsensitiveTokenAddressMatch(t *testing.T) {
	// All-caps form (after the 0x) — distinctly different casing from the
	// lowercased filter value the wallet computes internally.
	upperHex := "0x" + strings.ToUpper(testUSDCAddrHex[2:])

	out := privateBalanceCase{
		events: []string{
			`{"tokenAddress":"` + upperHex + `","balance":"0x5f5e100"}`,
		},
		token: "USDC",
	}.run(t, makeUSDCRegistry(t))

	assert.Contains(t, out, "100 USDC")
}
