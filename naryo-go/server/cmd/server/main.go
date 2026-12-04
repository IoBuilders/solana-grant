package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/broadcaster-http/infrastructure/setup"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/cache-go-cache/infrastructure/cache"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/broadcast"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/observability/health"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/observability/metrics"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/sourceprovider"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/infrastructure/healthchecks"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/infrastructure/setup"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/interactor-helius-sdk/infrastructure/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure/healthchecks"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure/setup"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/server/infrastructure/config"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/server/infrastructure/observability"
	"go.opentelemetry.io/otel"
)

// defaultConfigYAML is the "default application.yaml": the base configuration used unless an
// override file is given (see resolveConfigPath below).
//
//go:embed resources/application.yml
var defaultConfigYAML string

const rootProperty = "naryo"

const shutdownTimeout = 10 * time.Second

func main() {
	os.Exit(run())
}

func run() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	resolveConfigPath()

	serverProperties, err := config.LoadConfig(ctx, defaultConfigYAML, rootProperty)
	if err != nil {
		logging.ErrorWithCtx(ctx, "failed to load server configuration", "error", err)
		return 1
	}

	// Setup OpenTelemetry SDK
	shutdownOTel, err := observability.SetupOTelSDK(
		ctx,
		observability.WithLogLevel(serverProperties.Logging.Level),
		observability.WithLogFormat(serverProperties.Logging.Format),
		observability.WithScopeName("gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/server"),
	)
	if err != nil {
		logging.ErrorWithCtx(ctx, "failed to setup otel sdk", "error", err)
		return 1
	}
	defer func() {
		otelCtx, otelCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer otelCancel()

		if err := shutdownOTel(otelCtx); err != nil {
			logging.ErrorWithCtx(context.Background(), "failed to shutdown otel sdk", "error", err)
		}
	}()

	if err := persistencegormsetup.Migrate(ctx, defaultConfigYAML, rootProperty); err != nil {
		logging.ErrorWithCtx(ctx, "failed to apply database migrations", "error", err)
		return 1
	}

	metricsRegistry := metrics.NewRegistry()
	persistenceGormModule, err := persistencegormsetup.Setup(ctx, defaultConfigYAML, rootProperty, metricsRegistry)
	if err != nil {
		logging.ErrorWithCtx(ctx, "failed to set up persistence-gorm module", "error", err)
		return 1
	}

	c := cache.NewGoCache(make(map[string]time.Duration))

	configManagers, err := coresetup.SetupConfigManagers(ctx, defaultConfigYAML, rootProperty, []sourceprovider.FilterSourceProvider{persistenceGormModule.GormFilterSourceProvider}, c)
	if err != nil {
		logging.ErrorWithCtx(ctx, "failed to set up configuration managers", "error", err)
		return 1
	}

	// broadcaster-http's Setup depends on the HttpClientConfigManager built above.
	broadcasterHttpModule, err := broadcasterhttpsetup.Setup(ctx, configManagers.HttpClientConfigManager, configManagers.BroadcasterConfigConfigManager)
	if err != nil {
		logging.ErrorWithCtx(ctx, "failed to set up broadcaster-http module", "error", err)
		return 1
	}

	coreModule, err := coresetup.Setup(
		configManagers,
		interactor.NewHeliusSdkInteractorFactory(),
		c,
		persistenceGormModule.TransactionManager,
		persistenceGormModule.LatestBlockStore,
		persistenceGormModule.EventStoreStore,
		persistenceGormModule.EventStores,
		persistenceGormModule.FilterStores,
		[]broadcast.Producer{broadcasterHttpModule.HttpBroadcasterProducer},
		metricsRegistry,
		otel.GetTracerProvider().Tracer("naryo"),
	)
	if err != nil {
		logging.ErrorWithCtx(ctx, "failed to set up core module", "error", err)
		return 1
	}

	// Add health checks
	nodes, err := configManagers.NodeConfigManager.Load(ctx)
	if err != nil {
		logging.ErrorWithCtx(ctx, "failed to load nodes", "error", err)
		return 1
	}
	coreModule.HealthRegistry.Register(persistencegormhealthchecks.NewDatabaseChecker("database", persistenceGormModule.SqlDB))
	for _, node := range nodes {
		coreModule.HealthRegistry.Register(corehealthchecks.NewSubscriptionChecker(node.Name.String()+"-subscription", node.ID, serverProperties.Server.HealthProperties.SubscriptionThreshold, persistenceGormModule.LatestBlockStore))
	}

	if err := coreModule.Bootstrapper.Start(ctx); err != nil {
		logging.ErrorWithCtx(ctx, "failed to start bootstrapper", "error", err)
		return 1
	}

	srv := &http.Server{Addr: fmt.Sprintf(":%d", serverProperties.Server.Port), Handler: newHealthMux(coreModule.HealthRegistry, serverProperties.Server.HealthProperties.CheckTimeout)}
	serveErr := make(chan error, 1)
	go func() {
		logging.InfoWithCtx(ctx, "HTTP server listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()
	logging.InfoWithCtx(ctx, "server started")

	exitCode := 0
	select {
	case <-ctx.Done():
		logging.InfoWithCtx(ctx, "shutdown signal received, shutting down")
	case err := <-serveErr:
		logging.ErrorWithCtx(ctx, "HTTP server failed, shutting down", "error", err)
		exitCode = 1
	}
	stop()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := shutdown(shutdownCtx, srv, broadcasterHttpModule.Close, persistenceGormModule.Close); err != nil {
		exitCode = 1
	}
	logging.InfoWithCtx(shutdownCtx, "server stopped", "exitCode", exitCode)
	return exitCode
}

func shutdown(ctx context.Context, srv interface{ Shutdown(context.Context) error }, closers ...func(context.Context) error) error {
	var errs []error
	if err := srv.Shutdown(ctx); err != nil {
		logging.ErrorWithCtx(ctx, "failed to shut the HTTP server down", "error", err)
		errs = append(errs, err)
	}
	for _, closeFn := range closers {
		if err := closeFn(ctx); err != nil {
			logging.ErrorWithCtx(ctx, "failed to close an adapter module", "error", err)
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// resolveConfigPath reads the "-config" flag and, if given, exports it as CONFIG_PATH so every
// LoadConfig call below (one per module's Setup function) picks up the same override file. The
// flag is registered and parsed exactly once, here, since LoadConfig itself no longer touches
// the CLI — it only ever reads CONFIG_PATH from the environment.
func resolveConfigPath() {
	configPath := flag.String("config", "", "Comma-separated list of config files")
	flag.Parse()

	if *configPath != "" {
		_ = os.Setenv("CONFIG_PATH", *configPath)
	}
}

// newHealthMux builds the server's routes. /health/status runs the checks
// under the request's context, bounded by checkTimeout when it is positive.
func newHealthMux(healthRegistry *health.Registry, checkTimeout time.Duration) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health/check", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /health/status", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if checkTimeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, checkTimeout)
			defer cancel()
		}
		res := healthRegistry.RunAllChecks(ctx)
		var statusCode int
		if res.Status == health.StatusUp {
			statusCode = http.StatusOK
		} else {
			statusCode = http.StatusServiceUnavailable
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		if err := json.NewEncoder(w).Encode(res); err != nil {
			logging.ErrorWithCtx(r.Context(), "error writing health response", "error", err)
		}
	})
	return mux
}
