package dispatch

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"

	"github.com/google/uuid"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/db"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	appstore "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/trigger"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/eventstore"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

// EventDispatcher use outbox pattern to save event and its consumers.
// When the processing is asyncrhous, it executes all triggers secuentially.
type EventDispatcher struct {
	mu                        sync.RWMutex
	triggers                  map[string]trigger.PermanentTrigger
	eventStoreStore           appstore.EventStoreStore
	codec                     EventCodec
	transactionManager        db.TransactionManager
	excludedEventsFromInfoLog []string
	asyncProcessing           bool
}

// NewEventDispatcher builds an EventDispatcher. codec encodes the events it
// stores and decodes them back for the relay. Triggers are registered
// afterwards with AddTrigger.
func NewEventDispatcher(eventStoreStore appstore.EventStoreStore, codec EventCodec, transactionManager db.TransactionManager, excludedEventsFromInfoLog []string, asyncProcessing bool) *EventDispatcher {
	return &EventDispatcher{
		excludedEventsFromInfoLog: excludedEventsFromInfoLog,
		eventStoreStore:           eventStoreStore,
		codec:                     codec,
		transactionManager:        transactionManager,
		triggers:                  map[string]trigger.PermanentTrigger{},
		asyncProcessing:           asyncProcessing,
	}
}

// AddTrigger registers t.
func (d *EventDispatcher) AddTrigger(t trigger.Trigger) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.triggers[triggerName(t)] = t
}

// Dispatch saves event and consumers in the store. If the asyncProcessing flag is false, it executes all triggers
// secuentially, returning first error it finds.
func (d *EventDispatcher) Dispatch(ctx context.Context, e event.Event) error {
	if e == nil {
		return fmt.Errorf("event is nil")
	}
	eventType := reflect.TypeOf(e).String()

	eventStore, err := d.eventStoreStore.Get(ctx, e.EventID())
	if err != nil {
		if errors.Is(err, domainerrors.ErrNotFound) {
			// Save in store
			eventStore, err = d.mapEventToEventStore(ctx, e)
			if err != nil {
				return fmt.Errorf("failed mapping event %s to event store: %w", eventType, err)
			}

			if err := d.eventStoreStore.Save(ctx, eventStore); err != nil {
				return err
			}
		} else {
			return err
		}
	}

	d.logEventDispatched(ctx, eventType)
	if !d.asyncProcessing {
		// Execute triggers secuentially
		triggers := d.snapshot()
		for i := range eventStore.EventConsumers {
			c := &eventStore.EventConsumers[i]
			if c.Status == eventstore.Succeeded {
				// Already processed on a previous delivery of this event
				continue
			}
			t, ok := triggers[c.Type]
			if !ok {
				return fmt.Errorf("consumer with type %s has no trigger for event %s", c.Type, eventType)
			}
			// Use same db transaction to execute trigger and change consumer status so both things happens at the same time for triggers that store events
			// only if there is no previous transaction in the tree, in which the operation will take place in the same. This could end
			// in having triggers that use producers to send the event instead of saving into database that have been already executed but the status of the consumer is PENDING,
			// so naryo users would need to control the idempotency in their end too by event id.
			hasTx := d.transactionManager.HasTransactionValue(ctx)
			var tx db.Transaction
			var childCtx context.Context
			if !hasTx {
				childCtx, err = d.transactionManager.WithNewTransactionValue(ctx)
				if err != nil {
					return fmt.Errorf("transaction begin error for consumer %s of event %s: %w", c.Type, eventType, err)
				}
				tx = d.transactionManager.TransactionValue(childCtx)
			} else {
				childCtx = ctx
			}
			err = t.Process(childCtx, e)
			if err != nil {
				if tx != nil {
					if rollbackErr := tx.Rollback(); rollbackErr != nil {
						return fmt.Errorf("transaction rollback error for consumer %s of event %s: %w, process error: %w", c.Type, eventType, rollbackErr, err)
					}
				}
				return fmt.Errorf("process error for consumer %s of event %s: %w", c.Type, eventType, err)
			}
			c.Status = eventstore.Succeeded
			err = d.eventStoreStore.SaveEventConsumer(childCtx, *c)
			if err != nil {
				if tx != nil {
					if rollbackErr := tx.Rollback(); rollbackErr != nil {
						return fmt.Errorf("transaction rollback error for consumer %s of event %s: %w, save error: %w", c.Type, eventType, rollbackErr, err)
					}
				}
				return fmt.Errorf("save error for consumer %s of event %s: %w", c.Type, eventType, err)
			}
			if tx != nil {
				if err := tx.Commit(); err != nil {
					return fmt.Errorf("transaction commit error for consumer %s of event %s: %w", c.Type, eventType, err)
				}
			}
		}
	}

	return nil
}

