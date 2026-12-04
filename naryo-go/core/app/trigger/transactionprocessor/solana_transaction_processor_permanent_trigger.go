package transactionprocessor

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/configurationmanager"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/dispatch"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/observability/metrics"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/trigger"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// SolanaTransactionProcessorPermanentTrigger is the Solana
// TransactionProcessorPermanentTrigger: for every transaction in a
// processed BlockEvent, it dispatches the transaction once if any active
// TransactionFilter matches it. It ignores every other event.Event.
// Before dispatch, a failed transaction is decorated with its
// DecodedError result so that every consumer of the dispatched event --
// not just one broadcaster type -- receives the decoded reason.
type SolanaTransactionProcessorPermanentTrigger struct {
	TransactionProcessorPermanentTrigger

	dispatcher      dispatch.Dispatcher
	registryManager configurationmanager.ProgramErrorRegistryConfigurationManager
	metricsRegistry *metrics.Registry
}

// NewSolanaTransactionProcessorPermanentTrigger builds a
// SolanaTransactionProcessorPermanentTrigger backed by filterManager,
// dispatcher, and registryManager.
func NewSolanaTransactionProcessorPermanentTrigger(
	filterManager configurationmanager.FilterConfigurationManager,
	dispatcher dispatch.Dispatcher,
	registryManager configurationmanager.ProgramErrorRegistryConfigurationManager,
	metricsRegistry *metrics.Registry,
) *SolanaTransactionProcessorPermanentTrigger {
	return &SolanaTransactionProcessorPermanentTrigger{
		TransactionProcessorPermanentTrigger: TransactionProcessorPermanentTrigger{filterManager: filterManager},
		dispatcher:                           dispatcher,
		registryManager:                      registryManager,
		metricsRegistry:                      metricsRegistry,
	}
}

// Process dispatches every transaction in e that matches at least one
// active TransactionFilter, once.
func (t *SolanaTransactionProcessorPermanentTrigger) Process(ctx context.Context, e event.Event) error {
	return t.process(ctx, e, t.processTransaction)
}

// Supports reports whether e is a BlockEvent or RawTranasactionEvent.
func (t *SolanaTransactionProcessorPermanentTrigger) Supports(e event.Event) bool {
	switch e.(type) {
	case event.SolanaBlockEvent, event.SolanaRawTransactionEvent:
		return true
	default:
		return false
	}
}

// processTransaction dispatches the SolanaTransactionEvent built from tx
// once if any of filters matches it, however many do: the dispatched event
// carries no filter, so a copy per matching filter would only duplicate the
// same broadcast and store write (Java Naryo dispatches once per filter;
// this intentionally doesn't). A failed transaction is decorated with its
// decoded reason (see decodeError) before dispatch; if the program error
// registry fails to load, nothing is dispatched and the error is returned. tx
// that doesn't assert to a SolanaTransaction (i.e. isn't Solana) is never
// dispatched.
func (t *SolanaTransactionProcessorPermanentTrigger) processTransaction(ctx context.Context, tx event.BlockTransaction, filters []*filter.TransactionFilter) error {
	var solanaTx event.SolanaTransaction
	switch v := tx.(type) {
	case event.SolanaTransaction:
		solanaTx = v
	case event.SolanaRawTransactionEvent:
		solanaTx = v.SolanaTransaction
	default:
		return nil
	}
	matches := slices.ContainsFunc(filters, func(f *filter.TransactionFilter) bool {
		return f.Matches(solanaTx)
	})
	if !matches {
		return nil
	}

	decorated, err := t.decodeError(ctx, solanaTx.ToSolanaTransactionEvent())
	if err != nil {
		return err
	}
	err = t.dispatcher.Dispatch(ctx, decorated)
	if err == nil {
		t.registerMetric(ctx, decorated.NodeID(), !decorated.HasError())
	}
	return err
}

// decodeError returns tx decorated with its DecodedError result when tx is
// a failed SolanaTransactionEvent, or tx unchanged otherwise -- including
// when DecodedError finds nothing to report. A failure to load the program
// error registry is returned.
func (t *SolanaTransactionProcessorPermanentTrigger) decodeError(ctx context.Context, tx event.TransactionEvent) (event.TransactionEvent, error) {
	solanaTx, ok := tx.(event.SolanaTransactionEvent)
	if !ok || !solanaTx.HasError() {
		return tx, nil
	}

	registry, err := t.registryManager.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf(
			"solana transaction processor trigger: failed to load program error registry for transaction %s: %w",
			solanaTx.Signature(), err,
		)
	}

	reason, ok := solanaTx.DecodedError(registry)
	if !ok {
		return tx, nil
	}
	return solanaTx.WithDecodedReason(reason), nil
}

func (t *SolanaTransactionProcessorPermanentTrigger) registerMetric(ctx context.Context, nodeID uuid.UUID, success bool) {
	if t.metricsRegistry != nil {
		counter, errCounter := t.metricsRegistry.GetCounter(metrics.EventsMetricCounter)

		if errCounter != nil {
			logging.WarnWithCtx(ctx, "error on getting metric from registry", "error", errCounter, metrics.EventNameAttr, "Transaction", "success", success)
		} else {
			counter.Add(ctx, 1, metric.WithAttributes(
				attribute.String(metrics.EventNameAttr, "Transaction"),
				attribute.String(metrics.NodeIDAttr, nodeID.String()),
				attribute.Bool(metrics.SuccessAttr, success),
			))
		}
	}
}

var _ trigger.PermanentTrigger = (*SolanaTransactionProcessorPermanentTrigger)(nil)
