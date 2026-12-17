package config

import (
	"fmt"
	"slices"

	"github.com/google/uuid"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/descriptor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter/evm"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter/solana"
)

// FilterProperties is the raw shape of a filter as it appears in the YAML.
// Its fields are a superset across every supported node type/filter type
// combination (Solana, Hedera, EVM...); not every field is populated for
// every filter — which combination is valid is decided by the domain
// mapper, not here. Statuses only applies to TRANSACTION filters (mapped to
// filter.TransactionStatus, SUCCESS/FAILED); an EVENT filter setting it is
// rejected, since contract events are only emitted from successful
// transactions. DynamicFilters only applies to EVENT filters: a TRANSACTION
// filter setting it is rejected, since only contract events build new
// filters out of their parameters.
type FilterProperties struct {
	ID              string                        `mapstructure:"id"`
	Name            string                        `mapstructure:"name"`
	NodeID          string                        `mapstructure:"nodeId"`
	Type            string                        `mapstructure:"type"` // e.g. TRANSACTION, EVENT
	IdentifierType  string                        `mapstructure:"identifierType"`
	Value           []string                      `mapstructure:"value"`
	Scope           string                        `mapstructure:"scope"`
	ContractAddress *string                       `mapstructure:"contractAddress"`
	Specification   FilterSpecificationProperties `mapstructure:"specification"`
	Statuses        []string                      `mapstructure:"statuses"`
	DynamicFilters  []*DynamicFilterProperties    `mapstructure:"dynamicFilters"`
}

// AddressParameterPosition only applies to ANCHOR specifications: it is the
// 0-based position, among the event's own parameters, of the one that must
// equal AccountAddress (see solana.AnchorSpecification).
type FilterSpecificationProperties struct {
	Signature                string  `mapstructure:"signature"`
	Source                   string  `mapstructure:"source"`
	Strategy                 string  `mapstructure:"strategy"`
	Instruction              string  `mapstructure:"instruction"`
	MintAddress              *string `mapstructure:"mintAddress"`
	AccountAddress           *string `mapstructure:"accountAddress"`
	AddressParameterPosition *int    `mapstructure:"addressParameterPosition"`
}

// DynamicFilterProperties is the raw shape of a dynamic filter template, set
// under a fixed EVENT filter's dynamicFilters. It mirrors FilterProperties,
// but carries no id or nodeId (the built filter gets an ID derived from the
// parent, the template and the addresses it resolved, and the parent's node),
// and names addresses by the 0-based position of the contract event parameter
// holding them instead of by value. The one exception is ContractAddress: an
// EVENT template of CONTRACT scope sets either it (a literal contract address)
// or ContractAddressPosition (the position of the parameter holding the
// contract address, read when a filter is built).
type DynamicFilterProperties struct {
	Name                    string                               `mapstructure:"name"`
	Type                    string                               `mapstructure:"type"` // e.g., TRANSACTION, EVENT
	Scope                   string                               `mapstructure:"scope"`
	ContractAddress         *string                              `mapstructure:"contractAddress"`
	ContractAddressPosition *int                                 `mapstructure:"contractAddressPosition"`
	IdentifierType          string                               `mapstructure:"identifierType"`
	ValuePositions          []int                                `mapstructure:"valuePositions"`
	Statuses                []string                             `mapstructure:"statuses"`
	Specification           DynamicFilterSpecificationProperties `mapstructure:"specification"`
}

// DynamicFilterSpecificationProperties names the specification's address by
// position only. AccountAddress and MintAddress are decoded solely so that a
// literal address set by mistake is rejected rather than silently dropped.
// MintAddressPosition and AccountAddressPosition are positions in the event
// that matched the parent filter; AddressParameterPosition, in contrast, is a
// position in the event the built filter itself will match (see
// FilterSpecificationProperties).
type DynamicFilterSpecificationProperties struct {
	Signature                string  `mapstructure:"signature"`
	Source                   string  `mapstructure:"source"`
	Strategy                 string  `mapstructure:"strategy"`
	Instruction              string  `mapstructure:"instruction"`
	MintAddressPosition      *int    `mapstructure:"mintAddressPosition"`
	AccountAddressPosition   *int    `mapstructure:"accountAddressPosition"`
	AddressParameterPosition *int    `mapstructure:"addressParameterPosition"`
	MintAddress              *string `mapstructure:"mintAddress"`
	AccountAddress           *string `mapstructure:"accountAddress"`
}

