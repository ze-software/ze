// Design: docs/architecture/bgp/interface-event-reactions.md -- bgp-rib is told every address of this router
// Related: rib_self_nexthop.go -- setRouterAddresses, isSelfNextHop
// Related: rfc4271_self_nexthop_test.go -- the addresses that come from the sessions
// RFC: standards/rfc/short/rfc4271.md -- Section 5.1.3

package rib

import (
	"encoding/json"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	routerAddressVRF              = "addr-cust-a"
	routerAddressPlainVRF         = "addr-cust-b"
	routerAddressTable     uint32 = 1033
	routerAddressPlain     uint32 = 1034
	routerAddressPeerOwner        = 71
	routerAddressCEOwner          = 72
)

// routerAddressPeer is a connected internal peer. The session to it ends at
// 192.0.2.254, so the tested addresses are on interfaces that no session uses.
var routerAddressPeer = netip.MustParseAddr("192.0.2.10")

// stateRouterAddresses delivers the event in which the reactor states every
// interface address, as the text a bgp-rib gets inside the daemon and forked alike.
func stateRouterAddresses(rp *ribPlugin, instances string) {
	rp.dispatchText(`{"namespace":"bgp","event":"local-addresses","payload":{"instances":` + instances + `}}`)
}

// routerAddressLab is one bgp-rib with the default instance, a VRF that runs BGP
// and a VRF that does not. Every tested next hop is on a connected subnet, so a
// missing route is never one whose next hop did not resolve.
type routerAddressLab struct {
	rp                *ribPlugin
	main, vrf, plain  *locrib.RIB
	receipt           uint64
	connectedProtocol redistevents.ProtocolID
}

func newRouterAddressLab(t *testing.T) *routerAddressLab {
	t.Helper()
	tables := locrib.DefaultTables()
	lab := &routerAddressLab{connectedProtocol: redistevents.RegisterProtocol("connected")}
	var err error
	lab.main, err = tables.Table(ni.DefaultTableID)
	require.NoError(t, err)
	lab.vrf, err = tables.Table(routerAddressTable)
	require.NoError(t, err)
	lab.plain, err = tables.Table(routerAddressPlain)
	require.NoError(t, err)

	connect := func(loc *locrib.RIB, subnet string) {
		prefix := netip.MustParsePrefix(subnet)
		fam := family.IPv4Unicast
		if prefix.Addr().Is6() {
			fam = family.IPv6Unicast
		}
		loc.Insert(fam, prefix, locrib.Path{Source: lab.connectedProtocol, Interface: "uplink"})
		t.Cleanup(func() { loc.Remove(fam, prefix, lab.connectedProtocol, 0) })
	}
	connect(lab.main, "192.0.2.0/24")
	connect(lab.main, "198.51.100.0/24")
	connect(lab.main, "2001:db8:ffff::/64")
	connect(lab.vrf, "203.0.113.0/24")

	lab.rp = setupTestL3VPNPlugin(t, buildL3VPNTestSections(false, map[string]l3vpnTestVRFSpec{
		routerAddressVRF:      {tableID: routerAddressTable, hasBGP: true, rd: "65000:33", imp: []string{"65000:330"}, exp: []string{"65000:331"}},
		routerAddressPlainVRF: {tableID: routerAddressPlain, rd: "65000:34", imp: []string{"65000:330"}, exp: []string{"65000:341"}},
	}), &fakeL3VPNMPLSClient{}, &recordingL3VPNUpdateSink{})
	return lab
}

// sendVPN delivers a VPN route of the peer that both VRFs import.
func (lab *routerAddressLab) sendVPN(t *testing.T, prefix, nextHop string) {
	t.Helper()
	lab.receipt++
	event := vpnUpdateEvent(t, routerAddressPeerOwner, lab.receipt, routerAddressPeer, netip.MustParseAddr(nextHop),
		"65000:33", 100, netip.MustParsePrefix(prefix), 100, []string{"65000:330"})
	event.LocalAddress = "192.0.2.254"
	lab.rp.dispatchStructured(event)
}

