# Spec: standards-folder-rfc-move

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | tooling |
| Priority | P3 |
| Subsystem | evidence |
| Release reason | Thomas moved this work to after the first release on 2026-11-30 (voice-transcribed: "can you move this rfc move to after release"). It relocates the contract store and the tooling paths that read it, and changes no shipped behavior |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-11-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Move the contract store `rfc/` to `standards/rfc/`, and make the RFC tooling
read every publisher's folder under `standards/`, so that one tree holds every
contract Ze obeys that someone else wrote, one folder per publisher, and every
summary in it is checked.

Today the RFC tooling reads only `rfc/`. The ONIE, GRUB, Linux and UEFI
contracts already live under `standards/<publisher>/` (commit `a127a6ad63`),
so their requirement rows go unchecked, and the `RFC gaps` ids of five
post-release appliance and ONIE specs name requirements no `rfc/short/`
summary holds. This spec lands after the first release, so those rows stay
unchecked until then: `docs/contributing/rfc-conformance-gates.md` and
`rfc/README.md` say so, and name this spec.

This spec takes over every item of `plan/handover/standards-folder-move.md`,
which the commit that adds this spec removes.

### Thomas's rulings (all voice-transcribed, 2026-11-30)

| Ruling | His words | What it decides |
|--------|-----------|-----------------|
| The ask | "a specification folder with rfc inside and other system like onie etc" | One folder holds the RFCs and the other publishers' contracts |
| The name | "standards/ good" | The folder is `standards/` |
| The order | "the new docs can do there now and we can move rfc later" | New non-RFC contracts go to `standards/<publisher>/` at once (done for ONIE, GRUB, Linux and UEFI in `a127a6ad63`); `rfc/` moves later |
| The timing | "can you move this rfc move to after release" | The move of `rfc/` waits until after the first release: this spec lives in `plan/post-release/engineering/` |

Renames are done with code, never by hand, and history records keep their
paths (`ai/META-DECISIONS.md`, "How agents work").

### Target layout

One folder per publisher under `standards/`. Each has `full/` (the document
and its licence) and `short/` (the summary), plus the per-standard trees the
tooling keeps today (`extraction/`, and for RFCs the rest).

| Folder | What it holds |
|--------|---------------|
| `standards/rfc/` | Everything in today's `rfc/`: the RFCs and Internet-Drafts with `audit/`, `corrections/`, `declined/`, `discrimination/`, `drafts/`, `errata/`, `extraction/`, `full/`, `profiles/`, `short/`, and the top-level files |
| `standards/onie/`, `standards/grub/`, `standards/linux/`, `standards/uefi/` | Already there since `a127a6ad63`: onie-nos-interface, grub-envblk, linux-efivarfs, linux-ext4-disk-layout, linux-serial-console, uefi-boot-variables, uefi-gpt |
| `standards/iso/` | iso-iec-10589, now `rfc/full/iso-iec-10589.txt` |
| `standards/sflow/` | sflow-v5, now under `rfc/full/`, `rfc/short/` and `rfc/extraction/` |
| `standards/openconfig/` | openconfig-gnmi-authentication and the openconfig-reference licence, now under `rfc/full/`, `rfc/short/` and `rfc/extraction/` |

The `ai/META-DECISIONS.md` rule that names `standards/<publisher>/` as the home
of a non-RFC contract, and says `rfc/` holds IETF RFCs and Internet-Drafts
"only until it moves to `standards/rfc/` itself", is rewritten by the main
session when the move lands.

### Measured facts

| Fact | Value | Measured at |
|------|-------|-------------|
| Tracked files under `rfc/` | about 6,500 (6,518) | `4a07f998d9` (handover); `77332b5ae3` (here) |
| Files citing an `rfc/short` or `rfc/full` path | about 2,900 (2,932) | same |
| Go string literals naming an `rfc/...` path | about 460 in about 140 files; the narrower search for a literal opening with `"rfc/` finds 400 lines in 109 Go files | `4a07f998d9`; `77332b5ae3` |
| Where the literals live | `internal/le/rfc` holds 57 of those files; also `internal/le/site`, `internal/le/commit`, `internal/le/doc/check`, `internal/test/fixture`, `internal/le/hookruntime`, `internal/le/repo`, `internal/le/spec` | `4a07f998d9` |
| One declaration of the root | none: the tree path is copied, not derived | `77332b5ae3`, see Current Behavior |
| What the tooling reads | `./le rfc check`, extraction, requirement rows and tags read every contract, RFC or not, from the one `rfc/` root by name | handover; `internal/le/rfc/rfc.go` |

The counts are re-measured when the work starts, by the command that does the
move, never copied from this table.

### Open steps

1. **One declared root per publisher, every surface derived from it.** The
   store's location is declared once, each publisher's tree is declared once,
   and every Go literal, message and page that names a store path derives
   from that declaration. This is the design half of the spec.
