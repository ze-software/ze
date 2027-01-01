# `fib-vpp` plugin

FIB VPP: programs VPP FIB entries from system RIB via GoVPP binary API

## At a glance

| Field | Value |
|-------|-------|
| Registry area | FIB |
| Kind | Runtime plugin |
| Source path | `internal/plugins/fib/vpp` |
| YANG modules | 2 |

## Configuration

`fib/vpp`

## Dependencies

- Required: [`rib`](../rib/index.md), [`vpp`](../vpp/index.md)
- Optional: None

## Used by

- Required dependency for: None
- Optional dependency for: None

## Startup ordering

Order only when both plugins are selected; never auto-loads a plugin.

- Start after: [`bgp-rib`](../bgp-rib/index.md), [`network-instance`](../network-instance/index.md)
- Starts before: None

## Repository artifacts

Package: `internal/plugins/fib/vpp`

YANG files: `internal/plugins/fib/vpp/yang/ze-fib-vpp-cmd.yang`, `internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang`
Metadata source: `Registration`
