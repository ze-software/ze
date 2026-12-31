# Spec: reachability-from-ze-main

| Field | Value |
|-------|-------|
| Status | design |
| Scope | tooling |
| Priority | P3 |
| Subsystem | evidence |
| Release reason | Engineering: a development check that keeps new production code from landing unreached. It changes no shipped behavior, so `ai/META-DECISIONS.md` ("Goal and scope", release scope) files it under `plan/post-release/` |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-09 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Renamed on 2026-12-09 from `spec-unused-code-hidden-behind-exported-symbols.md`
(skeleton, 2026-08-10). The skeleton's subject is still here, under "Work
inherited from the skeleton"; the check below answers it more widely.

## Task

**The problem.** A production function can be written, unit-tested and
committed while nothing `ze` runs ever calls it. Its tests pass, so the work
reads as done, and the feature it implements does not work. Thomas's
2026-12-09 reachability audit ("Work moved from the audit page" below)
measured it on Ze with the Go `deadcode` tool: about 1,520 functions reached
only by tests, 75 reached by nothing, and fifteen product defects behind them
(IS-IS transport loggers never set, BMP's per-peer A flag ignored, built-in
authz profiles the guide promises and the daemon does not have).

**Why the existing checks missed it.** The two wiring checks judge exported
symbols by whole-word text search, and the `unused` linter counts a call from
a `_test.go` file as a use and skips exported declarations. None of them asks
the question that matters: does the program reach this function from `main`?

**The goal.** A new production function that no shipped program reaches is
found when it is added, before the next session builds on it:

1. `le arch reachability check` judges the functions a change range adds by
   whole-program reachability (RTA, the `deadcode` command of
   `golang.org/x/tools`) from the shipped `main` packages, and names each one
   nothing reaches.
2. `le arch reachability report` lists the standing backlog in two classes:
   reached only by tests, reached by nothing. It replaces the hand recipe in
   the handover.
3. `le arch reachability why function <name>` prints the call path from
   `main` that reaches a function.
4. At commit time, where a whole-program run is too heavy, one type-checked
   check judges the functions, methods, package variables and struct fields
   the commit adds by their non-test references, and runs on every
   `./le commit create` and in `./le repo check`. It is the check
   `plan/release/fixes/spec-wire-or-delete-unreached-code.md` designed, absorbed
   here (C-1), and it replaces the two lexical wiring checks, `checkWiring` and
   `checkCrossPackageWiring`, which are deleted when it lands.
5. In CI, `arch reachability check` is a stage of full verification, so every
   push range is judged.

**The skeleton's subject, re-judged.** The skeleton asked for the dead code
`unused` cannot see because an export protects it, and depended on
`spec-fixit-unexport-package-private-symbols.md` to remove the exports first.
RTA judges exported and unexported functions alike, so that dependency drops
for the reachability half: `Depends` is `-`. The skeleton's `unparam` rows are
a different question (a parameter every caller fills the same way), which RTA
does not answer; see "Work inherited from the skeleton".

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - the platform constraints every change keeps
  → Constraint: `pkg/` is the public API that code outside the repository imports, so a `pkg/` function with no caller in this tree is not dead; the check exempts `pkg/` by path, the one place that fact is already declared
  → Constraint: a compile tag is a boundary; a file outside every shipped build is not linked, so the check judges only files the shipped tag union compiles
- [ ] `ai/doors/le-tooling.md` - le's composition and boundaries
  → Constraint: the package sits at the path its command name predicts, so `le arch reachability` lives in `internal/le/arch/reachability` (`TestEveryCommandIsFoundAtThePathItsNamePredicts`)
  → Constraint: a tool is one package that calls `leroot.Register` and `leroot.RegisterActions` from `init()`, plus one blank import in `internal/le/register.go`
  → Constraint: a shipped `ze` never links `internal/le` (`TestNormalZeLinksNoInternalLe`), so `internal/le` is outside the population a shipped-program run sees, by construction
- [ ] `ai/META-DECISIONS-SITUATIONAL.md`, "Developer tooling"
  → Constraint: `le help`, completion and `le help ai` show every new command, keyword and value; a word le accepts that help does not show is a defect
- [ ] `ai/META-DECISIONS.md`, "Ze is pre-release"
  → Decision: a red prevents a release, never a commit, and a refusal that judges what the commit itself adds stands; the CI stage's red is release debt, the commit-time check refuses only the commit's own additions
  → Constraint: no agent runs `./le verify`; full verification is GitHub CI's job on a pushed commit, so the whole-program stage lives there
- [ ] `ai/rules/no-layering.md`
  → Constraint: the commit-time tier and the CI tier answer one question at two costs; neither is a fallback for the other, and the spec says what each one owns (Key Design Decisions)
  → Constraint: the type-checked commit check replaces `checkWiring` and `checkCrossPackageWiring`; both are deleted first and the new check is built after, and neither survives beside it (C-1)
- [ ] `ai/rules/user-facing-errors.md`
  → Constraint: every finding says what is wrong, why, and the exact command that fixes it
- [ ] `ai/rules/cli.md`
  → Constraint: keyword before value, so the function name follows the keyword `function`

**Key insights:**
- The question is reachability from `main`, not "has a reference". Only a call graph answers it; text search and `unused` both count a test as a caller.
- One whole-program RTA run over the shipped build of `./cmd/ze` takes about 18 s and 4.4 GB, measured by the main session on 2026-12-09: too heavy for every commit on a shared machine, light enough for a CI runner.
- The commit-time tier type-checks the commit's packages and the packages that refer to what it adds, never the whole program; the CI tier is authoritative for reachability from `main`.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/doc/wiring/wiring.go` - `checkWiring`: for every exported symbol a change adds under `internal/` or `cmd/` (judged against the last pushed commit), a whole-word line search over non-test files under `internal/`, `cmd/` and `pkg/`; exempts `wiringAllowlist` entries, `*ForTest` names, `testonly.Packages` exports, and a pure relocation (symbols of a deleted file re-added elsewhere). Unexported symbols are not judged at all
- [ ] `internal/le/doc/wiring/docwiring.go` - `const name = "doc wiring"`; `checkWiring` runs only inside `./le doc wiring`
- [ ] `internal/le/doc/wiring/docverify.go` - `docVerifyStages`, the `./le doc check all` gate: thirteen documentation stages, none of them the wiring check
- [ ] `internal/le/doc/wiring/allowlist.go` - `wiringAllowlist`, the reviewed exceptions keyed by path and name, each with its reason
- [ ] `internal/le/repo/wiring.go`, `internal/le/repo/repository.go` - `checkCrossPackageWiring`, run by `./le repo check`: an exported symbol in a changed file with no caller outside its own package
- [ ] `internal/le/arch/testonly/testonly.go` - `Packages`, the declared test-only helper packages, and `Owner`
- [ ] `internal/le/commit/changecheck/changecheck.go`, `internal/le/commit/changechecks.go` - the seam `./le commit create` runs: each check registers from its own `init()` and judges only what the commit adds (`Before` and `After` sides)
- [ ] `internal/le/arch/compoundguard/register.go` - the shape this area copies: an `arch` area with `check` and `report` verbs, registered as a change check too
- [ ] `internal/le/verify/engine/stages.go` - `fullStages`, `fastStages` (full minus three named stages), `changedStages` (an explicit list); `doc wiring` and `verify deps/vulnerability` are full and fast stages
- [ ] `internal/le/repo/changed/anchor.go`, `internal/le/repo/changed/lines.go` - `ResolveAnchor` and `upstreamBase`: the change range starts at merge-base(HEAD, upstream)
- [ ] `.github/workflows/verify.yml` - the "Anchor the change set at the push or pull request base" step points that anchor at the push's previous tip or the PR base, so a change-set gate in CI judges what the push brought; the tool-install step installs golangci-lint, staticcheck and govulncheck from `vendor/`
- [ ] `.github/workflows/govulncheck.yml` - govulncheck's own daily workflow, beside its full-verification stage
- [ ] `tools.go` - the tool pins `go mod vendor` keeps; `golang.org/x/tools/cmd/goimports` and `gopls` are pinned, `deadcode` is not
- [ ] `go.mod` - `golang.org/x/tools v0.52.0`
- [ ] the vendored `golang.org/x/tools` tree - its `go/callgraph` holds `cha` and `vta`, not `rta`; its `cmd` holds only `goimports`. `go/ssa`, `go/ssa/ssautil`, `go/packages`, `internal/typesinternal` and `golang.org/x/telemetry` are vendored already
- [ ] the `deadcode` command of `golang.org/x/tools` v0.52.0, read in the module cache (it is not vendored) - flags `-test`, `-tags`, `-filter`, `-generated`, `-whylive`, `-json`; JSON records carry package path, function name, position (file, line, column), `Generated` and `Marker`; functions in generated files are omitted unless `-generated` is set; marker interface methods are omitted
- [ ] `internal/le/setup/tools.go`, `internal/le/setup/install.go` - the tool table (`govulncheckTarget`, built from `vendor/` like gopls and staticcheck)
- [ ] `internal/le/heavytool/heavytool.go` - `tools`, the declared deny list of external heavy programs the subagent hook and `le exec` read
- [ ] `internal/le/le/root/heavy.go` - `RegisterHeavy`, how an le action declares itself heavy work
- [ ] `.golangci.yml` - `unused` and `unparam` enabled; its `run:` section sets no `tests` key, so test files are analysed and a test call counts as a use
- [ ] `plan/release/fixes/spec-wire-or-delete-unreached-code.md` - designs one type-checked check replacing both wiring checks; its Disposition (2026-12-07) re-cuts the check half to `plan/post-release/engineering/`, and since 2026-12-09 that check lives in this spec (C-1)
- [ ] `plan/journal/unwired-feature.md` - the unwired features found by hand so far

