package config

import (
	"fmt"
	"strconv"
	"strings"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter/evm"
)

// solidityDefaultIntegerBitSize is the width of Solidity's bare uint/int
// types, aliases of uint256/int256.
const solidityDefaultIntegerBitSize = 256

// solidityMaxFixedBytesLength is the largest fixed-size byte array Solidity
// declares (bytes32).
const solidityMaxFixedBytesLength = 32

// parseSoliditySignature parses a Solidity event signature in its canonical
// form, e.g. "Transfer(address,address,uint256)", into the event name and the
// ordered filter.ParameterDefinition of each declared parameter, including
// compound types: "type[]", "type[N]" and "(type1,type2,...)" (a tuple), to
// arbitrary depth.
func parseSoliditySignature(signature string) (eventName string, params []filter.ParameterDefinition, err error) {
	return parseSignature(signature, parseSolidityParameterType)
}

// parseSolidityParameterType maps a single Solidity type token — scalar or
// compound — to a filter.ParameterDefinition at the given position.
func parseSolidityParameterType(token string, position int) (filter.ParameterDefinition, error) {
	token = strings.TrimSpace(token)

	if strings.HasSuffix(token, "]") {
		return parseArrayParameterType(token, position, parseSolidityParameterType)
	}
	if strings.HasPrefix(token, "(") && strings.HasSuffix(token, ")") {
		return parseStructParameterType(token, position, parseSolidityParameterType)
	}

	switch token {
	case "bool":
		return filter.NewBoolParameterDefinition(position)
	case "string":
		return filter.NewStringParameterDefinition(position)
	case "address":
		return evm.NewAddressParameterDefinition(position)
	case "bytes":
		return filter.NewBytesParameterDefinition(position)
	case "uint":
		return evm.NewUintParameterDefinition(position, solidityDefaultIntegerBitSize)
	case "int":
		return evm.NewIntParameterDefinition(position, solidityDefaultIntegerBitSize)
	}

	if rest, ok := strings.CutPrefix(token, "bytes"); ok {
		if !isPositiveInteger(rest) {
			return nil, fmt.Errorf("invalid fixed-bytes size in %q", token)
		}
		n, _ := strconv.Atoi(rest)
		if n > solidityMaxFixedBytesLength {
			return nil, fmt.Errorf("fixed-bytes size must be at most %d in %q", solidityMaxFixedBytesLength, token)
		}
		return filter.NewBytesFixedParameterDefinition(position, n)
	}
	if rest, ok := strings.CutPrefix(token, "uint"); ok {
		if !isPositiveInteger(rest) {
			return nil, fmt.Errorf("invalid uint width in %q", token)
		}
		n, _ := strconv.Atoi(rest)
		return evm.NewUintParameterDefinition(position, n)
	}
	if rest, ok := strings.CutPrefix(token, "int"); ok {
		if !isPositiveInteger(rest) {
			return nil, fmt.Errorf("invalid int width in %q", token)
		}
		n, _ := strconv.Atoi(rest)
		return evm.NewIntParameterDefinition(position, n)
	}

	return nil, fmt.Errorf("unsupported parameter type %q", token)
}
