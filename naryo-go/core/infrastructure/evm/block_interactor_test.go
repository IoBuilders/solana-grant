//go:build test

package evm

import (
	"context"
	"errors"
	"math"
	"net"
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

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/httpclient"
)

// blockTagCases pairs every common.Commitment with the EVM block tag it must
// be read at.
var blockTagCases = []struct {
	commitment common.Commitment
	want       string
}{
	{common.CommitmentUnconfirmed, "latest"},
	{common.CommitmentConfirmed, "safe"},
	{common.CommitmentFinalized, "finalized"},
}

// TestBlockTagCases_CoverAllCommitments guards blockTagCases, so a newly
// added common.Commitment can't go untested.
func TestBlockTagCases_CoverAllCommitments(t *testing.T) {
	covered := make([]common.Commitment, 0, len(blockTagCases))
	for _, tc := range blockTagCases {
		covered = append(covered, tc.commitment)
		assert.Equal(t, tc.want, blockTag(tc.commitment), tc.commitment.String())
	}
	assert.ElementsMatch(t, common.AllCommitments(), covered)
}

// --- fake node ---

// fakeEth is the eth service of a fake EVM node, served by go-ethereum's own
// rpc server. GetBlockByNumber records every tag it is asked for and answers
// with number, null when number is nil, or err when set.
type fakeEth struct {
	mu     sync.Mutex
	tags   []string
	number *uint64
	err    error
}

type fakeBlock struct {
	Number hexutil.Uint64 `json:"number"`
	Hash   string         `json:"hash"`
}

func (f *fakeEth) GetBlockByNumber(tag string, _ bool) (*fakeBlock, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tags = append(f.tags, tag)
	if f.err != nil {
		return nil, f.err
	}
	if f.number == nil {
		return nil, nil
	}
	return &fakeBlock{Number: hexutil.Uint64(*f.number), Hash: "0xhash"}, nil
}

func (f *fakeEth) requestedTags() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.tags...)
}

// fakeNode serves eth over HTTP and WebSocket, recording the request headers
// (on WebSocket, the handshake's).
type fakeNode struct {
	eth     *fakeEth
	httpURL string
	wsURL   string

	mu      sync.Mutex
	headers []http.Header
}

func newFakeNode(t *testing.T, eth *fakeEth) *fakeNode {
	t.Helper()
	server := rpc.NewServer()
	require.NoError(t, server.RegisterName("eth", eth))
	n := &fakeNode{eth: eth}

	httpServer := httptest.NewServer(n.recordHeaders(server))
	wsServer := httptest.NewServer(n.recordHeaders(server.WebsocketHandler([]string{"*"})))
	t.Cleanup(func() {
		server.Stop()
		httpServer.Close()
		wsServer.Close()
	})
	n.httpURL = httpServer.URL
	n.wsURL = "ws" + strings.TrimPrefix(wsServer.URL, "http")
	return n
}

func (n *fakeNode) recordHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.mu.Lock()
		n.headers = append(n.headers, r.Header.Clone())
		n.mu.Unlock()
		next.ServeHTTP(w, r)
	})
}

func (n *fakeNode) requestHeaders() []http.Header {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]http.Header(nil), n.headers...)
}

func testHTTPClient() *httpclient.HttpClient {
	return httpclient.NewHttpClient(10, time.Second, time.Second, time.Second, time.Second, 5*time.Second, time.Second, false)
}

func newConnection(t *testing.T, rawURL string, headers map[string]string) common.Connection {
	t.Helper()
	endpoint, err := common.NewConnectionEndpoint(rawURL, headers)
	require.NoError(t, err)
	if strings.HasPrefix(rawURL, "ws") {
		connection, err := common.NewWsConnection(endpoint, common.DefaultRetryConfiguration())
		require.NoError(t, err)
		return connection
	}
	connection, err := common.NewHttpConnection(endpoint, common.DefaultRetryConfiguration(), nil)
	require.NoError(t, err)
	return connection
}

// newTestInteractor builds an interactor for rawURL and closes its rpc client
// at the end of the test.
func newTestInteractor(t *testing.T, rawURL string, commitment common.Commitment, headers map[string]string) *EvmRpcBlockInteractor {
	t.Helper()
	i, err := NewEvmRpcBlockInteractor(newConnection(t, rawURL, headers), testHTTPClient(), commitment)
	require.NoError(t, err)
	t.Cleanup(func() {
		i.mu.Lock()
		defer i.mu.Unlock()
		if i.client != nil {
			i.client.Close()
		}
	})
	return i
}

