package rib

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net/netip"
	"runtime"
	"runtime/debug"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func flowValidationPath(kind byte, asns ...uint32) []byte {
	if len(asns) == 0 {
		return nil
	}
	path := []byte{kind, byte(len(asns))}
	for _, asn := range asns {
		path = binary.BigEndian.AppendUint32(path, asn)
	}
	return path
}

func flowValidationAttrs(path []byte, originator netip.Addr, med uint32, communities []byte) []byte {
	attrs := []byte{0x40, 1, 1, 0, 0x40, 2, byte(len(path))}
	attrs = append(attrs, path...)
	attrs = append(attrs, 0x80, 4, 4)
	attrs = binary.BigEndian.AppendUint32(attrs, med)
	if originator.IsValid() {
		attrs = append(attrs, 0x80, 9, 4)
		id := originator.As4()
		attrs = append(attrs, id[:]...)
	}
	if communities != nil {
		attrs = append(attrs, 0xc0, 16, byte(len(communities)))
		attrs = append(attrs, communities...)
	}
	return attrs
}

// flowValidationReceive drives the structured UPDATE entrypoint with the same
// generation and peer metadata the reactor supplies. The caller MUST pass its
// original literal fixture owner; the same scalar names its source receipt.
// The SDK-backed validation fixture acquires a real source lease before storage.
// No helper writes RIB state.
func flowValidationReceive(t *testing.T, r *RIBManager, peerOwner uint64, peer netip.Addr, peerAS uint32, id uint64, fam family.Family, raw, attrs []byte, withdraw bool) *rpc.StructuredEvent {
	t.Helper()
	return flowValidationReceiveNextHop(t, r, peerOwner, peer, peerAS, id, fam, raw, attrs, withdraw, nil)
}

// flowValidationReceiveNextHop is flowValidationReceive with flowNextHop as a
// FlowSpec UPDATE's MP_REACH next hop, the redirect-to-IP target.
func flowValidationReceiveNextHop(t *testing.T, r *RIBManager, peerOwner uint64, peer netip.Addr, peerAS uint32, id uint64, fam family.Family, raw, attrs []byte, withdraw bool, flowNextHop []byte) *rpc.StructuredEvent {
	t.Helper()
	return flowValidationReceiveLocalAS(t, r, peerOwner, peer, peerAS, 65000, id, fam, raw, attrs, withdraw, flowNextHop)
}

// flowValidationReceiveLocalAS is flowValidationReceiveNextHop with the
// session's local AS stated, zero for a session whose local AS is unknown.
func flowValidationReceiveLocalAS(t *testing.T, r *RIBManager, peerOwner uint64, peer netip.Addr, peerAS, localAS uint32, id uint64, fam family.Family, raw, attrs []byte, withdraw bool, flowNextHop []byte) *rpc.StructuredEvent {
	t.Helper()
	attrs = bytes.Clone(attrs)
	mp := []byte{byte(fam.AFI >> 8), byte(fam.AFI), byte(fam.SAFI)}
	code := byte(15)
	if !withdraw {
		code = 14
		nextHop := flowNextHop
		if !ribevents.IsFlowSpec(fam) {
			nextHop = []byte{192, 0, 2, 254}
			if fam.AFI == family.AFIIPv6 {
				addr := netip.MustParseAddr("2001:db8::ffff").As16()
				nextHop = addr[:]
			}
			if fam.SAFI == family.SAFIVPN {
				nextHop = append(make([]byte, 8), nextHop...)
			}
		}
		mp = append(mp, byte(len(nextHop)))
		mp = append(mp, nextHop...)
		mp = append(mp, 0)
	}
	mp = append(mp, raw...)
	attrs = append(attrs, 0x80, code, byte(len(mp)))
	attrs = append(attrs, mp...)
	body := []byte{0, 0, byte(len(attrs) >> 8), byte(len(attrs))}
	body = append(body, attrs...)
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	if err != nil {
		t.Fatal(err)
	}
	wu := wireu.NewWireUpdate(body, ctxID)
	wu.SetSourceOwner(peerOwner)
	wu.SetSourceReceipt(peerOwner)
	aw, err := wu.Attrs()
	if err != nil {
		t.Fatal(err)
	}
	event := &rpc.StructuredEvent{ConnectionID: 41,
		EventType: rpc.EventKindUpdate, PeerOwner: peerOwner, PeerAddress: peer.String(), PeerAS: rpc.RemoteASOf(peerAS), LocalAS: localAS,
		SourceReceipt: peerOwner,
		// A shared BGP Identifier must never substitute for source transport IP.
		RemoteRouterID: 0x01010101,
		RawMessage:     &bgptypes.RawMessage{Type: msgtype.TypeUPDATE, MessageID: id, SourceOwner: peerOwner, SourceReceipt: peerOwner, RawBytes: body, WireUpdate: wu, AttrsWire: aw},
	}
	flowValidationHandle(t, r, event)
	return event
}

// flowValidationReceiveBound is the failure deadline of one received UPDATE,
// never a success condition. The handler waits on nothing outside this
// process: every engine call it makes is answered by the in-process fixture,
// so a receive still running after this bound is wedged, not slow.
const flowValidationReceiveBound = 30 * time.Second

// flowValidationHandle delivers one received UPDATE on a goroutine of its own
// and fails the test when the handler panics or does not return within the
// bound. A producer that panics while it holds peerMu or flowSpecMu without a
// deferred unlock (checkRouteBestChange, reconcileFlowSpecs) leaves the lock
// held, and the handler's deferred failSourceProcessed then blocks on
// peerMu.Lock in the same goroutine: called directly, that wedge holds the test
// until the package timeout instead of failing it. The test goroutine reads no
// RIB state until the handler returned, so every assertion after it sees what a
// direct call leaves.
func flowValidationHandle(t *testing.T, r *RIBManager, event *rpc.StructuredEvent) {
	t.Helper()
	returned := make(chan string, 1)
	go func() {
		defer func() {
			if cause := recover(); cause != nil {
				returned <- fmt.Sprintf("panicked: %v\n%s", cause, debug.Stack())
				return
			}
			returned <- ""
		}()
		r.handleReceivedStructured(event)
	}()
	var messageID uint64
	if msg, ok := event.RawMessage.(*bgptypes.RawMessage); ok {
		if msg != nil {
			messageID = msg.MessageID
		}
	}
	bound := time.NewTimer(flowValidationReceiveBound)
	defer bound.Stop()
	select {
	case failure := <-returned:
		if failure != "" {
			t.Fatalf("receiving UPDATE %d from %s %s", messageID, event.PeerAddress, failure)
		}
	case <-bound.C:
		stacks := make([]byte, 1<<20)
		stacks = stacks[:runtime.Stack(stacks, true)]
		t.Fatalf("receiving UPDATE %d from %s did not return within %s: the handler is wedged, usually on a lock a panic left held\n%s",
			messageID, event.PeerAddress, flowValidationReceiveBound, stacks)
	}
}

// flowValidationReceiveBody supplies the original complete UPDATE body, including
// ADD-PATH framing. The caller MUST pass its literal original fixture owner;
// the SDK lease fixture acquires that owner's receipt before storage.
func flowValidationReceiveBody(t *testing.T, r *RIBManager, peerOwner uint64, peer netip.Addr, ctxID bgpctx.ContextID, body []byte) {
	t.Helper()
	wu := wireu.NewWireUpdate(body, ctxID)
	wu.SetSourceOwner(peerOwner)
	wu.SetSourceReceipt(peerOwner)
	attrs, err := wu.Attrs()
	if err != nil {
		t.Fatal(err)
	}
	flowValidationHandle(t, r, &rpc.StructuredEvent{ConnectionID: 41,
		EventType:     rpc.EventKindUpdate,
		PeerOwner:     peerOwner,
		PeerAddress:   peer.String(),
		PeerAS:        rpc.RemoteASOf(65001),
		LocalAS:       65000,
		SourceReceipt: peerOwner,
		RawMessage: &bgptypes.RawMessage{
			Type:          msgtype.TypeUPDATE,
			SourceOwner:   peerOwner,
			SourceReceipt: peerOwner,
			RawBytes:      body,
			WireUpdate:    wu,
			AttrsWire:     attrs,
		},
	})
}