2. **The RFC tooling and the spec validator read `standards/<publisher>/short/`.**
   Then the ONIE, GRUB, Linux and UEFI summaries moved in `a127a6ad63` are
   checked again, and the `RFC gaps` ids of the five appliance and ONIE specs
   resolve: `spec-onie-1-hardware-model.md`, `spec-onie-1-model-console-and-iso.md`,
   `spec-onie-2-relative-partitions.md`, `spec-appliance-perm-format.md` and
   `spec-appliance-perm-kept-on-reinstall.md`, all under
   `plan/post-release/features/`.
3. **Move `rfc/` to `standards/rfc/`, and the sFlow, ISO and OpenConfig
   contracts to their publishers' folders**, by code.
4. **A `./le` rename action the hooks admit.** The Bash hook refuses a shell
   write under `plan/` and `ai/rules/`, so a rename script cannot rewrite the
   citations there. The move needs a `./le` action that rewrites a path
   prefix in every live file, those two trees included.
5. **Rewrite the citations by code** with that action: specs, docs, rules,
   code comments and the learned indexes.
6. **The OpenConfig spec's citations.**
   `plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md` cites
   `rfc/full/openconfig-gnmi-authentication.txt`,
   `rfc/full/openconfig-reference.LICENSE`,
   `rfc/short/openconfig-gnmi-authentication.md` and
   `rfc/extraction/openconfig-gnmi-authentication.json`. The session that owns
   that spec does not take their move (its message of 2026-11-30); this spec
   moves them and repoints that spec's citations by script.
7. **History records keep their paths.** Handovers, the journal, the
   `plan/learned/` summaries, audits and records are not rewritten
   (`ai/META-DECISIONS.md`, "How agents work"); the rename action leaves them
   alone.
8. **The scoped tests of every package the literals live in** are owed by the
   implementation.

## Required Reading

### Architecture Docs
- [ ] `docs/contributing/rfc-conformance-gates.md` - "The artifacts": where the tooling reads a summary, its source text and its extraction from
  → Constraint: a non-RFC contract's rows, tags and proofs are held to the same rules as an RFC's
- [ ] `rfc/README.md` - the store's own description of its trees
- [ ] `ai/doors/le-tooling.md` - le areas register; the hooks are le
  → Constraint: a hook that refuses wrongly blocks every session at once

