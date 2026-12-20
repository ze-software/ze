// Design: docs/research/l2tpv2-ze-integration.md -- DHCPv6-PD bindings and multi-IA answers
// Related: ipv6_service.go -- offerIAPD, offerReply, handleRenew, handleRebind, handleRelease
// Related: dhcpv6.go -- dhcpv6Reply, iaPDs, dhcpv6IAPD.Prefixes

package ppp

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"slices"
	"testing"
)

// Client Identifier option of a second client: DUID-LL (3), hardware type 1,
// 11:22:33:44:55:66.
var otherClientIDOption = []byte{0x00, 0x01, 0x00, 0x0a, 0x00, 0x03, 0x00, 0x01, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66}

// iaPrefixWire is an IA Prefix option (RFC 9915 Section 21.22) naming the /48
// whose 16 octets are prefix, with the given lifetimes.
func iaPrefixWire(preferred, valid uint32, prefix []byte) []byte {
	b := []byte{0x00, 0x1a, 0x00, 0x19}
	b = binary.BigEndian.AppendUint32(b, preferred)
	b = binary.BigEndian.AppendUint32(b, valid)
	b = append(b, 0x30)
	return append(b, prefix...)
}

// iaPDWire is an IA_PD option (RFC 9915 Section 21.21) with IAID iaid, the
// given T1 and T2, and options as its IA_PD-options.
func iaPDWire(iaid byte, t1, t2 uint32, options ...[]byte) []byte {
	body := leaseWire(options...)
	b := []byte{0x00, 0x19}
	b = binary.BigEndian.AppendUint16(b, uint16(12+len(body)))
	b = append(b, 0, 0, 0, iaid)
	b = binary.BigEndian.AppendUint32(b, t1)
	b = binary.BigEndian.AppendUint32(b, t2)
	return append(b, body...)
}

// statusWire is a Status Code option (RFC 9915 Section 21.13).
func statusWire(code uint16, message string) []byte {
	b := []byte{0x00, 0x0d}
	b = binary.BigEndian.AppendUint16(b, uint16(2+len(message)))
	b = binary.BigEndian.AppendUint16(b, code)
	return append(b, message...)
}

// noPrefixAvailIAPD is the IA_PD an Advertise or Reply carries for an IA_PD
// no prefix is assigned to: T1 and T2 zero, and NoPrefixAvail (6) with the
// status message.
func noPrefixAvailIAPD(iaid byte, message string) []byte {
	return iaPDWire(iaid, 0, 0, statusWire(D6StatusNoPrefixAvail, message))
}

// releaseNoBindingIAPD is the IA_PD the Reply to a Release carries for an IA
// with no binding: NoBinding (3) and no status message.
func releaseNoBindingIAPD(iaid byte) []byte {
	return iaPDWire(iaid, 0, 0, statusWire(D6StatusNoBinding, ""))
}

// releasedStatus is the top-level Success Status Code of a Release's Reply.
var releasedStatus = statusWire(D6StatusSuccess, "released")

// newUnboundLeaseService starts an IPv6 service with the lifetimes
// newLeaseService uses and no prefix, offered or bound.
func newUnboundLeaseService(t *testing.T) (*IPv6Service, *fakeBackend, *[]netip.Prefix) {
	t.Helper()
	backend := &fakeBackend{}
	released := &[]netip.Prefix{}
	svc := newIPv6Service(iPv6ServiceConfig{
		PeerInterfaceID: [8]byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff, 0x00, 0x11},
		Dataplane:       newTestSessionHandle(backend, "ppp0"),
		Lifetimes:       DHCPv6Lifetimes{T1: 1000, T2: 1600, PrefLifetime: 2000, ValidLifetime: 4000},
		ReleasePrefix:   func(prefix netip.Prefix) { *released = append(*released, prefix) },
	})
	t.Cleanup(func() {
		if err := svc.Stop(); err != nil {
			t.Error(err)
		}
	})
	return svc, backend, released
}

