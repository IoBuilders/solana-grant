package descriptor

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/retry"
)

type TriggerRetry interface {
	Descriptor[*retry.TriggerPolicies]
}
