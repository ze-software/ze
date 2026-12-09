package ppp

import (
	"bytes"
	"log/slog"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newTestIPv6Service() (*IPv6Service, *fakeBackend) {
	fb := &fakeBackend{}
	svc := newIPv6Service(iPv6ServiceConfig{
		TunnelID:        1,
		SessionID:       2,
		PeerInterfaceID: [8]byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff, 0x00, 0x11},
		Dataplane:       newTestSessionHandle(fb, "ppp0"),
	})
	return svc, fb
}

func newTestIPv6ServiceWithRelease(released *atomic.Value) *IPv6Service {
	return newIPv6Service(iPv6ServiceConfig{
		TunnelID:        1,
		SessionID:       2,
		PeerInterfaceID: [8]byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff, 0x00, 0x11},
		Dataplane:       newTestSessionHandle(&fakeBackend{}, "ppp0"),
		ReleasePrefix: func(p netip.Prefix) {
			released.Store(p)
		},
	})
}

func testAllocator(prefix netip.Prefix) func() (netip.Prefix, bool) {
	called := false
	return func() (netip.Prefix, bool) {
		if called {
			return netip.Prefix{}, false
		}
		called = true
		return prefix, true
	}
}

func testExhaustedAllocator() func() (netip.Prefix, bool) {
	return func() (netip.Prefix, bool) {
		return netip.Prefix{}, false
	}
}

func TestHandleDHCPv6SolicitAllocatesPrefix(t *testing.T) {
	svc, _ := newTestIPv6Service()
	srv := testServerID()
	prefix := netip.MustParsePrefix("2001:db8:abcd::/48")

	clientDUID := DHCPv6DUID{Type: DUIDTypeLL, HWType: 1, ID: []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}}
	solicit := buildSolicit([3]byte{0x12, 0x34, 0x56}, clientDUID, 1)
	msg, err := parseDHCPv6(solicit)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := svc.handleDHCPv6(msg, srv, testAllocator(prefix))
	if err != nil {
		t.Fatal(err)
	}
	if resp == nil {
		t.Fatal("expected response")
	}

	reply, err := parseDHCPv6(resp)
	if err != nil {
		t.Fatal(err)
	}
	if reply.Type != DHCPv6Advertise {
		t.Errorf("type = %d, want %d (Advertise)", reply.Type, DHCPv6Advertise)
	}
	if soleIAPD(t, reply) == nil || soleIAPD(t, reply).Prefix == nil {
		t.Fatal("missing IA_PD/prefix in Advertise")
	}
	if soleIAPD(t, reply).Prefix.Prefix != prefix {
		t.Errorf("prefix = %s, want %s", soleIAPD(t, reply).Prefix.Prefix, prefix)
	}
}

func TestHandleDHCPv6SolicitNilAllocator(t *testing.T) {
	svc, _ := newTestIPv6Service()
	srv := testServerID()

	clientDUID := DHCPv6DUID{Type: DUIDTypeLL, HWType: 1, ID: []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}}
	solicit := buildSolicit([3]byte{0x12, 0x34, 0x56}, clientDUID, 1)
	msg, err := parseDHCPv6(solicit)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := svc.handleDHCPv6(msg, srv, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp == nil {
		t.Fatal("expected NoPrefixAvail response")
	}

	// RFC 9915 Sections 18.3.1 and 18.3.9: a Solicit is answered by an
	// Advertise whose IA_PD carries NoPrefixAvail when no prefix can be
	// assigned to it.
	reply, err := parseDHCPv6(resp)
	if err != nil {
		t.Fatal(err)
	}
	if reply.Type != DHCPv6Advertise || reply.StatusCode != nil {
		t.Fatalf("answer type %d top-level status %v, want an Advertise with no top-level status", reply.Type, reply.StatusCode)
	}
	if want := noPrefixAvailIAPD(1, noPoolStatusMessage); !bytes.HasSuffix(resp, want) {
		t.Fatalf("answer %x does not end with IA_PD 1 carrying NoPrefixAvail %x", resp, want)
	}
}

