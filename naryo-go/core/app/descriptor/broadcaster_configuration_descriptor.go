package descriptor

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/broadcaster"
)

type BroadcasterConfiguration interface {
	Descriptor[broadcaster.Configuration]
}