func (fc *FilterProperties) Map() (filter.Filter, error) {
	t := fc.Type
	id, err := uuid.Parse(fc.ID)
	if err != nil {
		return nil, err
	}
	nodeID, err := uuid.Parse(fc.NodeID)
	if err != nil {
		return nil, err
	}
	switch t {
	case filter.FilterTypeEvent.String():
		if len(fc.Statuses) > 0 {
			return nil, fmt.Errorf("statuses is not supported for EVENT filters: only TRANSACTION filters accept statuses")
		}
		spec, err := fc.Specification.toDomain()
		if err != nil {
			return nil, err
		}
		dynamicFilters := make([]filter.DynamicFilter, 0, len(fc.DynamicFilters))
		for i, dynamicFilterProperties := range fc.DynamicFilters {
			if dynamicFilterProperties == nil {
				return nil, fmt.Errorf("dynamicFilters entry %d is empty", i)
			}
			dynamicFilter, mapErr := dynamicFilterProperties.toDomain()
			if mapErr != nil {
				return nil, mapErr
			}
			dynamicFilters = append(dynamicFilters, dynamicFilter)
		}
		return filter.NewEventFilter(
			id, filter.Name(fc.Name), nodeID, filter.Scope(fc.Scope), fc.ContractAddress, spec, nil, dynamicFilters,
		)
	case filter.FilterTypeTransaction.String():
		if len(fc.DynamicFilters) > 0 {
			return nil, fmt.Errorf("dynamicFilters is not supported for TRANSACTION filters: only EVENT filters accept dynamicFilters")
		}
		statuses := make([]filter.TransactionStatus, 0, len(fc.Statuses))
		for _, status := range fc.Statuses {
			statuses = append(statuses, filter.TransactionStatus(status))
		}
		return filter.NewTransactionFilter(id, filter.Name(fc.Name), nodeID, filter.IdentifierType(fc.IdentifierType), fc.Value, statuses)
	default:
		return nil, fmt.Errorf("unsupported filter type: %s", t)
	}
}

// toDomain maps a dynamic filter template to its domain counterpart. As for
// FilterProperties, statuses only apply to TRANSACTION templates.
func (dc *DynamicFilterProperties) toDomain() (filter.DynamicFilter, error) {
	switch dc.Type {
	case filter.FilterTypeEvent.String():
		if len(dc.Statuses) > 0 {
			return nil, fmt.Errorf("statuses is not supported for EVENT dynamic filters: only TRANSACTION dynamic filters accept statuses")
		}
		if dc.Specification.AccountAddress != nil || dc.Specification.MintAddress != nil {
			return nil, fmt.Errorf(
				"accountAddress/mintAddress is not supported for dynamic filters: use accountAddressPosition/mintAddressPosition",
			)
		}
		spec, err := dc.Specification.toDomain()
		if err != nil {
			return nil, err
		}
		dynamicFilter, err := filter.NewDynamicEventFilter(
			filter.Name(dc.Name), filter.Scope(dc.Scope), dc.ContractAddress, dc.ContractAddressPosition, spec,
		)
		if err != nil {
			return nil, err
		}
		return dynamicFilter, nil
	case filter.FilterTypeTransaction.String():
		statuses := make([]filter.TransactionStatus, 0, len(dc.Statuses))
		for _, status := range dc.Statuses {
			statuses = append(statuses, filter.TransactionStatus(status))
		}
		dynamicFilter, err := filter.NewDynamicTransactionFilter(
			filter.Name(dc.Name), filter.IdentifierType(dc.IdentifierType), dc.ValuePositions, statuses,
		)
		if err != nil {
			return nil, err
		}
		return dynamicFilter, nil
	default:
		return nil, fmt.Errorf("unsupported dynamic filter type: %s", dc.Type)
	}
}

