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
| Updated | 2026-12-08 |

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
- `./le cli grammar` already reports flag-register violations as F1 to F4 (`FlagRegisterHit`, `internal/le/cli/grammar/report.go`), so the gate has a home and a report shape already. `functionFlagSets` (`flags.go`) already resolves each `flag.NewFlagSet` site and its receiver identifier per function, so a call on that receiver (`Parse`, `PrintDefaults`) is one more AST match.
- Census 2026-12-08 (HEAD `97cb8efe29`, `git grep "flag\.NewFlagSet("` over non-test `.go` files, comment lines excluded): 115 calls in 108 files under `cmd/`, `internal/` and `pkg/`, every one of them under `internal/` (38 directories, the eight `internal/test/mock/*` servers counted one each), plus 1 in `tools/kernel-builder/main.go`, 116 calls in 109 files in all. `cmd/ze` and `internal/le/cli/grammar` hold none. 16 `flag.ExitOnError` sites, exactly the Task's list; 15 non-test importers of `internal/test/commandflag`, all under `internal/test`. The census of 2026-12-07 (121 calls in 111 files) counted six comment lines and is withdrawn.
- Go's `flag` and GNU's conventions disagree on four points, each a `## Facts` row of `docs/architecture/cli/command-namespacing.md` with its source: Go reads `-name` as `--name` and `-abc` as one name; Go stops at the first operand where GNU reorders options after operands; Go answers an undeclared `-help` as help; Go's `PrintDefaults` prints one dash. The GNU conventions are summarised at `standards/gnu/short/gnu-program-argument-syntax.md` (enrolment `blocked`: the text is fetchable under the GFDL and not yet captured, so the facts carry the quotes).
- Options after the command word are a documented, tested behaviour: `ze signal stop --port 7022` (`docs/guide/command-reference.md`, "Options go before or after the command"; `TestSignalFlagsAfterCommand`) and `ze start [<config-file>] [options]` (`startUsage`). The seam therefore reorders as GNU's `getopt` does, in a set whose operands are plain words: an option is parsed wherever it stands before `--`.
- Negative configuration values are a documented, working behaviour: `ze config set <file> <path...> <value>` takes the value as its last operand (`cmd_set.go`, `fs.Args()[1:]`), and Go's `flag` stops at the first operand, so `priority -100` (the firewall chain `priority` leaf, YANG `int32`, `ze-firewall-conf.yang`; written `priority -100` in `docs/guide/firewall.md`, `-150` in `policy-routing.md`, `-300` in `migrating-from-vyos.md`, `-5` in `configuration.md`) reaches the command as data today. A set whose operands carry configuration paths or values therefore reads options only before its first operand, as a forwarding set does, and never judges a later word; only a set whose operands are plain words reorders (the operand-kind census under "The seam's contract", AC-15). Decided by the main session from how the design fits: a documented, working behaviour is never lost. The owner rule's sentence that no command takes a negative number, and its trailing-position sentence, were corrected by c4f85af39a, and its sentence that no option takes a negative number is corrected in this design phase for the chaos seed (AC-16) (`ai/rules/points/cli/cli-grammar-keywords-before-values/gnu-option-syntax-binds-every-ze-program.md`, `ai/META-DECISIONS.md` "Goal and scope": where a rule's wording would defeat its objective, the wording is corrected in the same turn).
- A-5 is answered by the owner rule in `ai/rules/cli.md`: "`-help` MUST NOT be read as a second spelling of `--help`" and "This binds `ze`, `le test`, `ze-installer`, `ze-serial-shell` and `le` alike". `IsHelpArg`'s comment claims an owner ruling for `-help` that was never found; the written rule is the later and binding statement.
- The other hand-rolled readers already obey the rule: `appliance/cmd_sign.go` refuses a dash-leading keyword and a dash-leading value by name, `config/schema/cli/main.go` `commandArguments` refuses every dash-leading token, `doctor/answer.go` refuses a dash-leading path except a lone `-`. Four do not: `yang_data.go` `optionGiven` and `internal/plugins/help/help_ai.go` `hasSection` match a one-dash spelling (`hasSection` trims every leading dash, so `-api` and `---api` name the `api` section); `cmd/ze/ze_core_start.go` `cmdStart` skips every dash-leading word it does not name, and `startConfigPath` takes the first other word as the config file, so `ze start -web 3443` starts with no web server from a config file named `3443`; it also takes `--mcp-token -x` as the token; the `./le` launcher's `check_name` accepts a dash-leading `--name` value (`./le --name -x` builds `bin/le--x`). `iface/cli/migrate.go` no longer exists.
- `internal/test/commandflag.Parse` already wraps `fs.Parse` and returns a `ReportedError` with the exit code (0 for help, 2 otherwise). 15 test-tool files use it. It is the seed of the shared parser, but it lives under `internal/test` and checks nothing about dashes.
- Go's `flag` cannot parse a short-option cluster (`-av`), stops at the first operand, and its `PrintDefaults` prints every flag with one dash. All three disagree with GNU syntax.
- Real callers already type single-dash long names: ten `.ci` files (`le test fixture managed/... -plugin-port`), `internal/test/perfrunner/run.go` (`-sender-first`), `docs/guide/benchmarking.md`, and one product test asserting the old form is accepted (`internal/component/l2tp/cli/show_test.go`, "single-dash long form").
- `ze exabgp plugin` forwards its operands to a child program (`fs.Args()` becomes the child argv), so a dash-leading word after the first operand is the child's, not ze's.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/appliance/cmd_initrd.go` - one `flag.NewFlagSet` per command, no shared parser
- [ ] `internal/le/cli/grammar/report.go` - the existing flag-register findings (`FlagRegisterHit`: file, line, command, rule, flag, message)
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
- [ ] `cmd/ze-installer`, `cmd/ze-serial-shell` (traced 2026-12-08) - `main` calls `disk.RunInitrd()` and `run()`. No `os.Args` reader and no `flag` set exists in either `cmd/` package, in `internal/install` (every package `ze-installer` reaches through `internal/install/disk`), or in the ze packages `disk` imports (`cmd/ze/install`, `internal/core/fetch`, `redact`, `rescueauth`, `subdispatch`, `textbuf`); `ze-serial-shell` imports no ze package. Neither program reads argv, so neither changes: the owner rule binds them, and they already obey it by taking no option
- [ ] `internal/component/config/cli/cmd_set.go`, `cmd_show.go`, `cmd_deactivate.go` (read 2026-12-08) - `config set` takes `<config-file> <path...> <value>` from `fs.Args()`, the value its last operand; `config show` and `config activate`/`deactivate` take the path tail `fs.Args()[1:]`. Go's `flag` stops at the config file, so a dash-leading path word or value (`priority -100`, the firewall chain `priority` leaf, `type int32`, `ze-firewall-conf.yang`) reaches the command as data today
- [ ] `internal/component/bgp/cli/encode.go` (read 2026-12-08) - `ze bgp encode [options] [route-command]` joins `fs.Args()` into the route text it encodes: its operands are configuration text
- [ ] `internal/analyze/dispatch.go` `helpAsked`, `usageExit` (read 2026-12-08) - a hand-rolled help reader: one word among `help`, `--help`, `-h`, `-help` answers the subcommand's usage with exit 0. Called by the MRT-file subcommands (`count.go`, `density.go`, `aspath.go`, `attributes.go`, `show.go`, `dump.go`, `routes.go`, `statistics.go`), which read every other word as an MRT file name
- [ ] `cmd/ze/ze_core_usage.go` (read 2026-12-08) - the `ze` usage page documents `ze start [--plugin <name>]... <config>`. `--plugin` is a process option of `ze` read by `zeParseGlobalFlags` before the verb; `cmdStart` does not read it, skips it as an unknown dash-leading word, and `startConfigPath` returns the plugin name as the config file, so the documented form starts the wrong file
- [ ] `cmd/ze/ze_core_start_drop.go` `shouldDeferCrashlogForRootStart` (read 2026-12-08) - a pre-dispatch argv scan that mirrors the process options' value-taking set only to decide whether root's crash log waits for the privilege drop; it starts nothing and refuses nothing, and `zeParseGlobalFlags` judges the same words right after it
- [ ] `le` launcher `uses_checkout_yang` (read 2026-12-08) - decides whether a stale action needs the checkout's YANG build; any word after `repo check generated` that is not a pipe makes it fall back to the selected build, so a trailing `-help` and `--help` are treated alike there, by word count, not as help
- [ ] `cmd/ze-docker-host/main.go` - a fourth `cmd/` program: as `systemctl` it hands `os.Args[1:]` to `dockerhost.RunShim`, whose supervisor (`internal/appliance/dockerhost/systemctl.go` `dispatch`) silently skips every dash-leading word
- [ ] `cmd/ze/ze_core_dispatch.go` `zeParseGlobalFlags` (read 2026-12-07) - the loop runs while the word starts with `--` or is `-d`, `-V` or `-f`; `-f`, `--server`, `--name`, `--token`, `--connect-timeout`, `--plugin`, `--pprof`, `--chaos-seed`, `--chaos-rate` each take the next word as their value whatever it starts with, and a missing value answers exit 1
- [ ] `internal/component/l2tp/cli/show.go` `clientFlags` (read 2026-12-07) - declares `user` and `u`, answers 0 for help and 1 for a malformed option, and refuses a dash-leading operand other than `-` itself with exit 1
- [ ] `internal/le/le/action/parameter.go` `trailingAsksForHelp` (read 2026-12-07) - a trailing help word asks for help where the next keyword would stand (`placeGrammar`), and, when it is dash-leading, at the end of a lone positional argv (`placeArgv`); in a keyword's value slot it is data, and a dash-leading word there is refused with exit 2 by `parseArguments`
- [ ] `internal/le/le/root/dispatch.go` `asksForUsage` (read 2026-12-07) - answers help for a trailing help word, asking the area's table which place the word stands in; dispatch refuses to start while any area holds no table (`requireEveryAreaHasATable`), so the not-declared branch serves only a name no area registered. Its comment lists `-help` among the four help spellings

- [ ] `internal/plugins/signal/main.go` `Run` (read 2026-12-08) - parses its set once before the command word and, because Go's `flag` stops at the first operand, a second time over the words after it, so `ze signal stop --port 7022` and `ze signal --port 7022 stop` are the same; a word left after both passes is refused (`refuseExtraArgument`), status `ExitNotRunning`. Documented in `docs/guide/command-reference.md` ("Options go before or after the command") and tested by `TestSignalFlagsAfterCommand` (`main_test.go`), whose third case shows a later option wins over an earlier one
- [ ] `cmd/ze/ze_core_start.go` `cmdStart`, `startConfigPath`, `startUsage` (read 2026-12-08) - a hand loop over `--cli`, `--web <port>`, `--web-only`, `--insecure-web`, `--mcp <port>`, `--mcp-token <token>` that ignores every other word; `startConfigPath` mirrors the value-taking options and answers the first word that is not dash-leading (or a lone `-`) as the config file; a second operand is ignored. The usage line is `ze start [<config-file>] [options]`. A missing value or a bad port answers 1; `--mcp-token` takes the next word whatever it begins with. The `start` root handler answers help only when the first word is a help word (`isHelpArg(args[0])`)
- [ ] `internal/plugins/help/help_ai.go` `hasSection` (read 2026-12-08) - `strings.TrimLeft(a, "-") == name`, so the positional `api`, the legacy `--api` (`ze help --ai --api`, `cmd/ze/ze_core_dispatch.go` "Deprecated alias") and the one-dash `-api` all select the section
- [ ] `tools/kernel-builder/main.go` `main` (read 2026-12-08) - the `ze-kernel-builder` program: one `flag.NewFlagSet("ze-kernel-builder", flag.ContinueOnError)` parsed with `fs.Parse(os.Args[1:])`, exit 2 on any parse error help included; `ze appliance` runs it inside the build container and the QEMU guest with two-dash options only (`internal/appliance/kernelbuilder/recipe.go`, the `ze-kernel-builder` argv and `guestBuildCommand`)
- [ ] `le` (the launcher script at the repository root), `--name` case and `check_name` (read 2026-12-08) - `--name <name>` and `--name=<name>` must come first; `check_name` refuses an empty name, a character outside `[A-Za-z0-9._-]` and `..`, exit 2, and accepts a name that begins with a dash
- [ ] `internal/component/iface/cli/link.go` `parseNameOnly`, `cmdMTU` (read 2026-12-08) - the shell commands `ze interface up`, `down`, `mtu`, `mac` (kept by the 2026-12-08 row of `docs/architecture/api/commands.md`) each pre-scan for a help word (`hasHelpFlag`), then parse a `flag.FlagSet` with no options and take their operands (`<name>`, `<name> <mtu>`, `<name> <mac>`) from `fs.Args()`, answering 1 for a malformed option or a wrong operand count
- [ ] The chaos seed, on its three surfaces (read 2026-12-08) - `cmd/ze/ze_core_dispatch.go` `zeParseGlobalFlags`, case `--chaos-seed`, parses the next word with `strconv.ParseInt`, so `ze --chaos-seed -1 start <config>` is accepted today; `internal/chaos/chaos.go` `ResolveSeed` turns `-1` into `time.Now().UnixNano()` and passes every other value through, a negative one included; `internal/component/bgp/config/loader.go` `injectChaos` resolves the bootstrap seed the hub stored from the command line, and `loader_create.go` resolves `ze.bgp.chaos.seed`, read with `coreenv.GetInt64`. The environment key is registered `env.TypeInt64` (`internal/component/config/environment.go`) and is also written from the config leaf `environment { chaos { seed } }` (`apply_env.go` `envPlumbingTable`), whose type is `int64` and whose description says "A seed of -1 takes the seed from the clock" (`internal/component/hub/yang/ze-hub-conf.yang`). `internal/core/env/invalid.go` judges a set value by its entry's type alone (`typeJudges`, `newInvalidValue`), and `ze doctor` offers `export <KEY>=<example>` as the fix. The nushell completion declares `--chaos-seed: int` (`internal/plugins/completion/nushell.go`). Documented: `docs/guide/chaos-testing.md` ("`-1` = time-based"), `docs/guide/operations.md` ("-1=time-based"), `docs/architecture/config/environment.md` ("-1 = time-based"). The only test that writes `-1` is `internal/chaos/chaos_test.go` `TestResolveSeed`
- [ ] `internal/component/l2tp/cli/show_test.go` `TestClientFlagsRejectsTrailingFlag` (read 2026-12-08) - asserts `tunnels --user alice` (and `-u`, and the two teardown verbs) is refused and nothing is forwarded, because Go's `flag` left the option unparsed and the daemon would answer for the default user

The readers above marked "grepped" were located by search and read only around the match; the design phase reads each one it changes in full.

**Behavior to preserve:**
- Every `--long` spelling an operator types today keeps working, with `--name value` and `--name=value` both accepted.
- An option written after the command word keeps working where it works today: `ze signal stop --port 7022` (documented, `TestSignalFlagsAfterCommand`, a later option still winning over an earlier one) and `ze start <config-file> --web 3443`.
- The shell commands `ze interface up`, `down`, `mtu` and `mac` keep their operands, help pages and exit statuses.
- Every declared single-letter short option (`-v`, `-a`, `-p 4`, `-d`, `-V`, `-f <file>`, `-h`) keeps working.
- A chaos seed of 0 or above keeps its meaning on every surface: `0` is off, and the same number replays the same faults.
- A lone `-` stays a value meaning stdin or stdout (`internal/core/cliio`).
- Each command's help page and its exit status: 0 for a help request, 2 for a malformed option (`commandflag`), and each command's distinct post-parse statuses.
- Words after the first operand of a forwarding command (`ze exabgp plugin <cmd> [args]`, le's forwarded argv) belong to the child and are not judged.
- Words after the first operand of a command whose operands carry configuration paths or values (`ze config set`, `show`, `activate`, `deactivate`, `ze bgp encode`) are data and are not judged: `ze config set <file> <path to a firewall chain> priority -100` keeps setting `-100`, as the firewall, policy-routing, VyOS-migration and configuration guides show (AC-15).

**Behavior to change:**
- `-long` stops being accepted as `--long`.
- A dash-leading token is refused where a value is expected.
- The sixteen ExitOnError sets return to their entrypoint instead of exiting the process.
- Decided by this design, from the GNU conventions `ai/rules/cli.md` names (the `## Facts` rows of `command-namespacing.md`): a short-option cluster (`-av`) read as `-a -v`; help pages printing long options with two dashes (Go's `PrintDefaults` prints one); an option parsed wherever it stands before `--`, operands kept in their order (GNU's reordering), in a set whose operands are plain words, so the second pass in `ze signal` is deleted; a set that forwards its operands to a child, or whose operands carry configuration paths or values, stops at its first operand instead, as Go's `flag` does today; an undeclared dash-leading word anywhere before `--` refused by name; `--` ends options; a unique prefix of a long option (GNU's abbreviation) refused as undeclared, its refusal naming the long option it abbreviates.
- `ze l2tp show tunnels --user alice` binds the user, as `ze l2tp show --user alice tunnels` does, instead of being refused: the refusal guarded against Go's `flag` leaving the option unparsed, and under the seam it is parsed. `TestClientFlagsRejectsTrailingFlag` changes with it, judged by `ze-test-judge` (AC-8).
- `ze start` parses its options through the seam: an undeclared or one-dash option (`-web`), a dash-leading value (`--mcp-token -x`) and a second operand are refused by name with status 1, where today the first is skipped, the second taken and the third ignored.
- `ze help ai` selects a section by its bare name or `--<name>` only: `-api` is refused naming `--api`.
- `./le --name -x` is refused by `check_name`: a value never begins with a dash.
- The clock-based chaos seed is spelled `time` on every surface, where it was `-1`: `ze --chaos-seed time`, `ze.bgp.chaos.seed=time` and `environment { chaos { seed time; } }`. Decided by the main session from the owner rule ("a value MUST NOT begin with a dash"), not a question: the `-1` spelling is a documented, working option value that the rule forbids, so it is respelled, and `-1` is not kept as a second spelling (`ai/rules/no-layering.md`). One parser in `internal/chaos` reads the seed's text on all three surfaces: `time` gives a seed taken from the clock, a decimal integer from 0 to 9223372036854775807 gives itself, and anything else (`-1`, any other negative number, other text) is refused naming `time`. `ResolveSeed` and its `-1` branch are deleted: the seed is resolved once, where its text is read, so the bootstrap seed `injectChaos` receives is already a number, and the seed Ze logs is the one a rerun types. `ze --chaos-seed -1 start r.conf` is refused, exit 1, naming `ze --chaos-seed time start r.conf`; `ze.bgp.chaos.seed=-1` leaves chaos off and is reported by the daemon's `env-values` check (`show doctor`, `doctor-env-invalid-value`) with the fix `export ZE_BGP_CHAOS_SEED=time`; `seed -1;` in the config is refused by the leaf's type, the union refusal listing `time` (AC-16). A negative seed other than `-1` was a fixed seed before and is refused now on the environment and config surfaces too, as it already is on the command line (AC-7): one domain on every surface, declared once
- `ze-kernel-builder --help` answers 0 (it answers 2 today, help included).
- `ze signal --help` answers 0 (it answers 1, `ExitNotRunning`, today, because `Run` returns that status on any `fs.Parse` error, `ErrHelp` included), as AC-4 requires of every help request.
- `-help` stops being help everywhere: Go's `flag` answers it as help in every flag set that does not declare `help`, le's `IsHelpArg` answers it, and so does `internal/analyze` `helpAsked` (`le mrt <subcommand> -help`). The tests that assert `-help` is a help request change with it, each judged by `ze-test-judge` (AC-4), found by `git grep '"-help"'` over every `_test.go` (2026-12-08): in `internal/le/le/root/dispatch_test.go`, `TestATrailingOptionThatIsNotTheQuestionReachesATableLessArea`, its "help question is still the question there, however it is spelled" loop (a trailing `-help` after a forwarder's child command, today answered by le's page and not carried, becomes a word carried to the area, as the options in the loop above it are), `TestATrailingHelpWordNeverReachesTheHandler`, its table-less `gating -help` row (no longer a help word, so it leaves the help-word list; on a table-less area a trailing word is the area's to judge, as the test above shows, and dispatch refuses to start while a real area holds no table), and `TestAHelpWordAfterAForwardingCommandReachesTheProgram` (its `-help` case stays a word handed to the program, as a forwarded word, not a help word); in `cmd/ze/root_launcher_test.go`, `TestLauncherBlocksStaleYANGTooling`, its "repository action help" case, whose `-help` is a help word only in its name (`uses_checkout_yang` falls back on any trailing word), so the case is respelled `--help`. The other tests that pass `-help` stay as written, because each already asserts it is refused in a value slot or kept as a child's word: `internal/le/le/action` `leaction_test.go` (three value-slot refusals) and `argv_test.go` `TestArgvKeywordKeepsEveryHelpWord`, `dispatch_test.go` `TestAnOptionIsRefusedInAValueSlotAnywhereOnTheLine`, `internal/le/job_forwarded_help_test.go`, `internal/le/migrated_exit_codes_batchb_test.go` and `internal/le/test/stressrepro` (exit 2); the REST, MCP and l2tp `cmd` tests pass `-help` as a YANG data value, which this spec does not touch.
- The `ze` usage page's `ze start [--plugin <name>]... <config>` becomes `ze [--plugin <name>]... start <config>`, the one form the code reads (`--plugin` is a process option of `ze`); `ze start --plugin <name> <config>`, which today starts the plugin name as the config file, is refused naming `--plugin` and that fix (AC-11).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Test-tool flag result helper | `internal/test/commandflag/parse.go` `Parse`, `ReportedError` | Parses a ContinueOnError set and hands help or a refusal back with its exit code, for 15 test-tool files | Extends: it becomes the shared parser, moved out of `internal/test` so product code may import it, and gains the GNU checks |
| Offline flag registry | `internal/component/command/registry/flags.go` `RegisterCommandFlags`, `FlagSpec` | Declares each offline path's flags (full token, value hint) for completion; F4 compares it with the parser | Does not apply as the parser: it covers 11 files of 115 and only describes flags. It stays the completion source |
| Grammar gate feeder 7 | `internal/le/cli/grammar/flags.go` `scanGoSurface`, `flagdebt.go` | Resolves every `flag.NewFlagSet` site by AST and judges F1-F4, with a debt ledger | Extends: gains the check that every site parses through the shared parser (AC-5), with any unconverted site tracked as named debt |
| le's option vocabulary | `internal/le/le/action/leaction.go` `IsOption`, `IsHelpArg`; `parameter.go` `trailingAsksForHelp` | Refuses a dash-leading value inside le's own grammar; forwarded argv is the child's; answers `-help` as help | Extends: `IsHelpArg` loses `-help` (A-5, decided by `ai/rules/cli.md`), and a trailing dash-leading word in a lone positional argv that is not a help spelling is refused. le keeps its own table grammar: shipped `ze` never links `internal/le` (`TestNormalZeLinksNoInternalLe`), and le's actions declare keywords, not flags. le's own `flag.FlagSet` sites (the two in `internal/le/interoplab/bgp`; `internal/le/cli/grammar` declares none) adopt the seam like every other |
| ze's process-option loop | `cmd/ze/ze_core_dispatch.go` `zeParseGlobalFlags` | Hand-parses `--server`, `--name`, `--token`, `--connect-timeout`, `--plugin`, `--pprof`, `--chaos-seed`, `--chaos-rate` and `-d`, `-V`, `-f` before the verb | Extends: already GNU-shaped (no single-dash long name reaches the loop); gains the dash-leading-value refusal for every option that takes a value, with the loop's existing exit status 1; `--chaos-seed` reads its value through the chaos seed parser, so `time` is accepted and `-1` is refused naming `--chaos-seed time` (AC-16). It stays hand-written because it consumes options only up to the verb and hands the rest on, which a whole-argv parser does not model |
| Chaos seed resolver | `internal/chaos/chaos.go` `ResolveSeed`; its callers `internal/component/bgp/config` `injectChaos` and the `ze.bgp.chaos.seed` read in `loader_create.go` | Maps the sentinel `-1` to a clock seed at each caller and passes every other number through, negatives included | Replaces: one seed parser in `internal/chaos` reads the text on every surface (`time`, or 0 to the int64 maximum) and resolves `time` where the text is read; `ResolveSeed` and the `-1` sentinel are deleted, not kept beside it (no layering) (AC-16) |
| Environment value judge | `internal/core/env/invalid.go` `typeJudges`, `newInvalidValue`; `InvalidValues`, read by the daemon's `env-values` doctor check (`checks_env_values.go`, `show doctor`) and `ze config environment`; documented in `docs/architecture/config/environment.md`, "Values ze could not use", and `docs/architecture/doctor-and-health-checks.md`, "Environment values ze could not use" | Judges a set value by its entry's declared type alone, and offers the type's example as the fix value | Extends: an `EnvEntry` may carry a judge of its own, supplied by the package that registers the key (whether a text fits, and the value its fix offers), which `InvalidValues` uses in place of the type's; `ze.bgp.chaos.seed` declares the chaos seed parser, so `-1` is reported with the fix `export ZE_BGP_CHAOS_SEED=time`. The env package names no key and no feature (AC-16) |
| Chaos seed config leaf | `internal/component/hub/yang/ze-hub-conf.yang`, `environment chaos seed`; `internal/component/config/apply_env.go` `envPlumbingTable` | An `int64` leaf whose description documents `-1`, copied into `ze.bgp.chaos.seed` | Extends: the leaf's type becomes a union of the enumeration `time` and an `int64` from 0 to its maximum, so `seed -1;` is refused by the union refusal (`yang.UnionRefusal`), which lists `time`; the plumbing row copies the text unchanged (AC-16) |
| Sub-command dispatcher | `internal/core/subdispatch/subdispatch.go` `Dispatch` | Answers `help`, `-h`, `--help`; passes other dash-leading first words to the default handler | Does not change: the default handler's flag set judges the word through the seam |
| L2TP client flag helper | `internal/component/l2tp/cli/show.go` `clientFlags` | Uses `flag.NewFlagSet` and `fs.Parse(args)` (accepting `-user bob` via Go's `flag`) followed by a manual trailing-flag loop over `fs.Args()` rejecting dash-leading tokens other than `-` | Replaces: `fs.Parse(args)` becomes the seam, which refuses the single-dash long name, binds a declared option after the subcommand and refuses an undeclared one, so the manual loop is deleted (no layering). Exit statuses 0 and 1 kept |
| Hand-rolled option readers | `yang_data.go` `optionGiven`; `appliance/cmd_sign.go`, `config/schema/cli/main.go` `commandArguments`, `doctor/answer.go` | `optionGiven` accepts `-name` as `--name`; the other three already refuse every dash-leading keyword or value by name | Replaces `optionGiven`'s one-dash match with the two-dash spelling only. The other three already obey the rule and do not change |
| MRT-tool help reader | `internal/analyze/dispatch.go` `helpAsked`, `usageExit` | One word among `help`, `--help`, `-h`, `-help` answers the subcommand's usage with 0; every other word of the eight MRT-file subcommands is opened as a file name | Extends: `helpAsked` drops `-help`, and the MRT-file subcommands refuse a dash-leading word other than a lone `-` (stdin, `mrt_stdin_test.go`) by name before opening any file, with their usage status 1; `-help` is refused naming `--help` (AC-4). A file whose name begins with a dash is named `./-x` |
| Root start crash-log scan | `cmd/ze/ze_core_start_drop.go` `shouldDeferCrashlogForRootStart` | Skips the process options and their values to see whether the verb is `start`, only to defer root's crash log until the privilege drop | Does not change: it decides no option and starts nothing, and `zeParseGlobalFlags` refuses a dash-leading value right after it (AC-7); a misread word there only defers a crash log by a few instructions |
| `ze` usage page | `cmd/ze/ze_core_usage.go`, the `ze` `helpfmt.Page` | Documents `ze start [--plugin <name>]... <config>`, a form no code reads | Replaces the line with `ze [--plugin <name>]... start <config>`; `--plugin` stays a process option of `ze` alone, not declared on `ze start`, because `cmdStart` receives plugins only from `zeParseGlobalFlags` and a second declaration would be a second place to name the option (AC-11) |
| systemctl shim | `internal/appliance/dockerhost/systemctl.go` `dispatch` | Skips every dash-leading word (`--system`, `--quiet`, `--no-block`) | Does not apply: the shim answers systemctl's argv, written by Lima's and Colima's scripts against systemctl's own option set, not Ze's register; its options have no effect on the guest by design |
| Signal's second parse pass | `internal/plugins/signal/main.go` `Run` | Parses the set before the command word, then again over the words after it, so options stand on either side | Replaces: the seam reorders options as GNU does, so one parse reads both sides and the second pass is deleted (no layering); the extra-argument refusal and `ExitNotRunning` stay |
| `ze start`'s option loop | `cmd/ze/ze_core_start.go` `cmdStart`, `startConfigPath` | A hand loop over six options that skips every other word, and a mirror of its value-taking options that picks the config file | Replaces: `ze start` declares its six options on a `flag.FlagSet` parsed through the seam; the config file is the set's one operand, so `startConfigPath` is deleted (no second list of value-taking options) |
| AI-help section match | `internal/plugins/help/help_ai.go` `hasSection` | Trims every leading dash before comparing | Replaces the trim with an exact match of `name` or `--name`; any other dash-leading word is refused before rendering |
| Kernel-builder flag set | `tools/kernel-builder/main.go` `main` | Go's `flag` over `os.Args[1:]`, exit 2 on any parse error | Extends: parses through the seam like every other set; its caller already writes two-dash options |
| Launcher build-name check | `le` (repository root) `check_name` | Refuses an empty name, a character outside `[A-Za-z0-9._-]`, and `..` | Extends: also refuses a name that begins with a dash. The launcher stays shell, consumed before any Go runs (`ai/META-DECISIONS-SITUATIONAL.md`, "Developer tooling"); no word is added |
| GNU conventions and Go's `flag` | `standards/gnu/short/gnu-program-argument-syntax.md`; `docs/architecture/cli/command-namespacing.md` `## Facts` | The contract the owner rule names, and the behaviour of the parser every set uses today | Extends: the seam is defined against these rows; the summary is new in this work, enrolment `blocked` until the text is captured |

## Design documents

The pages are derived by `./le spec design documents` from `## Subsystems changed` (226 pages, 130 decision rows, run 2026-12-08 after the chaos seed subsystems were added). Most rows are reached only because an adopting directory's files name the page in a `// Design:` header or a source anchor; each is judged against what this design changes, which is how argv options are parsed and refused, and nothing else.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/rules/cli.md` | CLI Grammar: Keywords Before Values | owner rule, the rule this spec enforces | "MUST NOT be read as a second spelling of" | agrees | `-help` is refused as a malformed cluster in every program, le included (AC-4); `--help` and `-h` stay help |
| `ai/rules/cli.md` | CLI Grammar: Keywords Before Values | owner rule | "asks a question, and it MUST NOT start work" | agrees | A trailing dash-leading word the set does not declare is refused by name and starts nothing, and a trailing `--help` or `-h` answers help and starts nothing (AC-3, AC-4, R-5). A trailing word a plain-word set declares as an option is that option (`ze start router.conf --cli`), as GNU reorders it, and a trailing word in a data or forwarding set's operands is data (`priority -100`, AC-15) or the child's (AC-9). The point was corrected by c4f85af39a, as `ai/META-DECISIONS.md` "Goal and scope" requires where a rule's wording would defeat its objective, to say what its reason already meant: the trailing dash-leading token that asks a question is one the program does not declare as an option, outside the operands it carries as configuration data or forwards to a child (`ai/rules/points/cli/cli-grammar-keywords-before-values/gnu-option-syntax-binds-every-ze-program.md`, rendered into `ai/rules/cli.md` by that commit) |
| `ai/rules/cli.md` | CLI Grammar: Keywords Before Values | owner rule | "a value MUST NOT begin with a dash" | agrees | The seam refuses a dash-leading option value, joined or separate, and so do `zeParseGlobalFlags`, `ze start` and the launcher's `--name` (AC-3, AC-7, AC-11, AC-13). This is Ze's rule, stricter than GNU's conventions, which do not forbid it (`standards/gnu/short/gnu-program-argument-syntax.md`). A configuration value carried as an operand (`priority -100`) is not an option value: the YANG type judges it, and the command reads no option after its first operand (AC-15). The point's sentence "no command takes one" was false for those operands and was corrected by c4f85af39a to say so. One option value did begin with a dash, the chaos seed's clock-based `-1`: it is respelled `time` on the command line, the environment key and the config leaf, and `-1` is refused naming `time` (AC-16), so the point's sentence "no option takes one" is corrected in this design phase to say what holds after the respelling |
| `docs/architecture/cli/command-namespacing.md` | What a `--flag` is never | page this spec modifies (Documentation row 12) | "name the token in the error and exit non-zero" | agrees | Every refusal names the offending token and exits non-zero; the page gains the two spellings, one dash for a short cluster and two for a long option, and that an option may stand before or after the operands |
| `docs/architecture/cli/command-namespacing.md` | Facts | page this spec modifies | "Go's `flag` package reads `-name` and `--name` as the same flag, looks a flag up by its exact name only, so `-abc` is one flag named `abc` and no prefix of a name is accepted, and takes the word after a flag that is not boolean as its value whatever that word begins with." | agrees | The seam exists because of this row: it judges each word against the set's declarations before `fs.Parse` sees it (AC-1, AC-3, R-6) |
| `docs/architecture/cli/command-namespacing.md` | Facts | page this spec modifies | "Go's `flag` package stops parsing at the first operand or after `--`, so an option written after an operand is left among the operands, unparsed." | agrees | The seam reorders, so `fs.Parse` only ever sees options; the signal command's second pass, which exists for this row, is deleted (AC-10) |
| `docs/architecture/cli/command-namespacing.md` | Facts | page this spec modifies | "Go's `flag` package answers an undeclared `-h`, `--h`, `-help` or `--help` as a help request (`ErrHelp`), and a set with `ExitOnError` exits the process with status 0 for it and 2 for any other parse error." | agrees | The seam answers `--help` and `-h` itself and refuses `-help` and `--h` before `fs.Parse` (AC-4); the sixteen `ExitOnError` sets return instead of exiting (AC-6) |
| `docs/architecture/cli/command-namespacing.md` | Facts | page this spec modifies | "Go's `FlagSet.PrintDefaults` prints every declared flag with one dash, `-name`, whatever its length." | agrees | The seam's option listing replaces `PrintDefaults` at every call site, and the gate refuses one outside it (R-4, AC-5) |
| `docs/architecture/cli/command-namespacing.md` | Facts | page this spec modifies | "GNU's conventions read an argument as an option when it begins with a dash, a one-dash token as a cluster of one-letter options (`-abc` is `-a -b -c`), an option argument either as the next token or joined to its letter (`-o foo` or `-ofoo`), a long option as `--name` or `--name=value`, a lone `-` as an ordinary operand, and `--` as the end of options, after which every argument is an operand even when it begins with a dash." | agrees | The seam's contract table rows for `--name`, clusters, `-p4`, a lone `-` and `--` follow it one for one |
| `docs/architecture/cli/command-namespacing.md` | Facts | page this spec modifies | "GNU's `getopt` and `argp_parse` reorder argv so options written among or after operands are parsed as if they came first, unless the `_POSIX_OPTION_ORDER` environment variable is defined, and GNU lets a user abbreviate a long option to any unique prefix." | agrees | The seam reorders as GNU does in a set whose operands are plain words; a forwarding set, and a set whose operands carry configuration paths or values, stop at their first operand as the POSIX order does (the operand-kind census); it reads no environment variable, because a program's grammar does not change with the caller's environment. It refuses an abbreviation, naming the long option it abbreviates: a declaration added later would change what an accepted prefix means, and no Ze parser ever accepted one, so nothing relies on it |
| `standards/gnu/short/gnu-program-argument-syntax.md` | No requirement rows | new in this work | "the design states them as Ze's own rule rather than as GNU's" | agrees | The seam implements those conventions with the two stricter points the summary names (no dash-leading value, no abbreviation); the summary holds no requirement row until its text is captured, so no test is tagged with one in this work |
| `docs/architecture/cli/root-namespace-grammar.md` | Decision: a seventh feeder for which register a token belongs to | derived | "the gate collects the populations they judge by parsing every Go source under" | agrees | The new finding is computed in the same single AST pass that already resolves every flag set; that pass widens from `cmd/ze` and `internal` to `cmd/`, `internal/`, `pkg/` and `tools/`, so `ze-kernel-builder`, `ze-installer`, `ze-serial-shell` and `ze-docker-host` are in its population, while F1 to F4 keep judging the population they judge today. The page edit (Documentation row 12) states the wider population |
| `docs/architecture/cli/root-namespace-grammar.md` | Decision: the debt is a ledger, never an allowlist | derived | "gate prints the whole ledger and its count on every run" | agrees | An unconverted site can only be a named, counted ledger entry; this spec converts every site, so the ledger for the new finding is empty at closure |
| `docs/architecture/config/environment.md` | Values ze could not use | derived, page this spec modifies (Documentation row 12) | "judges every registered entry against its declared `Type`" | agrees | Extends the judging this section describes: an entry may carry a judge of its own, supplied by the package that registers the key, used in place of its type's, so `ze.bgp.chaos.seed` accepts `time` and a refused value still reaches the `env-values` check with an export that fixes it (AC-16). The type vocabulary stays the one declaration of types; the section gains a sentence on the entry's own judge, and the `ze.bgp.chaos.seed` row says `time` |
| `docs/architecture/doctor-and-health-checks.md` | Environment values ze could not use | derived, page this spec modifies (Documentation row 12) | "judges every registered entry against its type" | agrees | The `env-values` check and its `doctor-env-invalid-value` warning are unchanged; only what judges the value widens to an entry's own judge, and the section says so |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived | "BGP family selection uses" | agrees | No command-grammar token changes; only process options are parsed differently |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | No configuration path changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "so that mixed setups remain possible once VRFs are added" | agrees | Unrelated: no data-plane verdict changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "by one verdict that is the same at each" | agrees | Unrelated: the mismatch verdict is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | Unrelated: no verifier or annotation changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs" | agrees | Unrelated: no selector value changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Unrelated: no filter chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Unrelated: no policy syntax change |
| `docs/architecture/core-design.md` | Design decisions | derived | "are BGP engine steps compiled into" | agrees | Unrelated: no engine step change |
| `docs/architecture/core-design.md` | Design decisions | derived | "use standard last-write-wins folding" | agrees | Unrelated: no next-hop folding change |
| `docs/architecture/core-design.md` | Design decisions | derived | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Unrelated: no next-hop set change |
| `docs/architecture/core-design.md` | Design decisions | derived | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Unrelated: no route origination change |
| `docs/architecture/core-design.md` | Design decisions | derived | "is published through one queryable implied-filter seam" | agrees | Unrelated: no implied-filter change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts. The configuration of one service never makes" | agrees | A malformed argv option refuses the command before any service exists; no service configuration is judged by the seam |
| `docs/architecture/core-design.md` | Design decisions | derived | "is superseded for the start" | agrees | Unrelated: start-time data-plane handling untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | Unrelated: essential-service boot policy untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "ze keeps only the management plane running" | agrees | Unrelated: mandatory-plugin boot failure handling untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "reaches the peers without the reactor lock" | agrees | Unrelated: no reactor change |
| `docs/architecture/core-design.md` | Design decisions | derived | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Unrelated: no peer failure reporting change |
| `docs/architecture/core-design.md` | Design decisions | derived | "An accepted configuration commit retries every BGP neighbour" | agrees | Unrelated: no commit retry change |
| `docs/architecture/core-design.md` | Design decisions | derived | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | Unrelated: no YANG change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Table-0 MPLS ingress pushes flow through" | agrees | Unrelated: no MPLS change |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | `internal/le/interoplab/bgp` only parses its flags through the seam; capability selection is untouched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison" | agrees | Unrelated: no comparison change |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race in spec #4" | agrees | Unrelated: no helper change |
| `docs/contributing/running-commands.md` | Design decisions | derived | "keeps its temp dirs in one directory on the drive that holds the per-user cache" | agrees | Unrelated: no temp directory change |
| `docs/contributing/running-commands.md` | Design decisions | derived | "The age floor below which the store trim" | agrees | Unrelated: no cache trim change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The pipe wins: a command path names the subject and stops" | agrees | Options stay process options; no option becomes a scope or rendering selector |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A pipe operation works on the answer of the command before it" | agrees | Unrelated: no pipe change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "reserve storage for its restart marker before it is needed" | agrees | Unrelated: no graceful-restart change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "a record holding scalar keys beside a nested list" | agrees | Unrelated: no rendering change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "views are declared command-owned pipe operations" | agrees | Unrelated: no BGP view change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "and interface/IP migration are declarative through configuration editing and" | agrees | Unrelated: `internal/component/iface/cli` only parses its existing flags through the seam; no interface command is added |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Checked against the design, not waved through: the four shell commands stay and keep their operands (`<name>`, `<name> <mtu>`, `<name> <mac>`), help pages and status 1 for a malformed option; their flag sets parse through the seam, which reorders nothing they declare (they declare no option) and refuses a dash-leading operand as an undeclared option, mapped to their existing status 1, where today `fs.Args()` hands it to the operand check, which also answers 1. Their help pre-scan stays answered: the seam answers `--help` and `-h` anywhere before `--`. No CLI interface command is added |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Each operational subject owns one rich, logically nested data tree" | agrees | No subject, data tree, default rendering or depth changes: the seam parses argv options of local programs, and no option becomes a view selector |
| `docs/architecture/api/commands.md` | Design decisions | derived | "are standard pipe commands across subjects" | agrees | No pipe is added, renamed or removed, and no option becomes a pipe's second spelling (`command-namespacing.md`, "What a `--flag` is never") |
| `docs/architecture/api/commands.md` | Design decisions | derived | "fits the terminal horizontally" | agrees | No renderer changes; the help pages the seam prints are usage text on stderr, not a command answer |
| `docs/architecture/meta/role.md` | Design decisions | derived | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | Unrelated: the role fixtures under `internal/test/fixture` only parse their flags through the seam; no OTC is written, rewritten or stripped |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Keep the raw IP address as the map key and inject" | agrees | Unrelated: no answer shape or decoration changes |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`peer` holds the configured peer name" | agrees | Unrelated: no peer row field changes |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Nest `show bgp rib` path attributes under `attributes`" | agrees | Unrelated: no route payload or pipe lookup changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The settings a client gives feature X" | agrees | Unrelated: no YANG node is added or moved |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Unrelated: no BFD leaf changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Standardize all BFD clients on the BGP form" | agrees | Unrelated: no BFD client grammar changes |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Preserve LLGR_STALE on every further advertisement" | agrees | Unrelated: no community handling changes |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "the Section 4.6 NO_EXPORT the GR egress filter adds is not dropped by the Suppress" | agrees | Unrelated: no egress filter changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "An install of Ze that is not a package lives under /usr/local" | agrees | Unrelated: no install layout change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "The launcher runs the latest installed version, unless an environment variable" | agrees | Unrelated: version selection untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "The systemd unit that ze install systemd writes runs the launcher" | agrees | Unrelated: unit content untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "Old versions are kept: installing a version removes no other" | agrees | Unrelated: removal policy untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "The version commands take the spelling the CLI grammar requires" | agrees | The same principle, applied to options: every program takes the spelling `ai/rules/cli.md` requires, with no exception kept |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "There is no install.sh" | agrees | Unrelated: no installer script added |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "Ze does not require root to run" | agrees | Unrelated: privileges untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "A first-release version directory holds ze alone" | agrees | Unrelated: directory content untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | Unrelated: unit generation untouched |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "The proposed alarm defaults apply together" | agrees | Unrelated: no alarm change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "for Resource high at reconnect" | agrees | Unrelated: no alarm change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "When a critical alarm becomes visible again after its cause clears" | agrees | Unrelated: no toast change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "For Force complete on a staged rollout" | agrees | Unrelated: no rollout change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "The post-release device page offers the same authorized alarm rows" | agrees | Unrelated: no page change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "Do not build the fleet interface in ze by default" | agrees | Unrelated: no build tag change; `cmd/ze` changes only `zeParseGlobalFlags` |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "it keeps the line intact and places an inline" | agrees | Unrelated: no implied display change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Everything on the bus is a participant named by its configuration path" | agrees | Unrelated: no bus change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "written on a participant replaces the destinations its messages have by registration" | agrees | Unrelated: no bus change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "limits who may address a participant" | agrees | Unrelated: no bus change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A send and a receive allow-list of message names" | agrees | Unrelated: no bus change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "compile into one filter per participant" | agrees | Unrelated: no bus change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The bus does not arbitrate between participants" | agrees | Unrelated: no bus change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "One display shows every registered default beside what the operator wrote" | agrees | Unrelated: no display change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Keep allowing plaintext gNMI on loopback" | agrees | Unrelated: no listener change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | Unrelated: no RIB switch change |
| `docs/architecture/fleet-config.md` | Design decisions | derived | "installs it on the running listener at that reload" | agrees | Unrelated: no reload change |
| `docs/architecture/fleet-config.md` | Design decisions | derived | "An authorized operator can commit the first or a later version of a declared device" | agrees | Unrelated: no fleet editing change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "refuse to start Looking Glass unless auth-mode" | agrees | Unrelated: no looking-glass change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Login form + session cookie (matching the web UI)" | agrees | Unrelated: no login change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | Unrelated: no API gating change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Enforce each authenticated user's RBAC profile" | agrees | Unrelated: no RBAC change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "is sent to the login page and returned to the page it asked for after login" | agrees | Unrelated: no redirect change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | Unrelated: no leaf renamed; a third-party flag the row names is not Ze's |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | Unrelated: no TLS change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Unrelated: no API transport change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "store the hash of the yang we pre-compiled" | agrees | Unrelated: no YANG cache change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A fresh download generates the built-in YANG cache on its first build" | agrees | Unrelated: no generated file tracked |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The interactive CLI and config editor follow shell key conventions" | agrees | Unrelated: the editor's keys are untouched; only `ze cli` argv parsing changes |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "The short form at the edge of the tree is a screen display only" | agrees | `ze config fmt` keeps its declared short option `-w`; no printed form changes |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A list the printer groups into one multi-entry block prints its entry on the" | agrees | Unrelated: no printer change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A validation hint whose line is the line that opens a context" | agrees | Unrelated: no hint change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A deactivated list entry never shares its key with another entry of the same list" | agrees | Unrelated: no key handling change |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "Configuration restore uses the active saved filter records in an existing backup" | agrees | Unrelated: restore logic untouched; its command parses its flags through the seam |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "During a live configuration restore, stage the selected configuration with its filter inputs" | agrees | Unrelated: staging untouched |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "Keep the BGP graceful-restart marker beside the database" | agrees | Unrelated: marker untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Every engine operation names the message it carries" | agrees | Unrelated: no engine operation change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Unrelated: no delivery change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "a plugin that only an optional dependency edge loads" | agrees | Unrelated: no boot policy change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "mints one internal, non-wire boolean grant" | agrees | The `ze exabgp plugin` run line keeps its two-dash options, so the endpoint the grant verifies is spelled as today; no grant is widened |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | Unrelated: no listener change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "The web and looking glass use the shared" | agrees | Unrelated: no certificate selection change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "A certificate that cannot be presented never stops ze from starting" | agrees | Unrelated: argv refusal happens before any listener exists |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "and the people calling it choose which to use" | agrees | Unrelated: no API transport change |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "starts each declared external program in query mode, never its run loop" | agrees | Query mode is selected by `ze.plugin.mode=declare` in the environment, not by an option; nothing changes there |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | derived | "run on a disk that already holds a finished Ze install, updates it" | agrees | Unrelated: install behaviour untouched |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | derived | "The ext4 format of the persistent partition carries metadata checksums" | agrees | Unrelated: no format change |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | derived | "installs the A/B layout: a boot partition, two root slots and one shared persistent partition" | agrees | Unrelated: no layout change |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | derived | "An installer never reformats the persistent partition without telling the operator first" | agrees | The answer option stays one long option of one spelling; the seam only refuses a one-dash spelling of it or a dash-leading value |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | derived | "it warns and still starts VPP" | agrees | Unrelated: no VPP change |
| `docs/features/interfaces.md` | Design decisions | derived | "claims every discovered device by default" | agrees | `ze init --confirm` keeps its two-dash spelling; the one-dash spelling is refused |
| `docs/features/interfaces.md` | Design decisions | derived | "takes only an explicit answer" | agrees | Unrelated: the confirmation prompt reads stdin, not argv |
| `docs/features/interfaces.md` | Design decisions | derived | "MAC address, and interface/IP migration are declarative through configuration editing" | agrees | Unrelated: no interface command added |
| `docs/architecture/route-selection.md` | Design decisions | derived | "resolves next hops against directly connected networks" | agrees | Unrelated: no RIB change |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | derived | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | Unrelated: no refusal accounting change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "answers a route refresh the way ExaBGP does" | agrees | Unrelated: no refresh change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "Use the 5.0 format for API 4 neighbor inspection" | agrees | Unrelated: no format change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | The wrapper stays the one runner; it declares its operands forwarded, so the script's own argv reaches it untouched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "The routes of a migrated ExaBGP script skip the RIB" | agrees | Unrelated: migration output untouched apart from option spelling it already writes with two dashes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "ExaBGP wrapper endpoints request" | agrees | Unrelated: no event transport change |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | derived | "The RIB owes no order between different prefixes it sends together" | agrees | Unrelated: no RIB change |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived | "For a declared device that has never connected" | agrees | Unrelated: no alarm change |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Graceful Restart and Long-Lived Graceful Restart use symmetric" | agrees | Unrelated: no YANG change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support" | agrees | Unrelated: no dampening added |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "runs the first flip immediately" | agrees | Unrelated: no re-advertisement change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | Unrelated: no re-advertisement change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "is published by the watch fan-out, the configuration reload and the establishment" | agrees | Unrelated: no link scope change |
| `docs/architecture/update-building.md` | Design decisions | derived | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | Unrelated: no session leaf change |
| `docs/architecture/update-building.md` | Design decisions | derived | "A condition-flip rebuild of a direct row" | agrees | Unrelated: no rebuild change |
| `docs/architecture/config/system-update.md` | Design decisions | derived | "A Ze release is named by calendar version with a two-digit year" | agrees | Unrelated: no release naming change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "D-1, a VPP API loss with the process alive, is resolved by the VPP lifecycle rules" | agrees | Unrelated: no VPP lifecycle change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "When Ze adopts the VPP, retained owners are read back by exact identity" | agrees | Unrelated: no adoption change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "This narrows the row" | agrees | Unrelated: no adoption change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "resolves on the VPP lifecycle" | agrees | Unrelated: no recovery change |
| `docs/architecture/appliance/self-update.md` | Design decisions | derived | "The automatic update is for Linux only" | agrees | Unrelated: no update change |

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
| same | reader | 116 `flag.NewFlagSet` calls in 109 files: 115 under `internal/` (`internal/component/*/cli/`, `internal/appliance/`, `internal/test/cli/`, `internal/test/fixture/`, `internal/test/mock/*`, `internal/plugins/*`, `internal/perf/cli/`, `internal/le/interoplab/bgp`, and the rest of the census), including 16 `flag.ExitOnError` sites, 15 `internal/test/commandflag.Parse` callers, `internal/component/l2tp/cli/show.go` `clientFlags` and `internal/plugins/signal/main.go` `Run`; and 1 in `tools/kernel-builder/main.go` (`ze-kernel-builder`) | Parse argv with Go's `flag.FlagSet.Parse`, which accepts `-long` as `--long`, swallows dash-leading values and leaves an option after an operand unparsed | Adopt the shared GNU option parser at every site; convert all 16 `ExitOnError` sites to return exit codes to their entrypoints; signal's second pass is deleted |
| same | writer | `internal/appliance/kernelbuilder/recipe.go` (the container argv and `guestBuildCommand`) | Writes `ze-kernel-builder --version ... --arch ... --profile ... --modules ... --out-dir ...` and the optional `--jobs`, `--patches-dir`, `--firmware-dir`, `--fragment`, every one with two dashes and a value that is a version, a word or an absolute path | Preserve: already GNU-shaped, and no value begins with a dash |
| same | reader | `cmd/ze/ze_core_start.go` `cmdStart`, `startConfigPath` | Hand loop over `--cli`, `--web`, `--web-only`, `--insecure-web`, `--mcp`, `--mcp-token`; skips every other dash-leading word; takes the first other word as the config file and ignores the rest | Replace with a declared set parsed through the seam (AC-11); `startConfigPath` deleted |
| same | reader | `internal/plugins/help/help_ai.go` `hasSection` | Matches a section name after trimming every leading dash | Exact `name` or `--name`; other dash-leading words refused (AC-12) |
| same | reader | `le` (repository root) `--name` and `check_name` | Accepts a dash-leading build name | Refuse it, exit 2, naming the value (AC-13) |
| same | reader | `cmd/ze/ze_core_dispatch.go` `zeParseGlobalFlags` | Hand-parses the process options (`-f`, `--server`, `--name`, `--token`, `--connect-timeout`, `-d`, `--plugin`, `--pprof`, `--chaos-seed`, `--chaos-rate`, `--mcp`, `--mcp-token`, `--web`, `--insecure-web`, `--web-only`, `--color`, `--no-color`, `-V`) before the verb; a single-dash long name never enters the loop | Extend with the dash-leading-value refusal for every option that takes a value |
| same | reader | `cmd/ze/ze_core_dispatch.go` `zeParseGlobalFlags`, case `--chaos-seed`, then `internal/chaos/chaos.go` `ResolveSeed` through `internal/component/bgp/config/loader.go` `injectChaos` | Takes `-1` as the clock-based seed, documented in `docs/guide/chaos-testing.md` and `docs/guide/operations.md`; the one dash-leading option value in use (searched 2026-12-08: no flag declaration under `cmd/`, `internal/`, `pkg/` or `tools/` has a negative default, `le chaos run --seed` is a `uint64`, and no other documented option value begins with a dash) | Respell as `time` (AC-16): `--chaos-seed time` is the clock seed, `--chaos-seed -1` is refused naming `ze --chaos-seed time start <config>`; `ResolveSeed` deleted |
| same | writer | `docs/guide/chaos-testing.md` (the `--chaos-seed <N>` row), `docs/guide/operations.md` (the `--chaos-seed <N>` row), `docs/guide/command-reference.md` (the `--chaos-seed <N>` row) | Document `-1` as the clock-based seed, or `<N>` alone | Convert to `time` in the same work (Documentation row 3) |
| same | writer | `internal/plugins/completion/nushell.go` and `testdata/ze.nushell.golden` | Declare `--chaos-seed: int`, which a nushell user's shell would refuse `time` against | Declare it `string`; the golden is regenerated and the change judged by `ze-test-judge` |
| `ze.bgp.chaos.seed` environment value and the `environment { chaos { seed } }` config leaf | reader | `internal/component/bgp/config/loader_create.go` (`coreenv.GetInt64`, `ResolveSeed`), `internal/component/config/environment.go` (`env.TypeInt64`), `internal/component/hub/yang/ze-hub-conf.yang` (`type int64`, description naming `-1`), `internal/component/config/apply_env.go` (copies the leaf into the key) | Take `-1` as the clock-based seed and any other negative number as a fixed seed; documented in `docs/architecture/config/environment.md` ("-1 = time-based") and `environment-block.md` ("0 = disabled") | Respell as `time` (AC-16): the seed parser reads the key, the entry's judge reports a refused value with the fix `time`, the leaf becomes a union of `time` and `int64` 0 to its maximum; both pages converted |
| same | writer | `internal/chaos/chaos_test.go` `TestResolveSeed` | Passes `-1` expecting a clock seed | Rewritten as `TestChaosSeedParse` over `time`, `42`, `0`, `-1` and other text; judged by `ze-test-judge` |
| same | writer | Configs and `.ci` files in the repository | None writes a chaos seed of `-1` (searched 2026-12-08 over `test/`, `docs/`, `cmd/`, `internal/`); `environment-block.md` shows `seed 0;` | Nothing to convert |
| same | reader | `internal/le/le/action/leaction.go` (`IsOption`, `IsHelpArg`, `TrailingWordAsksForHelp`) and `parameter.go` (`trailingIsValue`, `trailingAsksForHelp`) | Refuses dash-leading values inside `le`'s action grammar and preserves forwarded argv; `IsHelpArg` currently accepts `-help` | Drop `-help` from `IsHelpArg` (A-5, decided by `ai/rules/cli.md`); keep forwarded-argv passthrough |
| same | reader | Hand-rolled option readers: `internal/component/config/yang/cli/yang_data.go` `optionGiven`, `internal/appliance/cmd_sign.go`, `internal/component/config/schema/cli/main.go`, `internal/component/doctor/answer.go`, `internal/appliance/dockerhost/systemctl.go` `dispatch` | `optionGiven` matches `-name` and `--name`; `cmd_sign.go`, `commandArguments` and `answer.go` refuse dash-leading tokens by name; `systemctl.go` skips dash-leading tokens | Convert `optionGiven` to the two-dash spelling; preserve the three that already refuse; preserve the systemctl shim, whose argv is systemctl's |
| same | reader | Child programs spawned by forwarding commands (`internal/plugins/exabgp/main.go` passing `fs.Args()` to child argv) | Receive every token after the first operand verbatim (including child options such as `--edited`) | Preserve: forwarding commands stop option parsing at the first operand and pass the remainder untouched |
| `go test binary argv` | writer | Developer or CI invoking `go test` with `-update`, `-update-golden`, `-golden-output`, `-port-ref` | Passes Go test-binary flags alongside Go's own `-run`/`-v`/`-race` | Preserve unchanged: `go test` binaries are not shipped programs (presented to Thomas) |
| same | reader | `flag.CommandLine` in `internal/test/golden` | Registers and parses test-binary flags through Go's `testing` flag set | Preserve unchanged: Go's `testing` harness owns `flag.CommandLine` |

### Integration Points
- `internal/core/cliopt` `Parse`: every `flag.FlagSet` under `cmd/` and `internal/` parses through it, in place of `fs.Parse` and `commandflag.Parse`.
- Feeder 7 of `./le cli grammar`: names any set that does not, any `flag.ExitOnError`, and any `PrintDefaults` outside `internal/core/cliopt`.

### The seam's contract

| Input | Answer |
|-------|--------|
| `--name` or `--name=value` where `name` is declared | Accepted as today; a value-taking flag takes the next word or the text after `=` |
| `-x` where `x` is a declared one-letter flag | Accepted as today |
| `-abc` where every letter is a declared one-letter flag | Read as `-a -b -c`; a value-taking letter takes the rest of the word (`-p4`) or, when it is last, the next word (`-vp 4`) |
| `-word` where `--word` is a declared long name of the same set | Refused, exit 2, naming the token and `--word` as the fix, even when every letter is a declared one-letter flag (A-7) |
| `-word` where some letter is undeclared | Refused, exit 2, naming the token and the first undeclared letter |
| `-help` | Refused, exit 2: `e`, `l`, `p` are undeclared letters; the refusal names `--help`. No work starts |
| A value (next word or `=value`) that begins with a dash and is not a lone `-` | Refused, exit 2, naming the option and the value, stating a value never begins with a dash |
| A lone `-` | A value or an operand, as today (stdin or stdout through `internal/core/cliio`) |
| `--` | Ends options; every later word is an operand, a dash-leading one included (the GNU end-of-options marker, R-2) |
| `--help` or `-h`, anywhere before `--` (in a set that stops at its first operand, before that operand) | Help: the set's usage is printed to stderr, exit 0, no work, whatever else the line holds |
| Any of the forms above after an operand, before `--`, in a set declared to reorder (its operands are plain words) | Parsed as if it stood before the operands, which keep their order (GNU's reordering, a `## Facts` row of `command-namespacing.md`). Options are applied in the order written, so a later value of a single-valued option wins over an earlier one: `ze signal --port 8022 stop --port 9022` dials 9022, as `TestSignalFlagsAfterCommand` asserts today |
| Any word after the first operand, in a set declared to stop at its first operand (forwarding: `ze exabgp plugin`; configuration data: `ze config set`, `show`, `activate`, `deactivate`, `ze bgp encode`) | Passed to the caller untouched, a dash-leading one included (`priority -100`): options stop at the first operand, the POSIX order, as Go's `flag` does today |
| An undeclared `--word` before `--` (in a set that stops at its first operand, before that operand) | Refused, exit 2, naming the token (as Go's `flag` does today for a word before the first operand) |
| `--wor` where it is a unique prefix of a declared `--word` | Refused, exit 2, as undeclared; the refusal names `--word` as the fix. GNU accepts the abbreviation; Ze does not, because a declaration added later would change what an accepted prefix means |

The seam judges the words against the set's own declarations (`VisitAll`), so no flag name is listed anywhere but where the command declares it. It then hands `fs.Parse` the options it found, in the order written, followed by `--` and the operands, so every declared type, default and `flag.Value` keeps its parsing and an operand that begins with a dash after `--` is never read as an option. Its option listing prints each declared flag as `--name` (or `-x` for a one-letter flag) with its usage text and default, replacing `PrintDefaults` at every call site. Its result keeps `commandflag`'s contract: a reported error whose text is already on stderr and whose exit code is 0 for help and 2 otherwise; a caller whose command already answers another status for a malformed option (`clientFlags`, 1) maps it as it does today.

Each call to the seam names its set's kind, reorder or stop at the first operand: there is no default, so no site takes a kind by omission, and the census below is the list of those declarations, checked by the adoption review. A set's kind follows what its operands are, read from the code that consumes `fs.Args()` (census of 2026-12-08, the 116 sets of the Changed-Wire Census):

| Kind | Sets (file: set name) | Evidence of what the operands are |
|------|----------------------|-----------------------------------|
| Stop at the first operand: configuration data | `config/cli/cmd_set.go` "config set"; `cmd_show.go` "config show"; `cmd_deactivate.go` "config "+verb (`activate`, `deactivate`); `bgp/cli/encode.go` "encode" | `<config-file> <path...> <value>` and the path tail `fs.Args()[1:]`: YANG path words and leaf values, which a YANG type may make negative (`priority`, `int32`); `ze bgp encode [route-command]` joins `fs.Args()` into route text |
| Stop at the first operand: forwarding | `plugins/exabgp/main.go` "exabgp plugin" | `fs.Args()` becomes the child program's argv |
| Reorder: plain-word operands | `analyze` communities, download; `appliance` assemble, build, replace-cert, config, config-push, export, import, init, iso, kernel, key generate, push; `bgp/cli/decode_answer.go` decode; `config/cli` archive, completion, diff, dump, edit, fix, fmt, graph, history, import, list (and `cat <key>`), migrate, rollback, validate; `config/yang/cli` yang doc; `iface/cli` clear counters, up/down, mtu, mac, neighbors, routes, show; `kernelcap/loader` kernel module load; `l2tp/cli/show.go` show, tunnel, session; `plugin/cli/test_cmd.go` plugin-test; `resolve/cli` cymru, dns, irr, peeringdb; `tacacs/cli` show; `le/interoplab/bgp` exabgp-server; `perf/cli` compare, track; `plugins/exabgp` exabgp migrate; `plugins/host` show host; `plugins/isis/cli`, `plugins/ospf/cli`, `l2tp/cli` decode; `plugins/local` install, uninstall all, verify-release; `plugins/signal` signal, status; `test/cli` ci_runner, bgp, editor, le test exabgp, peer, replay, vpp, web; `test/mock` dns | Each consumes `fs.Args()` as file names, artifact or release names, interface names, MTU and MAC values, CIDRs, hex payloads (or a lone `-`), host names, ASNs, AS-set names, section names, subcommand words or test selectors: none of them is a configuration value, and a dash-leading one is a typo or an undeclared option. `ze interface mtu eth0 -5` is refused with its existing status 1 either way |
| Reorder: no operands | `appliance` initrd, unlock; `chaos/fuzz`; `chaos/orchestrator`; `bgp/cli/cmd_plugin.go` plugin cli; `cli/client` cli; `iface/cli` scan; `plugin/cli/cli.go` plugin <name>; `le/interoplab/bgp` speaker; `perf/cli` send; `plugins/init`, `passwd`, `provision`, `systemd`, `local` install/uninstall local; `plugins/diag` wireguard keypair; `plugins/env` env list; `test/cli` scale l2tp, lg, le test mcp, syslog, json-ip-bytes, httpd, vpp stub; `test/dnsquery` le dns query; the eight `test/fixture` sets; `test/mock` cymru, irr, peeringdb, radius, rpki, tacacs, rtr; `yang/cli` completion, tree; `tools/kernel-builder` | No `fs.Args()`, `fs.Arg` or `fs.NArg` read in the file, or a read that refuses any operand: reordering has nothing to move, and every dash-leading word is an option to judge |

A set added later declares its kind at its call, as these do.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Every flag set parses through `cliopt.Parse`, and feeder 7 refuses one that does not (AC-5) |
| No unintended coupling (components stay isolated) | Yes | `internal/core/cliopt` imports the standard library and `internal/core` only; it has no config lifecycle and no registry, so it is core (`ai/doors/system.md`, "Where a package lives"), and product code may import it, unlike `internal/test/commandflag` or `internal/le` |
| No duplicated functionality (extends existing, does not recreate) | Yes | `commandflag` is moved into the seam and deleted; `flag.FlagSet` stays the declaration surface; the manual loop in `clientFlags` is deleted |
| Zero-copy preserved where applicable (refs, not copies) | N-A | argv parsing at process start, off every hot path |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | The seam names no command; each command passes its own set and its own kind (reorder, or stop at the first operand), so no list of data or forwarding commands exists in the seam |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | The declared letters and long names come from the set itself (`VisitAll`); the gate finds sites by AST over the same population feeder 7 already resolves; `registry.RegisterCommandFlags` keeps its tokens (`--name`) unchanged |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | No shipped command legitimately takes a dash-leading option value, and no shipped command's plain-word operand legitimately begins with a dash | measured across `internal/le`: every dash-leading string is either a test proving refusal or argv for an external command | A command breaks when the refusal lands | repeat the measurement over `cmd/` and every `internal/` CLI package, for option values and for operands | broken for option values 2026-12-08: `ze --chaos-seed -1` takes a clock-based seed, documented in two guides, with its environment and config twins (`ze.bgp.chaos.seed`, `environment { chaos { seed } }`). The owner rule forbids that value, so it is respelled `time` on all three surfaces and `-1` is refused naming `time` (AC-16). The search of 2026-12-08 found no other: no flag declaration has a negative default, `le chaos run --seed` is a `uint64`, and every other caller passing a dash-leading flag value is a test proving its refusal (Changed-Wire Census). Broken for operands 2026-12-08: the configuration-data sets take a negative leaf value as an operand (`ze config set <file> ... priority -100`, `int32`, documented in four guides), `ze exabgp plugin` forwards child options such as `--edited`, and a lone `-` is a path. All three are kept: the data and forwarding sets stop at their first operand, so their later words are never judged (the operand-kind census, AC-15, AC-9), and `-` is not an option. The plain-word operand census found no legitimate dash-leading operand |
| A-2 | One shared parser can serve all 116 sites | they all construct a bare `flag.FlagSet` today | The change is 116 edits rather than one seam plus 116 adoptions | read every site's operand use (the operand-kind census) | holds 2026-12-08: 116 sites, all `flag.FlagSet`; 15 already call `commandflag.Parse` and 16 are ExitOnError, so adoption is a one-line change at each `fs.Parse` call, naming the set's kind, plus the 16 ExitOnError conversions |
| A-3 | No programmatic caller passes `-long` to a ze binary | nothing measured yet | A script or test breaks silently | grep every `exec.Command` naming a ze binary, and every `.ci` fixture | broken 2026-12-04: ten `.ci` files, one fixture, the perf runner, one guide and one product test do (Changed-Wire Census). All are converted in the same work |
| A-4 | No operator workflow depends on Go's single-dash spelling of a product command | the product docs (`docs/guide/`) write `--long` everywhere the census looked; only `benchmarking.md` (an le tool) uses one dash | An operator's script breaks after upgrade | the census above over `docs/` | holds 2026-12-04 for the product; Ze is pre-release, so no shipped user exists |
| A-5 | `-help` is not help anywhere | `ai/rules/cli.md` and AC-4 say `-help` is the cluster `-h -e -l -p`, and no work starts | le's `IsHelpArg` (`internal/le/le/action/leaction.go`) answers `-help` as a help request "on an owner ruling, and because Go's own tools take it"; the ruling was not found in `plan/learned/037-le-cli-usability.md` | the owner rule in `ai/rules/cli.md` ("`-help` MUST NOT be read as a second spelling of `--help`", "This binds ... `le` alike") | resolved 2026-12-07 by that rule, not a question for Thomas: `-help` refuses as a malformed cluster (exit 2) in every program, le included. le's `IsHelpArg` drops it |
| A-6 | After `IsHelpArg` drops `-help`, a trailing `-help` in le reaches `parseArguments` and is refused with exit 2 in every place but a lone positional argv | `trailingPlaceOf` answers `placeGrammar` for a word that is not a declared keyword, and `parseArguments` refuses such a word; `placeValue` is refused already | le starts an action with `-help` as its data | `TestLeTrailingSingleDashHelpIsRefused` over one area per place (grammar, value, lone argv, forwarded argv) | open until the test runs; the lone-argv place gains its own refusal in this spec, so the assumption covers only the grammar and value places |
| A-7 | A one-dash spelling of a declared long name is never also a valid cluster an operator meant | not measured; the design removes the dependence: a one-dash word equal to a declared long name of the same set is refused naming `--<name>`, even when each of its letters is a declared one-letter flag | A one-dash long spelling would be read as a cluster and change behaviour silently | `TestAOneDashLongNameIsRefusedEvenWhenItsLettersAreDeclared` | holds by design |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | An internal caller already uses `-long` and starts failing | a test or `.ci` fixture going red | Validate A-3 before changing any parser |
| R-2 | Refusing a dash-leading value breaks a path that legitimately starts with a dash | a command refusing an operator's real input | A-1 measures it; `--` as an end-of-options marker is the GNU answer if one turns up |
| R-3 | 116 sites is wide enough that a partial landing leaves two grammars live | two commands disagreeing about `-long` | Land the seam and the gate together, so an unconverted site is visible rather than silent |
| R-4 | A set parsed through the seam keeps printing one-dash help (`PrintDefaults` is called directly in at least 5 files; how the other sets render help is not yet measured) | a help page showing `-name` | The seam owns the defaults printer; the gate or a test refuses a `PrintDefaults` call outside it |
| R-5 | Go stops at the first operand, so `ze cmd file -x` hands `-x` to the command as an operand and work starts, and `ze cmd file --declared` drops the option unless the command parses a second time (`ze signal` does) | a trailing dash-leading word reaching a command as data, or an option after an operand having no effect | The seam reorders as GNU does: a declared option after an operand is parsed, an undeclared dash-leading word is refused by name, and only a set declared forwarding stops at its first operand. Signal's second pass is deleted (AC-10) |
| R-10 | Reordering turns a refusal some caller relied on into acceptance: `ze l2tp show tunnels --user alice` was refused on purpose | `TestClientFlagsRejectsTrailingFlag` going red | The refusal existed because the option was left unparsed and the daemon would answer for the default user. Under the seam the option binds, so the hazard it guarded is gone; the test is changed to assert the forwarded user is `alice` and that a trailing undeclared option is still refused with nothing sent, and `ze-test-judge` judges the change (AC-8) |
| R-6 | A short-option cluster with a value letter (`-p4`, `-vp 4`) is misread | a cluster test failing | The seam reads a cluster left to right; a value-taking letter takes the rest of the word or the next word, as getopt does |
| R-7 | A help page written by hand (a `helpfmt.Page`, a usage string) still spells an option with one dash | a help page or doc example showing `-name` | Adoption reads every set's `Usage` function and the help text it prints; `TestEveryHelpPageSpellsLongOptionsWithTwoDashes` runs each adopted set's help through the seam and refuses a one-dash multi-letter token in it |
| R-8 | A process-exiting set converted to return its code loses its help page or its distinct post-parse status | a command answering a different status after conversion | AC-6: each of the sixteen keeps its help text and statuses; the conversion changes only who exits, proven per command |
| R-9 | Refusing an undeclared dash-leading word breaks a command whose operand legitimately begins with a dash | a command refusing real input, such as `ze config set ... priority -100` | A-1 found such operands in two kinds of set: those whose operands carry configuration paths or values (`ze config set`, `show`, `activate`, `deactivate`, `ze bgp encode`) and the forwarding set (`ze exabgp plugin`). Both declare that they stop at their first operand, so no later word is judged and `priority -100` stays a value (AC-15). In a plain-word set `--` ends options (GNU), and a file whose name begins with a dash is written `./-x` |
| R-11 | A set is given the wrong kind: a data set declared to reorder refuses a negative value, or a plain-word set declared to stop leaves a trailing option unparsed | `priority -100` refused, or `ze signal stop --port 9022` dialling the default port | No default kind exists, so every call states one; the census names each set's kind from the code that reads its operands; AC-15 and AC-10 test one set of each kind through the real entry point |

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
| `ze config show --help`, `ze config show -help` (a former process-exiting set) | → | the seam, then the handler's return to `cmd/ze/main.go` | `test/ui/cli-gnu-option-syntax.ci` |
| `le test fixture managed/fleet-status --plugin-port <n>` | → | the seam in `internal/test/fixture` | `test/managed/fleet-status.ci` (converted) |
| `ze signal stop --port 9022` | → | the seam's reordering in `internal/plugins/signal` `Run` | `TestSignalFlagsAfterCommand` (its three cases kept as they are and green; it gains the `stop -port 9022` refusal case) |
| `ze config set <file> <path to a firewall chain> priority -100` | → | the seam stopping at the first operand of a configuration-data set, in `internal/component/config/cli` | `TestConfigSetKeepsANegativeValue`, and `test/ui/cli-gnu-option-syntax.ci` |
| `le mrt count-attrs -help` | → | `internal/analyze` `helpAsked` and the dash-leading refusal before any file opens | `TestMRTSubcommandRefusesADashLeadingWord` |
| `ze start <file> -web 3443`, `ze start --mcp-token -x` | → | `ze start`'s declared set through the seam | `TestStartRefusesWhatItDoesNotDeclare` |
| `ze help ai -api` | → | `hasSection` and the refusal before rendering | `TestAIHelpRefusesAOneDashSection` |
| `./le --name -x` | → | `check_name` in the `le` launcher | `TestLeLauncherRefusesUnsafeBuildNames` (`cmd/ze/root_launcher_test.go`, which runs the real launcher script), gaining a dash-leading case |
| `ze-kernel-builder -version 6.12` | → | the seam in `tools/kernel-builder` | `TestKernelBuilderParsesThroughTheSeam` |
| `ze --chaos-seed time start <config>`, `ze --chaos-seed -1 start <config>` | → | `zeParseGlobalFlags` and the chaos seed parser | `TestZeChaosSeedTakesTime` |
| `ze.bgp.chaos.seed=time` (or `environment { chaos { seed time; } }`) at BGP start | → | the seed parser in `loader_create.go`, then the chaos wrappers on the reactor | `TestChaosSeedFromTheEnvironmentTakesTime` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `-long` where `--long` is declared, in any shipped program | Refused with non-zero exit status, writing an error to stderr that names the offending token and distinguishes single-dash short options from double-dash long options | Declared single-letter short flags (such as `-h`, `-v`, `-V`, `-d`, `-f`, `-u`) and valid short-option clusters remain accepted because single-dash short options are valid GNU syntax; Go test-binary flags on `flag.CommandLine` (`internal/test/golden`) remain untouched because `go test` binaries are not shipped programs |
| AC-2 | `--long` | Accepted with the same parsed value and behavior as today, in both `--long value` and `--long=value` forms | All existing double-dash long options across every shipped program remain accepted; no double-dash spelling is removed |
| AC-3 | A dash-leading token where a value is expected | Refused with non-zero exit status in every program, writing an error to stderr that names the offending token and states that option values cannot begin with a dash | A lone `-` remains accepted as stdin/stdout (`internal/core/cliio`), and words after the first operand of a forwarding command (`ze exabgp plugin <cmd> [args]`, `le` forwarded argv) pass through verbatim because they belong to the child program |
| AC-4 | `-help` at any program, in an option position: Go's `flag` sets, le's `IsHelpArg`, and `internal/analyze` `helpAsked` (`le mrt count-attrs -help`) | Treated as the malformed short-option cluster `-h -e -l -p` with a refusal on stderr and non-zero exit status, and no command work starts, in `le` too (A-5, decided by `ai/rules/cli.md`); the refusal names `--help` as the fix. An MRT-file subcommand refuses it, and any other dash-leading word but a lone `-`, before opening a file, with its usage status 1. `ze signal --help` answers 0, where it answers 1 today. The four tests that assert `-help` is help (`internal/le/le/root/dispatch_test.go` `TestATrailingOptionThatIsNotTheQuestionReachesATableLessArea`, `TestATrailingHelpWordNeverReachesTheHandler`, `TestAHelpWordAfterAForwardingCommandReachesTheProgram`; `cmd/ze/root_launcher_test.go` `TestLauncherBlocksStaleYANGTooling`) change as Behavior to change says, each judged by `ze-test-judge` | Explicit help spellings (`--help`, `-h`, and subcommand `help`) remain accepted with exit 0 as the canonical help register; no single-dash multi-letter help spelling survives. A `-help` among a forwarding command's words after its first operand is the child's to judge (AC-3, AC-9), and a `-help` among a configuration-data set's words after its first operand is data (AC-15) |
| AC-5 | A `flag.FlagSet` parsed by `fs.Parse` or `commandflag.Parse` instead of the seam, a `flag.ExitOnError` set, or a `PrintDefaults` call outside `internal/core/cliopt` | `./le cli grammar` reports the site by file and line, with the fix (parse through `cliopt.Parse`), and fails the gate unless tracked in the named debt ledger; a converted site is not reported. The finding's population is every non-test Go source under `cmd/`, `internal/`, `pkg/` and `tools/`, so `tools/kernel-builder` and the other `cmd/ze-*` programs are judged | The ledger in `internal/le/cli/grammar/flagdebt.go` may hold named entries while adoption is in progress, printed with count and reason; at closure it holds none for this finding, because this spec converts every site. `flag.CommandLine` in Go test binaries (`internal/test/golden`) is not a shipped program and is not judged |
| AC-7 | `ze --server -x start`, `ze -f -x start`, and every other process option of `zeParseGlobalFlags` given a dash-leading value | Refused on stderr naming the option and the value, exit 1 (the loop's existing status), nothing starts | `ze -f - start` keeps reading the config from stdin, a lone `-` being a path; the clock-based chaos seed is `--chaos-seed time` (AC-16) |
| AC-16 | `ze --chaos-seed time start r.conf`, `ze --chaos-seed -1 start r.conf`, `ze --chaos-seed 42 start r.conf`; `ze.bgp.chaos.seed=time`, `ze.bgp.chaos.seed=-1`; a config holding `environment { chaos { seed time; } }`, then one holding `seed -1;` | `--chaos-seed time` starts with chaos on and a seed taken from the clock (non-zero, between the clock read before and after the parse), logged by `chaos self-test mode enabled` so a rerun can type it. `--chaos-seed -1` is refused before anything starts, exit 1, as an operator error naming `-1`, saying a value never begins with a dash and that the seed from the clock is spelled `time`, its fix line `ze --chaos-seed time start r.conf`. `ze.bgp.chaos.seed=time` (written directly or by the config leaf) gives a clock seed at BGP start; `ze.bgp.chaos.seed=-1` leaves chaos off, and the daemon's `env-values` check reports a `doctor-env-invalid-value` warning in `show doctor` naming the key, the value and the fix `export ZE_BGP_CHAOS_SEED=time`. The config with `seed time;` validates; the one with `seed -1;` is refused by `ze config validate` naming the leaf and the value, the refusal listing `time` among the accepted values (`validateUnionValue`). `ResolveSeed` and every `-1` branch are gone | `--chaos-seed 42` and `seed 42;` keep a fixed seed of 42, and `0` keeps chaos off, on every surface. A negative seed other than `-1` is refused on every surface, as AC-7 already refuses it on the command line |
| AC-8 | A declared option after an operand: `ze l2tp show tunnels --user alice`, `ze l2tp tunnel teardown all -u alice`; and an undeclared one: `ze l2tp show tunnels --bogus` | The declared option binds: the daemon command is forwarded as `alice`, exactly as for `ze l2tp show --user alice tunnels`. The undeclared one is refused by the seam naming the token, exit 1 (the command's existing status), and nothing is forwarded. `TestClientFlagsRejectsTrailingFlag` is changed to assert both, judged by `ze-test-judge` | `--help` and `-h` after an operand still answer help with exit 0; the usage line's "flags must precede the subcommand" is removed |
| AC-10 | `ze signal stop --port 9022`, `ze signal --host 192.0.2.3 stop --port 9022`, `ze signal --port 8022 stop --port 9022` | With the store seeded `192.0.2.1/7022` as `TestSignalFlagsAfterCommand` seeds it, they dial `192.0.2.1:9022`, `192.0.2.3:9022` and `192.0.2.1:9022` (the later `--port` winning), from one parse; `ze signal stop extra` is still refused by `refuseExtraArgument`, `ExitNotRunning`; `ze signal stop -port 9022` is refused naming `--port` | The documented "Options go before or after the command" stays true; the second `fs.Parse` is gone |
| AC-11 | `ze start router.conf --web 3443`, `ze start --cli router.conf`, `ze start -web 3443`, `ze start --mcp-token -x`, `ze start a.conf b.conf`, `ze start --wbe 3443`, `ze start --plugin ze.hostname router.conf`; and the `ze` usage page | The first two start as today, with the options applied wherever they stand. The others are refused on stderr naming the token (`-web` naming `--web`; `-x` as a dash-leading value; `b.conf` as a second config file; `--wbe` as undeclared; `--plugin` as an option of `ze` itself, the refusal naming `ze --plugin ze.hostname start router.conf` as the fix), exit 1, before `startprep.Run` or any store is opened. `ze start router.conf --help` answers the start help page with exit 0. The `ze` usage page prints `ze [--plugin <name>]... start <config>` where it printed `ze start [--plugin <name>]... <config>` | `ze start -` keeps reading the config from stdin (a lone `-` is an operand); `ze -f <file>` keeps calling `ze start`'s path with the file as its one operand; `ze --plugin ze.hostname start router.conf` and `ze --plugin ze.hostname -` keep loading the plugin, as today |
| AC-15 | A config file holding the firewall chain of `docs/guide/firewall.md` (`firewall { table publish { family ip; chain prerouting { type nat; hook prerouting; priority 0; policy accept; } } }`), then `ze config set <file> firewall table publish chain prerouting priority -100`, then `ze config show <file> firewall table publish chain prerouting` | The set exits 0 and the file holds `priority -100;` for that chain; the show prints `priority -100` and exits 0. Neither refuses `-100`, because a configuration-data set reads no option after its first operand | Options written before the config file keep their meaning as today; a dash-leading word before the config file is judged as an option (`ze config set -x <file> ...` refused naming `-x`); YANG still refuses a value outside the leaf's type or range, as today |
| AC-12 | `ze help ai api`, `ze help ai --api`, `ze help --ai --api`, `ze help ai -api`, `ze help ai ---api` | The first three select the API section as today. The last two are refused, exit 2, naming the token and `--api` as the fix; nothing is rendered | `--json` and the legacy `--ai` keep their meaning |
| AC-13 | `./le --name -x test unit all`, `./le --name=-x ...` | Refused by `check_name` before any build, exit 2, the message naming the value and saying a build name never begins with a dash, with `./le --name <name>` as the fix | `--name session`, `--name s-1`, and names with an inner dash keep working |
| AC-14 | `ze-kernel-builder -version 6.12`, `ze-kernel-builder --version -x`, `ze-kernel-builder --help` | The first two are refused, exit 2, naming the token; `--help` prints the option listing with two dashes and exits 0. The argv `ze appliance` writes (`recipe.go`) is accepted unchanged | Every two-dash option and its environment default keep working |
| AC-9 | `ze exabgp plugin --family ipv4/unicast ./script --edited -x` | The script is started with `--edited -x` as its own argv | Nothing after the first operand of a forwarding set is judged |
| AC-6 | Help and a malformed option at the shipped command entrypoints backed by the sixteen identified process-exiting parsers | Each handler returns its result with the command-specific help or error. Verify return for each caller and complete diagnostic output at a real product process exit. Valid options retain their interpretation and post-parse failures retain their distinct statuses | No `flag.ExitOnError` call survives among the sixteen shipped flag sets in `internal/component/`; non-shipped test binaries outside those entrypoints are outside this criterion |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestASingleDashLongNameIsRefused` | `internal/core/cliopt` | AC-1: `-verbose` refused, exit 2, stderr names `-verbose` and `--verbose` | |
| `TestAOneDashLongNameIsRefusedEvenWhenItsLettersAreDeclared` | `internal/core/cliopt` | A-7: a set declaring `a`, `b` and `ab` refuses `-ab` naming `--ab` | |
| `TestALongOptionKeepsBothValueForms` | `internal/core/cliopt` | AC-2: `--out x` and `--out=x` give the same value | |
| `TestAShortClusterIsReadLetterByLetter` | `internal/core/cliopt` | R-6: `-av`, `-p4`, `-vp 4` | |
| `TestSingleDashHelpIsAMalformedCluster` | `internal/core/cliopt` | AC-4: `-help` exit 2, stderr names `--help`; `--help` and `-h` exit 0 | |
| `TestADashLeadingTokenIsNotAValue` | `internal/core/cliopt` | AC-3: `--out -verbose` and `--out=-x` refused exit 2; `--out -` accepted | |
| `TestTheEndOfOptionsMarkerPassesDashOperands` | `internal/core/cliopt` | R-2: `-- -x` gives operand `-x` | |
| `TestATrailingDashWordAfterAnOperandIsRefused` | `internal/core/cliopt` | R-5: `file -x` refused when `x` is undeclared; `file --help` is help | |
| `TestAnOptionAfterAnOperandIsParsed` | `internal/core/cliopt` | GNU reordering: `file --out x` and `--out x file` give the same value and operands; `--out a file --out b` leaves `b`; `-- file --out x` gives three operands | |
| `TestAnAbbreviatedLongOptionIsRefusedNamingIt` | `internal/core/cliopt` | `--verb` with `--verbose` declared is refused, exit 2, naming `--verbose` | |
| `TestClientFlagsBindsATrailingOption` | `internal/component/l2tp/cli` | AC-8: `TestClientFlagsRejectsTrailingFlag` changed to assert `tunnels --user alice` forwards as `alice` and `tunnels --bogus` is refused with nothing forwarded (judged by `ze-test-judge`) | |
| `TestSignalFlagsAfterCommand` | `internal/plugins/signal` | AC-10: its three existing cases kept as they are and green with the second pass deleted; a new case refuses `stop -port 9022` naming `--port` | |
| `TestSignalHelpAnswersZero` | `internal/plugins/signal` | AC-4: `ze signal --help` and `ze signal stop --help` return 0 with the usage on stderr, where `Run` returns `ExitNotRunning` today | |
| `TestADataSetStopsAtItsFirstOperand` | `internal/core/cliopt` | AC-15, R-11: a set declared to stop at its first operand returns `file a b -100` and `file --x` as operands, and still refuses `-x file` | |
| `TestConfigSetKeepsANegativeValue` | `internal/component/config/cli` | AC-15: `cmdSet` on a firewall chain config writes `priority -100`, and `cmdShow` prints it | |
| `TestMRTSubcommandRefusesADashLeadingWord` | `internal/analyze` | AC-4: `count-attrs -help` and `count-attrs -x` return 1 naming the word (`--help` for `-help`) and open no file; `count-attrs --help` returns 0; `count-attrs -` reads stdin | |
| `TestStartUsageNamesPluginBeforeStart` | `cmd/ze` | AC-11: the `ze` usage page prints `ze [--plugin <name>]... start <config>`; `ze start --plugin ze.hostname router.conf` is refused exit 1 naming `ze --plugin ze.hostname start router.conf` | |
| `TestStartRefusesWhatItDoesNotDeclare` | `cmd/ze` | AC-11: `-web 3443`, `--mcp-token -x`, a second config file and `--wbe` refused exit 1 before any start step; `router.conf --web 3443` and `--cli router.conf` parse | |
| `TestAIHelpRefusesAOneDashSection` | `internal/plugins/help` | AC-12: `-api` and `---api` refused exit 2 naming `--api`; `api`, `--api` select the section | |
| `TestLeLauncherRefusesUnsafeBuildNames` | `cmd/ze` | AC-13: gains the cases `--name -x` and `--name=-x`, refused exit 2 with the dash-leading message | |
| `TestKernelBuilderParsesThroughTheSeam` | `tools/kernel-builder` | AC-14: `-version 6.12` and `--version -x` refused exit 2; the argv `recipe.go` writes is accepted | |
| `TestAForwardingSetPassesItsOperandsUntouched` | `internal/core/cliopt` | AC-9: words after the first operand are returned as given | |
| `TestTheOptionListingSpellsLongOptionsWithTwoDashes` | `internal/core/cliopt` | R-4: the listing prints `--name` and `-x` | |
| `TestEveryHelpPageSpellsLongOptionsWithTwoDashes` | `cmd/ze` | R-7: each adopted command's help page holds no one-dash multi-letter option token | |
| `TestEveryFlagSetGoesThroughTheSharedParser` | `internal/le/cli/grammar` | AC-5: a fixture source with `fs.Parse`, `flag.ExitOnError` and `PrintDefaults` gives three findings; one parsed by `cliopt.Parse` gives none | |
| `TestZeProcessOptionRefusesADashLeadingValue` | `cmd/ze` | AC-7: `--server -x`, `-f -x` refused exit 1; `-f -` accepted | |
| `TestZeChaosSeedTakesTime` | `cmd/ze` | AC-16: `--chaos-seed time` gives a non-zero seed between the clock reads around the parse; `--chaos-seed -1` exits 1 with stderr holding `ze --chaos-seed time start`; `--chaos-seed 42` gives 42 | |
| `TestChaosSeedParse` | `internal/chaos` | AC-16: `time` gives a clock seed; `42` and `0` give themselves; `-1`, `-5`, `9223372036854775808` and `soon` are refused, the refusal naming `time`. Replaces `TestResolveSeed`, whose `-1` cases it carries over as `time` (judged by `ze-test-judge`) | |
| `TestChaosSeedFromTheEnvironmentTakesTime` | `internal/component/bgp/config` | AC-16: with `ze.bgp.chaos.seed=time` the reactor gets the chaos clock, dialer and listener factory; with `ze.bgp.chaos.seed=-1` it keeps the real ones | |
| `TestAnEntryJudgeReportsItsOwnFix` | `internal/core/env` | AC-16: an entry registered with a judge has a refused value listed by `InvalidValues` with the judge's fix value, and a value its judge accepts but its type would not (`time`) is not listed | |
| `TestEnvironmentChaosSeedAcceptsTime` | `internal/component/config` | AC-16: a config holding `environment { chaos { seed time; } }` validates and sets `ze.bgp.chaos.seed` to `time`; `seed -1;` is refused, the refusal naming `time` | |
| `TestLeTrailingSingleDashHelpIsRefused` | `internal/le/le/action` | AC-4 and A-6 for le, one area per place | |
| `TestOptionGivenReadsOnlyTheTwoDashSpelling` | `internal/component/config/yang/cli` | `-name` no longer counts as `--name` | |
| `TestCmdShowUserFlag` | `internal/component/l2tp/cli` | AC-1: its "single-dash long form" case (`-user bob`) reversed to a refusal naming `--user` (judged by `ze-test-judge`) | |
| `TestEachFormerExitOnErrorCommandReturnsItsCode` | each of the four packages | AC-6: help returns 0 and a malformed option 2 from the handler, nothing exits | |
| `TestATrailingOptionThatIsNotTheQuestionReachesATableLessArea`, `TestATrailingHelpWordNeverReachesTheHandler`, `TestAHelpWordAfterAForwardingCommandReachesTheProgram` | `internal/le/le/root` `dispatch_test.go` | AC-4: `-help` leaves the help-word lists; after a forwarder's child command it is asserted carried to the area verbatim, as the options before it are; the table-less `gating -help` row leaves the help list; after `send` it is asserted handed to the program as a forwarded word (each judged by `ze-test-judge`) | |
| `TestLauncherBlocksStaleYANGTooling`, case "repository action help" | `cmd/ze` `root_launcher_test.go` | AC-4: the case's word becomes `--help`, the help word its name describes; what it proves (a trailing word sends a stale action to the selected build) is unchanged (judged by `ze-test-judge`) | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| N-A | this spec adds no numeric input | N-A | N-A | N-A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `cli-gnu-option-syntax` | `test/ui/cli-gnu-option-syntax.ci` | an operator runs the real `ze` binary: `ze config show -help` exits 2 naming `--help`; `ze config show --help` exits 0 with the whole help page on stderr; a one-dash long name and a dash-leading value are refused by name; `ze config set <file> firewall table publish chain prerouting priority -100` exits 0 and `ze config show` of that chain prints `priority -100` (AC-15); `ze --chaos-seed -1 start <file>` exits 1 naming `ze --chaos-seed time start`, and `ze config validate` of a config holding `environment { chaos { seed -1; } }` is refused naming `time` while `seed time;` validates (AC-16) | |
| the ten converted `.ci` files | `test/managed/`, `test/plugin/` | the fixtures start with `--plugin-port` and the other two-dash spellings, and pass as before | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N-A | Scope is cli, no wire-visible change | N-A | N-A | |

## Subsystems changed

The seam, the gate and the two hand-written option loops:
- `internal/core/cliopt` - new core leaf: the shared GNU option parser over a declared `flag.FlagSet`, its reported result with the exit code, the GNU-form option listing for help pages, and the forwarded-operands mode
- `internal/test/commandflag` - deleted: its 15 callers move to `internal/core/cliopt` (no layering, no second parser)
- `internal/le/cli/grammar` - feeder 7 gains the finding that names a flag set parsed outside the seam, a process-exiting flag set, or an option listing printed outside the seam
- `internal/le/le/action` - `IsHelpArg` drops `-help`, so a trailing `-help` reaches `parseArguments` and is refused by name with exit 2; at the end of a lone positional argv (`placeArgv`) a dash-leading word that is not `--help` or `-h` is refused rather than taken as data; the comments that bless `-help` are rewritten
- `internal/le/le/root` - the `asksForUsage` comment drops `-help` from the help spellings (no behaviour change beyond what `IsHelpArg` answers)
- `cmd/ze` - `zeParseGlobalFlags` refuses a dash-leading value for every process option that takes one; `ze start` declares its six options on a flag set parsed through the seam, its config file the set's one operand, and `startConfigPath` is deleted; the `ze` usage page's start line becomes `ze [--plugin <name>]... start <config>` (AC-11); `--chaos-seed` reads its value through the chaos seed parser (AC-16)
- `ai/rules/points/cli/cli-grammar-keywords-before-values` - the GNU-syntax point says the trailing dash-leading token that asks a question is one the program does not declare as an option, outside the operands it carries as configuration data or forwards, and that a configuration value carried as an operand is data (corrected by c4f85af39a); its sentence "no option takes one" now says no option takes a dash-leading value and that the chaos seed's clock seed is spelled `time` (corrected in this design phase; `ai/rules/cli.md`, `CORE.md` and `TRIGGERS.md` are regenerated from it)
- `internal/chaos` - one seed parser for every surface: `time` is a seed taken from the clock, a decimal integer from 0 to the int64 maximum is itself, anything else is refused naming `time`; `ResolveSeed` and its `-1` sentinel are deleted (AC-16)
- `internal/core/env` - an `EnvEntry` may carry a judge of its own (whether a text fits, and the value a fix offers), which `InvalidValues` uses in place of its type's judge; the package names no key (AC-16)
- `internal/component/config` - the `ze.bgp.chaos.seed` registration declares the chaos seed parser as its judge (AC-16)
- `internal/component/hub/yang` - the `environment chaos seed` leaf becomes a union of the enumeration `time` and an `int64` from 0 to its maximum; its description and help say `time` where they said `-1` (AC-16)
- `internal/component/bgp/config` - `injectChaos` takes the bootstrap seed as already resolved, and the `ze.bgp.chaos.seed` read goes through the chaos seed parser, leaving chaos off on a refused value (AC-16)
- `internal/plugins/completion` - the nushell completion declares `--chaos-seed: string`, so `time` completes and is not refused by the shell (AC-16)
- `internal/plugins/help` - `hasSection` matches `name` or `--name` exactly, and `ze help ai` refuses any other dash-leading word before rendering
- `tools/kernel-builder` - `ze-kernel-builder` parses through the seam
- `le` (the launcher script at the repository root) - `check_name` refuses a build name that begins with a dash

The adoption, one mechanical change per flag set (parse through the seam, naming the set's kind from the operand-kind census; the sixteen process-exiting sets also return their code):
- `internal/analyze` - also `helpAsked` drops `-help`, and the MRT-file subcommands refuse a dash-leading word other than a lone `-` before opening any file (AC-4)
- `internal/appliance`
- `internal/chaos/fuzz`
- `internal/chaos/orchestrator`
- `internal/component/bgp/cli`
- `internal/component/cli/client`
- `internal/component/config/cli` - `config set`, `show`, `activate` and `deactivate` declare that they stop at their first operand, so a configuration value such as `priority -100` stays data (AC-15)
- `internal/component/config/yang/cli` - also `optionGiven` stops matching the one-dash spelling
- `internal/component/iface/cli`
- `internal/component/kernelcap/loader`
- `internal/component/l2tp/cli` - the manual trailing-option loop in `clientFlags` is deleted: the seam binds a declared option after the subcommand and refuses an undeclared one (AC-8)
- `internal/component/iface/cli` is in the list above; for the shell `ze interface up`, `down`, `mtu` and `mac` the seam's help answer replaces the `hasHelpFlag` pre-scan, and their operands and statuses stay
- `internal/component/plugin/cli`
- `internal/component/resolve/cli`
- `internal/component/tacacs/cli`
- `internal/le/interoplab/bgp`
- `internal/perf/cli`
- `internal/plugins/diag`
- `internal/plugins/env`
- `internal/plugins/exabgp` - declares its operands forwarded
- `internal/plugins/host`
- `internal/plugins/init`
- `internal/plugins/isis/cli`
- `internal/plugins/local`
- `internal/plugins/ospf/cli`
- `internal/plugins/passwd`
- `internal/plugins/provision`
- `internal/plugins/signal` - the second parse pass is deleted: the seam reads options on both sides of the command word
- `internal/plugins/systemd`
- `internal/test/cli`
- `internal/test/dnsquery`
- `internal/test/fixture` - also the generated `run` line spells `--out`
- `internal/test/mock` - the eight mock servers, and the `irr` usage text
- `internal/test/perfrunner` - passes `--sender-first`

The callers that spell a long option with one dash (Changed-Wire Census):
- `test/managed` - seven `.ci` files
- `test/plugin` - three `pki-local-ca-*.ci` files

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | no config or RPC changes |
| YANG validation constraints | Yes | the `environment chaos seed` leaf becomes a union of `time` and `int64` 0 to its maximum (AC-16) |
| YANG custom validators | N-A | no leaf changes |
| CLI commands/flags | Yes | every flag set in the adoption directories (38 under `internal/` plus `tools/kernel-builder`); `cmd/ze` process options and `ze start`; the `./le` launcher's `--name` |
| CLI grammar (keyword before value) | Yes | `./le cli grammar` feeder 7 is the gate (AC-5) |
| Editor autocomplete | Yes | completion reads `registry.RegisterCommandFlags`, whose tokens are already `--name`, unchanged; the generated nushell completion types `--chaos-seed` as `string` so `time` is accepted (AC-16) |
| Functional test for new RPC/API | N-A | no RPC; the CLI functional test is `test/ui/cli-gnu-option-syntax.ci` |
| Pipe completeness | N-A | no answer shape changes |
| Env var registration | Yes | `ze.bgp.chaos.seed` keeps its key and gains the chaos seed parser as its judge, so `time` is accepted and `-1` reported with the fix `time` (AC-16) |
| Doctor check for runtime dependencies | N-A | no runtime dependency: the seam reads argv only |
| Doctor code per problem class | N-A | the one problem class is an argv refusal on stderr before any work or state exists, which `ze doctor` has nothing to observe; each refusal names the token, why, and the spelling that fixes it (`ai/rules/user-facing-errors.md`) |
| Prometheus counters/metrics | N-A | no observable state |
| BGP family surface (new SAFI / capability / attribute) | N-A | no BGP change |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | N-A | a correction of option parsing, no feature level changes |
| 2 | Config syntax changed? | Yes | `environment { chaos { seed time; } }` replaces `seed -1;` (AC-16): `docs/architecture/config/environment-block.md` (the `chaos` `seed` row: `time` is a seed from the clock) and `docs/architecture/config/environment.md` (the `ze.bgp.chaos.seed` row: "-1 = time-based" becomes "time = from the clock") |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`: state the GNU option spelling once (two dashes for a long option, one for a cluster, options before or after the operands of a command whose operands are plain words, options before the first operand of `ze config set`, `show`, `activate`, `deactivate` and `ze bgp encode`, whose later words are configuration data such as `priority -100`, `--` ends them), correct any one-dash example, and keep the `ze signal` paragraph "Options go before or after the command", which stays true; `ze start`'s refusals and `ze l2tp`'s trailing `--user` follow. `docs/guide/l2tp.md`, "Offline dispatcher": the sentences "The flag must come before the subcommand arguments (`ze l2tp show --user alice tunnels`), and one left in the positional tail is rejected rather than forwarded, so a misplaced `--user` never silently answers for the default user" become "The flag may stand before or after the subcommand arguments: `ze l2tp show --user alice tunnels` and `ze l2tp show tunnels --user alice` both log in as `alice`. An option the command does not declare is refused by name, and nothing is forwarded" (AC-8). The `ze` usage page (`cmd/ze/ze_core_usage.go`): `ze [--plugin <name>]... start <config>` (AC-11). `docs/guide/command-reference.md`, the `--chaos-seed <N>` row: `--chaos-seed <N>` or `--chaos-seed time` (AC-16) |
| 4 | API/RPC added/changed? | N-A | none |
| 5 | Plugin added/changed? | N-A | none |
| 6 | Has a user guide page? | Yes | `docs/guide/benchmarking.md`: `--sender-first`. `docs/guide/chaos-testing.md`, the `--chaos-seed <N>` row: "`-1` = time-based" becomes "`time` = a seed from the clock, which Ze logs"; `docs/guide/operations.md`, the `--chaos-seed <N>` row: "(0=off, -1=time-based)" becomes "(0=off, time=from the clock)" (AC-16) |
| 7 | Wire format changed? | N-A | argv only |
| 8 | Plugin SDK/protocol changed? | N-A | none |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | none |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/runner-architecture.md`: `commandflag` is replaced by `internal/core/cliopt` (its Facts row on the process-exiting baseline is updated when the sixteen sets return) |
| 11 | Affects daemon comparison? | N-A | none |
| 12 | Internal architecture changed? | Yes | `docs/architecture/cli/command-namespacing.md` "Which register a token belongs to": one dash is a short cluster, two dashes one long option, options before or after the operands, no value begins with a dash (its `## Facts` rows on Go's `flag` and GNU's conventions are written in this design phase); `docs/architecture/cli/root-namespace-grammar.md`: the new feeder-7 finding and its wider population (`cmd/`, `internal/`, `pkg/`, `tools/`); `docs/guide/developer-setup.md`: the launcher's `--name` refusal; `docs/architecture/config/environment.md`, "Values ze could not use", and `docs/architecture/doctor-and-health-checks.md`, "Environment values ze could not use": a registered entry may carry a judge of its own, used in place of its type's (AC-16); the owner rule's point `ai/rules/points/cli/cli-grammar-keywords-before-values/gnu-option-syntax-binds-every-ze-program.md` (its trailing-position sentence and its configuration-operand sentences corrected by c4f85af39a; its sentence "no option takes one" corrected in this design phase to say no option takes a dash-leading value and the chaos seed's clock seed is spelled `time`), rendered into `ai/rules/cli.md` by `./le ai rules update render` and into `CORE.md` and `TRIGGERS.md` by `./le ai rules update condensed` |
| 13 | Route metadata keys added/changed? | N-A | none |
| 14 | Prometheus counters added/changed? | N-A | none |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | N-A | none |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | DERIVED: `./le spec citation anchors spec plan/release/fixes/spec-gnu-option-syntax-across-every-program.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | every one-dash long option in `docs/` the Changed-Wire Census found (`docs/guide/benchmarking.md`) is converted |

## Design presentation

### What changes

Every program Ze ships reads its options the GNU way through one shared parser, `internal/core/cliopt`. Two dashes introduce one long option, one dash a cluster of one-letter options, and no option value may begin with a dash. `-verbose` is no longer a second spelling of `--verbose`: it is refused, and the refusal names `--verbose`. `-help` is refused as a malformed cluster in every program, `le` included, and names `--help`. A dash-leading word where a value belongs, or one the command does not declare, is refused by name before any work starts. An option may stand before or after the operands of a command whose operands are plain words, as GNU's `getopt` reads it, so `ze signal stop --port 7022` keeps working from one parse; a command that forwards its operands to a child (`ze exabgp plugin`), or whose operands carry configuration paths and values (`ze config set`, `show`, `activate`, `deactivate`, `ze bgp encode`), stops reading options at its first operand, as today, so `ze config set r.conf ... priority -100` keeps setting `-100`. Each command declares which of the two it is. Help pages list long options with two dashes. `ze start`, `ze help ai`, `ze-kernel-builder` and the `./le` launcher's `--name`, which read argv by hand or outside the census, follow the same rule. The one option value that began with a dash, the chaos seed's clock-based `-1`, is spelled `time` on the command line, in the environment and in the config, and `-1` is refused naming `time`. The sixteen config, plugin, BGP plugin and CLI client commands that exited the process from inside the parser now return their status to `cmd/ze/main.go`, so their output is flushed. `./le cli grammar` refuses a new flag set that bypasses the parser.

### Before and after

1. `ze appliance build -verbose`: before, accepted as `--verbose`. After, `error: "-verbose" is not an option: one dash starts one-letter options; use --verbose`, exit 2.
2. `ze appliance build --verbose`: unchanged.
3. `ze config show -help`: before, Go printed the help and exited inside the parser. After, refused as the cluster `-h -e -l -p`, naming `--help`, exit 2. `ze config show --help` prints the help page and returns 0 to `main`.
4. A value-taking option given `--output -verbose`: before, `-verbose` became the path. After, `error: --output cannot take "-verbose": a value never begins with a dash`, exit 2. `--output -` still means stdout.
5. `ze l2tp show tunnels --user alice`: before, refused by the command's own loop, because Go's `flag` left `--user` unparsed. After, the user binds, as in `ze l2tp show --user alice tunnels`; `ze l2tp show tunnels --bogus` is refused with exit 1 and nothing sent.
5a. `ze signal stop --port 7022`: unchanged for the operator, now one parse instead of two. `ze signal stop -port 7022`: before, accepted. After, refused naming `--port`.
5b. `ze start -web 3443`: before, started with no web server from a config file named `3443`. After, `error: "-web" is not an option: one dash starts one-letter options; use --web`, exit 1, nothing starts. `ze start router.conf --web 3443` works as before.
5c. `ze help ai -api`: before, the API section. After, refused naming `--api`, exit 2.
5d. `./le --name -x test unit all`: before, built `bin/le--x`. After, refused before any build, exit 2.
5e. `ze config set r.conf firewall table publish chain prerouting priority -100`: unchanged, the chain's priority is set to `-100`. `ze config set -x r.conf ...`: refused naming `-x`, as Go's `flag` refuses it today.
5f. `ze start --plugin ze.hostname router.conf`: before, started from a config file named `ze.hostname`. After, refused naming `--plugin`, with `ze --plugin ze.hostname start router.conf` as the fix, which the `ze` usage page now shows.
5g. `ze signal --help`: before, the help page and exit 1. After, the help page and exit 0.
5h. `le mrt count-attrs -help`: before, the usage page and exit 0. After, refused naming `--help`, exit 1, no file opened; `le mrt count-attrs --help` is the usage page with exit 0.
6. `le test fixture managed/fleet-status -plugin-port 1790` in a `.ci` file: converted to `--plugin-port 1790` in the same work.
7. `ze --server -x start`: before, `-x` became the hub address. After, refused naming `--server` and `-x`, exit 1.
7a. `ze --chaos-seed -1 start r.conf`: before, chaos with a seed taken from the clock. After, refused naming `-1` with the fix `ze --chaos-seed time start r.conf`, exit 1; that command takes the seed from the clock and logs it. `ze.bgp.chaos.seed=time` and `environment { chaos { seed time; } }` do the same; `-1` there is reported (environment) or refused (config) naming `time`.
8. `le test stress-repro run suite -help`: refused with exit 2 before and after; `le <area> -help` where it asked for help before now refuses naming `--help`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Replace `flag.FlagSet` with a hand-written getopt at 116 sites | Rewrites every declaration for no gain: the declared set already says which names exist and which take values, which is all the GNU checks need |
| Adopt `github.com/spf13/pflag` | A third-party dependency that also changes every declaration, under the owner's dependency rules, to get what a check in front of `fs.Parse` gives |
| A gate-only fix that bans one-dash spellings in source | Cannot see argv, so it cannot refuse a dash-leading value or a one-dash spelling an operator types |
| Keep `-help` as help in `le` | `ai/rules/cli.md` forbids it by name and binds `le` |
| Refuse every option after the first operand (POSIX order) | Breaks the documented and tested `ze signal stop --port 7022` and `ze start <file> --web <port>`; GNU's own parser reorders, so the owner rule's GNU syntax reads them as options |
| Reorder every set, configuration-data sets included | Refuses `ze config set <file> ... priority -100`, a value the YANG type allows, four guides document and the command accepts today: a documented, working behaviour would be lost |
| Declare `--plugin` on `ze start` as well | A second declaration of an option `zeParseGlobalFlags` already owns, and `cmdStart` receives plugins only from it; the usage line was the defect, not the parser |
| Keep `ze l2tp`'s refusal of a trailing `--user` through a third, refusing mode | The refusal guarded a parse that dropped the option; once the option binds there is nothing left to guard, and a third mode is machinery for one command |
| Exempt `--chaos-seed -1` from the dash-leading-value refusal | The owner rule names option values with no exception, and an exemption is the per-option list the seam exists to avoid; the value has a spelling that does not begin with a dash |
| Accept `time` and keep `-1` as a second spelling of it | Two spellings of one value on every surface, which `ai/rules/no-layering.md` forbids; on the command line `-1` would still be the refused dash-leading value |
| Keep negative fixed seeds on the environment and config surfaces | The command line refuses every negative seed (AC-7), so the surfaces would disagree on the seed's domain, and a `-1` written there would silently become a fixed seed instead of the clock seed it meant |
| Accept GNU's long-option abbreviations | A declaration added later changes what an accepted prefix means, so a script that worked starts doing something else; no Ze parser ever accepted one |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | none: every choice this design makes is answered by `ai/rules/cli.md`, the GNU convention it names, or the preservation list | - | - |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the gate names every site that bypasses the seam
   - Tests: `TestEveryFlagSetGoesThroughTheSharedParser`
   - Subsystem: `internal/le/cli/grammar`
   - Verify: the gate is red, naming the 116 parse sites (the one in `tools/kernel-builder` included), the 16 `ExitOnError` sets and the `PrintDefaults` callers
2. **Phase: the seam** -- `internal/core/cliopt`: `Parse` with its required kind (reorder, or stop at the first operand), the reported result, the option listing; `commandflag`'s 15 callers move to it and `internal/test/commandflag` is deleted
   - Tests: the `internal/core/cliopt` rows of the TDD plan
3. **Phase: the sixteen process-exiting sets** -- converted to the seam, each returning its code to its entrypoint (AC-6)
4. **Phase: adoption** -- directory by directory, largest first, the gate shrinking each time; `optionGiven`, `clientFlags` (AC-8), signal's second pass deleted (AC-10), `hasSection` (AC-12), `tools/kernel-builder` (AC-14), `ze exabgp plugin` forwarding; the census callers (`.ci`, fixture, perf runner, mock usage) converted in the same commit as the parser they call
5. **Phase: `cmd/ze` and `le`** -- `zeParseGlobalFlags` refuses dash-leading values (AC-7); the chaos seed parser replaces `ResolveSeed` on the command line, the environment key, its judge and the config leaf, with the guides converted (AC-16); `ze start` parses its declared set through the seam and `startConfigPath` goes (AC-11); `IsHelpArg` drops `-help` and the lone-argv refusal lands (AC-4, A-6); the launcher's `check_name` refuses a dash-leading name (AC-13)

Each phase carries its own page edit (`ai/rules/documentation.md`): phase 1 `root-namespace-grammar.md`, phase 2 `runner-architecture.md`, phase 4 `command-reference.md` and `benchmarking.md`, phase 5 `command-namespacing.md` ("Which register a token belongs to").

## Owned journal rows

| Class file | Date | Surface |
|---|---|---|
| `output-lost-to-an-exit-past-the-flush` | 2026-11-30 | Sixteen shipped flag-set constructors in config, plugin, BGP plugin and interactive CLI client packages |

## Known Limitations
- A long option cannot be abbreviated, as GNU allows: the refusal names the long option the prefix abbreviates (Alternatives set aside).
- The seam reads no `_POSIX_OPTION_ORDER` or `POSIXLY_CORRECT`: whether a command reorders is its own declaration (forwarding or not), never the caller's environment.
- The systemctl shim in `internal/appliance/dockerhost` keeps skipping dash-leading words: its argv is systemctl's, written by Lima's and Colima's scripts.
- `go test` binary flags (`-update`, `-run`) on `flag.CommandLine` stay Go's: a test binary is not a shipped program.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints

### Goal Gates (MUST pass)
- [ ] AC-1..AC-16 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The scoped tests of every package and functional suite the change reaches pass (no whole-tree verification: GitHub CI runs it)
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
