//go:build test

package node

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

func TestNewBackfillRpc(t *testing.T) {
	t.Run("ValidHttpConnectionAndPollMethod", func(t *testing.T) {
		connection := newHTTPConnection(t)
		subscription := newPollSubscription(t)

		b, err := NewBackfillRpc(connection, subscription)
		assert.NoError(t, err)
		assert.Equal(t, connection, b.Connection)
		assert.Equal(t, subscription, b.Subscription)
	})

	t.Run("NilConnection", func(t *testing.T) {
		_, err := NewBackfillRpc(nil, newPollSubscription(t))
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("InvalidConnection", func(t *testing.T) {
		connection := &common.HttpConnection{Endpoint: newHTTPEndpoint(t), Retry: &common.RetryConfiguration{}}

		_, err := NewBackfillRpc(connection, newPollSubscription(t))
		assert.Error(t, err)
	})

	t.Run("WsConnection", func(t *testing.T) {
		connection, err := common.NewWsConnection(newWsEndpoint(t), common.DefaultRetryConfiguration())
		assert.NoError(t, err)

		_, err = NewBackfillRpc(connection, newPollSubscription(t))
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("ZeroSubscription", func(t *testing.T) {
		_, err := NewBackfillRpc(newHTTPConnection(t), SubscriptionConfiguration{})
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("PubSubMethod", func(t *testing.T) {
		subscription, err := NewSubscriptionConfiguration(NewPubSubBlockSubscriptionMethodConfiguration(), 0, false)
		assert.NoError(t, err)

		_, err = NewBackfillRpc(newHTTPConnection(t), subscription)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("GrpcMethod", func(t *testing.T) {
		_, err := NewBackfillRpc(newHTTPConnection(t), newGrpcSubscription(t))
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}
