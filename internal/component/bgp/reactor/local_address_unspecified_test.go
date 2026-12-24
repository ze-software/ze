// Design: docs/architecture/config/yang-config-design.md -- explicit outbound source-address
// Related: config_nexthop_form.go -- applyLocalAddress, unspecifiedLocalIPRefusal
// Related: reactor_peers.go -- addPeerLocked, AddDynamicPeerWithGrant

package reactor

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestLocalAddressUnspecifiedNeedsAccept verifies AC-29 on BGP peers:
// 0.0.0.0, ::, ::0, and ::ffff:0:0 are refused when accept is false (whether
// stated on the peer or inherited from a group), using the AC-28 message naming
// auto or an explicit address and the exact set fix, and accepted when accept
// is true so the reactor opens a wildcard listener at the peer's port.
//
// VALIDATES: applyLocalAddress, addPeerLocked, and Reactor.listenerSpecs.
// PREVENTS: unspecified local ip acting as a second spelling of auto when
// accept is false, or breaking wildcard passive listeners when accept is true.
func TestLocalAddressUnspecifiedNeedsAccept(t *testing.T) {
	cases := []struct {
		name      string
		remoteIP  string
		localIP   string
		groupName string
		wantAddr  string
		port      uint16
	}{
		{name: "v4_stated", remoteIP: "192.0.2.2", localIP: "0.0.0.0", wantAddr: "0.0.0.0", port: 1179},
		{name: "v4_inherited", remoteIP: "192.0.2.2", localIP: "0.0.0.0", groupName: "edge", wantAddr: "0.0.0.0", port: 1179},
		{name: "v6_stated", remoteIP: "2001:db8::2", localIP: "::", wantAddr: "::", port: 1180},
		{name: "v6_inherited", remoteIP: "2001:db8::2", localIP: "::", groupName: "edge-v6", wantAddr: "::", port: 1180},
		{name: "v6_zero_stated", remoteIP: "2001:db8::2", localIP: "::0", wantAddr: "::", port: 1181},
		{name: "v4_mapped_stated", remoteIP: "192.0.2.2", localIP: "::ffff:0:0", wantAddr: "0.0.0.0", port: 1182},
	}

	for _, tc := range cases {
		t.Run(tc.name+"_accept_false", func(t *testing.T) {
			tree := map[string]any{
				"connection": map[string]any{
					"remote": map[string]any{"ip": tc.remoteIP},
					"local": map[string]any{
						"ip":     tc.localIP,
						"accept": "false",
					},
				},
				"session": map[string]any{"asn": map[string]any{"remote": "65001"}},
			}
			if tc.groupName != "" {
				tree["group-name"] = tc.groupName
			}

			_, err := parsePeerFromTree("p1", tree, 65000, 0x0a000001)
			require.Error(t, err)

			var refusal *infra.BGPPeerRefusal
			require.True(t, errors.As(err, &refusal), "must return *infra.BGPPeerRefusal")
			assert.Equal(t, []string{"connection", "local", "ip"}, refusal.Setting)

			var oe *opererr.Error
			require.True(t, errors.As(err, &oe), "refusal reason must be *opererr.Error")
			assert.Contains(t, err.Error(), tc.localIP)
			assert.Contains(t, err.Error(), "it means any address, and the word for that is auto")
			wantFix := "set bgp peer p1 connection local ip auto, or give an address of this router"
			if tc.groupName != "" {
				wantFix = "set bgp group " + tc.groupName + " peer p1 connection local ip auto, or give an address of this router"
			}
			assert.Contains(t, err.Error(), wantFix)
		})

		t.Run(tc.name+"_accept_true", func(t *testing.T) {
			tree := map[string]any{
				"connection": map[string]any{
					"remote": map[string]any{"ip": tc.remoteIP},
					"local": map[string]any{
						"ip":     tc.localIP,
						"accept": "true",
						"port":   "1179",
					},
				},
				"session": map[string]any{"asn": map[string]any{"remote": "65001"}},
			}
			if tc.groupName != "" {
				tree["group-name"] = tc.groupName
			}

			ps, err := parsePeerFromTree("p1", tree, 65000, 0x0a000001)
			require.NoError(t, err)
			ps.LocalPort = tc.port
			assert.Equal(t, netip.MustParseAddr(tc.wantAddr), ps.LocalAddress)

			r := New(&Config{LocalAS: 65000, RouterID: 0x0a000001, Port: int(tc.port)})
			require.NoError(t, r.addPeerLocked(ps))
			specs := r.listenerSpecs()
			assert.Contains(t, specs, listenerSpec{addr: netip.MustParseAddr(tc.wantAddr), port: int(tc.port)})
		})
	}

	t.Run("addPeerLocked_refuses_unspecified_without_accept", func(t *testing.T) {
		r := New(&Config{LocalAS: 65000, RouterID: 0x0a000001})
		ps := NewPeerSettings(netip.MustParseAddr("192.0.2.2"), 65000, 65001, 0x0a000001)
		ps.Name = "direct-peer"
		ps.LocalAddress = netip.MustParseAddr("0.0.0.0")
		ps.Connection.Accept = false

		err := r.addPeerLocked(ps)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "0.0.0.0")
		assert.Contains(t, err.Error(), "auto")
	})

	t.Run("AddDynamicPeer_invents_no_auto", func(t *testing.T) {
		r := newDynamicPeerReactor(t, 65001, 0x0A000001)
		err := r.AddDynamicPeer(netip.MustParseAddr("192.0.2.8"), map[string]any{
			"session": map[string]any{"asn": map[string]any{"remote": "65002"}},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "local ip is required")
	})
}
