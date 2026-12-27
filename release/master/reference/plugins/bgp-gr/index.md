# `bgp-gr` plugin

Graceful Restart capability and mechanism plugin

## At a glance

| Field | Value |
|-------|-------|
| Registry area | BGP |
| Kind | Runtime plugin |
| Source path | `internal/component/bgp/plugins/gr` |
| YANG modules | 1 |

## Configuration

`bgp`, `network/instance/*/bgp`

## Dependencies

- Required: [`bgp`](../bgp/index.md), [`bgp-rib`](../bgp-rib/index.md), [`policy`](../policy/index.md)
- Optional: [`bgp-rs`](../bgp-rs/index.md)

## Used by

- Required dependency for: None
- Optional dependency for: [`network-instance`](../network-instance/index.md)

## Startup ordering

Order only when both plugins are selected; never auto-loads a plugin.

- Start after: [`bgp-rr`](../bgp-rr/index.md), [`bgp-adj-rib-in`](../bgp-adj-rib-in/index.md), [`bgp-rpki`](../bgp-rpki/index.md)
- Starts before: None

## Repository artifacts

Package: `internal/component/bgp/plugins/gr`

YANG files: `internal/component/bgp/plugins/gr/yang/ze-graceful-restart.yang`
Metadata source: `Registration`
