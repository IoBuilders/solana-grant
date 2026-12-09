//go:build test

package interactor

import (
	"context"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/helius-labs/laserstream-sdk/go"
	"github.com/helius-labs/laserstream-sdk/go/proto"
	"github.com/mr-tron/base58"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const (
	waitTimeout = 5 * time.Second
	// resubscribeDelay stands in for the retry mechanism's wait between Stop
	// and the next Subscribe.
	resubscribeDelay = 200 * time.Millisecond
)

// fakeGeyser is an in-process Geyser gRPC server: each Subscribe stream records
// the initial request and API token, sends updates, then records every later
// subscription change (Write) until the client goes away. While a stream is
// open, a signal on drop ends the stream as Unavailable, as a server going away
// would. SubscribeReplayInfo answers with firstAvailable, or replayInfoErr when
// set.
type fakeGeyser struct {
	proto.UnimplementedGeyserServer
	requests       chan *proto.SubscribeRequest
	updated        chan *proto.SubscribeRequest
	tokens         chan string
	updates        []*proto.SubscribeUpdate
	drop           chan struct{}
	firstAvailable *uint64
	replayInfoErr  error
	maxAccounts    int
}

func (f *fakeGeyser) SubscribeReplayInfo(_ context.Context, _ *proto.SubscribeReplayInfoRequest) (*proto.SubscribeReplayInfoResponse, error) {
	if f.replayInfoErr != nil {
		return nil, f.replayInfoErr
	}
	return &proto.SubscribeReplayInfoResponse{FirstAvailable: f.firstAvailable}, nil
}

func (f *fakeGeyser) Subscribe(stream grpc.BidiStreamingServer[proto.SubscribeRequest, proto.SubscribeUpdate]) error {
	req, err := stream.Recv()
	if err != nil {
		return err
	}
	var token string
	if md, ok := metadata.FromIncomingContext(stream.Context()); ok {
		if v := md.Get("x-token"); len(v) > 0 {
			token = v[0]
		}
	}
	f.tokens <- token
	f.requests <- req
	for _, filter := range req.GetTransactions() {
		if f.maxAccounts > 0 && len(filter.GetAccountInclude()) > f.maxAccounts {
			return status.Errorf(codes.InvalidArgument, "Max amount of Pubkeys reached, only %d allowed", f.maxAccounts)
		}
	}

	for _, u := range f.updates {
		if err := stream.Send(u); err != nil {
			return err
		}
	}
	received := make(chan *proto.SubscribeRequest)
	go func() {
		defer close(received)
		for {
			req, err := stream.Recv()
			if err != nil {
				return
			}
			select {
			case received <- req:
			case <-stream.Context().Done():
				return
			}
		}
	}()

	for {
		select {
		case req, ok := <-received:
			if !ok {
				return nil
			}
			if req.Transactions != nil { // skip the SDK's keepalive pings
				f.updated <- req
			}
		case <-f.drop:
			return status.Error(codes.Unavailable, "fake geyser dropped the stream")
		}
	}
}

// startFakeGeyser serves fake on a random local port and returns the plaintext
// endpoint the laserstream client should dial.
func startFakeGeyser(t *testing.T, updates ...*proto.SubscribeUpdate) (*fakeGeyser, string) {
	t.Helper()
	return serveFakeGeyser(t, &fakeGeyser{updates: updates})
}

// serveFakeGeyser serves fake, initializing its channels.
func serveFakeGeyser(t *testing.T, fake *fakeGeyser) (*fakeGeyser, string) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	fake.requests = make(chan *proto.SubscribeRequest, 10)
	fake.updated = make(chan *proto.SubscribeRequest, 10)
	fake.tokens = make(chan string, 10)
	fake.drop = make(chan struct{})
	srv := grpc.NewServer()
	proto.RegisterGeyserServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	return fake, "http://" + lis.Addr().String()
}

func transactionUpdate(slot uint64, sig []byte) *proto.SubscribeUpdate {
	return &proto.SubscribeUpdate{
		UpdateOneof: &proto.SubscribeUpdate_Transaction{
			Transaction: &proto.SubscribeUpdateTransaction{
				Slot: slot,
				Transaction: &proto.SubscribeUpdateTransactionInfo{
					Signature: sig,
					Transaction: &proto.Transaction{
						Message: &proto.Message{
							AccountKeys:  [][]byte{key(1), key(2)},
							Instructions: []*proto.CompiledInstruction{{ProgramIdIndex: 1, Accounts: []byte{0}, Data: []byte{7}}},
						},
					},
					Meta: &proto.TransactionStatusMeta{LogMessages: []string{"Program log: ok"}},
				},
			},
		},
	}
}

