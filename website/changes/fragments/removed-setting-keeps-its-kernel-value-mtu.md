---
journal: removed-setting-keeps-its-kernel-value 2026-12-22
topic: Interfaces
found-by: upstream
---

## Before

Deleting `mtu` from an interface changed nothing on the device. It and its VLANs
kept the deleted value until the next reboot.

## After

Deleting `mtu`, or disabling or deleting the interface entry, puts back the MTU
the device had before Ze first changed it. For example, `eth0` starts at 1500 and
you set `mtu 9000`. When you delete the line, `eth0` and its VLANs return to 1500.

A VLAN that existed before Ze changed it gets its own MTU back. A VLAN Ze created
gets the MTU of its parent. A bond member gets its MTU back when it leaves the
bond. This also works when `mtu` was deleted while Ze was stopped, as long as the
machine has not rebooted since.

An MTU that Ze changed before this version was not saved, so that device still
needs a reboot after you delete `mtu`.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
