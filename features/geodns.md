# GeoDNS

## Meta

| Field | Value |
|-------|-------|
| Name | GeoDNS |
| Page | docs/architecture/dns/geodns.md |
| Kind | protocol |
| Subsystem | services |
| Scope | partial |
| Scope gaps | RFC 7871 resolver-side ECS and DNSSEC-tailoring gaps, RFC 7858 and RFC 8484 MUST gaps for DoT and DoH |
| Level | experimental |
| Components | internal/plugins/geodns |
| Real-path tests | test/plugin/geodns-show.ci, test/plugin/geodns-dot-pki.ci, test/ui/doctor-geodns.ci, test/parse/geodns-config.ci |
| RFCs | rfc7871, rfc7858, rfc8484 |
| Docs | docs/architecture/dns/geodns.md, docs/guide/as112.md |
| Doc review | 2026-12-31: the zone, SOA, source and listener leaves of the YANG module and the shared `dnsserver.Authoritative` handler match the description, and the gap counts of the three RFC summaries are unchanged. Earlier, 2026-12-17: Reclassified Scope from complete to partial to reflect the RFC 7871 (26 gaps, 1 partial), RFC 7858 (10 gaps) and RFC 8484 (5 gaps) rows recorded in standards/rfc/short/; description matches producing code. Earlier, 2026-11-28: `answerQuery`, `answerQuestions` and `subnetScope` in geodns/server.go implement source selection, negative answers and ECS reply scope as documented in the GeoDNS architecture. |
| Defect review | 2026-10-07: journal guard-added-to-one-half-of-a-pair.md row names geodns; journal rows naming a Component, not each re-verified here: gate-verdict-depends-on-the-machine.md:119, guard-added-to-one-half-of-a-pair.md:47, guard-added-to-one-half-of-a-pair.md:48, guard-added-to-one-half-of-a-pair.md:50, guard-added-to-one-half-of-a-pair.md:62 |
| Extra criteria | supported: each journal row naming a Component re-verified as fixed or not a defect = none yet |

## Description

Authoritative DNS server that selects the answer from the client's source IP, taken from the EDNS0 client-subnet option (RFC 7871) or the connecting address. Zones, host sets, per-source selection, and a configurable SOA (contact, serial mode, refresh, retry, expire, minimum) with the serial recomputed per generation. Optional DoT (RFC 7858) and DoH (RFC 8484), whose certificate is either a `cert-file`/`key-file` pair or a `tls { certificate <name> }` reference into the `pki {}` store; the two forms are mutually exclusive. Shares the authoritative answer handler with `as112`. <!-- source: internal/plugins/geodns/server.go -- answerQuestions, per-source resolution --> <!-- source: internal/plugins/geodns/yang/ze-geodns-conf.yang -- zones, client-subnet, tls certificate -->