func receiveRequest(t *testing.T, fake *fakeGeyser) (*proto.SubscribeRequest, string) {
	t.Helper()
	select {
	case token := <-fake.tokens:
		return <-fake.requests, token
	case <-time.After(waitTimeout):
		t.Fatal("fake geyser never received a subscription")
		return nil, ""
	}
}

func receiveUpdate(t *testing.T, updates <-chan block.SolanaSubscriptionUpdate) block.SolanaSubscriptionUpdate {
	t.Helper()
	select {
	case u := <-updates:
		return u
	case <-time.After(waitTimeout):
		t.Fatal("no update received")
		return nil
	}
}

func receiveTransaction(t *testing.T, updates <-chan block.SolanaSubscriptionUpdate) block.SolanaSubscriptionTransaction {
	t.Helper()
	tx, ok := receiveUpdate(t, updates).(block.SolanaSubscriptionTransaction)
	require.True(t, ok, "the next update must be a transaction")
	return tx
}

func slotUpdate(slot uint64, status proto.SlotStatus) *proto.SubscribeUpdate {
	return &proto.SubscribeUpdate{
		Filters:     []string{"node-a-slots"},
		UpdateOneof: &proto.SubscribeUpdate_Slot{Slot: &proto.SubscribeUpdateSlot{Slot: slot, Status: status}},
	}
}

// newGrpcNode builds a valid Solana node named "node-a" that subscribes over
// GRPC to endpoint with token and bufferSize.
func newGrpcNode(t *testing.T, endpoint, token string, commitment common.Commitment, bufferSize int) *node.Node {
	t.Helper()
	return newGrpcNodeWithMaxAccounts(t, endpoint, token, commitment, bufferSize, 0)
}

// newGrpcNodeWithMaxAccounts is newGrpcNode with a maxAccountsPerFilter.
func newGrpcNodeWithMaxAccounts(t *testing.T, endpoint, token string, commitment common.Commitment, bufferSize, maxAccountsPerFilter int) *node.Node {
	t.Helper()
	connectionEndpoint, err := common.NewConnectionEndpointFromURL(endpoint)
	require.NoError(t, err)
	connection, err := common.NewHttpConnection(connectionEndpoint, common.DefaultRetryConfiguration(), nil)
	require.NoError(t, err)
	method, err := node.NewGrpcTransactionSubscriptionMethodConfiguration(token, bufferSize, maxAccountsPerFilter, 0)
	require.NoError(t, err)
	subscription, err := node.NewSubscriptionConfiguration(method, 0, false)
	require.NoError(t, err)
	name, err := node.NewName("node-a")
	require.NoError(t, err)
	n, err := node.NewSolanaNode(uuid.New(), name, connection, subscription, commitment, newBackfillRpcFor(t, commitment), nil, nil)
	require.NoError(t, err)
	return n
}

// newBackfillRpcFor returns the backfill RPC a GRPC node at commitment needs:
// one is required unless the commitment is UNCONFIRMED, where it's rejected.
func newBackfillRpcFor(t *testing.T, commitment common.Commitment) *node.BackfillRpc {
	t.Helper()
	if commitment == common.CommitmentUnconfirmed {
		return nil
	}
	endpoint, err := common.NewConnectionEndpointFromURL("http://127.0.0.1:8899")
	require.NoError(t, err)
	connection, err := common.NewHttpConnection(endpoint, common.DefaultRetryConfiguration(), nil)
	require.NoError(t, err)
	poll, err := node.NewPollBlockSubscriptionMethodConfiguration(time.Second, 0)
	require.NoError(t, err)
	subscription, err := node.NewSubscriptionConfiguration(poll, 0, false)
	require.NoError(t, err)
	backfillRpc, err := node.NewBackfillRpc(connection, subscription)
	require.NoError(t, err)
	return &backfillRpc
}

// newTestHeliusSdk builds a HeliusSdk for a GRPC node (see newGrpcNode).
func newTestHeliusSdk(t *testing.T, endpoint, token string, commitment common.Commitment, bufferSize int) *HeliusSdk {
	t.Helper()
	h, err := NewHeliusSdk(newGrpcNode(t, endpoint, token, commitment, bufferSize))
	require.NoError(t, err)
	return h
}

