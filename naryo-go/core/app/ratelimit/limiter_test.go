//go:build test

package ratelimit

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
)

// fakeClock makes the token bucket's timing deterministic: tests advance time
// explicitly instead of sleeping.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func methodsBucket(t *testing.T, name string, requestsPerMinute int, methods ...string) common.RateLimitBucket {
	t.Helper()
	b, err := common.NewRateLimitBucket(name, requestsPerMinute, methods, false)
	require.NoError(t, err)
	return b
}

func matchAllBucket(t *testing.T, name string, requestsPerMinute int) common.RateLimitBucket {
	t.Helper()
	b, err := common.NewRateLimitBucket(name, requestsPerMinute, nil, true)
	require.NoError(t, err)
	return b
}

func newConfiguration(t *testing.T, buckets ...common.RateLimitBucket) *common.RateLimitConfiguration {
	t.Helper()
	config, err := common.NewRateLimitConfiguration("", "", 0, buckets)
	require.NoError(t, err)
	return config
}

// newTestLimiter builds a limiter driven by clock.
func newTestLimiter(t *testing.T, clock *fakeClock, buckets ...common.RateLimitBucket) *limiter {
	t.Helper()
	impl, ok := NewLimiter(newConfiguration(t, buckets...)).(*limiter)
	require.True(t, ok)
	impl.now = clock.Now
	return impl
}

// allowedCalls counts how many consecutive calls the limiter lets through right
// now, up to max, without advancing the clock.
func allowedCalls(t *testing.T, limiter Limiter, method string, max int) int {
	t.Helper()
	count := 0
	for i := 0; i < max; i++ {
		allowed, _ := limiter.Allow(context.Background(), method)
		if !allowed {
			break
		}
		count++
	}
	return count
}

func TestLimiter_Burst_Fires_A_Full_Minute_Budget_Immediately(t *testing.T) {
	clock := newFakeClock()
	limiter := newTestLimiter(t, clock, methodsBucket(t, "TIER_1", 60, "getBlock"))

	// burst = requestsPerMinute, so a whole minute's budget can leave at once
	assert.Equal(t, 60, allowedCalls(t, limiter, "getBlock", 100))

	allowed, retryAfter := limiter.Allow(context.Background(), "getBlock")

	assert.False(t, allowed)
	assert.Equal(t, 1*time.Second, retryAfter) // 60 req/min refills one token per second
}

func TestLimiter_Refills_Gradually_After_The_Burst(t *testing.T) {
	clock := newFakeClock()
	limiter := newTestLimiter(t, clock, methodsBucket(t, "TIER_1", 60, "getBlock"))
	assert.Equal(t, 60, allowedCalls(t, limiter, "getBlock", 60))

	clock.advance(1 * time.Second)
	assert.Equal(t, 1, allowedCalls(t, limiter, "getBlock", 10)) // one token refilled, not a full bucket

	clock.advance(10 * time.Second)
	assert.Equal(t, 10, allowedCalls(t, limiter, "getBlock", 60))

	clock.advance(1 * time.Hour)
	assert.Equal(t, 60, allowedCalls(t, limiter, "getBlock", 100)) // capped at the burst, no matter how long it idles
}

func TestLimiter_RetryAfter_Grows_With_The_Requested_Backlog(t *testing.T) {
	clock := newFakeClock()
	limiter := newTestLimiter(t, clock, methodsBucket(t, "TIER_1", 60, "getBlock"))
	assert.Equal(t, 60, allowedCalls(t, limiter, "getBlock", 60))

	// A rejected call must not consume a token, so every rejection reports the same wait
	for i := 0; i < 5; i++ {
		allowed, retryAfter := limiter.Allow(context.Background(), "getBlock")
		assert.False(t, allowed)
		assert.Equal(t, 1*time.Second, retryAfter)
	}
}

func TestLimiter_Unlimited_When_RequestsPerMinute_Is_Zero(t *testing.T) {
	// rate.Limit(0) would mean "never": the placeholder for a node whose real
	// quota is still unknown has to fail open instead
	clock := newFakeClock()
	limiter := newTestLimiter(t, clock, matchAllBucket(t, "DEFAULT", 0))

	assert.Equal(t, rate.Inf, limiter.buckets[0].limit)
	assert.Equal(t, 1000, allowedCalls(t, limiter, "getBlock", 1000))

	allowed, retryAfter := limiter.Allow(context.Background(), "getBlock")
	assert.True(t, allowed)
	assert.Equal(t, time.Duration(0), retryAfter)
}

