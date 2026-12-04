package eventstorepersistence

import (
	"fmt"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
)

func FromSolanaLatestBlockDomain(domain event.Event) (SolanaLatestBlock, error) {
	var slot uint64
	switch e := domain.(type) {
	case event.SolanaBlockEvent:
		slot = e.Slot()
	default:
		return SolanaLatestBlock{}, fmt.Errorf("unsupported latest block store event type: %T", domain)
	}
	return SolanaLatestBlock{
		NodeID: domain.NodeID(),
		Slot:   slot,
	}, nil
}
