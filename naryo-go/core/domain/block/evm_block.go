package block

import "math/big"

// EvmBlock mirrors the result of the EVM eth_getBlockByNumber RPC call, with
// its full transactions. Byte strings (hashes, addresses, LogsBloom) are kept
// as the 0x-prefixed hex the node returns.
type EvmBlock struct {
	BlockNumber  uint64
	BlockHash    string
	LogsBloom    string
	Size         uint64
	GasUsed      uint64
	Timestamp    uint64
	Transactions []EvmTransaction
}

// Number returns the block's number.
func (b EvmBlock) Number() uint64 { return b.BlockNumber }

// Hash returns the block's hash.
func (b EvmBlock) Hash() string { return b.BlockHash }

func (EvmBlock) block() {}

// EvmTransaction mirrors a single transaction within an EvmBlock. It says what
// was sent, not whether it succeeded: that is in its EvmReceipt.
type EvmTransaction struct {
	Hash                 string
	BlockHash            string
	BlockNumber          uint64
	TransactionIndex     uint64
	TransactionType      uint8
	ChainID              *big.Int
	From                 string
	To                   *string
	Nonce                uint64
	Gas                  uint64
	GasPrice             *big.Int
	MaxPriorityFeePerGas *big.Int
	MaxFeePerGas         *big.Int
	Value                *big.Int
	Input                string
}

// EvmLog mirrors a log emitted by a transaction, as eth_getLogs and
// eth_getTransactionReceipt return it. Topics[0] is the hash of the event's
// signature, except for an anonymous event.
type EvmLog struct {
	Address          string
	Topics           []string
	Data             string
	BlockNumber      uint64
	BlockHash        string
	TransactionHash  string
	TransactionIndex uint64
	Index            uint64
	Removed          bool
}

// EvmReceipt mirrors the result of the EVM eth_getTransactionReceipt RPC call.
type EvmReceipt struct {
	TransactionHash string
	BlockHash       string
	BlockNumber     uint64
	Status          *uint64 // 1 success, 0 failure; nil before the Byzantium fork
	LogsBloom       string
	Logs            []EvmLog
	// RevertReason is set only by the nodes that add it to the receipt (e.g.
	// Besu, when configured to).
	RevertReason *string
}

// HasError reports whether the transaction failed.
func (r EvmReceipt) HasError() bool { return r.Status != nil && *r.Status == 0 }

var _ Block = (*EvmBlock)(nil)
