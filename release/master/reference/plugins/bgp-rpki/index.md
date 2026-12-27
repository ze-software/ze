# `bgp-rpki` plugin

RPKI origin validation via RTR protocol

## At a glance

| Field | Value |
|-------|-------|
| Registry area | BGP |
| Kind | Runtime plugin |
| Source path | `internal/component/bgp/plugins/rpki` |
| YANG modules | 2 |

## Configuration

`bgp`, `network/instance/*/bgp`

## Dependencies

- Required: [`bgp`](../bgp/index.md), [`bgp-adj-rib-in`](../bgp-adj-rib-in/index.md)
- Optional: None

## Used by

- Required dependency for: [`bgp-rpki-decorator`](../bgp-rpki-decorator/index.md)
- Optional dependency for: [`network-instance`](../network-instance/index.md)

## Startup ordering

Order only when both plugins are selected; never auto-loads a plugin.

- Start after: None
- Starts before: [`bgp-gr`](../bgp-gr/index.md)

## Repository artifacts

Package: `internal/component/bgp/plugins/rpki`

YANG files: `internal/component/bgp/plugins/rpki/yang/ze-rpki-cmd.yang`, `internal/component/bgp/plugins/rpki/yang/ze-rpki.yang`
Metadata source: `Registration`
