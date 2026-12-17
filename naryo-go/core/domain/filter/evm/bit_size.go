package evm

// isValidIntegerBitSize reports whether bitSize is one of the EVM ABI's
// integer sizes: int<M>/uint<M> with 0 < M <= 256 and M % 8 == 0. It mirrors
// event/parameter's own EVM Uint/Int width constraint, duplicated here
// deliberately rather than exported from event/parameter.
func isValidIntegerBitSize(bitSize int) bool {
	return bitSize > 0 && bitSize <= 256 && bitSize%8 == 0
}
