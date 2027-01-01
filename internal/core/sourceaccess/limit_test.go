// Related: limit.go -- the connection limits these tests fill

package sourceaccess

import (
	"net"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/core/policygroup"
)

// VALIDATES: one source holds at most connectionsPerSourceMax places, another
// source still gets one, and a place comes back when its connection closes.
// PREVENTS: one host taking every connection a service can hold.
func TestOneSourceCannotTakeEveryPlace(t *testing.T) {
	p := places{limits: ServiceLimits()}
	flood := netip.MustParseAddr("198.51.100.66")
	for range connectionsPerSourceMax {
		if reason, taken := p.take(flood); !taken {
			t.Fatalf("refused below the limit: %s", reason)
		}
	}
	if reason, taken := p.take(flood); taken || reason != reasonPerSource {
		t.Fatalf("past the limit: taken %v, reason %q", taken, reason)
	}
	if _, taken := p.take(netip.MustParseAddr("192.0.2.1")); !taken {
		t.Fatal("another source is refused")
	}
	p.give(flood)
	if _, taken := p.take(flood); !taken {
		t.Fatal("the place did not come back")
	}
}

// VALIDATES: an IPv6 source is counted by its /64, an IPv4 source is the same one
// in both spellings, and loopback has no limit of its own.
func TestHowASourceIsCounted(t *testing.T) {
	p := places{limits: ServiceLimits()}
	same := [][2]string{
		{"2001:db8:0:1::1", "2001:db8:0:1:ffff::2"},
		{"192.0.2.1", "::ffff:192.0.2.1"},
		{"fe80::1%eth0", "fe80::2%eth1"},
	}
	for _, pair := range same {
		if a, b := p.sourceOf(netip.MustParseAddr(pair[0])), p.sourceOf(netip.MustParseAddr(pair[1])); a != b {
			t.Errorf("%s and %s are two sources: %s, %s", pair[0], pair[1], a, b)
		}
	}
	if p.sourceOf(netip.MustParseAddr("2001:db8:0:1::1")) == p.sourceOf(netip.MustParseAddr("2001:db8:0:2::1")) {
		t.Error("two /64s are one source")
	}
	hosts := places{limits: Limits{Max: 2, PerSource: 1, PerAddress: true}}
	if hosts.sourceOf(netip.MustParseAddr("2001:db8::1")) == hosts.sourceOf(netip.MustParseAddr("2001:db8::2")) {
		t.Error("two hosts of one link are one source for a service that counts addresses")
	}

	for range connectionsPerSourceMax + 1 {
		if reason, taken := p.take(netip.MustParseAddr("127.0.0.1")); !taken {
			t.Fatalf("loopback is refused: %s", reason)
		}
	}
}

// VALIDATES: a listener holds at most connectionsMax connections.
func TestAListenerHasALimit(t *testing.T) {
	p := places{limits: ServiceLimits()}
	for i := range connectionsMax {
		if reason, taken := p.take(netip.AddrFrom4([4]byte{10, 0, byte(i >> 8), byte(i)})); !taken {
			t.Fatalf("connection %d is refused: %s", i, reason)
		}
	}
	if reason, taken := p.take(netip.MustParseAddr("192.0.2.1")); taken || reason != reasonFull {
		t.Fatalf("past the limit: taken %v, reason %q", taken, reason)
	}
}

// VALIDATES: a closed connection gives its place back once, however often it is
// closed.
func TestAcceptedConnectionGivesItsPlaceBackOnce(t *testing.T) {
	socket, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	policy, err := Build("test", nil, nil, policygroup.Lookup{})
	if err != nil {
		t.Fatal(err)
	}
	listener := NewListener(socket, policy, &Counters{})
	t.Cleanup(func() { _ = listener.Close() })
	client, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", socket.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	accepted, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	if listener.places.open != 1 {
		t.Fatalf("%d places taken, want 1", listener.places.open)
	}
	_ = accepted.Close()
	_ = accepted.Close()
	if listener.places.open != 0 {
		t.Fatalf("%d places taken after the close", listener.places.open)
	}
}
