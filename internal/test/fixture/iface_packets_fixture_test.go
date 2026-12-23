// Related: iface_packets_fixture.go -- the fixtures tested here

package fixture

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/test/runner"
)

// servedPackets starts a packet server of that name on a free port and answers the port,
// and what the server prints. The server ends with the test.
func servedPackets(t *testing.T, name string) (string, func() string) {
	t.Helper()
	reservation, _, err := runner.ReservePorts(26100, 1)
	if err != nil {
		t.Fatalf("no free port: %v", err)
	}
	t.Cleanup(reservation.Release)
	port := strconv.Itoa(reservation.Start)

	reader, writer := io.Pipe()
	ctx, cancel := context.WithCancel(t.Context())
	server := &packetServer{name: name, arrived: make(map[string]bool), out: writer}
	ended := make(chan error, 1)
	go func() {
		err := server.run(ctx, []string{port})
		_ = writer.Close()
		ended <- err
	}()
	t.Cleanup(func() {
		cancel()
		if err := <-ended; err != nil {
			t.Errorf("the server ended with %v", err)
		}
	})
	next := func() string {
		line := make([]byte, 128)
		size, err := reader.Read(line)
		if err != nil {
			t.Errorf("read what the server prints: %v", err)
		}
		return strings.TrimSpace(string(line[:size]))
	}
	if got, want := next(), name+": serving"; got != want {
		t.Fatalf("the server printed %q, want %q", got, want)
	}
	return port, next
}

// TestPacketSendNamesTheHost sends a packet of each kind to a host that answers, and
// expects another host too, which must fail.
//
// MUTATION: `if got != want` in packetSend turned into `if false` accepts another host.
func TestPacketSendNamesTheHost(t *testing.T) {
	port, printed := servedPackets(t, "red")
	for _, tc := range []struct{ protocol, address, arrived string }{
		{protocolUDP, "127.0.0.1", "udp4 "},
		{protocolUDP, "::1", "udp6 "},
		{protocolTCP, "127.0.0.1", "tcp4 "},
		{protocolTCP, "::1", "tcp6 "},
	} {
		arrived := make(chan string, 1)
		go func() { arrived <- printed() }()
		if err := packetSend(t.Context(), []string{tc.protocol, tc.address, port, packetAnswer, "red"}); err != nil {
			t.Errorf("%s to %s: %v", tc.protocol, tc.address, err)
		}
		if got, want := <-arrived, "red: got "+tc.arrived+port; got != want {
			t.Errorf("the server printed %q, want %q", got, want)
		}
		err := packetSend(t.Context(), []string{tc.protocol, tc.address, port, packetAnswer, "blue"})
		if err == nil || !strings.Contains(err.Error(), "got answer red, want answer blue") {
			t.Errorf("%s to %s accepted red for blue: %v", tc.protocol, tc.address, err)
		}
	}
}

// TestPacketSendRefusesARequest: a request that could never be judged is refused before a
// packet leaves.
func TestPacketSendRefusesARequest(t *testing.T) {
	for _, request := range []string{
		"udp 127.0.0.1 7000",
		"udp host 7000 answer red",
		"udp 127.0.0.1 - answer red",
		"raw 127.0.0.1 7000 answer red",
		"sctp 127.0.0.1 7000 answer red",
		"udp 127.0.0.1 7000 answer",
		"udp 127.0.0.1 7000 no-listener red",
		"udp 127.0.0.1 7000 silence",
		"tcp 127.0.0.1 7000 unreachable 192.0.2.1",
	} {
		if err := packetSend(t.Context(), strings.Fields(request)); err == nil || !strings.Contains(err.Error(), packetSendUsage) {
			t.Errorf("%q = %v, want its usage", request, err)
		}
	}
}

// TestPacketResult: an error decides only when a host or another router sent it.
//
// MUTATION: without `holdsAddress(own, source)` an address that nobody answers for on
// the link counts as a refusal of the router.
func TestPacketResult(t *testing.T) {
	own := []net.Addr{&net.IPNet{IP: net.ParseIP("192.0.2.2"), Mask: net.CIDRMask(24, 32)}}
	wrong := errors.New("wrong")
	for _, tc := range []struct {
		name   string
		err    error
		source string
		want   string
		fails  bool
	}{
		{name: "refused", err: os.NewSyscallError("read", syscall.ECONNREFUSED), want: packetNoListener},
		{name: "raw IPv4", err: syscall.ENOPROTOOPT, want: packetNoListener},
		{name: "raw IPv6", err: syscall.EPROTO, want: packetNoListener},
		{name: "router", err: syscall.EHOSTUNREACH, source: "192.0.2.1", want: "unreachable 192.0.2.1"},
		{name: "router, IPv6", err: syscall.ENETUNREACH, source: "2001:db8::1", want: "unreachable 2001:db8::1"},
		{name: "this host", err: syscall.EHOSTUNREACH, source: "192.0.2.2"},
		{name: "nobody", err: syscall.EHOSTUNREACH},
		{name: "late", err: os.ErrDeadlineExceeded},
		{name: "another error", err: wrong, fails: true},
	} {
		got, err := packetResult(tc.err, tc.source, own)
		if got != tc.want || (err != nil) != tc.fails {
			t.Errorf("%s: %q, %v, want %q, an error: %t", tc.name, got, err, tc.want, tc.fails)
		}
	}
}

