//go:build test

package config

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
)

const validNodeID = "00000000-0000-0000-0000-000000000010"

// validWsPollNode returns a minimal valid NodeProperties (Solana / WS / POLL).
// Individual tests override specific fields to exercise error branches.
func validWsPollNode() NodeProperties {
	return NodeProperties{
		ID:   validNodeID,
		Name: "test-node",
		Type: node.TypeSolana.String(),
		Connection: NodeConnectionProperties{
			Type:     common.ConnectionTypeWs.String(),
			Endpoint: NodeEndpointProperties{URL: "ws://localhost:8900"},
			Retry: RetryConfigurationProperties{
				InitialDelay: time.Second,
				MaxDelay:     30 * time.Second,
				Multiplier:   2.0,
			},
		},
		Subscription: NodeSubscriptionProperties{
			Method:   node.SubscriptionMethodPoll.String(),
			Interval: time.Second,
		},
	}
}

// validHttpGrpcNode returns a minimal valid NodeProperties (Solana / HTTP /
// GRPC). GRPC is not supported over WS, so it can't build on validWsPollNode.
func validHttpGrpcNode() NodeProperties {
	n := validWsPollNode()
	n.Connection.Type = common.ConnectionTypeHttp.String()
	n.Connection.Endpoint.URL = "http://localhost:10000"
	n.Subscription = NodeSubscriptionProperties{
		Method:     node.SubscriptionMethodGrpc.String(),
		Token:      "secret-token",
		BufferSize: 100,
	}
	n.BackfillRpc = validBackfillRpc()
	return n
}

// --- error paths ---

func TestNodeProperties_Map_InvalidID(t *testing.T) {
	n := validWsPollNode()
	n.ID = "not-a-uuid"

	_, err := n.Map()

	assert.Error(t, err)
}

func TestNodeProperties_Map_UnsupportedSubscriptionMethod(t *testing.T) {
	n := validWsPollNode()
	n.Subscription.Method = "KAFKA"

	_, err := n.Map()

	assert.ErrorContains(t, err, "invalid subscription method: KAFKA")
}

func TestNodeProperties_Map_PollSubscription_ZeroInterval(t *testing.T) {
	n := validWsPollNode()
	n.Subscription.Interval = 0

	_, err := n.Map()

	assert.Error(t, err)
}

func TestNodeProperties_Map_InvalidRetryConfig(t *testing.T) {
	n := validWsPollNode()
	n.Connection.Retry.InitialDelay = 0 // must be > 0

	_, err := n.Map()

	assert.Error(t, err)
}

// A subscriber always retries with common.InfiniteRetries, so the node and
// backfill connections carry that value.
func TestNodeProperties_Map_RetryMaxRetries_IsInfinite(t *testing.T) {
	n := validHttpGrpcNode()
	n.BackfillRpc = validBackfillRpc()

	result, err := n.Map()

	require.NoError(t, err)
	assert.Equal(t, common.InfiniteRetries, result.Connection.RetryConfiguration().MaxRetries)
	assert.Equal(t, common.InfiniteRetries, result.BackfillRpc.Connection.RetryConfiguration().MaxRetries)
}

func TestNodeProperties_Map_EmptyConnectionEndpoint(t *testing.T) {
	n := validWsPollNode()
	n.Connection.Endpoint.URL = ""

	_, err := n.Map()

	assert.Error(t, err)
}

func TestNodeProperties_Map_UnsupportedConnectionType(t *testing.T) {
	n := validWsPollNode()
	n.Connection.Type = "TCP"

	_, err := n.Map()

	assert.ErrorContains(t, err, "invalid connection type: TCP")
}

func TestNodeProperties_Map_UnsupportedNodeType(t *testing.T) {
	n := validWsPollNode()
	n.Type = "HEDERA"

	_, err := n.Map()

	assert.ErrorContains(t, err, "unsupported node type: HEDERA")
}

func TestNodeProperties_Map_PubSubOverHTTP_Rejected(t *testing.T) {
	n := validWsPollNode()
	n.Connection.Type = common.ConnectionTypeHttp.String()
	n.Connection.Endpoint.URL = "http://localhost:8899"
	n.Subscription.Method = node.SubscriptionMethodPubSub.String()

	_, err := n.Map()

	assert.Error(t, err)
}

