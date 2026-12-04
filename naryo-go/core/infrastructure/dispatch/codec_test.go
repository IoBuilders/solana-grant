//go:build test

package eventcodec

import (
	"math"
	"math/big"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

// --- fixtures ---

var (
	nodeID   = uuid.MustParse("6b1f8a3e-2c4d-4e5f-8a9b-0c1d2e3f4a5b")
	filterID = uuid.MustParse("9f8e7d6c-5b4a-4392-8170-6f5e4d3c2b1a")
)

func newTransaction(t *testing.T, signature string) event.SolanaTransaction {
	t.Helper()
	instructions := []event.InstructionData{
		{ProgramID: "Program1", Data: []byte{1, 2, 3}, Accounts: []string{"Account1"}, Inner: false, Index: 0},
		{ProgramID: "Program2", Data: []byte{4}, Accounts: []string{"Account2"}, Inner: true, Index: 1},
	}
	tx, err := event.NewSolanaTransaction(nodeID, signature, 42, instructions, []string{"Account1", "Account2"}, []string{"log1"}, new("boom"))
	require.NoError(t, err)
	return tx.WithDecodedReason("AccountInUse")
}

func must[P parameter.ContractEventParameter](t *testing.T) func(P, error) parameter.ContractEventParameter {
	return func(p P, err error) parameter.ContractEventParameter {
		t.Helper()
		require.NoError(t, err)
		return p
	}
}

func bigInt(t *testing.T, s string) *big.Int {
	t.Helper()
	n, ok := new(big.Int).SetString(s, 10)
	require.True(t, ok)
	return n
}

// allParameters has one parameter of every type, nested ones included.
func allParameters(t *testing.T) []parameter.ContractEventParameter {
	str := must[parameter.SolanaStringParameter](t)
	return []parameter.ContractEventParameter{
		must[parameter.SolanaBoolParameter](t)(parameter.NewSolanaBoolParameter(0, true)),
		must[parameter.SolanaUintParameter](t)(parameter.NewSolanaUintParameter(1, bigInt(t, "340282366920938463463374607431768211455"), 128)),
		must[parameter.SolanaIntParameter](t)(parameter.NewSolanaIntParameter(2, bigInt(t, "-170141183460469231731687303715884105728"), 128)),
		must[parameter.SolanaFloatParameter](t)(parameter.NewSolanaFloatParameter(3, 1.5, 32)),
		str(parameter.NewSolanaStringParameter(4, "value")),
		must[parameter.SolanaPublicKeyParameter](t)(parameter.NewSolanaPublicKeyParameter(5, "11111111111111111111111111111111")),
		must[parameter.SolanaBytesParameter](t)(parameter.NewSolanaBytesParameter(6, []byte{0xde, 0xad})),
		must[parameter.SolanaBytesFixedParameter](t)(parameter.NewSolanaBytesFixedParameter(7, []byte{1, 2, 3, 4}, 4)),
		must[parameter.SolanaArrayParameter](t)(parameter.NewSolanaArrayParameter(8, []parameter.ContractEventParameter{
			str(parameter.NewSolanaStringParameter(0, "a")),
			str(parameter.NewSolanaStringParameter(1, "b")),
		})),
		must[parameter.SolanaArrayParameter](t)(parameter.NewSolanaArrayParameter(9, []parameter.ContractEventParameter{})),
		must[parameter.SolanaStructParameter](t)(parameter.NewSolanaStructParameter(10, []parameter.ContractEventParameter{
			str(parameter.NewSolanaStringParameter(0, "field")),
			must[parameter.SolanaOptionParameter](t)(parameter.NewSolanaOptionParameter(1, str(parameter.NewSolanaStringParameter(0, "some")))),
		})),
		must[parameter.SolanaOptionParameter](t)(parameter.NewSolanaOptionParameter(11, nil)),
	}
}

func roundTrip(t *testing.T, e event.Event) (string, event.Event) {
	t.Helper()
	c := NewJSONCodec()
	eventType, payload, err := c.Encode(e)
	require.NoError(t, err)
	decoded, err := c.Decode(eventType, payload)
	require.NoError(t, err)
	return eventType, decoded
}

// --- round trip ---

func TestJSONCodec_RoundTrip(t *testing.T) {
	slot, err := event.NewSlotEvent(nodeID, 42, time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC))
	require.NoError(t, err)
	blockTime := int64(1737400000)
	block, err := event.NewSolanaBlockEvent(nodeID, 42, "Blockhash1", &blockTime, []event.SolanaTransaction{newTransaction(t, "TxSig1"), newTransaction(t, "TxSig2")})
	require.NoError(t, err)
	blockWithoutTime, err := event.NewSolanaBlockEvent(nodeID, math.MaxUint64, "Blockhash2", nil, nil)
	require.NoError(t, err)
	txWithoutError, err := event.NewSolanaTransactionEvent(nodeID, "TxSig3", 42, nil, nil, nil, nil)
	require.NoError(t, err)
	contract, err := event.NewSolanaContractEvent(nodeID, filterID, "Program1", "Sig1", 42, 3, allParameters(t), "Transfer", common.CommitmentFinalized)
	require.NoError(t, err)
	contractWithoutParameters, err := event.NewSolanaContractEvent(nodeID, filterID, "Program1", "Sig1", 42, 0, nil, "Transfer", common.CommitmentConfirmed)
	require.NoError(t, err)

	tests := []struct {
		name         string
		event        event.Event
		expectedType string
	}{
		{name: "slot", event: slot, expectedType: TypeSlot},
		{name: "block", event: block, expectedType: TypeBlock},
		{name: "block without time nor transactions", event: blockWithoutTime, expectedType: TypeBlock},
		{name: "transaction", event: newTransaction(t, "TxSig1").ToSolanaTransactionEvent(), expectedType: TypeTransaction},
		{name: "transaction without error", event: txWithoutError, expectedType: TypeTransaction},
		{name: "raw transaction", event: newTransaction(t, "TxSig1").ToSolanaRawTransactionEvent(), expectedType: TypeRawTransaction},
		{name: "contract", event: contract, expectedType: TypeContract},
		{name: "contract without parameters", event: contractWithoutParameters, expectedType: TypeContract},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			eventType, decoded := roundTrip(t, tt.event)

			assert.Equal(t, tt.expectedType, eventType)
			assert.Equal(t, tt.event, decoded)
			assert.Equal(t, tt.event.EventID(), decoded.EventID())
		})
	}
}