func flowValidationFixture(t *testing.T) (*RIBManager, *testEventBus) {
	t.Helper()
	bus := newTestEventBus()
	SetEventBus(bus)
	r, _ := sourceLeaseTestRIBWithForwarding(t, true, false)
	ribevents.RegisterFlowSpecLookup(r.flowSpecEligible, r.flowSpecPresent, r.flowSpecPath, r.flowSpecRoutes)
	t.Cleanup(func() {
		ribevents.RegisterFlowSpecLookup(nil, nil, nil, nil)
	})
	ribevents.ValidationChange.Subscribe(bus, r.validationChanged)
	ribevents.ReplayRequest.Subscribe(bus, r.replayBestPaths)
	return r, bus
}

func flowValidationEvents(bus *testEventBus) []*ribevents.FlowSpecChange {
	bus.mu.Lock()
	defer bus.mu.Unlock()
	var result []*ribevents.FlowSpecChange
	for _, event := range bus.events {
		if change, ok := event.Payload.(*ribevents.FlowSpecChange); ok {
			result = append(result, change)
		}
	}
	return result
}

// Observe authorization at the selected-rule event and candidate entrypoint.
// RFC requirement: RFC8955-6-1 positive -- received rules with a matching covering unicast originator, or the RFC 9117 local-controller alternative, become selected installs.
// RFC requirement: RFC8955-6-1 negative -- missing destinations, missing unicast, foreign originators and foreign more-specific routes remain retained but cannot become candidates or installs.
// RFC requirement: RFC9117-4.1-1 positive -- a rule whose ORIGINATOR_ID matches the covering unicast route's (b.1), or whose AS_PATH is empty or confederation-only (b.2), becomes a selected install.
// RFC requirement: RFC9117-4.1-1 negative -- a rule with a non-empty AS_SEQUENCE path whose originator differs from the covering unicast route's (another transport, or an ORIGINATOR_ID the unicast route lacks) cannot become a candidate or install.
// RFC requirement: RFC9117-4.2-1 positive -- an eBGP rule from a route-server peer (peer ASN 65100) whose leftmost AS_SEQUENCE ASN 65001 equals the covering unicast route's becomes a selected install.
// RFC requirement: RFC9117-4.2-1 negative -- an eBGP rule whose leftmost ASN (65002) differs from the covering unicast route's, or whose path is only an AS_SET, cannot become a candidate or install.
// Stored but infeasible UPDATEs remain available for later recovery.
func TestFlowSpecAuthorizationFromReceivedUpdates(t *testing.T) {
	unicastPeer := netip.MustParseAddr("192.0.2.1")
	otherPeer := netip.MustParseAddr("192.0.2.2")
	originator := netip.MustParseAddr("203.0.113.1")
	sequence := flowValidationPath(2, 65001)
	drop := []byte{0x80, 6, 0, 0, 0, 0, 0, 0}
	for _, tc := range []struct {
		name        string
		peer        netip.Addr
		peerOwner   uint64
		peerAS      uint32
		path        []byte
		uniOrigin   netip.Addr
		flowOrigin  netip.Addr
		destination bool
		unicast     bool
		specificAS  uint32
		want        bool
	}{
		{name: "external authorized through route server", peer: unicastPeer, peerOwner: 1, peerAS: 65100, path: sequence, destination: true, unicast: true, want: true},
		{name: "destination required", peer: unicastPeer, peerOwner: 1, peerAS: 65001, path: sequence, unicast: true},
		{name: "covering unicast required", peer: unicastPeer, peerOwner: 1, peerAS: 65001, path: sequence, destination: true},
		{name: "same router ID different transport", peer: otherPeer, peerOwner: 2, peerAS: 65001, path: sequence, destination: true, unicast: true},
		{name: "matching originator IDs", peer: otherPeer, peerOwner: 2, peerAS: 65001, path: sequence, uniOrigin: originator, flowOrigin: originator, destination: true, unicast: true, want: true},
		{name: "originator ID differs from transport", peer: unicastPeer, peerOwner: 1, peerAS: 65001, path: sequence, flowOrigin: originator, destination: true, unicast: true},
		{name: "local controller empty path", peer: otherPeer, peerOwner: 2, peerAS: 65000, destination: true, unicast: true, want: true},
		{name: "confederation controller", peer: otherPeer, peerOwner: 2, peerAS: 65002, path: flowValidationPath(3, 65002), destination: true, unicast: true, want: true},
		{name: "confederation SET controller", peer: otherPeer, peerOwner: 2, peerAS: 65002, path: flowValidationPath(4, 65002), destination: true, unicast: true, want: true},
		{name: "external first AS mismatch", peer: unicastPeer, peerOwner: 1, peerAS: 65100, path: flowValidationPath(2, 65002), destination: true, unicast: true},
		{name: "AS SET is not leftmost sequence", peer: unicastPeer, peerOwner: 1, peerAS: 65001, path: flowValidationPath(1, 65001), destination: true, unicast: true},
		{name: "more specific foreign AS", peer: unicastPeer, peerOwner: 1, peerAS: 65001, path: sequence, destination: true, unicast: true, specificAS: 65002},
		{name: "more specific same AS", peer: unicastPeer, peerOwner: 1, peerAS: 65001, path: sequence, destination: true, unicast: true, specificAS: 65001, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, bus := flowValidationFixture(t)
			if tc.unicast {
				flowValidationReceive(t, r, 1, unicastPeer, 65001, 1, family.IPv4Unicast, []byte{8, 10}, flowValidationAttrs(sequence, tc.uniOrigin, 0, nil), false)
			}
			if tc.specificAS != 0 {
				flowValidationReceive(t, r, 2, otherPeer, tc.specificAS, 2, family.IPv4Unicast, []byte{24, 10, 1, 1}, flowValidationAttrs(flowValidationPath(2, tc.specificAS), netip.Addr{}, 0, nil), false)
			}
			raw := []byte{3, 3, 0x81, 6}
			if tc.destination {
				raw = flowspecNLRI(16, 10, 1)
			}
			flowValidationReceive(t, r, tc.peerOwner, tc.peer, tc.peerAS, 3, flowspecFamily, raw, flowValidationAttrs(tc.path, tc.flowOrigin, 100, drop), false)
			key := ribevents.ValidationRoute{ConnectionID: 41, PeerOwner: tc.peerOwner, Peer: tc.peer, Family: flowspecFamily, NLRI: string(raw)}
			if got := ribevents.RouteEligible(key, 3); got != tc.want {
				t.Fatalf("eligibility = %v, want %v", got, tc.want)
			}
			if !ribevents.RoutePresent(key) {
				t.Fatal("authorization discarded the received route")
			}
			if got := len(gatherCandidatesHeld(t, r, flowspecFamily, raw, false)) != 0; got != tc.want {
				t.Fatalf("candidate availability = %v, want %v", got, tc.want)
			}
			events := flowValidationEvents(bus)
			if !tc.want {
				if len(events) != 0 {
					t.Fatalf("infeasible rule installed: %+v", events)
				}
				return
			}
			if len(events) != 1 || events[0].Withdraw || !bytes.Equal(events[0].NLRI, raw) || !bytes.Equal(events[0].ExtendedCommunities, drop) {
				t.Fatalf("selected event = %+v", events)
			}
			if ribevents.RouteEligible(key, 2) {
				t.Fatal("older generation authorized over current UPDATE")
			}
		})
	}
}

