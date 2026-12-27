// Design: docs/architecture/resolve.md -- VRF-scoped DNS dialing without fallback

package dns

import (
	"net"
	"testing"

	mdns "github.com/miekg/dns"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/network"
)

// TestDNSClientNetworkInstance verifies SetServerEntries normalizes "default"
// to empty, dials default-instance servers normally, and fails without falling
// back to default when a named VRF device does not exist.
func TestDNSClientNetworkInstance(t *testing.T) {
	seen := make(chan string, 4)
	pc, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	require.NoError(t, err)
	srv := &mdns.Server{
		PacketConn: pc,
		Handler: mdns.HandlerFunc(func(w mdns.ResponseWriter, req *mdns.Msg) {
			seen <- req.Question[0].Name
			msg := new(mdns.Msg)
			msg.SetReply(req)
			msg.Answer = append(msg.Answer, &mdns.A{
				Hdr: mdns.RR_Header{Name: req.Question[0].Name, Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 60},
				A:   net.ParseIP("192.0.2.10"),
			})
			_ = w.WriteMsg(msg)
		}),
	}
	go srv.ActivateAndServe() //nolint:errcheck // stopped via cleanup
	t.Cleanup(func() { _ = srv.Shutdown() })

	r := NewResolver(ResolverConfig{Timeout: 2})
	t.Cleanup(r.Close)

	r.SetServerEntries([]Server{
		{Address: pc.LocalAddr().String(), Source: network.SourceAddressAuto(), NetworkInstance: "default"},
		{Address: "198.51.100.53", Source: network.SourceAddressAuto(), NetworkInstance: "mgmt"},
	})
	stored := *r.servers.Load()
	require.Len(t, stored, 2)
	assert.Empty(t, stored[0].NetworkInstance)
	assert.Equal(t, "mgmt", stored[1].NetworkInstance)

	// Querying via "default" succeeds against the loopback server.
	r.SetServerEntries([]Server{{
		Address:         pc.LocalAddr().String(),
		Source:          network.SourceAddressAuto(),
		NetworkInstance: "default",
	}})
	ips, qerr := r.ResolveA("default-vrf.test")
	require.NoError(t, qerr)
	assert.Equal(t, []string{"192.0.2.10"}, ips)
	assert.Equal(t, "default-vrf.test.", <-seen)

	// Querying via an absent VRF fails without sending any packet in default.
	r.SetServerEntries([]Server{{
		Address:         pc.LocalAddr().String(),
		Source:          network.SourceAddressAuto(),
		NetworkInstance: "vrf-nonexistent",
	}})
	_, qerr = r.ResolveA("absent-vrf.test")
	require.Error(t, qerr)
	select {
	case qname := <-seen:
		t.Fatalf("default-instance server received query %q despite absent VRF device", qname)
	default:
	}
}