func TestNodeProperties_Map_InvalidCommitment(t *testing.T) {
	n := validWsPollNode()
	n.Commitment = "BOGUS"

	_, err := n.Map()

	assert.Error(t, err)
}

func TestNodeProperties_Map_GrpcSubscription_NonPositiveBufferSize(t *testing.T) {
	for _, bufferSize := range []int{0, -1} {
		n := validHttpGrpcNode()
		n.Subscription.BufferSize = bufferSize

		_, err := n.Map()

		assert.ErrorIs(t, err, domainerrors.ErrValidation, "bufferSize %d", bufferSize)
	}
}

func TestNodeProperties_Map_GrpcSubscription_EmptyToken(t *testing.T) {
	n := validHttpGrpcNode()
	n.Subscription.Token = ""

	_, err := n.Map()

	assert.ErrorIs(t, err, domainerrors.ErrValidation)
}

func TestNodeProperties_Map_GrpcOverWs_Rejected(t *testing.T) {
	n := validHttpGrpcNode()
	n.Connection.Type = common.ConnectionTypeWs.String()
	n.Connection.Endpoint.URL = "ws://localhost:8900"

	_, err := n.Map()

	assert.ErrorIs(t, err, domainerrors.ErrValidation)
}

// --- happy paths ---

func TestNodeProperties_Map_WsConnection_PollSubscription_Success(t *testing.T) {
	n := validWsPollNode()

	result, err := n.Map()

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Equal(t, node.TypeSolana, result.Type)
	assert.Equal(t, node.Name("test-node"), result.Name)
	assert.Equal(t, common.ConnectionTypeWs, result.Connection.ConnectionType())
	assert.Equal(t, node.SubscriptionMethodPoll, result.Subscription.MethodConfiguration.Method())
}

func TestNodeProperties_Map_InitialCursor(t *testing.T) {
	n := validWsPollNode()
	n.Subscription.InitialCursor = 1234

	result, err := n.Map()

	require.NoError(t, err)
	assert.Equal(t, uint64(1234), result.Subscription.InitialCursor)
}

func TestNodeProperties_Map_EvmNode_Success(t *testing.T) {
	n := validWsPollNode()
	n.Type = node.TypeEvm.String()

	result, err := n.Map()

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Equal(t, node.TypeEvm, result.Type)
	assert.Equal(t, node.Name("test-node"), result.Name)
	assert.Equal(t, common.ConnectionTypeWs, result.Connection.ConnectionType())
	assert.Equal(t, node.SubscriptionMethodPoll, result.Subscription.MethodConfiguration.Method())
	assert.Equal(t, common.CommitmentConfirmed, result.Commitment)
	assert.Nil(t, result.BackfillRpc)
}

// The UNCONFIRMED restriction on POLL nodes comes from Solana's getBlock, so
// it doesn't apply to EVM nodes.
func TestNodeProperties_Map_UnconfirmedEvmPollNode_Success(t *testing.T) {
	n := validWsPollNode()
	n.Type = node.TypeEvm.String()
	n.Commitment = "UNCONFIRMED"

	result, err := n.Map()

	require.NoError(t, err)
	assert.Equal(t, common.CommitmentUnconfirmed, result.Commitment)
}

func TestNodeProperties_Map_EvmNode_GrpcSubscription_Rejected(t *testing.T) {
	n := validHttpGrpcNode()
	n.Type = node.TypeEvm.String()
	n.BackfillRpc = nil

	_, err := n.Map()

	assert.ErrorIs(t, err, domainerrors.ErrValidation)
	assert.ErrorContains(t, err, "GRPC subscription method is not supported for EVM nodes")
}

func TestNodeProperties_Map_EvmNode_WithBackfillRpc_Rejected(t *testing.T) {
	n := validWsPollNode()
	n.Type = node.TypeEvm.String()
	n.BackfillRpc = validBackfillRpc()

	_, err := n.Map()

	assert.EqualError(t, err, "backfillRpc: not supported for EVM nodes")
}

