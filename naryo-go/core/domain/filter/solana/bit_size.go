package solana

// isValidIntegerBitSize mirrors event/parameter's own Solana Uint/Int width
// constraint (Anchor's 8/16/32/64/128-bit integers). Duplicated here
// deliberately rather than exported from event/parameter.
func isValidIntegerBitSize(bitSize int) bool {
	switch bitSize {
	case 8, 16, 32, 64, 128:
		return true
	}
	return false
}
