//go:build test

package solana

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/httpclient"
)

// rpcCommitmentCases pairs every common.Commitment with the Solana RPC
// commitment value it must be sent as.
var rpcCommitmentCases = []struct {
	commitment common.Commitment
	want       string
}{
	{common.CommitmentUnconfirmed, "processed"},
	{common.CommitmentConfirmed, "confirmed"},
	{common.CommitmentFinalized, "finalized"},
}

// TestRpcCommitmentCases_CoverAllCommitments guards rpcCommitmentCases, so a
// newly added common.Commitment can't go untested by the per-level
// GetBlock/GetCurrentBlockNumber cases.
func TestRpcCommitmentCases_CoverAllCommitments(t *testing.T) {
	covered := make([]common.Commitment, 0, len(rpcCommitmentCases))
	for _, tc := range rpcCommitmentCases {
		covered = append(covered, tc.commitment)
	}
	assert.ElementsMatch(t, common.AllCommitments(), covered)
}

func newTestInteractor(t *testing.T, serverURL string) *SolanaRpcBlockInteractor {
	t.Helper()
	return newTestInteractorWithCommitment(t, serverURL, common.CommitmentConfirmed)
}

func newTestInteractorWithCommitment(t *testing.T, serverURL string, commitment common.Commitment) *SolanaRpcBlockInteractor {
	t.Helper()
	endpoint, err := common.NewConnectionEndpointFromURL(serverURL)
	require.NoError(t, err)
	connection, err := common.NewHttpConnection(endpoint, common.DefaultRetryConfiguration(), nil)
	require.NoError(t, err)
	client := httpclient.NewHttpClient(10, time.Second, time.Second, time.Second, time.Second, 5*time.Second, time.Second, false)
	rpcInteractor, err := NewSolanaRpcBlockInteractor(connection, client, commitment)
	require.NoError(t, err)
	return rpcInteractor
}

func newTestServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func jsonRPCResult(result string) []byte {
	return []byte(`{"jsonrpc":"2.0","id":1,"result":` + result + `}`)
}

func jsonRPCErrorBody(code int, message string) []byte {
	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"error":   map[string]any{"code": code, "message": message},
	})
	return body
}

func TestNewSolanaRpcBlockInteractor(t *testing.T) {
	endpoint, err := common.NewConnectionEndpointFromURL("https://api.mainnet-beta.solana.com")
	require.NoError(t, err)
	httpConnection, err := common.NewHttpConnection(endpoint, common.DefaultRetryConfiguration(), nil)
	require.NoError(t, err)
	client := httpclient.NewHttpClient(10, time.Second, time.Second, time.Second, time.Second, 5*time.Second, time.Second, false)

	t.Run("Valid", func(t *testing.T) {
		i, err := NewSolanaRpcBlockInteractor(httpConnection, client, common.CommitmentConfirmed)
		assert.NoError(t, err)
		assert.NotNil(t, i)
		assert.Equal(t, interactor.TypeBlock, i.Type())
	})

	t.Run("NilClient", func(t *testing.T) {
		_, err := NewSolanaRpcBlockInteractor(httpConnection, nil, common.CommitmentConfirmed)
		assert.Error(t, err)
	})

	t.Run("EmptyCommitment", func(t *testing.T) {
		_, err := NewSolanaRpcBlockInteractor(httpConnection, client, "")
		require.Error(t, err)
		assert.True(t, errors.Is(err, domainerrors.ErrValidation))
	})

	t.Run("InvalidCommitment", func(t *testing.T) {
		for _, c := range []common.Commitment{"confirmed", "PROCESSED", "BOGUS"} {
			_, err := NewSolanaRpcBlockInteractor(httpConnection, client, c)
			require.Error(t, err, c.String())
			assert.True(t, errors.Is(err, domainerrors.ErrValidation), c.String())
		}
	})

	t.Run("WsConnection", func(t *testing.T) {
		wsEndpoint, err := common.NewConnectionEndpointFromURL("wss://api.mainnet-beta.solana.com")
		require.NoError(t, err)
		wsConnection, err := common.NewWsConnection(wsEndpoint, common.DefaultRetryConfiguration())
		require.NoError(t, err)
		_, err = NewSolanaRpcBlockInteractor(wsConnection, client, common.CommitmentConfirmed)
		assert.Error(t, err)
	})
}

