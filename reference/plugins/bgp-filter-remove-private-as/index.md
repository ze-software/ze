# `bgp-filter-remove-private-as` plugin

Named AS-path action filter that removes RFC 6996 Private Use ASNs

## At a glance

| Field | Value |
|-------|-------|
| Registry area | BGP Filter |
| Kind | Runtime plugin |
| Source path | `internal/component/bgp/plugins/filter_remove_private_as` |
| YANG modules | 1 |

## Configuration

`policy/remove-private-as`

## Dependencies

- Required: [`policy`](../policy/index.md)
- Optional: None

## Used by

- Required dependency for: None
- Optional dependency for: None

## Startup ordering

Order only when both plugins are selected; never auto-loads a plugin.

- Start after: [`bgp`](../bgp/index.md)
- Starts before: None

## Repository artifacts

Package: `internal/component/bgp/plugins/filter_remove_private_as`

YANG files: `internal/component/bgp/plugins/filter_remove_private_as/yang/ze-filter-remove-private-as.yang`
Metadata source: `Registration`
