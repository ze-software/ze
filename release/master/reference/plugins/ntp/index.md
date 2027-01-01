# `ntp` plugin

NTP client: system clock synchronization

## At a glance

| Field | Value |
|-------|-------|
| Registry area | Environment |
| Kind | Runtime plugin |
| Source path | `internal/plugins/ntp` |
| YANG modules | 2 |

## Configuration

`environment/ntp`

## Dependencies

- Required: None
- Optional: None

## Used by

- Required dependency for: None
- Optional dependency for: None

## Startup ordering

Order only when both plugins are selected; never auto-loads a plugin.

- Start after: [`iface-dhcp`](../iface-dhcp/index.md)
- Starts before: None

## Repository artifacts

Package: `internal/plugins/ntp`

YANG files: `internal/plugins/ntp/yang/ze-ntp-cmd.yang`, `internal/plugins/ntp/yang/ze-ntp-conf.yang`
Metadata source: `Registration`
