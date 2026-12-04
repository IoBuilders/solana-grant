//go:build test

package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/retry"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

func builtInTriggerRetry() *retry.TriggerPolicy {
	return &retry.TriggerPolicy{
		RetryConfiguration: common.RetryConfiguration{
			MaxRetries:   common.DefaultMaxRetries,
			InitialDelay: time.Second,
			MaxDelay:     30 * time.Second,
			Multiplier:   2.0,
		},
		ExecutionTimeout: time.Minute,
	}
}

// triggerPolicy is a policy with the built-in execution timeout.
func triggerPolicy(maxRetries int, initialDelay, maxDelay time.Duration, multiplier float64) *retry.TriggerPolicy {
	return &retry.TriggerPolicy{
		RetryConfiguration: common.RetryConfiguration{MaxRetries: maxRetries, InitialDelay: initialDelay, MaxDelay: maxDelay, Multiplier: multiplier},
		ExecutionTimeout:   time.Minute,
	}
}

func TestTriggerRetryProperties_Map_NilOrEmpty_UsesBuiltInPolicy(t *testing.T) {
	for name, p := range map[string]*TriggerRetryProperties{"Nil": nil, "Empty": {}} {
		t.Run(name, func(t *testing.T) {
			r, err := p.Map()

			require.NoError(t, err)
			assert.Equal(t, builtInTriggerRetry(), r.For(retry.TriggerNameSlotProcessor))
			assert.Empty(t, r.Overrides)
		})
	}
}

// Each level overrides only the fields it sets: built-in, then default,
// then the trigger's own entry.
func TestTriggerRetryProperties_Map_MergesFieldByField(t *testing.T) {
	p := &TriggerRetryProperties{
		Default:       &PartialRetryProperties{MaxRetries: pointerTo(5), InitialDelay: pointerTo(2 * time.Second)},
		SlotProcessor: &PartialRetryProperties{MaxDelay: pointerTo(time.Minute)},
		EventStore:    &PartialRetryProperties{MaxRetries: pointerTo(1)},
	}

	r, err := p.Map()

	require.NoError(t, err)
	assert.Equal(t, triggerPolicy(5, 2*time.Second, 30*time.Second, 2.0), r.For(retry.TriggerNameLatestBlockStore))
	assert.Equal(t, triggerPolicy(5, 2*time.Second, time.Minute, 2.0), r.For(retry.TriggerNameSlotProcessor))
	assert.Equal(t, triggerPolicy(1, 2*time.Second, 30*time.Second, 2.0), r.For(retry.TriggerNameEventStore))
	assert.Len(t, r.Overrides, 2)
}

// The execution timeout merges like the retry fields: built-in, then default,
// then the trigger's own entry.
func TestTriggerRetryProperties_Map_MergesExecutionTimeout(t *testing.T) {
	p := &TriggerRetryProperties{
		Default:          &PartialRetryProperties{ExecutionTimeout: pointerTo(10 * time.Second)},
		EventStore:       &PartialRetryProperties{ExecutionTimeout: pointerTo(5 * time.Second)},
		LatestBlockStore: &PartialRetryProperties{MaxRetries: pointerTo(1)},
	}

	r, err := p.Map()

	require.NoError(t, err)
	assert.Equal(t, 10*time.Second, r.Default.ExecutionTimeout)
	assert.Equal(t, 5*time.Second, r.For(retry.TriggerNameEventStore).ExecutionTimeout)
	// An override that does not set it inherits the default's.
	assert.Equal(t, 10*time.Second, r.For(retry.TriggerNameLatestBlockStore).ExecutionTimeout)
	assert.Equal(t, 1, r.For(retry.TriggerNameLatestBlockStore).MaxRetries)
}

func TestTriggerRetryProperties_Map_EveryTriggerHasItsOwnKey(t *testing.T) {
	p := &TriggerRetryProperties{
		SlotProcessor:          &PartialRetryProperties{MaxRetries: pointerTo(1)},
		TransactionProcessor:   &PartialRetryProperties{MaxRetries: pointerTo(2)},
		ContractEventProcessor: &PartialRetryProperties{MaxRetries: pointerTo(3)},
		EventStore:             &PartialRetryProperties{MaxRetries: pointerTo(4)},
		LatestBlockStore:       &PartialRetryProperties{MaxRetries: pointerTo(5)},
		EventBroadcaster:       &PartialRetryProperties{MaxRetries: pointerTo(6)},
		DynamicFilter:          &PartialRetryProperties{MaxRetries: pointerTo(7)},
	}

	r, err := p.Map()

	require.NoError(t, err)
	for name, expected := range map[retry.TriggerName]int{
		retry.TriggerNameSlotProcessor:          1,
		retry.TriggerNameTransactionProcessor:   2,
		retry.TriggerNameContractEventProcessor: 3,
		retry.TriggerNameEventStore:             4,
		retry.TriggerNameLatestBlockStore:       5,
		retry.TriggerNameEventBroadcaster:       6,
		retry.TriggerNameDynamicFilter:          7,
	} {
		assert.Equal(t, expected, r.For(name).MaxRetries, name)
	}
}

func TestTriggerRetryProperties_Map_InvalidMergedConfig_Rejected(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		p := &TriggerRetryProperties{Default: &PartialRetryProperties{MaxDelay: pointerTo(100 * time.Millisecond)}}
		_, err := p.Map()
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
	t.Run("Override", func(t *testing.T) {
		p := &TriggerRetryProperties{EventStore: &PartialRetryProperties{Multiplier: pointerTo(0.5)}}
		_, err := p.Map()
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}

func TestEnvTriggerRetrySourceProvider_Load(t *testing.T) {
	t.Run("MissingSection_BuiltInPolicy", func(t *testing.T) {
		d, err := NewEnvTriggerRetrySourceProvider(&EnvironmentProperties{}).Load(t.Context())
		require.NoError(t, err)
		r, err := d.Map()
		require.NoError(t, err)
		assert.Equal(t, builtInTriggerRetry(), r.Default)
	})
	t.Run("Section", func(t *testing.T) {
		props := &TriggerRetryProperties{Default: &PartialRetryProperties{MaxRetries: pointerTo(3)}}
		d, err := NewEnvTriggerRetrySourceProvider(&EnvironmentProperties{Retry: &RetryProperties{Triggers: props}}).Load(t.Context())
		require.NoError(t, err)
		assert.Same(t, props, d)
	})
}
