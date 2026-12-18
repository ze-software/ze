# GRUB Environment Block (GRUB 2.04)

## Meta

| Field | Value |
|-------|-------|
| Spec | GRUB environment block (`grubenv`) |
| Title | GRUB 2.04 environment block: the block format and the code that reads and writes it |
| Owner | GNU GRUB (Free Software Foundation) |
| Status | Source code. GRUB publishes no specification of the format, so the code that reads and writes the block is the defining text, and every row below quotes that code |
| Authoritative URL | https://ftp.gnu.org/gnu/grub/grub-2.04.tar.xz |
| Source revision | GRUB 2.04, the release of the tag `grub-2.04`: `grub-2.04.tar.xz`, sha256 e5292496995ad42dabe843a0192cf2a2c502e7ffcc7479398232b10a472df77d, its `grub-2.04.tar.xz.sig` a good signature by key BE5C23209ACDDACEB20DB0A28C8189F1988C2166 (Daniel Kiper, expired since) checked against the GNU keyring on 2026-11-29 |
| Source capture | `(cd grub-2.04 && cat include/grub/lib/envblk.h grub-core/lib/envblk.c util/editenv.c util/grub-editenv.c grub-core/commands/loadenv.c) > standards/grub/full/grub-envblk.txt` |
| Licence | GPL-3.0-or-later, as each file's header states. GPLv3 Section 4 lets a verbatim copy be conveyed when "all recipients a copy of this License" go with it, so GRUB's own `COPYING` from the same tarball sits unchanged beside the text as `standards/grub/full/grub-envblk.COPYING` |
| Enrolment | enrolled |
| Enrolment reason | The contract Ze's ONIE installer and its return command obey when they edit ONIE's GRUB environment block. The 2026-11-29 walk of the five GRUB 2.04 files extracted the reader's refusals, the line format, the escape, the free space and the in-place save. No Ze code reads or writes the block yet, so every MUST-level row is a gap |
| Implementation | ze |
| Implementation reason | Ze's own Go is to edit the block: the environment block library `internal/core/grubenv` that `plan/post-release/features/spec-onie-3-installer.md` plans. GRUB 2.04 is the other side of the contract, the reader at boot (`load_env`) and the writer of `reset_onie_mode` (`save_env`), and is not Ze's code <!-- doc-links: ignore (the library that spec plans, not yet written) --> |
| Support | drafts |
| Support area | GRUB environment block (ONIE installer) |
| Use cases | - |
| Optional use cases | - |

**Purpose:** GRUB keeps a few variables from one boot to the next in a
small file, the environment block. GRUB itself reads it with `load_env` and
writes it back in place with `save_env`; on a running system `grub-editenv`
edits it. ONIE keeps its boot mode in such a block on ONIE-BOOT
(`onie_mode`, `onie_nos_mode`), and a NOS installer and a return-to-ONIE
command change those variables. Ze's block has to stay one that GRUB 2.04,
the version ONIE builds, reads and saves.

**Scope:** the block's signature, its `name=value` lines, the escape of a
value, the run of `#` that is its free space, how a set and an unset change
the block without changing its size, and what `save_env` needs of the file
it writes into. Not in scope: the GRUB script language, the menu, and the
signature checking of `load_env --skip-sig`.

**The source text:** `standards/grub/full/grub-envblk.txt` is five GRUB 2.04 files
joined by `cat`, unchanged, in this order:

| Order | File | What it defines |
|-------|------|-----------------|
| 1 | `include/grub/lib/envblk.h` | the signature `GRUB_ENVBLK_SIGNATURE` and the default file name `GRUB_ENVBLK_DEFCFG` |
| 2 | `grub-core/lib/envblk.c` | the block itself: `grub_envblk_open`, `grub_envblk_set`, `grub_envblk_delete`, `grub_envblk_iterate` |
| 3 | `util/editenv.c` | `grub_util_create_envblk_file`, which creates a blank block of `DEFAULT_ENVBLK_SIZE` bytes |
| 4 | `util/grub-editenv.c` | the editor a running system uses, which ONIE's `onie_setenv` runs |
| 5 | `grub-core/commands/loadenv.c` | GRUB's `load_env`, `list_env` and `save_env` |

