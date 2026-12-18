# UEFI Specification: the boot manager variables (chapter 3)

## Meta

| Field | Value |
|-------|-------|
| Spec | UEFI Specification, chapter 3: the boot manager variables (`BootOrder`, `BootNext`, `Boot####`, `EFI_LOAD_OPTION`) |
| Title | Unified Extensible Firmware Interface (UEFI) Specification, release 2.10, chapter 3 (the page `03_Boot_Manager.html`; the chapter's own heading was not read) |
| Author | UEFI Forum |
| Status | Industry specification |
| Authoritative URL | https://uefi.org/specs/UEFI/2.10/03_Boot_Manager.html |
| Source revision | 2.10, the release the Facts rows of docs/architecture/appliance/onie-installer.md cite |
| Source capture | none: no copy of the text is held in this repository (see `Enrolment reason`) |
| Enrolment | source-restricted |
| Enrolment reason | The UEFI Forum publishes the specification at uefi.org under its own copyright. Its terms of use, where a licence to copy the text would be granted, were not read: uefi.org answered 403 to the automated fetches of 2026-11-28 and 2026-11-29. With no licence known that permits redistribution, and the owner holding the UEFI texts back, the text is not kept under standards/uefi/full/, so no row can be quoted against it. |
| Implementation | ze |
| Implementation reason | The ONIE installer's EFI boot entry library is to be Ze's own Go, encoding and decoding the boot variables it reads and writes through efivarfs; nothing in the tree does yet. |
| Support | - |
| Aggregate | drafts |
| Use cases | - |
| Optional use cases | - |

**Purpose:** the repository cites chapter 3 of the UEFI specification as the
definition of the firmware's boot variables: `BootOrder`, `BootNext`, each
`Boot####` and the `EFI_LOAD_OPTION` a `Boot####` holds. The ONIE installer
writes Ze's boot entry and hands the boot back to ONIE through them
(`plan/post-release/features/spec-onie-3-installer.md`). What the chapter
itself says was not read (see `Enrolment reason`).

**Scope:** how Linux presents a variable as a file is Linux's, in
`standards/linux/short/linux-efivarfs.md`. The device path a load option carries is cited
from chapter 10 of the specification, which this summary does not cover.

## No requirement rows

A row quotes the specification's own sentence, and `./le rfc check` refuses
a row whose source text is not under `standards/uefi/full/`. No copy of the text is <!-- doc-links: ignore (no copy of the text is held, so the directory does not exist) -->
held, so this summary declares no row and allocates no id. What the
installer's design takes from this chapter is recorded in the `## Facts`
section of `docs/architecture/appliance/onie-installer.md`, each row with its
source and whether it is verified; the row that cites this chapter is
unverified there.