func TestHandleDHCPv6RequestInstallsRoute(t *testing.T) {
	svc, fb := newTestIPv6Service()
	srv := testServerID()
	prefix := netip.MustParsePrefix("2001:db8:abcd::/48")

	clientDUID := DHCPv6DUID{Type: DUIDTypeLL, HWType: 1, ID: []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}}

	solicit := buildSolicit([3]byte{0x12, 0x34, 0x56}, clientDUID, 1)
	msg, _ := parseDHCPv6(solicit)
	if _, err := svc.handleDHCPv6(msg, srv, testAllocator(prefix)); err != nil {
		t.Fatal(err)
	}

	req := buildRenew([3]byte{0x12, 0x34, 0x57}, clientDUID, srv, 1)
	req[0] = DHCPv6Request
	msg, _ = parseDHCPv6(req)

	resp, err := svc.handleDHCPv6(msg, srv, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp == nil {
		t.Fatal("expected response")
	}

	reply, _ := parseDHCPv6(resp)
	if reply.Type != DHCPv6Reply {
		t.Errorf("type = %d, want %d (Reply)", reply.Type, DHCPv6Reply)
	}

	routes := fb.RouteAddCalls()
	if len(routes) != 1 {
		t.Fatalf("route adds = %d, want 1", len(routes))
	}
	if routes[0].dest != "2001:db8:abcd::/48" {
		t.Errorf("route dest = %s, want 2001:db8:abcd::/48", routes[0].dest)
	}
	wantGW := "fe80::aabb:ccdd:eeff:11"
	if routes[0].gateway != wantGW {
		t.Errorf("route gw = %s, want %s", routes[0].gateway, wantGW)
	}
}

func TestHandleDHCPv6RequestWrongServerID(t *testing.T) {
	svc, _ := newTestIPv6Service()
	srv := testServerID()
	prefix := netip.MustParsePrefix("2001:db8:abcd::/48")

	clientDUID := DHCPv6DUID{Type: DUIDTypeLL, HWType: 1, ID: []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}}

	solicit := buildSolicit([3]byte{0x12, 0x34, 0x56}, clientDUID, 1)
	msg, _ := parseDHCPv6(solicit)
	if _, err := svc.handleDHCPv6(msg, srv, testAllocator(prefix)); err != nil {
		t.Fatal(err)
	}

	wrongServer := DHCPv6DUID{Type: DUIDTypeEN, EnterpriseNum: 99999, ID: []byte{0xff}}
	req := buildRenew([3]byte{0x12, 0x34, 0x57}, clientDUID, wrongServer, 1)
	req[0] = DHCPv6Request
	msg, _ = parseDHCPv6(req)

	resp, err := svc.handleDHCPv6(msg, srv, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp != nil {
		t.Error("expected nil response for wrong ServerID")
	}
}

func TestHandleDHCPv6ReleaseRemovesRoute(t *testing.T) {
	svc, fb := newTestIPv6Service()
	srv := testServerID()
	prefix := netip.MustParsePrefix("2001:db8:abcd::/48")

	clientDUID := DHCPv6DUID{Type: DUIDTypeLL, HWType: 1, ID: []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}}

	solicit := buildSolicit([3]byte{0x01, 0x02, 0x03}, clientDUID, 1)
	msg, _ := parseDHCPv6(solicit)
	if _, err := svc.handleDHCPv6(msg, srv, testAllocator(prefix)); err != nil {
		t.Fatal(err)
	}

	reqBuf := buildRenew([3]byte{0x01, 0x02, 0x04}, clientDUID, srv, 1)
	reqBuf[0] = DHCPv6Request
	msg, _ = parseDHCPv6(reqBuf)
	if _, err := svc.handleDHCPv6(msg, srv, nil); err != nil {
		t.Fatal(err)
	}

	relBuf := buildRelease([3]byte{0x01, 0x02, 0x05}, clientDUID, srv, 1, prefix)
	msg, _ = parseDHCPv6(relBuf)
	resp, err := svc.handleDHCPv6(msg, srv, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp == nil {
		t.Fatal("expected response")
	}

	removes := fb.RouteRemoveCalls()
	if len(removes) != 1 {
		t.Fatalf("route removes = %d, want 1", len(removes))
	}
	if removes[0].dest != "2001:db8:abcd::/48" {
		t.Errorf("removed route dest = %s", removes[0].dest)
	}
}

