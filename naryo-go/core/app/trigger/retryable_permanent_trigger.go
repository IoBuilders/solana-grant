package trigger

import (
	"context"
	"fmt"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/broadcast"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/retry"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
)

// RetryablePermanentTrigger wraps a PermanentTrigger so a failed Process is
// retried with the trigger's own policy. An error wrapping
// retry.NonRetryableError or broadcast.NonRetryableProducerError is returned
// after one attempt.
type RetryablePermanentTrigger struct {
	PermanentTrigger
	name    retry.TriggerName
	retryer retry.Retryer
	Config  *retry.TriggerPolicy
}

// NewRetryablePermanentTrigger wraps inner, retrying it with config. name
// identifies the trigger in the logs.
func NewRetryablePermanentTrigger(name retry.TriggerName, inner PermanentTrigger, retryer retry.Retryer, config *retry.TriggerPolicy) *RetryablePermanentTrigger {
	return &RetryablePermanentTrigger{name: name, PermanentTrigger: inner, retryer: retryer, Config: config}
}

// Process runs the wrapped trigger's Process until it succeeds, returns a
// non-retryable error (see RetryablePermanentTrigger), the retries run out, or ctx is done. Each failed
// attempt is logged at warn level, with the event's ID and type. The returned
// error is prefixed with the trigger's name, so it can be told apart in the
// logs.
func (t *RetryablePermanentTrigger) Process(ctx context.Context, e event.Event) error {
	_, err := t.retryer.Execute(ctx, retry.FromRetryConfiguration(new(t.Config.RetryConfiguration), []error{broadcast.NonRetryableProducerError}, t.logFailedAttempt(e)), func(ctx context.Context, _ retry.Attempt) (any, error) {
		return nil, t.PermanentTrigger.Process(ctx, e)
	})
	if err != nil {
		return fmt.Errorf("%s trigger: %w", t.name, err)
	}
	return nil
}

// logFailedAttempt logs a failed attempt to process e. Attempts on
// different events then don't look identical in the logs.
func (t *RetryablePermanentTrigger) logFailedAttempt(e event.Event) func(ctx context.Context, attempt int, err error) error {
	return func(ctx context.Context, attempt int, err error) error {
		logging.WarnWithCtx(ctx, "trigger attempt failed",
			"trigger", t.name.String(),
			"eventId", e.EventID(),
			"eventType", e.EventType(),
			"attempt", attempt,
			"error", err,
		)
		return nil
	}
}

var _ PermanentTrigger = (*RetryablePermanentTrigger)(nil)
