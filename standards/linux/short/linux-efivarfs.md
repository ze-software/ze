# Linux efivarfs: the (U)EFI variable filesystem

## Meta

| Field | Value |
|-------|-------|
| Spec | Linux kernel documentation, `Documentation/filesystems/efivarfs.rst` |
| Title | efivarfs - a (U)EFI variable filesystem |
| Author | The Linux kernel developers |
| Status | Kernel documentation of a Linux filesystem interface, not an IETF document |
| Licence | GPL-2.0, from the file's own `SPDX-License-Identifier: GPL-2.0` line. The licence text the line names, `LICENSES/preferred/GPL-2.0` at the same tag, is `standards/linux/full/linux-efivarfs.GPL-2.0` |
| Authoritative URL | https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git/tree/Documentation/filesystems/efivarfs.rst?h=v7.3 |
| Source revision | Linux v7.3, commit c03c1a14507dfaf8b856c2608f9ac216021fc222 |
| Source capture | verbatim |
| Enrolment | enrolled |
| Enrolment reason | The ONIE installer reads and writes the UEFI boot variables through efivarfs (plan/post-release/features/spec-onie-3-installer.md). The document writes no RFC 2119 keyword, capitalised or lowercase, so the extraction walk is a manual walk and each row is declared unsourced; no Ze code reads or writes efivarfs yet, so each row is a gap. |
| Implementation | ze |
| Implementation reason | The installer's EFI boot entry library is to be Ze's own Go, reading and writing the variable files under /sys/firmware/efi/efivars; nothing in the tree does yet. |
| Support | drafts |
| Support area | UEFI variables through efivarfs (ONIE installer) |
| Use cases | - |
| Optional use cases | - |

**Purpose:** efivarfs is the Linux filesystem through which a program reads,
creates, deletes and modifies UEFI variables as files. It replaced the
sysfs interface, which handled variables of up to 1024 bytes only.

**Scope:** what a program sees in a variable file: its four attribute bytes,
then the variable's data. The variables themselves (`BootOrder`, `Boot####`,
`EFI_LOAD_OPTION`) and the meaning of the attribute bits are the UEFI
specification's (`standards/uefi/short/uefi-boot-variables.md`), not this document's.

## Mount

The document gives the usual mount, a statement of practice rather than a
rule:

```
mount -t efivarfs none /sys/firmware/efi/efivars
```

Where ONIE mounts it, and whether its kernel has it, are facts of ONIE and of
Linux recorded on `docs/architecture/appliance/onie-installer.md` ("Facts").

## Variable file format

```
+-----------------------------------+
|4_bytes_of_attributes + efivar_data|
+-----------------------------------+
```

| Field | Offset | Size | Type | Constraints |
|-------|--------|------|------|-------------|
| attributes | 0 | 4 | u32, little-endian | the UEFI variable attributes |
| efivar_data | 4 | file size - 4 | bytes | the variable's data |

The document states the layout of what a read returns. It says nothing of a
write. That the first four bytes of a write are the attributes is the code's
(`fs/efivarfs/file.c` `efivarfs_file_write` at the same tag), not this
document's, so no row here states it.

## Pitfalls

- **Immutable files:** the document says "efivarfs files that are not
  well-known standardized variables are created as immutable files" and that
  `chattr -i` lifts it. A program that removes a variable it created outside
  the standardized set clears that flag first.
- **Endianness:** the document states the attribute bytes "in
  little-endian format" and names no host. The write path at the same tag
  copies them into a native `u32`, which is little-endian on the amd64
  switches the installer targets.

## Compliance Checklist

Note: efivarfs.rst is kernel documentation, not an IETF RFC, and writes no
RFC 2119 keyword. Each row quotes the sentence that states a part of the
interface the installer relies on, at MUST, as the sFlow v5 summary does for
its XDR definitions.

- [ ] [LINUX-EFIVARFS-x-1] [MUST] When a content of an UEFI variable in /sys/firmware/efi/efivars is displayed, for example using "hexdump", pay attention that the first 4 bytes of the output represent the UEFI variable attributes, in little-endian format. (§x) {gap: no Ze code reads a UEFI variable through efivarfs yet; the EFI boot entry library that strips the four little-endian attribute bytes is planned by plan/post-release/features/spec-onie-3-installer.md}
- [ ] [LINUX-EFIVARFS-x-2] [MUST] Practically the output of each efivar is composed of: +-----------------------------------+ |4_bytes_of_attributes + efivar_data| (§x) {gap: no Ze code reads a UEFI variable through efivarfs yet; the EFI boot entry library that takes the variable's data after the attribute bytes is planned by plan/post-release/features/spec-onie-3-installer.md}