// sendIPv6 delivers an IPv6 unicast route of the peer.
func (lab *routerAddressLab) sendIPv6(t *testing.T, prefix, nextHop string) {
	t.Helper()
	lab.receipt++
	hop := netip.MustParseAddr(nextHop).As16()
	wire := encodeCIDRNLRI(netip.MustParsePrefix(prefix))
	reach := append([]byte{0, 2, 1, 16}, hop[:]...)
	reach = append(reach, 0)
	reach = append(reach, wire...)
	attrs := []byte{
		0x40, 0x01, 0x01, 0x00, // ORIGIN IGP
		0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xfd, 0xe9, // AS_PATH [65001]
		0x40, 0x05, 0x04, 0x00, 0x00, 0x00, 0x64, // LOCAL_PREF 100
		0x80, 0x0e, byte(len(reach)),
	}
	attrs = append(attrs, reach...)
	body := append([]byte{0, 0, byte(len(attrs) >> 8), byte(len(attrs))}, attrs...)
	contextID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	update := wireu.NewWireUpdate(body, contextID)
	update.SetSourceOwner(routerAddressPeerOwner)
	update.SetSourceReceipt(lab.receipt)
	attributes, err := update.Attrs()
	require.NoError(t, err)
	lab.rp.dispatchStructured(&rpc.StructuredEvent{
		EventType: rpc.EventKindUpdate, PeerOwner: routerAddressPeerOwner, ConnectionID: 60 + routerAddressPeerOwner,
		PeerAddress: routerAddressPeer.String(), LocalAddress: "192.0.2.254",
		PeerAS: rpc.RemoteASOf(65001), LocalAS: 65000, SourceReceipt: lab.receipt, RemoteRouterID: 0x03030303,
		RawMessage: &bgptypes.RawMessage{
			Type: msgtype.TypeUPDATE, MessageID: lab.receipt, SourceOwner: routerAddressPeerOwner,
			RawBytes: body, WireUpdate: update, AttrsWire: attributes,
		},
	})
}

// has reports whether loc selected a route to prefix.
func (lab *routerAddressLab) has(loc *locrib.RIB, prefix string) bool {
	parsed := netip.MustParsePrefix(prefix)
	fam := family.IPv4Unicast
	if parsed.Addr().Is6() {
		fam = family.IPv6Unicast
	}
	_, found := loc.Best(fam, parsed)
	return found
}

// TestRFC4271RouterAddressNextHopIsNotElected states the interface addresses and
// then sends routes that name them, and others that do not.
//
// VALIDATES: RFC 4271 Section 5.1.3 for a next hop that is an address of this router
// on an interface no BGP session uses: a VPN-IPv4 and a VPN-IPv6 route enter no VRF,
// with a bgp block and without one, an IPv6 unicast route enters no table, and a
// route of a customer inside a VRF is judged with the addresses of that VRF.
// PREVENTS: an own route that comes back from a route reflector with such a next hop
// and no ORIGINATOR_ID of ours, and that enters its source VRF (RFC 7611 Section 2.1).
//
// The routes of the connected peer and of a remote PE are the other half. The remote
// PE has 198.51.100.7, which is also the address of the interface of the customer in
// the VRF. That next hop is in the default instance, so its route stays valid.
// MUTATION: refreshSelfNextHopsLocked leaves routerAddresses out of the set.
func TestRFC4271RouterAddressNextHopIsNotElected(t *testing.T) {
	lab := newRouterAddressLab(t)
	stateRouterAddresses(lab.rp, `[{"addresses":["192.0.2.254","198.51.100.1","2001:db8:ffff::1"]},`+
		`{"network-instance":"`+routerAddressVRF+`","addresses":["203.0.113.1","198.51.100.7"]}]`)

	for _, tc := range []struct {
		name, own, connected, remote string
		ownHop, connectedHop         string
	}{
		{"vpn-ipv4", "10.133.1.0/24", "10.133.2.0/24", "10.133.3.0/24", "198.51.100.1", "192.0.2.10"},
		{"vpn-ipv6", "2001:db8:1331::/48", "2001:db8:1332::/48", "2001:db8:1333::/48", "2001:db8:ffff::1", "2001:db8:ffff::10"},
		{"vpn-ipv6 mapped", "2001:db8:1334::/48", "2001:db8:1335::/48", "2001:db8:1336::/48", "198.51.100.1", "192.0.2.10"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lab.sendVPN(t, tc.own, tc.ownHop)
			lab.sendVPN(t, tc.connected, tc.connectedHop)
			lab.sendVPN(t, tc.remote, "198.51.100.7")
			for vrf, loc := range map[string]*locrib.RIB{routerAddressVRF: lab.vrf, routerAddressPlainVRF: lab.plain} {
				assert.True(t, lab.has(loc, tc.connected), "%s: a connected peer whose address is not ours stays valid", vrf)
				assert.True(t, lab.has(loc, tc.remote), "%s: an address of a VRF is not ours in the default instance", vrf)
				assert.False(t, lab.has(loc, tc.own), "%s: a route with this router as its next hop is not installed", vrf)
			}
		})
	}
	t.Run("ipv6 unicast", func(t *testing.T) {
		lab.sendIPv6(t, "2001:db8:1337::/48", "2001:db8:ffff::1")
		lab.sendIPv6(t, "2001:db8:1338::/48", "2001:db8:ffff::10")
		assert.True(t, lab.has(lab.main, "2001:db8:1338::/48"), "a next hop that is not ours stays valid")
		assert.False(t, lab.has(lab.main, "2001:db8:1337::/48"), "a route with this router as its next hop is not installed")
	})
	t.Run("inside a VRF", func(t *testing.T) {
		customer := netip.MustParseAddr("203.0.113.2")
		for _, route := range []struct{ prefix, nextHop string }{{"10.133.8.0/24", "203.0.113.1"}, {"10.133.9.0/24", "203.0.113.2"}} {
			lab.receipt++
			lab.rp.dispatchStructured(vrfLeakUpdateEvent(t, routerAddressVRF, routerAddressCEOwner, lab.receipt,
				customer, netip.MustParseAddr(route.nextHop), netip.MustParsePrefix(route.prefix)))
		}
		assert.True(t, lab.has(lab.vrf, "10.133.9.0/24"), "the customer's own address stays valid")
		assert.False(t, lab.has(lab.vrf, "10.133.8.0/24"), "a route with this router as its next hop is not installed")
	})
}

