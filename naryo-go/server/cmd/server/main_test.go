//go:build test

package main

import (
	"context"
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/observability/health"

	coreconfig "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/infrastructure/config"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure/config"
)

func TestDefaultConfigYAML_ParsesCorrectly(t *testing.T) {
	t.Setenv("CONFIG_PATH", "")

	cfg, err := coreconfig.LoadConfig[coreconfig.EnvironmentProperties](context.Background(), defaultConfigYAML, rootProperty)

	require.NoError(t, err)
	require.NotNil(t, cfg)

	require.NotNil(t, cfg.HttpClient)
	assert.Equal(t, 10, cfg.HttpClient.MaxIdleConnections)

	require.Len(t, cfg.Nodes, 1)
	assert.Equal(t, "SOLANA", cfg.Nodes[0].Type)
	assert.Equal(t, "HTTP", cfg.Nodes[0].Connection.Type)
	assert.Equal(t, "POLL", cfg.Nodes[0].Subscription.Method)

	require.NotNil(t, cfg.Broadcasting)
	require.Len(t, cfg.Broadcasting.Configuration, 1)
	assert.Equal(t, "HTTP", cfg.Broadcasting.Configuration[0].Type)
	require.Len(t, cfg.Broadcasting.Broadcasters, 1)
	assert.Equal(t, "BLOCK", cfg.Broadcasting.Broadcasters[0].Target.Type)

	require.Len(t, cfg.Stores, 1)
	assert.Equal(t, "GORM", cfg.Stores[0].Type)
	require.Len(t, cfg.Stores[0].Features, 1)
	assert.Equal(t, "EVENT", cfg.Stores[0].Features[0].Type)
}

func TestDefaultConfigYAML_DatabaseSectionParsesCorrectly(t *testing.T) {
	t.Setenv("CONFIG_PATH", "")

	cfg, err := coreconfig.LoadConfig[config.EnvironmentProperties](context.Background(), defaultConfigYAML, rootProperty)

	require.NoError(t, err)
	require.NotNil(t, cfg.Database)
	assert.Equal(t, "postgres://postgres:postgres@localhost:5432/naryo?sslmode=disable", cfg.Database.Url)
}

func TestDefaultConfigYAML_EnvVarsOverrideDefaults(t *testing.T) {
	t.Setenv("CONFIG_PATH", "")
	t.Setenv("SOLANA_NODE_URL", "http://solana.example.com:8899")
	t.Setenv("BROADCASTER_URL", "http://broadcaster.example.com")
	t.Setenv("DATABASE_URL", "postgres://user:pass@db.example.com:5432/naryo")

	cfg, err := coreconfig.LoadConfig[coreconfig.EnvironmentProperties](context.Background(), defaultConfigYAML, rootProperty)
	require.NoError(t, err)
	require.Len(t, cfg.Nodes, 1)
	assert.Equal(t, "http://solana.example.com:8899", cfg.Nodes[0].Connection.Endpoint.URL)
	require.Len(t, cfg.Broadcasting.Configuration, 1)
	endpoint, ok := cfg.Broadcasting.Configuration[0].AdditionalProperties["endpoint"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "http://broadcaster.example.com", endpoint["url"])

	dbCfg, err := coreconfig.LoadConfig[config.EnvironmentProperties](context.Background(), defaultConfigYAML, rootProperty)
	require.NoError(t, err)
	assert.Equal(t, "postgres://user:pass@db.example.com:5432/naryo", dbCfg.Database.Url)
}

// TestLoadConfig_CalledTwiceInSameProcess_DoesNotPanic guards against a regression: main() calls
// coresetup.SetupConfigManagers and persistencegormsetup.Setup back-to-back in the same process,
// and both go through coreconfig.LoadConfig. LoadConfig itself no longer touches the CLI (only
// CONFIG_PATH, read from the environment, which is stateless), so this should never panic — but
// it's cheap to keep proving it.
func TestLoadConfig_CalledTwiceInSameProcess_DoesNotPanic(t *testing.T) {
	t.Setenv("CONFIG_PATH", "")

	assert.NotPanics(t, func() {
		_, err := coreconfig.LoadConfig[coreconfig.EnvironmentProperties](context.Background(), defaultConfigYAML, rootProperty)
		require.NoError(t, err)

		_, err = coreconfig.LoadConfig[config.EnvironmentProperties](context.Background(), defaultConfigYAML, rootProperty)
		require.NoError(t, err)
	})
}

