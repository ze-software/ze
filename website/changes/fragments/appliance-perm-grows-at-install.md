---
spec: appliance-perm-grows-at-install
topic: Storage
---

## Before

Appliance installs left `/perm` at the image size (about 944 MiB on the default
2 GiB image) regardless of the target disk size. Raw images written to larger
disks stayed at that size with no `ze doctor` finding and no command to expand
the partition or filesystem. `show host storage` listed whole block devices
only, without reporting persistent storage sizes, growth state, or project
quota enforcement.

## After

PXE and ISO installs that write a whole image now extend the GPT partition
table to the end of the disk and grow the mounted `/perm` ext4 filesystem
online using a crash-safe five-step GPT rewrite order that keeps a valid
primary table after every synced write without the `gpt` kernel boot option.
`show host storage` adds a `persistent` object reporting the device, disk,
partition, and filesystem sizes, growth state (`grown`, `not-grown`, or
`unknown`), and `project-quota` state (`enforced`, `not-enforced`,
`no-feature`, or `unknown`). `ze doctor` warns under
`doctor-storage-not-grown` when persistent storage is smaller than its disk or
cannot be read. Operators can grow an ungrown or mid-rewrite persistent
partition online without rebooting by running `request system storage grow`.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