// NaN never equals itself, so it can't be checked by TestJSONCodec_RoundTrip.
func TestJSONCodec_RoundTrip_NonFiniteFloats(t *testing.T) {
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), math.MaxFloat64, math.SmallestNonzeroFloat64} {
		p, err := parameter.NewSolanaFloatParameter(0, value, 64)
		require.NoError(t, err)
		e, err := event.NewSolanaContractEvent(nodeID, filterID, "Program1", "Sig1", 42, 0, []parameter.ContractEventParameter{p}, "Transfer", common.CommitmentConfirmed)
		require.NoError(t, err)

		_, decoded := roundTrip(t, e)

		params := decoded.(event.SolanaContractEvent).Parameters()
		require.Len(t, params, 1)
		got := params[0].Value().(float64)
		if math.IsNaN(value) {
			assert.True(t, math.IsNaN(got))
		} else {
			assert.Equal(t, value, got)
		}
	}
}

// --- payload format ---

func TestJSONCodec_Encode_ContractEventPayload(t *testing.T) {
	str := must[parameter.SolanaStringParameter](t)
	params := []parameter.ContractEventParameter{
		must[parameter.SolanaUintParameter](t)(parameter.NewSolanaUintParameter(0, big.NewInt(7), 64)),
		must[parameter.SolanaFloatParameter](t)(parameter.NewSolanaFloatParameter(1, math.Inf(1), 64)),
		must[parameter.SolanaBytesFixedParameter](t)(parameter.NewSolanaBytesFixedParameter(2, []byte{1, 2}, 2)),
		must[parameter.SolanaOptionParameter](t)(parameter.NewSolanaOptionParameter(3, nil)),
		must[parameter.SolanaOptionParameter](t)(parameter.NewSolanaOptionParameter(4, str(parameter.NewSolanaStringParameter(0, "x")))),
		must[parameter.SolanaArrayParameter](t)(parameter.NewSolanaArrayParameter(5, []parameter.ContractEventParameter{})),
	}
	e, err := event.NewSolanaContractEvent(nodeID, filterID, "Program1", "Sig1", 42, 3, params, "Transfer", common.CommitmentFinalized)
	require.NoError(t, err)

	_, payload, err := NewJSONCodec().Encode(e)

	require.NoError(t, err)
	assert.JSONEq(t, `{
		"nodeId": "`+nodeID.String()+`",
		"filterId": "`+filterID.String()+`",
		"programId": "Program1",
		"signature": "Sig1",
		"slot": 42,
		"index": 3,
		"eventName": "Transfer",
		"commitment": "FINALIZED",
		"parameters": [
			{"type": "UINT", "position": 0, "bitSize": 64, "byteLength": 0, "value": "7"},
			{"type": "FLOAT", "position": 1, "bitSize": 64, "byteLength": 0, "value": "+Inf"},
			{"type": "BYTES_FIXED", "position": 2, "bitSize": 0, "byteLength": 2, "value": "AQI="},
			{"type": "OPTION", "position": 3, "bitSize": 0, "byteLength": 0, "value": null},
			{"type": "OPTION", "position": 4, "bitSize": 0, "byteLength": 0,
				"value": {"type": "STRING", "position": 0, "bitSize": 0, "byteLength": 0, "value": "x"}},
			{"type": "ARRAY", "position": 5, "bitSize": 0, "byteLength": 0, "value": []}
		]
	}`, string(payload))
}

