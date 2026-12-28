---
spec: interface-monitor-container-names-no-behavior
topic: Interfaces
feature: interfaces
pages: none: The interface and PPPoE guides do not describe the unused setting.
compare: none: The interface comparison makes no claim about this setting.
checked: docs/features/interfaces.md, docs/guide/pppoe.md, website/compare/nos/interfaces.md, website/use-cases/fttp-cpe/index.md, website/use-cases/site-to-site-vpn/index.md
found-by: review
---

## Before

Ze accepted `interface { monitor { loopback true; } }`, but changing the
value had no effect on which events Ze reported.

## After

Ze reports `monitor` as an unknown field under `interface`. Remove the
`monitor` block, even if it sets `loopback` to `false`. In a configuration
that uses `set`, remove the `set interface monitor loopback` line.

Keep any `interface loopback` units. The `monitor system netlink` command
still works as before.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
