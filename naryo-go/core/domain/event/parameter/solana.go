package parameter

// isValidSolanaIntegerBitSize reports whether bitSize is one of Anchor's
// integer sizes (i8/u8 to i128/u128).
func isValidSolanaIntegerBitSize(bitSize int) bool {
	switch bitSize {
	case 8, 16, 32, 64, 128:
		return true
	}
	return false
}