func TestSolanaRpcBlockInteractor_GetCurrentBlockNumber(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		var capturedBody map[string]any
		server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			require.NoError(t, json.NewDecoder(r.Body).Decode(&capturedBody))
			_, _ = w.Write(jsonRPCResult("123456789"))
		})

		i := newTestInteractor(t, server.URL)
		slot, err := i.GetCurrentBlockNumber(context.Background())
		require.NoError(t, err)
		assert.Equal(t, uint64(123456789), slot)

		assert.Equal(t, "getSlot", capturedBody["method"])
		params, ok := capturedBody["params"].([]any)
		require.True(t, ok)
		require.Len(t, params, 1)
		_, ok = params[0].(map[string]any)
		require.True(t, ok)
	})

	t.Run("ConfiguredCommitment", func(t *testing.T) {
		for _, tc := range rpcCommitmentCases {
			t.Run(tc.commitment.String(), func(t *testing.T) {
				var capturedBody map[string]any
				server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
					require.NoError(t, json.NewDecoder(r.Body).Decode(&capturedBody))
					_, _ = w.Write(jsonRPCResult("1"))
				})

				i := newTestInteractorWithCommitment(t, server.URL, tc.commitment)
				_, err := i.GetCurrentBlockNumber(context.Background())
				require.NoError(t, err)

				params, ok := capturedBody["params"].([]any)
				require.True(t, ok)
				require.Len(t, params, 1)
				config, ok := params[0].(map[string]any)
				require.True(t, ok)
				assert.Equal(t, tc.want, config["commitment"])
			})
		}
	})

	t.Run("RPCError", func(t *testing.T) {
		server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(jsonRPCErrorBody(-32005, "Node is unhealthy"))
		})

		i := newTestInteractor(t, server.URL)
		_, err := i.GetCurrentBlockNumber(context.Background())
		assert.Error(t, err)
	})

	t.Run("ContextCanceled", func(t *testing.T) {
		unblock := make(chan struct{})
		server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			<-unblock
		})
		t.Cleanup(func() { close(unblock) })

		i := newTestInteractor(t, server.URL)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := i.GetCurrentBlockNumber(ctx)
		assert.ErrorIs(t, err, context.Canceled)
	})
}

