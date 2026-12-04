package common

import (
	"fmt"
	"math"
	"slices"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

const (
	rateLimitBucketEntity        = "RateLimitBucket"
	rateLimitConfigurationEntity = "RateLimitConfiguration"
	defaultRetryAfterMultiplier  = 1.0
)

// RetryAfterHeaderFormat is how the value of a provider's retry-after header
// is read: a number of seconds to wait, or the unix timestamp the limit
// resets at.
type RetryAfterHeaderFormat string

const (
	RetryAfterHeaderFormatSeconds       RetryAfterHeaderFormat = "seconds"
	RetryAfterHeaderFormatUnixTimestamp RetryAfterHeaderFormat = "unix-timestamp"
)

func (f RetryAfterHeaderFormat) IsValid() bool {
	switch f {
	case RetryAfterHeaderFormatSeconds, RetryAfterHeaderFormatUnixTimestamp:
		return true
	}
	return false
}

func (f RetryAfterHeaderFormat) String() string {
	return string(f)
}

// RateLimitBucket is a budget of requests per minute shared by the RPC methods
// it matches: an explicit list of methods, or every method (matchAll).
// RequestsPerMinute 0 means unlimited.
type RateLimitBucket struct {
	name              string
	requestsPerMinute int
	methods           []string
	matchAll          bool
}

// NewRateLimitBucket builds a validated RateLimitBucket. Exactly one of
// methods or matchAll must be given.
func NewRateLimitBucket(name string, requestsPerMinute int, methods []string, matchAll bool) (RateLimitBucket, error) {
	b := RateLimitBucket{
		name:              name,
		requestsPerMinute: requestsPerMinute,
		methods:           slices.Clone(methods),
		matchAll:          matchAll,
	}
	if err := b.validate(); err != nil {
		return RateLimitBucket{}, err
	}
	return b, nil
}

func (b RateLimitBucket) Name() string {
	return b.name
}

func (b RateLimitBucket) RequestsPerMinute() int {
	return b.requestsPerMinute
}

// Methods returns a copy of the methods the bucket matches; empty when it
// matches all of them.
func (b RateLimitBucket) Methods() []string {
	return slices.Clone(b.methods)
}

func (b RateLimitBucket) MatchAll() bool {
	return b.matchAll
}

func (b RateLimitBucket) validate() error {
	if b.name == "" {
		return domainerrors.NewEmptyFieldError("Name", rateLimitBucketEntity)
	}
	if b.requestsPerMinute < 0 {
		return domainerrors.NewInvalidFieldError("RequestsPerMinute", rateLimitBucketEntity,
			fmt.Sprintf("bucket %s: must be >= 0 (0 = unlimited)", b.name))
	}
	if b.matchAll == (len(b.methods) > 0) {
		return domainerrors.NewInvalidFieldError("Methods", rateLimitBucketEntity,
			fmt.Sprintf("bucket %s must declare either methods or matchAll, not both nor neither", b.name))
	}
	seen := make(map[string]struct{}, len(b.methods))
	for _, method := range b.methods {
		if method == "" {
			return domainerrors.NewEmptyFieldError("Methods", rateLimitBucketEntity)
		}
		if _, ok := seen[method]; ok {
			return domainerrors.NewInvalidFieldError("Methods", rateLimitBucketEntity,
				fmt.Sprintf("bucket %s lists method %s twice", b.name, method))
		}
		seen[method] = struct{}{}
	}
	return nil
}

// RateLimitConfiguration is a connection's RPC quota: a list of buckets,
// checked in order, where the first bucket matching a method applies to it
// and a method matching no bucket is not limited. Without buckets nothing is
// limited.
//
// RetryAfterHeader, RetryAfterHeaderFormat and RetryAfterMultiplier say how a
// 429 from the provider is read: the header holding when the limit resets,
// its format, and a factor stretching that wait.
//
// Build it with NewRateLimitConfiguration. The zero value has no buckets, so
// it limits nothing, and its getters report the default format and multiplier.
type RateLimitConfiguration struct {
	retryAfterHeader       string
	retryAfterHeaderFormat RetryAfterHeaderFormat
	retryAfterMultiplier   float64
	buckets                []RateLimitBucket
}

// NewRateLimitConfiguration builds a validated RateLimitConfiguration. An
// empty retryAfterHeaderFormat defaults to seconds and a retryAfterMultiplier
// of 0 defaults to 1. Bucket names must be unique, a method can only be in one
// bucket, and a matchAll bucket must be the last one, since no bucket after it
// could ever match.
func NewRateLimitConfiguration(retryAfterHeader string, retryAfterHeaderFormat RetryAfterHeaderFormat, retryAfterMultiplier float64, buckets []RateLimitBucket) (*RateLimitConfiguration, error) {
	if retryAfterHeaderFormat == "" {
		retryAfterHeaderFormat = RetryAfterHeaderFormatSeconds
	}
	if retryAfterMultiplier == 0 {
		retryAfterMultiplier = defaultRetryAfterMultiplier
	}
	c := &RateLimitConfiguration{
		retryAfterHeader:       retryAfterHeader,
		retryAfterHeaderFormat: retryAfterHeaderFormat,
		retryAfterMultiplier:   retryAfterMultiplier,
		buckets:                slices.Clone(buckets),
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *RateLimitConfiguration) RetryAfterHeader() string {
	return c.retryAfterHeader
}

// RetryAfterHeaderFormat is seconds unless configured otherwise, also on a
// zero-value RateLimitConfiguration.
func (c *RateLimitConfiguration) RetryAfterHeaderFormat() RetryAfterHeaderFormat {
	if c.retryAfterHeaderFormat == "" {
		return RetryAfterHeaderFormatSeconds
	}
	return c.retryAfterHeaderFormat
}

// RetryAfterMultiplier is 1 unless configured otherwise, also on a zero-value
// RateLimitConfiguration.
func (c *RateLimitConfiguration) RetryAfterMultiplier() float64 {
	if c.retryAfterMultiplier == 0 {
		return defaultRetryAfterMultiplier
	}
	return c.retryAfterMultiplier
}

// Buckets returns a copy of the buckets, in the order they are checked.
func (c *RateLimitConfiguration) Buckets() []RateLimitBucket {
	return slices.Clone(c.buckets)
}

func (c *RateLimitConfiguration) validate() error {
	if !c.retryAfterHeaderFormat.IsValid() {
		return domainerrors.NewInvalidFieldError("RetryAfterHeaderFormat", rateLimitConfigurationEntity,
			fmt.Sprintf("must be %q or %q, got %q",
				RetryAfterHeaderFormatSeconds, RetryAfterHeaderFormatUnixTimestamp, c.retryAfterHeaderFormat))
	}
	// NaN fails every comparison and +Inf would stretch the wait forever
	if math.IsNaN(c.retryAfterMultiplier) || math.IsInf(c.retryAfterMultiplier, 0) || c.retryAfterMultiplier < 1 {
		return domainerrors.NewInvalidFieldError("RetryAfterMultiplier", rateLimitConfigurationEntity,
			fmt.Sprintf("must be a finite number >= 1, got %v", c.retryAfterMultiplier))
	}

	names := make(map[string]struct{}, len(c.buckets))
	methodOwners := make(map[string]string)
	for i, b := range c.buckets {
		// RateLimitBucket can be written as a literal, skipping its constructor
		if err := b.validate(); err != nil {
			return err
		}
		if _, ok := names[b.name]; ok {
			return domainerrors.NewInvalidFieldError("Buckets", rateLimitConfigurationEntity,
				fmt.Sprintf("bucket %s is duplicated", b.name))
		}
		names[b.name] = struct{}{}

		if b.matchAll && i != len(c.buckets)-1 {
			return domainerrors.NewInvalidFieldError("Buckets", rateLimitConfigurationEntity,
				fmt.Sprintf("bucket %s matches all methods, so it must be the last one", b.name))
		}
		for _, method := range b.methods {
			if owner, ok := methodOwners[method]; ok {
				return domainerrors.NewInvalidFieldError("Buckets", rateLimitConfigurationEntity,
					fmt.Sprintf("method %s is in buckets %s and %s", method, owner, b.name))
			}
			methodOwners[method] = b.name
		}
	}
	return nil
}
