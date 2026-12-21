// Design: docs/architecture/dns/lan-resolver.md -- an upstream datagram that does not parse is not the reply
// RFC: standards/rfc/short/rfc6891.md -- EDNS(0), the deprecated Binary Labels
// Related: forward.go -- exchangeWire, which reads every upstream reply
// Related: rfc5625_passthrough_test.go -- listeningResolver and tkeyRR

package dnsresolver

import (
	"bytes"
	"encoding/binary"
	"net"
	"testing"
	"time"

	"github.com/miekg/dns"
)

// rfc6891BinaryLabel is a Binary Label of 32 bits: its type octet has the
// extended label type 0b01 in the top two bits, then come the count of bits
// and the bits. No other name of these tests holds these octets, so finding
// them in a message shows the label was passed on.
var rfc6891BinaryLabel = []byte{0x41, 32, 0xde, 0xad, 0xbe, 0xef}

// rfc6891BinaryLabelReply is a reply to q whose one answer is a PTR record
// owned by the question's name and pointing at a name with a Binary Label. But
// for that label the record is one the resolver relays: it answers the name
// asked, in the class and type asked.
//
//	NAME      0xc00c, the question's name at octet 12
//	TYPE      PTR
//	CLASS     IN
//	TTL       300
//	RDLENGTH  octets of RDATA
//	RDATA     the Binary Label, then the root label
func rfc6891BinaryLabelReply(t *testing.T, q *dns.Msg) []byte {
	t.Helper()
	m := new(dns.Msg)
	m.SetReply(q)
	wire, err := m.Pack()
	if err != nil {
		t.Errorf("pack reply: %v", err)
		return nil
	}
	binary.BigEndian.PutUint16(wire[6:], 1) // ANCOUNT
	wire = append(wire, 0xc0, 12)
	wire = binary.BigEndian.AppendUint16(wire, dns.TypePTR)
	wire = binary.BigEndian.AppendUint16(wire, dns.ClassINET)
	wire = binary.BigEndian.AppendUint32(wire, 300)
	wire = binary.BigEndian.AppendUint16(wire, uint16(len(rfc6891BinaryLabel)+1))
	wire = append(wire, rfc6891BinaryLabel...)
	return append(wire, 0)
}

// rfc6891WireExchange sends query to addr as one datagram, unparsed, and
// answers the octets of the reply.
func rfc6891WireExchange(t *testing.T, addr string, query []byte) []byte {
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
	buf := make([]byte, dns.MaxMsgSize)
	n, err := conn.Read(buf)
	if err != nil {
		t.Fatalf("read reply: %v", err)
	}
	return buf[:n]
}

// TestRFC6891_BinaryLabelsAreNotPassed
//
// VALIDATES: a name with a Binary Label crosses the resolver in neither
// direction, for a query it resolves and for one it passes through unchanged.
// PREVENTS: the resolver relaying a label type the RFC deprecates, in
// particular on the pass-through path, which writes the upstream's octets.
// METHOD: a real listener between a raw client and an upstream that answers
// each query twice, first with a Binary Label and then without. The client's
// one reply must be the second. Then the client asks for a name with a Binary
// Label itself, and the upstream must not see that query.
func TestRFC6891_BinaryLabelsAreNotPassed(t *testing.T) {
	const target = "host.example.test."
	up := newFakeUpstream(t, func(q *dns.Msg, _ bool) []fakeReply {
		return []fakeReply{
			{wire: rfc6891BinaryLabelReply(t, q)},
			{msg: answerWith(q, q.Question[0].Name+" 300 IN PTR "+target)},
		}
	})
	addr := listeningResolver(t, up.upstream().addrPort())

	resolved := query("www.example.test", dns.TypePTR)
	passed := new(dns.Msg)
	passed.SetQuestion(passKey, dns.TypeTKEY)
	passed.Question[0].Qclass = dns.ClassANY
	passed.Extra = append(passed.Extra, tkeyRR())
	for _, asked := range []struct {
		path  string
		query *dns.Msg
	}{{"resolved", resolved}, {"passed through", passed}} {
		wire, err := asked.query.Pack()
		if err != nil {
			t.Fatalf("%s: pack query: %v", asked.path, err)
		}
		got := rfc6891WireExchange(t, addr, wire)
		// RFC requirement: RFC6891-5-1 positive -- an upstream reply whose answer holds a name with a Binary Label does not reach the client, which gets the ordinary reply that follows it, for a query the resolver answers itself and for a TKEY query it passes through.
		if bytes.Contains(got, rfc6891BinaryLabel) {
			t.Errorf("%s: the client's reply holds the upstream's Binary Label: %x", asked.path, got)
		}
		reply := new(dns.Msg)
		if err := reply.Unpack(got); err != nil {
			t.Fatalf("%s: unpack reply: %v", asked.path, err)
		}
		if len(reply.Answer) != 1 {
			t.Fatalf("%s: reply %v, want the one record of the upstream's second reply", asked.path, reply)
		}
		if ptr, isPTR := reply.Answer[0].(*dns.PTR); !isPTR || ptr.Ptr != target {
			t.Errorf("%s: answer %v, want a PTR record to %s", asked.path, reply.Answer[0], target)
		}
	}

	// The same question with its name replaced by the Binary Label and root.
	const questionTail = 4 // QTYPE and QCLASS
	plain := query(".", dns.TypePTR)
	wire, err := plain.Pack()
	if err != nil {
		t.Fatalf("pack query: %v", err)
	}
	asked := append([]byte(nil), wire[:len(wire)-questionTail-1]...)
	asked = append(asked, rfc6891BinaryLabel...)
	asked = append(asked, wire[len(wire)-questionTail-1:]...)
	before := up.queries.Load()
	got := rfc6891WireExchange(t, addr, asked)
	// RFC requirement: RFC6891-5-1 positive -- a client's query for a name with a Binary Label draws FORMERR and is not sent to the upstream.
	if rcode := int(got[3] & rcodeMask); rcode != dns.RcodeFormatError {
		t.Errorf("query for a name with a Binary Label: rcode %s, want FORMERR", dns.RcodeToString[rcode])
	}
	if bytes.Contains(got, rfc6891BinaryLabel) {
		t.Errorf("the reply holds the query's Binary Label: %x", got)
	}
	if after := up.queries.Load(); after != before {
		t.Errorf("the upstream saw %d queries, want none for a name with a Binary Label", after-before)
	}
}
