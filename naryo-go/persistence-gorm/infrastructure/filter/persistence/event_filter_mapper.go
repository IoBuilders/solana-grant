package filterpersistence

import (
	"fmt"

	"github.com/google/uuid"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter/solana"
)

func FromEventFilterDomain(domain filter.EventFilter) EventFilter {
	var syncState *SyncState
	if domain.SyncState != nil {
		syncState = &SyncState{
			LastProcessedSlot: domain.SyncState.LastProcessedSlot,
			Status:            string(domain.SyncState.Status),
			FilterID:          domain.ID(),
		}
	}

	var splNativeSpecification *SplNativeSpecification
	var anchorSpecification *AnchorSpecification
	switch domainSpecification := domain.Specification.(type) {
	case solana.SplNativeSpecification:
		splNativeSpecification = fromSplNativeSpecificationDomain(domainSpecification, domain.ID())
	case solana.AnchorSpecification:
		anchorSpecification = fromAnchorSpecificationDomain(domainSpecification, domain.ID())
	}

	return EventFilter{
		Filter:                 FromFilterDomain(&domain),
		Scope:                  string(domain.Scope),
		ContractAddress:        domain.ContractAddress,
		SplNativeSpecification: splNativeSpecification,
		AnchorSpecification:    anchorSpecification,
		SyncState:              syncState,
	}
}

func ToEventFilterDomain(persistence EventFilter) (*filter.EventFilter, error) {
	var syncState *filter.SyncState
	var err error
	if persistence.SyncState != nil {
		syncState, err = filter.NewSyncState(persistence.ID, persistence.SyncState.LastProcessedSlot, filter.SyncStatus(persistence.SyncState.Status))
		if err != nil {
			return nil, err
		}
	}

	var specification filter.Specification
	if persistence.SplNativeSpecification != nil {
		specification, err = solana.NewSplNativeSpecification(persistence.SplNativeSpecification.Instruction, persistence.SplNativeSpecification.MintAddress)
		if err != nil {
			return nil, err
		}
	} else if persistence.AnchorSpecification != nil {
		parameters := make([]solana.ParameterDefinition, 0, len(persistence.AnchorSpecification.Parameters))
		for _, param := range persistence.AnchorSpecification.Parameters {
			domainParameter, err := toParameterDefinitionDomain(param)
			if err != nil {
				return nil, err
			}
			parameters = append(parameters, domainParameter)
		}
		specification, err = solana.NewAnchorSpecification(
			solana.AnchorSource(persistence.AnchorSpecification.Source),
			persistence.AnchorSpecification.AccountAddress,
			persistence.AnchorSpecification.AddressParameterPosition,
			persistence.AnchorSpecification.EventName,
			parameters,
		)
		if err != nil {
			return nil, err
		}
	}

	return filter.NewEventFilter(
		persistence.ID,
		filter.Name(persistence.Name),
		persistence.NodeID,
		filter.Scope(persistence.Scope),
		persistence.ContractAddress,
		specification,
		syncState,
		nil,
	)
}

func fromSplNativeSpecificationDomain(domain solana.SplNativeSpecification, filterID uuid.UUID) *SplNativeSpecification {
	return &SplNativeSpecification{
		Instruction: domain.Instruction,
		MintAddress: domain.MintAddress,
		FilterID:    filterID,
	}
}

func fromAnchorSpecificationDomain(domain solana.AnchorSpecification, filterID uuid.UUID) *AnchorSpecification {
	parameters := make([]ParameterDefinition, 0, len(domain.Parameters))
	for _, param := range domain.Parameters {
		parameters = append(parameters, fromParameterDefinitionDomain(param))
	}
	return &AnchorSpecification{
		Source:                   string(domain.Source),
		AccountAddress:           domain.AccountAddress,
		AddressParameterPosition: domain.AddressParameterPosition,
		EventName:                domain.EventName(),
		FilterID:                 filterID,
		Parameters:               parameters,
	}
}

