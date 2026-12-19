# Standards and External Contracts

Normative standards, external specifications, and non-normative operational references that Ze implements or consults.

## Primary Trees

| Directory | Summary |
|-----------|---------|
| [rfc/](./rfc/README.md) | IETF RFCs, Internet-Drafts, summaries, conformance profiles, and discrimination records |
| [reference/](reference/README.md) | Non-normative IETF BCP and Informational, MEF/Mplify, NCSC, and RIPE operational guidance |
| [iso/](iso/README.md) | Clean-room summaries of ISO/IEC standards such as ISO/IEC 10589 (IS-IS) |

## Publisher Contract Folders

External contracts Ze obeys outside the IETF live under one folder per publisher, with summaries in `<publisher>/short/` and captured source texts in `<publisher>/full/` when license terms permit.

| Publisher | Summaries |
|-----------|-----------|
| `debian/` | [debian/short/debian-policy.md](debian/short/debian-policy.md) — Debian Policy Manual |
| `fhs/` | [fhs/short/fhs-3.0.md](fhs/short/fhs-3.0.md) — Filesystem Hierarchy Standard 3.0 |
| `gnu/` | [gnu/short/gnu-program-argument-syntax.md](gnu/short/gnu-program-argument-syntax.md) — GNU program argument syntax conventions |
| `grub/` | [grub/short/grub-envblk.md](grub/short/grub-envblk.md) — GRUB environment block format |
| `linux/` | [linux/short/linux-efivarfs.md](linux/short/linux-efivarfs.md), [linux/short/linux-ext4-disk-layout.md](linux/short/linux-ext4-disk-layout.md), [linux/short/linux-serial-console.md](linux/short/linux-serial-console.md) — Linux kernel efivarfs, ext4 on-disk layout, and `console=` parameter |
| `onie/` | [onie/short/onie-nos-interface.md](onie/short/onie-nos-interface.md) — ONIE Network Operating System interface |
| `rir/` | [rir/short/rir-statistics-exchange-format.md](rir/short/rir-statistics-exchange-format.md) — RIR Statistics Exchange Format |
| `rpm/` | [rpm/short/rpm-file-format.md](rpm/short/rpm-file-format.md) — RPM file format and package specification |
| `uefi/` | [uefi/short/uefi-boot-variables.md](uefi/short/uefi-boot-variables.md), [uefi/short/uefi-gpt.md](uefi/short/uefi-gpt.md) — UEFI boot manager variables and GPT disk layout |