// RFC requirement: RFC8955-6-3 positive -- received unicast changes and validation recovery reinstall a retained rule without another FlowSpec UPDATE.
// RFC requirement: RFC8955-6-3 negative -- a foreign more-specific route, loss of the covering route, unicast ineligibility or session removal withdraws the installed rule.
func TestFlowSpecUnicastLifecycleRevalidatesRetainedRule(t *testing.T) {
	r, bus := flowValidationFixture(t)
	peer := netip.MustParseAddr("192.0.2.1")
	foreign := netip.MustParseAddr("192.0.2.2")
	path := flowValidationPath(2, 65001)
	attrs := flowValidationAttrs(path, netip.Addr{}, 100, nil)
	raw := flowspecNLRI(16, 10, 1)
	flowValidationReceive(t, r, 1, peer, 65001, 1, flowspecFamily, raw, attrs, false)
	if len(flowValidationEvents(bus)) != 0 {
		t.Fatal("rule installed before its unicast route")
	}
	assertLast := func(count int, withdraw bool) {
		t.Helper()
		events := flowValidationEvents(bus)
		if len(events) != count || events[count-1].Withdraw != withdraw || !bytes.Equal(events[count-1].NLRI, raw) {
			t.Fatalf("events = %+v, want count %d and withdraw %v", events, count, withdraw)
		}
	}
	flowValidationReceive(t, r, 1, peer, 65001, 2, family.IPv4Unicast, []byte{8, 10}, attrs, false)
	assertLast(1, false)
	flowValidationReceive(t, r, 2, foreign, 65002, 3, family.IPv4Unicast, []byte{24, 10, 1, 1}, flowValidationAttrs(flowValidationPath(2, 65002), netip.Addr{}, 0, nil), false)
	assertLast(2, true)
	flowValidationReceive(t, r, 2, foreign, 65002, 4, family.IPv4Unicast, []byte{24, 10, 1, 1}, nil, true)
	assertLast(3, false)
	flowValidationReceive(t, r, 1, peer, 65001, 5, family.IPv4Unicast, []byte{8, 10}, nil, true)
	assertLast(4, true)
	flowValidationReceive(t, r, 1, peer, 65001, 6, family.IPv4Unicast, []byte{8, 10}, attrs, false)
	assertLast(5, false)
	eligible := false
	ribevents.RegisterValidationLookup(func(key ribevents.ValidationRoute, _ uint64) bool {
		return key.Family != family.IPv4Unicast || eligible
	}, nil)
	t.Cleanup(func() { ribevents.RegisterValidationLookup(nil, nil) })
	key := ribevents.ValidationRoute{ConnectionID: 41, PeerOwner: 1, Peer: peer, Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("10.0.0.0/8")}
	_, _ = ribevents.ValidationChange.Emit(bus, []ribevents.ValidationRoute{key})
	assertLast(6, true)
	eligible = true
	_, _ = ribevents.ValidationChange.Emit(bus, []ribevents.ValidationRoute{key})
	assertLast(7, false)
	r.dispatchHook = func(string) {}
	r.handleStructuredState(&rpc.StructuredEvent{PeerOwner: 1, DestinationSession: 1, PeerAddress: peer.String(), State: rpc.SessionStateUp})
	r.handleStructuredState(&rpc.StructuredEvent{PeerOwner: 1, DestinationSession: 1, PeerAddress: peer.String(), State: rpc.SessionStateDown})
	assertLast(8, true)
}

func TestFlowSpecSelectedCommunitiesReplacementAndReplay(t *testing.T) {
	r, bus := flowValidationFixture(t)
	peerA := netip.MustParseAddr("192.0.2.1")
	peerB := netip.MustParseAddr("192.0.2.2")
	origin := netip.MustParseAddr("203.0.113.1")
	path := flowValidationPath(2, 65001)
	drop := []byte{0x80, 6, 0, 0, 0, 0, 0, 0}
	mark := []byte{0x80, 9, 0, 0, 0, 0, 0, 46}
	raw := flowspecNLRI(24, 10, 0, 0)
	flowValidationReceive(t, r, 1, peerA, 65001, 1, family.IPv4Unicast, []byte{8, 10}, flowValidationAttrs(path, origin, 0, nil), false)
	flowValidationReceive(t, r, 1, peerA, 65001, 2, flowspecFamily, raw, flowValidationAttrs(path, origin, 100, drop), false)
	flowValidationReceive(t, r, 2, peerB, 65001, 3, flowspecFamily, raw, flowValidationAttrs(path, origin, 200, mark), false)
	if events := flowValidationEvents(bus); len(events) != 1 || !bytes.Equal(events[0].ExtendedCommunities, drop) {
		t.Fatalf("losing source replaced selected actions: %+v", events)
	}
	flowValidationReceive(t, r, 1, peerA, 65001, 4, flowspecFamily, raw, flowValidationAttrs(path, origin, 100, mark), false)
	if events := flowValidationEvents(bus); len(events) != 2 || !bytes.Equal(events[1].ExtendedCommunities, mark) || !bytes.Equal(events[0].ExtendedCommunities, drop) {
		t.Fatalf("community-only update lost or changed earlier owned event: %+v", events)
	}
	_, err := ribevents.ReplayRequest.Emit(bus, &replay.Request{ReplayID: replay.Broadcast})
	if err != nil {
		t.Fatal(err)
	}
	events := flowValidationEvents(bus)
	if len(events) != 3 || events[2].Withdraw || !bytes.Equal(events[2].ExtendedCommunities, mark) || !bytes.Equal(events[2].NLRI, raw) {
		t.Fatalf("replay did not carry selected actions: %+v", events)
	}
	flowValidationReceive(t, r, 1, peerA, 65001, 5, flowspecFamily, raw, nil, true)
	if events = flowValidationEvents(bus); len(events) != 4 || events[3].Withdraw || !bytes.Equal(events[3].ExtendedCommunities, mark) {
		t.Fatalf("withdrawal failed to select surviving eligible source: %+v", events)
	}
}

// RFC 8955 Section 6: "The validation process described below validates Flow
// Specifications against unicast routes received over the same AFI but the
// associated unicast routing information SAFI:"
// "Flow Specification received over SAFI=134 will be validated against routes
// received over SAFI=128."
// RFC requirement: RFC8955-6-1 positive -- same-AFI, same-RD VPN unicast authorizes the received VPN FlowSpec rule.
// RFC requirement: RFC8955-6-1 negative -- global unicast, another RD, and another AFI cannot authorize the received VPN FlowSpec rule.
// RFC requirement: RFC8956-5-1 positive -- a received IPv6 destination with offset zero is authorized by same-RD VPN unicast.
// RFC requirement: RFC8956-5-1 negative -- a legally encoded /64 destination with offset 32 remains infeasible despite a same-RD covering default route.
func TestFlowSpecVPNValidationSeparatesAFIAndRD(t *testing.T) {
	for _, afi := range []family.AFI{family.AFIIPv4, family.AFIIPv6} {
		t.Run(afi.String(), func(t *testing.T) {
			r, bus := flowValidationFixture(t)
			peer := netip.MustParseAddr("192.0.2.1")
			flowFamily := family.Family{AFI: afi, SAFI: family.SAFIFlowSpecVPN}
			vpnFamily := family.Family{AFI: afi, SAFI: family.SAFIVPN}
			rd := []byte{0, 0, 0xfd, 0xe9, 0, 0, 0, 1}
			prefix := []byte{24, 10, 0, 0}
			component := []byte{1, 24, 10, 0, 0}
			if afi == family.AFIIPv6 {
				prefix = []byte{64, 0x20, 1, 0x0d, 0xb8, 0, 1, 0, 0}
				component = append([]byte{1, 64, 0}, prefix[1:]...)
			}
			raw := append([]byte{byte(len(rd) + len(component))}, rd...)
			raw = append(raw, component...)
			vpn := append([]byte{prefix[0] + 88, 0, 1, 1}, rd...)
			vpn = append(vpn, prefix[1:]...)
			wrongRD := bytes.Clone(vpn)
			wrongRD[11] = 2
			attrs := flowValidationAttrs(flowValidationPath(2, 65001), netip.Addr{}, 0, nil)
			flowValidationReceive(t, r, 1, peer, 65001, 1, flowFamily, raw, attrs, false)
			flowValidationReceive(t, r, 1, peer, 65001, 2, family.Family{AFI: afi, SAFI: family.SAFIUnicast}, prefix, attrs, false)
			flowValidationReceive(t, r, 1, peer, 65001, 3, vpnFamily, wrongRD, attrs, false)
			otherAFI := family.AFIIPv4
			if afi == family.AFIIPv4 {
				otherAFI = family.AFIIPv6
			}
			otherDefault := append([]byte{88, 0, 1, 1}, rd...)
			flowValidationReceive(t, r, 1, peer, 65001, 4, family.Family{AFI: otherAFI, SAFI: family.SAFIVPN}, otherDefault, attrs, false)
			if len(flowValidationEvents(bus)) != 0 {
				t.Fatal("global unicast, another RD or another AFI authorized VPN FlowSpec")
			}
			flowValidationReceive(t, r, 1, peer, 65001, 5, vpnFamily, vpn, attrs, false)
			events := flowValidationEvents(bus)
			if len(events) != 1 || events[0].Family != flowFamily || !bytes.Equal(events[0].NLRI, raw) {
				t.Fatalf("same-domain VPN route did not authorize: %+v", events)
			}
			if afi == family.AFIIPv6 {
				// A default route makes offset, not missing unicast coverage, the
				// reason the otherwise legal shortened pattern is infeasible.
				vpnDefault := append([]byte{88, 0, 1, 1}, rd...)
				flowValidationReceive(t, r, 1, peer, 65001, 6, vpnFamily, vpnDefault, attrs, false)
				offsetComponent := []byte{1, 64, 32, 0, 1, 0, 0}
				offsetRaw := append([]byte{byte(len(rd) + len(offsetComponent))}, rd...)
				offsetRaw = append(offsetRaw, offsetComponent...)
				flowValidationReceive(t, r, 1, peer, 65001, 7, flowFamily, offsetRaw, attrs, false)
				key := ribevents.ValidationRoute{ConnectionID: 41, PeerOwner: 1, Peer: peer, Family: flowFamily, NLRI: string(offsetRaw)}
				if !ribevents.RoutePresent(key) {
					t.Fatal("legal four-byte offset pattern was rejected instead of retained")
				}
				if ribevents.RouteEligible(key, 7) || len(gatherCandidatesHeld(t, r, flowFamily, offsetRaw, false)) != 0 {
					t.Fatal("nonzero destination offset passed IPv6 validation")
				}
				events = flowValidationEvents(bus)
				if len(events) != 1 || !bytes.Equal(events[0].NLRI, raw) {
					t.Fatalf("offset rule changed the authorized zero-offset selection: %+v", events)
				}
			}
		})
	}
}

