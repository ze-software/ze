# `network-instance` plugin

Network instance names, kernel tables and interfaces

## At a glance

| Field | Value |
|-------|-------|
| Registry area | Network |
| Kind | Runtime plugin |
| Source path | `internal/plugins/networkinstance` |
| YANG modules | 2 |

## Configuration

`network`

## Dependencies

- Required: [`interface`](../interface/index.md)
- Optional: [`firewall`](../firewall/index.md), [`bgp`](../bgp/index.md), [`bgp-adj-rib-in`](../bgp-adj-rib-in/index.md), [`bgp-filter-community`](../bgp-filter-community/index.md), [`bgp-filter-irr`](../bgp-filter-irr/index.md), [`bgp-gr`](../bgp-gr/index.md), [`bgp-hostname`](../bgp-hostname/index.md), [`bgp-llnh`](../bgp-llnh/index.md), [`bgp-rib`](../bgp-rib/index.md), [`bgp-role`](../bgp-role/index.md), [`bgp-route-refresh`](../bgp-route-refresh/index.md), [`bgp-rpki`](../bgp-rpki/index.md), [`bgp-rs`](../bgp-rs/index.md), [`bgp-softver`](../bgp-softver/index.md), [`isis`](../isis/index.md), [`ospf`](../ospf/index.md), [`redistribute-orchestrator`](../redistribute-orchestrator/index.md), [`static`](../static/index.md)

## Used by

- Required dependency for: None
- Optional dependency for: None

## Startup ordering

Order only when both plugins are selected; never auto-loads a plugin.

- Start after: None
- Starts before: [`fib-kernel`](../fib-kernel/index.md), [`fib-vpp`](../fib-vpp/index.md)

## Repository artifacts

Package: `internal/plugins/networkinstance`

YANG files: `internal/plugins/networkinstance/yang/ze-network-instance-cmd.yang`, `internal/plugins/networkinstance/yang/ze-network-instance-conf.yang`
Metadata source: `Registration`
