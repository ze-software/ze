# `vpp` plugin

VPP data plane lifecycle management

## At a glance

| Field | Value |
|-------|-------|
| Registry area | VPP |
| Kind | Runtime plugin |
| Source path | `internal/component/vpp` |
| YANG modules | 2 |

## Configuration

`vpp`

## Dependencies

- Required: [`sysctl`](../sysctl/index.md)
- Optional: None

## Used by

- Required dependency for: [`fib-vpp`](../fib-vpp/index.md)
- Optional dependency for: [`firewall`](../firewall/index.md), [`ike`](../ike/index.md), [`interface`](../interface/index.md), [`traffic`](../traffic/index.md)

## Startup ordering

Order only when both plugins are selected; never auto-loads a plugin.

- Start after: None
- Starts before: [`vrrp`](../vrrp/index.md)

## Repository artifacts

Package: `internal/component/vpp`

YANG files: `internal/component/vpp/yang/ze-vpp-conf.yang`, `internal/component/vpp/yang/ze-vpp-status-cmd.yang`
Metadata source: `Registration`