**Key insights:**
- The tooling reads non-RFC contracts from the RFC root by name, so a split by
  publisher means several roots, and no root is declared once today.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/rfc/rfc.go` - declares `summaryRel`, `extractionRel`, `discriminationRel`, `fullRel`, `draftsRel`, `enrolledRel` and `graphRel` as `rfc/...` literals; other files of the package declare `auditRel`, `errataRel`, `profileRel`, `correctionRel` and `shardRelDir` the same way
- [ ] `internal/le/commit/linux_limit.go` - `linuxLimitSummaryDir` is its own copy of `rfc/short`, matched against each selected path's directory
- [ ] `internal/le/test/health/testhealth.go` - `rfcSummaries` and `rfcSummariesTree` are its own copies of `rfc/short` and `rfc`
- [ ] `internal/le/data/ietfreference/refresh.go` - `rfcFullRel` and `rfcDraftsRel` are its own copies of `rfc/full` and `rfc/drafts`
- [ ] `internal/le/repo/numberparse.go` - `rfcDir` names the store as a tree the number-parse check skips
- [ ] `internal/le/spec/status/specstatus.go` - `ResolveRFCGaps` resolves an `RFC gaps` item through the corpus index `rfc.RequirementStems`, and `UnknownRFCGap` tells the author to look under `rfc/short/`
- [ ] `docs/contributing/rfc-conformance-gates.md` - says the tooling does not read `standards/` yet

**Behavior to preserve:**
- Every check `./le rfc check` runs, every requirement id, tag and discrimination record, and every figure the site renders from the store
- The requirement id prefixes of the non-RFC contracts (`ONIE-NOS-INTERFACE-...`, `LINUX-EXT4-DISK-LAYOUT-...`)

**Behavior to change:**
- The store's root moves to `standards/rfc/`, the non-RFC contracts sit in their publishers' folders, and the tooling reads all of them

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The RFC gate's path constants | `internal/le/rfc/rfc.go`, the `summaryRel` block | Names each tree of the store as an `rfc/...` literal, joined through `filepath.FromSlash` at each use | extends: the block becomes the one declaration of the store, and each constant derives from a declared root |
| Copies of the store path outside the gate | `internal/le/commit/linux_limit.go` `linuxLimitSummaryDir`, `internal/le/test/health/testhealth.go` `rfcSummaries`, `internal/le/data/ietfreference/refresh.go` `rfcFullRel`, `internal/le/repo/numberparse.go` `rfcDir` | Each spells the store path again | replaces: each derives from the one declaration (`ai/rules/principles.md`, every fact declared once) |
| The `RFC gaps` resolver | `internal/le/spec/status/specstatus.go` `ResolveRFCGaps`, `UnknownRFCGap` | Resolves a spec's `RFC gaps` item through `rfc.RequirementStems`, built from `rfc/short/` | extends: the corpus index covers every publisher's `short/`, and the message names the declared roots |
| `./le repo rewrite replace` | `internal/le/repo/rewrite` | Previews or applies one literal or regex replacement in one named file | extends or does not apply: one file per call, so a citation rewrite over thousands of files needs a tree-wide form; the design decides which |
| `./le spec move` | `internal/le/spec/move` | Re-files a spec and repoints every tracked file that cites its old path | extends: the same citation repoint, for a path prefix rather than one spec |
| `./le go module move` | the `go module` area of `internal/le` | Moves an internal package tree and rewrites its imports | does not apply: it moves Go packages, and the store holds none |

## Design documents

Derived at design with `./le spec design documents spec plan/post-release/engineering/spec-standards-folder-rfc-move.md`.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| [page] | [section heading] | [what derived it] | "[verbatim span]" | [agrees / departs] | [why] |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `./le rfc check`, the `./le rfc` extraction and record actions, the spec validator and the commit gates read the store from the working tree or a git tree

### Transformation Path
1. A declared root names the store and each publisher's tree
2. Every reader derives its path from that declaration

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| le tooling ↔ the tracked store | File paths under the declared roots, read from the working tree or a git tree | No |

### Integration Points
- The RFC gate's path constants in `internal/le/rfc/rfc.go` - become the one declaration every other reader derives from
- `ResolveRFCGaps` in `internal/le/spec/status/specstatus.go` - reads the corpus index that then covers every publisher

### Changed-Wire Census

No wire changes: the move changes where le reads files, and no protocol,
plugin or API format. Written in full at design.

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| [`./le rfc check` over a tree holding `standards/<publisher>/short/`] | → | [the reader that walks every publisher] | [test name, at design] |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | The tree after the move | `standards/rfc/` holds what `rfc/` held, and each non-RFC contract sits under its publisher's folder | History records that cite `rfc/...` paths, which keep their paths by rule |
| AC-2 | `./le rfc check` | Checks the summaries of every publisher, the ONIE, GRUB, Linux and UEFI rows included | none: every summary is a contract Ze obeys |
| AC-3 | The spec validator over the five appliance and ONIE specs | Their `RFC gaps` ids resolve to requirement rows | none |
| AC-4 | A search of the Go tree for a store path literal | Finds only the one declaration | none: every other surface derives from it |
| AC-5 | The live files that cited `rfc/...` | Name the new path, rewritten by the rename action | History records, by rule |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| [named at design] | The RFC gate reads a summary under a second publisher's `short/` and refuses a malformed row there | |
| [named at design] | `ResolveRFCGaps` resolves an id of a `standards/<publisher>/short/` summary | |
| [named at design] | The rename action rewrites a path prefix under `plan/` and `ai/rules/` and leaves the history records alone | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| [named at design] | [at design] | A developer runs `./le rfc check` after the move and every publisher's summaries are judged | |

## Subsystems changed

- `internal/le/rfc` - the store's one declaration, and the readers that walk every publisher
- `internal/le/spec` - the `RFC gaps` resolver and the spec tooling's store paths
- `internal/le/commit` - the commit gates' store paths
- `internal/le/test/health` - the health collector's summary path
- `internal/le/data/ietfreference` - the reference refresh's full-text path
- `internal/le/repo` - the number parser's store path, and the rename action the hooks admit
- `internal/le/site` - the site renderers' store paths
- `internal/le/doc/check` - the doc checks' store paths
- `internal/le/hookruntime` - the hooks' store paths
- `internal/test/fixture` - the fixtures' store paths
- `rfc` - moves to `standards/rfc`
- `standards` - receives the store and the sFlow, ISO and OpenConfig contracts

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the one declaration of the store and its publishers, read by `./le rfc check`
   - Tests: [the wiring test, at design]
   - Verify: the check walks a second publisher's `short/`, and the wiring test fails until it does
2. **Phase: Readers** -- every other store path derives from the declaration, the `RFC gaps` resolver included
   - Tests: [unit tests, at design]
3. **Phase: Rename action** -- the `./le` action that rewrites a path prefix in every live file, history records excluded
   - Tests: [unit tests, at design]
4. **Phase: Move** -- `rfc/` to `standards/rfc/`, the sFlow, ISO and OpenConfig contracts to their publishers, citations rewritten by the action, the OpenConfig spec's citations included
   - Verify: the scoped tests of every package that held a store literal

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Known Limitations
- Until this spec lands, after the first release, `./le rfc check` does not check the ONIE, GRUB, Linux and UEFI requirement rows.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/le/rfc/`, and the same for every other package under Subsystems changed that held a store literal
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove plan/post-release/engineering/spec-standards-folder-rfc-move.md` only, in the same `./le commit create` script