The text has no section headings, so every requirement id carries `x` and
no row cites a section. Each row's annotation names the function its quote
comes from. ONIE's patch series for GRUB 2.04, at
`opencomputeproject/onie` commit `ac03c31f5ffd`, changes none of the five
files.

## Block Format

A block is the whole file. It starts with the 25 bytes of the signature,
`# GRUB Environment Block` and a newline. Each variable follows as one line,
`name=value` and a newline, with a backslash written before each backslash
and each newline of the value. The rest of the block, to its last byte, is
`#`, which is its free space.

```
offset 0          25                                   used         size
+-----------------+------------------------------------+------------+
| signature (25)  | name=value\n name=value\n ...      | ####...### |
+-----------------+------------------------------------+------------+
"# GRUB Environment Block\n"   variable lines            free space,
                                                          '#' to the end
```

| Element | Bytes | Rule |
|---------|-------|------|
| Signature | 25 | `# GRUB Environment Block\n`; `grub_envblk_open` refuses a block that does not start with it, or that is shorter than 26 bytes (`sizeof` counts the terminating NUL) |
| Variable | name, `=`, escaped value, `\n` | a name runs to the first `=`; a value runs to the first newline no backslash precedes |
| Escape | 2 per escaped byte | `\` before each `\` and each newline of the value; the reader drops the backslash and keeps the byte after it |
| Free space | the rest | the run of `#` at the end; the byte before it must be a newline, or a set refuses the block as broken |
| A line starting with `#` | | not a variable: the reader skips it to the next newline |

## Editing Rules

| Operation | What GRUB 2.04 does | The size |
|-----------|---------------------|----------|
| Set an existing name | rewrites the value in place, moving the lines after it; after a shorter value the block's tail is `#` (Pitfalls: a nearly full block) | unchanged |
| Set a new name | appends `name=value\n` at the start of the free space | unchanged |
| Not enough free space | refuses the set (`grub_envblk_set` answers 0; `grub-editenv` says "environment block too small") | unchanged |
| Unset | removes the line and fills the bytes it held, at the end of the block, with `#` | unchanged |
| Create (`grub-editenv create`, or the first `grub-editenv set` on a missing file, or `grub-install`) | writes the signature and fills the rest with `#`, `DEFAULT_ENVBLK_SIZE` bytes in all, to `<name>.new`, then renames it over the name | 1024 |
| `grub-editenv set`/`unset` | reads the whole file, edits it, writes the whole buffer back and syncs it | unchanged |
| `save_env` at boot | writes the edited block over the sectors the file already holds, after checking the file is on a disk device, is not sparse, and that its sectors read back the same bytes as the file | unchanged |

GRUB 2.04 accepts a block of any size of at least 26 bytes. 1024 bytes is
the size its tools give a block they create, not a size the reader checks.

## Constants

| Name | Value | Usage |
|------|-------|-------|
| `GRUB_ENVBLK_SIGNATURE` | `"# GRUB Environment Block\n"` | the first 25 bytes of every block |
| `GRUB_ENVBLK_DEFCFG` | `"grubenv"` | the file name `load_env` opens under `$prefix` when no `-f` is given |
| `DEFAULT_ENVBLK_SIZE` | 1024 | the size of a block GRUB's tools create |

## Pitfalls

- **Size:** an editor that grows or shrinks the file still writes a block
  GRUB reads, but `save_env` writes back only the bytes the file holds, and
  GRUB's own tools never change the size. Keep it.
- **Sparse or moved data:** `save_env` refuses a sparse file and a file
  whose sectors read back other bytes than the file, so the edit must reach
  the disk (synced) before the next boot that saves.
