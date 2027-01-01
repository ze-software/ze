# `traffic` plugin

Traffic control qdisc, class, and filter management

## At a glance

| Field | Value |
|-------|-------|
| Registry area | Traffic |
| Kind | Runtime plugin |
| Source path | `internal/component/traffic` |
| YANG modules | 1 |

## Configuration

`traffic/control`

## Dependencies

- Required: None
- Optional: [`vpp`](../vpp/index.md)

## Used by

- Required dependency for: None
- Optional dependency for: None

## Startup ordering

Order only when both plugins are selected; never auto-loads a plugin.

- Start after: None
- Starts before: [`l2tp-shaper`](../l2tp-shaper/index.md)

## Repository artifacts

Package: `internal/component/traffic`

YANG files: `internal/component/traffic/yang/ze-traffic-control-conf.yang`
Metadata source: `Registration`
