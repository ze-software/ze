// Design: docs/architecture/dns/lan-resolver.md -- the TTL of an RRSIG record is the TTL of the type it covers
// RFC: standards/rfc/short/rfc4034.md -- the TTL of an RRSIG record (Section 3)
// Related: rfc2181_resolver_test.go -- the whole-set rule for an RRSIG query

package dnsresolver

import (
	"strconv"
	"testing"
	"time"

	"github.com/miekg/dns"
)

// sigRR is one RRSIG record of s.test over the named type, with the given TTL
// and key tag.
func sigRR(covered string, ttl, keyTag int) string {
	return "s.test. " + strconv.Itoa(ttl) + " IN RRSIG " + covered +
		" 13 2 300 20261201000000 20261101000000 " + strconv.Itoa(keyTag) + " test. AAAA"
}

// sigTTLs reads reply as a client does, packed and then parsed, and returns the
// TTL of each RRSIG record by its key tag.
func sigTTLs(t *testing.T, reply *dns.Msg) map[uint16]uint32 {
	t.Helper()
	if reply == nil {
		t.Fatal("query dropped")
	}
	raw, err := reply.Pack()
	if err != nil {
		t.Fatalf("pack the reply: %v", err)
	}
	read := new(dns.Msg)
	if err := read.Unpack(raw); err != nil {
		t.Fatalf("unpack the reply: %v", err)
	}
	ttls := make(map[uint16]uint32)
	for _, rr := range read.Answer {
		if sig, ok := rr.(*dns.RRSIG); ok {
			ttls[sig.KeyTag] = sig.Hdr.Ttl
		}
	}
	return ttls
}

// expectSigTTLs fails unless reply holds exactly the signatures of want, each
// with its TTL.
func expectSigTTLs(t *testing.T, what string, reply *dns.Msg, want map[uint16]uint32) {
	t.Helper()
	got := sigTTLs(t, reply)
	if len(got) != len(want) {
		t.Fatalf("%s: signatures %v, want %v", what, got, want)
	}
	for tag, ttl := range want {
		if got[tag] != ttl {
			t.Errorf("%s: the signature with key tag %d carries TTL %d, want %d", what, tag, got[tag], ttl)
		}
	}
}

// VALIDATES: signatures over different types keep different TTLs in the answer
// to an RRSIG query, and signatures over one type share the lowest of theirs.
// PREVENTS: every RRSIG record of a name read as one RRset, which gave the
// signatures over A the shorter TTL of the signature over AAAA.
func TestRRSIGTTLIsPerTypeCovered(t *testing.T) {
	up := scriptedUpstream(t, func(q *dns.Msg) *dns.Msg {
		return answerWith(q, sigRR("A", 300, 1), sigRR("AAAA", 60, 2), sigRR("A", 200, 3))
	})
	r := newTestResolver(t, testConfig(up), newTestClock())
	reply := ask(r, query("s.test", dns.TypeRRSIG), "127.0.0.1", false)
	expectSigTTLs(t, "forwarded", reply, map[uint16]uint32{1: 200, 2: 60, 3: 200})
}

// VALIDATES: a cached RRSIG answer returns every signature with its own TTL
// aged, until the shortest TTL ends; then the whole answer is asked for again.
// PREVENTS: a hit that flattens the TTLs to the shortest one, and a hit that
// returns part of the signatures once the shortest TTL has ended.
func TestRRSIGCachedTTLsAgeSeparately(t *testing.T) {
	up := scriptedUpstream(t, func(q *dns.Msg) *dns.Msg {
		return answerWith(q, sigRR("A", 300, 1), sigRR("AAAA", 60, 2))
	})
	clock := newTestClock()
	r := newTestResolver(t, testConfig(up), clock)
	ask(r, query("s.test", dns.TypeRRSIG), "127.0.0.1", false)

	clock.advance(10 * time.Second)
	cached := ask(r, query("s.test", dns.TypeRRSIG), "127.0.0.1", false)
	if n := up.queries.Load(); n != 1 {
		t.Fatalf("upstream saw %d queries, want 1: the second answer did not come from the cache", n)
	}
	expectSigTTLs(t, "cached for 10 seconds", cached, map[uint16]uint32{1: 290, 2: 50})

	clock.advance(50 * time.Second)
	again := ask(r, query("s.test", dns.TypeRRSIG), "127.0.0.1", false)
	if n := up.queries.Load(); n != 2 {
		t.Fatalf("upstream saw %d queries, want 2: the answer outlived its shortest TTL", n)
	}
	expectSigTTLs(t, "asked again", again, map[uint16]uint32{1: 300, 2: 60})
}

// VALIDATES: each signature of an ANY answer carries the TTL of the RRset it
// covers, and an RRSIG query after it is still forwarded.
// PREVENTS: the ANY path giving every signature of the name one TTL, so the
// signature over a long-lived RRset expires before the data it covers.
func TestRRSIGAnyTTLMatchesCoveredSet(t *testing.T) {
	up := scriptedUpstream(t, func(q *dns.Msg) *dns.Msg {
		return answerWith(q,
			"s.test. 300 IN A 192.0.2.1", "s.test. 60 IN AAAA 2001:db8::1",
			sigRR("A", 300, 1), sigRR("AAAA", 60, 2))
	})
	r := newTestResolver(t, testConfig(up), newTestClock())
	reply := ask(r, query("s.test", dns.TypeANY), "127.0.0.1", false)
	expectSigTTLs(t, "ANY", reply, map[uint16]uint32{1: 300, 2: 60})

	covered := make(map[uint16]uint32)
	for _, rr := range reply.Answer {
		covered[rr.Header().Rrtype] = rr.Header().Ttl
	}
	if covered[dns.TypeA] != 300 || covered[dns.TypeAAAA] != 60 {
		t.Errorf("the covered RRsets carry TTLs A=%d AAAA=%d, want 300 and 60", covered[dns.TypeA], covered[dns.TypeAAAA])
	}

	ask(r, query("s.test", dns.TypeRRSIG), "127.0.0.1", false)
	if n := up.queries.Load(); n != 2 {
		t.Errorf("upstream saw %d queries, want 2: the ANY answer's signatures were cached", n)
	}
}

// VALIDATES: cache max-ttl caps each type's signatures on its own.
// PREVENTS: the cap lowering a signature whose own TTL is already under it.
func TestRRSIGMaxTTLCapsEachType(t *testing.T) {
	up := scriptedUpstream(t, func(q *dns.Msg) *dns.Msg {
		return answerWith(q, sigRR("A", 7200, 1), sigRR("AAAA", 60, 2))
	})
	cfg := testConfig(up)
	cfg.CacheMaxTTL = 600
	r := newTestResolver(t, cfg, newTestClock())
	reply := ask(r, query("s.test", dns.TypeRRSIG), "127.0.0.1", false)
	expectSigTTLs(t, "capped", reply, map[uint16]uint32{1: 600, 2: 60})
}
