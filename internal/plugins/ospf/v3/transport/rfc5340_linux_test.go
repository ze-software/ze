//go:build linux

// VALIDATES: RFC 5340 §A.1 / §4.2.2 -- the OSPFv3 transport runs directly over IPv6 with
// Next Header 89, so every datagram it sends carries protocol 89 and the only datagrams the
// kernel ever delivers to it are protocol-89 ones.
// PREVENTS: the OSPFv3 socket being opened on a different protocol number (which would both
// emit an unrecognizable Next Header and silently receive traffic that is not OSPF).

package transport

import (
	"context"
	"errors"
	"net"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
)

// RFC requirement: RFC5340-4.2.2-2 positive -- the Next Header field of the encapsulating IPv6
// header specifies the OSPF protocol (89): the transport opens its raw socket on the "ip6:89"
// network (listenNetwork, backend_linux.go:28), which is what stamps Next Header 89 on every
// packet sent and is the kernel's demux key for every packet received, matching the OSPF
// protocol number the package declares (Protocol, multicast.go:11).
func TestRFC5340TransportUsesOSPFProtocolNumber(t *testing.T) {
	if Protocol != 89 {
		t.Fatalf("OSPF protocol number = %d, want 89 (RFC 5340 §A.1)", Protocol)
	}
	if listenNetwork != "ip6:89" {
		t.Fatalf("OSPFv3 listen network = %q, want %q: the socket protocol IS the Next Header value",
			listenNetwork, "ip6:89")
	}

	withFakeResolver(t,
		func(string) (iface.LinuxControlDevice, error) {
			return iface.LinuxControlDevice{Name: "eth0", Index: 7}, nil
		},
		func(string) ([]iface.AddrInfo, error) {
			return []iface.AddrInfo{{Address: "fe80::1", Family: "ipv6", LinkLocal: true}}, nil
		},
	)
	stop := errors.New("socket parameters captured")
	var network string
	backend := linuxBackend{listenPacket: func(_ context.Context, requestedNetwork, _ string) (net.PacketConn, error) {
		network = requestedNetwork
		return nil, stop
	}}
	if _, err := backend.OpenInterface("eth0", nil); !errors.Is(err, stop) {
		t.Fatalf("opening the interface did not reach the packet listener: %v", err)
	}
	if network != "ip6:89" {
		t.Fatalf("OpenInterface requested network %q, want ip6:89 for IPv6 Next Header 89", network)
	}
}
