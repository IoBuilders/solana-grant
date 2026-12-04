package solana

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/mr-tron/base58"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
)

// rpcBlock is the getBlock result shape for encoding=json, rewards=false.
//
// encoding=json (not jsonParsed) is what keeps every instruction decodable:
// jsonParsed replaces the instructions of programs the node recognizes (the
// SPL Token programs among them) with a parsed summary carrying neither the
// raw instruction data nor the instruction's ordered account list, both of
// which the decoders need. With encoding=json every instruction, top-level
// or inner, arrives compiled: raw base58 data plus indices into the
// transaction's account keys.
type rpcBlock struct {
	BlockHeight       *uint64          `json:"blockHeight"`
	BlockTime         *int64           `json:"blockTime"`
	Blockhash         string           `json:"blockhash"`
	ParentSlot        uint64           `json:"parentSlot"`
	PreviousBlockhash string           `json:"previousBlockhash"`
	Transactions      []rpcTransaction `json:"transactions"`
}

type rpcTransaction struct {
	Meta        rpcTransactionMeta     `json:"meta"`
	Transaction rpcTransactionEnvelope `json:"transaction"`
}

type rpcTransactionEnvelope struct {
	Signatures []string          `json:"signatures"`
	Message    rpcTransactionMsg `json:"message"`
}

// rpcTransactionMsg is a transaction message. AccountKeys only lists the
// keys stored in the message itself: a versioned transaction's keys loaded
// from address lookup tables are in rpcTransactionMeta.LoadedAddresses.
type rpcTransactionMsg struct {
	AccountKeys  []string         `json:"accountKeys"`
	Instructions []rpcInstruction `json:"instructions"`
}

type rpcTransactionMeta struct {
	// Err is left raw: on success the RPC sends the JSON literal null,
	// otherwise an error object whose shape depends on the failure. Unlike
	// unmarshalling into a pointer, json.RawMessage captures "null" verbatim
	// rather than leaving the field nil, so toDomain checks for it explicitly.
	Err               json.RawMessage     `json:"err"`
	LogMessages       []string            `json:"logMessages"`
	InnerInstructions []innerInstruction  `json:"innerInstructions"`
	LoadedAddresses   *rpcLoadedAddresses `json:"loadedAddresses"`
}

// rpcLoadedAddresses are the account keys a versioned transaction loads
// from address lookup tables. Instruction account indices address them
// after the message's own AccountKeys: writable ones first, then readonly.
type rpcLoadedAddresses struct {
	Writable []string `json:"writable"`
	Readonly []string `json:"readonly"`
}

// rpcInstruction is one compiled instruction: its program and accounts are
// indices into the transaction's account keys (see accountKeys), and Data
// is the raw instruction data, base58-encoded.
type rpcInstruction struct {
	ProgramIDIndex int    `json:"programIdIndex"`
	Accounts       []int  `json:"accounts"`
	Data           string `json:"data"`
}

type innerInstruction struct {
	Index        uint8            `json:"index"`
	Instructions []rpcInstruction `json:"instructions"`
}

// toDomain maps ri to a block.Instruction, resolving its program and
// accounts against keys, the transaction's full account keys (see
// accountKeys). Accounts keeps the instruction's own order, which decoders
// rely on to find an account by position. Data is decoded as-is, except
// when empty, which some inner instructions legitimately send (base58.Decode
// errors on "" as invalid input, not as a valid zero-length value).
func (ri rpcInstruction) toDomain(keys []string, inner bool, instructionIndex int) (block.Instruction, error) {
	programID, err := keyAt(keys, ri.ProgramIDIndex)
	if err != nil {
		return block.Instruction{}, fmt.Errorf("solana rpc: resolve instruction program: %w", err)
	}

	accounts := make([]string, len(ri.Accounts))
	for i, index := range ri.Accounts {
		accounts[i], err = keyAt(keys, index)
		if err != nil {
			return block.Instruction{}, fmt.Errorf("solana rpc: resolve instruction account: %w", err)
		}
	}

	var data []byte
	if ri.Data != "" {
		data, err = base58.Decode(ri.Data)
		if err != nil {
			return block.Instruction{}, fmt.Errorf("solana rpc: decode instruction data: %w", err)
		}
	}
	return block.Instruction{
		ProgramID: programID,
		Data:      data,
		Accounts:  accounts,
		Inner:     inner,
		Index:     instructionIndex,
	}, nil
}