func (d *EventDispatcher) EventTriggers(e event.Event) map[string]trigger.Trigger {
	triggers := d.snapshot()
	eventTriggers := map[string]trigger.Trigger{}
	for name, t := range triggers {
		if t.Supports(e) {
			eventTriggers[name] = t
		}
	}
	return eventTriggers
}

// DecodeEvent rebuilds a stored event with the dispatcher's codec, the same
// one that encoded it.
func (d *EventDispatcher) DecodeEvent(eventType string, payload []byte) (event.Event, error) {
	return d.codec.Decode(eventType, payload)
}

// snapshot copies the currently registered triggers into a single slice, so the
// fan-out runs without holding the lock and tolerates concurrent registration
// or removal.
func (d *EventDispatcher) snapshot() map[string]trigger.Trigger {
	d.mu.RLock()
	defer d.mu.RUnlock()

	triggers := make(map[string]trigger.Trigger)
	for name, t := range d.triggers {
		triggers[name] = t
	}
	return triggers
}

func (d *EventDispatcher) mapEventToEventStore(
	ctx context.Context,
	e event.Event,
) (eventstore.EventStore, error) {
	eventType, eventPayload, err := d.codec.Encode(e)
	if err != nil {
		return eventstore.EventStore{}, fmt.Errorf("encoding event: %w", err)
	}

	triggers := d.EventTriggers(e)
	eventConsumers := make([]eventstore.EventConsumer, 0, len(triggers))
	for name, _ := range triggers {
		eventConsumer, err := eventstore.NewEventConsumer(uuid.New(), name, string(eventstore.Pending))
		if err != nil {
			return eventstore.EventStore{}, err
		}
		eventConsumers = append(eventConsumers, eventConsumer)
	}

	eventStore, err := eventstore.NewEventStore(
		e.EventID(),
		eventType,
		eventPayload,
		eventConsumers,
		getTraceParentFromContext(ctx),
		eventstore.Memory,
	)
	return eventStore, err
}

func getTraceParentFromContext(ctx context.Context) string {
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	return carrier["traceparent"]
}

func (d *EventDispatcher) logEventDispatched(ctx context.Context, eventType string) {
	logMessage := "[EVENT-DISPATCHER] Event dispatched"
	logArgs := []any{"event", eventType}
	if slices.Contains(d.excludedEventsFromInfoLog, eventType) {
		logging.DebugWithCtx(ctx, logMessage, logArgs...)
	} else {
		logging.InfoWithCtx(ctx, logMessage, logArgs...)
	}
}

func triggerName(t trigger.Trigger) string {
	var typeOf reflect.Type
	switch t.(type) {
	case *trigger.RetryablePermanentTrigger:
		typeOf = reflect.TypeOf(t.(*trigger.RetryablePermanentTrigger).PermanentTrigger)
	default:
		typeOf = reflect.TypeOf(t)
	}
	if typeOf.Kind() == reflect.Pointer {
		typeOf = typeOf.Elem()
	}
	return typeOf.String()
}

var _ Dispatcher = (*EventDispatcher)(nil)
