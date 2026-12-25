package app

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/HorizenOfficial/vela/pkg/blockchain"
	"github.com/HorizenOfficial/vela/pkg/crypto"
	ethCommon "github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

func TestChainCommandReconnects(t *testing.T) {
	for _, tc := range []struct {
		name      string
		failFirst bool
	}{
		{"after failed connect", true},
		{"after close", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			rpc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					ID     json.RawMessage
					Method string
				}
				if json.NewDecoder(r.Body).Decode(&req) != nil || req.Method != "eth_chainId" {
					http.Error(w, "expected eth_chainId", http.StatusBadRequest)
					return
				}
				if calls.Add(1) == 1 && tc.failFirst {
					http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": "0x7a69"})
			}))
			defer rpc.Close()

			key, err := crypto.GeneratePrivateKeySecp256k1()
			require.NoError(t, err)
			addr := ethCommon.HexToAddress("0x01")
			cmd := NewChainCommand(&Config{
				RpcUrl:                   rpc.URL,
				KeySecp:                  key,
				ProcessorEndpointAddress: &addr,
				TeeAuthenticatorAddress:  &addr,
			}, nil)

			ctx := t.Context()
			err = cmd.InitChainClient(ctx)
			if tc.failFirst {
				require.ErrorContains(t, err, "503")
			} else {
				require.NoError(t, err)
				require.NoError(t, cmd.CloseClient())
			}
			require.EqualValues(t, 1, calls.Load())

			require.NoError(t, cmd.InitChainClient(ctx))
			defer cmd.CloseClient()
			id, err := cmd.BlockchainClient.ChainID(ctx)
			require.NoError(t, err)
			require.Equal(t, big.NewInt(31337), id)

			// A live client should be reused without a third handshake.
			require.NoError(t, cmd.InitChainClient(ctx))
			require.EqualValues(t, 2, calls.Load())
		})
	}
}

func TestChainCommandKeepsInjectedClient(t *testing.T) {
	client := blockchain.NewMockClient()
	client.AddMockedFunc("Connect", func(context.Context) error {
		return errors.New("unexpected connect on injected client")
	})
	closeErr := errors.New("injected close error")
	client.AddMockedFunc("Close", func() error { return closeErr })

	cmd := NewChainCommand(&Config{}, client)
	require.NoError(t, cmd.InitChainClient(t.Context()))
	require.ErrorIs(t, cmd.CloseClient(), closeErr)
	require.Same(t, client, cmd.BlockchainClient)
}
