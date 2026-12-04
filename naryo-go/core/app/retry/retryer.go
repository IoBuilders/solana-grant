package retry

import (
	"context"
	"time"
)

// Retryer runs fn until it succeeds, an error is excluded from retries, or
// the configured attempts run out, waiting with exponential backoff between
// attempts.
type Retryer interface {
	Execute(ctx context.Context, opts Options, fn func(ctx context.Context, attempt Attempt) (any, error)) (any, error)
}

// Options configure a Retryer.Execute call. Build them with NewOptions and
// the With* option functions.
type Options struct {
	maxAttempts     int                                                     // number of max attempts
	delay           time.Duration                                           // initial delay
	maxDelay        time.Duration                                           // max delay
	multiplier      float64                                                 // multiplier to multiply delay in each attempt
	failAttemptFunc func(ctx context.Context, attempt int, err error) error // Function to execute every time an attempt has failed
	exclude         []error                                                 // error slice to exclude from retries
	excludeLogic    func(err error) bool                                    // custom logic to exclude errors from retries
}

// OptionConfig sets one field of Options.
type OptionConfig func(opts *Options)

// NonRetryableError marks err as terminal: CustomRetryer stops after the
// attempt that returned it, regardless of Options.exclude/excludeLogic. Use
// it for failures retrying can't fix, such as a malformed payload.
type NonRetryableError struct{ error }

// NewNonRetryableError wraps err so the retryer treats it as a terminal
// failure instead of retrying it. It returns nil for a nil err.
func NewNonRetryableError(err error) error {
	if err == nil {
		return nil
	}
	return NonRetryableError{err}
}

func (e NonRetryableError) Unwrap() error {
	return e.error
}

// NewOptions returns Options with 3 attempts, a 1s initial delay, a 30s max
// delay and a 2x multiplier, then applies optConfs in order.
func NewOptions(optConfs ...OptionConfig) Options {
	options := Options{
		maxAttempts: 3,
		delay:       time.Duration(1) * time.Second,
		maxDelay:    time.Duration(30) * time.Second,
		multiplier:  2,
	}
	for _, optConf := range optConfs {
		optConf(&options)
	}
	return options
}

// WithMaxAttempts sets the total number of attempts, the first one included.
func WithMaxAttempts(maxAttempts int) OptionConfig {
	return func(opts *Options) {
		opts.maxAttempts = maxAttempts
	}
}

// WithDelay sets the wait before the second attempt.
func WithDelay(delay time.Duration) OptionConfig {
	return func(opts *Options) {
		opts.delay = delay
	}
}

// WithMaxDelay caps the wait between attempts.
func WithMaxDelay(maxDelay time.Duration) OptionConfig {
	return func(opts *Options) {
		opts.maxDelay = maxDelay
	}
}

// WithMultiplier sets the factor the wait grows by after each attempt.
func WithMultiplier(multiplier float64) OptionConfig {
	return func(opts *Options) {
		opts.multiplier = multiplier
	}
}

// WithExclude stops retrying on errors matching any of exclude (errors.Is).
func WithExclude(exclude []error) OptionConfig {
	return func(opts *Options) {
		opts.exclude = exclude
	}
}

// WithExcludeLogic stops retrying on errors for which excludeLogic returns
// true.
func WithExcludeLogic(excludeLogic func(err error) bool) OptionConfig {
	return func(opts *Options) {
		opts.excludeLogic = excludeLogic
	}
}

// WithFailAttemptFunc runs failAttemptFunc after every failed attempt,
// including one whose error stops the retries.
func WithFailAttemptFunc(failAttemptFunc func(ctx context.Context, attempt int, err error) error) OptionConfig {
	return func(opts *Options) {
		opts.failAttemptFunc = failAttemptFunc
	}
}
