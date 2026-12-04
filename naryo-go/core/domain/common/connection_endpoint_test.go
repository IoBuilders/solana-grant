//go:build test

package common

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

func TestConnectionEndpoint_New(t *testing.T) {
	t.Run("ValidSchemes", func(t *testing.T) {
		for _, rawURL := range []string{
			"ws://localhost:8900",
			"wss://api.mainnet-beta.solana.com",
			"http://localhost:8899",
			"https://api.mainnet-beta.solana.com",
		} {
			endpoint, err := NewConnectionEndpointFromURL(rawURL)
			assert.NoError(t, err)
			assert.Equal(t, rawURL, endpoint.URL())
		}
	})

	t.Run("KeepsQuery", func(t *testing.T) {
		endpoint, err := NewConnectionEndpointFromURL("https://devnet.helius-rpc.com/?api-key=secret")
		assert.NoError(t, err)
		assert.Equal(t, "api-key=secret", endpoint.Query)
		assert.Equal(t, "https://devnet.helius-rpc.com?api-key=secret", endpoint.URL())
	})

	t.Run("Empty", func(t *testing.T) {
		_, err := NewConnectionEndpointFromURL("")
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("UnsupportedScheme", func(t *testing.T) {
		_, err := NewConnectionEndpointFromURL("ftp://localhost:21")
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("MissingHost", func(t *testing.T) {
		_, err := NewConnectionEndpointFromURL("ws://")
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("Unparseable", func(t *testing.T) {
		_, err := NewConnectionEndpointFromURL("ws://bad url with spaces")
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}

func TestConnectionEndpoint_Scheme(t *testing.T) {
	endpoint, err := NewConnectionEndpointFromURL("wss://api.mainnet-beta.solana.com")
	assert.NoError(t, err)
	assert.Equal(t, "wss", endpoint.Scheme())
}

func TestConnectionEndpoint_URLWithPath(t *testing.T) {
	for name, tc := range map[string]struct {
		rawURL   string
		path     string
		expected string
	}{
		"NoPathNoQuery":      {"http://localhost:8080", "/events", "http://localhost:8080/events"},
		"EndpointPath":       {"https://example.com/api", "events", "https://example.com/api/events"},
		"PathBeforeQuery":    {"https://example.com/api?token=secret", "/events", "https://example.com/api/events?token=secret"},
		"EmptyPathKeepsBase": {"https://example.com/?token=secret", "", "https://example.com?token=secret"},
	} {
		t.Run(name, func(t *testing.T) {
			endpoint, err := NewConnectionEndpointFromURL(tc.rawURL)
			assert.NoError(t, err)
			assert.Equal(t, tc.expected, endpoint.URLWithPath(tc.path))
		})
	}
}
