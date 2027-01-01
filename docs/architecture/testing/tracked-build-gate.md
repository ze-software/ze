# The Tracked-Build Gate

`./le repo compiles check` compiles what git holds. Every other build and
test target in this repository compiles the WORKING TREE, so a commit that
lands a consumer while its producer stays uncommitted passes every gate and
breaks HEAD for everyone else.

<!-- source: internal/le/repo/compiles/actions.go -- Answer -->

On 2026-08-04 four commits broke the retired tracked-build path in one day.
The current replacement, `./le repo compiles check`, compiles the
committed population and catches that class.

## Structural type checking and final linking

<!-- source: internal/le/go/staticcheck/actions.go -- Answer -->

`./le go staticcheck check` type-checks working-tree production
and `_test.go` sources. It derives N+2 rows from the N unique manifest features:
distro all-on, bare core, and one row for each omitted feature.
The matrix covers those direct omissions. It makes no guarantee for arbitrary
combinations with multiple omitted features.

Those N+2 rows are what the target judges when it is typed on its own. Inside a
verify run it judges only the rows the change set can move, keeping the distro
all-on and bare-core rows always: `docs/architecture/testing/verify-freshness-scope.md`.

Git ignores the Go that is generated from YANG, and the rows compile packages
that import it. In a working tree that does not hold it, or holds it from other
sources, the gate refuses with code 2 and names the command that generates it
(`./le yang glue update`), before it compiles or judges a row. CI generates it
before its first stage.
<!-- source: internal/le/go/staticcheck/actions.go -- runCheck -->
<!-- source: internal/le/yang/glue/compiled_manifest.go -- CheckDaemonYANGInputs -->

### One matrix, six pieces

A verify run does not judge those rows in one stage. `check part <index> of
<count>` judges the rows dealt to one piece, and the stage population runs six
pieces (`staticcheckParts`, `internal/le/verify/engine/stages.go`). CI deals the
stage list to its shards round robin, so the six pieces run on six different
shards. Every piece runs on every verify, so the whole matrix is still judged.

The deal is round robin over the DERIVED rows (`Matrix.Part`), never an
assignment written by hand, so a feature gate added to `feature-gates.txt` lands
in one piece for free. Each piece names the rows it judged in its own log, which
is the only log a reader of one shard has. Typing
`./le go staticcheck check` with no part judges every row, as before.

One Staticcheck run is bounded at 90 seconds for each row it judges
(`deadlinePerRow`, `internal/le/go/staticcheck/judge.go`), so a 7-row
piece gets 10m30s and an undivided 38-row run gets 57m. The flat 25 minutes this
replaces bounded the whole matrix: CI run 33450825487 measured 23m36s inside it
and most other runs exceeded it, which reported a slow gate as an unjudgeable
one. `ZE_STATICCHECK_DEADLINE` still names an absolute bound for a run of any
size.

The per-row bound holds only over a cache that already answers the packages
every row shares. A run that starts from an empty cache (`CacheCold`) analyses
that shared closure once, whatever its row count: the 38-row measurement
amortized it, and a 6-row CI piece pays it alone, so every piece of verify run
41071626530 exceeded its 9m0s or 10m30s bound on a fresh runner. A cold run is
therefore bounded at no less than `deadlineCold`, 85 minutes. It was 59m, two
and a half times that 23m36s whole-matrix measurement, until a piece came to
cost more than the whole matrix had: the pieces of the verify runs of 17 and 18
December 2026 that reached a verdict took 43 to 67 minutes, the compile below
included, and piece 2 of run 50208795881 was killed at 59m, which reported a
slow run as an unjudgeable one.

A cache is warm only when the last run over it reached a verdict, not when it
merely holds entries. Staticcheck writes each package's result as it finishes
it, so a run killed at its deadline leaves a partial cache behind. CI restores
the cache the previous run saved (`.github/workflows/verify.yml`), and while one
entry was enough to call a cache warm, every shard of verify runs 41289750811
and 41295105997 restored the partial cache a killed run had left, was bounded
at 90 seconds a row, and was killed again. `Judge` therefore removes a mark
file (`judgedMarker`) from the cache before Staticcheck starts and writes it
back only when Staticcheck exits with a verdict, clean or failing, and
`CacheCold` answers cold whenever the mark is absent. A run killed at the
per-row bound leaves the next run the cold floor, which lets it finish and mark
the cache.

