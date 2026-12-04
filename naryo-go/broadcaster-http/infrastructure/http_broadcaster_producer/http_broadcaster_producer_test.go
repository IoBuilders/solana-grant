//go:build test

package httpbroadcasterproducer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/broadcaster-http/domain/broadcaster"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/broadcast"
	corebroadcaster "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/broadcaster"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/broadcaster/target"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/httpclient"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/infrastructure/event_mapper"
)

func newTestEvent(t *testing.T) event.SolanaTransactionEvent {
	t.Helper()
	e, err := event.NewSolanaTransactionEvent(uuid.New(), "5abc", 1, nil, nil, nil, nil)
	require.NoError(t, err)
	return e
}

func newTestProducer(mapper *eventmapper.EventToJsonMapperMock) *HttpProducer {
	return NewHttpProducer(&httpclient.HttpClient{
		MaxIdleConnections: 1,
		KeepAliveDuration:  time.Second,
		ConnectTimeout:     time.Second,
		ReadTimeout:        time.Second,
	}, mapper)
}

func newTestBroadcaster(t *testing.T) corebroadcaster.Broadcaster {
	t.Helper()
	trg, err := target.NewBlockTarget([]target.Destination{"/webhook"})
	require.NoError(t, err)
	b, err := corebroadcaster.NewBroadcaster(uuid.New(), trg, uuid.New())
	require.NoError(t, err)
	return *b
}

func newTestHTTPConfiguration(t *testing.T, url string) *broadcaster.HTTPConfiguration {
	t.Helper()
	additionalProperties := map[string]interface{}{
		"endpoint": map[string]interface{}{"url": url},
	}
	generic, err := corebroadcaster.NewGenericConfiguration(uuid.New(), broadcaster.TypeHTTP, additionalProperties)
	require.NoError(t, err)
	cfg, err := broadcaster.NewHTTPConfiguration(generic)
	require.NoError(t, err)
	return cfg
}

// TestHttpProducer_Produce_PointerConfiguration reproduces how the rest of
// the codebase actually calls Produce: NewHTTPConfiguration returns a
// *broadcaster.HTTPConfiguration, and that pointer is what implements
// broadcaster.Configuration.
func TestHttpProducer_Produce_PointerConfiguration(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	b := newTestBroadcaster(t)
	e := newTestEvent(t)
	mapper := new(eventmapper.EventToJsonMapperMock)
	mapper.On("Map", eventmapper.BlockchainEventSource{Event: e, Broadcaster: b}).Return([]byte(`{}`), nil).Once()

	p := newTestProducer(mapper)
	cfg := newTestHTTPConfiguration(t, server.URL)

	err := p.Produce(context.Background(), b, cfg, e)

	assert.NoError(t, err)
	mapper.AssertExpectations(t)
}

// TestHttpProducer_Produce_ValueConfiguration shows the type assertion
// rejects the value type now that it's the pointer that implements
// broadcaster.Configuration in practice.
func TestHttpProducer_Produce_ValueConfiguration(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	b := newTestBroadcaster(t)
	mapper := new(eventmapper.EventToJsonMapperMock)

	p := newTestProducer(mapper)
	cfg := newTestHTTPConfiguration(t, server.URL)

	err := p.Produce(context.Background(), b, *cfg, newTestEvent(t))

	assert.ErrorContains(t, err, "unexpected configuration type")
	mapper.AssertNotCalled(t, "Map", mock.Anything)
}

// TestHttpProducer_Produce_SendsMappedPayload verifies the request body is
// exactly what the mapper returned, not a raw json.Marshal of the domain
// event.
func TestHttpProducer_Produce_SendsMappedPayload(t *testing.T) {
	var body []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	b := newTestBroadcaster(t)
	e := newTestEvent(t)
	mappedPayload := []byte(`{"foo":"bar"}`)
	mapper := new(eventmapper.EventToJsonMapperMock)
	mapper.On("Map", eventmapper.BlockchainEventSource{Event: e, Broadcaster: b}).Return(mappedPayload, nil).Once()

	p := newTestProducer(mapper)
	cfg := newTestHTTPConfiguration(t, server.URL)

	err := p.Produce(context.Background(), b, cfg, e)

	require.NoError(t, err)
	assert.Equal(t, mappedPayload, body)
	mapper.AssertExpectations(t)
}

