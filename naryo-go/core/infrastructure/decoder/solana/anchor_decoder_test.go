//go:build test

package solanadecoder

import (
	"crypto/sha256"
	"testing"

	solanago "github.com/gagliardetto/solana-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/decoder"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/filter/solana"
)

// discriminator computes the same sighash AnchorDecoder does, so tests
// exercise its routing/wiring rather than hand-derived hex.
func discriminator(t *testing.T, namespace, name string) []byte {
	t.Helper()
	sum := sha256.Sum256([]byte(namespace + ":" + name))
	return sum[:8]
}

func mustAnchorSpec(t *testing.T, source solana.AnchorSource, eventName string, params []filter.ParameterDefinition) solana.AnchorSpecification {
	t.Helper()
	accountAddress := "SomeAccount"
	spec, err := solana.NewAnchorSpecification(source, &accountAddress, nil, eventName, params)
	require.NoError(t, err)
	return spec
}

const testProgramID = "TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA"

// eventAuthorityOf derives the __event_authority PDA. NOTE: it uses solana-go,
// the same routine the production code relies on, so it is not an independent
// reference vector.
func eventAuthorityOf(t *testing.T, programID string) string {
	t.Helper()
	addr, _, err := solanago.FindProgramAddress([][]byte{[]byte("__event_authority")}, solanago.MustPublicKeyFromBase58(programID))
	require.NoError(t, err)
	return addr.String()
}

func emitCPIData(t *testing.T, name string) []byte {
	t.Helper()
	data := append([]byte{}, anchorEventCPISentinel[:]...)
	return append(data, discriminator(t, "event", name)...)
}

// emitCPIRaw builds a payload for testProgramID; with nil accounts the first
// account is the program's real event authority.
func emitCPIRaw(t *testing.T, data []byte, inner bool, accounts []string) decoder.RawPayload {
	t.Helper()
	if accounts == nil {
		accounts = []string{eventAuthorityOf(t, testProgramID)}
	}
	return decoder.RawPayload{ProgramID: testProgramID, Data: data, Accounts: accounts, Inner: inner}
}

