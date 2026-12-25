---
spec: ipsec-local-address-explicit
topic: IPsec
feature: ipsec-data-model
pages: docs/guide/ipsec.md, docs/guide/configuration.md, docs/guide/migrating-from-vyos.md, docs/guide/production-diagnostics.md
compare: none: searched docs/comparison.md, website/compare/bgp.md, and website/compare/nos.md for local-address; none mention it
checked: website/use-cases/site-to-site-vpn/index.md
---

## Before

An initiating IPsec site-to-site peer (`connection-type initiate`, or no `connection-type`) could leave `local-address` absent, and Ze silently picked either the first IPv4 address of `vpn ipsec interface` or the routing table's source address without stating which rule applied. `local-address auto` was refused with advice to delete the leaf, `0.0.0.0` and `::` were accepted, and an address whose family differed from `remote-address` was not refused at configuration time. On a wildcard IKE socket without `vpn ipsec interface`, `IKE_SA_INIT` did not bind the peer's configured literal source address on send.

## After

Every initiating IPsec site-to-site peer must state `local-address` as an explicit IP address or `auto` (offered in editor tab-completion). `ze config validate`, commit, and reload refuse an initiating peer missing `local-address`, refuse `0.0.0.0` and `::`, refuse `any` or an interface name, and refuse an address-family mismatch against a literal `remote-address`, printing the exact `set` command to fix it. `connection-type respond` peers still treat `local-address` as optional (equal to `auto`, so adding `local-address auto` restarts no running tunnel). With `vpn ipsec interface` configured, `local-address auto` sends from that interface's first IPv4 address and follows address changes (including MOBIKE); without `interface`, `auto` uses the routing table's source toward the peer. At `ze start` on an older file with a missing, unspecified, or family-mismatched `local-address`, Ze still starts: only the affected peer is held silent and reported under `doctor-service-not-started` while healthy peers, `unmatched discard`, and bound XFRM interface SPD entries stay in force, and committing the fix starts the peer and clears the report. A literal `local-address` the router does not hold yet is accepted, logs the peer and address, sends from that configured address once available, and never silently falls back to the route source on a wildcard socket. Existing configurations with initiating peers that omit `local-address` must add `local-address auto` or an explicit IP address before upgrading.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
