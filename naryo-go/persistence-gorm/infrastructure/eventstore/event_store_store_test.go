//go:build test

package eventstore

import (
	"context"
	"database/sql/driver"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/eventstore"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/infrastructure/db"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newMockedEventStoreStore(t *testing.T) (*EventStoreStore, sqlmock.Sqlmock, *db.GormTransactionManager) {
	t.Helper()

	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	gormDB, err := gorm.Open(postgres.New(postgres.Config{
		Conn: sqlDB,
	}), &gorm.Config{})
	require.NoError(t, err)

	tm := db.NewGormTransactionManager(gormDB)
	return NewEventStoreStore(gormDB, tm), mock, tm
}

const (
	// The event row is immutable once stored: a conflicting insert only bumps
	// updated_at.
	upsertEventStore = `INSERT INTO "event_stores" \("id","type","payload","trace_parent","publication_type","created_at","updated_at"\) VALUES .* ON CONFLICT \("id"\) DO UPDATE SET "updated_at"="excluded"."updated_at"$`
	// FullSaveAssociations upserts each consumer row by its ID, updating every
	// column but id and created_at, so re-saving an event never duplicates its
	// consumers. updated_at is bound as an extra trailing argument.
	upsertEventConsumers = `INSERT INTO "event_consumers" \("id","type","status","event_store_id","error_details","created_at","updated_at"\) VALUES .* ON CONFLICT \("id"\) DO UPDATE SET "updated_at"=\$\d+,"type"="excluded"."type","status"="excluded"."status","event_store_id"="excluded"."event_store_id","error_details"="excluded"."error_details"$`
	selectEventStore     = `SELECT \* FROM "event_stores" WHERE id = \$1 ORDER BY "event_stores"."id" LIMIT \$2`
	selectEventConsumers = `SELECT \* FROM "event_consumers" WHERE "event_consumers"."event_store_id" = \$1`
)

var (
	eventStoreColumns    = []string{"id", "type", "payload", "trace_parent", "publication_type", "created_at", "updated_at"}
	eventConsumerColumns = []string{"id", "type", "status", "event_store_id", "error_details", "created_at", "updated_at"}
)

type eventStoreFixture struct {
	id        uuid.UUID
	consumers []eventstore.EventConsumer
}

func newEventStore(t *testing.T, opts ...func(*eventStoreFixture)) eventstore.EventStore {
	t.Helper()
	f := &eventStoreFixture{id: uuid.New()}
	for _, opt := range opts {
		opt(f)
	}
	es, err := eventstore.NewEventStore(f.id, "event.SolanaBlockEvent", []byte(`{"slot":1}`), f.consumers, "00-trace-span-01", eventstore.Memory)
	require.NoError(t, err)
	return es
}

func withConsumers(consumers ...eventstore.EventConsumer) func(*eventStoreFixture) {
	return func(f *eventStoreFixture) { f.consumers = consumers }
}

func newEventConsumer(t *testing.T, consumerType string, status eventstore.Status) eventstore.EventConsumer {
	t.Helper()
	c, err := eventstore.NewEventConsumer(uuid.New(), consumerType, string(status))
	require.NoError(t, err)
	return c
}

// consumerArgs are the bind arguments of one consumer row in
// upsertEventConsumers; timestamps are set by GORM, so any value matches. The
// statement's trailing updated_at argument is appended by the caller.
func consumerArgs(c eventstore.EventConsumer, eventStoreID uuid.UUID) []driver.Value {
	return []driver.Value{c.ID, c.Type, string(c.Status), eventStoreID, c.ErrorDetails, sqlmock.AnyArg(), sqlmock.AnyArg()}
}

func TestEventStoreStore_Supports(t *testing.T) {
	s, _, _ := newMockedEventStoreStore(t)

	assert.True(t, s.Supports(store.TypeGorm, reflect.TypeFor[eventstore.EventStore]()))
	assert.False(t, s.Supports(store.TypeGorm, reflect.TypeFor[eventstore.EventConsumer]()))
}

func TestEventStoreStore_Save(t *testing.T) {
	t.Run("UpsertsEventAndConsumers", func(t *testing.T) {
		s, mock, _ := newMockedEventStoreStore(t)
		first := newEventConsumer(t, "dispatch.FirstTrigger", eventstore.Pending)
		second := newEventConsumer(t, "dispatch.SecondTrigger", eventstore.Pending)
		es := newEventStore(t, withConsumers(first, second))

		mock.ExpectBegin()
		mock.ExpectExec(upsertEventStore).
			// json.RawMessage binds the payload as raw bytes.
			WithArgs(es.ID, es.Type, []byte(es.Payload), es.TraceParent, string(es.PublicationType), sqlmock.AnyArg(), sqlmock.AnyArg()).
			WillReturnResult(sqlmock.NewResult(0, 1))
		// The consumers carry no EventStore of their own: the foreign key
		// comes from the event being saved.
		mock.ExpectExec(upsertEventConsumers).
			WithArgs(append(append(consumerArgs(first, es.ID), consumerArgs(second, es.ID)...), sqlmock.AnyArg())...).
			WillReturnResult(sqlmock.NewResult(0, 2))
		mock.ExpectCommit()

		err := s.Save(context.Background(), es)

		require.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("UpdatesConsumerStatus", func(t *testing.T) {
		s, mock, _ := newMockedEventStoreStore(t)
		details := "boom"
		c := newEventConsumer(t, "dispatch.FirstTrigger", eventstore.Failed)
		c.ErrorDetails = &details
		es := newEventStore(t, withConsumers(c))

		mock.ExpectBegin()
		mock.ExpectExec(upsertEventStore).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec(upsertEventConsumers).
			WithArgs(c.ID, c.Type, "FAILED", es.ID, &details, sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()

		err := s.Save(context.Background(), es)

		require.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("WithoutConsumersOnlyUpsertsEvent", func(t *testing.T) {
		s, mock, _ := newMockedEventStoreStore(t)

		mock.ExpectBegin()
		mock.ExpectExec(upsertEventStore).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()

		err := s.Save(context.Background(), newEventStore(t))

		require.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("EventUpsertFailureRollsBack", func(t *testing.T) {
		s, mock, _ := newMockedEventStoreStore(t)
		dbErr := errors.New("connection reset")

		mock.ExpectBegin()
		mock.ExpectExec(upsertEventStore).WillReturnError(dbErr)
		mock.ExpectRollback()

		err := s.Save(context.Background(), newEventStore(t, withConsumers(newEventConsumer(t, "dispatch.FirstTrigger", eventstore.Pending))))

		require.Error(t, err)
		assert.ErrorIs(t, err, dbErr)
		assert.ErrorContains(t, err, "gorm event store store:")
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("ConsumerUpsertFailureRollsBack", func(t *testing.T) {
		s, mock, _ := newMockedEventStoreStore(t)
		dbErr := errors.New("value too long")

		mock.ExpectBegin()
		mock.ExpectExec(upsertEventStore).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec(upsertEventConsumers).WillReturnError(dbErr)
		mock.ExpectRollback()

		err := s.Save(context.Background(), newEventStore(t, withConsumers(newEventConsumer(t, "dispatch.FirstTrigger", eventstore.Pending))))

		require.Error(t, err)
		assert.ErrorIs(t, err, dbErr)
		assert.ErrorContains(t, err, "gorm event store store:")
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	// When the context carries a transaction (as the dispatcher does around a
	// trigger and its consumer status update), Save runs inside it instead of
	// opening and committing its own.
	t.Run("RunsInTransactionFromContext", func(t *testing.T) {
		s, mock, tm := newMockedEventStoreStore(t)

		mock.ExpectBegin()
		ctx, err := tm.WithNewTransactionValue(context.Background())
		require.NoError(t, err)
		mock.ExpectExec(upsertEventStore).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec(upsertEventConsumers).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()

		err = s.Save(ctx, newEventStore(t, withConsumers(newEventConsumer(t, "dispatch.FirstTrigger", eventstore.Succeeded))))
		require.NoError(t, err)
		require.NoError(t, tm.TransactionValue(ctx).Commit())

		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestEventStoreStore_Get(t *testing.T) {
	t.Run("ReturnsEventWithConsumers", func(t *testing.T) {
		s, mock, _ := newMockedEventStoreStore(t)
		id := uuid.New()
		pendingID := uuid.New()
		failedID := uuid.New()
		details := "boom"

		mock.ExpectQuery(selectEventStore).
			WithArgs(id, 1).
			WillReturnRows(sqlmock.NewRows(eventStoreColumns).
				AddRow(id, "event.SolanaBlockEvent", []byte(`{"slot":1}`), "00-trace-span-01", "MEMORY", nil, nil))
		mock.ExpectQuery(selectEventConsumers).
			WithArgs(id).
			WillReturnRows(sqlmock.NewRows(eventConsumerColumns).
				AddRow(pendingID, "dispatch.FirstTrigger", "PENDING", id, nil, nil, nil).
				AddRow(failedID, "dispatch.SecondTrigger", "FAILED", id, details, nil, nil))

		got, err := s.Get(context.Background(), id)

		require.NoError(t, err)
		assert.Equal(t, id, got.ID)
		assert.Equal(t, "event.SolanaBlockEvent", got.Type)
		assert.JSONEq(t, `{"slot":1}`, string(got.Payload))
		assert.Equal(t, "00-trace-span-01", got.TraceParent)
		assert.Equal(t, eventstore.Memory, got.PublicationType)
		require.Len(t, got.EventConsumers, 2)
		assert.Equal(t, pendingID, got.EventConsumers[0].ID)
		assert.Equal(t, "dispatch.FirstTrigger", got.EventConsumers[0].Type)
		assert.Equal(t, eventstore.Pending, got.EventConsumers[0].Status)
		assert.Nil(t, got.EventConsumers[0].ErrorDetails)
		assert.Equal(t, failedID, got.EventConsumers[1].ID)
		assert.Equal(t, eventstore.Failed, got.EventConsumers[1].Status)
		require.NotNil(t, got.EventConsumers[1].ErrorDetails)
		assert.Equal(t, details, *got.EventConsumers[1].ErrorDetails)
		// Each loaded consumer names its event, so it can be saved on its own.
		assert.Equal(t, id, got.EventConsumers[0].EventStore.ID)
		assert.Equal(t, id, got.EventConsumers[1].EventStore.ID)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("WithoutConsumers", func(t *testing.T) {
		s, mock, _ := newMockedEventStoreStore(t)
		id := uuid.New()

		mock.ExpectQuery(selectEventStore).
			WillReturnRows(sqlmock.NewRows(eventStoreColumns).
				AddRow(id, "event.SolanaBlockEvent", []byte(`{}`), "", "MEMORY", nil, nil))
		mock.ExpectQuery(selectEventConsumers).
			WillReturnRows(sqlmock.NewRows(eventConsumerColumns))

		got, err := s.Get(context.Background(), id)

		require.NoError(t, err)
		assert.Equal(t, id, got.ID)
		assert.Empty(t, got.EventConsumers)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("NotFound", func(t *testing.T) {
		s, mock, _ := newMockedEventStoreStore(t)

		mock.ExpectQuery(selectEventStore).WillReturnRows(sqlmock.NewRows(eventStoreColumns))

		_, err := s.Get(context.Background(), uuid.New())

		require.Error(t, err)
		assert.ErrorIs(t, err, domainerrors.ErrNotFound)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("WrapsQueryFailure", func(t *testing.T) {
		s, mock, _ := newMockedEventStoreStore(t)
		dbErr := errors.New("connection reset")

		mock.ExpectQuery(selectEventStore).WillReturnError(dbErr)

		_, err := s.Get(context.Background(), uuid.New())

		require.Error(t, err)
		assert.ErrorIs(t, err, dbErr)
		assert.NotErrorIs(t, err, domainerrors.ErrNotFound)
		assert.ErrorContains(t, err, "gorm event store store:")
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

// upsertEventConsumer upserts only the consumer's own row; its event is not
// written.
const upsertEventConsumer = `INSERT INTO "event_consumers" \("id","type","status","event_store_id","error_details","created_at","updated_at"\) VALUES \(\$1,\$2,\$3,\$4,\$5,\$6,\$7\) ON CONFLICT \("id"\) DO UPDATE SET "type"="excluded"."type","status"="excluded"."status","event_store_id"="excluded"."event_store_id","error_details"="excluded"."error_details","updated_at"="excluded"."updated_at"$`

func newStoredEventConsumer(t *testing.T, status eventstore.Status) eventstore.EventConsumer {
	t.Helper()
	c := newEventConsumer(t, "dispatch.FirstTrigger", status)
	c.EventStore = newEventStore(t)
	return c
}

func TestEventStoreStore_SaveEventConsumer(t *testing.T) {
	t.Run("UpsertsOnlyThatConsumer", func(t *testing.T) {
		s, mock, _ := newMockedEventStoreStore(t)
		c := newStoredEventConsumer(t, eventstore.Succeeded)

		mock.ExpectBegin()
		mock.ExpectExec(upsertEventConsumer).
			WithArgs(consumerArgs(c, c.EventStore.ID)...).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()

		err := s.SaveEventConsumer(context.Background(), c)

		require.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("WritesErrorDetails", func(t *testing.T) {
		s, mock, _ := newMockedEventStoreStore(t)
		c := newStoredEventConsumer(t, eventstore.Failed)
		details := "boom"
		c.ErrorDetails = &details

		mock.ExpectBegin()
		mock.ExpectExec(upsertEventConsumer).
			WithArgs(c.ID, c.Type, string(eventstore.Failed), c.EventStore.ID, details, sqlmock.AnyArg(), sqlmock.AnyArg()).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()

		err := s.SaveEventConsumer(context.Background(), c)

		require.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	// Without its event's ID, the row would be written with a nil foreign key.
	t.Run("WithoutEventStoreIDIsRejected", func(t *testing.T) {
		s, mock, _ := newMockedEventStoreStore(t)

		err := s.SaveEventConsumer(context.Background(), newEventConsumer(t, "dispatch.FirstTrigger", eventstore.Succeeded))

		require.Error(t, err)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("UpsertFailureRollsBack", func(t *testing.T) {
		s, mock, _ := newMockedEventStoreStore(t)
		dbErr := errors.New("foreign key violation")

		mock.ExpectBegin()
		mock.ExpectExec(upsertEventConsumer).WillReturnError(dbErr)
		mock.ExpectRollback()

		err := s.SaveEventConsumer(context.Background(), newStoredEventConsumer(t, eventstore.Succeeded))

		require.Error(t, err)
		assert.ErrorIs(t, err, dbErr)
		assert.ErrorContains(t, err, "gorm event store store:")
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("RunsInTransactionFromContext", func(t *testing.T) {
		s, mock, tm := newMockedEventStoreStore(t)

		mock.ExpectBegin()
		ctx, err := tm.WithNewTransactionValue(context.Background())
		require.NoError(t, err)
		mock.ExpectExec(upsertEventConsumer).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()

		err = s.SaveEventConsumer(ctx, newStoredEventConsumer(t, eventstore.Succeeded))
		require.NoError(t, err)
		require.NoError(t, tm.TransactionValue(ctx).Commit())

		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

const (
	// The oldest PENDING consumers are locked, skipping those another worker
	// already holds, so concurrent workers never claim the same consumer.
	selectPendingConsumers = `SELECT \* FROM "event_consumers" WHERE status = \$1 ORDER BY created_at ASC LIMIT \$2 FOR UPDATE SKIP LOCKED$`
	markConsumers          = `UPDATE "event_consumers" SET "status"=\$1,"updated_at"=\$2 WHERE id IN \(.+\)$`
	selectClaimedEvents    = `SELECT \* FROM "event_stores" WHERE id IN \(.+\)$`
	// Only the claimed consumers of each event are loaded, not all of them.
	selectClaimedConsumers = `SELECT \* FROM "event_consumers" WHERE "event_consumers"."event_store_id" (= \$1|IN \(.+\)) AND id IN \(.+\)$`
	selectStuckConsumerIDs = `SELECT "id" FROM "event_consumers" WHERE status = \$1 AND updated_at <= \$2 FOR UPDATE SKIP LOCKED$`
)

func consumerRow(rows *sqlmock.Rows, id uuid.UUID, consumerType string, status eventstore.Status, eventStoreID uuid.UUID) *sqlmock.Rows {
	return rows.AddRow(id, consumerType, string(status), eventStoreID, nil, nil, nil)
}

func TestEventStoreStore_ClaimPendingEvents(t *testing.T) {
	t.Run("ClaimsPendingConsumersAndReturnsTheirEvents", func(t *testing.T) {
		s, mock, _ := newMockedEventStoreStore(t)
		firstEvent, secondEvent := uuid.New(), uuid.New()
		// Two pending consumers of the first event and one of the second.
		a, b, c := uuid.New(), uuid.New(), uuid.New()

		mock.ExpectBegin()
		mock.ExpectQuery(selectPendingConsumers).
			WithArgs(string(eventstore.Pending), 10).
			WillReturnRows(consumerRow(consumerRow(consumerRow(sqlmock.NewRows(eventConsumerColumns),
				a, "dispatch.FirstTrigger", eventstore.Pending, firstEvent),
				b, "dispatch.SecondTrigger", eventstore.Pending, firstEvent),
				c, "dispatch.FirstTrigger", eventstore.Pending, secondEvent))
		mock.ExpectExec(markConsumers).
			WithArgs(string(eventstore.Processing), sqlmock.AnyArg(), a, b, c).
			WillReturnResult(sqlmock.NewResult(0, 3))
		// Each event is loaded once, however many of its consumers were claimed.
		mock.ExpectQuery(selectClaimedEvents).
			WithArgs(firstEvent, secondEvent).
			WillReturnRows(sqlmock.NewRows(eventStoreColumns).
				AddRow(firstEvent, "event.SlotEvent", []byte(`{"Slot":1}`), "00-trace-span-01", "MEMORY", nil, nil).
				AddRow(secondEvent, "event.SlotEvent", []byte(`{"Slot":2}`), "", "MEMORY", nil, nil))
		mock.ExpectQuery(selectClaimedConsumers).
			WithArgs(firstEvent, secondEvent, a, b, c).
			WillReturnRows(consumerRow(consumerRow(consumerRow(sqlmock.NewRows(eventConsumerColumns),
				a, "dispatch.FirstTrigger", eventstore.Processing, firstEvent),
				b, "dispatch.SecondTrigger", eventstore.Processing, firstEvent),
				c, "dispatch.FirstTrigger", eventstore.Processing, secondEvent))
		mock.ExpectCommit()

		got, err := s.ClaimPendingEvents(context.Background(), 10)

		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Equal(t, firstEvent, got[0].ID)
		assert.Equal(t, "event.SlotEvent", got[0].Type)
		assert.JSONEq(t, `{"Slot":1}`, string(got[0].Payload))
		assert.Equal(t, "00-trace-span-01", got[0].TraceParent)
		require.Len(t, got[0].EventConsumers, 2)
		assert.Equal(t, a, got[0].EventConsumers[0].ID)
		assert.Equal(t, b, got[0].EventConsumers[1].ID)
		assert.Equal(t, secondEvent, got[1].ID)
		require.Len(t, got[1].EventConsumers, 1)
		assert.Equal(t, c, got[1].EventConsumers[0].ID)
		for _, es := range got {
			for _, ec := range es.EventConsumers {
				assert.Equal(t, eventstore.Processing, ec.Status)
				// The relay saves each consumer on its own, by its event's ID.
				assert.Equal(t, es.ID, ec.EventStore.ID)
			}
		}
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("NothingPendingClaimsNothing", func(t *testing.T) {
		s, mock, _ := newMockedEventStoreStore(t)

		mock.ExpectBegin()
		mock.ExpectQuery(selectPendingConsumers).
			WithArgs(string(eventstore.Pending), 5).
			WillReturnRows(sqlmock.NewRows(eventConsumerColumns))
		mock.ExpectCommit()

		got, err := s.ClaimPendingEvents(context.Background(), 5)

		require.NoError(t, err)
		assert.Empty(t, got)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	// A failure at any step rolls the claim back, so no consumer is left
	// PROCESSING without its event having been handed out.
	for name, fail := range map[string]func(mock sqlmock.Sqlmock, err error){
		"SelectFailureRollsBack": func(mock sqlmock.Sqlmock, err error) {
			mock.ExpectQuery(selectPendingConsumers).WillReturnError(err)
		},
		"MarkFailureRollsBack": func(mock sqlmock.Sqlmock, err error) {
			mock.ExpectQuery(selectPendingConsumers).
				WillReturnRows(consumerRow(sqlmock.NewRows(eventConsumerColumns), uuid.New(), "dispatch.FirstTrigger", eventstore.Pending, uuid.New()))
			mock.ExpectExec(markConsumers).WillReturnError(err)
		},
		"LoadFailureRollsBack": func(mock sqlmock.Sqlmock, err error) {
			mock.ExpectQuery(selectPendingConsumers).
				WillReturnRows(consumerRow(sqlmock.NewRows(eventConsumerColumns), uuid.New(), "dispatch.FirstTrigger", eventstore.Pending, uuid.New()))
			mock.ExpectExec(markConsumers).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery(selectClaimedEvents).WillReturnError(err)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, mock, _ := newMockedEventStoreStore(t)
			dbErr := errors.New("connection reset")

			mock.ExpectBegin()
			fail(mock, dbErr)
			mock.ExpectRollback()

			got, err := s.ClaimPendingEvents(context.Background(), 5)

			require.Error(t, err)
			assert.ErrorIs(t, err, dbErr)
			assert.ErrorContains(t, err, "gorm event store store:")
			assert.Nil(t, got)
			assert.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestEventStoreStore_UpdateStuckEventConsumers(t *testing.T) {
	t.Run("ResetsConsumersProcessingSinceBeforeCutoffToPending", func(t *testing.T) {
		s, mock, _ := newMockedEventStoreStore(t)
		cutoff := time.Now().Add(-5 * time.Minute)
		first, second := uuid.New(), uuid.New()

		mock.ExpectBegin()
		mock.ExpectQuery(selectStuckConsumerIDs).
			WithArgs(string(eventstore.Processing), cutoff).
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(first).AddRow(second))
		mock.ExpectExec(markConsumers).
			WithArgs(string(eventstore.Pending), sqlmock.AnyArg(), first, second).
			WillReturnResult(sqlmock.NewResult(0, 2))
		mock.ExpectCommit()

		n, err := s.UpdateStuckEventConsumers(context.Background(), cutoff)

		require.NoError(t, err)
		assert.Equal(t, int64(2), n)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("NothingStuckUpdatesNothing", func(t *testing.T) {
		s, mock, _ := newMockedEventStoreStore(t)

		mock.ExpectBegin()
		mock.ExpectQuery(selectStuckConsumerIDs).WillReturnRows(sqlmock.NewRows([]string{"id"}))
		mock.ExpectCommit()

		n, err := s.UpdateStuckEventConsumers(context.Background(), time.Now())

		require.NoError(t, err)
		assert.Zero(t, n)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("SelectFailureRollsBack", func(t *testing.T) {
		s, mock, _ := newMockedEventStoreStore(t)
		dbErr := errors.New("connection reset")

		mock.ExpectBegin()
		mock.ExpectQuery(selectStuckConsumerIDs).WillReturnError(dbErr)
		mock.ExpectRollback()

		n, err := s.UpdateStuckEventConsumers(context.Background(), time.Now())

		require.ErrorIs(t, err, dbErr)
		assert.ErrorContains(t, err, "gorm event store store:")
		assert.Zero(t, n)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("UpdateFailureRollsBack", func(t *testing.T) {
		s, mock, _ := newMockedEventStoreStore(t)
		dbErr := errors.New("connection reset")

		mock.ExpectBegin()
		mock.ExpectQuery(selectStuckConsumerIDs).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(uuid.New()))
		mock.ExpectExec(markConsumers).WillReturnError(dbErr)
		mock.ExpectRollback()

		n, err := s.UpdateStuckEventConsumers(context.Background(), time.Now())

		require.ErrorIs(t, err, dbErr)
		assert.ErrorContains(t, err, "gorm event store store:")
		assert.Zero(t, n)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}
