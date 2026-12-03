// Design: docs/architecture/dns/lan-resolver.md -- request admission and forwarding.
// Related: helpers_test.go -- query, testConfig, newTestResolver, ask.

package dnsresolver

import (
	"net"
	"testing"

	"github.com/miekg/dns"

	"github.com/ze-software/ze/internal/core/dnsserver"
)

// VALIDATES: An admitted client's zero-prefix ECS query reaches the upstream.
// PREVENTS: Treating a request for address privacy as grounds for refusal.
func TestRFC7871ZeroPrefixClientAllowed(t *testing.T) {
	up := aUpstream(t, 0)
	r := newTestResolver(t, testConfig(up), newTestClock())
	reply := ask(r, zeroPrefixECSQuery(), "127.0.0.1", false)
	// RFC requirement: RFC7871-7.5-6 positive -- the LAN forwarder answers a
	// valid zero-prefix ECS query from an allowed source with the upstream A.
	if reply == nil || reply.Rcode != dns.RcodeSuccess || len(reply.Answer) != 1 {
		t.Fatalf("reply %v, want NOERROR and one upstream record", reply)
	}
	a, ok := reply.Answer[0].(*dns.A)
	if !ok || !a.A.Equal(net.IPv4(192, 0, 2, 1)) {
		t.Fatalf("answer %v, want A 192.0.2.1", reply.Answer[0])
	}
	if n := up.queries.Load(); n != 1 {
		t.Fatalf("upstream saw %d queries, want 1", n)
	}
}

// VALIDATES: The source ACL can refuse the same valid zero-prefix ECS query.
// PREVENTS: Treating the zero prefix as permission to bypass the source ACL.
func TestRFC7871ZeroPrefixClientRefusedByACL(t *testing.T) {
	up := aUpstream(t, 0)
	r := newTestResolver(t, testConfig(up), newTestClock())
	reply := ask(r, zeroPrefixECSQuery(), "192.0.2.2", false)
	// RFC requirement: RFC7871-7.5-6 negative -- the same valid zero-prefix ECS
	// query from a source outside allow-from receives REFUSED for the ACL.
	if reply == nil || reply.Rcode != dns.RcodeRefused || len(reply.Answer) != 0 {
		t.Fatalf("reply %v, want REFUSED with no records", reply)
	}
	if n := r.stats.refusedACL.Load(); n != 1 {
		t.Fatalf("ACL refusals %d, want 1", n)
	}
	if n := up.queries.Load(); n != 0 {
		t.Fatalf("upstream saw %d queries, want 0", n)
	}
}

func zeroPrefixECSQuery() *dns.Msg {
	q := query("www.example.test", dns.TypeA)
	q.SetEdns0(dnsserver.RecursiveUDPSize, false)
	q.IsEdns0().Option = []dns.EDNS0{&dns.EDNS0_SUBNET{
		Code:          dns.EDNS0SUBNET,
		Family:        1,
		SourceNetmask: 0,
		SourceScope:   0,
		Address:       net.IPv4zero,
	}}
	return q
}
