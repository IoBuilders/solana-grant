package common

import (
	"math"
	"time"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

// DefaultMaxRetries is the number of attempts used when none is configured.
const DefaultMaxRetries = 5

// InfiniteRetries is a number of attempts that never runs out in practice
// (math.MaxInt, an int64 on 64-bit platforms). DefaultRetryConfiguration
// doesn't use it: a caller that must not give up and skip data, such as a
// subscriber, sets it explicitly. A context cancellation still stops the
// retries.
const InfiniteRetries = math.MaxInt

const (
	defaultInitialDelay = time.Second
	defaultMaxDelay     = 30 * time.Second
	defaultMultiplier   = 2.0
)

// RetryConfiguration drives an exponential backoff: delays
// start at InitialDelay and grow by Multiplier up to MaxDelay, for at most
// MaxRetries attempts, the first one included.
type RetryConfiguration struct {
	MaxRetries   int
	InitialDelay time.Duration
	MaxDelay     time.Duration
	Multiplier   float64
}

// DefaultRetryConfiguration returns the standard backoff policy:
// DefaultMaxRetries attempts, starting at 1s, doubling up to 30s.
func DefaultRetryConfiguration() *RetryConfiguration {
	return &RetryConfiguration{
		MaxRetries:   DefaultMaxRetries,
		InitialDelay: defaultInitialDelay,
		MaxDelay:     defaultMaxDelay,
		Multiplier:   defaultMultiplier,
	}
}

func NewRetryConfiguration(maxRetries int, initialDelay, maxDelay time.Duration, multiplier float64) (*RetryConfiguration, error) {
	r := &RetryConfiguration{
		MaxRetries:   maxRetries,
		InitialDelay: initialDelay,
		MaxDelay:     maxDelay,
		Multiplier:   multiplier,
	}
	if err := r.Validate(); err != nil {
		return &RetryConfiguration{}, err
	}
	return r, nil
}

func (r RetryConfiguration) Validate() error {
	if r.MaxRetries < 0 {
		return domainerrors.NewInvalidFieldError("MaxRetries", "RetryConfiguration", "must be >= 0")
	}
	if r.InitialDelay <= 0 {
		return domainerrors.NewInvalidFieldError("InitialDelay", "RetryConfiguration", "must be > 0")
	}
	if r.MaxDelay < r.InitialDelay {
		return domainerrors.NewInvalidFieldError("MaxDelay", "RetryConfiguration", "must be >= InitialDelay")
	}
	if r.Multiplier < 1 {
		return domainerrors.NewInvalidFieldError("Multiplier", "RetryConfiguration", "must be >= 1")
	}
	return nil
}
