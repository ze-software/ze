# Spec: snapshot-builds-and-built-commits

| Field | Value |
|-------|-------|
| Status | design |
| Scope | tooling |
| Priority | P3 |
| Release reason | Build and gate tooling: a verdict on another session's half-written file, or an artifact reused without proof it matches its inputs, costs release evidence, but no shipped behaviour changes. A commit that does not compile is not this spec's to stop: CI's verify of the pushed commit catches it, by Thomas's choice of C-1 (c) |
| Depends | - (`spec-verification-debt-derived` closed on 2026-10-23: the derived debt is `internal/le/commit/owed.go`, the green record `internal/le/verify/green.go`, both described in `docs/architecture/testing/verify-freshness-scope.md`) |
| Phase | - |
| Handoff | - |
| Updated | 2026-11-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Root cause.** Every session shares one `main` checkout, by the owner rule in
`ai/META-DECISIONS.md` ("Sessions share the one `main` checkout"). That rule is
the cause of this family and this spec does not change it. What it changes is
that builds and gates read that live working tree, which at any moment holds
other sessions' half-written edits, and that nothing builds the tree a commit
actually records. Three faces of one mechanism:

1. A lab, a verify stage or a gate compiles or judges the live tree, so its
   verdict includes files no one asked it to judge.
2. `./le commit create` compiles nothing, so a commit can land a consumer
   without its producer. This spec does nothing about that: Thomas chose on
   2026-11-30 (C-1, option (c)) that the committed-tree compile stays CI's, so
   CI's verify of the pushed commit catches such a commit, and the window
   between the commit and its push is accepted. Commit create is in this spec
   only because it takes the tree it commits from the one builder (AC-3).
3. Artifacts built from the tree (`bin/le`, `bin/ze`, kernel and image caches,
   the verify failure index) are reused without proof they match the inputs
   that made them, because keys and staleness checks are hand-listed or
   mtime-based.

**Why it matters.** 50 journal rows stay open under "Owned journal rows" (61 when the spec was written on 2026-10-23). On 2026-11-30 every row was walked: 6 moved to other specs, 21 were found fixed at HEAD and marked so, 6 had already been marked fixed, and each of the 50 names the criterion that ends it, or (b). Each red was attributed to "another
session" and left, because the gate could not say which tree it judged. A
broken `main` blocks every session at once.

**The fix in one sentence.** One snapshot builder turns HEAD plus named paths
into an immutable tree; every build and gate that judges code takes that tree
(never the checkout root), `./le commit create` takes the tree it commits from
that builder while the committed-tree compile stays CI's (C-1), and every
reused artifact is keyed by the digest of the inputs the snapshot
gave it.

## Required Reading

### Architecture Docs
- [ ] `docs/contributing/committing.md` - the private index and blob snapshot of a prepared commit
  -> Constraint: since `a9f2207a38` the script seeds a private index from the parent and adds the blobs `snapshotIndexEntries` took at prepare time. That is the snapshot primitive this spec reuses; it already fixed the rows listed under "Rows found already fixed".
- [ ] `docs/architecture/testing/tracked-build-gate.md` - `repo compiles/check`, its flavors
- [ ] `docs/architecture/testing/ci-format.md` - the release-candidate gate, the design page of `internal/le/verify/evidence/evidence.go`, whose kernel check stages a lab ze
- [ ] `docs/architecture/testing/verify-freshness-scope.md` - certificate tree hash, `job.SnapshotTree`
- [ ] `docs/contributing/running-commands.md`, "Launcher builds do not overwrite running binaries" - `bin/builds/`, the input key, `--name`, `rollback`
  -> Constraint: while HEAD's build runs "the call starts one detached build and still runs the newest": no caller waits and none is refused. AC-5 adds a line to that call and changes neither.
- [ ] `docs/contributing/committing.md`, "The keywords" and "After the script runs" - what commit create refuses
  -> Constraint: "No admission exists for a red": commit create refuses nothing a test, lint, structural or generated-file check found, and the committed-tree compile is CI's. The spec keeps both: commit create gains no refusal, and by Thomas's choice of option (c) for C-1 on 2026-11-30 it gains no compile either, so the committed-tree compile stays CI's as "After the script runs" says.
- [ ] `spec-le-built-from-head` (closed; `docs/contributing/running-commands.md` carries its design) - the le slice of this spec, approved by the owner on 2026-10-25 and superseding spec-le-shared-build-launcher: le builds from a HEAD export, keyed by the git tree hash of its inputs, smoke-tested, kept in `bin/builds/<time>-<sha>/le`, dispatched by `bin/le` and `./le`
  -> Decision: that spec's HEAD export is the first form of this spec's snapshot builder, not a second builder (`ai/rules/no-layering.md`); this spec generalises it to the other artifacts and gates and reuses its input-key rule for `bin/le` rather than defining another.
- [ ] `plan/post-release/engineering/spec-le-build-cache-cap.md` - one Go build cache, capped
  -> Constraint: snapshots share that cache; a snapshot never gets its own.
- [ ] `docs/architecture/testing/verify-freshness-scope.md`, "The green record and the cut" and "Verification debt, derived" - debt and certificate model (landed by the closed `spec-verification-debt-derived`)

## Current Behavior (MANDATORY)

Verified at the producer on 2026-11-29 (design pass). Three rows of the 2026-10-23 reading were stale and are rewritten: `structuralGateReds` and `warn_when_stale` no longer exist, and the commit create gates no longer read the working tree.

- [ ] `internal/le/interoplab/zebuild.go` - `stageBinary` runs `go build` with `Directory: root` and writes its output under that root; `StageBinaries` takes the root from its caller, which is the live checkout for every lab (`internal/le/interoplab/ipsec`, `internal/le/test/deployment`, `internal/le/test/netlab`, `internal/le/perf`) and the verify tree for `dockerKernel` (`internal/le/verify/evidence/evidence.go`).
- [ ] `internal/le/commit/verification.go` - `verificationState` reads the verify certificate and reports it; it is never a refusal. Commit create reads no failure index and charges no red, by the owner rule that a red prevents a release and never a commit (`ai/META-DECISIONS.md`, "Ze is pre-release").
- [ ] `internal/le/verify/engine/artifacts.go` - `writeFailureIndex` still writes `tmp/ze-verify-failures.json`, under `lockFailureIndex` and through `atomicWrite`, and the index records the `commit` it judged. It records no tree id, so the index of a run over a dirty tree does not say which content it judged. Its comment "The JSON index is what the commit gate reads" is stale: no commit gate reads it.
- [ ] `internal/le/commit/prepare.go` - the whole-file blobs are captured by `snapshotIndexEntries` before any gate, then `prospectiveTree` builds one tree, and `checkSourceGates` (weakened and RFC gates) and the closure review read that tree, not the working tree. No step compiles anything: the committed-tree compile is CI's (`docs/contributing/committing.md`, "After the script runs").
- [ ] `internal/le/commit/snapshot.go` - `snapshotIndexEntries` stages the named paths in a private index under `tmp/` and answers their blob entries. `prospectiveTree` seeds a second private index from the recorded HEAD, overlays the earlier script blocks, the snapshots and the hunks, removes the `remove` paths and answers the id of the tree `git write-tree` wrote: HEAD plus named paths, as a git tree, already exists here.
- [ ] `internal/le/commit/script.go` - `renderSharedIndexRepair` retries once a second for 30 seconds while git names `.git/index.lock`, then prints the repair commands to run "once .git/index.lock is released". It does not tell a lock no live process holds from a held one.
- [ ] `internal/le/verify/dispatch/dispatch.go` - `stageExecutable` answers `/proc/self/exe` or `os.Executable()`: every verify stage runs the binary that launched the run, not the le of the commit under test.
- [ ] `le` (root launcher) - builds follow HEAD: `le_input_key` keys a build by the git object ids of le's inputs, `export_commit` exports them with `git archive`, and `start_candidate` builds HEAD detached. While that build runs, every call runs the newest finished build and prints nothing (the dispatch tail). `./le --update` is gone and refuses with its replacement. Nothing compares mtimes.
- [ ] `.github/workflows/qemu-nightly.yml` - the runtime-kernel cache key hashes `internal/appliance/kernel.version`, `gokrazy/kernel/**`, `tools/kernel-builder/**`, and omits `internal/appliance/kernelbuilder/**`, which `kernelCacheVariantFor` (`internal/appliance/cache.go`) hashes.
- [ ] `internal/le/verify/lifecycle.go` - `git worktree add --detach <sha>`: the existing materialiser of a commit into a throwaway tree.

## Existing Mechanisms (MANDATORY)

Redone on 2026-11-29 from `ai/doors/system.md`, `ai/doors/le-tooling.md`, `ai/doors/appliance.md`, the pages each row names, and the producers read for Current Behavior. `plan/learned/DESIGN-HISTORY.md` was searched for the launcher, `bin/le`, the commit script, `git archive`, the tree hash, the certificate, cache keys and the shared checkout and index: it holds no row on build or gate tooling, so no mechanism comes from it.