func TestNewHeliusSdk_BuffersTransactionsUpToBufferSize(t *testing.T) {
	h := newTestHeliusSdk(t, "http://127.0.0.1:1", "token", common.CommitmentConfirmed, 10)

	assert.Equal(t, 10, cap(h.updates))
}

func TestNewHeliusSdk_InvalidCommitment(t *testing.T) {
	n := newGrpcNode(t, "http://127.0.0.1:1", "token", common.CommitmentConfirmed, 10)
	n.Commitment = "UNKNOWN" // NewSolanaNode rejects it, so it can only be set afterwards

	h, err := NewHeliusSdk(n)
	assert.Nil(t, h)
	assert.Error(t, err)
}

func TestNewHeliusSdk_NonGrpcSubscription(t *testing.T) {
	n := newGrpcNode(t, "http://127.0.0.1:1", "token", common.CommitmentConfirmed, 10)
	method, err := node.NewPollBlockSubscriptionMethodConfiguration(time.Second, 0)
	require.NoError(t, err)
	n.Subscription.MethodConfiguration = method

	h, err := NewHeliusSdk(n)
	assert.Nil(t, h)
	assert.ErrorContains(t, err, "POLL")
}

func TestHeliusSdk_Subscribe_SendsSubscriptionRequest(t *testing.T) {
	fake, endpoint := startFakeGeyser(t)
	h := newTestHeliusSdk(t, endpoint, "secret-token", common.CommitmentConfirmed, 10)
	t.Cleanup(h.Close)

	slot := uint64(1234)
	_, _, err := h.Subscribe(context.Background(), []string{"addr1", "addr2"}, &slot)
	require.NoError(t, err)

	req, token := receiveRequest(t, fake)
	assert.Equal(t, "secret-token", token)
	require.NotNil(t, req.FromSlot)
	assert.Equal(t, slot, *req.FromSlot)
	require.NotNil(t, req.Commitment)
	assert.Equal(t, proto.CommitmentLevel_CONFIRMED, *req.Commitment)

	require.Contains(t, req.Transactions, "node-a-subscription")
	filter := req.Transactions["node-a-subscription"]
	assert.Equal(t, []string{"addr1", "addr2"}, filter.AccountInclude)
	require.NotNil(t, filter.Vote)
	assert.False(t, *filter.Vote)
	assert.Nil(t, filter.Failed, "both successful and failed transactions must be requested")

	require.Contains(t, req.Slots, "node-a-slots")
	slots := req.Slots["node-a-slots"]
	require.NotNil(t, slots.FilterByCommitment)
	assert.True(t, *slots.FilterByCommitment, "only slots reached at the subscription commitment")
	require.NotNil(t, slots.InterslotUpdates)
	assert.False(t, *slots.InterslotUpdates)
}

func TestHeliusSdk_Subscribe_StreamsSlotsReachedInOrder(t *testing.T) {
	_, endpoint := startFakeGeyser(t,
		transactionUpdate(100, []byte{1, 1, 1}),
		slotUpdate(100, proto.SlotStatus_SLOT_PROCESSED),
		slotUpdate(100, proto.SlotStatus_SLOT_CONFIRMED),
		transactionUpdate(101, []byte{2, 2, 2}),
		slotUpdate(101, proto.SlotStatus_SLOT_CONFIRMED),
	)
	h := newTestHeliusSdk(t, endpoint, "token", common.CommitmentConfirmed, 10)
	t.Cleanup(h.Close)

	updates, _, err := h.Subscribe(context.Background(), []string{"addr1"}, nil)
	require.NoError(t, err)

	assert.Equal(t, uint64(100), receiveTransaction(t, updates).Slot)
	assert.Equal(t, block.SolanaSubscriptionSlot{Slot: 100}, receiveUpdate(t, updates), "the processed status is skipped on a confirmed subscription")
	assert.Equal(t, uint64(101), receiveTransaction(t, updates).Slot)
	assert.Equal(t, block.SolanaSubscriptionSlot{Slot: 101}, receiveUpdate(t, updates))
}

func TestMapSlotStatus(t *testing.T) {
	for commitment, want := range map[common.Commitment]proto.SlotStatus{
		common.CommitmentUnconfirmed: proto.SlotStatus_SLOT_PROCESSED,
		common.CommitmentConfirmed:   proto.SlotStatus_SLOT_CONFIRMED,
		common.CommitmentFinalized:   proto.SlotStatus_SLOT_FINALIZED,
	} {
		got, err := mapSlotStatus(commitment)
		require.NoError(t, err)
		assert.Equal(t, want, got, commitment.String())
	}
	_, err := mapSlotStatus("BOGUS")
	assert.Error(t, err)
}

