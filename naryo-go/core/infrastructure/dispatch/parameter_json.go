package eventcodec

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strconv"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

// The JSON types of EvmIntParameter and EvmUintParameter. Their domain
// types are INT and UINT, like SolanaIntParameter's and SolanaUintParameter's,
// so they get JSON types of their own to be rebuilt as the right
// implementation.
const (
	evmIntJSONType  = "EVM_INT"
	evmUintJSONType = "EVM_UINT"
)

// parameterJSON carries one ContractEventParameter. Type says which
// implementation to rebuild and how Value is encoded. It is the parameter's
// domain type, except for EVM integers, which use evmIntJSONType and
// evmUintJSONType:
//
//   - BOOL: a JSON boolean
//   - INT, UINT, EVM_INT, EVM_UINT: the decimal integer as a string, since
//     it may not fit a JSON number (up to 128 bits on Solana, 256 on EVM)
//   - FLOAT: the number as a string, since JSON has no NaN or infinities
//   - STRING, PUBLIC_KEY, ADDRESS: a JSON string
//   - BYTES, BYTES_FIXED: the bytes in base64
//   - ARRAY, STRUCT: an array of parameterJSON
//   - OPTION: a parameterJSON, or null when the option is None
//
// BitSize is only set for INT, UINT, EVM_INT, EVM_UINT and FLOAT, and
// ByteLength for BYTES_FIXED; they are 0 for every other type.
type parameterJSON struct {
	Type       string          `json:"type"`
	Position   int             `json:"position"`
	BitSize    int             `json:"bitSize"`
	ByteLength int             `json:"byteLength"`
	Value      json.RawMessage `json:"value"`
}

func fromParameters(parameters []parameter.ContractEventParameter) ([]parameterJSON, error) {
	encoded := make([]parameterJSON, len(parameters))
	for i, p := range parameters {
		j, err := fromParameter(p)
		if err != nil {
			return nil, err
		}
		encoded[i] = j
	}
	return encoded, nil
}

func fromParameter(p parameter.ContractEventParameter) (parameterJSON, error) {
	j := parameterJSON{Type: p.Type().String(), Position: p.Position()}
	var value any
	switch v := p.(type) {
	case parameter.BoolParameter,
		parameter.StringParameter,
		parameter.SolanaPublicKeyParameter,
		parameter.EvmAddressParameter,
		parameter.BytesParameter:
		value = p.Value()
	case parameter.SolanaUintParameter:
		value, j.BitSize = v.Value().(*big.Int).String(), v.BitSize
	case parameter.SolanaIntParameter:
		value, j.BitSize = v.Value().(*big.Int).String(), v.BitSize
	case parameter.EvmUintParameter:
		j.Type, value, j.BitSize = evmUintJSONType, v.Value().(*big.Int).String(), v.BitSize
	case parameter.EvmIntParameter:
		j.Type, value, j.BitSize = evmIntJSONType, v.Value().(*big.Int).String(), v.BitSize
	case parameter.SolanaFloatParameter:
		value, j.BitSize = strconv.FormatFloat(v.Value().(float64), 'g', -1, 64), v.BitSize
	case parameter.BytesFixedParameter:
		value, j.ByteLength = v.Value(), v.ByteLength
	case parameter.ArrayParameter, parameter.StructParameter:
		nested, err := fromParameters(p.Value().([]parameter.ContractEventParameter))
		if err != nil {
			return parameterJSON{}, err
		}
		value = nested
	case parameter.SolanaOptionParameter:
		if inner, ok := v.Value().(parameter.ContractEventParameter); ok && inner != nil {
			nested, err := fromParameter(inner)
			if err != nil {
				return parameterJSON{}, err
			}
			value = nested
		}
	default:
		return parameterJSON{}, fmt.Errorf("parameter at position %d: unsupported parameter %T", p.Position(), p)
	}

	raw, err := json.Marshal(value)
	if err != nil {
		return parameterJSON{}, fmt.Errorf("parameter at position %d: %w", p.Position(), err)
	}
	j.Value = raw
	return j, nil
}

func toParameters(encoded []parameterJSON) ([]parameter.ContractEventParameter, error) {
	parameters := make([]parameter.ContractEventParameter, len(encoded))
	for i, j := range encoded {
		p, err := j.toDomain()
		if err != nil {
			return nil, err
		}
		parameters[i] = p
	}
	return parameters, nil
}

