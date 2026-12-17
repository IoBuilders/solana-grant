package node

// Type discriminates the kind of blockchain a Node points to.
//
// Reserved for future support: "HEDERA".
type Type string

const (
	TypeSolana Type = "SOLANA"
	TypeEvm    Type = "EVM"
)

func (t Type) IsValid() bool {
	switch t {
	case TypeSolana, TypeEvm:
		return true
	}
	return false
}

func (t Type) String() string {
	return string(t)
}
