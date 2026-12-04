package retry

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
)

type Attempt struct {
	n          *atomic.Int64
	resetDelay *atomic.Bool
}

func (a Attempt) Number() int {
	return int(a.n.Load())
}

// Reset starts the retries over, as if this were the first attempt: the
// attempt number goes back to 1, and if this attempt fails, the retryer waits
// the initial delay before the next one instead of the delay it had grown to.
func (a Attempt) Reset() {
	a.n.Store(1)
	a.resetDelay.Store(true)
}

type CustomRetryer struct {
}

func NewCustomRetryer() CustomRetryer {
	return CustomRetryer{}
}

func (r CustomRetryer) Execute(ctx context.Context, opts Options, fn func(ctx context.Context, attempt Attempt) (any, error)) (any, error) {
	if err := validateOpts(opts); err != nil {
		return nil, err
	}
	var err error
	var result any
	var currentDelay = opts.delay

	var i atomic.Int64
	i.Store(1)
	var resetDelay atomic.Bool
	attempt := Attempt{n: &i, resetDelay: &resetDelay}
	for {
		if result, err = fn(ctx, attempt); err == nil || shouldExcludeError(opts, err) {
			if err != nil {
				executeFailAttemptFunction(ctx, opts, err, attempt.Number())
			}
			return result, err // Success or error exclusion
		}

		executeFailAttemptFunction(ctx, opts, err, attempt.Number())

		// The attempt reset the retries, so the backoff starts over too
		if resetDelay.Swap(false) {
			currentDelay = opts.delay
		}

		// Last attempt
		if attempt.Number() == opts.maxAttempts {
			break
		}

		logging.DebugWithCtx(ctx, fmt.Sprintf("attempt %d failed. Error was: %s. Retrying in %v seconds...", attempt.Number(), err, currentDelay))

		select {
		case <-time.After(currentDelay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}

		// Apply multiplier for next attempt
		currentDelay = time.Duration(float64(currentDelay) * opts.multiplier)

		if opts.maxDelay > 0 && currentDelay > opts.maxDelay {
			currentDelay = opts.maxDelay
		}
		i.Add(1)
	}
	logging.ErrorWithCtx(ctx, fmt.Sprintf("last attempt failed after %d attempts", opts.maxAttempts), "error", err)
	return nil, err
}

func shouldExcludeError(opts Options, err error) bool {
	var nonRetryable NonRetryableError
	if errors.As(err, &nonRetryable) {
		return true
	}
	for _, e := range opts.exclude {
		if errors.Is(err, e) {
			return true
		}
	}
	if opts.excludeLogic != nil {
		return opts.excludeLogic(err)
	}
	return false
}

func executeFailAttemptFunction(ctx context.Context, opts Options, err error, attemptNumber int) {
	if opts.failAttemptFunc != nil {
		if failedAttemptFuncErr := opts.failAttemptFunc(ctx, attemptNumber, err); failedAttemptFuncErr != nil {
			logging.ErrorWithCtx(ctx, fmt.Sprintf("error executing failed attempt function after failed attempt: %v. Attempt error: %v", failedAttemptFuncErr, err))
		}
	}
}

func validateOpts(opts Options) error {
	if opts.maxAttempts <= 0 {
		return fmt.Errorf("invalid maxAttempts %d. Should be 1 or greater", opts.maxAttempts)
	}
	if opts.delay < time.Duration(1)*time.Second {
		return fmt.Errorf("invalid delay %d. Should be 1 second or greater", opts.delay)
	}
	if opts.maxDelay < time.Duration(1)*time.Second {
		return fmt.Errorf("invalid maxDelay %d. Should be 1 second or greater", opts.maxDelay)
	}
	if opts.multiplier < 1 {
		return fmt.Errorf("invalid multiplier %v. Should be 1.0 or greater", opts.multiplier)
	}
	return nil
}

// FromRetryConfiguration builds Options from rc, then applies overrides in
// order, so a caller can replace any of rc's values (e.g. WithMaxAttempts).
func FromRetryConfiguration(
	rc *common.RetryConfiguration,
	exclude []error,
	failAttemptFunc func(ctx context.Context, attempt int, err error) error,
	overrides ...OptionConfig,
) Options {
	return NewOptions(append([]OptionConfig{
		WithMaxAttempts(rc.MaxRetries),
		WithDelay(rc.InitialDelay),
		WithMaxDelay(rc.MaxDelay),
		WithMultiplier(rc.Multiplier),
		WithExclude(exclude),
		WithFailAttemptFunc(failAttemptFunc),
	}, overrides...)...)
}
