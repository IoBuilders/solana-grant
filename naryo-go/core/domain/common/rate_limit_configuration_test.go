//go:build test

package common

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

func TestRetryAfterHeaderFormat_IsValid(t *testing.T) {
	assert.True(t, RetryAfterHeaderFormatSeconds.IsValid())
	assert.True(t, RetryAfterHeaderFormatUnixTimestamp.IsValid())
	assert.False(t, RetryAfterHeaderFormat("minutes").IsValid())
	assert.False(t, RetryAfterHeaderFormat("").IsValid())
}

func TestNewRateLimitBucket(t *testing.T) {
	tests := []struct {
		name              string
		bucketName        string
		requestsPerMinute int
		methods           []string
		matchAll          bool
		wantErr           bool
	}{
		{name: "methods", bucketName: "TIER_1", requestsPerMinute: 60, methods: []string{"getBlock", "getSlot"}},
		{name: "match all", bucketName: "DEFAULT", requestsPerMinute: 600, matchAll: true},
		{name: "zero is unlimited", bucketName: "DEFAULT", requestsPerMinute: 0, matchAll: true},
		{name: "empty name", bucketName: "", requestsPerMinute: 60, matchAll: true, wantErr: true},
		{name: "negative requests per minute", bucketName: "DEFAULT", requestsPerMinute: -1, matchAll: true, wantErr: true},
		{name: "neither methods nor match all", bucketName: "DEFAULT", requestsPerMinute: 60, wantErr: true},
		{name: "empty methods and no match all", bucketName: "DEFAULT", requestsPerMinute: 60, methods: []string{}, wantErr: true},
		{name: "both methods and match all", bucketName: "DEFAULT", requestsPerMinute: 60, methods: []string{"getBlock"}, matchAll: true, wantErr: true},
		{name: "empty method", bucketName: "TIER_1", requestsPerMinute: 60, methods: []string{"getBlock", ""}, wantErr: true},
		{name: "duplicate method", bucketName: "TIER_1", requestsPerMinute: 60, methods: []string{"getBlock", "getBlock"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := NewRateLimitBucket(tt.bucketName, tt.requestsPerMinute, tt.methods, tt.matchAll)

			if tt.wantErr {
				require.ErrorIs(t, err, domainerrors.ErrValidation)
				assert.Equal(t, RateLimitBucket{}, b)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.bucketName, b.Name())
			assert.Equal(t, tt.requestsPerMinute, b.RequestsPerMinute())
			assert.Equal(t, tt.matchAll, b.MatchAll())
			if len(tt.methods) > 0 {
				assert.Equal(t, tt.methods, b.Methods())
			} else {
				assert.Empty(t, b.Methods())
			}
		})
	}
}

func TestRateLimitBucket_Methods_Are_Copied(t *testing.T) {
	methods := []string{"getBlock"}
	b, err := NewRateLimitBucket("TIER_1", 60, methods, false)
	require.NoError(t, err)

	methods[0] = "getSlot"           // the caller's slice
	b.Methods()[0] = "getSignatures" // the returned slice

	assert.Equal(t, []string{"getBlock"}, b.Methods())
}