The mark also names what its verdict covered: a `Scope`, the digest of the Go
inputs of the checkout (the inputs `le go lint run` declares,
`job.InputHash`) and of the rows the run judged. `CacheCold` answers warm only
when the mark holds the scope of the run about to start. A mark without that
was read as warm by the next push: verify run 41356999610 at 3819ae5430 marked
every piece, run 41379939815 at 8653bf598c restored those caches over a tree
whose commits had moved packages most of the module imports, and every piece
exceeded its 9m0s or 10m30s bound, so the run after it got the cold floor again
and one verify in two failed. In CI every push is a new scope and gets the cold
floor; a rerun of the same commit, or a second local run over unchanged Go
source, keeps the per-row bound.
<!-- source: internal/le/go/staticcheck/judge.go -- CacheCold, judgedMarker, Scope, ScopeOf -->

The deadline measures the type check, not the cache. Staticcheck trims its
cache when it closes, after the verdict exists, at most once a day, and it
records the trim only when the trim ends. Over the shared `~/.cache/staticcheck`
one trim took 120 seconds on 2026-09-24, so the run was killed with its verdict
in hand and every later run started the same trim again. The gate therefore runs
Staticcheck with `STATICCHECK_CACHE` set to `cache/staticcheck-matrix` in the
checkout (`CacheDir`), whatever the caller's environment names. Only the matrix
fills that cache, so its trim walks a bounded population.
<!-- source: internal/le/go/staticcheck/judge.go -- CacheDir -->

Staticcheck loads each row with `go list -export -test -deps`, which compiles
every package of the module and its test variants into the Go build cache. The
gate's environment carries `-trimpath` in `GOFLAGS` (`judgeEnvironment` appends
`gotoolchain.TrimpathGoFlags`, the one declaration every le-driven Go command
gets through `Toolchain.Environment`), for the reason the tracked build passes it: without it each compile action ID carries
the package's absolute directory, and every verify run extracts the tree into a
fresh one, so every run compiled the whole module cold. On 2026-10-16 the
all-features row alone measured 495.7s cold (2157s of CPU) against 11.3s warm,
and pieces 1 and 6 exceeded their 10m30s and 9m bounds. A compile error names
the same tree-relative file with or without the flag.
<!-- source: internal/le/go/staticcheck/judge.go -- judgeEnvironment -->

The flag makes a fresh tree reuse the cache; it cannot help after a change to a
package most of the module imports, which gives every dependent a new action ID.
The per-row bound was sized against a whole-matrix run that shared one compile
over 38 rows, and the first piece of a cut run paid that compile alone: piece 1
exceeded 10m30s at 9858e07c8e, after a change to `internal/component/config`.
So before the Staticcheck deadline starts, the gate compiles the widest row of
the piece, the one with the most feature tags, with the `go list` arguments
Staticcheck's own load passes, in the same environment (`warmBuildCache`). The
rows differ only by tags, so that row compiles nearly every package the others
load; one row and not seven, because a warm load still hashes the whole module
(about 26s a row on 2026-10-16). The compile has its own 45-minute bound
(`compileDeadline`), and the per-row deadline then measures the type check. The
bound was 30 minutes until ten of the 42 pieces of seven verify runs reached it,
on rows that compiled and reached their verdict in other runs. A compile that
fails is left to Staticcheck, which repeats the load and reports the failure as
its verdict.
<!-- source: internal/le/go/staticcheck/judge.go -- warmBuildCache -->

Staticcheck stops after package and test-variant type checking.
`./le repo compiles check` supplies committed-tree final-link proof for
the configurations in `buildMatrix`, not for every shipped build flavor. Keep
both stages live because they judge different populations and compiler boundaries.
<!-- source: internal/le/repo/compiles/matrix.go -- buildMatrix -->

## Extraction

The tree is extracted with `git archive`, not `git worktree add --detach`.
`git archive` writes nothing into `.git/`, so a killed run leaves no worktree
registration to prune in a checkout that several sessions share.