func TestHandleDHCPv6ReleaseCallsReleasePrefix(t *testing.T) {
	var released atomic.Value
	svc := newTestIPv6ServiceWithRelease(&released)
	srv := testServerID()
	prefix := netip.MustParsePrefix("2001:db8:abcd::/48")

	clientDUID := DHCPv6DUID{Type: DUIDTypeLL, HWType: 1, ID: []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}}

	solicit := buildSolicit([3]byte{0x01, 0x02, 0x03}, clientDUID, 1)
	msg, _ := parseDHCPv6(solicit)
	if _, err := svc.handleDHCPv6(msg, srv, testAllocator(prefix)); err != nil {
		t.Fatal(err)
	}

	reqBuf := buildRenew([3]byte{0x01, 0x02, 0x04}, clientDUID, srv, 1)
	reqBuf[0] = DHCPv6Request
	msg, _ = parseDHCPv6(reqBuf)
	if _, err := svc.handleDHCPv6(msg, srv, nil); err != nil {
		t.Fatal(err)
	}

	relBuf := buildRelease([3]byte{0x01, 0x02, 0x05}, clientDUID, srv, 1, prefix)
	msg, _ = parseDHCPv6(relBuf)
	if _, err := svc.handleDHCPv6(msg, srv, nil); err != nil {
		t.Fatal(err)
	}

	got, ok := released.Load().(netip.Prefix)
	if !ok {
		t.Fatal("ReleasePrefix not called")
	}
	if got != prefix {
		t.Errorf("released prefix = %s, want %s", got, prefix)
	}
}

func TestHandleDHCPv6PoolExhaustedReturnsNoPrefixAvail(t *testing.T) {
	svc, _ := newTestIPv6Service()
	srv := testServerID()

	clientDUID := DHCPv6DUID{Type: DUIDTypeLL, HWType: 1, ID: []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}}
	solicit := buildSolicit([3]byte{0xab, 0xcd, 0xef}, clientDUID, 1)
	msg, _ := parseDHCPv6(solicit)

	resp, err := svc.handleDHCPv6(msg, srv, testExhaustedAllocator())
	if err != nil {
		t.Fatal(err)
	}
	if resp == nil {
		t.Fatal("expected NoPrefixAvail response")
	}

	// RFC 9915 Section 18.3.1 answers a Solicit with an Advertise, and Section
	// 18.3.9 puts NoPrefixAvail inside the IA_PD no prefix can be assigned to.
	reply, _ := parseDHCPv6(resp)
	if reply.Type != DHCPv6Advertise || reply.StatusCode != nil {
		t.Fatalf("answer type %d top-level status %v, want an Advertise with no top-level status", reply.Type, reply.StatusCode)
	}
	if want := noPrefixAvailIAPD(1, poolExhaustedStatusMessage); !bytes.HasSuffix(resp, want) {
		t.Fatalf("answer %x does not end with IA_PD 1 carrying NoPrefixAvail %x", resp, want)
	}
}

func TestHandleDHCPv6StopCleansUpRoute(t *testing.T) {
	svc, fb := newTestIPv6Service()
	srv := testServerID()
	prefix := netip.MustParsePrefix("2001:db8:abcd::/48")

	clientDUID := DHCPv6DUID{Type: DUIDTypeLL, HWType: 1, ID: []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}}

	solicit := buildSolicit([3]byte{0x01, 0x02, 0x03}, clientDUID, 1)
	msg, _ := parseDHCPv6(solicit)
	if _, err := svc.handleDHCPv6(msg, srv, testAllocator(prefix)); err != nil {
		t.Fatal(err)
	}

	reqBuf := buildRenew([3]byte{0x01, 0x02, 0x04}, clientDUID, srv, 1)
	reqBuf[0] = DHCPv6Request
	msg, _ = parseDHCPv6(reqBuf)
	if _, err := svc.handleDHCPv6(msg, srv, nil); err != nil {
		t.Fatal(err)
	}

	if err := svc.Stop(); err != nil {
		t.Fatal(err)
	}

	removes := fb.RouteRemoveCalls()
	if len(removes) != 1 {
		t.Fatalf("Stop should remove route, got %d removes", len(removes))
	}
}