func TestAnchorDecoder_Decode(t *testing.T) {
	d := NewAnchorDecoder()

	t.Run("EmitCPI_SentinelAndDiscriminatorMatch", func(t *testing.T) {
		spec := mustAnchorSpec(t, solana.AnchorSourceEmitCPI, "Ping", nil)
		data := append([]byte{}, anchorEventCPISentinel[:]...)
		data = append(data, discriminator(t, "event", "Ping")...)
		raw := emitCPIRaw(t, data, true, nil)

		params, err := d.Decode(spec, raw)
		require.NoError(t, err)
		assert.NotNil(t, params)
		assert.Empty(t, params)
	})

	t.Run("EmitCPI_RejectsTopLevelInstruction", func(t *testing.T) {
		spec := mustAnchorSpec(t, solana.AnchorSourceEmitCPI, "Ping", nil)
		raw := emitCPIRaw(t, emitCPIData(t, "Ping"), false, nil)

		params, err := d.Decode(spec, raw)
		require.ErrorIs(t, err, domainerrors.ErrUntrusted)
		assert.Nil(t, params)
	})

	t.Run("EmitCPI_RejectsWrongFirstAccount", func(t *testing.T) {
		spec := mustAnchorSpec(t, solana.AnchorSourceEmitCPI, "Ping", nil)
		raw := emitCPIRaw(t, emitCPIData(t, "Ping"), true, []string{testProgramID})

		params, err := d.Decode(spec, raw)
		require.ErrorIs(t, err, domainerrors.ErrUntrusted)
		assert.Nil(t, params)
	})

	t.Run("EmitCPI_RejectsAnotherProgramsAuthority", func(t *testing.T) {
		spec := mustAnchorSpec(t, solana.AnchorSourceEmitCPI, "Ping", nil)
		raw := emitCPIRaw(t, emitCPIData(t, "Ping"), true, []string{eventAuthorityOf(t, "11111111111111111111111111111111")})

		_, err := d.Decode(spec, raw)
		require.ErrorIs(t, err, domainerrors.ErrUntrusted)
	})

	t.Run("EmitCPI_RejectsNoAccounts", func(t *testing.T) {
		spec := mustAnchorSpec(t, solana.AnchorSourceEmitCPI, "Ping", nil)
		raw := emitCPIRaw(t, emitCPIData(t, "Ping"), true, nil)
		raw.Accounts = nil

		_, err := d.Decode(spec, raw)
		require.ErrorIs(t, err, domainerrors.ErrUntrusted)
	})

	t.Run("EmitCPI_InvalidProgramID", func(t *testing.T) {
		spec := mustAnchorSpec(t, solana.AnchorSourceEmitCPI, "Ping", nil)
		raw := decoder.RawPayload{ProgramID: "not-a-key", Data: emitCPIData(t, "Ping"), Inner: true}

		_, err := d.Decode(spec, raw)
		require.ErrorIs(t, err, domainerrors.ErrValidation)
	})

	t.Run("EmitCPI_SentinelPresentButDiscriminatorWrong", func(t *testing.T) {
		spec := mustAnchorSpec(t, solana.AnchorSourceEmitCPI, "Ping", nil)
		data := append([]byte{}, anchorEventCPISentinel[:]...)
		data = append(data, discriminator(t, "event", "Pong")...)
		raw := decoder.RawPayload{Data: data}

		params, err := d.Decode(spec, raw)
		assert.NoError(t, err)
		assert.Nil(t, params)
	})

	t.Run("EmitCPI_SentinelWrong", func(t *testing.T) {
		spec := mustAnchorSpec(t, solana.AnchorSourceEmitCPI, "Ping", nil)
		data := make([]byte, 8) // all zero, not the real sentinel
		data = append(data, discriminator(t, "event", "Ping")...)
		raw := decoder.RawPayload{Data: data}

		params, err := d.Decode(spec, raw)
		assert.NoError(t, err)
		assert.Nil(t, params)
	})

	t.Run("Instruction_GlobalNamespaceMatch", func(t *testing.T) {
		spec := mustAnchorSpec(t, solana.AnchorSourceInstruction, "initialize", nil)
		raw := decoder.RawPayload{Data: discriminator(t, "global", "initialize")}

		params, err := d.Decode(spec, raw)
		require.NoError(t, err)
		assert.NotNil(t, params)
		assert.Empty(t, params)
	})

	t.Run("EmitCPI_PayloadShorterThanSentinel", func(t *testing.T) {
		spec := mustAnchorSpec(t, solana.AnchorSourceEmitCPI, "Ping", nil)
		raw := decoder.RawPayload{Data: []byte{0x01, 0x02}}

		params, err := d.Decode(spec, raw)
		assert.NoError(t, err)
		assert.Nil(t, params)
	})

	t.Run("NonAnchorSpecification", func(t *testing.T) {
		str := "SomeMint"
		spec, err := solana.NewSplNativeSpecification(solana.SplInstructionTransfer, &str)
		require.NoError(t, err)
		raw := decoder.RawPayload{Data: discriminator(t, "event", "Ping")}

		params, err := d.Decode(spec, raw)
		assert.NoError(t, err)
		assert.Nil(t, params)
	})

	t.Run("DiscriminatorMatchesButBufferUnderflows", func(t *testing.T) {
		uintDef, err := solana.NewUintParameterDefinition(0, 64)
		require.NoError(t, err)
		spec := mustAnchorSpec(t, solana.AnchorSourceEmitCPI, "Transfer", []filter.ParameterDefinition{uintDef})
		data := append([]byte{}, anchorEventCPISentinel[:]...)
		data = append(data, discriminator(t, "event", "Transfer")...)
		data = append(data, 0x01, 0x02) // only 2 of the required 8 bytes
		raw := emitCPIRaw(t, data, true, nil)

		params, err := d.Decode(spec, raw)
		assert.Nil(t, params)
		assert.ErrorIs(t, err, domainerrors.ErrDecoding)
	})
}
