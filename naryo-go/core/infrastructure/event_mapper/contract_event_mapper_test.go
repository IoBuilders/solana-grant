//go:build test

package eventmapper

import (
	"encoding/json"
	"math"
	"math/big"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

func TestMapContractEvent(t *testing.T) {
	programId := "programId"
	signature := "signature"
	eventName := "eventName"
	nodeID := uuid.New()
	filterID := uuid.New()
	param, err := parameter.NewSolanaStringParameter(0, "value")
	require.NoError(t, err)
	e, err := event.NewSolanaContractEvent(nodeID, uuid.New(), programId, signature, 42, 0, []parameter.ContractEventParameter{param}, eventName, common.CommitmentConfirmed)
	require.NoError(t, err)

	payload := MapContractEvent(e, &filterID)

	assert.NotEqual(t, uuid.Nil, payload.ID)
	assert.Equal(t, e.EventID(), payload.ID)
	assert.Equal(t, eventName, payload.EventName)
	assert.Equal(t, nodeID, payload.NodeID)
	require.NotNil(t, payload.FilterID)
	assert.Equal(t, filterID, *payload.FilterID)
	assert.Equal(t, programId, payload.ProgramID)
	assert.Equal(t, signature, payload.Signature)
	assert.Equal(t, uint64(42), payload.Slot)
	require.Len(t, payload.Parameters, 1)
	assert.Equal(t, param.Position(), payload.Parameters[0].Position)
	assert.Equal(t, "STRING", payload.Parameters[0].Type)
	assert.Equal(t, param.Value(), payload.Parameters[0].Value)
}

func TestMapContractEvent_NoFilter(t *testing.T) {
	param, err := parameter.NewSolanaStringParameter(0, "value")
	require.NoError(t, err)
	e, err := event.NewSolanaContractEvent(uuid.New(), uuid.New(), "Program1", "Sig1", 42, 0, []parameter.ContractEventParameter{param}, "Transfer", common.CommitmentConfirmed)
	require.NoError(t, err)

	payload := MapContractEvent(e, nil)

	assert.Nil(t, payload.FilterID)
}

func TestMapContractEvent_NestedParameters(t *testing.T) {
	str := func(position int, value string) parameter.ContractEventParameter {
		p, err := parameter.NewSolanaStringParameter(position, value)
		require.NoError(t, err)
		return p
	}
	u16 := func(position int, value int64) parameter.ContractEventParameter {
		p, err := parameter.NewSolanaUintParameter(position, big.NewInt(value), 16)
		require.NoError(t, err)
		return p
	}
	boolean := func(position int, value bool) parameter.ContractEventParameter {
		p, err := parameter.NewSolanaBoolParameter(position, value)
		require.NoError(t, err)
		return p
	}
	option := func(position int, value parameter.ContractEventParameter) parameter.ContractEventParameter {
		p, err := parameter.NewSolanaOptionParameter(position, value)
		require.NoError(t, err)
		return p
	}
	array := func(position int, value ...parameter.ContractEventParameter) parameter.ContractEventParameter {
		if value == nil {
			value = []parameter.ContractEventParameter{}
		}
		p, err := parameter.NewSolanaArrayParameter(position, value)
		require.NoError(t, err)
		return p
	}
	structure := func(position int, value ...parameter.ContractEventParameter) parameter.ContractEventParameter {
		p, err := parameter.NewSolanaStructParameter(position, value)
		require.NoError(t, err)
		return p
	}

	tests := []struct {
		name     string
		param    parameter.ContractEventParameter
		expected string
	}{
		{
			name:     "option some",
			param:    option(0, str(0, "US0378331005")),
			expected: `{"position":0,"type":"OPTION","value":{"position":0,"type":"STRING","value":"US0378331005"}}`,
		},
		{
			name:     "option none",
			param:    option(0, nil),
			expected: `{"position":0,"type":"OPTION","value":null}`,
		},
		{
			name:  "array",
			param: array(0, u16(0, 0), u16(1, 1), u16(2, 26)),
			expected: `{"position":0,"type":"ARRAY","value":[
				{"position":0,"type":"UINT","value":"0"},
				{"position":1,"type":"UINT","value":"1"},
				{"position":2,"type":"UINT","value":"26"}]}`,
		},
		{
			name:     "empty array",
			param:    array(0),
			expected: `{"position":0,"type":"ARRAY","value":[]}`,
		},
		{
			name:  "struct",
			param: structure(0, str(0, "US0378331005"), boolean(1, true)),
			expected: `{"position":0,"type":"STRUCT","value":[
				{"position":0,"type":"STRING","value":"US0378331005"},
				{"position":1,"type":"BOOL","value":true}]}`,
		},
		{
			name:  "option of array of struct",
			param: option(0, array(0, structure(0, u16(0, 7), option(1, str(0, "x"))))),
			expected: `{"position":0,"type":"OPTION","value":
				{"position":0,"type":"ARRAY","value":[
					{"position":0,"type":"STRUCT","value":[
						{"position":0,"type":"UINT","value":"7"},
						{"position":1,"type":"OPTION","value":{"position":0,"type":"STRING","value":"x"}}]}]}}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, err := event.NewSolanaContractEvent(uuid.New(), uuid.New(), "Program1", "Sig1", 42, 0, []parameter.ContractEventParameter{tt.param}, "Transfer", common.CommitmentConfirmed)
			require.NoError(t, err)

			payload := MapContractEvent(e, nil)

			require.Len(t, payload.Parameters, 1)
			actual, err := json.Marshal(payload.Parameters[0])
			require.NoError(t, err)
			assert.JSONEq(t, tt.expected, string(actual))
		})
	}
}

func TestMapContractEvent_NumericParametersAsStrings(t *testing.T) {
	bigInt := func(s string) *big.Int {
		n, ok := new(big.Int).SetString(s, 10)
		require.True(t, ok)
		return n
	}
	unsigned := func(value *big.Int, bitSize int) parameter.ContractEventParameter {
		p, err := parameter.NewSolanaUintParameter(0, value, bitSize)
		require.NoError(t, err)
		return p
	}
	signed := func(value *big.Int, bitSize int) parameter.ContractEventParameter {
		p, err := parameter.NewSolanaIntParameter(0, value, bitSize)
		require.NoError(t, err)
		return p
	}
	floating := func(value float64, bitSize int) parameter.ContractEventParameter {
		p, err := parameter.NewSolanaFloatParameter(0, value, bitSize)
		require.NoError(t, err)
		return p
	}

	tests := []struct {
		name     string
		param    parameter.ContractEventParameter
		expected string
	}{
		{name: "u8", param: unsigned(big.NewInt(8), 8), expected: `"8"`},
		{name: "u64 max", param: unsigned(bigInt("18446744073709551615"), 64), expected: `"18446744073709551615"`},
		{name: "u128 max", param: unsigned(bigInt("340282366920938463463374607431768211455"), 128), expected: `"340282366920938463463374607431768211455"`},
		{name: "i64 min", param: signed(bigInt("-9223372036854775808"), 64), expected: `"-9223372036854775808"`},
		{name: "i128 min", param: signed(bigInt("-170141183460469231731687303715884105728"), 128), expected: `"-170141183460469231731687303715884105728"`},
		{name: "f64", param: floating(1.5, 64), expected: `"1.5"`},
		{name: "f32 widened", param: floating(float64(float32(0.1)), 32), expected: `"0.10000000149011612"`},
		{name: "f64 max", param: floating(math.MaxFloat64, 64), expected: `"1.7976931348623157e+308"`},
		{name: "f64 tiny", param: floating(1e-7, 64), expected: `"1e-07"`},
		{name: "NaN", param: floating(math.NaN(), 64), expected: `"NaN"`},
		{name: "+Inf", param: floating(math.Inf(1), 32), expected: `"Infinity"`},
		{name: "-Inf", param: floating(math.Inf(-1), 64), expected: `"-Infinity"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, err := event.NewSolanaContractEvent(uuid.New(), uuid.New(), "Program1", "Sig1", 42, 0, []parameter.ContractEventParameter{tt.param}, "Transfer", common.CommitmentConfirmed)
			require.NoError(t, err)

			payload := MapContractEvent(e, nil)

			require.Len(t, payload.Parameters, 1)
			actual, err := json.Marshal(payload.Parameters[0].Value)
			require.NoError(t, err)
			assert.JSONEq(t, tt.expected, string(actual))
		})
	}
}