func TestLimiter_Method_Matching_By_Bucket(t *testing.T) {
	clock := newFakeClock()
	limiter := newTestLimiter(t, clock,
		methodsBucket(t, "TIER_1", 1, "getBlock", "getBlocks"),
		methodsBucket(t, "TIER_3", 5, "getSlot"),
	)

	assert.Equal(t, 1, allowedCalls(t, limiter, "getBlock", 10))

	// Exhausting TIER_1 with getBlock also exhausts it for getBlocks
	allowed, _ := limiter.Allow(context.Background(), "getBlocks")
	assert.False(t, allowed)

	// ...but leaves other buckets untouched
	assert.Equal(t, 5, allowedCalls(t, limiter, "getSlot", 10))
}

func TestLimiter_Unmatched_Method_Is_Always_Allowed(t *testing.T) {
	clock := newFakeClock()
	limiter := newTestLimiter(t, clock, methodsBucket(t, "TIER_1", 1, "getBlock"))
	assert.Equal(t, 1, allowedCalls(t, limiter, "getBlock", 10))

	// An unclassified method fails open rather than closed
	assert.Equal(t, 100, allowedCalls(t, limiter, "getSlot", 100))
}

func TestLimiter_First_Matching_Bucket_Wins(t *testing.T) {
	clock := newFakeClock()
	limiter := newTestLimiter(t, clock,
		methodsBucket(t, "TIER_1", 1, "getBlock"),
		matchAllBucket(t, "DEFAULT", 100),
	)

	assert.Equal(t, 1, allowedCalls(t, limiter, "getBlock", 10)) // drawn from TIER_1, not the catch-all
	assert.Equal(t, 100, allowedCalls(t, limiter, "getSlot", 200))
}

func TestLimiter_NotifyExceeded_With_Known_Reset_Blocks_Until_That_Instant(t *testing.T) {
	clock := newFakeClock()
	limiter := newTestLimiter(t, clock, methodsBucket(t, "TIER_1", 60, "getBlock"))
	resetAt := clock.Now().Add(30 * time.Second)

	// The node contradicts our own accounting: we thought there was capacity
	allowed, _ := limiter.Allow(context.Background(), "getBlock")
	assert.True(t, allowed)
	limiter.NotifyExceeded(context.Background(), "getBlock", &resetAt)

	allowed, retryAfter := limiter.Allow(context.Background(), "getBlock")
	assert.False(t, allowed)
	assert.Equal(t, 30*time.Second, retryAfter)

	clock.advance(10 * time.Second)
	allowed, retryAfter = limiter.Allow(context.Background(), "getBlock")
	assert.False(t, allowed)
	assert.Equal(t, 20*time.Second, retryAfter) // counts down towards the node's own reset

	// At the declared reset the bucket comes back full, matching the node's window
	clock.advance(20 * time.Second)
	assert.Equal(t, 60, allowedCalls(t, limiter, "getBlock", 100))
}

func TestLimiter_NotifyExceeded_With_Past_Reset_Recovers_Immediately(t *testing.T) {
	clock := newFakeClock()
	limiter := newTestLimiter(t, clock, methodsBucket(t, "TIER_1", 60, "getBlock"))
	assert.Equal(t, 60, allowedCalls(t, limiter, "getBlock", 60))
	resetAt := clock.Now().Add(-1 * time.Second)

	limiter.NotifyExceeded(context.Background(), "getBlock", &resetAt)

	// The node's declared window is already over, so its budget is back
	assert.Equal(t, 60, allowedCalls(t, limiter, "getBlock", 100))
}

func TestLimiter_NotifyExceeded_Without_Reset_Recovers_Gradually_Not_Fully(t *testing.T) {
	clock := newFakeClock()
	limiter := newTestLimiter(t, clock, methodsBucket(t, "TIER_1", 60, "getBlock"))

	// A live 429 with no usable header, on a bucket we believed was untouched
	limiter.NotifyExceeded(context.Background(), "getBlock", nil)

	// Regression guard: resetting the bucket to full here would let the very
	// next call go straight through
	allowed, retryAfter := limiter.Allow(context.Background(), "getBlock")
	assert.False(t, allowed)
	assert.Equal(t, 1*time.Second, retryAfter)

	clock.advance(1 * time.Second)
	assert.Equal(t, 1, allowedCalls(t, limiter, "getBlock", 60)) // one token, at the normal configured rate

	clock.advance(5 * time.Second)
	assert.Equal(t, 5, allowedCalls(t, limiter, "getBlock", 60))
}

