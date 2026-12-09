// Design: docs/research/l2tpv2-ze-integration.md -- DHCPv6-PD Renew and Rebind
// Related: ipv6_service.go -- handleRenew, handleRebind, boundPrefix, namesStalePrefix
// Related: dhcpv6.go -- dhcpv6Reply.statusIAPD, the NoBinding IA_PD

package ppp

import (
	"bytes"
	"net/netip"
	"slices"
	"testing"
)

// The octets the Renew and Rebind tests exchange, written out in full.
var (
	// Server Identifier option: DUID-EN (2), enterprise 12345, identifier
	// 01 02, the DUID testServerID returns.
	leaseServerIDOption = []byte{0x00, 0x02, 0x00, 0x08, 0x00, 0x02, 0x00, 0x00, 0x30, 0x39, 0x01, 0x02}
	// Client Identifier option: DUID-LL (3), hardware type 1, aa:bb:cc:dd:ee:ff.
	leaseClientIDOption = []byte{0x00, 0x01, 0x00, 0x0a, 0x00, 0x03, 0x00, 0x01, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}
	// The 16 octets of 2001:db8:abcd::, the prefix the pool delegates.
	leaseBoundPrefix = []byte{0x20, 0x01, 0x0d, 0xb8, 0xab, 0xcd, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	// The 16 octets of 2001:db8:ffff::, a prefix the session does not hold.
	leaseForeignPrefix = []byte{0x20, 0x01, 0x0d, 0xb8, 0xff, 0xff, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
)

// leaseWire joins wire fragments into one message.
func leaseWire(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

// leaseIAPD is the IA_PD a client sends: IAID iaid with T1 and T2 zero, and
// an IA Prefix with zero lifetimes naming the /48 prefix, or no IA Prefix
// when prefix is nil.
func leaseIAPD(iaid byte, prefix []byte) []byte {
	if prefix == nil {
		return []byte{0x00, 0x19, 0x00, 0x0c, 0, 0, 0, iaid, 0, 0, 0, 0, 0, 0, 0, 0}
	}
	return leaseWire([]byte{
		0x00, 0x19, 0x00, 0x29, 0, 0, 0, iaid, 0, 0, 0, 0, 0, 0, 0, 0,
		0x00, 0x1a, 0x00, 0x19, 0, 0, 0, 0, 0, 0, 0, 0, 0x30,
	}, prefix)
}

// leaseExtendedIAPD is the IA_PD a Reply carries for a renewed lease: IAID
// iaid, T1 1000 and T2 1600, and the bound prefix with preferred lifetime 2000
// and valid lifetime 4000, the lifetimes newLeaseService configures.
func leaseExtendedIAPD(iaid byte) []byte {
	return leaseWire([]byte{
		0x00, 0x19, 0x00, 0x29, 0, 0, 0, iaid, 0x00, 0x00, 0x03, 0xe8, 0x00, 0x00, 0x06, 0x40,
		0x00, 0x1a, 0x00, 0x19, 0x00, 0x00, 0x07, 0xd0, 0x00, 0x00, 0x0f, 0xa0, 0x30,
	}, leaseBoundPrefix)
}

// leaseNoBindingIAPD is the IA_PD a Reply carries for an IA with no binding:
// IAID iaid, T1 and T2 zero, and a Status Code option holding NoBinding (3)
// and the 25-octet status message "no binding for this IA_PD".
func leaseNoBindingIAPD(iaid byte) []byte {
	return leaseWire([]byte{
		0x00, 0x19, 0x00, 0x2b, 0, 0, 0, iaid, 0, 0, 0, 0, 0, 0, 0, 0,
		0x00, 0x0d, 0x00, 0x1b, 0x00, 0x03,
	}, []byte("no binding for this IA_PD"))
}

// newLeaseService starts an IPv6 service with explicit lifetimes and binds
// 2001:db8:abcd::/48 to IA_PD 1 through a Solicit and a Request, as a client
// does. It returns the service, its backend and the prefixes it released.
func newLeaseService(t *testing.T) (*IPv6Service, *fakeBackend, *[]netip.Prefix) {
	t.Helper()
	backend := &fakeBackend{}
	released := &[]netip.Prefix{}
	svc := newIPv6Service(iPv6ServiceConfig{
		PeerInterfaceID: [8]byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff, 0x00, 0x11},
		Dataplane:       newTestSessionHandle(backend, "ppp0"),
		Lifetimes:       DHCPv6Lifetimes{T1: 1000, T2: 1600, PrefLifetime: 2000, ValidLifetime: 4000},
		ReleasePrefix:   func(prefix netip.Prefix) { *released = append(*released, prefix) },
	})
	client := DHCPv6DUID{Type: DUIDTypeLL, HWType: 1, ID: []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}}
	solicit, err := parseDHCPv6(buildSolicit([3]byte{3, 0, 1}, client, 1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.handleDHCPv6(solicit, testServerID(), testAllocator(netip.MustParsePrefix("2001:db8:abcd::/48"))); err != nil {
		t.Fatal(err)
	}
	requestWire := buildRenew([3]byte{3, 0, 2}, client, testServerID(), 1)
	requestWire[0] = DHCPv6Request
	request, err := parseDHCPv6(requestWire)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.handleDHCPv6(request, testServerID(), nil); err != nil {
		t.Fatal(err)
	}
	if len(backend.RouteAddCalls()) != 1 {
		t.Fatalf("delegated route adds after the Request = %+v, want one", backend.RouteAddCalls())
	}
	t.Cleanup(func() {
		if err := svc.Stop(); err != nil {
			t.Error(err)
		}
	})
	return svc, backend, released
}

// answerLease hands the wire message to the service's DHCPv6 message handler
// and returns its answer, nil when it sends none.
func answerLease(t *testing.T, svc *IPv6Service, wire []byte) []byte {
	t.Helper()
	msg, err := parseDHCPv6(wire)
	if err != nil {
		t.Fatal(err)
	}
	answer, err := svc.handleDHCPv6(msg, testServerID(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return answer
}

// assertLeaseKept fails when the bound lease left the pool or pppN.
func assertLeaseKept(t *testing.T, backend *fakeBackend, released *[]netip.Prefix) {
	t.Helper()
	if len(*released) != 0 {
		t.Fatalf("the bound lease went back to the pool: %v", *released)
	}
	if len(backend.RouteRemoveCalls()) != 0 {
		t.Fatalf("the bound lease's route was withdrawn: %+v", backend.RouteRemoveCalls())
	}
}

// VALIDATES: a Renew of the IA_PD the delegated prefix is bound to is answered
// by a Reply that carries the prefix back in that IA with the configured
// lifetimes and T1/T2 times (RFC 9915 Section 18.3.4), and the lease stays.
// PREVENTS: a Renew of a live lease going unanswered, so the subscriber loses
// its prefix when the valid lifetime runs out.
func TestRenewExtendsTheBoundLease(t *testing.T) {
	svc, backend, released := newLeaseService(t)

	renew := leaseWire([]byte{0x05, 0x31, 0x00, 0x01}, leaseClientIDOption, leaseServerIDOption, leaseIAPD(1, leaseBoundPrefix))
	want := leaseWire([]byte{0x07, 0x31, 0x00, 0x01}, leaseServerIDOption, leaseClientIDOption, leaseExtendedIAPD(1))
	if got := answerLease(t, svc, renew); !bytes.Equal(got, want) {
		t.Fatalf("Renew of the bound IA_PD answered\n%x\nwant\n%x", got, want)
	}
	assertLeaseKept(t, backend, released)
}

// VALIDATES: a Renew naming an IA_PD the server holds no binding for is
// answered by a Reply whose IA_PD carries only a NoBinding Status Code with a
// status message (RFC 9915 Section 18.3.4), whether the session holds a lease
// under another IAID or none at all; the bound lease stays and a later Renew
// of it is still extended. A Renew with no Server Identifier is discarded
// (RFC 9915 Section 16.6).
// PREVENTS: a Renew for any IAID being answered with the bound prefix, so a
// second IA_PD is told it holds a lease nobody delegated to it.
func TestRenewOfUnknownIAIDAnswersNoBinding(t *testing.T) {
	svc, backend, released := newLeaseService(t)

	renew := leaseWire([]byte{0x05, 0x32, 0x00, 0x01}, leaseClientIDOption, leaseServerIDOption, leaseIAPD(7, nil))
	want := leaseWire([]byte{0x07, 0x32, 0x00, 0x01}, leaseServerIDOption, leaseClientIDOption, leaseNoBindingIAPD(7))
	if got := answerLease(t, svc, renew); !bytes.Equal(got, want) {
		t.Fatalf("Renew of unbound IA_PD 7 answered\n%x\nwant\n%x", got, want)
	}
	assertLeaseKept(t, backend, released)

	renew = leaseWire([]byte{0x05, 0x32, 0x00, 0x02}, leaseClientIDOption, leaseServerIDOption, leaseIAPD(7, leaseBoundPrefix))
	want = leaseWire([]byte{0x07, 0x32, 0x00, 0x02}, leaseServerIDOption, leaseClientIDOption, leaseNoBindingIAPD(7))
	if got := answerLease(t, svc, renew); !bytes.Equal(got, want) {
		t.Fatalf("Renew naming the bound prefix in unbound IA_PD 7 answered\n%x\nwant\n%x", got, want)
	}
	assertLeaseKept(t, backend, released)

	renew = leaseWire([]byte{0x05, 0x32, 0x00, 0x03}, leaseClientIDOption, leaseIAPD(1, leaseBoundPrefix))
	if got := answerLease(t, svc, renew); got != nil {
		t.Fatalf("Renew with no Server Identifier answered %x, want it discarded", got)
	}

	renew = leaseWire([]byte{0x05, 0x32, 0x00, 0x04}, leaseClientIDOption, leaseServerIDOption, leaseIAPD(1, leaseBoundPrefix))
	want = leaseWire([]byte{0x07, 0x32, 0x00, 0x04}, leaseServerIDOption, leaseClientIDOption, leaseExtendedIAPD(1))
	if got := answerLease(t, svc, renew); !bytes.Equal(got, want) {
		t.Fatalf("Renew of the bound IA_PD after the NoBinding answers answered\n%x\nwant\n%x", got, want)
	}
	assertLeaseKept(t, backend, released)

	fresh, _ := newTestIPv6Service()
	renew = leaseWire([]byte{0x05, 0x32, 0x00, 0x05}, leaseClientIDOption, leaseServerIDOption, leaseIAPD(1, leaseBoundPrefix))
	want = leaseWire([]byte{0x07, 0x32, 0x00, 0x05}, leaseServerIDOption, leaseClientIDOption, leaseNoBindingIAPD(1))
	if got := answerLease(t, fresh, renew); !bytes.Equal(got, want) {
		t.Fatalf("Renew to a session holding no lease answered\n%x\nwant\n%x", got, want)
	}
}

// VALIDATES: a Rebind of the bound IA_PD is answered with the prefix and fresh
// lifetimes; an unbound IA_PD naming a prefix the session does not hold gets
// it back with lifetimes of zero; an unbound IA_PD naming no prefix, or the
// session's own prefix, gets NoBinding (RFC 9915 Section 18.3.5). A Rebind
// carrying a Server Identifier is discarded (RFC 9915 Section 16.7). No answer
// moves the bound lease.
// PREVENTS: a Rebind going unanswered, so a subscriber whose Renews were lost
// lets its prefix expire, and a stale prefix staying in use with no explicit
// notice that it is no longer valid.
func TestRebindFollowsRFC9915(t *testing.T) {
	svc, backend, released := newLeaseService(t)

	rebind := leaseWire([]byte{0x06, 0x33, 0x00, 0x01}, leaseClientIDOption, leaseIAPD(1, leaseBoundPrefix))
	want := leaseWire([]byte{0x07, 0x33, 0x00, 0x01}, leaseServerIDOption, leaseClientIDOption, leaseExtendedIAPD(1))
	if got := answerLease(t, svc, rebind); !bytes.Equal(got, want) {
		t.Fatalf("Rebind of the bound IA_PD answered\n%x\nwant\n%x", got, want)
	}

	rebind = leaseWire([]byte{0x06, 0x33, 0x00, 0x02}, leaseClientIDOption, leaseServerIDOption, leaseIAPD(1, leaseBoundPrefix))
	if got := answerLease(t, svc, rebind); got != nil {
		t.Fatalf("Rebind carrying a Server Identifier answered %x, want it discarded", got)
	}

	rebind = leaseWire([]byte{0x06, 0x33, 0x00, 0x03}, leaseClientIDOption, leaseIAPD(7, leaseForeignPrefix))
	want = leaseWire([]byte{0x07, 0x33, 0x00, 0x03}, leaseServerIDOption, leaseClientIDOption, []byte{
		0x00, 0x19, 0x00, 0x29, 0, 0, 0, 7, 0, 0, 0, 0, 0, 0, 0, 0,
		0x00, 0x1a, 0x00, 0x19, 0, 0, 0, 0, 0, 0, 0, 0, 0x30,
	}, leaseForeignPrefix)
	if got := answerLease(t, svc, rebind); !bytes.Equal(got, want) {
		t.Fatalf("Rebind naming a prefix the session does not hold answered\n%x\nwant\n%x", got, want)
	}

	rebind = leaseWire([]byte{0x06, 0x33, 0x00, 0x04}, leaseClientIDOption, leaseIAPD(7, nil))
	want = leaseWire([]byte{0x07, 0x33, 0x00, 0x04}, leaseServerIDOption, leaseClientIDOption, leaseNoBindingIAPD(7))
	if got := answerLease(t, svc, rebind); !bytes.Equal(got, want) {
		t.Fatalf("Rebind of unbound IA_PD 7 naming no prefix answered\n%x\nwant\n%x", got, want)
	}

	rebind = leaseWire([]byte{0x06, 0x33, 0x00, 0x05}, leaseClientIDOption, leaseIAPD(7, leaseBoundPrefix))
	want = leaseWire([]byte{0x07, 0x33, 0x00, 0x05}, leaseServerIDOption, leaseClientIDOption, leaseNoBindingIAPD(7))
	if got := answerLease(t, svc, rebind); !bytes.Equal(got, want) {
		t.Fatalf("Rebind naming the bound prefix in unbound IA_PD 7 answered\n%x\nwant\n%x", got, want)
	}

	assertLeaseKept(t, backend, released)
	if err := svc.Stop(); err != nil {
		t.Fatal(err)
	}
	if want := []netip.Prefix{netip.MustParsePrefix("2001:db8:abcd::/48")}; !slices.Equal(*released, want) {
		t.Fatalf("Stop released %v, want %v once", *released, want)
	}
}
