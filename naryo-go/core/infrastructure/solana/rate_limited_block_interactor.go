package solana

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/ratelimit"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

// RateLimitedBlockInteractor applies a connection's rate limit to the RPC
// calls of the BlockInteractor it wraps. Each call is checked against the
// limiter first and, while its bucket has no capacity, waits until it has.
// A 429 from the node is reported to the limiter: when the configured
// retry-after header says when the limit resets, the call waits until then,
// and otherwise it waits while the drained bucket refills. Either way the same
// call is retried, so a rate-limit wait never counts as a caller's retry
// attempt. A 429 that leaves nothing to wait on (an unlimited or unmatched
// bucket, and no header) is returned as a normal error. A cancelled context
// ends any wait right away.
type RateLimitedBlockInteractor struct {
	inner                  interactor.BlockInteractor
	limiter                ratelimit.Limiter
	retryAfterHeader       string
	retryAfterHeaderFormat common.RetryAfterHeaderFormat
	retryAfterMultiplier   float64
	now                    func() time.Time
	wait                   func(ctx context.Context, d time.Duration) error
}

var _ interactor.BlockInteractor = (*RateLimitedBlockInteractor)(nil)

// NewRateLimitedBlockInteractor wraps inner with limiter. config is the
// connection's rate limit, and gives how a 429's retry-after header is read.
func NewRateLimitedBlockInteractor(inner interactor.BlockInteractor, limiter ratelimit.Limiter, config *common.RateLimitConfiguration) (*RateLimitedBlockInteractor, error) {
	if inner == nil {
		return nil, domainerrors.NewEmptyFieldError("Inner", "RateLimitedBlockInteractor")
	}
	if limiter == nil {
		return nil, domainerrors.NewEmptyFieldError("Limiter", "RateLimitedBlockInteractor")
	}
	if config == nil {
		return nil, domainerrors.NewEmptyFieldError("Config", "RateLimitedBlockInteractor")
	}
	return &RateLimitedBlockInteractor{
		inner:                  inner,
		limiter:                limiter,
		retryAfterHeader:       config.RetryAfterHeader(),
		retryAfterHeaderFormat: config.RetryAfterHeaderFormat(),
		retryAfterMultiplier:   config.RetryAfterMultiplier(),
		now:                    time.Now,
		wait:                   waitFor,
	}, nil
}

// Type returns the wrapped interactor's type.
func (r *RateLimitedBlockInteractor) Type() interactor.Type {
	return r.inner.Type()
}

func (r *RateLimitedBlockInteractor) GetBlock(ctx context.Context, slot uint64) (block.Block, error) {
	return callLimited(ctx, r, methodGetBlock, func() (block.Block, error) {
		return r.inner.GetBlock(ctx, slot)
	})
}

func (r *RateLimitedBlockInteractor) GetCurrentBlockNumber(ctx context.Context) (uint64, error) {
	return callLimited(ctx, r, methodGetSlot, func() (uint64, error) {
		return r.inner.GetCurrentBlockNumber(ctx)
	})
}

func (r *RateLimitedBlockInteractor) GetBlocks(ctx context.Context, startSlot, endSlot uint64) ([]uint64, error) {
	return callLimited(ctx, r, methodGetBlocks, func() ([]uint64, error) {
		return r.inner.GetBlocks(ctx, startSlot, endSlot)
	})
}

func callLimited[T any](ctx context.Context, r *RateLimitedBlockInteractor, method string, call func() (T, error)) (T, error) {
	var zero T
	for {
		if allowed, retryAfter := r.limiter.Allow(ctx, method); !allowed {
			if err := r.wait(ctx, retryAfter); err != nil {
				return zero, err
			}
			continue
		}

		result, err := call()
		tooManyRequests, ok := errors.AsType[*TooManyRequestsError](err)
		if !ok {
			return result, err
		}

		now := r.now()
		resetAt := r.resetAt(tooManyRequests.Header, now)
		r.limiter.NotifyExceeded(ctx, method, resetAt)
		if resetAt != nil {
			wait := resetAt.Sub(now)
			logging.DebugWithCtx(ctx, fmt.Sprintf("rate limited by the node for method %s. Retrying in %v", method, wait))
			if err := r.wait(ctx, wait); err != nil {
				return zero, err
			}
			continue
		}
		// Without a reset instant, only a drained bucket tells how long to wait.
		// A rejected Allow takes no token, so the loop's own check waits for it.
		if allowed, _ := r.limiter.Allow(ctx, method); !allowed {
			continue
		}
		return zero, err
	}
}

// resetAt decodes when the node's rate limit resets from its 429 response
// headers, stretched by the configured multiplier. It is nil when no header
// is configured, or its value is missing, unparsable or already past.
func (r *RateLimitedBlockInteractor) resetAt(header http.Header, now time.Time) *time.Time {
	if r.retryAfterHeader == "" {
		return nil
	}
	value := strings.TrimSpace(header.Get(r.retryAfterHeader))
	if value == "" {
		return nil
	}

	var resetAt time.Time
	switch r.retryAfterHeaderFormat {
	case common.RetryAfterHeaderFormatSeconds:
		seconds, err := strconv.ParseFloat(value, 64)
		if err != nil || seconds <= 0 {
			return nil
		}
		resetAt = now.Add(time.Duration(seconds * float64(time.Second)))
	case common.RetryAfterHeaderFormatUnixTimestamp:
		timestamp, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return nil
		}
		resetAt = time.Unix(timestamp, 0)
	default:
		return nil
	}

	if !resetAt.After(now) {
		return nil
	}
	// The node's reset instant is stretched by a safety margin, so the retry lands after its window really resets
	resetAt = now.Add(time.Duration(float64(resetAt.Sub(now)) * r.retryAfterMultiplier))
	return &resetAt
}

// waitFor blocks for d, or until ctx is done, whichever comes first.
func waitFor(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