**Behavior to preserve:**
- Every finding the two lexical checks make on a real defect is still made: an added exported symbol with no non-test reference (`checkWiring`), and an exported symbol with no non-test caller outside its own package (`checkCrossPackageWiring`, which `spec-fixit-unexport-package-private-symbols.md` classifies with), now from type information. The `doc wiring` full-verification stage keeps its identity; `./le repo check` keeps reporting the second finding.
- `checkWiring`'s relocation exemption, `*ForTest` and test-only exemptions keep their meaning, and every reviewed `wiringAllowlist` entry stays exempt, as an exemption declared on its symbol.
- `fastStages` and `changedStages` keep their populations: the new stage joins neither.
- The audit recipe stays in "How the audit was run" below until `report` is built.

**Behavior to change:**
- `checkWiring` (with `allowlist.go`) and `checkCrossPackageWiring` are deleted; one type-checked check replaces both, judges added functions, methods, package variables and struct fields, and runs at `./le commit create` through the change-check seam and in `./le repo check`.
- A reviewed exemption is declared on the symbol it exempts, with the reason naming the reach, rather than in a central list.
- A new le area `arch reachability` with `check`, `report` and `why`.
- A new full-verification stage `arch reachability/check`.
- `deadcode` becomes a vendored, installed and heavy-declared tool.

## Existing Mechanisms (MANDATORY)

Found from `ai/doors/le-tooling.md`, `ai/doors/system.md`, the verify stage
list and the two wiring checks' headers, re-read at the source on 2026-12-09.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Added-symbol wiring check | `internal/le/doc/wiring/wiring.go` `checkWiring`, run by `./le doc wiring` and the `doc wiring` full stage | Exported symbols a change adds under `internal/` or `cmd/` need a non-test whole-word reference under `internal/`, `cmd/` or `pkg/`; does not run at commit | Replaces it (C-1, `ai/rules/no-layering.md`): deleted first, then the type-checked check is built. Its relocation, `*ForTest` and test-only exemptions carry over; its finding is made from type information, so a same-named token on another receiver no longer counts as a reference |
| Reviewed wiring exceptions | `internal/le/doc/wiring/allowlist.go` `wiringAllowlist` | Path-and-name exemptions, each with its reason | Replaces it: each entry becomes an exemption declared on its symbol, with its reason; `allowlist.go` is deleted with `checkWiring`, and both tiers read the declared exemptions |
| Cross-package wiring check | `internal/le/repo/wiring.go` `checkCrossPackageWiring`, run by `./le repo check` | An exported symbol in a changed file with no caller outside its package, by whole-word search with seven bounded exemptions | Replaces it (C-1): deleted with `checkWiring`. The type-checked check answers its question from the same reference set (a non-test reference, grouped by the package it sits in), so `./le repo check` keeps the finding `spec-fixit-unexport-package-private-symbols.md` classifies with |
| Test-only package declaration | `internal/le/arch/testonly/testonly.go` `Packages`, `Owner` | Declares the helper packages only tests and le may import | Extends: the reachability check reads it, so a function in a declared test-only package is not judged, and the fix it prints for a test-only helper is "move it to a `_test.go` file or a declared test-only package" |
| Change-check seam | `internal/le/commit/changecheck` `Register`, run by `changeCheckRefusal` | Runs every registered check over the commit `./le commit create` prepares; a check judges only what the commit adds | Extends: the type-checked check registers here, as `arch compound-guard` and `arch refuse-by-default` do |
| Arch area with check and report | `internal/le/arch/compoundguard`, `internal/le/arch/enumeration`: `check` judges the change range, `report` the tree | The pattern for a change-set gate whose tree backlog is a report | Extends the pattern: `arch reachability` copies its verbs and its range |
| Change range anchor | `internal/le/repo/changed/anchor.go` `ResolveAnchor`; `.github/workflows/verify.yml`, "Anchor the change set at the push or pull request base" | merge-base(HEAD, upstream) locally; the push's previous tip or the PR base in CI | Extends: `check` reads the same anchor, so in CI it judges the push range |
| Verify stage population | `internal/le/verify/engine/stages.go` `fullStages`, `fastStages`, `changedStages` | The ordered stages of `./le verify` and the CI shards | Extends: one stage in `fullStages`; `fastStages` drops it by name beside the three whole-tree stages it already drops; `changedStages` never lists it |
| Vendored tool with its own stage | `tools.go` pin of `golang.org/x/vuln/cmd/govulncheck`; `internal/le/setup/tools.go` `govulncheckTarget`; `verify deps/vulnerability` stage; install step of `verify.yml`; `.github/workflows/govulncheck.yml` | govulncheck is pinned, vendored, built from `vendor/` by `./le setup` and CI, and run by a full stage | Extends the shape for `deadcode`: pinned, vendored, installed by `./le setup` and the `verify.yml` install step, run by a full stage. No workflow of its own: the stage judges each push range, and a schedule adds nothing a push does not bring |
| Heavy tool declaration | `internal/le/heavytool/heavytool.go` `tools`; `internal/le/le/root/heavy.go` `RegisterHeavy` | The deny list of external heavy programs; le actions that are heavy work | Extends: `deadcode` joins `tools`; the three `arch reachability` actions register heavy, so a subagent hands them back and the main thread runs them on a job slot |
| `unused` linter | `.golangci.yml` | Reports unexported declarations with no use; a test call counts as a use; exported declarations are skipped | Does not apply: it cannot see a function reached only by tests, which is the gap; it stays as it is |
| `unparam` linter | `.golangci.yml` | Reports a parameter every caller fills the same way, on unexported functions | Does not apply to reachability; it remains the detector for the skeleton's `unparam` rows |
| Planned type-checked reachability check | `plan/release/fixes/spec-wire-or-delete-unreached-code.md`, "The fix" and "Re-cut" | Designs one type-checked check that replaces both wiring checks and runs at every commit; re-cut on 2026-12-07 to a post-release engineering spec, not built | Absorbed (C-1): its check is this spec's commit-time tier, functions and methods (AC-11), variables and fields (AC-12), exemptions declared at the symbol (AC-19), both old checks deleted (AC-20); its parameter half (AC-3) stays with `unparam`. Its owned journal rows stay there |
| Hand audit recipe | this spec, "How the audit was run" | Two hand-typed `deadcode` runs and a set difference | Replaces it with `report` once built (a document must not carry what a command prints) |
| Unwired-feature journal | `plan/journal/unwired-feature.md` | Unwired features found by hand, one row each | Does not apply: rows stay with their owning specs; the check prevents new ones |

