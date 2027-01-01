# `sysctl` plugin

Kernel tunable management: three-layer precedence, restore on stop

## At a glance

| Field | Value |
|-------|-------|
| Registry area | Sysctl |
| Kind | Runtime plugin |
| Source path | `internal/component/sysctl` |
| YANG modules | 2 |

## Configuration

`sysctl`

## Dependencies

- Required: None
- Optional: None

## Used by

- Required dependency for: [`container`](../container/index.md), [`fib-kernel`](../fib-kernel/index.md), [`interface`](../interface/index.md), [`isis`](../isis/index.md), [`ldp`](../ldp/index.md), [`ospf`](../ospf/index.md), [`rsvp-te`](../rsvp-te/index.md), [`vpp`](../vpp/index.md)
- Optional dependency for: None

## Repository artifacts

Package: `internal/component/sysctl`

YANG files: `internal/component/sysctl/yang/ze-sysctl-cmd.yang`, `internal/component/sysctl/yang/ze-sysctl-conf.yang`
Metadata source: `Registration`
