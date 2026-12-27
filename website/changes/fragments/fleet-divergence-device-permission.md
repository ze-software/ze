---
change: fleet-divergence-device-permission
topic: Fleet
found-by: review
---

## Before

On a hub, an account limited to some devices could see and resolve the held configuration of every device. `show fleet divergence` listed them all, and an account allowed to run adopt or revert could use them on a device it may not read.

## After

`show fleet divergence list`, `show fleet divergence | limit name <device>`, adopt and revert act only on the devices for which the account's profile allows `show fleet device | limit name <device>`. Any other device is left out of the list, and refused as if it did not exist. An account that may read every device sees no change. `ze show` that reads the store itself on the hub's host is still decided by the permissions of the store's files.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
