# NCSC BGP Technical Paper and RIPE-378 Onboarding Assessment

This note maps the recommendations of two non-normative operational BGP guidance
documents onto Ze's current implementation and open specification backlog:

- [NCSC Technical Report: Responsible Use of the Border Gateway Protocol (BGP) for ISP Interworking (v1.0)](../../standards/reference/ncsc/border-gateway-protocol-technical-paper.md)
- [RIPE-378: RIPE Routing Working Group Recommendations On Route-flap Damping](../../standards/reference/ripe/ripe-378.md)

Neither document is a wire-protocol standard and neither is enrolled in the RFC
conformance ledger (`standards/reference/README.md`). As with RFC 7454 (BCP 194), each
item is judged by whether Ze provides the mechanism, what Ze does by default,
and whether an open spec already owns the remaining work. No blanket compliance
claim is made.

## RIPE-378 alignment

| RIPE-378 section | Recommendation | Ze status | Mechanism and default |
|------------------|----------------|-----------|-----------------------|
| §4.0 Recommendation | Do not apply BGP route-flap dampening (RFC 2439) in ISP networks; obsoletes RIPE-178, RIPE-210, RIPE-229 | Followed | Ze excludes BGP route-flap dampening, including opt-in support (`docs/architecture/bgp/interface-event-reactions.md`, `spec-bcp194-5-damping`). No route-flap dampening code exists in Ze's BGP engine. |
| §5.0 Conclusion | Encourage viewing prefix flap statistics without applying flap damping | Open gap (no owning spec) | Ze tracks per-peer session flap counts (`sessionHealth.FlapCount`, `doctor-bgp-session-flap`), not per-prefix route flap counts. |
<!-- source: internal/component/bgp/reactor/session_health.go -- sessionHealth.FlapCount, sessionHealth.onStateChange -->

## NCSC BGP technical paper assessment

### Guiding principles (§12–§13)

| Section | Topic | Ze status | Mechanism, default, and owner |
|---------|-------|-----------|-------------------------------|
| §12.1–§12.2 | Current RIR and PeeringDB contact details and address allocation records | Operator process | Administrative registry maintenance outside router software. |
| §12.3 | Ingress and egress BGP route filtering | Shipped | Ordered import/export policy chains; eBGP with no explicit policy rejects routes in that direction by default (RFC 8212). |
| §12.3 | Anti-spoofing (BCP 38) | Shipped (partial on uRPF `ignore-default`) | Firewall ACLs and interface `rpf-check` (`strict` / `loose` / `disable`) for IPv4 (`rp_filter` sysctl) and IPv6 (nftables `fib` rule). Default is `disable`. See uRPF gap below. |
| §12.4 | BGP monitoring for hijacking and DDoS detection | Shipped | BMP exporter (`bgp-bmp`, RFC 7854 / 8671 / 9069), Looking Glass, anomaly detection (`internal/plugins/anomaly/`), and Prometheus metrics. |
| §13.1 | RPKI route signing (ROA creation in RIR) | Operator process | LIR / PI resource certification outside router software. |
| §13.2 Phase 1 | RPKI monitor mode (report Valid / Invalid / NotFound without dropping) | Shipped | `bgp-rpki` validates against RTR v1/v2 caches (RFC 8210 / 6811). Default `rpki action invalid` is `accept` (and `log-only` is supported), letting operators observe Valid, Invalid, and NotFound states before enforcing rejection. |
| §13.2 Phase 2 | RPKI full filtering (Accept Valid, Reject Invalid, Accept NotFound) | Shipped | Configure `rpki { action { invalid reject; } }` (`not-found` defaults to `accept`). |
<!-- source: internal/component/bgp/filterapi/export_kind.go -- UnconfiguredExportAccepts -->
<!-- source: internal/component/iface/config_sysctl.go -- applySysctl -->
<!-- source: internal/component/iface/rpf6.go -- desiredIPv6RPF -->
<!-- source: internal/component/bgp/plugins/bmp/bmp.go -- BMP monitoring plugin -->
<!-- source: internal/component/bgp/plugins/rpki/rpki_config.go -- parseRPKIConfig -->
<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- buildDecisions -->

### Recommended use of BGP (§14)

