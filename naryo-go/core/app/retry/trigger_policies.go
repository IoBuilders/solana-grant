package retry

import (
	"time"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

// TriggerName identifies a kind of permanent trigger, so each one can get its
// own retry policy.
type TriggerName string

const (
	TriggerNameSlotProcessor          TriggerName = "SLOT_PROCESSOR"
	TriggerNameTransactionProcessor   TriggerName = "TRANSACTION_PROCESSOR"
	TriggerNameContractEventProcessor TriggerName = "CONTRACT_EVENT_PROCESSOR"
	TriggerNameEventStore             TriggerName = "EVENT_STORE"
	TriggerNameLatestBlockStore       TriggerName = "LATEST_BLOCK_STORE"
	TriggerNameEventBroadcaster       TriggerName = "EVENT_BROADCASTER"
	TriggerNameDynamicFilter          TriggerName = "DYNAMIC_FILTER"
)

func (n TriggerName) IsValid() bool {
	switch n {
	case TriggerNameSlotProcessor,
		TriggerNameTransactionProcessor,
		TriggerNameContractEventProcessor,
		TriggerNameEventStore,
		TriggerNameLatestBlockStore,
		TriggerNameEventBroadcaster,
		TriggerNameDynamicFilter:
		return true
	}
	return false
}

func (n TriggerName) String() string {
	return string(n)
}

type TriggerPolicy struct {
	common.RetryConfiguration
	ExecutionTimeout time.Duration
}

// TriggerPolicies holds the trigger policy of every permanent trigger: Default
// applies to every trigger without an entry in Overrides. Both are fully
// resolved TriggerPolicy; merging partial configuration levels is the
// configuration layer's job.
type TriggerPolicies struct {
	Default   *TriggerPolicy
	Overrides map[TriggerName]*TriggerPolicy
}

// NewTriggerPolicies builds a TriggerPolicies. overrides may be nil.
func NewTriggerPolicies(def *TriggerPolicy, overrides map[TriggerName]*TriggerPolicy) (*TriggerPolicies, error) {
	r := &TriggerPolicies{Default: def, Overrides: overrides}
	if err := r.validate(); err != nil {
		return nil, err
	}
	return r, nil
}

// For returns the trigger policy of the trigger called name: its override if
// there is one, otherwise Default.
func (r *TriggerPolicies) For(name TriggerName) *TriggerPolicy {
	if override, ok := r.Overrides[name]; ok {
		return override
	}
	return r.Default
}

func (r *TriggerPolicies) validate() error {
	if r.Default == nil {
		return domainerrors.NewEmptyFieldError("Default", "TriggerPolicies")
	}
	if err := r.Default.Validate(); err != nil {
		return err
	}
	for name, override := range r.Overrides {
		if !name.IsValid() {
			return domainerrors.NewInvalidFieldError("Overrides", "TriggerPolicies", "unsupported trigger name "+name.String())
		}
		if override == nil {
			return domainerrors.NewEmptyFieldError("Overrides."+name.String(), "TriggerPolicies")
		}
		if err := override.Validate(); err != nil {
			return err
		}
	}
	return nil
}
