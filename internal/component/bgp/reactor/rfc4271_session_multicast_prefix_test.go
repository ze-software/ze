package reactor

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"log/slog"
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const ignoredPrefixMessage = "prefix ignored: multicast address announced as a unicast route"

// multicastReceipt is what the UPDATEs of one test did to an Established session.
type multicastReceipt struct {
	dispatched [][]byte
	eor        []bool
	log        string
	state      fsm.State
	peer       *Peer // holds the refusal counts doctor reports
}

// receiveMulticast sends each body through processMessage on one Established iBGP
// session that negotiated IPv4 and IPv6 unicast and IPv4 multicast. Every consumer
// of a received UPDATE (the RIB, the plugins, the route server's fast path and the
// forward cache) reads what the callback is given, so "dispatched" is all any of
// them can store or relay.
func receiveMulticast(t *testing.T, addPath bool, bodies ...[]byte) multicastReceipt {
	t.Helper()
	return receiveMulticastBy(t, addPath, func(s *Session) {
		for _, body := range bodies {
			header := message.Header{Type: msgtype.TypeUPDATE, Length: uint16(message.HeaderLen + len(body))} //nolint:gosec // Fixed fixtures fit in a BGP message.
			if err, _ := s.processMessage(&header, bytes.Clone(body), BufHandle{ID: noPoolBufID}); err != nil {
				t.Fatalf("processMessage(%x): %v", body, err)
			}
		}
	})
}

// receiveMulticastCoalesced sends the bodies through the coalescing reader. All of
// them are buffered when the first is read, so the reader can merge them.
func receiveMulticastCoalesced(t *testing.T, bodies ...[]byte) multicastReceipt {
	t.Helper()
	return receiveMulticastBy(t, false, func(s *Session) {
		var stream []byte
		for _, body := range bodies {
			stream = append(stream, buildUpdateMsg(body)...)
		}
		reader := bufio.NewReader(bytes.NewReader(stream))
		for _, body := range bodies {
			if err := s.readAndProcessCoalesced(nil, reader); err != nil {
				t.Fatalf("readAndProcessCoalesced(%x): %v", body, err)
			}
		}
	})
}

// receiveMulticastBy runs receive on the session that receiveMulticast describes
// and answers what it did.
func receiveMulticastBy(t *testing.T, addPath bool, receive func(*Session)) multicastReceipt {
	t.Helper()
	logged := captureSessionLog(t, slog.LevelWarn)
	s := prefixReceiveSession(t, family.IPv4Unicast, PrefixCountInstalled, 1000, addPath,
		family.IPv6Unicast, family.IPv4Multicast)
	// The peer is not a neighbor by subnet here, so 10.0.0.1 is a valid next hop.
	s.nextHopScope.Store(&receiveNextHopScope{
		local:  netip.MustParseAddr("192.0.2.2"),
		remote: netip.MustParseAddr("192.0.2.1"),
	})
	got := multicastReceipt{peer: NewPeer(s.settings)}
	s.doctorPeer = got.peer
	s.onMessageReceived = func(_ *Session, _ netip.Addr, _ msgtype.MessageType, _ []byte,
		wu *wireu.WireUpdate, _ bgpctx.ContextID, direction rpc.MessageDirection,
		_ BufHandle, _ map[string]any, _ string, _ uint64) bool {
		if direction == rpc.DirectionReceived && wu != nil {
			_, isEOR := wu.IsEOR()
			got.dispatched = append(got.dispatched, bytes.Clone(wu.Payload()))
			got.eor = append(got.eor, isEOR)
		}
		return false
	}
	receive(s)
	got.log = logged.String()
	got.state = s.State()
	return got
}

// multicastAttrs is ORIGIN IGP, an empty AS_PATH, NEXT_HOP 10.0.0.1 and
// LOCAL_PREF 100, followed by extra attributes.
func multicastAttrs(extra ...[]byte) []byte {
	attrs := []byte{
		0x40, 1, 1, 0,
		0x40, 2, 0,
		0x40, 3, 4, 10, 0, 0, 1,
		0x40, 5, 4, 0, 0, 0, 100,
	}
	for _, attr := range extra {
		attrs = append(attrs, attr...)
	}
	return attrs
}

// multicastReach is an MP_REACH_NLRI of fam with the next hop its AFI needs.
func multicastReach(fam family.Family, nlri ...byte) []byte {
	hop := []byte{10, 0, 0, 1}
	if fam.AFI == family.AFIIPv6 {
		hop = netip.MustParseAddr("2001:db8::1").AsSlice()
	}
	value := binary.BigEndian.AppendUint16(nil, uint16(fam.AFI))
	value = append(value, byte(fam.SAFI), byte(len(hop)))
	value = append(value, hop...)
	value = append(value, 0)
	value = append(value, nlri...)
	return append([]byte{0x80, 14, byte(len(value))}, value...)
}

