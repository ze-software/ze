// Design: docs/architecture/api/commands.md -- `update network instance <name> bgp config`
// Related: save.go -- createdPeerRIBEntry

package peer

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
)

// instanceRIBReactor answers the inherited RIB policy of peers created in a
// named network instance.
type instanceRIBReactor struct {
	*mockReactor
	byInstance map[string]plugin.BusRIBConfig
}

func (r *instanceRIBReactor) CreatedPeerInheritedRIBInInstance(instance string, _ netip.Addr) (plugin.BusRIBConfig, string, bool) {
	cfg, ok := r.byInstance[instance]
	return cfg, "", ok
}

// VALIDATES: saving a peer created in a VRF reads that VRF's policy and writes
// it under the VRF peer's bus path; the default instance is unchanged.
// PREVENTS: the policy, or the bus path, of a default-instance peer created at
// the same address being saved for the VRF's peer.
func TestCreatedPeerRIBEntryFollowsTheInstance(t *testing.T) {
	addr := netip.MustParseAddr("192.0.2.7")
	base := &mockReactor{
		inheritedRIB:   map[netip.Addr]plugin.BusRIBConfig{addr: {To: plugin.BusRIBDisable}},
		createdBusPath: map[netip.Addr]string{addr: "/bgp/peer/edge"},
	}
	r := &instanceRIBReactor{mockReactor: base, byInstance: map[string]plugin.BusRIBConfig{"red": {From: plugin.BusRIBDisable}}}

	cfg, path, ok := createdPeerRIBEntry(r, "red", "edge", addr)
	require.True(t, ok)
	require.Equal(t, plugin.BusRIBConfig{From: plugin.BusRIBDisable}, cfg)
	require.Equal(t, "/network/instance/red/bgp/peer/edge", path)

	_, _, ok = createdPeerRIBEntry(r, "blue", "edge", addr)
	require.False(t, ok, "blue created no peer at this address")
	_, _, ok = createdPeerRIBEntry(base, "red", "edge", addr)
	require.False(t, ok, "a reactor that cannot say for red answers nothing for it")

	cfg, path, ok = createdPeerRIBEntry(r, "", "edge", addr)
	require.True(t, ok)
	require.Equal(t, plugin.BusRIBConfig{To: plugin.BusRIBDisable}, cfg)
	require.Equal(t, "/bgp/peer/edge", path)
}
