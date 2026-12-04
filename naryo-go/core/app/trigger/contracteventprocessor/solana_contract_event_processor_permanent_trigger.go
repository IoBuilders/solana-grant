package contracteventprocessor

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/configurationmanager"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/logging"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/observability/metrics"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/trigger"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/decoder"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter/solana"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// SolanaContractEventProcessorPermanentTrigger is the Solana ContractEventProcessorPermanentTrigger:
// for every instruction of every transaction in a processed BlockEvent, it
// matches the invoked program against the active EventFilters and, for each
// match, decodes the instruction via Decoder and dispatches a ContractEvent
// for every payload that decodes successfully. A failed transaction emits no
// contract events, so it is skipped without being decoded; it is only
// reachable through a TransactionFilter. It ignores every other event.Event.
type SolanaContractEventProcessorPermanentTrigger struct {
	ContractEventProcessorPermanentTrigger

	decoder         decoder.Decoder
	helper          *ContractEventDispatcherHelper
	commitment      common.Commitment
	metricsRegistry *metrics.Registry
}

// NewSolanaContractEventProcessorPermanentTrigger builds a
// SolanaContractEventProcessorPermanentTrigger backed by filterManager, decoder and
// helper. commitment is stamped on every dispatched ContractEvent and must
// match the commitment the node's blocks are read at.
func NewSolanaContractEventProcessorPermanentTrigger(
	filterManager configurationmanager.FilterConfigurationManager,
	decoder decoder.Decoder,
	helper *ContractEventDispatcherHelper,
	commitment common.Commitment,
	metricsRegistry *metrics.Registry,
) *SolanaContractEventProcessorPermanentTrigger {
	return &SolanaContractEventProcessorPermanentTrigger{
		ContractEventProcessorPermanentTrigger: ContractEventProcessorPermanentTrigger{filterManager: filterManager},
		decoder:                                decoder,
		helper:                                 helper,
		commitment:                             commitment,
		metricsRegistry:                        metricsRegistry,
	}
}

// Process matches, decodes and dispatches ContractEvents for e's
// transactions.
func (t *SolanaContractEventProcessorPermanentTrigger) Process(ctx context.Context, e event.Event) error {
	return t.process(ctx, e, t.processTransaction)
}

// Supports reports whether e is a BlockEvent or RawTransactionEvent.
func (t *SolanaContractEventProcessorPermanentTrigger) Supports(e event.Event) bool {
	switch e.(type) {
	case event.SolanaBlockEvent, event.SolanaRawTransactionEvent:
		return true
	default:
		return false
	}
}

// processTransaction matches the program invoked by each of tx's
// instructions against filters and decodes every match. A failed tx is
// skipped: its instructions were rolled back, so it emitted no events. The
// first decode or dispatch error is returned.
func (t *SolanaContractEventProcessorPermanentTrigger) processTransaction(ctx context.Context, nodeID uuid.UUID, tx event.BlockTransaction, filters []*filter.EventFilter) error {
	var solanaTx event.SolanaTransaction
	switch v := tx.(type) {
	case event.SolanaTransaction:
		solanaTx = v
	case event.SolanaRawTransactionEvent:
		solanaTx = v.SolanaTransaction
	default:
		return nil
	}
	if solanaTx.HasError() {
		return nil
	}

	for _, instruction := range solanaTx.Instructions() {
		for _, f := range filters {
			if !matchesProgram(f, instruction.ProgramID) {
				continue
			}
			if !matchesAccountAddress(f, instruction.Accounts) {
				continue
			}
			if err := t.decodeAndDispatch(ctx, nodeID, solanaTx, f, instruction); err != nil {
				return err
			}
		}
	}
	return nil
}