func TestHandleDHCPv6StopReleasesPrefixToPool(t *testing.T) {
	var released atomic.Value
	svc := newTestIPv6ServiceWithRelease(&released)
	srv := testServerID()
	prefix := netip.MustParsePrefix("2001:db8:abcd::/48")

	clientDUID := DHCPv6DUID{Type: DUIDTypeLL, HWType: 1, ID: []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}}

	solicit := buildSolicit([3]byte{0x01, 0x02, 0x03}, clientDUID, 1)
	msg, _ := parseDHCPv6(solicit)
	if _, err := svc.handleDHCPv6(msg, srv, testAllocator(prefix)); err != nil {
		t.Fatal(err)
	}

	if err := svc.Stop(); err != nil {
		t.Fatal(err)
	}

	got, ok := released.Load().(netip.Prefix)
	if !ok {
		t.Fatal("Stop did not call ReleasePrefix")
	}
	if got != prefix {
		t.Errorf("released prefix = %s, want %s", got, prefix)
	}
}

func TestHandleDHCPv6LifetimeDefaults(t *testing.T) {
	svc := newIPv6Service(iPv6ServiceConfig{
		PeerInterfaceID: [8]byte{},
		Dataplane:       newTestSessionHandle(&fakeBackend{}, "ppp0"),
	})
	if svc.lifetimes.T1 != 302400 {
		t.Errorf("T1 = %d, want 302400", svc.lifetimes.T1)
	}
	if svc.lifetimes.ValidLifetime != 2592000 {
		t.Errorf("ValidLifetime = %d, want 2592000", svc.lifetimes.ValidLifetime)
	}

	svc2 := newIPv6Service(iPv6ServiceConfig{
		PeerInterfaceID: [8]byte{},
		Dataplane:       newTestSessionHandle(&fakeBackend{}, "ppp0"),
		Lifetimes:       DHCPv6Lifetimes{T1: 100, T2: 200, PrefLifetime: 300, ValidLifetime: 400},
	})
	if svc2.lifetimes.T1 != 100 {
		t.Errorf("custom T1 = %d, want 100", svc2.lifetimes.T1)
	}
}

func TestPeerLinkLocal(t *testing.T) {
	id := [8]byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77}
	got := linkLocalFromInterfaceID(id)
	want := netip.MustParseAddr("fe80::11:2233:4455:6677")
	if got != want {
		t.Errorf("peerLinkLocal = %s, want %s", got, want)
	}
}

func TestDUIDEqual(t *testing.T) {
	a := &DHCPv6DUID{Type: DUIDTypeEN, EnterpriseNum: 12345, ID: []byte{0x01, 0x02}}
	b := &DHCPv6DUID{Type: DUIDTypeEN, EnterpriseNum: 12345, ID: []byte{0x01, 0x02}}
	c := &DHCPv6DUID{Type: DUIDTypeEN, EnterpriseNum: 99999, ID: []byte{0x01, 0x02}}

	if !duidEqual(a, b) {
		t.Error("identical DUIDs should be equal")
	}
	if duidEqual(a, c) {
		t.Error("different DUIDs should not be equal")
	}
	if duidEqual(a, nil) {
		t.Error("non-nil and nil should not be equal")
	}
	if !duidEqual(nil, nil) {
		t.Error("two nils should be equal")
	}
}