// answerFromPool hands the wire message to the service's DHCPv6 message
// handler with pool as the session's allocator and returns its answer.
func answerFromPool(t *testing.T, svc *IPv6Service, wire []byte, pool func() (netip.Prefix, bool)) []byte {
	t.Helper()
	msg, err := parseDHCPv6(wire)
	if err != nil {
		t.Fatal(err)
	}
	answer, err := svc.handleDHCPv6(msg, testServerID(), pool)
	if err != nil {
		t.Fatal(err)
	}
	return answer
}

// assertAnswer fails when the answer to wire differs from want.
func assertAnswer(t *testing.T, what string, got, want []byte) {
	t.Helper()
	if !bytes.Equal(got, want) {
		t.Fatalf("%s answered\n%x\nwant\n%x", what, got, want)
	}
}

// VALIDATES: a Renew naming several IA_PDs is answered IA_PD by IA_PD (RFC
// 9915 Section 18.3.4): the bound IA_PD gets its prefix with fresh lifetimes,
// and a stale prefix it also names comes back with lifetimes of 0, while an
// unbound IA_PD in the same Renew gets NoBinding.
// PREVENTS: the codec keeping only the last IA_PD, so all but one IA of the
// Renew go unanswered, and a stale prefix the client still uses getting no
// notice that it is no longer valid.
func TestRenewAnswersEveryIAPD(t *testing.T) {
	svc, backend, released := newLeaseService(t)

	renew := leaseWire([]byte{0x05, 0x41, 0x00, 0x01}, leaseClientIDOption, leaseServerIDOption,
		iaPDWire(1, 0, 0, iaPrefixWire(0, 0, leaseBoundPrefix), iaPrefixWire(0, 0, leaseForeignPrefix)),
		leaseIAPD(7, nil))
	want := leaseWire([]byte{0x07, 0x41, 0x00, 0x01}, leaseServerIDOption, leaseClientIDOption,
		iaPDWire(1, 1000, 1600, iaPrefixWire(2000, 4000, leaseBoundPrefix), iaPrefixWire(0, 0, leaseForeignPrefix)),
		leaseNoBindingIAPD(7))
	assertAnswer(t, "Renew of bound IA_PD 1 naming a stale prefix, and unbound IA_PD 7,", answerLease(t, svc, renew), want)

	renew = leaseWire([]byte{0x05, 0x41, 0x00, 0x02}, leaseClientIDOption, leaseServerIDOption,
		leaseIAPD(7, nil), leaseIAPD(1, leaseBoundPrefix))
	want = leaseWire([]byte{0x07, 0x41, 0x00, 0x02}, leaseServerIDOption, leaseClientIDOption,
		leaseNoBindingIAPD(7), leaseExtendedIAPD(1))
	assertAnswer(t, "Renew naming unbound IA_PD 7 before bound IA_PD 1", answerLease(t, svc, renew), want)
	assertLeaseKept(t, backend, released)
}

// VALIDATES: a Rebind naming several IA_PDs is answered IA_PD by IA_PD (RFC
// 9915 Section 18.3.5): the bound IA_PD gets its prefix with fresh lifetimes
// and its stale prefix with lifetimes of 0, an unbound IA_PD naming a stale
// prefix gets that prefix with lifetimes of 0, and an unbound IA_PD naming no
// prefix gets NoBinding.
// PREVENTS: a Rebind answered for its last IA_PD only.
func TestRebindAnswersEveryIAPD(t *testing.T) {
	svc, backend, released := newLeaseService(t)

	rebind := leaseWire([]byte{0x06, 0x42, 0x00, 0x01}, leaseClientIDOption,
		iaPDWire(1, 0, 0, iaPrefixWire(0, 0, leaseBoundPrefix), iaPrefixWire(0, 0, leaseForeignPrefix)),
		leaseIAPD(7, leaseForeignPrefix),
		leaseIAPD(8, nil))
	want := leaseWire([]byte{0x07, 0x42, 0x00, 0x01}, leaseServerIDOption, leaseClientIDOption,
		iaPDWire(1, 1000, 1600, iaPrefixWire(2000, 4000, leaseBoundPrefix), iaPrefixWire(0, 0, leaseForeignPrefix)),
		iaPDWire(7, 0, 0, iaPrefixWire(0, 0, leaseForeignPrefix)),
		leaseNoBindingIAPD(8))
	assertAnswer(t, "Rebind of bound IA_PD 1, stale IA_PD 7 and unbound IA_PD 8", answerLease(t, svc, rebind), want)
	assertLeaseKept(t, backend, released)
}

