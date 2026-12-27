# `connected` plugin

Connected routes: redistribute directly connected interface prefixes

## At a glance

| Field | Value |
|-------|-------|
| Registry area | Connected |
| Kind | Runtime plugin |
| Source path | `internal/plugins/connected` |
| YANG modules | 2 |

## Configuration

`connected`

## Dependencies

- Required: [`policy`](../policy/index.md)
- Optional: [`interface`](../interface/index.md)

## Used by

- Required dependency for: None
- Optional dependency for: [`bgp-rib`](../bgp-rib/index.md), [`redistribute-orchestrator`](../redistribute-orchestrator/index.md)

## Repository artifacts

Package: `internal/plugins/connected`

YANG files: `internal/plugins/connected/yang/ze-connected-cmd.yang`, `internal/plugins/connected/yang/ze-connected-conf.yang`
Metadata source: `Registration`
