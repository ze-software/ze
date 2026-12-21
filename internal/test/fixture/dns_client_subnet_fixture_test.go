package fixture

import (
	"encoding/hex"
	"net"
	"net/netip"
	"testing"

	mdns "github.com/miekg/dns"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: the query client/dns-client-subnet sends is, after its identifier,
// the octets the geodns tests have always sent: one A question, RD clear, and an
// OPT RR whose only option is client subnet with the whole client address.
// PREVENTS: a truncated address, a wrong FAMILY, or a query with no option, each
// of which makes the server answer for another client.
func TestDNSClientSubnetQueryOctets(t *testing.T) {
	// flags 0000, QDCOUNT 1, ANCOUNT 0, NSCOUNT 0, ARCOUNT 1, then
	// a.example. A IN, then the root OPT RR with a 4096-octet payload size.
	const before = "00000001000000000001" + "0161076578616d706c6500" + "00010001" + "0000291000" + "00000000"
	for _, test := range []struct {
		client string
		option string
	}{
		{client: "192.0.2.9", option: "000c" + "0008" + "0008" + "0001" + "2000" + "c0000209"},
		{client: "2001:db8:e::1", option: "0018" + "0008" + "0014" + "0002" + "8000" + "20010db8000e00000000000000000001"},
	} {
		t.Run(test.client, func(t *testing.T) {
			wire, err := dnsClientSubnetQuery("a.example.", netip.MustParseAddr(test.client)).Pack()
			require.NoError(t, err)
			require.Greater(t, len(wire), 2)
			assert.Equal(t, before+test.option, hex.EncodeToString(wire[2:]))
		})
	}
}

// VALIDATES: the client accepts one NOERROR response with exactly the A record
// asked for, and refuses every other answer by name.
// PREVENTS: an answer from the wrong host set, an empty one, or two records
// where the config holds one, being read as the expected answer.
func TestJudgeDNSClientSubnet(t *testing.T) {
	want := netip.MustParseAddr("10.10.0.1")
	query := dnsClientSubnetQuery("a.example.", netip.MustParseAddr("192.0.2.9"))
	answer := func(rcode int, addresses ...string) *mdns.Msg {
		reply := new(mdns.Msg)
		reply.SetRcode(query, rcode)
		for _, address := range addresses {
			reply.Answer = append(reply.Answer, &mdns.A{
				Hdr: mdns.RR_Header{Name: "a.example.", Rrtype: mdns.TypeA, Class: mdns.ClassINET},
				A:   net.ParseIP(address),
			})
		}
		return reply
	}
	otherID := answer(mdns.RcodeSuccess, "10.10.0.1")
	otherID.Id = query.Id + 1

	for _, test := range []struct {
		name    string
		reply   *mdns.Msg
		refusal string
	}{
		{name: "the one expected record", reply: answer(mdns.RcodeSuccess, "10.10.0.1")},
		{name: "another address", reply: answer(mdns.RcodeSuccess, "10.20.0.1"), refusal: "want 10.10.0.1"},
		{name: "no record", reply: answer(mdns.RcodeSuccess), refusal: "want exactly one"},
		{name: "a second record", reply: answer(mdns.RcodeSuccess, "10.10.0.1", "10.20.0.1"), refusal: "want exactly one"},
		{name: "a failure that still carries the record", reply: answer(mdns.RcodeServerFailure, "10.10.0.1"), refusal: "rcode SERVFAIL"},
		{name: "another query's identifier", reply: otherID, refusal: "identifier"},
		{name: "the query itself", reply: query, refusal: "not a response"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := judgeDNSClientSubnet(query, test.reply, want)
			if test.refusal == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, test.refusal)
		})
	}
}

// VALIDATES: the driver carries the client address to a live UDP server and
// judges the answer it gets: each client gets its own record, and a client that
// gets another one's fails.
// PREVENTS: a driver that passes whatever the server answered.
func TestDNSClientSubnetAgainstALiveServer(t *testing.T) {
	packetConn, err := net.ListenPacket("udp", "127.0.0.1:0") //nolint:noctx // a loopback test socket the server owns
	require.NoError(t, err)
	handler := mdns.HandlerFunc(func(writer mdns.ResponseWriter, request *mdns.Msg) {
		address := "10.20.0.1"
		if opt := request.IsEdns0(); opt != nil && len(opt.Option) == 1 {
			subnet, isSubnet := opt.Option[0].(*mdns.EDNS0_SUBNET)
			if isSubnet && subnet.Address.Equal(net.ParseIP("192.0.2.9")) {
				address = "10.10.0.1"
			}
		}
		reply := new(mdns.Msg)
		reply.SetReply(request)
		reply.Answer = []mdns.RR{&mdns.A{
			Hdr: mdns.RR_Header{Name: request.Question[0].Name, Rrtype: mdns.TypeA, Class: mdns.ClassINET},
			A:   net.ParseIP(address),
		}}
		_ = writer.WriteMsg(reply) //nolint:errcheck // a lost answer fails the client
	})
	server := &mdns.Server{PacketConn: packetConn, Handler: handler}
	ended := make(chan error, 1)
	go func() { ended <- server.ActivateAndServe() }()
	t.Cleanup(func() {
		_ = packetConn.Close() //nolint:errcheck // ends the server
		assert.ErrorIs(t, <-ended, net.ErrClosed, "the server ended for another reason than the close above")
	})
	address := packetConn.LocalAddr().String()

	require.NoError(t, dnsClientSubnet(t.Context(), []string{address, "a.example", "192.0.2.9", "10.10.0.1"}))
	require.NoError(t, dnsClientSubnet(t.Context(), []string{address, "a.example", "203.0.113.9", "10.20.0.1"}))
	require.ErrorContains(t, dnsClientSubnet(t.Context(), []string{address, "a.example", "203.0.113.9", "10.10.0.1"}), "want 10.10.0.1")
}

// VALIDATES: a wrong argument is refused with the usage line.
// PREVENTS: a .ci typo that asks something other than what the test names.
func TestDNSClientSubnetRefusesWrongArguments(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"127.0.0.1:53", "a.example", "192.0.2.9"},
		{"127.0.0.1", "a.example", "192.0.2.9", "10.10.0.1"},
		{"127.0.0.1:53", "a.example", "not-an-address", "10.10.0.1"},
		{"127.0.0.1:53", "a.example", "192.0.2.9", "2001:db8::1"},
	} {
		require.ErrorContains(t, dnsClientSubnet(t.Context(), args), dnsClientSubnetUsage)
	}
}
