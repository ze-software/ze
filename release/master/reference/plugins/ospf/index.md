# `ospf` plugin

Open Shortest Path First v2 (RFC 2328): native link-state IPv4 IGP

## At a glance

| Field | Value |
|-------|-------|
| Registry area | OSPF |
| Kind | Runtime plugin |
| Source path | `internal/plugins/ospf` |
| YANG modules | 2 |

## Configuration

`ospf`, `network/instance/*/ospf`

## Dependencies

- Required: [`interface`](../interface/index.md), [`sysctl`](../sysctl/index.md), [`policy`](../policy/index.md)
- Optional: None

## Used by

- Required dependency for: None
- Optional dependency for: [`bgp-ls-export`](../bgp-ls-export/index.md), [`network-instance`](../network-instance/index.md)

## Repository artifacts

Package: `internal/plugins/ospf`

YANG files: `internal/plugins/ospf/yang/ze-ospf-cmd.yang`, `internal/plugins/ospf/yang/ze-ospf-conf.yang`
Metadata source: `Registration`
