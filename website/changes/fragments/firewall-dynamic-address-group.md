---
spec: firewall-dynamic-address-group
topic: Firewall
feature: policy-address-group
---

## Before

Firewall terms matched only static `cidr` policy address groups or stored
`url`, `dns`, and `country` feeds. Operators had no way to populate a bounded,
timed kernel address set directly from matching packets. Every firewall reload
also deleted and recreated whole nftables tables.

## After

`policy address-group` now supports a packet-learned `dynamic` source for
firewall filter terms on the Linux `kernel` backend:

- **Packet-learned dynamic groups (`dynamic` and `add-to-group`):** Define
  `policy { address-group recent { dynamic { family ipv4; timeout 60; size 4096; } } }`
  with mandatory `family` (`ipv4` or `ipv6`), `timeout` (`1..86400` seconds),
  and `size` (`1..65536` entries). Filter terms insert the packet's source or
  destination address with `then { add-to-group { group @recent; field source; } }`.
  Other terms and chains in the same firewall table then match `@recent`
  immediately.
- **Sliding expiry, saturation safety, and single counting:** `add-to-group`
  lowers to `expr.Dynset` with `NFT_DYNSET_OP_UPDATE` in a dedicated `_ze_dyn_`
  helper rule ahead of the term's verdict rule. Each successful insertion
  resets the address's deadline even when the set is full, while read-only
  lookups leave the deadline unchanged. Full-set saturation never skips
  `accept`, `drop`, or `reject` and never removes existing entries. Synthetic
  helper rules suppress automatic counters so each matched packet increments
  the operator term's counter once.
- **Strict validation and single-table sharing:** Each `dynamic` group belongs
  to at most one firewall table with at least one writer term, and every chain
  in that table shares one kernel set. Validation, commit, reload, and startup
  refuse two-table references and `invert yes` on `dynamic` groups. They also
  refuse non-filter or incompatible companion actions (`limit-rate`, `return`,
  `jump`, `goto`, and NAT actions), chain nesting deeper than 16 frames
  (`NFT_JUMP_STACK_SIZE`), and VPP backend usage before any kernel batch runs.
- **In-place atomic reload and live kernel inspection:** Unrelated firewall
  reloads, stored-feed refreshes, and filter-input restores update tables
  holding surviving `dynamic` sets in place inside one atomic netlink batch.
  Learned entries keep their remaining deadlines. A `timeout` edit keeps live
  deadlines and applies the new timeout to later insertions and refreshes. A
  `size` or `family` edit recreates and flushes the set cleanly.
  `show firewall group` and `show firewall ruleset` query live kernel elements
  and display `dynamic`, `size`, `timeout`, occupancy `count`, and remaining
  `expires`. Synthetic `_ze_dyn_` helper chains stay hidden from readback and
  drift audits.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
