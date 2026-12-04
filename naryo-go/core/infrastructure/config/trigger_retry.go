package config

import (
	"time"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/descriptor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/retry"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
)

// Built-in trigger retry policy, the lowest configuration level (AS2-4941).
const (
	defaultTriggerRetryInitialDelay = time.Second
	defaultTriggerRetryMaxDelay     = 30 * time.Second
	defaultTriggerRetryMultiplier   = 2.0
	defaultTriggerExecutionTimeout  = 60 * time.Second
)

// RetryProperties is the naryo.retry section.
type RetryProperties struct {
	Triggers *TriggerRetryProperties `mapstructure:"triggers"`
}

// PartialRetryProperties is one level of a retry policy: every field is
// optional, and only the fields set override the level below.
type PartialRetryProperties struct {
	MaxRetries       *int           `mapstructure:"maxRetries"`
	InitialDelay     *time.Duration `mapstructure:"initialDelay"`
	MaxDelay         *time.Duration `mapstructure:"maxDelay"`
	Multiplier       *float64       `mapstructure:"multiplier"`
	ExecutionTimeout *time.Duration `mapstructure:"executionTimeout"`
}

// TriggerRetryProperties is the naryo.retry.triggers section: Default
// overrides the built-in policy for every trigger, and each named field
// overrides Default for that trigger only. Each trigger has its own field,
// rather than a map, because viper lowercases map keys.
type TriggerRetryProperties struct {
	Default                *PartialRetryProperties `mapstructure:"default"`
	SlotProcessor          *PartialRetryProperties `mapstructure:"slotProcessor"`
	TransactionProcessor   *PartialRetryProperties `mapstructure:"transactionProcessor"`
	ContractEventProcessor *PartialRetryProperties `mapstructure:"contractEventProcessor"`
	EventStore             *PartialRetryProperties `mapstructure:"eventStore"`
	LatestBlockStore       *PartialRetryProperties `mapstructure:"latestBlockStore"`
	EventBroadcaster       *PartialRetryProperties `mapstructure:"eventBroadcaster"`
	DynamicFilter          *PartialRetryProperties `mapstructure:"dynamicFilter"`
}

// Map merges the levels field by field (built-in policy, then Default, then
// the trigger's own entry) and validates each result. A nil receiver maps to
// the built-in policy for every trigger.
func (p *TriggerRetryProperties) Map() (*retry.TriggerPolicies, error) {
	builtIn := PartialRetryProperties{
		MaxRetries:       pointerTo(common.DefaultMaxRetries),
		InitialDelay:     pointerTo(defaultTriggerRetryInitialDelay),
		MaxDelay:         pointerTo(defaultTriggerRetryMaxDelay),
		Multiplier:       pointerTo(defaultTriggerRetryMultiplier),
		ExecutionTimeout: pointerTo(defaultTriggerExecutionTimeout),
	}
	if p == nil {
		p = &TriggerRetryProperties{}
	}
	base := builtIn.merge(p.Default)
	def, err := base.toTriggerConfiguration()
	if err != nil {
		return nil, err
	}
	overrides := map[retry.TriggerName]*retry.TriggerPolicy{}
	for name, override := range p.overrides() {
		if override == nil {
			continue
		}
		merged := base.merge(override)
		rc, err := merged.toTriggerConfiguration()
		if err != nil {
			return nil, err
		}
		overrides[name] = rc
	}
	return retry.NewTriggerPolicies(def, overrides)
}

func (p *TriggerRetryProperties) overrides() map[retry.TriggerName]*PartialRetryProperties {
	return map[retry.TriggerName]*PartialRetryProperties{
		retry.TriggerNameSlotProcessor:          p.SlotProcessor,
		retry.TriggerNameTransactionProcessor:   p.TransactionProcessor,
		retry.TriggerNameContractEventProcessor: p.ContractEventProcessor,
		retry.TriggerNameEventStore:             p.EventStore,
		retry.TriggerNameLatestBlockStore:       p.LatestBlockStore,
		retry.TriggerNameEventBroadcaster:       p.EventBroadcaster,
		retry.TriggerNameDynamicFilter:          p.DynamicFilter,
	}
}

// merge returns a copy of p with every field set in o taking o's value.
func (p PartialRetryProperties) merge(o *PartialRetryProperties) PartialRetryProperties {
	if o == nil {
		return p
	}
	if o.MaxRetries != nil {
		p.MaxRetries = o.MaxRetries
	}
	if o.InitialDelay != nil {
		p.InitialDelay = o.InitialDelay
	}
	if o.MaxDelay != nil {
		p.MaxDelay = o.MaxDelay
	}
	if o.Multiplier != nil {
		p.Multiplier = o.Multiplier
	}
	if o.ExecutionTimeout != nil {
		p.ExecutionTimeout = o.ExecutionTimeout
	}
	return p
}

// toTriggerConfiguration expects every field set, as merging over the
// built-in policy guarantees.
func (p PartialRetryProperties) toTriggerConfiguration() (*retry.TriggerPolicy, error) {
	rc, err := common.NewRetryConfiguration(*p.MaxRetries, *p.InitialDelay, *p.MaxDelay, *p.Multiplier)
	if err != nil {
		return nil, err
	}
	if err := validateRetrierLimits(rc); err != nil {
		return nil, err
	}
	return &retry.TriggerPolicy{
		RetryConfiguration: *rc,
		ExecutionTimeout:   *p.ExecutionTimeout,
	}, nil
}

func pointerTo[T any](v T) *T {
	return &v
}

var _ descriptor.TriggerRetry = (*TriggerRetryProperties)(nil)
