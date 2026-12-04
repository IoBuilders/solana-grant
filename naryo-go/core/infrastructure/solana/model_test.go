//go:build test

package solana

import (
	"encoding/binary"
	"encoding/json"
	"testing"

	"github.com/mr-tron/base58"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testPubkeyA = "4wBqpZM9xaSheZzJSMawUKKwhdpChKbZ5eu5ky4Vigw"
	testPubkeyB = "JEJUoGfGEPTZ1XTwN39dYdFxYxDiDaSKVNy5qYWJmZt3"
	testPubkeyC = "Cs8KY3PiWrCMAytMsBRQo8EdGbticVtdvufLnb2UhXh"

	token2022ProgramID = "TokenzQdBNbLqP5VEhdkAS6EPFLC1PHnBqCXEpPxuEb"
)

func TestRpcInstruction_ToDomain_ResolvesProgramAndAccountsInInstructionOrder(t *testing.T) {
	keys := []string{testPubkeyA, testPubkeyB, testPubkeyC, "prog"}
	// Accounts deliberately out of key order: the instruction's own order is
	// what decoders read positionally, so it must survive resolution.
	ri := rpcInstruction{ProgramIDIndex: 3, Accounts: []int{2, 0, 1}, Data: "2NEpo7TZRRrLZSi2U"}

	instr, err := ri.toDomain(keys, false, 0)

	require.NoError(t, err)
	assert.Equal(t, "prog", instr.ProgramID)
	assert.Equal(t, []string{testPubkeyC, testPubkeyA, testPubkeyB}, instr.Accounts)
	decoded, err := base58.Decode("2NEpo7TZRRrLZSi2U")
	require.NoError(t, err)
	assert.Equal(t, decoded, instr.Data)
	assert.False(t, instr.Inner)
}

func TestRpcInstruction_ToDomain_Inner_SetsInnerTrue(t *testing.T) {
	ri := rpcInstruction{ProgramIDIndex: 0}

	instr, err := ri.toDomain([]string{"prog"}, true, 0)

	require.NoError(t, err)
	assert.True(t, instr.Inner)
}

// Some inner instructions legitimately have no data at all — base58.Decode errors on "" as
// invalid input, so toDomain must not call it for an empty Data field.
func TestRpcInstruction_ToDomain_EmptyData_DoesNotError(t *testing.T) {
	ri := rpcInstruction{ProgramIDIndex: 0, Accounts: []int{1}, Data: ""}

	instr, err := ri.toDomain([]string{"prog", "acc-1"}, true, 0)

	require.NoError(t, err)
	assert.Empty(t, instr.Data)
	assert.Equal(t, []string{"acc-1"}, instr.Accounts)
}

func TestRpcInstruction_ToDomain_InvalidData_Errors(t *testing.T) {
	ri := rpcInstruction{ProgramIDIndex: 0, Data: "0OIl"} // not base58

	_, err := ri.toDomain([]string{"prog"}, false, 0)

	assert.ErrorContains(t, err, "decode instruction data")
}

func TestRpcInstruction_ToDomain_IndexOutOfRange_Errors(t *testing.T) {
	keys := []string{"prog", "acc-1"}

	t.Run("Program", func(t *testing.T) {
		_, err := rpcInstruction{ProgramIDIndex: 2}.toDomain(keys, false, 0)
		assert.ErrorContains(t, err, "account index 2 out of range (2 account keys)")
	})

	t.Run("Account", func(t *testing.T) {
		_, err := rpcInstruction{ProgramIDIndex: 0, Accounts: []int{1, 5}}.toDomain(keys, false, 0)
		assert.ErrorContains(t, err, "account index 5 out of range (2 account keys)")
	})
}