The reading changes the design's centre. HEAD plus named paths as an immutable git tree is not something this spec invents: commit create has built that tree since the prospective-tree work, and the launcher has exported a commit for a build since `spec-le-built-from-head`. The snapshot builder is those two mechanisms joined and given to the builds and gates that still read the checkout root.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Prospective tree of a commit | `internal/le/commit/snapshot.go`, `prospectiveTree`; `docs/contributing/committing.md`, "Committing some hunks of a shared file" | Seeds a private index from the recorded HEAD, overlays earlier script blocks, the named files' blobs and the selected hunks, removes the `remove` paths, and answers the id of the tree `git write-tree` wrote. The shared index and the working tree are never written | Extends: this is the builder's tree step. It moves to `internal/le/snapshot` with a typed result, and commit create calls it there, so there is one producer of "HEAD plus named paths" |
| Blob capture of the named files | `internal/le/commit/snapshot.go`, `snapshotIndexEntries` | Stages the named paths in a private index under `tmp/` and answers their blob entries, before any gate reads them | Extends: the builder's input step, moved with the tree step |
| Content gates read the prospective tree | `internal/le/commit/prepare.go`, `checkSourceGates` and the closure review; `committing.md`, "The keywords" | The weakened gate, the RFC gate and the closure review judge the blobs the script commits | Does not change: AC-3 already holds. The spec keeps it as a preservation criterion across the extraction |
| le built from an export of HEAD, keyed by its inputs | `le`: `le_input_key`, `export_commit`, `build_head`, `start_candidate`; `ai/doors/le-tooling.md`, "Who depends on it from outside"; `docs/contributing/running-commands.md`, "Launcher builds do not overwrite running binaries" | Keys a build by the git object ids of le's inputs at a commit, exports them with `git archive`, compiles in a staging directory, smoke-tests and renames into `bin/builds/<time>-<sha>/`. While HEAD's build runs, a call runs the newest finished build and prints nothing | Extends twice. The input key is how AC-4 recognises the le of a commit under test: a build in `bin/builds/` whose recorded `inputs` equal that commit's key is run where it stands, read-only. A le this spec builds for a judged commit or snapshot is never written into `bin/builds/`, because `newest_build` in `le` picks the newest name there for every session and "Builds follow HEAD, never the working tree"; it is built beside the materialised tree it judges. AC-5 adds the missing line |
| Commit exported as a plain tree, in Go | `export.Commit`, called by `exportEndpoints` in `internal/le/weekly/events.go` | Exports one commit into an empty directory, with no worktree registered | Extends: this is the builder's materialise step for a build that needs no git inside the tree (lab binaries, the compile report). The launcher's `export_commit` stays the shell copy it must be, since it runs before any le exists |
| Commit checked out for a derivation | `internal/le/site/facts/staleness.go`, `check` through `materialize`; `docs/architecture/site-facts.md`, "Published Facts Come From Committed Data" | Checks HEAD out into a detached worktree, derives the site facts from that tree and never from the working tree, and discards it | Extends (AC-1): `check` keeps judging HEAD alone. `update`, which today takes its population from `git ls-files` and its content from the working tree, derives from a snapshot of HEAD plus the paths its caller names, so the file it writes is a function of a tree id, and a person still previews an uncommitted change by naming its path (the 2026-09-05 row) |
| Commit materialised as a detached worktree | `internal/le/verify/lifecycle.go` (package `verify`); `docs/architecture/testing/verify-freshness-scope.md`, "The scoped run and its record"; `running-commands.md`, "A verify worktree shares that cache" | `./le verify worktree` and `./le verify changed` check a commit out detached under `tmp/verify-worktree` and link its `cache/` to the shared Go build cache | Extends: the builder materialises a snapshot tree the same way, through the unreferenced commit that wraps it, with the same cache link. No second materialiser |
| Stage executable | `internal/le/verify/dispatch/dispatch.go`, `stageExecutable`; `verify-freshness-scope.md`, "Native stage execution" | A stage runs the image that launched the run (`/proc/self/exe` on Linux), so a build replaced mid-run cannot change later stages | Replaces the choice of image (AC-4): the stages run the le whose input key is the judged commit's. The mid-run stability is kept, because that le is one file nothing rewrites during the run |
| The tracked-build gate | `internal/le/repo/compiles/actions.go`, `runCheck`; `docs/architecture/testing/tracked-build-gate.md`, "Detective, not preventive" | `./le repo compiles check` compiles the tree git holds in every shipped flavor. It is a repo-wide compile, run by CI on the pushed commit. Running it in commit create "against a prospective tree was rejected", for a false red, and a refusal on its red deadlocked | Does not change: Thomas chose option (c) of C-1 on 2026-11-30, so the gate stays CI's on the pushed commit and commit create runs no compile. The labs, verify and staticcheck compile a snapshot (AC-1), which contradicts three sentences of the page that say the other builds and stages read the working tree: the three hand-added rows of Design documents |
| A red never refuses a commit | `internal/le/commit/verification.go`, `verificationState`; `committing.md`, "The keywords"; `verify-freshness-scope.md`, "Structural stages" | Commit create reports the certificate, reads no failure index and refuses nothing a test, lint, structural or generated-file check found | Kept: commit create gains no compile and no refusal (C-1, option (c)), and no gate reads the failure index as a verdict, so AC-6 now covers what the index says about its tree |
| Verify artifacts written by rename | `docs/functional-tests.md`, "Release Gate Coverage" (`atomicWrite`) | Each run writes into its own `tmp/verify/<mode>-<random>/`, and the documented paths are copies written whole to a temporary file and renamed into place | Does not change: the verify-artifact half of AC-8 already holds |
| One lock for derived artifacts | `docs/architecture/core-design.md`, "One lock per checkout serializes every rebuild and every removal"; `internal/le/hookruntime/bash.go`, `preMaterializeDerived` | `Artifact.Ensure` holds `tmp/derived-artifacts.lock` around the rebuild, whose files are written to temporaries and renamed | Does not change: the derived-rebuild half of AC-8 already holds |
| One lock for the owner approval files | `internal/le/rfc/approval_storage.go`, `withApprovalLedgerLock`; `internal/le/commit/script.go`, `renderApprovalPrune`; `committing.md`, "The keywords" | `rfc.ApproveInto` and `rfc.PruneApprovals` each hold one process lock on a stable sidecar across the read, the change and the replace through a unique sibling file; the script's prune runs `./le commit approval clean`, which calls `PruneApprovals` (`837213e1fa`, 2026-11-17) | Does not change: the approval-file lock the 2026-10-25 row asked for already holds, so that row ended (a) and AC-8 owes nothing for the approval files |
| The verify failure index | `internal/le/verify/engine/artifacts.go`, `writeFailureIndex`, `artifactIndex` | Merges with the earlier index under an advisory lock, replaces each file atomically, and records the commit judged | Extends: AC-6 adds the tree id of a run over a snapshot. The lock and atomic write AC-8 asks for already hold here |
| Checkout fingerprint of the certificate | `internal/le/job/treehash.go`, `SnapshotTree`; `verify-freshness-scope.md`, "Certificate" | Records the whole-tree hash and a fingerprint of each dirty path of the live checkout, one definition shared by job admission and verification | Does not apply to a snapshot run: a snapshot has a git tree id and no dirty path, so its record carries the tree id. It stays the fingerprint of a run over the live checkout, and AC-7's admission share key is derived from it |
| Lab binary staging | `internal/le/interoplab/zebuild.go`, `StageBinaries`, `stageBinary`; `docs/architecture/testing/interop.md`, "The start probe" | Cross-compiles each lab binary with `go build` in the root its caller passes, which is the live checkout for every lab | Replaces the root with a snapshot (AC-1). The toolchain environment and the start probe are kept |
| Kernel cache key | `internal/appliance/cache.go`, `kernelCacheVariantFor`; `docs/architecture/appliance/build-artifacts.md`, "The runtime kernel the appliance image boots" | Hashes the profile fragments and manifests, the target's patches and the builder sources, and refuses a key it cannot compute | Extends: AC-7 exports that input set, so the nightly workflow's key and the other keys are derived from the builder's inputs, not listed by hand |
| Shared-index repair with a bounded lock wait | `internal/le/commit/script.go`, `renderSharedIndexRepair`; `committing.md`, "What the generated script contains" | After the commit lands, points the shared index at it, retrying for 30 seconds while a peer holds `.git/index.lock`, then prints the exact repair | Extends: the held lock of AC-11 already holds. What is missing is telling a lock no live process holds from a held one |
| Read-only git environments | `internal/le/gitenv/gitenv.go`, `ReadOnly`, `ReadOnlyPatch`, `ReadOnlyQuery`; `docs/architecture/core-design.md`, "Facts"; `docs/contributing/testing.md`, "The post-edit lint takes no index lock" | `ReadOnly` adds `GIT_OPTIONAL_LOCKS=0`, which stops `git status` refreshing the index. `ReadOnlyPatch` adds `diff.autoRefreshIndex=false` for a caller that reads `git diff`'s patch text (the post-edit lint's revgrep, `hookruntime/postwrite.go`). `ReadOnlyQuery` adds `maintenance.auto=false` and `gc.auto=0` for a hook's query | Extends (AC-11): the patch-text readers take `ReadOnlyPatch`; the name and count readers, which neither setting serves (core-design.md, "Facts"), take a third form beside them, a private copy of the index named by `GIT_INDEX_FILE`, which is the private-index mechanism commit create already uses (`snapshotIndexEntries`) |
| One shared Go build cache | `running-commands.md`, "A verify worktree shares that cache"; the launcher's `ensure_cache_link` | Every checkout and every verify worktree link `cache/` to one per-user target | Does not change: a materialised snapshot links the same cache and never gets its own (`spec-le-build-cache-cap`) |

## Design documents

