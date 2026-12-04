package descriptor

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/descriptor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/domain/database"
)

type Database interface {
	descriptor.Descriptor[*database.Database]
}