One helper package does it for every le tool: `export.Commit` in
`internal/le/repo/export` streams `git archive` into `tar -x` inside a
directory the caller created, serialized across concurrent commits by
`cache/export.lock` so overlapping sessions do not contend on filesystem
metadata locks at the same time. `export.CommitBuildInputs` exports only the
build and lint inputs (omitting non-Go trees such as `standards/`, `plan/`,
`docs/`, `website/`, `third_party/`, and non-Go fixtures under `test/`,
`demos/`, `deploy/`) for this gate and the scoped commit compile/lint.
`export.CommitExcluding` omits named top-level entries for callers such as the
RFC gaps gate that do not read `vendor/`. `./le repo bootstraps` and
`./le weekly report` call `export.Commit`, after `objects.Resolve` has turned
the revision into a full commit id.
The helper refuses a directory that is not empty, because `tar -x` never
removes a file the commit deleted. It also refuses a revision that starts
with `-`, which git would read as an option. After a failed export the
directory may hold a partial tree, and the caller that made it removes it.
<!-- source: internal/le/repo/export/export.go -- Commit, CommitBuildInputs, CommitExcluding, emptyDirectory -->
<!-- source: internal/le/repo/export/vendor_cache.go -- resolveVendorSymlink, ensureCachedVendor, acquireExportLock -->
<!-- source: internal/le/repo/objects/objects.go -- Resolve -->
<!-- source: internal/le/repo/bootstraps/tracked.go -- Run -->
<!-- source: internal/le/repo/compiles/repositorytrackedbuild.go -- Run -->

The same package compiles an exported tree's own le. `export.BuildLe` runs
the `./cmd/ze` compile inside the tree with the tree's own
`DaemonBuildTags(tree, "ze_le")`, appending `GOFLAGS=-mod=vendor -trimpath` and
`CGO_ENABLED=0` to the inherited environment. It sets no `GOROOT`: the child
inherits the patched standard library that le's root handler activated before
dispatch (`docs/contributing/patching-the-standard-library.md`), without which
Ze does not compile. `./le repo bootstraps` builds through it, and so does a
tool that needs the answer a past commit's own le gives, such as the RFC
figures of `./le weekly report`.
<!-- source: internal/le/repo/export/build.go -- BuildLe -->
<!-- source: internal/le/repo/bootstraps/tracked.go -- buildAndList -->

`-trimpath` is load-bearing, not hygiene. Without it the compile action ID
carries the absolute source directory, so every fresh scratch path is a full
rebuild (measured 36s, then 36s again). With it the shared build cache is
reused across scratch paths: 36s once, then 5.7s.

The built-in YANG glue (each generated `compiled.go` and `register.go`, such as
`internal/component/config/yang/coreyang` and every plugin's `yang/`) is
generated and untracked, while tracked code imports it, so `git archive` leaves
out packages the tree needs. Before the first flavor, `Run` calls
`export.PrepareCompiledYANG`, which runs the commit's own generator
(`go run ./internal/le/yang/glue/gen ensure`) in the extracted tree, for the
host, with the flavors' isolation (`-trimpath`, `-buildvcs=false`, no go env file, no
workspace). `export.BuildLe` calls the same helper. A commit from before the
cache producer (`internal/le/yang/glue/cache.go`) tracks its generated files
and is left alone. A generator that refuses leaves no flavor compiled, so the
run answers 2 and quotes the generator's reason. Before this, every flavor of
verify run 47314763648 failed with "cannot find module providing package"
for the generated packages.
<!-- source: internal/le/repo/export/build.go -- PrepareCompiledYANG -->
<!-- source: internal/le/repo/compiles/repositorytrackedbuild.go -- Run -->

