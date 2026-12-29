// Design: docs/architecture/dns/server-harness.md -- the recursive wrapper owns the reply OPT
// RFC: standards/rfc/short/rfc6891.md -- EDNS(0), the recursive responder
// Related: recursive.go -- shapeRecursive, setReplyOPT and recursiveReplyLimit, under test
// Related: rfc1035_handler_test.go -- the answer func and the fake writers

package dnsserver

import (
	"encoding/binary"
	"net"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/miekg/dns"
)

// rfc6891OPTOctets is the length of an OPT RR that carries no option.
//
// RFC 6891 Section 6.1.2: the fixed part of an OPT RR.
//
//	octet 0     NAME      0 (root domain)
//	octets 1-2  TYPE      41
//	octets 3-4  CLASS     requestor's UDP payload size
//	octets 5-8  TTL       extended RCODE, VERSION, DO and Z
//	octets 9-10 RDLEN     length of all RDATA
const rfc6891OPTOctets = 11

// rfc6891Reply sends q through Recursive with fn as a datagram and answers the
// reply as a client reads it: packed, then unpacked.
func rfc6891Reply(t *testing.T, q *dns.Msg, fn AnswerFunc) (reply *dns.Msg, wire []byte) {
	t.Helper()
	w := udpWriter()
	Recursive(nil, fn, nil, nil)(w, q)
	if w.written == nil {
		t.Fatal("no reply written")
	}
	wire, err := w.written.Pack()
	if err != nil {
		t.Fatalf("pack reply: %v", err)
	}
	reply = new(dns.Msg)
	if err := reply.Unpack(wire); err != nil {
		t.Fatalf("unpack reply: %v", err)
	}
	return reply, wire
}

// rfc6891OPTCount counts the OPT RRs of msg.
func rfc6891OPTCount(msg *dns.Msg) int {
	count := 0
	for _, rr := range msg.Extra {
		if _, isOPT := rr.(*dns.OPT); isOPT {
			count++
		}
	}
	return count
}

// TestRFC6891_ReplyCarriesOneRootOPTOrNone
//
// VALIDATES: a reply carries one OPT RR when the query did and none when it did
// not, whatever the answer func added, and that OPT is owned by the root.
// PREVENTS: an answer func's own OPT reaching an unextended client, or a second
// OPT reaching any client.
// METHOD: an answer func that adds two OPT RRs, driven once with an EDNS query
// and once with a plain one, read back from the packed reply.
func TestRFC6891_ReplyCarriesOneRootOPTOrNone(t *testing.T) {
	ran := 0
	addsTwo := func(msg, _ *dns.Msg, _ Peer) bool {
		ran++
		for range 2 {
			opt := &dns.OPT{Hdr: dns.RR_Header{Name: "owner.example.test.", Rrtype: dns.TypeOPT}}
			opt.SetUDPSize(4096)
			msg.Extra = append(msg.Extra, opt)
		}
		return true
	}

	extended, wire := rfc6891Reply(t, recursiveQuery("example.test.", 1232), addsTwo)
	// RFC requirement: RFC6891-6.1.1-3 positive -- the answer func adds two OPT RRs, and the reply to an EDNS query carries exactly one.
	// RFC requirement: RFC6891-7-1 negative -- a query that carries an OPT is answered with one.
	if got := rfc6891OPTCount(extended); got != 1 {
		t.Fatalf("reply to an EDNS query carries %d OPT RRs, want 1", got)
	}
	if len(wire) < rfc6891OPTOctets {
		t.Fatalf("reply is %d octets, too short to hold an OPT RR", len(wire))
	}
	opt := wire[len(wire)-rfc6891OPTOctets:]
	// RFC requirement: RFC6891-6.1.2-1 positive -- the NAME octet of the reply's OPT RR is 0, the root domain, though the answer func named another owner.
	if opt[0] != 0 {
		t.Errorf("the OPT RR's NAME octet is %d, want 0 (root domain)", opt[0])
	}
	// Any uncompressed name ends in that zero octet, so the owner is read back whole too.
	if got := extended.IsEdns0().Hdr.Name; got != "." {
		t.Errorf("the reply's OPT RR is owned by %q, want the root domain", got)
	}
	if got := binary.BigEndian.Uint16(opt[1:3]); got != dns.TypeOPT {
		t.Errorf("the last record's TYPE is %d, want 41 (OPT)", got)
	}

	plain, _ := rfc6891Reply(t, recursiveQuery("example.test.", 0), addsTwo)
	// RFC requirement: RFC6891-7-1 positive -- a query with no OPT is answered with none, though the answer func added two.
	if got := rfc6891OPTCount(plain); got != 0 {
		t.Errorf("reply to a query with no OPT carries %d, want none", got)
	}
	if ran != 2 {
		t.Errorf("the answer func that adds two OPT RRs ran %d times, want once for each query", ran)
	}
}

