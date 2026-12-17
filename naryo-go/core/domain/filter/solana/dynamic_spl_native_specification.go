package solana

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

// DynamicSplNativeSpecification is what a DynamicEventFilter builds an
// SplNativeSpecification from: the SPL instruction, with the mint read at
// MintAddressPosition, in the contract event that matched the parent filter,
// when the specification is built.
type DynamicSplNativeSpecification struct {
	Instruction         string
	MintAddressPosition *int
}

func NewDynamicSplNativeSpecification(instruction string, mintAddressPosition *int) (DynamicSplNativeSpecification, error) {
	if !IsKnownSplInstruction(instruction) {
		return DynamicSplNativeSpecification{}, domainerrors.NewInvalidFieldError(
			"Instruction", "DynamicSplNativeSpecification", "unknown SPL instruction "+instruction,
		)
	}
	if mintAddressPosition != nil && *mintAddressPosition < 0 {
		return DynamicSplNativeSpecification{}, domainerrors.NewInvalidFieldError(
			"MintAddressPosition", "DynamicSplNativeSpecification", "must not be negative",
		)
	}
	return DynamicSplNativeSpecification{Instruction: instruction, MintAddressPosition: mintAddressPosition}, nil
}

func (s DynamicSplNativeSpecification) Strategy() filter.Strategy {
	return StrategySplNative
}

// SupportsGlobalScope reports whether a filter using this specification may
// have GLOBAL scope. GLOBAL scope is not supported, as for the SplNativeSpecification it builds.
func (s DynamicSplNativeSpecification) SupportsGlobalScope() bool {
	return false
}

// EventName returns the SPL instruction name: as for SplNativeSpecification,
// the instruction itself identifies what is decoded.
func (s DynamicSplNativeSpecification) EventName() string {
	return s.Instruction
}

func (s DynamicSplNativeSpecification) AddressPosition() *int {
	return s.MintAddressPosition
}

// Build returns an SplNativeSpecification whose MintAddress is address, or
// no MintAddress when address is nil.
func (s DynamicSplNativeSpecification) Build(address *string) (filter.Specification, error) {
	var mintAddress *string
	if address != nil {
		value := *address
		mintAddress = &value
	}
	specification, err := NewSplNativeSpecification(s.Instruction, mintAddress)
	if err != nil {
		return nil, err
	}
	return specification, nil
}

var _ filter.DynamicSpecification = DynamicSplNativeSpecification{}
