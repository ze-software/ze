package plugin

import (
	"context"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type instanceCall struct {
	op       string
	instance string
	target   string
}

type mockInstanceReactor struct {
	mockReactor
	peers []PeerInfo
	calls []instanceCall
}

func (m *mockInstanceReactor) record(op, instance, target string) {
	m.calls = append(m.calls, instanceCall{op: op, instance: instance, target: target})
}

func (m *mockInstanceReactor) PeersInInstance(instance string) []PeerInfo {
	m.record("peers", instance, "")
	var out []PeerInfo
	for i := range m.peers {
		if normalizeCapabilityInstance(m.peers[i].NetworkInstance) == instance {
			out = append(out, m.peers[i])
		}
	}
	return out
}

func (m *mockInstanceReactor) TeardownPeerInInstance(instance string, addr netip.Addr, _, _ uint8, _ []byte) error {
	m.record("teardown", instance, addr.String())
	return nil
}

func (m *mockInstanceReactor) DisablePeerInInstance(instance string, addr netip.Addr, _ string) error {
	m.record("disable", instance, addr.String())
	return nil
}

func (m *mockInstanceReactor) EnablePeerInInstance(instance string, addr netip.Addr) error {
	m.record("enable", instance, addr.String())
	return nil
}

func (m *mockInstanceReactor) PausePeerInInstance(_ context.Context, instance string, addr netip.Addr, _, _ uint64) error {
	m.record("pause", instance, addr.String())
	return nil
}

func (m *mockInstanceReactor) ResumePeerInInstance(_ context.Context, instance string, addr netip.Addr, _, _ uint64) error {
	m.record("resume", instance, addr.String())
	return nil
}

func (m *mockInstanceReactor) AddDynamicPeerInInstance(instance string, addr netip.Addr, _ map[string]any) error {
	m.record("add-dynamic", instance, addr.String())
	return nil
}

func (m *mockInstanceReactor) RemovePeerInInstance(instance string, addr netip.Addr) error {
	m.record("remove", instance, addr.String())
	return nil
}

func (m *mockInstanceReactor) FlushForwardPoolPeerInInstance(_ context.Context, instance, addr string) error {
	m.record("flush", instance, addr)
	return nil
}

func (m *mockInstanceReactor) SignalPeerAPIReadyInInstance(_ context.Context, instance, peerAddr string, _ Sender, _ uint64) error {
	m.record("api-ready", instance, peerAddr)
	return nil
}

func (m *mockInstanceReactor) SetPeerUpBarrierInInstance(instance, peerAddr string, _ int) {
	m.record("set-barrier", instance, peerAddr)
}

func (m *mockInstanceReactor) SignalPeerUpBarrierInInstance(instance, peerAddr string) {
	m.record("signal-barrier", instance, peerAddr)
}

func (m *mockInstanceReactor) ForwardUpdatesDirectInInstance(instance string, _ []uint64, destinations []netip.AddrPort, _ string, _ Sender) error {
	m.record("forward-direct", instance, destinations[0].Addr().String())
	return nil
}

func (m *mockInstanceReactor) RelayStoredRouteInInstance(instance string, destination netip.Addr, _ []rpc.StoredRoute, _ Sender) error {
	m.record("relay", instance, destination.String())
	return nil
}

func (m *mockInstanceReactor) SendRefreshBound(context.Context, *selector.Selector, uint16, uint8, Sender) error {
	return nil
}

func (m *mockInstanceReactor) ForwardUpdatesBound(context.Context, []uint64, []rpc.ForwardTarget, string, Sender, SelectedOwner) error {
	return nil
}

func (m *mockInstanceReactor) RelayStoredRouteBound(context.Context, netip.Addr, []rpc.StoredRoute, Sender, SelectedOwner) error {
	return nil
}

func (m *mockInstanceReactor) SendRefreshBoundInInstance(_ context.Context, instance string, _ *selector.Selector, _ uint16, _ uint8, _ Sender) error {
	m.record("refresh-bound", instance, "")
	return nil
}

func (m *mockInstanceReactor) ForwardUpdatesBoundInInstance(_ context.Context, instance string, _ []uint64, destinations []rpc.ForwardTarget, _ string, _ Sender, _ SelectedOwner) error {
	m.record("forward-bound", instance, destinations[0].Destination)
	return nil
}

func (m *mockInstanceReactor) RelayStoredRouteBoundInInstance(_ context.Context, instance string, destination netip.Addr, _ []rpc.StoredRoute, _ Sender, _ SelectedOwner) error {
	m.record("relay-bound", instance, destination.String())
	return nil
}

// TestCoordinatorNetworkInstanceRouting verifies that Coordinator keeps
// reactors["bgp"] strictly single-entry, threads normalized networkInstance
// through all peer-addressed BGP methods, and fails closed on non-default VRF
// requests when the attached reactor is not multi-VRF aware.
//
// VALIDATES: spec-vrf-4e-1-bgp-vrf-foundation AC-4 (Coordinator keeps
// reactors["bgp"] single-entry and threads networkInstance).
// PREVENTS: composite reactor keys or silent fallback to default VRF when a
// named VRF operation targets a non-VRF reactor.
func TestCoordinatorNetworkInstanceRouting(t *testing.T) {
	const (
		overlapIP = "192.0.2.2"
		vrfRed    = "red"
	)
	addr := netip.MustParseAddr(overlapIP)
	addrPort := netip.AddrPortFrom(addr, 179)

	t.Run("single_bgp_entry_threads_instance", func(t *testing.T) {
		c := NewCoordinator(map[string]any{})
		r := &mockInstanceReactor{
			peers: []PeerInfo{
				{Name: "ce-def", NetworkInstance: "", Address: addr},
				{Name: "ce-red", NetworkInstance: vrfRed, Address: addr},
			},
		}
		r.configTree = map[string]any{}
		require.NoError(t, c.AttachReactor(r))
		assert.Len(t, c.reactors, 1)
		assert.Same(t, r, c.Reactor("bgp"))

		defPeers := c.PeersInInstance("default")
		require.Len(t, defPeers, 1)
		assert.Equal(t, "ce-def", defPeers[0].Name)

		redPeers := c.PeersInInstance(vrfRed)
		require.Len(t, redPeers, 1)
		assert.Equal(t, "ce-red", redPeers[0].Name)

		ctx := context.Background()
		require.NoError(t, c.TeardownPeerInInstance(vrfRed, addr, 6, 2, nil))
		require.NoError(t, c.DisablePeerInInstance(vrfRed, addr, "maint"))
		require.NoError(t, c.EnablePeerInInstance("default", addr))
		require.NoError(t, c.PausePeerInInstance(ctx, vrfRed, addr, 1, 2))
		require.NoError(t, c.ResumePeerInInstance(ctx, vrfRed, addr, 1, 2))
		require.NoError(t, c.AddDynamicPeerInInstance(vrfRed, addr, nil))
		require.NoError(t, c.RemovePeerInInstance(vrfRed, addr))
		require.NoError(t, c.FlushForwardPoolPeerInInstance(ctx, vrfRed, overlapIP))
		require.NoError(t, c.SignalPeerAPIReadyInInstance(ctx, vrfRed, overlapIP, Sender{}, 1))
		c.SetPeerUpBarrierInInstance(vrfRed, overlapIP, 1)
		c.SignalPeerUpBarrierInInstance(vrfRed, overlapIP)
		require.NoError(t, c.ForwardUpdatesDirectInInstance(vrfRed, []uint64{1}, []netip.AddrPort{addrPort}, "bgp-rs", Sender{}))
		require.NoError(t, c.RelayStoredRouteInInstance(vrfRed, addr, nil, Sender{}))
		require.NoError(t, c.ForwardUpdatesBoundInInstance(ctx, vrfRed, []uint64{1}, []rpc.ForwardTarget{{Destination: overlapIP, DestinationOwner: 1, DestinationSession: 2}}, "bgp-rs", Sender{}, SelectedOwner{}))
		require.NoError(t, c.RelayStoredRouteBoundInInstance(ctx, vrfRed, addr, nil, Sender{}, SelectedOwner{}))
		require.NoError(t, c.SendRefreshBoundInInstance(ctx, vrfRed, nil, 1, 1, Sender{}))

		want := []instanceCall{
			{op: "peers", instance: "", target: ""},
			{op: "peers", instance: vrfRed, target: ""},
			{op: "teardown", instance: vrfRed, target: overlapIP},
			{op: "disable", instance: vrfRed, target: overlapIP},
			{op: "enable", instance: "", target: overlapIP},
			{op: "pause", instance: vrfRed, target: overlapIP},
			{op: "resume", instance: vrfRed, target: overlapIP},
			{op: "add-dynamic", instance: vrfRed, target: overlapIP},
			{op: "remove", instance: vrfRed, target: overlapIP},
			{op: "flush", instance: vrfRed, target: overlapIP},
			{op: "api-ready", instance: vrfRed, target: overlapIP},
			{op: "set-barrier", instance: vrfRed, target: overlapIP},
			{op: "signal-barrier", instance: vrfRed, target: overlapIP},
			{op: "forward-direct", instance: vrfRed, target: overlapIP},
			{op: "relay", instance: vrfRed, target: overlapIP},
			{op: "forward-bound", instance: vrfRed, target: overlapIP},
			{op: "relay-bound", instance: vrfRed, target: overlapIP},
			{op: "refresh-bound", instance: vrfRed, target: ""},
		}
		assert.Equal(t, want, r.calls)
	})

	t.Run("non_vrf_reactor_delegates_default_and_refuses_named_vrf", func(t *testing.T) {
		c := NewCoordinator(map[string]any{})
		m := &mockReactor{configTree: map[string]any{}}
		require.NoError(t, c.AttachReactor(m))

		ctx := context.Background()
		require.NoError(t, c.TeardownPeerInInstance("", addr, 6, 2, nil))
		require.NoError(t, c.TeardownPeerInInstance("default", addr, 6, 2, nil))
		assert.True(t, m.teardownCalled)

		require.ErrorIs(t, c.TeardownPeerInInstance(vrfRed, addr, 6, 2, nil), ErrUnsupportedNetworkInstance)
		require.ErrorIs(t, c.DisablePeerInInstance(vrfRed, addr, ""), ErrUnsupportedNetworkInstance)
		require.ErrorIs(t, c.EnablePeerInInstance(vrfRed, addr), ErrUnsupportedNetworkInstance)
		require.ErrorIs(t, c.PausePeerInInstance(ctx, vrfRed, addr, 0, 0), ErrUnsupportedNetworkInstance)
		require.ErrorIs(t, c.ResumePeerInInstance(ctx, vrfRed, addr, 0, 0), ErrUnsupportedNetworkInstance)
		require.ErrorIs(t, c.AddDynamicPeerInInstance(vrfRed, addr, nil), ErrUnsupportedNetworkInstance)
		require.ErrorIs(t, c.RemovePeerInInstance(vrfRed, addr), ErrUnsupportedNetworkInstance)
		require.ErrorIs(t, c.FlushForwardPoolPeerInInstance(ctx, vrfRed, overlapIP), ErrUnsupportedNetworkInstance)
		require.ErrorIs(t, c.SignalPeerAPIReadyInInstance(ctx, vrfRed, overlapIP, Sender{}, 1), ErrUnsupportedNetworkInstance)
		require.ErrorIs(t, c.ForwardUpdatesDirectInInstance(vrfRed, []uint64{1}, []netip.AddrPort{addrPort}, "bgp-rs", Sender{}), ErrUnsupportedNetworkInstance)
		require.ErrorIs(t, c.RelayStoredRouteInInstance(vrfRed, addr, nil, Sender{}), ErrUnsupportedNetworkInstance)
	})
}