// TestRFC4271RouterAddressChangeElectsAgain sends the routes first. The address they
// name then arrives on this router, and leaves it.
//
// VALIDATES: an address that arrives after the route takes the route out of each
// table, and one that leaves gives it back, with no UPDATE of the peer in between.
// PREVENTS: a route that stays elected, or stays refused, by the addresses this
// router had when the route came.
// MUTATION: setRouterAddresses stores the addresses and wakes no election.
func TestRFC4271RouterAddressChangeElectsAgain(t *testing.T) {
	lab := newRouterAddressLab(t)
	lab.sendVPN(t, "10.134.1.0/24", "198.51.100.1")
	lab.sendVPN(t, "2001:db8:1341::/48", "2001:db8:ffff::1")
	lab.sendIPv6(t, "2001:db8:1342::/48", "2001:db8:ffff::1")
	lab.sendVPN(t, "10.134.9.0/24", "192.0.2.10")

	selected := func() (routes int) {
		for _, loc := range []*locrib.RIB{lab.vrf, lab.plain} {
			for _, prefix := range []string{"10.134.1.0/24", "2001:db8:1341::/48"} {
				if lab.has(loc, prefix) {
					routes++
				}
			}
		}
		if lab.has(lab.main, "2001:db8:1342::/48") {
			routes++
		}
		return routes
	}
	require.Equal(t, 5, selected(), "before the address is ours every route is valid")

	stateRouterAddresses(lab.rp, `[{"addresses":["192.0.2.254","198.51.100.1","2001:db8:ffff::1"]}]`)
	require.Eventually(t, func() bool { return selected() == 0 }, 5*time.Second, 5*time.Millisecond,
		"the address arrived: no table keeps a route that names it")
	assert.True(t, lab.has(lab.vrf, "10.134.9.0/24"), "a route with another next hop is left alone")

	stateRouterAddresses(lab.rp, `[{"addresses":["192.0.2.254"]}]`)
	require.Eventually(t, func() bool { return selected() == 5 }, 5*time.Second, 5*time.Millisecond,
		"the address left: every route is valid again")
}

