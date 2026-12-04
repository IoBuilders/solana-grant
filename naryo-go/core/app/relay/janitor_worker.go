package relay

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/error"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
)

type JanitorWorker struct {
	interval        time.Duration
	threshold       time.Duration
	eventStoreStore store.EventStoreStore
	running         atomic.Bool
}

func NewJanitorWorker(eventStoreStore store.EventStoreStore, interval time.Duration, threshold time.Duration) *JanitorWorker {
	return &JanitorWorker{
		interval:        interval,
		threshold:       threshold,
		eventStoreStore: eventStoreStore,
	}
}

// Start resets stuck event consumers on every tick, in the background, until
// ctx is done. A failed reset is logged and a panicking one is recovered, so
// neither stops the worker. A Start while the worker is already running is
// ignored.
func (j *JanitorWorker) Start(ctx context.Context) {
	if j.running.Swap(true) {
		logging.WarnWithCtx(ctx, "[JANITOR_WORKER] Already running, ignoring call")
		return
	}

	logging.InfoWithCtx(ctx, "[JANITOR_WORKER] Event consumer cleanup started with interval", "interval", j.interval)

	ticker := time.NewTicker(j.interval)

	go func() {
		defer j.running.Store(false)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				logging.InfoWithCtx(ctx, "[JANITOR_WORKER] Stopped")
				return
			case <-ticker.C:
				func() {
					defer func() {
						if r := recover(); r != nil {
							info := panicinfo.NewPanicInfo(r)
							logging.ErrorWithCtx(ctx,
								fmt.Sprintf("%s %s", panicinfo.PANIC_RECOVERED_TAG, "[JANITOR_WORKER] panic recovered"),
								"file", info.File,
								"line", info.Line,
								"error", info.Message,
							)
						}
					}()
					if err := j.recoverStuckEventConsumers(ctx); err != nil {
						logging.ErrorWithCtx(ctx, "[JANITOR_WORKER] Error recovering stuck event consumers", "error", err)
					}
				}()
			}
		}
	}()
}

func (j *JanitorWorker) recoverStuckEventConsumers(ctx context.Context) error {
	cutoff := time.Now().Add(-j.threshold)
	affected, err := j.eventStoreStore.UpdateStuckEventConsumers(ctx, cutoff)
	if err != nil {
		return err
	}
	if affected > 0 {
		logging.InfoWithCtx(ctx, "[JANITOR_WORKER] Recovered stuck event consumers", "affected", affected)
	}
	return nil
}