func TestFlowSpecAddPathCandidatesShareOneNativeRule(t *testing.T) {
	r, bus := flowValidationFixture(t)
	peer := netip.MustParseAddr("192.0.2.1")
	flowValidationReceive(t, r, 1, peer, 65001, 1, family.IPv4Unicast, []byte{8, 10},
		flowValidationAttrs(flowValidationPath(2, 65001), netip.MustParseAddr("1.1.1.1"), 0, nil), false)
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{flowspecFamily: true}))
	if err != nil {
		t.Fatal(err)
	}
	raw := flowspecNLRI(24, 10, 0, 0)
	first := append(binary.BigEndian.AppendUint32(nil, 42), raw...)
	second := append(binary.BigEndian.AppendUint32(nil, 43), raw...)
	flowValidationReceiveBody(t, r, 1, peer, ctxID, flowspecAnnounceBody(100, first))
	flowValidationReceiveBody(t, r, 1, peer, ctxID, flowspecAnnounceBody(200, second))
	events := flowValidationEvents(bus)
	if len(events) != 1 || events[0].Withdraw || !bytes.Equal(events[0].NLRI, raw) {
		t.Fatalf("received Path Identifiers split the installed rule: %+v", events)
	}
	flowValidationReceiveBody(t, r, 1, peer, ctxID, flowspecWithdrawBody(first))
	events = flowValidationEvents(bus)
	if len(events) != 2 || events[1].Withdraw || !bytes.Equal(events[1].NLRI, raw) {
		t.Fatalf("losing the first path failed to select the second: %+v", events)
	}
	flowValidationReceiveBody(t, r, 1, peer, ctxID, flowspecWithdrawBody(second))
	events = flowValidationEvents(bus)
	if len(events) != 3 || !events[2].Withdraw || !bytes.Equal(events[2].NLRI, raw) {
		t.Fatalf("last-path withdrawal changed the native key: %+v", events)
	}
}

func TestFlowSpecReentrantWithdrawalOrdersReplayAfterChange(t *testing.T) {
	r, bus := flowValidationFixture(t)
	peer := netip.MustParseAddr("192.0.2.1")
	raw := flowspecNLRI(24, 10, 0, 0)
	attrs := flowValidationAttrs(flowValidationPath(2, 65001), netip.Addr{}, 0, nil)
	flowValidationReceive(t, r, 1, peer, 65001, 1, flowspecFamily, raw, attrs, false)
	ribevents.FlowSpecChanged.Subscribe(bus, func(change *ribevents.FlowSpecChange) {
		if change.Withdraw {
			return
		}
		// A subscriber may request startup replay while another producer changes
		// the unicast topology. Neither callback may run under a RIB lock.
		_, _ = ribevents.ReplayRequest.Emit(bus, &replay.Request{ReplayID: replay.Broadcast})
		flowValidationReceive(t, r, 1, peer, 65001, 3, family.IPv4Unicast, []byte{8, 10}, nil, true)
	})
	flowValidationReceive(t, r, 1, peer, 65001, 2, family.IPv4Unicast, []byte{8, 10}, attrs, false)
	events := flowValidationEvents(bus)
	if len(events) != 2 || events[0].Withdraw || !events[1].Withdraw ||
		!bytes.Equal(events[0].NLRI, raw) || !bytes.Equal(events[1].NLRI, raw) {
		t.Fatalf("reentrant replay resurrected a withdrawn rule: %+v", events)
	}
}

// RFC 8955 Section 6: "There are no "more-specific" unicast routes, when
// compared with the flow destination prefix, that have been received from a
// different neighboring AS than the best-match unicast route, which has been
// determined in rule b."
// RFC requirement: RFC8955-6-1 positive -- removing a losing foreign-AS more-specific path restores the retained FlowSpec rule's selected advertisement.
// RFC requirement: RFC8955-6-1 negative -- a foreign-AS more-specific path withdraws the selected FlowSpec rule even when that path loses unicast selection.
func TestFlowSpecForeignMoreSpecificLosingPathInvalidatesRule(t *testing.T) {
	r, bus := flowValidationFixture(t)
	peer, foreign := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2")
	attrs := flowValidationAttrs(flowValidationPath(2, 65001), netip.Addr{}, 100, nil)
	flowValidationReceive(t, r, 1, peer, 65001, 1, family.IPv4Unicast, []byte{8, 10}, attrs, false)
	raw := flowspecNLRI(16, 10, 1)
	flowValidationReceive(t, r, 1, peer, 65001, 2, flowspecFamily, raw, attrs, false)
	specific := []byte{24, 10, 1, 1}
	flowValidationReceive(t, r, 1, peer, 65001, 3, family.IPv4Unicast, specific, attrs, false)
	// A longer AS_PATH loses unicast selection regardless of the peer tie-break.
	flowValidationReceive(t, r, 2, foreign, 65002, 4, family.IPv4Unicast, specific,
		flowValidationAttrs(flowValidationPath(2, 65002, 65003), netip.Addr{}, 200, nil), false)
	events := flowValidationEvents(bus)
	if len(events) != 2 || events[0].Withdraw || !events[1].Withdraw {
		t.Fatalf("losing foreign more-specific was ignored: %+v", events)
	}
	flowValidationReceive(t, r, 2, foreign, 65002, 5, family.IPv4Unicast, specific, nil, true)
	events = flowValidationEvents(bus)
	if len(events) != 3 || events[2].Withdraw || !bytes.Equal(events[2].NLRI, raw) {
		t.Fatalf("removing the losing path did not restore authorization: %+v", events)
	}
}

