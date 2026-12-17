package evm

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/rpc"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/httpclient"
)

const (
	methodGetBlockByNumber      = "eth_getBlockByNumber"
	methodGetLogs               = "eth_getLogs"
	methodGetTransactionByHash  = "eth_getTransactionByHash"
	methodGetTransactionReceipt = "eth_getTransactionReceipt"
	methodCall                  = "eth_call"

	subscriptionNewHeads = "newHeads"
)

// errCodePrunedHistory is the JSON-RPC error code of a request for a block the
// node has pruned (EIP-4444).
const errCodePrunedHistory = 4444

// EvmRpcBlockInteractor implements interactor.EvmBlockInteractor against an
// EVM node's JSON-RPC endpoint, over HTTP or WebSocket.
// GetCurrentBlockNumber reads the chain at the block tag of the interactor's
// commitment (see blockTag); the other calls name the block or transaction
// they ask for, and GetBlocks needs no call. A failure is returned immediately
// rather than retried internally, since retrying is the caller's concern.
//
// The connection is opened on first use, not by the constructor, and a failed
// connection attempt is tried again on the next call. Connecting doesn't hold
// the interactor's lock, so a slow WebSocket handshake doesn't block other
// callers on it.
//
// TODO(AS2-5559): close the connection at shutdown (WebSocket connections stay
// open), following the Close pattern of the other modules.
// TODO(AS2-5559): rate limit the calls; solana.RateLimitedBlockInteractor is
// tied to Solana's TooManyRequestsError.
type EvmRpcBlockInteractor struct {
	url            string
	headers        http.Header
	connectionType common.ConnectionType
	httpClient     *http.Client
	connectTimeout time.Duration
	commitment     common.Commitment

	mu     sync.Mutex
	client *rpc.Client
}

// NewEvmRpcBlockInteractor builds an EvmRpcBlockInteractor targeting
// connection's endpoint, which must be an HTTP or a WebSocket connection; its
// headers are sent with every request (on WebSocket, with the handshake).
// client configures the HTTP transport's connection pooling and timeouts, and
// its ConnectTimeout bounds the WebSocket handshake. commitment is the level
// every call reads the chain at.
func NewEvmRpcBlockInteractor(connection common.Connection, client *httpclient.HttpClient, commitment common.Commitment) (*EvmRpcBlockInteractor, error) {
	if connection == nil {
		return nil, domainerrors.NewEmptyFieldError("Connection", "EvmRpcBlockInteractor")
	}
	if err := connection.Validate(); err != nil {
		return nil, err
	}
	connectionType := connection.ConnectionType()
	if connectionType != common.ConnectionTypeHttp && connectionType != common.ConnectionTypeWs {
		return nil, domainerrors.NewInvalidFieldError(
			"Connection", "EvmRpcBlockInteractor",
			fmt.Sprintf("must be an HTTP or a WS connection, got %s", connectionType),
		)
	}
	if client == nil {
		return nil, domainerrors.NewEmptyFieldError("Client", "EvmRpcBlockInteractor")
	}
	if commitment == "" {
		return nil, domainerrors.NewEmptyFieldError("Commitment", "EvmRpcBlockInteractor")
	}
	if !commitment.IsValid() {
		return nil, domainerrors.NewInvalidFieldError(
			"Commitment", "EvmRpcBlockInteractor", "unsupported commitment "+commitment.String(),
		)
	}

	endpoint := connection.ConnectionEndpoint()
	headers := make(http.Header, len(endpoint.Headers))
	for name, value := range endpoint.Headers {
		headers.Set(name, value)
	}
	return &EvmRpcBlockInteractor{
		url:            endpoint.URL(),
		headers:        headers,
		connectionType: connectionType,
		httpClient:     newHTTPClient(client),
		connectTimeout: client.ConnectTimeout,
		commitment:     commitment,
	}, nil
}

// blockTag maps c to the EVM block tag the interactor reads the chain at. A
// node that doesn't support the tag (some chains have no safe or finalized
// block) fails the call: there is no fallback to latest. c is validated by
// NewEvmRpcBlockInteractor, so the fallback is unreachable.
func blockTag(c common.Commitment) string {
	switch c {
	case common.CommitmentUnconfirmed:
		return "latest"
	case common.CommitmentConfirmed:
		return "safe"
	case common.CommitmentFinalized:
		return "finalized"
	}
	return "latest"
}

func newHTTPClient(cfg *httpclient.HttpClient) *http.Client {
	dialer := &net.Dialer{Timeout: cfg.ConnectTimeout}
	transport := &http.Transport{
		DialContext:         dialer.DialContext,
		MaxIdleConnsPerHost: cfg.MaxIdleConnections,
		IdleConnTimeout:     cfg.KeepAliveDuration,
	}
	return &http.Client{Transport: transport, Timeout: cfg.CallTimeout}
}

