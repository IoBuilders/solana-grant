package httpbroadcasterproducer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/broadcaster-http/domain/broadcaster"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/broadcast"
	coremapping "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/mapping"
	corebroadcaster "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/broadcaster"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/broadcaster/target"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/httpclient"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/infrastructure/event_mapper"
)

// HttpProducer delivers events to a Broadcaster's target destinations via
// HTTP requests, using the endpoint and headers described by the
// broadcaster.HttpConfiguration passed to Produce. One HTTP request is
// sent per destination, one destination after another. Failed requests are not retried here:
// retries are left to the caller (the subscriber and RetryablePermanentTrigger).
// When every failed destination failed in a way retrying can't fix (a 4xx
// response, a request that can't be built), the error wraps
// broadcast.NonRetryableProducerError, so RetryablePermanentTrigger doesn't
// retry it.
type HttpProducer struct {
	client *http.Client
	mapper coremapping.Mapper[eventmapper.BlockchainEventSource, []byte]
}

// NewHttpProducer creates a Producer that delivers events over HTTP.
// If client is nil, a default client with a defaultHTTPTimeoutSeconds
// timeout is used.
func NewHttpProducer(cfg *httpclient.HttpClient, mapper coremapping.Mapper[eventmapper.BlockchainEventSource, []byte]) *HttpProducer {
	transport := &http.Transport{
		MaxIdleConns:    cfg.MaxIdleConnections,
		IdleConnTimeout: cfg.KeepAliveDuration,
		DialContext: (&net.Dialer{
			Timeout:   cfg.ConnectTimeout,
			KeepAlive: cfg.KeepAliveDuration,
		}).DialContext,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   cfg.ReadTimeout,
	}

	return &HttpProducer{client, mapper}
}

// Close closes the client's idle keep-alive connections. It does not interrupt requests still in
// flight (their connections close once they finish and go idle, after IdleConnTimeout), so call it
// only after nothing can call Produce any more. ctx is not observed. Close never fails and is safe
// to call more than once.
func (p *HttpProducer) Close(_ context.Context) error {
	p.client.CloseIdleConnections()
	return nil
}

// Produce sends the event to every destination in turn, on the caller's
// goroutine, so a panic reaches the caller's recovery instead of crashing the
// process. Errors from individual destinations are collected and returned
// together, so a failure on one destination doesn't stop the rest from being
// attempted. The joined error wraps
// broadcast.NonRetryableProducerError only when no failed destination could
// succeed on a retry: a single retryable failure (a 5xx response, a network
// error) leaves the whole event retryable, since a retry sends it to every
// destination again.
func (p *HttpProducer) Produce(ctx context.Context, b corebroadcaster.Broadcaster, configuration corebroadcaster.Configuration, e event.Event) error {
	httpConfig, ok := configuration.(*broadcaster.HTTPConfiguration)
	if !ok {
		return fmt.Errorf("unexpected configuration type %T for HTTP producer", configuration)
	}

	payload, err := p.mapper.Map(eventmapper.BlockchainEventSource{Event: e, Broadcaster: b})
	if err != nil {
		return fmt.Errorf("mapping event: %w", err)
	}

	var errs []error
	allPermanent := true
	for _, destination := range b.Target.Destinations() {
		nonRetryable, err := p.handleSingleDestination(ctx, payload, httpConfig, destination)
		if err == nil {
			continue
		}
		errs = append(errs, fmt.Errorf("destination %v: %w", destination, err))
		if !nonRetryable {
			allPermanent = false
		}
	}

	joined := errors.Join(errs...)
	if joined != nil && allPermanent {
		return fmt.Errorf("%w: %w", broadcast.NonRetryableProducerError, joined)
	}
	return joined
}

// handleSingleDestination sends the given payload to a single destination in
// a single attempt. It reports whether a failure is non-retryable: a 4xx
// response or a request that can't be built is, while a network error or a
// 5xx response may succeed on a retry.
func (p *HttpProducer) handleSingleDestination(ctx context.Context, payload []byte, httpConfig *broadcaster.HTTPConfiguration, destination target.Destination) (nonRetryable bool, err error) {
	url := httpConfig.Endpoint.URLWithPath(destination.String())

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return true, fmt.Errorf("building request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	for k, v := range httpConfig.Endpoint.Headers {
		req.Header.Set(k, v)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return false, fmt.Errorf("sending request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return false, nil
	}

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return resp.StatusCode < 500, fmt.Errorf("unexpected status %d: %s", resp.StatusCode, string(body))
}

func (p *HttpProducer) Supports(t corebroadcaster.Type) bool {
	return t == broadcaster.TypeHTTP
}

var _ broadcast.Producer = (*HttpProducer)(nil)
