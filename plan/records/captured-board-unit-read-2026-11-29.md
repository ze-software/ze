# The captured board's unit, read on 2026-11-29

This record holds what was read on 2026-11-29 on Thomas's unit of the one N100
board he uses: the board captured in the fixture
`internal/component/host/testdata/n100-4x-igc`. The read was read-only and was
made at Thomas's order. The rows of `docs/architecture/appliance/hardware-models.md`,
"Facts", that name the captured board's unit cite this record as their Source.

## Provenance

The values below were transcribed by the session that ran the read, into its
own session notes, and are copied here from those notes. The raw output of the
read was not kept, and the notes do not name the commands that were run, so
this record names none. A value here is as good as that transcription. Whoever
reads the unit again replaces this record's values with the output of that
read.

## What was read

| Item | Value |
|------|-------|
| BIOS version | `BKHD1264NP4LV11R007A`, the fixture's |
| Firmware | `/sys/firmware/efi` is present: the unit booted through a UEFI loader |
| Kernel command line | holds no `console=` argument |
| Active console | `tty0` |
| SATA controller | PCI ID `8086:54d3`, class `0x010601`, bound to the `ahci` driver |
| Network ports | four, PCI ID `8086:125c`, on the `igc` driver |
| NVMe controller | PCI ID `126f:2263` |
| SD and eMMC host controller | PCI ID `8086:54c4`, on the `sdhci-pci` driver |

## Thomas's statement

On 2026-11-29 Thomas stated that the SATA disk on that unit is an extra drive
fitted to that one unit and is not part of the board. His words were not kept
verbatim: this is the session's record of what he said. D-14 of
`plan/post-release/features/spec-onie-0-umbrella.md` put the question to him on
that premise, and he answered "a".

## What was not read

- Whether the board has a serial port.
- Whether the unit's firmware also offers a legacy BIOS boot.
- Whether the fixture `n100-4x-igc` was captured on this unit.
- Which card or eMMC device, if any, the SD and eMMC host controller found
  (`/sys/bus/mmc/devices`).