func TestFlowSpecAuthorizationSurvivesRealRPKIDisableAndRefresh(t *testing.T) {
	r, bus := flowValidationFixture(t)
	bridge, ctx := startValidationReceiver(t, bus)
	peer := netip.MustParseAddr("192.0.2.1")
	attrs := flowValidationAttrs(flowValidationPath(2, 65001), netip.Addr{}, 0,
		[]byte{0x80, 6, 0, 0, 0, 0, 0, 0})
	deliver := func(id uint64, fam family.Family, raw []byte) {
		t.Helper()
		event := flowValidationReceive(t, r, 1, peer, 65001, id, fam, raw, attrs, false)
		if err := bridge.DeliverStructured([]any{event}); err != nil {
			t.Fatal(err)
		}
	}
	deliver(10, family.IPv4Unicast, []byte{24, 203, 0, 113})
	validationDecision(t, bridge, ctx, false, "a", 10)
	good, bad := flowspecNLRI(25, 203, 0, 113, 0), flowspecNLRI(25, 203, 0, 114, 0)
	deliver(11, flowspecFamily, good)
	deliver(12, flowspecFamily, bad)
	goodKey := ribevents.ValidationRoute{ConnectionID: 41, PeerOwner: 1, Peer: peer, Family: flowspecFamily, NLRI: string(good)}
	badKey := ribevents.ValidationRoute{ConnectionID: 41, PeerOwner: 1, Peer: peer, Family: flowspecFamily, NLRI: string(bad)}
	check := func(eligible bool, count int) {
		t.Helper()
		if ribevents.RouteEligible(goodKey, 11) != eligible || ribevents.RouteEligible(badKey, 12) {
			t.Fatal("optional validation lifecycle bypassed or replaced mandatory FlowSpec export authorization")
		}
		if (len(gatherCandidatesHeld(t, r, flowspecFamily, good, false)) != 0) != eligible || len(gatherCandidatesHeld(t, r, flowspecFamily, bad, false)) != 0 {
			t.Fatal("candidate selection diverged from mandatory FlowSpec authorization")
		}
		for key, id := range map[ribevents.ValidationRoute]uint64{goodKey: 11, badKey: 12} {
			path, present := ribevents.LookupFlowSpecPath(key)
			if !present || path.MsgID != id {
				t.Fatalf("validation lifecycle lost retained generation %d: %+v/%v", id, path, present)
			}
		}
		events := flowValidationEvents(bus)
		if len(events) != count {
			t.Fatalf("events = %d, want %d", len(events), count)
		}
		for i, event := range events {
			if !bytes.Equal(event.NLRI, good) || event.Withdraw != (i%2 == 1) {
				t.Fatalf("event %d crossed the authorization boundary: %+v", i, event)
			}
		}
	}
	check(true, 1)
	validationDecision(t, bridge, ctx, false, "i", 10)
	check(false, 2)
	if _, err := bridge.ExecuteCommand(ctx, "disable", "request bgp adj-rib-in disable-validation", nil, "", nil); err != nil {
		t.Fatal(err)
	}
	check(true, 3)
	if _, err := bridge.ExecuteCommand(ctx, "refresh", "request bgp adj-rib-in enable-validation", []string{"refresh"}, "", nil); err != nil {
		t.Fatal(err)
	}
	check(false, 4)
	validationDecision(t, bridge, ctx, false, "a", 10)
	check(true, 5)
}

// RFC requirement: RFC8955-4-4 positive -- the real received RIB producer selects identical authorized FlowSpec rules and actions regardless of the advertised MP_REACH next-hop bytes.
// RFC requirement: RFC8955-4-4 negative -- a self next hop or non-address next-hop bytes cannot exclude the authorized FlowSpec candidate or replace its selected actions.
// RFC requirement: RFC5575-4-8 positive -- on receipt, the real RIB producer selects identical authorized FlowSpec rules and actions whatever next-hop bytes the MP_REACH carries (§4).
// RFC requirement: RFC5575-4-8 negative -- received non-zero next-hop bytes, a self address or non-address octets, cannot exclude the FlowSpec candidate or replace its selected actions (§4).
func TestRFC8955NextHopIgnoredForFlowSpec(t *testing.T) {
	r, bus := flowValidationFixture(t)
	peer := netip.MustParseAddr("192.0.2.1")
	originAttrs := flowValidationAttrs(flowValidationPath(2, 65001), netip.Addr{}, 0, nil)
	flowValidationReceive(t, r, 1, peer, 65001, 1, family.IPv4Unicast, []byte{8, 10}, originAttrs, false)
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	if err != nil {
		t.Fatal(err)
	}
	raw := flowspecNLRI(24, 10, 0, 0)
	actions := []byte{0x80, 6, 0, 0, 0, 0, 0, 0}
	for i, nextHop := range [][]byte{nil, {192, 0, 2, 100}, {0xde, 0xad, 0xbe}} {
		attrs := flowValidationAttrs(flowValidationPath(2, 65001), netip.Addr{}, 100, actions)
		// The legacy attribute belongs to other routes in a mixed UPDATE.
		// It must not make this FlowSpec candidate self-referential.
		attrs = append(attrs, 0x40, 3, 4, 192, 0, 2, 100)
		mp := append([]byte{0, 1, byte(family.SAFIFlowSpec), byte(len(nextHop))}, nextHop...)
		mp = append(mp, 0)
		mp = append(mp, raw...)
		attrs = append(attrs, 0x80, 14, byte(len(mp)))
		attrs = append(attrs, mp...)
		body := binary.BigEndian.AppendUint16([]byte{0, 0}, uint16(len(attrs)))
		body = append(body, attrs...)
		wu := wireu.NewWireUpdate(body, ctxID)
		wu.SetSourceOwner(1)
		wu.SetSourceReceipt(1)
		aw, err := wu.Attrs()
		if err != nil {
			t.Fatal(err)
		}
		msgID := uint64(i + 10)
		flowValidationHandle(t, r, &rpc.StructuredEvent{ConnectionID: 41,
			EventType: rpc.EventKindUpdate, PeerOwner: 1, PeerAddress: peer.String(), PeerAS: rpc.RemoteASOf(65001), LocalAS: 65000,
			SourceReceipt: 1,
			LocalAddress:  "192.0.2.100", RemoteRouterID: 0x01010101,
			RawMessage: &bgptypes.RawMessage{Type: msgtype.TypeUPDATE, MessageID: msgID, SourceOwner: 1, SourceReceipt: 1, RawBytes: body, WireUpdate: wu, AttrsWire: aw},
		})
		key := ribevents.ValidationRoute{ConnectionID: 41, PeerOwner: 1, Peer: peer, Family: flowspecFamily, NLRI: string(raw)}
		if !ribevents.RouteEligible(key, msgID) || len(gatherCandidatesHeld(t, r, flowspecFamily, raw, false)) != 1 {
			t.Fatalf("ignored next hop %x excluded the authorized candidate", nextHop)
		}
		events := flowValidationEvents(bus)
		if len(events) != 1 || events[0].Withdraw || !bytes.Equal(events[0].NLRI, raw) || !bytes.Equal(events[0].ExtendedCommunities, actions) {
			t.Fatalf("ignored next hop %x changed the selected rule/actions: %+v", nextHop, events)
		}
	}
}

// Short and extended length fields frame the same rule. A replacement changes
// its actions once, and a withdrawal using either form removes that winner.
func TestFlowSpecLengthEncodingSharesRetainedGeneration(t *testing.T) {
	r, bus := flowValidationFixture(t)
	peer := netip.MustParseAddr("192.0.2.1")
	path := flowValidationPath(2, 65001)
	flowValidationReceive(t, r, 1, peer, 65001, 1, family.IPv4Unicast, []byte{8, 10},
		flowValidationAttrs(path, netip.Addr{}, 0, nil), false)
	short := flowspecNLRI(24, 10, 0, 0)
	extended := append([]byte{0xf0}, short...)
	drop := []byte{0x80, 6, 0, 0, 0, 0, 0, 0}
	mark := []byte{0x80, 9, 0, 0, 0, 0, 0, 46}
	flowValidationReceive(t, r, 1, peer, 65001, 2, flowspecFamily, short,
		flowValidationAttrs(path, netip.Addr{}, 100, drop), false)
	flowValidationReceive(t, r, 1, peer, 65001, 3, flowspecFamily, extended,
		flowValidationAttrs(path, netip.Addr{}, 100, mark), false)
	events := flowValidationEvents(bus)
	if len(events) != 2 || events[1].Withdraw || !bytes.Equal(events[1].NLRI, short) ||
		!bytes.Equal(events[1].ExtendedCommunities, mark) {
		t.Fatalf("equivalent framing split the selected rule: %+v", events)
	}
	key := ribevents.ValidationRoute{ConnectionID: 41, PeerOwner: 1, Peer: peer, Family: flowspecFamily, NLRI: string(short)}
	if !ribevents.RouteEligible(key, 3) || ribevents.RouteEligible(key, 2) {
		t.Fatal("equivalent framing split generation eligibility")
	}
	current, present := ribevents.LookupFlowSpecPath(key)
	if !present || current.MsgID != 3 {
		t.Fatalf("canonical replay lost the current received path: %+v/%v", current, present)
	}
	flowValidationReceive(t, r, 1, peer, 65001, 4, flowspecFamily, short, nil, true)
	events = flowValidationEvents(bus)
	if len(events) != 3 || !events[2].Withdraw || !bytes.Equal(events[2].NLRI, short) {
		t.Fatalf("short-form withdrawal left the extended-form rule installed: %+v", events)
	}
	if ribevents.RoutePresent(key) {
		t.Fatal("withdrawal retained an equivalent rule identity")
	}
}