func TestNewRateLimitConfiguration(t *testing.T) {
	tier := func(name string, methods ...string) RateLimitBucket {
		b, err := NewRateLimitBucket(name, 100, methods, false)
		require.NoError(t, err)
		return b
	}
	matchAll, err := NewRateLimitBucket("DEFAULT", 0, nil, true)
	require.NoError(t, err)

	tests := []struct {
		name       string
		header     string
		format     RetryAfterHeaderFormat
		multiplier float64
		buckets    []RateLimitBucket
		wantErr    string
	}{
		{name: "tiers", buckets: []RateLimitBucket{tier("T1", "getBlock"), tier("T2", "getSlot")}},
		{name: "tiers with a trailing catch-all", buckets: []RateLimitBucket{tier("T1", "getBlock"), matchAll}},
		{name: "header with unix timestamps", header: "X-RateLimit-Reset", format: RetryAfterHeaderFormatUnixTimestamp, buckets: []RateLimitBucket{matchAll}},
		{name: "multiplier stretching the wait", multiplier: 1.5, buckets: []RateLimitBucket{matchAll}},
		{name: "no buckets limits nothing", header: "Retry-After"},
		{name: "unknown format with a header", header: "Retry-After", format: "minutes", wantErr: "RetryAfterHeaderFormat"},
		{name: "unknown format without a header", format: "minutes", wantErr: "RetryAfterHeaderFormat"},
		{name: "multiplier shrinking the wait", multiplier: 0.9, wantErr: "RetryAfterMultiplier"},
		{name: "negative multiplier", multiplier: -1, wantErr: "RetryAfterMultiplier"},
		{name: "NaN multiplier", multiplier: math.NaN(), wantErr: "RetryAfterMultiplier"},
		{name: "infinite multiplier", multiplier: math.Inf(1), wantErr: "RetryAfterMultiplier"},
		{name: "duplicated bucket", buckets: []RateLimitBucket{tier("T1", "getBlock"), tier("T1", "getSlot")}, wantErr: "bucket T1 is duplicated"},
		{name: "method in two buckets", buckets: []RateLimitBucket{tier("T1", "getBlock"), tier("T2", "getBlock")}, wantErr: "method getBlock is in buckets T1 and T2"},
		{name: "catch-all shadowing later buckets", buckets: []RateLimitBucket{matchAll, tier("T1", "getBlock")}, wantErr: "must be the last one"},
		{name: "bucket not built with its constructor", buckets: []RateLimitBucket{{}}, wantErr: "Name of RateLimitBucket"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := NewRateLimitConfiguration(tt.header, tt.format, tt.multiplier, tt.buckets)

			if tt.wantErr != "" {
				require.ErrorIs(t, err, domainerrors.ErrValidation)
				assert.ErrorContains(t, err, tt.wantErr)
				assert.Nil(t, c)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.header, c.RetryAfterHeader())
			assert.Equal(t, len(tt.buckets), len(c.Buckets()))
		})
	}
}

func TestNewRateLimitConfiguration_Defaults(t *testing.T) {
	c, err := NewRateLimitConfiguration("", "", 0, nil)
	require.NoError(t, err)

	assert.Equal(t, RetryAfterHeaderFormatSeconds, c.RetryAfterHeaderFormat())
	assert.Equal(t, 1.0, c.RetryAfterMultiplier())
	assert.Empty(t, c.Buckets())
}

func TestNewRateLimitConfiguration_Keeps_Explicit_Values(t *testing.T) {
	b, err := NewRateLimitBucket("DEFAULT", 600, nil, true)
	require.NoError(t, err)

	c, err := NewRateLimitConfiguration("X-RateLimit-Reset", RetryAfterHeaderFormatUnixTimestamp, 1.2, []RateLimitBucket{b})
	require.NoError(t, err)

	assert.Equal(t, "X-RateLimit-Reset", c.RetryAfterHeader())
	assert.Equal(t, RetryAfterHeaderFormatUnixTimestamp, c.RetryAfterHeaderFormat())
	assert.Equal(t, 1.2, c.RetryAfterMultiplier())
	assert.Equal(t, []RateLimitBucket{b}, c.Buckets())
}

func TestRateLimitConfiguration_Buckets_Are_Copied(t *testing.T) {
	b, err := NewRateLimitBucket("DEFAULT", 600, nil, true)
	require.NoError(t, err)
	buckets := []RateLimitBucket{b}
	c, err := NewRateLimitConfiguration("", "", 0, buckets)
	require.NoError(t, err)

	buckets[0] = RateLimitBucket{}     // the caller's slice
	c.Buckets()[0] = RateLimitBucket{} // the returned slice

	assert.Equal(t, []RateLimitBucket{b}, c.Buckets())
}

func TestRateLimitConfiguration_ZeroValue_Reports_Defaults(t *testing.T) {
	c := &RateLimitConfiguration{}

	assert.Equal(t, RetryAfterHeaderFormatSeconds, c.RetryAfterHeaderFormat())
	assert.Equal(t, 1.0, c.RetryAfterMultiplier())
	assert.Empty(t, c.RetryAfterHeader())
	assert.Empty(t, c.Buckets())
}
