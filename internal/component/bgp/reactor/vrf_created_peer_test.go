// Design: docs/architecture/bgp/README.md -- a peer belongs to one network instance
// Related: reactor_peers.go -- CreatedPeerInheritedRIBInInstance
// Related: delivery_graph.go -- createdPeerMeta
// Related: vrf_relay_test.go -- vrfRelayReactor, TestCreatedPeerGrantsStayInTheirInstance

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
)

// VALIDATES: peers created at one address in the default instance and in red
// each answer the RIB lines they inherited themselves, and an instance with no
// created peer at that address answers none.
// PREVENTS: `update bgp config` writing the RIB lines of the default peer on
// the VRF peer at its address.
// Break: r.createdPeerMeta in place of r.createdPeerMetaLocked(instance) in
// CreatedPeerInheritedRIBInInstance.
func TestCreatedPeerInheritedRIBStaysInItsInstance(t *testing.T) {
	r := vrfRelayReactor(t)
	addr := netip.MustParseAddr("192.0.2.9")
	want := map[string]createdPeerMeta{
		"": {
			InheritedRIB:       plugin.BusRIBConfig{To: plugin.BusRIBDisable},
			InheritedRIBOrigin: "default script",
		},
		vrfRelayRed: {
			InheritedRIB:       plugin.BusRIBConfig{From: plugin.BusRIBDisable},
			InheritedRIBOrigin: "red script",
		},
	}
	r.mu.Lock()
	for instance, meta := range want {
		r.ensureCreatedPeersLocked(instance)[addr] = "edge"
		r.ensureCreatedPeerMetaLocked(instance)[addr] = meta
	}
	r.mu.Unlock()

	for instance, meta := range want {
		lines, origin, ok := r.CreatedPeerInheritedRIBInInstance(instance, addr)
		require.True(t, ok, "instance %q", instance)
		require.Equal(t, meta.InheritedRIB, lines, "instance %q", instance)
		require.Equal(t, meta.InheritedRIBOrigin, origin, "instance %q", instance)
	}
	_, _, ok := r.CreatedPeerInheritedRIBInInstance(vrfRelayBlue, addr)
	require.False(t, ok, "blue created no peer")
}