| Feature type | Target area | Ze status | Mechanism, default, and owner |
|--------------|-------------|-----------|-------------------------------|
| Filtering | General Prefix (special-use, bogons, over-specific lengths, own prefixes, own AS, IXP LANs) | Partial — owned by BCP 194 | Own-AS loop detection is built in and on by default (`loop-detection`). Prefix matching exists (`filter_prefix`). Shipped special-purpose/bogon lists, per-peer maximum prefix length defaults, own-prefix import derivation, and IXP LAN handling are owned by `plan/post-release/features/spec-bcp194-4-prefix.md`. |
| Filtering | Advanced Prefix (IPv6 IANA allocation, RPKI, RIR/IRR checks before accepting and advertising, max prefix warning) | Partial — owned by BCP 194 & IRR specs | RPKI (`bgp-rpki`) and per-family prefix warning + maximum limits (`session_prefix.go`) are shipped. IRR filtering (`filter_irr`) is shipped for ingress; bidirectional IRR filtering and policy application are owned by `plan/post-release/features/spec-irr-filtering-both-directions.md` and `plan/post-release/features/spec-irr-apply-policy.md`. IPv6 IANA-allocated prefix lists are owned by `plan/post-release/features/spec-bcp194-4-prefix.md`. |
| Filtering | AS_PATH (length validity, reject own AS / own prefixes with DDoS exception) | Partial — owned by BCP 194 | `filter_aspath_length` checks AS_PATH length limits; `loop-detection` rejects own AS by default with `allow-own-as` override; named-ASN rejection (`filter_path_asn`) is shipped. Own-prefix import derivation is in `plan/post-release/features/spec-bcp194-4-prefix.md`; enforce-first-AS and private-ASN rejection are in `plan/post-release/features/spec-bcp194-2-role-policy.md`. |
| Filtering | Egress, Forwarding, and Alignment | Partial — owned by BCP 194 | Import and export filter chains, `filter_path_asn`, and data-plane firewall ACLs exist. Role-derived import/export policy alignment is owned by `plan/post-release/features/spec-bcp194-2-role-policy.md`. |
| Filtering | Off-router monitoring | Shipped | BMP (`bgp-bmp`) exports Adj-RIB-In, Adj-RIB-Out, and Loc-RIB feeds to external collectors alongside Looking Glass and Prometheus metrics. |
| Scalability | Prefix-limits | Shipped | Per-peer, per-family `prefix maximum` and `prefix warning` thresholds (`session_prefix.go`). |
| Scalability | Aggregation (covering summary on blackhole route; NO_EXPORT / NOPEER on more-specifics) | Shipped | Static `blackhole` routes, `bgp aggregate` (`internal/component/bgp/plugins/rib/aggregate.go`), and well-known communities including `no-export` (RFC 1997) and `nopeer` (RFC 3765). |
| Scalability | Control Plane Policing (drop irrelevant packets; per-peer drop policy for out-of-profile protocol packets) | Partial — gap on per-peer policing | `control-plane-protection bgp` (`internal/plugins/copp/translate.go`) drops non-neighbor TCP/179 traffic and supports rate limiting with `over-limit-policy drop` by default. Non-TCP protocol policing is owned by `plan/post-release/features/spec-dataplane-seams-5-copp-non-tcp.md`. The BGP rate limiter applies one shared budget across all neighbors rather than per-peer policing (open gap, no owning spec). |
| Stability | Route-flap Dampening | Followed | NCSC recommends not using route-flap dampening (citing RIPE-378, RIPE-580, and NIST SP800-54). Ze excludes route-flap dampening by owner decision (`docs/architecture/bgp/interface-event-reactions.md`). |
| Stability | Graceful Restart (with BFD caution) | Shipped (doc note gap) | `bgp-gr` implements RFC 4724 Graceful Restart and RFC 9494 LLGR; BFD is supported (`internal/component/bfd/`). `docs/guide/graceful-restart.md` does not yet document the operational trade-off of combining BFD with BGP Graceful Restart. |
| Security | GTSM (RFC 3682 / RFC 5082) | Shipped | `internal/component/gtsm/` enforces outbound TTL and inbound minimum TTL on the listen path (delivered in `plan/learned/041-bcp194-session-protection.md`). |
| Security | Authentication (TCP MD5 and TCP-AO) | Shipped (MD5) / Spec'd (TCP-AO) | TCP MD5 (`connection md5`, RFC 2385) is shipped. TCP-AO (RFC 5925) is owned by `plan/post-release/features/spec-tcp-ao-rfc5925.md`. |
| Security | MD5 Key Management | Operator process / TCP-AO spec | Inter-peer key exchange and retention policy are operational processes. Linux `TCP_MD5SIG` holds one key per peer IP; hitless key rollover is part of TCP-AO (`plan/post-release/features/spec-tcp-ao-rfc5925.md`). |
| Security | ACLs (TCP/179 only to/from expected peers; established sessions) | Shipped | `control-plane-protection bgp` permits established/related connections and configured neighbors and drops unknown sources to port 179; general firewall rules express additional port/state policies. |
| Security | BCP 38/84 + uRPF (with `ignore-default`) | Partial — gap on `ignore-default` | Interface `rpf-check` supports `strict`, `loose`, and `disable` for IPv4 and IPv6, plus `hardened` sysctl profile. Loose uRPF currently counts a default route as valid; no `ignore-default` mode exists (open gap, no owning spec). |
| Security | Record Peering State Changes (syslog to SIEM) | Shipped | Peer session establishment and failure events are logged through `slogutil` (`peer_run.go`), which supports syslog forwarding (`backend syslog`, `internal/core/slogutil/syslog.go`). |
| DOS / DDOS | CPU Overload and Counter DDoS | Shipped | CoPP (`internal/plugins/copp/`), DDoS plugin (`internal/plugins/ddos/`), RTBH (RFC 7999), and FlowSpec (RFC 8955 / 8956). |
| General | BGP Route Refresh (RFC 2918) | Shipped | `internal/component/bgp/plugins/route_refresh/` implements RFC 2918 Route Refresh and RFC 7313 Enhanced Route Refresh. |
| IPv6 | De-aggregation prevention (/48 IPv6, /24 IPv4, max prefix tracking) | Partial — owned by BCP 194 | `filter_prefix` (`le`) and per-family `prefix maximum` are shipped. Default longest-prefix bounds are owned by `plan/post-release/features/spec-bcp194-4-prefix.md`. |
| IPv6 | Special Purpose Prefixes (`Global: False`) and allocated-space filtering (<1 month refresh) | Owned by BCP 194 | Owned by `plan/post-release/features/spec-bcp194-4-prefix.md`. |
<!-- source: internal/component/bgp/reactor/session_prefix.go -- raisePrefixThreshold -->
<!-- source: internal/component/bgp/plugins/filter_aspath_length/filter_aspath_length.go -- RunFilterAsPathLength -->
<!-- source: internal/component/bgp/plugins/rib/aggregate.go -- synthesizeAggregate -->
<!-- source: internal/component/bgp/wireu/wellknown.go -- ScanWellKnown -->
<!-- source: internal/plugins/copp/translate.go -- translatePolicy -->
<!-- source: internal/component/bgp/plugins/gr/gr.go -- Graceful Restart plugin -->
<!-- source: internal/component/gtsm/gtsm.go -- GTSM enforcement -->
<!-- source: internal/component/bgp/reactor/peer_run.go -- session established logging -->
<!-- source: internal/core/slogutil/syslog.go -- severityHandler -->
<!-- source: internal/component/bgp/plugins/route_refresh/route_refresh.go -- Route Refresh plugin -->
<!-- source: internal/component/bgp/plugins/filter_irr/filter_irr.go -- IRR prefix filter -->

## Unowned gaps identified

Three items from RIPE-378 and the NCSC paper are not yet shipped and have no
owning spec:

1. **Prefix flap statistics without dampening (RIPE-378 §5.0):** Expose
   per-prefix route flap counts for operator visibility while keeping
   route-flap dampening suppression excluded.
2. **Per-peer CoPP policing (NCSC §14 Scalability — Control Plane Policing):**
   Allow per-peer rate-limit / drop policing under `control-plane-protection
   bgp` so a single flooding peer cannot consume the shared neighbor budget.
3. **uRPF `ignore-default` mode (NCSC §14 Security — BCP 38/84 + uRPF):**
   Support loose reverse-path validation that ignores a default route (`0.0.0.0/0`
   or `::/0`) at internal network boundaries.

Additionally, `docs/guide/graceful-restart.md` can carry a short operational
note on combining BFD with BGP Graceful Restart (NCSC §14 Stability).