func TestHeliusSdk_Subscribe_NilSlotStartsFromNow(t *testing.T) {
	fake, endpoint := startFakeGeyser(t)
	h := newTestHeliusSdk(t, endpoint, "token", common.CommitmentFinalized, 10)
	t.Cleanup(h.Close)

	_, _, err := h.Subscribe(context.Background(), []string{"addr1"}, nil)
	require.NoError(t, err)

	req, _ := receiveRequest(t, fake)
	assert.Nil(t, req.FromSlot)
}

func TestHeliusSdk_Subscribe_StreamsMappedTransactions(t *testing.T) {
	sig1, sig2 := []byte{1, 1, 1}, []byte{2, 2, 2}
	nonTx := &proto.SubscribeUpdate{
		Filters:     []string{"other"},
		UpdateOneof: &proto.SubscribeUpdate_Slot{Slot: &proto.SubscribeUpdateSlot{Slot: 99}},
	}
	_, endpoint := startFakeGeyser(t, transactionUpdate(100, sig1), nonTx, transactionUpdate(101, sig2))
	h := newTestHeliusSdk(t, endpoint, "token", common.CommitmentFinalized, 10)
	t.Cleanup(h.Close)

	txs, _, err := h.Subscribe(context.Background(), []string{"addr1"}, nil)
	require.NoError(t, err)

	first := receiveTransaction(t, txs)
	assert.Equal(t, uint64(100), first.Slot)
	assert.Equal(t, base58.Encode(sig1), first.Transaction.Signature)
	assert.Equal(t, []string{base58.Encode(key(1)), base58.Encode(key(2))}, first.Transaction.Accounts)
	assert.Equal(t, []block.Instruction{
		{ProgramID: base58.Encode(key(2)), Data: []byte{7}, Accounts: []string{base58.Encode(key(1))}},
	}, first.Transaction.Instructions)
	assert.Equal(t, []string{"Program log: ok"}, first.Transaction.Logs)
	assert.Nil(t, first.Transaction.Err)

	// The slot update in between is not at the subscription commitment and must not reach the channel.
	second := receiveTransaction(t, txs)
	assert.Equal(t, uint64(101), second.Slot)
	assert.Equal(t, base58.Encode(sig2), second.Transaction.Signature)
}

func TestHeliusSdk_Subscribe_AlreadySubscribed(t *testing.T) {
	_, endpoint := startFakeGeyser(t)
	h := newTestHeliusSdk(t, endpoint, "token", common.CommitmentFinalized, 10)
	t.Cleanup(h.Close)

	_, _, err := h.Subscribe(context.Background(), []string{"addr1"}, nil)
	require.NoError(t, err)

	txs, errs, err := h.Subscribe(context.Background(), []string{"addr2"}, nil)
	assert.Error(t, err)
	assert.Nil(t, txs)
	assert.Nil(t, errs)
}

func TestHeliusSdk_Subscribe_RejectsEmptyAddresses(t *testing.T) {
	for name, addresses := range map[string][]string{"nil": nil, "empty": {}} {
		t.Run(name, func(t *testing.T) {
			fake, endpoint := startFakeGeyser(t)
			h := newTestHeliusSdk(t, endpoint, "token", common.CommitmentFinalized, 10)
			t.Cleanup(h.Close)

			txs, errs, err := h.Subscribe(context.Background(), addresses, nil)
			assert.Error(t, err)
			assert.Nil(t, txs)
			assert.Nil(t, errs)

			// The rejected call must not leave a subscription behind.
			assert.Error(t, h.Stop())
			_, _, err = h.Subscribe(context.Background(), []string{"addr1"}, nil)
			require.NoError(t, err)
			receiveRequest(t, fake)
		})
	}
}

func TestHeliusSdk_Subscribe_StreamDropReportsErrorWithoutReconnecting(t *testing.T) {
	fake, endpoint := startFakeGeyser(t)
	h := newTestHeliusSdk(t, endpoint, "token", common.CommitmentFinalized, 10)
	t.Cleanup(h.Close)

	_, errs, err := h.Subscribe(context.Background(), []string{"addr1"}, nil)
	require.NoError(t, err)
	receiveRequest(t, fake)

	fake.drop <- struct{}{}

	// With SDK reconnection enabled, the error would only be reported after all
	// its attempts (5s apart), so receiving it right away proves it is disabled.
	select {
	case err := <-errs:
		assert.Error(t, err)
	case <-time.After(waitTimeout):
		t.Fatal("the stream drop was never reported")
	}
}

