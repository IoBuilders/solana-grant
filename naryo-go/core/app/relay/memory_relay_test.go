//go:build test

package relay

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/retry"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/trigger"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/eventstore"
)

const (
	firstConsumer  = "relay.firstTrigger"
	secondConsumer = "relay.secondTrigger"
)

func newTestRelay(triggers map[string]trigger.Trigger) (*MemoryRelay, *fakeEventStoreStore) {
	s := &fakeEventStoreStore{}
	return NewMemoryRelay(&fakeDispatcher{triggers: triggers}, s, nil, nil), s
}

// relay runs Relay and waits for the trigger goroutines it started.
func relay(t *testing.T, r *MemoryRelay, ctx context.Context, events ...eventstore.EventStore) error {
	t.Helper()
	err := r.Relay(ctx, &events)
	r.Wait()
	return err
}

func TestMemoryRelay_Relay_ProcessesEveryConsumerAndMarksItSucceeded(t *testing.T) {
	first, second := &fakeTrigger{}, &fakeTrigger{}
	r, s := newTestRelay(map[string]trigger.Trigger{firstConsumer: first, secondConsumer: second})
	e, es := storedEvent(t, firstConsumer, secondConsumer)

	require.NoError(t, relay(t, r, context.Background(), es))

	// Each trigger gets the event rebuilt from the stored payload.
	assert.Equal(t, []any{e}, toAny(first.processed()))
	assert.Equal(t, []any{e}, toAny(second.processed()))
	saved := savedByType(s.savedConsumers())
	require.Len(t, saved, 2)
	for _, ct := range []string{firstConsumer, secondConsumer} {
		assert.Equal(t, eventstore.Succeeded, saved[ct].Status, ct)
		assert.Nil(t, saved[ct].ErrorDetails, ct)
		assert.Equal(t, es.ID, saved[ct].EventStore.ID, "the consumer must name its event so it can be saved on its own")
	}
}

func TestMemoryRelay_Relay_ProcessesEveryEventOfTheBatch(t *testing.T) {
	trg := &fakeTrigger{}
	r, s := newTestRelay(map[string]trigger.Trigger{firstConsumer: trg})
	_, first := storedEvent(t, firstConsumer)
	_, second := storedEvent(t, firstConsumer)

	require.NoError(t, relay(t, r, context.Background(), first, second))

	assert.Len(t, trg.processed(), 2)
	assert.Len(t, s.savedConsumers(), 2)
}

func TestMemoryRelay_Relay_ProcessErrorMarksConsumerFailed(t *testing.T) {
	failing := &fakeTrigger{err: errors.New("broadcast failed")}
	ok := &fakeTrigger{}
	r, s := newTestRelay(map[string]trigger.Trigger{firstConsumer: failing, secondConsumer: ok})
	_, es := storedEvent(t, firstConsumer, secondConsumer)

	require.NoError(t, relay(t, r, context.Background(), es), "a failing trigger is recorded on its consumer, not returned")

	saved := savedByType(s.savedConsumers())
	assert.Equal(t, eventstore.Failed, saved[firstConsumer].Status)
	require.NotNil(t, saved[firstConsumer].ErrorDetails)
	assert.Equal(t, "broadcast failed", *saved[firstConsumer].ErrorDetails)
	assert.Equal(t, eventstore.Succeeded, saved[secondConsumer].Status, "other consumers are unaffected")
}

func TestMemoryRelay_Relay_PanickingTriggerMarksConsumerFailed(t *testing.T) {
	r, s := newTestRelay(map[string]trigger.Trigger{firstConsumer: &fakeTrigger{panicWith: "boom"}})
	_, es := storedEvent(t, firstConsumer)

	require.NoError(t, relay(t, r, context.Background(), es))

	saved := s.savedConsumers()
	require.Len(t, saved, 1)
	assert.Equal(t, eventstore.Failed, saved[0].Status)
	require.NotNil(t, saved[0].ErrorDetails)
	assert.Equal(t, "panic: boom", *saved[0].ErrorDetails)
}

// A consumer whose trigger is not registered is left as it is, for the
// janitor to pick up.
func TestMemoryRelay_Relay_ConsumerWithoutTriggerIsSkipped(t *testing.T) {
	trg := &fakeTrigger{}
	r, s := newTestRelay(map[string]trigger.Trigger{firstConsumer: trg})
	_, es := storedEvent(t, firstConsumer, "relay.unregisteredTrigger")

	require.NoError(t, relay(t, r, context.Background(), es))

	assert.Len(t, trg.processed(), 1)
	saved := s.savedConsumers()
	require.Len(t, saved, 1)
	assert.Equal(t, firstConsumer, saved[0].Type)
}

