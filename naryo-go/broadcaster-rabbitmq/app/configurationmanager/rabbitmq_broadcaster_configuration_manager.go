package configurationmanager

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/broadcaster-rabbitmq/domain/broadcaster"
	coreconfigurationmanager "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/configurationmanager"
)

type RabbitMQBroadcasterConfigurationManager interface {
	coreconfigurationmanager.ConfigurationManager[*broadcaster.RabbitMQBroadcaster]
}