func receiveUpdatedRequest(t *testing.T, fake *fakeGeyser) *proto.SubscribeRequest {
	t.Helper()
	select {
	case req := <-fake.updated:
		return req
	case <-time.After(waitTimeout):
		t.Fatal("fake geyser never received a subscription update")
		return nil
	}
}

func TestHeliusSdk_UpdateTransactionsAddresses_UpdatesActiveSubscription(t *testing.T) {
	fake, endpoint := startFakeGeyser(t)
	h := newTestHeliusSdk(t, endpoint, "token", common.CommitmentConfirmed, 10)
	t.Cleanup(h.Close)

	slot := uint64(500)
	_, _, err := h.Subscribe(context.Background(), []string{"addr1"}, &slot)
	require.NoError(t, err)
	receiveRequest(t, fake)

	require.NoError(t, h.UpdateTransactionsAddresses(context.Background(), []string{"addr2", "addr3"}))

	req := receiveUpdatedRequest(t, fake)
	require.Contains(t, req.Transactions, "node-a-subscription")
	filter := req.Transactions["node-a-subscription"]
	assert.Equal(t, []string{"addr2", "addr3"}, filter.AccountInclude)
	require.NotNil(t, filter.Vote)
	assert.False(t, *filter.Vote)
	assert.Nil(t, filter.Failed)
	require.NotNil(t, req.Commitment)
	assert.Equal(t, proto.CommitmentLevel_CONFIRMED, *req.Commitment)
	assert.Nil(t, req.FromSlot, "an update applies from now on, without replay")
	assert.Contains(t, req.Slots, "node-a-slots", "a Write replaces the slots filters, so the update must carry ours")

	select {
	case <-fake.requests:
		t.Fatal("an update must reuse the stream, not open a new subscription")
	default:
	}
}

func TestHeliusSdk_UpdateTransactionsAddresses_WithoutSubscription(t *testing.T) {
	h := newTestHeliusSdk(t, "http://127.0.0.1:1", "token", common.CommitmentFinalized, 10)

	assert.ErrorIs(t, h.UpdateTransactionsAddresses(context.Background(), []string{"addr1"}), interactor.ErrNoActiveSubscription)
}

func TestHeliusSdk_UpdateTransactionsAddresses_AfterStop(t *testing.T) {
	fake, endpoint := startFakeGeyser(t)
	h := newTestHeliusSdk(t, endpoint, "token", common.CommitmentFinalized, 10)
	t.Cleanup(h.Close)

	_, _, err := h.Subscribe(context.Background(), []string{"addr1"}, nil)
	require.NoError(t, err)
	receiveRequest(t, fake)
	require.NoError(t, h.Stop())

	assert.ErrorIs(t, h.UpdateTransactionsAddresses(context.Background(), []string{"addr2"}), interactor.ErrNoActiveSubscription)
}

func TestHeliusSdk_UpdateTransactionsAddresses_RejectsEmptyAddresses(t *testing.T) {
	for name, addresses := range map[string][]string{"nil": nil, "empty": {}} {
		t.Run(name, func(t *testing.T) {
			fake, endpoint := startFakeGeyser(t)
			h := newTestHeliusSdk(t, endpoint, "token", common.CommitmentFinalized, 10)
			t.Cleanup(h.Close)

			_, _, err := h.Subscribe(context.Background(), []string{"addr1"}, nil)
			require.NoError(t, err)
			receiveRequest(t, fake)

			assert.Error(t, h.UpdateTransactionsAddresses(context.Background(), addresses))

			// The subscription is untouched: nothing was sent, and it can still be updated.
			require.NoError(t, h.UpdateTransactionsAddresses(context.Background(), []string{"addr2"}))
			req := receiveUpdatedRequest(t, fake)
			assert.Equal(t, []string{"addr2"}, req.Transactions["node-a-subscription"].AccountInclude)
		})
	}
}

func TestHeliusSdk_GetFirstAvailableSlot(t *testing.T) {
	first := uint64(4242)
	_, endpoint := serveFakeGeyser(t, &fakeGeyser{firstAvailable: &first})
	h := newTestHeliusSdk(t, endpoint, "token", common.CommitmentFinalized, 10)
	t.Cleanup(h.Close)

	got, err := h.GetFirstAvailableSlot(context.Background())
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, first, *got)
}

