package configurationmanager

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/configurationmanager"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/persistence-gorm/domain/database"
)

type HttpClientConfigurationManager interface {
	configurationmanager.ConfigurationManager[*database.Database]
}
