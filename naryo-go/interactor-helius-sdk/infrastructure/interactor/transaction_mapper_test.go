//go:build test

package interactor

import (
	"bytes"
	"testing"

	"github.com/google/uuid"
	"github.com/helius-labs/laserstream-sdk/go/proto"
	"github.com/mr-tron/base58"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
)

func key(b byte) []byte {
	return bytes.Repeat([]byte{b}, 32)
}

func TestToSolanaTransaction(t *testing.T) {
	sig := bytes.Repeat([]byte{9}, 64)
	tx := &proto.SubscribeUpdateTransactionInfo{
		Signature: sig,
		Transaction: &proto.Transaction{
			Message: &proto.Message{
				AccountKeys: [][]byte{key(1), key(2)},
				Instructions: []*proto.CompiledInstruction{
					{ProgramIdIndex: 1, Accounts: []byte{0, 2}, Data: []byte{0xaa}},
				},
			},
		},
		Meta: &proto.TransactionStatusMeta{
			LoadedWritableAddresses: [][]byte{key(3)},
			LoadedReadonlyAddresses: [][]byte{key(4)},
			InnerInstructions: []*proto.InnerInstructions{
				{Index: 0, Instructions: []*proto.InnerInstruction{
					{ProgramIdIndex: 3, Accounts: []byte{1}, Data: []byte{0xbb}},
				}},
			},
			LogMessages: []string{"Program log: hi"},
			Err:         &proto.TransactionError{Err: concat(u32le(8), []byte{0}, u32le(25), u32le(6002))},
		},
	}

	got, err := ToSolanaTransaction(tx)
	require.NoError(t, err)

	k1, k2, k3, k4 := base58.Encode(key(1)), base58.Encode(key(2)), base58.Encode(key(3)), base58.Encode(key(4))
	assert.Equal(t, base58.Encode(sig), got.Signature)
	assert.Equal(t, []string{k1, k2, k3, k4}, got.Accounts)
	assert.Equal(t, []block.Instruction{
		{ProgramID: k2, Data: []byte{0xaa}, Accounts: []string{k1, k3}, Inner: false, Index: 0},
		{ProgramID: k4, Data: []byte{0xbb}, Accounts: []string{k2}, Inner: true, Index: 1},
	}, got.Instructions)
	assert.Equal(t, []string{"Program log: hi"}, got.Logs)
	require.NotNil(t, got.Err)
	assert.JSONEq(t, `{"InstructionError":[0,{"Custom":6002}]}`, *got.Err)
}

func TestToSolanaTransaction_Success(t *testing.T) {
	tx := &proto.SubscribeUpdateTransactionInfo{
		Transaction: &proto.Transaction{Message: &proto.Message{AccountKeys: [][]byte{key(1)}}},
		Meta:        &proto.TransactionStatusMeta{LogMessages: []string{"x"}, LogMessagesNone: true},
	}

	got, err := ToSolanaTransaction(tx)
	require.NoError(t, err)
	assert.Nil(t, got.Err)
	assert.Nil(t, got.Logs)
}

func TestToSolanaTransaction_AccountIndexOutOfRange(t *testing.T) {
	tx := &proto.SubscribeUpdateTransactionInfo{
		Transaction: &proto.Transaction{Message: &proto.Message{
			AccountKeys:  [][]byte{key(1)},
			Instructions: []*proto.CompiledInstruction{{ProgramIdIndex: 0, Accounts: []byte{5}}},
		}},
		Meta: &proto.TransactionStatusMeta{},
	}

	_, err := ToSolanaTransaction(tx)
	assert.Error(t, err)
}

func TestToSolanaTransaction_InvalidError(t *testing.T) {
	tx := &proto.SubscribeUpdateTransactionInfo{
		Transaction: &proto.Transaction{Message: &proto.Message{}},
		Meta:        &proto.TransactionStatusMeta{Err: &proto.TransactionError{Err: []byte{1}}},
	}

	_, err := ToSolanaTransaction(tx)
	assert.Error(t, err)
}