// resetFlags gives a test a clean flag.CommandLine, so resolveConfigPath can register its
// "-config" flag without colliding with a previous test call.
func resetFlags(t *testing.T) {
	t.Helper()
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
}

func TestResolveConfigPath_FlagGiven_SetsConfigPathEnv(t *testing.T) {
	resetFlags(t)
	t.Setenv("CONFIG_PATH", "")
	origArgs := os.Args
	defer func() { os.Args = origArgs }()
	os.Args = []string{origArgs[0], "-config=/tmp/override.yml"}

	resolveConfigPath()

	assert.Equal(t, "/tmp/override.yml", os.Getenv("CONFIG_PATH"))
}

func TestResolveConfigPath_FlagNotGiven_LeavesConfigPathEnvUntouched(t *testing.T) {
	resetFlags(t)
	t.Setenv("CONFIG_PATH", "/already/set.yml")
	origArgs := os.Args
	defer func() { os.Args = origArgs }()
	os.Args = []string{origArgs[0]}

	resolveConfigPath()

	assert.Equal(t, "/already/set.yml", os.Getenv("CONFIG_PATH"))
}

// stubChecker is a health.Checker returning a fixed result, so the mux's
// /health/status mapping can be tested without a database or a node.
type stubChecker struct {
	name   string
	status health.Status
	err    string
}

func (c stubChecker) Name() string { return c.name }

func (c stubChecker) Check(context.Context) health.CheckResult {
	return health.CheckResult{Status: c.status, ResponseTime: "1ms", Error: c.err}
}

func newHealthRegistry(checkers ...health.Checker) *health.Registry {
	registry := health.NewRegistry()
	for _, c := range checkers {
		registry.Register(c)
	}
	return registry
}

func serveHealth(t *testing.T, registry *health.Registry, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	newHealthMux(registry, time.Second).ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func decodeHealthResponse(t *testing.T, rec *httptest.ResponseRecorder) health.Response {
	t.Helper()
	var res health.Response
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&res))
	return res
}

func TestNewHealthMux_Check_ReturnsOK(t *testing.T) {
	// Liveness only: it never runs the checks, so a DOWN checker can't fail it.
	registry := newHealthRegistry(stubChecker{name: "database", status: health.StatusDown, err: "ping failed"})

	rec := serveHealth(t, registry, http.MethodGet, "/health/check")

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, rec.Body.String())
}

func TestNewHealthMux_Status(t *testing.T) {
	t.Run("NoCheckersIsUp", func(t *testing.T) {
		rec := serveHealth(t, newHealthRegistry(), http.MethodGet, "/health/status")

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
		res := decodeHealthResponse(t, rec)
		assert.Equal(t, health.StatusUp, res.Status)
		assert.Empty(t, res.Checks)
	})

	t.Run("AllCheckersUpReturnsOK", func(t *testing.T) {
		registry := newHealthRegistry(
			stubChecker{name: "database", status: health.StatusUp},
			stubChecker{name: "solana-subscription", status: health.StatusUp},
		)

		rec := serveHealth(t, registry, http.MethodGet, "/health/status")

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
		res := decodeHealthResponse(t, rec)
		assert.Equal(t, health.StatusUp, res.Status)
		assert.False(t, res.Timestamp.IsZero())
		require.Len(t, res.Checks, 2)
		assert.Equal(t, health.StatusUp, res.Checks["database"].Status)
		assert.Equal(t, "1ms", res.Checks["database"].ResponseTime)
		assert.Equal(t, health.StatusUp, res.Checks["solana-subscription"].Status)
	})

	t.Run("AnyCheckerDownReturnsServiceUnavailable", func(t *testing.T) {
		registry := newHealthRegistry(
			stubChecker{name: "database", status: health.StatusUp},
			stubChecker{name: "solana-subscription", status: health.StatusDown, err: "latest block/slot does not exist"},
		)

		rec := serveHealth(t, registry, http.MethodGet, "/health/status")

		assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
		assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
		res := decodeHealthResponse(t, rec)
		assert.Equal(t, health.StatusDown, res.Status)
		require.Len(t, res.Checks, 2)
		assert.Equal(t, health.StatusUp, res.Checks["database"].Status)
		assert.Equal(t, health.StatusDown, res.Checks["solana-subscription"].Status)
		assert.Equal(t, "latest block/slot does not exist", res.Checks["solana-subscription"].Error)
	})
}

