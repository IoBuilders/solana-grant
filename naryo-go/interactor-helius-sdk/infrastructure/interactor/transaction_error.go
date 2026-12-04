package interactor

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
)

// Why this decoder exists:
//
// The Solana RPC (getBlock/getTransaction) returns a failed transaction's
// meta.err as JSON, e.g. {"InstructionError":[0,{"Custom":6002}]}, and that is
// the format block.SolanaTransaction.Err carries everywhere downstream:
// core's SolanaTransactionEvent.DecodedError (core/domain/event/
// solana_transaction_error.go) parses it as JSON to pull out the failing
// instruction index and Custom program error code, which it then resolves to
// an Anchor/program error name.
//
// Geyser (and so Helius Laserstream) does not send that JSON. Its
// TransactionStatusMeta.err.err field holds the raw bincode serialization of
// the Rust TransactionError enum: a u32 little-endian variant index followed
// by the variant's payload, if any. Passed through as-is, those bytes would be
// unreadable to DecodedError, and transactions from this interactor would
// carry a different Err than the same transaction from the RPC interactor.
//
// So this file decodes the bincode bytes back into the Rust enum's value and
// re-encodes it as the JSON the RPC would have returned (serde's externally
// tagged enum form), keeping both interactors interchangeable for consumers.
//
// bincode carries only variant indexes, not names, so decoding depends on the
// variant lists below matching the Rust declaration order exactly. If Solana
// appends a variant, decoding fails with "unknown variant" until it is added
// here, rather than mislabelling the error.

// transactionErrorVariants lists Solana's TransactionError variants in
// declaration order (solana-transaction-error 3.4.0): bincode encodes an enum
// variant as its u32 little-endian index in this list.
var transactionErrorVariants = []string{
	"AccountInUse",
	"AccountLoadedTwice",
	"AccountNotFound",
	"ProgramAccountNotFound",
	"InsufficientFundsForFee",
	"InvalidAccountForFee",
	"AlreadyProcessed",
	"BlockhashNotFound",
	"InstructionError", // (u8, InstructionError)
	"CallChainTooDeep",
	"MissingSignatureForFee",
	"InvalidAccountIndex",
	"SignatureFailure",
	"InvalidProgramForExecution",
	"SanitizeFailure",
	"ClusterMaintenance",
	"AccountBorrowOutstanding",
	"WouldExceedMaxBlockCostLimit",
	"UnsupportedVersion",
	"InvalidWritableAccount",
	"WouldExceedMaxAccountCostLimit",
	"WouldExceedAccountDataBlockLimit",
	"TooManyAccountLocks",
	"AddressLookupTableNotFound",
	"InvalidAddressLookupTableOwner",
	"InvalidAddressLookupTableData",
	"InvalidAddressLookupTableIndex",
	"InvalidRentPayingAccount",
	"WouldExceedMaxVoteCostLimit",
	"WouldExceedAccountDataTotalLimit",
	"DuplicateInstruction",     // (u8)
	"InsufficientFundsForRent", // {account_index: u8}
	"MaxLoadedAccountsDataSizeExceeded",
	"InvalidLoadedAccountsDataSizeLimit",
	"ResanitizationNeeded",
	"ProgramExecutionTemporarilyRestricted", // {account_index: u8}
	"UnbalancedTransaction",
	"ProgramCacheHitMaxLimit",
	"CommitCancelled",
}

