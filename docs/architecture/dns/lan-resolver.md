# LAN DNS Resolver

The `dnsresolver` plugin (`service dns-resolver`) answers recursive queries
from the hosts behind Ze. It is a caching forwarder: it answers from its cache,
or it sends the question to the upstream resolvers the operator names and
caches what comes back. It does not do full recursion from the root
(`spec-dns-resolver-recursion` owns that) and it does not validate DNSSEC
(`spec-dns-resolver-dnssec-validation` owns that).

The plugin answers through `dnsserver.Recursive`, the harness's recursive
wrapper. The wrapper owns the reply header, the OPT record, the opcode check,
the datagram bound and the single write: see
[the server harness](server-harness.md#a-recursive-service-gets-its-own-wrapper).
This page covers what the plugin decides inside that wrapper. The operator
guide is [the DNS resolver guide](../../guide/dns-resolver.md).

<!-- source: internal/plugins/dnsresolver/register.go -- init, runResolverPlugin -->
<!-- source: internal/plugins/dnsresolver/server.go -- newResolverServer, recursiveHandler -->

## Runtime state

With `process separate`, the engine starts `ze plugin dnsresolver`. The
resolver's CLI handler calls `cli.RunPlugin` to connect back over TLS and
attach the metrics publisher. Both process modes then enter
`runResolverPlugin` and use the same configuration transaction.

<!-- source: internal/plugins/dnsresolver/register.go -- init, runResolverPlugin -->
<!-- source: internal/component/plugin/cli/cli.go -- BaseConfig, RunPlugin, runPlugin, withForkedMetrics -->

One `resolver` lives for the whole plugin run. It holds the published policy,
the answer cache, the negative cache, the in-flight table, the limits and the
counters. A config apply replaces only the policy and the cache bound, so a
reload keeps the cache. The policy is an immutable snapshot of the applied
config (the source access policy, the forward list, the timeout and the limits),
and the query path reads it with one atomic load. Until the first apply no
policy exists, and a query is answered SERVFAIL; no listener is bound before
that apply.

<!-- source: internal/plugins/dnsresolver/state.go -- policy, newPolicy, resolver, newResolver, apply -->

## Request path

The resolver applies the [shared source access rules](../config/yang-config-design.md#service-source-access-lists)
before cache lookup, including for a client on an existing connection.
<!-- source: internal/plugins/dnsresolver/server.go -- resolver.admit -->
<!-- source: internal/plugins/dnsresolver/source_access_test.go -- TestResolverRequiresAnAllowedAddress -->
<!-- test: internal/plugins/dnsresolver/source_access_test.go TestResolverRequiresAnAllowedAddress -->

`resolver.answer` runs the checks cheapest first. The first check that decides
the query ends it.

| Step | Check | Result when it decides |
|------|-------|------------------------|
| 1 | A policy is published | SERVFAIL |
| 2 | The source passes the longest match across `allow-from` and `deny-from`. A tie denies access | REFUSED, counted as reason `acl` |
| 3 | The source is under `limit per-client-rate` | dropped, no reply |
| 4 | The query holds exactly one question | FORMERR, whatever its RD bit |
| 5 | RD is set | REFUSED, counted as reason `rd-clear`, whether or not the name is cached, so the cache cannot be snooped |
| 6 | The cache holds the answer | the cached answer, TTLs aged |
| 7 | The resolution (coalescing, outstanding bound, forwarding) | its answer, SERVFAIL, or a drop |

The source is the packet source (`dnsserver.RemoteAddr`), never an EDNS0
client-subnet option. Before these steps, the wrapper (`dnsserver.Recursive`)
runs three checks of its own, in this order, and a query one of them decides
never reaches `resolver.answer`:

| Order | Query | Answer |
|-------|-------|--------|
| 1 | carries more than one OPT RR | FORMERR (RFC 6891 Section 6.1.1) |
| 2 | its OPT names an EDNS version other than 0 | BADVERS (RFC 6891 Section 6.1.3) |
| 3 | its opcode is not QUERY | Not Implemented |

`countRejected` counts each of these replies in
`ze_dns_resolver_queries_total` like every other reply, BADVERS under the
`BADVERS` rcode label (`rcodeName`; the DNS library names RCODE 16 `BADSIG`,
its TSIG meaning). The listeners run `dnsserver.RecursiveAccept` as their
header filter in place of the DNS library's own (`server-harness.md`). It
passes a query with any opcode, and a query with no question or with 2 to 16
questions, to the resolver's handler, which answers it in the recursive shape
(RA set) and counts it. It rejects four headers before the handler runs:

| Header | Answer |
|--------|--------|
| more than 16 questions | the library's FORMERR |
| more than one answer record | the library's FORMERR |
| more than one authority record | the library's FORMERR |
| more than two additional records (which is where a query with three or more OPT RRs lands) | the library's FORMERR |

The library's FORMERR is not in the recursive shape. It carries the query's
identifier and the query's own TC, RD, RA, AD and CD bits, so RA is clear
unless the query set it. QR is set, the opcode is QUERY whatever the query
asked, and AA and Z are clear. It has no question, no OPT, and nothing in the
answer, authority or additional section. `ze_dns_resolver_queries_total` does
not count it. A header with QR set gets no reply, because `RecursiveAccept`
ignores it.

A header `RecursiveAccept` passes can still carry a body the library cannot
unpack. That query gets the same FORMERR, except that it keeps every question
the library unpacked before the failure, and the handler does not run, so the
metric does not count it either.

<!-- source: vendor/github.com/miekg/dns/server.go -- Server.serveDNS -->
<!-- source: vendor/github.com/miekg/dns/defaults.go -- Msg.SetRcodeFormatError -->
<!-- source: vendor/github.com/miekg/dns/msg.go -- Msg.setHdr, Msg.unpack -->

<!-- source: internal/plugins/dnsresolver/server.go -- resolver.answer, resolver.countRejected, newResolverServer -->
<!-- source: internal/plugins/dnsresolver/metrics.go -- rcodeName -->
<!-- source: internal/core/dnsserver/recursive.go -- Recursive, RecursiveAccept -->
<!-- test: internal/core/dnsserver/recursive_test.go -- TestRecursiveTwoOPT, TestRecursiveBadVersion -->
<!-- test: internal/plugins/dnsresolver/accept_test.go -- TestMalformedQueryShapedAndCounted, TestRcodeNameBadVers -->
<!-- test: internal/plugins/dnsresolver/server_test.go -- TestACLRefused, TestRDZeroRefused, TestQDCount, TestRateLimit -->

## Coalescing and the outstanding bound

`resolveShared` keys each resolution by name (case folded), type and class. The
first query for a key leads the resolution, and an identical query that arrives
while it runs waits for the leader's result instead of sending its own upstream
query. A waiter waits for the timeout at most, then answers SERVFAIL.

The leader takes one slot of `limit outstanding` before it resolves. When every
slot is taken, the query is dropped with no reply, and every waiter on that key
is dropped with it: the client sends the query again after its own timeout.

A waiter takes no resolution slot, but it holds a request goroutine and a
timer, so the waiters are bounded as well: at most `limit outstanding` of them
at once, counted apart from the resolutions. A query that would wait beyond
that is dropped and counted in `ze_dns_resolver_dropped_total`, so a flood of
one uncached question cannot park unbounded work. Unbound's
`num-queries-per-thread` bounds the same way, counting every client waiting for
an answer.

The leader finishes its flight and returns its slot on every exit, a panic
included, so its waiters are released and the next identical question can
lead.

<!-- source: internal/plugins/dnsresolver/resolve.go -- resolveShared, resolveCounted, awaitFlight -->
<!-- source: internal/plugins/dnsresolver/limit.go -- flightTable, limiter.acquire, limiter.acquireWaiter -->
<!-- test: internal/plugins/dnsresolver/server_test.go -- TestCoalescing, TestOutstandingBound, TestSlowUpstreamDoesNotBlockCache -->
<!-- test: internal/plugins/dnsresolver/resolve_test.go -- TestCoalescedWaitersBounded, TestLeaderPanicReleasesFlight -->

## Per-client rate

`limit per-client-rate` counts each source address in one-second windows. Over
the rate, the query is dropped, and one in ten of the excess is still answered,
so a client behind a shared address gets some answers (Unbound's
`ip-ratelimit-factor` default). The window table holds at most 65536 sources. A
new source that arrives while the table is full, after the stale windows are
swept, is dropped. A rate of 0 sets no limit and keeps no table.

<!-- source: internal/plugins/dnsresolver/limit.go -- limiter.admit, clientsMax, rateExcessPassEvery -->

## A query carrying TSIG or TKEY

A query that carries a TSIG RR, a TKEY question or a TKEY RR never reaches
`resolver.answer`: the wrapper hands it to `resolver.passThrough`
([the server harness](server-harness.md#a-query-carrying-transaction-security-passes-through-unchanged)).
RFC 5625 Section 4.5 asks a proxy to "forward packets unchanged (as
recommended above) or fully implement TSIG", and the resolver shares no key
with its clients, so it forwards. dnsmasq, the proxy most home gateways run,
draws the same line: `find_pseudoheader` in `src/edns0.c` marks a TKEY
question or a last-position TSIG RR as signed, "we cannot change a single bit
before forwarding".

`passThrough` runs steps 1 to 3 of the request path (`admit`), refuses a
query without exactly one question with FORMERR, and takes an outstanding
slot. It does not judge RD (RFC 2930 Section 4: a TKEY query "SHOULD NOT be
flagged as recursive"), and it neither reads nor fills the cache: a cached
answer carries no signature. `forwardUnchanged` sends the client's bytes to
each upstream in order, over the transport the query arrived on, with a
fresh random Query ID that the reply gets back as the client's (RFC 5625
Section 6.1: "changing the Query ID is acceptable and compatible with
proxying TSIG-signed packets"). The first matching reply is returned
whatever its RCODE, so a TSIG error reaches the client, and its TC bit
reaches the client as the upstream set it. No upstream answering is SERVFAIL.

A TKEY query with more than two additional records (a Diffie-Hellman TKEY
with its KEY RR and an OPT) still meets `RecursiveAccept`'s bound of two and
draws the library's FORMERR.

<!-- source: internal/plugins/dnsresolver/passthrough.go -- resolver.passThrough, resolver.forwardUnchanged -->
<!-- source: internal/plugins/dnsresolver/server.go -- resolver.admit, recursiveHandler -->
<!-- test: internal/plugins/dnsresolver/rfc5625_passthrough_test.go -- TestRFC5625SignedQueryForwardedUnchanged, TestRFC5625TKEYQueryProxied -->

## RFC 5625 on the resolver

| Row | What reaches the client and the upstream | Test |
|-----|-------------------------------------------|------|
| RFC5625-4.1-1 | A query with AD, CD and Z set is answered as usual | `TestRFC5625ResolverUnknownFlags` |
| RFC5625-4.2-1 | A compressed upstream reply reaches the client | `TestRFC5625ResolverCompressedReply` |
| RFC5625-4.3-1, RFC5625-4.3-2 | An unknown QTYPE and class CH reach the upstream; an unknown TYPE and class reach the client | `TestRFC5625ResolverUnknownTypeAndClass` |
| RFC5625-4.4-1, RFC5625-4.4-2 | An answer longer than the client's datagram limit is cut with TC set (`dnsserver.Recursive`, `send`); one that fits carries no TC | `TestRFC5625ResolverTruncationSetsTC` |
| RFC5625-4.4-3 | An upstream reply with TC is fetched again over TCP; when that fails the client gets SERVFAIL, never the cut answer with TC cleared | `TestRFC5625ResolverNeverDropsTC` |
| RFC5625-4.4.1-1, RFC5625-4.4.2-1 | A TCP query, and one with an OPT, are answered | `TestRFC5625ProxyTCPAndOPT` |
| RFC5625-4.5-1 | A TSIG-signed query reaches the upstream byte for byte, its signed reply the client | `TestRFC5625SignedQueryForwardedUnchanged` |
| RFC5625-4.5-2 | A TKEY query and its TKEY record reach the upstream, its TKEY answer the client | `TestRFC5625TKEYQueryProxied` |

A TCP client's query is still forwarded over UDP first (Forwarding, below),
which RFC5625-4.4.1-2 and RFC5625-4.4.1-3 advise against: an optional-figure
gap. A pass-through query uses the client's own transport.

<!-- source: internal/plugins/dnsresolver/resolve.go -- resolver.forward -->
<!-- source: internal/core/dnsserver/handler.go -- send -->
<!-- test: internal/plugins/dnsresolver/rfc5625_resolver_test.go -- TestRFC5625ResolverUnknownFlags, TestRFC5625ResolverCompressedReply, TestRFC5625ResolverUnknownTypeAndClass, TestRFC5625ResolverTruncationSetsTC, TestRFC5625ResolverNeverDropsTC, TestRFC5625ProxyTCPAndOPT -->

## Forwarding

`resolver.forward` sends the question to the upstreams of the published
policy, in passes over the list. That list is what `forward dns-source`
selects (`forwardUpstreams`): the `configured` class is the `forward server`
entries in the order the operator wrote them, each with its port, and the
`received` class is every resolver Ze learned, asked on port 53. With the
container absent the default is `configured`, then `received`, mode
`first-usable`, so a resolver with a `forward server` asks exactly those, and
one with none asks the learned servers. At most 8 upstreams are asked; a
selection longer than that is cut in list order and logged. The next upstream
is tried when one does not answer in its share, when the exchange fails, or
when it answers with an RCODE other than NOERROR or NXDOMAIN. When no upstream
gives a usable answer, the client gets SERVFAIL, which is never cached.

A UDP query or its reply can be lost, so an upstream that does not answer in
its share is asked again, with a fresh ID and source port, in the next pass
(RFC 1035 Section 4.2.1). Each pass asks only the upstreams still silent, in
list order, so every other upstream is tried before one is asked again. An
upstream whose exchange failed, or that answered an unusable RCODE, is not
asked again (RFC 1035 Section 7.2). The passes end at the `timeout` deadline
or at the 32-query budget, whichever comes first.

Each attempt waits for an equal share of the time left (`attemptShare`): the
time left split over the untried upstreams of the pass, or over as many
2-second attempts as it holds when that is more, 2 seconds being the minimum
retransmission interval RFC 1035 Section 4.2.1 recommends. Under the 10
second default a single upstream is asked up to five times, 2 seconds apart;
two upstreams are asked in turn, each twice, then once more each in the time
left. A `timeout` shorter than 2 seconds per upstream leaves one pass, so
every upstream is still tried once before the deadline.

A reply with TC set is asked again over TCP, to the same upstream, inside the
same attempt.

The learned servers reach the plugin as the `system-dns` snapshot. A plugin
that starts or restarts while leases exist holds no record until the engine
answers the replay it requests once started, so `admit` holds every query
until the policy built from the first accepted snapshot is stored
(`dnssource.Follower.AwaitReplay`, released by `Replayed` in `relearn`). The
hold ends after 2 seconds (`dnssource.ReplayWaitMax`) if no snapshot arrives,
and at once when the request could not be sent; every later query passes with
one lock and one channel receive. No query is therefore answered from the
empty list the plugin starts with. The DHCP server holds its replies the same
way (`docs/architecture/provisioning/dhcp-server.md`).

<!-- source: internal/core/dnssource/follow.go -- ExpectReplay, Replayed, AwaitReplay, ReplayWaitMax -->
<!-- source: internal/plugins/dnsresolver/state.go -- relearn -->
<!-- source: internal/plugins/dnsresolver/register.go -- followLearnedResolvers -->
<!-- test: internal/plugins/dnsresolver/replay_test.go -- TestQueryWaitsForReplay, TestQueryNotHeldWithoutReplay, TestReplayWaitBounded -->

A fresh snapshot replaces only the forward list of the published policy
(`resolver.relearn`); the answer and negative caches are kept, as dnsmasq
keeps its cache unless `--clear-on-reload` is set. An answer cached from the
old upstreams, a negative one included, is served until its TTL ends or
`clear dns resolver cache all` empties both caches.

<!-- source: internal/plugins/dnsresolver/state.go -- relearn, clearCaches -->

<!-- source: internal/plugins/dnsresolver/resolve.go -- resolver.forward, servfail -->
<!-- source: internal/plugins/dnsresolver/resolve.go -- forwardPass, attemptShare, retransmitIntervalMin -->
<!-- test: internal/plugins/dnsresolver/rfc1035_retransmit_test.go -- TestRFC1035LostQueryIsRetransmitted, TestRFC1035RetransmissionIsBounded -->
<!-- source: internal/plugins/dnsresolver/state.go -- forwardUpstreams -->
<!-- source: internal/plugins/dnsresolver/config.go -- forwardDefault, forwardRefusals, parseForwardSources -->
<!-- test: internal/plugins/dnsresolver/forward_test.go -- TestFailoverAndTimeout, TestUpstreamFailureRcode, TestTCPRetryOnTC -->

## The upstream query

The query sent upstream carries RD set, a fresh random identifier, the
question, and an OPT that advertises 1232 octets with DO clear. The resolver is
not security-aware, so it asks for no DNSSEC records, and it never forwards the
client's CD bit.

<!-- source: internal/plugins/dnsresolver/forward.go -- upstreamQuery, upstreamUDPSize -->
<!-- test: internal/plugins/dnsresolver/forward_test.go -- TestUpstreamQueryShape -->

## The exchange and reply matching

Each exchange dials its own socket, so the kernel picks a new ephemeral source
port for each one (RFC 5452 Section 9.2). The socket is connected, so a
datagram from another address or port never reaches the read. A reply is
accepted only when it has QR set, the query's identifier, exactly one question,
and the query's type, class and name (the name compared without case), as
RFC 5452 Section 9.1 asks.

On UDP a reply that does not match, or a datagram that does not parse, is
ignored and the read continues until the attempt's deadline. On TCP the stream
carries one reply, so a mismatch fails the exchange and the next upstream is
tried.

<!-- source: internal/plugins/dnsresolver/forward.go -- exchangeInDevice, exchangeWireInDevice, replyMatches -->
<!-- test: internal/plugins/dnsresolver/forward_test.go -- TestReplyMatching -->

## The work budget

One client query may cause at most 32 upstream queries (a TCP retry counts as
one) and 11 CNAME restarts, inside the `timeout` deadline (Unbound's
`max-sent-count` and `max-query-restarts` defaults, RFC 4035 Section 5.4). A
CNAME chain that comes back to a name it already passed is a loop. A query that
reaches a bound or a loop is answered SERVFAIL.

<!-- source: internal/plugins/dnsresolver/limit.go -- budget, upstreamQueriesMax, restartsMax -->
<!-- source: internal/plugins/dnsresolver/resolve.go -- resolver.resolve, resolver.absorb -->
<!-- test: internal/plugins/dnsresolver/forward_test.go -- TestWorkBudget -->

## Accepting a reply: bailiwick

`resolver.absorb` walks the reply's answer section from the question name along
its CNAME chain. It keeps only the RRsets of the question's class owned by the
question name or by a CNAME target on that chain, and an authority-section SOA
that owns the last name on the chain or one of its ancestors. Nothing else in
the reply is cached or returned, so an upstream cannot plant data for a name
nobody asked for.

When the upstream followed a CNAME but sent nothing about its target, and no
SOA says the target is empty, the resolver asks again for the target.

The chain follows the alias the client is given. When the cache holds a live
higher-ranked CNAME for a name on the chain, that CNAME is returned in place of
the reply's (RFC 2181 Section 5.4.1), and the walk continues from its target.
If that target differs from the reply's, the rest of the reply describes
another chain: its records, its RCODE and its SOA are not used, and the
resolver asks for the held target.

An ANY query is answered with every answer-section RRset the question name
owns, in the order the reply carries them, every RRSIG record of the name
included (RFC 2181 Section 5.3.1), each with the lowest TTL among the signatures
over the same type. A CNAME matches ANY as any other type at the node does, so
an ANY query follows no alias (RFC 1034 Section 4.3.2). Each RRset is cached
under its own type, where a later query for that type finds it, except the
RRSIG records: an ANY answer need not carry every signature the node holds, so
they are returned and never cached where an RRSIG query would read them. The ANY
answer itself is never cached: the per-type entries cannot prove they are every
RRset the node holds, so every ANY query is forwarded. Unbound caches a whole
ANY reply as one message instead.

<!-- source: internal/plugins/dnsresolver/resolve.go -- resolver.absorb, followsAlias, resolver.storeOwned, groupAnswer, findSOA -->
<!-- test: internal/plugins/dnsresolver/forward_test.go -- TestBailiwick -->
<!-- test: internal/plugins/dnsresolver/resolve_test.go -- TestAnyReturnsEveryOwnedRRset, TestAnyDoesNotFollowAlias, TestAnyDoesNotCacheRRSIGSet, TestHeldAliasRedirectsTheChain -->

## The answer cache

| Property | Behavior |
|----------|----------|
| Key | owner name (lower-cased), type and class; the records keep the case they arrived with |
| TTL | the lowest TTL of the RRset, capped by `cache max-ttl`; a TTL with the most significant bit set counts as 0 (RFC 2181 Section 8) |
| TTL of RRSIG records | each signature carries the lowest TTL among the signatures over the same type, capped the same way, because the RRSIG records of a name are not one RRset (RFC 4035 Section 2.2) and each has the TTL of the RRset it covers (RFC 4034 Section 3). They are cached as one entry that expires at the lowest of those TTLs, so a hit always returns every signature the reply held |
| TTL 0 | not cached |
| Aging | a hit returns each record with its own TTL less the whole seconds the entry has been held; an expired entry is a miss |
| Replace | a new RRset replaces the cached one whole, and is never merged with it (RFC 2181 Section 5.4) |
| Rank | the RRset owned by the name a reply was sought for, in a reply with AA set, outranks every other answer-section RRset; in an authoritative reply to an alias only the CNAME is authoritative, and the data at its target ranks as a non-authoritative answer; a live entry of the higher rank is kept and the lower-ranked RRset ignored (RFC 2181 Section 5.4.1), and the client is answered with the kept RRset at its remaining TTL, never the ignored copy |
| Bound | `cache size` entries, and 2 KiB of memory for each of them, counted together (`costOf`), because the owner of a zone chooses how large an answer is; the least recently used entry is evicted to make room; 0 caches nothing |

A forwarding upstream answers without AA, and RFC 2181 Section 5.2 lets a
client that sends every query to particular servers treat them as
authoritative for TTL purposes, which is the case here. Only answer-section
data is cached, so additional-section data is never returned as an answer.

A cache lookup follows cached CNAMEs within the restart bound. When any link
of the chain is missing, the whole question is resolved again from the start.

<!-- source: internal/plugins/dnsresolver/cache.go -- keyOf, rankOf, lru.put, lru.store, lru.get, receivedTTL, resolver.lookup -->
<!-- source: internal/plugins/dnsresolver/cache.go -- cacheEntry.aged -->
<!-- source: internal/plugins/dnsresolver/resolve.go -- resolver.storeRRset, trustedRecords, trustedSignatures -->
<!-- test: internal/plugins/dnsresolver/rrsig_ttl_test.go -- TestRRSIGTTLIsPerTypeCovered, TestRRSIGCachedTTLsAgeSeparately, TestRRSIGAnyTTLMatchesCoveredSet, TestRRSIGMaxTTLCapsEachType -->
<!-- test: internal/plugins/dnsresolver/resolve_test.go -- TestRefusedLowerRankAnswersCachedSet -->
<!-- test: internal/plugins/dnsresolver/cache_test.go -- TestCacheTTLDecrement, TestCacheCaseFold, TestCacheReplaceNotMerge, TestTTLHighBit, TestCacheMaxTTL, TestTrustRanking -->
<!-- test: internal/plugins/dnsresolver/rfc2181_resolver_test.go -- TestRFC2181LowerTrustNeverDisplacesHigher, TestRFC2181HigherTrustReplacesLower, TestRFC2181AliasTargetNotAuthoritative, TestRFC2181WholeSIGRRSet, TestRFC2181SectionSIGNotTheRRSet, TestRFC2181SectionSIGNotCached -->

## The negative cache

An NXDOMAIN answer is cached for the name, whatever the type. A NOERROR answer
with no data is cached for the name and the type. Each is cached only when the
reply carries an in-bailiwick SOA, for the lower of the SOA's TTL and its
MINIMUM field, capped by `cache max-negative-ttl` (RFC 2308 Section 5). A
negative answer without an SOA is returned to the client and not cached. A
cached negative answer returns the SOA in the authority section, with its TTL
aged.

The negative cache is a second LRU with the same `cache size` bound as the
answer cache, so the two together hold up to twice that many entries.

<!-- source: internal/plugins/dnsresolver/resolve.go -- resolver.storeNegative -->
<!-- source: internal/plugins/dnsresolver/cache.go -- typeNameError, resolver.lookup -->
<!-- source: internal/plugins/dnsresolver/state.go -- resolver.apply -->
<!-- test: internal/plugins/dnsresolver/cache_test.go -- TestNegativeCacheTTL, TestNegativeWithoutSOANotCached -->

## The sweeper

The resolver runs one long-lived goroutine. Every 10 seconds it frees the
expired entries of both caches and the rate windows older than the current
second, then publishes the cache-entry gauges. A lookup checks expiry itself,
so the interval bounds the memory dead entries hold, never what a client is
answered. The goroutine starts with the plugin and stops when it stops.

<!-- source: internal/plugins/dnsresolver/state.go -- sweepInterval, resolver.start, resolver.stop, resolver.sweep -->

## Reload

During installation the client must pass both the old and new source policies.
<!-- source: internal/core/sourceaccess/policy.go -- Compose -->
<!-- source: internal/plugins/dnsresolver/reload_window_test.go -- TestReloadWindowThroughInstall -->

The resolver declares `policy` in `ConfigReads`. Both the embedded and forked
resolver build their [source access lists](../../guide/source-access-lists.md)
from `service` and the address groups in the delivered `policy` section.
A commit that changes only a referenced group updates the resolver. While a reload reconciles the listeners, the resolver answers under the
running policy narrowed to the sources both the running and candidate
policies admit (`resolver.narrow`). A listener the reload binds
then never answers a source the running config refuses, a listener it keeps
never answers a source the candidate refuses, and a refused reload never
serves under the candidate's forward list or limits. The candidate's policy,
cache bound and shown config are published only once every listener it names
is bound. An unchanged listener set does not rebind: a reload that changes
only the source lists, their groups, `forward`, the cache or the limits keeps every socket, and a
TCP connection open across the reload carries on under the new policy.

The learned servers reach the plugin as the `system-dns` snapshot, in the
engine process or its own (`dnssource.Follower`, `followLearnedResolvers`).
The plugin asks for the current snapshot once started, so it forwards to the
leases that exist before the next change. A newer snapshot republishes the
policy from the applied config (`resolver.relearn`) and rebinds nothing; an
older one is dropped. Inside a reload's narrowed window it rebuilds the
window's policy, so the narrowing holds, and a refused reload restores the
running config over the records of that moment.
<!-- source: internal/plugins/dnsresolver/register.go -- followLearnedResolvers -->
<!-- source: internal/plugins/dnsresolver/state.go -- resolver.relearn, resolver.narrow, resolver.restore -->

A listener can name an address the host does not hold yet. The resolver sets
`IP_FREEBIND` on every listener socket (`dnsserver.Options.Freebind`, Linux
only), so the bind succeeds before the address is up, and the listener answers
from the moment the kernel holds it. A LAN resolver needs this for an address
that appears after the daemon starts: an L2TP pool gateway exists only while a
PPP session is up, and an interface address arrives when iface applies it. No
sysctl such as `net.ipv4.ip_nonlocal_bind` is needed. On another platform the
option has no effect, and such a bind fails.

At boot a listener that cannot bind is logged and the others serve. On a reload
a bind failure fails the commit, the harness binds the previous listeners
again, and the running policy and shown config are published again
(`resolver.restore`), so the running config keeps serving and `show
dns resolver` reports it. When even those listeners cannot bind again, the
error carries `sdk.ErrRunningConfigLost`, so the transaction installs the
running config again or restarts the plugin.

<!-- source: internal/plugins/dnsresolver/config_tx.go -- resolverInstaller.install, configureAtBoot -->
<!-- source: internal/plugins/dnsresolver/state.go -- resolver.narrow, resolver.restore -->
<!-- source: internal/core/sourceaccess/policy.go -- Compose -->
<!-- source: internal/plugins/dnsresolver/source_access.go -- validateResolverAccess, buildResolverAccess -->
<!-- source: internal/plugins/dnsresolver/config_tx.go -- parseResolverSections -->
<!-- test: internal/plugins/dnsresolver/config_tx_test.go -- TestRefusedReloadKeepsRunningPolicy -->
<!-- test: internal/plugins/dnsresolver/state_test.go -- TestNarrowedReloadWindow -->
<!-- test: internal/plugins/dnsresolver/resolve_test.go -- TestIntersectPrefixes -->
<!-- source: internal/plugins/dnsresolver/server.go -- resolverServer.reconcile -->
<!-- source: internal/plugins/dnsresolver/config.go -- parseConfig, checkEnabled -->
<!-- source: internal/plugins/dnsresolver/server.go -- newResolverServer -->
<!-- source: internal/core/dnsserver/freebind_linux.go -- ListenConfig -->
<!-- test: internal/plugins/dnsresolver/config_tx_test.go -- TestReloadKeepsListeners -->
<!-- test: internal/plugins/dnsresolver/freebind_linux_test.go -- TestListenBeforeAddressIsUp -->
<!-- test: internal/plugins/dnsresolver/server_test.go -- TestAllowFromReload -->

## Show and clear

`show dns resolver` reads the published policy, the applied config and the
counters, which are the state the query path reads. It counts configured
members in each source list. A reference counts once, independent of
the size of the group. The `refused-acl` total includes `refused-denied`
and `refused-not-allowed`. Each listener also
carries its `state`, one entry per transport (`udp`, `tcp`): `up` or `down` from
the harness's `OnListenerChange` edges, a crash included, keyed by address and
port, and `unknown` before the first edge. A listener a reload removes is
forgotten once the reload settles: its state and its
`ze_dns_resolver_listener_up` series are deleted (`listenerStates.prune`), so
no series reports a socket that no longer exists. `clear dns resolver cache
all` empties both caches and keeps the counters. The bare
`clear dns resolver cache` has no handler, so a word typed by mistake never
empties the cache. Both RPCs are owned by the plugin (`ze-dnsresolver:*`).

<!-- source: internal/plugins/dnsresolver/show.go -- handleShowDNSResolver, handleClearDNSResolverCache, resolver.show -->
<!-- source: internal/plugins/dnsresolver/yang/ze-dns-resolver-cmd.yang -- show and clear command tree -->
<!-- source: internal/plugins/dnsresolver/listener_state.go -- listenerStates -->
<!-- test: internal/plugins/dnsresolver/show_test.go -- TestShowAndClear -->
<!-- test: internal/plugins/dnsresolver/listener_state_test.go -- TestListenerStateByPort, TestPruneDeletesGaugeSeries -->

## Doctor

The plugin registers two `ze doctor` checks, which run only for an enabled
resolver whose config parses (config validation reports one that does not).

| Check | Code | Warns when |
|-------|------|------------|
| `dns-resolver-listen-capability` | `doctor-dns-resolver-port-unavailable` | a listener's bind is refused for lack of permission: a port below 1024 needs `CAP_NET_BIND_SERVICE` or root |
| `dns-resolver-upstream-reachable` | `doctor-dns-resolver-upstream-unreachable` | no `forward server` answers a probe for the root NS RRset within the doctor probe timeout (3 seconds at most); each server tried is named with its error |

A busy port is reported by the generic listener probe
(`doctor-listen-unavailable`), which sees the resolver's listeners through the
`ze:listener` marking, for UDP and TCP. An address that is not on the host yet
is not reported: the resolver binds with `IP_FREEBIND`, so a PPP pool gateway
that appears with the first subscriber session still binds, and the plugin
tells the probe so with `config.RegisterListenerFreebind`. Both probes then
bind with `IP_FREEBIND` too (`dnsserver.ListenConfig(true)`), as the resolver
does, so an absent address binds while a port another socket holds still
fails with `EADDRINUSE` and a refused permission still fails. A plain bind
would stop at `EADDRNOTAVAIL`, because Linux checks the address before the
port, and hide both. The upstream
probe sends the query the resolver itself sends, through the same exchange, and
any reply counts, whatever its RCODE.

<!-- source: internal/plugins/dnsresolver/doctor.go -- doctorChecks, listenerDiagnostics, upstreamDiagnostics, probeUpstreamInDevice -->
<!-- source: internal/plugins/dnsresolver/register.go -- RegisterListenerProtocols, RegisterListenerFreebind -->
<!-- source: internal/plugins/dnsresolver/doctor.go -- probeBindable -->
<!-- source: internal/component/doctor/checks_listener.go -- probeListener, bindProbe -->
<!-- test: internal/plugins/dnsresolver/doctor_test.go -- TestDoctorListenerPortUnavailable, TestDoctorUpstreamUnreachable -->
<!-- test: internal/plugins/dnsresolver/freebind_linux_test.go -- TestProbeBindableFreebind -->
<!-- test: internal/component/doctor/checks_listener_freebind_linux_test.go -- TestProbeListenerFreebindAcceptsAbsentAddress, TestProbeListenerFreebindAbsentAddressBusyPort -->

## Metrics

| Metric | Type | Labels | Counts |
|--------|------|--------|--------|
| `ze_dns_resolver_queries_total` | CounterVec | transport, rcode | queries answered, by transport (`udp`, `tcp`) and RCODE name |
| `ze_dns_resolver_source_refused_total` | CounterVec | reason | Source refusals by `denied` or `not-allowed` |
| `ze_dns_resolver_refused_total` | CounterVec | reason | REFUSED answers: `acl` or `rd-clear` |
| `ze_dns_resolver_rate_limited_total` | Counter | | queries dropped by `limit per-client-rate` |
| `ze_dns_resolver_dropped_total` | Counter | | queries dropped because every `limit outstanding` slot was taken, for a resolution or for a query waiting on one |
| `ze_dns_resolver_outstanding` | Gauge | | resolutions in progress |
| `ze_dns_resolver_cache_entries` | GaugeVec | cache | entries held: `answer` or `negative`, published by the sweeper and by a clear |
| `ze_dns_resolver_cache_hits_total` | Counter | | queries answered from the cache |
| `ze_dns_resolver_upstream_queries_total` | CounterVec | result | upstream exchanges: `answered`, `timeout`, `error`, `failure` (an RCODE other than NOERROR or NXDOMAIN), `truncated` (TC set, asked again over TCP) |
| `ze_dns_resolver_listener_up` | GaugeVec | protocol, address | 1 while a listener socket is bound, 0 once it is unbound or crashed; the series is deleted once a reload removes the listener; `address` is the IP and port (`127.0.0.1:53`), so two listeners on one IP are two series |

A dropped query gets no reply and is not counted in
`ze_dns_resolver_queries_total`. No label carries a client address or a queried
name, so the series count stays bounded.

<!-- source: internal/plugins/dnsresolver/metrics.go -- buildMetrics, resolverStats, upstreamResult -->