func (j parameterJSON) toDomain() (parameter.ContractEventParameter, error) {
	p, err := j.rebuild()
	if err != nil {
		return nil, fmt.Errorf("parameter %s at position %d: %w", j.Type, j.Position, err)
	}
	return p, nil
}

func (j parameterJSON) rebuild() (parameter.ContractEventParameter, error) {
	switch j.Type {
	case evmUintJSONType:
		value, err := j.bigIntValue()
		if err != nil {
			return nil, err
		}
		return parameter.NewEvmUintParameter(j.Position, value, j.BitSize)
	case evmIntJSONType:
		value, err := j.bigIntValue()
		if err != nil {
			return nil, err
		}
		return parameter.NewEvmIntParameter(j.Position, value, j.BitSize)
	}
	switch t := parameter.Type(j.Type); t {
	case parameter.TypeBool:
		var value bool
		if err := json.Unmarshal(j.Value, &value); err != nil {
			return nil, err
		}
		return parameter.NewBoolParameter(j.Position, value)
	case parameter.TypeUint:
		value, err := j.bigIntValue()
		if err != nil {
			return nil, err
		}
		return parameter.NewSolanaUintParameter(j.Position, value, j.BitSize)
	case parameter.TypeInt:
		value, err := j.bigIntValue()
		if err != nil {
			return nil, err
		}
		return parameter.NewSolanaIntParameter(j.Position, value, j.BitSize)
	case parameter.TypeFloat:
		var s string
		if err := json.Unmarshal(j.Value, &s); err != nil {
			return nil, err
		}
		value, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil, err
		}
		return parameter.NewSolanaFloatParameter(j.Position, value, j.BitSize)
	case parameter.TypeString:
		var value string
		if err := json.Unmarshal(j.Value, &value); err != nil {
			return nil, err
		}
		return parameter.NewStringParameter(j.Position, value)
	case parameter.TypePublicKey:
		var value string
		if err := json.Unmarshal(j.Value, &value); err != nil {
			return nil, err
		}
		return parameter.NewSolanaPublicKeyParameter(j.Position, value)
	case parameter.TypeAddress:
		var value string
		if err := json.Unmarshal(j.Value, &value); err != nil {
			return nil, err
		}
		return parameter.NewEvmAddressParameter(j.Position, value)
	case parameter.TypeBytes:
		var value []byte
		if err := json.Unmarshal(j.Value, &value); err != nil {
			return nil, err
		}
		return parameter.NewBytesParameter(j.Position, value)
	case parameter.TypeBytesFixed:
		var value []byte
		if err := json.Unmarshal(j.Value, &value); err != nil {
			return nil, err
		}
		return parameter.NewBytesFixedParameter(j.Position, value, j.ByteLength)
	case parameter.TypeArray:
		value, err := j.nestedValues()
		if err != nil {
			return nil, err
		}
		return parameter.NewArrayParameter(j.Position, value)
	case parameter.TypeStruct:
		value, err := j.nestedValues()
		if err != nil {
			return nil, err
		}
		return parameter.NewStructParameter(j.Position, value)
	case parameter.TypeOption:
		var nested *parameterJSON
		if err := json.Unmarshal(j.Value, &nested); err != nil {
			return nil, err
		}
		if nested == nil {
			return parameter.NewSolanaOptionParameter(j.Position, nil)
		}
		value, err := nested.toDomain()
		if err != nil {
			return nil, err
		}
		return parameter.NewSolanaOptionParameter(j.Position, value)
	default:
		return nil, fmt.Errorf("unknown parameter type %q", t)
	}
}

func (j parameterJSON) bigIntValue() (*big.Int, error) {
	var s string
	if err := json.Unmarshal(j.Value, &s); err != nil {
		return nil, err
	}
	value, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return nil, fmt.Errorf("invalid integer %q", s)
	}
	return value, nil
}

// nestedValues decodes the parameters of an ARRAY or STRUCT. An empty array
// stays a non-nil empty slice, which is what an empty Vec<T> decodes to.
func (j parameterJSON) nestedValues() ([]parameter.ContractEventParameter, error) {
	var nested []parameterJSON
	if err := json.Unmarshal(j.Value, &nested); err != nil {
		return nil, err
	}
	if nested == nil {
		return nil, fmt.Errorf("value is null")
	}
	return toParameters(nested)
}
