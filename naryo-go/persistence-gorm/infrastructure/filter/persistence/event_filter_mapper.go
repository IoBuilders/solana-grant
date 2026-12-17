package filterpersistence

import (
	"fmt"
	"sort"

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
		parameters := make([]filter.ParameterDefinition, 0, len(persistence.AnchorSpecification.Parameters))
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

const (
	enumParameterDefinitionType        = "ENUM"
	enumVariantParameterDefinitionType = "ENUM_VARIANT"
)

func fromParameterDefinitionDomain(domain filter.ParameterDefinition) ParameterDefinition {
	if enumDefinition, ok := domain.(solana.EnumParameterDefinition); ok {
		return fromEnumParameterDefinitionDomain(enumDefinition)
	}
	parameterDefinition := ParameterDefinition{
		Type:     domain.Type().String(),
		Position: domain.Position(),
	}
	switch domain.Type() {
	case parameter.TypeBytesFixed:
		length := domain.(filter.BytesFixedParameterDefinition).ByteLength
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
		domainParameterDefinition := domain.(filter.ArrayParameterDefinition)
		parameterDefinition.Length = domainParameterDefinition.Length
		inner := fromParameterDefinitionDomain(domainParameterDefinition.Element)
		parameterDefinition.Inner = &inner
	case parameter.TypeOption:
		domainParameterDefinition := domain.(solana.OptionParameterDefinition)
		inner := fromParameterDefinitionDomain(domainParameterDefinition.Inner)
		parameterDefinition.Inner = &inner
	case parameter.TypeStruct:
		domainParameterDefinition := domain.(filter.StructParameterDefinition)
		fields := make([]ParameterDefinition, 0, len(domainParameterDefinition.Fields))
		for _, field := range domainParameterDefinition.Fields {
			fields = append(fields, fromParameterDefinitionDomain(field))
		}
		parameterDefinition.Fields = fields
	case parameter.TypeString, parameter.TypeBool, parameter.TypeBytes, parameter.TypePublicKey:
		// Do nothing
	case parameter.TypeAddress:
		// EVM-only: no Solana parameter definition has this type
	}
	return parameterDefinition
}

func fromEnumParameterDefinitionDomain(domain solana.EnumParameterDefinition) ParameterDefinition {
	variants := make([]ParameterDefinition, 0, len(domain.Variants))
	for index, fields := range domain.Variants {
		variantFields := make([]ParameterDefinition, 0, len(fields))
		for _, field := range fields {
			variantFields = append(variantFields, fromParameterDefinitionDomain(field))
		}
		fieldCount := len(fields)
		variants = append(variants, ParameterDefinition{
			Type:     enumVariantParameterDefinitionType,
			Position: index,
			Length:   &fieldCount,
			Fields:   variantFields,
		})
	}
	variantCount := len(domain.Variants)
	return ParameterDefinition{
		Type:     enumParameterDefinitionType,
		Position: domain.Position(),
		Length:   &variantCount,
		Fields:   variants,
	}
}

func toEnumParameterDefinitionDomain(persistence ParameterDefinition) (filter.ParameterDefinition, error) {
	if err := requireLoadedChildren(persistence); err != nil {
		return nil, err
	}
	variantRows := sortedByPosition(persistence.Fields)
	variants := make([][]filter.ParameterDefinition, 0, len(variantRows))
	for index, variantRow := range variantRows {
		if variantRow.Type != enumVariantParameterDefinitionType || variantRow.Position != index {
			return nil, fmt.Errorf("enum parameter definition %s: expected variant %d, got %s at position %d", persistence.ID, index, variantRow.Type, variantRow.Position)
		}
		if err := requireLoadedChildren(variantRow); err != nil {
			return nil, err
		}
		fieldRows := sortedByPosition(variantRow.Fields)
		var fields []filter.ParameterDefinition
		for _, fieldRow := range fieldRows {
			field, err := toParameterDefinitionDomain(fieldRow)
			if err != nil {
				return nil, err
			}
			fields = append(fields, field)
		}
		variants = append(variants, fields)
	}
	return solana.NewEnumParameterDefinition(persistence.Position, variants)
}

func requireLoadedChildren(row ParameterDefinition) error {
	if row.Length == nil || *row.Length != len(row.Fields) {
		return fmt.Errorf("%s parameter definition %s: loaded %d child definitions, saved with %v (tree deeper than the preload depth?)", row.Type, row.ID, len(row.Fields), lengthString(row.Length))
	}
	return nil
}

func lengthString(length *int) string {
	if length == nil {
		return "none"
	}
	return fmt.Sprint(*length)
}

func sortedByPosition(rows []ParameterDefinition) []ParameterDefinition {
	sorted := make([]ParameterDefinition, len(rows))
	copy(sorted, rows)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Position < sorted[j].Position })
	return sorted
}

func toParameterDefinitionDomain(persistence ParameterDefinition) (filter.ParameterDefinition, error) {
	switch persistence.Type {
	case enumParameterDefinitionType:
		return toEnumParameterDefinitionDomain(persistence)
	case parameter.TypeBool.String():
		return filter.NewBoolParameterDefinition(persistence.Position)
	case parameter.TypeBytes.String():
		return filter.NewBytesParameterDefinition(persistence.Position)
	case parameter.TypeString.String():
		return filter.NewStringParameterDefinition(persistence.Position)
	case parameter.TypePublicKey.String():
		return solana.NewPublicKeyParameterDefinition(persistence.Position)
	case parameter.TypeBytesFixed.String():
		return filter.NewBytesFixedParameterDefinition(persistence.Position, *persistence.Length)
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
		return filter.NewArrayParameterDefinition(persistence.Position, inner, persistence.Length)
	case parameter.TypeOption.String():
		inner, err := toParameterDefinitionDomain(*persistence.Inner)
		if err != nil {
			return nil, err
		}
		return solana.NewOptionParameterDefinition(persistence.Position, inner)
	case parameter.TypeStruct.String():
		fields := make([]filter.ParameterDefinition, 0, len(persistence.Fields))
		for _, field := range persistence.Fields {
			domainField, err := toParameterDefinitionDomain(field)
			if err != nil {
				return nil, err
			}
			fields = append(fields, domainField)
		}
		return filter.NewStructParameterDefinition(persistence.Position, fields)
	default:
		return nil, fmt.Errorf("unknown parameter type: %s", persistence.Type)
	}
}