// toDomain maps a dynamic filter template's specification to its domain
// counterpart, by strategy. The template carries no address: it names the
// position, in the event that matched the parent filter, the address is read
// from when a filter is built out of it.
func (sp DynamicFilterSpecificationProperties) toDomain() (filter.DynamicSpecification, error) {
	switch sp.Strategy {
	case solana.StrategyAnchor.String():
		if sp.MintAddressPosition != nil {
			return nil, fmt.Errorf("mintAddressPosition is not supported for ANCHOR dynamic filters: use accountAddressPosition")
		}
		eventName, parameters, err := parseAnchorSignature(sp.Signature)
		if err != nil {
			return nil, err
		}
		spec, err := solana.NewDynamicAnchorSpecification(
			solana.AnchorSource(sp.Source), sp.AccountAddressPosition, sp.AddressParameterPosition, eventName, parameters,
		)
		if err != nil {
			return nil, err
		}
		return spec, nil
	case solana.StrategySplNative.String():
		if sp.AccountAddressPosition != nil {
			return nil, fmt.Errorf("accountAddressPosition is not supported for SPL_NATIVE dynamic filters: use mintAddressPosition")
		}
		if sp.AddressParameterPosition != nil {
			return nil, fmt.Errorf("addressParameterPosition is not supported for SPL_NATIVE specifications: only ANCHOR accepts it")
		}
		spec, err := solana.NewDynamicSplNativeSpecification(sp.Instruction, sp.MintAddressPosition)
		if err != nil {
			return nil, err
		}
		return spec, nil
	case evm.StrategySolidity.String():
		if err := rejectSolidityUnsupported(map[string]bool{
			"source":                   sp.Source != "",
			"instruction":              sp.Instruction != "",
			"mintAddressPosition":      sp.MintAddressPosition != nil,
			"accountAddressPosition":   sp.AccountAddressPosition != nil,
			"addressParameterPosition": sp.AddressParameterPosition != nil,
		}); err != nil {
			return nil, fmt.Errorf("%w: use the dynamic filter's contractAddressPosition", err)
		}
		eventName, parameters, err := parseSoliditySignature(sp.Signature)
		if err != nil {
			return nil, err
		}
		spec, err := evm.NewDynamicSoliditySpecification(eventName, parameters)
		if err != nil {
			return nil, err
		}
		return spec, nil
	default:
		return nil, fmt.Errorf("unsupported dynamic filter strategy: %s", sp.Strategy)
	}
}

// toDomain maps a filter specification to its domain counterpart, by
// strategy. An unknown strategy maps to no specification, which the filter
// constructors reject.
func (sp FilterSpecificationProperties) toDomain() (filter.Specification, error) {
	switch sp.Strategy {
	case solana.StrategyAnchor.String():
		eventName, parameters, err := parseAnchorSignature(sp.Signature)
		if err != nil {
			return nil, err
		}
		spec, err := solana.NewAnchorSpecification(
			solana.AnchorSource(sp.Source), sp.AccountAddress, sp.AddressParameterPosition, eventName, parameters,
		)
		if err != nil {
			return nil, err
		}
		return spec, nil
	case solana.StrategySplNative.String():
		if sp.AddressParameterPosition != nil {
			return nil, fmt.Errorf("addressParameterPosition is not supported for SPL_NATIVE specifications: only ANCHOR accepts it")
		}
		spec, err := solana.NewSplNativeSpecification(sp.Instruction, sp.MintAddress)
		if err != nil {
			return nil, err
		}
		return spec, nil
	case evm.StrategySolidity.String():
		if err := rejectSolidityUnsupported(map[string]bool{
			"source":                   sp.Source != "",
			"instruction":              sp.Instruction != "",
			"mintAddress":              sp.MintAddress != nil,
			"accountAddress":           sp.AccountAddress != nil,
			"addressParameterPosition": sp.AddressParameterPosition != nil,
		}); err != nil {
			return nil, fmt.Errorf("%w: use the filter's contractAddress", err)
		}
		eventName, parameters, err := parseSoliditySignature(sp.Signature)
		if err != nil {
			return nil, err
		}
		spec, err := evm.NewSoliditySpecification(eventName, parameters)
		if err != nil {
			return nil, err
		}
		return spec, nil
	default:
		return nil, nil
	}
}

// rejectSolidityUnsupported reports the first, in name order, of the
// specification properties set in setByName: a SOLIDITY specification is
// described by its signature alone, so a Solana-only property set on it is a
// mistake to reject rather than silently drop.
func rejectSolidityUnsupported(setByName map[string]bool) error {
	names := make([]string, 0, len(setByName))
	for name, set := range setByName {
		if set {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	slices.Sort(names)
	return fmt.Errorf("%s is not supported for %s specifications", names[0], evm.StrategySolidity)
}

var _ descriptor.Filter = (*FilterProperties)(nil)