// rpcClient returns the interactor's rpc client, connecting it on first use.
// A failed connection attempt isn't kept, so the next call tries again. The
// lock isn't held while connecting: callers that connect at the same time each
// dial, the first to finish is kept and the others are closed.
func (i *EvmRpcBlockInteractor) rpcClient(ctx context.Context) (*rpc.Client, error) {
	i.mu.Lock()
	client := i.client
	i.mu.Unlock()
	if client != nil {
		return client, nil
	}

	client, err := i.dial(ctx)
	if err != nil {
		return nil, err
	}

	i.mu.Lock()
	defer i.mu.Unlock()
	if i.client != nil {
		// Another caller connected first: keep its client
		client.Close()
		return i.client, nil
	}
	i.client = client
	return client, nil
}

// dial connects a new rpc client to the node.
func (i *EvmRpcBlockInteractor) dial(ctx context.Context) (*rpc.Client, error) {
	options := []rpc.ClientOption{rpc.WithHeaders(i.headers)}
	if i.connectionType == common.ConnectionTypeHttp {
		options = append(options, rpc.WithHTTPClient(i.httpClient))
	}
	// The context only bounds connecting (the WebSocket handshake); an HTTP
	// client connects per request, bounded by its own transport
	dialCtx := ctx
	if i.connectTimeout > 0 {
		var cancel context.CancelFunc
		dialCtx, cancel = context.WithTimeout(ctx, i.connectTimeout)
		defer cancel()
	}
	client, err := rpc.DialOptions(dialCtx, i.url, options...)
	if err != nil {
		return nil, fmt.Errorf("evm rpc: connect: %w", err)
	}
	return client, nil
}

// Type returns interactor.TypeBlock.
func (i *EvmRpcBlockInteractor) Type() interactor.Type {
	return interactor.TypeBlock
}

// GetBlock calls eth_getBlockByNumber for number, with its full transactions,
// and returns a *block.EvmBlock. A node answers null for a block it doesn't
// have yet, which is returned as block.ErrBlockNotAvailable.
func (i *EvmRpcBlockInteractor) GetBlock(ctx context.Context, number uint64) (block.Block, error) {
	var result *blockResult
	if err := i.call(ctx, &result, methodGetBlockByNumber, hexutil.Uint64(number), true); err != nil {
		return nil, err
	}
	if result == nil {
		return nil, fmt.Errorf("evm rpc: %s: block %d: %w", methodGetBlockByNumber, number, block.ErrBlockNotAvailable)
	}
	b, err := result.toDomain()
	if err != nil {
		return nil, fmt.Errorf("evm rpc: %s: block %d: %w", methodGetBlockByNumber, number, err)
	}
	return b, nil
}

// GetLogs calls eth_getLogs for the block with hash blockHash.
func (i *EvmRpcBlockInteractor) GetLogs(ctx context.Context, blockHash string) ([]block.EvmLog, error) {
	var result []logResult
	if err := i.call(ctx, &result, methodGetLogs, map[string]any{"blockHash": blockHash}); err != nil {
		return nil, err
	}
	return toLogs(result), nil
}

// GetTransactionReceipt calls eth_getTransactionReceipt. A null answer is
// returned as block.ErrBlockNotAvailable.
func (i *EvmRpcBlockInteractor) GetTransactionReceipt(ctx context.Context, transactionHash string) (*block.EvmReceipt, error) {
	var result *receiptResult
	if err := i.call(ctx, &result, methodGetTransactionReceipt, transactionHash); err != nil {
		return nil, err
	}
	if result == nil {
		return nil, fmt.Errorf("evm rpc: %s: transaction %s: %w", methodGetTransactionReceipt, transactionHash, block.ErrBlockNotAvailable)
	}
	return result.toDomain(), nil
}

// GetRevertReason runs the transaction again with eth_call on its parent
// block's state and returns the reason of the revert. It returns nil when the
// revert carries no reason, or when the call doesn't revert there.
func (i *EvmRpcBlockInteractor) GetRevertReason(ctx context.Context, transactionHash string) (*string, error) {
	var tx *transactionResult
	if err := i.call(ctx, &tx, methodGetTransactionByHash, transactionHash); err != nil {
		return nil, err
	}
	// A transaction in no block (pending) has no state to run on
	if tx == nil || valueOrZero(tx.BlockNumber) == 0 {
		return nil, fmt.Errorf("evm rpc: %s: transaction %s: %w", methodGetTransactionByHash, transactionHash, block.ErrBlockNotAvailable)
	}

	// Without gas price, so the sender's balance doesn't have to cover the fee
	message := map[string]any{
		"from":  tx.From,
		"gas":   tx.Gas,
		"value": tx.Value,
		"data":  tx.Input,
	}
	if tx.To != nil {
		message["to"] = *tx.To
	}
	var output string
	err := i.call(ctx, &output, methodCall, message, *tx.BlockNumber-1)
	if err == nil {
		return nil, nil
	}
	if reason, ok := revertReasonFromError(err); ok {
		return reason, nil
	}
	return nil, err
}

