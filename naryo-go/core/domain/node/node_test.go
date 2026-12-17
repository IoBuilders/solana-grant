//go:build test

package node

import (
	"testing"
	"time"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

func newWsEndpoint(t *testing.T) *common.ConnectionEndpoint {
	t.Helper()
	endpoint, err := common.NewConnectionEndpointFromURL("wss://api.mainnet-beta.solana.com")
	assert.NoError(t, err)
	return endpoint
}

func newHTTPEndpoint(t *testing.T) *common.ConnectionEndpoint {
	t.Helper()
	endpoint, err := common.NewConnectionEndpointFromURL("https://api.mainnet-beta.solana.com")
	assert.NoError(t, err)
	return endpoint
}

func newValidNodeArgs(t *testing.T) (Name, common.Connection, SubscriptionConfiguration) {
	t.Helper()
	name, err := NewName("solana-mainnet")
	assert.NoError(t, err)
	connection, err := common.NewWsConnection(newWsEndpoint(t), common.DefaultRetryConfiguration())
	assert.NoError(t, err)
	subscription, err := NewSubscriptionConfiguration(NewPubSubBlockSubscriptionMethodConfiguration(), 0, false)
	assert.NoError(t, err)
	return name, connection, subscription
}

func newPollSubscription(t *testing.T) SubscriptionConfiguration {
	t.Helper()
	poll, err := NewPollBlockSubscriptionMethodConfiguration(time.Second, 0)
	assert.NoError(t, err)
	subscription, err := NewSubscriptionConfiguration(poll, 0, false)
	assert.NoError(t, err)
	return subscription
}

func newGrpcSubscription(t *testing.T) SubscriptionConfiguration {
	t.Helper()
	grpc, err := NewGrpcTransactionSubscriptionMethodConfiguration("token", 10, 0, 0)
	assert.NoError(t, err)
	subscription, err := NewSubscriptionConfiguration(grpc, 0, false)
	assert.NoError(t, err)
	return subscription
}

func newHTTPConnection(t *testing.T) common.Connection {
	t.Helper()
	connection, err := common.NewHttpConnection(newHTTPEndpoint(t), common.DefaultRetryConfiguration(), nil)
	assert.NoError(t, err)
	return connection
}

func newRateLimitedHTTPConnection(t *testing.T) common.Connection {
	t.Helper()
	bucket, err := common.NewRateLimitBucket("DEFAULT", 600, nil, true)
	require.NoError(t, err)
	rateLimit, err := common.NewRateLimitConfiguration("", "", 0, []common.RateLimitBucket{bucket})
	require.NoError(t, err)
	connection, err := common.NewHttpConnection(newHTTPEndpoint(t), common.DefaultRetryConfiguration(), rateLimit)
	require.NoError(t, err)
	return connection
}

func newAsyncPollSubscription(t *testing.T) SubscriptionConfiguration {
	t.Helper()
	poll, err := NewPollBlockSubscriptionMethodConfiguration(time.Second, 0)
	require.NoError(t, err)
	subscription, err := NewSubscriptionConfiguration(poll, 0, true)
	require.NoError(t, err)
	return subscription
}

func newNodeEventStore(t *testing.T) *EventStore {
	t.Helper()
	eventStore, err := NewEventStore(time.Second, 100)
	require.NoError(t, err)
	return eventStore
}

func newNodeJanitor(t *testing.T) *Janitor {
	t.Helper()
	janitor, err := NewJanitor(5*time.Minute, time.Minute)
	require.NoError(t, err)
	return janitor
}

func TestNode_NewSolanaNode(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		id := uuid.New()
		name, connection, subscription := newValidNodeArgs(t)

		n, err := NewSolanaNode(id, name, connection, subscription, "", nil, nil, nil)
		assert.NoError(t, err)
		assert.Equal(t, id, n.ID)
		assert.Equal(t, name, n.Name)
		assert.Equal(t, TypeSolana, n.Type)
		assert.Equal(t, connection, n.Connection)
		assert.Equal(t, subscription, n.Subscription)
	})

	t.Run("InitialCursor", func(t *testing.T) {
		name, connection, _ := newValidNodeArgs(t)
		subscription, err := NewSubscriptionConfiguration(NewPubSubBlockSubscriptionMethodConfiguration(), 1234, false)
		require.NoError(t, err)

		n, err := NewSolanaNode(uuid.New(), name, connection, subscription, "", nil, nil, nil)
		require.NoError(t, err)
		assert.Equal(t, uint64(1234), n.Subscription.InitialCursor)
	})

	t.Run("ValidWithHttpConnectionAndPollMethod", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)
		connection, err := common.NewHttpConnection(newHTTPEndpoint(t), common.DefaultRetryConfiguration(), nil)
		assert.NoError(t, err)
		subscription := newPollSubscription(t)

		n, err := NewSolanaNode(uuid.New(), name, connection, subscription, "", nil, nil, nil)
		assert.NoError(t, err)
		assert.Equal(t, common.ConnectionTypeHttp, n.Connection.ConnectionType())
		assert.Equal(t, SubscriptionMethodPoll, n.Subscription.MethodConfiguration.Method())
	})

	t.Run("ValidWithWsConnectionAndPollMethod", func(t *testing.T) {
		name, connection, _ := newValidNodeArgs(t)
		subscription := newPollSubscription(t)

		n, err := NewSolanaNode(uuid.New(), name, connection, subscription, "", nil, nil, nil)
		assert.NoError(t, err)
		assert.Equal(t, common.ConnectionTypeWs, n.Connection.ConnectionType())
		assert.Equal(t, SubscriptionMethodPoll, n.Subscription.MethodConfiguration.Method())
	})

	t.Run("PubSubMethodOverHttpConnection", func(t *testing.T) {
		name, _, subscription := newValidNodeArgs(t)
		connection, err := common.NewHttpConnection(newHTTPEndpoint(t), common.DefaultRetryConfiguration(), nil)
		assert.NoError(t, err)

		_, err = NewSolanaNode(uuid.New(), name, connection, subscription, "", nil, nil, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("GrpcMethodOverWsConnection", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)
		subscriptionMethod, err := NewGrpcTransactionSubscriptionMethodConfiguration("token", 10, 0, 0)
		assert.NoError(t, err)
		subscription, err := NewSubscriptionConfiguration(subscriptionMethod, 0, false)
		assert.NoError(t, err)
		connection, err := common.NewWsConnection(newWsEndpoint(t), common.DefaultRetryConfiguration())
		assert.NoError(t, err)

		_, err = NewSolanaNode(uuid.New(), name, connection, subscription, "", nil, nil, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("RateLimitOnGrpcConnection", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)

		_, err := NewSolanaNode(uuid.New(), name, newRateLimitedHTTPConnection(t), newGrpcSubscription(t), "", nil, nil, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "rateLimit is not supported on a GRPC node's connection")
	})

	t.Run("RateLimitOnGrpcBackfillRpcConnection", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)
		backfillRpc, err := NewBackfillRpc(newRateLimitedHTTPConnection(t), newPollSubscription(t))
		require.NoError(t, err)

		n, err := NewSolanaNode(uuid.New(), name, newHTTPConnection(t), newGrpcSubscription(t), "", &backfillRpc, nil, nil)
		require.NoError(t, err)
		assert.NotNil(t, n.BackfillRpc.Connection.RateLimitConfiguration())
	})

	t.Run("RateLimitOnPollConnection", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)

		n, err := NewSolanaNode(uuid.New(), name, newRateLimitedHTTPConnection(t), newPollSubscription(t), "", nil, nil, nil)
		require.NoError(t, err)
		assert.NotNil(t, n.Connection.RateLimitConfiguration())
	})

	t.Run("NilID", func(t *testing.T) {
		name, connection, subscription := newValidNodeArgs(t)
		_, err := NewSolanaNode(uuid.Nil, name, connection, subscription, "", nil, nil, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("ZeroName", func(t *testing.T) {
		_, connection, subscription := newValidNodeArgs(t)
		_, err := NewSolanaNode(uuid.New(), "", connection, subscription, "", nil, nil, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("BlankName", func(t *testing.T) {
		_, connection, subscription := newValidNodeArgs(t)
		_, err := NewSolanaNode(uuid.New(), "   ", connection, subscription, "", nil, nil, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("NilConnection", func(t *testing.T) {
		name, _, subscription := newValidNodeArgs(t)
		_, err := NewSolanaNode(uuid.New(), name, nil, subscription, "", nil, nil, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("ZeroSubscription", func(t *testing.T) {
		name, connection, _ := newValidNodeArgs(t)
		_, err := NewSolanaNode(uuid.New(), name, connection, SubscriptionConfiguration{}, "", nil, nil, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("EmptyCommitmentDefaultsToConfirmed", func(t *testing.T) {
		name, connection, subscription := newValidNodeArgs(t)
		n, err := NewSolanaNode(uuid.New(), name, connection, subscription, "", nil, nil, nil)
		assert.NoError(t, err)
		assert.Equal(t, common.CommitmentConfirmed, n.Commitment)
	})

	t.Run("ValidCommitment", func(t *testing.T) {
		name, connection, subscription := newValidNodeArgs(t)
		for _, c := range common.AllCommitments() {
			n, err := NewSolanaNode(uuid.New(), name, connection, subscription, c, nil, nil, nil)
			assert.NoError(t, err, c.String())
			assert.Equal(t, c, n.Commitment)
		}
	})

	t.Run("InvalidCommitment", func(t *testing.T) {
		name, connection, subscription := newValidNodeArgs(t)
		_, err := NewSolanaNode(uuid.New(), name, connection, subscription, common.Commitment("BOGUS"), nil, nil, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("LowercaseCommitmentRejected", func(t *testing.T) {
		name, connection, subscription := newValidNodeArgs(t)
		_, err := NewSolanaNode(uuid.New(), name, connection, subscription, common.Commitment("confirmed"), nil, nil, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("GrpcNodeWithBackfillRpc", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)
		backfillRpc, err := NewBackfillRpc(newHTTPConnection(t), newPollSubscription(t))
		assert.NoError(t, err)

		n, err := NewSolanaNode(uuid.New(), name, newHTTPConnection(t), newGrpcSubscription(t), "", &backfillRpc, nil, nil)
		assert.NoError(t, err)
		assert.Equal(t, &backfillRpc, n.BackfillRpc)
	})

	// A CONFIRMED (the default) or FINALIZED GRPC node needs a BackfillRpc to
	// recover the slots its stream can no longer replay.
	t.Run("GrpcNodeWithoutBackfillRpc", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)
		for _, c := range []common.Commitment{"", common.CommitmentConfirmed, common.CommitmentFinalized} {
			_, err := NewSolanaNode(uuid.New(), name, newHTTPConnection(t), newGrpcSubscription(t), c, nil, nil, nil)
			assert.ErrorIs(t, err, domainerrors.ErrValidation, c.String())
			assert.ErrorContains(t, err, "Field BackfillRpc of Node cannot be empty", c.String())
		}
	})

	t.Run("FinalizedGrpcNodeWithBackfillRpc", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)
		backfillRpc, err := NewBackfillRpc(newHTTPConnection(t), newPollSubscription(t))
		require.NoError(t, err)

		n, err := NewSolanaNode(uuid.New(), name, newHTTPConnection(t), newGrpcSubscription(t), common.CommitmentFinalized, &backfillRpc, nil, nil)
		require.NoError(t, err)
		assert.Equal(t, &backfillRpc, n.BackfillRpc)
	})

	t.Run("BackfillRpcOnUnconfirmedGrpcNode", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)
		backfillRpc, err := NewBackfillRpc(newHTTPConnection(t), newPollSubscription(t))
		assert.NoError(t, err)

		_, err = NewSolanaNode(uuid.New(), name, newHTTPConnection(t), newGrpcSubscription(t), common.CommitmentUnconfirmed, &backfillRpc, nil, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "UNCONFIRMED")
	})

	t.Run("UnconfirmedGrpcNodeWithoutBackfillRpc", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)

		n, err := NewSolanaNode(uuid.New(), name, newHTTPConnection(t), newGrpcSubscription(t), common.CommitmentUnconfirmed, nil, nil, nil)
		require.NoError(t, err)
		assert.Nil(t, n.BackfillRpc)
	})

	t.Run("UnconfirmedPollNode", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)

		_, err := NewSolanaNode(uuid.New(), name, newHTTPConnection(t), newPollSubscription(t), common.CommitmentUnconfirmed, nil, nil, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "POLL")
	})

	t.Run("ConfirmedAndFinalizedPollNode", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)
		for _, c := range []common.Commitment{common.CommitmentConfirmed, common.CommitmentFinalized} {
			_, err := NewSolanaNode(uuid.New(), name, newHTTPConnection(t), newPollSubscription(t), c, nil, nil, nil)
			assert.NoError(t, err, c.String())
		}
	})

	t.Run("BackfillRpcOnPollNode", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)
		backfillRpc, err := NewBackfillRpc(newHTTPConnection(t), newPollSubscription(t))
		assert.NoError(t, err)

		_, err = NewSolanaNode(uuid.New(), name, newHTTPConnection(t), newPollSubscription(t), "", &backfillRpc, nil, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "only supported for GRPC subscriptions")
	})

	t.Run("BackfillRpcOnPubSubNode", func(t *testing.T) {
		name, connection, subscription := newValidNodeArgs(t)
		backfillRpc, err := NewBackfillRpc(newHTTPConnection(t), newPollSubscription(t))
		require.NoError(t, err)

		_, err = NewSolanaNode(uuid.New(), name, connection, subscription, "", &backfillRpc, nil, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "only supported for GRPC subscriptions")
	})

	// An asynchronous node hands its events to the relay, which needs the
	// event store worker and the janitor configured.
	t.Run("AsyncNodeWithEventStoreAndJanitor", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)
		eventStore, janitor := newNodeEventStore(t), newNodeJanitor(t)

		n, err := NewSolanaNode(uuid.New(), name, newHTTPConnection(t), newAsyncPollSubscription(t), "", nil, eventStore, janitor)
		require.NoError(t, err)
		assert.True(t, n.Subscription.AsyncProcessing)
		assert.Same(t, eventStore, n.EventStore)
		assert.Same(t, janitor, n.Janitor)
	})

	t.Run("AsyncNodeWithoutEventStore", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)

		_, err := NewSolanaNode(uuid.New(), name, newHTTPConnection(t), newAsyncPollSubscription(t), "", nil, nil, newNodeJanitor(t))
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "Field EventStore of Node is invalid: is mandatory when subscription processing is asynchronous")
	})

	t.Run("AsyncNodeWithoutJanitor", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)

		_, err := NewSolanaNode(uuid.New(), name, newHTTPConnection(t), newAsyncPollSubscription(t), "", nil, newNodeEventStore(t), nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "Field Janitor of Node is invalid: is mandatory when subscription processing is asynchronous")
	})

	// The event store is checked first, so it is the one reported.
	t.Run("AsyncNodeWithoutEventStoreNorJanitor", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)

		_, err := NewSolanaNode(uuid.New(), name, newHTTPConnection(t), newAsyncPollSubscription(t), "", nil, nil, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "Field EventStore of Node")
	})

	t.Run("SyncNodeWithoutEventStoreNorJanitor", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)

		n, err := NewSolanaNode(uuid.New(), name, newHTTPConnection(t), newPollSubscription(t), "", nil, nil, nil)
		require.NoError(t, err)
		assert.False(t, n.Subscription.AsyncProcessing)
		assert.Nil(t, n.EventStore)
		assert.Nil(t, n.Janitor)
	})

	// A synchronous node does not use them, but configuring them is not an error.
	t.Run("SyncNodeWithEventStoreAndJanitor", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)
		eventStore, janitor := newNodeEventStore(t), newNodeJanitor(t)

		n, err := NewSolanaNode(uuid.New(), name, newHTTPConnection(t), newPollSubscription(t), "", nil, eventStore, janitor)
		require.NoError(t, err)
		assert.Same(t, eventStore, n.EventStore)
		assert.Same(t, janitor, n.Janitor)
	})
}

