# `bgp-rib` plugin

Route Information Base storage

## At a glance

| Field | Value |
|-------|-------|
| Registry area | BGP |
| Kind | Runtime plugin |
| Source path | `internal/component/bgp/plugins/rib` |
| YANG modules | 2 |

## Configuration

`bgp`, `network/instance/*/bgp`

## Dependencies

- Required: [`policy`](../policy/index.md)
- Optional: [`connected`](../connected/index.md)

## Used by

- Required dependency for: [`bgp-gr`](../bgp-gr/index.md), [`bgp-rr`](../bgp-rr/index.md), [`bgp-rs`](../bgp-rs/index.md), [`flowspec-firewall`](../flowspec-firewall/index.md)
- Optional dependency for: [`flow-export`](../flow-export/index.md), [`network-instance`](../network-instance/index.md)

## Startup ordering

Order only when both plugins are selected; never auto-loads a plugin.

- Start after: None
- Starts before: [`fib-kernel`](../fib-kernel/index.md), [`fib-vpp`](../fib-vpp/index.md), [`rib`](../rib/index.md)

## Repository artifacts

Package: `internal/component/bgp/plugins/rib`

YANG files: `internal/component/bgp/plugins/rib/yang/ze-rib-api.yang`, `internal/component/bgp/plugins/rib/yang/ze-rib.yang`
Metadata source: `Registration`
