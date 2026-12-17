package evm

import "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"

// Evm matching strategies, as filter.Strategy values. They discriminate how
// a Filter decodes and matches a Evm event: Solidity smart contracts (SOLIDITY).
// Each chain package contributes its own strategy values so the generic filter package stays chain-agnostic.
const (
	StrategySolidity filter.Strategy = "SOLIDITY"
)
