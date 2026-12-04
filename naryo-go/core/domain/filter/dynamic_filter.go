package filter

import (
	"strings"

	"github.com/google/uuid"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

// DynamicFilter is a filter template attached to an EventFilter. When a
// contract event matches that parent filter, MapToFilter builds a concrete
// Filter out of it, reading the addresses it targets from the event's
// parameters at the template's configured (0-based) positions. A template
// carries no ID or NodeID of its own: the built filter shares the parent's
// node, and its ID is derived from the parent's ID, the template's name and
// the resolved addresses, so building it again for the same addresses yields
// the same filter. The interface is closed to this package via the
// unexported validate().
type DynamicFilter interface {
	Name() Name
	Type() FilterType
	MapToFilter(parentID, nodeID uuid.UUID, parameters []parameter.ContractEventParameter) (Filter, error)

	validate() error
}

type dynamicFilter struct {
	name       Name
	filterType FilterType
}

func (f *dynamicFilter) Name() Name {
	return f.name
}

func (f *dynamicFilter) Type() FilterType {
	return f.filterType
}

func (f *dynamicFilter) validate() error {
	if strings.TrimSpace(string(f.name)) == "" {
		return domainerrors.NewEmptyFieldError("Name", "DynamicFilter")
	}
	if !f.filterType.IsValid() {
		return domainerrors.NewInvalidFieldError("Type", "DynamicFilter", "unsupported type "+f.filterType.String())
	}
	return nil
}

// dynamicFilterID derives the ID of a filter built from the template named
// name for parentID, out of the addresses it resolved: a UUIDv5 in parentID's
// namespace. Segments are NUL-separated so that, e.g., ("ab", "c") and
// ("a", "bc") cannot collide.
func dynamicFilterID(parentID uuid.UUID, name Name, addresses ...string) (uuid.UUID, error) {
	if parentID == uuid.Nil {
		return uuid.Nil, domainerrors.NewEmptyFieldError("ParentID", "DynamicFilter")
	}
	segments := append([]string{name.String()}, addresses...)
	return uuid.NewSHA1(parentID, []byte(strings.Join(segments, "\x00"))), nil
}
