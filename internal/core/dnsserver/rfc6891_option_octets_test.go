// Design: docs/architecture/dns/server-harness.md -- client-IP selection and the pass-through of a TKEY query
// RFC: standards/rfc/short/rfc6891.md -- EDNS(0), the options of an OPT RR
// Related: client.go -- querySubnet, reached through ClientIP
// Related: signed.go -- passWire, which packs an unsigned TKEY query again
// Related: rfc6891_recursive_test.go -- rfc6891RawExchange

package dnsserver

import (
	"bytes"
	"encoding/binary"
	"net"
	"net/netip"
	"strconv"
	"testing"

	"github.com/miekg/dns"
)

// TestRFC6891_OptionsAreReadAsBits
//
// VALIDATES: an option whose code Ze does not know keeps every bit it arrived
// with, and none of its bits changes what Ze reads from the option it knows.
// PREVENTS: option data being read as text, cut at a zero octet, masked, or
// searched for an address.
// METHOD: a raw query to a real listener whose OPT holds a client-subnet
// option among options of unknown codes. Their data is empty, a zero octet, a
// lone high bit, text that reads as an address, a client-subnet option's own
// data and every octet value. The query asks for a TKEY, so the wrapper hands
// it to the pass-through packed from the parsed options.
func TestRFC6891_OptionsAreReadAsBits(t *testing.T) {
	type received struct {
		wire  []byte
		query *dns.Msg
	}
	passed := make(chan received, 1)
	pass := &PassThrough{Signed: NewSignedQueries(), Forward: func(_ *dns.Msg, wire []byte, r *dns.Msg, _ Peer) ([]byte, bool) {
		passed <- received{wire: bytes.Clone(wire), query: r}
		return nil, true
	}}
	port := freePort(t)
	mgr := New(testLogger(), Recursive(nil, answerN(1), pass, nil),
		Options{UDPSize: RecursiveUDPSize, MsgAcceptFunc: RecursiveAccept, Signed: pass.Signed})
	if err := mgr.reconcile(true, Listeners{Plain: []Endpoint{{IP: netip.MustParseAddr("127.0.0.1"), Port: port}}}, BindLenient); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	defer mgr.Stop()

	everyOctet := make([]byte, 256)
	for value := range everyOctet {
		everyOctet[value] = byte(value)
	}
	// RFC 7871 Section 6: FAMILY 1, SOURCE PREFIX-LENGTH 24, SCOPE
	// PREFIX-LENGTH 0, then three octets of ADDRESS.
	subnet := []byte{0, 1, 24, 0, 198, 51, 100}
	otherSubnet := []byte{0, 1, 24, 0, 203, 0, 113}
	var options []byte
	for _, option := range []struct {
		code uint16
		data []byte
	}{
		{dns.EDNS0LOCALSTART, nil},
		{dns.EDNS0LOCALSTART + 1, []byte{0x00}},
		{dns.EDNS0LOCALSTART + 2, []byte{0x80}},
		{dns.EDNS0LOCALSTART + 3, []byte("203.0.113.7")},
		{dns.EDNS0LOCALSTART + 4, otherSubnet},
		{dns.EDNS0SUBNET, subnet},
		{dns.EDNS0LOCALSTART + 5, everyOctet},
	} {
		options = binary.BigEndian.AppendUint16(options, option.code)
		options = binary.BigEndian.AppendUint16(options, uint16(len(option.data)))
		options = append(options, option.data...)
	}

	q := recursiveQuery("key.example.test.", RecursiveUDPSize)
	q.Question[0].Qtype = dns.TypeTKEY
	wire, err := q.Pack()
	if err != nil {
		t.Fatalf("pack query: %v", err)
	}
	// The OPT is the last record and holds no option, so its RDLEN is the last
	// two octets.
	rdata := binary.BigEndian.AppendUint16(nil, uint16(len(options)))
	rdata = append(rdata, options...)
	raw := append(bytes.Clone(wire[:len(wire)-2]), rdata...)
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port)))
	if rcode := rfc6891RawExchange(t, addr, raw); rcode != dns.RcodeSuccess {
		t.Fatalf("rcode %s, want NOERROR", dns.RcodeToString[rcode])
	}

	// The reply is in hand, and the pass-through runs before it is written.
	var got received
	select {
	case got = <-passed:
	default:
		t.Fatal("the TKEY query was answered without reaching the pass-through")
	}
	// RFC requirement: RFC6891-6.1.2-2 positive -- options of six codes Ze does not know, among them one holding every octet value, leave Ze octet for octet as they arrived, and the client is read from the client-subnet option alone although two of the others hold another address.
	if !bytes.HasSuffix(got.wire, rdata) {
		t.Errorf("the OPT passed on is\n%x\nwant its RDATA as received\n%x", got.wire, rdata)
	}
	client, err := ClientIP(got.query, netip.MustParseAddr("127.0.0.1"), clientModeEDNS0)
	if err != nil {
		t.Fatalf("ClientIP: %v", err)
	}
	if want := netip.MustParseAddr("198.51.100.0"); client.Addr != want || !client.FromSubnet {
		t.Errorf("client %v (from the option: %v), want %v from the client-subnet option", client.Addr, client.FromSubnet, want)
	}
}
