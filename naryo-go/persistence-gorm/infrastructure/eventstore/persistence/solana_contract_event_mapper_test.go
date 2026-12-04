//go:build test

package eventstorepersistence

import (
	"math/big"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

func TestFromSolanaContractEventDomain_ParameterValues(t *testing.T) {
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
		name          string
		param         parameter.ContractEventParameter
		expectedType  string
		expectedValue string
	}{
		{
			name:          "scalar",
			param:         u16(0, 26),
			expectedType:  "UINT",
			expectedValue: `26`,
		},
		{
			name:          "option some",
			param:         option(0, str(0, "US0378331005")),
			expectedType:  "OPTION",
			expectedValue: `{"position":0,"type":"STRING","value":"US0378331005"}`,
		},
		{
			name:          "option none",
			param:         option(0, nil),
			expectedType:  "OPTION",
			expectedValue: `null`,
		},
		{
			name:         "array",
			param:        array(0, u16(0, 0), u16(1, 1), u16(2, 26)),
			expectedType: "ARRAY",
			expectedValue: `[
				{"position":0,"type":"UINT","value":0},
				{"position":1,"type":"UINT","value":1},
				{"position":2,"type":"UINT","value":26}]`,
		},
		{
			name:          "empty array",
			param:         array(0),
			expectedType:  "ARRAY",
			expectedValue: `[]`,
		},
		{
			name:         "struct",
			param:        structure(0, str(0, "US0378331005"), boolean(1, true)),
			expectedType: "STRUCT",
			expectedValue: `[
				{"position":0,"type":"STRING","value":"US0378331005"},
				{"position":1,"type":"BOOL","value":true}]`,
		},
		{
			name:         "option of array of struct",
			param:        option(0, array(0, structure(0, u16(0, 7), option(1, str(0, "x"))))),
			expectedType: "OPTION",
			expectedValue: `{"position":0,"type":"ARRAY","value":[
				{"position":0,"type":"STRUCT","value":[
					{"position":0,"type":"UINT","value":7},
					{"position":1,"type":"OPTION","value":{"position":0,"type":"STRING","value":"x"}}]}]}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, err := event.NewSolanaContractEvent(uuid.New(), uuid.New(), "Program1", "Sig1", 42, 0, []parameter.ContractEventParameter{tt.param}, "Transfer", common.CommitmentConfirmed)
			require.NoError(t, err)

			model, err := FromSolanaContractEventDomain(e)

			require.NoError(t, err)
			require.Len(t, model.Parameters, 1)
			assert.Equal(t, tt.expectedType, model.Parameters[0].Type)
			assert.Equal(t, 0, model.Parameters[0].Position)
			assert.JSONEq(t, tt.expectedValue, string(model.Parameters[0].Value))
		})
	}
}
