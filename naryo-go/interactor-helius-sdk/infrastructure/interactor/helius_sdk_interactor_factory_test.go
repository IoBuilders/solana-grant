//go:build test

package interactor

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/interactor"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/node"
)

func TestHeliusSdkInteractorFactory_New_BuildsHeliusSdkForGrpcNode(t *testing.T) {
	n := newGrpcNode(t, "http://127.0.0.1:1", "token", common.CommitmentConfirmed, 10)

	got, err := NewHeliusSdkInteractorFactory().New(n)

	require.NoError(t, err)
	h, ok := got.(*HeliusSdk)
	require.True(t, ok, "got %T", got)
	t.Cleanup(h.Close)
	assert.Equal(t, interactor.TypeTransaction, got.Type())
	assert.Equal(t, "node-a", h.nodeName)
	assert.Equal(t, 10, cap(h.updates))
}

func TestHeliusSdkInteractorFactory_New_BuildsIndependentInteractors(t *testing.T) {
	factory := NewHeliusSdkInteractorFactory()
	n := newGrpcNode(t, "http://127.0.0.1:1", "token", common.CommitmentConfirmed, 10)

	first, err := factory.New(n)
	require.NoError(t, err)
	t.Cleanup(first.Close)
	second, err := factory.New(n)
	require.NoError(t, err)
	t.Cleanup(second.Close)

	assert.NotSame(t, first, second)
}

func TestHeliusSdkInteractorFactory_New_InvalidNode(t *testing.T) {
	pollMethod, err := node.NewPollBlockSubscriptionMethodConfiguration(time.Second, 0)
	require.NoError(t, err)

	tests := []struct {
		name   string
		modify func(n *node.Node)
	}{
		{"non-GRPC subscription", func(n *node.Node) { n.Subscription.MethodConfiguration = pollMethod }},
		{"unsupported commitment", func(n *node.Node) { n.Commitment = "UNKNOWN" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := newGrpcNode(t, "http://127.0.0.1:1", "token", common.CommitmentConfirmed, 10)
			tt.modify(n)

			got, err := NewHeliusSdkInteractorFactory().New(n)

			assert.Error(t, err)
			// Compared with == rather than assert.Nil: assert.Nil also accepts an
			// interface holding a nil *HeliusSdk, which a caller's `got == nil`
			// check would not.
			assert.True(t, got == nil, "expected an untyped nil interactor, got %#v", got)
		})
	}
}