func TestHeliusSdk_GetFirstAvailableSlot_NoReplayData(t *testing.T) {
	_, endpoint := serveFakeGeyser(t, &fakeGeyser{})
	h := newTestHeliusSdk(t, endpoint, "token", common.CommitmentFinalized, 10)
	t.Cleanup(h.Close)

	got, err := h.GetFirstAvailableSlot(context.Background())
	require.NoError(t, err)
	assert.Nil(t, got)
}

func TestHeliusSdk_GetFirstAvailableSlot_ServerError(t *testing.T) {
	_, endpoint := serveFakeGeyser(t, &fakeGeyser{replayInfoErr: status.Error(codes.Unavailable, "replay disabled")})
	h := newTestHeliusSdk(t, endpoint, "token", common.CommitmentFinalized, 10)
	t.Cleanup(h.Close)

	got, err := h.GetFirstAvailableSlot(context.Background())
	assert.ErrorContains(t, err, "replay disabled")
	assert.Nil(t, got)
}

func TestHeliusSdk_GetFirstAvailableSlot_WorksWithoutSubscription(t *testing.T) {
	// Replay info goes over its own unary connection, so it is usable before
	// Subscribe (e.g. to pick the slot to subscribe from).
	first := uint64(10)
	fake, endpoint := serveFakeGeyser(t, &fakeGeyser{firstAvailable: &first})
	h := newTestHeliusSdk(t, endpoint, "token", common.CommitmentFinalized, 10)
	t.Cleanup(h.Close)

	got, err := h.GetFirstAvailableSlot(context.Background())
	require.NoError(t, err)
	require.NotNil(t, got)

	_, _, err = h.Subscribe(context.Background(), []string{"addr1"}, got)
	require.NoError(t, err)
	req, _ := receiveRequest(t, fake)
	require.NotNil(t, req.FromSlot)
	assert.Equal(t, first, *req.FromSlot)
}

func TestHeliusSdk_Stop_WithoutSubscription(t *testing.T) {
	h := newTestHeliusSdk(t, "http://127.0.0.1:1", "token", common.CommitmentFinalized, 10)

	assert.Error(t, h.Stop())
}

func TestHeliusSdk_Stop_AllowsResubscribing(t *testing.T) {
	fake, endpoint := startFakeGeyser(t)
	h := newTestHeliusSdk(t, endpoint, "token", common.CommitmentFinalized, 10)
	t.Cleanup(h.Close)

	_, _, err := h.Subscribe(context.Background(), []string{"addr1"}, nil)
	require.NoError(t, err)
	receiveRequest(t, fake)

	require.NoError(t, h.Stop())
	assert.Error(t, h.Stop(), "a second Stop has no subscription to stop")

	// Resubscribing happens from a retry mechanism after a delay. The delay is
	// needed: the SDK's Unsubscribe cancels its stream goroutine without waiting
	// for it, and that goroutine still touches the shared client while it exits.
	time.Sleep(resubscribeDelay)

	_, _, err = h.Subscribe(context.Background(), []string{"addr2"}, nil)
	require.NoError(t, err)
	req, _ := receiveRequest(t, fake)
	assert.Equal(t, []string{"addr2"}, req.Transactions["node-a-subscription"].AccountInclude)
}

func TestHeliusSdk_Close_WithoutSubscription(t *testing.T) {
	h := newTestHeliusSdk(t, "http://127.0.0.1:1", "token", common.CommitmentFinalized, 10)

	assert.NotPanics(t, h.Close)
}

func TestHeliusSdk_Type(t *testing.T) {
	h := newTestHeliusSdk(t, "http://127.0.0.1:1", "token", common.CommitmentFinalized, 10)

	assert.Equal(t, interactor.TypeTransaction, h.Type())
}

func TestMapCommitment(t *testing.T) {
	tests := []struct {
		commitment common.Commitment
		want       laserstream.CommitmentLevel
		error      bool
	}{
		{common.CommitmentUnconfirmed, laserstream.CommitmentLevel_PROCESSED, false},
		{common.CommitmentConfirmed, laserstream.CommitmentLevel_CONFIRMED, false},
		{common.CommitmentFinalized, laserstream.CommitmentLevel_FINALIZED, false},
		{common.Commitment("UNKNOWN"), laserstream.CommitmentLevel_FINALIZED, true},
	}
	for _, tt := range tests {
		t.Run(string(tt.commitment), func(t *testing.T) {
			got, err := mapCommitment(tt.commitment)
			if tt.error {
				assert.Error(t, err)
			} else {
				require.NotNil(t, got)
				assert.Equal(t, tt.want, *got)
			}
		})
	}
}