`vendor/` must be present in the extracted tree. When the commit's `vendor`
tree matches a clean `HEAD` working-tree `vendor/` directory, `export.Commit`
(and the launcher's `export_commit`) symlinks `dest/vendor` to `repo/vendor`
instead of archiving and extracting vendored sources (`os.RemoveAll` unlinks
the symlink without touching `repo/vendor`). Whenever `vendor/` differs from
`HEAD` or has uncommitted or untracked changes (checked with
`--no-optional-locks` and `--untracked-files=normal` after verifying
`cat-file -t` is `tree`), and `repo/cache` exists, `export` materializes
`commit:vendor` once under `cache/export-vendor/<vendor-tree-sha>` (keyed by
git's immutable tree object ID, published atomically by rename, bounded to the
four most recently used trees) and symlinks `dest/vendor` there so dirty
working-tree vendor edits never force repeated ~132 MB extractions or leak into
an export. When `repo/cache` does not exist or caching fails, `vendor/` is
extracted from the commit's archive directly. If another session atomically
replaces `repo/vendor` mid-build via `./le setup install`, a symlinked
`dest/vendor` follows the new directory. The commit package's index extraction
intentionally omits `vendor/`, so that helper cannot serve this gate: a tree
without `vendor/` does not build.

The parent must drain `git archive`'s stdout pipe. If `tar` dies early, the
still-open read end gives the writer no EPIPE and `git archive` blocks forever
on a full pipe.

## Flavors and why each names a file

The build-tag flavors in `buildMatrix` are compiled, at about 45s warm against a
25-minute `./le verify current`. `ze_core ze_ssh` is dropped as a
near-duplicate of `distro`. Each flavor builds `./...`
rather than its own main package: it costs 1.8s more and type-checks every
package the tag set selects, not only the ones a binary imports.
<!-- source: internal/le/repo/compiles/matrix.go -- buildMatrix, buildPackages -->

Each flavor names a tag-gated FILE its own tags select. Two weaker forms were
tried first and both were inert:

- **A package anchor.** `cmd/ze/main.go` carries no build constraint, so
  `go list ./cmd/ze` succeeds even under a bogus tag. The anchor-package check
  was inert for five of the six flavors, and the package-count floor could not
  cover it either, because a bogus tag set still selected 636 of 637 packages.
- **The exit code alone.** `go build ./...` EXITS 0 over a pattern that matched
  nothing buildable. `cmd/ze-installer` is `//go:build linux && ze_installer`,
  so the installer flavor compiled zero packages on a macOS host and the gate
  printed a pass. The fix is arithmetic: each flavor names an anchor package
  that `go list` must resolve, and the run counts the selected packages against
  a floor.

`go build -o <dir> ./...` refuses a pattern that matches no main package, so
`-o` is dropped entirely. With a wildcard, `go build` compiles and discards.

## Detective, not preventive

The gate judges what git already holds, so the commit that breaks HEAD is
caught by the next run, not by itself. That run is the release check GitHub
CI runs on a pushed commit: the gate is a repo-wide compile, which no session
starts on its own initiative, so a commit that carried Go owes only the scoped
tests of the packages it reaches (`ai/rules/precommit-verify.md`). Its red refuses no commit: a red prevents a release, never a commit
(`ai/META-DECISIONS.md`, "Ze is pre-release"), so the commit that lands the
missing producer clears it, and the release check owes it green.

Running this whole-tree gate during `./le commit create` was rejected, and it
still does not run there. One generated script can hold several commit blocks,
and an overlay of a later block's paths onto HEAD omits an earlier block's
producer, which produces a false red. A scoped compile runs there since
2026-12-06 and answers that reason and the next section's ("The scoped compile
at commit time", below).

### Why a commit-time refusal on this red deadlocked

Every other stage reads the working tree, so its red is cleared before the
next commit. This one reads HEAD, so its red is cleared BY the next commit, the
one landing the missing producer. When the commit gate refused for a red, it
refused exactly that commit, and a dedicated `broken-head-fix` admission had to
let it through. The gate and the admission are both gone: no red refuses a
commit.

### The scoped compile at commit time

`./le commit create` compiles the packages a commit's Go files reach, in an
export of the tree the commit produces, and refuses the commit when one of
them compiled before it and does not after it (`JudgeChange`, called by the
commit gate `compileRefusal`). It was added after commit ce33b20113 carried
reactor test files that called a signature whose production half stayed
uncommitted: HEAD did not compile those test packages, and six Staticcheck
pieces and three nightlies went red (verify run 47505024609).

It answers the two reasons a commit-time compile was rejected before:

- **The multi-block overlay.** The tree it exports is the commit gate's
  prospective tree, built from HEAD, the earlier blocks of the same script in
  order, then this block's snapshots, hunks and removals. An earlier block's
  producer is in it.
- **The deadlock.** It never refuses a red. A package that fails after the
  commit is compiled again as the commit finds it, in the same export, cache
  and environment, and only one that compiled there is the commit's break. A
  package already broken is reported and the commit is prepared, so the commit
  that lands a missing producer is never the one refused. A run that cannot
  answer refuses nothing either.

It is scoped where this gate is whole: the changed packages and their direct
importers, each with its tests, one tag set (`ze_core` plus every gate tag),
the host's operating system, nothing linked. So it does not replace this gate,
which compiles every package in every flavor on the pushed commit. What it
reports and what it misses is in `docs/contributing/committing.md`, "What the
command refuses".

The export serves the commit's lint too. A caller that sets `Change.Inspect`
is handed the export, put back to the tree the commit produces under the
caller's context, after a verdict of `ChangeCompiles` or `ChangeNotJudged`
(including a compile deadline timeout, once export and YANG glue succeeded) and
before the export is removed, so `create` lints the lines the commit adds
without a second export. A caller with no compile to share, the lint of a
`no-compile` commit or of the range a push publishes, gets the same
build-inputs export, generated YANG glue included, from `InspectTree`
(`docs/contributing/committing.md`, "The lint report").
<!-- source: internal/le/repo/compiles/change.go -- JudgeChange, splitFailing -->
<!-- source: internal/le/repo/compiles/change.go -- Change, InspectTree -->
<!-- source: internal/le/commit/compilegate.go -- compileRefusal -->
<!-- source: internal/le/commit/snapshot.go -- prospectiveTree -->

## Failure diagnostics and selftest deadlines

`Build` keeps both the execution error and the compiler output. A failed
process that writes nothing still names `go build` and its error; an expired
context also names the deadline. The build and its package/anchor queries
disable persisted Go settings, ambient `GOFLAGS`, and enclosing workspaces.
They retain the shared build cache and the launcher's toolchain selection.
`goEnv` appends its overrides to `os.Environ()` and scrubs no `GOROOT`,
`GOTOOLCHAIN` or `PATH`, and `GOENV=off` disables only the go env file, never
an environment variable. The patched GOROOT that le's root handler sets in its
own process (`GOROOT`, `GOTOOLCHAIN=local`, its `bin` first on `PATH`) therefore
reaches the tracked build by inheritance, so the archived tree compiles against
the same standard library as every other le build
(`docs/contributing/patching-the-standard-library.md`).
<!-- source: internal/le/repo/compiles/repositorytrackedbuild.go -- Build, goEnv -->

All three Go commands set `-trimpath` and `-buildvcs=false` via `goEnv`. `-trimpath`
drops the scratch export directory from every compile action ID so
`PrepareCompiledYANG`, `JudgeChange`, `InspectTree` and `Build` reuse the shared
build cache across fresh export paths. An archived tree has no `.git`
directory, but it is extracted beneath a checkout that does. Without this flag,
Go can scan that enclosing checkout to stamp its VCS metadata, including during
the package-count and anchor-file queries. That state is not part of the commit
being judged. `Run` reports the resolved commit separately; the flag removes
metadata discovery, not compilation, final linking or either vacuity guard.
<!-- source: internal/le/repo/compiles/repositorytrackedbuild.go -- Run, goEnv, Build, flavorPackages, anchorGoFiles -->

The selftest gives fixture setup and each case a separate one-minute bound.
A preceding build cannot exhaust the context of a later `HEAD` query, and
a timed-out negative probe cannot count as proof that a guard rejected its
intended input. The fixture creates a real commit in an isolated repository,
without inherited Git repository paths, indexes, injected configuration or
commit hooks. The build cases still invoke `Build`, including final linking
and the selected anchor-file checks.
<!-- source: internal/le/repo/compiles/selftest.go -- Selftest, WriteFixture, runSelftestCase, selftestGitEnv -->

The enclosing-VCS regression runs the same selftest cases beneath a real Git
repository with a corrupt index. Its control proves Git status worked before
corruption and fails afterward. The coherent build must still pass, and the
negative cases must still name their intended guard failures. A separate
committed-tree regression requires an unresolved symbol to fail at final linking
even when the working tree holds its fix.
<!-- source: internal/le/repo/compiles/build_errors_test.go -- TestBuildIgnoresBrokenEnclosingVCS, TestBuildLinksTheCommittedTree -->

## Limits

- `_test.go` files are outside the gate forever, because `go build` never
  compiles them. A test file committed without its fixture producer stays
  invisible here. The scoped compile at commit time compiles the test files of
  the packages a commit reaches, so it refuses that shape when the commit
  introduces it.
- Adding a binary flavor outside `internal/le/repo/compiles/matrix.go` does not
  extend the gate. `TestEveryFlavorNamesATagGatedAnchorFile` requires each
  shipped row to name the tag-gated file it exists to compile.
- `REV=<commit-ish> ./le repo compiles check` judges a past commit,
  so a break found later remains bisectable.

## Two shell and tooling traps

`git cat-file -e <sha>:<absent path>` exits 128, the same code it uses for a
corrupt repository. Treating 128 as a real failure and 1 as "absent" breaks
every green case. `git ls-tree --name-only` exits 0 and prints nothing for an
absent path, which is the distinction the guard needs.

`go run <prog>` collapses every nonzero exit of the program into its own exit
1, so a test cannot tell "the commit does not build" from "the gate could not
judge". The tests compile the checker and execute the binary.
