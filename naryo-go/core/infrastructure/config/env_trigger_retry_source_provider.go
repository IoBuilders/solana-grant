package config

import (
	"context"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/descriptor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/sourceprovider"
)

type EnvTriggerRetrySourceProvider struct {
	environmentProperties *EnvironmentProperties
}

func NewEnvTriggerRetrySourceProvider(environmentProperties *EnvironmentProperties) *EnvTriggerRetrySourceProvider {
	return &EnvTriggerRetrySourceProvider{environmentProperties: environmentProperties}
}

// Load returns the naryo.retry.triggers section. A missing section maps to
// the built-in policy for every trigger.
func (sp *EnvTriggerRetrySourceProvider) Load(_ context.Context) (descriptor.TriggerRetry, error) {
	if sp.environmentProperties.Retry == nil || sp.environmentProperties.Retry.Triggers == nil {
		return &TriggerRetryProperties{}, nil
	}
	return sp.environmentProperties.Retry.Triggers, nil
}

// Priority of the source provider
func (sp *EnvTriggerRetrySourceProvider) Priority() int {
	return 1
}

var _ sourceprovider.TriggerRetrySourceProvider = (*EnvTriggerRetrySourceProvider)(nil)
