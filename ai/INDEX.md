# Ze Documentation Index

## Understand Existing Code (not change it)

Cold-start orientation. Read these to answer "what is here / where does it live"
before grepping. All three are DERIVED from the tree, and git tracks none of
them.

A `Write` or an `Edit` TOOL call on a file that feeds one removes it. A Bash
command that names one, or names a directory holding one, rebuilds it before
that command runs, so a grep reads the current code. A write that reaches the
file another way (`sed -i`, a heredoc, `git rebase`, `./le repo update`)
moves an input with no hook in the path and leaves the index PRESENT and stale.
Nothing rebuilds one that is present, and session startup does not render derived
artifacts even when absent: only a Bash command that names an index or its
directory materializes it on demand. A stale index stays stale until the next
`Write` or `Edit` to one of its inputs removes it, or until you run the generator
yourself. The `Read` and the `Grep` TOOL reach no hook and meet an absent index.
Ask the question from Bash instead
(`docs/contributing/navigating-the-code.md`).

| Question | Read |
|----------|------|
| Am I allowed to grep or spawn an agent for this yet? | `ai/rules/documentation.md` — not until the page below is read. The page answers most questions, and an investigation names the sentence that is silent or wrong |
| What does package X do? (one line each, all ~1,060 packages) | `ai/PACKAGE-MAP.md` |
| Which `.go` files implement design doc Y? | `ai/DOCS-TO-CODE.md` (doc-to-code projection of `// Design:` headers and `<!-- source: -->` anchors) |
| Which docs describe code path Z? | `ai/CODE-TO-DOCS.md` (code-to-doc projection of `// Design:` headers and `<!-- source: -->` anchors) |
| What symbols does Go file F declare, and at which positions? | `./le go symbols list path <file>`, read from the file alone with no package loaded; the positions feed `gopls definition` and `gopls references` (`docs/contributing/navigating-the-code.md`) |
| Why is the code shaped this way? | `plan/learned/DESIGN-HISTORY.md` |
| Which problems recur? | `plan/journal/` (one file per class; `./le spec journal report` prints classes with 2+ rows, their open rows and capture; a class is due when its rows counted since its capture reach the threshold the report prints, and due classes come first) |
| Which rule covers a topic? | `ai/rules/TRIGGERS.md` |
| Which `./le` command, action and typed parameter does a task need? | Run `./le help ai commands \| json` (every section: `./le help ai all \| yaml`); Tab completion for a shell is `./le completion bash\|zsh\|fish`. Both read the action tables (`docs/contributing/running-commands.md`, "The whole surface for an agent: `le help ai`") |
| How does data flow through a subsystem? | `docs/architecture/core-design.md` (START HERE), then the subsystem doc below |
| Fast subsystem orientation (entry→exit, with `file:line`) | `ai/digests/<subsystem>.md` — living flow digests; index + list in `ai/digests/README.md`. Anchors gated by `./le ai digest` |
| What must I respect before I edit a subsystem? (third-party plugins, the process boundary, the public `pkg/` API, its boundaries) | `ai/doors/system.md` (the single platform door), then the nearest enclosing `<subsystem>/README.md` and its primary design doc under `docs/architecture/` |

## I Want To...