// instructionErrorVariants lists Solana's InstructionError variants in
// declaration order (solana-instruction-error 2.5.0).
var instructionErrorVariants = []string{
	"GenericError",
	"InvalidArgument",
	"InvalidInstructionData",
	"InvalidAccountData",
	"AccountDataTooSmall",
	"InsufficientFunds",
	"IncorrectProgramId",
	"MissingRequiredSignature",
	"AccountAlreadyInitialized",
	"UninitializedAccount",
	"UnbalancedInstruction",
	"ModifiedProgramId",
	"ExternalAccountLamportSpend",
	"ExternalAccountDataModified",
	"ReadonlyLamportChange",
	"ReadonlyDataModified",
	"DuplicateAccountIndex",
	"ExecutableModified",
	"RentEpochModified",
	"NotEnoughAccountKeys",
	"AccountDataSizeChanged",
	"AccountNotExecutable",
	"AccountBorrowFailed",
	"AccountBorrowOutstanding",
	"DuplicateAccountOutOfSync",
	"Custom", // (u32)
	"InvalidError",
	"ExecutableDataModified",
	"ExecutableLamportChange",
	"ExecutableAccountNotRentExempt",
	"UnsupportedProgramId",
	"CallDepth",
	"MissingAccount",
	"ReentrancyNotAllowed",
	"MaxSeedLengthExceeded",
	"InvalidSeeds",
	"InvalidRealloc",
	"ComputationalBudgetExceeded",
	"PrivilegeEscalation",
	"ProgramEnvironmentSetupFailure",
	"ProgramFailedToComplete",
	"ProgramFailedToCompile",
	"Immutable",
	"IncorrectAuthority",
	"BorshIoError",
	"AccountNotRentExempt",
	"InvalidAccountOwner",
	"ArithmeticOverflow",
	"UnsupportedSysvar",
	"IllegalOwner",
	"MaxAccountsDataAllocationsExceeded",
	"MaxAccountsExceeded",
	"MaxInstructionTraceLengthExceeded",
	"BuiltinProgramsMustConsumeComputeUnits",
}

// DecodeTransactionError decodes a bincode-serialized Solana TransactionError,
// as sent by geyser, into the JSON form the Solana RPC returns for a
// transaction's meta.err (serde's externally tagged enum encoding), e.g.
// "AccountInUse" or {"InstructionError":[0,{"Custom":6002}]}.
func DecodeTransactionError(data []byte) (string, error) {
	r := bincodeReader{data: data}
	value, err := r.transactionError()
	if err != nil {
		return "", fmt.Errorf("helius: decode transaction error: %w", err)
	}
	if len(r.data) != 0 {
		return "", fmt.Errorf("helius: decode transaction error: %d trailing bytes", len(r.data))
	}

	out, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("helius: encode transaction error: %w", err)
	}
	return string(out), nil
}

type bincodeReader struct {
	data []byte
}

func (r *bincodeReader) u8() (uint8, error) {
	if len(r.data) < 1 {
		return 0, fmt.Errorf("unexpected end of input reading u8")
	}
	v := r.data[0]
	r.data = r.data[1:]
	return v, nil
}

func (r *bincodeReader) u32() (uint32, error) {
	if len(r.data) < 4 {
		return 0, fmt.Errorf("unexpected end of input reading u32")
	}
	v := binary.LittleEndian.Uint32(r.data)
	r.data = r.data[4:]
	return v, nil
}

func (r *bincodeReader) variant(names []string, enum string) (string, error) {
	idx, err := r.u32()
	if err != nil {
		return "", err
	}
	if int(idx) >= len(names) {
		return "", fmt.Errorf("unknown %s variant %d", enum, idx)
	}
	return names[idx], nil
}

func (r *bincodeReader) transactionError() (any, error) {
	name, err := r.variant(transactionErrorVariants, "TransactionError")
	if err != nil {
		return nil, err
	}

	switch name {
	case "InstructionError":
		index, err := r.u8()
		if err != nil {
			return nil, err
		}
		inner, err := r.instructionError()
		if err != nil {
			return nil, err
		}
		return map[string]any{name: []any{index, inner}}, nil
	case "DuplicateInstruction":
		index, err := r.u8()
		if err != nil {
			return nil, err
		}
		return map[string]any{name: index}, nil
	case "InsufficientFundsForRent", "ProgramExecutionTemporarilyRestricted":
		index, err := r.u8()
		if err != nil {
			return nil, err
		}
		return map[string]any{name: map[string]any{"account_index": index}}, nil
	default:
		return name, nil
	}
}

func (r *bincodeReader) instructionError() (any, error) {
	name, err := r.variant(instructionErrorVariants, "InstructionError")
	if err != nil {
		return nil, err
	}

	if name == "Custom" {
		code, err := r.u32()
		if err != nil {
			return nil, err
		}
		return map[string]any{name: code}, nil
	}
	return name, nil
}
