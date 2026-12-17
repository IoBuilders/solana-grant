package block

import "time"

// SolanaBlock mirrors the result of the Solana getBlock RPC call.
type SolanaBlock struct {
	Slot              uint64
	Blockhash         string
	PreviousBlockhash string
	ParentSlot        uint64
	BlockHeight       *uint64    // nullable in RPC
	BlockTime         *time.Time // nullable in RPC
	Transactions      []SolanaTransaction
}

// Number returns the block's slot.
func (b SolanaBlock) Number() uint64 { return b.Slot }

// Hash returns the block's blockhash.
func (b SolanaBlock) Hash() string { return b.Blockhash }

func (SolanaBlock) block() {}

// SolanaTransaction mirrors a single transaction within a Solana getBlock RPC
// response.
type SolanaTransaction struct {
	Signature string
	// Accounts is the transaction message's full account list, as returned
	// by the RPC response — distinct from any single Instruction's Accounts,
	// which only lists the accounts that instruction references.
	Accounts     []string
	Instructions []Instruction
	Logs         []string
	Err          *string
}

// Instruction is a single instruction within a SolanaTransaction.
type Instruction struct {
	ProgramID string
	Data      []byte
	Accounts  []string
	Inner     bool
	Index     int // index inside all transaction instructions. External instructions go first and inner after
}

// SolanaSubscriptionUpdate is an update of a GRPC transaction subscription: a
// SolanaSubscriptionTransaction or a SolanaSubscriptionSlot, in stream order.
type SolanaSubscriptionUpdate interface {
	subscriptionUpdate()
}

// SolanaSubscriptionTransaction is the representation of what is returned in the GRPC transaction subscription
type SolanaSubscriptionTransaction struct {
	Slot        uint64
	Transaction SolanaTransaction
}

func (SolanaSubscriptionTransaction) subscriptionUpdate() {}

// SolanaSubscriptionSlot reports that the stream has delivered every
// transaction up to and including Slot at the node's commitment.
type SolanaSubscriptionSlot struct {
	Slot uint64
}

func (SolanaSubscriptionSlot) subscriptionUpdate() {}

var (
	_ Block                    = (*SolanaBlock)(nil)
	_ SolanaSubscriptionUpdate = SolanaSubscriptionTransaction{}
	_ SolanaSubscriptionUpdate = SolanaSubscriptionSlot{}
)