func TestFlowSpecIPv6ActionReplacementAndReplay(t *testing.T) {
	r, bus := flowValidationFixture(t)
	peer := netip.MustParseAddr("192.0.2.1")
	raw := flowspecNLRI(24, 10, 0, 0)
	path := flowValidationPath(2, 65001)
	flowValidationReceive(t, r, 1, peer, 65001, 1, family.IPv4Unicast, []byte{8, 10},
		flowValidationAttrs(path, netip.Addr{}, 0, nil), false)
	redirect, err := attribute.FlowSpecRedirectToIPv6(netip.MustParseAddr("2001:db8::1"), false)
	if err != nil {
		t.Fatal(err)
	}
	attrs := flowValidationAttrs(path, netip.Addr{}, 100, nil)
	attrs = append(attrs, 0xc0, byte(attribute.AttrIPv6ExtCommunity), byte(len(redirect)))
	attrs = append(attrs, redirect[:]...)
	flowValidationReceive(t, r, 1, peer, 65001, 2, flowspecFamily, raw, attrs, false)
	events := flowValidationEvents(bus)
	if len(events) != 1 || events[0].Withdraw || !bytes.Equal(events[0].IPv6ExtendedCommunities, redirect[:]) {
		t.Fatalf("selected IPv6 redirect was lost: %+v", events)
	}

	// Consumers own event bytes; changing them must not corrupt replay.
	events[0].IPv6ExtendedCommunities[2] ^= 1
	if _, err := ribevents.ReplayRequest.Emit(bus, &replay.Request{ReplayID: replay.Broadcast}); err != nil {
		t.Fatal(err)
	}
	events = flowValidationEvents(bus)
	if len(events) != 2 || !bytes.Equal(events[1].IPv6ExtendedCommunities, redirect[:]) {
		t.Fatalf("replay lost the retained IPv6 action: %+v", events)
	}

	replacement := redirect
	replacement[17] = 2
	copy(attrs[len(attrs)-len(replacement):], replacement[:])
	flowValidationReceive(t, r, 1, peer, 65001, 3, flowspecFamily, raw, attrs, false)
	events = flowValidationEvents(bus)
	if len(events) != 3 || events[2].Withdraw || !bytes.Equal(events[2].IPv6ExtendedCommunities, replacement[:]) {
		t.Fatalf("IPv6-action-only replacement did not publish: %+v", events)
	}
	flowValidationReceive(t, r, 1, peer, 65001, 4, flowspecFamily, raw, nil, true)
	events = flowValidationEvents(bus)
	if len(events) != 4 || !events[3].Withdraw || !bytes.Equal(events[3].NLRI, raw) {
		t.Fatalf("IPv6-action rule was not withdrawn: %+v", events)
	}
}

// A received rule matching an ICMP type and a port matches no packet, so it is
// retained but never eligible: no install event, no candidate, and the forward
// rails' eligibility gate (ribevents.RouteEligible) refuses it. The same rule
// with the port alone stays eligible, so the refusal is the combination's.
// RFC 8955 Section 4.2: "some combinations cannot match any packets (e.g.,
// "ICMP Type AND Port" will never match any packets) and thus SHOULD NOT be
// propagated by BGP."
//
// RFC requirement: RFC8955-4.2-3 positive -- a received rule matching a port and no ICMP component stays eligible for the forward rails, publishes its install event and yields a candidate.
// RFC requirement: RFC8955-4.2-3 negative -- a received rule matching an ICMP type or an ICMP code together with a port is retained but ineligible for the forward rails, publishes no install event and yields no candidate.
func TestFlowSpecUnmatchableReceivedRuleIsNotPropagated(t *testing.T) {
	peer := netip.MustParseAddr("192.0.2.1")
	sequence := flowValidationPath(2, 65001)
	drop := []byte{0x80, 6, 0, 0, 0, 0, 0, 0}
	// destination 10.1/16, port == 80, then ICMP type == 8 (types ascend).
	port := []byte{1, 16, 10, 1, 4, 0x81, 80}
	for _, tc := range []struct {
		name       string
		components []byte
		want       bool
	}{
		{name: "port alone matches", components: port, want: true},
		{name: "ICMP type and port match nothing", components: append(bytes.Clone(port), 7, 0x81, 8)},
		{name: "ICMP code and port match nothing", components: append(bytes.Clone(port), 8, 0x81, 0)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, bus := flowValidationFixture(t)
			flowValidationReceive(t, r, 1, peer, 65001, 1, family.IPv4Unicast, []byte{8, 10}, flowValidationAttrs(sequence, netip.Addr{}, 0, nil), false)
			raw := append([]byte{byte(len(tc.components))}, tc.components...)
			flowValidationReceive(t, r, 1, peer, 65001, 2, flowspecFamily, raw, flowValidationAttrs(sequence, netip.Addr{}, 100, drop), false)
			key := ribevents.ValidationRoute{ConnectionID: 41, PeerOwner: 1, Peer: peer, Family: flowspecFamily, NLRI: string(raw)}
			if got := ribevents.RouteEligible(key, 2); got != tc.want {
				t.Fatalf("eligibility = %v, want %v", got, tc.want)
			}
			if !ribevents.RoutePresent(key) {
				t.Fatal("the received rule was not retained in the Adj-RIB-In")
			}
			if got := len(flowValidationEvents(bus)) == 1; got != tc.want {
				t.Fatalf("install event present = %v, want %v", got, tc.want)
			}
			if got := len(gatherCandidatesHeld(t, r, flowspecFamily, raw, false)) != 0; got != tc.want {
				t.Fatalf("candidate availability = %v, want %v", got, tc.want)
			}
		})
	}
}

// Withdrawing a retained unmatchable rule removes it from its peer's RIB and
// publishes nothing: it was never installed, so no install withdrawal is owed,
// and no state of it survives to make a later forward or replay eligible.
// RFC 8955 Section 4.2: "some combinations cannot match any packets (e.g.,
// "ICMP Type AND Port" will never match any packets) and thus SHOULD NOT be
// propagated by BGP."
//
// RFC requirement: RFC8955-4.2-3 negative -- a received rule matching an ICMP type and a port is retained ineligible for the forward rails, and neither it nor its withdrawal publishes an install event or leaves a candidate.
func TestFlowSpecUnmatchableReceivedRuleWithdraw(t *testing.T) {
	peer := netip.MustParseAddr("192.0.2.1")
	sequence := flowValidationPath(2, 65001)
	drop := []byte{0x80, 6, 0, 0, 0, 0, 0, 0}
	components := []byte{1, 16, 10, 1, 4, 0x81, 80, 7, 0x81, 8}
	raw := append([]byte{byte(len(components))}, components...)
	r, bus := flowValidationFixture(t)
	flowValidationReceive(t, r, 1, peer, 65001, 1, family.IPv4Unicast, []byte{8, 10}, flowValidationAttrs(sequence, netip.Addr{}, 0, nil), false)
	flowValidationReceive(t, r, 1, peer, 65001, 2, flowspecFamily, raw, flowValidationAttrs(sequence, netip.Addr{}, 100, drop), false)
	key := ribevents.ValidationRoute{ConnectionID: 41, PeerOwner: 1, Peer: peer, Family: flowspecFamily, NLRI: string(raw)}
	if !ribevents.RoutePresent(key) || ribevents.RouteEligible(key, 0) {
		t.Fatal("the unmatchable rule was not retained ineligible before the withdrawal")
	}
	flowValidationReceive(t, r, 1, peer, 65001, 3, flowspecFamily, raw, nil, true)
	if ribevents.RoutePresent(key) {
		t.Fatal("the withdrawn unmatchable rule is still retained")
	}
	if ribevents.RouteEligible(key, 0) {
		t.Fatal("the withdrawn unmatchable rule became eligible")
	}
	if events := flowValidationEvents(bus); len(events) != 0 {
		t.Fatalf("a never-installed rule published install events: %+v", events)
	}
	if got := len(gatherCandidatesHeld(t, r, flowspecFamily, raw, false)); got != 0 {
		t.Fatalf("withdrawn unmatchable rule left %d candidates", got)
	}
}

