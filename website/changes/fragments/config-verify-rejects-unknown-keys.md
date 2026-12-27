---
spec: config-verify-rejects-unknown-keys
topic: ExaBGP Migration
feature: exabgp-compatibility
pages: none: internal docs were updated and published user pages stay accurate.
compare: none: comparison tables are unaffected and website/compare/nos/architecture.md stays accurate.
checked: docs/features/exabgp-compatibility.md, docs/features/configuration.md, docs/guide/configuration.md, docs/guide/command-reference.md, website/use-cases/exabgp-migration/index.md, website/compare/nos/architecture.md
found-by: review
---

## Before

A misspelled field inside a named block such as `vpls site5 { endpint 5; }` skipped a statement with an unread warning. `ze exabgp migrate` exited 0 and wrote a VPLS route without that field. A one-line `route` entry stored undeclared attributes such as `bogus 5` during parsing. Parser warnings for nested blocks inside `freeform` sections such as `family` never reached the operator.

Many ExaBGP 4.2, 5.0, and 6.0 `neighbor` options were absent from the migration schema. Options such as `connect`, `listen`, `outgoing-ttl`, `incoming-ttl`, `md5-base64`, `peer-address`, `role`, `rate-limit`, `adj-rib-in`, `adj-rib-out`, `source-interface`, `confederation`, `flow-validation`, `route-target-filter`, and `tcp-ao` failed as unknown fields. ExaBGP boolean values such as `enabled` or bare flags failed too. An omitted `local-address` left no `connection { local { ip auto; } }` line. An ExaBGP API script that sent an IPv4 route with `next-hop self` to an IPv6 session failed instead of sending the router ID.

## After

Named flex blocks and one-line inline-list entries refuse undeclared keys at parse time. Each refusal names the line number, node, unknown key, and closest valid key. Containers with `ze:allow-unknown-fields` and `freeform` blocks still accept undeclared keys as designed.

`ze exabgp migrate` and `show exabgp migration config` now print parser warnings for nested blocks inside `freeform` sections. The migration schema declares all ExaBGP 4.2, 5.0, and 6.0 `neighbor` options and boolean spellings, and removes `ttl-security`. Supported options map to valid Ze settings, unsupported options refuse by name with a fix, and an absent `local-address` writes `connection { local { ip auto; } }`.

In `ze exabgp plugin`, an IPv4 route announcement with `next-hop self` resolves each IPv6 target's IPv4 `router-id` from `show bgp peer | session-facts`. Mixed selectors partition IPv4 and IPv6 targets, flush each partition, and emit one answer. Native `send bgp ... nhop self` keeps its session-address behavior.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