// TestRFC6891_TwoOPTQueryIsNotAnswered
//
// VALIDATES: a query holding two OPT RRs is refused, so the one message shape
// Section 6.1.1 forbids is never treated as a valid query.
// PREVENTS: two contradictory offers being resolved by picking one of them.
func TestRFC6891_TwoOPTQueryIsNotAnswered(t *testing.T) {
	q := recursiveQuery("example.test.", 1232)
	second := &dns.OPT{Hdr: dns.RR_Header{Name: ".", Rrtype: dns.TypeOPT}}
	second.SetUDPSize(4096)
	q.Extra = append(q.Extra, second)

	reached := false
	reply, _ := rfc6891Reply(t, q, func(_, _ *dns.Msg, _ Peer) bool {
		reached = true
		return true
	})
	// RFC requirement: RFC6891-6.1.1-3 negative -- a query whose additional section holds two OPT RRs draws FORMERR and never reaches the answer func.
	if reply.Rcode != dns.RcodeFormatError {
		t.Errorf("rcode %s, want FORMERR", dns.RcodeToString[reply.Rcode])
	}
	if reached {
		t.Error("a query with two OPT RRs reached the answer func")
	}
}

// TestRFC6891_UnknownOptionIsIgnored
//
// VALIDATES: an option code Ze does not know changes nothing about the answer.
// PREVENTS: a client being refused, or losing its answer, for an option that a
// later document defines.
func TestRFC6891_UnknownOptionIsIgnored(t *testing.T) {
	q := recursiveQuery("example.test.", 1232)
	opt := q.IsEdns0()
	opt.Option = append(opt.Option, &dns.EDNS0_LOCAL{Code: dns.EDNS0LOCALSTART, Data: []byte{0xde, 0xad}})

	reply, _ := rfc6891Reply(t, q, answerN(3))
	// RFC requirement: RFC6891-6.1.2-3 positive -- a query whose OPT carries an option code from the local range is answered NOERROR with all its records and no option.
	if reply.Rcode != dns.RcodeSuccess {
		t.Errorf("rcode %s, want NOERROR", dns.RcodeToString[reply.Rcode])
	}
	if len(reply.Answer) != 3 {
		t.Errorf("reply carries %d records, want 3", len(reply.Answer))
	}
	replyOPT := reply.IsEdns0()
	if replyOPT == nil {
		t.Fatal("reply carries no OPT")
	}
	if len(replyOPT.Option) != 0 {
		t.Errorf("reply carries %d options, want none: Ze cannot answer an option it does not know", len(replyOPT.Option))
	}
}

// TestRFC6891_ReplyStaysWithinTheQuerysVersion
//
// VALIDATES: the reply to a query of any EDNS version uses the version 0
// format: VERSION 0, no option and no flag a later version could define.
// PREVENTS: a version 0 client being sent a format it cannot read.
func TestRFC6891_ReplyStaysWithinTheQuerysVersion(t *testing.T) {
	for _, version := range []uint8{0, 1, 255} {
		q := recursiveQuery("example.test.", 1232)
		q.IsEdns0().SetVersion(version)
		_, wire := rfc6891Reply(t, q, answerN(1))
		opt := wire[len(wire)-rfc6891OPTOctets:]
		// RFC requirement: RFC6891-6.1.3-2 positive -- queries of EDNS version 0, 1 and 255 each draw a reply OPT whose VERSION octet, flag bits and RDLEN are all 0.
		if opt[6] != 0 {
			t.Errorf("query version %d: reply VERSION %d, want 0", version, opt[6])
		}
		if flags := binary.BigEndian.Uint16(opt[7:9]); flags != 0 {
			t.Errorf("query version %d: reply flags %#04x, want 0", version, flags)
		}
		if length := binary.BigEndian.Uint16(opt[9:11]); length != 0 {
			t.Errorf("query version %d: reply RDLEN %d, want 0", version, length)
		}
	}
}

