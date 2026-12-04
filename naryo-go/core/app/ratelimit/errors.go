package ratelimit

import (
	"errors"
	"fmt"
	"time"
)

// ExceededError reports a call rejected by a Limiter, with how long the caller
// should wait before retrying it.
type ExceededError struct {
	Method     string
	RetryAfter time.Duration
}

// NewExceededError builds an ExceededError for method.
func NewExceededError(method string, retryAfter time.Duration) error {
	return &ExceededError{Method: method, RetryAfter: retryAfter}
}

func (e *ExceededError) Error() string {
	return fmt.Sprintf("upstream rate limit exceeded for method %s. Retry after %v", e.Method, e.RetryAfter)
}

// IsExceededError reports whether err, or any error it wraps, is an ExceededError.
func IsExceededError(err error) bool {
	_, ok := errors.AsType[*ExceededError](err)
	return ok
}
