package store

import (
	"context"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
)

// FilterStore persists filter definitions, such as the filters built out of
// an EventFilter's DynamicFilters.
//
// Saving a filter whose ID is already stored is a no-op, so building the same
// filter again (e.g. when a block is reprocessed) does not duplicate it.
type FilterStore interface {
	Store[filter.Filter]

	// SaveAll saves every filter in data atomically: either all of them are
	// stored (already-stored ones being no-ops, as for Save) or, on error,
	// none of them is.
	SaveAll(ctx context.Context, data []filter.Filter) error
}
