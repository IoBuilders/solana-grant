//go:build test

package broadcaster

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corebroadcaster "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/broadcaster"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

func validAdditionalProperties(url string) map[string]interface{} {
	return map[string]interface{}{
		"endpoint": map[string]interface{}{"url": url},
	}
}

func TestHTTPConfiguration_New(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		id := uuid.New()
		domain, _ := corebroadcaster.NewGenericConfiguration(id, corebroadcaster.TypeHTTP, validAdditionalProperties("https://example.com/webhook"))

		c, err := NewHTTPConfiguration(domain)

		require.NoError(t, err)
		assert.Equal(t, id, c.ID())
		assert.Equal(t, TypeHTTP, c.Type())
		assert.Equal(t, "https://example.com/webhook", c.Endpoint.URL())
	})

	t.Run("EmptyEndpoint", func(t *testing.T) {
		domain, _ := corebroadcaster.NewGenericConfiguration(uuid.New(), corebroadcaster.TypeHTTP, nil)

		_, err := NewHTTPConfiguration(domain)

		assert.Error(t, err)
	})

	t.Run("NonHTTPScheme", func(t *testing.T) {
		domain, _ := corebroadcaster.NewGenericConfiguration(uuid.New(), corebroadcaster.TypeHTTP, validAdditionalProperties("wss://example.com/webhook"))

		_, err := NewHTTPConfiguration(domain)

		assert.ErrorIs(t, err, domainerrors.ErrValidation)
		assert.ErrorContains(t, err, `invalid scheme "wss"`)
	})

	// retry is no longer an HTTP broadcaster property: a configuration that
	// still sets it is accepted and the key is ignored.
	t.Run("LegacyRetryIgnored", func(t *testing.T) {
		props := validAdditionalProperties("https://example.com/webhook")
		props["retry"] = map[string]interface{}{"maxRetries": 5}
		domain, _ := corebroadcaster.NewGenericConfiguration(uuid.New(), corebroadcaster.TypeHTTP, props)

		c, err := NewHTTPConfiguration(domain)

		require.NoError(t, err)
		assert.NotContains(t, c.AdditionalProperties(), "retry")
	})
}

func TestHTTPConfiguration_AdditionalProperties_RoundTrips(t *testing.T) {
	domain, _ := corebroadcaster.NewGenericConfiguration(uuid.New(), corebroadcaster.TypeHTTP, validAdditionalProperties("https://example.com/webhook"))
	c, err := NewHTTPConfiguration(domain)
	require.NoError(t, err)

	props := c.AdditionalProperties()

	endpoint, ok := props["endpoint"].(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, "https://example.com/webhook", endpoint["url"])
	assert.NotContains(t, props, "retry")
}
