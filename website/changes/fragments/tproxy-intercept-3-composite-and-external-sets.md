---
spec: tproxy-intercept-3-composite-and-external-sets
topic: Firewall
feature: firewall
---

## Before

Sets populated out-of-band over netlink by external companion daemons were wiped whenever Ze reloaded or rolled back the firewall.

## After

Operators can declare an `external { family ipv4|ipv6; interval true|false; size <n>; timeout <sec>; }` source on `policy address-group` (augmented by firewall, refused on `invert yes`, prefix-only readers, VPP, and multi-table references). Ze creates the empty table-scoped kernel set (`pg4_<name>` or `pg6_<name>`), preserves externally populated elements in place across unrelated reloads and failed-apply rollbacks (refusing incompatible pre-existing kernel sets instead of wiping them), reports zero drift on live external elements, and exposes live occupancy through `show firewall group` and `show firewall ruleset`.

Commit verification also enforces Linux `nft_socket_validate` hook rules (`prerouting`, `input`, and `output` only, including regular chains reached via `jump`/`goto`) for `when { socket-transparent; }`.

(Correlated `policy address-pair-group` / `source-destination-address` / PIPAPO pair sets and the `firewall-concat-interval` doctor check were removed on 2026-12-20; firewall rules match unary `policy address-group` entries with `source-address` and `destination-address` terms.)

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