| Task | Read first | Then |
|------|-----------|------|
| Find out how a surface works, before any search, grep, or agent | `ai/rules/documentation.md` | `ai/CODE-TO-DOCS.md` (file to pages), `ai/DOCS-TO-CODE.md` (page to files), the keyword map below. Investigate only what the page leaves silent or gets wrong |
| Resolve `@name`, empty address groups, `none` or `invert yes` | [Address group membership](../docs/architecture/config/yang-config-design.md#address-group-membership) | [Owner rulings](../plan/records/ruling-policy-address-group-everywhere.md), `internal/core/policygroup` |
| Trace `allow-from` and `deny-from` through service source access lists | [Service source access lists](../docs/architecture/config/yang-config-design.md#service-source-access-lists), [operator guide](../docs/guide/source-access-lists.md) | `internal/core/sourceaccess`, `internal/component/firewall/plugins/wireguard`, [DNS request path](../docs/architecture/dns/lan-resolver.md#request-path) |
| Trace existing plugin failures, service exclusions and configuration apply order | [Plugin failure decisions](../docs/architecture/core-design.md#plugin-failure-decisions) | [Current scope](../plan/records/ruling-essential-services-hold-boot.md#current-scope-2026-12-14), [apply order](../docs/architecture/config/apply-ordering.md#management-and-routing), [recovery](../docs/architecture/config/transaction-protocol.md#broken-plugin-recovery) |
| Keep a page true after a behavior change | `ai/rules/documentation.md` | The page edit lands in the same work as the code (`ai/rules/repo-maintenance.md` says which page). `/ze-close` verifies those edits, it does not start them |
| Understand the modular core | `ai/patterns/registration.md` | `docs/architecture/core-design.md` |
| Keep a plugin self-contained (removal test) | `ai/rules/plugins.md` | Remove the plugin and ALL its features vanish; other plugins and core keep working |
| Call another package's function directly from a plugin (not through RPC) | `ai/rules/plugins.md` | Check `p.IsInternal()`; guard with refuse-or-warn depending on how much value survives running external. Gated by `./le plugin boundary check` |
| Choose internal/core vs internal/component vs internal/plugins for a new package | `ai/rules/architecture.md` | Tier = dependency direction; engine placement gated by `./le arch tier check` |
| Test linux-only code (QEMU) | `ai/rules/platform-linux.md` | `ai/rules/testing.md` (Linux-Only Tests section) |
| Configure PPP authentication policy or LNS MRU | `docs/guide/l2tp.md`, `docs/guide/pppoe.md` | Transport config, derived defaults, negotiation, proxy admission, reload, and negotiated session output |
| Prove built-in VPN facilities on Ze's native kernel | `docs/architecture/testing/qemu-integration.md` (“VPN facilities without module loading”) | `./le test qemu vpn-kernel`; kernel proof, not product WireGuard configuration-commit proof |
| Fix a failing test, gate, demo, or user-visible problem | `ai/rules/completion.md` | Implement the missing behavior at the source, never route around it |
| Editor child FD protocol and cooperative cancellation | `docs/architecture/testing/runner-architecture.md` | `internal/test/editorcase/worker.go`; registered as hidden `le mock editor-case` |
| Decide how much machinery a fix or feature needs (KISS, MVP, over-engineering) | `ai/rules/simplicity.md` | The simplest FULLY CORRECT answer, nothing beyond it. Cuts machinery, never correctness. A second problem gets its own spec, never an extra branch in this fix |
| Modify wire encoding | `ai/rules/performance.md` | `docs/architecture/buffer-architecture.md` |
| Add route processing | `ai/rules/architecture.md` | `docs/architecture/core-design.md` |
| Run a control-plane-only box or benchmark the route path without kernel FIB writes (`fib dummy` / `fib-dummy`) | `features/fib-dummy.md`, `docs/guide/configuration.md` | `internal/plugins/fib/dummy/`, `docs/guide/benchmarking.md`, `test/perf/configs-route-path/ze.conf` |
| Detect and auto-mitigate a DDoS flood | `docs/guide/ddos-mitigation.md` | `ddos-detect` characterizes the attack (family + vector) from `traffic-usage`/`flow-export`; `ddos-local`/`ddos-flowspec` install surgical rules; `show flow recent` inspects the flow ring |
| Detect behavioral security anomalies (exfil, C2, scanning) | learned `1046`/`1048`/`1049` | Neutral facts in `internal/component/trafficfeature` (fan-out, out/in ratio, entropy, beaconing) on `internal/core/stats`; `anomaly/detect` (report-only) scores per-entity deviation + cohort rarity into incidents (`show anomaly`); `anomaly/shape` responds shadow-first (per-source rate-limit, arm/auto-revert/kill-switch, `show anomaly-shape`). Separate security domain from `ddos`. |
| Provide or extend first-hop gateway redundancy (VRRP) | `docs/guide/vrrp.md` | RFC 9568/3768 in `internal/plugins/vrrp/` (self-contained plugin) with the per-group virtual-MAC macvlan in `internal/component/iface/macvlan.go`; extend within the self-contained `internal/plugins/vrrp/` plugin |
| Implement an RFC | `ai/rules/rfc-compliance.md`, `ai/rules/rfc-conformance.md` | `docs/contributing/rfc-implementation-guide.md` |
| Enrol an RFC, or change its public support row | `ai/skills/ze-rfc.md` | Both are declared in the `## Meta` table of `standards/rfc/short/<stem>.md`, step 6b. `./le rfc update` generates `standards/rfc/enrolled.txt`, `standards/rfc/not-enrolled.txt` and `docs/features/rfc-status.md` from every summary. A hand edit to one of the three is lost at the next run |
| Prove an RFC MUST is enforced (tag a test, coverage gate) | `ai/skills/ze-rfc.md` | Tag the test `RFC requirement: <id> <polarity>` (both polarities); `./le rfc check` gates coverage; `./le rfc update` writes `standards/rfc/requirements/<stem>.md` for that RFC's rows and `ai/RFC-REQUIREMENTS.md` for the index over all of them; a NEW tag also owes a discrimination proof in the same change (`./le rfc record`); audit with `/ze-rfc-audit` |
| Get help for any development skill | `docs/contributing/claude-code-cheatsheet.md` | Append `help` or `?` to see usage without starting the workflow. |
| Catch up on a task or the project | `ai/skills/ze-status.md` | `/ze-status help` lists the task briefing, `full`, `progress` and `project` views. |
| Follow review findings across rounds | `ai/skills/ze-review.md` | Keep each finding ID until an independent reviewer reports its outcome with evidence. |
| Write a spec | `ai/rules/planning.md` | `plan/templates/TEMPLATE.md` (design-time only; placeholders are legal at `skeleton`, blocked from `design` on); choose the work folder, priority and release reason through `plan/README.md` |
| Close a spec (audit, goal validation, review gate, pre-commit evidence) | `ai/rules/completion.md` | `plan/templates/TEMPLATE-CLOSURE.md`, appended by `/ze-close` at step 1; every Pre-Commit sub-table needs an evidence row |
| Record design risks and assumptions | `ai/rules/planning.md` (Risks & Assumptions) | A-N/R-N tables in `plan/templates/TEMPLATE.md`; validate during /ze-implement audit |
| Add a feature, tool, self-check, verification gate, or test infrastructure | `ai/rules/repo-maintenance.md` | Update docs, rules, indexes, and verification paths in the same change |
| Change a web or looking-glass template, handler, or route, or prove its bytes did not move | `ai/patterns/web-endpoint.md` | `go test ./internal/component/web ./internal/component/lg` runs the template, handler, and Go-markup captures. Capture a deliberate change with `go test -run 'Test(Web|LG).*GoldenOutput' ./internal/component/web ./internal/component/lg -update-golden`, then read the diff |
| Change graphical configuration actions or the browser CLI | `docs/guide/config-editor.md`, `docs/architecture/web-interface.md` | `internal/component/web/graphical_actions.go`, `cli_terminal.go`; browser journeys in `test/web/` |
| Edit an offline backup in the browser | `docs/guide/web-interface.md` (Offline backup workspace) | `/backups/`; `internal/component/web/backup_workspace.go` |
| Recover an unreadable pending change file remotely | `docs/guide/web-interface.md` (Resilience), `docs/architecture/web-interface.md` (Per-User Editor) | `/config/recover`; `internal/component/cli/editor_change_recovery.go`, `internal/component/web/handler_config_recovery.go`; explicit account-scoped confirmation |
| Compare Ze with other products | `ai/rules/writing.md` | Cite every claim, link code or official feature docs, label uncertainty, and add hide-column controls for wide product matrices |
| Add or change an agent behavior rule | `ai/rules/repo-maintenance.md` | Put shared Ze rules in `ai/rules/` and startup pointers in `ai/INSTRUCTIONS.md` |
| Reorganize YANG tree | `./le yang migration path-refactor operation <remove|rename|move> ...` | Add `apply` only after reviewing the preview |
| Move a package between tiers | `./le go module move source <path> destination <tier-or-path>` | Add `apply` only after reviewing the preview |
| Rename the module path (host or owner change) | `./le go module rename to <module> [from <module>]` | Add `apply` after the preview, then follow the native command's reported regeneration list |
| See which rule covers a topic | `ai/rules/TRIGGERS.md` | Every rule with the situation that makes it apply; read the listed file before acting |
| Understand Ze vs standard Go | `ai/rules/architecture.md` | Buffer-first, registration, YANG, etc. |
| Know which hooks will check my code | `ai/rules/repo-maintenance.md` | Pre-flight compliance checklist |
| Edit the website or presentations | `docs/contributing/gh-pages.md` then `website/AI.md` | Source layout, generation target, adding a talk |
| Refresh the animated README demo | `docs/contributing/gh-pages.md` (README animation and terminal playback) | Site builds derive the SVG from the dashboard recording |
| Assign website card colors | `website/style-guide/index.html#sg-category` | Shared subject categories, matching controls, neutral content and independent status colors |
| Write, change, or record a terminal demo or video | `docs/contributing/terminal-demos.md` then `docs/contributing/gh-pages.md` | What the recording shows and its tone, then how it is built and rendered |
| Write or revise prose in Thomas's voice | `ai/skills/ze-author.md` | Precise claims, personal voice, and iterative editing with approved wording |
| Write or revise blog articles | `ai/skills/ze-author.md` then `ai/skills/ze-blog.md` | Reader understanding, article argument, and the connected story of Ze development |
| Write and publish an update report | `ai/skills/ze-update-report.md` | Draft in Product Manager Zeledon voice, update `website/`, post the approved messages to `ze-news`, and verify site/feed/homepage output |

## By Task Type

### Adding a Feature

| Feature kind | Read first | Then read | Cross-cutting |
|---|---|---|---|
| CLI command | `ai/patterns/cli-command.md`, `docs/architecture/cli/output-and-pipes.md` | `ai/rules/cli.md`, `docs/architecture/cli/command-namespacing.md` (rooting + filters-not-flags) | `ai/rules/evidence.md` if it lists things |
| Caller-held command input | `docs/architecture/api/commands.md`, Caller-supplied configuration inspection | `command.DecodeContent`, `registry.Meta.SuppliedInput`, and the owner's YANG arguments | Derive controls and bounds from registration and schema; keep content out of command records |
| Web page/endpoint | `ai/patterns/web-endpoint.md` | `docs/architecture/web-interface.md`, `docs/architecture/web-components.md` | SSE: `docs/architecture/web-components.md` SSE section |
| Plugin | `ai/patterns/plugin.md` | `ai/rules/plugins.md`, `ai/rules/goroutine-lifecycle.md` | `ai/rules/go-standards.md` for registered names; `ai/rules/plugins.md` if it calls another package's function directly; `ai/rules/evidence.md` because registration metadata feeds the generated website plugin catalog |
| Config option | `ai/patterns/config-option.md` | `ai/rules/config.md` (listener pattern if network endpoint) | `ai/rules/config.md` (YANG vs env var), `ai/rules/config.md` (naming), `ai/rules/go-standards.md` env var section |
| NLRI family | **`ai/patterns/bgp-family.md`** (BLOCKING) | `docs/architecture/wire/nlri.md`, `ai/rules/performance.md` | `ai/rules/plugins.md` family registration |
| Capability | **`ai/patterns/bgp-family.md`** (BLOCKING) | `docs/architecture/wire/capabilities.md` | |
| Attribute | **`ai/patterns/bgp-family.md`** (BLOCKING) | `docs/architecture/wire/attributes.md` | `docs/architecture/encoding-context.md` |
| Functional test | `ai/patterns/functional-test.md` | `docs/architecture/testing/ci-format.md` | `ai/rules/testing.md` for format selection (.ci vs .et vs Go) |
| Editor test | `ai/rules/testing.md` (Editor Tests section) | `test/editor/` existing examples | |
| Add or change a Prometheus metric | `docs/plugin-development/metrics.md` ("Design decisions" and "Naming Policy", first), `docs/guide/monitoring.md` | `ai/digests/observation-telemetry.md` | Registration in loader_create.go. `./le arch metric-form check` refuses a metric outside the form, and `report` lists the old names that still wait |
| Observation feed, traffic observation, multi-subscriber fan-out | `docs/architecture/observation-feed.md` | `ai/digests/observation-telemetry.md` | `internal/core/observation/` (Feed, Observation); `iface/rate.go` (SubscribeCollectNotify) |
| Debug flags for a plugin | `ai/patterns/debug-registration.md` | `internal/component/bgp/yang/register_debug.go` (example) | One file per plugin: `register_debug.go` in yang/ |
| Diagnostic command | `docs/guide/production-diagnostics.md` | `internal/core/diagnostic/codes.go` | `ai/rules/repo-maintenance.md` |
| Agent-facing command/tool | `ai/rules/cli.md` | `docs/features/ai-first.md`, `docs/guide/mcp/overview.md` | `ai/rules/repo-maintenance.md` for indexes and verification |
| Verification/self-check gate | `ai/rules/repo-maintenance.md` | `docs/contributing/documentation-testing.md` | `internal/le/doc/check`, `internal/le/doc/yangcontract`, and the owning native action |
| EventBus event | `ai/rules/plugins.md` (EventBus Typed Payloads) | `pkg/ze/eventbus.go` | Use `events.Register[T]`, not raw `bus.Subscribe` |
| DirectBridge handler | `ai/rules/plugins.md` (DirectBridge section) | `pkg/plugin/rpc/bridge.go`, `plan/learned/DESIGN-HISTORY.md` "Plugin system: architecture" (294, retired) | |
| New component | `docs/architecture/core-design.md` section 1 | `ai/rules/architecture.md`, `ai/rules/architecture.md` | Proximity principle in `ai/rules/plugins.md` |
| New subsystem | `docs/architecture/hub-architecture.md` | `docs/architecture/subsystem-wiring.md` | |
| Test runner or format | `ai/rules/testing.md` | `ai/patterns/functional-test.md`, `docs/architecture/testing/ci-format.md` | `ai/rules/repo-maintenance.md` |


### Preparing a Commit

| Task | Read first | Then use |
|---|---|---|
| Generate and run a commit script | `ai/rules/git-safety.md` | Fast path: use `./le commit create`, then run it with `bash` and the path its `script=` line prints. The evidence is the scoped test runs; no agent runs any `./le verify` command (`ai/rules/precommit-verify.md`) |
| Retry approval cleanup after publication | `docs/contributing/committing.md` | Use the reported `./le --name commit-approval-<eight-hex> commit approval clean kind <source> session <eight-hex> row "<exact row>"` command. Keep its captured source, namespace, and rows |
| Record a problem the work uncovered | `ai/rules/planning.md` | Follow the lesson-routing rule. Include a warranted journal row in its scoped commit with `file <path>`; a row is not a closure artifact |

### Modifying Existing Code

| Area | Read first | Key concerns |
|---|---|---|
| Reactor / session | `docs/architecture/core-design.md` sections 1-5 | `ai/rules/goroutine-lifecycle.md`; run `go test -race -count=20 ./internal/component/bgp/reactor/...` |
| Wire encoding/decoding | `ai/rules/performance.md`, `ai/rules/performance.md` | No `make()`, no `append()`, `WriteTo(buf, off) int`, caller-owned buffers |
| RIB / route storage | `docs/architecture/route-types.md`, `docs/architecture/rib-transition.md` | Pool dedup, lazy iterators |
| BGP sent-history replay / retiring bgp-persist | `docs/guide/plugins.md#migrating-from-bgp-persist`, `docs/architecture/bgp/replay-cursor.md` | Mandatory `bgp-rib` autoload, explicit peer receive/send grants; process-memory reconnect history, source/native identity and captured Initial-session validation; no durable restart store or config alias |
| Route selection | `docs/architecture/route-selection.md` | `plan/learned/DESIGN-HISTORY.md` ("BGP engine: wire encoding and RIB") |
| Config pipeline | `docs/architecture/config/yang-config-design.md` | File -> Tree -> ResolveBGPTree -> map[string]any |
| Plugin SDK | `ai/rules/plugins.md` (SDK Is Generic) | No plugin-specific code in SDK |
| Hub / engine | `docs/architecture/hub-architecture.md` | Protocol-agnostic, Coordinator pattern |
| Forward pool | `docs/architecture/forward-congestion-pool.md` | Two-tier model, per-peer workers |
| YANG schemas | `ai/rules/config.md` | Augment vs grouping, listener pattern, `ai/rules/config.md` (leaf naming), `ai/rules/config.md` (YANG vs env var) |
| Registration code | `ai/patterns/registration.md` | `init()` + registry + blank import pattern |
| Show enricher | `ai/patterns/registration.md` (Show Enricher Registry) | `internal/core/show/` -- in-process via `show.MustRegister()`; external via `EnricherDecl` + `ze-plugin-callback:enrich-show`; web via explicit `show.Enrich()` |

### Fixing a Bug

```
1. Read ai/rules/architecture.md (sibling call-site audit)
2. Read ai/rules/completion.md (no rationalizing test failures)
3. Grep ALL implementations of the function/protocol step (ai/rules/completion.md)
4. Check plan/learned/RECURRING-PATTERNS.md for known traps in this area
5. After fixing: ai/rules/testing.md iteration workflow
```

### Writing Documentation

```
1. Read docs/contributing/writing-style.md (rule one: the six banned habits, the limits)
2. Read ai/rules/writing.md (categories, source anchors)
3. Read ai/rules/repo-maintenance.md if the doc adds or changes a feature, tool, check, gate, or test path
4. Read the actual source before any factual claim
5. Add <!-- source: path -- symbol --> anchors
6. Run ./le doc ste review-changed to read your own prose back
7. Run ./le doc check all after editing docs/
```

### Working with IPsec / IKE

Read `ai/digests/ipsec-ike.md`: it carries the data model, the crypto, the engine,
the child SA and the EAP/NAT-T paths with their file and symbol anchors.

### Working with CPE / Subscriber

Read `ai/digests/subscriber.md` for the session model, `ai/digests/iface.md` for the
DHCP ranges, and `ai/digests/firewall.md` for the firewall global options.

### Writing Tests (Which Type?)

| What to test | Test format | Directory | Runner |
|---|---|---|---|
| Config parses correctly | `.ci` | `test/parse/` | `./le test bgp parse` |
| BGP wire encoding | `.ci` | `test/encode/` | `./le test bgp encode` |
| BGP wire decoding | `.ci` | `test/decode/` | `./le test bgp decode` |
| Reading a pcap back, and the capture ze writes | `.ci` | `test/ui/bgp-decode-pcap-*.ci` | `./le test ui` |
| Plugin behavior / API | `.ci` | `test/plugin/` | `./le test bgp plugin` |
| Config reload via SIGHUP | `.ci` | `test/reload/` | `./le test bgp reload` |
| CLI show/monitor output | `.ci` | `test/ui/` | `./le test ui` |
| Web HTTP endpoints | `.wb` | `test/web/` | `./le test web` |
| Editor TUI interactions | `.et` | `test/editor/` | `./le test editor` |
| Pure logic (no daemon) | `_test.go` | `internal/<pkg>/` | `go test` |
| Linux-only kernel code | `_test.go` | `internal/<pkg>/` | `./le test qemu all` |

Key docs: `ai/patterns/functional-test.md` (directories + runner commands),
`docs/functional-tests.md` (verify artifacts and rerun workflow),
`docs/architecture/testing/ci-format.md` (full format reference),
`ai/rules/testing.md` (observer API, iteration workflow).

## When You Don't Know Which Area

Use keyword search in `ai/INDEX.md`. If the keyword isn't there:

```
grep -rn "keyword" docs/architecture/ --include="*.md" -l
grep -rn "keyword" plan/journal/ --include="*.md" -l
grep -rn "keyword" ai/rules/ --include="*.md" -l
```

## Cross-Cutting Rules (Apply Regardless of Area)

These rules are frequently missed because they don't map to a single
artifact type. Check them whenever your work touches the described concern.

| Concern | Rule | When it applies |
|---|---|---|
| Every word you write | `ai/rules/writing.md`, guide: `docs/contributing/writing-style.md` | Rule one. ASD-STE100 Issue 9 for all repository writing: docs, comments, error messages, CLI output, YANG descriptions, specs, commit and PR text. Six banned habits. Gate: `./le doc ste check`. Report: `./le doc ste review` |
| Every line of Go you write | `ai/rules/go-standards.md`, guide: `docs/contributing/ze-go-style.md` | The judgment rules no tool checks, the rules a tool enforces (their table is in `docs/contributing/go-style/tool-rules.md`), and where Ze differs from standard Go. History and reasoning: `docs/contributing/ze-go-style-background.md`. Read it in full before a session's first Go edit; the pre-write hook refuses a Go edit until you have. Its tables, long examples and reasoning: `docs/contributing/go-style/`, one page per section, each linked from the core |
| How much you write | `ai/rules/writing.md` | Any subagent report, rule, doc, commit body, or learned summary. Per-artifact budgets. A report to the owner routes to `ai/INSTRUCTIONS.md`, "Say it once, say it short" |
| Listing/enumerating things | `ai/rules/evidence.md` | Help text, usage strings, error messages, any output that enumerates items |
| Goroutine lifecycle | `ai/rules/goroutine-lifecycle.md` | Any `go func()`, any `OnStarted` callback, any worker pattern |
| File size | `ai/rules/go-standards.md` | Modified file exceeds 1000 lines |
| Pipe operators | `ai/rules/cli.md` | Any command producing output |
| Registered names | `ai/rules/plugins.md` "Renaming" section | Changing any plugin/subsystem/dispatch/log name |
| Same-process-only calls | `ai/rules/plugins.md` | Any plugin calling another `internal/component/*` package's exported function directly, not through DirectBridge/DispatchCommand |
| Sibling call sites | `ai/rules/architecture.md` "Sibling Call-Site Audit" | Adding a guard/fallback/retry to ANY call site |
| Buffer allocation / memory | `ai/rules/performance.md`, `ai/rules/performance.md`, `ai/rules/performance.md` | Any allocation, pool use, string building, or wire encoding |
| Map keys / dispatch keys | `ai/rules/go-standards.md` | Any new `map[string]` or string-based dispatch on a hot path |
| JSON keys | `ai/rules/cli.md` | Any new JSON output |
| Env vars | `ai/rules/go-standards.md` env section | Any env var access |
| Error handling | `ai/rules/go-standards.md` forbidden section | Any `_` on error return |
| Error / failure message content | `ai/rules/cli.md` | Any error, log line, or failure output: name the subject + offending value + corrective action; greppable phrase; fail closed |
| Discoverability | `ai/rules/repo-maintenance.md` | Any feature, tool, self-check, verification gate, test infrastructure, or agent workflow |
| Which model runs this phase | `ai/rules/planning.md` | Any available model; review requires a context independent of the author |
| Two rules point in different directions | `ai/rules/rule-precedence.md` | The ladder: irreversible action > outside-facing correctness > scope integrity > phase boundaries > autonomy |
| How much work is already in flight | `./le spec wip` | In-progress specs, stalest first, against `ZE_SPEC_WIP_CAP` (default 12); `claim` refuses a new `ready` spec over the cap |
| Who executes this phase (main thread vs subagent) | `ai/rules/planning.md` | Any spec work: the main thread supervises, each phase runs in a subagent through its `ze-*` skill |

## Dev Tools

`le` is the native development-tool personality of `cmd/ze`. The root `./le`
dispatcher, and its installed copy `bin/le`, run the newest build in
`bin/builds/<UTC commit time>-<short sha>/le`. Builds come from HEAD, never the
working tree, are keyed by the git tree hash of le's inputs, and are published
only after a smoke test; a build that does not start is moved aside and the
next newest runs, and `./le rollback` does the same by hand. The root `./ze`
launcher executes `bin/ze` and builds it only when it is absent.

Deleting `bin/le` or a build in `bin/builds/` is banned because peer sessions
execute them. When you need a binary that carries your edits, put
`./le --name session` (or `--name <name>`) first: it builds `bin/le-<name>/le`
from the working tree on every call, leaves the shared builds alone, and
refuses to answer if some other binary is reached instead
(`ai/rules/commands.md`, `docs/guide/developer-setup.md`).

Both personalities use `internal/component/command`, but their composition roots
are deliberately different. A normal `ze` build imports no `internal/le`
package. A build with the non-default `ze_le` tag imports
`internal/le/register.go` once and exposes the same inventory below under
`ze le`. Standalone `./le <area> <action>` and `ze le <area> <action>` therefore
cross through one command engine without putting development tools in the
shipped binary.

Every first-party development and test workflow is a compiled Go action or a
direct Go binary. Run `./le <area>` to list an area's exact action words,
whether each writes, and its purpose. Data such as patches, templates,
Dockerfiles, and copied fixtures can live outside Go packages; executable
repository tooling lives under `internal/le`, `internal/test`, or
`internal/appliance`.

### Which surface answers a discovery question

Reach for one of these before inventing a new mechanism.

| Need | Existing surface |
|------|------------------|
| Changed-file-aware wiring, doc, command, and inventory gate | `./le doc wiring` |
| Which word an le action takes (verb vocabulary): each verb, its kind and meaning, and the names that declare it | `./le help ai verbs`; the six rules and the declared table are "Verb vocabulary" in `docs/contributing/running-commands.md` (`internal/le/le/action/vocabulary.go`) |
| A verbless action: an area whose name is the whole command, such as `./le rollback` | "Verb vocabulary" in `docs/contributing/running-commands.md` |
| Documentation drift and YANG command contracts | `./le doc check all` |
| Unified bidirectional code/doc indexes | `./le doc index update`; grep `ai/CODE-TO-DOCS.md` or `ai/DOCS-TO-CODE.md` |
| Which tests enforce an RFC MUST, and what the backlog is | `./le rfc update`. Read `standards/rfc/requirements/<stem>.md` for one RFC, `ai/RFC-REQUIREMENTS.md` for the rollup over all of them. Coverage is gated by `./le rfc check`, freshness by `./le doc check all`. Which of those tests is PROVEN to discriminate its claim is `./le rfc discriminate stem <stem>` |
| Which RFC gap to close next, and what a release profile still owes | `./le rfc next` judges every release profile (`Release: yes` in `standards/rfc/profiles/<name>.md`) at once, `./le rfc next profile <name>` one profile; `./le rfc tree profile <name>` prints that profile's closure roots to leaves with both figures and its rollup. How the closure and the order are derived: `docs/contributing/rfc-conformance-gates.md` ("The priority tree") |
| What each package does | grep `ai/PACKAGE-MAP.md`, which is derived and rebuilt when a Bash command names it. `./le repo package-map update` writes it on demand |
| Which `.go` files implement a design doc | grep `ai/DOCS-TO-CODE.md` (doc-to-code projection of `// Design:` headers and `<!-- source: -->` anchors) |
| Which problems recur | `./le spec journal report`; read `plan/journal/`, one file per class, where the recurrence is the rows dated after the class's `Captured:` line, every row when it has none |
| Whether every path a tracked file names still resolves | `./le doc check links`. It is its own stage of Thomas's release check, `./le verify current`, and `sweepTracked` in `internal/le/doc/check/links.go` sweeps every tracked file, not only the instruction corpus. Repair the reference, or mark its line with a `doc-links: ignore` marker that states why the path cannot resolve. The record trees are excluded, because their paths are facts about a past moment rather than claims about the tree today: `citation.Excluded` in `internal/le/doc/citation/policed.go` names them, and `citation.Policed` gives the whole answer, keeping a `citation.CorpusGlobs` file under a record tree policed |
| Whether every symbol a `docs/` source anchor names is declared where the anchor points | `./le doc check all` (`checkAnchors` in `internal/le/doc/index/codetodocs.go`) |
| How data flows through a subsystem | read `ai/digests/<subsystem>.md`; `ai/digests/README.md` lists them and `./le ai digest` validates their anchors |
| Plugin, command, YANG, and test inventory | `./le repo inventory` |
| Command inventory | `./le cli list` |
| Spec progress | `./le spec status` |
| Generated plugin imports | `./le plugin imports check` |
| Which build tag carries a plugin a binary was built without | `registry.GatedPluginTags` over the generated `internal/component/plugin/registry/gated_plugins_gen.go`; `./le plugin gated-table check` judges the table |
| Whether a prospective commit compiles the packages it reaches | `./le commit create` (`compileRefusal`, `JudgeChange`), which runs last and refuses only packages the commit itself stops compiling; see `docs/contributing/committing.md` and `docs/architecture/testing/tracked-build-gate.md` |
| Whether the tree git holds compiles | `./le repo compiles check`. It runs in both full verification modes; its red refuses no commit and is owed at the release check |
| Runtime readiness | `ze doctor '\|' json` and `ze show diagnostic <diagnostic-code>` |

Each of these answers with structured data, so `| json`, `| yaml` and `| table`
all render it.

### Add a development tool

1. Add one package at the path the command name predicts: a space in the name
   is a directory level, so `le go lint` lives at
   `internal/le/go/lint/`. Give it callable behavior and an
   `Answer(args []string) (any, int)` command boundary. Use a space, never a
   hyphen, when the left word is an object with members: `./le cli grammar`
   refuses `verify-lint` and names the split.
2. Declare every action once in that package's action table. Action words are
   keywords and precede any value.
3. Register the area with `leroot.Register`, naming the group help files it
   under (`leroot.GroupWorkflow`, `GroupGate`, `GroupGenerate`, `GroupSuite`,
   or `GroupReport`); return structured answers so the shared pipe renderers
   remain available. Register the action table beside it with
   `leroot.RegisterActions`, which is what puts the area's keyword grammar in
   the manifest and behind `--help`.
4. Blank-import the package exactly once from `internal/le/register.go`. Do not
   import it from normal `cmd/ze` composition.
5. Add its operator and producer row here. Remove the retired implementation
   and migrate every caller to the native action.

### Native command inventory

**`./le '|' json` is the authority.** It answers the manifest, which names every
registered area, its group and its description
(`internal/le/le/root/manifest.go`, `Manifest`). An area that registered an
action table also carries each action, with its verb, its purpose, its write
flag and its keyword grammar. `./le` with no argument prints the same manifest
as the root help page, on stdout, and exits 0. `./le <area> <verb> --help`
prints one action's usage line, and the dispatcher renders it without a call to
the action.

The table below is a convenience copy for a reader with no checkout in hand. No
generator writes it and no gate compares it. Where a row and the manifest
disagree, the manifest is right and the row is stale.

| Command | Producer | Purpose |
|---------|----------|---------|
| `./le ai digest` | `internal/le/ai/digest.Answer` | every file:line anchor in ai/digests/*.md resolves to a real file and an in-range line |
| `./le ai hooks` | `internal/le/ai/hooks.Answer` | native hook dispatcher golden and behavioral fixture selftests |
| `./le ai rules` | `internal/le/ai/rules.Answer` | the rule corpus in ai/rules/: lint and render it, map hook enforcement, and report matched rules unread in a session transcript (`ai rules report`) |
| `./le ai sync` | `internal/le/ai/sync.Answer` | the generated agent files: sync each tool's skill stubs (a pointer to ai/skills/) and the copies of the subagent definitions and instructions, or check them |
| `./le ai tokens` | `internal/le/ai/tokens.Answer` | where this repository's sessions spend their tokens: API calls, the context carried at each one, the size histogram and a capped-context counterfactual, read from the machine-local transcript store |
| `./le arch compound-guard` | `internal/le/arch/compoundguard.Answer` | a changed guard holds one fact: an if whose condition is a top-level `\|\|` and whose body only leaves is split into one guard per fact |
| `./le arch enumeration` | `internal/le/arch/enumeration.Answer` | no Go literal, const block or switch enumerates what a live registry already holds, so a set has one declaration and cannot drift from a copy of itself |
| `./le arch fs-persistence` | `internal/le/arch/fspersistence.Answer` | daemon runtime state is persisted through the managed `database/` store, never as a loose file a reimage would drop |
| `./le arch iface-resolution` | `internal/le/arch/ifaceresolution.Answer` | no Ze code resolves a configured interface name straight against the kernel: every logical name goes through the shared resolver |
| `./le arch tier` | `internal/le/arch/tier.Answer` | module-tier placement: a config-driven engine lives in internal/component/ when a feature depends on it and in internal/plugins/ otherwise, internal/core/ imports neither, and no always-on package imports a compile-out-able feature |
| `./le build gokrazy` | `internal/le/build/gokrazy.Answer` | run gokrazy's gok with the checked-in module cache, offline, from a prepared instance: `le build gokrazy <gok args>` |
| `./le build gosum` | `internal/le/build/gosum.Answer` | the packed deploy/appliance/ze/builddir/**/go.sum files agree with the root module about what a version contains |
| `./le build host-driver` | `internal/le/build/hostdriver.Answer` | build ze-host, the `ze appliance ...` driver that runs on the build machine, at bin/ze-host |
| `./le build installer` | `internal/le/build/installer.Answer` | cross-build the installer initrd PID 1 for amd64 or arm64 |
| `./le build preview` | `internal/le/build/preview.Answer` | prepare and check unpublished Linux amd64/arm64 binaries and archives, with optional immutable native Docker image exports; see `docs/contributing/preview-artifacts.md` |
| `./le build release` | `internal/le/build/release.Answer` | list release targets and build, draft, verify, and publish reproducible Ze release artifacts from a signed CalVer tag |
| `./le chaos run` | `internal/le/chaos/run.Answer` | run the chaos orchestrator against ze, FRR or BIRD: `le chaos run [options]` |
| `./le chaos selftest` | `internal/le/chaos/selftest.Answer` | chaos simulator tests, reduced-tag CLI tests, and lint |
| `./le cli catalog` | `internal/le/cli/catalog.Answer` | the generated command-catalog Markdown (top-level `## Pipe operators` table, `Usage`, `Column orders`, declared `Examples`, compact per-command pipe summaries, targeted escaping): check it against live registries, or rewrite it |
| `./le cli dispatch` | `internal/le/cli/dispatch.Answer` | every command string this repository sends to its own daemon and every declared canonical `CommandExample` (path and pipe chain) still routes, so a renamed command tree cannot leave a test or example passing against a key that is gone |
| `./le cli grammar` | `internal/le/cli/grammar.Answer` | every built-in command, every registered root, every demo call site, every offline flag, and Gates 1-3 (`M1`/`M2` display metadata, `P1`/`P2` display path purity, `N1`/`N2` pipe naming and alias parity) still obey the CLI grammar |
| `./le cli list` | `internal/le/cli/list.Answer` | every registered command, by verb, read from the live handlers and schemas |
| `./le cli ownership` | `internal/le/cli/ownership.Answer` | each command is owned by exactly one plugin or component: owners are cmd/ze-free, root handlers are internal, and every central root states why it has no owner |
| `./le cli stdio` | `internal/le/cli/stdio.Answer` | every command that takes a filename routes it through the helper that resolves "-", so an operator can always pipe into and out of one |
| `./le commit` | `internal/le/commit.Answer` | prepare explicit commits without touching the shared staging index; `push "<owner authorisation>"` prepares the push-only script that pushes HEAD as P; `debt-status [commit <rev>]` answers the push debt derived from git and the commit trailers, with no verify record read (exit 0 nothing owed, 1 owed, 3 cannot answer); `create ... attest <commit> "<owner words>"` prepares an owner attestation as an empty commit |
| `./le commit approval` | `internal/le/commit.ApprovalAnswer` | `parent <fullSHA> verdict "<line>"` checks captured verdicts without changing rows. `clean kind <source> session <eight-hex> row "<exact row>"` removes consumed rows under the shared process lock. Source is `rfc` or `weakening`, and `row` repeats. See `docs/contributing/committing.md` |
| `./le config claims` | `internal/le/config/claims.Answer` | every config subtree an operator can write is delivered to a plugin, a hub handler, or a recorded exception |
| `./le config coercion` | `internal/le/config/coercion.Answer` | config parsers coerce the string form every YANG leaf is delivered as, so an operator's value is never silently replaced by the default |
| `./le config ports` | `internal/le/config/ports.Answer` | every `ze:listener` service of the compiled schema resolves a default address and port it can bind, or a recorded exemption says why it states none |
| `./le config unread-leaves` | `internal/le/config/unreadleaves.Answer` | which YANG config leaves the owning plugin package never names, so a leaf that is delivered but never read is visible |
| `./le data asn-delegation` | `internal/le/data/asndelegation.Answer` | the shipped RIR delegation seed: fetch the five registries' files and rewrite the ASN-to-RIR delegation table |
| `./le data ietf-reference` | `internal/le/data/ietfreference.Answer` | the non-normative IETF reference tree: fetch each working group's BCP and Informational RFCs and active drafts from the datatracker and rewrite standards/reference/ietf/INDEX.tsv |
| `./le doc check` | `internal/le/doc/check.Answer` | native documentation links, aggregate verification, and templ output checks |
| `./le doc consistency` | `internal/le/doc/consistency.Answer` | where the code and the documentation disagree: design refs, cross-refs, JSON tags, file sizes |
| `./le doc index` | `internal/le/doc/index.Answer` | the two generated doc indexes, ai/DOCS-TO-CODE.md and its reverse ai/CODE-TO-DOCS.md: check either against the tree, or rewrite it |
| `./le doc pages` | `internal/le/doc/pages.Answer` | the public pages a change reaches (feature declaration, guides, website pages, comparisons, wiki), each with its declared tie to the change |
| `./le doc ste` | `internal/le/doc/ste.Answer` | the repository's writing, against ASD-STE100 Simplified Technical English: review every surface, and gate each changed file against its own HEAD version |
| `./le doc wiring` | `internal/le/doc/wiring.Answer` | the changed-file wiring, documentation, command and inventory gate |
| `./le doc yang-contract` | `internal/le/doc/yangcontract.Answer` | the documentation gates: the YANG command contract, the doc drift check, and the generated reference docs |
| `./le verify evidence` | `internal/le/verify/evidence.Answer` | release-candidate evidence, Thomas's release check run at a terminal: the verify gate over a clean clone of this checkout, inside a container |
| `./le go extract` | `internal/le/go/extract.Answer` | move named declarations from one Go file to another, comments and formatting intact |
| `./le go version-pin` | `internal/le/go/versionpin.Answer` | every build carrier that copies this module in names the Go minor version go.mod declares, so no image builds Ze on a toolchain nobody chose |
| `./le job` | `internal/le/job.Answer` | admit a heavy job before it runs, so the sessions sharing this machine do not oversubscribe it (`run`), and show the slots, their holders and waiters, and the machine's load, memory and free disk before starting one (`report`) |
| `./le github` | `internal/le/github.Answer` | report GitHub evidence, qualify readiness, preview messages, initialize or deliver from private approval, and poll trusted results; see `docs/contributing/github-integration.md` and portable installation guide `docs/contributing/github-notifier.md` |
| `./le spec journal` | `internal/le/spec/journal.Answer` | report recurring problem classes from the committed journal |
| `./le go module` | `internal/le/go/module.Answer` | preview or apply package-tree moves and repository Go module-path renames |
| `./le mock` | `internal/le/mock/<server>`, one package per member | stand-in servers a test starts (`mock cymru`, `dns`, `httpd`, `irr`, `lg`, `peeringdb`, `radius`, `rpki`, `rtr`, `syslog`, `tacacs`), and hidden plugin stand-ins a `.ci` execs, such as `mock engine-steps` and `mock plugin-external` |
| `./le mrt` | `internal/le/mrt.Answer` | analyze, filter, convert, replay and serve MRT files: `le mrt <subcommand> [options]` |
| `./le perf` | `internal/le/perf.Answer` | benchmark BGP against every DUT (`run`), run the benchmark program (`send`, `report`, `track`), and suggest a run when data-plane code changed |
| `./le go vet-platforms` | `internal/le/go/vetplatforms.Answer` | vet the host and interface trees against their Darwin and FreeBSD implementations |
| `./le plugin boundary` | `internal/le/plugin/boundary.Answer` | no plugin reaches engine state through a plain in-process call, so moving that plugin to an external subprocess cannot silently disable it |
| `./le plugin conformance` | `internal/le/plugin/conformance.Answer` | a program started in declare mode writes the declaration line alone, exits 0 and declares what the daemon accepts at Stage 1 |
| `./le plugin declarations` | `internal/le/plugin/declarations.Answer` | a plugin's two Registration literals declare the same commands and pipe aliases, field for field and in both directions, so the catalog built from the tree names what the daemon serves and nothing more |
| `./le plugin gated-table` | `internal/le/plugin/gatedtable.Answer` | the generated table of gated plugins and their build tags: check it against feature-gates.txt and every registration, or write it |
| `./le plugin imports` | `internal/le/plugin/imports.Answer` | the generated composition root: check that internal/component/plugin/all names every package the tree registers, or write it |
| `./le rfc skeletons` | `internal/le/rfc/skeletons.Answer` | which protocol implementations are still a skeleton rather than a daemon, classified against ai/rules/protocol.md |
| `./le repo arch-map` | `internal/le/repo/archmap.Answer` | the generated architecture lists in ai/INSTRUCTIONS.md: check them against the tree, or rewrite them |
| `./le repo changed` | `internal/le/repo/changed.Answer` | what this checkout changed: the test groups it touches, and the packages a scoped verify must cover |
| `./le repo feature-tags` | `internal/le/repo/featuretags.Answer` | the build-tag lists derived from feature-gates.txt: check the four files that carry one, or rewrite them |
| `./le repo inventory` | `internal/le/repo/inventory.Answer` | what ze is made of: plugins, families, YANG modules, RPCs, tests and package sizes |
| `./le repo package-map` | `internal/le/repo/packagemap.Answer` | the generated package map in ai/PACKAGE-MAP.md: rewrite it from the tree |
| `./le repo rewrite` | `internal/le/repo/rewrite.Answer` | deterministic repository rewrites: rules, BGP expectations, replacements, and activity HTML |
| `./le repo compiles` | `internal/le/repo/compiles.Answer` | the tree git holds compiles in every shipped flavor, so a consumer committed without its producer is caught before anybody else builds the commit |
| `./le repo bootstraps` | `internal/le/repo/bootstraps.Answer` | does le still work when built from what git holds, rather than from the working tree |
| `./le repo working-tree` | `internal/le/repo/workingtree.Answer` | how wide the uncommitted tree is, grouped by area. Advisory unless max-areas names a ceiling |
| `./le repo` | `internal/le/repo.Answer` | the post-verify repository checks: source anchors resolve, exported symbols have a cross-package caller, CLI commands have a .ci test, an in-progress spec's acceptance criteria say how they are demonstrated, and every 32-bit text-to-integer parse is on the allowlist that keeps AS numbers going through `asn.Parse` (`internal/le/repo/numberparse-allowlist.txt`) |
| `./le rfc` | `internal/le/rfc.Answer` | RFC conformance: bind every MUST-level requirement of an enrolled RFC to the tests that enforce it, prove each binding with a recorded break under which the tagged test goes red, and bound what the summaries missed |
| `./le rfc extraction` | `internal/le/rfc.ExtractionAnswer` | one RFC's extraction skeleton: `create` derives it, `classify` applies authored decisions, `report` prints the counts the drain quota reads |
| `./le rollback` | `internal/le/rollback.Answer` | set the newest le build aside so the previous one runs; the `./le` launcher performs it, and a help word reaches the build (`docs/contributing/running-commands.md`) |
| `./le scratch` | `internal/le/scratch.Answer` | keep disposable scratch and durable caches outside the checkout without overwriting existing work, clean every build cache when the cache disk fills (`scratch clean` removes entries older than 90 minutes, safe while others build; `scratch clean all` empties them and refuses while a build runs), and trim the build stores to their budgets (`scratch trim`, which every le command also starts by itself at most once an hour), and do both only while the disk is short (`scratch relieve below <size>`, for a scheduled job) |
| `./le session` | `internal/le/session.Answer` | manage this development session's isolated state |
| `./le setup` | `internal/le/setup.Answer` | install and verify every tool a Ze dev or test workflow needs |
| `./le setup docker host` | `internal/le/setup/docker/host.DockerHostAnswer` | run Ze's docker-host image on macOS |
| `./le setup docker kernel` | `internal/le/setup/docker/kernel.DockerKernelAnswer` | check or install Ze's Docker host kernel |
| `./le site facts` | `internal/le/site/facts.Answer` | the numbers the website publishes about this repository, including homepage Go source, test and third-party line metrics: derive them into website/data/repo-facts.json, or check what has gone stale in it |
| `./le site history` | `internal/le/site/history.Answer` | the size of the repository per section on every day of its committed history: measure it into website/data/repo-history.json, or check that the file describes HEAD's history |
| `./le site release` | `internal/le/site/release.Answer` | the releases the website publishes: read them from the forge into website/data/github-releases.json, which the site build reads instead of reaching the network |
| `./le site terminal-demo` | `internal/le/site/terminaldemo.Answer` | check demo artifacts, release identity or validation; build the renderer image or binaries; render one demo or all; record a tape or drive a program through `pty` |
| `./le spec citation` | `internal/le/spec/citation.Answer` | a plan/spec-*.md citing a sibling spec absent on disk fails, unless the target is grandfathered in plan/.citation-baseline; a path:line citation whose backtick-quoted token drifted off that line warns |
| `./le spec design` | `internal/le/spec/design.Answer` | a spec's design approval: `documents` and `check` list and judge the Design documents rows and the Design presentation, `judge` records the independent judge's verdict, `approve`, `away` and `return` are Thomas's from his terminal, `pending` lists the ready specs waiting for him. See `docs/contributing/spec-workflow.md`, "Design approval" |
| `./le spec move` | `internal/le/spec/move.Answer` | re-file (move, relocate) a committed spec in another queue directory: writes it at the same file name changing only its Priority and Release reason rows when given and its citations, re-points every tracked citer, and prints the `./le commit create` line that lands the move. See `docs/contributing/spec-workflow.md`, "Moving a spec between queues" |
| `./le spec roadmap` | `internal/le/spec/roadmap.Answer` | release roadmap and release progress: committed inventory preview, derived plan index, and pinned endpoint evidence for weekly news |
| `./le spec current` | `internal/le/spec.Answer` | spec ownership, per-spec state paths, transcript model facts, and independent review artifacts |
| `./le spec status` | `internal/le/spec/status.Answer` | the spec inventory: status, bucket and stale-skeleton flag for every plan/spec-*.md |
| `./le go staticcheck` | `internal/le/go/staticcheck.Answer` | the tree type-checks in every feature-tag combination Ze can be built in, so a package the default build compiles out is judged too |
| `./le test deployment` | `internal/le/test/deployment.Answer` | ze against a real peer daemon in a container: the protocol proofs that need another implementation to mean anything |
| `./le test functional` | `internal/le/test/functional.Answer` | functional suites, fail-open Docker-exec analysis, and ExaBGP compatibility |
| `./le test fuzz` | `internal/le/test/fuzz.Answer` | Go fuzzing: every `func Fuzz` under internal/, discovered at run time |
| `./le test health` | `internal/le/test/health.Answer` | the project's testing state as one generated page: what is measured, what is ratcheted, and which structural facts are gated |
| `./le test integration` | `internal/le/test/integration.Answer` | integration, interop, stress, and live proofs that need Docker, root, a namespace, or internet access |
| `./le test mutation` | `internal/le/test/mutation.Answer` | combine mutation reports and append their per-package scores to committed history |
| `./le test netlab` | `internal/le/test/netlab.Answer` | render and validate the netlab daemon integration |
| `./le test qemu` | `internal/le/test/qemu.Answer` | proofs that boot a real appliance image in a virtual machine and ask it what it did |
| `./le test sensitivity` | `internal/le/test/sensitivity.Answer` | no more tests than the committed floor pass unconditionally, check only what a loop reaches, sleep without a reason or sit behind a build tag nothing supplies, which no count of tests can reveal |
| `./le test smoke` | `internal/le/test/smoke.Answer` | start selected or named registered shipped plugins from `testdata/smoke.ci` under `-race`, and verify `show system subsystem list` across a hold window. Check fixture completeness and run the `fakecrash` selftest |
| `./le test stress-repro` | `internal/le/test/stressrepro.Answer` | reproduce load-dependent functional-test failures under bounded CPU, GC, and process pressure |
| `./le test unit` | `internal/le/test/unit.Answer` | the five race-instrumented component-group Go test suites, the installer initrd behind its own tag, `pkg`: named packages tested or vetted under the feature tags and admitted, and `all`: the whole checkout under the race detector |
| `./le test weakened` | `internal/le/test/weakened.Answer` | detect and record test weakenings against a commit baseline |
| `./le verify deps` | `internal/le/verify/deps.Answer` | the Go-tool and dependency stages used only by native pre-commit verification |
| `./le go lint` | `internal/le/go/lint.Answer` | run golangci-lint over every Go build flavor and prove tracked-file coverage |
| `./le verify status` | `internal/le/verify/status.Answer` | read and write the verification certificate for the current checkout |
| `./le verify summary` | `internal/le/verify/summary.Answer` | append one stage failure block to the verification failure index |
| `./le verify` | `internal/le/verify.Answer` | the full pre-commit gate against a fixed commit in a detached worktree |
| `./le web assets` | `internal/le/web/assets.Answer` | the per-page web asset sets derived from the markup each page renders: check them, write them, or print them |
| `./le web htmx` | `internal/le/web/htmx.Answer` | htmx 4 upgrade findings: check the explained list against every htmx-bearing package, or report every scanner issue |
| `./le web vendor` | `internal/le/web/vendor.Answer` | the vendored web assets: check every consumer copy against third_party/web/, update them from it, or ask npm what is newer |
| `./le weekly` | `internal/le/weekly.Answer` | the weekly update: publish it to Discord (the bare command shows what would be sent), or report a release range's tooling events with `report from <rev> to <rev>` |
| `./le worktree` | `internal/le/worktree.Answer` | bring a linked git worktree up to date with main, stashing and restoring its uncommitted work |
| `./le yang duplicates` | `internal/le/yang/duplicates.Answer` | refuse a typedef, grouping, node or enumeration written twice in the shipped YANG modules, and a typedef that only renames another |
| `./le yang glue` | `internal/le/yang/glue.Answer` | check or regenerate the local compiled Go declarations, registration files and hash manifest for the checkout's built-in YANG |
| `./le yang migration` | `internal/le/yang/migration.Answer` | repository-wide YANG ownership and path migrations |

## Pattern Cookbooks

Mechanical recipes for creating common artifacts. Read before coding.

| Pattern | File | What it covers |
|---------|------|---------------|
| **Registration** | `ai/patterns/registration.md` | **All registries, startup flow, modular core architecture** |
| **BGP Family** | `ai/patterns/bgp-family.md` | **New SAFI, capability, or attribute: exhaustive 12-section checklist** |
| CLI Command | `ai/patterns/cli-command.md` | Offline/online dispatch, grammar, YANG tree, exit codes |
| Web Endpoint | `ai/patterns/web-endpoint.md` | Handler sequence, templates, HTMX OOB, route registration |
| Plugin | `ai/patterns/plugin.md` | register.go, logger, SDK protocol, filters, codecs |
| Config Option | `ai/patterns/config-option.md` | YANG leaf, env var, validator, naming across layers |
| Debug Registration | `ai/patterns/debug-registration.md` | Per-plugin debug flags, `register_debug.go` in `yang/` |
| Functional Test | `ai/patterns/functional-test.md` | .ci format, test directories, templates, expectations |

## Learned Summaries (Curated)

Structural decisions, patterns, and gotchas. Recurrence data: `plan/journal/` (`./le spec journal report`).
Aggregates: `plan/learned/DESIGN-HISTORY.md`, `plan/learned/HOOK-FRICTION.md`, `plan/learned/RECURRING-PATTERNS.md`.

## Architecture Docs

| Area | Doc |
|------|-----|
| **Core Design** | `docs/architecture/core-design.md` **(START HERE)** |
| Architecture index | `docs/architecture/README.md` |
| **System Architecture** | `docs/architecture/system-architecture.md` |
| Design references | `docs/architecture/design-refs-map.md` |
| **Overview** | `docs/architecture/overview.md` |
| **Hub Architecture** | `docs/architecture/hub-architecture.md` |
| MCP overview | `docs/architecture/mcp/overview.md` |
| Buffer-first | `docs/architecture/buffer-architecture.md` |
| Message buffers | `docs/architecture/message-buffer-design.md` |
| Wire formats | `docs/architecture/wire/messages.md` |
| NLRI types | `docs/architecture/wire/nlri.md` |
| NLRI BGP-LS | `docs/architecture/wire/nlri-bgpls.md` |
| NLRI EVPN | `docs/architecture/wire/nlri-evpn.md` |
| NLRI FlowSpec | `docs/architecture/wire/nlri-flowspec.md` |
| NLRI qualifiers | `docs/architecture/wire/qualifiers.md` |
| MP NLRI ordering | `docs/architecture/wire/mp-nlri-ordering.md` |
| NLRI receive validation, per-family syntax rule (`internal/core/bgp/nlri/nlrisyntax`) | `docs/architecture/wire/nlri.md`, "NLRI Receive Validation: the Per-Family Syntax Registry" |
| UPDATE packing | `docs/architecture/wire/update-packing.md` |
| Buffer writer | `docs/architecture/wire/buffer-writer.md` |
| Attributes | `docs/architecture/wire/attributes.md` |
| BGP-LS attr naming | `docs/architecture/wire/bgpls-attribute-naming.md` |
| Capabilities | `docs/architecture/wire/capabilities.md` |
| UPDATE building | `docs/architecture/update-building.md` |
| UPDATE cache | `docs/architecture/update-cache.md` |
| UPDATE density | `docs/architecture/update-density-analysis.md` |
| Performance round 3 | `docs/architecture/perf-round-3.md` |
| Which pool to use | `docs/architecture/buffer-architecture.md` ("Choosing a pool") |
| Attribute deduplication pools | `docs/architecture/pool-architecture.md` |
| Pool review | `docs/architecture/pool-architecture-review.md` |
| Memory lifetimes | `docs/architecture/memory/lifetime-contracts.md` |
| Zero-copy | `docs/architecture/encoding-context.md` |
| RIB transition | `docs/architecture/rib-transition.md` |
| RIB storage | `docs/architecture/plugin/rib-storage-design.md` |
| Plugin relationships | `docs/architecture/plugin/plugin-relationships.md` |
| Plugin system reference | `docs/architecture/plugin/plugin-system.md` |
| Feature gates | `docs/architecture/plugin/feature-gates.md` |
| Route types | `docs/architecture/route-types.md` |
| MRT | `docs/architecture/mrt.md` |
| Route selection | `docs/architecture/route-selection.md` |
| FSM | `docs/architecture/behavior/fsm.md` |
| FSM Active | `docs/architecture/behavior/fsm-active.md` |
| FSM Connect | `docs/architecture/behavior/fsm-connect.md` |
| FSM Established | `docs/architecture/behavior/fsm-established.md` |
| FSM Idle | `docs/architecture/behavior/fsm-idle.md` |
| FSM OpenConfirm | `docs/architecture/behavior/fsm-open-confirm.md` |
| FSM OpenSent | `docs/architecture/behavior/fsm-open-sent.md` |
| Peer lifecycle | `docs/architecture/behavior/peer-lifecycle.md` |
| Signals | `docs/architecture/behavior/signals.md` |
| API | `docs/architecture/api/architecture.md` |
| API Capabilities | `docs/architecture/api/capability-contract.md` |
| API Commands | `docs/architecture/api/commands.md` |
| API JSON format | `docs/architecture/api/json-format.md` |
| IPC protocol | `docs/architecture/api/ipc_protocol.md` |
| Process protocol | `docs/architecture/api/process-protocol.md` |
| MuxConn wire format | `docs/architecture/api/wire-format.md` |
| UPDATE syntax | `docs/architecture/api/update-syntax.md` |
| Text format | `docs/architecture/api/text-format.md` |
| Text parser | `docs/architecture/api/text-parser.md` |
| Text coverage | `docs/architecture/api/text-coverage.md` |
| Config syntax | `docs/architecture/config/syntax.md` |
| Deprecated config options | `docs/architecture/config/deprecated-options.md` |
| Config transactions | `docs/architecture/config/transaction-protocol.md` |
| Config environment | `docs/architecture/config/environment.md` |
| Environment block | `docs/architecture/config/environment-block.md` |
| Config tokenizer | `docs/architecture/config/tokenizer.md` |
| YANG design | `docs/architecture/config/yang-config-design.md` |
| ExaBGP syntax | `docs/architecture/config/exabgp-syntax.md` |
| VyOS research | `docs/architecture/config/vyos-research.md` |
| Plugin modes | `docs/architecture/cli/plugin-modes.md` |
| CLI color system | `docs/architecture/cli/color-system.md` |
| Plugin testing | `docs/architecture/debugging/plugin-testing.md` |
| Edge: ASN4 | `docs/architecture/edge-cases/as4.md` |
| Edge: Confederation AS_PATH loop | `docs/architecture/edge-cases/confederation-aspath-loop.md` |
| Edge: ADD-PATH | `docs/architecture/edge-cases/addpath.md` |
| Edge: Extended msg | `docs/architecture/edge-cases/extended-message.md` |
| Route metadata | `docs/architecture/meta/README.md` |
| Role metadata | `docs/architecture/meta/role.md` |
| Forward pool | `docs/architecture/forward-congestion-pool.md` |
| Congestion industry | `docs/architecture/congestion-industry.md` |
| Subsystem wiring | `docs/architecture/subsystem-wiring.md` |
| Plugin mgr wiring | `docs/architecture/plugin-manager-wiring.md` |
| Command ownership | `docs/architecture/command-ownership.md` |
| Hub API commands | `docs/architecture/hub-api-commands.md` |
| RFC MAY decisions | `docs/architecture/rfc-may-decisions.md` |
| Architecture decisions | `docs/architecture/decisions/README.md` |
| Decision: pull-model metrics | `docs/architecture/decisions/001-pull-model-metrics.md` |
| ZeFS format | `docs/architecture/zefs-format.md` |
| Configuration storage | `docs/architecture/storage-backends.md` |
| Fleet config | `docs/architecture/fleet-config.md` |
| Fleet alarms | `docs/architecture/fleet-alarms.md` |
| Web interface | `docs/architecture/web-interface.md` |
| Web components | `docs/architecture/web-components.md` |
| Fleet interface | `docs/architecture/fleet-interface.md` |
| Chaos dashboard | `docs/architecture/chaos-web-dashboard.md` |
| CI format | `docs/architecture/testing/ci-format.md` |
| Interop testing | `docs/architecture/testing/interop.md` |
| QEMU integration | `docs/architecture/testing/qemu-integration.md` |
| CI workflows: which suite runs where, and what blocks | `docs/architecture/testing/ci-workflows.md` |
| CodeQL tracked package selection and cache dependency refusal | `internal/le/repo/codeql/`, `docs/architecture/testing/ci-workflows.md` |
| Test runner | `docs/architecture/testing/runner-architecture.md` |
| Plugin smoke runs | `docs/architecture/testing/smoke-run.md` |
| ExaBGP mapping | `docs/exabgp/exabgp-code-map.md` |
| ExaBGP compat | `docs/exabgp/exabgp-differences.md` |

## Keyword → Architecture Doc

| Keywords | Docs |
|----------|------|
| pcap, packet capture, capture-raw, LINKTYPE_RAW, TCP reassembly, decode a capture, tcpdump, Wireshark | `docs/architecture/diagnostics/packet-capture.md` |
| container, OCI image, container runtime, container operator surface, show container list, show container log, monitor container log, libcontainer, runc patch series, container init role, early role, cgroup, namespace, seccomp filter seam, ze_container, container doctor codes, container-cpu-limit, CONFIG_CFS_BANDWIDTH | `docs/guide/containers.md`, `docs/architecture/container/operator-surface.md`, `docs/architecture/container/runtime.md`, `internal/plugins/container/` (plugin), `internal/core/earlyrole/`, `ze-container-conf.yang`, `ze-container-cmd.yang`, `features/containers.md` |
| repository size history, codebase growth, lines per section per day, repo-history.json, ./le site history, section table, gained and lost lines | `docs/architecture/site-facts.md` (Size history), `internal/le/site/history/` |
| crash capture, kernel panic, pstore, ramoops, reserve_mem, kdump, crash-dump, show crashes, configured versus armed, harvest a crash record, execve past the stderr flush, crashlog.Exec | `docs/architecture/diagnostics/crash-capture.md`, `docs/guide/appliance.md`, `docs/guide/configuration.md` |
| buffer, iterator, parse, wire | `docs/architecture/core-design.md`, `docs/architecture/buffer-architecture.md`, `ai/rules/performance.md` |
| encode, Pack, WriteTo, alloc | `ai/rules/performance.md`, `docs/architecture/buffer-architecture.md` |
| string building, textbuf, Sprintf, concatenation | `docs/architecture/textbuf-string-building.md`, `ai/rules/performance.md` |
| counted wire parser, positional parser, Adopt, AdoptString, FromBytes, FromString, Word4, ReadUintSpace, ReadCountedBytes, ReadCountedString, PeekCountedHeader, CountedBytes, CountedStr | `docs/architecture/textbuf-string-building.md`, `internal/core/textbuf/parse.go`, `internal/core/textbuf/textbuf.go` |
| which pool, choose a pool, reuse memory, preallocate, slab, arena, block allocator, free list, ring buffer, blockpool, bufpool, BufMux, BufHandle, peerPool, sync.Pool | `docs/architecture/buffer-architecture.md` ("Choosing a pool"), `internal/core/blockpool/doc.go`, `internal/core/bufpool/doc.go` |
| copy-on-modify, forward buffer lifetime | `docs/architecture/buffer-architecture.md`, `docs/architecture/pool-architecture.md`, `docs/architecture/forward-congestion-pool.md` |
| tier, placement, core vs component vs plugin, compile-out | `docs/architecture/module-tiers.md`, `ai/rules/architecture.md` |
| UPDATE, message, build, route | `docs/architecture/core-design.md`, `docs/architecture/update-building.md`, `docs/architecture/encoding-context.md` |
| attribute, AS_PATH, NEXT_HOP, MED | `docs/architecture/core-design.md`, `docs/architecture/wire/attributes.md`, `docs/architecture/update-building.md` |
| community, ext community, large community | `docs/architecture/wire/attributes.md` |
| NLRI, prefix, MP_REACH, MP_UNREACH | `docs/architecture/core-design.md`, `docs/architecture/wire/nlri.md` |
| multiprotocol, AFI, SAFI, new family, new SAFI | `ai/patterns/bgp-family.md`, `docs/architecture/wire/nlri.md`, `docs/architecture/wire/capabilities.md` |
| capability, OPEN, negotiate | `docs/architecture/wire/capabilities.md` |
| dedup, attribute pool, zero-copy, lifecycle | `ai/rules/performance.md`, `docs/architecture/core-design.md`, `docs/architecture/pool-architecture.md`, `docs/architecture/encoding-context.md` |
| textbuf, string building, AppendTo, alloc-free | `docs/architecture/textbuf-string-building.md`, `ai/rules/performance.md`, `internal/core/textbuf/` |
| error message, actionable error, corrective action, remediation, fail closed | `ai/rules/cli.md`, `ai/rules/protocol.md`, `ai/rules/evidence.md` |
| guard, fail open, fail closed, silent no-op, zero value, valid-looking zero, bare map read, permissive default, inert constraint, dead guard | `ai/rules/evidence.md`, `ai/digests/aaa-auth.md` (the authorizer chokepoint and its fail-open bootstrap window) |
| forward, reflect, wire cache | `docs/architecture/core-design.md`, `docs/architecture/encoding-context.md`, `docs/architecture/update-building.md` |
| route, rib, storage | `docs/architecture/core-design.md`, `docs/architecture/route-types.md`, `docs/architecture/rib-transition.md`, `docs/architecture/plugin/rib-storage-design.md` |
| route selection, best path | `docs/architecture/route-selection.md` |
| route policy, source import, central import, hidden candidates | `docs/guide/route-policy.md`, `internal/core/rib/locrib/policy.go` (`admit`), `features/route-policy.md` |
| external system RIB, routing view, selected projection, route-view-open, routing-view reset | `docs/architecture/rib/unified-locrib.md` (Authoritative selected views), `docs/architecture/api/process-protocol.md` (System routing views), `pkg/plugin/rpc/route_view.go`, `internal/component/sysrib/register_route_view.go` |
| rib-routing-view, doctor-rib-routing-view-unavailable, ze_rib_view_ready | `docs/architecture/doctor-and-health-checks.md` (The runtime phase), `docs/plugin-development/metrics.md`, `internal/component/sysrib/doctor_route_view.go` (`findings`, `newRouteViewHealth`) |
| FSM, state, session, peer | `docs/architecture/behavior/fsm.md` |
| signal, SIGHUP, SIGUSR | `docs/architecture/behavior/signals.md` |
| reload fence, reload generation, show reload-status, wait for reload, reject/no-op observability | `docs/architecture/api/commands.md` ("show reload-status"), `internal/component/plugin/server/reload_generation.go`, `cmd/ze/hub/main_reload.go` |
| API, command, announce, withdraw | `docs/architecture/api/architecture.md`, `docs/architecture/api/capability-contract.md`, `docs/architecture/api/commands.md` |
| command grammar, usage line, `ze:modifier`, `one-of`, trailing argument group, send bgp flowspec action | `docs/architecture/config/yang-config-design.md` (extension table), `docs/architecture/bgp/on-demand-origination.md`, `internal/component/command/usage.go` |
| command failures, `RegisterFailures`, `CommandFailureDecl`, `failureRegistry`, `command-failures` | `docs/architecture/api/commands.md`, `docs/architecture/api/process-protocol.md`, `internal/component/command/failure.go`, `pkg/plugin/rpc/types.go` |
| command examples, `RegisterExamples`, `CommandExample`, `CommandExampleDecl`, `exampleRegistry`, `command-examples` | `docs/architecture/api/commands.md`, `docs/architecture/api/process-protocol.md`, `docs/plugin-development/commands.md`, `internal/component/command/example.go`, `pkg/plugin/rpc/types.go` |
| command payload contract, `AssertCommandPayloadContract`, `CheckCommandPayloadContract`, Gate 4 | `docs/contributing/testing.md`, `ai/patterns/cli-command.md`, `internal/component/command/commandtest/payload_contract.go` |
| display metadata gate, path purity gate, pipe naming gate, `M1`, `M2`, `P1`, `P2`, `N1`, `N2`, `displayMetadataDebt`, `displayPathDebt`, `pipeNamingDebt` | `docs/architecture/cli/root-namespace-grammar.md`, `internal/component/command/grammar/display_gates.go`, `internal/le/cli/grammar/displaydebt.go` |
| RFC 2545 condition flip, `doctor-bgp-next-hop-readvertise`, `refresh-selected`, `refeed-local`, `RelayReplayFamily` | `docs/architecture/bgp/interface-event-reactions.md`, `docs/architecture/bgp/replay-cursor.md`, `internal/component/bgp/reactor/reactor_readvertise.go`, `internal/component/bgp/reactor/readvertise_diagnostic.go` |
| text format, IPC, formatter, parser | `docs/architecture/api/text-format.md`, `docs/architecture/api/text-parser.md`, `docs/architecture/api/text-coverage.md` |
| IPC, wire format, muxconn | `docs/architecture/api/ipc_protocol.md`, `docs/architecture/api/wire-format.md`, `docs/architecture/api/process-protocol.md` |
| dissemination, selected-output owner, explicit attachment provenance | `docs/architecture/api/architecture.md` (Attaching a Process to a Peer), `docs/architecture/plugin/plugin-system.md` (Exclusive role claims), `internal/component/plugin/busgraph/dissemination.go`, `internal/component/plugin/server/dissemination.go`, `internal/component/plugin/registry/dissemination.go` |
| Stage-1 declaration validation, `stage1Checks`, `JudgeDeclaration`, `SchemaRegistry`, `HoldDeclaredPlugins`, `ExternalConfigRoots` | `docs/architecture/plugin/plugin-system.md`, `docs/architecture/api/process-protocol.md`, `internal/component/plugin/stage1/stage1_checks.go`, `internal/component/plugin/stage1/schema.go`, `internal/component/plugin/stage1/early_stage1.go` |
| command dispatch, `Dispatcher`, `CommandContext`, `RegisterRPCs`, streaming/interactive/completion/provider forwarding | `docs/architecture/api/commands.md`, `docs/architecture/cli/command-completion.md`, `internal/component/plugin/dispatch/command.go`, `internal/component/plugin/dispatch/handler.go`, `internal/component/plugin/dispatch/rpc_register.go` |
| managed hub, fleet server, device registry, managed alarms, managed audit | `docs/architecture/fleet-config.md`, `docs/architecture/fleet-alarms.md`, `internal/component/managed/hub/README.md`, `internal/component/managed/hub/managed.go`, `internal/component/managed/hub/audit.go` |
| plugin server locks, lock hierarchy, `reloadCoordinator`, `removalTracker`, `routeInstallTable`, `doctorWorkerPool`, `drainTracker`, `driftRegistry`, `inspectTracker`, `filterPushPool` | `docs/architecture/api/process-protocol.md`, `internal/component/plugin/server/server.go`, `internal/component/plugin/server/server_locks.go` |
| JSON, event format | `docs/architecture/api/json-format.md` |
| config, load | `docs/architecture/config/syntax.md`, `docs/architecture/config/tokenizer.md` |
| environment, env vars | `docs/architecture/config/environment.md`, `docs/architecture/config/environment-block.md` |
| web, dashboard, UI | `docs/architecture/web-interface.md`, `docs/architecture/web-components.md`, `docs/architecture/chaos-web-dashboard.md` |
| graphical configuration actions, confirmed commit, monitored commit, `commit monitored`, browser CLI format, set cli format | `docs/guide/config-editor.md`, `docs/architecture/cli/README.md` and `docs/architecture/ssh/README.md` (heartbeat of `commit monitored`), `internal/component/config/confirm/monitored.go`, `internal/component/web/graphical_actions.go`, `internal/component/web/cli_format.go`, `internal/component/cli/session_format.go`, `test/web/cli-session-format.wb` |
| templ, `.templ`, generated markup, view-model type safety | `./le doc check templ-output` (Dev Tools above), `tools.go`, `internal/component/web/templ_typesafety_test.go` |
| per-page asset imports, `page_assets.go`, `pageAssets`, `//ze:page`, htmx extension per page | `./le web assets check` (Dev Tools above), `internal/le/web/assets.Write`, `internal/test/markupcheck/head.go` |
| golden fixture, candidate capture, golden-output, rendered markup, template bytes, byte-for-byte HTML | `docs/architecture/web-components.md` (Markup guards), `internal/test/golden` |
| rendering-engine port, pre-port bytes, normalized HTML comparison | `go test -run 'Test(Web|LG)TemplPortFidelity' ./internal/component/web ./internal/component/lg -port-ref=<sha>`, `internal/test/golden/portcheck.go`, `internal/test/golden/normalize.go` |
| HTML in a Go string, inline script, inline style, `onclick`, `hx-on`, CSP `'self'`, asset 404, `map[string]any` in a component | `internal/test/markupcheck`, `internal/test/templcheck` (Dev Tools above), `ai/rules/architecture.md` ("Server-Rendered Markup") |
| subsystem, wiring, plugin manager | `docs/architecture/subsystem-wiring.md`, `docs/architecture/plugin-manager-wiring.md` |
| bridge, direct call, request/response, sync handler | `docs/architecture/core-design.md` (section 9), `ai/rules/plugins.md` (DirectBridge), `plan/learned/DESIGN-HISTORY.md` "Plugin system: architecture" |
| forward pool, congestion | `docs/architecture/forward-congestion-pool.md`, `docs/architecture/congestion-industry.md` |
| hub, API commands | `docs/architecture/hub-architecture.md`, `docs/architecture/hub-api-commands.md` |
| cache, update cache | `docs/architecture/update-cache.md`, `docs/architecture/update-density-analysis.md` |
| metadata, route meta | `docs/architecture/meta/README.md` |
| interop, test infra, raw injector, inject.msg sidecar, python speaker, speaker-args, independent bgp peer | `docs/architecture/testing/interop.md`, `docs/architecture/testing/ci-format.md` |
| GoBGP export reload, SIGHUP unchanged best, secondary route withdrawal, applied GoBGP patch, gobgp-patch-sha256 | `docs/architecture/testing/interop.md` (GoBGP export-reload successor proof), `internal/le/interoplab/bgp/check_gobgp_reload_patch.go`, `test/interop/gobgp-v4.11.0-export-reload.patch` |
| zefs, blob, netcapstring, storage | `docs/architecture/storage-backends.md`, `docs/architecture/zefs-format.md`, `docs/architecture/fleet-config.md` |
| config history, object/<sha256>, content-addressed version, dangling entry, orphan object, dangling pointer | `docs/architecture/storage-backends.md`, `internal/component/config/storage/history.go`, `internal/component/config/storage/history_check.go` |
| ze init, bootstrap the store, import a blob, --from, --force, --seed, --managed | `docs/architecture/storage-backends.md`, `docs/guide/quickstart.md`, `internal/plugins/init/main.go` |
| fleet, managed, server, backup, bootstrap | `docs/architecture/fleet-config.md` |
| fleet drift, hash chain, SHA-1 chain, diff resync, FoldFull, FoldDiff, ComputeDiff, ApplyDiff, config-resync-failed, doctor-managed-chain-drift, doctor-managed-chain-unreadable | `docs/architecture/fleet-config.md` (Configuration hash chain and diff-based resync), `docs/architecture/fleet-alarms.md`, `pkg/fleet/chain.go`, `pkg/fleet/diff.go`, `internal/component/managed/chain.go`, `internal/component/managed/hub/managed_chain.go` |
| fleet alarms, show fleet alarm, show fleet alarm history, ManagedAlarmStore, AlarmKindRegistry, bus hub alarms | `docs/architecture/fleet-alarms.md`, `internal/component/managed/hub/managed_alarms.go`, `internal/component/managed/cmd_alarms.go` |
| fleet audit, show fleet audit, ManagedAuditStore, bus hub audit, fleet-audit-receipts, doctor-managed-audit-write-failed, doctor-managed-audit-dropped, doctor-managed-audit-corrupt, doctor-managed-audit-receipt-gap | `docs/architecture/fleet-config.md`, `docs/guide/audit.md`, `docs/architecture/zefs-format.md`, `internal/component/managed/hub/audit.go`, `internal/component/managed/cmd_audit.go`, `internal/component/managed/audit_receipts.go` |
| fleet interface, /fleet/, fleetui, estate page, sample estate, ze_fleet_ui, ze_fleet_ui_sample, review build, zem, zem-demo, fleet manager build, launcher-lib | `docs/architecture/fleet-interface.md`, `internal/component/web/fleetui/`, `zem`, `zem-demo`, `launcher-lib` |
| FlowSpec | `docs/architecture/wire/nlri.md`, `docs/architecture/wire/nlri-flowspec.md` |
| VPN, L3VPN, MPLS-VPN, 6PE | `docs/architecture/wire/nlri.md` |
| EVPN, MAC-IP | `docs/architecture/wire/nlri.md`, `docs/architecture/wire/nlri-evpn.md` |
| BGP-LS, link-state | `docs/architecture/wire/nlri-bgpls.md`, `docs/architecture/wire/bgpls-attribute-naming.md` |
| ExaBGP, migrate, exabgp.yang | `docs/exabgp/exabgp-code-map.md`, `docs/exabgp/exabgp-differences.md`, `ai/patterns/bgp-family.md` (Section 5b) |
| VyOS, migrate, home CPE conversion | `docs/guide/migrating-from-vyos.md` |
| ASN4, AS4 | `docs/architecture/edge-cases/as4.md` |
| ADD-PATH | `docs/architecture/edge-cases/addpath.md` |
| extended message | `docs/architecture/edge-cases/extended-message.md` |
| test, functional, .ci, verify failures | `docs/functional-tests.md`, `docs/architecture/testing/ci-format.md` |
| smoke, le test smoke, smoke.ci, fakecrash, crashsig, smoke-opt-out, smoke-hold, smoke-no-combine | `docs/architecture/testing/smoke-run.md`, `internal/le/test/smoke/`, `internal/le/test/crashsig/`, `internal/test/plugins/fakecrash/` |
| RFC requirement coverage, RFC MUST tests, rfc-requirements, RFC requirement tag, ./le rfc check, ./le rfc update | `./le rfc check`, `standards/rfc/requirements/<stem>.md` (one RFC's rows), `ai/RFC-REQUIREMENTS.md` (the index), `ai/skills/ze-rfc.md`, `docs/contributing/rfc-implementation-guide.md`, `docs/functional-tests.md` (RFC Requirement Tags) |
| RFC partial proof, clause-scoped evidence, tested/gap selectors, zero whole credit | `docs/contributing/rfc-conformance-gates.md` (Clause-scoped evidence), `ai/skills/ze-rfc-audit.md`; existing records retain identities, scope edits invalidate audit binding |
| RFC Linux limit, linux-limit annotation, linux-cannot, attainable ceiling, ceiling exclusions | `docs/contributing/rfc-conformance-gates.md` (The Linux-limit annotation; Coverage figures), `docs/architecture/linux-limitations.md` (the register), `docs/contributing/gh-pages.md` (Quality pages); a verified kernel `blocks` entry and owner attestation are required; proof denominators never shrink |
| RFC extraction sign-off, extraction completeness, what the summary MISSED, unextracted obligation, normative site, extraction register, rfc2119/prose/manual-walk, drain budget, ./le rfc extraction create, ./le rfc extraction report | `standards/rfc/extraction/README.md`, `./le rfc extraction create`, `./le rfc extraction report`, `standards/rfc/drain-budget.txt`, `ai/rules/rfc-conformance.md` (the walk of a requirement list), `docs/contributing/rfc-conformance-gates.md` (the ratchets), `ai/RFC-REQUIREMENTS.md` (Extraction sign-off) |
| Apply a whole extraction walk, bulk classification, decisions file, site disposition, exclusion kind, binds-another-role producer, feature-out-of-scope quote, residual note, ./le rfc extraction classify | `standards/rfc/extraction/README.md` (Applying a walk), `docs/contributing/rfc-conformance-gates.md` (The extraction sign-off), `./le rfc extraction classify decisions <path>` |
| RFC audit verdict, standards/rfc/audit schema, enforced/weak/wrong/unimplemented/not-applicable, no_code_path, upgrade_reason, units map, code map, SHIFTED verdict, stale audit verdict, ./le rfc reseal, ./le rfc audit-stamp, audit-stamp mode rejudge, re-judge a verdict, requirement_sha, pending verdicts, audit coverage | `ai/skills/ze-rfc-audit.md` (the verdict vocabulary, the four freshness states, how a new verdict is stamped, and how `mode rejudge` replaces a re-judged one), `./le rfc audit-stamp`, `./le rfc reseal`, `ai/RFC-REQUIREMENTS.md` (Audit coverage), `internal/le/rfc.UnitAt` (the definition of the tagged unit), `ai/rules/rfc-conformance.md` (a summary or a verdict is never the authority) |
| claim discrimination, over-claiming tag, does the test prove what the tag says, proof route, mutant/revert, no-break escape, standards/rfc/discrimination, ./le rfc discriminate, ./le rfc record, claim-sha | `docs/contributing/rfc-conformance-gates.md` (The discrimination record; the two proof routes; the escape), `standards/rfc/discrimination/README.md` (the artifact contract), `./le rfc discriminate` (propose), `./le rfc record` (observe and write), `ai/RFC-REQUIREMENTS.md` (Claim discrimination), `ai/skills/ze-rfc.md` |
| RFC priority tree, RFC dependency graph, builds-on/updated-by edge, graph level, release profile, use-case profile, technology aggregate, Absent RFC, standards/rfc/profiles/, standards/rfc/graph.tsv, ./le rfc tree, ./le rfc next | `docs/contributing/rfc-conformance-gates.md` (Profiles and aggregates; The dependency graph; The priority tree), `standards/rfc/profiles/` (one file per profile; `Release: yes` marks a release profile), `standards/rfc/graph.tsv` (generated by `./le rfc update`, never edited), `./le rfc tree profile <name>`, `./le rfc next` |
| payload-predicate waits, sleep elimination, ci-sleep ratchet, ci-sleep justification, engine-step predicates (`matches=`, `absent=`, `json=`) | `docs/functional-tests.md` ("Payload-predicate waits"), `docs/architecture/testing/ci-format.md` ("Engine Steps"), `ai/rules/testing.md`, `internal/test/runner/engine_steps.go` |
| poll loop, wait loop, waiting for a background command, watcher, waiting for QEMU boot | `ai/rules/commands.md`, `ai/rules/repo-maintenance.md` (poll-loop), `internal/le/hookruntime/bash.go` |
| netdata, telemetry, prometheus, metrics, monitoring, collector | `docs/guide/monitoring.md`, `docs/plugin-development/metrics.md`, `features/netdata-compatible-os-telemetry.md`, `ai/digests/observation-telemetry.md` |
| feature maturity, feature status, declare a feature, supported, experimental, partial, feature level, site feature card | `docs/contributing/feature-maturity.md`, `features/<id>.md`, `./le feature check`, `./le feature report`, `./le feature run` |
| DHCP, dhcp-server, lease, pool | `internal/plugins/dhcpserver/` (plugin), `ze-dhcp-server-conf.yang` |
| NTP, time sync | `internal/plugins/ntp/` (plugin), `ze-ntp-conf.yang` |
| AS112, anycast DNS, EMPTY.AS112.ARPA, reverse DNS sink, RFC 7534, RFC 7535 | `internal/plugins/as112/` (plugin), `internal/core/dnsserver/` (shared DNS harness), `internal/component/iface/address_owner.go` (address-ownership registry), `ze-as112-conf.yang`, `docs/guide/as112.md` |
| dns-source, learned resolvers, show system dns, DHCPv4 option 6 source, RA RDNSS source, IPCP DNS, MS-Primary-DNS-Server, RFC 2548 | `internal/core/dnssource/` (lists, selection, records), `internal/component/config/system/resolv.go` (registry), `internal/plugins/system-dns-cmd/` (`show system dns`), `internal/component/config/system/doctor_dns_source.go` (doctor checks), consumers in `internal/plugins/dnsresolver/`, `internal/plugins/dhcpserver/`, `internal/component/iface/ra_dns_source.go`, `internal/component/l2tp/plugins/pool/dns_source.go`, `internal/component/l2tp/plugins/authradius/extract_dns.go` | `docs/features/dns-resolver.md` |
| interface address replay, late address subscriber | [Signal](../internal/core/iface/events/register.go), [Bus topics](../docs/features/interfaces.md#bus-topics) |
| LAN DNS resolver, caching forwarder, dns-resolver, recursive DNS for LAN clients, ze_dns_resolver | `internal/plugins/dnsresolver/` (plugin), `internal/core/dnsserver/recursive.go` (recursive wrapper), `ze-dns-resolver-conf.yang`, `docs/architecture/dns/lan-resolver.md`, `docs/guide/dns-resolver.md`, `ai/digests/dns-services.md` |
| sysctl, kernel tuning, profile | `internal/component/sysctl/` (plugin), `ze-sysctl-conf.yang` |
| firewall, nftables, NAT, masquerade, tproxy, socket-transparent, external set | `internal/component/firewall/` (component), `ze-firewall-conf.yang` |
| PPPoE, pppoe-client, access concentrator | `internal/component/l2tp/pppoe/` (AC), `internal/component/iface/` (client), `ze-pppoe-conf.yang` |
| L2TP interop, kl2tpd, many sessions per tunnel, ff 03, ACFC | `docs/labs/l2tp-interop.md`, `internal/le/interoplab/l2tp/scale.go`, `internal/le/interoplab/l2tp/scale_window.go`, `internal/le/interoplab/l2tp/ppp_framing.go` |
| L2TP guarded disconnect, expected-id, immutable Birth, original listener name, retained cleanup retry | `docs/guide/l2tp.md` (Destructive commands; Disconnect), `docs/architecture/l2tp/subscriber-session-model.md`, `internal/component/l2tp/cmd/session_teardown.go`, `internal/component/l2tp/session_capture_audit.go`, `internal/component/l2tp/listener_inventory.go` |
| PPP MRU, authentication-allow, authentication allow-list, CHAP-only, PAP fallback | `docs/guide/l2tp.md`, `docs/guide/pppoe.md`, `internal/component/l2tp/ppp/auth_policy.go` |
| PPP cleanup, doctor-ppp-cleanup, unconfirmed session removal | `docs/guide/monitoring.md`, `internal/component/l2tp/ppp/cleanup_health.go`, `internal/component/l2tp/doctor_cleanup.go` |
| wireguard, WireGuard, wg | `internal/component/iface/wireguard.go`, `ze-iface-conf.yang` |
| VRRP, first-hop redundancy, virtual router, keepalived, gateway redundancy, virtual MAC | `internal/plugins/vrrp/` (plugin), `internal/component/iface/macvlan.go` (per-group virtual-MAC macvlan), `ze-vrrp-conf.yang`, `docs/guide/vrrp.md`, `docs/features/rfc-status.md` (First-hop redundancy) |
| static route, default route | `internal/plugins/static/` (plugin), `ze-static-conf.yang` |
| conntrack, connection tracking | `internal/component/config/system/conntrack.go`, `ze-system-conf.yang` |
| archive, config backup, revision | `internal/component/config/archive/`, `ze-system-conf.yang` |
| SSH, authentication, user, public-key | `internal/component/ssh/`, `ze-ssh-conf.yang` |
| PKI, local CA, local-ca location, inline CA bundle, CA recovery | `docs/guide/configuration.md#local-certificate-authority`, `docs/architecture/pki/pki-store.md`, `internal/component/pki/` |
| IPsec, IKE, IKEv2, SA, child SA | `ai/digests/ipsec-ike.md`, `internal/component/ike/` |
| EAP, NAT-T, MOBIKE | `ai/digests/ipsec-ike.md`, `internal/component/ike/` |
| virtual IP, CFG_REQUEST, CFG_REPLY, Configuration payload, remote-access pool, virtual-ip-pool | `internal/component/ike/engine/cp.go`, `internal/component/ike/engine/virtual_ip.go`, `internal/core/eap/pool.go`, `docs/architecture/ike/ipsec-14-responder.md`, `docs/guide/ipsec.md` |
| XFRM, xfrm interface, VTI, netlink library, go mod vendor | `ai/digests/ipsec-ike.md`, `internal/component/ike/`, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (vendored netlink library patches, recovery command, and owning gate), `internal/le/vendorpatch/patches/netlink-xfrm-*.patch` (an ordered series, applied in file-name order) |
| standard library patch, crypto/tls patch, go build -overlay, GOROOT, TLS session_id | `docs/contributing/patching-the-standard-library.md` |
| subscriber, session, PPPoE, L2TP | `ai/digests/subscriber.md`, `internal/component/l2tp/pppoe/` |
| editor, TUI, completion, headless | `internal/component/cli/`, `test/editor/`, `ai/rules/testing.md` (Editor Tests section) |
| top run, top set, root completion, LineBehindTop | `docs/architecture/cli/command-completion.md` |
| offline flag completion, FlagValueText, registered flag values, completion flag-value | `docs/architecture/cli/plugin-modes.md` (Offline flag completion), `docs/architecture/cli/command-completion.md` |
| diagnostic, doctor, health, readiness, plugin setup, setup outcome, show plugin list, why is this feature absent | `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/diagnostics/production-diagnostics.md`, `ai/rules/repo-maintenance.md` |
| show system diagnostics, live diagnostics, diagnostic snapshot, ze://diagnostics | `internal/component/cmd/show/diagnostics.go`, `docs/architecture/diagnostics/production-diagnostics.md` |
| flight recorder, show system trace, request system trace snapshot, show system profile summary, mutex profile, block profile | `internal/core/flightrec/flightrec.go`, `internal/component/cmd/show/trace.go`, `internal/component/cmd/show/profile.go`, `internal/component/cmd/show/profile_summary.go`, `docs/architecture/diagnostics/production-diagnostics.md`, `docs/architecture/diagnostics/procfs-diagnostics.md` |
| BGP OPEN connection refusal, strict-BFD BGP hold expiry, doctor-bgp-open-connection-refused, doctor-bgp-bfd-wait-hold-expired | `docs/architecture/behavior/fsm-open-sent.md` (Connection diagnostics), `internal/component/bgp/reactor/session_problem_diagnostic.go` |
| error inventory, user-visible messages, which errors name a fix, surface writer, ./le arch error-inventory | `docs/contributing/error-inventory.md`, `ai/rules/user-facing-errors.md` |
| EventBus, event, pub/sub, subscribe, emit | `pkg/ze/eventbus.go`, `ai/rules/plugins.md` (EventBus Typed Payloads), `internal/core/events/typed.go` |
| DirectBridge, bridge, direct call, typed handler | `pkg/plugin/rpc/bridge.go`, `ai/rules/plugins.md` (DirectBridge), `plan/learned/DESIGN-HISTORY.md` "Plugin system: architecture" |
| BFD, bidirectional forwarding | `docs/architecture/bfd.md` |
| GTSM, TTL security, RFC 5082, ze_gtsm, RTAX_HOPLIMIT | `docs/architecture/gtsm.md`, `standards/rfc/short/rfc5082.md`, `internal/component/gtsm/` |
| resolve, origin, pipe, pipe operator, ASN to registry, RIR delegation, delegation source, mirror the registry files | `docs/architecture/resolve.md`, `ai/rules/cli.md`, `internal/component/config/system/yang/ze-system-conf.yang` (`system/rir/delegation-source`) |
| MCP, model context protocol | `docs/architecture/mcp/`, `internal/component/mcp/` |
| MCP real clients, Claude Code, Codex, catalog token cost, client verification lane | `docs/contributing/mcp-client-verification.md` (owner-run only); bytes side: `le test mcp` verb `tools-size` |
| set an operator's agent up, agent skill, ze stub skill, agent harness, session-start hook, ze create agent skill, ze show agent skill, ze delete agent skill, ze show agent context | `docs/guide/ai-agent.md` (how-to), `docs/features/ai-first.md` (Setting an agent up, Session context), `internal/plugins/skills/agent_skill.go`, `internal/plugins/skills/agent_stub.go`, `internal/plugins/skills/agent_hook.go`, `internal/plugins/skills/agent_context.go`, `internal/core/skillstub` |
| self-update, manifest, auto-update | `docs/architecture/appliance/self-update.md`, `docs/guide/self-update.md` |
| ASPA, path verification, RTR | `docs/guide/rpki.md` (ASPA Path Verification), `internal/component/bgp/plugins/rpki/`, `docs/features/rfc-status.md` (draft-ietf-sidrops-aspa-verification) |
| BMP, monitoring protocol | `docs/guide/bmp.md`, `internal/component/bgp/plugins/bmp/`, `docs/architecture/api/commands.md` (bmp-sessions, bmp-peers) |
| docker-host, setup docker host, docker-host image, ze Colima profile, ze-docker-host | `docs/architecture/appliance/docker-host.md`, `internal/appliance/dockerhost/`, `cmd/ze-docker-host/`, `internal/le/setup/docker/host/`, `deploy/appliance/docker-host/binaries.json`, `./le setup docker host build`, `./le setup docker host start` |
| docker, container, scratch, lab image | `docs/guide/docker.md` (both images), `deploy/docker/Dockerfile`, `deploy/docker/Dockerfile.lab` |
| labtest, package test server container, real server in a unit test, stayrtr container, docker build tag, docker-peers, ZE_REQUIRE_DOCKER | `docs/architecture/testing/interop.md` (A package test's own server container (labtest)), `internal/le/interoplab/labtest/labtest.go`, `docs/architecture/testing/qemu-integration.md` (The docker population), `./le test integration docker-peers` |
| lab cleanup, leftover containers, orphan lab resources, killed lab run, lab owner labels, ze.lab.run, ze.lab.pid, ze.lab.launch, ZE_LAB_LAUNCH, ChildEnvironment, CleanupOwnedOrphans | `docs/architecture/testing/interop.md`, `./le test integration clean dry`, `./le test integration clean`, `internal/le/interoplab/orphans.go`, `internal/le/interoplab/run_identity.go` |
| live RPKI, live-rpki, real RTR cache, Cloudflare RPKI data | `docs/functional-tests.md` (Live RPKI), `internal/component/bgp/plugins/rpki/rpki_live_test.go`, `./le test integration live-rpki` |
| netlab, containerlab, lab topology, daemon integration, contrib | `docs/guide/netlab.md` (how-to), `website/labs/netlab/index.html` (what the lab proves, the live check), `deploy/netlab/README.md`, `deploy/netlab/ze.yml`, `deploy/netlab/ze/`, `./le test netlab check`, `deploy/docker/Dockerfile.lab` |
| chaos, fault injection, scheduler | `docs/architecture/chaos-web-dashboard.md`, `docs/guide/chaos-testing.md` |
| changed set, scoped verify, which packages changed, change-set selector, reverse dependency depth, feature scope, staticcheck matrix rows, `ZE_VERIFY_SCOPE_TAGS` | `./le repo changed scope`, `internal/le/repo/changed.Answer`, `internal/le/go/staticcheck.Answer`, `docs/architecture/testing/verify-freshness-scope.md`, `ai/rules/commands.md` |
| declared failure group, VERIFY FAILURE GROUP, whose red is this, attributing a structural red, failure index | `internal/le/verify/engine.RunMode`, `internal/le/doc/wiring.Group`, `internal/le/verify.Reds`, `docs/architecture/testing/verify-freshness-scope.md`, `ai/rules/precommit-verify.md` |
| commit, commit script, commit message, verified commit, verify freshness, owner override, commit no test, push debt, gate owed, push refused | `internal/le/commit.Answer`, `internal/le/verify/status.Answer`, `ai/rules/git-safety.md`, `ai/rules/precommit-verify.md`, `ai/skills/ze-commit.md`, `ai/skills/ze-commit-check.md` |
| commit-time scoped compile gate, compileRefusal, JudgeChange, no-compile, commit breaks package, unselected missing file | `docs/contributing/committing.md` ("What the command refuses", `compileRefusal`), `docs/architecture/testing/tracked-build-gate.md` ("The scoped compile at commit time"), `internal/le/commit/compilegate.go`, `internal/le/repo/compiles/change.go` |
| commit approval clean, approval cleanup, consumed approval rows, approval kind, captured approval namespace, renewed verdict, ledger process lock | `docs/contributing/committing.md`, `internal/le/commit/approval_actions.go` `ApprovalAnswer`, `internal/le/rfc/approval_storage.go` `PruneApprovals` |
| update report, weekly update, Zeledon, ze-news, Discord announcement, website changes, homepage latest updates, milestone review | `ai/skills/ze-update-report.md`, `website/AI.md`, `website/changes/discord/STYLE.md`, `internal/le/weekly`, `internal/le/site` |
| spec status, spec metadata, design approval, design documents, design judge, Codex judge reads, Thomas away, RFC gaps, spec closure, release fixes, release validation, release delivery, release features, post-release features, post-release engineering, proposals, work not done, session handoff, handover | `ai/rules/planning.md`, `docs/contributing/spec-workflow.md`, `plan/README.md`, `plan/templates/TEMPLATE.md`, `plan/templates/TEMPLATE-CLOSURE.md`, `./le spec status` |
| self-improvement, discoverability, discovery, new tool, self-check, verification gate | `ai/rules/repo-maintenance.md`, `docs/contributing/documentation-testing.md` |
| inventory, command-list, doc drift, reviewed claim, doc-reviewed ledger, source anchor, doc index | `ai/rules/repo-maintenance.md`, `ai/rules/writing.md`, `docs/contributing/documentation-testing.md`, `plan/doc-reviewed/`, `internal/le/doc/wiring.ReviewedDir`, `./le repo inventory`, `./le doc yang-contract`, `./le doc index` |
| style guide read, first Go edit, Go style gate, `writeStyleGuideRead`, document read marker | `docs/contributing/ze-go-style.md` (the page to read), `.claude/hooks/README.md` (`writeStyleGuideRead`, `bashDocumentRead`, `mark-source-read`), `internal/le/hookruntime/writeedit.go`, `internal/le/hookruntime/readgate.go` |
| design door read, first code edit, door gate, `writeDesignDoorsRead`, spec door gate, `writeSpecDoorsRead`, door-base header, platform door | `ai/doors/README.md` (what the gate requires), `ai/doors/system.md`, `.claude/hooks/README.md` (`writeDesignDoorsRead`, `writeSpecDoorsRead`, `writeDocsRead`, `bashDocumentRead`, `mark-source-read`), `internal/le/hookruntime/writeedit.go`, `internal/le/hookruntime/specdoors.go`, `internal/le/hookruntime/docsread.go`, `internal/le/hookruntime/readgate.go` |
| how an agent reads before working, reading protocol, six-step reading order, pre-work reading | `docs/contributing/navigating-the-code.md` (How an agent reads before working), `ai/INSTRUCTIONS.md`, `ai/rules/documentation.md` |
| subsystem README.md, local subsystem index, primary design document, what to read before editing | `docs/contributing/navigating-the-code.md` (Subsystem code README.md format), `./le doc check hierarchy` |
| public pages, which pages does a change reach, owed page, `./le doc pages list`, `no-news` reason, news fragment | `docs/architecture/le-tooling.md` (The public pages a change reaches), `ai/rules/documentation.md`, `docs/contributing/committing.md` (What the command refuses), `website/changes/fragments/README.md` |
| doc coverage, undocumented file, undocumented subsystem, coverage baseline, `./le doc coverage` | `docs/contributing/navigating-the-code.md` (Which index answers which question), `./le doc coverage report`, `./le doc coverage check` |
| compound condition, one fact per guard, split guard, `\|\|` guard, compound guard | `docs/contributing/ze-go-style.md` "Control flow a reader can simulate", `./le arch compound-guard check`, `internal/le/arch/compoundguard` |
| literal restates a registry, hardcoded plugin name list, copied key set, central enumeration, hand-called doctor check, enumeration exempt marker, enumeration gated marker, gated by, agreement test, YANG enumeration agreement, `// enumeration: yang` | `ai/rules/principles.md`, `docs/architecture/config/yang-config-design.md` (Checking Go values against a YANG enumeration), `./le arch enumeration check`, `./le arch enumeration report`, `internal/le/arch/enumeration` |
| clear, clear command, clear dns, clear interface, clear ipsec | `internal/component/resolve/cmd/` (dns), `internal/component/iface/cmd/` (interface), `internal/component/ike/cmd/` (ipsec), `internal/component/cmd/clear/` (verb root) |
| command grammar, verb-first, command alias, grammar gate | `ai/rules/cli.md` (Mechanical Enforcement), `./le cli grammar`, `docs/architecture/cli/root-namespace-grammar.md` |
| which verb, verb semantics, read-only verb, idempotent command, side effect, selector placement, narrowing versus shaping, least surprise | `docs/architecture/cli/command-verbs.md` |
| flag or keyword, --flag, flag register, flag registry, offline flag, client flag to the daemon, --json versus pipe | `ai/rules/cli.md` (`--flag` or Keyword), `./le cli grammar`, `internal/component/command/grammar/flags.go`, `docs/architecture/cli/root-namespace-grammar.md` |
| DispatchCommandArgs, typed inter-plugin dispatch, tokenizer bypass | `docs/architecture/api/process-protocol.md`, `ai/digests/plugin-transport.md`, `ai/rules/plugins.md` |
| RawMessage, double marshal, callback passthrough, SDK callback | `docs/architecture/api/process-protocol.md`, `ai/digests/api-ipc.md` |
| pipe first, pipe last, pipe metadata | `ai/rules/cli.md` (The Rule (pipes)), `docs/guide/command-reference.md`, `docs/features/formatting.md` |
| RIB dump, bounded dump, replay batching, update cursor | `docs/architecture/bgp/replay-cursor.md`, `ai/digests/rib.md` |
| plugin internal keyword, in-process plugin config | `docs/guide/plugins.md` (the `internal` keyword), `ai/patterns/plugin.md` |
| plugin declarations, query mode, declare mode, ZE_PLUGIN_MODE, ask a plugin what it declares without running it, show plugin declarations | `docs/architecture/cli/plugin-modes.md` (Query Mode), `docs/features/introspection.md` (the six states), `docs/plugin-development/protocol.md` (`sdk.RunOrDeclare`), `internal/component/plugin/declarations.go` |
| plugin conformance, validate a plugin, valid plugin, conformance checker, not-judged, show plugin conformance run, le plugin conformance check | `docs/plugin-development/testing.md` (Checking That a Program Is a Valid Plugin), `docs/architecture/plugin/plugin-system.md` (One table of Stage 1 checks), `internal/component/plugin/conformance/` |
| appliance auth, local admin, bootstrap auth, RBAC | `docs/guide/operator-access-rbac.md`, `ai/digests/aaa-auth.md`, `internal/component/authz/`, `internal/component/aaa/` |
| appliance, appliance iso, appliance build, appliance init | `internal/appliance/`, `docs/guide/appliance.md`, `docs/guide/ze-install.md`, `./le build`, `./le test qemu` |
| hardware model, model file, `.model`, appliance model list, appliance model show, doctor-appliance-model, generic model, model serial console, model driver report, drivers were not checked | `docs/architecture/appliance/kernel-profiles.md` ("The hardware model registry", "A model's drivers against the fragments"), `docs/architecture/appliance/iso-installer.md` ("Traps"), `docs/architecture/appliance/hardware-models.md`, `deploy/appliance/models/README.md`, `internal/appliance/modelreg.go`, `internal/appliance/modelconsole.go`, `internal/appliance/modeldrivers.go`, `internal/appliance/cmd_model.go` |
| slow PPP interface removal, mass disconnect, tunnel teardown, pppN cleanup, PPPIOCRELEASEUNITS, unregister many, unitReleaser | `docs/architecture/appliance/kernel-profiles.md` ("Removing many PPP interfaces together"), `internal/component/l2tp/ppp/kernel/unit_release.go` |
| runtime kernel profile, kernel config, TCP_MD5SIG, TCP-MD5 unavailable, ENOPROTOOPT, built-in kernel requirement, appliance image kernel, KernelPackage | `docs/architecture/appliance/kernel-profiles.md`, `docs/architecture/appliance/gokrazy-build-pins.md`, `deploy/kernel/runtime/runtime.config`, `deploy/kernel/runtime/runtime.require` |
| loadable driver, kernel module, module loader, cold-plug, coldplug, modalias, finit_module, NIC has no driver, driver not loaded, doctor-module-missing, startprep, start step | `docs/architecture/appliance/kernel-profiles.md` ("Built in or loadable", "Loading driver modules on the device"), `internal/plugins/coldplug/`, `cmd/ze/startprep/`, `docs/guide/appliance.md` ("Hardware drivers") |
| vendor kernel module loader, kernelrelease, -ze suffix, ze kernel module load, load-kernel-modules, ze.daemon.load-kernel-modules, doctor-kernel-module-status, doctor-kernel-module-not-shipped, doctor-kernel-module-loader-missing, doctor-kernel-modules-disabled, doctor-kernel-unrecognised-distribution, LoadKernelModulesPreStep | `docs/architecture/doctor-and-health-checks.md` ("Fifth action: vendor-kernel module loader"), `docs/guide/ze-install.md` ("Automatic kernel module loading (vendor kernels)"), `internal/core/kernelrelease/kernelrelease.go`, `internal/component/kernelcap/loader/loader.go`, `internal/component/kernelcap/doctor_modules.go`, `internal/plugins/systemd/unit.go` |
| debian-guest, Debian 13 guest, v6.12 kernel, stock distribution kernel in a guest, vrf module load proof, CONFIG_NET_VRF=m | `docs/architecture/testing/qemu-integration.md` ("The Debian 13 guest"), `internal/le/test/qemu/debianguest.go` |
| vpn-kernel, built-in VPN, ESP transform matrix, no modprobe, PWM fan kernel proof | `docs/architecture/testing/qemu-integration.md` (“VPN facilities without module loading”), `docs/architecture/appliance/kernel-profiles.md`, `internal/le/test/qemu/vpnproof.go` |
| New third-party import, dependency ledger, approve a dependency, module approved for one use, `deps approve`, `deps check` | `docs/contributing/dependency-approval.md`, `dependency-ledger.txt`, `internal/le/deps/`, `internal/le/commit/dependencies.go` |
| Third-party credits, licence record, copyright holder, licence text in the binary, module with no credit, `deps credits check`, `deps credits update`, credits data, `ze thanks` data | `docs/architecture/third-party-credits.md`, `docs/contributing/dependency-approval.md` (What a new dependency owes), `website/data/dependencies.json`, `internal/le/deps/credits/`, `internal/core/credits/data/` |
| Dependabot alert on vendored go.mod, third_party/gokrazy/modcache manifest, bump gokrazy init, appliance dependency bump, CVE on vendored appliance dep | `ai/rules/platform-linux.md`, `./le setup install`, `internal/le/setup/`, `.github/dependabot.yml` |
| TFTP client, tftp scheme, ze init --from tftp://, tftp URL, OACK check, blksize windowsize tsize client | `docs/architecture/appliance/on-device-installer.md` (the tftp scheme), `internal/core/fetch/tftp.go`, `internal/core/tftp/`, `docs/architecture/provisioning/tftp-server.md` |
| installer initrd QEMU evidence, R-6 fault injection, ze.mac pin, rescue console, Ventoy ISO-on-FAT, ze_installer_fault, ZE_INITRD_FAULT | `internal/le/test/qemu/`, `internal/install/disk/fault_linux.go`, `./le test qemu installer-scenarios`, `./le test qemu installer-ventoy`, `docs/functional-tests.md` |
| VPP hugepage boot reservation, poll-sleep-microseconds, image.hugepages, doctor-vpp-hugepages, hugepage QEMU evidence | `internal/appliance/kernelargs.go`, `internal/component/vpp/doctor_linux.go`, `internal/component/vpp/startupconf.go`, `internal/le/test/qemu/`, `./le test qemu vpp-hugepages`, `docs/guide/vpp.md`, `docs/guide/appliance.md` |
| start VPP from memory, no unpacking, memfd, `memfd_create`, `/proc/self/fd`, loader `--preload` and `--argv0`, `vm.memfd_noexec`, empty `show crypto engines` | `docs/architecture/vpp-direct-start.md`, `internal/component/vpp/{startcommand.go,bundle.go,bundle_embed.go}`, `internal/core/programbundle/{command.go,memlib/}` |
| VPP embedded bundle, `ze-vpp@<release>.service`, `ze vpp bundle`, `doctor-vpp-bundle-*`, `doctor-vpp-unit-*`, `doctor-vpp-outside-unit`, `doctor-vpp-not-ours` | `internal/component/vpp/{bundle.go,startcommand.go,unit_doctor.go,process_identity.go}`, `internal/plugins/systemd/vppunit.go`, `./le build vpp bundle`, `./le test qemu vpp-bundle`, `./le test qemu vpp-unit`, `./le test deployment vpp-bundle`, `docs/guide/vpp.md`, `docs/architecture/appliance/build-artifacts.md` |
| VPP in a local build, `./ze` without VPP, `vpp-bundle` setup row, `-overlay`, `image.vpp`, appliance without VPP, `vpp` line of `ze version --extended` | `launcher-lib` (`launcher_find_vpp`), `internal/le/build/vpp/overlay/`, `internal/appliance/{vppoverlay.go,vppdownload.go}`, `internal/le/setup/vppbundle.go`, `internal/component/vpp/register_version.go`, `docs/architecture/appliance/build-artifacts.md`, `docs/guide/appliance.md` |
| VPP release packaging, VPP pin file, `./le build release vpp-pin`, `VPPBundlePin`, `ze_vpp_runtime`, `PackageServiceFilesWithVPP`, package upgrade while VPP runs | `internal/le/build/release/{vpppin.go,vpppin_write.go,vppbundle.go,build.go,packages.go}`, `internal/le/build/release/scripts/{preinstall,postinstall,preremove,postremove}.sh`, `internal/plugins/local/versions.go` (`vpp-bundle`), `docs/guide/ze-install.md`, `docs/architecture/appliance/release-build.md` |
| feature support by data plane, kernel versus VPP matrix, which features work on VPP, ze:backend annotations, backend verifiers | `docs/guide/dataplane-features.md` (generated by `./le doc yang-contract update` from live declarations and YANG `ze:backend` annotations; checked by `./le doc check all`), `internal/le/doc/yangcontract/dataplane_page.go`, `internal/component/config/backend_gate.go`, `internal/plugins/firewall/vpp/verify.go`, `internal/plugins/traffic/vpp/verify.go` |
| data-plane compatibility verdict, doctor-dataplane-mismatch, DataPlaneSelector, DataPlaneFeature, HostSideDataPlane, mixed data planes | `internal/component/config/dataplane_verdict.go` (`evaluateDataPlaneVerdict`), `internal/component/plugin/registry/dataplane_decl.go`, `docs/guide/dataplane-features.md`, `docs/architecture/plugin/plugin-system.md` |
| firewall-producer-tables, firewall config table builders, producer table commit validation | `internal/component/firewall/producer_verify.go` (`verifyProducerTables`, `RegisterConfigTableBuilder`), `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, `docs/guide/firewall.md` |
| retired selector values, retired-selector-values, backend selector sweep, ./le doc check retired-selector-values | `internal/le/doc/check/retired_selector.go`, `docs/architecture/core-design.md` (retired-selector-values), `internal/le/doc/check/retired.go` (`retiredRecords`) |
| VPP semantics, linux-cp, LCP, LCP netns, lcp_itf_pair_create, default netns, binapi, lcp.ba.go, foreign system semantics | `third_party/vpp-linux-cp/` -- vendored VPP C (v25.10, read-only reference). Read this BEFORE claiming what VPP does; the generated stub `vendor/go.fd.io/govpp/binapi/lcp/lcp.ba.go` says a field exists, never what VPP does with it (`ai/rules/evidence.md`) |
| VPP registered startup APIs, patched plugin CRC, doctor-vpp-pppoe-plugin, doctor-vpp-acl-plugin, doctor-vpp-nat-plugin, doctor-vpp-vxlan-plugin, doctor-vpp-gre-plugin, doctor-vpp-firewall-policer-plugin, doctor-vpp-traffic-policer-plugin, doctor-vpp-pppoe-policer-plugin | `internal/component/vpp/startup_runtime.go`, `startup_requirements.go`, `startup_doctor.go`, `internal/component/l2tp/plugins/pppoe-vpp/startup.go`, `internal/plugins/firewall/vpp/register_startup.go`, `internal/plugins/iface/vpp/register_startup.go`, `internal/plugins/traffic/vpp/register_startup.go`, `docs/research/vpp-deployment-reference.md` |
| PPPoE real Ze VPP lab, vpp-pppoe product, hundred subscribers, physical discovery refusal | `docs/labs/pppoe-interop.md` (Configured Ze with the native VPP provider), `internal/le/test/deployment/vpppppoe/product_plan.go`, `product_capacity.go` |
| .ci test prerequisite, option=needs-path, caps=net-raw, caps=net-admin, caps=bpf, test skips instead of failing, missing modcache, setup install prerequisite | `docs/architecture/testing/ci-format.md` (Options table), `ai/rules/platform-linux.md`, `internal/test/runner/caps.go`, `internal/test/runner/needs_path.go`, `./le setup install` |
| test passes on macOS but fails in CI, works locally red in CI, unprivileged runner, 4-vCPU runner | `ai/rules/platform-linux.md` (skip-os is not a capability declaration), `ai/rules/completion.md` |
| code-to-docs, reverse index, which docs | `ai/CODE-TO-DOCS.md` (generated, `./le doc index update`) |
| mutation testing, gomu, mutation score, mutant | `docs/contributing/testing.md` (Mutation tests), `./le test mutation`, `internal/le/test/mutation/` |
| test health, testing dashboard, proof density, assert-nothing, tests that cannot fail, tag-orphan, test KPI, is our testing correct | `docs/features/test-health.md`, `docs/architecture/testing/test-health.md` (architecture), `test/health/README.md`, `internal/le/test/health.Answer`, `internal/le/test/sensitivity.Answer`, `ai/rules/testing.md` (Test Sensitivity Ratchets) |
| find bugs, hunt bugs, bug classes, latent bugs, recurring traps, taxonomy sweep, silent fall-through, unwired feature | `ai/skills/ze-hunt.md`, `plan/learned/RECURRING-PATTERNS.md` |
| routing-table, routing-rule, show routing-rule, standalone fwmark ip rule, named-table static local route, RTN_LOCAL, doctor-routing-rule-delete-failed | `docs/architecture/static-routes.md`, `docs/architecture/policyroute/policy-routing.md`, `docs/guide/policy-routing.md`, `internal/plugins/routingtable/`, `internal/plugins/static/`, `test/static/routing-table-local-and-rule.ci` |
| VRF, network instance, network-instance, show network instance, ze-network-instance-conf, per-instance routing table | `docs/architecture/cli/command-namespacing.md`, `docs/architecture/config/syntax.md` ("network"), `internal/core/networkinstance/`, `internal/plugins/networkinstance/README.md`, `features/network-instance.md`, `test/parse/ni-config-refusals.ci`, `test/plugin/ni-show-default.ci` |
| ze:row-codec, nlriconfig, compact NLRI row, BGP update nlri YANG payload, family payload augment | `docs/architecture/config/syntax.md` ("NLRI Grammar", "Payload dispatch"), `docs/architecture/config/yang-config-design.md`, `internal/component/config/row_codec.go`, `internal/component/bgp/nlriconfig/`, `internal/component/bgp/plugins/nlri/README.md` |

All document paths above are repository-relative.

## Keyword → RFC

| Keywords | Primary RFC | Related |
|----------|-------------|---------|
| open, capability | `rfc5492` | `rfc9072` |
| update, nlri, prefix | `rfc4271` | `rfc4760` |
| multiprotocol, mp-bgp | `rfc4760` | |
| notification, error | `rfc4271` | `rfc7606`, `rfc9003` |
| route-refresh | `rfc2918` | `rfc7313` |
| community | `rfc1997` | |
| extended community, RT | `rfc4360` | `rfc5701` |
| large community | `rfc8092` | `rfc8195` |
| 4-byte AS, ASN4 | `rfc6793` | |
| add-path | `rfc7911` | |
| graceful restart | `rfc4724` | |
| extended message | `rfc8654` | |
| label, mpls | `rfc8277` | `rfc3032` |
| vpn, l3vpn, 6pe | `rfc4364` | `rfc4659`, `rfc4798` |
| flowspec | `rfc8955` | `rfc8956` |
| evpn | `rfc7432` | `rfc9136` |
| vpls | `rfc4761` | `rfc4762` |
| bgp-ls | `rfc7752` | `rfc9085`, `rfc9514` |
| role, otc | `rfc9234` | |
| ipv6 next hop | `rfc8950` | |
| shutdown | `rfc9003` | `rfc8203` |
| treat-as-withdraw | `rfc7606` | |

RFC summaries: `standards/rfc/short/`. Full RFCs: `standards/rfc/full/`. Declined RFCs and drafts that Ze
will never implement: `standards/rfc/declined/` (`texts/` and `short/`, `standards/rfc/declined/README.md`),
never in `standards/rfc/full/`, `standards/rfc/drafts/`, or `standards/rfc/short/`. Non-normative IETF reference
(IDR, GROW and OPSEC BCPs, Informational RFCs, active drafts): `standards/reference/ietf/`, never a
requirement source (`standards/reference/README.md`), refreshed by `./le data ietf-reference update`. Each summary's `## Meta` table
declares its own enrolment and its own row on `docs/features/rfc-status.md`.

## Session State

Per-session: `tmp/session/<YYYY-MM-DD>-<HHMMSS>/state/session-state-<spec-stem>-<SID>.md` (gitignored),
in the directory that also holds this session's `bin/` and `scratch/`. The directory is named by
its creation time, and its owner's id is in its `.session-id` file (`internal/core/sessiondir`).
Each session gets its own file.
Session markers: `tmp/session/.session-<ID>` map sessions to specs. `./le spec current`
reads the claim, `./le spec state current` locates this session's state, and
`./le spec state latest spec <spec-file>` locates the newest prior state. The
producer is `internal/le/spec/`.

## Project Facts (no rule carries these)

Trivia that costs a session to rediscover. Moved here from `ai/rules/repo-maintenance.md`
on 2026-08-30, because a lookup is not a rule.

- **Family registration** is dynamic via `PluginRegistry.Register()` -- never enumerate, validate format only.
- **Config pipeline**: File -> Tree -> `ResolveBGPTree()` -> `map[string]any` -> `reactor.PeersFromTree()`. Files: `internal/component/bgp/config/{resolve,peers}.go`, `.../reactor/config.go`.
- **Linter hook**: `postFormatGo` in `internal/le/hookruntime/postwrite.go` runs gofmt, `goimports -format-only`, and changed-code lint on Edit/Write. Imports are not auto-removed, so add an import and its use in the same edit.
- **Arch-0**: 4 components (Engine, ConfigProvider, PluginManager, Subsystem). Subsystem != Plugin (BGP daemon = subsystem; bgp-rib/rs/gr = plugins). Stream system = pub/sub backbone (`internal/component/plugin/server/dispatch.go`). Interfaces in `pkg/ze/`.
- **YANG choice/case**: `mandatory true` and inner-choice exclusivity are NOT enforced by the walker. Plugins using `choice` add Go-side validation in their parser. `ze config validate` does not invoke `OnConfigVerify`.
- **Constants for command/status names** -- literals catch typos at compile time. Editor commands: `internal/component/cli/model.go`. Plugin status: `plugin.StatusDone`/`StatusError`.
- **Proximity**: `bgp/handler/` is a middleman; handlers belong in `bgp/plugins/`. ALL RPCs need YANG.
- **Inventory**: `./le repo inventory [--json]` imports `plugin/all` and queries real registries. Use it for plugin counts, RPC totals, family coverage.
- **SDK type aliases** (`pkg/plugin/sdk/sdk_types.go` re-exporting `rpc.*`) are intentional -- external plugins import only `sdk`. They are not identity wrappers.
- **No filtered/noexport route tracking** -- Ze does not store import-filtered or export-filtered routes (unlike BIRD's "import keep filtered on"): the RIB pipeline has scope keywords (sent/received/sent-received) and filter stages, but no "filtered" scope. The birdwatcher-compatible endpoints `/routes/filtered/{name}` and `/routes/noexport/{name}` return empty lists for compatibility; if filtered tracking ever lands, point them at the real store.
- **Gokrazy appliance owns process lifecycle** -- ze deploys as a gokrazy appliance: no systemd, no init system, no package manager. Any external process ze depends on (VPP or future dependencies) is exec'd, supervised, and cleaned up by ze itself; ze is never designed around an OS-level process manager.
- **Stress tooling is native Go**: `internal/le/test/integration/stress.go` owns stress orchestration, and the BGP UPDATE stream is generated inside the harness `peer --mode inject` (`./le test peer`). Extend the Go injector for a new scenario with a pool-friendly byte builder, one pre-allocated buffer, one TCP writer, and a keepalive goroutine. Run it through `./le test integration stress`.
- **CLI dispatch discoverability gaps**: (1) no one-shot command against a RUNNING daemon (`ze cli -c "summary"` shape). `ze show` and the other direct verbs use SSH (`sshclient.ExecCommand`) internally but expose no shell one-liner. The offline-config half is covered by `ze config show <file> [path...]`. (2) `ze help ai api` prints YANG RPC names (`ze-bgp:overview`), not the dispatch strings users type. (3) No way to list the Dispatcher's match keys. `reactor.ExecuteCommand()` accepts strings undiscoverable without reading source. The highest-value fix is the one-shot daemon command (SSH port 2222, credentials from the zefs database).

### Mistakes that recur, and their corrections

One line each. The full class, with reproduction and fix, is in `plan/learned/RECURRING-PATTERNS.md`
and the matching `plan/journal/` class file. A mistake-log entry is one line: the lesson, then the
rule it points at.

- **"Linux-only tests cannot run on this macOS host" is false** (RECURRING, ZERO TOL). Mark kernel-dependent `.ci` cases with `option=needs-linux`, use `./le test qemu netns suites <names>` for a focused pass, and `./le test qemu all` for the full guest proof. Never dismiss such a failure as environmental.
- **Feature not wired** (RECURRING, ZERO TOL). Unit tests are not wiring. Name the user entry point.
- **Daemon command without offline CLI** (sysctl-0). Every `CommandDecl` plugin needs a `cmd/ze/<name>/` offline entry point.
- **Wrong production path** (rib-04). Grep ALL implementations; trace the consumer's call chain.
- **Count-only test assertions** (addpath-rib). Assert on content (keys/values), not `Len()`.
- **Wrapper struct pattern** (alloc-4). Pass raw bytes and existing iterators; do not wrap data in accessor types.
- **Tests-pass is not done** (RECURRING). Tests are step 10 of 12: docs, spec, summary and audit follow.
- **Mechanism-not-behavior test** (prefix-limit). Assert the AC, not a code-path proxy. A no-op that passes is the wrong test.
- **Plugin placement anchor bias** (jsonrpc). Apply the "delete the folder" test. Cross-cutting -> `internal/component/`. Domain -> `bgp/plugins/`. Infra -> `internal/core/`.
- **Docs from assumption** (RECURRING). Read the source before any factual claim.
- **Reinventing repo contents** (lg-overhaul). Grep existing code before writing new infra; `third_party/` and the components often already have it.
- **Spec claimed complete with gaps** (lg-0..4). A learned summary saying "future X" means the spec is NOT done.
- **Stale unfinished work** (redist-phase2). Grep the code first. Another session can already have landed the work.
- **Same-day blocker fix** (cmd-4, RECURRING). An adversarial review races on reactor code, greps renamed-name consumers and sibling call sites, and breaks production to confirm the `.ci` test fails.
- **Substring collision in bulk edits** (iface-tunnel). Match the longest prefix first, or add non-name context, then grep for mangled names afterwards.
- **Vendor is not upstream** (iface-tunnel). Verify behavior against `vendor/<lib>/`, not upstream docs, and cite the vendor path.
- **Naive reconciliation drops live state** (iface-tunnel). Diff the new config against the previous one and act on the delta; pass `previous` explicitly.
- **Invented config shape** (iface-tunnel). Grep the existing `*-conf.yang` files for the closest analog before defining a new endpoint shape.
- **Scratch `.go` in `tmp/`** (iface-tunnel). `go test ./...` walks `tmp/`; research agents write `.txt` or build-tagged directories.
- **CLI grammar from container nesting, not wire method** (as112-cli-audit). Operator-facing command words come from the YANG `container` tree; `ze:command "ze-X:Y"` is the INTERNAL RPC name and is deliberately different (`ze-bgp:peer-teardown` is the command `request peer teardown`). The top-level operational verb is `request` (`request <object> <action>`); reads are `show`/`monitor`.
- **ExaBGP migration sync** (exabgp-compat-sync). When ExaBGP adds a SAFI or route type, update three things: the `exabgp.yang` schema container, the `flexSafis` list or a dedicated `convert*ToUpdate` in `migrate_routes.go`, and the compat test files (`.ci` + `.conf`). `ai/patterns/bgp-family.md` Section 5b.
