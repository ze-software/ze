# `bgp-filter-path-asn` plugin

Named reject-asn list: rejects a route whose AS_PATH carries a listed ASN at a listed position

## At a glance

| Field | Value |
|-------|-------|
| Registry area | BGP Filter |
| Kind | Runtime plugin |
| Source path | `internal/component/bgp/plugins/filter_path_asn` |
| YANG modules | 2 |

## Configuration

`policy/reject-asn`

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

Package: `internal/component/bgp/plugins/filter_path_asn`

YANG files: `internal/component/bgp/plugins/filter_path_asn/yang/ze-filter-path-asn-cmd.yang`, `internal/component/bgp/plugins/filter_path_asn/yang/ze-filter-path-asn.yang`
Metadata source: `Registration`