// VALIDATES: a Release naming several IA_PDs releases the bound lease and
// answers NoBinding for each IA_PD the client holds no binding for (RFC 9915
// Section 18.3.7).
// PREVENTS: a Release answered for its last IA_PD only, so the bound lease
// named before an unbound IA_PD never goes back to the pool.
func TestReleaseAnswersEveryIAPD(t *testing.T) {
	svc, backend, released := newLeaseService(t)

	release := leaseWire([]byte{0x08, 0x43, 0x00, 0x01}, leaseClientIDOption, leaseServerIDOption,
		leaseIAPD(1, leaseBoundPrefix), leaseIAPD(7, leaseBoundPrefix))
	want := leaseWire([]byte{0x07, 0x43, 0x00, 0x01}, leaseServerIDOption, leaseClientIDOption, releasedStatus,
		releaseNoBindingIAPD(7))
	assertAnswer(t, "Release of bound IA_PD 1 and unbound IA_PD 7", answerLease(t, svc, release), want)
	if want := []netip.Prefix{netip.MustParsePrefix("2001:db8:abcd::/48")}; !slices.Equal(*released, want) {
		t.Fatalf("released %v, want %v", *released, want)
	}
	if len(backend.RouteRemoveCalls()) != 1 {
		t.Fatalf("route removals = %+v, want one", backend.RouteRemoveCalls())
	}
}

// VALIDATES: a binding is the client's DUID plus the IAID (RFC 9915 Section
// 4.2): a second client naming the bound IAID and prefix gets NoBinding on a
// Renew, a Rebind and a Release, and NoPrefixAvail on a Solicit and a
// Request, while the bound lease stays and its own client still renews it.
// PREVENTS: a binding keyed by the IAID alone, which lets any client that
// guesses IAID 1 renew, take over or release another subscriber's prefix.
func TestBindingIsTheClientAndTheIAID(t *testing.T) {
	svc, backend, released := newLeaseService(t)

	renew := leaseWire([]byte{0x05, 0x44, 0x00, 0x01}, otherClientIDOption, leaseServerIDOption, leaseIAPD(1, leaseBoundPrefix))
	want := leaseWire([]byte{0x07, 0x44, 0x00, 0x01}, leaseServerIDOption, otherClientIDOption, leaseNoBindingIAPD(1))
	assertAnswer(t, "another client's Renew of IA_PD 1", answerLease(t, svc, renew), want)

	rebind := leaseWire([]byte{0x06, 0x44, 0x00, 0x02}, otherClientIDOption, leaseIAPD(1, leaseBoundPrefix))
	want = leaseWire([]byte{0x07, 0x44, 0x00, 0x02}, leaseServerIDOption, otherClientIDOption, leaseNoBindingIAPD(1))
	assertAnswer(t, "another client's Rebind of IA_PD 1", answerLease(t, svc, rebind), want)

	release := leaseWire([]byte{0x08, 0x44, 0x00, 0x03}, otherClientIDOption, leaseServerIDOption, leaseIAPD(1, leaseBoundPrefix))
	want = leaseWire([]byte{0x07, 0x44, 0x00, 0x03}, leaseServerIDOption, otherClientIDOption, releasedStatus, releaseNoBindingIAPD(1))
	assertAnswer(t, "another client's Release of IA_PD 1", answerLease(t, svc, release), want)

	solicit := leaseWire([]byte{0x01, 0x44, 0x00, 0x04}, otherClientIDOption, leaseIAPD(1, nil))
	want = leaseWire([]byte{0x02, 0x44, 0x00, 0x04}, leaseServerIDOption, otherClientIDOption, noPrefixAvailIAPD(1, prefixTakenStatusMessage))
	assertAnswer(t, "another client's Solicit for IA_PD 1", answerLease(t, svc, solicit), want)

	request := leaseWire([]byte{0x03, 0x44, 0x00, 0x05}, otherClientIDOption, leaseServerIDOption, leaseIAPD(1, leaseBoundPrefix))
	want = leaseWire([]byte{0x07, 0x44, 0x00, 0x05}, leaseServerIDOption, otherClientIDOption, noPrefixAvailIAPD(1, prefixTakenStatusMessage))
	assertAnswer(t, "another client's Request for IA_PD 1", answerLease(t, svc, request), want)

	assertLeaseKept(t, backend, released)
	if len(backend.RouteAddCalls()) != 1 {
		t.Fatalf("delegated route adds = %+v, want the bound client's one", backend.RouteAddCalls())
	}

	renew = leaseWire([]byte{0x05, 0x44, 0x00, 0x06}, leaseClientIDOption, leaseServerIDOption, leaseIAPD(1, leaseBoundPrefix))
	want = leaseWire([]byte{0x07, 0x44, 0x00, 0x06}, leaseServerIDOption, leaseClientIDOption, leaseExtendedIAPD(1))
	assertAnswer(t, "the bound client's Renew of IA_PD 1", answerLease(t, svc, renew), want)
}