// TestRFC6891_OfferBelow512IsReadAs512
//
// VALIDATES: an advertised payload size under 512 octets bounds the reply at
// 512, and one above it bounds the reply at what was advertised.
// PREVENTS: a client's tiny offer truncating an answer plain DNS would carry.
func TestRFC6891_OfferBelow512IsReadAs512(t *testing.T) {
	for _, offer := range []uint16{1, 100, 511} {
		whole, wire := rfc6891Reply(t, recursiveQuery("example.test.", offer), answerN(14))
		if len(wire) <= 400 {
			t.Fatalf("reply is %d octets, too short to tell 512 from a smaller bound", len(wire))
		}
		// RFC requirement: RFC6891-6.2.3-1 positive -- offers of 1, 100 and 511 octets each draw a reply of more than 400 octets whole, and one too long for 512 octets cut to at most 512.
		if whole.Truncated {
			t.Errorf("offer %d: TC=1 on a reply of %d octets, want it whole", offer, len(wire))
		}
		cut, wire := rfc6891Reply(t, recursiveQuery("example.test.", offer), answerN(100))
		if !cut.Truncated {
			t.Errorf("offer %d: TC=0 on a reply that cannot fit 512 octets", offer)
		}
		if len(wire) > dns.MinMsgSize {
			t.Errorf("offer %d: reply is %d octets, want at most %d", offer, len(wire), dns.MinMsgSize)
		}
	}

	raised, wire := rfc6891Reply(t, recursiveQuery("example.test.", 1232), answerN(36))
	// RFC requirement: RFC6891-6.2.3-1 negative -- an offer of 1232 octets is not read as 512: a reply longer than 512 octets arrives whole.
	if raised.Truncated {
		t.Errorf("offer 1232: TC=1 on a reply of %d octets, want it whole", len(wire))
	}
	if len(wire) <= dns.MinMsgSize {
		t.Fatalf("reply is %d octets, too short to tell the offer from 512", len(wire))
	}
}

// TestRFC6891_OfferLastsOneTransaction
//
// VALIDATES: the payload size a client advertises bounds the reply to that
// query alone, and a reply over 512 octets is sent to a client that offers it.
// PREVENTS: a size learned from one query sizing the reply to the next, which
// another host behind the same address may have sent; and a forwarder that cuts
// every datagram to 512 octets.
// METHOD: one handler and one client address; an EDNS query, then a plain one,
// for the same name and the same 36 records, which need about 600 octets even
// compressed.
func TestRFC6891_OfferLastsOneTransaction(t *testing.T) {
	handler := Recursive(nil, answerN(36), nil, nil)

	offered := udpWriter()
	handler(offered, recursiveQuery("example.test.", 1232))
	octets := packedLen(t, offered.written)
	// RFC requirement: RFC6891-6.2.6-1 positive -- a datagram reply longer than 512 octets is sent whole to a client that offered 1232.
	// RFC requirement: RFC6891-6.2.3-2 negative -- within its own transaction the offer of 1232 octets is used.
	if offered.written.Truncated {
		t.Errorf("TC=1 on a reply of %d octets to an offer of 1232, want it whole", octets)
	}
	if octets <= dns.MinMsgSize {
		t.Fatalf("reply is %d octets, too short to tell a 512-octet limit", octets)
	}

	plain := udpWriter()
	handler(plain, recursiveQuery("example.test.", 0))
	// RFC requirement: RFC6891-6.2.3-2 positive -- the next query from the same address carries no OPT, and its reply is cut to 512 octets with TC set: the earlier offer is not remembered.
	// RFC requirement: RFC6891-6.2.6-1 negative -- only a client that offered no larger size is held to 512 octets.
	if !plain.written.Truncated {
		t.Error("TC=0 on an oversized reply to a query with no OPT, want 1")
	}
	if octets := packedLen(t, plain.written); octets > dns.MinMsgSize {
		t.Errorf("reply to a query with no OPT is %d octets, want at most %d", octets, dns.MinMsgSize)
	}
}

