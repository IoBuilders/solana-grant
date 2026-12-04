package ratelimit

import (
	"context"
	"fmt"
	"time"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
)

// Limiter checks outbound calls against a connection's rate-limit buckets.
// The first bucket whose methods match a call applies to it; a method matching
// no bucket is always allowed.
type Limiter interface {
	// Allow reports whether a call to a method may be sent now and, if not, how
	// long until capacity is available. A rejected call consumes no token.
	Allow(ctx context.Context, method string) (allowed bool, retryAfter time.Duration)
	// NotifyExceeded reports that the provider rejected a call to a method for
	// exceeding its rate limit. With resetAt the bucket is blocked until that
	// instant and then comes back full; without it, the bucket's burst is drained
	// so it recovers gradually at its configured rate.
	NotifyExceeded(ctx context.Context, method string, resetAt *time.Time)
}

var _ Limiter = (*limiter)(nil)

type limiter struct {
	buckets []*bucket
	now     func() time.Time
}

// NewLimiter builds a Limiter from config's buckets, checked in their order.
// A nil config, or one without buckets, allows every call. Its retry-after
// header, format and multiplier aren't read here: the RPC client uses them to
// decode a 429 before calling NotifyExceeded (see
// solana.RateLimitedBlockInteractor).
func NewLimiter(config *common.RateLimitConfiguration) Limiter {
	l := &limiter{now: time.Now}
	if config == nil {
		return l
	}
	for _, b := range config.Buckets() {
		l.buckets = append(l.buckets, newBucket(b))
	}
	return l
}

func (l *limiter) Allow(ctx context.Context, method string) (allowed bool, retryAfter time.Duration) {
	b := l.bucketFor(method)
	if b == nil {
		return true, 0
	}

	allowed, retryAfter = b.allow(l.now())
	if !allowed {
		logging.DebugWithCtx(ctx, fmt.Sprintf("rate limit bucket %s exhausted for method %s. Capacity in %v", b.name, method, retryAfter))
	}
	return allowed, retryAfter
}

func (l *limiter) NotifyExceeded(ctx context.Context, method string, resetAt *time.Time) {
	b := l.bucketFor(method)
	if b == nil {
		return
	}

	logging.WarnWithCtx(ctx, fmt.Sprintf("node reported rate limit exceeded for method %s. Bucket %s blocked", method, b.name), "resetAt", resetAt)
	b.notifyExceeded(l.now(), resetAt)
}

func (l *limiter) bucketFor(method string) *bucket {
	for _, b := range l.buckets {
		if b.matcher.matches(method) {
			return b
		}
	}
	return nil
}
