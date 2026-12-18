---
spec: tproxy-intercept-3-composite-and-external-sets
topic: Firewall
feature: firewall
---

## Before

Firewall terms could only approximate correlated `(source, destination)` address-pair matching with separate per-pair terms or an inaccurate Cartesian product of `source-address @a` and `destination-address @b`. Sets populated out-of-band over netlink by external companion daemons were wiped whenever Ze reloaded or rolled back the firewall.

## After

Operators can define correlated `(source, destination)` CIDR or host tuples under `policy { address-pair-group <name> { pair <id> { source ...; destination ...; } } }` and match them in a single rule with `when { source-destination-address @<name>; }` on the Linux `kernel` firewall backend. Lowering uses per-family PIPAPO concatenated interval sets (`pg2v4_<name>` and `pg2v6_<name>`, distinct from `pgp_` port groups) with inclusive `[Key, KeyEnd]` elements and `NFT_REG32_00`/`NFT_REG32_01` (IPv4) or `NFT_REG_1`/`NFT_REG_2` (IPv6) loads. Commit-time verification refuses CIDR host bits, mixed-family pairs, nested or duplicate pairs (naming both entries), empty static pair groups with `invert yes` or in blocking rules, and VPP backend usage.

Operators can also declare an `external { family ipv4|ipv6; interval true|false; size <n>; timeout <sec>; }` source on `policy address-group` and `policy address-pair-group` (augmented by firewall, refused on `invert yes`, prefix-only readers, VPP, and multi-table references). Ze creates the empty table-scoped kernel set, preserves externally populated elements in place across unrelated reloads and failed-apply rollbacks (refusing incompatible pre-existing kernel sets instead of wiping them), reports zero drift on live external elements, exposes live occupancy through `show firewall group` and `show firewall ruleset`, and enrols a behavioral `firewall-concat-interval` check in `ze doctor`.

Commit verification also enforces Linux `nft_socket_validate` hook rules (`prerouting`, `input`, and `output` only, including regular chains reached via `jump`/`goto`) for `when { socket-transparent; }`.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
