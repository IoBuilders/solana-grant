//go:build test

package configurationmanager

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/descriptor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/retry"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/sourceprovider"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
)

type stubTriggerRetrySourceProvider struct {
	item descriptor.TriggerRetry
	err  error
}

func (s *stubTriggerRetrySourceProvider) Load(_ context.Context) (descriptor.TriggerRetry, error) {
	return s.item, s.err
}

func (s *stubTriggerRetrySourceProvider) Priority() int { return 1 }

type stubTriggerRetryDescriptor struct {
	result *retry.TriggerPolicies
	err    error
}

func (s *stubTriggerRetryDescriptor) Map() (*retry.TriggerPolicies, error) {
	return s.result, s.err
}

func TestDefaultTriggerRetryConfigurationManager_Load_Success(t *testing.T) {
	expected := &retry.TriggerPolicies{Default: &retry.TriggerPolicy{RetryConfiguration: *common.DefaultRetryConfiguration()}}
	cm := NewDefaultTriggerRetryConfigurationManager([]sourceprovider.TriggerRetrySourceProvider{
		&stubTriggerRetrySourceProvider{item: &stubTriggerRetryDescriptor{result: expected}},
	})

	result, err := cm.Load(context.Background())

	require.NoError(t, err)
	assert.Same(t, expected, result)
}

func TestDefaultTriggerRetryConfigurationManager_Load_ProviderError(t *testing.T) {
	providerErr := errors.New("provider failed")
	cm := NewDefaultTriggerRetryConfigurationManager([]sourceprovider.TriggerRetrySourceProvider{
		&stubTriggerRetrySourceProvider{err: providerErr},
	})

	_, err := cm.Load(context.Background())

	assert.ErrorIs(t, err, providerErr)
}

func TestDefaultTriggerRetryConfigurationManager_Load_MapError(t *testing.T) {
	mapErr := errors.New("map failed")
	cm := NewDefaultTriggerRetryConfigurationManager([]sourceprovider.TriggerRetrySourceProvider{
		&stubTriggerRetrySourceProvider{item: &stubTriggerRetryDescriptor{err: mapErr}},
	})

	_, err := cm.Load(context.Background())

	assert.ErrorIs(t, err, mapErr)
}
