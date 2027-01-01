# `vrrp` plugin

Virtual Router Redundancy Protocol (RFC 9568 / RFC 3768): first-hop gateway redundancy

## At a glance

| Field | Value |
|-------|-------|
| Registry area | Interface |
| Kind | Runtime plugin |
| Source path | `internal/plugins/vrrp` |
| YANG modules | 2 |

## Configuration

`interface`

## Dependencies

- Required: [`interface`](../interface/index.md)
- Optional: None

## Used by

- Required dependency for: None
- Optional dependency for: None

## Startup ordering

Order only when both plugins are selected; never auto-loads a plugin.

- Start after: [`firewall`](../firewall/index.md), [`vpp`](../vpp/index.md)
- Starts before: None

## Repository artifacts

Package: `internal/plugins/vrrp`

YANG files: `internal/plugins/vrrp/yang/ze-vrrp-cmd.yang`, `internal/plugins/vrrp/yang/ze-vrrp-conf.yang`
Metadata source: `Registration`