// A versioned transaction's instructions may address keys loaded from
// address lookup tables, numbered after the message's own keys: writable
// loaded keys first, then readonly ones. Those keys are part of the
// transaction's account list too.
func TestRpcTransaction_ToDomain_LoadedAddresses_ResolvedAfterMessageKeys(t *testing.T) {
	const raw = `{
		"meta": {
			"err": null,
			"logMessages": [],
			"loadedAddresses": {"writable": ["loadedW"], "readonly": ["loadedR"]}
		},
		"transaction": {
			"signatures": ["sig1"],
			"message": {
				"accountKeys": ["payer", "prog"],
				"instructions": [{"programIdIndex": 1, "accounts": [3, 2, 0], "data": ""}]
			}
		}
	}`

	var rt rpcTransaction
	require.NoError(t, json.Unmarshal([]byte(raw), &rt))

	tx, err := rt.toDomain()

	require.NoError(t, err)
	assert.Equal(t, []string{"payer", "prog", "loadedW", "loadedR"}, tx.Accounts)
	require.Len(t, tx.Instructions, 1)
	assert.Equal(t, "prog", tx.Instructions[0].ProgramID)
	assert.Equal(t, []string{"loadedR", "loadedW", "payer"}, tx.Instructions[0].Accounts)
}

// A v1 transaction (devnet) has the same json shape as legacy and v0 ones,
// plus a transactionConfig the mapper doesn't need and no address lookup
// tables.
func TestRpcTransaction_ToDomain_V1Transaction_Decodes(t *testing.T) {
	const raw = `{
		"version": 1,
		"meta": {
			"err": null,
			"logMessages": [],
			"innerInstructions": [],
			"loadedAddresses": {"writable": [], "readonly": []}
		},
		"transaction": {
			"signatures": ["sF5UL7kiQXiL5UX4ZPfAz6DLfQEXKa3iPHovQ395peuvf6pNCT8DvN3ZgtZEMrt4zPDpUa9QDDVgGpQsHpVYEAx"],
			"message": {
				"header": {"numRequiredSignatures": 1, "numReadonlySignedAccounts": 0, "numReadonlyUnsignedAccounts": 2},
				"accountKeys": [
					"2dbChKurXcZj4iDQPdEPyYHJGaiAqJno2omaPjHCQ7EN",
					"AWVYnCT2ZdLsWZf1X9KXatZhC2TyruRM22y8KZqVeupr",
					"SysvarC1ock11111111111111111111111111111111",
					"BiSoNHVpsVZW2F7rx2eQ59yQwKxzU5NvBcmKshCSUypi"
				],
				"recentBlockhash": "Bhou92ew7QRyXEojkEZuHAGrwe5dKHTL4qkfb8dNJmCD",
				"instructions": [{"programIdIndex": 3, "accounts": [0, 1, 2], "data": "42eKjrdSsPe3kfxcgYfN8YAaXwiUCoHHHxEVuiWytVx9d", "stackHeight": 1}],
				"transactionConfig": {"priorityFee": 0, "computeUnitLimit": 48, "loadedAccountsDataSizeLimit": 256000, "heapSize": null}
			}
		}
	}`

	var rt rpcTransaction
	require.NoError(t, json.Unmarshal([]byte(raw), &rt))

	tx, err := rt.toDomain()

	require.NoError(t, err)
	assert.Equal(t, "sF5UL7kiQXiL5UX4ZPfAz6DLfQEXKa3iPHovQ395peuvf6pNCT8DvN3ZgtZEMrt4zPDpUa9QDDVgGpQsHpVYEAx", tx.Signature)
	require.Len(t, tx.Instructions, 1)
	assert.Equal(t, "BiSoNHVpsVZW2F7rx2eQ59yQwKxzU5NvBcmKshCSUypi", tx.Instructions[0].ProgramID)
	assert.Equal(t, []string{
		"2dbChKurXcZj4iDQPdEPyYHJGaiAqJno2omaPjHCQ7EN",
		"AWVYnCT2ZdLsWZf1X9KXatZhC2TyruRM22y8KZqVeupr",
		"SysvarC1ock11111111111111111111111111111111",
	}, tx.Instructions[0].Accounts)
	assert.NotEmpty(t, tx.Instructions[0].Data)
}