// TestRouterAddressOwesAForkedElection gives the addresses to a RIB that runs in a
// process of its own, where no routing change is heard and the poll of the engine
// starts the elections.
//
// VALIDATES: a changed address owes one election to the next answered poll, the same
// addresses again owe none, and the address of an interface outlives the session.
// PREVENTS: a forked RIB that keeps a route elected before the address was ours.
// MUTATION: setRouterAddresses leaves retryOwed alone.
func TestRouterAddressOwesAForkedElection(t *testing.T) {
	r := newTestRIBManager(t)
	r.forkRIB = &remoteRIB{}
	rp := newRIBPlugin(t.Context(), nil, false)
	rp.ribs[""] = r
	own := netip.MustParseAddr("198.51.100.1")

	stateRouterAddresses(rp, `[{"addresses":["::ffff:198.51.100.1","203.0.113.1","192.0.2.254"]}]`)
	assert.True(t, r.forkRIB.retryOwed, "the next poll elects the stored routes again")
	assert.True(t, isSelfNextHop(r.selfNextHops.Load(), own))
	assert.False(t, isSelfNextHop(r.selfNextHops.Load(), netip.MustParseAddr("198.51.100.2")))

	r.forkRIB.retryOwed = false
	stateRouterAddresses(rp, `[{"addresses":["192.0.2.254","198.51.100.1","203.0.113.1"]}]`)
	assert.False(t, r.forkRIB.retryOwed, "the same addresses in another order change nothing")

	r.peerMu.Lock()
	r.peerMeta[1] = &peerMetadata{LocalAddress: own}
	r.refreshSelfNextHopsLocked()
	delete(r.peerMeta, 1)
	r.refreshSelfNextHopsLocked()
	r.peerMu.Unlock()
	assert.True(t, isSelfNextHop(r.selfNextHops.Load(), own), "the session ended and the interface still has the address")
}

// TestSelfNextHopLookupDoesNotAllocate asks the question of each received route on a
// router with many addresses.
//
// VALIDATES: the lookup allocates nothing, for an address that is ours and another.
// PREVENTS: an allocation for each candidate of each election.
func TestSelfNextHopLookupDoesNotAllocate(t *testing.T) {
	addresses := make([]netip.Addr, 0, 1000)
	for address := netip.MustParseAddr("10.0.0.1"); len(addresses) < cap(addresses); address = address.Next() {
		addresses = append(addresses, address)
	}
	own, other := addresses[len(addresses)-1], netip.MustParseAddr("2001:db8::1")
	found := 0
	allocations := testing.AllocsPerRun(100, func() {
		if isSelfNextHop(&addresses, own) {
			found++
		}
		if isSelfNextHop(&addresses, other) {
			found--
		}
	})
	assert.Zero(t, allocations)
	assert.Positive(t, found)
}

// TestUnchangedSessionKeepsSelfNextHops delivers the metadata that every UPDATE of the
// JSON rail carries, first with the same local address and then with another one.
//
// VALIDATES: an UPDATE of a session whose local address is known leaves the set alone,
// and one with another local address builds it again.
// PREVENTS: a sort of every address of the router for each received UPDATE.
// MUTATION: updatePeerMetadata refreshes the set without the comparison.
func TestUnchangedSessionKeepsSelfNextHops(t *testing.T) {
	r := newTestRIBManager(t)
	peerAddr := netip.MustParseAddr("192.0.2.10")
	update := func(local string) {
		peer, err := json.Marshal(PeerInfoJSON{
			Remote: PeerRemoteInfo{Address: peerAddr.String(), AS: 65001},
			Local:  &PeerLocalInfo{Address: local, AS: 65000},
		})
		require.NoError(t, err)
		r.peerMu.Lock()
		defer r.peerMu.Unlock()
		r.updatePeerMetadata(&Event{PeerOwner: 1, Peer: peer}, peerAddr, 65001)
	}

	update("192.0.2.254")
	built := r.selfNextHops.Load()
	require.True(t, isSelfNextHop(built, netip.MustParseAddr("192.0.2.254")))
	update("192.0.2.254")
	assert.Same(t, built, r.selfNextHops.Load(), "the same session does not build the set again")

	update("192.0.2.253")
	assert.True(t, isSelfNextHop(r.selfNextHops.Load(), netip.MustParseAddr("192.0.2.253")))
	assert.False(t, isSelfNextHop(r.selfNextHops.Load(), netip.MustParseAddr("192.0.2.254")))
}

