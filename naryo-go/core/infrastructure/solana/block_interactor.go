package solana

import (
	"context"
	"fmt"
	"net"
	"net/http"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/httpclient"
)

// SolanaRpcBlockInteractor implements interactor.BlockInteractor against a
// Solana node's JSON-RPC HTTP endpoint. Each
// GetBlock/GetCurrentBlockNumber/GetBlocks call is a single, independent HTTP
// request: a failure is returned immediately rather than retried internally,
// since retrying is the caller's concern.
type SolanaRpcBlockInteractor struct {
	endpoint   string
	httpClient *http.Client
	commitment common.Commitment
}

// NewSolanaRpcBlockInteractor builds a SolanaRpcBlockInteractor targeting
// connection's endpoint. connection must be an HTTP connection (a Node may
// also be configured over WS for other purposes, e.g. slot subscriptions,
// but getBlock/getSlot are plain HTTP JSON-RPC calls here). client
// configures the underlying HTTP transport's connection pooling and
// timeouts. commitment is the level every getBlock/getSlot call reads the
// chain at.
func NewSolanaRpcBlockInteractor(connection common.Connection, client *httpclient.HttpClient, commitment common.Commitment) (*SolanaRpcBlockInteractor, error) {
	if connection == nil {
		return nil, domainerrors.NewEmptyFieldError("Connection", "SolanaRpcBlockInteractor")
	}
	if err := connection.Validate(); err != nil {
		return nil, err
	}
	if connection.ConnectionType() != common.ConnectionTypeHttp {
		return nil, domainerrors.NewInvalidFieldError(
			"Connection", "SolanaRpcBlockInteractor",
			fmt.Sprintf("must be an HTTP connection, got %s", connection.ConnectionType()),
		)
	}
	if client == nil {
		return nil, domainerrors.NewEmptyFieldError("Client", "SolanaRpcBlockInteractor")
	}
	if commitment == "" {
		return nil, domainerrors.NewEmptyFieldError("Commitment", "SolanaRpcBlockInteractor")
	}
	if !commitment.IsValid() {
		return nil, domainerrors.NewInvalidFieldError(
			"Commitment", "SolanaRpcBlockInteractor", "unsupported commitment "+commitment.String(),
		)
	}
	return &SolanaRpcBlockInteractor{
		endpoint:   connection.ConnectionEndpoint().URL(),
		httpClient: newHTTPClient(client),
		commitment: commitment,
	}, nil
}

// rpcCommitment maps c to its Solana JSON-RPC commitment value. c is
// validated by NewSolanaRpcBlockInteractor, so the fallback is unreachable.
func rpcCommitment(c common.Commitment) string {
	switch c {
	case common.CommitmentUnconfirmed:
		return "processed"
	case common.CommitmentConfirmed:
		return "confirmed"
	case common.CommitmentFinalized:
		return "finalized"
	}
	return "confirmed"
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

// Type returns interactor.TypeBlock.
func (i *SolanaRpcBlockInteractor) Type() interactor.Type {
	return interactor.TypeBlock
}

// GetBlock calls getBlock for slot, requesting json encoding (see rpcBlock) and no
// rewards, with maxSupportedTransactionVersion set to the highest version
// (v1) so blocks containing versioned transactions don't fail the whole call. A null RPC result means
// the leader skipped slot, so it returns an error wrapping
// block.ErrSlotSkipped, per the BlockInteractor contract; a JSON-RPC error
// result is mapped to a typed error by mapRPCError. The returned block is a
// *block.SolanaBlock, and it is nil whenever the error isn't.
func (i *SolanaRpcBlockInteractor) GetBlock(ctx context.Context, slot uint64) (block.Block, error) {
	params := []any{
		slot,
		map[string]any{
			"encoding":                       "json",
			"rewards":                        false,
			"maxSupportedTransactionVersion": 1,
			"commitment":                     rpcCommitment(i.commitment),
		},
	}
	var raw *rpcBlock
	if err := i.call(ctx, methodGetBlock, params, &raw); err != nil {
		return nil, err
	}
	if raw == nil {
		return nil, fmt.Errorf("solana rpc: getBlock: null result for slot %d: %w", slot, block.ErrSlotSkipped)
	}
	b, err := raw.toDomain(slot)
	if err != nil {
		// An untyped nil, so callers never get a nil *block.SolanaBlock
		// wrapped in a non-nil block.Block
		return nil, err
	}
	return b, nil
}

// GetCurrentBlockNumber calls getSlot at the interactor's configured
// commitment, the same level GetBlock reads at, and returns the current slot.
func (i *SolanaRpcBlockInteractor) GetCurrentBlockNumber(ctx context.Context) (uint64, error) {
	params := []any{map[string]any{"commitment": rpcCommitment(i.commitment)}}
	var slot uint64
	if err := i.call(ctx, methodGetSlot, params, &slot); err != nil {
		return 0, err
	}
	return slot, nil
}

// GetBlocks calls getBlocks at the interactor's configured commitment, the
// same level GetBlock reads at, in a single request. It doesn't split the
// range: a Solana node rejects a range wider than node.MaxPollSlotRange
// slots, so callers keep each range within it. startSlot must not be after
// endSlot.
func (i *SolanaRpcBlockInteractor) GetBlocks(ctx context.Context, startSlot, endSlot uint64) ([]uint64, error) {
	if startSlot > endSlot {
		return nil, fmt.Errorf("solana rpc: getBlocks: start slot %d is after end slot %d", startSlot, endSlot)
	}
	params := []any{startSlot, endSlot, map[string]any{"commitment": rpcCommitment(i.commitment)}}
	var slots []uint64
	if err := i.call(ctx, methodGetBlocks, params, &slots); err != nil {
		return nil, err
	}
	return slots, nil
}

var _ interactor.BlockInteractor = (*SolanaRpcBlockInteractor)(nil)