// VALIDATES: a Solicit offers the prefix and creates no binding (RFC 9915
// Sections 18.3.1 and 18.3.2): a Renew, a Rebind and a Release of the offered
// prefix before the Request get NoBinding, install no route and release
// nothing, and the Request then binds the prefix, installs its route, and
// lets a Renew extend it.
// PREVENTS: a Renew between the Advertise and the Request answered as bound
// while no route to the prefix is installed.
//
// RFC requirement: RFC9915-16.2-2 positive -- a Solicit with a Client Identifier and no Server Identifier is answered with an Advertise carrying the prefix.
// RFC requirement: RFC9915-18.3.9-1 negative -- the Advertise answering a Solicit whose IA_PD the server assigns a prefix to carries that prefix in the IA_PD and no NoPrefixAvail.
// RFC requirement: RFC9915-18.3.2-1 negative -- the Reply answering a Request whose IA_PD the server assigns a prefix to carries that prefix in the IA_PD and no NoPrefixAvail.
func TestSolicitCreatesNoBinding(t *testing.T) {
	svc, backend, released := newUnboundLeaseService(t)
	pool := testAllocator(netip.MustParsePrefix("2001:db8:abcd::/48"))

	solicit := leaseWire([]byte{0x01, 0x45, 0x00, 0x01}, leaseClientIDOption, leaseIAPD(1, nil))
	want := leaseWire([]byte{0x02, 0x45, 0x00, 0x01}, leaseServerIDOption, leaseClientIDOption, leaseExtendedIAPD(1))
	assertAnswer(t, "Solicit for IA_PD 1", answerFromPool(t, svc, solicit, pool), want)

	renew := leaseWire([]byte{0x05, 0x45, 0x00, 0x02}, leaseClientIDOption, leaseServerIDOption, leaseIAPD(1, leaseBoundPrefix))
	want = leaseWire([]byte{0x07, 0x45, 0x00, 0x02}, leaseServerIDOption, leaseClientIDOption, leaseNoBindingIAPD(1))
	assertAnswer(t, "Renew of the offered prefix before the Request", answerLease(t, svc, renew), want)

	rebind := leaseWire([]byte{0x06, 0x45, 0x00, 0x03}, leaseClientIDOption, leaseIAPD(1, leaseBoundPrefix))
	want = leaseWire([]byte{0x07, 0x45, 0x00, 0x03}, leaseServerIDOption, leaseClientIDOption, leaseNoBindingIAPD(1))
	assertAnswer(t, "Rebind of the offered prefix before the Request", answerLease(t, svc, rebind), want)

	release := leaseWire([]byte{0x08, 0x45, 0x00, 0x04}, leaseClientIDOption, leaseServerIDOption, leaseIAPD(1, leaseBoundPrefix))
	want = leaseWire([]byte{0x07, 0x45, 0x00, 0x04}, leaseServerIDOption, leaseClientIDOption, releasedStatus, releaseNoBindingIAPD(1))
	assertAnswer(t, "Release of the offered prefix before the Request", answerLease(t, svc, release), want)

	if len(backend.RouteAddCalls()) != 0 {
		t.Fatalf("delegated route adds before the Request = %+v, want none", backend.RouteAddCalls())
	}
	if len(*released) != 0 {
		t.Fatalf("released %v before the Request, want nothing", *released)
	}

	request := leaseWire([]byte{0x03, 0x45, 0x00, 0x05}, leaseClientIDOption, leaseServerIDOption, leaseIAPD(1, leaseBoundPrefix))
	want = leaseWire([]byte{0x07, 0x45, 0x00, 0x05}, leaseServerIDOption, leaseClientIDOption, leaseExtendedIAPD(1))
	assertAnswer(t, "Request for IA_PD 1", answerLease(t, svc, request), want)
	if len(backend.RouteAddCalls()) != 1 {
		t.Fatalf("delegated route adds after the Request = %+v, want one", backend.RouteAddCalls())
	}

	renew = leaseWire([]byte{0x05, 0x45, 0x00, 0x06}, leaseClientIDOption, leaseServerIDOption, leaseIAPD(1, leaseBoundPrefix))
	want = leaseWire([]byte{0x07, 0x45, 0x00, 0x06}, leaseServerIDOption, leaseClientIDOption, leaseExtendedIAPD(1))
	assertAnswer(t, "Renew after the Request", answerLease(t, svc, renew), want)
}

