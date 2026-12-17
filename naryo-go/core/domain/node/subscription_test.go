//go:build test

package node

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

func TestPollBlockSubscriptionMethodConfiguration_New(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		poll, err := NewPollBlockSubscriptionMethodConfiguration(time.Second, 1000)
		assert.NoError(t, err)
		assert.Equal(t, time.Second, poll.Interval)
		assert.Equal(t, uint64(1000), poll.MaxSlotRange)
		assert.Equal(t, SubscriptionMethodPoll, poll.Method())
	})

	t.Run("ZeroMaxSlotRange_DefaultsToMax", func(t *testing.T) {
		poll, err := NewPollBlockSubscriptionMethodConfiguration(time.Second, 0)
		assert.NoError(t, err)
		assert.Equal(t, MaxPollSlotRange, poll.MaxSlotRange)
	})

	t.Run("MaxSlotRangeAtMax", func(t *testing.T) {
		poll, err := NewPollBlockSubscriptionMethodConfiguration(time.Second, MaxPollSlotRange)
		assert.NoError(t, err)
		assert.Equal(t, MaxPollSlotRange, poll.MaxSlotRange)
	})

	t.Run("MaxSlotRangeAboveMax", func(t *testing.T) {
		_, err := NewPollBlockSubscriptionMethodConfiguration(time.Second, MaxPollSlotRange+1)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("ZeroInterval", func(t *testing.T) {
		_, err := NewPollBlockSubscriptionMethodConfiguration(0, 0)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("NegativeInterval", func(t *testing.T) {
		_, err := NewPollBlockSubscriptionMethodConfiguration(-time.Second, 0)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}

func TestPubSubBlockSubscriptionMethodConfiguration_New(t *testing.T) {
	pubsub := NewPubSubBlockSubscriptionMethodConfiguration()
	assert.Equal(t, SubscriptionMethodPubSub, pubsub.Method())
}

func TestGrpcTransactionSubscriptionMethodConfiguration_New(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		token := "token"
		grpc, err := NewGrpcTransactionSubscriptionMethodConfiguration(token, 10, 0, 0)
		assert.NoError(t, err)
		assert.Equal(t, token, grpc.Token)
		assert.Equal(t, 10, grpc.BufferSize)
		assert.Equal(t, 0, grpc.MaxAccountsPerFilter)
		assert.Equal(t, SubscriptionMethodGrpc, grpc.Method())
	})

	t.Run("MaxAccountsPerFilter", func(t *testing.T) {
		grpc, err := NewGrpcTransactionSubscriptionMethodConfiguration("token", 10, 10, 0)
		assert.NoError(t, err)
		assert.Equal(t, 10, grpc.MaxAccountsPerFilter)
	})

	t.Run("NegativeMaxAccountsPerFilter", func(t *testing.T) {
		_, err := NewGrpcTransactionSubscriptionMethodConfiguration("token", 10, -1, 0)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("EmptyToken", func(t *testing.T) {
		_, err := NewGrpcTransactionSubscriptionMethodConfiguration("", 10, 0, 0)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("NonPositiveBufferSize", func(t *testing.T) {
		for _, bufferSize := range []int{0, -1} {
			_, err := NewGrpcTransactionSubscriptionMethodConfiguration("token", bufferSize, 0, 0)
			assert.ErrorIs(t, err, domainerrors.ErrValidation, "bufferSize %d", bufferSize)
		}
	})

	t.Run("CheckpointIntervalDefault", func(t *testing.T) {
		grpc, err := NewGrpcTransactionSubscriptionMethodConfiguration("token", 10, 0, 0)
		assert.NoError(t, err)
		assert.Equal(t, DefaultGrpcCheckpointInterval, grpc.CheckpointInterval)
		assert.Equal(t, 30*time.Second, DefaultGrpcCheckpointInterval)
	})

	t.Run("CheckpointInterval", func(t *testing.T) {
		grpc, err := NewGrpcTransactionSubscriptionMethodConfiguration("token", 10, 0, 30*time.Second)
		assert.NoError(t, err)
		assert.Equal(t, 30*time.Second, grpc.CheckpointInterval)
	})

	t.Run("NegativeCheckpointInterval", func(t *testing.T) {
		_, err := NewGrpcTransactionSubscriptionMethodConfiguration("token", 10, 0, -time.Second)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "CheckpointInterval")
	})
}

func TestSubscriptionConfiguration_New(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		subscription, err := NewSubscriptionConfiguration(NewPubSubBlockSubscriptionMethodConfiguration(), 123, false)
		assert.NoError(t, err)
		assert.Equal(t, SubscriptionMethodPubSub, subscription.MethodConfiguration.Method())
		assert.Equal(t, uint64(123), subscription.InitialCursor)
	})

	t.Run("NilMethodConfiguration", func(t *testing.T) {
		_, err := NewSubscriptionConfiguration(nil, 0, false)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}
