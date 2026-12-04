//go:build test

package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

func TestValidateRetrierLimits(t *testing.T) {
	valid := func() *common.RetryConfiguration {
		return &common.RetryConfiguration{MaxRetries: common.DefaultMaxRetries, InitialDelay: time.Second, MaxDelay: time.Second, Multiplier: 1}
	}
	cases := map[string]func(rc *common.RetryConfiguration){
		"MaxRetriesZero":      func(rc *common.RetryConfiguration) { rc.MaxRetries = 0 },
		"InitialDelayBelow1s": func(rc *common.RetryConfiguration) { rc.InitialDelay = 500 * time.Millisecond },
		"MaxDelayBelow1s":     func(rc *common.RetryConfiguration) { rc.MaxDelay = 999 * time.Millisecond },
	}

	require.NoError(t, validateRetrierLimits(valid()))
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			rc := valid()
			mutate(rc)
			assert.ErrorIs(t, validateRetrierLimits(rc), domainerrors.ErrValidation)
		})
	}
}

// A connection retry policy the retryer would refuse at runtime is rejected
// when the node is mapped, for the node and its backfill RPC alike.
func TestNodeProperties_Map_RetryBelowRetrierLimits_Rejected(t *testing.T) {
	t.Run("NodeInitialDelay", func(t *testing.T) {
		n := validWsPollNode()
		n.Connection.Retry.InitialDelay = 500 * time.Millisecond
		_, err := n.Map()
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
	t.Run("BackfillMaxDelay", func(t *testing.T) {
		n := validHttpGrpcNode()
		n.BackfillRpc = validBackfillRpc()
		n.BackfillRpc.Connection.Retry.InitialDelay = 500 * time.Millisecond
		n.BackfillRpc.Connection.Retry.MaxDelay = 500 * time.Millisecond
		_, err := n.Map()
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, "backfillRpc:")
	})
}

func TestTriggerRetryProperties_Map_BelowRetrierLimits_Rejected(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		p := &TriggerRetryProperties{Default: &PartialRetryProperties{InitialDelay: pointerTo(500 * time.Millisecond)}}
		_, err := p.Map()
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
	t.Run("Override", func(t *testing.T) {
		p := &TriggerRetryProperties{SlotProcessor: &PartialRetryProperties{MaxRetries: pointerTo(0)}}
		_, err := p.Map()
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}