// decodeAndDispatch decodes instruction against f's Specification and
// dispatches a ContractEvent if it decodes successfully. A nil parameters
// slice from Decoder is a non-match, not an error, per the Decoder contract.
// A decode error or a failure to build the ContractEvent is returned except an untrusted-event
// rejection that is logged as a warning instead, since anyone can provoke it.
func (t *SolanaContractEventProcessorPermanentTrigger) decodeAndDispatch(ctx context.Context, nodeID uuid.UUID, tx event.SolanaTransaction, f *filter.EventFilter, instruction event.InstructionData) error {
	raw := decoder.RawPayload{
		ProgramID: instruction.ProgramID,
		Data:      instruction.Data,
		Accounts:  instruction.Accounts,
		Inner:     instruction.Inner,
	}

	parameters, err := t.decoder.Decode(f.Specification, raw)
	if err != nil {
		if errors.Is(err, domainerrors.ErrUntrusted) {
			logging.WarnWithCtx(
				ctx,
				"solana block processor trigger: rejected untrusted event message",
				"filter", f.Name().String(),
				"signature", tx.Signature(),
				"error", err,
			)
			return nil
		}
		return fmt.Errorf(
			"solana contract event processor trigger: failed to decode instruction %d of transaction %s with filter %s: %w",
			instruction.Index, tx.Signature(), f.Name(), err,
		)
	}
	if parameters == nil {
		return nil
	}
	if !matchesAddressParameter(f, parameters) {
		return nil
	}

	eventName := f.Specification.EventName()
	if err := t.helper.Execute(ctx, nodeID, f.ID(), instruction.ProgramID, tx.Signature(), tx.Slot(), instruction.Index, parameters, eventName, t.commitment); err != nil {
		return fmt.Errorf(
			"solana contract event processor trigger: failed to dispatch contract event of transaction %s with filter %s: %w",
			tx.Signature(), f.Name(), err,
		)
	}
	t.registerMetric(ctx, eventName, nodeID)
	return nil
}

func (t *SolanaContractEventProcessorPermanentTrigger) registerMetric(ctx context.Context, eventName string, nodeID uuid.UUID) {
	if t.metricsRegistry != nil {
		counter, errCounter := t.metricsRegistry.GetCounter(metrics.EventsMetricCounter)

		if errCounter != nil {
			logging.WarnWithCtx(ctx, "error on getting metric from registry", "error", errCounter, "eventName", eventName)
		} else {
			counter.Add(ctx, 1, metric.WithAttributes(
				attribute.String(metrics.EventNameAttr, eventName),
				attribute.String(metrics.NodeIDAttr, nodeID.String()),
			))
		}
	}
}

// matchesProgram reports whether f targets programID: every GLOBAL-scope
// filter matches any program, while a CONTRACT-scope filter matches only its
// own ContractAddress.
func matchesProgram(f *filter.EventFilter, programID string) bool {
	if f.Scope == filter.ScopeGlobal {
		return true
	}
	return f.ContractAddress != nil && *f.ContractAddress == programID
}

// matchesAccountAddress reports whether accounts contains the identifying
// account address declared on f's Specification: an AnchorSpecification's
// AccountAddress, or an SplNativeSpecification's MintAddress. A program is
// deployed once but drives many accounts/instances (many token mints all
// running through the same SPL Token program, many PDAs under the same
// Anchor program); this narrows a match down to the specific instance the
// filter targets, the Solana analogue of an Ethereum contract address.
//
// An AnchorSpecification with an AddressParameterPosition is not checked
// here: its AccountAddress is compared with the decoded event instead (see
// matchesAddressParameter), because the instruction carrying an EMIT_CPI
// event does not hold the accounts of the instruction that emitted it.
func matchesAccountAddress(f *filter.EventFilter, accounts []string) bool {
	switch spec := f.Specification.(type) {
	case solana.AnchorSpecification:
		return spec.AccountAddress == nil ||
			spec.AddressParameterPosition != nil ||
			slices.Contains(accounts, *spec.AccountAddress)
	case solana.SplNativeSpecification:
		// A nil MintAddress means the filter matches regardless of mint —
		// the only option for instructions whose raw data carries no mint
		// account at all (see SplNativeDecoder).
		return spec.MintAddress == nil || slices.Contains(accounts, *spec.MintAddress)
	default:
		return false
	}
}

// matchesAddressParameter reports whether the decoded parameters satisfy the
// address restriction of f's Specification: for an AnchorSpecification with an
// AddressParameterPosition (which always comes with an AccountAddress), the
// parameter at that position must equal AccountAddress. Any other
// specification restricts nothing here. A parameter that cannot carry an
// address is a non-match, not an error: the event simply is not the one the
// filter targets.
func matchesAddressParameter(f *filter.EventFilter, parameters []parameter.ContractEventParameter) bool {
	spec, ok := f.Specification.(solana.AnchorSpecification)
	if !ok || spec.AddressParameterPosition == nil {
		return true
	}
	address, err := filter.ResolveAddress(parameters, *spec.AddressParameterPosition)
	return err == nil && address == *spec.AccountAddress
}

var _ trigger.PermanentTrigger = (*SolanaContractEventProcessorPermanentTrigger)(nil)
