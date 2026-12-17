package parameter

// isValidEvmIntegerBitSize reports whether bitSize is one of the EVM ABI's
// integer sizes: int<M>/uint<M> with 0 < M <= 256 and M % 8 == 0.
func isValidEvmIntegerBitSize(bitSize int) bool {
	return bitSize > 0 && bitSize <= 256 && bitSize%8 == 0
}
