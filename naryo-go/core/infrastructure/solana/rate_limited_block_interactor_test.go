//go:build test

package solana

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/ratelimit"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

type allowAnswer struct {
	allowed    bool
	retryAfter time.Duration
}

type notifyCall struct {
	method  string
	resetAt *time.Time
}

// scriptedLimiter answers Allow from a queue (allowed once the queue is empty)
// and records every call.
type scriptedLimiter struct {
	answers     []allowAnswer
	allowCalls  []string
	notifyCalls []notifyCall
}

func (l *scriptedLimiter) Allow(_ context.Context, method string) (bool, time.Duration) {
	l.allowCalls = append(l.allowCalls, method)
	if len(l.answers) == 0 {
		return true, 0
	}
	answer := l.answers[0]
	l.answers = l.answers[1:]
	return answer.allowed, answer.retryAfter
}

func (l *scriptedLimiter) NotifyExceeded(_ context.Context, method string, resetAt *time.Time) {
	l.notifyCalls = append(l.notifyCalls, notifyCall{method: method, resetAt: resetAt})
}

// scriptedBlockInteractor returns errs in order (nil once exhausted) and
// counts its calls per method.
type scriptedBlockInteractor struct {
	errs  []error
	calls map[string]int
}

func (s *scriptedBlockInteractor) next(method string) error {
	if s.calls == nil {
		s.calls = map[string]int{}
	}
	s.calls[method]++
	if len(s.errs) == 0 {
		return nil
	}
	err := s.errs[0]
	s.errs = s.errs[1:]
	return err
}

func (s *scriptedBlockInteractor) Type() interactor.Type { return interactor.TypeBlock }

func (s *scriptedBlockInteractor) GetBlock(_ context.Context, slot uint64) (block.Block, error) {
	if err := s.next(methodGetBlock); err != nil {
		return nil, err
	}
	return &block.SolanaBlock{Slot: slot}, nil
}

func (s *scriptedBlockInteractor) GetCurrentBlockNumber(_ context.Context) (uint64, error) {
	if err := s.next(methodGetSlot); err != nil {
		return 0, err
	}
	return 42, nil
}

func (s *scriptedBlockInteractor) GetBlocks(_ context.Context, startSlot, endSlot uint64) ([]uint64, error) {
	if err := s.next(methodGetBlocks); err != nil {
		return nil, err
	}
	return []uint64{startSlot, endSlot}, nil
}

var testNow = time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)

type rateLimitedFixture struct {
	interactor *RateLimitedBlockInteractor
	inner      *scriptedBlockInteractor
	limiter    *scriptedLimiter
	waits      []time.Duration
}

func newRateLimitedFixture(t *testing.T, header string, format common.RetryAfterHeaderFormat, multiplier float64) *rateLimitedFixture {
	t.Helper()
	config, err := common.NewRateLimitConfiguration(header, format, multiplier, nil)
	require.NoError(t, err)
	f := &rateLimitedFixture{inner: &scriptedBlockInteractor{}, limiter: &scriptedLimiter{}}
	f.interactor, err = NewRateLimitedBlockInteractor(f.inner, f.limiter, config)
	require.NoError(t, err)
	f.interactor.now = func() time.Time { return testNow }
	f.interactor.wait = func(_ context.Context, d time.Duration) error {
		f.waits = append(f.waits, d)
		return nil
	}
	return f
}

func tooManyRequests(method string, header http.Header) error {
	return &TooManyRequestsError{Method: method, Header: header}
}

func TestNewRateLimitedBlockInteractor_Validation(t *testing.T) {
	config, err := common.NewRateLimitConfiguration("", "", 0, nil)
	require.NoError(t, err)
	inner := &scriptedBlockInteractor{}
	limiter := &scriptedLimiter{}

	_, err = NewRateLimitedBlockInteractor(nil, limiter, config)
	assert.ErrorIs(t, err, domainerrors.ErrValidation)
	_, err = NewRateLimitedBlockInteractor(inner, nil, config)
	assert.ErrorIs(t, err, domainerrors.ErrValidation)
	_, err = NewRateLimitedBlockInteractor(inner, limiter, nil)
	assert.ErrorIs(t, err, domainerrors.ErrValidation)
}

func TestRateLimitedBlockInteractor_Allowed_Calls_Through_With_The_Method_Name(t *testing.T) {
	f := newRateLimitedFixture(t, "", "", 0)
	ctx := context.Background()

	slot, err := f.interactor.GetCurrentBlockNumber(ctx)
	require.NoError(t, err)
	assert.Equal(t, uint64(42), slot)
	b, err := f.interactor.GetBlock(ctx, 7)
	require.NoError(t, err)
	assert.Equal(t, uint64(7), b.Number())
	slots, err := f.interactor.GetBlocks(ctx, 1, 3)
	require.NoError(t, err)
	assert.Equal(t, []uint64{1, 3}, slots)

	assert.Equal(t, []string{"getSlot", "getBlock", "getBlocks"}, f.limiter.allowCalls)
	assert.Equal(t, map[string]int{"getSlot": 1, "getBlock": 1, "getBlocks": 1}, f.inner.calls)
	assert.Empty(t, f.waits)
	assert.Equal(t, interactor.TypeBlock, f.interactor.Type())
}

