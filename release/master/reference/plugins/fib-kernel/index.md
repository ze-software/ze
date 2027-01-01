# `fib-kernel` plugin

FIB kernel: programs OS routes from system RIB via netlink/route socket

## At a glance

| Field | Value |
|-------|-------|
| Registry area | FIB |
| Kind | Runtime plugin |
| Source path | `internal/plugins/fib/kernel` |
| YANG modules | 2 |

## Configuration

`fib/kernel`

## Dependencies

- Required: [`rib`](../rib/index.md), [`sysctl`](../sysctl/index.md)
- Optional: None

## Used by

- Required dependency for: None
- Optional dependency for: None

## Startup ordering

Order only when both plugins are selected; never auto-loads a plugin.

- Start after: [`bgp-rib`](../bgp-rib/index.md), [`network-instance`](../network-instance/index.md)
- Starts before: None

## Repository artifacts

Package: `internal/plugins/fib/kernel`

YANG files: `internal/plugins/fib/kernel/yang/ze-fib-conf.yang`, `internal/plugins/fib/kernel/yang/ze-fib-kernel-cmd.yang`
Metadata source: `Registration`