func TestNode_NewEvmNode(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		id := uuid.New()
		name, connection, subscription := newValidNodeArgs(t)

		n, err := NewEvmNode(id, name, connection, subscription, "", nil, nil)
		require.NoError(t, err)
		assert.Equal(t, id, n.ID)
		assert.Equal(t, name, n.Name)
		assert.Equal(t, TypeEvm, n.Type)
		assert.Equal(t, connection, n.Connection)
		assert.Equal(t, subscription, n.Subscription)
		assert.Equal(t, common.CommitmentConfirmed, n.Commitment, "an empty commitment defaults to CONFIRMED")
		assert.Nil(t, n.BackfillRpc)
	})

	// The UNCONFIRMED restriction on POLL nodes comes from Solana's
	// getBlock/getBlocks, so it doesn't apply to EVM nodes.
	t.Run("UnconfirmedPollNode", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)

		n, err := NewEvmNode(uuid.New(), name, newHTTPConnection(t), newPollSubscription(t), common.CommitmentUnconfirmed, nil, nil)
		require.NoError(t, err)
		assert.Equal(t, common.CommitmentUnconfirmed, n.Commitment)
	})

	// A GRPC subscription is a Solana transaction stream, whatever the
	// commitment: the node is rejected for its subscription, not its BackfillRpc.
	t.Run("GrpcSubscription", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)
		for _, c := range []common.Commitment{common.CommitmentUnconfirmed, common.CommitmentConfirmed, common.CommitmentFinalized} {
			_, err := NewEvmNode(uuid.New(), name, newHTTPConnection(t), newGrpcSubscription(t), c, nil, nil)
			assert.ErrorIs(t, err, domainerrors.ErrValidation, c.String())
			assert.ErrorContains(t, err, "GRPC subscription method is not supported for EVM nodes", c.String())
		}
	})

	t.Run("NilID", func(t *testing.T) {
		name, connection, subscription := newValidNodeArgs(t)

		_, err := NewEvmNode(uuid.Nil, name, connection, subscription, "", nil, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("InvalidCommitment", func(t *testing.T) {
		name, connection, subscription := newValidNodeArgs(t)

		_, err := NewEvmNode(uuid.New(), name, connection, subscription, common.Commitment("BOGUS"), nil, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("AsyncNodeWithoutEventStore", func(t *testing.T) {
		name, _, _ := newValidNodeArgs(t)

		_, err := NewEvmNode(uuid.New(), name, newHTTPConnection(t), newAsyncPollSubscription(t), "", nil, newNodeJanitor(t))
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "Field EventStore of Node")
	})
}
