package descriptor

import "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"

type ProgramErrorRegistry interface {
	Descriptor[event.ProgramErrorRegistry]
}