// TestHttpProducer_Produce_EndpointWithQuery verifies the destination is
// appended to the endpoint's path and its query is kept.
func TestHttpProducer_Produce_EndpointWithQuery(t *testing.T) {
	var requestURI string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestURI = r.RequestURI
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	b := newTestBroadcaster(t)
	e := newTestEvent(t)
	mapper := new(eventmapper.EventToJsonMapperMock)
	mapper.On("Map", eventmapper.BlockchainEventSource{Event: e, Broadcaster: b}).Return([]byte(`{}`), nil).Once()

	p := newTestProducer(mapper)
	cfg := newTestHTTPConfiguration(t, server.URL+"/api?token=secret")

	err := p.Produce(context.Background(), b, cfg, e)

	require.NoError(t, err)
	assert.Equal(t, "/api/webhook?token=secret", requestURI)
}

func TestHttpProducer_Produce_MappingError_DoesNotSend(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	b := newTestBroadcaster(t)
	mapErr := errors.New("mapping failed")
	mapper := new(eventmapper.EventToJsonMapperMock)
	mapper.On("Map", mock.Anything).Return(nil, mapErr).Once()

	p := newTestProducer(mapper)
	cfg := newTestHTTPConfiguration(t, server.URL)

	err := p.Produce(context.Background(), b, cfg, newTestEvent(t))

	assert.ErrorIs(t, err, mapErr)
	assert.False(t, called)
	mapper.AssertExpectations(t)
}

// Failed requests are sent once: retries are left to the subscriber and
// RetryablePermanentTrigger. A 5xx response may succeed on a retry; a 4xx
// response won't, so it is marked with broadcast.NonRetryableProducerError.
func TestHttpProducer_Produce_FailedRequest_IsNotRetried(t *testing.T) {
	for _, tc := range []struct {
		name         string
		status       int
		nonRetryable bool
	}{
		{"ServerError", http.StatusInternalServerError, false},
		{"ServiceUnavailable", http.StatusServiceUnavailable, false},
		{"BadRequest", http.StatusBadRequest, true},
		{"NotFound", http.StatusNotFound, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte("boom"))
			}))
			defer server.Close()

			b := newTestBroadcaster(t)
			mapper := new(eventmapper.EventToJsonMapperMock)
			mapper.On("Map", mock.Anything).Return([]byte(`{}`), nil).Once()
			p := newTestProducer(mapper)
			cfg := newTestHTTPConfiguration(t, server.URL)

			err := p.Produce(context.Background(), b, cfg, newTestEvent(t))

			require.Error(t, err)
			assert.ErrorContains(t, err, fmt.Sprintf("unexpected status %d: boom", tc.status))
			assert.Equal(t, tc.nonRetryable, errors.Is(err, broadcast.NonRetryableProducerError))
			assert.Equal(t, int32(1), requests.Load(), "the request is sent once")
		})
	}
}

// newMultiDestinationBroadcaster is newTestBroadcaster with one destination
// per given path.
func newMultiDestinationBroadcaster(t *testing.T, paths ...string) corebroadcaster.Broadcaster {
	t.Helper()
	destinations := make([]target.Destination, 0, len(paths))
	for _, p := range paths {
		destinations = append(destinations, target.Destination(p))
	}
	trg, err := target.NewBlockTarget(destinations)
	require.NoError(t, err)
	b, err := corebroadcaster.NewBroadcaster(uuid.New(), trg, uuid.New())
	require.NoError(t, err)
	return *b
}

