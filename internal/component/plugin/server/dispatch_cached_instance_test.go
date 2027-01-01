// Design: docs/architecture/api/process-protocol.md -- the network instance of a cached write
// Related: dispatch_cached.go -- forwardCached, relayStoredRoute
// Related: dispatch_cached_bound.go -- forwardCachedRequest, relayStoredRouteRequest

package server

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// instanceCachedReactor records the network instance each rail was entered in.
// The rails that name none record "default".
type instanceCachedReactor struct {
	*mockReactor
	entered []string
}

func (r *instanceCachedReactor) record(rail, instance string) error {
	if instance == "" {
		instance = "default"
	}
	r.entered = append(r.entered, rail+" "+instance)
	return nil
}

func (r *instanceCachedReactor) ForwardUpdatesDirect([]uint64, []netip.AddrPort, string, plugin.Sender) error {
	return r.record("forward", "")
}

func (r *instanceCachedReactor) ForwardUpdatesDirectInInstance(instance string, _ []uint64, _ []netip.AddrPort, _ string, _ plugin.Sender) error {
	return r.record("forward", instance)
}

func (r *instanceCachedReactor) RelayStoredRoute(netip.Addr, []rpc.StoredRoute, plugin.Sender) error {
	return r.record("relay", "")
}

func (r *instanceCachedReactor) RelayStoredRouteInInstance(instance string, _ netip.Addr, _ []rpc.StoredRoute, _ plugin.Sender) error {
	return r.record("relay", instance)
}

func (r *instanceCachedReactor) ForwardUpdatesBound(context.Context, []uint64, []rpc.ForwardTarget, string, plugin.Sender, plugin.SelectedOwner) error {
	return r.record("forward-bound", "")
}

func (r *instanceCachedReactor) ForwardUpdatesBoundInInstance(_ context.Context, instance string, _ []uint64, _ []rpc.ForwardTarget, _ string, _ plugin.Sender, _ plugin.SelectedOwner) error {
	return r.record("forward-bound", instance)
}

func (r *instanceCachedReactor) RelayStoredRouteBound(context.Context, netip.Addr, []rpc.StoredRoute, plugin.Sender, plugin.SelectedOwner) error {
	return r.record("relay-bound", "")
}

func (r *instanceCachedReactor) RelayStoredRouteBoundInInstance(_ context.Context, instance string, _ netip.Addr, _ []rpc.StoredRoute, _ plugin.Sender, _ plugin.SelectedOwner) error {
	return r.record("relay-bound", instance)
}

func (r *instanceCachedReactor) SendRefreshBound(context.Context, *selector.Selector, uint16, uint8, plugin.Sender) error {
	return nil
}

func (r *instanceCachedReactor) SendRefreshBoundInInstance(context.Context, string, *selector.Selector, uint16, uint8, plugin.Sender) error {
	return nil
}

var _ plugin.ReactorInstanceBoundForwardCoordinator = (*instanceCachedReactor)(nil)

// VALIDATES: forward-cached and relay-stored-route reach the reactor in the
// network instance the plugin named, bound to a destination session or not.
// PREVENTS: a route server or reflector of a named instance relaying into the
// default one, where its peer does not exist or is another peer.
func TestCachedWritesKeepTheNetworkInstance(t *testing.T) {
	for _, instance := range []string{"", "red"} {
		want := instance
		if want == "" {
			want = "default"
		}
		t.Run(want, func(t *testing.T) {
			reactor := &instanceCachedReactor{mockReactor: &mockReactor{}}
			host := &Server{ctx: t.Context(), reactor: reactor}
			proc := nativeOwnerProcess(t, host)
			deadline := time.Now().Add(10 * time.Second).UnixMilli()
			routes := []rpc.StoredRoute{{SourcePeer: "10.0.0.1", Family: "ipv4/unicast", NLRI: []byte{0x18, 0x0a, 0x00, 0x00}}}

			_, err := host.forwardCachedRequest(t.Context(), proc, rpc.ForwardCachedInput{NetworkInstance: instance,
				IDs: []uint64{7}, Destinations: []string{"192.0.2.7"}})
			require.NoError(t, err)
			_, err = host.relayStoredRouteRequest(t.Context(), proc, rpc.RelayStoredRouteInput{NetworkInstance: instance,
				Destination: "192.0.2.7", Routes: routes})
			require.NoError(t, err)
			_, err = host.forwardCachedRequest(t.Context(), proc, rpc.ForwardCachedInput{NetworkInstance: instance,
				IDs: []uint64{7}, DeadlineMS: deadline,
				Targets: []rpc.ForwardTarget{{Destination: "192.0.2.7", DestinationOwner: 3, DestinationSession: 5}}})
			require.NoError(t, err)
			_, err = host.relayStoredRouteRequest(t.Context(), proc, rpc.RelayStoredRouteInput{NetworkInstance: instance,
				Destination: "192.0.2.7", DestinationOwner: 3, DestinationSession: 5, DeadlineMS: deadline, Routes: routes})
			require.NoError(t, err)

			assert.Equal(t, []string{"forward " + want, "relay " + want, "forward-bound " + want, "relay-bound " + want}, reactor.entered)
		})
	}
}