// multicastUnreach is an MP_UNREACH_NLRI of fam. No NLRI makes the End-of-RIB form.
func multicastUnreach(fam family.Family, nlri ...byte) []byte {
	value := binary.BigEndian.AppendUint16(nil, uint16(fam.AFI))
	value = append(value, byte(fam.SAFI))
	value = append(value, nlri...)
	return append([]byte{0x80, 15, byte(len(value))}, value...)
}

// requireMulticast asserts the session stayed up, that the UPDATEs delivered are
// exactly want in order, and that none of them reads as End-of-RIB.
func requireMulticast(t *testing.T, got multicastReceipt, want ...[]byte) {
	t.Helper()
	if got.state != fsm.StateEstablished {
		t.Fatalf("state = %v, want Established", got.state)
	}
	if len(got.dispatched) != len(want) {
		t.Fatalf("delivered %d UPDATEs %x, want %d", len(got.dispatched), got.dispatched, len(want))
	}
	for i := range want {
		if !bytes.Equal(got.dispatched[i], want[i]) {
			t.Fatalf("UPDATE %d delivered as\n %x, want\n %x", i, got.dispatched[i], want[i])
		}
		if got.eor[i] {
			t.Fatalf("UPDATE %d reads as End-of-RIB: %x", i, got.dispatched[i])
		}
	}
}

// VALIDATES: a multicast prefix in the NLRI field is taken out of its UPDATE, the
// other prefixes are delivered with the same attributes, and one record names the
// peer and the prefix.
// PREVENTS: 224.0.0.0/4 being stored and relayed as an ordinary route, with
// nothing logged.
//
// RFC requirement: RFC4271-6.3-18 positive -- a multicast prefix in the NLRI field is ignored and logged; the prefixes around it are kept.
func TestMulticastPrefixIgnoredInNLRIField(t *testing.T) {
	got := receiveMulticast(t, false, makeUpdateBody(nil, multicastAttrs(),
		[]byte{24, 10, 0, 1, 4, 224, 24, 239, 1, 2, 24, 10, 0, 2}))

	requireMulticast(t, got, makeUpdateBody(nil, multicastAttrs(), []byte{24, 10, 0, 1, 24, 10, 0, 2}))
	if n := strings.Count(got.log, ignoredPrefixMessage); n != 1 {
		t.Fatalf("logged %d records, want 1:\n%s", n, got.log)
	}
	for _, field := range []string{"peer=192.0.2.1", "family=ipv4/unicast", "prefix=224.0.0.0/4", "ignored=2"} {
		if !strings.Contains(got.log, field) {
			t.Errorf("the record does not hold %q:\n%s", field, got.log)
		}
	}
}

// VALIDATES: the prefixes outside 224.0.0.0/4 and ff00::/8 are delivered as they
// arrived and nothing is logged, the default routes and the shorter prefixes that
// cover both kinds of address included.
// PREVENTS: the rule widening to other special-purpose ranges, or reading the first
// octet of a short prefix without its length.
//
// RFC requirement: RFC4271-6.3-18 negative -- a prefix that is not multicast is not ignored: the default route, 223.255.255.0/24, 224.0.0.0/3 and 240.0.0.0/4 are kept.
func TestUnicastPrefixesKept(t *testing.T) {
	body := makeUpdateBody(nil,
		multicastAttrs(multicastReach(family.IPv6Unicast,
			0,       // ::/0
			7, 0xfe, // fe00::/7, which covers ff00::/8 and more
			8, 0xfe)), // fe00::/8
		[]byte{
			0,                 // 0.0.0.0/0
			24, 223, 255, 255, // 223.255.255.0/24
			3, 224, // 224.0.0.0/3, which covers 240.0.0.0/4 as well
			4, 240, // 240.0.0.0/4
		})

	got := receiveMulticast(t, false, body)

	requireMulticast(t, got, body)
	if strings.Contains(got.log, ignoredPrefixMessage) {
		t.Fatalf("logged for a valid UPDATE:\n%s", got.log)
	}
}

