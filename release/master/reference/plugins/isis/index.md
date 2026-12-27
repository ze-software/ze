# `isis` plugin

Intermediate System to Intermediate System (ISO/IEC 10589, RFC 1195): native link-state IGP

## At a glance

| Field | Value |
|-------|-------|
| Registry area | IS-IS |
| Kind | Runtime plugin |
| Source path | `internal/plugins/isis` |
| YANG modules | 2 |

## Configuration

`isis`, `network/instance/*/isis`

## Dependencies

- Required: [`sysctl`](../sysctl/index.md), [`policy`](../policy/index.md)
- Optional: None

## Used by

- Required dependency for: None
- Optional dependency for: [`bgp-ls-export`](../bgp-ls-export/index.md), [`network-instance`](../network-instance/index.md)

## Startup ordering

Order only when both plugins are selected; never auto-loads a plugin.

- Start after: [`interface`](../interface/index.md)
- Starts before: None

## Repository artifacts

Package: `internal/plugins/isis`

YANG files: `internal/plugins/isis/yang/ze-isis-cmd.yang`, `internal/plugins/isis/yang/ze-isis-conf.yang`
Metadata source: `Registration`
