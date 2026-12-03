// Design: docs/architecture/resolve.md -- DNS resolver and shared cache.
// Related: resolver_test.go -- testDNSServer.
package dns

import (
	"testing"

	mdns "github.com/miekg/dns"
	"github.com/stretchr/testify/require"
)

// VALIDATES: Typed DNS lookups return the requested records and use alias TTLs.
// PREVENTS: An alias hostname appearing in a typed result or outliving its TTL.
func TestResolveAliasRecords(t *testing.T) {
	addr, cleanup := testDNSServer(t, mdns.HandlerFunc(func(w mdns.ResponseWriter, q *mdns.Msg) {
		reply := new(mdns.Msg).SetReply(q)
		cname := &mdns.CNAME{
			Hdr:    mdns.RR_Header{Name: q.Question[0].Name, Rrtype: mdns.TypeCNAME, Class: mdns.ClassINET, Ttl: 30},
			Target: "target.example.net.",
		}
		reply.Answer = append(reply.Answer, cname)
		var target string
		switch q.Question[0].Qtype {
		case mdns.TypeA:
			target = "target.example.net. 300 IN A 192.0.2.4"
		case mdns.TypeAAAA:
			cname.Hdr.Ttl = 0
			target = "target.example.net. 300 IN AAAA 2001:db8::4"
		}
		if target != "" {
			rr, err := mdns.NewRR(target)
			if err != nil {
				t.Error(err)
				return
			}
			reply.Answer = append(reply.Answer, rr)
		}
		if err := w.WriteMsg(reply); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(cleanup)
	r := NewResolver(ResolverConfig{Servers: []string{addr}, CacheSize: 10})
	t.Cleanup(r.Close)

	for _, tc := range []struct {
		name  string
		qtype uint16
		want  []string
		ttl   uint32
	}{
		{"A", mdns.TypeA, []string{"192.0.2.4"}, 30},
		{"AAAA", mdns.TypeAAAA, []string{"2001:db8::4"}, 0},
		{"CNAME", mdns.TypeCNAME, []string{"target.example.net."}, 30},
		{"ANY", mdns.TypeANY, []string{"target.example.net."}, 30},
		{"TXT with no target RRset", mdns.TypeTXT, nil, 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			records, ttl, status, err := r.ResolveWithTTL("alias.example.net", tc.qtype)
			require.NoError(t, err)
			require.Equal(t, StatusSuccess, status)
			require.Equal(t, tc.want, records)
			require.Equal(t, tc.ttl, ttl)
			cached, ok := r.cache.get("alias.example.net", tc.qtype)
			if len(tc.want) > 0 && tc.ttl > 0 {
				require.True(t, ok)
				require.Equal(t, tc.want, cached)
				return
			}
			require.False(t, ok)
		})
	}
}