func TestMemoryRelay_Relay_StopsAtUndecodableEvent(t *testing.T) {
	t.Run("UnknownType", func(t *testing.T) {
		trg := &fakeTrigger{}
		r, _ := newTestRelay(map[string]trigger.Trigger{firstConsumer: trg})
		_, es := storedEvent(t, firstConsumer)
		es.Type = "relay.unknownEvent"

		err := relay(t, r, context.Background(), es)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "relay.unknownEvent")
		assert.Empty(t, trg.processed())
	})

	t.Run("InvalidPayload", func(t *testing.T) {
		trg := &fakeTrigger{}
		r, _ := newTestRelay(map[string]trigger.Trigger{firstConsumer: trg})
		_, es := storedEvent(t, firstConsumer)
		es.Payload = []byte(`not json`)

		err := relay(t, r, context.Background(), es)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to decode payload for event type "+stubEventType)
		assert.Empty(t, trg.processed())
	})

	// Events after the undecodable one in the batch are not relayed.
	t.Run("LaterEventsAreNotRelayed", func(t *testing.T) {
		trg := &fakeTrigger{}
		r, _ := newTestRelay(map[string]trigger.Trigger{firstConsumer: trg})
		_, bad := storedEvent(t, firstConsumer)
		bad.Payload = []byte(`not json`)
		_, good := storedEvent(t, firstConsumer)

		require.Error(t, relay(t, r, context.Background(), bad, good))

		assert.Empty(t, trg.processed())
	})
}

func TestMemoryRelay_Relay_CancelledContextIsReturned(t *testing.T) {
	trg := &fakeTrigger{}
	r, s := newTestRelay(map[string]trigger.Trigger{firstConsumer: trg})
	_, es := storedEvent(t, firstConsumer)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := relay(t, r, ctx, es)

	require.ErrorIs(t, err, context.Canceled)
	assert.Empty(t, trg.processed())
	assert.Empty(t, s.savedConsumers())
}

// A retryable trigger with an execution timeout runs under that deadline; one
// without it runs under the relay's context alone.
func TestMemoryRelay_Relay_AppliesTriggerExecutionTimeout(t *testing.T) {
	inner := &fakeTrigger{}
	plain := &fakeTrigger{}
	policy := &retry.TriggerPolicy{
		RetryConfiguration: common.RetryConfiguration{MaxRetries: 1, InitialDelay: time.Second, MaxDelay: time.Second, Multiplier: 1},
		ExecutionTimeout:   time.Hour,
	}
	retryable := trigger.NewRetryablePermanentTrigger(retry.TriggerNameEventBroadcaster, inner, retry.NewCustomRetryer(), policy)
	r, _ := newTestRelay(map[string]trigger.Trigger{firstConsumer: retryable, secondConsumer: plain})
	_, es := storedEvent(t, firstConsumer, secondConsumer)
	start := time.Now()

	require.NoError(t, relay(t, r, context.Background(), es))

	require.Len(t, inner.contexts(), 1)
	deadline, ok := inner.contexts()[0].Deadline()
	require.True(t, ok, "the retryable trigger must run with its execution timeout")
	assert.WithinDuration(t, start.Add(time.Hour), deadline, time.Minute)
	require.Len(t, plain.contexts(), 1)
	_, ok = plain.contexts()[0].Deadline()
	assert.False(t, ok)
}

// When a trigger runs out of time, its status is still saved: the save uses a
// fresh context instead of the expired one.
func TestMemoryRelay_Relay_TimedOutTriggerStatusIsStillSaved(t *testing.T) {
	inner := &fakeTrigger{block: true}
	policy := &retry.TriggerPolicy{
		RetryConfiguration: common.RetryConfiguration{MaxRetries: 1, InitialDelay: time.Second, MaxDelay: time.Second, Multiplier: 1},
		ExecutionTimeout:   20 * time.Millisecond,
	}
	retryable := trigger.NewRetryablePermanentTrigger(retry.TriggerNameEventBroadcaster, inner, retry.NewCustomRetryer(), policy)
	r, s := newTestRelay(map[string]trigger.Trigger{firstConsumer: retryable})
	_, es := storedEvent(t, firstConsumer)

	require.NoError(t, relay(t, r, context.Background(), es))

	saved := s.savedConsumers()
	require.Len(t, saved, 1)
	assert.Equal(t, eventstore.Failed, saved[0].Status)
	require.NotNil(t, saved[0].ErrorDetails)
	assert.Contains(t, *saved[0].ErrorDetails, context.DeadlineExceeded.Error())
	require.Len(t, s.savedConsumerCtxs(), 1)
	assert.NoError(t, s.savedConsumerCtxs()[0].Err(), "the status must be saved with a live context")
}

// A failed status save is logged; it does not fail the relay.
func TestMemoryRelay_Relay_StatusSaveErrorIsNotReturned(t *testing.T) {
	r, s := newTestRelay(map[string]trigger.Trigger{firstConsumer: &fakeTrigger{}})
	s.consumerSaveErr = errors.New("db down")
	_, es := storedEvent(t, firstConsumer)

	require.NoError(t, relay(t, r, context.Background(), es))

	assert.Len(t, s.savedConsumers(), 1)
}

func toAny[T any](in []T) []any {
	out := make([]any, len(in))
	for i, v := range in {
		out[i] = v
	}
	return out
}