- **A shorter value in a nearly full block:** when a set shortens a value by
  `d` bytes, `grub_envblk_set` moves everything after it, the free space
  included, `d` bytes down, so the last `d` bytes of the block keep what
  they held, and its `grub_memset` then writes `d` bytes of `#` starting `d`
  bytes into the old free space. With free space `F`, the outcome is a block
  whose tail is all `#` only when `F >= d`, and the `grub_memset` stays
  inside the buffer only when `F >= 2d`. An editor owes the outcome (the
  lines moved up, the tail `#`), not that arithmetic. Because GRUB's own
  `save_env` shortens values in place at boot (ONIE's `reset_onie_mode`
  saves `onie_mode=none`), a block left with less free space than twice
  such a shrink makes GRUB 2.04 write past its buffer.
- **Broken block:** a block whose free space does not follow a newline, or
  whose last variable has no newline, is refused by a set or ends the read
  at that point. An editor keeps the newline after every value.

## Compliance Checklist

Note: the GRUB environment block is defined by GRUB's source code, not by a
document with RFC 2119 keywords. Each row quotes the code that states the
rule, and its level is the strength that code gives it: a refusal by the
reader or by `save_env`, or a format every GRUB tool writes, is MUST; what
only a creator of a new block does is SHOULD.

- [ ] [GRUB-ENVBLK-x-1] [MUST] #define GRUB_ENVBLK_SIGNATURE "# GRUB Environment Block\n" {gap: include/grub/lib/envblk.h GRUB_ENVBLK_SIGNATURE, the first bytes of every block; no Ze code reads or writes a GRUB environment block yet; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [GRUB-ENVBLK-x-2] [MUST] if (size < sizeof (GRUB_ENVBLK_SIGNATURE) || grub_memcmp (buf, GRUB_ENVBLK_SIGNATURE, sizeof (GRUB_ENVBLK_SIGNATURE) - 1)) {gap: grub_envblk_open refuses a block without the signature as an invalid environment block; no Ze code reads or writes a GRUB environment block yet; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [GRUB-ENVBLK-x-3] [MUST] grub_memcpy (space, name, nl); p = space + nl; *p++ = '='; {gap: grub_envblk_set writes a new variable as its name and an equals sign at the start of the free space; no Ze code reads or writes a GRUB environment block yet; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [GRUB-ENVBLK-x-4] [MUST] if (value[i] == '\\' || value[i] == '\n') *p++ = '\\'; {gap: grub_envblk_set writes a backslash before each backslash and each newline of a value; no Ze code reads or writes a GRUB environment block yet; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [GRUB-ENVBLK-x-5] [MUST] for (space = pend - 1; *space == '#'; space--) ; if (*space != '\n') /* Broken. */ return 0; {gap: grub_envblk_set takes the run of # at the end as the free space and refuses a block whose free space does not follow a newline; no Ze code reads or writes a GRUB environment block yet; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [GRUB-ENVBLK-x-6] [MUST] if (grub_memcmp (p, name, nl) == 0 && p[nl] == '=') {gap: grub_envblk_set and grub_envblk_delete find a variable by its name followed by an equals sign at the start of a line; no Ze code reads or writes a GRUB environment block yet; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [GRUB-ENVBLK-x-7] [MUST] if (pend - space < vl - len) /* No space. */ return 0; {gap: grub_envblk_set refuses a longer value the free space cannot hold rather than grow the block; no Ze code reads or writes a GRUB environment block yet; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [GRUB-ENVBLK-x-8] [MUST] grub_memmove (p + vl, p + len, pend - (p + len)); grub_memset (space + len - vl, '#', len - vl); {gap: grub_envblk_set moves the lines after a shorter value up over the bytes it frees and leaves the block's tail #, so the size stays (Pitfalls: a nearly full block); no Ze code reads or writes a GRUB environment block yet; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [GRUB-ENVBLK-x-9] [MUST] if (pend - space < nl + 1 + vl + 1) /* No space. */ return 0; {gap: grub_envblk_set refuses a new variable the free space cannot hold rather than grow the block; no Ze code reads or writes a GRUB environment block yet; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [GRUB-ENVBLK-x-10] [MUST] len++; grub_memmove (p, p + len, pend - (p + len)); grub_memset (pend - len, '#', len); {gap: grub_envblk_delete removes the whole line and fills the bytes it held, at the end of the block, with #; no Ze code reads or writes a GRUB environment block yet; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [GRUB-ENVBLK-x-11] [MUST] while (p < pend) { if (*p != '#') { char *name; {gap: grub_envblk_iterate skips a line that starts with #, so such a line is never a variable; no Ze code reads or writes a GRUB environment block yet; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [GRUB-ENVBLK-x-12] [MUST] name_start = p; while (p < pend && *p != '=') p++; if (p == pend) /* Broken. */ return; {gap: grub_envblk_iterate reads a name up to the first equals sign and stops reading at a line that has none; no Ze code reads or writes a GRUB environment block yet; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [GRUB-ENVBLK-x-13] [MUST] while (p < pend) { if (*p == '\n') break; else if (*p == '\\') p += 2; else p++; } if (p >= pend) /* Broken. */ return; {gap: grub_envblk_iterate reads a value to the first newline no backslash precedes and stops reading at a value with no newline; no Ze code reads or writes a GRUB environment block yet; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [GRUB-ENVBLK-x-14] [MUST] if (*p == '\\') *q++ = *++p; else *q++ = *p; {gap: grub_envblk_iterate drops each escaping backslash and keeps the byte after it; no Ze code reads or writes a GRUB environment block yet; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [GRUB-ENVBLK-x-15] [MUST] if (fwrite (grub_envblk_buffer (envblk), 1, grub_envblk_size (envblk), fp) != grub_envblk_size (envblk)) {gap: grub-editenv write_envblk writes the whole block back at the size it read; no Ze code reads or writes a GRUB environment block yet; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [GRUB-ENVBLK-x-16] [MUST] if (grub_util_file_sync (fp) < 0) grub_util_error (_("cannot sync `%s': %s"), name, strerror (errno)); {gap: grub-editenv write_envblk syncs the block before it closes the file; no Ze code reads or writes a GRUB environment block yet; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [GRUB-ENVBLK-x-17] [MUST] if (! file->device->disk) { grub_file_close (file); return grub_error (GRUB_ERR_BAD_DEVICE, "disk device required"); {gap: grub_cmd_save_env refuses to save into a file that is not on a disk device; no Ze code reads or writes a GRUB environment block yet; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [GRUB-ENVBLK-x-18] [MUST] /* Maybe sparse, unallocated sectors. No way in GRUB. */ return grub_error (GRUB_ERR_BAD_FILE_TYPE, "sparse file not allowed"); {gap: check_blocklists, which save_env runs, refuses a file whose sectors do not hold all its bytes; no Ze code reads or writes a GRUB environment block yet; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [GRUB-ENVBLK-x-19] [MUST] if (grub_memcmp (buf + index, blockbuf, p->length) != 0) return grub_error (GRUB_ERR_FILE_READ_ERROR, "invalid blocklist"); {gap: check_blocklists, which save_env runs, refuses a file whose sectors read back other bytes than the file; no Ze code reads or writes a GRUB environment block yet; plan/post-release/features/spec-onie-3-installer.md}
- [ ] [GRUB-ENVBLK-x-20] [SHOULD] #define DEFAULT_ENVBLK_SIZE 1024
- [ ] [GRUB-ENVBLK-x-21] [SHOULD] memcpy (buf, GRUB_ENVBLK_SIGNATURE, sizeof (GRUB_ENVBLK_SIGNATURE) - 1); memset (buf + sizeof (GRUB_ENVBLK_SIGNATURE) - 1, '#', DEFAULT_ENVBLK_SIZE - sizeof (GRUB_ENVBLK_SIGNATURE) + 1);
