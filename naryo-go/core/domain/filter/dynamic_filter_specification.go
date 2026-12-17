package filter

// DynamicSpecification is the chain-specific description a DynamicEventFilter
// builds a Specification from. It is the template-side counterpart of
// Specification: it carries the same decoding metadata, but no address, plus
// where to find that address in the contract event that triggers the build.
// Each chain package provides its own concrete implementations (see the
// solana package).
type DynamicSpecification interface {
	Strategy() Strategy

	// AddressPosition is the 0-based position, among the parameters of the
	// contract event that matched the parent filter, of the parameter
	// holding the address the built Specification is restricted to. It is
	// nil when the built Specification is not restricted to any address.
	AddressPosition() *int

	// Build returns the Specification for address, the value read at
	// AddressPosition (nil when AddressPosition is nil). What the address
	// restricts is strategy-specific (e.g. an Anchor account, or an SPL
	// mint).
	Build(address *string) (Specification, error)

	// SupportsGlobalScope reports whether a DynamicEventFilter using this
	// specification may have GLOBAL scope. It must agree with the
	// SupportsGlobalScope of the Specification that Build returns, since the
	// built EventFilter inherits the template's scope.
	SupportsGlobalScope() bool
}
