package configurationmanager

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/descriptor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/retry"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/sourceprovider"
)

type DefaultTriggerRetryConfigurationManager struct {
	BaseConfigurationManager[*retry.TriggerPolicies, descriptor.TriggerRetry]
}

func NewDefaultTriggerRetryConfigurationManager(providers []sourceprovider.TriggerRetrySourceProvider) *DefaultTriggerRetryConfigurationManager {
	return &DefaultTriggerRetryConfigurationManager{
		BaseConfigurationManager: NewBaseConfigurationManager(providers),
	}
}

var _ TriggerRetryConfigurationManager = (*DefaultTriggerRetryConfigurationManager)(nil)