## Design documents

Derived by `./le spec design documents spec plan/post-release/engineering/spec-reachability-from-ze-main.md`
on 2026-12-09: 33 pages, 29 decision rows. Every decision row is a product
ruling (data planes, BGP next-hop policy, boot, peers, firewall, MPLS, interop
suites, the QEMU guest) or an le temp-dir and cache ruling; this design changes
only le, its commit check, a verify stage and a vendored tool.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | the system door | "**`pkg/` is the public API.**" | agrees | `pkg/` functions are exempt from the check (AC-4): a caller outside this repository is a caller |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `internal/le/doc/wiring` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | no daemon config verdict changes; the commit this spec refuses is a git commit of Go source |
| `docs/architecture/core-design.md` | Design decisions | same | "by one verdict that is the same at each" | agrees | no start, commit, reload or validate verdict changes |
| `docs/architecture/core-design.md` | Design decisions | same | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | no firewall verifier or YANG annotation changes |
| `docs/architecture/core-design.md` | Design decisions | same | "Every data-plane selector names the plane it programs" | agrees | no data-plane selector changes |
| `docs/architecture/core-design.md` | Design decisions | same | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | no BGP code changes |
| `docs/architecture/core-design.md` | Design decisions | same | "Egress export chains configure next-hop rewriting through one underlying" | agrees | no policy grammar changes |
| `docs/architecture/core-design.md` | Design decisions | same | "are BGP engine steps compiled into" | agrees | no filter-chain step changes |
| `docs/architecture/core-design.md` | Design decisions | same | "use standard last-write-wins folding" | agrees | no next-hop folding changes |
| `docs/architecture/core-design.md` | Design decisions | same | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | no next-hop encoding changes |
| `docs/architecture/core-design.md` | Design decisions | same | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | no route origination changes |
| `docs/architecture/core-design.md` | Design decisions | same | "is published through one queryable implied-filter seam" | agrees | no implied-filter display changes |
| `docs/architecture/core-design.md` | Design decisions | same | "The configuration of one service never makes" | agrees | no daemon start path changes; le's checks run outside the daemon |
| `docs/architecture/core-design.md` | Design decisions | same | "is superseded for the start: ze starts, that feature stays off" | agrees | no start-time mismatch handling changes |
| `docs/architecture/core-design.md` | Design decisions | same | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | no essential-service boot rule changes |
| `docs/architecture/core-design.md` | Design decisions | same | "ze keeps only the management plane running" | agrees | no boot failure handling changes |
| `docs/architecture/core-design.md` | Design decisions | same | "reaches the peers without the reactor lock" | agrees | no reactor locking changes |
| `docs/architecture/core-design.md` | Design decisions | same | "An incomplete BGP peer definition, an undecodable peer family" | agrees | no peer reporting changes |
| `docs/architecture/core-design.md` | Design decisions | same | "An accepted configuration commit retries every BGP neighbour" | agrees | no neighbour retry changes |
| `docs/architecture/core-design.md` | Design decisions | same | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | no firewall YANG changes |
| `docs/architecture/core-design.md` | Design decisions | same | "Table-0 MPLS ingress pushes flow through" | agrees | no MPLS or RIB changes |
| `docs/architecture/core-design.md` | Design decisions | same | "Built-in profiles that exist only in tests." | agrees | no authz change; a function only tests reach is what the checks report, which is how the audit found the built-in profiles |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | anchored to `internal/le/verify/engine/stages.go` | "starts each declared external program in query mode, never its run loop" | agrees | no config parsing or plugin start path changes; `deadcode` is a development tool, not a declared external program |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `internal/le/setup` | "checks only the kernel capabilities it actually requires" | agrees | no interop suite or kernel capability check changes |
| `docs/architecture/testing/interop.md` | Design decisions | same | "End the historical 4.2 api-flow comparison" | agrees | no ExaBGP comparison changes |
| `docs/architecture/testing/interop.md` | Design decisions | same | "Repair the scoped VPN helper startup race in spec #4." | agrees | no interop scenario changes |
| `docs/architecture/appliance/docker-host.md` | Design decisions | `// Design:` page of `internal/le/setup/docker/host` | "The QEMU test guest carries Python and ExaBGP" | agrees | the guest image is unchanged; `deadcode` is installed on the developer machine and the CI runner only |
| `docs/contributing/running-commands.md` | Design decisions | `// Design:` page of `internal/le/heavytool` | "keeps its temp dirs in one directory on the drive that holds the per-user cache" | agrees | `deadcode` runs `go list` through `go/packages`, so le starts it with the same Go temp directory every Go command le starts gets |
| `docs/contributing/running-commands.md` | Design decisions | same | "never remove a build cache entry, whatever the budget, is 90 minutes" | agrees | no cache trimming changes |
| `docs/contributing/spec-workflow.md` | Design decisions | `// Design:` page of `internal/le/repo/objects` | "A change that carries anything he did not decide goes back to him as before." | agrees | C-1, C-2 and C-3 were decided by the main session, not by Thomas, so this design goes to him as any unapproved design does; it holds no approval to carry over |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `./le arch reachability check` (a change range), `report` (the tree), `why function <name>`; the `arch reachability/check` stage of full verification in CI.
- `./le commit create` and `./le repo check` for the type-checked commit check.

### Transformation Path

