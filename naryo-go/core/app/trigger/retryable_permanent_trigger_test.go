//go:build test

package trigger

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/broadcast"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/retry"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
)

// scriptedTrigger returns errs[i] on its i-th Process call, and nil once errs
// runs out.
type scriptedTrigger struct {
	errs     []error
	calls    int
	supports bool
}

func (s *scriptedTrigger) Process(context.Context, event.Event) error {
	s.calls++
	if s.calls <= len(s.errs) {
		return s.errs[s.calls-1]
	}
	return nil
}

func (s *scriptedTrigger) Supports(event.Event) bool { return s.supports }

// triggerPolicy allows maxRetries attempts in total, with the shortest delays
// CustomRetryer accepts (1s).
func triggerPolicy(maxRetries int) *retry.TriggerPolicy {
	return &retry.TriggerPolicy{
		RetryConfiguration: common.RetryConfiguration{MaxRetries: maxRetries, InitialDelay: time.Second, MaxDelay: time.Second, Multiplier: 1},
	}
}

func slotEvent(t *testing.T) event.Event {
	t.Helper()
	e, err := event.NewSlotEvent(uuid.New(), 1, time.Now())
	assert.NoError(t, err)
	return e
}

func TestRetryablePermanentTrigger_TransientError_RetriedUntilSuccess(t *testing.T) {
	inner := &scriptedTrigger{errs: []error{errors.New("transient")}}
	tr := NewRetryablePermanentTrigger(retry.TriggerNameSlotProcessor, inner, retry.NewCustomRetryer(), triggerPolicy(3))

	err := tr.Process(context.Background(), slotEvent(t))

	assert.NoError(t, err)
	assert.Equal(t, 2, inner.calls)
}

func TestRetryablePermanentTrigger_RetriesRunOut_ReturnsLastError(t *testing.T) {
	last := errors.New("still failing")
	inner := &scriptedTrigger{errs: []error{errors.New("first"), last}}
	tr := NewRetryablePermanentTrigger(retry.TriggerNameEventStore, inner, retry.NewCustomRetryer(), triggerPolicy(2))

	err := tr.Process(context.Background(), slotEvent(t))

	assert.ErrorIs(t, err, last)
	assert.ErrorContains(t, err, "EVENT_STORE trigger: ")
	assert.Equal(t, 2, inner.calls)
}

func TestRetryablePermanentTrigger_NonRetryableError_AttemptedOnce(t *testing.T) {
	permanent := errors.New("bad payload")
	inner := &scriptedTrigger{errs: []error{fmt.Errorf("mapping: %w", retry.NewNonRetryableError(permanent))}}
	tr := NewRetryablePermanentTrigger(retry.TriggerNameSlotProcessor, inner, retry.NewCustomRetryer(), triggerPolicy(3))

	start := time.Now()
	err := tr.Process(context.Background(), slotEvent(t))

	assert.ErrorIs(t, err, permanent)
	assert.Equal(t, 1, inner.calls)
	assert.Less(t, time.Since(start), time.Second)
}

// A producer error marked with broadcast.NonRetryableProducerError (e.g. a 4xx
// response) is not retried by the trigger. It is a plain sentinel, not a
// retry.NonRetryableError, so the subscriber still retries it in sync mode.
func TestRetryablePermanentTrigger_NonRetryableProducerError_AttemptedOnce(t *testing.T) {
	produceErr := fmt.Errorf("event broadcaster trigger: failed to produce event: %w",
		fmt.Errorf("%w: unexpected status 400: bad request", broadcast.NonRetryableProducerError))
	inner := &scriptedTrigger{errs: []error{produceErr}}
	tr := NewRetryablePermanentTrigger(retry.TriggerNameEventBroadcaster, inner, retry.NewCustomRetryer(), triggerPolicy(3))

	start := time.Now()
	err := tr.Process(context.Background(), slotEvent(t))

	assert.ErrorIs(t, err, broadcast.NonRetryableProducerError)
	assert.Equal(t, 1, inner.calls)
	assert.Less(t, time.Since(start), time.Second)
}

func TestRetryablePermanentTrigger_ContextCanceled_StopsRetrying(t *testing.T) {
	inner := &scriptedTrigger{errs: []error{errors.New("a"), errors.New("b"), errors.New("c")}}
	tr := NewRetryablePermanentTrigger(retry.TriggerNameEventStore, inner, retry.NewCustomRetryer(), triggerPolicy(common.DefaultMaxRetries))
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	err := tr.Process(ctx, slotEvent(t))

	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Equal(t, 1, inner.calls)
}

func TestRetryablePermanentTrigger_Supports_Delegates(t *testing.T) {
	e := slotEvent(t)
	assert.True(t, NewRetryablePermanentTrigger(retry.TriggerNameEventStore, &scriptedTrigger{supports: true}, retry.NewCustomRetryer(), triggerPolicy(0)).Supports(e))
	assert.False(t, NewRetryablePermanentTrigger(retry.TriggerNameEventStore, &scriptedTrigger{supports: false}, retry.NewCustomRetryer(), triggerPolicy(0)).Supports(e))
}

// warnRecorder keeps the key/value args of every WarnWithCtx call.
type warnRecorder struct {
	warns [][]any
}

func (l *warnRecorder) Debug(string, ...any)                         {}
func (l *warnRecorder) Info(string, ...any)                          {}
func (l *warnRecorder) Warn(string, ...any)                          {}
func (l *warnRecorder) Error(string, ...any)                         {}
func (l *warnRecorder) DebugWithCtx(context.Context, string, ...any) {}
func (l *warnRecorder) InfoWithCtx(context.Context, string, ...any)  {}
func (l *warnRecorder) WarnWithCtx(_ context.Context, _ string, args ...any) {
	l.warns = append(l.warns, args)
}
func (l *warnRecorder) ErrorWithCtx(context.Context, string, ...any) {}

func argsToMap(t *testing.T, args []any) map[string]any {
	t.Helper()
	require.Zero(t, len(args)%2, "args must be key/value pairs")
	m := make(map[string]any, len(args)/2)
	for i := 0; i < len(args); i += 2 {
		key, ok := args[i].(string)
		require.True(t, ok, "key %v is not a string", args[i])
		m[key] = args[i+1]
	}
	return m
}

func TestRetryablePermanentTrigger_FailedAttempt_LogsEventIDAndType(t *testing.T) {
	logger := &warnRecorder{}
	logging.SetDefaultLogger(logger)
	t.Cleanup(func() { logging.SetDefaultLogger(logging.NewSlogLogger(slog.Default())) })
	failure := errors.New("transient")
	inner := &scriptedTrigger{errs: []error{failure}}
	tr := NewRetryablePermanentTrigger(retry.TriggerNameSlotProcessor, inner, retry.NewCustomRetryer(), triggerPolicy(2))
	e := slotEvent(t)

	require.NoError(t, tr.Process(context.Background(), e))

	require.Len(t, logger.warns, 1)
	fields := argsToMap(t, logger.warns[0])
	assert.Equal(t, retry.TriggerNameSlotProcessor.String(), fields["trigger"])
	assert.Equal(t, e.EventID(), fields["eventId"])
	assert.Equal(t, e.EventType(), fields["eventType"])
	assert.Equal(t, 1, fields["attempt"])
	assert.Equal(t, failure, fields["error"])
}
