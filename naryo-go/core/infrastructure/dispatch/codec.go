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
	TypeSlot           = "event.SlotEvent"
	TypeBlock          = "event.SolanaBlockEvent"
	TypeTransaction    = "event.SolanaTransactionEvent"
	TypeRawTransaction = "event.SolanaRawTransactionEvent"
	TypeContract       = "event.SolanaContractEvent"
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
		eventType, j = TypeSlot, fromSlotEvent(ev)
	case event.SolanaBlockEvent:
		eventType, j = TypeBlock, fromBlockEvent(ev)
	case event.SolanaTransactionEvent:
		eventType, j = TypeTransaction, fromTransaction(ev.SolanaTransaction)
	case event.SolanaRawTransactionEvent:
		eventType, j = TypeRawTransaction, fromTransaction(ev.SolanaTransaction)
	case event.SolanaContractEvent:
		contract, err := fromContractEvent(ev)
		if err != nil {
			return "", nil, fmt.Errorf("encoding %s: %w", TypeContract, err)
		}
		eventType, j = TypeContract, contract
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
	case TypeSlot:
		return decode(eventType, payload, slotEventJSON.toDomain)
	case TypeBlock:
		return decode(eventType, payload, blockEventJSON.toDomain)
	case TypeTransaction:
		return decode(eventType, payload, func(j transactionJSON) (event.Event, error) {
			tx, err := j.toDomain()
			if err != nil {
				return nil, err
			}
			return tx.ToSolanaTransactionEvent(), nil
		})
	case TypeRawTransaction:
		return decode(eventType, payload, func(j transactionJSON) (event.Event, error) {
			tx, err := j.toDomain()
			if err != nil {
				return nil, err
			}
			return tx.ToSolanaRawTransactionEvent(), nil
		})
	case TypeContract:
		return decode(eventType, payload, contractEventJSON.toDomain)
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
