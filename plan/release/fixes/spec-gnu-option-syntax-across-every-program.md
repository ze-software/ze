# Spec: gnu-option-syntax-across-every-program

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Shipped option parsers must obey the owner-defined grammar and reject dash-leading values. |
| Scope | cli |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-04 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Owner directive, 2026-09-12: every program this repository ships uses GNU option
syntax, and no value begins with a dash. Two dashes introduce one long option,
so `--help` is help. One dash introduces a cluster of short options, so `-help`
is `-h -e -l -p`, a help request followed by three options that do not exist.
`-help` is not a second spelling of `--help`.

The rule is now written at
`ai/rules/points/cli/cli-grammar-keywords-before-values/gnu-option-syntax-binds-every-ze-program.md`
and rendered into `ai/rules/cli.md`. Nothing enforces it, and the tree does not
obey it.

**Go's `flag` package accepts `-name` and `--name` identically for every flag it
declares.** So a `flag.FlagSet` obeys this rule nowhere by default. Measured
2026-09-12: 110 `flag.NewFlagSet` call sites in shipped code, none of them
sharing a parser.

| Area | Sites |
|------|-------|
| `internal/component/config/cli` | 16 |
| `internal/test/cli` | 15 |
| `internal/appliance` | 13 |
| `internal/component/iface/cli` | 7 |
| `internal/component/resolve/cli` | 4 |
| `internal/perf/cli`, `internal/le/cligrammar`, `internal/component/bgp/cli` | 3 each |
| `internal/test/fixture`, `internal/plugins/local` | 2 each |
| the remainder | 1 each |

Two operator-visible consequences follow, and the second is the one that costs.

**A long option answers to its short register.** `ze appliance build -verbose`
is accepted where the rule says that token is `-v -e -r -b -o -s -e`. An
operator who learns the single-dash form on one command carries it everywhere,
and the day a real short-option cluster is declared, their habit breaks.

**A dash-leading token is swallowed as a value.** Where a flag takes a value,
`--output -verbose` takes `-verbose` as the path. Nothing refuses it, because
nothing knows a value may not begin with a dash. This is the class that cost a
shared development machine about 943% CPU for twenty minutes on 2026-09-11:
`./le test stress-repro run suite -help` read the cluster as the value of `suite` and
started a load generator. `spec-le-publishes-its-command-surface` closes
that one instance inside `le`. Every other program still carries it.

**Shipped option parsers must return their result to the caller.** At `fcde3c013f`, sixteen production flag sets in `internal/component/` select Go's process-exiting policy: twelve in `config/cli`, two in `plugin/cli`, one in `bgp/cli/cmd_plugin.go` and one in `cli/client/main.go`. While adopting the shared parser, return help and argument refusals to the owning entrypoint so that `cmd/ze/main.go::main` drains stderr. Preserve the useful help page, status and post-parse behavior of each exposed command. The census comes from the source. Observed zero-length or partial stderr from `le mock peeringdb` is a separate development-harness measurement. The baseline is recorded under Facts in `docs/architecture/testing/runner-architecture.md`.

## Work this spec inherits

`spec-le-publishes-its-command-surface` applies the rule to `le`'s own
`leaction` grammar only: a dash-leading token is refused as a value, and a
trailing one asks the question rather than starting work. It does not touch any
`flag.FlagSet`, and `le` is one of nine programs.

## Required Reading

### Architecture Docs
- [ ] `ai/rules/cli.md` - carries the new directive and the flag register it extends
  → Constraint: the option register is `--version`, `-V`, `--help`, `-h` plus the offline `--flag` tooling declared through `registry.RegisterCommandFlags`; a dash-leading token in a value slot is refused by name, and a trailing dash-leading token never starts work. A lone `-` is stdin/stdout, not an option.
  → Constraint: "A command MUST write errors to stderr and MUST return an exit code; `os.Exit()` MUST NOT be called in a handler" binds the sixteen `flag.ExitOnError` sets this spec converts.
- [ ] `docs/architecture/cli/command-namespacing.md` - states which register a token belongs to
  → Constraint: section "Which register a token belongs to" places a `--flag` only in the process-option register (changes how the process starts); "What a `--flag` is never" says an unknown flag is named in the error and exits non-zero. The page states no spelling rule for one dash versus two: this spec adds it there.
  → Constraint: its `## Design decisions` table holds two rows (BGP family keyword, nested BGP feature config), neither about options.
