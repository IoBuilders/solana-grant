package config

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

// signaturePattern matches an Ethereum-style event signature, e.g.
// "Transfer(uint16,string,bytes)" — a name followed by a parenthesized,
// comma-separated (and possibly empty) list of parameter type tokens.
var signaturePattern = regexp.MustCompile(`^([A-Za-z_]\w*)\((.*)\)$`)

// parameterTypeParser maps a single type token — scalar or compound — to a
// filter.ParameterDefinition at the given position. Each strategy has its own
// (parseAnchorParameterType, parseSolidityParameterType), since the scalar
// types it accepts differ; compound types are parsed by the shared
// parseArrayParameterType and parseStructParameterType, which recurse into it.
type parameterTypeParser func(token string, position int) (filter.ParameterDefinition, error)

// parseSignature parses an Ethereum-ABI-style signature into the event name
// and the ordered filter.ParameterDefinition of each declared parameter, each
// parsed with parseType.
func parseSignature(signature string, parseType parameterTypeParser) (eventName string, params []filter.ParameterDefinition, err error) {
	matches := signaturePattern.FindStringSubmatch(strings.TrimSpace(signature))
	if matches == nil {
		return "", nil, fmt.Errorf("invalid signature %q: expected format Name(type1,type2,...)", signature)
	}

	eventName = matches[1]
	body := strings.TrimSpace(matches[2])
	if body == "" {
		return eventName, nil, nil
	}

	tokens, err := splitTopLevel(body)
	if err != nil {
		return "", nil, fmt.Errorf("invalid signature %q: %w", signature, err)
	}

	params = make([]filter.ParameterDefinition, 0, len(tokens))
	for position, token := range tokens {
		def, defErr := parseType(token, position)
		if defErr != nil {
			return "", nil, fmt.Errorf("invalid signature %q: %w", signature, defErr)
		}
		params = append(params, def)
	}
	return eventName, params, nil
}

// splitTopLevel splits s on commas that sit at bracket/paren/angle depth 0,
// so a tuple field, array element or enum variant that itself contains
// commas or delimiters is not split apart (e.g. "(uint64,bool),string" and
// "enum<A(uint8),B>,string" split into two tokens each). Returns an error on
// unbalanced delimiters.
func splitTopLevel(s string) ([]string, error) {
	var tokens []string
	depth := 0
	start := 0
	for i, r := range s {
		switch r {
		case '(', '[', '<':
			depth++
		case ')', ']', '>':
			depth--
			if depth < 0 {
				return nil, fmt.Errorf("unbalanced delimiters in %q", s)
			}
		case ',':
			if depth == 0 {
				tokens = append(tokens, s[start:i])
				start = i + 1
			}
		}
	}
	if depth != 0 {
		return nil, fmt.Errorf("unbalanced delimiters in %q", s)
	}
	return append(tokens, s[start:]), nil
}

// parseArrayParameterType parses a token known to end in "]" — either
// "type[]" (a dynamic list) or "type[N]" (a fixed one of N elements) — by locating the
// bracket matching the trailing "]" (scanning right-to-left and tracking
// depth, so "uint64[][]" and "(uint64,bool)[]" both resolve to their
// outermost trailing bracket pair rather than an inner one). The element
// type is parsed with parseType.
func parseArrayParameterType(token string, position int, parseType parameterTypeParser) (filter.ParameterDefinition, error) {
	depth := 0
	openIdx := -1
	for i := len(token) - 1; i >= 0; i-- {
		switch token[i] {
		case ']':
			depth++
		case '[':
			depth--
		}
		if depth == 0 {
			openIdx = i
			break
		}
	}
	if openIdx == -1 {
		return nil, fmt.Errorf("unbalanced brackets in %q", token)
	}

	elementDef, err := parseType(token[:openIdx], 0)
	if err != nil {
		return nil, err
	}

	lengthToken := token[openIdx+1 : len(token)-1]
	var length *int
	if lengthToken != "" {
		if !isPositiveInteger(lengthToken) {
			return nil, fmt.Errorf("invalid array length in %q", token)
		}
		n, _ := strconv.Atoi(lengthToken)
		length = &n
	}

	return filter.NewArrayParameterDefinition(position, elementDef, length)
}

// parseStructParameterType parses a token known to be wrapped in "(...)"
// into a positional tuple/struct — each field recursively parsed, with its
// own 0-based position restarting within the struct, with parseType.
func parseStructParameterType(token string, position int, parseType parameterTypeParser) (filter.ParameterDefinition, error) {
	fieldTokens, err := splitTopLevel(token[1 : len(token)-1])
	if err != nil {
		return nil, err
	}

	fields := make([]filter.ParameterDefinition, 0, len(fieldTokens))
	for i, ft := range fieldTokens {
		fieldDef, fieldErr := parseType(ft, i)
		if fieldErr != nil {
			return nil, fieldErr
		}
		fields = append(fields, fieldDef)
	}

	return filter.NewStructParameterDefinition(position, fields)
}

// isPositiveInteger reports whether s is a non-empty sequence of digits
// representing a strictly positive integer (rejects "", "0", "-1", "abc").
func isPositiveInteger(s string) bool {
	if s == "" {
		return false
	}
	n, err := strconv.Atoi(s)
	return err == nil && n > 0
}
