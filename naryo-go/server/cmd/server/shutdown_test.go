//go:build test

package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/observability/health"
)

type shutdownRecorder struct {
	steps []string
	ctxs  []context.Context
}

func (r *shutdownRecorder) record(ctx context.Context, step string) {
	r.steps = append(r.steps, step)
	r.ctxs = append(r.ctxs, ctx)
}

type fakeHTTPServer struct {
	rec *shutdownRecorder
	err error
}

func (s *fakeHTTPServer) Shutdown(ctx context.Context) error {
	s.rec.record(ctx, "http")
	return s.err
}

func fakeCloser(rec *shutdownRecorder, name string, err error) func(context.Context) error {
	return func(ctx context.Context) error {
		rec.record(ctx, name)
		return err
	}
}

type shutdownCtxKey struct{}

func TestShutdown_StopsHTTPThenClosesAdaptersInOrder(t *testing.T) {
	rec := &shutdownRecorder{}
	ctx := context.WithValue(context.Background(), shutdownCtxKey{}, "shutdown")

	err := shutdown(ctx, &fakeHTTPServer{rec: rec},
		fakeCloser(rec, "broadcaster-http", nil), fakeCloser(rec, "persistence-gorm", nil))

	require.NoError(t, err)
	assert.Equal(t, []string{"http", "broadcaster-http", "persistence-gorm"}, rec.steps)
	for i, stepCtx := range rec.ctxs {
		assert.Same(t, ctx, stepCtx, "step %q must get the shutdown context", rec.steps[i])
	}
}

func TestShutdown_StepsFail_RunsEveryStepAndJoinsErrors(t *testing.T) {
	rec := &shutdownRecorder{}
	httpErr := errors.New("http shutdown timed out")
	closeErr := errors.New("db close failed")

	err := shutdown(context.Background(), &fakeHTTPServer{rec: rec, err: httpErr},
		fakeCloser(rec, "broadcaster-http", nil), fakeCloser(rec, "persistence-gorm", closeErr))

	assert.ErrorIs(t, err, httpErr)
	assert.ErrorIs(t, err, closeErr)
	assert.Equal(t, []string{"http", "broadcaster-http", "persistence-gorm"}, rec.steps,
		"a failed step must not skip the ones after it")
}

func TestShutdown_RealHTTPServer_StopsServing(t *testing.T) {
	srv := httptest.NewServer(newHealthMux(health.NewRegistry(), time.Second))
	t.Cleanup(srv.Close)
	rec := &shutdownRecorder{}

	err := shutdown(context.Background(), srv.Config, fakeCloser(rec, "adapter", nil))

	require.NoError(t, err)
	resp, getErr := http.Get(srv.URL + "/health")
	if resp != nil {
		_ = resp.Body.Close()
	}
	assert.Error(t, getErr, "the HTTP server must no longer accept connections")
	assert.Equal(t, []string{"adapter"}, rec.steps)
}