Derived on 2026-11-29 by `./le spec design documents` from the directories of `## Subsystems changed`, and derived again on 2026-11-30 after C-1 was decided (c): `internal/le/repo/compiles` left the subsystems, so `docs/architecture/testing/tracked-build-gate.md` is no longer derived and its two rows were removed. AC-1 still contradicts three sections of that page (its opening paragraph, "Structural type checking and final linking", and "Why a commit-time refusal on this red deadlocked"), so the page keeps three rows added by hand below, the only rows here that are not derived, and their entries under "Documents departed from". The derivation expands each directory to every file under it, so most pages here are reached through a file this spec does not touch; those rows are `silent` and say which file reached them. That breadth is the derivation's own, and this spec does not change it.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Before you write code in a subsystem | the door every change reads | "Grep for the pattern that already exists before you design one" | agrees | The builder joins `prospectiveTree` and `export_commit`, both found by that search; no plugin, config or published API is touched |
| `ai/doors/le-tooling.md` | Who depends on it from outside | the door covering every `internal/le` directory named | "`./le commit create` stages only the named files" | agrees | A snapshot is HEAD plus the paths its caller names, the same vocabulary; the builder is one package under `internal/le` and registers no second command engine |
| `docs/contributing/committing.md` | The keywords | the `// Design:` page of `internal/le/commit/snapshot.go` | "blobs the script commits, not the shared index or unselected working-tree text." | agrees | AC-3 keeps every content gate on those blobs after the tree step moves to the builder |
| `docs/contributing/committing.md` | The keywords | the `// Design:` page of `internal/le/commit/prepare.go` | "No admission exists for a red. A red prevents a release, never a commit" | agrees | Commit create gains no refusal: a red found by any check refuses nothing, and by C-1, option (c), commit create runs no compile at all |
| `docs/contributing/committing.md` | After the script runs | the `// Design:` page of `internal/le/commit/prepare.go` | "GitHub CI runs it in the verify workflow on the pushed commit, and no session" | agrees | Thomas chose option (c) of C-1 on 2026-11-30: the committed-tree compile stays CI's on the pushed commit, and commit create compiles nothing |
| `docs/architecture/testing/verify-freshness-scope.md` | Structural stages | the `// Design:` page of `internal/le/commit/verification.go` | "No stage is marked structural any more." | agrees | No stage's red refuses a commit in this design: commit create gains no compile (C-1, option (c)), and AC-6 gives no gate a verdict to read from the failure index |
| `docs/architecture/testing/verify-freshness-scope.md` | Native stage execution | the `// Design:` page of `internal/le/verify/dispatch/dispatch.go` | "runs the stage as its own le process: on Linux the running image itself (`/proc/self/exe`)" | departs | AC-4: a run that judges a commit runs its stages with the le built from that commit's inputs, found by input key in `bin/builds/`. A stage is still its own process and still cannot change image mid-run |
| `docs/contributing/running-commands.md` | Launcher builds do not overwrite running binaries | the `// Design:` page of files under `internal/le/verify/dispatch`; the launcher's page | "differs from the newest build's, the call starts one detached build and still" | agrees | AC-5: the call still runs the newest build and waits for nothing, as the design approved on 2026-10-25 says; it gains one stderr line |
| `docs/contributing/running-commands.md` | Launcher builds do not overwrite running binaries | the launcher's page | "Builds follow HEAD, never the working tree. Each build records its input key:" | agrees | AC-4 writes no build into `bin/builds/`: the le of a judged commit or snapshot is built beside the tree it judges, so the dispatcher never hands it to a session. A build already in `bin/builds/` with the judged commit's key is only read |
| `docs/architecture/site-facts.md` | Facts | anchored to `internal/le/verify/engine/stages.go` | "The launcher records, beside each le it builds, the key of that build's inputs: the git object ids of `internal`, `cmd`, `pkg`, `api`, `vendor`, `go.mod`, `go.sum`, `feature-gates.txt` and `feature-tags` at the commit built, in the file `inputs` of the build's directory under `bin/builds/`. A commit that changes no input has its parent's key" | agrees | AC-4 rests on this verified fact: the le of a judged commit is recognised by comparing that commit's key with a build's `inputs` file |
| `docs/functional-tests.md` | Release Gate Coverage | anchored to `internal/le/verify/engine/artifacts.go` | "ends (`atomicWrite`), so a reader never meets a half-written one and the newest" | agrees | The verify-artifact half of AC-8 already holds by this statement, and AC-6 adds its field through the same write |
| `docs/architecture/testing/interop.md` | The start probe | the `// Design:` page of `internal/le/interoplab/zebuild.go` | "started with once, right after its build. `StageBinaries` runs it in a" | agrees | The probe still runs right after the build; only the tree the build reads changes (AC-1) |
| `docs/architecture/testing/test-health.md` | The floors | anchored to `internal/le/commit/prepare.go` | "The ratchet scans the WORKING TREE, so an inert test is caught by the" | departs | AC-1: a verify run judges a snapshot, so the ratchet inside it scans HEAD plus the named paths. An unnamed uncommitted test is outside the run, and the snapshot report lists it as left out |
| `docs/architecture/testing/tracked-build-gate.md` | The Tracked-Build Gate | not derived: added by hand because AC-1 contradicts the page's opening paragraph | "Every other build and test target in this repository compiles the WORKING TREE" | departs | AC-1: every build or gate that judges code (the labs, verify, discrimination, lint planning, the functional runs that build their binaries, the architecture-list check, and the site facts derivation) builds or reads a snapshot of HEAD plus the paths its caller names, so the sentence stops being true of them. The paragraph is rewritten to name that population and what still compiles the working tree (a session's own scoped test runs). The opening of "Detective, not preventive" (the gate is CI's on the pushed commit, its red refuses no commit, a commit-time run over a prospective tree was rejected) is unchanged, since the committed-tree compile stays CI's (C-1, option (c)); its subsection "Why a commit-time refusal on this red deadlocked" departs, in the row below |
| `docs/architecture/testing/tracked-build-gate.md` | Structural type checking and final linking | not derived: added by hand because AC-1 contradicts the section | "type-checks working-tree production" | departs | AC-1: staticcheck is a gate that judges code, so wherever it runs as one (a verify run, lint planning, or any other caller AC-1 covers), it type-checks the production and `_test.go` sources of the snapshot its caller judges, HEAD plus the paths that caller names. The sentence is rewritten to say so; the matrix, its six pieces, the deadlines and the cache mark are unchanged |
| `docs/architecture/testing/tracked-build-gate.md` | Why a commit-time refusal on this red deadlocked | not derived: added by hand because AC-1 contradicts the section | "Every other stage reads the working tree, so its red is cleared before the" | departs | AC-1: every other verify stage reads a snapshot of HEAD plus the paths its caller names, not the working tree, so its red is cleared by the named path or the commit that fixes it. The deadlock the section explains still holds, because this gate reads HEAD alone and no red refuses a commit; the sentence is rewritten to the snapshot and the conclusion kept |
| `docs/architecture/appliance/build-artifacts.md` | The runtime kernel the appliance image boots | the `// Design:` page of `internal/appliance/cache.go` | "The image's kernel package is assembled from the keyed cache entry, never from" | agrees | AC-7 keeps the keyed entry and exports the key's input set, so the nightly workflow keys its cache by the same inputs |
| `docs/architecture/testing/ci-workflows.md` | The Docker labs run on Ze's kernel | anchored to `internal/le/interoplab/lab.go`; the page of `.github/workflows` | "builds the entry on a miss with" | agrees | The workflow still restores the entry and builds on a miss; AC-7 changes where its key comes from |
| `docs/architecture/core-design.md` | Command engine and composition roots | the `// Design:` page of `internal/le/commit/actions.go` | "no second command engine for repository tooling" | agrees | Any new action (the key a workflow reads) registers through `leroot` like every le tool |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The row is about a configuration commit on VPP; this spec changes le tooling and no config verifier |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start" | agrees | No daemon start, reload or validate path is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall verifier or YANG annotation is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No selector, backend name or config is touched; labs keep the configs they have |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP code is touched; the lab checkers under `internal/le/interoplab/bgp` keep their expectations |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No policy chain or config form is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No engine step, plugin RPC or filter insertion is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "use standard last-write-wins folding" | agrees | No export chain folding is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No next-hop code or config load is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No route origination or forwarding path is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "is published through one queryable implied-filter seam" | agrees | No filter chain or `implied` display is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts." | agrees | The rule is about the daemon. A refusal by the `./le` launcher or by commit create would be tooling, and this design has neither: AC-5 adds a line, and commit create gains no compile or refusal (C-1, option (c)) |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start: ze starts, that feature stays off" | agrees | No daemon start or doctor finding is touched |
| `docs/contributing/spec-workflow.md` | Design decisions | decision of 2026-11-24 | "is not put back to him for approval" | agrees | The spec changes no approval route. The C-1 decision written into it on 2026-11-30 is Thomas's own answer to the question the spec put to him, so it is not put back to him, and the independent design judge judges the changed text |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-11-23 | "starts each declared external program in query mode, never its run loop" | agrees | No config parse path or plugin start is touched |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "checks only the kernel capabilities it actually requires" | agrees | AC-1 changes the tree a lab binary is built from. `Suite.KernelCapabilities` and the kernel check keep deciding what a suite needs |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "resolves next hops against directly connected networks" | agrees | No RIB or connected-route code is touched |
| `docs/architecture/appliance/self-update.md` | Design decisions | decision of 2026-11-28 | "The automatic update is for Linux only." | agrees | No update backend is touched; the kernel cache key is build-host tooling |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "updates it: it rewrites the boot partition and the two root slots" | agrees | No installer is touched |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-28 | "carries metadata checksums (`metadata_csum`)" | agrees | No formatter is touched |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "installs the A/B layout: a boot partition, two root slots and one shared persistent partition" | agrees | No installer layout is touched |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "An installer never reformats the persistent partition without telling the operator first." | agrees | No install command or option is touched |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | decision of 2026-11-23 | "it warns and still starts VPP" | agrees | No VPP start or resource check is touched |
| `docs/features/ai-first.md` | Shared Registrations | the `// Design:` page of `internal/le/commit/input.go` | - | silent | The page describes the shared command registrations; the spec adds no keyword to commit create and changes no registration |
| `docs/contributing/dependency-approval.md` | The commit gate | anchored to `internal/le/commit/dependencies.go` | - | silent | The dependency gate is not touched |
| `docs/contributing/rfc-implementation-guide.md` | The judge's approval lives in the commit | anchored to `internal/le/commit/rfcchange.go` | - | silent | The approval trailers and the approval files are not touched: the files' shared lock already holds (`withApprovalLedgerLock`, `837213e1fa`) |
| `docs/contributing/spec-workflow.md` | Spec status vocabulary | the `// Design:` page of `internal/le/commit/criteria_admission_test.go` | - | silent | No spec status or admission is touched |
| `docs/architecture/testing/runner-architecture.md` | Layers | the `// Design:` page of `internal/le/verify/dispatch/cancel_group_test.go` | - | silent | Stage cancellation and the functional runner are not touched |
| `docs/architecture/iface/logical-name-resolution.md` | The consumer side is a standing gate, not a one-time migration | anchored to `internal/le/verify/engine/run.go` | - | silent | The stage population is not changed |
| `docs/architecture/plugin/feature-gates.md` | Declaring a cross-gate coupling | anchored to `internal/le/verify/engine/stages.go` | - | silent | No gate or stage is added or removed |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | anchored to `internal/le/verify/engine/stages.go` | - | silent | No plugin registration is touched |
| `docs/architecture/testing/ci-format.md` | Syntax Overview | the `// Design:` page of `internal/le/verify/evidence/evidence.go` | - | silent | The `.ci` format is not touched; `dockerKernel` only changes the tree it stages ze from |
| `ai/rules/cli.md` | Directives | the `// Design:` page of `internal/le/verify/evidence/report.go` | - | silent | The evidence report shape is not touched, and AC-5 adds a launcher line, no launcher word or action |
| `docs/architecture/route-selection.md` | AIGP session policy | anchored to `internal/le/interoplab/bgp/check_aigp_source_cost.go` | - | silent | A lab checker this spec does not touch |
| `docs/architecture/ospf/ospf-4-component-config.md` | Traps | anchored to `internal/le/interoplab/bgp/check_extras.go` | - | silent | A lab checker this spec does not touch |
| `docs/architecture/ldp/mpls-ldp.md` | Decision: a failed session setup backs off on the Hello cadence | anchored to `internal/le/interoplab/bgp/check_ldp_backoff_clear.go` | - | silent | A lab checker this spec does not touch |
| `docs/architecture/bgp/structural-forwarding.md` | Forwarded routes and next-hop self | anchored to `internal/le/interoplab/bgp/check_nexthop_auto_ebgp.go` | - | silent | A lab checker this spec does not touch |
| `docs/guide/rpki.md` | Configuration | the `// Design:` page of `internal/le/interoplab/bgp/check_rpki_reload.go` | - | silent | A lab checker this spec does not touch |
| `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md` | Traps | anchored to `internal/le/interoplab/bgp/checkers.go` | - | silent | A lab checker this spec does not touch |
| `docs/architecture/bgp/egress-attribute-rules.md` | The two rules | the `// Design:` page of `internal/le/interoplab/bgp/register_med_ibgp_ordinary.go` | - | silent | A lab scenario registration this spec does not touch |
| `docs/contributing/preview-artifacts.md` | Preparing a Ze preview | the `// Design:` page of `internal/le/interoplab/image_save.go` | - | silent | Image saving is not touched |
| `docs/architecture/ike/ipsec-11-interop-eap.md` | Proof | anchored to `internal/le/interoplab/ipsec/checkers.go` | - | silent | A lab checker this spec does not touch; only the `ipsec` suite's staging call takes a snapshot |
| `docs/architecture/ike/ipsec-13-rekey-wire.md` | Proof | anchored to `internal/le/interoplab/ipsec/lifevolume.go` | - | silent | A lab checker this spec does not touch |
| `docs/architecture/testing/qemu-integration.md` | Interop labs need a QEMU path too | anchored to `internal/le/interoplab/ipsec/mobike.go` | - | silent | The QEMU path of a lab is not changed; the binary it copies in is built from a snapshot |
| `docs/architecture/ike/ipsec-14-responder.md` | Proof | anchored to `internal/le/interoplab/ipsec/unprotected_eap.go` | - | silent | A lab checker this spec does not touch |
| `docs/labs/l2tp-interop.md` | lcp-restart-timer-pppd | anchored to `internal/le/interoplab/l2tp/avprelay/lcprestart.go` | - | silent | A lab scenario this spec does not touch |
| `docs/labs/pppoe-interop.md` | pppoe-chap-only-pap-client | anchored to `internal/le/interoplab/pppoe/check_auth_allow.go` | - | silent | A lab scenario this spec does not touch |
| `docs/guide/migrating-from-vyos.md` | Where the VyOS side was read | the `// Design:` page of `internal/le/interoplab/topology/check_conversion.go` | - | silent | A lab checker this spec does not touch |
| `docs/architecture/traffic/followup-vpp-traffic.md` | Evidence | anchored to `internal/le/test/deployment/actions.go` | - | silent | The deployment proofs keep their evidence; only the tree their lab binaries are built from changes |
| `docs/guide/docker.md` | Persistence, updates and removal | anchored to `internal/le/test/deployment/compose.go` | - | silent | The compose proof is not touched |
| `docs/architecture/appliance/builder.md` | Appliance builder | anchored to `internal/le/test/deployment/gokrazyimage.go` | - | silent | The builder and its secrets are not touched; the runtime-kernel cache directory key of that file is AC-7, described on `build-artifacts.md` |
| `docs/architecture/appliance/kernel-profiles.md` | Runtime requirements | anchored to `internal/le/test/deployment/gokrazykernel.go` | - | silent | No kernel profile or requirement is changed |
| `ai/rules/platform-linux.md` | Directives | the `// Design:` page of `internal/le/test/deployment/l2tpdiag_linux_config.go` | - | silent | No Linux-only code is added; the snapshot builder is git and the Go toolchain |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Ownership and restart | anchored to `internal/le/test/deployment/vpp_srv6_probe_integration_linux_test.go` | - | silent | A VPP proof this spec does not touch |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | The mark: a VPP FIB source of fib-vpp's own | the `// Design:` page of `internal/le/test/deployment/vppevidencefib.go` | - | silent | A VPP proof this spec does not touch |
| `docs/architecture/traffic/fw-7-traffic-vpp.md` | A Ze restart with external VPP | anchored to `internal/le/test/deployment/vppevidencerun.go` | - | silent | A VPP proof this spec does not touch |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | Read-merge-write ACL bindings | anchored to `internal/le/test/deployment/vppevidencescenarios.go` | - | silent | A VPP proof this spec does not touch |
| `docs/guide/netlab.md` | What you need | the `// Design:` page of `internal/le/test/netlab/bootstrap_config_test.go` | - | silent | The netlab guide is not changed; its run builds its binaries from a snapshot |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Proving a boot, and three ways it lied | anchored to `internal/le/test/qemu/actions.go` | - | silent | No build pin or boot proof is changed |
| `docs/architecture/appliance/installer-initrd.md` | Traps | anchored to `internal/le/test/qemu/actions.go` | - | silent | The initrd and its cache key are not changed by this spec |
| `docs/architecture/appliance/iso-installer.md` | Evidence | anchored to `internal/le/test/qemu/actions.go` | - | silent | The installer evidence is not touched |
| `docs/architecture/vrrp/vrrp-first-hop-redundancy.md` | Interop evidence | anchored to `internal/le/test/qemu/actions.go` | - | silent | The VRRP lab is not touched |
| `docs/architecture/appliance/build-artifacts.md` | A test boots the cached kernel | anchored to `internal/le/test/qemu/appliance_kernel.go` and `internal/appliance/cache.go` | "entry through `CachedRuntimeKernelTree`, under the same key `RuntimeKernelTree`" | agrees | The section says a test reads the entry under the key the build writes, and its source anchors name `kernelCacheVariantFor`; it does not list the key's inputs, which "Free space before a Docker kernel build" does (the row below). AC-7 keeps one key for the test and the build, so the statement stands |
| `docs/architecture/appliance/ota-push.md` | Trap | anchored to `internal/le/test/qemu/install_ota.go` | - | silent | The push protocol is not touched |
| `docs/architecture/api/ipc_protocol.md` | Overview | the `// Design:` page of `internal/le/test/qemu/install_ota_ssh_streams_test.go` | - | silent | No IPC is touched |
| `docs/architecture/doctor-and-health-checks.md` | A dead label space is repaired, not reported | anchored to `internal/le/test/qemu/mplsboot.go` | - | silent | No doctor check is touched; the tooling adds no runtime dependency to ze |
| `docs/guide/benchmarking.md` | Filter throughput | anchored to `internal/le/perf/filter.go` | - | silent | No benchmark is changed; the bench's lab binaries are built from a snapshot |
| `docs/contributing/rfc-conformance-gates.md` | The artifacts | the `// Design:` page of `internal/le/rfc/annotation_traits_test.go` | - | silent | The record format and the gates' refusals are not changed; AC-9 changes where the break is applied |
| `docs/contributing/patching-the-standard-library.md` | Why Ze needs it | the `// Design:` page of `internal/le/rfc/discriminate_environment_test.go` | - | silent | The patched GOROOT is used as it is by every snapshot build |
| `docs/architecture/linux-limitations.md` | How an entry is written | anchored to `internal/le/rfc/linux_limit.go` | - | silent | The register is not touched |
| `ai/rules/protocol.md` | Directives | the `// Design:` page of `internal/le/rfc/skeletons/actions.go` | - | silent | No protocol code is touched |
| `docs/contributing/testing.md` | The post-edit lint takes no index lock | the `// Design:` page of files under `internal/le/go/lint` (`linuxselect.go` and the lint population tests); the section anchors `internal/le/gitenv/gitenv.go`, whose design page is `core-design.md` | "le's other `git status` queries under a deadline carry the" | agrees | AC-11 gives le's working-tree `git diff` reads the same guarantee: `ReadOnlyPatch` for a patch, and for the name and count forms a private copy of the index (`core-design.md`, "Facts"). The page gains those readers |
| `docs/architecture/core-design.md` | Facts | the `// Design:` page of `internal/le/gitenv/gitenv.go` | "`GIT_OPTIONAL_LOCKS=0` does not reach `git diff`: a `git diff HEAD` over a stat-dirty file still rewrites `.git/index`, taking `.git/index.lock`, with it set" | agrees | AC-11 rests on it: `gitenv.ReadOnly` alone, which the 2026-10-24 row proposed, cannot make a working-tree `git diff` lock-free |
| `docs/architecture/core-design.md` | Facts | the `// Design:` page of `internal/le/gitenv/gitenv.go` | "With `diff.autoRefreshIndex=false`, `git diff` takes no index lock, and a file whose content is unchanged carries no hunk in the patch text; `git diff --name-only` and `--name-status` then list a stat-only change as changed" | agrees | AC-11 gives the setting to patch-text readers only, and not to the name forms. The fact is unverified; AC-11's reader test measures it over a stat-dirty file, and a measurement either way leaves the private-index form correct |
| `docs/architecture/core-design.md` | Facts | the `// Design:` page of `internal/le/gitenv/gitenv.go` | "`git diff --numstat` under `diff.autoRefreshIndex=false` lists a stat-only change too, as a path with zero lines added and removed, since it reads the same unrefreshed stat entries as `--name-only`" | agrees | AC-11 puts the `--numstat` reader of `internal/le/commit` on the private-index form for this reason; the fact is unverified, and the private-index form does not depend on it |
| `docs/architecture/core-design.md` | Facts | the `// Design:` page of `internal/le/gitenv/gitenv.go` | "`GIT_INDEX_FILE` names the index git reads and writes in place of `.git/index`, so a `git diff` run with it naming a private copy refreshes and locks that copy and never `.git/index`" | agrees | This is AC-11's lock-free form for the name and count reads. It is unverified for `git diff`; `TestWorkingTreeDiffLeavesTheIndexUnwritten` is the measurement that settles it, and the row is corrected with its result |
| `docs/contributing/testing.md` | First-time setup | the `// Design:` page of `internal/le/go/lint/authored_test_scope_test.go` | - | silent | The setup steps are not changed |
| `docs/contributing/navigating-the-code.md` | Resolving a Go symbol | the `// Design:` page of `internal/le/hookruntime/budget_copies_test.go` | - | silent | No hook budget or symbol route is touched |
| `docs/contributing/ze-go-style.md` | Ze Go cheat sheet (write this on the first draft) | the `// Design:` page of `internal/le/hookruntime/panic.go` | - | silent | The style guide is followed, not changed |
| `docs/architecture/appliance/self-update.md` | Trap | anchored to `internal/le/hookruntime/writeedit.go` | - | silent | The write hook is not touched; only the derived-artifact rebuild of the Bash hook is |
| `docs/architecture/diagnostics/crash-capture.md` | The decisions | anchored to `internal/le/hookruntime/writeedit.go` | - | silent | The write hook is not touched |
| `docs/architecture/firewall/backend-command-dispatch.md` | Registration is explicit | anchored to `internal/le/hookruntime/writeedit.go` | - | silent | The write hook is not touched |
| `docs/architecture/plugin/show-enrichers.md` | The decisions | anchored to `internal/le/hookruntime/writeedit.go` | - | silent | The write hook is not touched |
| `docs/architecture/show-enricher.md` | Contract | anchored to `internal/le/hookruntime/writeedit.go` | - | silent | The write hook is not touched |
| `ai/doors/appliance.md` | Where it sits | the door covering `internal/appliance` | "`internal/appliance` is build-host tooling, not a component." | agrees | AC-7 exports the kernel key's input set from that build-host tooling; nothing that runs on a device and no field contract changes |
| `docs/architecture/appliance/remote-operations.md` | Remote fleet operations | anchored to `internal/appliance/cmd_config.go` | - | silent | Fleet operations are not touched |
| `docs/architecture/appliance/disaster-recovery.md` | Bastion disaster recovery | anchored to `internal/appliance/cmd_export.go` | - | silent | Export and recovery are not touched |
| `docs/architecture/appliance/on-device-installer.md` | What this work exists to prevent | anchored to `internal/appliance/diskverify.go` | - | silent | The installer is not touched |
| `docs/architecture/appliance/docker-host.md` | What the program does at boot | anchored to `internal/appliance/dockerhost/accounts.go` | - | silent | The docker-host program is not touched; the image that carries it is built from a snapshot in the lab |
| `docs/architecture/appliance/docker-host.md` | The pin file | anchored to `internal/le/setup/docker/host/pins.go` | "is the only home of the third-party" | agrees | AC-7 adds the static binaries' toolchain pin to that file, so it stays the only home of the versions and sums, and the static cache key covers the new pin as `ImageKey` covers the others |
| `docs/architecture/vpp-host-tuning.md` | VPP Host-Side Tuning | anchored to `internal/appliance/kernelargs.go` | - | silent | Kernel arguments are not touched |
| `docs/architecture/appliance/build-artifacts.md` | Free space before a Docker kernel build | the `// Design:` page of `internal/appliance/kernelbuilder/space.go` | "The key does not cover what each backend fetches from upstream, so the" | departs | The free-space check is not touched. The section also holds the kernel cache key's input table, the table of host-side channels that "reach the build with no guard", and the table of upstream inputs not in the key. AC-7 changes the last two: the base images are pinned by digest, the packages by version and the Alpine ISO checksum in the tree, all inside the key, and each unguarded channel becomes a declared input or is refused at the exec boundary, so the advice to remove a cache entry by hand after an edit to one goes too |
| `docs/architecture/appliance/command-provider.md` | Appliance as a removable command provider | anchored to `internal/appliance/register.go` | - | silent | The appliance registration is not touched |
| `docs/contributing/gh-pages.md` | GitHub Pages and Presentations | the `// Design:` page of files under `internal/le/site/terminaldemo` (`artifact.go` and its tests) | "Rebuild after a change to the renderer Dockerfile; a" | departs | AC-7: the renderer image tag is derived from the Dockerfile and the inputs it copies, so a Dockerfile change names a new tag, and the render refuses until that tag is built, as it refuses a changed peer pin today. Nobody has to remember to rebuild |
| `docs/contributing/terminal-demos.md` | 1. Load the configuration in sections, do not type it | the `// Design:` page of the scenario files under `internal/le/site/terminaldemo` | - | silent | No scenario is touched; the build command the page names stays |
| `docs/architecture/system-architecture.md` | Build personalities | anchored to `internal/le/test/functional/binaries.go` | - | silent | The personalities and their tags are not touched; AC-1 changes only the tree the functional binaries are built from |
| `docs/guide/config-editor.md` | Commit Confirmed | the `// Design:` page of `internal/le/site/terminaldemo/validate_commit_confirmed.go` | - | silent | A demo validator this spec does not touch |
| `docs/guide/bfd.md` | Observing state | the `// Design:` page of `internal/le/site/terminaldemo/validate_topic_bfd.go` | - | silent | A demo validator this spec does not touch |
| `docs/guide/ospf.md` | Operational Commands | the `// Design:` page of `internal/le/site/terminaldemo/validate_topic_ospf.go` | - | silent | A demo validator this spec does not touch |
| `docs/guide/traffic-usage.md` | Operational Command | the `// Design:` page of `internal/le/site/terminaldemo/validate_topic_traffic.go` | - | silent | A demo validator this spec does not touch |
| `docs/guide/vrrp.md` | Operating | the `// Design:` page of `internal/le/site/terminaldemo/validate_topic_vrrp.go` | - | silent | A demo validator this spec does not touch |
| `docs/architecture/site-facts.md` | The dirty-tree warning | the `// Design:` page of files under `internal/le/site/facts` | "a regeneration records another session's uncommitted edit in a committed file" | departs | AC-1: `update` derives from a snapshot of HEAD plus the paths its caller names, so another session's uncommitted edit never reaches the file. The warning stays, and names the dirty Go files the snapshot left out rather than the ones it read |
| `docs/architecture/site-facts.md` | Applying this to another generated file | the `// Design:` page of files under `internal/le/site/facts` | "Warn on a dirty tree before writing." | departs | AC-1: step 5 becomes "derive from a snapshot of HEAD plus the paths the caller names, and name the dirty files it left out", the pattern `update` follows after this spec |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
`./le commit create`, `./le verify current`, `worktree` and `changed`, `./le rfc record`, `./le test qemu docker-lab`, `./le test integration interop*`, and the `./le` launcher. `./le commit debt-clear` is retired (it answers that no commit owes a local verify), so it is no entry point.

### Transformation Path
1. The caller names the paths it owns (the same `file` vocabulary as `./le commit create`), or none for HEAD alone.
2. The snapshot builder seeds a private index from HEAD, adds those paths' current blobs, writes a tree, and wraps it in an unreferenced commit object. The result is a typed snapshot carrying the tree id.
3. The snapshot is materialised once per tree id under the shared scratch (worktree or archive), with the one shared Go build cache.
4. Builds and gates run inside it. Their artifacts are keyed by the tree id, or by the digest of the declared inputs the builder read from it.
5. `./le commit create` takes the tree of exactly what it will commit from the builder, and its content gates judge that tree (AC-3). It compiles nothing: the committed-tree compile stays CI's (C-1, option (c)).

### Boundaries Crossed
le to git (private index, object store, never the shared index or HEAD); le to the Go toolchain; le to Docker and QEMU (lab images); GitHub Actions cache keys.

### Integration Points
`snapshotIndexEntries` and the private-index script (`internal/le/commit`); the verify worktree lifecycle; the kernel builder's input set.

### Architectural Verification
- [ ] No build or gate that judges code receives the checkout root as its source
- [ ] Every artifact reuse compares a digest of its inputs, never an mtime
- [ ] Every shared mutable file is written under a lock with an atomic rename

## Risks & Assumptions

### Assumptions
| Id | Assumption | Evidence | If wrong |
|----|------------|----------|----------|
| A-1 | a private index plus `write-tree` never touches the shared index or HEAD | the commit script already does it on every commit | none known |
| A-3 | a line on stderr is enough to stop a reader trusting a run of the previous build | the 2026-11-28 journal row asks for "a stderr line naming the build run and the commit building, or a way to wait for it"; the launcher runs the newest build without waiting by an approved design (`spec-le-built-from-head`) | a reader who needs the new code still has to run the command again; AC-4 holds either way, because a gate that judges a commit runs that commit's le |
| A-5 | every reader of the failure index can be found | only the writer was read in this pass (`writeFailureIndex`); the readers are owed a source search at the design admission judgment | AC-6's reader half is restated against the readers found |

### Risks
| Id | Risk | Early signal | Mitigation |
|----|------|--------------|------------|
| R-1 | a session that forgets to name a path builds without it | a lab or gate verdict that differs from the same run over the checkout | the snapshot report lists the dirty and untracked paths it left out, on every run |
| R-2 | materialised snapshots fill the disk: each is a tree of 22,000 files | `./le scratch` reports growth under the snapshot scratch | one materialisation per tree id, shared by every caller, removed when its last user ends, and counted by `./le scratch clean` |
| R-4 | the le of a commit under test does not build, so its verify cannot start | the launcher's `.failed-<commit>.log` for that commit | the run refuses with that log's path; it never falls back to another le, which would be the silent substitution AC-4 removes |
| R-5 | two callers materialise the same tree id at once | two staging directories for one tree id | the builder takes the lock and renames into place, as the launcher's build store does |

## Blast Radius
`internal/le/commit`, `internal/le/verify`, `internal/le/interoplab`, `internal/le/test/qemu`, `internal/le/test/deployment`, `internal/le/rfc` (discrimination), `internal/le/job`, `internal/le/doc/ste` (read-only diffs), `internal/le/setup/docker/host` (static toolchain pin), `internal/le/hookruntime` (derived rebuild), `internal/appliance` (kernel cache key), the `le` launcher, `.github/workflows/qemu-nightly.yml`.

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|----|--------------|------|
| `./le help` run while the newest build's input key differs from HEAD's | -> | the launcher's dispatch tail (AC-5) | `TestLauncherSaysWhenItRunsABuildOlderThanHead`: one stderr line names the build run and the commit building |
| `./le test qemu docker-lab` with a peer's broken untracked `.go` file in the tree | -> | snapshot builder | the lab builds and runs; the peer file is not in the build |
| `./le verify worktree <sha>` | -> | stage binary from the commit | `TestStageExecutableIsTheCommitsLe`: the stages run the le whose input key is `<sha>`'s, and `bin/builds/` holds no new entry after the run |

## Acceptance Criteria

| AC | Condition | Observable |
|----|-----------|------------|
| AC-1 | a build or gate that judges code (labs, verify, discrimination, lint planning, the functional runs that build their binaries through `Prepare` and `buildCommands`), the architecture-list check (`./le repo arch-map check`), and the site facts derivation (`./le site facts update`) | runs on, or derives from, a snapshot; an unrelated dirty or untracked file in the checkout, or a directory left on disk that git does not track, cannot change its verdict or the file it writes. The snapshot report names the dirty and untracked paths it left out |
| AC-3 | the commit create gates (weakened, RFC, closure) after the tree step moves to the builder | still judge the blobs the script commits, not a second read of the working tree. This holds today through `prospectiveTree`; the criterion is that the extraction keeps it |
| AC-4 | `./le verify worktree <sha>`, `./le verify changed`, `./le rfc record` | run the le whose input key is that of the commit or snapshot they judge: a build in `bin/builds/` whose `inputs` equal that key is run where it stands, and otherwise the le is built beside the materialised tree, never into `bin/builds/`, so the dispatcher's choice for every other session is unchanged. A le that cannot be built refuses the run and names its build log, never another le |
| AC-5 | `./le <action>` while the newest build's input key differs from HEAD's (HEAD's build is still running, or was rejected) | never a silent run of older code: the call runs the newest build and waits for nothing, as the design approved on 2026-10-25 says, and writes one stderr line naming the build it runs and the commit whose build is pending or rejected. No launcher word is added. Permitted survivor: a call whose build matches HEAD's input key prints nothing |
| AC-6 | the verify failure index | names the commit it judged (holds today) and, for a run over a snapshot, the tree id; a reader given a missing, unparsable or other-tree index answers that it has no verdict for this tree, never that the tree is clean. No gate reads the index as a verdict, and none is added. The stale comment in `writeFailureIndex` naming a commit gate is corrected |
| AC-7 | the runtime-kernel cache key, the golangci-lint cache, the terminal-demo renderer image tag, job admission's share key, the docker-host static binaries' cache (`staticRecipe`, `staticBinaries`) | each is derived from the builder's declared input set (`kernelbuilder` files, ruleguard rules, the Dockerfile, every parameter, the toolchain); the nightly workflow takes its key from `./le`, not a hand list. The static binaries' compiler and musl come from a digest-pinned source (an image carrying them, or a pinned apk snapshot) recorded in `gokrazy/docker-host/binaries.json`, never Alpine's live repository, and their cache key covers that pin (the 2026-10-21 `staticRecipe` row). The runtime kernel's toolchain is in its key too: the `tools/kernel-builder` base images pinned by digest, the `apt` and `apk` packages by version, the Alpine ISO's checksum in the tree. Each host-side channel `build-artifacts.md` lists as reaching the build unguarded (the `runCommand` argv, `runWorkerBuild`'s environment, a `Request` slice changed through an alias, the arguments to `guestBuildCommand`, the body of `sshRun`, the serial-console bootstrap) is a declared input of the key or is refused at the exec boundary. The cache directory a deployment proof reads (`RuntimeKernelCacheDir`) is the entry the lookup serves, whichever backend built it (the 2026-10-14 row) |
| AC-8 | verify artifact paths and the failure index after AC-6 adds its field, the hook's derived-artifact rebuild | still write under a lock with an atomic rename; two concurrent writers never lose a row or a file. Both hold today; the criterion is that AC-1 and AC-6 keep them. `TestConcurrentRunsDoNotShareArtifactPaths`, the test that proves the paths apart, admits its two runs with distinct admission inputs, so it measures two runs and not one run attached to by a second asker (the 2026-09-19 row) |
| AC-9 | discrimination breaks the producer, for a tagged unit through `./le rfc record` and for an untagged test's red phase through the same route | in a snapshot; the shared index and working tree are untouched, and no agent has to apply a break to the shared tree by hand to prove an untagged test (the 2026-09-01 row) |
| AC-10 | every row in "Owned journal rows" | re-checked after the change, and each ends in exactly one of three ways, so none stays open under this spec at closure: (a) fixed, its journal row marked `fixed:` with the evidence; (b) where its cause is an unbuilt commit, closed as caught by CI's verify of the pushed commit, by Thomas's choice of C-1 (c), its journal row marked `fixed:` and citing that CI run; (c) moved into the owned journal rows table of the spec that will fix it, with the journal row's Spec cell repointed to that spec. Ending (b) is open only to an unbuilt-commit cause |
| AC-11 | the post-commit shared-index sync meets `.git/index.lock` that no live process holds (an empty file left by a killed git, seen twice on 2026-10-23) | the sync tells a dead lock from a held one, says which it found, and either repairs the index or prints the exact repair. The held half holds today: `renderSharedIndexRepair` retries once a second for 30 seconds and then prints the repair. The dead half is the work: today a dead lock is waited on for the 30 seconds and the printed repair says to run "once .git/index.lock is released", which never happens. The producers of such a lock are in it too (the 2026-10-24 row): every `git diff` le runs against the working tree takes no `.git/index.lock`, so a reader killed mid-refresh has none to leave behind, and it answers the same paths, counts and patch text as today. Those readers are the `git diff HEAD` reads of the `git` helper behind `job.SnapshotTree`, which runs under `gitTimeout`; the `--name-only` and `--name-status` reads of `gitLines` in `internal/le/doc/ste`; and the working-tree `--numstat` read of `internal/le/commit`. A patch-text read carries `gitenv.ReadOnlyPatch` (`diff.autoRefreshIndex=false`). The `--name-only`, `--name-status` and `--numstat` forms cannot take that setting, because with it a stat-only change is listed (`core-design.md`, "Facts", the `autoRefreshIndex` and `--numstat` rows). They run over a private copy of the index instead: `gitenv` copies `.git/index` to a file under `tmp/`, the read runs with `GIT_INDEX_FILE` naming that copy, so git's refresh writes and locks the copy and never `.git/index`, and the copy is removed after the read. The refresh still happens, so the paths and counts are today's. `gitenv.ReadOnly` alone, which the row proposed, does not reach `git diff` (`core-design.md`, "Facts", the `GIT_OPTIONAL_LOCKS` row) |
| AC-12 | the root `ze` launcher, when `bin/ze` exists (the 2026-09-12 `./ze --help` and 2026-08-12 dev workflow rows) | runs `bin/ze` only when the input key recorded beside it, the snapshot's tree id with the tag set and the target platform, matches HEAD's and this host's; otherwise it builds `bin/ze` again, from a snapshot of HEAD, into a staging file renamed into place, as the le launcher does. It never runs a `bin/ze` built for another platform or from another tree. Today the script runs any executable `bin/ze` ("This is an existence cache, not a freshness check") |

AC-2, a report-only compile of the packages a commit reaches, left the spec on 2026-11-30, when Thomas chose option (c) of C-1: the committed-tree compile stays CI's. The other criteria keep their numbers.

AC-8 is preservation only. The verify artifact paths are written by rename (`docs/functional-tests.md`, "Release Gate Coverage"), the failure index merges under its advisory lock (`writeFailureIndex`), and the derived rebuild runs under one lock with temporaries renamed into place (`docs/architecture/core-design.md`, "One lock per checkout"); AC-1 moves verify onto a snapshot and AC-6 adds a field to the index, and neither may lose that. AC-8 holds no approval-file work: the lock the 2026-10-25 row asked for already holds. `withApprovalLedgerLock` (`internal/le/rfc/approval_storage.go`) serializes `rfc.ApproveInto` and `rfc.PruneApprovals`, and the script's prune `renderApprovalPrune` runs `./le commit approval clean`, which calls `PruneApprovals` (`837213e1fa`, 2026-11-17; `docs/contributing/committing.md`, "The keywords"), so that row ended (a) and is listed under "Rows found already fixed". The tracked weakening ledger and its unlocked rewrite (`PruneLanded`) are gone too (`518a1e3b63`).

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Proves |
|------|------|--------|
| `TestSnapshotExcludesUnnamedDirtyFiles` | `internal/le/snapshot/snapshot_test.go` | AC-1 |
| `TestSnapshotNeverTouchesTheSharedIndex` | `internal/le/snapshot/snapshot_test.go` | AC-1, AC-9 |
| `TestGatesJudgeTheSnapshotBlobs` | `internal/le/commit/prepare_test.go` | AC-3 |
| `TestStageExecutableIsTheCommitsLe` | `internal/le/verify/dispatch/dispatch_test.go` | AC-4 |
| `TestFailureIndexNamesTheTreeItJudged` | `internal/le/verify/engine/artifacts_test.go` | AC-6, the writer |
| `TestFailureIndexReaderHasNoVerdictForAnotherTree` | beside the reader A-5 finds | AC-6, the reader |
| `TestLauncherSaysWhenItRunsABuildOlderThanHead` | beside the launcher's existing script tests | AC-5 |
| `TestSharedIndexRepairTellsADeadLockFromAHeldOne` | `internal/le/commit/script_test.go` | AC-11 |
| `TestWorkingTreeDiffLeavesTheIndexUnwritten` | beside each reader AC-11 names (`internal/le/job`, `internal/le/doc/ste`, `internal/le/commit`) | AC-11, the readers: over a stat-dirty file the index file is unchanged after the read, and the answer is the same as today's |
| `TestStaticCacheKeyCoversTheToolchainPin` | `internal/le/setup/docker/host` | AC-7: a changed toolchain pin gives a new static cache key, and the recipe installs no package from a repository the pin file does not name |

### Functional Tests

None planned. The one this table held, `test/ui/le-commit-reports-unbuilt-tree.ci`, proved AC-2, which left the spec with C-1, option (c).

## Subsystems changed
- `internal/le/snapshot` - new: the one snapshot builder (HEAD plus named paths as a git tree, materialised once per tree id), extracted from the prospective tree of `internal/le/commit`
- `internal/le/commit` - commit create takes its prospective tree from the builder; the dead `.git/index.lock` of AC-11, and its `--numstat` reads run read-only (AC-11)
- `internal/le/verify` - the stages run the le of the commit they judge (AC-4); a `current` run judges a snapshot and its failure index names that tree (AC-1, AC-6)
- `internal/le/interoplab` - lab binaries are built from a snapshot, never the checkout root (AC-1)
- `internal/le/test/deployment` - its callers hand the lab staging a snapshot (AC-1); the runtime-kernel cache directory key (AC-7)
- `internal/le/test/netlab` - its caller hands the lab staging a snapshot (AC-1)
- `internal/le/test/qemu` - the docker-lab host image is built from a snapshot (AC-1)
- `internal/le/perf` - the bench caller of the lab staging hands it a snapshot (AC-1)
- `internal/le/rfc` - discrimination breaks the producer in a snapshot (AC-9)
- `internal/le/go/lint` - lint planning reads a snapshot (AC-1); the golangci-lint cache key (AC-7)
- `internal/le/hookruntime` - the derived-artifact rebuild writes by atomic rename (AC-8)
- `internal/le/job` - the admission share key covers every parameter (AC-7); the tree hash's `git` reads run read-only (AC-11)
- `internal/le/doc/ste` - its `git diff` file lists run read-only (AC-11)
- `internal/le/gitenv` - the one lock-free form for a working-tree `git diff` that lists names or counts: the read runs over a private copy of the index (AC-11)
- `internal/le/test/functional` - `Prepare` and `buildCommands` build the functional binaries (`bin/ze` among them) from a snapshot, never the checkout root (AC-1)
- `internal/le/repo/archmap` - the architecture-list check counts what the snapshot tracks, never an empty directory left on disk (AC-1)
- `internal/le/site/facts` - `update` derives the site facts from a snapshot of HEAD plus the paths its caller names, never the working tree's content (AC-1)
- `internal/le/setup/docker/host` - the static binaries' toolchain comes from a digest-pinned source and their cache key covers it (AC-7)
- `internal/le/site/terminaldemo` - the renderer image tag is derived from its declared inputs (AC-7); it was listed as `internal/le/terminaldemo`, a directory that no longer exists
- `internal/appliance` - the kernel cache key's input set is exported for the nightly workflow (AC-7)
- `.github/workflows` - the nightly workflow takes its kernel cache key from `./le` (AC-7)

Each bullet is already the narrowest directory that holds its change. The derivation expands a directory to every file under it, so `internal/le/interoplab`, `internal/le/verify` and `internal/appliance`, whose changed files sit at their top level, bring the pages of their sub-packages with them; most Design documents rows are `silent` for that reason.

The `le` launcher is one script at the repository root, which is no subsystem directory: its change is the notice of AC-5, and its page is `docs/contributing/running-commands.md` (a row of Design documents below). The root `ze` launcher is a script beside it, in the same position: its change is the `bin/ze` key of AC-12, and no page documents it yet, so `running-commands.md` gains it.

### Integration Checklist
- [ ] Build helpers take a snapshot value, not a root string, so a build over the live tree does not compile
- [ ] One shared Go build cache for every snapshot

### Documentation Update Checklist (BLOCKING)
- [ ] `docs/contributing/committing.md` - the prospective tree comes from the snapshot builder (AC-3), and the shared-index repair tells a dead `.git/index.lock` from a held one (AC-11); "After the script runs" is unchanged, since the committed-tree compile stays CI's (C-1, option (c))
- [ ] `docs/architecture/testing/tracked-build-gate.md` - the opening paragraph names what compiles a snapshot (the labs, verify, discrimination, lint planning) and what still compiles the working tree; "Structural type checking and final linking" says staticcheck type-checks the snapshot a run judges; "Why a commit-time refusal on this red deadlocked" says every other stage reads that snapshot, and keeps its conclusion. The rest of "Detective, not preventive" is unchanged (C-1, option (c))
- [ ] `docs/architecture/appliance/docker-host.md` - "The pin file" names the static binaries' toolchain pin and the static cache key that covers it (AC-7)
- [ ] `docs/contributing/testing.md` - "The post-edit lint takes no index lock" names le's working-tree `git diff` reads beside its `git status` queries, and the setting or form each takes (AC-11)
- [ ] `docs/contributing/running-commands.md` - which le a gate runs; staleness by digest
- [ ] `docs/architecture/testing/verify-freshness-scope.md` - failure index carries its tree id
- [ ] `docs/architecture/appliance/build-artifacts.md` - kernel cache key derived from the builder's input set
- [ ] `docs/architecture/testing/interop.md` - labs build from a snapshot
- [ ] `docs/architecture/testing/test-health.md` - a red on a snapshot is attributable to that tree
- [ ] `docs/architecture/testing/ci-workflows.md` - where the nightly workflow's kernel cache key comes from
- [ ] `docs/architecture/appliance/build-artifacts.md`, "Free space before a Docker kernel build" - the upstream-input and unguarded-channel tables give way to the pinned toolchain and the guarded channels (AC-7)
- [ ] `docs/contributing/gh-pages.md` - the renderer image tag follows the Dockerfile (AC-7)
- [ ] `docs/architecture/site-facts.md`, "The dirty-tree warning" and "Applying this to another generated file" - `update` derives from a snapshot (AC-1)
- [ ] `docs/architecture/core-design.md`, "Facts" - each unverified row is corrected with the measurement AC-11's reader test takes
- [ ] `docs/contributing/running-commands.md` - the root `ze` launcher keys `bin/ze` (AC-12); no page documents that launcher today
- [ ] `docs/functional-tests.md`, "Release Gate Coverage" - No: its claim that a commit is gated on `tmp/ze-verify-full.json` was false at the producer and was corrected on 2026-11-30 (`99411e5bf7`)
- [ ] `docs/architecture/core-design.md` - No: "Command engine and composition roots" already says le builds follow HEAD, and the spec adds no second engine
- [ ] `docs/features/ai-first.md` - No: the page describes shared registrations, which the spec does not change

## Design presentation

### What changes

Builds and gates stop reading the shared checkout. One builder in `internal/le/snapshot` turns HEAD plus the paths a caller names into a git tree and materialises it once; it is the prospective tree commit create already builds and the commit export the launcher already makes, joined. Lab binaries, verify runs, lint planning and RFC discrimination build and judge that tree, so another session's half-written file cannot change their verdict. A run that judges a commit runs the le built from that commit. The launcher says when it runs a build older than HEAD. The kernel, lint, renderer and admission keys are derived from the inputs their builders read. Commit create refuses nothing new and compiles nothing: Thomas chose option (c) of C-1, so the committed-tree compile stays CI's.

### Before and after

1. A lab while a peer's file does not compile. Before: `./le test qemu docker-lab` fails in `go build` on a file another session is half way through editing, which the session running the lab never touched (the 2026-10-21 and 2026-10-23 rows). After: the lab builds from HEAD plus the paths the session named, runs, and prints the dirty paths it left out.
2. A command typed just after a commit. Before: `./le ai hooks unit` runs the previous build and reports drift against the old source, with no line saying so. After: stderr carries `le: running bin/builds/<time>-<sha> while the build of <commit> finishes; its answer is from the older code; run the command again once that build lands`.
3. A verify of an older commit. Before: `./le verify worktree <sha>` runs every stage with the le of HEAD. After: the stages run the le built from `<sha>`'s inputs.
4. A dead `.git/index.lock` after a commit lands. Before: the script waits 30 seconds and prints a repair to run "once .git/index.lock is released". After: it says the lock is held by no live process and prints the repair that removes it.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| A new snapshot builder written beside `prospectiveTree` and `export_commit` | Two producers of the same tree would disagree; both mechanisms exist and are extended (`ai/rules/no-layering.md`) |
| Copy the working tree for each build | A copy carries every peer's half-written file, which is the defect; a git tree is immutable and costs no copy until materialised |
| A worktree per session | The owner rule keeps sessions in one checkout; a snapshot is a build input, not a place to edit |
| A second store for the le of a commit under test | The launcher's `bin/builds/` is already keyed by a commit's inputs |
| The repo-wide compile inside commit create | It is a whole-tree check the machine cannot afford per commit; it stays CI's |
| A report-only compile of the packages a commit reaches, inside commit create (option (b) of C-1) | Thomas chose option (c) on 2026-11-30: the committed-tree compile stays CI's, as `docs/contributing/committing.md`, "After the script runs", says |

### Documents departed from

- `docs/architecture/testing/verify-freshness-scope.md`, "Native stage execution": "runs the stage as its own le process: on Linux the running image itself (`/proc/self/exe`)". After: a run that judges a commit starts its stages from the le built from that commit's inputs, and that image stays the same for the whole run.
- `docs/architecture/testing/test-health.md`, "The floors": "The ratchet scans the WORKING TREE, so an inert test is caught by the". After: inside a verify run the ratchet scans the snapshot the run judges, and an unnamed uncommitted test is listed as left out.
- `docs/architecture/testing/tracked-build-gate.md`, "The Tracked-Build Gate" (its opening paragraph), one of three Design documents rows added by hand, since the derivation no longer reaches the page: "Every other build and test target in this repository compiles the WORKING TREE". After: every build or gate that judges code (the labs, verify, discrimination, lint planning, the functional runs that build their binaries, the architecture-list check, the site facts derivation) builds or reads a snapshot, and the page names what still compiles the working tree (a session's own scoped test runs).
- `docs/architecture/appliance/build-artifacts.md`, "Free space before a Docker kernel build": "The key does not cover what each backend fetches from upstream, so the". After (AC-7): the base images are pinned by digest, the packages by version and the Alpine ISO checksum in the tree, and the key covers them; each host-side channel the section lists as unguarded is a declared input or is refused at the exec boundary, so neither table and no remove-by-hand advice remains.
- `docs/contributing/gh-pages.md`, "GitHub Pages and Presentations": "Rebuild after a change to the renderer Dockerfile; a". After (AC-7): the renderer image tag is derived from the Dockerfile and its inputs, so a Dockerfile change names a tag the render refuses until it is built.
- `docs/architecture/site-facts.md`, "The dirty-tree warning": "a regeneration records another session's uncommitted edit in a committed file". After (AC-1): `update` derives from a snapshot of HEAD plus the named paths, and the warning names the dirty files left out.
- `docs/architecture/site-facts.md`, "Applying this to another generated file": "Warn on a dirty tree before writing." After (AC-1): derive from a snapshot of HEAD plus the paths the caller names, and name the dirty files left out.
- `docs/architecture/testing/tracked-build-gate.md`, "Structural type checking and final linking": "type-checks working-tree production". Why: AC-1 puts staticcheck, a gate that judges code, on the snapshot a verify run or lint planning judges. After: staticcheck type-checks the production and `_test.go` sources of that snapshot, HEAD plus the paths its caller names.
- `docs/architecture/testing/tracked-build-gate.md`, "Why a commit-time refusal on this red deadlocked", inside "Detective, not preventive": "Every other stage reads the working tree, so its red is cleared before the". Why: AC-1 puts every other verify stage on a snapshot. After: every other stage reads a snapshot of HEAD plus the named paths, so its red is cleared by the path or commit that fixes it; this gate still reads HEAD alone, so the deadlock the section explains, and its end (no red refuses a commit), stand.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | What commit create does when the commit's own tree stops a package compiling (AC-2). Today it compiles nothing, and the owner rule says no gate refuses a commit for a red, "whether or not the commit caused it". The rule also lets stand a refusal "that judges what the commit itself adds", and `ai/rules/git-safety.md` already says the committed snapshot MUST include its dependencies | (b) recommended: compile the packages the commit reaches and report a break in the create answer, never refuse. It keeps the rule, costs a compile on every Go commit, and reverses the recorded rejection of a commit-time compile (`tracked-build-gate.md`), whose two reasons no longer apply. (c) no compile at commit create: the committed-tree compile stays CI's alone, and AC-2 leaves this spec. Not offered as a design: refusing the commit, the spec's original AC-2, would reverse the rule that no gate refuses a commit for a red, and only Thomas can reverse it | (c), Thomas, 2026-11-30, voice-transcribed: "c". The committed-tree compile stays CI's, as `docs/contributing/committing.md`, "After the script runs", already says, and the spec makes no departure from it. AC-2, its tests and its wiring row left the spec |

The spec stays one spec, implemented in four phases: the builder with labs, verify and discrimination (AC-1, AC-3, AC-4, AC-9); commit create and the read-only git readers (AC-11); artifact keys (AC-7); the launcher line and the index (AC-5, AC-6), keeping the locks AC-8 preserves. AC-10 closes it. What the launcher does while HEAD builds is not a choice: the design approved on 2026-10-25 answers it, and AC-5 only adds the line.

## Implementation Steps
1. Extract the private-index snapshot from `internal/le/commit` into `internal/le/snapshot`; give it a typed result.
2. Make the build helpers take the snapshot; move labs, verify, discrimination and lint planning onto it.
3. Move `./le commit create` onto the builder's tree and keep the source gates on its blobs (AC-3). Add no compile: C-1 was decided (c).
4. Run verify stages with the commit's own le; stamp and check the failure index's tree id.
5. Derive cache keys from declared inputs, the static binaries' and the kernel builders' pinned toolchains included (AC-7); keep the locks and atomic writes the shared files already have (AC-8); give the patch-text `git diff` readers `gitenv.ReadOnlyPatch` and the name and count readers the private-index form (AC-11); key `bin/ze` in the root `ze` launcher (AC-12).
6. Add the launcher's line for a build older than HEAD (AC-5); the input key already is the source digest.
7. Re-check every owned row.

### Failure Routing

No row is routed here. The one this table held routed a slow compile check in commit create, which C-1, option (c), removed; the routes for the remaining risks are in the Risks table.

## Design Insights
- The private index already proved the idea for commits: once the script committed only the blobs it named, five rows stopped. The same primitive, given to builds and gates, removes the rest.

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| HEAD plus named paths, as a git tree | copy the working tree; a worktree per session | a tree id is immutable and cheap; the owner rule forbids a worktree per session for development, and a snapshot is a build input, not a place to edit |
| no compile in commit create: the committed-tree compile stays CI's (C-1, decided (c) by Thomas on 2026-11-30) | a report-only compile of the packages the commit reaches (option (b)); a refusal, the spec's original AC-2 | Thomas chose (c). The owner rule that no gate refuses a commit for a red rules out a refusal, and `docs/contributing/committing.md`, "After the script runs", already leaves the committed-tree compile to CI on the pushed commit |
| keys from declared inputs | hand-listed key paths | the nightly key drifted from `kernelCacheVariantFor` exactly that way |

## Known Limitations
- The six open `key-omits-a-fact-the-builder-uses` rows, which the merged analysis assigned here as cache keys, are product defects (OSPF NSSA, GR helper, RR withdrawal, relay body cache, CLI diff, BFD session lookup); none is a build cache, so none is owned here.

## Owned journal rows

Walked row by row on 2026-11-30 against each journal row at HEAD. Every row that stays open under this spec names its ending in the last column: the criterion that fixes it, or (b) for an unbuilt-commit cause, which CI's verify of the pushed commit catches under C-1 (c). A row's `Spec` cell in the journal names the spec that found it, not an owner (`plan/journal/README.md`, "Owned rows"); where it named another spec as owner, the row was moved there. Rows that left the table are listed below it, under "Rows moved to another spec" and "Rows found already fixed". AC-10 re-checks every row at closure, and a row whose named criterion did not fix it is a red of that criterion, never a row left open.

| Class file | Date | Surface (short) | Ending |
|------------|------|-----------------|--------|
| concurrent-session-corruption.md | 2026-10-24 | `git diff` callers under a timeout outside `gitenv.ReadOnly` | AC-11: `job/treehash.go`'s `git diff HEAD`, `doc/ste`'s `gitLines` and `commit`'s `--numstat` read still run with no read-only form at HEAD |
| concurrent-session-corruption.md | 2026-10-23 | Generated post-commit shared-index sync, handover 20 | AC-11: the held lock is retried today; the dead lock is the criterion's work |
| concurrent-session-corruption.md | 2026-10-23 | ./le test qemu docker-lab, building the docker-host image over the live checkout | AC-1: the lab reads `go.mod` and its sources from the snapshot it starts from, so a peer's pin bump mid-run is outside it |
| concurrent-session-corruption.md | 2026-10-21 | stageBinaries (internal/le/interoplab/zebuild.go) in the docker-lab guest | AC-1 |
| concurrent-session-corruption.md | 2026-10-18 | ./le commit create gates, closureStem (internal/le/commit/prepare.go) | AC-3: `closureStemSelected` (`commit/review.go`) still answers from `workingTreeSides`, so the closure review is held to the snapshot blobs by the criterion |
| concurrent-session-corruption.md | 2026-10-05 | internal/le/go/lint/verifylint.go, Runner.plan | AC-1: lint planning reads one snapshot for every flavor |
| concurrent-session-corruption.md | 2026-09-06 | main at HEAD, over internal/component/ike/engine/fsm.go | (b): a commit carried a hunk whose producers stayed uncommitted |
| concurrent-session-corruption.md | 2026-09-06 | main at HEAD, over internal/le/interoplab/ipsec/checkers.go and test/interop-ipsec | (b): the same commit put a compile error and a fixture-less registration on `main` |
| concurrent-session-corruption.md | 2026-09-06 | `0e72b398f2` swept `cmd/ze/hub/` edits calling an uncommitted function | (b): a caller committed without its callee; moved here from "Rows found already fixed", which named only the carried hunk |
| concurrent-session-corruption.md | 2026-09-04 | ./le functional plugin over the shared checkout, and the three producers a peer held uncommitted | AC-1: a functional run builds its binaries from a snapshot, so a peer's uncommitted panic is outside it |
| concurrent-session-corruption.md | 2026-09-04 | main at HEAD, over internal/component/plugin/process/process.go and internal/core/diagnostic/codes.go | (b): a consumer committed without its producer, eleven hours uncompilable |
| concurrent-session-corruption.md | 2026-09-04 | `mustNameImportingProtocol` panic justified against a peer's uncommitted callers | AC-1: the guard was judged, and its 144 reds were produced, over intermediate states of the shared tree, which a snapshot run does not read |
| concurrent-session-corruption.md | 2026-09-03 | ./le repository tracked-build check over HEAD, host and installer flavors | (b) |
| concurrent-session-corruption.md | 2026-09-01 | internal/core/eap/eap.go, NewSession's default arm, during a hand-applied discrimination break | AC-9, widened to an untagged test's red phase |
| concurrent-session-corruption.md | 2026-08-31 | an incomplete signature change in internal/component/l2tp/ppp/lcp_options.go | AC-1: another session's builds and gates stop compiling a peer's mid-edit signature |
| concurrent-session-corruption.md | 2026-08-29 | internal/component/bgp/plugins/nlri/ls/types_descriptor.go, judged by ./le repository tracked-build check | (b) |
| concurrent-session-corruption.md | 2026-08-29 | internal/component/bgp/reactor, judged by a race run over the working tree | AC-1: `TestNoConfigFeedsSentUpdatesToAReceivedOnlyPlugin` walks every config of the tree it runs in, so inside verify it walks the snapshot. AC-10's re-check runs it and `TestRFC9552BGPLSAttributeWellFormedIsKept` over the HEAD snapshot |
| concurrent-session-corruption.md | 2026-08-29 | ./le verify deps alloc over internal/perf/allocgate.go ceilings | AC-1: the gate judges a snapshot, and AC-10's re-check runs it over HEAD's |
| concurrent-session-corruption.md | 2026-08-15 | shared checkout, uncommitted behaviour change | AC-1 |
| concurrent-session-corruption.md | 2026-08-17 | shared spec corpus | AC-1: `./le doc wiring` judges a snapshot, so a peer's half-written spec is outside it |
| concurrent-session-corruption.md | 2026-09-05 | check (internal/le/site/facts/staleness.go) against derive and warnUncommitted | AC-1, widened to the site facts derivation |
| concurrent-session-corruption.md | 2026-09-20 | ./le rfc discriminate-record ... route revert, and the SHARED git index | AC-9 |
| concurrent-session-corruption.md | 2026-10-11 | ./le test qemu docker-lab and the interop-ipsec ze cross-compile, both built from the live tree | AC-1 |
| stale-artifact-reused.md | 2026-11-28 | ./le dispatcher runs the previous build while HEAD's build stages, with no line saying so | AC-5 |
| stale-artifact-reused.md | 2026-10-17 | ./le test deployment docker-l2tp-ppp-test, shared bin/le | AC-5: le is built from HEAD by its input key (`le_input_key`); what remains is the silent run of an older build while HEAD's builds |
| stale-artifact-reused.md | 2026-10-14 | RuntimeKernelCacheDir (internal/le/test/deployment/gokrazyimage.go), the builder in the cache key | AC-7: the appliance lookup now serves either backend's entry (`build-artifacts.md`, `runtimeKernelBackends`); that the deployment proofs' `RuntimeKernelCacheDir` answers the served entry is not verified here, so the criterion names it |
| stale-artifact-reused.md | 2026-10-10 | kernelbuilder host-side files, the key's return guard | AC-7, widened to the unguarded channels |
| stale-artifact-reused.md | 2026-10-10 | The kernel cache key (kernelCacheVariantFor, internal/appliance/cache.go) and the two kernel toolchains | AC-7, widened to the kernel toolchains |
| stale-artifact-reused.md | 2026-10-10 | .github/workflows/qemu-nightly.yml kernel cache key | AC-7 |
| stale-artifact-reused.md | 2026-09-19 | ./le verify worktree and ./le commit debt-clear against bin/le | AC-4 |
| stale-artifact-reused.md | 2026-09-12 | RunAction (internal/le/verify/dispatch/dispatch.go), under ./le verify worktree | AC-4 |
| stale-artifact-reused.md | 2026-09-12 | ./ze --help, root ze launcher | AC-12 |
| stale-artifact-reused.md | 2026-09-04 | ./le launcher reading bin/le, over ./le integration interop-radius | AC-5: the existence cache is gone (`le_input_key`); the silent run of an older build while HEAD's builds is what remains |
| stale-artifact-reused.md | 2026-09-04 | ./le launcher reading bin/le, over ./le integration interop-ipsec | AC-5, as the row above |
| stale-artifact-reused.md | 2026-09-01 | ./le launcher, the bin/le existence cache (`long-help` read as a malformed catalog) | AC-5, as above |
| stale-artifact-reused.md | 2026-09-01 | ./le launcher, the bin/le existence cache (`closureStem` refused a correct commit) | AC-5, as above |
| stale-artifact-reused.md | 2026-08-31 | requireRendererImage (internal/le/site/terminaldemo/render.go), image tag from the manifest | AC-7 |
| stale-artifact-reused.md | 2026-09-02 | ./le launcher, the bin/le existence cache | AC-5, as above |
| stale-artifact-reused.md | 2026-08-12 | dev workflow | AC-12: the reproduction ran an eight-day-old `bin/ze` the launcher's existence cache kept |
| stale-artifact-reused.md | 2026-08-19 | job admission, parameterized make targets | AC-7 |
| stale-artifact-reused.md | 2026-08-19 | unit-test job admission | AC-7 |
| stale-artifact-reused.md | 2026-08-30 | ./le launcher, the bin/le existence cache | AC-5, as above |
| stale-artifact-reused.md | 2026-09-07 | golangci-lint result cache | AC-7 |
| gate-verdict-depends-on-the-machine.md | 2026-09-04 | ./le docvalid help-shape, and every ./le gate that reads an embedded YANG module | AC-5: an embedded module is a le input, keyed since `le_input_key`; the older build's silent run is what remains |
| gate-verdict-depends-on-the-machine.md | 2026-08-31 | ./le verify worktree, and every gate stage it runs | AC-4 |
| gate-verdict-depends-on-the-machine.md | 2026-10-14 | ./le repo arch-map check, run by test/ui/le-dev-tools-answers.ci | AC-1, widened to the architecture-list check |
| gate-verdict-depends-on-the-machine.md | 2026-10-21 | `staticRecipe` takes compiler and musl from Alpine's live repository | AC-7 |
| assertion-reads-state-the-scheduler-owns.md | 2026-09-19 | TestConcurrentRunsDoNotShareArtifactPaths (internal/le/verify) against the verify attach path | AC-8, widened to the test that proves it |
| tree-state-claim-published-unverified.md | 2026-09-12 | no gate builds `cmd/ze` from HEAD content | (b): CI's verify compiles HEAD and runs the functional suites over it, and the launcher's smoke test refuses a le build that does not start, so a commit like `bd11ff12af` is caught at push; at closure the row is marked `fixed:` citing that CI run |
| concurrent-rfc-gate-stale.md | 2026-08-15 | 15 next-hop fixtures red on another session's uncommitted `session_write.go` | AC-1 |

### Rows moved to another spec

| Class file | Date | Surface (short) | Receiving spec, and why |
|------------|------|-----------------|-------------------------|
| concurrent-session-corruption.md | 2026-08-19 | parallel editing subagents, one working tree | `plan/post-release/engineering/spec-parallel-agents-verify-a-tree-nobody-authored.md`, whose Task is this row's condition, the agent fan-out of one session; a snapshot bounds what a gate reads, not who wrote it |
| stale-artifact-reused.md | 2026-10-08 | stress-repro over bgp parse --draft, inner buildZe (internal/test/cli/cmd_bgp.go) | `plan/post-release/engineering/spec-stress-repro-refuses-a-stale-binary.md`: a stress-repro verdict over a binary that lacked the tree is that spec's subject |
| stale-artifact-reused.md | 2026-09-08 | bin/ze, the canonical binary every functional suite and ./le stress-repro reuse | the same spec, which the journal row's Fix cell already names as owner; its AC-1 now covers a binary built with another tag set |
| concurrent-session-corruption.md | 2026-09-06 | `./le session scratch ensure` returns the parent's directory | `spec-parallel-agents-verify-a-tree-nobody-authored.md`, moved on 2026-11-30 |
| concurrent-session-corruption.md | 2026-10-14 | `./le rfc approve` writes under a different namespace than `./le commit session` | `plan/post-release/engineering/spec-commit-carries-every-recorded-rfc-approval.md`, moved on 2026-11-30 |
| committed-tree-does-not-build.md | 2026-10-05 | the FreeBSD, DragonFly and WASI census | `plan/post-release/features/spec-bsd-family-interface-backend.md`, Phase 0, moved on 2026-11-30 |

Each moved row's journal `Spec` cell names its receiving spec. The endings recorded for the rows of the first pass follow.

- `concurrent-session-corruption.md`, 2026-10-24 (`git diff` callers outside `gitenv.ReadOnly`): open at HEAD. `job/treehash.go`'s `git` helper still runs `git diff HEAD` under `gitTimeout` with no read-only setting, and `doc/ste`'s `gitLines` and `commit`'s `filestat.go` run working-tree diffs with none (`commit/owed.go` no longer runs one). Its cause is a dead `.git/index.lock`, the subject of AC-11, so AC-11 was widened to fix it and the row ends (a) when AC-11 lands.
- `gate-verdict-depends-on-the-machine.md`, 2026-10-21 (`staticRecipe`): open at HEAD. `internal/le/setup/docker/host/static.go` still runs `apk add build-base ...` from Alpine's live repository, and `staticBinaries` keys the cache on the builder, the arch, the recipe and the sources, not the toolchain. It is an artifact reused without a key over all its inputs, which is this spec's design, so AC-7 was widened to fix it and the row ends (a) when AC-7 lands.
- `gate-verdict-depends-on-the-machine.md`, 2026-10-21 (stale patched-GOROOT key widens `le repo changed scope` to `./...`): ended (a) on 2026-11-30, listed under "Rows found already fixed".
- `concurrent-session-corruption.md`, 2026-10-25 (owner approval files): ended (a) on 2026-11-30, listed under "Rows found already fixed".
- `concurrent-session-corruption.md`, 2026-09-06 (`./le session scratch ensure` returns the parent's directory): open at HEAD. `session.Scratch` answers `lepath.ResolveSession`'s `<session-dir>/scratch`, keyed on the harness session alone, and `docs/contributing/running-commands.md` still says every agent of a session shares it. A per-agent scratch is not a snapshot or an artifact key, so it ended (c) on 2026-11-30: it moved to `plan/post-release/engineering/spec-parallel-agents-verify-a-tree-nobody-authored.md`, whose scope is editing agents of one session working over shared state, and the journal row's Spec cell names that spec.
- `concurrent-session-corruption.md`, 2026-10-14 (`./le rfc approve` writes under a different namespace than `./le commit session`): half fixed at HEAD. Since `8c64ad2d4a` (2026-11-04) `Create` keys approvals on the main thread's namespace (`lepath.SessionCommitSession`) when no `session` is named, which is where `./le rfc approve` writes; a `create` that names `session <ns>` still looks only under `<ns>`, which is the row's own case. That is an approval a commit does not find, not a snapshot, so it ended (c) on 2026-11-30: it moved to `plan/post-release/engineering/spec-commit-carries-every-recorded-rfc-approval.md`, amended with a criterion for it, and the journal row's Spec cell names that spec.
- `tree-state-claim-published-unverified.md`, 2026-09-12 (no gate builds `cmd/ze` from HEAD content) ends under (b). Its cause is an unbuilt commit. CI's verify of the pushed commit compiles HEAD and runs the functional suites over it, and the launcher's smoke test already refuses a le build that does not start, so a commit like `bd11ff12af` is caught at push. The window between the commit and its push is the one Thomas accepted with C-1 (c). At closure the row is marked `fixed:` and cites the CI run.
- `committed-tree-does-not-build.md`, 2026-10-05 (the FreeBSD, DragonFly and WASI census) is a platform-contract defect that no part of this design touches, so it ended under (c) on 2026-11-30: it moved to the owned journal rows table of `plan/post-release/features/spec-bsd-family-interface-backend.md`, whose Phase 0 was amended to own the non-Linux compile census, and the journal row's Spec cell names that spec. It is no longer listed above.

## Rows found already fixed

Every journal row below is marked `fixed:`. The 2026-09-23 RSVP row was marked by the commit that moved it here; the 2026-10-25 approval-file and 2026-10-21 patched-GOROOT rows on 2026-11-30 by the commit that moved them here; the rows from the 2026-11-30 walk by the commit that added them, with the evidence below, except the six whose journal rows already said `fixed:` and only left the owned table (2026-08-31 `closureStem`, 2026-08-28 `scratch.go`, 2026-08-29 detached worktree at `f3379e684`, 2026-10-10 `ensureFirmware`, 2026-09-13 `structuralGateReds`, 2026-09-21 derived-artifact rebuild).

| Class file | Date | Surface (short) | Evidence |
|------------|------|-----------------|----------|
| committed-tree-does-not-build.md | 2026-09-11 | rib test binary, bestprev_shard_test.go calling peerRIB.Insert | HEAD calls `peerRIB.Insert(fam, attrs, prefix)`, matching `(*PeerRIB).Insert` |
| committed-tree-does-not-build.md | 2026-09-11 | reactor_notify.go calling updateDelayEndOfRIB | HEAD declares `(*Peer).updateDelayEndOfRIB` in `update_delay.go` |
| committed-tree-does-not-build.md | 2026-09-11 | strictPeersWithoutEngine reading ps.BFD.Strict | HEAD declares `Strict bool` in `peer_settings.go` |
| committed-tree-does-not-build.md | 2026-09-11 | checkDependencyDrift, go.mod against dependencies.json | HEAD `website/data/dependencies.json` carries `github.com/prometheus/common` |
| committed-tree-does-not-build.md | 2026-09-16 | config test binary, warningsNaming calling Snapshot | HEAD `loader_test.go` reads `entries, err := ...Snapshot(...)` |
| committed-tree-does-not-build.md | 2026-09-22 | PPP manager_test.go duplicate declarations | HEAD has no duplicate `reg :=` / `pair :=` in one scope |
| committed-tree-does-not-build.md | 2026-09-23 | Frozen RSVP tests, native staticcheck matrix part 2/6 | Checked by the main session at HEAD `c6022a1d7d` on 2026-11-30: `frr_rfc4090_test.go` is no longer tracked (`d9e0b9595d` renamed the rsvpte test files), and `./le test unit pkg path ./internal/plugins/rsvpte/ vet` exits 0 |
| concurrent-session-corruption.md | 2026-09-04 | the commit script's concurrency guard (renderBlock) | replaced by a private index seeded from the parent (`a9f2207a38`) |
| concurrent-session-corruption.md | 2026-09-03 | the window between preparing and running a commit script | blobs are fixed at prepare by `snapshotIndexEntries` (`a9f2207a38`) |
| concurrent-session-corruption.md | 2026-09-04 | script.go renderBlock, the window inside the script | same private index (`a9f2207a38`) |
| concurrent-session-corruption.md | 2026-09-06 | 0e72b398f2 over internal/appliance kernelargs files | a commit now carries only its named paths (`a9f2207a38`) |
| concurrent-session-corruption.md | 2026-09-06 | `0e72b398f2` swept another agent's appliance isolcpus work (the journal row) | A commit carries only the blobs of its named paths, captured at prepare (`a9f2207a38`), and carrying another session's hunk in a named file is the designed behaviour: `ai/rules/git-safety.md`, "Concurrent edits MUST NOT make a file unavailable for your commit", commits the whole file and acknowledges the concurrent changes in the body, and `hunks` separates a genuinely separate change. The harm of the sibling row (a caller without its callee) is that row's (b) |
| concurrent-session-corruption.md | 2026-09-04 | `d0affb5e4`, `docs/plugin-development/metrics.md` | The same evidence as the isolcpus row: a named file is committed whole and the concurrent prose acknowledged, by `git-safety.md` |
| concurrent-session-corruption.md | 2026-09-04 | `367b0c359b` committed another session's `interop.md` and journal edits | The same evidence; the row's proposed closure check compared a spec's file list, and specs no longer name files (`ai/META-DECISIONS.md`, "How agents work") |
| concurrent-session-corruption.md | 2026-09-03 | the generated commit script's concurrency guard, blind to an unstaged edit of a named file | `a9f2207a38`: the script commits the blobs `snapshotIndexEntries` captured at prepare through a private index, never `git add -f` of the working tree at run time; a named file is committed whole by `git-safety.md` |
| concurrent-session-corruption.md | 2026-09-03 | `./le commit create`, the window between preparing a script and running it (journal row, previously listed here and as owned) | `a9f2207a38`: the blobs are fixed at prepare, and no commit sweeps the working tree, since every commit names its paths |
| concurrent-session-corruption.md | 2026-09-03 | doctor `codes.go` and `doctor.go`, the two central enumerations, lost uncommitted hunks | The check no longer lives in either file: `checkRIRDelegationSources` is registered by its own package (`internal/component/resolve/cmd/doctor_rir.go`, `Check: checkRIRDelegationSources`), so it is wired at HEAD. How the hunks vanished was not investigated when it happened, and its evidence is gone (`ai/META-DECISIONS.md`, "How agents work") |
| concurrent-session-corruption.md | 2026-08-29 | `./le commit create` under `ZE_REPO_ROOT`, a debt row written into published trees | No package writes `plan/verification-debt/` any more: the debt is derived (`internal/le/commit/owed.go`, `spec-verification-debt-derived`, closed 2026-10-23), and only the retired-path list (`internal/le/doc/check/retired.go`) and hook fixtures name the path. This open row was counted by the listing of the fixed detached-worktree row of that date |
| stale-artifact-reused.md | 2026-10-03 | `le_is_stale`, `committed_change_is_newer` (le, the launcher) | Neither function exists in `le`: builds follow HEAD by the git object ids of le's inputs (`le_input_key`, `spec-le-built-from-head`), so no mtime is compared |
| stale-artifact-reused.md | 2026-09-13 | `le_is_stale` and `committed_change_is_newer`, blind to a `.yang` edit | The same: `le_input_key` keys a build by the tree of `internal` and the other inputs, `.yang` and every embedded file included |
| stale-artifact-reused.md | 2026-08-31 | `le` (the wrapper script), reading `bin/le` | The row's own Fix cell found it no defect; since `spec-le-built-from-head` the shared le follows HEAD and never the working tree, by design (`running-commands.md`, "Builds follow HEAD, never the working tree"), and `--name` builds a session's own |
| stale-artifact-reused.md | 2026-10-02 | `resolveKernelPackage` / `kernelPackageProblems`, `tmp/kernel/pkg` reuse | `resolveKernelPackage` and the implicit `tmp/kernel/pkg` reuse are gone: `checkRuntimeKernelCache` (`internal/le/test/deployment/gokrazyimage.go`) judges the content-keyed `RuntimeKernelCacheDir` entry with `kernelPackageProblems` |
| stale-artifact-reused.md | 2026-09-12 | `nativeLEBinary`, every runner fixture that drives `bin/le` | `nativeLEBinary` (`internal/test/fixture/fixture.go`) resolves `le` on `PATH`, and the runner's `setupBinShims` (`internal/test/runner/runner.go`) links `le` on a child's `PATH` to `lePath`, the runner's own executable (`harness_exec.go`, `ownExecutable`), so a fixture drives the le that runs the suite |
| stale-artifact-reused.md | 2026-08-31 | `renderEngine` and `(*demoCatalog).assetRoot` disagree on the demo media root | One root: the renderer defaults to `<parent>/gh-pages/assets/demos` (`internal/le/site/terminaldemo/actions.go`), and `assetRoot` (`internal/le/site/demo.go`) answers `<output>/assets/demos`, whose output defaults to `<parent>/gh-pages` (`ResolvePaths`, `internal/le/site/paths.go`) |
| stale-artifact-reused.md | 2026-09-01 | `trackedAndUntrackedSourceFiles` and `assetRoot`, second occurrence | The same one root: the stamp and the bytes a page names now come from the same tree |
| stale-artifact-reused.md | 2026-08-21 | site generate stamps demo definition hashes, ignoring the exit | The `Makefile` recipe and `demos/terminal/render.py` are gone; the Go renderer writes `DefinitionSHA256` with the assets of the render that produced them (`internal/le/site/terminaldemo/render.go`), and no action stamps a digest without rendering |
| stale-artifact-reused.md | 2026-08-12 | ipsec interop PKI fixtures not regenerated | The Python test is retired; the Go lab (`internal/le/interoplab/ipsec`) reads its PEM files from `test/interop-ipsec/pki` and the scenarios' `pki` directories, all tracked (`git ls-files` lists them) |
| stale-artifact-reused.md | 2026-08-18 | verify freshness certificate stamped at the run's end | The certificate takes the tree at the start and again at the end, and records `treeMoved` when they differ (`internal/le/verify/engine/status.go`, the certificate writer; `run.go` takes the start) |
| tree-state-claim-published-unverified.md | 2026-09-06 | carrying a peer's hunk out of a shared file | `./le commit create ... hunks <path> <patch-file>` commits a selected hunk and judges HEAD plus that patch (`docs/contributing/committing.md`, "Committing some hunks of a shared file") |
| documentation-stranded-by-a-siblings-hunk.md | 2026-09-06 | `docs/functional-tests.md` `### ze-test dns` section | The section landed, renamed with the tool: `### le mock dns` in `docs/functional-tests.md`; `hunks` lands such a page beside a sibling's hunk now |
| documentation-stranded-by-a-siblings-hunk.md | 2026-09-06 | `command-reference.md` firewall domain-group section | `### show, update and clear firewall domain-group` is in `docs/guide/command-reference.md` at HEAD |
| documentation-stranded-by-a-siblings-hunk.md | 2026-09-09 | `command-reference.md` `### show plugin declarations` | `### show plugin declarations` is in `docs/guide/command-reference.md` at HEAD |
| concurrent-session-corruption.md | 2026-08-31 | `closureStem` (`internal/le/commit/review.go`) reading `plan/journal/<class>.md` | journal row already `fixed:`; it left the owned table |
| concurrent-session-corruption.md | 2026-08-28 | `internal/le/scratch/scratch.go`, judged by the tracked-build check | journal row already `fixed:`; it left the owned table |
| concurrent-session-corruption.md | 2026-08-29 | `internal/component/bgp/reactor`, judged by a detached worktree at `f3379e684` | journal row already `fixed:`; it left the owned table |
| stale-artifact-reused.md | 2026-10-10 | `ensureFirmware` (`internal/appliance/cmd_kernel.go`), i915 blobs | journal row already `fixed:` (`hardwareKMSFirmware` pins each blob by commit and SHA-256 in a `BuildSources` file); it left the owned table |
| stale-artifact-reused.md | 2026-09-13 | `structuralGateReds` (`internal/le/commit/verification.go`) | journal row already `fixed:`; the function no longer exists, and it left the owned table |
| check-mode-mutates-the-tree.md | 2026-09-21 | the `pretool-bash` derived-artifact rebuild | journal row already `fixed:`; AC-8 keeps that rebuild's lock and rename, and the row left the owned table |
| concurrent-session-corruption.md | 2026-08-31 | test/weakened.md, the same ledger a third time | the ledger is now per-agent shards under `test/weakened/` |
| concurrent-session-corruption.md | 2026-08-31 | the same two ledgers, one session later | same; `test/rfc-changed.md` no longer exists |
| concurrent-session-corruption.md | 2026-08-31 | test/rfc-changed.md and test/weakened.md, replace-per-commit | same |
| concurrent-session-corruption.md | 2026-08-25 | test/weakened.md and test/rfc-changed.md, per-commit ledgers | same |
| concurrent-session-corruption.md | 2026-10-25 | owner approval files: `rfc.ApproveInto` against the commit script's `renderApprovalPrune` | `837213e1fa` (2026-11-17): `withApprovalLedgerLock` (`internal/le/rfc/approval_storage.go`) holds one lock across the read, change and replace of `ApproveInto` and `PruneApprovals`, and `renderApprovalPrune` runs `./le commit approval clean`, which calls `PruneApprovals`; the journal row was marked `fixed:` on 2026-11-30 |
| gate-verdict-depends-on-the-machine.md | 2026-10-21 | stale patched-GOROOT cache key widens `le repo changed scope` to `./...` | Its cause is the next row of that journal, already `fixed:`: the stale key's `src/go.mod` link dangled, so `go list ./...` walked into its `goroot/src`. `803356e056` (2026-10-21) made `gen.DeadTree` judge that link, `build` drops a dead tree at its own key and rebuilds it, and `le scratch cache-clean` drops one at any key (`TestDropDeadTreeJudgesTheGoModLink`, `TestStdpatchBuildDropsATreeWhoseLinksDangle`, `TestPatchedTreesDropTheDeadAndKeepTheLive`); a tree is built in a staging directory and renamed into place only after `sameStdlib` checks it, so no build leaves a partial tree at a key; and since `f0493deda2` (2026-10-15) a QEMU guest writes its tree into a guest-only tmpfs, no longer into the host's `cache/stdpatch` over 9p with every link dangling there. The journal row was marked `fixed:` on 2026-11-30 |

## Checklist

### Goal Gates (MUST pass)
- [ ] Tests written
- [ ] Tests FAIL before the change
- [ ] Tests PASS after it
- [ ] `./le test unit` over `internal/le/snapshot`, `internal/le/commit`, `internal/le/verify/...`, `internal/le/test/weakened`, under `./le job run`
- [ ] GitHub CI's verify run over the pushed commits, cited as the whole-tree evidence; no agent runs `./le verify` (`ai/META-DECISIONS.md`, "Ze is pre-release")
