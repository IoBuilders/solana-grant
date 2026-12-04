package configurationmanager

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/httpclient"
)

type HttpClientConfigurationManager interface {
	ConfigurationManager[*httpclient.HttpClient]
}
