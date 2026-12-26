---
spec: fib-vpp-enabled-and-batching-leaves
topic: VPP
feature: route-installation
pages: docs/guide/vpp.md
compare: none: docs/comparison.md and website/compare/ do not make claims about fib vpp batch-size, batch-interval-ms, or VPP MPLS path-MTU warnings
checked: docs/guide/configuration.md
---

## Before

Configuring `fib { vpp { batch-size ...; } }` or `fib { vpp { batch-interval-ms ...; } }` failed `ze config validate`, commit, and daemon start with `fib vpp <leaf> is not implemented`. During large route bursts or replays on VPP, `fib-vpp` held its writer lock across the entire incoming batch and programmed consecutive updates for the same prefix separately. When an RSVP-TE ingress LSP arrived on `interface { backend vpp; }` carrying a path MTU, `fib-vpp` installed the labeled route without logging or reporting `doctor-fib-vpp-mpls-path-mtu`.

## After

`fib { vpp { batch-size <1..65535>; batch-interval-ms <1..60000>; } }` (defaults `256` and `10` ms) is accepted by `ze config validate`, commit, reload, and start, while out-of-range values are refused with the allowed range and exact `set fib vpp ...` fix. Changes apply live on commit and rollback without restarting VPP, and removing the `fib { vpp }` block restores the defaults. `fib-vpp` coalesces repeated `(table, prefix)` updates in first-seen order within `batch-interval-ms` and dispatches chunks of at most `batch-size` entries per writer lock hold (`batch-size 1` dispatches immediately), draining queued entries before the stale-route sweep.

When an RSVP-TE ingress route on VPP carries a path MTU, `fib-vpp` shares the once-per-writer warning and `doctor-fib-vpp-mpls-path-mtu` finding with transit label entries (telling operators to bound the outgoing interface MTU) while clearing path MTU on discard routes.

VPP remains post-release and is not supported in the first release.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