// TestRFC6891_UnextendedClientGetsPlainDNS
//
// VALIDATES: a client that sends no OPT gets an ordinary DNS answer.
// PREVENTS: EDNS being required of a client to be served.
func TestRFC6891_UnextendedClientGetsPlainDNS(t *testing.T) {
	reply, _ := rfc6891Reply(t, recursiveQuery("example.test.", 0), answerN(3))
	// RFC requirement: RFC6891-7-2 positive -- a query with no OPT is answered NOERROR with all its records, untruncated and with no OPT.
	if reply.Rcode != dns.RcodeSuccess {
		t.Errorf("rcode %s, want NOERROR", dns.RcodeToString[reply.Rcode])
	}
	if len(reply.Answer) != 3 {
		t.Errorf("reply carries %d records, want 3", len(reply.Answer))
	}
	if reply.Truncated {
		t.Error("TC=1 on a reply that fits, want 0")
	}
	if got := rfc6891OPTCount(reply); got != 0 {
		t.Errorf("reply carries %d OPT RRs, want none", got)
	}
}

// TestRFC6891_MalformedOPTDrawsFormErr
//
// VALIDATES: over a real listener, an OPT whose option claims more data than
// the record holds draws FORMERR, and the same OPT well formed is answered.
// PREVENTS: a malformed option being dropped in silence, or answered as if the
// option had been read.
// METHOD: a loopback listener with the recursive wrapper; the two queries
// differ in the option's length field alone.
func TestRFC6891_MalformedOPTDrawsFormErr(t *testing.T) {
	port := freePort(t)
	mgr := New(testLogger(), Recursive(nil, answerN(1), nil, nil),
		Options{UDPSize: RecursiveUDPSize, MsgAcceptFunc: RecursiveAccept})
	if err := mgr.reconcile(true, Listeners{Plain: []Endpoint{{IP: netip.MustParseAddr("127.0.0.1"), Port: port}}}, BindLenient); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	defer mgr.Stop()

	wire, err := recursiveQuery("example.test.", 1232).Pack()
	if err != nil {
		t.Fatalf("pack query: %v", err)
	}
	// optionQuery gives the query's OPT one option of two octets whose length
	// field says claimed. RDLEN is 6: code (2), length (2), data (2).
	optionQuery := func(claimed byte) []byte {
		query := append([]byte(nil), wire[:len(wire)-2]...)
		return append(query, 0, 6, 0xfd, 0xe9, 0, claimed, 1, 2)
	}

	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port)))
	// RFC requirement: RFC6891-7-4 positive -- a query whose OPT holds an option of two octets claiming ten draws FORMERR.
	if got := rfc6891RawExchange(t, addr, optionQuery(10)); got != dns.RcodeFormatError {
		t.Errorf("malformed option: rcode %s, want FORMERR", dns.RcodeToString[got])
	}
	// RFC requirement: RFC6891-7-4 negative -- the same query with the true length is answered NOERROR.
	if got := rfc6891RawExchange(t, addr, optionQuery(2)); got != dns.RcodeSuccess {
		t.Errorf("well-formed option: rcode %s, want NOERROR", dns.RcodeToString[got])
	}
}

// rfc6891RawExchange sends query to addr as one datagram, unparsed, and answers
// the rcode of the reply.
func rfc6891RawExchange(t *testing.T, addr string, query []byte) int {
	t.Helper()
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "udp", addr)
	if err != nil {
		t.Fatalf("dial %s: %v", addr, err)
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	if _, err := conn.Write(query); err != nil {
		t.Fatalf("send query: %v", err)
	}
	buf := make([]byte, RecursiveUDPSize)
	n, err := conn.Read(buf)
	if err != nil {
		t.Fatalf("read reply: %v", err)
	}
	reply := new(dns.Msg)
	if err := reply.Unpack(buf[:n]); err != nil {
		t.Fatalf("unpack reply: %v", err)
	}
	return reply.Rcode
}