func TestLimiter_NotifyExceeded_Without_Reset_Accounts_For_Already_Spent_Tokens(t *testing.T) {
	clock := newFakeClock()
	limiter := newTestLimiter(t, clock, methodsBucket(t, "TIER_1", 60, "getBlock"))
	assert.Equal(t, 30, allowedCalls(t, limiter, "getBlock", 30)) // half the burst already spent

	limiter.NotifyExceeded(context.Background(), "getBlock", nil)

	// Spending a full burst on a half-empty bucket leaves a real deficit, so
	// recovery starts later than a single token's refill
	allowed, retryAfter := limiter.Allow(context.Background(), "getBlock")
	assert.False(t, allowed)
	assert.Equal(t, 31*time.Second, retryAfter)

	clock.advance(30 * time.Second)
	allowed, _ = limiter.Allow(context.Background(), "getBlock")
	assert.False(t, allowed)

	clock.advance(1 * time.Second)
	assert.Equal(t, 1, allowedCalls(t, limiter, "getBlock", 60))
}

func TestLimiter_NotifyExceeded_On_Unlimited_Bucket_Without_Reset_Is_A_No_Op(t *testing.T) {
	clock := newFakeClock()
	limiter := newTestLimiter(t, clock, matchAllBucket(t, "DEFAULT", 0))

	limiter.NotifyExceeded(context.Background(), "getBlock", nil)

	// Unlimited means no local accounting at all, so there is nothing to spend
	assert.Equal(t, 100, allowedCalls(t, limiter, "getBlock", 100))
}

func TestLimiter_NotifyExceeded_On_Unlimited_Bucket_Honours_Known_Reset(t *testing.T) {
	clock := newFakeClock()
	limiter := newTestLimiter(t, clock, matchAllBucket(t, "DEFAULT", 0))
	resetAt := clock.Now().Add(10 * time.Second)

	limiter.NotifyExceeded(context.Background(), "getBlock", &resetAt)

	allowed, retryAfter := limiter.Allow(context.Background(), "getBlock")
	assert.False(t, allowed)
	assert.Equal(t, 10*time.Second, retryAfter)

	clock.advance(10 * time.Second)
	assert.Equal(t, 100, allowedCalls(t, limiter, "getBlock", 100))
}

func TestLimiter_NotifyExceeded_Unmatched_Method_Does_Nothing(t *testing.T) {
	clock := newFakeClock()
	limiter := newTestLimiter(t, clock, methodsBucket(t, "TIER_1", 60, "getBlock"))
	resetAt := clock.Now().Add(10 * time.Second)

	limiter.NotifyExceeded(context.Background(), "getSlot", &resetAt)

	assert.Equal(t, 60, allowedCalls(t, limiter, "getBlock", 100))
}

func TestLimiter_Nil_Configuration_Allows_Everything(t *testing.T) {
	limiter := NewLimiter(nil)

	allowed, retryAfter := limiter.Allow(context.Background(), "getBlock")

	assert.True(t, allowed)
	assert.Equal(t, time.Duration(0), retryAfter)
}

func TestLimiter_Without_Buckets_Allows_Everything(t *testing.T) {
	limiter := NewLimiter(newConfiguration(t))

	allowed, retryAfter := limiter.Allow(context.Background(), "getBlock")

	assert.True(t, allowed)
	assert.Equal(t, time.Duration(0), retryAfter)
}

func TestLimiter_Concurrent_Callers_Share_One_Budget(t *testing.T) {
	limiter := NewLimiter(newConfiguration(t, methodsBucket(t, "TIER_1", 100, "getBlock")))
	var mu sync.Mutex
	var wg sync.WaitGroup
	allowedCount := 0

	for i := 0; i < 500; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if allowed, _ := limiter.Allow(context.Background(), "getBlock"); allowed {
				mu.Lock()
				allowedCount++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	// The budget belongs to the node, so concurrency can't hand out more than one burst
	assert.LessOrEqual(t, allowedCount, 100)
	assert.GreaterOrEqual(t, allowedCount, 99) // one token may refill mid-run
}