// TestSelfNextHopExclusionIsLoggedOnce elects the same excluded routes again, one that
// is keyed by its prefix and one that is keyed by its NLRI.
//
// VALIDATES: a path that stays excluded for an own next hop is logged once, and is
// logged again when it was withdrawn and came back.
// PREVENTS: one warning for each excluded path at each election, when one changed
// address elects every stored route.
// MUTATION: candidateAdmittedWithSelf logs each path that it refuses.
func TestSelfNextHopExclusionIsLoggedOnce(t *testing.T) {
	logs := captureRIBLogs(t)
	logged := func() int { return logs.count(t, "WARN", codeDoctorBGPNextHopSelfExcluded) }

	t.Run("prefix", func(t *testing.T) {
		r, _ := selfNextHopRIB(t, netip.MustParseAddr("192.168.1.1"), "192.0.2.30")
		prefix := ipv4Prefix(24, 10, 135, 0)
		elect := func() {
			_, changed := r.checkBestPathChange(family.IPv4Unicast, prefix, false, nil)
			require.False(t, changed)
		}
		before := logged()
		r.bgpPeers[1].Insert(family.IPv4Unicast, makeAttrBytes(netip.MustParseAddr(selfAddr).As4()), prefix)
		elect()
		require.Equal(t, before+1, logged(), "the first election says why the route is not used")
		elect()
		require.Equal(t, before+1, logged(), "a second election has nothing new to say")

		r.bgpPeers[1].Remove(family.IPv4Unicast, prefix)
		elect()
		r.bgpPeers[1].Insert(family.IPv4Unicast, makeAttrBytes(netip.MustParseAddr(selfAddr).As4()), prefix)
		elect()
		require.Equal(t, before+2, logged(), "the route went away and came back")
	})
	t.Run("route key", func(t *testing.T) {
		lab := newRouterAddressLab(t)
		before := logged()
		lab.sendVPN(t, "10.135.1.0/24", "192.0.2.254")
		mgr, found := lab.rp.ribForInstance("")
		require.True(t, found)
		mgr.reselectAIGPRoutes()
		mgr.reselectAIGPRoutes()
		require.Equal(t, before+1, logged(), "later elections have nothing new to say")
	})
}

// TestRouterAddressesOutliveAnEventWithoutTheirInstance sends an event while a reload has
// red removed. Red then comes back, as it does when that reload is refused, and no other
// event names it.
//
// VALIDATES: an instance that an event does not name keeps the addresses last stated, for
// a RIB that is made again and for one that runs.
// PREVENTS: a VRF that elects routes through its own addresses after a refused reload.
// MUTATION: handleLocalAddresses replaces the whole map.
func TestRouterAddressesOutliveAnEventWithoutTheirInstance(t *testing.T) {
	const (
		tableRed    = uint32(1035)
		tableBlue   = uint32(1036)
		onlyDefault = `[{"addresses":["198.51.113.9"]}]`
	)
	valid, own := netip.MustParsePrefix("10.136.1.0/24"), netip.MustParsePrefix("10.136.2.0/24")
	later := netip.MustParsePrefix("10.136.3.0/24")
	_ = leakChainTables(t, valid, tableRed, tableBlue) // Gives red and the default instance a connected route.
	both := leakChainSections(tableRed, tableBlue)
	rp := setupTestVRFLeakPlugin(t, both)
	tx := rp.newConfigTx()

	stateRouterAddresses(rp, `[{"addresses":["198.51.113.9"]},{"network-instance":"red","addresses":["198.51.114.9"]}]`)
	without := append(vrfLeakSections(map[string]uint32{"blue": tableBlue}, nil, nil, nil),
		sdk.ConfigSection{Root: instanceRootBGP, NetworkInstance: "red", Table: tableRed, Data: "{}"})
	require.NoError(t, tx.Verify(without))
	require.NoError(t, tx.Apply())
	_, exists := rp.ribForInstance("red")
	require.False(t, exists, "control: red must be removed")
	stateRouterAddresses(rp, onlyDefault)
	require.NoError(t, tx.Verify(both))
	require.NoError(t, tx.Apply())

	customer := netip.MustParseAddr("192.0.2.31")
	rp.dispatchStructured(forkedPeerUp("red", 2, customer, false))
	red, err := locrib.DefaultTables().Table(tableRed)
	require.NoError(t, err)
	receipt := uint64(0)
	selected := func(prefix netip.Prefix, nextHop string) bool {
		receipt++
		rp.dispatchStructured(vrfLeakUpdateEvent(t, "red", 2, receipt, customer, netip.MustParseAddr(nextHop), prefix))
		_, found := red.Best(family.IPv4Unicast, prefix)
		return found
	}
	require.True(t, selected(valid, "198.51.114.1"), "control: a next hop that is not ours is valid")
	assert.False(t, selected(own, "198.51.114.9"), "red came back with the addresses it had")
	stateRouterAddresses(rp, onlyDefault)
	assert.False(t, selected(later, "198.51.114.9"), "an event that does not name red changes nothing in red")
}

