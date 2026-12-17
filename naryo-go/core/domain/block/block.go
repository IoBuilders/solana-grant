package block

// Block is the chain-agnostic view of a block fetched from a Node. Number is
// the block's position in the chain (the slot on Solana, the block number on
// EVM chains) and Hash its hash. Block is closed to this package: every chain
// defines its own block type here.
type Block interface {
	Number() uint64
	Hash() string
	block()
}
