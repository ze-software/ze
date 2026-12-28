---
spec: vrf-7-firewall-and-conntrack
topic: Firewall
feature: firewall
pages: docs/guide/firewall.md, docs/guide/network-instances.md, docs/guide/vpp.md, docs/features/interfaces.md, docs/guide/dataplane-features.md
compare: website/compare/nos.md, website/compare/nos/routing.md, website/compare/nos/security.md
checked: website/use-cases/appliance-lifecycle/index.md, website/use-cases/fttp-cpe/index.md, website/labs/vpp-dataplane/index.html
---

## Before

A single top-level `firewall {}` block could not match a `network instance` in `when {}`, and commit validation refused firewall terms whose `input-interface` or `output-interface` named an interface enslaved to a named `network instance` (`exact`, wildcard, or `@interface-group`). On Linux, `vrf_l3_rcv` replaces `iifname` with the VRF master before `input` and `forward` hooks and moves the arriving member interface into `sdifname`, while two instances using overlapping RFC1918 addresses shared global connection tracking without per-instance conntrack zones or reply collision isolation. On VPP, filter ACLs bound uniformly across all VPP interfaces without per-instance filtering, while `system conntrack`, `ct zone`, and non-default NAT44-ED could pass or fail late instead of failing closed at verification.

## After

Top-level `firewall {}` terms now accept `when { input-network-instance <name>; output-network-instance <name>; }` (`default` or any configured `network instance`) alongside enslaved `input-interface` and `output-interface` names, wildcards, and `@interface-group` sets. On Linux `kernel`, `input-interface` lowers to `meta sdifname` (and positive-guard twin rules on mixed/wildcard chains without `iifkind != "vrf"`) across `input` and `forward` hooks, `output-network-instance` matches the VRF master and member interfaces, and configuring any named `network instance` automatically loads `firewall` and installs `table inet ze_vrf_conntrack` assigning each instance's `table` ID as `ct original zone` in `prerouting` and `output` raw `-300` while leaving reply tuples in zone `0` with an `inet postrouting` NAT chain so overlapping RFC1918 instances and cross-instance LNS `surfprotect` `next-table default` return paths preserve stateful/NAT replies. On `vpp`, instance-scoped filter chains expand into stateless per-instance ACLs bound solely to that instance's member interfaces, while `system conntrack`, `ct zone`, `connection-state`, wrong-direction hooks, and non-default `network-instance` NAT44-ED are refused cleanly at verify and startup.

## Corrects

Lifts the temporary refusal on firewall rules naming interfaces enslaved to a `network instance`, fixes Linux post-VRF-enslavement interface matching after `vrf_l3_rcv`, and resolves cross-VRF conntrack collisions and LNS return-path state drops across overlapping RFC1918 instances.

## Exposure

Firewall terms in `firewall table <name> chain <chain> term <term> when` add `input-network-instance` and `output-network-instance`. Existing `flowtable device`, `tproxy to-address`, and `firewall irr interface` enslaved-unit refusals, `default`-only VPP NAT44-ED, and stateless VPP ACL semantics remain unchanged; kernel `ze_vrf_conntrack` requires `CONFIG_NF_CONNTRACK_ZONES` (`show doctor`).

## Upstream

Patches `vendor/github.com/google/nftables/expr/ct.go` via `internal/le/vendorpatch/patches/google-nftables-ct-zone-direction.patch` (Apache-2.0) to marshal `NFTA_CT_DIRECTION` for `CtKeyZONE` and unmarshal `NFTA_CT_SREG`.

## Asked by

none
