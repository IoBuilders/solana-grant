package solanadecoder

import (
	solanago "github.com/gagliardetto/solana-go"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/decoder"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

// eventAuthoritySeed is the seed Anchor's emit_cpi! uses to derive the
// program's event authority account.
const eventAuthoritySeed = "__event_authority"

// verifyEventAuthority checks that an EMIT_CPI event message was really
// emitted by its program: it must be an inner instruction whose first account
// is the program's __event_authority PDA, which only the program can sign for.
func verifyEventAuthority(raw decoder.RawPayload) error {
	if !raw.Inner {
		return domainerrors.NewUntrustedEventError(raw.ProgramID, "not an inner instruction")
	}
	programID, err := solanago.PublicKeyFromBase58(raw.ProgramID)
	if err != nil {
		return domainerrors.NewInvalidFieldError("ProgramID", "RawPayload", err.Error())
	}
	authority, _, err := solanago.FindProgramAddress([][]byte{[]byte(eventAuthoritySeed)}, programID)
	if err != nil {
		return domainerrors.NewInvalidFieldError("ProgramID", "RawPayload", err.Error())
	}
	if len(raw.Accounts) == 0 || raw.Accounts[0] != authority.String() {
		return domainerrors.NewUntrustedEventError(raw.ProgramID, "first account is not the event authority")
	}
	return nil
}