func TestRateLimitedBlockInteractor_Passes_Other_Errors_Through(t *testing.T) {
	f := newRateLimitedFixture(t, "Retry-After", "", 0)
	boom := errors.New("boom")
	f.inner.errs = []error{boom}

	_, err := f.interactor.GetBlock(context.Background(), 7)

	assert.Same(t, boom, err)
	assert.Empty(t, f.limiter.notifyCalls)
	assert.Equal(t, 1, f.inner.calls["getBlock"])
}

func TestRateLimitedBlockInteractor_Rejected_Waits_RetryAfter_Then_Calls(t *testing.T) {
	f := newRateLimitedFixture(t, "", "", 0)
	f.limiter.answers = []allowAnswer{{false, 2 * time.Second}, {false, time.Second}}

	_, err := f.interactor.GetBlock(context.Background(), 7)

	require.NoError(t, err)
	assert.Equal(t, []time.Duration{2 * time.Second, time.Second}, f.waits)
	assert.Equal(t, 1, f.inner.calls["getBlock"], "a rejected call is never sent")
}

func TestRateLimitedBlockInteractor_Cancelled_While_Waiting(t *testing.T) {
	f := newRateLimitedFixture(t, "", "", 0)
	f.interactor.wait = waitFor
	f.limiter.answers = []allowAnswer{{false, time.Hour}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := f.interactor.GetCurrentBlockNumber(ctx)

	assert.ErrorIs(t, err, context.Canceled)
	assert.Zero(t, f.inner.calls["getSlot"])
}

func TestRateLimitedBlockInteractor_429_With_Seconds_Header_Waits_Until_Reset(t *testing.T) {
	f := newRateLimitedFixture(t, "Retry-After", common.RetryAfterHeaderFormatSeconds, 1.5)
	f.inner.errs = []error{tooManyRequests(methodGetBlock, http.Header{"Retry-After": []string{"10"}})}

	b, err := f.interactor.GetBlock(context.Background(), 7)

	require.NoError(t, err)
	assert.Equal(t, uint64(7), b.Number())
	require.Len(t, f.limiter.notifyCalls, 1)
	assert.Equal(t, "getBlock", f.limiter.notifyCalls[0].method)
	require.NotNil(t, f.limiter.notifyCalls[0].resetAt)
	assert.Equal(t, testNow.Add(15*time.Second), *f.limiter.notifyCalls[0].resetAt)
	assert.Equal(t, []time.Duration{15 * time.Second}, f.waits)
	assert.Equal(t, 2, f.inner.calls["getBlock"], "the same call is retried")
}

func TestRateLimitedBlockInteractor_429_With_Unix_Timestamp_Header(t *testing.T) {
	f := newRateLimitedFixture(t, "X-RateLimit-Reset", common.RetryAfterHeaderFormatUnixTimestamp, 0)
	reset := testNow.Add(30 * time.Second)
	f.inner.errs = []error{tooManyRequests(methodGetSlot, http.Header{"X-Ratelimit-Reset": []string{strconv.FormatInt(reset.Unix(), 10)}})}

	_, err := f.interactor.GetCurrentBlockNumber(context.Background())

	require.NoError(t, err)
	require.Len(t, f.limiter.notifyCalls, 1)
	assert.Equal(t, reset, *f.limiter.notifyCalls[0].resetAt)
	assert.Equal(t, []time.Duration{30 * time.Second}, f.waits)
}

func TestRateLimitedBlockInteractor_429_Without_Header_Waits_For_The_Drained_Bucket(t *testing.T) {
	f := newRateLimitedFixture(t, "", "", 0)
	f.inner.errs = []error{tooManyRequests(methodGetBlocks, http.Header{})}
	// Allow before the call, then the drained bucket rejects twice (the check
	// after the 429 and the loop's own check, which waits), then allows
	f.limiter.answers = []allowAnswer{{true, 0}, {false, time.Second}, {false, time.Second}}

	_, err := f.interactor.GetBlocks(context.Background(), 1, 3)

	require.NoError(t, err)
	require.Len(t, f.limiter.notifyCalls, 1)
	assert.Nil(t, f.limiter.notifyCalls[0].resetAt)
	assert.Equal(t, []time.Duration{time.Second}, f.waits, "waits once, for the drained bucket")
	assert.Equal(t, 2, f.inner.calls["getBlocks"])
}

func TestRateLimitedBlockInteractor_429_With_Nothing_To_Wait_On_Is_Returned(t *testing.T) {
	f := newRateLimitedFixture(t, "", "", 0)
	tooMany := tooManyRequests(methodGetBlock, http.Header{})
	f.inner.errs = []error{tooMany}

	_, err := f.interactor.GetBlock(context.Background(), 7)

	assert.Same(t, tooMany, err)
	assert.Len(t, f.limiter.notifyCalls, 1)
	assert.Empty(t, f.waits)
	assert.Equal(t, 1, f.inner.calls["getBlock"])
}

func TestRateLimitedBlockInteractor_ResetAt(t *testing.T) {
	past := strconv.FormatInt(testNow.Add(-time.Second).Unix(), 10)
	tests := []struct {
		name   string
		header string
		format common.RetryAfterHeaderFormat
		value  string
		want   *time.Duration
	}{
		{name: "seconds", header: "Retry-After", format: common.RetryAfterHeaderFormatSeconds, value: "2.5", want: new(2500 * time.Millisecond)},
		{name: "no header configured", header: "", format: common.RetryAfterHeaderFormatSeconds, value: "10"},
		{name: "missing value", header: "Retry-After", format: common.RetryAfterHeaderFormatSeconds},
		{name: "garbage", header: "Retry-After", format: common.RetryAfterHeaderFormatSeconds, value: "soon"},
		{name: "zero seconds", header: "Retry-After", format: common.RetryAfterHeaderFormatSeconds, value: "0"},
		{name: "negative seconds", header: "Retry-After", format: common.RetryAfterHeaderFormatSeconds, value: "-3"},
		{name: "past timestamp", header: "Retry-After", format: common.RetryAfterHeaderFormatUnixTimestamp, value: past},
		{name: "fractional timestamp", header: "Retry-After", format: common.RetryAfterHeaderFormatUnixTimestamp, value: "1.5"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newRateLimitedFixture(t, tt.header, tt.format, 0)
			header := http.Header{}
			if tt.value != "" {
				header.Set("Retry-After", tt.value)
			}

			resetAt := f.interactor.resetAt(header, testNow)

			if tt.want == nil {
				assert.Nil(t, resetAt)
				return
			}
			require.NotNil(t, resetAt)
			assert.Equal(t, testNow.Add(*tt.want), *resetAt)
		})
	}
}

