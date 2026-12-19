# UEFI Specification: the GPT disk layout (chapter 5)

## Meta

| Field | Value |
|-------|-------|
| Spec | UEFI Specification, chapter 5: the GUID Partition Table (GPT) disk layout |
| Title | Unified Extensible Firmware Interface (UEFI) Specification, release 2.10, chapter 5 (the page `05_GUID_Partition_Table_Format.html`; the chapter's own heading was not read) |
| Author | UEFI Forum |
| Status | Industry specification |
| Authoritative URL | https://uefi.org/specs/UEFI/2.10/05_GUID_Partition_Table_Format.html |
| Source revision | 2.10 |
| Source capture | none: no copy of the text is held in this repository (see `Enrolment reason`) |
| Enrolment | source-restricted |
| Enrolment reason | The UEFI Forum publishes the specification at uefi.org under its own copyright. Its terms of use, where a licence to copy the text would be granted, were not read: uefi.org answered 403 to the automated fetches of 2026-11-28 and 2026-11-29. With no licence known that permits redistribution, and the owner holding the UEFI texts back, the text is not kept under standards/uefi/full/, so no row can be quoted against it. |
| Implementation | ze |
| Implementation reason | Ze's own Go reads, validates and extends the GPT of an appliance disk: internal/core/gptdisk/gptdisk.go Parse and internal/core/gptdisk/grow.go Grow. |
| Support | - |
| Aggregate | drafts |
| Use cases | - |
| Optional use cases | - |

**Purpose:** the repository cites chapter 5 of the UEFI specification as the
definition of the GUID Partition Table: the first sector's MBR, the GPT
header, its partition entry array and their backup copy. Every appliance disk
is written in that layout (the gokrazy packer's `writeGPT`),
`internal/core/gptdisk` reads and rewrites it when it grows the persistent
partition, and the ONIE installer appends Ze's partitions to it. What the
chapter itself says was not read (see `Enrolment reason`).

**Scope:** the GPT layout only. The UEFI boot manager (load options,
`Boot####` and `BootOrder`, removable media boot) and device paths are other
chapters of the specification and are not summarized here.

## Why this summary holds no requirement row

A requirement row is a verbatim span of `standards/uefi/full/<stem>.txt`, and
`./le rfc check` refuses every row whose quote is not in the section it cites
(`docs/contributing/rfc-conformance-gates.md`, "The row quote"). That text is
not in this repository, so no row can be written, and a row written from
recall would be an obligation nobody can check against the document
(`ai/rules/rfc-conformance.md`). No requirement id is allocated. Once the text
is held, the ids take the form `UEFI-GPT-<section>-<n>`, with the section the
specification itself numbers.

No layout table is given here either: the field offsets the repository holds
were read in the Linux kernel's `gpt_header` and `legacy_mbr` structures, not
in the specification, and they are declared once, in the Facts rows below.

## What Ze relies on

Each fact below is declared once, as a row of the `## Facts` section of the
design page named, with its source and status. This table says which part of
chapter 5 each one depends on, and what settles it against the specification.

| Fact (page, opening words) | Status today | What settles it against chapter 5 | Cited by |
|----------------------------|--------------|-----------------------------------|-------------|
| `docs/architecture/appliance/on-device-installer.md`: "A primary GPT header is the second sector of a disk and holds the signature `EFI PART` at byte 0 ..." | unverified for the specification; the offsets were read in Linux v7.3 `gpt_header` | a person reading the GPT header table of chapter 5 of UEFI 2.10 in a browser, and recording its section number | `internal/core/gptdisk/gptdisk.go` package comment, whose header table carries the same offsets |
| `docs/architecture/appliance/on-device-installer.md`: "UEFI firmware that finds a primary GPT whose header or entry array fails its checksum reads the backup table ..." | unverified: recalled, not read | for the specification, a person reading chapter 5's rules for validating a GPT header and entry array; for one firmware, a boot of QEMU's UEFI firmware from a disk whose primary table is torn | the comments of `Parse` and `parseAt` in `internal/core/gptdisk/gptdisk.go`, and `firmwareView` in `internal/core/gptdisk/gptdisk_test.go` |
| `docs/architecture/appliance/on-device-installer.md`: "The UEFI specification places the primary GPT's partition entry array after the primary header and before the first usable sector ..." | unverified: recalled, not read | a person reading chapter 5's rules for the GPT header and the placement of the partition entry array | the specs' designs of an intermediate primary table, which `Grow` in `internal/core/gptdisk/grow.go` writes between its second and fourth steps, against this placement; `firmwareView` in `internal/core/gptdisk/gptdisk_test.go` reads such a disk from its backup |
| `docs/architecture/appliance/onie-installer.md`: "The first sector of a GPT disk is a legacy MBR: 440 bytes of boot code ..." | verified against Linux v7.3 `legacy_mbr`; the specification's table of the legacy MBR was not read | a person reading chapter 5's legacy MBR and protective MBR tables | `readProtectiveMBR` in `internal/core/gptdisk/gptdisk.go` |

## What changes this disposition

The disposition rests on terms nobody has read. A person who reads the UEFI
Forum's terms of use in a browser settles it:

- If the terms permit keeping a copy, the kind is no longer
  `source-restricted`. The chapter's text goes under
  `standards/uefi/full/uefi-gpt.txt`, unchanged or as a named mechanical rendering with <!-- doc-links: ignore (where the text goes if its terms of use permit a copy) -->
  its notices, `Source capture` names how, the rows are extracted with ids
  `UEFI-GPT-<section>-<n>`, and an extraction sign-off is owed before
  enrolment. The Facts rows above are then settled from that text, and the
  spec rows that cite them cite the requirement ids instead.
- If the terms forbid it, this kind stands, and its reason quotes the clause
  that forbids it.

## Compliance Checklist

No row: the text is not in this repository (see `Enrolment reason` above).