// The redirect-to-IP EBGP check over the received-UPDATE entrypoint. The rule
// arrives from EBGP peer AS 65001 with redirect-to-IP to X = 198.51.100.1; it
// is authorized in every case, so only its redirect action is judged. The
// refused cases keep the rule installed and eligible, take 0x0800 off the
// installed communities while the traffic-rate action stays, and publish the
// refusal the forward rails read (ribevents.FlowSpecRedirectRefused).
//
// "Last AS" is the origin: the case whose path to X is 65001 65009 (the
// neighbor is the peer, the origin is not) is refused.
//
// draft-simpson-idr-flowspec-redirect-02 Section 3: "the BGP speaker SHOULD
// discard the redirect-to-ip extended community (and not propagate it further
// with the flow-spec route) if the last AS in the AS_PATH or AS4_PATH
// attribute of the longest prefix match for X does not match the AS of the
// EBGP peer." and "It MUST be possible to disable this additional validation
// check on a per-EBGP session basis."
func TestFlowSpecRedirectToIPEBGPCheck(t *testing.T) {
	peer := netip.MustParseAddr("192.0.2.1")
	other := netip.MustParseAddr("192.0.2.2")
	rate := []byte{0x80, 6, 0, 0, 0, 0, 0, 0}
	redirect := []byte{0x08, 0, 0, 0, 0, 0, 0, 0}
	target := []byte{198, 51, 100, 1}
	type route struct {
		nlri []byte
		path []byte
	}
	disabled := map[string]any{"flowspec-redirect-check": map[string]any{"enabled": "false"}}
	for _, tc := range []struct {
		name    string
		peerAS  uint32
		path    []byte
		routes  []route
		config  map[string]any
		refused bool
	}{
		{name: "origin of the match is the peer", peerAS: 65001, routes: []route{{[]byte{24, 198, 51, 100}, flowValidationPath(2, 65001)}}},
		{name: "neighbor is the peer but the origin is not", peerAS: 65001, routes: []route{{[]byte{24, 198, 51, 100}, flowValidationPath(2, 65001, 65009)}}, refused: true},
		{name: "no route to the target", peerAS: 65001, refused: true},
		{name: "longest match decides", peerAS: 65001, routes: []route{{[]byte{24, 198, 51, 100}, flowValidationPath(2, 65001)}, {[]byte{32, 198, 51, 100, 1}, flowValidationPath(2, 65009)}}, refused: true},
		{name: "AS_SET origin has no last AS", peerAS: 65001, routes: []route{{[]byte{24, 198, 51, 100}, append(flowValidationPath(2, 65001), flowValidationPath(1, 65001)...)}}, refused: true},
		{name: "check disabled at the bgp level", peerAS: 65001, routes: []route{{[]byte{24, 198, 51, 100}, flowValidationPath(2, 65001, 65009)}}, config: disabled},
		{name: "check disabled on the session", peerAS: 65001, routes: []route{{[]byte{24, 198, 51, 100}, flowValidationPath(2, 65001, 65009)}},
			config: map[string]any{"peer": map[string]any{"edge": map[string]any{"connection": map[string]any{"remote": map[string]any{"ip": peer.String()}}, "flowspec-redirect-check": disabled["flowspec-redirect-check"]}}}},
		{name: "another session disabled leaves this one checked", peerAS: 65001, routes: []route{{[]byte{24, 198, 51, 100}, flowValidationPath(2, 65001, 65009)}},
			config: map[string]any{"peer": map[string]any{"edge": map[string]any{"connection": map[string]any{"remote": map[string]any{"ip": other.String()}}, "flowspec-redirect-check": disabled["flowspec-redirect-check"]}}}, refused: true},
		{name: "IBGP is not checked", peerAS: 65000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, bus := flowValidationFixture(t)
			ribevents.RegisterFlowSpecRedirectLookup(r.flowSpecRedirectRefusedFor)
			t.Cleanup(func() { ribevents.RegisterFlowSpecRedirectLookup(nil) })
			if tc.config != nil {
				cfg, err := parseFlowSpecRedirectConfig(tc.config)
				if err != nil {
					t.Fatal(err)
				}
				r.flowSpecRedirectCfg.Store(&cfg)
			}
			path := flowValidationPath(2, 65001)
			if tc.peerAS == 65000 {
				path = nil
			}
			flowValidationReceive(t, r, 1, peer, tc.peerAS, 1, family.IPv4Unicast, []byte{8, 10}, flowValidationAttrs(path, netip.Addr{}, 0, nil), false)
			for i, u := range tc.routes {
				flowValidationReceive(t, r, 2, other, 65002, uint64(10+i), family.IPv4Unicast, u.nlri, flowValidationAttrs(u.path, netip.Addr{}, 0, nil), false)
			}
			raw := flowspecNLRI(16, 10, 1)
			communities := append(bytes.Clone(rate), redirect...)
			flowValidationReceiveNextHop(t, r, 1, peer, tc.peerAS, 3, flowspecFamily, raw, flowValidationAttrs(path, netip.Addr{}, 100, communities), false, target)
			key := ribevents.ValidationRoute{ConnectionID: 41, PeerOwner: 1, Peer: peer, Family: flowspecFamily, NLRI: string(raw)}
			if !ribevents.RouteEligible(key, 3) {
				t.Fatal("the redirect check refused the rule instead of its action")
			}
			if got := ribevents.FlowSpecRedirectRefused(key, 3); got != tc.refused {
				t.Fatalf("redirect refused = %v, want %v", got, tc.refused)
			}
			events := flowValidationEvents(bus)
			if len(events) == 0 {
				t.Fatal("no install event")
			}
			want := communities
			if tc.refused {
				want = rate
			}
			if got := events[len(events)-1].ExtendedCommunities; !bytes.Equal(got, want) {
				t.Fatalf("installed communities = % x, want % x", got, want)
			}
		})
	}
}

// Two rules of one flow-vpn UPDATE carry two Route Distinguishers, and the
// redirect-to-IP verdict is per rule: X resolves, to a route the peer
// originated, in the first rule's domain only. The second rule's action is
// refused, the first's stands, and the install strips 0x0800 from the second
// rule alone, as the forward rails do (reactor
// TestForwardValidationSplitsRedirectRefusedRules).
//
// draft-simpson-idr-flowspec-redirect-02 Section 3: "if the last AS in the
// AS_PATH or AS4_PATH attribute of the longest prefix match for X does not
// match the AS of the EBGP peer."
func TestFlowSpecRedirectVPNVerdictPerRule(t *testing.T) {
	peer := netip.MustParseAddr("192.0.2.1")
	redirect := []byte{0x08, 0, 0, 0, 0, 0, 0, 0}
	flowFamily := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpecVPN}
	vpnFamily := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN}
	rd := func(n byte) []byte { return []byte{0, 0, 0xfd, 0xe9, 0, 0, 0, n} }
	rule := func(n byte) []byte { return append(append([]byte{13}, rd(n)...), 1, 24, 10, 0, 0) }
	vpn := func(n byte, prefix ...byte) []byte {
		return append(append([]byte{prefix[0] + 88, 0, 1, 1}, rd(n)...), prefix[1:]...)
	}
	r, bus := flowValidationFixture(t)
	ribevents.RegisterFlowSpecRedirectLookup(r.flowSpecRedirectRefusedFor)
	t.Cleanup(func() { ribevents.RegisterFlowSpecRedirectLookup(nil) })
	path := flowValidationPath(2, 65001)
	attrs := flowValidationAttrs(path, netip.Addr{}, 0, nil)
	flowValidationReceive(t, r, 1, peer, 65001, 1, vpnFamily, vpn(1, 24, 10, 0, 0), attrs, false)
	flowValidationReceive(t, r, 1, peer, 65001, 2, vpnFamily, vpn(2, 24, 10, 0, 0), attrs, false)
	flowValidationReceive(t, r, 1, peer, 65001, 3, vpnFamily, vpn(1, 24, 198, 51, 100), attrs, false)
	raw := append(rule(1), rule(2)...)
	flowValidationReceiveNextHop(t, r, 1, peer, 65001, 4, flowFamily, raw, flowValidationAttrs(path, netip.Addr{}, 100, redirect), false, []byte{198, 51, 100, 1})
	for n, refused := range map[byte]bool{1: false, 2: true} {
		key := ribevents.ValidationRoute{ConnectionID: 41, PeerOwner: 1, Peer: peer, Family: flowFamily, NLRI: ribevents.FlowSpecKey(rule(n))}
		if !ribevents.RouteEligible(key, 4) {
			t.Fatalf("rule in RD %d not eligible", n)
		}
		if got := ribevents.FlowSpecRedirectRefused(key, 4); got != refused {
			t.Fatalf("rule in RD %d: redirect refused = %v, want %v", n, got, refused)
		}
		var installed []byte
		found := false
		for _, event := range flowValidationEvents(bus) {
			if bytes.Equal(event.NLRI, rule(n)) {
				installed, found = event.ExtendedCommunities, true
			}
		}
		want := redirect
		if refused {
			want = nil
		}
		if !found || !bytes.Equal(installed, want) {
			t.Fatalf("rule in RD %d: installed communities = % x (found %v), want % x", n, installed, found, want)
		}
	}
}