// TestPacketStreamSaysWhoAnswers reads the first line of a stream, and ends it.
func TestPacketStreamSaysWhoAnswers(t *testing.T) {
	port, printed := servedPackets(t, "red")
	go printed()
	reader, writer := io.Pipe()
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- streamPackets(ctx, net.JoinHostPort("127.0.0.1", port), writer) }()
	line := make([]byte, 128)
	size, err := reader.Read(line)
	if got := string(line[:size]); err != nil || got != "answer 1 by red\n" {
		t.Errorf("the stream printed %q, %v", got, err)
	}
	cancel()
	if err := <-ended; err != nil {
		t.Errorf("the stream ended with %v", err)
	}
}

// TestSRv6TableCoversItsSID: the system RIB programs an SRv6 route only when a route of the
// main table leads to the SID, and that route must end at a device, not at a gateway.
//
// MUTATION: srv6TableSIDCover set to "2001:db8:6::/48" covers another SID.
func TestSRv6TableCoversItsSID(t *testing.T) {
	cover := srv6TableCover()
	if !netip.MustParsePrefix(cover.Prefix).Contains(netip.MustParseAddr(srv6TableSID)) {
		t.Errorf("%s does not hold the SID %s", cover.Prefix, srv6TableSID)
	}
	if cover.TableID != networkinstance.DefaultTableID {
		t.Errorf("the route is in table %d, want the main table", cover.TableID)
	}
	if cover.NextHop != "" || cover.Interface == "" {
		t.Errorf("the route leads to gateway %q, device %q, want a device alone", cover.NextHop, cover.Interface)
	}
}

// TestPolicyMarkRuleLeavesTheBypassOut reads the rules that a guest listed.
//
// MUTATION: strings.HasPrefix(fwmarkOf(line), "0x5") in policyMarkRule counts the rule of
// the MPLS bypass as one of a policy.
func TestPolicyMarkRuleLeavesTheBypassOut(t *testing.T) {
	for line, want := range map[string]bool{
		"0:\tfrom all lookup local": false,
		"1011:\tfrom all fwmark 0x5a000000/0xffff0000 unreachable proto 250": false,
		"10000:\tfrom all fwmark 0x50000 lookup 2000":                        true,
		"10001:\tfrom all fwmark 0x5ffff lookup 2001":                        true,
		"10002:\tfrom all fwmark 0x60000 lookup 100":                         false,
		"32766:\tfrom all lookup main":                                       false,
	} {
		if got := policyMarkRule(line); got != want {
			t.Errorf("policyMarkRule(%q) = %t, want %t", line, got, want)
		}
	}
}

// TestSRv6TableReadsTheEncapsulation judges what `ip -6 -N route show` prints.
//
// MUTATION: without the comparison with encapsulated in checkSRv6Table, a route that lost
// its SID passes.
func TestSRv6TableReadsTheEncapsulation(t *testing.T) {
	const (
		plain = "2001:db8:79::/48 via fc00:77::1 dev zevrft0 table 1001 proto 250 metric 20 pref medium "
		sid   = "2001:db8:79::/48 encap seg6 mode encap segs 1 [ 2001:db8:5::1 ] via fc00:77::1 dev zevrft0 table 1001 proto 250 metric 20 pref medium "
		other = "2001:db8:79::/48 encap seg6 mode encap segs 1 [ 2001:db8:5::2 ] via fc00:77::1 dev zevrft0 table 1001 proto 250 metric 20 pref medium "
	)
	for _, tc := range []struct {
		line         string
		table        uint32
		encapsulated bool
		accepted     bool
	}{
		{plain, 1001, false, true},
		{plain, 1001, true, false},
		{sid, 1001, true, true},
		{sid, 1001, false, false},
		{sid, 254, true, false},
		{other, 1001, true, false},
	} {
		err := checkSRv6Table(map[uint32][]string{1001: {tc.line}}, tc.table, tc.encapsulated)
		if (err == nil) != tc.accepted {
			t.Errorf("%q in table %d, encapsulated %t: %v", tc.line, tc.table, tc.encapsulated, err)
		}
	}
}
