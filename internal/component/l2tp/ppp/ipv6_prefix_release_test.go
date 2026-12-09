// Design: docs/research/l2tpv2-ze-integration.md -- DHCPv6-PD prefix delegation and Release
// Related: ipv6_service.go -- handleRelease, releaseLease, cleanupPrefix
// Related: start_session.go -- PrefixDelegation

package ppp

import (
	"bytes"
	"context"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"
)

// oneSlotPrefixPool hands out one prefix and takes it back, recording every
// release. Safe for concurrent use: the DHCPv6 worker allocates and releases,
// and the test goroutine stops the service.
type oneSlotPrefixPool struct {
	mu       sync.Mutex
	prefix   netip.Prefix
	held     bool
	releases []netip.Prefix
}

func (pool *oneSlotPrefixPool) allocate() (netip.Prefix, bool) {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	if pool.held {
		return netip.Prefix{}, false
	}
	pool.held = true
	return pool.prefix, true
}

func (pool *oneSlotPrefixPool) release(prefix netip.Prefix) {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	pool.held = false
	pool.releases = append(pool.releases, prefix)
}

func (pool *oneSlotPrefixPool) released() []netip.Prefix {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	return slices.Clone(pool.releases)
}

// exchangeDHCPv6 sends request through the carrier's DHCPv6 lane and returns
// the parsed answer of the session's worker.
func exchangeDHCPv6(t *testing.T, carrier *allocatorServiceCarrier, request []byte, wantType uint8) *dHCPv6Message {
	t.Helper()
	carrier.requests <- request
	select {
	case response := <-carrier.replies:
		reply, err := parseDHCPv6(response.payload)
		if err != nil {
			t.Fatal(err)
		}
		if reply.Type != wantType {
			t.Fatalf("DHCPv6 answer type = %d, want %d", reply.Type, wantType)
		}
		return reply
	case <-time.After(2 * time.Second):
		t.Fatal("the session's DHCPv6 worker did not answer")
		return nil
	}
}

// VALIDATES: the PrefixDelegation a transport puts on StartSession reaches the
// IPv6 service the session starts, and a DHCPv6 Release returns the delegated
// prefix to the pool at once while the session and its service stay up: the
// next Solicit gets the same prefix from a one-slot pool, and a teardown after
// the Release returns nothing a second time.
// PREVENTS: the session starting its DHCPv6 server with no allocator or
// releaser, so a released prefix stayed held until the session ended.
func TestSessionReleaseReturnsDelegatedPrefixWhileUp(t *testing.T) {
	session, _, _ := newRFC1661Session(LCPStateOpened)
	handle := testHandleFor(session)
	backend, ok := handle.backend.(*fakeBackend)
	if !ok {
		t.Fatalf("session backend = %T, want *fakeBackend", handle.backend)
	}
	carrier := &allocatorServiceCarrier{
		serviceTestCarrier: newServiceCarrier(),
		requests:           make(chan []byte, 1), replies: make(chan allocatorCarrierReply, 4),
	}
	handle.openIPv6Carrier = func(context.Context) (IPv6Carrier, error) { return carrier, nil }
	session.localInterfaceID = [8]byte{2, 0, 0, 0, 0, 0, 0, 1}
	session.peerInterfaceID = [8]byte{2, 0, 0, 0, 0, 0, 0, 2}
	session.peerInterfaceIDNegotiated = true
	pool := &oneSlotPrefixPool{prefix: netip.MustParsePrefix("2001:db8:77::/48")}
	session.prefixDelegation = PrefixDelegation{Allocate: pool.allocate, Release: pool.release}

	if err := session.afterLCPOpenIPv6Service(); err != nil {
		t.Fatal(err)
	}
	if session.ipv6Svc == nil {
		t.Fatal("the IPv6 service did not start")
	}
	stopped := false
	t.Cleanup(func() {
		if !stopped {
			if err := session.stopIPv6Service(); err != nil {
				t.Error(err)
			}
		}
	})
	awaitServiceCarrier(t, carrier.dhcpStarted)

	server := DHCPv6DUID{Type: DUIDTypeLL, HWType: 1, ID: session.localInterfaceID[:]}
	client := DHCPv6DUID{Type: DUIDTypeLL, HWType: 1, ID: []byte{2, 0, 0, 0, 0, 2}}
	advertise := exchangeDHCPv6(t, carrier, buildSolicit([3]byte{1, 0, 1}, client, 1), DHCPv6Advertise)
	if soleIAPD(t, advertise) == nil || soleIAPD(t, advertise).Prefix == nil || soleIAPD(t, advertise).Prefix.Prefix != pool.prefix {
		t.Fatalf("Advertise did not carry the pool's prefix: %+v", soleIAPD(t, advertise))
	}
	request := buildRenew([3]byte{1, 0, 2}, client, server, 1)
	request[0] = DHCPv6Request
	exchangeDHCPv6(t, carrier, request, DHCPv6Reply)
	if len(backend.RouteAddCalls()) != 1 {
		t.Fatalf("delegated route adds = %+v, want one", backend.RouteAddCalls())
	}

	release := exchangeDHCPv6(t, carrier, buildRelease([3]byte{1, 0, 3}, client, server, 1, pool.prefix), DHCPv6Reply)
	if release.StatusCode == nil || *release.StatusCode != D6StatusSuccess || soleIAPD(t, release) != nil {
		t.Fatalf("Release answer = status %v IA_PD %+v, want Success and no IA", release.StatusCode, soleIAPD(t, release))
	}
	if got := pool.released(); !slices.Equal(got, []netip.Prefix{pool.prefix}) {
		t.Fatalf("released after the DHCPv6 Release = %v, want [%s] at once", got, pool.prefix)
	}
	if len(backend.RouteRemoveCalls()) != 1 {
		t.Fatalf("delegated route removals after Release = %+v, want one", backend.RouteRemoveCalls())
	}
	if slices.Contains(carrier.snapshot(), "carrier-close") {
		t.Fatal("the Release closed the session's IPv6 carrier; the session must stay up")
	}

	again := exchangeDHCPv6(t, carrier, buildSolicit([3]byte{1, 0, 4}, client, 1), DHCPv6Advertise)
	if soleIAPD(t, again) == nil || soleIAPD(t, again).Prefix == nil || soleIAPD(t, again).Prefix.Prefix != pool.prefix {
		t.Fatalf("a Solicit after the Release did not get the returned prefix: %+v", soleIAPD(t, again))
	}
	request = buildRenew([3]byte{1, 0, 6}, client, server, 1)
	request[0] = DHCPv6Request
	exchangeDHCPv6(t, carrier, request, DHCPv6Reply)
	exchangeDHCPv6(t, carrier, buildRelease([3]byte{1, 0, 5}, client, server, 1, pool.prefix), DHCPv6Reply)

	stopped = true
	if err := session.stopIPv6Service(); err != nil {
		t.Fatal(err)
	}
	if got := pool.released(); len(got) != 2 {
		t.Fatalf("releases after teardown = %v, want the two Releases only", got)
	}
}

