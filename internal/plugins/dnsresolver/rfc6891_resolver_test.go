// Design: docs/architecture/dns/lan-resolver.md -- the upstream query and the client's reply each carry their own OPT
// RFC: standards/rfc/short/rfc6891.md -- EDNS(0), the forwarder between a client and its upstreams
// Related: rfc5625_passthrough_test.go -- tsigUpstream, listeningResolver and tkeyRR

package dnsresolver

import (
	"bytes"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/ze-software/ze/internal/core/dnsserver"
)

// rfc6891ForeignOPT is an OPT RR Ze never writes: 4000 octets, DO set and one
// option from the local range holding data. Wherever one shows up on the far
// side of the resolver, it was relayed.
func rfc6891ForeignOPT(data ...byte) *dns.OPT {
	opt := &dns.OPT{Hdr: dns.RR_Header{Name: ".", Rrtype: dns.TypeOPT}}
	opt.SetUDPSize(4000)
	opt.SetDo()
	opt.Option = []dns.EDNS0{&dns.EDNS0_LOCAL{Code: dns.EDNS0LOCALSTART, Data: data}}
	return opt
}

// rfc6891OwnOPT fails the test unless opt is the one Ze writes: size octets, DO
// clear and no option.
func rfc6891OwnOPT(t *testing.T, where string, opt *dns.OPT, size uint16) {
	t.Helper()
	if opt == nil {
		t.Fatalf("%s carries no OPT, want Ze's own", where)
	}
	if opt.UDPSize() != size {
		t.Errorf("%s: OPT advertises %d octets, want Ze's %d", where, opt.UDPSize(), size)
	}
	if opt.Do() {
		t.Errorf("%s: OPT has DO set, want it clear", where)
	}
	if len(opt.Option) != 0 {
		t.Errorf("%s: OPT carries options %v, want none", where, opt.Option)
	}
}

// TestRFC6891_OPTIsNeitherForwardedNorCached
//
// VALIDATES: an OPT RR stays on the hop it was sent on. The client's does not
// reach the upstream, the upstream's does not reach the client, and the cache
// returns the answer without one.
// PREVENTS: a client being offered a size, a flag or an option that another
// host advertised.
// METHOD: a client and an upstream that each send an OPT Ze never writes; the
// name is asked twice, the second time without an OPT and from the cache.
func TestRFC6891_OPTIsNeitherForwardedNorCached(t *testing.T) {
	up := newFakeUpstream(t, func(q *dns.Msg, _ bool) []fakeReply {
		m := answerWith(q, "www.example.test. 300 IN A 192.0.2.1")
		m.Extra = append(m.Extra, rfc6891ForeignOPT(0xbe, 0xef))
		return []fakeReply{{msg: m}}
	})
	r := newTestResolver(t, testConfig(up), newTestClock())

	q := query("www.example.test", dns.TypeA)
	q.Extra = append(q.Extra, rfc6891ForeignOPT(0xca, 0xfe))
	reply := ask(r, q, "127.0.0.1", false)
	if reply == nil {
		t.Fatal("no reply to the first query")
	}
	// RFC requirement: RFC6891-6.1.1-2 positive -- neither the client's OPT nor the upstream's crosses the resolver, and the second query, answered from the cache, draws none.
	// RFC requirement: RFC6891-6.2.6-3 positive -- the client offered 4000 octets with DO and an option, and the upstream query carries an OPT of its own: 1232 octets, DO clear, no option.
	sent := up.lastQuery()
	if sent == nil {
		t.Fatal("the upstream saw no query")
	}
	rfc6891OwnOPT(t, "upstream query", sent.IsEdns0(), upstreamUDPSize)
	// RFC requirement: RFC6891-6.2.6-2 negative -- a query the resolver answers itself is not simply forwarded, and its OPT is replaced on both hops.
	rfc6891OwnOPT(t, "client reply", reply.IsEdns0(), dnsserver.RecursiveUDPSize)

	cached := ask(r, query("www.example.test", dns.TypeA), "127.0.0.1", false)
	if cached == nil {
		t.Fatal("no reply to the second query")
	}
	if n := up.queries.Load(); n != 1 {
		t.Fatalf("the upstream saw %d queries, want 1: the second reply is not from the cache", n)
	}
	if opt := cached.IsEdns0(); opt != nil {
		t.Errorf("cached reply to a query with no OPT carries %v, want none", opt)
	}
	// RFC requirement: RFC6891-6.1.1-2 negative -- the A record of the same upstream reply is relayed and cached, so only the OPT is held back.
	if len(reply.Answer) != 1 {
		t.Errorf("first reply carries %d records, want the upstream's one", len(reply.Answer))
	}
	if len(cached.Answer) != 1 {
		t.Errorf("cached reply carries %d records, want one", len(cached.Answer))
	}
}

