package evm

import (
	"errors"
	"strings"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/rpc"
)

// errCodeExecutionReverted is the JSON-RPC error code of an eth_call that
// reverted. Not every node uses it, hence isRevert.
const errCodeExecutionReverted = 3

// decodeRevertReason returns the human-readable reason carried by the hex
// encoded revert data: the message of a Solidity require/revert or the
// description of a panic. Any other data (e.g. a custom error, which needs the
// contract's ABI) is returned as it is, and empty data as nil.
func decodeRevertReason(data string) *string {
	if data == "" || data == "0x" {
		return nil
	}
	raw, err := hexutil.Decode(data)
	if err != nil {
		return &data
	}
	reason, err := abi.UnpackRevert(raw)
	if err != nil {
		return &data
	}
	return &reason
}

// revertReasonFromError returns the revert reason err, an eth_call failure,
// carries. ok is false when err isn't a revert but any other failure.
func revertReasonFromError(err error) (reason *string, ok bool) {
	var rpcErr rpc.Error
	if !errors.As(err, &rpcErr) || !isRevert(rpcErr) {
		return nil, false
	}
	var dataErr rpc.DataError
	if errors.As(err, &dataErr) {
		if data, isString := dataErr.ErrorData().(string); isString {
			return decodeRevertReason(data), true
		}
	}
	return nil, true
}

func isRevert(err rpc.Error) bool {
	return err.ErrorCode() == errCodeExecutionReverted || strings.Contains(strings.ToLower(err.Error()), "revert")
}
