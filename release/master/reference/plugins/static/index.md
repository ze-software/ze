# `static` plugin

Static routes: config-driven kernel/VPP route programming with ECMP

## At a glance

| Field | Value |
|-------|-------|
| Registry area | Static |
| Kind | Runtime plugin |
| Source path | `internal/plugins/static` |
| YANG modules | 2 |

## Configuration

`static`, `network/instance/*/static`

## Dependencies

- Required: [`rib`](../rib/index.md), [`policy`](../policy/index.md)
- Optional: [`interface`](../interface/index.md)

## Used by

- Required dependency for: None
- Optional dependency for: [`network-instance`](../network-instance/index.md), [`routing-table`](../routing-table/index.md)

## Startup ordering

Order only when both plugins are selected; never auto-loads a plugin.

- Start after: [`bfd`](../bfd/index.md), [`redistribute-orchestrator`](../redistribute-orchestrator/index.md)
- Starts before: None

## Repository artifacts

Package: `internal/plugins/static`

YANG files: `internal/plugins/static/yang/ze-static-cmd.yang`, `internal/plugins/static/yang/ze-static-conf.yang`
Metadata source: `Registration`
