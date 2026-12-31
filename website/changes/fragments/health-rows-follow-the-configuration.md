---
change: health-rows-follow-the-configuration
topic: Diagnostics
found-by: review
---

## Before

`show health` always had an `ipsec` row and an `l2tp` row. On a router that configures neither, the `ipsec` row said that the IKE engine was down, and `/health` answered 503.

When a newer Ze release had written the configuration, an older release started from a saved one and only wrote a log line. `ze doctor` and `show health` said nothing about it.

After a start that refused the saved configuration, a restore that carried filter data did not end that state. Ze kept refusing ordinary changes.

## After

The `ipsec` row exists while the configuration holds a `vpn` block, and the `l2tp` row while L2TP is configured or still runs. A service that is configured and does not run keeps its row, also when Ze left it out at start.

`show health` has a `configuration` row, degraded, while Ze runs an earlier configuration. `ze show doctor` gives the reason and the fix, with the new code `doctor-config-downgraded` when a newer release wrote the replaced text.

An accepted restore ends the state, as an accepted reload does.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