// VALIDATES: a multicast prefix announced through MP_REACH_NLRI is ignored in both
// unicast families, and the legacy routes and the other MP routes are kept.
// PREVENTS: the field that carries a route deciding whether Ze accepts it.
func TestMulticastPrefixIgnoredInMPReach(t *testing.T) {
	cases := []struct {
		name       string
		fam        family.Family
		sent, kept []byte
	}{
		{"ipv4", family.IPv4Unicast, []byte{4, 224, 16, 10, 9}, []byte{16, 10, 9}},
		{"ipv6", family.IPv6Unicast, []byte{8, 0xff, 32, 0x20, 0x01, 0x0d, 0xb8, 16, 0xff, 0x0e}, []byte{32, 0x20, 0x01, 0x0d, 0xb8}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			legacy := []byte{24, 10, 0, 1}
			got := receiveMulticast(t, false,
				makeUpdateBody(nil, multicastAttrs(multicastReach(tc.fam, tc.sent...)), legacy))
			requireMulticast(t, got,
				makeUpdateBody(nil, multicastAttrs(multicastReach(tc.fam, tc.kept...)), legacy))
			if n := strings.Count(got.log, ignoredPrefixMessage); n != 1 {
				t.Fatalf("logged %d records, want 1:\n%s", n, got.log)
			}
		})
	}
}

// VALIDATES: an MP_REACH_NLRI left with no prefix leaves the UPDATE whole, and the
// routes of the NLRI field are kept.
// PREVENTS: an MP_REACH_NLRI that announces nothing being relayed.
func TestMulticastPrefixAloneInMPReachDropsAttribute(t *testing.T) {
	legacy := []byte{24, 10, 0, 1}
	got := receiveMulticast(t, false,
		makeUpdateBody(nil, multicastAttrs(multicastReach(family.IPv6Unicast, 8, 0xff)), legacy))
	requireMulticast(t, got, makeUpdateBody(nil, multicastAttrs(), legacy))
}

// VALIDATES: when the NLRI field held only a multicast prefix, the MP routes beside it
// are still delivered: the announcement of MP_REACH_NLRI, and the withdrawal of
// MP_UNREACH_NLRI, which is not an End-of-RIB marker.
// PREVENTS: the UPDATE being consumed with the MP routes it carries.
func TestMulticastPrefixAloneInNLRIFieldKeepsMPRoutes(t *testing.T) {
	prefix := []byte{32, 0x20, 0x01, 0x0d, 0xb8}
	cases := []struct {
		name  string
		attrs []byte
	}{
		{"MP_REACH_NLRI", multicastAttrs(multicastReach(family.IPv6Unicast, prefix...))},
		{"MP_UNREACH_NLRI", multicastAttrs(multicastUnreach(family.IPv6Unicast, prefix...))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := receiveMulticast(t, false, makeUpdateBody(nil, tc.attrs, []byte{4, 224}))
			requireMulticast(t, got, makeUpdateBody(nil, tc.attrs, nil))
		})
	}
}

// VALIDATES: an IPv6 prefix shorter than ff00::/8 is kept when it covers that range,
// also when the bits after its length are set.
// PREVENTS: the rule reading the first octet without the prefix length, or ignoring
// every prefix that covers a multicast address.
func TestIPv6PrefixesCoveringMulticastKept(t *testing.T) {
	body := makeUpdateBody(nil, multicastAttrs(multicastReach(family.IPv6Unicast,
		7, 0xff, // fe00::/7, with the bit after the prefix set
		3, 0xe0)), nil) // e000::/3
	got := receiveMulticast(t, false, body)
	requireMulticast(t, got, body)
	if strings.Contains(got.log, ignoredPrefixMessage) {
		t.Fatalf("logged for a valid UPDATE:\n%s", got.log)
	}
}

// VALIDATES: an MP_REACH_NLRI sent with a two-octet length keeps that form, with the
// new length, when a prefix leaves it.
// PREVENTS: a rewritten attribute whose length field does not match its flags.
func TestMulticastPrefixIgnoredInExtendedLengthMPReach(t *testing.T) {
	extended := func(nlri ...byte) []byte {
		attr := multicastReach(family.IPv6Unicast, nlri...)
		return append([]byte{0x90, 14, 0, attr[2]}, attr[3:]...)
	}
	got := receiveMulticast(t, false,
		makeUpdateBody(nil, multicastAttrs(extended(8, 0xff, 32, 0x20, 0x01, 0x0d, 0xb8)), nil))
	requireMulticast(t, got,
		makeUpdateBody(nil, multicastAttrs(extended(32, 0x20, 0x01, 0x0d, 0xb8)), nil))
}

