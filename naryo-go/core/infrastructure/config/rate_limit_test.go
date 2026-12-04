//go:build test

package config

import (
	"context"
	_ "embed"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

//go:embed testdata/rate_limit_config.yml
var rateLimitConfigYml string

// fullRateLimit is a valid rateLimit block using every key.
func fullRateLimit() *RateLimitProperties {
	return &RateLimitProperties{
		RetryAfterHeader:       "X-RateLimit-Reset",
		RetryAfterHeaderFormat: "unix-timestamp",
		RetryAfterMultiplier:   1.5,
		Buckets: []RateLimitBucketProperties{
			{Name: "BLOCKS", RequestsPerMinute: 60, Methods: []string{"getBlock", "getBlocks"}},
			{Name: "DEFAULT", RequestsPerMinute: 0, MatchAll: true},
		},
	}
}

// validHttpPollNode returns a minimal valid NodeProperties (Solana / HTTP / POLL).
func validHttpPollNode() NodeProperties {
	n := validWsPollNode()
	n.Connection.Type = common.ConnectionTypeHttp.String()
	n.Connection.Endpoint.URL = "http://localhost:8899"
	return n
}

func assertFullRateLimit(t *testing.T, rateLimit *common.RateLimitConfiguration) {
	t.Helper()
	require.NotNil(t, rateLimit)
	assert.Equal(t, "X-RateLimit-Reset", rateLimit.RetryAfterHeader())
	assert.Equal(t, common.RetryAfterHeaderFormatUnixTimestamp, rateLimit.RetryAfterHeaderFormat())
	assert.Equal(t, 1.5, rateLimit.RetryAfterMultiplier())
	buckets := rateLimit.Buckets()
	require.Len(t, buckets, 2)
	assert.Equal(t, "BLOCKS", buckets[0].Name())
	assert.Equal(t, 60, buckets[0].RequestsPerMinute())
	assert.Equal(t, []string{"getBlock", "getBlocks"}, buckets[0].Methods())
	assert.False(t, buckets[0].MatchAll())
	assert.Equal(t, "DEFAULT", buckets[1].Name())
	assert.Equal(t, 0, buckets[1].RequestsPerMinute())
	assert.True(t, buckets[1].MatchAll())
}

func TestNodeProperties_Map_RateLimit_OnConnection(t *testing.T) {
	n := validHttpPollNode()
	n.Connection.RateLimit = fullRateLimit()

	result, err := n.Map()

	require.NoError(t, err)
	assertFullRateLimit(t, result.Connection.RateLimitConfiguration())
}

func TestNodeProperties_Map_RateLimit_OnBackfillRpcConnection(t *testing.T) {
	n := validHttpGrpcNode()
	n.BackfillRpc = validBackfillRpc()
	n.BackfillRpc.Connection.RateLimit = fullRateLimit()

	result, err := n.Map()

	require.NoError(t, err)
	assert.Nil(t, result.Connection.RateLimitConfiguration())
	assertFullRateLimit(t, result.BackfillRpc.Connection.RateLimitConfiguration())
}

func TestNodeProperties_Map_RateLimit_Absent_IsNil(t *testing.T) {
	n := validHttpPollNode()

	result, err := n.Map()

	require.NoError(t, err)
	assert.Nil(t, result.Connection.RateLimitConfiguration())
}

func TestNodeProperties_Map_RateLimit_Defaults(t *testing.T) {
	n := validHttpPollNode()
	n.Connection.RateLimit = &RateLimitProperties{}

	result, err := n.Map()

	require.NoError(t, err)
	rateLimit := result.Connection.RateLimitConfiguration()
	require.NotNil(t, rateLimit)
	assert.Equal(t, common.RetryAfterHeaderFormatSeconds, rateLimit.RetryAfterHeaderFormat())
	assert.Equal(t, 1.0, rateLimit.RetryAfterMultiplier())
	assert.Empty(t, rateLimit.Buckets(), "no buckets limits nothing")
}

func TestNodeProperties_Map_RateLimit_Invalid(t *testing.T) {
	tests := []struct {
		name    string
		modify  func(r *RateLimitProperties)
		wantErr string
	}{
		{"negative requests per minute", func(r *RateLimitProperties) { r.Buckets[0].RequestsPerMinute = -1 }, "RequestsPerMinute"},
		{"neither methods nor matchAll", func(r *RateLimitProperties) { r.Buckets[0].Methods = nil }, "either methods or matchAll"},
		{"both methods and matchAll", func(r *RateLimitProperties) { r.Buckets[0].MatchAll = true }, "either methods or matchAll"},
		{"unknown format", func(r *RateLimitProperties) { r.RetryAfterHeaderFormat = "minutes" }, "RetryAfterHeaderFormat"},
		{"multiplier below 1", func(r *RateLimitProperties) { r.RetryAfterMultiplier = 0.5 }, "RetryAfterMultiplier"},
		{"duplicated bucket", func(r *RateLimitProperties) {
			r.Buckets[1].Name = "BLOCKS"
			r.Buckets[1].MatchAll = false
			r.Buckets[1].Methods = []string{"getSlot"}
		}, "bucket BLOCKS is duplicated"},
		{"method in two buckets", func(r *RateLimitProperties) {
			r.Buckets[1].MatchAll = false
			r.Buckets[1].Methods = []string{"getBlock"}
		}, "method getBlock is in buckets BLOCKS and DEFAULT"},
		{"matchAll not last", func(r *RateLimitProperties) { r.Buckets[0], r.Buckets[1] = r.Buckets[1], r.Buckets[0] }, "must be the last one"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Run("connection", func(t *testing.T) {
				n := validHttpPollNode()
				n.Connection.RateLimit = fullRateLimit()
				tt.modify(n.Connection.RateLimit)

				_, err := n.Map()

				require.ErrorIs(t, err, domainerrors.ErrValidation)
				assert.ErrorContains(t, err, "rateLimit: ")
				assert.ErrorContains(t, err, tt.wantErr)
			})
			t.Run("backfillRpc", func(t *testing.T) {
				n := validHttpGrpcNode()
				n.BackfillRpc = validBackfillRpc()
				n.BackfillRpc.Connection.RateLimit = fullRateLimit()
				tt.modify(n.BackfillRpc.Connection.RateLimit)

				_, err := n.Map()

				require.ErrorIs(t, err, domainerrors.ErrValidation)
				assert.ErrorContains(t, err, "backfillRpc: rateLimit: ")
				assert.ErrorContains(t, err, tt.wantErr)
			})
		})
	}
}

