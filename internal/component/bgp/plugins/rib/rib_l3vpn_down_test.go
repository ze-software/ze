// Design: docs/architecture/plugin/rib-storage-design.md -- L3VPN PE control plane when a session ends
// Related: rib_bestchange.go -- emitPurgedWithdraws and withdrawIfUnheld
// Related: rib_l3vpn_pe.go -- captureL3VPNSnapshotLocked and dispatchL3VPNSnapshot
// Related: rib_remote_l3vpn_test.go -- the VRF fixture

package rib

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// l3vpnWorseMED is a MULTI_EXIT_DISC of 50, which loses to a path without one.
var l3vpnWorseMED = []byte{0x80, 0x04, 0x04, 0x00, 0x00, 0x00, 0x32}

// l3vpnPeerDown ends the session that forkedPeerUp started, without graceful restart.
func l3vpnPeerDown(instance string, owner uint64, peer netip.Addr) *rpc.StructuredEvent {
	event := forkedPeerUp(instance, owner, peer, false)
	event.State = rpc.SessionStateDown
	event.Reason = rpc.ReasonTCPFailure
	return event
}

// l3vpnSentRoutes answers the NLRI, in hex, that the L3VPN controller announced to
// and withdrew from the peers of instance, in order.
func l3vpnSentRoutes(t *testing.T, sink *recordingL3VPNUpdateSink, instance string) (announced, withdrawn []string) {
	t.Helper()
	for _, command := range sink.commandsIn(instance) {
		if _, route, found := strings.Cut(command, " add "); found {
			announced = append(announced, route)
			continue
		}
		_, route, found := strings.Cut(command, " del ")
		require.True(t, found, "neither an announcement nor a withdrawal: %s", command)
		withdrawn = append(withdrawn, route)
	}
	return announced, withdrawn
}

// VALIDATES: the end of a customer session without graceful restart withdraws, once,
// the VPN route that the VRF announced to the other PEs.
// PREVENTS: the purge of the peer's best routes from dropping the record that tells
// the L3VPN controller there is a route to withdraw.
func TestL3VPNCustomerDownWithdrawsItsVPNRoute(t *testing.T) {
	prefix := netip.MustParsePrefix("10.94.0.0/24")
	ce := netip.MustParseAddr("198.51.100.2")
	vrf, client := newCountingEngine(t)
	sink := &recordingL3VPNUpdateSink{}
	rp := newForkedVRFPlugin(t, true, sink, vrf, client)
	rp.dispatchStructured(forkedPeerUp(forkedVRFName, 21, ce, false))
	rp.dispatchStructured(vrfLeakUpdateEvent(t, forkedVRFName, 21, 1, ce, ce, prefix))
	announced, withdrawn := l3vpnSentRoutes(t, sink, "")
	require.Len(t, announced, 1, "control: the route must be announced to the other PEs")
	require.Empty(t, withdrawn)

	rp.dispatchStructured(l3vpnPeerDown(forkedVRFName, 21, ce))

	require.False(t, vrf.holds(prefix.String()), "control: the purge must run")
	again, withdrawn := l3vpnSentRoutes(t, sink, "")
	require.Equal(t, announced, again, "nothing is left to announce")
	require.Equal(t, announced, withdrawn, "the announced route must be withdrawn once")
}

// VALIDATES: the end of a provider session without graceful restart removes the
// routes a VRF imported from it, with and without a bgp block, and withdraws them
// from the customer's peers once.
// PREVENTS: a VRF that keeps forwarding to a PE whose session is gone.
func TestL3VPNProviderDownRemovesItsImports(t *testing.T) {
	prefix := netip.MustParsePrefix("10.95.0.0/24")
	pe := netip.MustParseAddr("192.0.2.10")
	for _, tc := range []struct {
		name   string
		hasBGP bool
	}{
		{name: "VRF with BGP", hasBGP: true},
		{name: "VRF without BGP"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vrf, client := newCountingEngine(t)
			sink := &recordingL3VPNUpdateSink{}
			rp := newForkedVRFPlugin(t, tc.hasBGP, sink, vrf, client)
			rp.dispatchStructured(forkedPeerUp("", 10, pe, true))
			rp.dispatchStructured(vpnUpdateEvent(t, 10, 1, pe, pe, "65001:1", 100, prefix, 100, []string{forkedVRFRT}))
			require.True(t, vrf.holds(prefix.String()), "control: the VRF must import the route")
			announced, withdrawn := l3vpnSentRoutes(t, sink, forkedVRFName)
			require.Empty(t, withdrawn)
			if tc.hasBGP {
				require.Len(t, announced, 1, "control: the route must be announced to the customer")
			}

			rp.dispatchStructured(l3vpnPeerDown("", 10, pe))

			require.False(t, vrf.holds(prefix.String()), "the imported route must leave the VRF")
			again, withdrawn := l3vpnSentRoutes(t, sink, forkedVRFName)
			require.Equal(t, announced, again, "nothing is left to announce")
			require.Equal(t, announced, withdrawn, "what the customer was sent must be withdrawn once")
		})
	}
}