func TestNodeProperties_Map_WsConnection_PubSubSubscription_Success(t *testing.T) {
	n := validWsPollNode()
	n.Subscription.Method = node.SubscriptionMethodPubSub.String()

	result, err := n.Map()

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Equal(t, node.SubscriptionMethodPubSub, result.Subscription.MethodConfiguration.Method())
}

func TestNodeProperties_Map_HttpConnection_PollSubscription_Success(t *testing.T) {
	n := validWsPollNode()
	n.Connection.Type = common.ConnectionTypeHttp.String()
	n.Connection.Endpoint.URL = "http://localhost:8899"

	result, err := n.Map()

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Equal(t, common.ConnectionTypeHttp, result.Connection.ConnectionType())
	assert.Equal(t, node.SubscriptionMethodPoll, result.Subscription.MethodConfiguration.Method())
}

func TestNodeProperties_Map_CommitmentAbsent_DefaultsToConfirmed(t *testing.T) {
	n := validWsPollNode()

	result, err := n.Map()

	require.NoError(t, err)
	assert.Equal(t, common.CommitmentConfirmed, result.Commitment)
}

func TestNodeProperties_Map_CommitmentPresent(t *testing.T) {
	n := validWsPollNode()
	n.Commitment = "FINALIZED"

	result, err := n.Map()

	require.NoError(t, err)
	assert.Equal(t, common.CommitmentFinalized, result.Commitment)
}

// UNCONFIRMED isn't supported on POLL nodes, so the normalization of a
// lowercase, padded value is checked on a GRPC node.
func TestNodeProperties_Map_CommitmentNormalized(t *testing.T) {
	n := validHttpGrpcNode()
	n.Commitment = " unconfirmed "
	n.BackfillRpc = nil

	result, err := n.Map()

	require.NoError(t, err)
	assert.Equal(t, common.CommitmentUnconfirmed, result.Commitment)
}

func TestNodeProperties_Map_UnconfirmedPollNode_ReturnsValidationError(t *testing.T) {
	n := validWsPollNode()
	n.Commitment = "UNCONFIRMED"

	_, err := n.Map()

	assert.ErrorIs(t, err, domainerrors.ErrValidation)
}

func TestNodeProperties_Map_HttpConnection_GrpcSubscription_Success(t *testing.T) {
	n := validHttpGrpcNode()

	result, err := n.Map()

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Equal(t, common.ConnectionTypeHttp, result.Connection.ConnectionType())
	grpc, ok := result.Subscription.MethodConfiguration.(node.GrpcTransactionSubscriptionMethodConfiguration)
	require.True(t, ok, "got %T", result.Subscription.MethodConfiguration)
	assert.Equal(t, "secret-token", grpc.Token)
	assert.Equal(t, 100, grpc.BufferSize)
	assert.Equal(t, 0, grpc.MaxAccountsPerFilter, "an absent maxAccountsPerFilter keeps a single filter")
	assert.Equal(t, node.DefaultGrpcCheckpointInterval, grpc.CheckpointInterval, "an absent checkpointInterval uses the default")
}

func TestNodeProperties_Map_GrpcSubscription_CheckpointInterval(t *testing.T) {
	n := validHttpGrpcNode()
	n.Subscription.CheckpointInterval = 30 * time.Second

	result, err := n.Map()

	require.NoError(t, err)
	grpc, ok := result.Subscription.MethodConfiguration.(node.GrpcTransactionSubscriptionMethodConfiguration)
	require.True(t, ok, "got %T", result.Subscription.MethodConfiguration)
	assert.Equal(t, 30*time.Second, grpc.CheckpointInterval)
}

func TestNodeProperties_Map_GrpcSubscription_NegativeCheckpointInterval_Rejected(t *testing.T) {
	n := validHttpGrpcNode()
	n.Subscription.CheckpointInterval = -time.Second

	_, err := n.Map()

	assert.ErrorIs(t, err, domainerrors.ErrValidation)
}

