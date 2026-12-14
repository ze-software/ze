---
spec: address-group-consumers-1-forwarding
topic: Firewall
feature: policy-address-group
---

## Before

Named address, port, and interface sets lived inside individual `firewall table <t> set <name>` blocks, so a list could not be shared across tables or consumers, could not sit beside literal prefixes in a firewall term, and required operators to pick nftables set flags (`flags-interval`, `flags-timeout`, `flags-constant`, `flags-dynamic`) by hand. Policy-based routing copied sets from a single firewall table and refused names defined in two tables, the container `port-blocked` doctor check skipped `@` destination references, and WireGuard peer `allowed-ips` stored raw strings without resolving groups, rejecting host bits, or catching duplicate prefixes across peers of the same interface.

## After

Operators now define reusable lists once under `policy` as typed groups (`policy address-group`, `policy port-group`, `policy interface-group`, `policy mark-group`, and `policy mac-group`) and reference them by `@<name>` across forwarding consumers, with tab completion scoped to each leaf's group kind:

- **Firewall terms:** `source-address`, `destination-address`, `source-port`, `destination-port`, `input-interface`, and `output-interface` reference typed policy groups directly (`@<name>`) and allow address groups beside literal prefixes and empty standby placeholder groups. The firewall builds table-local kernel sets automatically (choosing `flags interval` where prefixes or port ranges require it), synthesizes an adjacent `<term>_v6` twin in `inet` tables when a group carries both families, and lowers explicit `none` (or an inverted full-range empty complement) to an empty interval set so blocking rules keep their order and counters while matching nobody. Table-local `firewall table <t> set <name>` definitions are removed; `ze doctor`'s `firewall-set-overlap` check now diagnoses overlapping group members once per group with the exact `delete policy address-group` fix.
- **Policy-based routing:** `policy route` rules read `policy` definitions directly (dropping their `firewall` dependency), accept ordered source and destination address leaf-lists with groups beside literals, and resolve `@port-group` references on source and destination ports into `ze_pr` with dual-family IPv4 and IPv6 `ip rule` installation.
- **Container forwarding check:** The `container-port-blocked` doctor check resolves destination address groups and output interface groups on forward accept terms, and excludes terms whose `destination-address` resolves to `none` or an empty complement even beside a matching bridge interface.
- **WireGuard `allowed-ips`:** Peer `allowed-ips` accepts `@<address-group>` references, bare hosts, and `none` (clearing a peer's allowed addresses on reload when replaced by `none` or an empty complement), rejects prefixes with host bits set, refuses duplicate prefixes across peers of the same interface, and protects `interface/wireguard` at startup with a narrow boot-hold that halts boot on an invalid WireGuard group reference without blocking VPP startup pruning of kernel-only interface options.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
