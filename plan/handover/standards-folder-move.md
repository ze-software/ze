# Handover: move the standards texts to standards/

Thomas approved the name on 2026-11-30 (voice-transcribed): "standards/ good",
after asking for "a specification folder with rfc inside and other system like
onie etc". Renames are done with code, never by hand (ai/META-DECISIONS.md,
"How agents work").

## The target layout

One folder per publisher under `standards/`, each with `full/` (the document
and its licence) and `short/` (the summary), plus whatever per-standard trees
the tooling keeps today:

- `standards/rfc/`: everything in today's `rfc/` (RFCs, Internet-Drafts,
  audit, discrimination, extraction, profiles, requirements, errata, ...).
- `standards/onie/`, `standards/grub/`, `standards/linux/`, `standards/uefi/`,
  `standards/iso/`, `standards/sflow/`, `standards/openconfig/`: the
  non-RFC contracts now under `rfc/full/` and `rfc/short/` (grub-envblk,
  onie-nos-interface, linux-efivarfs, linux-ext4-disk-layout,
  linux-serial-console, uefi-boot-variables, uefi-gpt, iso-iec-10589,
  sflow-v5, openconfig-gnmi-authentication, openconfig-reference).

The `ai/META-DECISIONS.md` rule that keeps a contract's document "beside the RFC
texts" changes to name `standards/<publisher>/`.

## Why it is not one mechanical rename

Measured at 4a07f998d9:

- About 6,500 tracked files under `rfc/`; about 2,900 files cite an
  `rfc/short` or `rfc/full` path.
- About 460 Go string literals in about 140 files name an `rfc/...` path
  (`internal/le/rfc` holds 57 of those files; also `internal/le/site`,
  `internal/le/commit`, `internal/le/doc/check`, `internal/test/fixture`,
  `internal/le/hookruntime`, `internal/le/repo`, `internal/le/spec`). No single
  declaration of the root exists, so the tree path is copied, not derived.
- The RFC tooling (`./le rfc check`, extraction, requirement rows, tags) reads
  the non-RFC contracts from the same `rfc/` root by name. Splitting them by
  publisher means the tooling reads several roots: that needs a design
  (each publisher's tree declared once, and every surface derived from it).
- The hook that refuses shell writes into `plan/` and `ai/rules/` stops a
  rename script from rewriting the citations there; the design needs a
  `./le` rename action the hooks admit.
- History records keep their old paths (ai/META-DECISIONS.md): handovers, the
  journal, `plan/learned/` summaries, audits and records are not rewritten.

## Revised plan (Thomas, 2026-11-30, voice-transcribed)

"the new docs can do there now and we can move rfc later": the non-RFC
contracts go to `standards/<publisher>/` now, done by the session that is
adding them (told by message on 2026-11-30), and ai/META-DECISIONS.md already
names that home. The move of `rfc/` itself to `standards/rfc/` comes later,
under the design below.

## OpenConfig documents

`rfc/full/openconfig-gnmi-authentication.txt`, `rfc/full/openconfig-reference.LICENSE`,
`rfc/short/openconfig-gnmi-authentication.md` and
`rfc/extraction/openconfig-gnmi-authentication.json` landed with the
yang-enum-agreement branch and are cited by
`plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md`. The
session that owns that spec does not take their move (its message of
2026-11-30). Whoever moves them to `standards/openconfig/` repoints that
spec's citations by script.

## Done on 2026-11-30

The ONIE, GRUB, Linux and UEFI documents a terminated session left
uncommitted under `rfc/` were moved by code to `standards/onie/`,
`standards/grub/`, `standards/linux/` and `standards/uefi/`, and every live
citation of them repointed. The RFC tooling does not read `standards/` yet, so
their requirement rows go unchecked until the tooling reads each publisher's
folder, the first step of the design below.

## Blocked on another session (superseded: the documents were left over)

At 2026-11-30 12:00 another session had the non-RFC contracts as untracked
files under `rfc/full/`, `rfc/short/` and `rfc/extraction/` (grub, onie,
linux, uefi), plus an edit of `rfc/README.md`. Those files are its own: the
move waits until it commits them, and then moves them by code like the rest.

## Next step

A fresh session writes the design as a spec (search existing specs first),
presents it to Thomas, then implements: one declared root per publisher, the
literals derived from it, the rename action, the move, the citation rewrite,
the META rule, and the scoped tests of every package the literals live in.
