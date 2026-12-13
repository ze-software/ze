# Development Tooling (`le`)

Parent: [Architecture Documentation](README.md)

`le` is Ze's development launcher (`internal/le/`, wired under the `ze_le`
build tag in `cmd/ze/ze_le_register.go`). It carries the functional and interop
test harnesses, chaos orchestrator, UPDATE throughput benchmarks, MRT/RIB
analysis, documentation gates, spec workflow, commit script generator, and
Claude/agent hook runtime.

## Where it sits

- **`le` is a personality of `cmd/ze`.** Both use the command registry and
  renderers in `internal/component/command`. There is no second command engine
  ([core-design.md](core-design.md), "Command engine and composition roots").
- **The rule is directional.** A shipped `ze` never links an `internal/le`
  package or `internal/test/fixture/...`. `TestNormalZeLinksNoInternalLe`
  (`cmd/ze/ze_le_personality_test.go`) enforces this across every shipped
  flavor. Only the `ze_le` build tag links `le` into `ze`, and no shipped
  build sets it.
  <!-- source: cmd/ze/ze_le_personality_test.go -- TestNormalZeLinksNoInternalLe -->
- **`le` may link the product root `internal/component/plugin/all`**, because
  command inventory and grammar checks answer what `ze` registers. It serves
  only `le <tool>` paths, so product roots such as `interface` remain unknown
  to `le` (`leroot.Owns`, `internal/le/le/root/leroot.go`).
  <!-- source: internal/le/le/root/leroot.go -- Register, RegisterActions, Owns -->
- **Areas register.** Each tool is one package under `internal/le/` that calls
  `leroot.Register` and `leroot.RegisterActions` from `init()`, plus one blank
  import in `internal/le/register.go`.
- **The hooks are `le`.** Every hook in `.claude/settings.json` runs
  `$CLAUDE_PROJECT_DIR/le ai hooks <name>`. The runtime lives in
  `internal/le/hookruntime` (`.claude/hooks/README.md` names each family's
  owner).

## Boundaries and invariants

- **Package path equals command path.** Every registered `le` command lives at
  the directory its name predicts: `le spec journal` is
  `internal/le/spec/journal` (spaces become directory levels, hyphens join one
  name; see [command-namespacing.md](cli/command-namespacing.md)).
  `TestEveryCommandIsFoundAtThePathItsNamePredicts` (`internal/le/group_test.go`)
  refuses any exception.
  <!-- source: internal/le/group_test.go -- TestEveryCommandIsFoundAtThePathItsNamePredicts -->
