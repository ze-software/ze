# `iface-dhcp` plugin

DHCP client: DHCPv4/DHCPv6 lease acquisition and renewal

## At a glance

| Field | Value |
|-------|-------|
| Registry area | Interface |
| Kind | Runtime plugin |
| Source path | `internal/plugins/iface/dhcp` |
| YANG modules | 0 |

## Configuration

None

## Dependencies

- Required: [`interface`](../interface/index.md)
- Optional: None

## Used by

- Required dependency for: None
- Optional dependency for: None

## Startup ordering

Order only when both plugins are selected; never auto-loads a plugin.

- Start after: None
- Starts before: [`ntp`](../ntp/index.md)

## Repository artifacts

Package: `internal/plugins/iface/dhcp`

YANG files: None
Metadata source: `Registration`
