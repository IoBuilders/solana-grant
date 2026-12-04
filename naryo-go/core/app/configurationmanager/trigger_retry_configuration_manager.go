package configurationmanager

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/retry"
)

// TriggerRetryConfigurationManager loads the retry policy of the permanent
// triggers.
type TriggerRetryConfigurationManager interface {
	ConfigurationManager[*retry.TriggerPolicies]
}
