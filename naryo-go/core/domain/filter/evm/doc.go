// Package evm provides the EVM-specific ParameterDefinition implementations of
// the filter domain: the ABI's int<M>/uint<M> integers and the 20-byte address.
// The chain-agnostic definitions (array, bool, bytes, string, struct) live in
// the parent filter package, which never depends on this one.
package evm
