# `bgp-adj-rib-in` plugin

Adj-RIB-In storage (replay of received routes)

## At a glance

| Field | Value |
|-------|-------|
| Registry area | BGP |
| Kind | Runtime plugin |
| Source path | `internal/component/bgp/plugins/adj_rib_in` |
| YANG modules | 1 |

## Configuration

`bgp/pre-policy-rib`, `network/instance/*/bgp/pre-policy-rib`

## Dependencies

- Required: None
- Optional: None

## Used by

- Required dependency for: [`bgp-rpki`](../bgp-rpki/index.md), [`bgp-rr`](../bgp-rr/index.md)
- Optional dependency for: [`bgp-rs`](../bgp-rs/index.md), [`network-instance`](../network-instance/index.md)

## Startup ordering

Order only when both plugins are selected; never auto-loads a plugin.

- Start after: None
- Starts before: [`bgp-gr`](../bgp-gr/index.md)

## Repository artifacts

Package: `internal/component/bgp/plugins/adj_rib_in`

YANG files: `internal/component/bgp/plugins/adj_rib_in/yang/ze-bgp-adj-rib-in-conf.yang`
Metadata source: `Registration`
