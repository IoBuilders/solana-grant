package eventcodec

import (
	"encoding/json"
	"fmt"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/dispatch"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
)

// Event types the payloads are stored under. They are the Go type names the
// dispatcher used before the codec existed, so events already in the outbox
// still decode.
const (
	TypeSolanaSlot           = "event.SlotEvent"
	TypeSolanaBlock          = "event.SolanaBlockEvent"
	TypeSolanaTransaction    = "event.SolanaTransactionEvent"
	TypeSolanaRawTransaction = "event.SolanaRawTransactionEvent"
	TypeSolanaContract       = "event.SolanaContractEvent"
	TypeEvmBlock             = "event.EvmBlockEvent"
	TypeEvmTransaction       = "event.EvmTransactionEvent"
	TypeEvmContract          = "event.EvmContractEvent"
)

// JSONCodec encodes events as JSON types of its own and rebuilds them with their domain
// constructors, so a decoded event is validated like any other.
type JSONCodec struct{}

func NewJSONCodec() JSONCodec {
	return JSONCodec{}
}

func (JSONCodec) Encode(e event.Event) (string, []byte, error) {
	var (
		eventType string
		j         any
	)
	switch ev := e.(type) {
	case event.SlotEvent:
		eventType, j = TypeSolanaSlot, fromSlotEvent(ev)
	case event.SolanaBlockEvent:
		eventType, j = TypeSolanaBlock, fromBlockEvent(ev)
	case event.SolanaTransactionEvent:
		eventType, j = TypeSolanaTransaction, fromTransaction(ev.SolanaTransaction)
	case event.SolanaRawTransactionEvent:
		eventType, j = TypeSolanaRawTransaction, fromTransaction(ev.SolanaTransaction)
	case event.SolanaContractEvent:
		contract, err := fromContractEvent(ev)
		if err != nil {
			return "", nil, fmt.Errorf("encoding %s: %w", TypeSolanaContract, err)
		}
		eventType, j = TypeSolanaContract, contract
	case event.EvmBlockEvent:
		eventType, j = TypeEvmBlock, fromEvmBlockEvent(ev)
	case event.EvmTransactionEvent:
		eventType, j = TypeEvmTransaction, fromEvmTransaction(ev.EvmTransaction)
	case event.EvmContractEvent:
		contract, err := fromEvmContractEvent(ev)
		if err != nil {
			return "", nil, fmt.Errorf("encoding %s: %w", TypeEvmContract, err)
		}
		eventType, j = TypeEvmContract, contract
	default:
		return "", nil, fmt.Errorf("unsupported event %T", e)
	}

	payload, err := json.Marshal(j)
	if err != nil {
		return "", nil, fmt.Errorf("encoding %s: %w", eventType, err)
	}
	return eventType, payload, nil
}

func (JSONCodec) Decode(eventType string, payload []byte) (event.Event, error) {
	switch eventType {
	case TypeSolanaSlot:
		return decode(eventType, payload, slotEventJSON.toDomain)
	case TypeSolanaBlock:
		return decode(eventType, payload, blockEventJSON.toDomain)
	case TypeSolanaTransaction:
		return decode(eventType, payload, func(j transactionJSON) (event.Event, error) {
			tx, err := j.toDomain()
			if err != nil {
				return nil, err
			}
			return tx.ToSolanaTransactionEvent(), nil
		})
	case TypeSolanaRawTransaction:
		return decode(eventType, payload, func(j transactionJSON) (event.Event, error) {
			tx, err := j.toDomain()
			if err != nil {
				return nil, err
			}
			return tx.ToSolanaRawTransactionEvent(), nil
		})
	case TypeSolanaContract:
		return decode(eventType, payload, contractEventJSON.toDomain)
	case TypeEvmBlock:
		return decode(eventType, payload, evmBlockEventJSON.toDomain)
	case TypeEvmTransaction:
		return decode(eventType, payload, func(j evmTransactionJSON) (event.Event, error) {
			tx, err := j.toDomain()
			if err != nil {
				return nil, err
			}
			return tx.ToEvmTransactionEvent(), nil
		})
	case TypeEvmContract:
		return decode(eventType, payload, evmContractEventJSON.toDomain)
	default:
		return nil, fmt.Errorf("unknown event type: %s", eventType)
	}
}

// decode unmarshals payload into a D and turns it into its event.
func decode[D any](eventType string, payload []byte, toDomain func(D) (event.Event, error)) (event.Event, error) {
	var j D
	if err := json.Unmarshal(payload, &j); err != nil {
		return nil, fmt.Errorf("decoding %s: %w", eventType, err)
	}
	e, err := toDomain(j)
	if err != nil {
		return nil, fmt.Errorf("decoding %s: %w", eventType, err)
	}
	return e, nil
}

var _ dispatch.EventCodec = JSONCodec{}
