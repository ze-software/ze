# `bgp-filter-family` plugin

Named address-family policy filter: remove a family's NLRI or tear down the session

## At a glance

| Field | Value |
|-------|-------|
| Registry area | BGP Filter |
| Kind | Runtime plugin |
| Source path | `internal/component/bgp/plugins/filter_family` |
| YANG modules | 1 |

## Configuration

`policy/family-filter`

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

Package: `internal/component/bgp/plugins/filter_family`

YANG files: `internal/component/bgp/plugins/filter_family/yang/ze-filter-family.yang`
Metadata source: `Registration`
