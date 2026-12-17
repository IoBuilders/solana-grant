package config

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter/solana"
)

// optionParameterPattern matches Anchor's option<T> IDL type, e.g.
// "option<string>" or "option<uint64>" — capturing T, which may itself be
// any parameter type token, including another compound one (an array, a
// tuple, or a nested option).
var optionParameterPattern = regexp.MustCompile(`^option<(.+)>$`)

// enumParameterPattern matches an Anchor enum whose variants may carry data,
// e.g. "enum<OnChain(uint8,uint8),OffChain>" — capturing the comma-separated
// variant list.
var enumParameterPattern = regexp.MustCompile(`^enum<(.+)>$`)

// enumVariantPattern matches one variant of an enum<...> token: a name,
// optionally followed by its parenthesized field types, e.g. "OffChain" or
// "Redemption(uint8,uint8)". The name only documents the variant: its index
// is its position in the list.
var enumVariantPattern = regexp.MustCompile(`^[A-Za-z_]\w*(?:\((.*)\))?$`)

// parseAnchorSignature parses an Ethereum-ABI-style signature into the event
// name and the ordered filter.ParameterDefinition of each declared
// parameter, including compound types: "type[]" (dynamic Vec<T>),
// "type[N]" (fixed [T; N]), and "(type1,type2,...)" (a positional
// tuple/struct) — each recursively parsed, so nesting to arbitrary depth is
// supported (an array of tuples, a tuple containing an array, and so on).
func parseAnchorSignature(signature string) (eventName string, params []filter.ParameterDefinition, err error) {
	return parseSignature(signature, parseAnchorParameterType)
}

// parseAnchorParameterType maps a single Ethereum-style type token — scalar
// or compound — to a filter.ParameterDefinition at the given position.
func parseAnchorParameterType(token string, position int) (filter.ParameterDefinition, error) {
	token = strings.TrimSpace(token)

	if strings.HasSuffix(token, "]") {
		return parseArrayParameterType(token, position, parseAnchorParameterType)
	}
	if strings.HasPrefix(token, "(") && strings.HasSuffix(token, ")") {
		return parseStructParameterType(token, position, parseAnchorParameterType)
	}
	if matches := optionParameterPattern.FindStringSubmatch(token); matches != nil {
		return parseOptionParameterType(matches[1], position)
	}
	if matches := enumParameterPattern.FindStringSubmatch(token); matches != nil {
		return parseEnumParameterType(matches[1], position)
	}

	switch token {
	case "bool":
		return filter.NewBoolParameterDefinition(position)
	case "string":
		return filter.NewStringParameterDefinition(position)
	case "address", "pubkey":
		return solana.NewPublicKeyParameterDefinition(position)
	case "bytes":
		return filter.NewBytesParameterDefinition(position)
	}

	if rest, ok := strings.CutPrefix(token, "bytes"); ok {
		if !isPositiveInteger(rest) {
			return nil, fmt.Errorf("invalid fixed-bytes size in %q", token)
		}
		n, _ := strconv.Atoi(rest)
		return filter.NewBytesFixedParameterDefinition(position, n)
	}
	if rest, ok := strings.CutPrefix(token, "uint"); ok {
		if !isPositiveInteger(rest) {
			return nil, fmt.Errorf("uint width is required in %q", token)
		}
		n, _ := strconv.Atoi(rest)
		return solana.NewUintParameterDefinition(position, n)
	}
	if rest, ok := strings.CutPrefix(token, "int"); ok {
		if !isPositiveInteger(rest) {
			return nil, fmt.Errorf("int width is required in %q", token)
		}
		n, _ := strconv.Atoi(rest)
		return solana.NewIntParameterDefinition(position, n)
	}
	if rest, ok := strings.CutPrefix(token, "float"); ok {
		if !isPositiveInteger(rest) {
			return nil, fmt.Errorf("float width is required in %q", token)
		}
		n, _ := strconv.Atoi(rest)
		return solana.NewFloatParameterDefinition(position, n)
	}

	return nil, fmt.Errorf("unsupported parameter type %q", token)
}

// parseOptionParameterType parses inner — the part of an "option<...>" token
// captured by optionParameterPattern — recursively as a parameter type, and
// wraps the result in an OptionParameterDefinition.
func parseOptionParameterType(inner string, position int) (filter.ParameterDefinition, error) {
	innerDef, err := parseAnchorParameterType(inner, 0)
	if err != nil {
		return nil, err
	}
	return solana.NewOptionParameterDefinition(position, innerDef)
}

// parseEnumParameterType parses body, the variant list of an "enum<...>"
// token, into an EnumParameterDefinition: one entry per variant, in order,
// each holding that variant's field types (none for a unit variant like
// "OffChain" or "OffChain()").
func parseEnumParameterType(body string, position int) (filter.ParameterDefinition, error) {
	variantTokens, err := splitTopLevel(body)
	if err != nil {
		return nil, err
	}

	variants := make([][]filter.ParameterDefinition, 0, len(variantTokens))
	for _, vt := range variantTokens {
		vt = strings.TrimSpace(vt)
		matches := enumVariantPattern.FindStringSubmatch(vt)
		if matches == nil {
			return nil, fmt.Errorf("invalid enum variant %q: expected Name or Name(type1,type2,...)", vt)
		}

		var fields []filter.ParameterDefinition
		if fieldsBody := strings.TrimSpace(matches[1]); fieldsBody != "" {
			fieldTokens, splitErr := splitTopLevel(fieldsBody)
			if splitErr != nil {
				return nil, splitErr
			}
			for i, ft := range fieldTokens {
				fieldDef, fieldErr := parseAnchorParameterType(ft, i)
				if fieldErr != nil {
					return nil, fieldErr
				}
				fields = append(fields, fieldDef)
			}
		}
		variants = append(variants, fields)
	}

	return solana.NewEnumParameterDefinition(position, variants)
}