func TestNodeProperties_Map_RateLimit_OnWsConnection_Rejected(t *testing.T) {
	n := validWsPollNode()
	n.Connection.RateLimit = fullRateLimit()

	_, err := n.Map()

	require.ErrorIs(t, err, domainerrors.ErrValidation)
	assert.ErrorContains(t, err, "rateLimit: ")
	assert.ErrorContains(t, err, "only supported on HTTP connections")
}

func TestNodeProperties_Map_RateLimit_OnGrpcConnection_Rejected(t *testing.T) {
	n := validHttpGrpcNode()
	n.Connection.RateLimit = fullRateLimit()

	_, err := n.Map()

	require.ErrorIs(t, err, domainerrors.ErrValidation)
	assert.ErrorContains(t, err, "rateLimit is not supported on a GRPC node's connection")
}

func loadRateLimitedNode(t *testing.T) *common.RateLimitConfiguration {
	t.Helper()
	t.Setenv("CONFIG_PATH", "")
	cfg, err := LoadConfig[EnvironmentProperties](context.Background(), rateLimitConfigYml, rootProperty)
	require.NoError(t, err)
	require.Len(t, cfg.Nodes, 1)
	n, err := cfg.Nodes[0].Map()
	require.NoError(t, err)
	require.NotNil(t, n.BackfillRpc)
	return n.BackfillRpc.Connection.RateLimitConfiguration()
}

func TestLoadConfig_RateLimit_EnvDefaults(t *testing.T) {
	for _, env := range []string{"TEST_RPC_RETRY_AFTER_HEADER", "TEST_RPC_RETRY_AFTER_FORMAT", "TEST_RPC_RETRY_AFTER_MULTIPLIER", "TEST_RPC_BLOCKS_RPM", "TEST_RPC_RPM"} {
		require.NoError(t, os.Unsetenv(env))
	}

	rateLimit := loadRateLimitedNode(t)

	require.NotNil(t, rateLimit)
	assert.Empty(t, rateLimit.RetryAfterHeader(), "${X:} yields an empty header")
	assert.Equal(t, common.RetryAfterHeaderFormatSeconds, rateLimit.RetryAfterHeaderFormat())
	assert.Equal(t, 1.0, rateLimit.RetryAfterMultiplier())
	buckets := rateLimit.Buckets()
	require.Len(t, buckets, 2)
	assert.Equal(t, 60, buckets[0].RequestsPerMinute())
	assert.Equal(t, []string{"getBlock", "getBlocks"}, buckets[0].Methods())
	assert.Equal(t, 0, buckets[1].RequestsPerMinute())
	assert.True(t, buckets[1].MatchAll())
}

func TestLoadConfig_RateLimit_EnvOverrides(t *testing.T) {
	t.Setenv("TEST_RPC_RETRY_AFTER_HEADER", "X-RateLimit-Reset")
	t.Setenv("TEST_RPC_RETRY_AFTER_FORMAT", "unix-timestamp")
	t.Setenv("TEST_RPC_RETRY_AFTER_MULTIPLIER", "1.25")
	t.Setenv("TEST_RPC_BLOCKS_RPM", "120")
	t.Setenv("TEST_RPC_RPM", "600")

	rateLimit := loadRateLimitedNode(t)

	require.NotNil(t, rateLimit)
	assert.Equal(t, "X-RateLimit-Reset", rateLimit.RetryAfterHeader())
	assert.Equal(t, common.RetryAfterHeaderFormatUnixTimestamp, rateLimit.RetryAfterHeaderFormat())
	assert.Equal(t, 1.25, rateLimit.RetryAfterMultiplier())
	buckets := rateLimit.Buckets()
	require.Len(t, buckets, 2)
	assert.Equal(t, 120, buckets[0].RequestsPerMinute())
	assert.Equal(t, 600, buckets[1].RequestsPerMinute())
}

func TestNodeProperties_Map_RateLimit_InvalidBucket_NamesItsPosition(t *testing.T) {
	n := validHttpPollNode()
	n.Connection.RateLimit = fullRateLimit()
	n.Connection.RateLimit.Buckets[1].Name = ""

	_, err := n.Map()

	require.ErrorIs(t, err, domainerrors.ErrValidation)
	assert.ErrorContains(t, err, "rateLimit: buckets[1]: Field Name of RateLimitBucket cannot be empty")
}
