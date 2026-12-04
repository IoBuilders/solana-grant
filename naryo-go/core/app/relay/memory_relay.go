package relay

import (
	"context"
	"fmt"
	"sync"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/dispatch"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/error"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/observability/metrics"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/trigger"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/eventstore"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

type MemoryRelay struct {
	dispatcher      dispatch.Dispatcher
	eventStoreStore store.EventStoreStore
	tracer          trace.Tracer
	metricsRegistry *metrics.Registry
	// wg tracks in-flight trigger goroutines so the application can drain them
	// on shutdown before the process exits. See Wait.
	wg sync.WaitGroup
}

func NewMemoryRelay(
	dispatcher dispatch.Dispatcher,
	eventStoreStore store.EventStoreStore,
	tracer trace.Tracer,
	metricsRegistry *metrics.Registry,
) *MemoryRelay {
	return &MemoryRelay{
		dispatcher:      dispatcher,
		eventStoreStore: eventStoreStore,
		tracer:          tracer,
		metricsRegistry: metricsRegistry,
	}
}

// Wait blocks until all in-flight trigger goroutines have finished. Call it
// from the application shutdown hook after the StoreWorker's context has been
// cancelled, so triggers release their DB connections before the process exits
func (m *MemoryRelay) Wait() {
	m.wg.Wait()
}

func (m *MemoryRelay) Relay(ctx context.Context, events *[]eventstore.EventStore) error {
	for i := range *events {
		if err := ctx.Err(); err != nil {
			return err
		}
		eventStore := &(*events)[i]
		ev, err := m.dispatcher.DecodeEvent(eventStore.Type, eventStore.Payload)
		if err != nil {
			return fmt.Errorf("failed to decode payload for event type %s: %w", eventStore.Type, err)
		}

		if err := m.executeTriggers(ctx, ev, eventStore); err != nil {
			return err
		}
	}
	return nil
}

func (m *MemoryRelay) executeTriggers(ctx context.Context, ev event.Event, eventStore *eventstore.EventStore) error {
	triggers := m.dispatcher.EventTriggers(ev)

	carrier := propagation.MapCarrier{"traceparent": eventStore.TraceParent}
	for i := range eventStore.EventConsumers {
		if err := ctx.Err(); err != nil {
			return err
		}
		c := &eventStore.EventConsumers[i]
		t, ok := triggers[c.Type]
		if !ok {
			continue
		}

		m.wg.Go(func() {
			var (
				triggerCtx context.Context
				cancel     context.CancelFunc
			)

			if retryableTrigger, ok := t.(*trigger.RetryablePermanentTrigger); ok && retryableTrigger.Config.ExecutionTimeout > 0 {
				triggerCtx, cancel = context.WithTimeout(ctx, retryableTrigger.Config.ExecutionTimeout)
			} else {
				triggerCtx, cancel = context.WithCancel(ctx)
			}

			if m.tracer != nil {
				var span trace.Span
				triggerCtx, span = m.tracer.Start(
					otel.GetTextMapPropagator().Extract(triggerCtx, carrier),
					c.Type,
					trace.WithSpanKind(trace.SpanKindInternal),
				)
				defer span.End()
			}

			defer func() {
				if r := recover(); r != nil {
					m.updateConsumerStatus(triggerCtx, c, eventstore.Failed, ev, fmt.Errorf("panic: %v", r), r)
				}
				cancel()
			}()
			err := t.Process(triggerCtx, ev)
			if err != nil {
				m.updateConsumerStatus(triggerCtx, c, eventstore.Failed, ev, err, nil)
			} else {
				m.updateConsumerStatus(triggerCtx, c, eventstore.Succeeded, ev, err, nil)
			}
		})
	}
	return nil
}

func (m *MemoryRelay) updateConsumerStatus(
	ctx context.Context,
	c *eventstore.EventConsumer,
	status eventstore.Status,
	ev event.Event,
	err error,
	//Note: recover can be nil since this function is called out of recovery
	recover any) {
	c.Status = status
	if err != nil {
		c.ErrorDetails = new(err.Error())
		if recover != nil {
			info := panicinfo.NewPanicInfo(recover)
			logging.ErrorWithCtx(
				ctx,
				fmt.Sprintf("%s Error in trigger %s for event %s", panicinfo.PANIC_RECOVERED_TAG, c.Type, ev.EventID()),
				"error", err,
				"eventType", ev.EventType(),
				"file", info.File,
				"line", info.Line,
			)
		} else {
			logging.ErrorWithCtx(ctx, fmt.Sprintf("Error in trigger %s for event %s", c.Type, ev.EventID()), "error", err, "eventType", ev.EventType())
		}
		m.registerMetric(ctx)
	}

	var saveCtx context.Context
	if ctx.Err() != nil {
		saveCtx = context.Background() // If we use a context with error, database operations will fail leaving consumers in processing statuses
	} else {
		saveCtx = ctx
	}
	if saveErr := m.eventStoreStore.SaveEventConsumer(saveCtx, *c); saveErr != nil {
		logging.ErrorWithCtx(ctx, fmt.Sprintf("Critical: Could not save status for %s", c.Type), "error", saveErr)
	}
}

func (m *MemoryRelay) registerMetric(ctx context.Context) {
	if m.metricsRegistry != nil {
		counter, registryErr := m.metricsRegistry.GetCounter(metrics.FailuresMetricCounter)
		if registryErr != nil {
			logging.WarnWithCtx(ctx, "failed to get metric", "metricName", metrics.FailuresMetricCounter, "error", registryErr)
		} else {
			attrs := metric.WithAttributes(
				attribute.String(metrics.FailureTypeAttr, "event"),
			)
			counter.Add(ctx, 1, attrs)
		}
	}
}
