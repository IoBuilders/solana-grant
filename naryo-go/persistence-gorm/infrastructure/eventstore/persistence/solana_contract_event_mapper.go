package eventstorepersistence

import (
	"encoding/json"
	"fmt"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

func FromSolanaContractEventDomain(domain event.SolanaContractEvent) (SolanaContractEvent, error) {
	parameters := make([]ContractEventParameter, 0, len(domain.Parameters()))
	for _, parameter := range domain.Parameters() {
		value, err := json.Marshal(toParameterValue(parameter.Value()))
		if err != nil {
			return SolanaContractEvent{}, fmt.Errorf("error converting from event.SolanaContractEvent: %w", err)
		}
		parameters = append(parameters, ContractEventParameter{
			Type:     string(parameter.Type()),
			Position: parameter.Position(),
			Value:    value,
		})
	}
	return SolanaContractEvent{
		NodeID:     domain.NodeID(),
		EventName:  domain.EventName(),
		Commitment: string(domain.Commitment()),
		ProgramID:  domain.ProgramID(),
		Signature:  domain.Signature(),
		Slot:       domain.Slot(),
		Index:      domain.Index(),
		FilterID:   domain.FilterID(),
		Parameters: parameters,
	}, nil
}

type nestedParameterValue struct {
	Position int    `json:"position"`
	Type     string `json:"type"`
	Value    any    `json:"value"`
}

func toParameterValue(value any) any {
	switch v := value.(type) {
	case parameter.ContractEventParameter:
		return toNestedParameterValue(v)
	case []parameter.ContractEventParameter:
		nested := make([]nestedParameterValue, len(v))
		for i, p := range v {
			nested[i] = toNestedParameterValue(p)
		}
		return nested
	default:
		return value
	}
}

func toNestedParameterValue(p parameter.ContractEventParameter) nestedParameterValue {
	return nestedParameterValue{
		Position: p.Position(),
		Type:     p.Type().String(),
		Value:    toParameterValue(p.Value()),
	}
}