func TestHeliusSdk_OnUpdate_SendsMappedTransactionWithSlot(t *testing.T) {
	h := newTestHeliusSdk(t, "http://127.0.0.1:1", "token", common.CommitmentFinalized, 1)
	sig := []byte{4, 5, 6}

	h.onUpdate(context.Background())(transactionUpdate(77, sig))

	got := receiveTransaction(t, h.updates)
	assert.Equal(t, uint64(77), got.Slot)
	assert.Equal(t, base58.Encode(sig), got.Transaction.Signature)
}

func TestHeliusSdk_OnUpdate_SendsSlotAtCommitment(t *testing.T) {
	h := newTestHeliusSdk(t, "http://127.0.0.1:1", "token", common.CommitmentFinalized, 1)

	h.onUpdate(context.Background())(slotUpdate(88, proto.SlotStatus_SLOT_FINALIZED))

	assert.Equal(t, block.SolanaSubscriptionSlot{Slot: 88}, receiveUpdate(t, h.updates))
}

func TestHeliusSdk_OnUpdate_Ignores(t *testing.T) {
	unmappable := transactionUpdate(1, []byte{1})
	unmappable.GetTransaction().GetTransaction().Meta.Err = &proto.TransactionError{Err: []byte{0xff}}

	tests := []struct {
		name   string
		update *proto.SubscribeUpdate
	}{
		{"transaction update without transaction", &proto.SubscribeUpdate{
			UpdateOneof: &proto.SubscribeUpdate_Transaction{Transaction: &proto.SubscribeUpdateTransaction{Slot: 1}},
		}},
		{"transaction that fails to map", unmappable},
		{"slot update at another commitment", slotUpdate(1, proto.SlotStatus_SLOT_CONFIRMED)},
		{"other update", &proto.SubscribeUpdate{
			UpdateOneof: &proto.SubscribeUpdate_Ping{Ping: &proto.SubscribeUpdatePing{}},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newTestHeliusSdk(t, "http://127.0.0.1:1", "token", common.CommitmentFinalized, 1)

			h.onUpdate(context.Background())(tt.update)

			assert.Empty(t, h.updates)
		})
	}
}

func TestHeliusSdk_OnUpdate_FullBufferUnblocksOnCancel(t *testing.T) {
	h := newTestHeliusSdk(t, "http://127.0.0.1:1", "token", common.CommitmentFinalized, 1)
	ctx, cancel := context.WithCancel(context.Background())
	onUpdate := h.onUpdate(ctx)
	onUpdate(transactionUpdate(1, []byte{1})) // fills the buffer

	done := make(chan struct{})
	go func() {
		onUpdate(transactionUpdate(2, []byte{2}))
		close(done)
	}()

	select {
	case <-done:
		t.Fatal("onUpdate returned while the buffer was full and the context alive")
	case <-time.After(50 * time.Millisecond):
	}

	cancel()
	select {
	case <-done:
	case <-time.After(waitTimeout):
		t.Fatal("onUpdate did not return after the context was cancelled")
	}
	assert.Len(t, h.updates, 1)
}

func TestHeliusSdk_OnError_ForwardsWithoutBlocking(t *testing.T) {
	h := newTestHeliusSdk(t, "http://127.0.0.1:1", "token", common.CommitmentFinalized, 1)
	onError := h.onError(context.Background())
	first, second := errors.New("first"), errors.New("second")

	onError(nil)
	assert.Empty(t, h.errChan, "nil errors are ignored")

	onError(first)
	onError(second) // buffer of 1 is full: dropped instead of blocking the SDK

	require.Len(t, h.errChan, 1)
	assert.Equal(t, first, <-h.errChan)
}

func addresses(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("addr%02d", i)
	}
	return out
}

func newSplittingHeliusSdk(t *testing.T, endpoint string, maxAccountsPerFilter int) *HeliusSdk {
	t.Helper()
	h, err := NewHeliusSdk(newGrpcNodeWithMaxAccounts(t, endpoint, "token", common.CommitmentConfirmed, 10, maxAccountsPerFilter))
	require.NoError(t, err)
	t.Cleanup(h.Close)
	return h
}

func TestHeliusSdk_Subscribe_WithoutMaxAccountsPerFilter_SendsOneFilter(t *testing.T) {
	fake, endpoint := startFakeGeyser(t)
	h := newSplittingHeliusSdk(t, endpoint, 0)

	_, _, err := h.Subscribe(context.Background(), addresses(25), nil)
	require.NoError(t, err)

	req, _ := receiveRequest(t, fake)
	require.Len(t, req.Transactions, 1)
	assert.Equal(t, addresses(25), req.Transactions["node-a-subscription"].AccountInclude)
}