// The regression this encoding exists for: under jsonParsed, an SPL Token
// instruction (here a Token-2022 mintTo CPI'd by another program) arrived
// parsed, with no raw data and its accounts deduplicated and sorted, so the
// SPL decoder could never match it. Compiled, it keeps its discriminator and
// its positional accounts (mintTo: mint, destination, authority).
func TestRpcTransaction_ToDomain_InnerSplMintTo_KeepsRawDataAndAccountOrder(t *testing.T) {
	data := make([]byte, 9)
	data[0] = 7 // TokenInstruction::MintTo
	binary.LittleEndian.PutUint64(data[1:], 1_000_000)

	raw := `{
		"meta": {
			"err": null,
			"logMessages": [],
			"innerInstructions": [
				{"index": 0, "instructions": [
					{"programIdIndex": 4, "accounts": [2, 1, 3], "data": "` + base58.Encode(data) + `"}
				]}
			]
		},
		"transaction": {
			"signatures": ["sig1"],
			"message": {
				"accountKeys": ["payer", "` + testPubkeyB + `", "` + testPubkeyA + `", "` + testPubkeyC + `", "` + token2022ProgramID + `", "issuer"],
				"instructions": [{"programIdIndex": 5, "accounts": [0, 2, 1], "data": "3DUrX2Ba"}]
			}
		}
	}`

	var rt rpcTransaction
	require.NoError(t, json.Unmarshal([]byte(raw), &rt))

	tx, err := rt.toDomain()

	require.NoError(t, err)
	require.Len(t, tx.Instructions, 2)
	mintTo := tx.Instructions[1]
	assert.True(t, mintTo.Inner)
	assert.Equal(t, token2022ProgramID, mintTo.ProgramID)
	assert.Equal(t, data, mintTo.Data)
	assert.Equal(t, []string{testPubkeyA, testPubkeyB, testPubkeyC}, mintTo.Accounts)
}

// rt.toDomain preallocates capacity from len(Message.Instructions) alone: len(InnerInstructions)
// is the number of inner-instruction *groups*, not the total individual inner instructions each
// group holds, so a transaction with an uneven group size (one group of 1, one of 2, here) is
// exactly what would have exposed a wrong preallocated length as gaps/garbage entries.
func TestRpcTransaction_ToDomain_TopLevelAndInnerInstructions_PreservesAllInOrder(t *testing.T) {
	const raw = `{
		"meta": {
			"err": null,
			"logMessages": [],
			"innerInstructions": [
				{"index": 0, "instructions": [{"programIdIndex": 2, "accounts": [], "data": "z"}]},
				{"index": 1, "instructions": [
					{"programIdIndex": 3, "accounts": [], "data": "z"},
					{"programIdIndex": 4, "accounts": [], "data": "z"}
				]}
			]
		},
		"transaction": {
			"signatures": ["sig1"],
			"message": {
				"accountKeys": ["topProg1", "topProg2", "innerProg1", "innerProg2a", "innerProg2b"],
				"instructions": [
					{"programIdIndex": 0, "accounts": [], "data": "z"},
					{"programIdIndex": 1, "accounts": [], "data": "z"}
				]
			}
		}
	}`

	var rt rpcTransaction
	require.NoError(t, json.Unmarshal([]byte(raw), &rt))

	tx, err := rt.toDomain()

	require.NoError(t, err)
	require.Len(t, tx.Instructions, 5)

	var programIDs []string
	var innerFlags []bool
	for _, instr := range tx.Instructions {
		programIDs = append(programIDs, instr.ProgramID)
		innerFlags = append(innerFlags, instr.Inner)
	}
	assert.Equal(t, []string{"topProg1", "topProg2", "innerProg1", "innerProg2a", "innerProg2b"}, programIDs)
	assert.Equal(t, []bool{false, false, true, true, true}, innerFlags)
}

func TestRpcTransaction_ToDomain_InvalidIndex_FailsTransaction(t *testing.T) {
	const raw = `{
		"meta": {"err": null, "logMessages": []},
		"transaction": {
			"signatures": ["sig1"],
			"message": {
				"accountKeys": ["prog"],
				"instructions": [{"programIdIndex": 0, "accounts": [7], "data": ""}]
			}
		}
	}`

	var rt rpcTransaction
	require.NoError(t, json.Unmarshal([]byte(raw), &rt))

	_, err := rt.toDomain()

	assert.ErrorContains(t, err, "account index 7 out of range")
}
