# An N100 unit's MMC devices and root file system, read on 2026-12-22

This record holds the output of two read-only commands Thomas ran on an N100
unit on 2026-12-22. They were asked for by choice 3 of
`plan/post-release/features/spec-onie-1-shipped-models.md`: whether the N100
model names the driver of the board's SD and eMMC host.

## What was read

Command: `ls -l /sys/bus/mmc/devices; findmnt /`

```
total 0
TARGET
  SOURCE         FSTYPE OPTIONS
/ /dev/nvme0n1p2 ext4   rw,relatime
```

The shell prompt is left out. The rest is the output as he returned it.

## What was not read

- Whether this is the unit read on 2026-11-29
  (`plan/records/captured-board-unit-read-2026-11-29.md`): the output holds
  nothing that identifies it.
- Whether a driver was bound to the SD and eMMC host at the time.
- Whether the board has a card slot, and whether one was empty.