func TestSolanaRpcBlockInteractor_GetBlock(t *testing.T) {
	t.Run("NullResultReturnsSlotSkipped", func(t *testing.T) {
		server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(jsonRPCResult("null"))
		})

		i := newTestInteractor(t, server.URL)
		b, err := i.GetBlock(context.Background(), 42)
		require.ErrorIs(t, err, block.ErrSlotSkipped)
		assert.Nil(t, b)
	})

	t.Run("Success", func(t *testing.T) {
		const blockJSON = `{
			"blockHeight": 100,
			"blockTime": 1700000000,
			"blockhash": "hash",
			"parentSlot": 41,
			"previousBlockhash": "prevhash",
			"transactions": [
				{
					"meta": {
						"err": null,
						"logMessages": ["log1", "log2"]
					},
					"transaction": {
						"signatures": ["sig1", "sig2"],
						"message": {
							"accountKeys": ["acct1", "acct2", "11111111111111111111111111111111", "unrecognizedProgram"],
							"instructions": [
								{"programIdIndex": 2, "accounts": [0, 1], "data": "3Bxs4h24hBtQy9rw"},
								{"programIdIndex": 3, "accounts": [1, 0], "data": "3DUrX2Ba"}
							]
						}
					}
				},
				{
					"meta": {
						"err": {"InstructionError": [0, "Custom"]},
						"logMessages": []
					},
					"transaction": {
						"signatures": ["sig3"],
						"message": {
							"accountKeys": [],
							"instructions": []
						}
					}
				}
			]
		}`

		var capturedBody map[string]any
		server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			require.NoError(t, json.NewDecoder(r.Body).Decode(&capturedBody))
			_, _ = w.Write(jsonRPCResult(blockJSON))
		})

		i := newTestInteractor(t, server.URL)
		got, err := i.GetBlock(context.Background(), 42)
		require.NoError(t, err)
		require.IsType(t, &block.SolanaBlock{}, got)
		b := got.(*block.SolanaBlock)
		require.NotNil(t, b)

		assert.Equal(t, "getBlock", capturedBody["method"])
		params, ok := capturedBody["params"].([]any)
		require.True(t, ok)
		require.Len(t, params, 2)
		assert.InEpsilon(t, float64(42), params[0], 0)
		config, ok := params[1].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "json", config["encoding"])
		assert.Equal(t, false, config["rewards"])
		assert.InDelta(t, float64(1), config["maxSupportedTransactionVersion"], 0)

		assert.Equal(t, uint64(42), b.Slot)
		assert.Equal(t, "hash", b.Blockhash)
		assert.Equal(t, "prevhash", b.PreviousBlockhash)
		assert.Equal(t, uint64(41), b.ParentSlot)
		require.NotNil(t, b.BlockHeight)
		assert.Equal(t, uint64(100), *b.BlockHeight)
		require.NotNil(t, b.BlockTime)
		assert.Equal(t, int64(1700000000), b.BlockTime.Unix())
		require.Len(t, b.Transactions, 2)

		tx1 := b.Transactions[0]
		assert.Equal(t, "sig1", tx1.Signature)
		assert.Equal(t, []string{"acct1", "acct2", "11111111111111111111111111111111", "unrecognizedProgram"}, tx1.Accounts)
		assert.Equal(t, []string{"log1", "log2"}, tx1.Logs)
		assert.Nil(t, tx1.Err)
		require.Len(t, tx1.Instructions, 2)

		systemInstr := tx1.Instructions[0]
		assert.Equal(t, "11111111111111111111111111111111", systemInstr.ProgramID)
		assert.NotEmpty(t, systemInstr.Data)
		assert.Equal(t, []string{"acct1", "acct2"}, systemInstr.Accounts)

		otherInstr := tx1.Instructions[1]
		assert.Equal(t, "unrecognizedProgram", otherInstr.ProgramID)
		assert.Equal(t, []string{"acct2", "acct1"}, otherInstr.Accounts)
		assert.NotEmpty(t, otherInstr.Data)

		tx2 := b.Transactions[1]
		assert.Equal(t, "sig3", tx2.Signature)
		require.NotNil(t, tx2.Err)
		assert.JSONEq(t, `{"InstructionError": [0, "Custom"]}`, *tx2.Err)
	})

	t.Run("MappingErrorReturnsNilInterface", func(t *testing.T) {
		// programIdIndex 5 is out of range, so mapping the block fails
		const blockJSON = `{
			"blockhash": "hash",
			"transactions": [
				{
					"meta": {"err": null, "logMessages": []},
					"transaction": {
						"signatures": ["sig1"],
						"message": {
							"accountKeys": ["acct1"],
							"instructions": [{"programIdIndex": 5, "accounts": [], "data": ""}]
						}
					}
				}
			]
		}`
		server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(jsonRPCResult(blockJSON))
		})

		b, err := newTestInteractor(t, server.URL).GetBlock(context.Background(), 42)

		require.Error(t, err)
		// assert.Nil would also accept a nil *block.SolanaBlock wrapped in the interface
		assert.True(t, b == nil, "GetBlock must return an untyped nil block.Block on error, got %#v", b)
	})

	t.Run("ConfiguredCommitment", func(t *testing.T) {
		for _, tc := range rpcCommitmentCases {
			t.Run(tc.commitment.String(), func(t *testing.T) {
				var capturedBody map[string]any
				server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
					require.NoError(t, json.NewDecoder(r.Body).Decode(&capturedBody))
					_, _ = w.Write(jsonRPCResult("null"))
				})

				i := newTestInteractorWithCommitment(t, server.URL, tc.commitment)
				// Only the request body matters here; the null result is a skipped slot.
				_, err := i.GetBlock(context.Background(), 42)
				require.ErrorIs(t, err, block.ErrSlotSkipped)

				params, ok := capturedBody["params"].([]any)
				require.True(t, ok)
				require.Len(t, params, 2)
				config, ok := params[1].(map[string]any)
				require.True(t, ok)
				assert.Equal(t, tc.want, config["commitment"])
			})
		}
	})

	t.Run("ErrorMapping", func(t *testing.T) {
		tests := []struct {
			name       string
			code       int
			wantTarget error
		}{
			{"SlotSkipped", -32007, block.ErrSlotSkipped},
			{"LongTermStorageSlotSkipped", -32009, block.ErrSlotSkipped},
			{"BlockNotAvailable", -32004, block.ErrBlockNotAvailable},
			{"BlockStatusNotAvailableYet", -32014, block.ErrBlockNotAvailable},
			{"BlockCleanedUp", -32001, block.ErrBlockCleanedUp},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
					_, _ = w.Write(jsonRPCErrorBody(tt.code, "some message"))
				})

				i := newTestInteractor(t, server.URL)
				_, err := i.GetBlock(context.Background(), 42)
				assert.ErrorIs(t, err, tt.wantTarget)
			})
		}

		t.Run("UnknownCode", func(t *testing.T) {
			server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write(jsonRPCErrorBody(-32099, "something else"))
			})

			i := newTestInteractor(t, server.URL)
			_, err := i.GetBlock(context.Background(), 42)
			assert.Error(t, err)
			assert.NotErrorIs(t, err, block.ErrSlotSkipped)
			assert.NotErrorIs(t, err, block.ErrBlockNotAvailable)
			assert.NotErrorIs(t, err, block.ErrBlockCleanedUp)
		})
	})

	t.Run("ContextCanceled", func(t *testing.T) {
		unblock := make(chan struct{})
		server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			<-unblock
		})
		t.Cleanup(func() { close(unblock) })

		i := newTestInteractor(t, server.URL)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := i.GetBlock(ctx, 42)
		assert.ErrorIs(t, err, context.Canceled)
	})
}

