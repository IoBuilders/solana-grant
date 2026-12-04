// Package eventcodec implements dispatch.EventCodec with JSON, through JSON types
// of its own, so the domain events don't carry JSON tags or custom
// (un)marshalling and can keep their fields unexported.
//
// The payload is the event dispatcher's outbox format, read back only by the
// relay: it is not the broadcast payload (see core/infrastructure/event_mapper)
// and must round-trip every event losslessly.
package eventcodec