func TestNodeProperties_Map_GrpcSubscription_MaxAccountsPerFilter(t *testing.T) {
	n := validHttpGrpcNode()
	n.Subscription.MaxAccountsPerFilter = 10

	result, err := n.Map()

	require.NoError(t, err)
	grpc, ok := result.Subscription.MethodConfiguration.(node.GrpcTransactionSubscriptionMethodConfiguration)
	require.True(t, ok, "got %T", result.Subscription.MethodConfiguration)
	assert.Equal(t, 10, grpc.MaxAccountsPerFilter)
}

func TestNodeProperties_Map_GrpcSubscription_NegativeMaxAccountsPerFilter_Rejected(t *testing.T) {
	n := validHttpGrpcNode()
	n.Subscription.MaxAccountsPerFilter = -1

	_, err := n.Map()

	assert.ErrorIs(t, err, domainerrors.ErrValidation)
}

// --- backfillRpc ---

// validBackfillRpc returns a minimal valid backfillRpc (HTTP / POLL).
func validBackfillRpc() *NodeBackfillRpcProperties {
	return &NodeBackfillRpcProperties{
		Connection: NodeConnectionProperties{
			Type:     common.ConnectionTypeHttp.String(),
			Endpoint: NodeEndpointProperties{URL: "http://localhost:8899"},
			Retry: RetryConfigurationProperties{
				InitialDelay: time.Second,
				MaxDelay:     30 * time.Second,
				Multiplier:   2.0,
			},
		},
		Subscription: NodeSubscriptionProperties{
			Method:   node.SubscriptionMethodPoll.String(),
			Interval: 2 * time.Second,
		},
	}
}

func TestNodeProperties_Map_GrpcSubscription_WithBackfillRpc_Success(t *testing.T) {
	n := validHttpGrpcNode()
	n.Commitment = "FINALIZED"
	n.BackfillRpc = validBackfillRpc()

	result, err := n.Map()

	require.NoError(t, err)
	require.NotNil(t, result.BackfillRpc)
	assert.Equal(t, common.ConnectionTypeHttp, result.BackfillRpc.Connection.ConnectionType())
	assert.Equal(t, "http://localhost:8899", result.BackfillRpc.Connection.ConnectionEndpoint().URL())
	poll, ok := result.BackfillRpc.Subscription.MethodConfiguration.(node.PollBlockSubscriptionMethodConfiguration)
	require.True(t, ok, "got %T", result.BackfillRpc.Subscription.MethodConfiguration)
	assert.Equal(t, 2*time.Second, poll.Interval)
	assert.Equal(t, node.MaxPollSlotRange, poll.MaxSlotRange, "an omitted maxSlotRange defaults to the node limit")
	assert.Equal(t, common.CommitmentFinalized, result.Commitment, "the node keeps its own commitment")
}

func TestNodeProperties_Map_BackfillRpcAbsent_Rejected(t *testing.T) {
	for _, commitment := range []string{"", "CONFIRMED", "FINALIZED"} {
		n := validHttpGrpcNode()
		n.Commitment = commitment
		n.BackfillRpc = nil

		_, err := n.Map()

		assert.ErrorIs(t, err, domainerrors.ErrValidation, "commitment %q", commitment)
		assert.ErrorContains(t, err, "BackfillRpc", "commitment %q", commitment)
	}
}

func TestNodeProperties_Map_BackfillRpcAbsent_OnUnconfirmedGrpcNode_IsNil(t *testing.T) {
	n := validHttpGrpcNode()
	n.Commitment = "UNCONFIRMED"
	n.BackfillRpc = nil

	result, err := n.Map()

	require.NoError(t, err)
	assert.Nil(t, result.BackfillRpc)
}

func TestNodeProperties_Map_BackfillRpc_OnUnconfirmedGrpcNode_Rejected(t *testing.T) {
	n := validHttpGrpcNode()
	n.Commitment = "UNCONFIRMED"

	_, err := n.Map()

	assert.ErrorIs(t, err, domainerrors.ErrValidation)
	assert.ErrorContains(t, err, "UNCONFIRMED")
}

func TestNodeProperties_Map_BackfillRpc_OnPollNode_Rejected(t *testing.T) {
	n := validWsPollNode()
	n.BackfillRpc = validBackfillRpc()

	_, err := n.Map()

	assert.ErrorIs(t, err, domainerrors.ErrValidation)
}