// VALIDATES: a Release returns only the lease it names in the IA the lease is
// bound to (RFC 9915 Sections 18.2.7 and 18.3.7), and answers NoBinding inside
// an IA_PD for an IA this server holds no binding for.
// PREVENTS: a Release that names another lease, or none, returning the
// subscriber's live prefix to the pool for another subscriber to receive.
func TestReleaseReturnsOnlyTheBoundLease(t *testing.T) {
	var released []netip.Prefix
	svc := newIPv6Service(iPv6ServiceConfig{
		PeerInterfaceID: [8]byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff, 0x00, 0x11},
		Dataplane:       newTestSessionHandle(&fakeBackend{}, "ppp0"),
		ReleasePrefix:   func(prefix netip.Prefix) { released = append(released, prefix) },
	})
	server := testServerID()
	client := DHCPv6DUID{Type: DUIDTypeLL, HWType: 1, ID: []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}}
	prefix := netip.MustParsePrefix("2001:db8:abcd::/48")
	solicit, err := parseDHCPv6(buildSolicit([3]byte{2, 0, 1}, client, 1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.handleDHCPv6(solicit, server, testAllocator(prefix)); err != nil {
		t.Fatal(err)
	}
	// RFC 9915 Section 18.3.2: the Request, not the Solicit, creates the
	// binding the Releases below are judged against.
	requestWire := buildRenew([3]byte{2, 0, 3}, client, server, 1)
	requestWire[0] = DHCPv6Request
	request, err := parseDHCPv6(requestWire)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.handleDHCPv6(request, server, nil); err != nil {
		t.Fatal(err)
	}
	release := func(iaid uint32, lease netip.Prefix) ([]byte, *dHCPv6Message) {
		t.Helper()
		msg, err := parseDHCPv6(buildRelease([3]byte{2, 0, 2}, client, server, iaid, lease))
		if err != nil {
			t.Fatal(err)
		}
		raw, err := svc.handleDHCPv6(msg, server, nil)
		if err != nil {
			t.Fatal(err)
		}
		reply, err := parseDHCPv6(raw)
		if err != nil {
			t.Fatal(err)
		}
		if reply.Type != DHCPv6Reply || reply.StatusCode == nil || *reply.StatusCode != D6StatusSuccess {
			t.Fatalf("Release answer type %d status %v, want Reply with Success", reply.Type, reply.StatusCode)
		}
		return raw, reply
	}
	noBinding := []byte{0, byte(D6OptStatusCode), 0, 2, 0, byte(D6StatusNoBinding)}

	if _, reply := release(1, netip.MustParsePrefix("2001:db8:ffff::/48")); soleIAPD(t, reply) != nil || len(released) != 0 {
		t.Fatalf("a Release naming another lease: IA_PD %+v, released %v; want the bound lease kept", soleIAPD(t, reply), released)
	}
	if _, reply := release(1, netip.Prefix{}); soleIAPD(t, reply) != nil || len(released) != 0 {
		t.Fatalf("a Release naming no lease: IA_PD %+v, released %v; want the bound lease kept", soleIAPD(t, reply), released)
	}
	raw, reply := release(7, prefix)
	if soleIAPD(t, reply) == nil || soleIAPD(t, reply).IAID != 7 || soleIAPD(t, reply).Prefix != nil || !bytes.HasSuffix(raw, noBinding) {
		t.Fatalf("a Release for an unbound IA answered %x, want IA_PD 7 carrying only NoBinding", raw)
	}
	if len(released) != 0 {
		t.Fatalf("a Release for an unbound IA released %v", released)
	}

	if _, reply := release(1, prefix); soleIAPD(t, reply) != nil || !slices.Equal(released, []netip.Prefix{prefix}) {
		t.Fatalf("the Release of the bound lease: IA_PD %+v, released %v; want [%s]", soleIAPD(t, reply), released, prefix)
	}
	raw, reply = release(1, prefix)
	if soleIAPD(t, reply) == nil || soleIAPD(t, reply).IAID != 1 || !bytes.HasSuffix(raw, noBinding) || len(released) != 1 {
		t.Fatalf("a repeated Release answered %x and released %v, want NoBinding and no second release", raw, released)
	}
	if err := svc.Stop(); err != nil {
		t.Fatal(err)
	}
	if len(released) != 1 {
		t.Fatalf("Stop after the Release released again: %v", released)
	}
}
