---
spec: ipsec-show-engine-down-reads-as-empty
topic: IPsec
feature: ipsec-cli-and-diagnostics
pages: docs/guide/ipsec.md, docs/guide/command-reference.md
compare: none: no comparison table describes engine-down IPsec CLI behavior
---

## Before

When no IKEv2 engine was running (before `vpn ipsec` was configured, after a
live commit removed `vpn`, or when `vpn` was left off at boot), `show vpn ipsec`
succeeded with an empty list of security associations, `clear vpn ipsec sa all`
succeeded with `terminated: 0`, and `clear vpn ipsec sa peer <name>` returned
`peer not found`. Operators and automation scripts saw the same output for a
stopped engine and a running engine with no security associations. After a live
commit removed `vpn`, the stopped engine's active peer map also stayed in
memory.

## After

`show vpn ipsec`, `show vpn ipsec | limit peer <name>`, `clear vpn ipsec sa all`,
and `clear vpn ipsec sa peer <name>` now share one operator error whenever no
IKEv2 engine is running:

```text
ipsec engine not running
the IKEv2 engine is not running, so IPsec security associations cannot be read or cleared; this is not an empty SA table. Configure vpn ipsec and commit to start it, or run show doctor if vpn ipsec is already configured
fix: show vpn ipsec | status
```

`show vpn ipsec | status` and `show vpn ipsec | summary` continue to succeed
with `"engine-running": false` and zero peer and SA counts. `monitor vpn ipsec`
stays attachable before `vpn ipsec` starts. Removing `vpn` in a live commit now
clears the active peer map alongside the SA table. Every show, clear, and
status command reflects the stopped engine immediately.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
