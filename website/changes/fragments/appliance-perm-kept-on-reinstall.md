---
spec: appliance-perm-kept-on-reinstall
topic: Installer
feature: installation
pages: docs/guide/ze-install.md, docs/guide/appliance.md
compare: none: no page under website/compare/ or docs/comparison.md discusses appliance reinstall, reformat prompts, or ONIE partition preservation
---

## Before

Both the ISO and PXE appliance installers overwrote the entire target disk from byte 0 on every run, without asking, including a disk that held another operating system. Reinstalling over a working Ze appliance wiped its persistent partition (`/perm`) and configuration without telling the operator, a stopped or corrupt whole-image transfer could leave a complete superblock over a partial filesystem, and booting the ISO or PXE installer on a switch holding ONIE overwrote ONIE's partitions.

## After

Both installers judge the target disk before writing a single byte. On a finished Ze install whose persistent partition verifies cleanly (`metadata_csum` with a matching CRC32C checksum), they update only the boot partition, both root slots, and the re-targeted first 440 bytes of MBR boot code in place without mounting, growing, or modifying `/perm` (repairing a torn primary GPT header from its valid backup first when needed, and only when the repair loses no partition). When `/perm` cannot be used, they explain why and obey one option across every disk: `ze.reformat=accept|refuse|ask` (`ze appliance iso --reformat`, defaulting to `ask` with TTY-only `[y/N]` prompting and immediate non-interactive refusal; `service image-server reformat` and omitted kernel lines defaulting to `refuse`). The same option decides for a disk that holds anything other than a Ze install, such as another operating system, a filesystem or an LVM volume: the installer names what it found, says that everything on the disk is lost and prints how to accept. `ze-host install remote` takes the answer as `--reformat`. A blank disk is still installed without a question, and so is a disk that holds only the boot partition an uninstall left or a first install that did not finish, unless the disk also names another system or holds data at either end that a stopped install of Ze does not leave. A disk whose sectors are not 512 bytes is refused before any write, because the image's partition table cannot be read on it. Ze partitions that are not one whole install are refused under every answer while a usable `/perm` is among them. If another disk takes the name of the target after the image is written, the installer stops, leaves that disk alone and prints how to finish the install. Whole-image writes hold the persistent superblock sector behind an in-progress mark until EOF and SHA-256 verification, and whole-image actions refuse under every answer over `ONIE-BOOT`, `-DIAG`, unreadable non-ext MSDOS partitions, unreadable GPTs, and failed sector reads.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