func TestNodeProperties_Map_BackfillRpc_WsConnection_Rejected(t *testing.T) {
	n := validHttpGrpcNode()
	n.BackfillRpc = validBackfillRpc()
	n.BackfillRpc.Connection.Type = common.ConnectionTypeWs.String()
	n.BackfillRpc.Connection.Endpoint.URL = "ws://localhost:8900"

	_, err := n.Map()

	assert.ErrorIs(t, err, domainerrors.ErrValidation)
}

func TestNodeProperties_Map_BackfillRpc_NonPollMethod_Rejected(t *testing.T) {
	n := validHttpGrpcNode()
	n.BackfillRpc = validBackfillRpc()
	n.BackfillRpc.Subscription = NodeSubscriptionProperties{Method: node.SubscriptionMethodPubSub.String()}

	_, err := n.Map()

	assert.ErrorIs(t, err, domainerrors.ErrValidation)
	assert.ErrorContains(t, err, "backfillRpc:")
}

func TestNodeProperties_Map_BackfillRpc_PollWithoutInterval_Rejected(t *testing.T) {
	n := validHttpGrpcNode()
	n.BackfillRpc = validBackfillRpc()
	n.BackfillRpc.Subscription.Interval = 0

	_, err := n.Map()

	assert.ErrorIs(t, err, domainerrors.ErrValidation)
	assert.ErrorContains(t, err, "backfillRpc:")
}

func TestNodeProperties_Map_PollSubscription_MaxSlotRange(t *testing.T) {
	n := validWsPollNode()
	n.Subscription.MaxSlotRange = 1000

	result, err := n.Map()

	require.NoError(t, err)
	poll, ok := result.Subscription.MethodConfiguration.(node.PollBlockSubscriptionMethodConfiguration)
	require.True(t, ok, "got %T", result.Subscription.MethodConfiguration)
	assert.Equal(t, uint64(1000), poll.MaxSlotRange)
}

func TestNodeProperties_Map_PollSubscription_MaxSlotRangeAboveLimit_Rejected(t *testing.T) {
	n := validWsPollNode()
	n.Subscription.MaxSlotRange = node.MaxPollSlotRange + 1

	_, err := n.Map()

	assert.ErrorIs(t, err, domainerrors.ErrValidation)
}

func TestNodeProperties_Map_BackfillRpc_MaxSlotRange(t *testing.T) {
	n := validHttpGrpcNode()
	n.BackfillRpc = validBackfillRpc()
	n.BackfillRpc.Subscription.MaxSlotRange = 2000

	result, err := n.Map()

	require.NoError(t, err)
	poll, ok := result.BackfillRpc.Subscription.MethodConfiguration.(node.PollBlockSubscriptionMethodConfiguration)
	require.True(t, ok, "got %T", result.BackfillRpc.Subscription.MethodConfiguration)
	assert.Equal(t, uint64(2000), poll.MaxSlotRange)
}

func TestNodeProperties_Map_BackfillRpc_InvalidConnectionType(t *testing.T) {
	n := validHttpGrpcNode()
	n.BackfillRpc = validBackfillRpc()
	n.BackfillRpc.Connection.Type = "TCP"

	_, err := n.Map()

	assert.ErrorContains(t, err, "backfillRpc: invalid connection type: TCP")
}

func TestNodeProperties_Map_BackfillRpc_InvalidRetryConfig(t *testing.T) {
	n := validHttpGrpcNode()
	n.BackfillRpc = validBackfillRpc()
	n.BackfillRpc.Connection.Retry.InitialDelay = 0 // must be > 0

	_, err := n.Map()

	assert.ErrorIs(t, err, domainerrors.ErrValidation)
	assert.ErrorContains(t, err, "backfillRpc:")
}

// --- asynchronous processing: eventStore and janitor ---

// validAsyncWsPollNode returns validWsPollNode with asynchronous processing
// and the eventStore and janitor it requires.
func validAsyncWsPollNode() NodeProperties {
	n := validWsPollNode()
	n.Subscription.AsyncProcessing = true
	n.EventStore = &EventStoreProperties{Interval: 2 * time.Second, BatchSize: 50}
	n.Janitor = &JanitorProperties{Threshold: 5 * time.Minute, Interval: time.Minute}
	return n
}

