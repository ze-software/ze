package vrfnet

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

// VALIDATES: spec-vrf-3-linux-instances AC-16 -- with no device, Listen and Dial open
// ordinary sockets on every system. A device that is not there is an error that names
// it, and no socket is left open.
// PREVENTS: a service of a named instance that listens in the default one because its
// device is gone.
func TestListenAndDialNeedTheirDevice(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	listener, err := Listen(ctx, "", "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen in the default instance: %v", err)
	}
	defer func() { _ = listener.Close() }()
	conn, err := Dial(ctx, "", "tcp4", listener.Addr().String())
	if err != nil {
		t.Fatalf("dial in the default instance: %v", err)
	}
	if err := conn.Close(); err != nil {
		t.Errorf("close: %v", err)
	}

	// The second name is longer than a device name can be.
	for _, device := range []string{"ze-absent", "ze-a-name-of-more-than-15"} {
		opened, err := Listen(ctx, device, "tcp4", "127.0.0.1:0")
		if err == nil {
			_ = opened.Close()
			t.Errorf("listen on the absent device %s: no error", device)
		} else if !strings.Contains(err.Error(), device) {
			t.Errorf("listen error %q does not name %s", err, device)
		}
		dialed, err := Dial(ctx, device, "tcp4", listener.Addr().String())
		if err == nil {
			_ = dialed.Close()
			t.Errorf("dial from the absent device %s: no error", device)
		} else if !strings.Contains(err.Error(), device) {
			t.Errorf("dial error %q does not name %s", err, device)
		}
	}
}

// VALIDATES: OwnedAliasPrefix is the mark the interface component writes on the
// devices it owns.
// Method: read the declaration from the source, because core cannot import a component.
// PREVENTS: the two copies drifting apart, after which the default instance would count
// the addresses of every member as its own.
func TestOwnedAliasPrefixIsTheInterfaceComponents(t *testing.T) {
	path := filepath.Join("..", "..", "component", "iface", "device_owner.go")
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "const ownedDeviceAliasPrefix = " + strconv.Quote(OwnedAliasPrefix)
	if !strings.Contains(string(source), want) {
		t.Errorf("%s does not hold %q", path, want)
	}
}

// VALIDATES: spec-names-never-through-resolv-conf Section 3 -- vrfnet.Dial
// refuses any non-IP hostname before invoking net.Dialer so future callers must
// resolve names through network.LookupHost first.
// PREVENTS: A caller passing a hostname to vrfnet.Dial and silently invoking
// Go's default resolver and /etc/resolv.conf.
func TestDialRefusesHostName(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	cases := []struct {
		network string
		address string
		want    string
	}{
		{network: "tcp", address: "router1.example.net:80", want: "router1.example.net"},
		{network: "tcp4", address: "localhost:80", want: "localhost"},
		{network: "udp", address: "radius.example.net:1812", want: "radius.example.net"},
		{network: "tcp", address: ":80", want: `""`},
		{network: "ip4:icmp", address: "probe.example.net", want: "probe.example.net"},
	}

	for _, tc := range cases {
		conn, err := Dial(ctx, "", tc.network, tc.address)
		if err == nil {
			_ = conn.Close()
			t.Errorf("Dial(%q, %q) succeeded, want hostname refusal", tc.network, tc.address)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Dial(%q, %q) error %q does not name %s", tc.network, tc.address, err, tc.want)
		}
		if !strings.Contains(err.Error(), "network.LookupHost") {
			t.Errorf("Dial(%q, %q) error %q does not direct caller to network.LookupHost", tc.network, tc.address, err)
		}
	}
}

// VALIDATES: TagAddrInstance preserves the underlying net.Addr via Unwrap so
// transport consumers inspecting *net.TCPAddr recover the exact endpoint
// (including IPv6 zone) on wrapped VRF connections.
// PREVENTS: BGP next-hop self failing with ErrNextHopSelfNoLocal on accepted
// VRF connections whose LocalAddr is tagged by vrffollow.
func TestTagAddrInstanceUnwrapsToUnderlyingAddr(t *testing.T) {
	scope, err := networkinstance.NamedScope("red")
	if err != nil {
		t.Fatalf("NamedScope: %v", err)
	}
	raw := &net.TCPAddr{IP: net.ParseIP("192.0.2.1"), Port: 179}
	tagged := TagAddrInstance(raw, scope)
	if got := AddrNetworkInstance(tagged); got != "red" {
		t.Fatalf("AddrNetworkInstance = %q, want red", got)
	}
	unwrapper, ok := tagged.(interface{ Unwrap() net.Addr })
	if !ok {
		t.Fatalf("tagged addr %T does not implement Unwrap() net.Addr", tagged)
	}
	if unwrapper.Unwrap() != raw {
		t.Fatalf("Unwrap() = %v, want %v", unwrapper.Unwrap(), raw)
	}
}
