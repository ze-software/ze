---
spec: iface-restore-permanent-mac
topic: Interfaces
feature: interfaces
pages: docs/guide/configuration.md, docs/features/interfaces.md
compare: none: website/compare/ makes no claim about MAC address restoration on removal
found-by: upstream
---

## Before

Deleting `mac address` from an Ethernet interface, removing the Ethernet entry,
or releasing a member port from a bond left the overridden MAC address on the
interface until the host rebooted.

## After

Deleting `mac address`, removing the Ethernet entry, or releasing a bond member
now restores the device's permanent hardware address (`IFLA_PERM_ADDRESS`) when
the kernel reports one. On virtual interfaces without a permanent address (such
as Linux veths), Ze records the address the interface held before the first
override or bond enslavement, scoped to the current kernel boot ID, and
restores that address when the override is removed, including across a daemon
restart within the same boot. Records from an earlier boot are discarded without
changing device addresses. Changing `mac address` directly from one address to
another writes the new address without flashing through the original one, and a
failed commit rolls back the restored address while keeping the saved original.

## Corrects

none

## Exposure

none

## Upstream

VyOS fixed the same class of defect in T3871 (commit `2b6a744cc` in `vyos-1x`).

## Asked by

none
