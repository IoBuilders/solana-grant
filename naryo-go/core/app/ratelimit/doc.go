// Package ratelimit is a client-side, outbound rate limiter for a single
// connection: a set of named token buckets, each matching RPC method names
// (or every method), backed by golang.org/x/time/rate. It is ported from
// iob-go-core's ratelimit port.
package ratelimit