- [ ] `docs/architecture/cli/root-namespace-grammar.md` - the R1-R9 ruleset and its seven feeders
  → Decision: feeder 7 ("Decision: a seventh feeder for which register a token belongs to") is the home for AC-5. It already parses every Go source under `cmd/ze` and `internal` once and resolves every `flag.NewFlagSet` site (`internal/le/cli/grammar/flags.go`, `scanGoSurface`, `parsedFlagSet`).
  → Constraint: "Decision: the debt is a ledger, never an allowlist": an unconverted site may only be tracked as a named debt entry that the gate prints and counts (`flagdebt.go`), never silently allowed.

**Key insights:** (minimal context to resume after compaction)
- `./le cli grammar` already reports flag-register violations as F1 to F4 (`FlagRegisterHit`, `internal/le/cligrammar/report.go`), so the gate has a home and a report shape already.
- Correction 2026-12-04: the package is now `internal/le/cli/grammar` (`flags.go`, `flagdebt.go`, `report.go`).
- Census 2026-12-04: 115 `flag.NewFlagSet` sites outside tests (98 ContinueOnError, 16 ExitOnError, 1 with a computed name). The sixteen ExitOnError sites are exactly the ones the Task names.
- `internal/test/commandflag.Parse` already wraps `fs.Parse` and returns a `ReportedError` with the exit code (0 for help, 2 otherwise). 15 test-tool files use it. It is the seed of the shared parser, but it lives under `internal/test` and checks nothing about dashes.
- Go's `flag` cannot parse a short-option cluster (`-av`), stops at the first operand, and its `PrintDefaults` prints every flag with one dash. All three disagree with GNU syntax.
- Real callers already type single-dash long names: ten `.ci` files (`le test fixture managed/... -plugin-port`), `internal/test/perfrunner/run.go` (`-sender-first`), `docs/guide/benchmarking.md`, and one product test asserting the old form is accepted (`internal/component/l2tp/cli/show_test.go`, "single-dash long form").
- `ze exabgp plugin` forwards its operands to a child program (`fs.Args()` becomes the child argv), so a dash-leading word after the first operand is the child's, not ze's.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/appliance/cmd_initrd.go` - one `flag.NewFlagSet` per command, no shared parser
- [ ] `internal/le/cligrammar/report.go` - the existing flag-register findings (now `internal/le/cli/grammar/report.go`)
- [ ] `internal/le/cli/grammar/flags.go` - feeder 7: AST scan of every `flag.NewFlagSet` site and its declared flags; F1-F4 judge root-as-flag, daemon-bound flag, rendering flag, and registry disagreement
- [ ] `internal/le/cli/grammar/flagdebt.go` - the F4 ledger: offline paths whose flags `RegisterCommandFlags` does not declare
- [ ] `internal/component/command/registry/flags.go` - `FlagSpec` (Name as the full token, e.g. `--family`; ValueHint says whether it takes a value) and `RegisterCommandFlags`; 11 registering files, used for completion
- [ ] `internal/test/commandflag/parse.go` - `Parse(fs, args)` returns `*ReportedError` with `ExitCode()`; the caller returns that code without printing again
- [ ] `internal/le/le/action/leaction.go` - `IsOption` (a word longer than one character starting with a dash), `IsHelpArg` (`help`, `--help`, `-h`, `-help`), `TrailingWordAsksForHelp`; `parameter.go` `trailingIsValue`, `trailingAsksForHelp` with the forwarded-argv place
- [ ] `cmd/ze/ze_core_dispatch.go` - `zeParseGlobalFlags`: hand-rolled loop over `--long` process options plus `-d`, `-V`, `-f`; `cmd/ze/dispatch.go` recognises `help`, `-h`, `--help`
- [ ] `internal/core/subdispatch/subdispatch.go` - `Dispatch`: `help`, `-h`, `--help` print usage; any other dash-leading first word goes to the default handler
- [ ] `internal/component/config/yang/cli/yang_data.go` - `optionGiven` deliberately matches `-name`, `--name`, `--name=value`
- [ ] `internal/component/l2tp/cli/show.go` - `clientFlags` uses `flag.NewFlagSet("ze l2tp "+verb, flag.ContinueOnError)` + `fs.Parse(args)` (which accepts `-user bob` via Go's `flag`, asserted in `show_test.go` `TestCmdShowUserFlag` "single-dash long form") with a manual trailing-flag loop over `fs.Args()` rejecting any dash-leading token other than `"-"` after the subcommand
- [ ] `internal/plugins/exabgp/main.go` - `ze exabgp plugin` passes `fs.Args()` to the child as its command line
- [ ] `cmd/ze-installer`, `cmd/ze-serial-shell` - `main` calls `disk.RunInitrd()` and `run()`; neither `cmd/` package reads `os.Args` (grepped, the packages they call not yet traced)
- [ ] `cmd/ze-docker-host/main.go` - a fourth `cmd/` program: as `systemctl` it hands `os.Args[1:]` to `dockerhost.RunShim`, whose supervisor (`internal/appliance/dockerhost/systemctl.go` `dispatch`) silently skips every dash-leading word

The readers above marked "grepped" were located by search and read only around the match; the design phase reads each one it changes in full.

**Behavior to preserve:**
- Every `--long` spelling an operator types today keeps working, with `--name value` and `--name=value` both accepted.
- Every declared single-letter short option (`-v`, `-a`, `-p 4`, `-d`, `-V`, `-f <file>`, `-h`) keeps working.
- A lone `-` stays a value meaning stdin or stdout (`internal/core/cliio`).
- Each command's help page and its exit status: 0 for a help request, 2 for a malformed option (`commandflag`), and each command's distinct post-parse statuses.
- Words after the first operand of a forwarding command (`ze exabgp plugin <cmd> [args]`, le's forwarded argv) belong to the child and are not judged.

**Behavior to change:**
- `-long` stops being accepted as `--long`.
- A dash-leading token is refused where a value is expected.
- The sixteen ExitOnError sets return to their entrypoint instead of exiting the process.
- Proposed, not yet approved: a short-option cluster (`-av`) read as `-a -v`; help pages printing long options with two dashes (Go's `PrintDefaults` prints one); a dash-leading operand refused unless the command forwards its operands.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Test-tool flag result helper | `internal/test/commandflag/parse.go` `Parse`, `ReportedError` | Parses a ContinueOnError set and hands help or a refusal back with its exit code, for 15 test-tool files | Extends: it becomes the shared parser, moved out of `internal/test` so product code may import it, and gains the GNU checks |
| Offline flag registry | `internal/component/command/registry/flags.go` `RegisterCommandFlags`, `FlagSpec` | Declares each offline path's flags (full token, value hint) for completion; F4 compares it with the parser | Does not apply as the parser: it covers 11 files of 115 and only describes flags. It stays the completion source |
| Grammar gate feeder 7 | `internal/le/cli/grammar/flags.go` `scanGoSurface`, `flagdebt.go` | Resolves every `flag.NewFlagSet` site by AST and judges F1-F4, with a debt ledger | Extends: gains the check that every site parses through the shared parser (AC-5), with any unconverted site tracked as named debt |
| le's option vocabulary | `internal/le/le/action/leaction.go` `IsOption`, `IsHelpArg`; `parameter.go` `trailingAsksForHelp` | Refuses a dash-leading value inside le's own grammar; forwarded argv is the child's | Does not apply directly: shipped `ze` never links `internal/le` (`TestNormalZeLinksNoInternalLe`). Its rule for what is an option and for forwarded argv is the model the shared parser follows, and le may later call the shared parser for `IsOption` |
| ze's process-option loop | `cmd/ze/ze_core_dispatch.go` `zeParseGlobalFlags` | Hand-parses `--server`, `--name`, `--token` and `-d`, `-V`, `-f` before the verb | Extends: already GNU-shaped (no single-dash long name); gains the dash-leading-value refusal for `-f`, `--server`, `--name`, `--token` |
| Sub-command dispatcher | `internal/core/subdispatch/subdispatch.go` `Dispatch` | Answers `help`, `-h`, `--help`; passes other dash-leading first words to the default handler | Does not change: the default handler's flag set judges the word |
| L2TP client flag helper | `internal/component/l2tp/cli/show.go` `clientFlags` | Uses `flag.NewFlagSet("ze l2tp "+verb, flag.ContinueOnError)` + `fs.Parse(args)` (accepting `-user bob` via Go's `flag`) followed by a manual trailing-flag loop over `fs.Args()` rejecting dash-leading tokens other than `"-"` | Replaces `fs.Parse(args)` with the shared GNU parser (which also rejects single-dash long names and trailing dash-leading operands, superseding the manual loop) |
| Hand-rolled option readers | `yang_data.go` `optionGiven`, `appliance/cmd_sign.go`, `config/schema/cli/main.go`, `iface/cli/migrate.go`, `doctor/answer.go`, others found by the census | Each reads dashes its own way; `optionGiven` accepts `-name` as `--name` | Replaces where they parse options (each goes through the shared parser or its option test); left alone where the dash test only validates a name |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `argv` reaching each program's `main`, then each `flag.FlagSet.Parse`.

### Transformation Path
1. `cmd/ze/main.go` `dispatchMain` takes `os.Args[1:]`; `zeParseGlobalFlags` consumes process options before the verb.
2. Dispatch reaches a root handler or a `subdispatch.Dispatcher`, which hands the remaining words to one command's function.
3. That function builds a `flag.FlagSet`, declares its flags and calls `fs.Parse` (or `commandflag.Parse` in test tools). Go accepts `-name` and `--name` alike, takes the next word as a value whatever it starts with, and stops at the first operand.
4. With ExitOnError, a help request or a bad option calls `os.Exit` inside `fs.Parse`; with ContinueOnError the error returns to the function, which picks an exit status.
5. `fs.Args()` (the operands) go on to the command, or to a child program for a forwarding command.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Operator ↔ program | argv | No |

### Changed-Wire Census

**Search evidence:** The changed wire is program `argv`. Scope: `*.go`, `*.ci`, `*.et`, `*.sh`, `*.py`, `*.yml`, `*.yaml`, `*.md`, `Dockerfile*`, `*.conf`, `*.json`, `*.service` and Makefiles, hidden directories included (`.github/`, `.claude/`), outside `vendor/`, `third_party/`, `gokrazy/`, `tmp/`, `plan/`, `rfc/`. Terms: every one of the 333 flag names the tree declares written with one dash (`-<name>`), plus a second search for any declared long name followed by a dash-leading value. Positive control: `test/managed/fleet-status.ci` passes `-plugin-port` to `le test fixture managed/fleet-status`, whose `flag.FlagSet` parses it today. Every hit was read and classified; hits targeting other programs (`go test`, `qemu`, `gobgp`, `nslookup`, `find`, `ip`, `ip6tables`, `openssl`, `stayrtr` argv in `docs/contributing/`, `docs/architecture/`, `ai/` and scripts) or non-option suffixes such as `name+"-peer"` belong to another program's wire and are excluded below.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `program argv` | writer | 10 `.ci` files: 7 under `test/managed/` (`fleet-diverged-doctor.ci`, `config-push-transactional.ci`, `dataplane-door-pushed-config-sees-command-line-plugin.ci`, `fleet-status.ci`, `client-cached-boot-hub-down.ci`, `client-first-start-from-init.ci`, `managed-hub-ca-trust.ci`) and 3 `test/plugin/pki-local-ca-*.ci` (`boot`, `inline`, `legacy-recovery`) | Pass `-plugin-port`, `-hub-port`, `-ssh-port`, `-hub-plugin-port`, `-hub-managed-port`, `-client-plugin-port`, `-scenario`, `-out`, `-expect-pki-ca` to `le test fixture managed/*` | Convert all 10 `.ci` files to `--` in the same work |
| same | writer | `internal/test/fixture/misc_fixture_managed_ca_trust.go` | Emits `-out` inside a generated `external { run ... }` line | Convert generated `run` line to `--out` |
| same | writer | `internal/test/perfrunner/run.go` and its tests | Passes `-sender-first` to `le perf send` | Convert to `--sender-first` |
| same | writer | `docs/guide/benchmarking.md` | Example invocation writes `-sender-first` | Convert doc example to `--sender-first` |
| same | writer | `internal/component/l2tp/cli/show_test.go` `TestCmdShowUserFlag` ("single-dash long form") | Passes `-user bob` to `cmdShow` expecting acceptance | Reverse expectation to a refusal; judged by `ze-test-judge` |
| same | writer | `internal/test/mock/irr/irr.go` usage prose | Prints `-empty-after-first`, `-fail-first`, `-delay-first`, `-query-log` in usage text | Convert usage prose to `--` |
| same | writer | Negative flag-value tests: `internal/component/iface/cli/main_test.go` (`--limit -1`), `internal/le/chaos/fuzz` (`--time-budget -1s`), `internal/test/cli/cmd_peer_test.go` (`--inject-per-update -1`), `internal/le/chaos/run` (`--stream-*-rate -0.1`) | Pass negative/dash-leading values expecting refusal | Preserve: the refusal moves into the shared parser and these tests keep proving it |
| same | writer | 11 `test/decode/*.ci` (`ze bgp decode ... -`) and `config set --reload -` | Pass lone `-` as stdin path (`internal/core/cliio`) | Preserve: a lone `-` is stdin/stdout, not an option |
| same | writer | External operators and scripts (outside repository) invoking `ze`, `le`, `ze-installer`, `ze-serial-shell`, `ze-docker-host` | Supply `--long`, single-letter short flags, lone `-`, and forwarded child operands (`ze exabgp plugin <cmd> [args]`) | Preserve `--long`, single-letter short flags, lone `-`, and forwarded operands; refuse `-long` and dash-leading flag values |
| same | reader | 115 `flag.NewFlagSet` call sites across `cmd/ze/`, `internal/component/*/cli/`, `internal/appliance/`, `internal/test/cli/`, `internal/test/fixture/`, `internal/plugins/local/`, `internal/perf/cli/`, `internal/le/` (including 16 `flag.ExitOnError` sites, 15 `internal/test/commandflag.Parse` callers, and `internal/component/l2tp/cli/show.go` `clientFlags`) | Parse argv with Go's `flag.FlagSet.Parse`, which accepts `-long` as `--long` and swallows dash-leading values | Adopt the shared GNU option parser at every site; convert all 16 `ExitOnError` sites to return exit codes to their entrypoints |
| same | reader | `cmd/ze/ze_core_dispatch.go` `zeParseGlobalFlags` | Hand-parses `--server`, `--name`, `--token`, `-d`, `-V`, `-f` before the verb (already rejects single-dash long names) | Extend with dash-leading-value refusal for `-f`, `--server`, `--name`, `--token` |
| same | reader | `internal/le/le/action/leaction.go` (`IsOption`, `IsHelpArg`, `TrailingWordAsksForHelp`) and `parameter.go` (`trailingIsValue`, `trailingAsksForHelp`) | Refuses dash-leading values inside `le`'s action grammar and preserves forwarded argv; `IsHelpArg` currently accepts `-help` | Align `-help` behavior once Thomas resolves A-5; keep forwarded-argv passthrough |
| same | reader | Hand-rolled option readers: `internal/component/config/yang/cli/yang_data.go` `optionGiven`, `internal/appliance/cmd_sign.go`, `internal/component/config/schema/cli/main.go`, `internal/component/iface/cli/migrate.go`, `internal/component/doctor/answer.go`, `internal/appliance/dockerhost/systemctl.go` `dispatch` | Read dash-prefixed tokens manually (`optionGiven` matches `-name` and `--name`; `systemctl.go` skips dash-leading tokens) | Replace with the shared parser or its option predicate where they parse options; preserve where dash checks only validate a name |
| same | reader | Child programs spawned by forwarding commands (`internal/plugins/exabgp/main.go` passing `fs.Args()` to child argv) | Receive every token after the first operand verbatim (including child options such as `--edited`) | Preserve: forwarding commands stop option parsing at the first operand and pass the remainder untouched |
| `go test binary argv` | writer | Developer or CI invoking `go test` with `-update`, `-update-golden`, `-golden-output`, `-port-ref` | Passes Go test-binary flags alongside Go's own `-run`/`-v`/`-race` | Preserve unchanged: `go test` binaries are not shipped programs (presented to Thomas) |
| same | reader | `flag.CommandLine` in `internal/test/golden` | Registers and parses test-binary flags through Go's `testing` flag set | Preserve unchanged: Go's `testing` harness owns `flag.CommandLine` |

### Integration Points
- Proposed: the shared parser (`commandflag` moved out of `internal/test`); every `flag.FlagSet` in cmd/ and internal/ parses through it.
- Feeder 7 of `./le cli grammar`: names any set that does not.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | |
| No unintended coupling (components stay isolated) | No | |
| No duplicated functionality (extends existing, does not recreate) | No | |
| Zero-copy preserved where applicable (refs, not copies) | No | |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | No shipped command legitimately takes a dash-leading value | measured across `internal/le`: every dash-leading string is either a test proving refusal or argv for an external command | A command breaks when the refusal lands | repeat the measurement over `cmd/` and every `internal/` CLI package | partly broken 2026-12-04: no flag declares a negative default; the only callers passing a dash-leading flag value are tests proving its refusal (Changed-Wire Census); but `ze exabgp plugin` forwards operands (child options such as `--edited`) and a lone `-` is a path. Both are kept: forwarded words are not judged, `-` is not an option |
| A-2 | One shared parser can serve all 110 sites | they all construct a bare `flag.FlagSet` today | The change is 110 edits rather than one seam plus 110 adoptions | read a sample across the ten areas | holds 2026-12-04: 115 sites, all `flag.FlagSet`; 98 already ContinueOnError and 15 already call `commandflag.Parse`, so adoption is a one-line change at each `fs.Parse` call plus the 16 ExitOnError conversions |
| A-3 | No programmatic caller passes `-long` to a ze binary | nothing measured yet | A script or test breaks silently | grep every `exec.Command` naming a ze binary, and every `.ci` fixture | broken 2026-12-04: ten `.ci` files, one fixture, the perf runner, one guide and one product test do (Changed-Wire Census). All are converted in the same work |
| A-4 | No operator workflow depends on Go's single-dash spelling of a product command | the product docs (`docs/guide/`) write `--long` everywhere the census looked; only `benchmarking.md` (an le tool) uses one dash | An operator's script breaks after upgrade | the census above over `docs/` | holds 2026-12-04 for the product; Ze is pre-release, so no shipped user exists |
| A-5 | `-help` is not help anywhere | `ai/rules/cli.md` and AC-4 say `-help` is the cluster `-h -e -l -p`, and no work starts | le's `IsHelpArg` (`internal/le/le/action/leaction.go`) answers `-help` as a help request "on an owner ruling, and because Go's own tools take it"; the ruling was not found in `plan/learned/037-le-cli-usability.md` | put to Thomas: does `-help` print the help page (exit 0) or refuse as a malformed cluster (exit 2)? | conflict, open |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | An internal caller already uses `-long` and starts failing | a test or `.ci` fixture going red | Validate A-3 before changing any parser |
| R-2 | Refusing a dash-leading value breaks a path that legitimately starts with a dash | a command refusing an operator's real input | A-1 measures it; `--` as an end-of-options marker is the GNU answer if one turns up |
| R-3 | 110 sites is wide enough that a partial landing leaves two grammars live | two commands disagreeing about `-long` | Land the seam and the gate together, so an unconverted site is visible rather than silent |
| R-4 | A set parsed through the seam keeps printing one-dash help (`PrintDefaults` is called directly in at least 5 files; how the other sets render help is not yet measured) | a help page showing `-name` | The seam owns the defaults printer; the gate or a test refuses a `PrintDefaults` call outside it |
| R-5 | Go stops at the first operand, so `ze cmd file -x` hands `-x` to the command as an operand and work starts | a trailing dash-leading word reaching a command as data | The seam refuses a dash-leading operand unless the command declares its operands forwarded |
| R-6 | A short-option cluster with a value letter (`-p4`, `-vp 4`) is misread | a cluster test failing | The seam reads a cluster left to right; a value-taking letter takes the rest of the word or the next word, as getopt does |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | An operator's flag stops being accepted, or a value they meant is refused. `ze appliance` is on the image build path |
| How is it reverted? | A single commit revert per area if the seam lands first |
| Who else touches this path? | `spec-le-publishes-its-command-surface` applies the same rule inside `le` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze appliance build -verbose` | → | the shared option parser | `TestASingleDashLongNameIsRefused` |
| a flag value given `-something` | → | the same parser's value check | `TestADashLeadingTokenIsNotAValue` |
| a new `flag.NewFlagSet` added anywhere | → | the `./le cli grammar` feeder | `TestEveryFlagSetGoesThroughTheSharedParser` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `-long` where `--long` is declared, in any shipped program | Refused with non-zero exit status, writing an error to stderr that names the offending token and distinguishes single-dash short options from double-dash long options | Declared single-letter short flags (such as `-h`, `-v`, `-V`, `-d`, `-f`, `-u`) and valid short-option clusters remain accepted because single-dash short options are valid GNU syntax; Go test-binary flags on `flag.CommandLine` (`internal/test/golden`) remain untouched because `go test` binaries are not shipped programs |
| AC-2 | `--long` | Accepted with the same parsed value and behavior as today, in both `--long value` and `--long=value` forms | All existing double-dash long options across every shipped program remain accepted; no double-dash spelling is removed |
| AC-3 | A dash-leading token where a value is expected | Refused with non-zero exit status in every program, writing an error to stderr that names the offending token and states that option values cannot begin with a dash | A lone `-` remains accepted as stdin/stdout (`internal/core/cliio`), and words after the first operand of a forwarding command (`ze exabgp plugin <cmd> [args]`, `le` forwarded argv) pass through verbatim because they belong to the child program |
| AC-4 | `-help` at any program | Treated as the malformed short-option cluster `-h -e -l -p` with a refusal on stderr and non-zero exit status, and no command work starts (pending owner resolution of A-5 for `le`'s `IsHelpArg`) | Explicit help spellings (`--help`, `-h`, and subcommand `help`) remain accepted with exit 0 as the canonical help register; no single-dash multi-letter help spelling survives once A-5 is settled |
| AC-5 | A `flag.NewFlagSet` constructed without the shared parser | `./le cli grammar` reports the site by file and symbol and fails the gate unless tracked in the named debt ledger | Sites explicitly listed in `internal/le/cli/grammar/flagdebt.go` remain reported with count and reason during incremental migration; no silent allowlist or untracked bare `flag.NewFlagSet` site survives |
| AC-6 | Help and a malformed option at the shipped command entrypoints backed by the sixteen identified process-exiting parsers | Each handler returns its result with the command-specific help or error. Verify return for each caller and complete diagnostic output at a real product process exit. Valid options retain their interpretation and post-parse failures retain their distinct statuses | No `flag.ExitOnError` call survives among the sixteen shipped flag sets in `internal/component/`; non-shipped test binaries outside those entrypoints are outside this criterion |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestASingleDashLongNameIsRefused` | [fill during design] | AC-1 | |
| `TestADashLeadingTokenIsNotAValue` | [fill during design] | AC-3 | |
| `TestEveryFlagSetGoesThroughTheSharedParser` | `internal/le/cligrammar/` | AC-5 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| N-A | this spec adds no numeric input | N-A | N-A | N-A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| [fill during design] | `test/` | an operator types a single-dash long name and is told which register it belongs to | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N-A | Scope is cli, no wire-visible change | N-A | N-A | |

## Files to Modify
- the 110 `flag.NewFlagSet` call sites, or the seam they adopt
- `internal/le/cligrammar/` - the feeder that keeps a new site from regressing
- `docs/architecture/cli/command-namespacing.md` - state the two registers

## Files to Create
- [fill during design: the shared option parser]

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| CLI commands/flags | Yes | every shipped program |
| CLI grammar (keyword before value) | Yes | `./le cli grammar` is the gate |
| Pipe completeness | N-A | no answer shape changes |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/cli/command-namespacing.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | DERIVED: `./le spec citation anchors spec plan/release/fixes/spec-gnu-option-syntax-across-every-program.md` |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the gate names every unconverted site
   - Tests: `TestEveryFlagSetGoesThroughTheSharedParser`
   - Files: `internal/le/cligrammar/`
   - Verify: the gate is red, naming all 110
2. **Phase: the seam** -- one parser that refuses a single-dash long name and a dash-leading value
3. **Phase: adoption** -- area by area, largest first, the gate shrinking each time
4. **Phase: the documentation states the two registers**

## Owned journal rows

| Class file | Date | Surface |
|---|---|---|
| `output-lost-to-an-exit-past-the-flush` | 2026-11-30 | Sixteen shipped flag-set constructors in config, plugin, BGP plugin and interactive CLI client packages |

## Known Limitations
- [fill during design]

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Files to Modify names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints

### Goal Gates (MUST pass)
- [ ] AC-1..AC-5 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] `./le verify worktree` passes
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/session/review.go`
- [ ] Learned summary written to `plan/learned/NNN-<name>.md`
- [ ] **Commit A:** code + tests + docs + spec + learned summary
- [ ] **Commit B:** `git rm plan/<spec>` only (commit A preserves the spec in history)