// A session whose local AS is unknown (Candidate.LocalASN zero) is judged as
// external, as flowSpecAuthorized judges it: the check fails closed, so an
// unknown local AS cannot carry a redirect the check would refuse.
//
// draft-simpson-idr-flowspec-redirect-02 Section 3: "the BGP speaker SHOULD
// discard the redirect-to-ip extended community (and not propagate it further
// with the flow-spec route) if the last AS in the AS_PATH or AS4_PATH
// attribute of the longest prefix match for X does not match the AS of the
// EBGP peer."
//
// MUTATION: restore the LocalASN != 0 conjunct in reconcileFlowSpecs' EBGP
// gate (the redirect is not judged and stands).
func TestFlowSpecRedirectUnknownLocalASIsChecked(t *testing.T) {
	peer := netip.MustParseAddr("192.0.2.1")
	other := netip.MustParseAddr("192.0.2.2")
	redirect := []byte{0x08, 0, 0, 0, 0, 0, 0, 0}
	r, _ := flowValidationFixture(t)
	ribevents.RegisterFlowSpecRedirectLookup(r.flowSpecRedirectRefusedFor)
	t.Cleanup(func() { ribevents.RegisterFlowSpecRedirectLookup(nil) })
	path := flowValidationPath(2, 65001)
	flowValidationReceiveLocalAS(t, r, 1, peer, 65001, 0, 1, family.IPv4Unicast, []byte{8, 10}, flowValidationAttrs(path, netip.Addr{}, 0, nil), false, nil)
	flowValidationReceive(t, r, 2, other, 65002, 2, family.IPv4Unicast, []byte{24, 198, 51, 100}, flowValidationAttrs(flowValidationPath(2, 65001, 65009), netip.Addr{}, 0, nil), false)
	raw := flowspecNLRI(16, 10, 1)
	flowValidationReceiveLocalAS(t, r, 1, peer, 65001, 0, 3, flowspecFamily, raw, flowValidationAttrs(path, netip.Addr{}, 100, redirect), false, []byte{198, 51, 100, 1})
	key := ribevents.ValidationRoute{ConnectionID: 41, PeerOwner: 1, Peer: peer, Family: flowspecFamily, NLRI: string(raw)}
	if !ribevents.RouteEligible(key, 3) {
		t.Fatal("the rule was not authorized")
	}
	if !ribevents.FlowSpecRedirectRefused(key, 3) {
		t.Fatal("a session with an unknown local AS skipped the redirect check")
	}
}

// A switched off check flips the verdict of a rule already retained, with no
// new UPDATE: installConfig recomputes the FlowSpec state, so the refusal the
// forward rails read and the installed communities follow the config both
// ways. The validation replay then resends the stored route under the new
// verdict (reactor TestFlowSpecRedirectRefusedReplay).
//
// draft-simpson-idr-flowspec-redirect-02 Section 3: "It MUST be possible to
// disable this additional validation check on a per-EBGP session basis."
func TestFlowSpecRedirectConfigSwitchRejudges(t *testing.T) {
	peer := netip.MustParseAddr("192.0.2.1")
	other := netip.MustParseAddr("192.0.2.2")
	redirect := []byte{0x08, 0, 0, 0, 0, 0, 0, 0}
	r, bus := flowValidationFixture(t)
	ribevents.RegisterFlowSpecRedirectLookup(r.flowSpecRedirectRefusedFor)
	t.Cleanup(func() { ribevents.RegisterFlowSpecRedirectLookup(nil) })
	path := flowValidationPath(2, 65001)
	flowValidationReceive(t, r, 1, peer, 65001, 1, family.IPv4Unicast, []byte{8, 10}, flowValidationAttrs(path, netip.Addr{}, 0, nil), false)
	flowValidationReceive(t, r, 2, other, 65002, 2, family.IPv4Unicast, []byte{24, 198, 51, 100}, flowValidationAttrs(flowValidationPath(2, 65001, 65009), netip.Addr{}, 0, nil), false)
	raw := flowspecNLRI(16, 10, 1)
	flowValidationReceiveNextHop(t, r, 1, peer, 65001, 3, flowspecFamily, raw, flowValidationAttrs(path, netip.Addr{}, 100, redirect), false, []byte{198, 51, 100, 1})
	key := ribevents.ValidationRoute{ConnectionID: 41, PeerOwner: 1, Peer: peer, Family: flowspecFamily, NLRI: string(raw)}
	for _, step := range []struct {
		enabled string
		refused bool
	}{
		{"", true},
		{"false", false},
		{"true", true},
	} {
		if step.enabled != "" {
			cfg := unconfiguredRIB()
			var err error
			cfg.redirect, err = parseFlowSpecRedirectConfig(map[string]any{"flowspec-redirect-check": map[string]any{"enabled": step.enabled}})
			if err != nil {
				t.Fatal(err)
			}
			if err := r.installConfig(cfg, false); err != nil {
				t.Fatalf("enabled %q: install config: %v", step.enabled, err)
			}
		}
		if got := ribevents.FlowSpecRedirectRefused(key, 3); got != step.refused {
			t.Fatalf("enabled %q: redirect refused = %v, want %v", step.enabled, got, step.refused)
		}
		events := flowValidationEvents(bus)
		if len(events) == 0 {
			t.Fatal("no install event")
		}
		want := redirect
		if step.refused {
			want = nil
		}
		if got := events[len(events)-1].ExtendedCommunities; !bytes.Equal(got, want) {
			t.Fatalf("enabled %q: installed communities = % x, want % x", step.enabled, got, want)
		}
	}
}

// The off switch resolves peer over group over the bgp level, and an absent
// leaf everywhere runs the check; a value that is not a boolean is refused.
func TestFlowSpecRedirectConfigInheritance(t *testing.T) {
	leaf := func(v string) map[string]any { return map[string]any{"enabled": v} }
	remote := func(ip string) map[string]any {
		return map[string]any{"remote": map[string]any{"ip": ip}}
	}
	cfg, err := parseFlowSpecRedirectConfig(map[string]any{
		"flowspec-redirect-check": leaf("false"),
		"group": map[string]any{"ix": map[string]any{
			"flowspec-redirect-check": leaf("true"),
			"peer": map[string]any{
				"a": map[string]any{"connection": remote("192.0.2.1")},
				"b": map[string]any{"connection": remote("192.0.2.2"), "flowspec-redirect-check": leaf("false")},
			},
		}},
		"peer": map[string]any{"c": map[string]any{"connection": remote("192.0.2.3")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for ip, want := range map[string]bool{"192.0.2.1": true, "192.0.2.2": false, "192.0.2.3": false} {
		if got := cfg.peers[configjsonKey(ip)]; got != want {
			t.Errorf("peer %s check = %v, want %v", ip, got, want)
		}
	}
	if cfg.base {
		t.Error("bgp level false read as true")
	}
	if empty, err := parseFlowSpecRedirectConfig(map[string]any{}); err != nil || !empty.base {
		t.Errorf("no leaf anywhere: base = %v, err = %v; want the check on", empty.base, err)
	}
	if _, err := parseFlowSpecRedirectConfig(map[string]any{"flowspec-redirect-check": leaf("maybe")}); err == nil {
		t.Error("a non-boolean value was accepted")
	}
}

func configjsonKey(ip string) configjson.PeerConfigKey { return configjson.PeerConfigKey{ID: ip} }
