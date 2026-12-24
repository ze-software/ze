// Design: docs/architecture/resolve.md -- DNS resolver outbound source-address

package dns

import (
	"errors"
	"net"
	"net/netip"
	"testing"

	mdns "github.com/miekg/dns"

	"github.com/ze-software/ze/internal/core/network"
)

// TestDNSClientSource verifies the resolver binds its UDP socket to a
// concrete source-address, lets the system choose for auto, and refuses an
// unstated zero SourceAddress without sending a packet.
func TestDNSClientSource(t *testing.T) {
	seen := make(chan net.IP, 2)
	pc, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("ListenPacket: %v", err)
	}
	srv := &mdns.Server{
		PacketConn: pc,
		Handler: mdns.HandlerFunc(func(w mdns.ResponseWriter, req *mdns.Msg) {
			if addr, ok := w.RemoteAddr().(*net.UDPAddr); ok {
				seen <- addr.IP
			}
			msg := new(mdns.Msg)
			msg.SetReply(req)
			msg.Answer = append(msg.Answer, &mdns.A{
				Hdr: mdns.RR_Header{Name: req.Question[0].Name, Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 60},
				A:   net.ParseIP("192.0.2.1"),
			})
			_ = w.WriteMsg(msg)
		}),
	}
	go srv.ActivateAndServe() //nolint:errcheck // stopped via cleanup
	t.Cleanup(func() { _ = srv.Shutdown() })

	srcAddr := netip.MustParseAddr("127.0.0.2")
	src, err := network.SourceAddressFromAddr(srcAddr)
	if err != nil {
		t.Fatalf("SourceAddressFromAddr: %v", err)
	}

	r := NewResolver(ResolverConfig{Timeout: 2})
	t.Cleanup(r.Close)

	// Explicit concrete source binds the local socket address.
	r.SetServerEntries([]Server{{Address: pc.LocalAddr().String(), Source: src}})
	if _, qerr := r.ResolveA("example.test"); qerr != nil {
		t.Fatalf("ResolveA with explicit source %s: %v", srcAddr, qerr)
	}
	if got := (<-seen).String(); got != srcAddr.String() {
		t.Fatalf("server observed source %s, want %s", got, srcAddr)
	}

	// Auto source succeeds without binding a fixed IP.
	r.SetServerEntries([]Server{{Address: pc.LocalAddr().String(), Source: network.SourceAddressAuto()}})
	if _, qerr := r.ResolveA("auto.test"); qerr != nil {
		t.Fatalf("ResolveA with auto source: %v", qerr)
	}
	<-seen

	// Unstated zero SourceAddress returns an error without opening a socket.
	r.SetServerEntries([]Server{{Address: pc.LocalAddr().String()}})
	_, qerr := r.ResolveA("unstated.test")
	if !errors.Is(qerr, network.ErrUnstatedSource) {
		t.Fatalf("ResolveA with unstated source err = %v, want ErrUnstatedSource", qerr)
	}
	select {
	case ip := <-seen:
		t.Fatalf("server received packet from %s despite unstated source", ip)
	default:
	}
}