- **Actions stay callable as Go and answer through the shared renderer**,
  never a private JSON mode ([core-design.md](core-design.md), "Command engine
  and composition roots").
- **Before-dispatch hooks never print, never wait, and return nothing.**
  `leroot.RegisterBeforeDispatch` (`internal/le/le/root/beforedispatch.go`)
  runs before every dispatch and must stay silent and non-blocking.
  <!-- source: internal/le/le/root/beforedispatch.go -- RegisterBeforeDispatch, RunBeforeDispatch -->
- **Never import `internal/le` from product code**, not even for a helper. A
  helper shared by both sides lives outside `internal/le`.
- **Run one package test through the short action.** A bare `go test` omits
  the feature tags, so plugins do not register and unrelated tests fail. Run
  one package through `./le test unit pkg path <dir>/ [run <regex>] [vet]`,
  which supplies the toolchain's feature tags, race detector, and job
  admission (`docs/contributing/running-commands.md`, "Testing one package
  while you develop it"). For flags the short action does not express (`-v`,
  `-count`, or a tag outside the default feature set), use
  `./le job run label unit-pkg quiet command go test -race -tags "$tags" ...`
  with the feature tags written out.

## Outside dependencies

| Outside party | Contract | What breaks |
|---------------|----------|-------------|
| Every concurrent agent session | Hooks run on each Bash, Write, and Edit call; `./le` runs the newest staged build in `bin/builds/` built from a `git archive` export of HEAD | A panicking hook or an in-place binary overwrite breaks every concurrent session (`plan/learned/HOOK-FRICTION.md`, [running-commands.md](../contributing/running-commands.md)) |
| Every session through the shared index | `./le commit create` stages only the explicitly named files or hunks | A loose `git add` carries another session's work (`ai/rules/git-safety.md`) |
| Sessions sharing one host | `./le job run` admission, `./le scratch`, and the shared Docker daemon | Oversubscription, lost scratch, or deleted containers ([running-commands.md](../contributing/running-commands.md), `ai/META-DECISIONS.md`) |
| macOS and Linux hosts, and QEMU guests mounting the checkout | Platform-keyed builds in `bin/builds/<time>-<sha>-<GOOS>-<GOARCH>/le`; the shipped tree type-checks on `darwin` | Host-dependent gate verdicts (`plan/journal/gate-verdict-depends-on-the-machine.md`) |
| CI (`.github/workflows/`) | `./le test qemu`, `./le test integration`, `./le build host-driver`, `./le setup docker kernel` | A renamed action breaks workflows that do not run locally |
| Go version bumps | `le` activates the patched GOROOT before dispatch, and a refusal leaves hooks and the commit flow working | All sessions lose hooks if dispatch stops ([patching-the-standard-library.md](../contributing/patching-the-standard-library.md)) |

## Known traps

- **Hook verb pattern matching (whole-word vs prefix).** `gitVerbRun`
  (`internal/le/hookruntime/bash.go`) once refused `git merge-base` as
  `git merge` (`plan/journal/hook-existing-patterns-false-positive.md`). A
  pattern ending in a verb matches a whole word; a pattern with an explicit
  argument (`git checkout --`) stays a prefix on purpose.
  <!-- source: internal/le/hookruntime/bash.go -- gitVerbRun -->
- **A guard must not block its own author's repair.** The test-weakening check
  once refused edits to an untracked new test file
  (`plan/journal/guard-blocks-its-own-authors-repair.md`).
- **Shared-tree concurrent edits.** Never run tree-wide reformatters such as
  `gofmt -w .` or overwrite another session's files
  (`plan/journal/concurrent-session-corruption.md`, `ai/META-DECISIONS.md`).
- **Relative scratch paths and stray `.go` files in `tmp/`.** Relative output
  paths resolve against the package directory and pollute the source tree
  (`plan/journal/test-artifacts-land-in-the-repository-root.md`), and stray
  `.go` files under `tmp/` break package walks
  (`plan/journal/stray-go-files-in-tmp.md`).
- **Fixed-port collisions across parallel runs.** The QEMU SSH port probe
  missed IPv4 holders on macOS
  (`plan/journal/parallel-copies-collide-on-a-deterministic-port.md`).
- **Commit script session identity.** A commit script must carry its recorded
  session identity rather than re-reading an altered runtime environment
  (`plan/journal/delegation-hands-the-callee-a-different-argv.md`).
- **Full-disk false red.** A wave of unrelated build failures is a full cache
  disk before it is a code defect (`plan/journal/full-disk-false-red.md`,
  [running-commands.md](../contributing/running-commands.md), "When the disk is
  full").

## Key gates

| Command | Judges |
|---------|--------|
| `./le ai hooks unit` | Every hook golden row and behavioral fixture, in process |
| `./le test unit pkg path ./internal/le/<area>/` | The changed package under feature tags with `-race`, admitted and logged |
| `./le test functional runner` | Functional runner primitives (`test/runner/*.ci`) |
| `./le cli grammar` | `le` namespaces obey the command grammar |
| `./le repo bootstraps`, `./le repo compiles` | `le` builds from git HEAD; the tree compiles in every shipped flavor |
| `./le go vet-platforms darwin` | The shipped tree still compiles on macOS |
| `./le test weakened selftest` | Weakening detector refuses unapproved weakening and accepts approved records |
| `./le test smoke check`, `./le test smoke selftest` | Every shipped plugin carries a valid `testdata/smoke.ci` fixture |
| `./le doc check all` | Documentation links, source anchors, hierarchy, and consistency |