func TestRateLimitedBlockInteractor_With_Real_Limiter_Waits_For_The_Bucket(t *testing.T) {
	bucket, err := common.NewRateLimitBucket("BLOCKS", 1, []string{"getBlock"}, false)
	require.NoError(t, err)
	config, err := common.NewRateLimitConfiguration("", "", 0, []common.RateLimitBucket{bucket})
	require.NoError(t, err)
	inner := &scriptedBlockInteractor{}
	r, err := NewRateLimitedBlockInteractor(inner, ratelimit.NewLimiter(config), config)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	var waited time.Duration
	r.wait = func(_ context.Context, d time.Duration) error {
		waited = d
		cancel() // stop instead of sleeping for the bucket's refill
		return ctx.Err()
	}

	_, err = r.GetBlock(ctx, 1)
	require.NoError(t, err)
	_, err = r.GetBlock(ctx, 2)

	assert.ErrorIs(t, err, context.Canceled)
	assert.Positive(t, waited, "1 request per minute: the second call has to wait")
	assert.Equal(t, 1, inner.calls["getBlock"])
}

func TestRateLimitedBlockInteractor_Cancelled_While_Waiting_For_The_Reset(t *testing.T) {
	f := newRateLimitedFixture(t, "Retry-After", common.RetryAfterHeaderFormatSeconds, 0)
	f.inner.errs = []error{tooManyRequests(methodGetBlock, http.Header{"Retry-After": []string{"10"}})}
	f.interactor.wait = func(_ context.Context, d time.Duration) error {
		f.waits = append(f.waits, d)
		return context.Canceled
	}

	_, err := f.interactor.GetBlock(context.Background(), 7)

	assert.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, []time.Duration{10 * time.Second}, f.waits)
	assert.Equal(t, 1, f.inner.calls["getBlock"], "the call isn't retried once the context is done")
}

func TestWaitFor(t *testing.T) {
	t.Run("elapses", func(t *testing.T) {
		assert.NoError(t, waitFor(context.Background(), time.Millisecond))
	})
	t.Run("no wait", func(t *testing.T) {
		assert.NoError(t, waitFor(context.Background(), 0))
		assert.NoError(t, waitFor(context.Background(), -time.Second))
	})
	t.Run("cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		assert.ErrorIs(t, waitFor(ctx, time.Hour), context.Canceled)
		assert.ErrorIs(t, waitFor(ctx, 0), context.Canceled)
	})
}
