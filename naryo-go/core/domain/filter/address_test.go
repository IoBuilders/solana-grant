//go:build test

package filter

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event/parameter"
)

const (
	mintAddress    = "So11111111111111111111111111111111111111112"
	programAddress = "TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA"
)

func intPtr(i int) *int {
	return &i
}

// addressParameters returns a PUBLIC_KEY at position 0, a STRING at
// position 1, a BOOL at position 2 and a blank STRING at position 3.
func addressParameters(t *testing.T) []parameter.ContractEventParameter {
	t.Helper()
	publicKey, err := parameter.NewSolanaPublicKeyParameter(0, mintAddress)
	require.NoError(t, err)
	str, err := parameter.NewSolanaStringParameter(1, programAddress)
	require.NoError(t, err)
	boolean, err := parameter.NewSolanaBoolParameter(2, true)
	require.NoError(t, err)
	blank, err := parameter.NewSolanaStringParameter(3, "  ")
	require.NoError(t, err)
	return []parameter.ContractEventParameter{publicKey, str, boolean, blank}
}

func TestResolveAddress(t *testing.T) {
	params := addressParameters(t)

	t.Run("PublicKey", func(t *testing.T) {
		address, err := ResolveAddress(params, 0)
		require.NoError(t, err)
		assert.Equal(t, mintAddress, address)
	})

	t.Run("String", func(t *testing.T) {
		address, err := ResolveAddress(params, 1)
		require.NoError(t, err)
		assert.Equal(t, programAddress, address)
	})

	t.Run("NotAnAddressType", func(t *testing.T) {
		_, err := ResolveAddress(params, 2)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("BlankValue", func(t *testing.T) {
		_, err := ResolveAddress(params, 3)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("MissingPosition", func(t *testing.T) {
		_, err := ResolveAddress(params, 9)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("NegativePosition", func(t *testing.T) {
		_, err := ResolveAddress(params, -1)
		assert.ErrorIs(t, err, domainerrors.ErrValidation)
	})
}