func numberPtr(n uint64) *uint64 { return &n }

// --- constructor ---

func TestNewEvmRpcBlockInteractor(t *testing.T) {
	httpConnection := newConnection(t, "https://eth.example.com", nil)
	client := testHTTPClient()

	t.Run("ValidHttpAndWs", func(t *testing.T) {
		for _, rawURL := range []string{"https://eth.example.com", "wss://eth.example.com"} {
			i, err := NewEvmRpcBlockInteractor(newConnection(t, rawURL, nil), client, common.CommitmentConfirmed)
			require.NoError(t, err, rawURL)
			assert.Equal(t, interactor.TypeBlock, i.Type())
		}
	})

	t.Run("DoesNotConnect", func(t *testing.T) {
		// Nothing listens on port 1: building the interactor still succeeds
		i, err := NewEvmRpcBlockInteractor(newConnection(t, "ws://127.0.0.1:1", nil), client, common.CommitmentConfirmed)
		require.NoError(t, err)
		assert.Nil(t, i.client)
	})

	invalid := map[string]struct {
		connection common.Connection
		client     *httpclient.HttpClient
		commitment common.Commitment
	}{
		"NilConnection":     {connection: nil, client: client, commitment: common.CommitmentConfirmed},
		"InvalidConnection": {connection: &common.HttpConnection{}, client: client, commitment: common.CommitmentConfirmed},
		"NilClient":         {connection: httpConnection, client: nil, commitment: common.CommitmentConfirmed},
		"EmptyCommitment":   {connection: httpConnection, client: client, commitment: ""},
		"InvalidCommitment": {connection: httpConnection, client: client, commitment: "safe"},
	}
	for name, tc := range invalid {
		t.Run(name, func(t *testing.T) {
			i, err := NewEvmRpcBlockInteractor(tc.connection, tc.client, tc.commitment)
			require.ErrorIs(t, err, domainerrors.ErrValidation)
			assert.Nil(t, i)
		})
	}
}

// --- GetCurrentBlockNumber ---

