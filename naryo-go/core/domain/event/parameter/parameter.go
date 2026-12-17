package parameter

// ContractEventParameter is a single decoded argument of a contract event.
// The shapes every chain shares have a chain-agnostic implementation (e.g.
// BoolParameter, ArrayParameter); the ones that differ per chain have a
// chain-prefixed one (e.g. SolanaIntParameter, EvmIntParameter).
type ContractEventParameter interface {
	Type() Type
	Position() int
	Value() any
}