// VALIDATES: the coalescing reader merges two UPDATEs with the same attributes, and
// the merged UPDATE is delivered without the multicast prefix the second one held.
// PREVENTS: a check that only the reader without coalescing makes.
func TestMulticastPrefixIgnoredInCoalescedUpdate(t *testing.T) {
	got := receiveMulticastCoalesced(t,
		makeUpdateBody(nil, multicastAttrs(), []byte{24, 10, 0, 1}),
		makeUpdateBody(nil, multicastAttrs(), []byte{4, 224, 24, 10, 0, 2}))
	requireMulticast(t, got, makeUpdateBody(nil, multicastAttrs(), []byte{24, 10, 0, 1, 24, 10, 0, 2}))
	if n := strings.Count(got.log, ignoredPrefixMessage); n != 1 {
		t.Fatalf("logged %d records, want 1:\n%s", n, got.log)
	}
}

// VALIDATES: the record counts the prefixes of the family it names, and the peer's
// refusal count holds every prefix ignored. Both use the code for well-formed routes
// that Ze does not use.
// PREVENTS: a record that gives IPv6 prefixes to ipv4/unicast, and a valid UPDATE
// reported as malformed.
func TestMulticastPrefixCounts(t *testing.T) {
	cases := []struct {
		name          string
		legacy, reach []byte
		fam           family.Family
		fields        []string
		total         string
	}{
		{"both families", []byte{4, 224, 24, 239, 1, 2},
			[]byte{8, 0xff, 16, 0xff, 0x0e, 16, 0xff, 0x02}, family.IPv6Unicast,
			[]string{"family=ipv4/unicast", "prefix=224.0.0.0/4", "ignored=2 "}, "5"},
		{"ipv4 in both fields", []byte{4, 224, 24, 239, 1, 2},
			[]byte{24, 239, 1, 3}, family.IPv4Unicast,
			[]string{"family=ipv4/unicast", "prefix=224.0.0.0/4", "ignored=3 "}, "3"},
		{"ipv6 alone", []byte{24, 10, 0, 1},
			[]byte{8, 0xff, 16, 0xff, 0x0e}, family.IPv6Unicast,
			[]string{"family=ipv6/unicast", "prefix=ff00::/8", "ignored=2 "}, "2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := receiveMulticast(t, false,
				makeUpdateBody(nil, multicastAttrs(multicastReach(tc.fam, tc.reach...)), tc.legacy))
			for _, field := range append(tc.fields, "code="+codeDoctorBGPReceivedRouteRefused) {
				if !strings.Contains(got.log, field) {
					t.Errorf("the record does not hold %q:\n%s", field, got.log)
				}
			}
			if strings.Contains(got.log, codeDoctorBGPMalformedFromPeer) {
				t.Errorf("a well-formed UPDATE is logged as malformed:\n%s", got.log)
			}
			if row, found := refusalFinding(got.peer, codeDoctorBGPMalformedFromPeer); found {
				t.Errorf("a well-formed UPDATE is reported as malformed: %s", row.Message)
			}
			row, found := refusalFinding(got.peer, codeDoctorBGPReceivedRouteRefused)
			if !found {
				t.Fatal("the peer holds no refusal for the ignored prefixes")
			}
			want := "multicast prefix announced as a unicast route: " + tc.total + "."
			if !strings.Contains(row.Message, want) {
				t.Errorf("the finding does not hold %q: %s", want, row.Message)
			}
		})
	}
}

// VALIDATES: the multicast families keep their multicast prefixes.
// PREVENTS: the unicast rule reaching a family whose NLRI names multicast addresses.
func TestMulticastFamilyKeepsMulticastPrefix(t *testing.T) {
	body := makeUpdateBody(nil, multicastAttrs(multicastReach(family.IPv4Multicast, 4, 224)), nil)
	got := receiveMulticast(t, false, body)
	requireMulticast(t, got, body)
	if strings.Contains(got.log, ignoredPrefixMessage) {
		t.Fatalf("logged for the multicast family:\n%s", got.log)
	}
}

// VALIDATES: with ADD-PATH negotiated the Path Identifier leaves with its prefix,
// and a Path Identifier whose octets look like a multicast prefix ignores nothing.
// PREVENTS: a walk that reads a Path Identifier as a prefix, or that leaves the
// identifier of a removed prefix behind.
func TestMulticastPrefixIgnoredWithAddPath(t *testing.T) {
	kept := []byte{4, 224, 0, 0, 24, 10, 0, 1} // Path Identifier 0x04e00000, 10.0.1.0/24
	sent := append([]byte{0, 0, 0, 7, 4, 224}, kept...)
	reachKept := []byte{8, 0xff, 0, 1, 32, 0x20, 0x01, 0x0d, 0xb8}
	reachSent := append(append([]byte{}, reachKept...), 0, 0, 0, 2, 8, 0xff)

	got := receiveMulticast(t, true,
		makeUpdateBody(nil, multicastAttrs(multicastReach(family.IPv6Unicast, reachSent...)), sent))

	requireMulticast(t, got,
		makeUpdateBody(nil, multicastAttrs(multicastReach(family.IPv6Unicast, reachKept...)), kept))
}