// With several destinations, the event is non-retryable only when every
// failed destination is: one retryable failure keeps the whole event
// retryable, so it isn't lost for the destination that may recover.
func TestHttpProducer_Produce_MultipleDestinations_NonRetryableOnlyWhenEveryFailureIs(t *testing.T) {
	for _, tc := range []struct {
		name         string
		statuses     map[string]int
		nonRetryable bool
	}{
		{"ClientAndServerError", map[string]int{"/a": http.StatusBadRequest, "/b": http.StatusInternalServerError}, false},
		{"ClientErrorsOnly", map[string]int{"/a": http.StatusBadRequest, "/b": http.StatusNotFound}, true},
		{"ClientErrorAndSuccess", map[string]int{"/a": http.StatusBadRequest, "/b": http.StatusOK}, true},
		{"ServerErrorAndSuccess", map[string]int{"/a": http.StatusInternalServerError, "/b": http.StatusOK}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.statuses[r.URL.Path])
			}))
			defer server.Close()

			b := newMultiDestinationBroadcaster(t, "/a", "/b")
			mapper := new(eventmapper.EventToJsonMapperMock)
			mapper.On("Map", mock.Anything).Return([]byte(`{}`), nil).Once()
			p := newTestProducer(mapper)

			err := p.Produce(context.Background(), b, newTestHTTPConfiguration(t, server.URL), newTestEvent(t))

			require.Error(t, err)
			for path, status := range tc.statuses {
				if status >= 300 {
					assert.ErrorContains(t, err, fmt.Sprintf("destination %s: unexpected status %d", path, status))
				}
			}
			assert.Equal(t, tc.nonRetryable, errors.Is(err, broadcast.NonRetryableProducerError))
		})
	}
}

// Destinations are sent on the caller's goroutine, so a panic reaches the
// caller (the relay or subscriber recovery) instead of crashing the process.
// A configuration with no endpoint makes building the URL panic.
func TestHttpProducer_Produce_Panic_ReachesCaller(t *testing.T) {
	b := newTestBroadcaster(t)
	mapper := new(eventmapper.EventToJsonMapperMock)
	mapper.On("Map", mock.Anything).Return([]byte(`{}`), nil).Once()
	p := newTestProducer(mapper)

	assert.Panics(t, func() {
		_ = p.Produce(context.Background(), b, &broadcaster.HTTPConfiguration{}, newTestEvent(t))
	})
}

func TestHttpProducer_Produce_NetworkError_IsNotRetried(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		// Drop the connection without a response.
		hj, ok := w.(http.Hijacker)
		require.True(t, ok)
		conn, _, err := hj.Hijack()
		require.NoError(t, err)
		_ = conn.Close()
	}))
	defer server.Close()

	b := newTestBroadcaster(t)
	mapper := new(eventmapper.EventToJsonMapperMock)
	mapper.On("Map", mock.Anything).Return([]byte(`{}`), nil).Once()
	p := newTestProducer(mapper)
	cfg := newTestHTTPConfiguration(t, server.URL)

	err := p.Produce(context.Background(), b, cfg, newTestEvent(t))

	assert.ErrorContains(t, err, "sending request")
	assert.NotErrorIs(t, err, broadcast.NonRetryableProducerError, "a network error may succeed on a retry")
	assert.Equal(t, int32(1), requests.Load(), "the request is sent once")
}

func TestHttpProducer_Supports(t *testing.T) {
	mapper := new(eventmapper.EventToJsonMapperMock)
	p := newTestProducer(mapper)

	assert.True(t, p.Supports(broadcaster.TypeHTTP))
	assert.False(t, p.Supports("KAFKA"))
	mapper.AssertNotCalled(t, "Map", mock.Anything)
}

// --- Close ---

func TestHttpProducer_Close_ClosesIdleConnections(t *testing.T) {
	closed := make(chan struct{}, 1)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateClosed {
			closed <- struct{}{}
		}
	}
	server.Start()
	defer server.Close()

	// A long idle timeout, so only Close (not the transport's IdleConnTimeout) can close the connection.
	p := NewHttpProducer(&httpclient.HttpClient{
		MaxIdleConnections: 1,
		KeepAliveDuration:  time.Minute,
		ConnectTimeout:     time.Second,
		ReadTimeout:        5 * time.Second,
	}, new(eventmapper.EventToJsonMapperMock))
	resp, err := p.client.Get(server.URL)
	require.NoError(t, err)
	_, _ = io.Copy(io.Discard, resp.Body)
	require.NoError(t, resp.Body.Close())

	require.NoError(t, p.Close(context.Background()))

	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the idle keep-alive connection was not closed")
	}
}

func TestHttpProducer_Close_SecondCallIsNoOp(t *testing.T) {
	p := newTestProducer(new(eventmapper.EventToJsonMapperMock))

	require.NoError(t, p.Close(context.Background()))
	assert.NoError(t, p.Close(context.Background()))
}