// SubscribeNewBlocks subscribes to the node's newHeads, which follow the
// chain's latest block: a caller that reads at a higher commitment uses them
// as a signal to check GetCurrentBlockNumber. On an HTTP connection it returns
// rpc.ErrNotificationsUnsupported.
func (i *EvmRpcBlockInteractor) SubscribeNewBlocks(ctx context.Context) (<-chan uint64, <-chan error, error) {
	client, err := i.rpcClient(ctx)
	if err != nil {
		return nil, nil, err
	}
	heads := make(chan blockNumberResult)
	subscription, err := client.EthSubscribe(ctx, heads, subscriptionNewHeads)
	if err != nil {
		return nil, nil, fmt.Errorf("evm rpc: subscribe to %s: %w", subscriptionNewHeads, err)
	}

	numbers := make(chan uint64)
	// Buffered, so the goroutine ends even if nobody reads the error
	errs := make(chan error, 1)
	go func() {
		defer close(numbers)
		defer subscription.Unsubscribe()
		for {
			select {
			case <-ctx.Done():
				return
			case err := <-subscription.Err():
				// nil when the client was closed
				if err == nil {
					err = rpc.ErrClientQuit
				}
				errs <- fmt.Errorf("evm rpc: %s subscription: %w", subscriptionNewHeads, err)
				return
			case head := <-heads:
				select {
				case <-ctx.Done():
					return
				case numbers <- uint64(head.Number):
				}
			}
		}
	}()
	return numbers, errs, nil
}

// call calls method on the node and decodes its answer into result. A request
// for pruned history is returned as block.ErrBlockCleanedUp.
func (i *EvmRpcBlockInteractor) call(ctx context.Context, result any, method string, args ...any) error {
	client, err := i.rpcClient(ctx)
	if err != nil {
		return err
	}
	if err := client.CallContext(ctx, result, method, args...); err != nil {
		var rpcErr rpc.Error
		if errors.As(err, &rpcErr) && rpcErr.ErrorCode() == errCodePrunedHistory {
			return fmt.Errorf("evm rpc: %s: %s: %w", method, rpcErr.Error(), block.ErrBlockCleanedUp)
		}
		return fmt.Errorf("evm rpc: %s: %w", method, err)
	}
	return nil
}

// blockNumberResult is the only field GetCurrentBlockNumber and
// SubscribeNewBlocks read of a block. Decoding just it, rather than a full header, tolerates
// nodes whose headers miss or add fields.
type blockNumberResult struct {
	Number hexutil.Uint64 `json:"number"`
}

// GetCurrentBlockNumber calls eth_getBlockByNumber for the block tag of the
// interactor's commitment and returns that block's number. A node that has no
// block for the tag, or doesn't support it, answers null, which is returned
// as an error naming the tag.
func (i *EvmRpcBlockInteractor) GetCurrentBlockNumber(ctx context.Context) (uint64, error) {
	tag := blockTag(i.commitment)
	var result *blockNumberResult
	if err := i.call(ctx, &result, methodGetBlockByNumber, tag, false); err != nil {
		return 0, err
	}
	if result == nil {
		return 0, fmt.Errorf("evm rpc: %s: no block for tag %q", methodGetBlockByNumber, tag)
	}
	return uint64(result.Number), nil
}

// GetBlocks returns every number in [startNumber, endNumber], without calling
// the node: on an EVM chain every block number has a block. Callers keep
// endNumber at or below the current block number. startNumber must not be
// after endNumber.
func (i *EvmRpcBlockInteractor) GetBlocks(_ context.Context, startNumber, endNumber uint64) ([]uint64, error) {
	if startNumber > endNumber {
		return nil, fmt.Errorf("evm rpc: GetBlocks: start block %d is after end block %d", startNumber, endNumber)
	}
	numbers := make([]uint64, 0, endNumber-startNumber+1)
	// Stops at endNumber before incrementing, so n can't overflow when
	// endNumber is the largest uint64
	for n := startNumber; ; n++ {
		numbers = append(numbers, n)
		if n == endNumber {
			break
		}
	}
	return numbers, nil
}

var _ interactor.EvmBlockInteractor = (*EvmRpcBlockInteractor)(nil)