func TestHeliusSdk_Subscribe_SplitsAddressesOverFilters(t *testing.T) {
	fake, endpoint := startFakeGeyser(t)
	h := newSplittingHeliusSdk(t, endpoint, 10)

	_, _, err := h.Subscribe(context.Background(), addresses(25), nil)
	require.NoError(t, err)

	req, _ := receiveRequest(t, fake)
	require.Len(t, req.Transactions, 3)
	all := addresses(25)
	assert.Equal(t, all[0:10], req.Transactions["node-a-subscription-0"].AccountInclude)
	assert.Equal(t, all[10:20], req.Transactions["node-a-subscription-1"].AccountInclude)
	assert.Equal(t, all[20:25], req.Transactions["node-a-subscription-2"].AccountInclude)
	for name, filter := range req.Transactions {
		require.NotNil(t, filter.Vote, name)
		assert.False(t, *filter.Vote, name)
		assert.Nil(t, filter.Failed, name)
	}
}

func TestHeliusSdk_Subscribe_AtTheLimit_SendsOneFilter(t *testing.T) {
	fake, endpoint := startFakeGeyser(t)
	h := newSplittingHeliusSdk(t, endpoint, 10)

	_, _, err := h.Subscribe(context.Background(), addresses(10), nil)
	require.NoError(t, err)

	req, _ := receiveRequest(t, fake)
	require.Len(t, req.Transactions, 1)
	assert.Equal(t, addresses(10), req.Transactions["node-a-subscription"].AccountInclude)
}

func TestHeliusSdk_UpdateTransactionsAddresses_SplitsAndShrinks(t *testing.T) {
	fake, endpoint := startFakeGeyser(t)
	h := newSplittingHeliusSdk(t, endpoint, 10)
	_, _, err := h.Subscribe(context.Background(), addresses(5), nil)
	require.NoError(t, err)
	receiveRequest(t, fake)

	require.NoError(t, h.UpdateTransactionsAddresses(context.Background(), addresses(25)))
	grown := receiveUpdatedRequest(t, fake)
	assert.Len(t, grown.Transactions, 3)

	require.NoError(t, h.UpdateTransactionsAddresses(context.Background(), addresses(5)))
	shrunk := receiveUpdatedRequest(t, fake)
	require.Len(t, shrunk.Transactions, 1, "the whole request is replaced, so no stale filter is left")
	assert.Equal(t, addresses(5), shrunk.Transactions["node-a-subscription"].AccountInclude)
}

func TestIsInvalidArgument(t *testing.T) {
	flattened := errors.New("Connection failed after 0 attempts: stream error: rpc error: code = InvalidArgument desc = Max amount of Pubkeys reached, only 10 allowed")

	assert.True(t, isInvalidArgument(flattened))
	assert.False(t, isInvalidArgument(errors.New("Connection failed after 0 attempts: stream unavailable: rpc error: code = Unavailable desc = gone")))
	assert.False(t, isInvalidArgument(nil))
}

func TestHeliusSdk_Subscribe_FilterOverProviderLimit_ReportsInvalidArgument(t *testing.T) {
	fake, endpoint := serveFakeGeyser(t, &fakeGeyser{maxAccounts: 10})
	h := newSplittingHeliusSdk(t, endpoint, 0)

	_, errs, err := h.Subscribe(context.Background(), addresses(11), nil)
	require.NoError(t, err)
	receiveRequest(t, fake)

	select {
	case streamErr := <-errs:
		assert.True(t, isInvalidArgument(streamErr), "got %v", streamErr)
	case <-time.After(waitTimeout):
		t.Fatal("the rejected subscription never reached errChan")
	}
}

func TestHeliusSdk_Subscribe_SplitFiltersPassProviderLimit(t *testing.T) {
	fake, endpoint := serveFakeGeyser(t, &fakeGeyser{maxAccounts: 10})
	h := newSplittingHeliusSdk(t, endpoint, 10)

	_, errs, err := h.Subscribe(context.Background(), addresses(25), nil)
	require.NoError(t, err)
	receiveRequest(t, fake)

	select {
	case streamErr := <-errs:
		t.Fatalf("split filters must not be rejected, got %v", streamErr)
	case <-time.After(500 * time.Millisecond):
	}
}