// VALIDATES: when another peer still has the route, the end of the session that had
// the best path announces the new best and withdraws nothing.
// PREVENTS: a withdrawal of a VPN route that is still reachable.
func TestL3VPNDownAnnouncesTheRemainingPath(t *testing.T) {
	prefix := netip.MustParsePrefix("10.96.0.0/24")
	for _, tc := range []struct {
		name     string
		instance string // Whose peers are told.
		receive  func(t *testing.T, rp *ribPlugin)
		down     *rpc.StructuredEvent
	}{
		{
			name: "customer",
			receive: func(t *testing.T, rp *ribPlugin) {
				best, other := netip.MustParseAddr("198.51.100.2"), netip.MustParseAddr("198.51.100.3")
				rp.dispatchStructured(forkedPeerUp(forkedVRFName, 21, best, false))
				rp.dispatchStructured(forkedPeerUp(forkedVRFName, 22, other, false))
				rp.dispatchStructured(vrfLeakUpdateEvent(t, forkedVRFName, 21, 1, best, best, prefix))
				rp.dispatchStructured(vrfLeakUpdateEvent(t, forkedVRFName, 22, 2, other, other, prefix, l3vpnWorseMED...))
			},
			down: l3vpnPeerDown(forkedVRFName, 21, netip.MustParseAddr("198.51.100.2")),
		},
		{
			name:     "provider",
			instance: forkedVRFName,
			receive: func(t *testing.T, rp *ribPlugin) {
				best, other := netip.MustParseAddr("192.0.2.10"), netip.MustParseAddr("192.0.2.11")
				rp.dispatchStructured(forkedPeerUp("", 10, best, true))
				rp.dispatchStructured(forkedPeerUp("", 11, other, true))
				rp.dispatchStructured(vpnUpdateEvent(t, 10, 1, best, best, "65001:1", 100, prefix, 200, []string{forkedVRFRT}))
				rp.dispatchStructured(vpnUpdateEvent(t, 11, 2, other, other, "65001:1", 200, prefix, 100, []string{forkedVRFRT}))
			},
			down: l3vpnPeerDown("", 10, netip.MustParseAddr("192.0.2.10")),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vrf, client := newCountingEngine(t)
			sink := &recordingL3VPNUpdateSink{}
			rp := newForkedVRFPlugin(t, true, sink, vrf, client)
			tc.receive(t, rp)
			announced, withdrawn := l3vpnSentRoutes(t, sink, tc.instance)
			require.Len(t, announced, 1, "control: only the best path must be announced")
			require.Empty(t, withdrawn)

			rp.dispatchStructured(tc.down)

			announced, withdrawn = l3vpnSentRoutes(t, sink, tc.instance)
			require.Len(t, announced, 2, "the remaining path must be announced")
			require.Equal(t, announced[0], announced[1], "the remaining path must replace the same route")
			require.Empty(t, withdrawn, "a route that is still reachable must not be withdrawn")
			require.True(t, vrf.holds(prefix.String()))
		})
	}
}

// importDefaultIntoForkedVRF makes the VRF import the IPv4 routes of the default
// instance.
func importDefaultIntoForkedVRF(t *testing.T, rp *ribPlugin) {
	t.Helper()
	sections := forkedVRFSections(true)
	added := false
	for i := range sections {
		if sections[i].Root != ni.ConfigRoot {
			continue
		}
		var root map[string]map[string]map[string]map[string]any
		require.NoError(t, json.Unmarshal([]byte(sections[i].Data), &root))
		root[ni.ConfigRoot][ni.InstanceListKey][forkedVRFName]["import"] = map[string]any{
			"from": map[string]any{ni.DefaultName: map[string]any{"ipv4": true}},
		}
		data, err := json.Marshal(root)
		require.NoError(t, err)
		sections[i].Data = string(data)
		added = true
	}
	require.True(t, added, "the configuration must have a network section")
	cfg, hasCfg, err := parseRIBPluginConfigSections(unconfiguredPluginRIB(), sections)
	require.NoError(t, err)
	require.True(t, hasCfg)
	require.NoError(t, rp.installConfig(cfg))
}

// VALIDATES: when a customer session ends and the VRF falls back to a route that it
// imports from another instance, the VPN route of that customer is withdrawn.
// PREVENTS: the election after the purge from taking that route for a first best, for
// which there is nothing to withdraw. A route of another instance is not exported.
func TestL3VPNCustomerDownFallsBackToAnotherInstance(t *testing.T) {
	prefix := netip.MustParsePrefix("10.97.0.0/24")
	ce := netip.MustParseAddr("198.51.100.2")
	upstream := netip.MustParseAddr("192.0.2.10")
	vrf, client := newCountingEngine(t)
	sink := &recordingL3VPNUpdateSink{}
	rp := newForkedVRFPlugin(t, true, sink, vrf, client)
	importDefaultIntoForkedVRF(t, rp)
	// The upstream comes up first: a peer that comes up is sent every exported route again.
	rp.dispatchStructured(forkedPeerUp("", 10, upstream, false))
	rp.dispatchStructured(forkedPeerUp(forkedVRFName, 21, ce, false))
	rp.dispatchStructured(vrfLeakUpdateEvent(t, forkedVRFName, 21, 1, ce, ce, prefix))
	rp.dispatchStructured(vrfLeakUpdateEvent(t, "", 10, 2, upstream, upstream, prefix, l3vpnWorseMED...))
	announced, withdrawn := l3vpnSentRoutes(t, sink, "")
	require.Len(t, announced, 1, "control: the customer route must be announced to the other PEs")
	require.Empty(t, withdrawn, "control: the customer route must stay the best")

	rp.dispatchStructured(l3vpnPeerDown(forkedVRFName, 21, ce))

	require.True(t, vrf.holds(prefix.String()), "control: the VRF must use the route of the other instance")
	again, withdrawn := l3vpnSentRoutes(t, sink, "")
	require.Equal(t, announced, again, "a route of another instance must not be exported")
	require.Equal(t, announced, withdrawn, "the customer route must be withdrawn once")
}