// keyAt returns keys[index], or an error if index is out of range.
func keyAt(keys []string, index int) (string, error) {
	if index < 0 || index >= len(keys) {
		return "", fmt.Errorf("account index %d out of range (%d account keys)", index, len(keys))
	}
	return keys[index], nil
}

// accountKeys returns rt's full account keys, in the order instruction
// indices address them: the message's own keys, then the writable and the
// readonly keys loaded from address lookup tables.
func (rt rpcTransaction) accountKeys() []string {
	keys := rt.Transaction.Message.AccountKeys
	loaded := rt.Meta.LoadedAddresses
	if loaded == nil {
		return keys
	}
	all := make([]string, 0, len(keys)+len(loaded.Writable)+len(loaded.Readonly))
	all = append(all, keys...)
	all = append(all, loaded.Writable...)
	return append(all, loaded.Readonly...)
}

// toDomain maps rt to a block.SolanaTransaction. Signature is the
// transaction's first (fee payer's) signature.
func (rt rpcTransaction) toDomain() (block.SolanaTransaction, error) {
	var signature string
	if len(rt.Transaction.Signatures) > 0 {
		signature = rt.Transaction.Signatures[0]
	}

	keys := rt.accountKeys()

	// Capacity only accounts for the top-level instructions: len(InnerInstructions) is the
	// number of inner-instruction *groups*, not the total individual inner instructions each
	// group holds, so it can't be used to preallocate their share up front. append grows the
	// slice for those instead, once their actual total is known.
	instructions := make([]block.Instruction, 0, len(rt.Transaction.Message.Instructions))
	index := 0 // Index of the instruction inside transaction. Will be used in the database index.
	for _, ri := range rt.Transaction.Message.Instructions {
		instr, err := ri.toDomain(keys, false, index)
		if err != nil {
			return block.SolanaTransaction{}, err
		}
		instructions = append(instructions, instr)
		index++
	}

	for _, in := range rt.Meta.InnerInstructions {
		for _, ri := range in.Instructions {
			instr, err := ri.toDomain(keys, true, index)
			if err != nil {
				return block.SolanaTransaction{}, err
			}
			instructions = append(instructions, instr)
			index++
		}
	}

	var txErr *string
	if len(rt.Meta.Err) > 0 && string(rt.Meta.Err) != "null" {
		s := string(rt.Meta.Err)
		txErr = &s
	}

	return block.SolanaTransaction{
		Signature:    signature,
		Accounts:     keys,
		Instructions: instructions,
		Logs:         rt.Meta.LogMessages,
		Err:          txErr,
	}, nil
}

// toDomain maps rb, the getBlock result for slot, to a block.SolanaBlock.
func (rb rpcBlock) toDomain(slot uint64) (*block.SolanaBlock, error) {
	var blockTime *time.Time
	if rb.BlockTime != nil {
		t := time.Unix(*rb.BlockTime, 0).UTC()
		blockTime = &t
	}

	transactions := make([]block.SolanaTransaction, len(rb.Transactions))
	for i, rt := range rb.Transactions {
		tx, err := rt.toDomain()
		if err != nil {
			return nil, err
		}
		transactions[i] = tx
	}

	return &block.SolanaBlock{
		Slot:              slot,
		Blockhash:         rb.Blockhash,
		PreviousBlockhash: rb.PreviousBlockhash,
		ParentSlot:        rb.ParentSlot,
		BlockHeight:       rb.BlockHeight,
		BlockTime:         blockTime,
		Transactions:      transactions,
	}, nil
}
