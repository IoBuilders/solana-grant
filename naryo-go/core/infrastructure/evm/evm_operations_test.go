//go:build test

package evm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
)

const (
	// errorStringData is the revert data of require(false, "not enough").
	errorStringData = "0x08c379a0" +
		"0000000000000000000000000000000000000000000000000000000000000020" +
		"000000000000000000000000000000000000000000000000000000000000000a" +
		"6e6f7420656e6f75676800000000000000000000000000000000000000000000"
	// panicData is the revert data of an arithmetic overflow.
	panicData = "0x4e487b71" +
		"0000000000000000000000000000000000000000000000000000000000000011"
	customErrorData = "0xdeadbeef"
)

// --- scripted node ---

// scriptedNode answers each RPC method with a fixed JSON body: the members
// after "id", i.e. `"result":...` or `"error":...`. It records the params it
// is called with.
type scriptedNode struct {
	url string

	mu     sync.Mutex
	params map[string]string
}

func newScriptedNode(t *testing.T, answers map[string]string) *scriptedNode {
	t.Helper()
	n := &scriptedNode{params: map[string]string{}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		n.mu.Lock()
		n.params[request.Method] = string(request.Params)
		n.mu.Unlock()
		answer, ok := answers[request.Method]
		if !ok {
			answer = `"error":{"code":-32601,"message":"method not found"}`
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,%s}`, request.ID, answer)
	}))
	t.Cleanup(server.Close)
	n.url = server.URL
	return n
}

func (n *scriptedNode) requestParams(method string) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.params[method]
}

func (n *scriptedNode) interactor(t *testing.T) *EvmRpcBlockInteractor {
	t.Helper()
	return newTestInteractor(t, n.url, common.CommitmentConfirmed, nil)
}

func stringPtr(s string) *string { return &s }

// --- GetBlock ---

func TestEvmRpcBlockInteractor_GetBlock(t *testing.T) {
	t.Run("MapsBlockAndTransactions", func(t *testing.T) {
		// The second transaction creates a contract and has an L2 type
		node := newScriptedNode(t, map[string]string{"eth_getBlockByNumber": `"result":{
			"number":"0x2a","hash":"0xb10c","logsBloom":"0xb100","size":"0x220","gasUsed":"0x5208","timestamp":"0x64","extraField":"x",
			"transactions":[
				{"hash":"0xa1","blockHash":"0xb10c","blockNumber":"0x2a","transactionIndex":"0x0","type":"0x2","chainId":"0x1",
				 "from":"0xf1","to":"0xt1","nonce":"0x7","gas":"0x5208","gasPrice":"0x3","maxPriorityFeePerGas":"0x1","maxFeePerGas":"0x4","value":"0xde0b6b3a7640000","input":"0x"},
				{"hash":"0xa2","blockHash":"0xb10c","blockNumber":"0x2a","transactionIndex":"0x1","type":"0x7e",
				 "from":"0xf2","to":null,"nonce":"0x0","gas":"0x1","value":"0x9","input":"0x60"}
			]}`})

		b, err := node.interactor(t).GetBlock(context.Background(), 42)

		require.NoError(t, err)
		assert.Equal(t, &block.EvmBlock{
			BlockNumber: 42, BlockHash: "0xb10c", LogsBloom: "0xb100", Size: 544, GasUsed: 21000, Timestamp: 100,
			Transactions: []block.EvmTransaction{
				{
					Hash: "0xa1", BlockHash: "0xb10c", BlockNumber: 42, TransactionType: 2, ChainID: big.NewInt(1),
					From: "0xf1", To: stringPtr("0xt1"), Nonce: 7, Gas: 21000, GasPrice: big.NewInt(3),
					MaxPriorityFeePerGas: big.NewInt(1), MaxFeePerGas: big.NewInt(4), Value: big.NewInt(1e18), Input: "0x",
				},
				{
					Hash: "0xa2", BlockHash: "0xb10c", BlockNumber: 42, TransactionIndex: 1, TransactionType: 0x7e,
					From: "0xf2", Gas: 1, Value: big.NewInt(9), Input: "0x60",
				},
			},
		}, b)
		assert.JSONEq(t, `["0x2a",true]`, node.requestParams("eth_getBlockByNumber"))
	})

	failures := map[string]struct {
		answer  string
		wantErr error
		wantMsg string
	}{
		"NullIsNotAvailable":    {answer: `"result":null`, wantErr: block.ErrBlockNotAvailable, wantMsg: "block 42"},
		"PrunedIsCleanedUp":     {answer: `"error":{"code":4444,"message":"pruned history unavailable"}`, wantErr: block.ErrBlockCleanedUp, wantMsg: "pruned history"},
		"RpcError":              {answer: `"error":{"code":-32000,"message":"boom"}`, wantMsg: "boom"},
		"TransactionTypeTooBig": {answer: `"result":{"number":"0x2a","hash":"0xb","transactions":[{"hash":"0xa1","type":"0x100"}]}`, wantMsg: "type 256 is out of range"},
	}
	for name, tc := range failures {
		t.Run(name, func(t *testing.T) {
			node := newScriptedNode(t, map[string]string{"eth_getBlockByNumber": tc.answer})

			b, err := node.interactor(t).GetBlock(context.Background(), 42)

			require.ErrorContains(t, err, tc.wantMsg)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
			}
			assert.True(t, b == nil, "GetBlock must return an untyped nil block.Block, got %#v", b)
		})
	}
}

// --- GetLogs ---

func TestEvmRpcBlockInteractor_GetLogs(t *testing.T) {
	t.Run("MapsLogs", func(t *testing.T) {
		node := newScriptedNode(t, map[string]string{"eth_getLogs": `"result":[
			{"address":"0xc0","topics":["0x01","0x02"],"data":"0x03","blockNumber":"0x2a","blockHash":"0xb10c","transactionHash":"0xa1","transactionIndex":"0x1","logIndex":"0x5","removed":true}]`})

		logs, err := node.interactor(t).GetLogs(context.Background(), "0xb10c")

		require.NoError(t, err)
		assert.Equal(t, []block.EvmLog{{
			Address: "0xc0", Topics: []string{"0x01", "0x02"}, Data: "0x03", BlockNumber: 42, BlockHash: "0xb10c",
			TransactionHash: "0xa1", TransactionIndex: 1, Index: 5, Removed: true,
		}}, logs)
		assert.JSONEq(t, `[{"blockHash":"0xb10c"}]`, node.requestParams("eth_getLogs"))
	})

	t.Run("NoLogs", func(t *testing.T) {
		node := newScriptedNode(t, map[string]string{"eth_getLogs": `"result":[]`})

		logs, err := node.interactor(t).GetLogs(context.Background(), "0xb10c")

		require.NoError(t, err)
		assert.Empty(t, logs)
	})

	t.Run("RpcError", func(t *testing.T) {
		node := newScriptedNode(t, map[string]string{"eth_getLogs": `"error":{"code":-32000,"message":"unknown block"}`})

		_, err := node.interactor(t).GetLogs(context.Background(), "0xb10c")

		require.ErrorContains(t, err, "eth_getLogs: unknown block")
	})
}

// --- GetTransactionReceipt ---

func TestEvmRpcBlockInteractor_GetTransactionReceipt(t *testing.T) {
	t.Run("MapsReceipt", func(t *testing.T) {
		node := newScriptedNode(t, map[string]string{"eth_getTransactionReceipt": `"result":{
			"transactionHash":"0xa1","blockHash":"0xb10c","blockNumber":"0x2a","status":"0x1","logsBloom":"0xb100",
			"logs":[{"address":"0xc0","topics":["0x01"],"data":"0x","logIndex":"0x5"}]}`})

		receipt, err := node.interactor(t).GetTransactionReceipt(context.Background(), "0xa1")

		require.NoError(t, err)
		status := uint64(1)
		assert.Equal(t, &block.EvmReceipt{
			TransactionHash: "0xa1", BlockHash: "0xb10c", BlockNumber: 42, Status: &status, LogsBloom: "0xb100",
			Logs: []block.EvmLog{{Address: "0xc0", Topics: []string{"0x01"}, Data: "0x", Index: 5}},
		}, receipt)
		assert.JSONEq(t, `["0xa1"]`, node.requestParams("eth_getTransactionReceipt"))
	})

	t.Run("FailedWithRevertReason", func(t *testing.T) {
		node := newScriptedNode(t, map[string]string{
			"eth_getTransactionReceipt": `"result":{"transactionHash":"0xa1","status":"0x0","revertReason":"` + errorStringData + `"}`,
		})

		receipt, err := node.interactor(t).GetTransactionReceipt(context.Background(), "0xa1")

		require.NoError(t, err)
		assert.True(t, receipt.HasError())
		assert.Equal(t, stringPtr("not enough"), receipt.RevertReason)
	})

	t.Run("WithoutStatus", func(t *testing.T) {
		node := newScriptedNode(t, map[string]string{"eth_getTransactionReceipt": `"result":{"transactionHash":"0xa1"}`})

		receipt, err := node.interactor(t).GetTransactionReceipt(context.Background(), "0xa1")

		require.NoError(t, err)
		assert.Nil(t, receipt.Status)
	})

	t.Run("NullIsNotAvailable", func(t *testing.T) {
		node := newScriptedNode(t, map[string]string{"eth_getTransactionReceipt": `"result":null`})

		_, err := node.interactor(t).GetTransactionReceipt(context.Background(), "0xa1")

		require.ErrorIs(t, err, block.ErrBlockNotAvailable)
	})
}

// --- GetRevertReason ---

func TestEvmRpcBlockInteractor_GetRevertReason(t *testing.T) {
	const transaction = `"result":{"hash":"0xa1","blockHash":"0xb10c","blockNumber":"0x2a","from":"0xf1","to":"0xt1","gas":"0x5208","gasPrice":"0x3","value":"0x0","input":"0x1234"}`

	reasons := map[string]struct {
		call string
		want *string
	}{
		"ErrorString":      {call: `"error":{"code":3,"message":"execution reverted: not enough","data":"` + errorStringData + `"}`, want: stringPtr("not enough")},
		"Panic":            {call: `"error":{"code":3,"message":"execution reverted","data":"` + panicData + `"}`, want: stringPtr("arithmetic underflow or overflow")},
		"CustomErrorIsHex": {call: `"error":{"code":3,"message":"execution reverted","data":"` + customErrorData + `"}`, want: stringPtr(customErrorData)},
		"OtherRevertCode":  {call: `"error":{"code":-32000,"message":"Execution Reverted","data":"` + errorStringData + `"}`, want: stringPtr("not enough")},
		"NoReason":         {call: `"error":{"code":3,"message":"execution reverted","data":"0x"}`},
		"NoData":           {call: `"error":{"code":-32000,"message":"execution reverted"}`},
		"DoesNotRevert":    {call: `"result":"0x"`},
	}
	for name, tc := range reasons {
		t.Run(name, func(t *testing.T) {
			node := newScriptedNode(t, map[string]string{"eth_getTransactionByHash": transaction, "eth_call": tc.call})

			reason, err := node.interactor(t).GetRevertReason(context.Background(), "0xa1")

			require.NoError(t, err)
			assert.Equal(t, tc.want, reason)
			assert.JSONEq(t, `[{"from":"0xf1","to":"0xt1","gas":"0x5208","value":"0x0","data":"0x1234"},"0x29"]`, node.requestParams("eth_call"))
		})
	}

	t.Run("OtherCallErrorIsReturned", func(t *testing.T) {
		node := newScriptedNode(t, map[string]string{
			"eth_getTransactionByHash": transaction,
			"eth_call":                 `"error":{"code":-32000,"message":"missing trie node"}`,
		})

		_, err := node.interactor(t).GetRevertReason(context.Background(), "0xa1")

		require.ErrorContains(t, err, "missing trie node")
	})

	notMined := map[string]string{
		"Unknown": `"result":null`,
		"Pending": `"result":{"hash":"0xa1","blockHash":null,"blockNumber":null,"from":"0xf1"}`,
	}
	for name, answer := range notMined {
		t.Run(name, func(t *testing.T) {
			node := newScriptedNode(t, map[string]string{"eth_getTransactionByHash": answer})

			_, err := node.interactor(t).GetRevertReason(context.Background(), "0xa1")

			require.ErrorIs(t, err, block.ErrBlockNotAvailable)
			assert.Empty(t, node.requestParams("eth_call"))
		})
	}
}

// --- SubscribeNewBlocks ---

// headsEth is an eth service whose newHeads subscription sends numbers.
type headsEth struct{ numbers []uint64 }

func (h *headsEth) NewHeads(ctx context.Context) (*rpc.Subscription, error) {
	notifier, ok := rpc.NotifierFromContext(ctx)
	if !ok {
		return nil, rpc.ErrNotificationsUnsupported
	}
	subscription := notifier.CreateSubscription()
	go func() {
		for _, n := range h.numbers {
			_ = notifier.Notify(subscription.ID, map[string]any{"number": hexutil.Uint64(n), "hash": "0x1"})
		}
	}()
	return subscription, nil
}

func newHeadsServer(t *testing.T, numbers ...uint64) (server *rpc.Server, wsURL string) {
	t.Helper()
	server = rpc.NewServer()
	require.NoError(t, server.RegisterName("eth", &headsEth{numbers: numbers}))
	wsServer := httptest.NewServer(server.WebsocketHandler([]string{"*"}))
	t.Cleanup(func() {
		server.Stop()
		wsServer.Close()
	})
	return server, "ws" + strings.TrimPrefix(wsServer.URL, "http")
}

func receive[T any](t *testing.T, ch <-chan T) (T, bool) {
	t.Helper()
	select {
	case v, ok := <-ch:
		return v, ok
	case <-time.After(5 * time.Second):
		require.Fail(t, "nothing received")
		panic("unreachable")
	}
}

func TestEvmRpcBlockInteractor_SubscribeNewBlocks(t *testing.T) {
	t.Run("DeliversInOrderUntilCancelled", func(t *testing.T) {
		// 11 comes twice, as after a reorg
		_, wsURL := newHeadsServer(t, 10, 11, 11, 12)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		numbers, errs, err := newTestInteractor(t, wsURL, common.CommitmentConfirmed, nil).SubscribeNewBlocks(ctx)

		require.NoError(t, err)
		for _, want := range []uint64{10, 11, 11, 12} {
			got, ok := receive(t, numbers)
			require.True(t, ok)
			assert.Equal(t, want, got)
		}
		cancel()
		_, ok := receive(t, numbers)
		assert.False(t, ok, "the channel is closed when ctx is done")
		assert.Empty(t, errs)
	})

	t.Run("LostConnectionIsReported", func(t *testing.T) {
		server, wsURL := newHeadsServer(t, 10)
		numbers, errs, err := newTestInteractor(t, wsURL, common.CommitmentConfirmed, nil).SubscribeNewBlocks(context.Background())
		require.NoError(t, err)
		_, _ = receive(t, numbers)

		server.Stop()

		subscriptionErr, _ := receive(t, errs)
		require.ErrorContains(t, subscriptionErr, "newHeads subscription")
		_, ok := receive(t, numbers)
		assert.False(t, ok)
	})

	t.Run("UnsupportedOverHttp", func(t *testing.T) {
		node := newFakeNode(t, &fakeEth{})

		_, _, err := newTestInteractor(t, node.httpURL, common.CommitmentConfirmed, nil).SubscribeNewBlocks(context.Background())

		require.True(t, errors.Is(err, rpc.ErrNotificationsUnsupported), "got %v", err)
	})
}
