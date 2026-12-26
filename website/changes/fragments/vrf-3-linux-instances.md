---
spec: vrf-3-linux-instances
topic: Interfaces
feature: network-instance
pages: docs/guide/network-instances.md, docs/guide/policy-routing.md, docs/guide/command-reference.md, docs/guide/configuration.md, docs/guide/firewall.md, docs/guide/bfd.md, docs/guide/ipsec.md, docs/guide/operations.md, docs/features/interfaces.md, website/guides/index.md
compare: none: website/compare/nos.md was updated by later network-instance commits on main (698ed2bd7c, e494c93d32), and website/compare/bgp.md covers BGP only
checked: website/faq/faq.md, website/labs/appliance-install/index.html, website/labs/index.html, website/labs/netlab/index.html, website/labs/pppoe-interop/index.html, website/labs/vlan-qos/index.html, website/labs/vpp-dataplane/index.html, website/project/index.md, website/quality/qemu-interop-release.md, website/quality/quality.md, website/use-cases/appliance-lifecycle/index.md, website/use-cases/fttp-cpe/index.md, website/use-cases/igp-edge/index.md, website/use-cases/site-to-site-vpn/index.md
---

## Before

Named network instances (`network { instance <name> { table <id>; interface [ ... ]; } }`) were refused at validation and startup on every router. Policy routing and MPLS bypass rules sat at priorities `100+` and `1`/`2` with no reserved separation, policy marks and auto-tables were renumbered from the start on every install, a policy next hop over a down or absent interface failed the commit or start, a crashed or stopped Ze left stale `ze_pr` rules behind when restarted without policies, `bfd { vrf ... }` accepted arbitrary hand-made VRF names, and the unused `interface ... unit ... vrf` leaf was rejected only by a stub validator.

## After

On Linux with the kernel data plane, Ze creates named network instances as Linux VRF devices with isolated routing tables (`1000..1999`), unreachable default routes, member enslavement (including owed members whose devices appear later), socket isolation (`tcp/udp/raw_l3mdev_accept=0`), `interface cross-connect` links between instances, per-instance learned IPv6 RA and PPPoE default routes, per-instance connected routes in `show rib connected`, live `interfaces` membership in `show network instance`, `type vrf` in `show interface`, commit-lockout checks when a session would move its own interface, and `vrfnet` socket binding. VPP and non-Linux hosts refuse named instances with a clear fix, and default-only features naming a member or its address are refused.

Every Linux router now uses one fixed routing-rule layout documented in the [policy routing guide](/guides/policy-routing/#routing-rule-priorities) (only the `local` rule moves between priority `0` and `1001` when named instances exist). Operators with existing `routing { rule ... }` entries at priority `1..1099` or `10000..19999` must move them to a free priority in `1100..9999` or `20000..32765` (excluding `30000`), preserving their relative order. Operators with kernel firewall `mark-set` actions or `routing rule` marks that overlap Ze's reserved ranges (`0x50000..0x5FFFF` or `0x5a000000..0x5a00ffff`) must choose a value outside both ranges or include a free bit in both value and mask (such as `0x20010/0x200ff`). Policy routing now keeps marks and next-hop tables stable across reloads (up to 500 distinct next hops and 10,000 default-instance destinations, or 900 rules for instance members with address-set guards), holds matching packets on an interface while it changes instance, repairs lost or owed next-hop routes automatically, clears stale `ze_pr` rules on start without policies, and queues rule teardown safely during filter restores. The stub `interface ... unit ... vrf` leaf is removed, and `bfd` `vrf` must name `default` or a configured network instance.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