// ctxRecordingChecker records the context its Check is called with.
type ctxRecordingChecker struct {
	got chan context.Context
}

func (c ctxRecordingChecker) Name() string { return "ctx-recorder" }

func (c ctxRecordingChecker) Check(ctx context.Context) health.CheckResult {
	c.got <- ctx
	return health.CheckResult{Status: health.StatusUp}
}

type requestCtxKey struct{}

func TestNewHealthMux_Status_RunsChecksWithRequestContext(t *testing.T) {
	// Checks must follow the request's lifetime (a client disconnect cancels
	// them), not a server-wide context.
	checker := ctxRecordingChecker{got: make(chan context.Context, 1)}
	reqCtx := context.WithValue(context.Background(), requestCtxKey{}, "this-request")
	req := httptest.NewRequest(http.MethodGet, "/health/status", nil).WithContext(reqCtx)
	rec := httptest.NewRecorder()

	newHealthMux(newHealthRegistry(checker), time.Second).ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	got := <-checker.got
	assert.Equal(t, "this-request", got.Value(requestCtxKey{}))
}

// blockingChecker blocks until its context is done, like a hung DB ping
// that still honours cancellation, then reports DOWN with the context error.
type blockingChecker struct{}

func (blockingChecker) Name() string { return "hung" }

func (blockingChecker) Check(ctx context.Context) health.CheckResult {
	<-ctx.Done()
	return health.CheckResult{Status: health.StatusDown, Error: ctx.Err().Error()}
}

func TestNewHealthMux_Status_CheckTimeout(t *testing.T) {
	t.Run("HungCheckIsCutOffAndReportedDown", func(t *testing.T) {
		const checkTimeout = 50 * time.Millisecond
		registry := newHealthRegistry(blockingChecker{}, stubChecker{name: "database", status: health.StatusUp})
		rec := httptest.NewRecorder()

		start := time.Now()
		newHealthMux(registry, checkTimeout).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health/status", nil))
		elapsed := time.Since(start)

		assert.GreaterOrEqual(t, elapsed, checkTimeout)
		assert.Less(t, elapsed, 2*time.Second, "the response must not wait for the hung check")
		assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
		res := decodeHealthResponse(t, rec)
		assert.Equal(t, health.StatusDown, res.Status)
		assert.Equal(t, context.DeadlineExceeded.Error(), res.Checks["hung"].Error)
		assert.Equal(t, health.StatusUp, res.Checks["database"].Status)
	})

	t.Run("PositiveTimeoutSetsDeadline", func(t *testing.T) {
		checker := ctxRecordingChecker{got: make(chan context.Context, 1)}
		rec := httptest.NewRecorder()

		newHealthMux(newHealthRegistry(checker), time.Minute).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health/status", nil))

		deadline, ok := (<-checker.got).Deadline()
		require.True(t, ok)
		assert.WithinDuration(t, time.Now().Add(time.Minute), deadline, 5*time.Second)
	})

	t.Run("ZeroTimeoutDisablesDeadline", func(t *testing.T) {
		checker := ctxRecordingChecker{got: make(chan context.Context, 1)}
		rec := httptest.NewRecorder()

		newHealthMux(newHealthRegistry(checker), 0).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health/status", nil))

		_, ok := (<-checker.got).Deadline()
		assert.False(t, ok)
		assert.Equal(t, http.StatusOK, rec.Code)
	})
}

func TestNewHealthMux_Routes(t *testing.T) {
	t.Run("NonGETIsMethodNotAllowed", func(t *testing.T) {
		for _, path := range []string{"/health/check", "/health/status"} {
			rec := serveHealth(t, newHealthRegistry(), http.MethodPost, path)

			assert.Equal(t, http.StatusMethodNotAllowed, rec.Code, path)
		}
	})

	t.Run("OldHealthPathIsNotFound", func(t *testing.T) {
		// /health was split into /health/check and /health/status; anything
		// still probing the old path must notice instead of silently passing.
		rec := serveHealth(t, newHealthRegistry(), http.MethodGet, "/health")

		assert.Equal(t, http.StatusNotFound, rec.Code)
	})
}