// Fields are never omitted: a nil pointer is encoded as null.
func TestJSONCodec_Encode_TransactionPayload(t *testing.T) {
	e, err := event.NewSolanaTransactionEvent(nodeID, "TxSig1", 42, []event.InstructionData{{ProgramID: "Program1", Data: []byte{1}, Accounts: []string{"Account1"}}}, nil, nil, nil)
	require.NoError(t, err)

	_, payload, err := NewJSONCodec().Encode(e)

	require.NoError(t, err)
	assert.JSONEq(t, `{
		"nodeId": "`+nodeID.String()+`",
		"signature": "TxSig1",
		"slot": 42,
		"accounts": [],
		"instructions": [{"programId": "Program1", "data": "AQ==", "accounts": ["Account1"], "inner": false, "index": 0}],
		"logs": [],
		"err": null,
		"decodedReason": null
	}`, string(payload))
}

// --- payloads stored before the codec existed ---

// Events were stored with json.Marshal of the domain structs, under their Go
// field names. encoding/json matches keys ignoring case, so they still decode.
func TestJSONCodec_Decode_PayloadsStoredBeforeTheCodec(t *testing.T) {
	c := NewJSONCodec()

	t.Run("slot", func(t *testing.T) {
		got, err := c.Decode(TypeSlot, []byte(`{"NodeID":"`+nodeID.String()+`","Slot":42,"ReceivedAt":"2026-01-02T03:04:05Z"}`))

		require.NoError(t, err)
		want, err := event.NewSlotEvent(nodeID, 42, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
		require.NoError(t, err)
		assert.Equal(t, want, got)
	})

	t.Run("transaction", func(t *testing.T) {
		got, err := c.Decode(TypeTransaction, []byte(`{"NodeID":"`+nodeID.String()+`","Signature":"TxSig1","Slot":42,
			"Accounts":["Account1"],"Instructions":[{"ProgramID":"Program1","Data":"AQID","Accounts":["Account1"],"Inner":true,"Index":1}],
			"Logs":["log1"],"Err":"boom","DecodedReason":"AccountInUse"}`))

		require.NoError(t, err)
		want, err := event.NewSolanaTransactionEvent(nodeID, "TxSig1", 42,
			[]event.InstructionData{{ProgramID: "Program1", Data: []byte{1, 2, 3}, Accounts: []string{"Account1"}, Inner: true, Index: 1}},
			[]string{"Account1"}, []string{"log1"}, new("boom"))
		require.NoError(t, err)
		assert.Equal(t, want.WithDecodedReason("AccountInUse"), got)
	})

	t.Run("block", func(t *testing.T) {
		got, err := c.Decode(TypeBlock, []byte(`{"NodeID":"`+nodeID.String()+`","Slot":42,"Blockhash":"Blockhash1","BlockTime":1737400000,
			"Transactions":[{"NodeID":"`+nodeID.String()+`","Signature":"TxSig1","Slot":42,"Accounts":[],"Instructions":[],"Logs":[],"Err":null,"DecodedReason":null}]}`))

		require.NoError(t, err)
		tx, err := event.NewSolanaTransaction(nodeID, "TxSig1", 42, nil, nil, nil, nil)
		require.NoError(t, err)
		blockTime := int64(1737400000)
		want, err := event.NewSolanaBlockEvent(nodeID, 42, "Blockhash1", &blockTime, []event.SolanaTransaction{tx})
		require.NoError(t, err)
		assert.Equal(t, want, got)
	})

	t.Run("contract without parameters", func(t *testing.T) {
		got, err := c.Decode(TypeContract, []byte(`{"NodeID":"`+nodeID.String()+`","FilterID":"`+filterID.String()+`","Parameters":[],
			"EventName":"Transfer","Commitment":"CONFIRMED","ProgramID":"Program1","Signature":"Sig1","Slot":42,"Index":2}`))

		require.NoError(t, err)
		want, err := event.NewSolanaContractEvent(nodeID, filterID, "Program1", "Sig1", 42, 2, nil, "Transfer", common.CommitmentConfirmed)
		require.NoError(t, err)
		assert.Equal(t, want, got)
	})
}

// --- errors ---

type unsupportedEvent struct{}

func (unsupportedEvent) EventID() uuid.UUID    { return uuid.Nil }
func (unsupportedEvent) EventType() event.Type { return event.TypeBlock }
func (unsupportedEvent) NodeID() uuid.UUID     { return uuid.Nil }

func TestJSONCodec_Encode_UnsupportedEvent(t *testing.T) {
	_, _, err := NewJSONCodec().Encode(unsupportedEvent{})

	assert.ErrorContains(t, err, "unsupported event eventcodec.unsupportedEvent")
}

// A pointer is not one of the event types the dispatcher stores.
func TestJSONCodec_Encode_PointerToEventIsUnsupported(t *testing.T) {
	e, err := event.NewSlotEvent(nodeID, 42, time.Now())
	require.NoError(t, err)

	_, _, err = NewJSONCodec().Encode(&e)

	assert.ErrorContains(t, err, "unsupported event *event.SlotEvent")
}

func TestJSONCodec_Decode_Errors(t *testing.T) {
	tests := []struct {
		name      string
		eventType string
		payload   string
		expected  string
	}{
		{name: "unknown type", eventType: "event.Unknown", payload: `{}`, expected: "unknown event type: event.Unknown"},
		{name: "invalid JSON", eventType: TypeSlot, payload: `not json`, expected: "decoding event.SlotEvent"},
		{name: "invalid event", eventType: TypeTransaction, payload: `{"nodeId":"` + nodeID.String() + `","signature":""}`, expected: "Signature"},
		{name: "invalid block transaction", eventType: TypeBlock,
			payload:  `{"nodeId":"` + nodeID.String() + `","blockhash":"Blockhash1","transactions":[{"nodeId":"` + nodeID.String() + `"}]}`,
			expected: "transaction 0"},
		{name: "unknown parameter type", eventType: TypeContract, payload: contractPayload(`{"type":"DECIMAL","position":0,"value":"1"}`),
			expected: `unknown parameter type "DECIMAL"`},
		// Parameters were stored as {} before the codec existed, since none of
		// their fields were exported.
		{name: "parameter stored before the codec", eventType: TypeContract, payload: contractPayload(`{}`),
			expected: `unknown parameter type ""`},
		{name: "invalid integer", eventType: TypeContract, payload: contractPayload(`{"type":"UINT","position":0,"bitSize":64,"value":"1.5"}`),
			expected: `invalid integer "1.5"`},
		{name: "invalid float", eventType: TypeContract, payload: contractPayload(`{"type":"FLOAT","position":0,"bitSize":64,"value":"abc"}`),
			expected: "parameter FLOAT at position 0"},
		{name: "invalid bit size", eventType: TypeContract, payload: contractPayload(`{"type":"INT","position":0,"bitSize":12,"value":"1"}`),
			expected: "BitSize"},
		{name: "null array", eventType: TypeContract, payload: contractPayload(`{"type":"ARRAY","position":0,"value":null}`),
			expected: "value is null"},
		{name: "invalid nested parameter", eventType: TypeContract,
			payload:  contractPayload(`{"type":"OPTION","position":0,"value":{"type":"BOOL","position":0,"value":"yes"}}`),
			expected: "parameter BOOL at position 0"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewJSONCodec().Decode(tt.eventType, []byte(tt.payload))

			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.expected)
			assert.Nil(t, got)
		})
	}
}

func contractPayload(parameters string) string {
	return `{"nodeId":"` + nodeID.String() + `","filterId":"` + filterID.String() + `","programId":"Program1","signature":"Sig1",
		"slot":42,"index":0,"eventName":"Transfer","commitment":"CONFIRMED","parameters":[` + parameters + `]}`
}