// VALIDATES: an UPDATE that names no prefix once the multicast ones are gone is
// consumed: nothing is delivered and the session stays up.
// PREVENTS: the remainder being delivered as an empty UPDATE. The empty
// MP_UNREACH_NLRI case is the sharp one, because without the MP_REACH_NLRI beside
// it the UPDATE is an End-of-RIB marker the peer never sent.
func TestMulticastPrefixAloneIsConsumed(t *testing.T) {
	cases := []struct {
		name string
		body []byte
	}{
		{"NLRI field", makeUpdateBody(nil, multicastAttrs(), []byte{4, 224})},
		{"MP_REACH_NLRI", makeUpdateBody(nil, multicastAttrs(multicastReach(family.IPv6Unicast, 8, 0xff)), nil)},
		{"NLRI field beside an empty MP_UNREACH_NLRI", makeUpdateBody(nil,
			multicastAttrs(multicastUnreach(family.IPv6Unicast)), []byte{4, 224})},
		{"MP_REACH_NLRI beside an empty MP_UNREACH_NLRI", makeUpdateBody(nil,
			multicastAttrs(multicastReach(family.IPv6Unicast, 8, 0xff), multicastUnreach(family.IPv6Unicast)), nil)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := receiveMulticast(t, false, tc.body)
			requireMulticast(t, got)
			if n := strings.Count(got.log, ignoredPrefixMessage); n != 1 {
				t.Fatalf("logged %d records, want 1:\n%s", n, got.log)
			}
		})
	}
}

// VALIDATES: a withdrawal of a multicast prefix is delivered as it arrived, alone
// and beside an ignored announcement.
// PREVENTS: the rule reaching the Withdrawn Routes field or MP_UNREACH_NLRI, or an
// ignored announcement taking the withdrawals of its UPDATE with it.
func TestMulticastWithdrawalsKept(t *testing.T) {
	withdrawn := []byte{4, 224, 24, 10, 0, 1}
	alone := makeUpdateBody(withdrawn, multicastUnreach(family.IPv6Unicast, 8, 0xff), nil)
	got := receiveMulticast(t, false, alone,
		makeUpdateBody(withdrawn, multicastAttrs(), []byte{4, 224}))
	requireMulticast(t, got, alone, makeUpdateBody(withdrawn, multicastAttrs(), nil))
}

// VALIDATES: UPDATEs that repeat the error inside one minute write one record.
// PREVENTS: a peer filling the log one record per UPDATE.
func TestMulticastPrefixLogBounded(t *testing.T) {
	body := makeUpdateBody(nil, multicastAttrs(), []byte{4, 224, 24, 10, 0, 1})
	got := receiveMulticast(t, false, body, body, body)
	if len(got.dispatched) != 3 {
		t.Fatalf("delivered %d UPDATEs, want 3", len(got.dispatched))
	}
	if n := strings.Count(got.log, ignoredPrefixMessage); n != 1 {
		t.Fatalf("logged %d records for 3 UPDATEs, want 1:\n%s", n, got.log)
	}
}

// VALIDATES: an UPDATE with no multicast prefix is returned as it is, with no
// allocation.
// PREVENTS: the check costing the ordinary receive path a copy.
func TestMulticastPrefixCheckCostsNoAllocation(t *testing.T) {
	s := prefixReceiveSession(t, family.IPv4Unicast, PrefixCountInstalled, 1000, false, family.IPv6Unicast)
	update := wireu.NewWireUpdate(makeUpdateBody(nil,
		multicastAttrs(multicastReach(family.IPv6Unicast, 32, 0x20, 0x01, 0x0d, 0xb8)),
		[]byte{24, 10, 0, 1, 24, 10, 0, 2}), 0)
	// The receive path has built the attribute index before the check runs.
	if _, err := update.Attrs(); err != nil {
		t.Fatal(err)
	}
	allocs := testing.AllocsPerRun(100, func() {
		if got, deliver := s.ignoreMulticastPrefixes(update); got != update || !deliver {
			t.Fatal("an UPDATE with no multicast prefix was changed")
		}
	})
	if allocs != 0 {
		t.Fatalf("the check allocates %v times per UPDATE, want 0", allocs)
	}
}