**`check`, `report` and `why`:**
1. Resolve the shipped tag union from the feature manifest, the derivation `./le repo feature-tags` already makes for lint (never a hand list).
2. Resolve the root set: every `main` package under `cmd/` that the shipped build compiles (derived from `go list`, never listed).
3. Run the installed `deadcode` once, with `-json`, those tags and a filter on the module path; `report` runs it a second time with `-test` over the same roots and their module dependencies.
4. Read each record (package path, function, file, line, column). Drop functions in files under `pkg/`, in declared test-only packages (`testonly.Owner`) and those carrying an exemption declared on the symbol (the commit tier's AC-19). Generated files are already absent (deadcode omits them without `-generated`).
5. `check`: diff the range from `ResolveAnchor`'s commit to the working tree, take the declaration lines it added (a function at a new path counts as added, a moved function included), and keep the records whose declaration line is added. A function added in a package no root links, outside `internal/le` and the declared test-only packages, is a finding too: the program never loaded it.
6. `report`: class "reached only by tests" is production-run records minus test-run records; class "reached by nothing" is the test-run records.
7. `why`: run `deadcode -whylive` on the named function and print the path from `main`, or say nothing reaches it.
8. Render through the shared le renderer; exit 0 clean, 1 findings, 2 cannot judge (no tool, no anchor, load error).

**Commit-time type-checked check** (absorbed from `spec-wire-or-delete-unreached-code.md`, C-1):
1. For each Go file the commit carries under `internal/` or `cmd/`, compare the parent's side with the commit's and take the functions, methods, package variables and struct fields it adds (a relocation, judged as `checkWiring` judges it today, adds none).
2. Load the packages of those files with type information, and the packages that import them (an unexported symbol's references are all in its own package).
3. For each added symbol, collect its references by object identity, excluding `_test.go` files: a call or a use for a function or method, a write for a variable or field.
4. Refuse when there is no non-test reference (functions and methods) or no non-test write (variables and fields), unless the symbol is a `*ForTest` helper, lies in a declared test-only package, or carries an exemption declared on it with a reason naming the reach (registry, interface dispatch by an external library, generated registration, templ or embed use).
5. The refusal names the symbol, what is missing (caller or writer), and the ways out: wire it with a test through its entry point, move it to a `_test.go` file, or delete it.
6. `./le repo check` reports, from the same reference set, an exported symbol in a changed file with no non-test reference outside its own package: the question `checkCrossPackageWiring` answers today.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| le ↔ external `deadcode` program | exec of the installed binary, JSON on stdout, exit status | No |
| le ↔ git | the range diff `ResolveAnchor` and `LinesSinceUpstream` already run | No |
| CI ↔ le | the `arch reachability/check` stage in the full population, dealt to a shard by `verify.yml` | No |
| le ↔ the Go module | type-checked package load of the commit's packages and their importers, for the commit tier | No |

### Changed-Wire Census

**Search evidence:** No wire changes. The feature reads `deadcode`'s JSON output, an existing format of a vendored tool, and writes only le's rendered answer, which no other program parses. Searched `internal/`, `cmd/`, `.github/`, `scripts/` for `deadcode` on 2026-12-09: no reader or writer exists today (positive control: the same search finds `govulncheck` in `internal/le/verify/deps/verifydeps.go`).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `deadcode -json` output | writer | the `deadcode` command of `golang.org/x/tools`, its `jsonPackage` and `jsonFunction` records | read in the module cache at v0.52.0 | preserve: pinned by the vendored version |
| `deadcode -json` output | reader | the new `arch reachability` package | new | new reader of an existing format |

### Integration Points
- `changecheck.Register` - the type-checked check joins the commit's change checks.
- `internal/le/repo` `Run` - the type-checked check replaces `checkCrossPackageWiring`; `internal/le/doc/wiring` loses `checkWiring`.
- `fullStages` - one stage; `fastStages` drops it by name.
- `./le setup` tool table and `verify.yml` install step - install `deadcode` from `vendor/`.
- `heavytool.tools` and `leroot.RegisterHeavy` - `deadcode` and the three actions are heavy.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | le dispatch, the shared renderer, the change-check seam |
| No unintended coupling (components stay isolated) | Yes | the new package is under `internal/le`; product code never imports it |
| No duplicated functionality (extends existing, does not recreate) | Yes | the test-only declaration, anchor and stage list are reused; the commit tier replaces the two lexical wiring checks with one, and the allowlist with exemptions declared on the symbol |
| Zero-copy preserved where applicable (refs, not copies) | N/A | tooling, no wire path |
| Registration over hardcoding, outbound | Yes | the area registers from its own `init()`; the commit check registers through `changecheck` |
| Registration over hardcoding, inbound | Partly | `fullStages` is a declared ordered list by design (its header says so) and gains one line; `fastStages` names the stage beside the three it already drops; `heavytool.tools`, the vendored-target condition of `goInstall` (`internal/le/setup/install.go`, which names gopls, govulncheck and staticcheck today) and the `verify.yml` install step are the declared homes of external tools, which cannot register. No other list learns the name |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | One production-only RTA run fits a CI runner | main session's measurement, 2026-12-09: 18 s wall, 4.4 GB peak RSS for `./cmd/ze` with the shipped tags; GitHub's published size of a standard `ubuntu-latest` runner is 16 GB for a public repository and 7 GB for a private one (not checked against this repository's runners) | the stage is killed; it would need a larger runner | the first CI run of the stage, its time and peak memory from the job log | unvalidated |
| A-2 | Adding the other `cmd/` mains to the root set keeps the run near that cost | they share most of the dependency graph of `cmd/ze` | the stage time grows past its shard's bound | timing the run with every root, before the stage lands | unvalidated |
| A-3 | The templ-closure false positive (functions called only inside templ component closures, `internal/component/web/view_config.go`) has a cause the check can derive | handover, "How the audit was run" | the check reports reached web helpers | the research phase (Implementation Steps, phase 2): read the SSA of one such caller | unvalidated |
| A-4 | Vendoring the `deadcode` command and `go/callgraph/rta` needs no new module | both are in `golang.org/x/tools v0.52.0`, already required; every other package `deadcode` imports is vendored | a module bump, which `ai/META-DECISIONS-SITUATIONAL.md` "Third-party dependencies" governs | `go mod vendor` after adding the pin, run by the main thread | unvalidated |
| A-5 | A type-checked load of a commit's packages and their importers fits a commit | an unexported symbol needs its own package only; an exported one needs the packages that import it, which for a widely imported package (`internal/core/textbuf`) is most of the module; not measured | the commit tier is too slow for every commit, and the design changes before it registers | timing the check on a commit that adds an exported symbol to a widely imported package, and a dry run over the last 200 commits' additions, before registration | unvalidated |
| A-6 | Every file of a judged package is type-checked under the tags that compile it, so a reference behind a build tag is seen | the shipped tag union, as step 1 of the transformation path derives it; a file outside every shipped build is not linked | a false refusal for a symbol referenced only from a tagged file | a unit test with a reference only in a tagged file | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Templ closure callers read as unreached | `check` names a function in `internal/component/web` whose only caller is a `_templ.go` closure | research it first (A-3); fix by derivation (load roots so the closure is built), never by a list. If no derivation exists, an exemption declared on each function, with its reason |
| R-2 | A method reached through reflection or a library's interface dispatch reads as unreached | a finding on a `MarshalJSON`, `ServeHTTP`-shaped method | RTA already counts dynamic interface calls on instantiated types; a residual case is an exemption declared on the method |
| R-3 | A split commit (helper first, caller next) is refused at commit time | refusal on an incremental commit | the fix text says to carry the caller in the same commit; one commit carries one logical change (`ai/rules/git-safety.md`) |
| R-4 | A pure move is reported by the CI check | a red on a relocation commit | intended: a move is the cheapest moment to delete; the red blocks no commit or push. The commit tier keeps its relocation exemption, because it refuses |
| R-5 | The commit tier and the RTA CI tier disagree | a function passes at commit (a non-test caller that is itself unreached) and is red in CI | intended: the commit tier owns "nothing outside tests refers to it", the CI tier owns "nothing `main` reaches"; CI is the authority, and the CI red names the fix |
| R-8 | The commit tier's type-checked load is slow on a commit to a widely imported package | `./le commit create` time grows with the importers of what the commit adds | A-5 measures it before registration; a load that does not fit is a design change made then, never a fallback to the lexical checks (`ai/rules/no-layering.md`) |
| R-6 | `deadcode` missing on a machine or runner | `check` exits 2 | exit 2 names `./le setup`; never answered as clean |
| R-7 | The standing backlog makes `report` long for months | report counts flat | the handover's deletion work drains it; `check` judges only additions meanwhile |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A false refusal at `./le commit create` blocks a commit until fixed or given a declared exemption; a false CI red is release debt and blocks nothing. No shipped behavior changes |
| How is it reverted? | One commit per tier: deregister the change check, drop the stage |
| Who else touches this path? | `spec-gates-share-one-semantic-population.md` (the population `./le doc wiring` reads), `spec-wire-or-delete-unreached-code.md` (its check is absorbed here, C-1), `spec-fixit-unexport-package-private-symbols.md` (classifies with `checkCrossPackageWiring`, which this spec deletes; the finding it reads is kept by `./le repo check`, step 6 of the commit-time path) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le arch reachability check` over a fixture module whose range adds a function only a test calls | → | the area's `check` action running the installed `deadcode` | `TestReachabilityCheckNamesAddedTestOnlyFunction` |
| `./le commit create` carrying an added unexported function with no non-test reference | → | the type-checked check through `changecheck` | `TestCommitRefusesAddedUnexportedFunctionWithNoCaller` |
| `./le commit create` carrying an added package variable that only loads read | → | the type-checked check through `changecheck` | `TestCommitRefusesNeverWrittenVariable` |
| `./le repo check` over a change that adds an exported symbol only its own package calls | → | the type-checked check in `repo` `Run` | `TestRepoCheckReportsExportedSymbolNoOtherPackageCalls` |
| `./le verify` full population | → | `fullStages` holds `arch reachability/check`, `fastStages` and `changedStages` do not | `TestReachabilityStageIsFullOnly` |
| `le help`, completion, `le help ai` | → | the area's registration | `test/ui/le-arch-reachability.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `check` over a range that adds a production function no shipped `main` reaches, called only from a test | exit 1; one line per function in the form of "Before and after" example 1: file, line, function, why, the three fixes and the `why` command | functions the range did not add: they are the backlog `report` lists, owned by the handover's deletion work |
| AC-2 | `check` over a range whose added functions are all reached from a shipped `main` | exit 0; the answer names the range's base commit and the number of added functions judged | every added function, because each is reached |
| AC-3 | `check` over a range that moves an unreached function to a new file or package | the function is reported as in AC-1 | none: a move is the cheapest moment to delete, and the red blocks no commit |
| AC-4 | `check` over a range that adds an unreached function under `pkg/`, in a generated file, in a declared test-only package, or carrying an exemption declared on it (AC-19) | exit 0 for those functions; the answer counts them as exempt, by reason | each: `pkg/` is called from outside the repository; generated code is regenerated, not edited; test-only packages are declared for tests; a declared exemption carries its reviewed reason |
| AC-5 | `check` over a range that adds a function in a file the shipped tag union does not compile | the function is not judged, and the answer counts it as outside the shipped build | the shipped build never links it, so reachability from a shipped `main` is not its question |
| AC-6 | `check` over a range that adds a function in a package under `internal/` or `cmd/` that no shipped `main` links, outside `internal/le` and the declared test-only packages | reported as in AC-1, with the reason "no shipped program links its package" | `internal/le` (le's own code, never linked by `ze` by rule) and declared test-only packages |
| AC-7 | `report` on the tree | two lists with counts, "reached only by tests" and "reached by nothing", each row file, line and function, with the same exemptions as AC-4 and AC-5 | the exempt functions, counted by reason |
| AC-8 | `why function <name>` for a function a `main` reaches | the call path from the `main` or `init` entry point to the function, one edge per line with its position | none |
| AC-9 | `why function <name>` for a function nothing reaches | exit 1, saying no shipped program reaches it and naming `report` | none |
| AC-10 | `deadcode` absent, or no change anchor, or a package load error | exit 2 with the cause and the fix (`./le setup`, the upstream command `ResolveAnchor` prints, the load error) | none: a check that cannot judge never answers clean |
| AC-11 | `./le commit create` carrying a commit that adds a function or method, exported or not, with no non-test reference by type information | refused with "Before and after" example 2 | the same commit carrying the caller is accepted; a pure relocation, a `*ForTest` name, a declared test-only package and a symbol with a declared exemption (AC-19) are accepted, as `checkWiring` accepts them today |
| AC-12 | `./le commit create` carrying a commit that adds a package variable or a struct field that no non-test code writes | refused, naming the symbol, the missing writer, and the wire-or-delete fix | the same exemptions as AC-11 |
| AC-13 | the full, fast and changed verify populations | `arch reachability/check` is in full only; its red in CI refuses no commit or push | fast and changed: they hold no whole-program stage by design |
| AC-14 | `./le setup` on a machine without `deadcode`, and the CI install step | `deadcode` is built from `vendor/` and found on `PATH` | none |
| AC-15 | `le help`, completion, `le help ai` | each lists `arch reachability` with `check`, `report`, `why` and the keyword `function` | none |
| AC-16 | a subagent runs any `arch reachability` action or `deadcode` | the Bash hook hands it back as heavy work; the main thread's run takes a job slot | none |
| AC-17 | the handover's "How the audit was run" section once `report` lands | replaced by one line naming `./le arch reachability report` | none |
| AC-18 | the pages that describe the wiring checks | `docs/contributing/documentation-testing.md` and `docs/contributing/committing.md` describe the type-checked commit check that replaced the two lexical wiring checks; the page named by the area's `// Design:` header describes `arch reachability`, its tiers and its declared exemptions | none |
| AC-19 | a commit adds a symbol reached only through a mechanism type information cannot see (a registry filled by `init()`, interface dispatch by an external library, generated registration, templ or embed use), carrying an exemption declared on it with its reason | accepted by the commit tier, and counted as exempt by `check` and `report`; the same exemption declared with no reason is refused, naming the symbol | none |
| AC-20 | the old checks and their list | `checkWiring`, `allowlist.go` and `checkCrossPackageWiring` are gone and no caller names them; every reviewed `wiringAllowlist` entry still in the tree is an exemption declared on its symbol; `./le repo check` reports an exported symbol in a changed file with no non-test reference outside its package, from the type-checked reference set | none: two checks that answer one question are the layering `ai/rules/no-layering.md` forbids |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestReachabilityCheckNamesAddedTestOnlyFunction` | AC-1, over a fixture module with one `main` and a function only its test calls | |
| `TestReachabilityCheckCleanWhenAddedFunctionsAreReached` | AC-2 | |
| `TestReachabilityCheckReportsMovedFunction` | AC-3 | |
| `TestReachabilityCheckExemptsPkgGeneratedTestOnlyAndDeclared` | AC-4, one case per exemption | |
| `TestReachabilityCheckSkipsFilesOutsideShippedTags` | AC-5 | |
| `TestReachabilityCheckReportsPackageNoMainLinks` | AC-6 | |
| `TestReachabilityReportSplitsTestOnlyFromUnreached` | AC-7 | |
| `TestReachabilityWhyPrintsPathFromMain` | AC-8 | |
| `TestReachabilityWhyUnreachedNamesReport` | AC-9 | |
| `TestReachabilityCannotJudgeWithoutTool` | AC-10, tool absent | |
| `TestReachabilityCannotJudgeWithoutAnchor` | AC-10, no anchor | |
| `TestReachabilityTagsComeFromTheManifest` | step 1 of the transformation path: no hand list | |
| `TestCommitRefusesAddedUnexportedFunctionWithNoCaller` | AC-11 refusal | |
| `TestCommitAcceptsAddedUnexportedFunctionWithItsCaller` | AC-11 survivor | |
| `TestCommitWiringKeepsRelocationExemption` | AC-11 survivor | |
| `TestCommitRefusesAddedExportedSymbolWithNoReference` | AC-11, exported | |
| `TestCommitIgnoresSameNamedTokenOnAnotherReceiver` | AC-11: a call on another type's method of the same name is not a reference | |
| `TestCommitRefusesNeverWrittenVariable` | AC-12, variable | |
| `TestCommitRefusesFieldOnlyTestsFill` | AC-12, field | |
| `TestCommitSeesReferenceInTaggedFile` | A-6 | |
| `TestCommitHonoursDeclaredExemption` | AC-19 | |
| `TestCommitRefusesExemptionWithoutReason` | AC-19 | |
| `TestRepoCheckReportsExportedSymbolNoOtherPackageCalls` | AC-20, the `checkCrossPackageWiring` finding kept | |
| `TestReachabilityStageIsFullOnly` | AC-13 | |
| `TestDeadcodeIsAHeavyTool` | AC-16 | |
| `TestSetupInstallsDeadcodeFromVendor` | AC-14 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| none | N/A | N/A | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `le-arch-reachability` | `test/ui/le-arch-reachability.ci` | a developer reads `le help arch reachability` and sees the three verbs and the keyword; `check` with `deadcode` off `PATH` exits 2 naming `./le setup` (AC-15, AC-10) | |

## Subsystems changed

- `internal/le/arch/reachability` - new le area `arch reachability`: `check`, `report`, `why`, heavy registration; and the type-checked commit check, registered through `changecheck` from the area's `init()`
- `internal/le/doc/wiring` - `checkWiring` and `allowlist.go` deleted
- `internal/le/repo` - `checkCrossPackageWiring` deleted; `Run` calls the type-checked check
- `internal/le/verify/engine` - the `arch reachability/check` stage in the full population, dropped from fast
- `internal/le/setup` - `deadcode` in the tool table, built from `vendor/`
- `internal/le/heavytool` - `deadcode` declared heavy
- `vendor/golang.org/x/tools` - gains the `deadcode` command and `go/callgraph/rta`, kept by the module root's tool pin
- `.github/workflows` - the verify workflow's install step installs `deadcode`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | le tooling, no daemon RPC or config |
| YANG validation constraints | N-A | no YANG |
| YANG custom validators | N-A | no YANG |
| CLI commands/flags | Yes | `le arch reachability` with `check`, `report`, `why function <name>`, registered through `leroot` |
| CLI grammar (keyword before value) | Yes | `why function <name>`: the keyword precedes the value (`ai/rules/cli.md`); `le cli grammar` judges it |
| Editor autocomplete | Yes | le completion derives from the action table; AC-15 |
| Functional test for new RPC/API | Yes | `test/ui/le-arch-reachability.ci` |
| Pipe completeness | Yes | the answer renders through the shared le renderer, so the row operators apply |
| Env var registration | N-A | no env var |
| Doctor check for runtime dependencies | N-A | le tooling: the dependency (`deadcode` on `PATH`) is reported by the action itself, exit 2 with `./le setup` (AC-10); `ze doctor` covers the shipped daemon, not le |
| Doctor code per problem class | N-A | no daemon problem class; every le refusal names its fix (AC-1, AC-10, AC-11) |
| Prometheus counters/metrics | N-A | no runtime state |
| BGP family surface (new SAFI / capability / attribute) | N-A | not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | developer tooling, not a product feature |
| 2 | Config syntax changed? | No | none |
| 3 | CLI command added/changed? | No | `docs/guide/command-reference.md` documents `ze`, not le; le's help is generated from its registration |
| 4 | API/RPC added/changed? | No | none |
| 5 | Plugin added/changed? | No | none |
| 6 | Has a user guide page? | Yes | `docs/contributing/documentation-testing.md` (the wiring checks) and `docs/contributing/committing.md` (the change checks `./le commit create` runs) |
| 7 | Wire format changed? | No | none |
| 8 | Plugin SDK/protocol changed? | No | none |
| 9 | RFC behavior implemented, changed, or newly proven? | No | none |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/verify-freshness-scope.md`, the page `stages.go` names: the new full stage |
| 11 | Affects daemon comparison? | No | none |
| 12 | Internal architecture changed? | Yes | `docs/architecture/core-design.md`: `wiring.go`'s `// Design:` header cites it for "the added-symbol wiring check", and the page has no such section today; the implementation writes it, covering both tiers |
| 13 | Route metadata keys added/changed? | No | none |
| 14 | Prometheus counters added/changed? | No | none |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | an le command, not a daemon registration |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | derived by `./le spec citation anchors spec plan/post-release/engineering/spec-reachability-from-ze-main.md` at implementation |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | the handover's audit recipe, replaced by `report` (AC-17) |

## Design presentation

### What changes

A developer who adds a production function that nothing in `ze` calls is told
so twice. At `./le commit create`, a type-checked check refuses an added
function, method, package variable or struct field that nothing outside tests
refers to or writes. It replaces the two text-search wiring checks, which
counted any same-named word as a use and which nothing ran at commit. In CI,
every push range is judged by a
whole-program call graph from the shipped `main` packages: each added function
nothing reaches is a red with its fix. `./le arch reachability report` lists
the standing backlog in two classes, and `why function <name>` shows the path
that keeps a function alive.

### Before and after

1. CI, a push that adds `formatFlushRequest` (`internal/exabgp/bridge/bridge_muxconn.go`)
   called only from its test, as the 2026-10-08 journal row found. Before:
   green, and the flush feature never works. After, the stage prints one line:
   `internal/exabgp/bridge/bridge_muxconn.go:<line>: formatFlushRequest is new and nothing ze runs calls it (only tests do), so the feature it implements does not work. Call it from the path that should use it, move it to a _test.go file if only tests need it, or delete it. To see what reaches it: ./le arch reachability why function formatFlushRequest`
   A function nothing calls, tests included, reads "(nothing calls it, tests included)" in place of "(only tests do)".
2. `./le commit create` with an added unexported `newSocketReloadNotifier`
   (`internal/component/cli/reload.go`) and no caller but its test. Before:
   committed. After: refused with
   `internal/component/cli/reload.go:<line>: newSocketReloadNotifier is new and nothing outside tests calls it, so nothing runs it. Call it from the code that should use it in this same commit, move it to a _test.go file if only tests need it, or delete it.`
3. Before: the handover carries six hand-typed shell lines and a set
   difference. After: `./le arch reachability report` prints both lists with
   their counts.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Run RTA at every commit | 18 s and 4.4 GB per commit on a machine several sessions share; heavy work belongs on the job slot or in CI |
| RTA scoped to the packages a change touches | reachability is a whole-program property: a package's own graph cannot say whether `main` reaches it |
| Widen the lexical `checkWiring` to unexported functions and methods at commit, and keep `checkCrossPackageWiring` (this spec's first draft) | two lexical checks beside the type-checked one would answer one question three ways (`ai/rules/no-layering.md`); a whole-word match counts a same-named token on another receiver as a use, which hid `(*Transaction).QueueAnnounce` and `(*Editor).HasPendingLive`; and it cannot see a variable that is read and never written (C-1) |
| A count file of the standing backlog that `check` must not raise | a second copy of what `report` prints, stale from the next commit; `check` judges additions only until the backlog is gone, then switches to the tree |
| A schedule workflow of its own, as govulncheck has | govulncheck's schedule catches advisories published after a push; reachability changes only with a push, which the stage judges |
| A hand list of known false positives | a second declaration of a fact the code holds; each exemption is derived (path, generated flag, tag union, test-only declaration) or declared on its own symbol with its reason (AC-19) |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | `spec-wire-or-delete-unreached-code.md` designs one type-checked check replacing both wiring checks, and its Disposition re-cuts that half to a post-release engineering spec. This spec's first draft kept the lexical `checkWiring` (widened) at commit time and adds RTA in CI, which departs from that spec's "replace both checks" | (a) this spec takes the check half of that re-cut: amend that spec to name this one, and drop its AC-1, AC-5 and AC-6 there; its variables and fields half (AC-2) and symbol-level exemptions (AC-4) stay there or move to a spec of their own; (b) keep both designs open and decide later | (a), widened, decided by the main session on 2026-12-09: this spec absorbs that spec's check: its AC-1 (functions and methods), AC-2 (variables and fields), AC-4 (exemptions declared at the symbol) and AC-5 (both old checks gone) are this spec's AC-11 to AC-14; its whole-tree mode (AC-6) is `report` here, with the backlog drained by the handover's deletion work rather than at this spec's closure; AC-3 stays dropped in favour of `unparam`, as its re-cut says. That spec records that the check moved here. Per `ai/rules/no-layering.md` the commit-time tier is that type-checked check, replacing `checkWiring` and `checkCrossPackageWiring`, both deleted when it lands; a widened lexical `checkWiring` beside it would keep two checks answering one question. The owned journal rows, and AC-7 and AC-8 that prove their wiring, stay with that spec |
| C-2 | Root set | (a) every `main` under `cmd/` the shipped build compiles (`ze`, `ze-installer`, `ze-serial-shell`, `ze-docker-host` today); (b) `./cmd/ze` alone, as measured | (a), decided by the main session on 2026-12-09: every shipped `main` package is a root, `cmd/ze` and each target binary (`ze-installer`, `ze-serial-shell` and any other shipped `main`), derived from `go list` as the Transformation Path says. A function reached only by an installer is live, and `./cmd/ze` alone would report it as dead. The cost of the wider root set is A-2 |
| C-3 | The skeleton's five `unparam` rows (below) are not reachability | (a) amend `spec-fixit-unexport-package-private-symbols.md`, which produced them and touches those packages, to trim them; (b) a fix spec of their own; (c) keep them here | (c), decided by the main session on 2026-12-09: they stay under "Work inherited from the skeleton" as `report` backlog, drained by the same deletion pass as the `unused` rows. `unparam`, already enabled in `.golangci.yml`, stays their detector, because RTA does not answer their question. Not (a) or (b): moving five rows to another spec, or writing a spec for them, adds a home without adding a fix |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** - the `arch reachability` area registered with its three actions and heavy, the stage in `fullStages`; `deadcode` pinned, vendored, installed and declared heavy
   - Tests: `TestReachabilityStageIsFullOnly`, `TestDeadcodeIsAHeavyTool`, `TestSetupInstallsDeadcodeFromVendor`, `test/ui/le-arch-reachability.ci`
   - Verify: the wiring tests fail on the stub actions
2. **Phase: research the templ-closure false positive (A-3, R-1)** - find the cause at the producer, record it as a Facts row on the area's design page, and decide its derivation
3. **Phase: `check`** - tags, roots, range, exemptions, messages, exit codes
   - Tests: the AC-1 to AC-6 and AC-10 rows of the TDD plan
4. **Phase: `report` and `why`**
   - Tests: the AC-7 to AC-9 rows
5. **Phase: commit-time tier** - measure A-5 first. Delete `checkWiring`, `allowlist.go` and `checkCrossPackageWiring`, then build the type-checked check (`ai/rules/no-layering.md`): each reviewed allowlist entry becomes an exemption declared on its symbol, the check registers in `changecheck` and replaces `checkCrossPackageWiring` in `repo` `Run`, after a dry run over recent history (A-5)
   - Tests: the AC-11, AC-12, AC-19 and AC-20 rows
6. **Phase: docs and the handover** - the pages of AC-18, the handover's recipe replaced (AC-17)

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Correctness | an exit 2 is never rendered as clean; a function outside the shipped build is counted, not silently dropped |
| Derivation | tags, roots, generated status and test-only packages are read from their declarations; no new list |
| Data flow | `check` reads `ResolveAnchor`, the same anchor CI points at the push base |
| Operator errors | every finding and every exit 2 names its fix (`ai/rules/user-facing-errors.md`) |
| Rule: `ai/rules/no-layering.md` | the commit tier and the CI tier each own a stated part; neither is described as a fallback; `checkWiring` and `checkCrossPackageWiring` are deleted before the type-checked check is built, and nothing calls them after |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `le arch reachability` with three verbs | `le help arch reachability` |
| full-only stage | `TestReachabilityStageIsFullOnly` |
| vendored `deadcode` | `ls` of the vendored `cmd/deadcode` and `go/callgraph/rta` directories |
| type-checked commit tier | `TestCommitRefusesAddedUnexportedFunctionWithNoCaller`, `TestCommitRefusesNeverWrittenVariable` |
| both lexical wiring checks gone | `gopls` workspace symbol search for `checkWiring`, `wiringAllowlist` and `checkCrossPackageWiring` answers nothing |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | the function name `why` takes is passed to `deadcode -whylive` as one argument, never through a shell |
| Resource exhaustion | the actions are heavy and admitted through the job slot; a subagent cannot start them |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The handover's audit is the measurement this check automates: its two runs
  are `report`'s two runs.
- `checkWiring` never ran at commit: only `./le doc wiring` and the `doc wiring`
  full stage run it, so replacing it with the type-checked check changes no
  gate that runs at commit today: the commit-time tier is new.
- `wiring.go`'s `// Design:` header cites `docs/architecture/core-design.md`
  for "the added-symbol wiring check", and that page has no such section: a
  page gap this spec's implementation closes.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Amend this skeleton rather than write a new spec | a new spec beside it | `ai/META-DECISIONS.md`: amend an existing spec before creating one; the skeleton's subject is a special case of this one |
| The RTA check runs as a full-verification stage in CI | every commit; a local hook | one run fits a runner (A-1); on the shared machine it is heavy work |
| The commit-time tier is the type-checked check absorbed from `spec-wire-or-delete-unreached-code.md`, replacing `checkWiring` and `checkCrossPackageWiring` (C-1) | no commit tier; RTA at commit; a widened lexical `checkWiring` | it is the only tier an agent sees before a push. It owns "nothing outside tests refers to or writes this added symbol"; the CI tier owns "nothing `main` reaches". A function the commit tier passes and CI flags is the case the CI tier exists for. A lexical tier beside it would be a second check for one question (`ai/rules/no-layering.md`) |
| A moved function counts as new in `check` | exempt relocations, as `checkWiring` does | a move is the cheapest moment to delete it, and the CI red blocks nothing. The commit tier keeps the exemption because it refuses |
| The standing backlog is left to the handover's deletion work, with no count file; `check` becomes whole-tree once `report` shows both lists empty | a ratchet file | a count file is a copy of what `report` prints (`ai/rules/principles.md`) |
| `report` replaces the handover's recipe | keep the recipe | a document must not carry what a command prints |
| Reviewed exceptions are declared on the symbol they exempt, with their reason, and both tiers read them | keep `wiringAllowlist`; a list of the new area's own | one declaration of a reviewed exception, beside the code it covers, so it moves and is deleted with that code; the absorbed design's AC-4 |
| Every shipped `main` package is a root (C-2) | `./cmd/ze` alone | a function reached only by an installer or another shipped binary is live |
| No dependency on `spec-fixit-unexport-package-private-symbols.md` | keep the skeleton's dependency | RTA judges exported and unexported functions alike; only the `unparam` rows needed the unexport, and they are C-3 |

## Known Limitations

- Package variables never written and struct fields only tests fill are not
  functions, so RTA does not judge them: the commit tier judges them when they
  are added (AC-12), and neither `check` nor `report` lists the standing ones.
- A parameter every caller fills the same way is `unparam`'s question, not
  this check's (C-3).

## Work inherited from the skeleton

Found by `golangci-lint run ./<pkg>/...` right after
`spec-fixit-unexport-package-private-symbols.md`, bucket 3, unexported the
symbols; the symbols were then renamed back. The `unused` rows are reachability
findings: `report` lists whichever are still in the tree as "reached by
nothing", and the handover's section 2 (last bullet) deletes them. The `unparam`
rows stay here as `report` backlog (C-3): `report` does not list them, since
`unparam` is their detector, and the same deletion pass fixes them.

| File | Symbol | Finding | Home |
|------|--------|---------|------|
| `cmd/ze/hub/listener_migrate.go` | `newListenerMigrator` | `unparam`: parameter `web` always receives nil | `report` backlog (C-3) |
| `cmd/ze/internal/cmdutil/cmdutil.go` | `printCommandList` | `unused` | `report` backlog |
| `internal/component/hub/schema.go` | `(*ConfigStore).setLive`, `getLive`, `getEdit` | `unused` <!-- doc-links: ignore (internal/component/hub/schema.go was deleted with the orchestrator runtime in 8d92e9fab, so the symbols this row names are already gone) --> | gone with the file |
| `internal/component/web/testing/runner.go` | `(*Browser).getText` | `unused` | `report` backlog |
| `internal/plugins/debug/profile.go` | `(*Profile).toggleModule` | `unparam`: bool return value never used | `report` backlog (C-3) |
| `internal/core/bgp/attribute/builder.go` | `(*Builder).setAIGP`, `(*Builder).setWire` | `unparam`: `*Builder` return value never used | `report` backlog (C-3) |
| `internal/core/bgp/attribute/builder.go` | `(*Builder).setAtomicAggregate` | `unused` | `report` backlog |
| `internal/core/bgp/attribute/aspath.go` | `(*ASPath).checkedWriteToWithContext` | `unused` | `report` backlog |
| `internal/core/bgp/attribute/simple.go` | `(*Aggregator).checkedWriteToWithContext` | `unused` | `report` backlog |
| `internal/core/bgp/attribute/attribute.go` | `attrWireLenWithContext` | `unused` | `report` backlog |
| `internal/core/bgp/attribute/text.go` | `errMissingCommunityValue`, `errMissingLargeCommunityValue` | `unused` (variables, not functions) | the same deletion pass; `report` does not list variables |
| `internal/core/bgp/attribute/text.go` | `parseOriginText`, `parseCommunitiesText`, `parseLargeCommunitiesText` | `unused` | `report` backlog |
| `internal/component/l2tp/avp_compound.go` | `writeAVPResultCode` | `unparam`: `mandatory` always receives `true` | `report` backlog (C-3) |
| `internal/component/l2tp/avp.go` | `writeAVPUint8`, `readAVPUint8` | `unused` | `report` backlog |
| `internal/component/l2tp/handler_registry.go` | `unregisterPrefixHandler`, `unregisterPrefixReleaser`, `registerPoolStatsProvider`, `getPoolStatsProvider`; `poolStatsProvider` (variable) | `unused` | `report` backlog; the variable goes in the same deletion pass. The handover's item 5 (L2TP `ReleasePrefix` never set) reads this registry first |
| `internal/plugins/iface/dhcp/ifacedhcp.go` | `dHCPConfig` (type) | `unused` on darwin only: every file of the package is `//go:build linux` | none: Linux is the only release target, and a type is not a function |
| `internal/plugins/isis/circuit/circuit.go` | `(*Circuit).advertisedHoldTime` | `unused` | `report` backlog |

## Work moved from the audit page

Moved on 2026-12-31 from the audit's handover page, whose last text is
`git show dde8d2e3c1:plan/handover/2026-12-09-reachability-audit-fixes.md`.
Where this spec says "the handover", it means this section. This spec owns the
rows. Nobody meets this dead code, so each row is deleted when its package is
next worked on, or in one pass once `report` exists.

### How the audit was run

| Step | Command or fact |
|------|-----------------|
| Install the tool | `GOBIN=<scratch>/bin GOFLAGS=-mod=mod go install golang.org/x/tools/cmd/deadcode@v0.52.0` |
| Shipped tags, from the `feature-tags` shell file | `. ./feature-tags; T=ze_core,ze_distro,$(feature_tags feature-gates.txt ",")` |
| Patched Go root, set as `GOROOT` and first on `PATH` for both runs | `G=$(./le go stdpatch goroot)` |
| Run A, what the program does not reach | `deadcode -tags "$T" -filter github.com/ze-software/ze/ ./cmd/ze > A.txt` |
| Module dependencies | `go list -tags "$T" -deps ./cmd/ze`, keeping the lines that start with `github.com/ze-software/ze/`, into `deps.txt` |
| Run B, what tests do not reach either | `deadcode -test -tags "$T" -filter github.com/ze-software/ze/ ./cmd/ze $(cat deps.txt) > B.txt` |
| Reading | A minus B is "reached only by tests". B is "reached by nothing", plus helpers of test files |
| Cost | Run B takes about 5 minutes and 20 GB of memory: one heavy job, admitted through `./le job report` |
| False positive | A function called only inside a templ component closure (A-3) |

### Dead code still in product files

Checked at 692da94200 by text search over non-test Go files. Each symbol has no
product caller outside its own row.

| File | Symbols | Keep, or do first |
|------|---------|-------------------|
| `internal/component/bgp/route/route.go` | `parseUpdateCommand`, `parseAttributesNLRI`, `parseSplitArg`, `parseSAFI`, `splitPrefix`, `addToAddr` | Keep `ParseRouteAttributes`, `ParseBracketedValue` and `ParseParenthesizedValue`: live. `internal/component/bgp/config/loader_prefix.go` has its own live `addToAddr`, and its comments name the two in `route` |
| `internal/component/bgp/reactor/peer_send.go` | `Session.sendUpdateWithSplit`; `Peer.sendWithdraw` and `Peer.sendRawUpdateBody`, the only callers of the `Session` methods of the same names | Keep `sendUpdateOwnedWithSplit` and `sendBodyOwnedWithSplit`: live. RFC-tagged tests drive the dead methods, so retarget them first, through `ze-test-judge` |
| `internal/component/bgp/reactor/peer_send.go`, `reactor_connection.go` | `Peer.pauseReading`, `Peer.resumeReading`, `Peer.isReadPaused`; `Reactor.pauseAllReads`, `Reactor.resumeAllReads` | Keep `Session.peerReadControl`: live |
| `internal/component/bgp/config/variables.go`, `bgp_util.go` | `ResolveVariables`, `ResolveFilterChain`, `ResolveASPathStrings`, `ResolveCommunityStrings`; `IPGlobMatch` | - |
| `internal/component/bgp/plugins/rs/server_handlers.go`, `withdrawal_store.go` | `sendDepartureRoutes`, `buildDepartureCommands`, `takeWithdrawalEntriesLocked`; `SetPeerMap`, `peerWithdrawalsFromMap`, `peerWithdrawals.ToMap` | Keep `buildDepartureCommandsFromPeer`: live. Tests read the store through `ToMap`, so it moves to a test file |
| `internal/component/bgp/plugins/hostname/hostname.go`, `llnh/llnh.go` | `DecodableCapabilities`, `lLNHDecodableCapabilities` | - |
| `internal/component/config/yang/command.go` | `PathToDescription`, `PathToHelp` | About 30 files name them, nearly all tests, one in `bgp/plugins/cmd/rib` |
| `internal/component/cli/client/main.go` | `buildRuntimeTree`, `fetchPeerSelectors` | Keep `runtimeTreeFromDispatch` and `fetchPeerSelectorsFromDispatch`: live. A comment still names the deleted `StreamCommand` |
| `json.go` of the VPN, labeled, MUP, MVPN, SR-Policy, FlowSpec, RTC and VPLS NLRI packages, and their NLRI interface methods | `AppendJSON` and the interface methods | Not proven dead. `appendNLRIJSONValue` (`internal/component/bgp/format/text_json.go`) calls them through `nlri.JSONAppender`, so only the recipe above can tell. Keep them until it does |
| the whole tree | What run B lists that no row above names | One package at a time |

### Pages that name it

| Page | What it says | Correct when |
|------|--------------|--------------|
| `docs/architecture/update-building.md` | `sendUpdateWithSplit` is the send path, in "Option B", "Files involved" and two source anchors | `sendUpdateWithSplit` goes. The live function is `sendUpdateOwnedWithSplit` |
| `docs/architecture/edge-cases/extended-message.md` | the same, in one sentence and one anchor | the same |
| `docs/architecture/core-design.md` | the same, where it lists what separates two update groups | the same |
| `docs/architecture/bgp/README.md` | the same, in "Two disjoint UPDATE split paths" and its anchor | the same |
| `docs/architecture/api/json-format.md`, `docs/architecture/wire/qualifiers.md`, `ai/patterns/bgp-family.md` | the NLRI `AppendJSON` writers produce the JSON | only if the recipe shows the writers dead |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-20 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path` over each changed package, `./le test ui`, `./le cli grammar`
- [ ] The first CI run of the stage measured (A-1)
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (N-A: none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: tooling)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove plan/post-release/engineering/spec-reachability-from-ze-main.md` only, in the same `./le commit create` script