// VALIDATES: a Solicit and a Request naming several IA_PDs answer each one
// (RFC 9915 Sections 18.3.9 and 18.3.2): the session's one prefix goes to one
// IA_PD, the one naming it when there is one, and every other IA_PD gets
// NoPrefixAvail; an exhausted pool gives every IA_PD NoPrefixAvail; and only
// the IA_PD the Request bound renews.
// PREVENTS: the IA_PDs before the last one of a Solicit or Request going
// unanswered, and a Request binding the prefix to an IA_PD other than the one
// the Advertise offered it in.
//
// RFC requirement: RFC9915-18.3.9-1 positive -- the Advertise carries each IA_PD of the Solicit that gets no prefix with no IA Prefix and a NoPrefixAvail Status Code inside it, including every IA_PD when the pool is exhausted.
// RFC requirement: RFC9915-18.3.2-1 positive -- the Reply carries the IA_PD of the Request that gets no prefix with no IA Prefix and a NoPrefixAvail Status Code inside it.
func TestSolicitAndRequestAnswerEveryIAPD(t *testing.T) {
	svc, backend, _ := newUnboundLeaseService(t)
	pool := testAllocator(netip.MustParsePrefix("2001:db8:abcd::/48"))

	solicit := leaseWire([]byte{0x01, 0x46, 0x00, 0x01}, leaseClientIDOption, leaseIAPD(2, nil), leaseIAPD(1, nil))
	want := leaseWire([]byte{0x02, 0x46, 0x00, 0x01}, leaseServerIDOption, leaseClientIDOption,
		leaseExtendedIAPD(2), noPrefixAvailIAPD(1, prefixTakenStatusMessage))
	assertAnswer(t, "Solicit for IA_PDs 2 and 1, naming no prefix", answerFromPool(t, svc, solicit, pool), want)

	request := leaseWire([]byte{0x03, 0x46, 0x00, 0x02}, leaseClientIDOption, leaseServerIDOption, leaseIAPD(1, nil), leaseIAPD(2, leaseBoundPrefix))
	want = leaseWire([]byte{0x07, 0x46, 0x00, 0x02}, leaseServerIDOption, leaseClientIDOption,
		noPrefixAvailIAPD(1, prefixTakenStatusMessage), leaseExtendedIAPD(2))
	assertAnswer(t, "Request for IA_PDs 1 and 2, 2 naming the offered prefix", answerLease(t, svc, request), want)
	if len(backend.RouteAddCalls()) != 1 {
		t.Fatalf("delegated route adds after the Request = %+v, want one", backend.RouteAddCalls())
	}

	renew := leaseWire([]byte{0x05, 0x46, 0x00, 0x03}, leaseClientIDOption, leaseServerIDOption, leaseIAPD(1, nil), leaseIAPD(2, leaseBoundPrefix))
	want = leaseWire([]byte{0x07, 0x46, 0x00, 0x03}, leaseServerIDOption, leaseClientIDOption, leaseNoBindingIAPD(1), leaseExtendedIAPD(2))
	assertAnswer(t, "Renew of IA_PDs 1 and 2 after the Request bound 2", answerLease(t, svc, renew), want)

	exhausted, _, _ := newUnboundLeaseService(t)
	solicit = leaseWire([]byte{0x01, 0x46, 0x00, 0x04}, leaseClientIDOption, leaseIAPD(1, nil), leaseIAPD(2, nil))
	want = leaseWire([]byte{0x02, 0x46, 0x00, 0x04}, leaseServerIDOption, leaseClientIDOption,
		noPrefixAvailIAPD(1, poolExhaustedStatusMessage), noPrefixAvailIAPD(2, poolExhaustedStatusMessage))
	assertAnswer(t, "Solicit for IA_PDs 1 and 2 from an exhausted pool", answerFromPool(t, exhausted, solicit, testExhaustedAllocator()), want)
}