func TestEvmRpcBlockInteractor_GetCurrentBlockNumber(t *testing.T) {
	t.Run("OverHttpAndWs", func(t *testing.T) {
		node := newFakeNode(t, &fakeEth{number: numberPtr(1234)})
		for _, rawURL := range []string{node.httpURL, node.wsURL} {
			i := newTestInteractor(t, rawURL, common.CommitmentConfirmed, nil)

			number, err := i.GetCurrentBlockNumber(context.Background())

			require.NoError(t, err, rawURL)
			assert.Equal(t, uint64(1234), number, rawURL)
		}
	})

	t.Run("ReadsAtTheCommitmentsBlockTag", func(t *testing.T) {
		for _, tc := range blockTagCases {
			t.Run(tc.commitment.String(), func(t *testing.T) {
				eth := &fakeEth{number: numberPtr(7)}
				node := newFakeNode(t, eth)
				i := newTestInteractor(t, node.httpURL, tc.commitment, nil)

				_, err := i.GetCurrentBlockNumber(context.Background())

				require.NoError(t, err)
				assert.Equal(t, []string{tc.want}, eth.requestedTags())
			})
		}
	})

	t.Run("NullResultNamesTheTag", func(t *testing.T) {
		node := newFakeNode(t, &fakeEth{})
		i := newTestInteractor(t, node.httpURL, common.CommitmentFinalized, nil)

		_, err := i.GetCurrentBlockNumber(context.Background())

		require.ErrorContains(t, err, `no block for tag "finalized"`)
	})

	t.Run("RpcError", func(t *testing.T) {
		node := newFakeNode(t, &fakeEth{err: errors.New("safe block not found")})
		i := newTestInteractor(t, node.httpURL, common.CommitmentConfirmed, nil)

		_, err := i.GetCurrentBlockNumber(context.Background())

		require.ErrorContains(t, err, "safe block not found")
	})

	t.Run("CancelledContext", func(t *testing.T) {
		node := newFakeNode(t, &fakeEth{number: numberPtr(7)})
		i := newTestInteractor(t, node.httpURL, common.CommitmentConfirmed, nil)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := i.GetCurrentBlockNumber(ctx)

		require.ErrorIs(t, err, context.Canceled)
	})

	t.Run("SendsEndpointHeaders", func(t *testing.T) {
		node := newFakeNode(t, &fakeEth{number: numberPtr(7)})
		for _, rawURL := range []string{node.httpURL, node.wsURL} {
			i := newTestInteractor(t, rawURL, common.CommitmentConfirmed, map[string]string{"X-Api-Key": "secret"})

			_, err := i.GetCurrentBlockNumber(context.Background())
			require.NoError(t, err, rawURL)
		}

		headers := node.requestHeaders()
		require.Len(t, headers, 2)
		for _, h := range headers {
			assert.Equal(t, "secret", h.Get("X-Api-Key"))
		}
	})

	t.Run("FailedConnectionIsRetriedOnTheNextCall", func(t *testing.T) {
		server := rpc.NewServer()
		require.NoError(t, server.RegisterName("eth", &fakeEth{number: numberPtr(42)}))
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		wsServer := httptest.NewUnstartedServer(server.WebsocketHandler([]string{"*"}))
		// The first connection is dropped before the WebSocket handshake
		wsServer.Listener = &dropFirstConnListener{Listener: listener}
		wsServer.Start()
		t.Cleanup(func() {
			server.Stop()
			wsServer.Close()
		})
		i := newTestInteractor(t, "ws"+strings.TrimPrefix(wsServer.URL, "http"), common.CommitmentConfirmed, nil)

		_, err = i.GetCurrentBlockNumber(context.Background())
		require.ErrorContains(t, err, "evm rpc: connect")

		number, err := i.GetCurrentBlockNumber(context.Background())

		require.NoError(t, err)
		assert.Equal(t, uint64(42), number)
	})

	t.Run("ConcurrentFirstCallsKeepOneClient", func(t *testing.T) {
		node := newFakeNode(t, &fakeEth{number: numberPtr(7)})
		i := newTestInteractor(t, node.wsURL, common.CommitmentConfirmed, nil)

		const callers = 8
		var wg sync.WaitGroup
		clients := make([]*rpc.Client, callers)
		errs := make([]error, callers)
		for c := range callers {
			wg.Go(func() {
				clients[c], errs[c] = i.rpcClient(context.Background())
			})
		}
		wg.Wait()

		for c := range callers {
			require.NoError(t, errs[c])
			assert.Same(t, i.client, clients[c], "every caller must get the kept client")
		}
		number, err := i.GetCurrentBlockNumber(context.Background())
		require.NoError(t, err)
		assert.Equal(t, uint64(7), number)
	})

	t.Run("NoConnectTimeout", func(t *testing.T) {
		node := newFakeNode(t, &fakeEth{number: numberPtr(7)})
		client := httpclient.NewHttpClient(10, time.Second, 0, time.Second, time.Second, 5*time.Second, time.Second, false)
		i, err := NewEvmRpcBlockInteractor(newConnection(t, node.wsURL, nil), client, common.CommitmentConfirmed)
		require.NoError(t, err)
		require.Zero(t, i.connectTimeout)
		t.Cleanup(func() {
			if i.client != nil {
				i.client.Close()
			}
		})

		number, err := i.GetCurrentBlockNumber(context.Background())

		require.NoError(t, err)
		assert.Equal(t, uint64(7), number)
	})
}

// dropFirstConnListener closes the first connection it accepts, so the first
// connection attempt to it fails, and accepts every later one normally.
type dropFirstConnListener struct {
	net.Listener
	once sync.Once
}

func (l *dropFirstConnListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		dropped := false
		l.once.Do(func() {
			_ = conn.Close()
			dropped = true
		})
		if !dropped {
			return conn, nil
		}
	}
}

// --- GetBlocks ---

func TestEvmRpcBlockInteractor_GetBlocks(t *testing.T) {
	// Nothing listens on port 1, so any call to the node would fail
	i := newTestInteractor(t, "ws://127.0.0.1:1", common.CommitmentConfirmed, nil)

	tests := map[string]struct {
		start, end uint64
		want       []uint64
	}{
		"Range":         {start: 10, end: 15, want: []uint64{10, 11, 12, 13, 14, 15}},
		"SingleBlock":   {start: 7, end: 7, want: []uint64{7}},
		"EndsAtMaxUint": {start: math.MaxUint64 - 2, end: math.MaxUint64, want: []uint64{math.MaxUint64 - 2, math.MaxUint64 - 1, math.MaxUint64}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			numbers, err := i.GetBlocks(context.Background(), tc.start, tc.end)

			require.NoError(t, err)
			assert.Equal(t, tc.want, numbers)
		})
	}

	t.Run("StartAfterEnd", func(t *testing.T) {
		_, err := i.GetBlocks(context.Background(), 16, 15)

		require.ErrorContains(t, err, "start block 16 is after end block 15")
	})

	assert.Nil(t, i.client, "GetBlocks must not connect to the node")
}
