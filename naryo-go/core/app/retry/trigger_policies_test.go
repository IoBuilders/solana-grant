//go:build test

package retry

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

func TestTriggerName_IsValid(t *testing.T) {
	for _, n := range []TriggerName{
		TriggerNameSlotProcessor, TriggerNameTransactionProcessor, TriggerNameContractEventProcessor,
		TriggerNameEventStore, TriggerNameLatestBlockStore, TriggerNameEventBroadcaster, TriggerNameDynamicFilter,
	} {
		assert.True(t, n.IsValid(), n)
	}
	assert.False(t, TriggerName("UNKNOWN").IsValid())
}

func TestNewTriggerPolicies(t *testing.T) {
	def := &TriggerPolicy{RetryConfiguration: *common.DefaultRetryConfiguration(), ExecutionTimeout: time.Minute}
	overrideRetry, err := common.NewRetryConfiguration(3, 2*time.Second, 10*time.Second, 1.5)
	require.NoError(t, err)
	override := &TriggerPolicy{RetryConfiguration: *overrideRetry, ExecutionTimeout: 5 * time.Second}

	t.Run("ForReturnsOverrideOrDefault", func(t *testing.T) {
		r, err := NewTriggerPolicies(def, map[TriggerName]*TriggerPolicy{TriggerNameEventStore: override})
		require.NoError(t, err)
		assert.Same(t, override, r.For(TriggerNameEventStore))
		assert.Same(t, def, r.For(TriggerNameSlotProcessor))
	})

	// The execution timeout travels with the retry settings of the same policy.
	t.Run("ForKeepsExecutionTimeout", func(t *testing.T) {
		r, err := NewTriggerPolicies(def, map[TriggerName]*TriggerPolicy{TriggerNameEventStore: override})
		require.NoError(t, err)
		assert.Equal(t, 5*time.Second, r.For(TriggerNameEventStore).ExecutionTimeout)
		assert.Equal(t, 3, r.For(TriggerNameEventStore).MaxRetries)
		assert.Equal(t, time.Minute, r.For(TriggerNameSlotProcessor).ExecutionTimeout)
	})

	t.Run("NilOverrides", func(t *testing.T) {
		r, err := NewTriggerPolicies(def, nil)
		require.NoError(t, err)
		assert.Same(t, def, r.For(TriggerNameEventStore))
	})

	t.Run("NilDefault", func(t *testing.T) {
		_, err := NewTriggerPolicies(nil, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("InvalidDefault", func(t *testing.T) {
		_, err := NewTriggerPolicies(&TriggerPolicy{RetryConfiguration: common.RetryConfiguration{MaxRetries: 1}}, nil)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("UnknownTriggerName", func(t *testing.T) {
		_, err := NewTriggerPolicies(def, map[TriggerName]*TriggerPolicy{"UNKNOWN": override})
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("NilOverride", func(t *testing.T) {
		_, err := NewTriggerPolicies(def, map[TriggerName]*TriggerPolicy{TriggerNameEventStore: nil})
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("InvalidOverride", func(t *testing.T) {
		_, err := NewTriggerPolicies(def, map[TriggerName]*TriggerPolicy{TriggerNameEventStore: {
			RetryConfiguration: common.RetryConfiguration{MaxRetries: -1, InitialDelay: time.Second, MaxDelay: time.Second, Multiplier: 1},
			ExecutionTimeout:   time.Second,
		}})
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}