// VALIDATES: a Solicit carrying a Server Identifier, and one carrying no
// Client Identifier, are discarded (RFC 9915 Section 16.2), while the same
// Solicit with a Client Identifier and no Server Identifier is answered.
// PREVENTS: a Solicit meant for another server, or from no identified client,
// drawing an Advertise and a prefix allocation from this one.
//
// RFC requirement: RFC9915-16.2-2 negative -- a Solicit carrying a Server Identifier, and a Solicit carrying no Client Identifier, draw no answer and allocate no prefix.
func TestSolicitWithServerIDDiscarded(t *testing.T) {
	svc, _, released := newUnboundLeaseService(t)
	pool := testAllocator(netip.MustParsePrefix("2001:db8:abcd::/48"))

	solicit := leaseWire([]byte{0x01, 0x47, 0x00, 0x01}, leaseClientIDOption, leaseServerIDOption, leaseIAPD(1, nil))
	if got := answerFromPool(t, svc, solicit, pool); got != nil {
		t.Fatalf("Solicit carrying a Server Identifier answered %x, want it discarded", got)
	}
	solicit = leaseWire([]byte{0x01, 0x47, 0x00, 0x03}, leaseIAPD(1, nil))
	if got := answerFromPool(t, svc, solicit, pool); got != nil {
		t.Fatalf("Solicit carrying no Client Identifier answered %x, want it discarded", got)
	}
	if svc.heldPrefix().IsValid() {
		t.Fatalf("a discarded Solicit allocated %s", svc.heldPrefix())
	}
	solicit = leaseWire([]byte{0x01, 0x47, 0x00, 0x02}, leaseClientIDOption, leaseIAPD(1, nil))
	want := leaseWire([]byte{0x02, 0x47, 0x00, 0x02}, leaseServerIDOption, leaseClientIDOption, leaseExtendedIAPD(1))
	assertAnswer(t, "Solicit without a Server Identifier", answerFromPool(t, svc, solicit, pool), want)
	if len(*released) != 0 {
		t.Fatalf("released %v, want nothing before Stop", *released)
	}
}