// anchorFailedUpdate is a geyser update for a transaction whose second top-level
// instruction (index 1, program key(2)) failed with Anchor custom error 6002,
// i.e. bincode InstructionError(1, Custom(6002)).
func anchorFailedUpdate(logs []string, logsNone bool) *proto.SubscribeUpdateTransactionInfo {
	return &proto.SubscribeUpdateTransactionInfo{
		Signature: bytes.Repeat([]byte{9}, 64),
		Transaction: &proto.Transaction{
			Message: &proto.Message{
				AccountKeys: [][]byte{key(1), key(2), key(3)},
				Instructions: []*proto.CompiledInstruction{
					{ProgramIdIndex: 2, Accounts: []byte{0}},
					{ProgramIdIndex: 1, Accounts: []byte{0}},
				},
			},
		},
		Meta: &proto.TransactionStatusMeta{
			LogMessages:     logs,
			LogMessagesNone: logsNone,
			Err:             &proto.TransactionError{Err: concat(u32le(8), []byte{1}, u32le(25), u32le(6002))},
		},
	}
}

// toEvent builds the event the slot processor would from tx, so the mapped
// transaction goes through core's own error decoding.
func toEvent(t *testing.T, tx block.SolanaTransaction) event.SolanaTransactionEvent {
	t.Helper()
	instructions := make([]event.InstructionData, len(tx.Instructions))
	for i, instr := range tx.Instructions {
		instructions[i] = event.InstructionData{
			ProgramID: instr.ProgramID,
			Data:      instr.Data,
			Accounts:  instr.Accounts,
			Inner:     instr.Inner,
		}
	}
	ev, err := event.NewSolanaTransactionEvent(uuid.New(), tx.Signature, 42, instructions, tx.Accounts, tx.Logs, tx.Err)
	require.NoError(t, err)
	return ev
}

func TestToSolanaTransaction_AnchorCustomError_DecodedFromLogs(t *testing.T) {
	program := base58.Encode(key(2))
	logs := []string{
		"Program " + program + " invoke [1]",
		"Program log: Instruction: Withdraw",
		"Program log: AnchorError thrown in programs/vault/src/lib.rs:42. Error Code: InsufficientBalance. Error Number: 6002. Error Message: Vault balance is too low.",
		"Program " + program + " consumed 4321 of 200000 compute units",
		"Program " + program + " failed: custom program error: 0x1772",
	}

	tx, err := ToSolanaTransaction(anchorFailedUpdate(logs, false))
	require.NoError(t, err)
	require.NotNil(t, tx.Err)
	assert.JSONEq(t, `{"InstructionError":[1,{"Custom":6002}]}`, *tx.Err)

	reason, ok := toEvent(t, tx).DecodedError(nil)
	assert.True(t, ok)
	assert.Equal(t, "InsufficientBalance: Vault balance is too low", reason)
}

func TestToSolanaTransaction_AnchorCustomError_FallsBackToRegistry(t *testing.T) {
	// Logs unavailable: the code is resolved against the program of the failing
	// top-level instruction (index 1 -> key(2)), not the first one (key(3)).
	tx, err := ToSolanaTransaction(anchorFailedUpdate([]string{"ignored"}, true))
	require.NoError(t, err)

	registry := event.ProgramErrorRegistry{
		base58.Encode(key(2)): {6002: "InsufficientBalance"},
		base58.Encode(key(3)): {6002: "WrongProgram"},
	}
	reason, ok := toEvent(t, tx).DecodedError(registry)
	assert.True(t, ok)
	assert.Equal(t, "InsufficientBalance", reason)
}

func TestToSolanaTransaction_AnchorCustomError_Undecodable(t *testing.T) {
	tx, err := ToSolanaTransaction(anchorFailedUpdate(nil, true))
	require.NoError(t, err)

	reason, ok := toEvent(t, tx).DecodedError(nil)
	assert.True(t, ok)
	assert.Equal(t, "custom program error: 6002", reason)
}
