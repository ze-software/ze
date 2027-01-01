# `l2tp-shaper` plugin

Traffic shaping for L2TP subscriber sessions

## At a glance

| Field | Value |
|-------|-------|
| Registry area | Policy |
| Kind | Runtime plugin |
| Source path | `internal/component/l2tp/plugins/shaper` |
| YANG modules | 2 |

## Configuration

`policy/shaper`, `l2tp`, `pppoe`

## Dependencies

- Required: None
- Optional: None

## Used by

- Required dependency for: None
- Optional dependency for: None

## Startup ordering

Order only when both plugins are selected; never auto-loads a plugin.

- Start after: [`l2tp-auth-radius`](../l2tp-auth-radius/index.md), [`traffic`](../traffic/index.md)
- Starts before: None

## Repository artifacts

Package: `internal/component/l2tp/plugins/shaper`

YANG files: `internal/component/l2tp/plugins/shaper/yang/ze-l2tp-shaper-cmd.yang`, `internal/component/l2tp/plugins/shaper/yang/ze-l2tp-shaper-conf.yang`
Metadata source: `Registration`
