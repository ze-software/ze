---
spec: iface-bond-lacp
topic: Interfaces
feature: interfaces
pages: docs/features/interfaces.md, docs/guide/configuration.md, docs/guide/migrating-from-vyos.md, docs/guide/vpp.md, docs/architecture/api/commands.md, docs/plugin-development/metrics.md
compare: website/compare/nos.md
---

## Before

Ze had no link aggregation support. Operators could not configure IEEE 802.3ad
LACP or static bond interfaces under `interface`, had to manage bonding outside
Ze, and could not inspect member LACP state in `show interface` or alert on
degraded bonds through `ze doctor` or Prometheus metrics. Removing a member
port from a bridge also left it enslaved unless rolled back.

## After

Operators can configure `interface bond <name>` with IEEE 802.3ad LACP (active
or passive, fast or slow rate, configurable system priority and selection policy)
or static modes (`active-backup` with `primary` and `primary-reselect`,
`balance-xor`, `broadcast`, `balance-rr`), transmit hash policies, `min-links`,
and MII monitoring timers. VLAN units, IPv4/IPv6 addresses, QoS maps, CoS
profiles, VRRP groups, and DHCP clients attach to the bond while conflicting
options on enslaved members are refused using CLI spelling. Members stay
admin-down without active IPv6 link-local addresses while enslaved, single-commit
moves across bonds and bridges succeed without `EBUSY`, and parameter edits
apply via live update, controlled bounce, or journaled member release instead of
silently doing nothing.

`show interface <bond>` reports bond parameters and per-member LACP state over
raw rtnetlink (omitting optional LACPDU counters where the kernel exposes none),
`ze doctor` checks kernel bonding support (`CONFIG_BONDING=y` is enabled in the
runtime kernel) and flags degraded bonds, and Prometheus exports
the state of each bond with its configured and its active members
(`ze_interface_state` and `ze_interface_members`, with `about="bond"`).
On `backend vpp` (post-release), `vpp { plugins { lacp true; } }` enables
native VPP `BondEthernet` and `lacp_plugin.so` support with exact-or-reject
validation for kernel-only leaves, LCP mirroring on bonds (refused on enslaved
members), and graceful 802.3ad member withdrawal on clean managed VPP stops.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
