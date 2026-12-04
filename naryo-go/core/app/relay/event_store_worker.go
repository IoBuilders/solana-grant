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

type StoreWorker struct {
	interval        time.Duration
	batchSize       int
	eventStoreStore store.EventStoreStore
	relay           Relay
	running         atomic.Bool
}

func NewStoreWorker(interval time.Duration, batchSize int, eventStoreStore store.EventStoreStore, relay Relay) *StoreWorker {
	return &StoreWorker{
		interval:        interval,
		batchSize:       batchSize,
		eventStoreStore: eventStoreStore,
		relay:           relay,
	}
}

// Start claims and relays pending events on every tick, in the background,
// until ctx is done. A failed batch is logged and a panicking one is
// recovered, so neither stops the worker. A Start while the worker is
// already running is ignored.
func (r *StoreWorker) Start(ctx context.Context) {
	if r.running.Swap(true) {
		logging.WarnWithCtx(ctx, "[EVENT_STORE_WORKER] Already running, ignoring call")
		return
	}

	logging.InfoWithCtx(ctx, "[EVENT_STORE_WORKER] Event relay started with interval", "interval", r.interval)

	ticker := time.NewTicker(r.interval)

	go func() {
		defer r.running.Store(false)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				logging.InfoWithCtx(ctx, "[EVENT_STORE_WORKER] Stopped")
				return
			case <-ticker.C:
				func() {
					defer func() {
						if rec := recover(); rec != nil {
							info := panicinfo.NewPanicInfo(rec)
							logging.ErrorWithCtx(ctx,
								fmt.Sprintf("%s %s", panicinfo.PANIC_RECOVERED_TAG, "[EVENT_STORE_WORKER] panic recovered"),
								"file", info.File,
								"line", info.Line,
								"error", info.Message,
							)
						}
					}()
					if err := r.processBatch(ctx); err != nil {
						logging.ErrorWithCtx(ctx, "[EVENT_STORE_WORKER] Error processing event batch", "error", err)
					}
				}()
			}
		}
	}()
}

func (r *StoreWorker) processBatch(ctx context.Context) error {
	events, err := r.eventStoreStore.ClaimPendingEvents(ctx, r.batchSize)
	if err != nil {
		return err
	}

	if len(events) > 0 {
		logging.DebugWithCtx(ctx, fmt.Sprintf("Processing %d events", len(events)))
		if err := r.relay.Relay(ctx, &events); err != nil {
			return err
		}
	}
	return nil
}