func TestNodeProperties_Map_AsyncProcessing_WithEventStoreAndJanitor_Success(t *testing.T) {
	n := validAsyncWsPollNode()

	result, err := n.Map()

	require.NoError(t, err)
	assert.True(t, result.Subscription.AsyncProcessing)
	require.NotNil(t, result.EventStore)
	assert.Equal(t, 2*time.Second, result.EventStore.Interval)
	assert.Equal(t, 50, result.EventStore.BatchSize)
	require.NotNil(t, result.Janitor)
	assert.Equal(t, 5*time.Minute, result.Janitor.Threshold)
	assert.Equal(t, time.Minute, result.Janitor.Interval)
}

func TestNodeProperties_Map_AsyncProcessingAbsent_IsSyncWithoutEventStoreNorJanitor(t *testing.T) {
	n := validWsPollNode()

	result, err := n.Map()

	require.NoError(t, err)
	assert.False(t, result.Subscription.AsyncProcessing)
	assert.Nil(t, result.EventStore)
	assert.Nil(t, result.Janitor)
}

func TestNodeProperties_Map_AsyncProcessing_WithoutEventStore_Rejected(t *testing.T) {
	n := validAsyncWsPollNode()
	n.EventStore = nil

	_, err := n.Map()

	assert.ErrorIs(t, err, domainerrors.ErrValidation)
	assert.ErrorContains(t, err, "Field EventStore of Node is invalid")
}

func TestNodeProperties_Map_AsyncProcessing_WithoutJanitor_Rejected(t *testing.T) {
	n := validAsyncWsPollNode()
	n.Janitor = nil

	_, err := n.Map()

	assert.ErrorIs(t, err, domainerrors.ErrValidation)
	assert.ErrorContains(t, err, "Field Janitor of Node is invalid")
}

func TestNodeProperties_Map_EventStore_Invalid_Rejected(t *testing.T) {
	for name, tc := range map[string]struct {
		props EventStoreProperties
		field string
	}{
		"ZeroInterval":  {EventStoreProperties{Interval: 0, BatchSize: 50}, "Interval"},
		"ZeroBatchSize": {EventStoreProperties{Interval: time.Second, BatchSize: 0}, "BatchSize"},
	} {
		t.Run(name, func(t *testing.T) {
			n := validAsyncWsPollNode()
			n.EventStore = &tc.props

			_, err := n.Map()

			assert.ErrorIs(t, err, domainerrors.ErrValidation)
			assert.ErrorContains(t, err, "eventStore: Field "+tc.field+" of EventStore is invalid")
		})
	}
}

func TestNodeProperties_Map_Janitor_Invalid_Rejected(t *testing.T) {
	for name, tc := range map[string]struct {
		props JanitorProperties
		field string
	}{
		"ZeroThreshold": {JanitorProperties{Threshold: 0, Interval: time.Minute}, "Threshold"},
		"ZeroInterval":  {JanitorProperties{Threshold: time.Minute, Interval: 0}, "Interval"},
	} {
		t.Run(name, func(t *testing.T) {
			n := validAsyncWsPollNode()
			n.Janitor = &tc.props

			_, err := n.Map()

			assert.ErrorIs(t, err, domainerrors.ErrValidation)
			assert.ErrorContains(t, err, "janitor: Field "+tc.field+" of Janitor is invalid")
		})
	}
}

// A GRPC node's backfillRpc processes its slots the same way as the node.
func TestNodeProperties_Map_AsyncProcessing_AppliesToBackfillRpc(t *testing.T) {
	n := validHttpGrpcNode()
	n.Subscription.AsyncProcessing = true
	n.EventStore = &EventStoreProperties{Interval: time.Second, BatchSize: 10}
	n.Janitor = &JanitorProperties{Threshold: time.Minute, Interval: time.Minute}
	n.BackfillRpc = validBackfillRpc()

	result, err := n.Map()

	require.NoError(t, err)
	require.NotNil(t, result.BackfillRpc)
	assert.True(t, result.BackfillRpc.Subscription.AsyncProcessing)
}
