//go:build test

package ratelimit

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestExceededError_Message(t *testing.T) {
	err := NewExceededError("getBlock", 5*time.Second)

	assert.Equal(t, "upstream rate limit exceeded for method getBlock. Retry after 5s", err.Error())
}

func TestExceededError_Exposes_Method_And_RetryAfter(t *testing.T) {
	err := fmt.Errorf("fetching block: %w", NewExceededError("getBlock", 30*time.Second))

	exceeded, ok := errors.AsType[*ExceededError](err)

	assert.True(t, ok)
	assert.Equal(t, "getBlock", exceeded.Method)
	assert.Equal(t, 30*time.Second, exceeded.RetryAfter) // what the caller waits before retrying the same call
}

func TestIsExceededError(t *testing.T) {
	assert.True(t, IsExceededError(NewExceededError("getBlock", time.Second)))
	assert.True(t, IsExceededError(fmt.Errorf("fetching block: %w", NewExceededError("getBlock", time.Second))))
	assert.False(t, IsExceededError(errors.New("some other error")))
	assert.False(t, IsExceededError(nil))
}