func TestSolanaRpcBlockInteractor_GetBlocks(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		var capturedBody map[string]any
		server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			require.NoError(t, json.NewDecoder(r.Body).Decode(&capturedBody))
			_, _ = w.Write(jsonRPCResult("[10,12,15]"))
		})

		i := newTestInteractor(t, server.URL)
		slots, err := i.GetBlocks(context.Background(), 10, 15)
		require.NoError(t, err)
		assert.Equal(t, []uint64{10, 12, 15}, slots)

		assert.Equal(t, "getBlocks", capturedBody["method"])
		params, ok := capturedBody["params"].([]any)
		require.True(t, ok)
		require.Len(t, params, 3)
		assert.Equal(t, float64(10), params[0])
		assert.Equal(t, float64(15), params[1])
		assert.Equal(t, map[string]any{"commitment": "confirmed"}, params[2])
	})

	t.Run("Commitment", func(t *testing.T) {
		for _, tc := range rpcCommitmentCases {
			t.Run(tc.commitment.String(), func(t *testing.T) {
				var capturedBody map[string]any
				server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
					require.NoError(t, json.NewDecoder(r.Body).Decode(&capturedBody))
					_, _ = w.Write(jsonRPCResult("[]"))
				})

				i := newTestInteractorWithCommitment(t, server.URL, tc.commitment)
				_, err := i.GetBlocks(context.Background(), 1, 2)
				require.NoError(t, err)

				params, ok := capturedBody["params"].([]any)
				require.True(t, ok)
				assert.Equal(t, map[string]any{"commitment": tc.want}, params[2])
			})
		}
	})

	t.Run("NoBlocks", func(t *testing.T) {
		server := newTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(jsonRPCResult("[]"))
		})

		i := newTestInteractor(t, server.URL)
		slots, err := i.GetBlocks(context.Background(), 10, 15)
		require.NoError(t, err)
		assert.Empty(t, slots)
	})

	t.Run("RPCError", func(t *testing.T) {
		server := newTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(jsonRPCErrorBody(-32602, "Invalid params"))
		})

		i := newTestInteractor(t, server.URL)
		_, err := i.GetBlocks(context.Background(), 10, 15)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "getBlocks")
	})

	t.Run("StartAfterEnd", func(t *testing.T) {
		called := false
		server := newTestServer(t, func(http.ResponseWriter, *http.Request) { called = true })

		i := newTestInteractor(t, server.URL)
		_, err := i.GetBlocks(context.Background(), 16, 15)
		require.Error(t, err)
		assert.False(t, called)
	})
}

func TestSolanaRpcBlockInteractor_TooManyRequests(t *testing.T) {
	tests := []struct {
		name string
		body []byte
	}{
		{name: "JSON-RPC error body", body: jsonRPCErrorBody(429, "Too many requests")},
		{name: "non-JSON body", body: []byte("rate limited")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := newTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Retry-After", "10")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write(tt.body)
			})

			_, err := newTestInteractor(t, server.URL).GetCurrentBlockNumber(context.Background())

			tooMany, ok := errors.AsType[*TooManyRequestsError](err)
			require.True(t, ok, "got %v", err)
			assert.Equal(t, "getSlot", tooMany.Method)
			assert.Equal(t, "10", tooMany.Header.Get("Retry-After"))
			assert.EqualError(t, err, "solana rpc: getSlot: too many requests (HTTP 429)")
		})
	}
}

func TestSolanaRpcBlockInteractor_TooManyRequests_ReusesTheConnection(t *testing.T) {
	var mu sync.Mutex
	newConnections := 0
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write(jsonRPCErrorBody(429, "Too many requests"))
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			mu.Lock()
			newConnections++
			mu.Unlock()
		}
	}
	server.Start()
	t.Cleanup(server.Close)
	rpcInteractor := newTestInteractor(t, server.URL)

	for range 3 {
		_, err := rpcInteractor.GetCurrentBlockNumber(context.Background())
		_, ok := errors.AsType[*TooManyRequestsError](err)
		require.True(t, ok, "got %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, 1, newConnections, "the 429 body is drained, so every call reuses one connection")
}
