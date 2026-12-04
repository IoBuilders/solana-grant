package common

// Commitment is the confirmation level a node is configured to read the
// chain at, and that the events it captures are stamped with. The names are
// chain-neutral; each chain's interactor maps them to its own terms:
//
//	Commitment   Solana RPC   Ethereum block tag
//	UNCONFIRMED  processed    latest
//	CONFIRMED    confirmed    safe
//	FINALIZED    finalized    finalized
type Commitment string

const (
	CommitmentUnconfirmed Commitment = "UNCONFIRMED"
	CommitmentConfirmed   Commitment = "CONFIRMED"
	CommitmentFinalized   Commitment = "FINALIZED"
)

func (c Commitment) IsValid() bool {
	switch c {
	case CommitmentUnconfirmed, CommitmentConfirmed, CommitmentFinalized:
		return true
	}
	return false
}

func (c Commitment) String() string {
	return string(c)
}

func AllCommitments() []Commitment {
	return []Commitment{CommitmentUnconfirmed, CommitmentConfirmed, CommitmentFinalized}
}

// SolanaProcessedForkDepth is how many slots a processed (UNCONFIRMED) Solana
// slot can still be forked away by, the margin Helius' LaserStream SDK also
// rewinds by when it resumes a processed stream.
const SolanaProcessedForkDepth uint64 = 31

// SolanaForkMargin is how many slots before the latest one seen at c a Solana
// stream must resume from, so a fork can't skip a transaction.
func (c Commitment) SolanaForkMargin() uint64 {
	switch c {
	case CommitmentUnconfirmed:
		return SolanaProcessedForkDepth
	case CommitmentConfirmed, CommitmentFinalized:
		return 0
	}
	return 0
}
