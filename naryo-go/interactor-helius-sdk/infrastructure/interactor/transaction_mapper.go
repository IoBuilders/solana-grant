package interactor

import (
	"fmt"

	"github.com/helius-labs/laserstream-sdk/go/proto"
	"github.com/mr-tron/base58"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
)

// ToSolanaTransaction maps a geyser transaction update to a block.SolanaTransaction,
// mirroring the shape the RPC getBlock mapper produces: top-level instructions first,
// followed by every inner instruction flagged Inner.
func ToSolanaTransaction(tx *proto.SubscribeUpdateTransactionInfo) (block.SolanaTransaction, error) {
	msg := tx.GetTransaction().GetMessage()
	meta := tx.GetMeta()

	// Instruction account/program indexes point into the static account keys followed
	// by the address-lookup-table loaded addresses (writable first, then readonly).
	keys := make([]string, 0, len(msg.GetAccountKeys())+len(meta.GetLoadedWritableAddresses())+len(meta.GetLoadedReadonlyAddresses()))
	for _, k := range msg.GetAccountKeys() {
		keys = append(keys, base58.Encode(k))
	}
	for _, k := range meta.GetLoadedWritableAddresses() {
		keys = append(keys, base58.Encode(k))
	}
	for _, k := range meta.GetLoadedReadonlyAddresses() {
		keys = append(keys, base58.Encode(k))
	}

	instructions := make([]block.Instruction, 0, len(msg.GetInstructions()))
	index := 0 // Index of the instruction inside transaction. Will be used in the database index.
	for _, ci := range msg.GetInstructions() {
		instr, err := toInstruction(keys, ci.GetProgramIdIndex(), ci.GetAccounts(), ci.GetData(), false, index)
		if err != nil {
			return block.SolanaTransaction{}, err
		}
		instructions = append(instructions, instr)
		index++
	}
	for _, group := range meta.GetInnerInstructions() {
		for _, ii := range group.GetInstructions() {
			instr, err := toInstruction(keys, ii.GetProgramIdIndex(), ii.GetAccounts(), ii.GetData(), true, index)
			if err != nil {
				return block.SolanaTransaction{}, err
			}
			instructions = append(instructions, instr)
			index++
		}
	}

	var logs []string
	if !meta.GetLogMessagesNone() {
		logs = meta.GetLogMessages()
	}

	// Geyser sends the bincode-serialized TransactionError; it is decoded to the
	// RPC's JSON form so both interactors yield the same Err.
	var txErr *string
	if e := meta.GetErr(); e != nil {
		s, err := DecodeTransactionError(e.GetErr())
		if err != nil {
			return block.SolanaTransaction{}, err
		}
		txErr = &s
	}

	return block.SolanaTransaction{
		Signature:    base58.Encode(tx.GetSignature()),
		Accounts:     keys,
		Instructions: instructions,
		Logs:         logs,
		Err:          txErr,
	}, nil
}

func toInstruction(keys []string, programIDIndex uint32, accountIndexes, data []byte, inner bool, index int) (block.Instruction, error) {
	programID, err := accountAt(keys, programIDIndex)
	if err != nil {
		return block.Instruction{}, err
	}
	accounts := make([]string, len(accountIndexes))
	for i, idx := range accountIndexes {
		if accounts[i], err = accountAt(keys, uint32(idx)); err != nil {
			return block.Instruction{}, err
		}
	}
	return block.Instruction{
		ProgramID: programID,
		Data:      data,
		Accounts:  accounts,
		Inner:     inner,
		Index:     index,
	}, nil
}

// accountAt resolves idx against keys, failing on an out-of-range index
// rather than panicking on a malformed update.
func accountAt(keys []string, idx uint32) (string, error) {
	if int(idx) >= len(keys) {
		return "", fmt.Errorf("helius: account index %d out of range (%d accounts)", idx, len(keys))
	}
	return keys[idx], nil
}