// TestRouteOfAnotherInstanceMayNameASessionAddress gives a customer session in a VRF the
// address that another router has in the default instance.
//
// VALIDATES: a VPN route that a VRF imports by route target, and a route that it imports
// from the default instance, are elected although their next hop is the local address of a
// session in that VRF. The next hop is in the default instance, where it is not ours. A
// route whose next hop is ours in the default instance stays out of the VRF.
// PREVENTS: a VRF that loses every route of a remote PE, because a customer link uses the
// address of its loopback.
// MUTATION: compare the next hop with selfNextHops in gatherVPNImportedCandidatesLocked,
// or in gatherLeakedCandidatesLocked.
func TestRouteOfAnotherInstanceMayNameASessionAddress(t *testing.T) {
	t.Run("imported by route target", func(t *testing.T) {
		lab := newRouterAddressLab(t)
		stateRouterAddresses(lab.rp, `[{"addresses":["192.0.2.254","198.51.100.1"]}]`)
		session := vrfLeakUpdateEvent(t, routerAddressVRF, routerAddressCEOwner, 1, netip.MustParseAddr("203.0.113.2"),
			netip.MustParseAddr("203.0.113.2"), netip.MustParsePrefix("10.137.9.0/24"))
		session.LocalAddress = "198.51.100.7"
		lab.rp.dispatchStructured(session)
		require.True(t, lab.has(lab.vrf, "10.137.9.0/24"), "control: the customer session has its route")

		lab.sendVPN(t, "10.137.1.0/24", "198.51.100.7")
		lab.sendVPN(t, "10.137.2.0/24", "198.51.100.1")
		assert.True(t, lab.has(lab.vrf, "10.137.1.0/24"), "the next hop is a remote PE in the default instance")
		assert.False(t, lab.has(lab.vrf, "10.137.2.0/24"), "the default instance refused its own address")
	})
	t.Run("imported from the default instance", func(t *testing.T) {
		const (
			tableRed  = uint32(1037)
			tableBlue = uint32(1038)
		)
		leaked, refused := netip.MustParsePrefix("10.138.1.0/24"), netip.MustParsePrefix("10.138.2.0/24")
		nextHopTable := leakChainTables(t, leaked, tableRed, tableBlue)
		rp := setupTestVRFLeakPlugin(t, leakChainSections(tableRed, tableBlue))
		stateRouterAddresses(rp, `[{"addresses":["198.51.113.9"]}]`)
		red, err := locrib.DefaultTables().Table(tableRed)
		require.NoError(t, err)

		upstream, customer := netip.MustParseAddr("192.0.2.30"), netip.MustParseAddr("192.0.2.31")
		rp.dispatchStructured(forkedPeerUp("", 1, upstream, false))
		rp.dispatchStructured(forkedPeerUp("red", 2, customer, false))
		local := netip.MustParsePrefix("10.138.9.0/24")
		session := vrfLeakUpdateEvent(t, "red", 2, 1, customer, netip.MustParseAddr("198.51.114.1"), local)
		session.LocalAddress = "198.51.113.1"
		rp.dispatchStructured(session)
		_, found := red.Best(family.IPv4Unicast, local)
		require.True(t, found, "control: the customer session has its route")

		rp.dispatchStructured(vrfLeakUpdateEvent(t, "", 1, 1, upstream, netip.MustParseAddr("198.51.113.1"), leaked))
		rp.dispatchStructured(vrfLeakUpdateEvent(t, "", 1, 2, upstream, netip.MustParseAddr("198.51.113.9"), refused))
		from, found := nextHopTable(tableRed)
		assert.True(t, found, "the next hop is another router in the default instance")
		assert.Equal(t, ni.DefaultTableID, from)
		_, found = red.Best(family.IPv4Unicast, refused)
		assert.False(t, found, "the default instance refused its own address")
	})
}
