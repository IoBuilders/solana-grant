package eventmapper

import (
	"math"
	"math/big"
	"strconv"

	"github.com/google/uuid"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

type ContractEventPayload struct {
	ID         uuid.UUID                       `json:"id"`
	EventName  string                          `json:"eventName"`
	NodeID     uuid.UUID                       `json:"nodeId"`
	FilterID   *uuid.UUID                      `json:"filterId,omitempty"`
	ProgramID  string                          `json:"programId"`
	Signature  string                          `json:"signature"`
	Slot       uint64                          `json:"slot,string"`
	Parameters []ContractEventParameterPayload `json:"parameters"`
}

type ContractEventParameterPayload struct {
	Position int    `json:"position"`
	Type     string `json:"type"`
	Value    any    `json:"value"`
}

func MapContractEvent(e event.SolanaContractEvent, filterID *uuid.UUID) ContractEventPayload {
	params := e.Parameters()
	parameters := make([]ContractEventParameterPayload, len(params))
	for i, p := range params {
		parameters[i] = mapContractEventParameter(p)
	}

	return ContractEventPayload{
		ID:         e.EventID(),
		EventName:  e.EventName(),
		NodeID:     e.NodeID(),
		FilterID:   filterID,
		ProgramID:  e.ProgramID(),
		Signature:  e.Signature(),
		Slot:       e.Slot(),
		Parameters: parameters,
	}
}

func mapContractEventParameter(p parameter.ContractEventParameter) ContractEventParameterPayload {
	return ContractEventParameterPayload{
		Position: p.Position(),
		Type:     p.Type().String(),
		Value:    mapContractEventParameterValue(p.Value()),
	}
}

func mapContractEventParameterValue(value any) any {
	switch v := value.(type) {
	case *big.Int:
		return v.String()
	case float64:
		return formatFloat(v)
	case parameter.ContractEventParameter:
		return mapContractEventParameter(v)
	case []parameter.ContractEventParameter:
		nested := make([]ContractEventParameterPayload, len(v))
		for i, p := range v {
			nested[i] = mapContractEventParameter(p)
		}
		return nested
	default:
		return value
	}
}

func formatFloat(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	}
	format := byte('f')
	if abs := math.Abs(f); abs != 0 && (abs < 1e-6 || abs >= 1e21) {
		format = 'e'
	}
	return strconv.FormatFloat(f, format, -1, 64)
}
