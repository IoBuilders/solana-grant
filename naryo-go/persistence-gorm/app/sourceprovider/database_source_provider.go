package sourceprovider

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/sourceprovider"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/app/descriptor"
)

type DatabaseSourceProvider = sourceprovider.SourceProvider[descriptor.Database]