// TestRFC6891_PassedThroughOPTIsUnchanged
//
// VALIDATES: where the resolver simply forwards, which it does for a query
// carrying TKEY, the OPT RR crosses it unchanged both ways.
// PREVENTS: the resolver's own OPT replacing the one the two ends negotiate.
// METHOD: a real listener between a client and an upstream that records the OPT
// it receives and answers with another, over UDP and TCP.
func TestRFC6891_PassedThroughOPTIsUnchanged(t *testing.T) {
	up := newTSIGUpstream(t, func(q *dns.Msg) *dns.Msg {
		m := new(dns.Msg)
		m.SetReply(q)
		m.Extra = append(m.Extra, rfc6891ForeignOPT(0xbe, 0xef))
		return m
	})
	addr := listeningResolver(t, up.addr)

	for _, network := range []string{networkUDP, networkTCP} {
		q := new(dns.Msg)
		q.SetQuestion(passKey, dns.TypeTKEY)
		q.Question[0].Qclass = dns.ClassANY
		q.RecursionDesired = false
		q.Extra = append(q.Extra, tkeyRR(), rfc6891ForeignOPT(0xca, 0xfe))
		client := &dns.Client{Net: network, Timeout: 3 * time.Second}
		reply, _, err := client.Exchange(q, addr)
		if err != nil {
			t.Fatalf("%s: exchange through the resolver: %v", network, err)
		}
		_, _, extra := up.seen()
		if len(extra) == 0 {
			t.Fatalf("%s: the upstream saw no query", network)
		}
		received := &dns.Msg{Extra: extra[len(extra)-1]}
		// RFC requirement: RFC6891-6.2.6-2 positive -- the size, the DO bit and the option of the client's OPT reach the upstream, and those of the upstream's OPT reach the client.
		// RFC requirement: RFC6891-6.2.6-3 negative -- a query passed through unchanged is the same message on both hops, so it keeps its one OPT.
		rfc6891SameOPT(t, network+" upstream query", received.IsEdns0(), []byte{0xca, 0xfe})
		rfc6891SameOPT(t, network+" client reply", reply.IsEdns0(), []byte{0xbe, 0xef})
	}
}

// rfc6891SameOPT fails the test unless opt is rfc6891ForeignOPT holding data.
func rfc6891SameOPT(t *testing.T, where string, opt *dns.OPT, data []byte) {
	t.Helper()
	if opt == nil {
		t.Fatalf("%s carries no OPT, want the sender's", where)
	}
	if opt.UDPSize() != 4000 {
		t.Errorf("%s: OPT advertises %d octets, want the sender's 4000", where, opt.UDPSize())
	}
	if !opt.Do() {
		t.Errorf("%s: OPT has DO clear, want the sender's DO", where)
	}
	if len(opt.Option) != 1 {
		t.Fatalf("%s: OPT carries %d options, want the sender's one", where, len(opt.Option))
	}
	option, local := opt.Option[0].(*dns.EDNS0_LOCAL)
	if !local {
		t.Fatalf("%s: option is %T, want the local-range one sent", where, opt.Option[0])
	}
	if !bytes.Equal(option.Data, data) {
		t.Errorf("%s: option data %x, want %x", where, option.Data, data)
	}
}
