package config

import (
	"time"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

// minRetryDelay is the shortest delay retry.CustomRetryer accepts.
const minRetryDelay = time.Second

// validateRetrierLimits rejects a retry policy that common.RetryConfiguration
// accepts but retry.CustomRetryer would refuse at runtime, so the error shows
// at startup instead of stopping a subscriber or failing every trigger call:
// a MaxRetries of 0, since it counts attempts, and delays below minRetryDelay.
func validateRetrierLimits(rc *common.RetryConfiguration) error {
	if rc.MaxRetries < 1 {
		return domainerrors.NewInvalidFieldError("MaxRetries", "RetryConfiguration", "must be >= 1")
	}
	if rc.InitialDelay < minRetryDelay {
		return domainerrors.NewInvalidFieldError("InitialDelay", "RetryConfiguration", "must be >= "+minRetryDelay.String())
	}
	if rc.MaxDelay < minRetryDelay {
		return domainerrors.NewInvalidFieldError("MaxDelay", "RetryConfiguration", "must be >= "+minRetryDelay.String())
	}
	return nil
}
