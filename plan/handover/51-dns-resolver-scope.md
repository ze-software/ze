# Handover: DNS scope under the home-resolver rules (2026-11-19)

Owner rules committed in 76dc8b66bc (ai/META-DECISIONS.md, "Goal and scope"):
DNS zone transfer is not required; a DNS requirement that binds only a role
neither the home-connection resolver nor GeoDNS/AS112 fill is out of scope,
its annotation naming that role; Ze may build its own DNS library on
miekg/dns ahead of use, counting a requirement met only once a shipped path
uses it.

## State at 2026-11-20 (session 57690576 hands over here)

Landed on main: the pre-2119 keyword rule and its gate (8cc0a93795, c4b77f99df,
register derived from the extraction's declared `prose` plus no BCP 14 citation);
RFC1035-4.2-1 and RFC2181-5.5-4 annotated as binding the zone-transfer role
(c9117eb99f, 0fe775d8f2); RFC 2308 enrolled (c9117eb99f) and its met rows proven
(8f52d99804); DNS defects fixed (cd9c79b63c: DoT on 53, cleartext on 853, DoH
negative freshness, GeoDNS ECS echo and FORMERR, SRV target); RFC 2181 and RFC 1035
resolver rows proven and the RFC 1035 extraction re-walked (3406b2f346); query
retransmission (3eabbf1443, RFC1035-4.2.1-4 met). 3eabbf1443 committed the two
internal/le/site/testdata goldens whole, which also carried another session's edits;
its body does not say so.

## Outstanding items

Items A, B, and the RFC 9582 summary edits of I are now committed under `standards/rfc/short/`. Remaining items:

| # | Item | State |
|---|------|-------|
| C | RFC 4035 3.1.5-3..-7 and RFC 4034/4035 signer rows stay counted gaps: RFC 4035 adopts BCP 14 and never names the bound role in a sentence the gate reads. A cross-RFC role sentence (RFC 1035 Section 2.2 for secondary servers) would express them | Gate extension, not built: new syntax `RFC 1035 §2.2 "<sentence>"`, roleSentenceGap loading another RFC's text |
| D | RFC 7871 positives without negatives, RFC 2308 DNSSEC rows (3-2, 5-2, 5-3, 6-2) | Gaps owed with DNSSEC validation (plan/post-release/features/spec-dns-resolver-dnssec-validation.md) |
| E | Interop test for the GeoDNS ECS echo (dig +subnet or a resolver with ECS against geodns) | Owed by interop-and-goal-validation for a wire change; not written |
| F | geodns/rfc7871_server_test.go VALIDATES comments describe the old no-echo behaviour | Tagged test: judge before the edit |
| G | The stub resolver's extractRecords appends a CNAME target into the A/AAAA lists | Unverified whether a caller is hurt; trace it |
| H | RFC 7534 3.5-1 and 3.5-2 are MUST rows on indicative or lowercase sentences in a BCP 14 RFC | Fix the levels with a correction |
| I | RFC 9582 (ROA validation, 16 MUST rows, not DNS): `Implementation` is `ze` with `{gap}` rows | Deciding whether the route-server profile (`Use cases: route-server`) moves to `Optional use cases` to match "after the first release" is still open for Thomas |
| J | Two drafts (draft-ietf-idr-linklocal-capability, sflow-v5) write lowercase obligations but stay upper case because drafts are unchanged | Owner may rule |

## Why no shape fits RFC 4035 Section 3.1.5

RFC 4035 (2005) is post-RFC 2119, so the role-sentence form is refused there, and
neither shape it keeps fits rows 3.1.5-3 to 3.1.5-7:

- Shape (a): each sentence's subject is a record ("the DS RRset", "NSEC RRs", "The
  parental NSEC RR at a zone cut", "the NSEC at the zone apex of the child zone",
  "RRSIG RRs"), never a role.
- Shape (b): no keyword-less sentence of Section 3.1.5 carries a scoping marker. The
  only role the section names is "authoritative name server", a role Ze fills through
  GeoDNS and AS112, so `{not-applicable}` on it is barred by rfc-compliance.
- RFC 4035 names no primary or secondary server anywhere; the role is defined in
  RFC 1035 Section 2.2, and the role sentence must be from the row's own RFC.

The `{gap}` reasons now name the primary or secondary zone-transfer server role and
the owner rule, with the GeoDNS, AS112, shared-handler and grep evidence; the rows stay
counted gaps, published under Unmet. Two routes would take them out, both gate
decisions for the main thread: (1) extend the role-sentence form to a post-RFC 2119 RFC
and to a sentence of another RFC (here RFC 1035 Section 2.2), or (2) read the heading
"Responding to Queries for Type AXFR or IXFR" as a declined-feature heading
(`{feature-declined: heading ...}` with a `Declined features` Meta row), which needs the
owner rule to count as Thomas declining zone transfer, and "not required" is not
"never".