// TestIPv6ServiceRefusesUnnegotiatedIdentifier pins the AC-7 guard at
// afterLCPOpenIPv6Service (internal/component/l2tp/ppp/session_run.go): when
// IPv6CP reaches Opened without ever negotiating the peer's
// Interface-Identifier -- the peer never sends an Interface-Identifier
// option, evalIPv6CPRequest Naks the first such Configure-Request and
// Acks the second (AC-10's one-shot rule), so IPv6CP reaches Opened
// with peerInterfaceIDNegotiated (session.go) still false --
// startIPv6Service MUST NOT run, no EventSessionIPAssigned{ipv6} may
// be emitted (it would carry the all-zero identifier peerLinkLocal
// turns into fe80::), and the session stays up: EventSessionUp still
// fires because IPv6CP is an independent NCP (RFC 5072; RFC 1661
// Section 2).
//
// VALIDATES: AC-7. completeIPv6CPMissingOption plays a peer that never
// sends the option through both rounds of the one-shot exchange, so
// IPv6CP reaches Opened with no negotiated identifier by the RFC's own
// missing-option path rather than by an unfixed Ack-on-first-request
// bug. What this test checks is what a session with no negotiated
// identifier is allowed to do once Opened; the verdict itself is
// TestIPv6CPMissingOptionIsNakedOnce (ncp_test.go).
// PREVENTS: a zero peerInterfaceID reaching peerLinkLocal /
// installRoute / the session-up event as if it were the peer's real
// address (ai/rules/principles.md).
func TestIPv6ServiceRefusesUnnegotiatedIdentifier(t *testing.T) {
	const startAttemptLog = "IPv6 service start failed"

	w := &captureWriter{}
	logger := slog.New(slog.NewTextHandler(w, nil))
	td := newNCPTestDriverIPLogged(t, &StartSession{DisableIPCP: true}, autoAcceptIP, logger)
	defer td.cleanup()

	td.completeIPv6CPMissingOption(t)

	// onNCPOpened (ncp.go) runs, and would send EventSessionIPAssigned,
	// strictly before afterLCPOpen (session_run.go) sends EventSessionUp
	// -- both write to the same eventsOut channel -- so the FIRST event
	// tells us whether the guard fired. EventSessionUp is the driver's
	// only enabled NCP completing (DisableIPCP), so it is also the only
	// event expected at all.
	ev := td.waitForEvent(t, 2*time.Second)
	if _, ok := ev.(EventSessionUp); !ok {
		t.Fatalf("first event after IPv6CP opened without a negotiated identifier = %#v, want EventSessionUp", ev)
	}

	// Confirm no EventSessionIPAssigned{ipv6} trails it either.
	if _, ok := waitForEventOfType[EventSessionIPAssigned](t, td.driver.EventsOut(), 200*time.Millisecond); ok {
		t.Fatal("EventSessionIPAssigned emitted for an unnegotiated peer identifier")
	}

	got := w.String()
	if strings.Contains(got, startAttemptLog) {
		t.Errorf("IPv6 service was started for an unnegotiated peer identifier; log = %q", got)
	}
	if !strings.Contains(got, "without a negotiated peer interface identifier") {
		t.Errorf("the refusal was not logged with its reason; log = %q", got)
	}
}

// TestIPv6ServiceInstallsNegotiatedLinkLocal proves the IPv6 service gives
// pppN the link-local pair IPv6CP negotiated and takes it away on Stop.
// Linux does not autoconfigure a link-local address on ARPHRD_PPP, so without
// this the RA sender has no link-local source.
//
// VALIDATES: RFC 5072 Section 5 link-local formation from the local and peer
// interface identifiers, installed as fe80::<local>/64 peer fe80::<peer>/64.
// PREVENTS: Router Advertisements on pppN sent with no link-local source
// (RFC 4861 Section 4.2).
func TestIPv6ServiceInstallsNegotiatedLinkLocal(t *testing.T) {
	fb := &fakeBackend{}
	svc := newIPv6Service(iPv6ServiceConfig{
		LocalInterfaceID: [8]byte{0x02, 0x00, 0x00, 0xff, 0xfe, 0x00, 0x00, 0x01},
		PeerInterfaceID:  [8]byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff, 0x00, 0x11},
		Dataplane:        newTestSessionHandle(fb, "ppp0"),
	})
	if err := svc.installLinkLocal(); err != nil {
		t.Fatal(err)
	}
	want := p2pCall{name: "ppp0", local: "fe80::200:ff:fe00:1/64", peer: "fe80::aabb:ccdd:eeff:11/64"}
	if len(fb.p2pCalls) != 1 || fb.p2pCalls[0] != want {
		t.Fatalf("p2p calls = %+v, want [%+v]", fb.p2pCalls, want)
	}
	if err := svc.Stop(); err != nil {
		t.Fatal(err)
	}
	if len(fb.addrRemoves) != 1 || fb.addrRemoves[0] != (addrCall{"ppp0", "fe80::200:ff:fe00:1/64"}) {
		t.Fatalf("address removals = %+v, want the link-local only", fb.addrRemoves)
	}
	if err := svc.Stop(); err != nil {
		t.Fatal(err)
	}
	if len(fb.addrRemoves) != 1 {
		t.Fatalf("a second Stop removed again: %+v", fb.addrRemoves)
	}
}
