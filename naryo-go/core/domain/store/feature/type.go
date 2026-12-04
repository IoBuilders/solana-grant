package feature

// Type discriminates which concern a Configuration configures.
type Type string

const (
	TypeEvent Type = "EVENT"
)

func (t Type) IsValid() bool {
	switch t {
	case TypeEvent:
		return true
	}
	return false
}

func (t Type) String() string {
	return string(t)
}