func fromParameterDefinitionDomain(domain solana.ParameterDefinition) ParameterDefinition {
	parameterDefinition := ParameterDefinition{
		Type:     domain.Type().String(),
		Position: domain.Position(),
	}
	switch domain.Type() {
	case parameter.TypeBytesFixed:
		length := domain.(solana.BytesFixedParameterDefinition).ByteLength
		parameterDefinition.Length = &length
	case parameter.TypeFloat:
		length := domain.(solana.FloatParameterDefinition).BitSize
		parameterDefinition.Length = &length
	case parameter.TypeInt:
		length := domain.(solana.IntParameterDefinition).BitSize
		parameterDefinition.Length = &length
	case parameter.TypeUint:
		length := domain.(solana.UintParameterDefinition).BitSize
		parameterDefinition.Length = &length
	case parameter.TypeArray:
		domainParameterDefinition := domain.(solana.ArrayParameterDefinition)
		parameterDefinition.Length = domainParameterDefinition.Length
		inner := fromParameterDefinitionDomain(domainParameterDefinition.Element)
		parameterDefinition.Inner = &inner
	case parameter.TypeOption:
		domainParameterDefinition := domain.(solana.OptionParameterDefinition)
		inner := fromParameterDefinitionDomain(domainParameterDefinition.Inner)
		parameterDefinition.Inner = &inner
	case parameter.TypeStruct:
		domainParameterDefinition := domain.(solana.StructParameterDefinition)
		fields := make([]ParameterDefinition, 0, len(domainParameterDefinition.Fields))
		for _, field := range domainParameterDefinition.Fields {
			fields = append(fields, fromParameterDefinitionDomain(field))
		}
		parameterDefinition.Fields = fields
	case parameter.TypeString, parameter.TypeBool, parameter.TypeBytes, parameter.TypePublicKey:
		// Do nothing
	}
	return parameterDefinition
}

func toParameterDefinitionDomain(persistence ParameterDefinition) (solana.ParameterDefinition, error) {
	switch persistence.Type {
	case parameter.TypeBool.String():
		return solana.NewBoolParameterDefinition(persistence.Position)
	case parameter.TypeBytes.String():
		return solana.NewBytesParameterDefinition(persistence.Position)
	case parameter.TypeString.String():
		return solana.NewStringParameterDefinition(persistence.Position)
	case parameter.TypePublicKey.String():
		return solana.NewPublicKeyParameterDefinition(persistence.Position)
	case parameter.TypeBytesFixed.String():
		return solana.NewBytesFixedParameterDefinition(persistence.Position, *persistence.Length)
	case parameter.TypeFloat.String():
		return solana.NewFloatParameterDefinition(persistence.Position, *persistence.Length)
	case parameter.TypeInt.String():
		return solana.NewIntParameterDefinition(persistence.Position, *persistence.Length)
	case parameter.TypeUint.String():
		return solana.NewUintParameterDefinition(persistence.Position, *persistence.Length)
	case parameter.TypeArray.String():
		inner, err := toParameterDefinitionDomain(*persistence.Inner)
		if err != nil {
			return nil, err
		}
		return solana.NewArrayParameterDefinition(persistence.Position, inner, persistence.Length)
	case parameter.TypeOption.String():
		inner, err := toParameterDefinitionDomain(*persistence.Inner)
		if err != nil {
			return nil, err
		}
		return solana.NewOptionParameterDefinition(persistence.Position, inner)
	case parameter.TypeStruct.String():
		fields := make([]solana.ParameterDefinition, 0, len(persistence.Fields))
		for _, field := range persistence.Fields {
			domainField, err := toParameterDefinitionDomain(field)
			if err != nil {
				return nil, err
			}
			fields = append(fields, domainField)
		}
		return solana.NewStructParameterDefinition(persistence.Position, fields)
	default:
		return nil, fmt.Errorf("unknown parameter type: %s", persistence.Type)
	}
}
