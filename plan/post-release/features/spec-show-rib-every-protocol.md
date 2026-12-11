# Spec: show-rib-every-protocol

| Field | Value |
|-------|-------|
| Status | design |
| Scope | cli |
| Priority | P3 |
| Subsystem | config-cli |
| Release reason | A redesign of the routing-table command tree: a new capability (one `show rib` over every protocol, protocol tables as its views), not a defect in shipped behaviour, so it is post-release work (`ai/META-DECISIONS.md`, "Release scope") |
| RFC gaps | - |
| Depends | `spec-cli-command-rationalization-families` (in progress: it declares the `show bgp rib`, `show ospf route` and `show isis route` pipe keys, value kinds and retired spellings this spec moves), `spec-cli-retired-command-hint` (skeleton: the general facility that answers a retired whole command with its replacement, needed only if Choice C-5 retires `show static`) |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-11 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Ze has four commands that each show part of the routing table, and an operator
has to know which one holds the answer:

| Command today | Served by | What it answers |
|---------------|-----------|-----------------|
| `show rib` | sysrib | The system RIB: one selected route per prefix |
| `show rib candidates` | sysrib | Every path a protocol offered the Loc-RIB, hidden ones included, with the import chain that hid each |
| `show bgp rib` | `bgp-cmd-rib` forwarding to `bgp-rib` (and `bgp-adj-rib-in`) | BGP's own table: every peer's path, received and advertised, every family |
| `show ospf route`, `show isis route` | the OSPF and IS-IS plugins | Each IGP's computed route table |

On 2026-12-11 the main session discussed with Thomas where BGP's RIB command
lives (`show bgp rib`, `show rib bgp` or `show rib | bgp`). The main session
put this model to him. It is the main session's proposal, and his answer
follows it:

- `show rib` lists every path every protocol offered, with the chosen
  (system-best) one marked, as Junos `show route` does with its active flag.
- `show rib | bgp` narrows to BGP's paths (today's `show bgp rib`).
- `show rib | best` lists only the chosen routes (today's `show rib`).
- BGP-only views (`| adj-rib-in`, `| pre-policy`, the BGP attribute views)
  apply after `| bgp`.
- The same holds for `| ospf`, `| isis`, `| static` and `| connected`.

Thomas answered (voice-transcribed): "show rib | seems nice to me". On
`show bgp` he said (voice-transcribed): "show bgp shows bgp connection info and
show bgp rib shows rib information". That sentence describes the two commands
as they are today; it does not say where the RIB command goes. This spec
reads his later answer, "show rib | seems nice to me", as choosing the model
above, and it reads the model with the no-layering rule
(`ai/rules/no-layering.md`) as retiring `show bgp rib`, `show rib candidates`,
`show ospf route` and `show isis route`. That retirement is this spec's
reading, not words of his, and it reverses spellings he described, so it is
the first thing the main session confirms with him, once, before the choices
below (`ai/META-DECISIONS.md`, "Reports and messages"). `show bgp` keeps BGP's
session and connection information either way.

Thomas also directed (voice-transcribed, through the main thread): "do not do
the work in this spec, add an extra one". So this work is a new spec and not an
amendment of `spec-cli-command-rationalization-families`.

The goal: one routing-table command, `show rib`. Each protocol's own table is a
view of it, which the protocol's plugin registers. No central list names a
protocol. Every retired spelling answers with its exact replacement.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/api/commands.md` - "Design decisions": pipe-wins, the
  per-command `| limit` key types, view words, the view-versus-child refusal,
  the warning for an object named like a child word.
  → Decision: a command path names the subject and stops; scope and
  presentation are pipe operations (row 2026-08-21).
  → Decision: one word naming a view of the command runs that view (row
  2026-12-09), judged after a registered child command.
  → Decision: a view named like a child command is refused at registration
  (row 2026-12-10).
  → Constraint: every `| limit` key declares its value kind, per command (row
  2026-12-10). A key that moves to a protocol view keeps its kind.
- [ ] `docs/architecture/cli/output-and-pipes.md` - "Why one rich data tree
  beats fragmented subcommands", "Depth-limited rendering", "One word after a
  command".
  → Decision: one rich tree per subject. `| get <field>` and short command
  aliases re-root a nested branch, which the owner materializes lazily.
  → Constraint: a bare command prints a screen-fitting overview. Heavy
  branches are summarized and materialized only when selected.
- [ ] `ai/doors/system.md`, `forwarding.md`, `commands-cli.md`,
  `plugin-infra.md`, `bgp-plugins.md`, `bgp-engine.md`,
  `routing-protocols.md`, `system-plugins.md`, `api-surfaces.md`,
  `le-tooling.md`, `core.md`.
  → Constraint: a command lives with its owner. A central package never
  spells a plugin's command (`commands-cli.md`, Boundaries).
  → Constraint: every plugin can run forked. A view must work when either the
  owner of `show rib` or the contributing protocol runs in another process
  (`system.md`).
  → Constraint: `ze_bgp`, `ze_ospf` and `ze_isis` compile their protocol out.
  Always-on code (sysrib, the command registry) never imports them, and a
  build without a protocol answers that its view is absent (`system.md`).

**Key insights:**
- BGP mirrors only its new best path into the Loc-RIB, and only for CIDR
  families (`internal/component/bgp/plugins/rib/rib_bestchange.go`,
  `mirrorToLocRIB`). So BGP's own table holds paths the Loc-RIB never sees:
  every peer's non-best path, advertised routes, VPN, EVPN and flowspec.
  `show rib | bgp` is therefore a hand-off to BGP's table, not a filter of
  the bare answer.
- Today a plugin declares pipes only on paths it declares itself
  (`validatePipeDecls`), and a command path holds one operation set
  (`RegisterPluginPipeFilters`). Neither lets BGP add `| bgp` to sysrib's
  `show rib`. A new registration is needed.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/sysrib/register.go` - `commandDecls` declares
  `show rib` (table: prefix, next-hop, protocol, priority, family, route-type,
  ecmp-paths), `show rib candidates` (default selector `prefix`, retired
  `prefix <prefix>`), `show nexthop-table` and `show ecmp-groups`.
  `routeViewCommandHandler` switches on the command name.
- [ ] `internal/component/sysrib/candidates.go` - `candidateEntry` (prefix,
  family, paths[]) and `candidatePath` (source, instance, next-hop, interface,
  distance, metric, tag, level, route-type, selected, hidden, hidden-by,
  chain). `candidatesPipeDecls` declares `| limit prefix` with the
  `network-prefix` kind, and `candidatesRetiredSpellings` the retired
  `prefix <prefix>` selector.
- [ ] `internal/component/sysrib/register_value_kind.go` - registers the
  `network-prefix` kind, because the `ip-prefix` kind is BGP's and `ze_bgp`
  compiles it out.
- [ ] `internal/component/sysrib/sysrib.go` - `showRIB` renders one selected
  route per prefix.
- [ ] `internal/component/bgp/plugins/cmd/rib/rib.go` -
  `registerPipeFilters` declares `show bgp rib`'s `| limit` keys and their
  kinds (peer, family, prefix, exact, covering, path, regexp, community,
  community-list, as-path-list, protocol). It also declares the views
  `received`, `advertised`, `sent`, `sent-received`, `candidates`, `best`,
  `reason`, `adj-rib-in`, `pre-policy`, `status`, `summary` and the rest, with
  shapes, columns, address fields and examples. It calls
  `RegisterChildBoundary(show bgp rib)`. `registerTailJudgment` declares the
  default selector `prefix` and the retired spellings. `forwardRibRoutes`
  forwards `| adj-rib-in`, `| pre-policy` and `| adj-rib-in | status` to
  `bgp-adj-rib-in`'s hidden `request bgp adj-rib-in query-*` commands, and
  everything else to `bgp-rib`'s `show bgp rib`. `show bgp rib rpf` is a child
  with required `family` and `address` leaves.
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib.go` - `commandDecls`
  declares the hidden plumbing commands, whose help names the
  `show bgp rib` views they serve.
- [ ] `internal/component/bgp/plugins/rib/rib_bestchange.go` -
  `mirrorToLocRIB` inserts only the new best, with no non-CIDR family.
- [ ] `internal/component/plugin/server/startup.go` - `validatePipeDecls`
  refuses a pipe on a path the plugin did not declare.
- [ ] `internal/component/command/pipe_filter_plugin.go` -
  `RegisterPluginPipeFilters` refuses a path that already holds another
  owner's operation set.
- [ ] `internal/component/command/view_child.go` - the view-versus-child
  refusal (`RegisterCommandPath`, the `ViewPipeOperation` and
  `ViewPipeAlias` kinds).
- [ ] `internal/component/command/alias.go` - `RegisterAliases` declares pipe
  aliases and refuses an alias named like a child.
- [ ] `internal/core/redistevents/registry.go` - `Producers`, `ProtocolName`,
  `ProtocolNames`, `ProtocolIDOf`. The registered protocols today are bgp,
  bmp, ospf, isis, static, connected, kernel, as112, ipsec, l2tp, pppoe and
  rsvpte, each from its producer's package.
- [ ] `internal/plugins/ospf/cmd_show.go` - `show ospf route` and its child
  `show ospf route fast-reroute`, and the OSPFv3 `show ospf ipv6 route`, each
  forwarded by `ospfViewForwarder`; `show ospf route` is a child boundary.
- [ ] `internal/plugins/isis/cmd_show.go` - `show isis route`, which reads no
  word (`forwardShowRoute`): its default selector is `| limit family`.
- [ ] `internal/plugins/static/register.go` - `show static` (table: prefix,
  action, next-hops, table, metric, tag, skipped, skip-reason, description),
  answered by `showRoutes`. It includes routes in named tables and skipped
  routes, which never reach the Loc-RIB.
- [ ] `internal/plugins/connected/connected.go` - `routeObserver` holds the
  interface prefixes it offers (`prefixes`, keyed by `connectedAddr`) and the
  plugin declares no command.
- [ ] Senders of the retiring paths:
  `internal/component/lg/handler_api.go` (`cmdRIBReceived`, `cmdRIBSent`,
  `cmdRIBBestFamily`, `cmdRIBBMPPeer`),
  `internal/component/api/rest/server.go` (the family convenience routes
  build `show bgp rib | best | limit family` and `show bgp rib | limit family`),
  `internal/component/bgp/plugins/bmp/cmd_show_view.go` (`branchRIB`
  dispatches `show bgp rib | limit protocol bmp`),
  `internal/plugins/flowspec-firewall/register_tables.go` (a table whose
  command is `show bgp rib | best | limit family ipv4/flow`),
  `internal/component/policy/doctor.go` (`hidesNextHopDiagnostic`, a fix
  naming `show rib candidates`),
  `internal/chaos/inprocess/state_checker.go` (`CheckLiveRIB` runs
  `show bgp rib | status`),
  `internal/plugins/help/help_ai.go` (`printRIBPipeline`),
  `internal/plugins/fib/kernel/backup_report.go` (`fibBackupDiagnosticCode`
  names `show ospf route fast-reroute`),
  `internal/le/test/netlab/live_diagnostics.go` (captures `show rib`,
  `show ospf route`, `show isis route`),
  `internal/le/cli/dispatch/selftest.go` (`liveCommands` holds
  `show bgp rib`), plus `internal/le/interoplab/bgp/` (about 40 checkers),
  `internal/le/site/terminaldemo/` and `internal/test/fixture/`. A
  `git grep -l` count over `test docs internal cmd demos` on 2026-12-11 found
  `show bgp rib` in 458 files, `show rib` in 110 (47 of them
  `show rib candidates`), `show ospf route` in 29, `show isis route` in 35
  and `show static` in 25.

**Behavior to preserve:**
- Every answer each retiring command gives today, reached by its new
  spelling: the same rows, keys, shapes, columns, address fields, `| limit`
  keys and value kinds. `show rib | bgp | limit peer edge1` answers what
  `show bgp rib | limit peer edge1` answers today.
- `show bgp` (sessions and connections), `clear bgp rib in|out`,
  `clear bgp rib out-excluding-owner` and
  `request bgp rib inject|withdraw|fastpath` act on BGP's own table or
  sessions and keep their paths.
- `show nexthop-table` and `show ecmp-groups` are unchanged.
- The warning for a configured object named like a word that hides it from
  the one-word form: a BGP peer named `rib` is still warned about, with the
  fix `show bgp | limit peer rib`.

**Behavior to change:**
- Bare `show rib` answers every path each protocol offered the system RIB, with
  the selected one marked (today's `show rib candidates` content).
- `show rib | best` answers today's bare `show rib`.
- Each protocol table moves under `show rib` as a view its plugin registers:
  `| bgp`, `| ospf`, `| isis`, `| static` (C-5), `| connected` (C-4).
- `show bgp rib`, `show rib candidates`, `show ospf route` and
  `show isis route` are retired, each answering with its exact replacement.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| System RIB candidates read | `internal/component/sysrib/candidates.go` `candidateEntryOf`, `route_view_candidates.go` `readCandidates`, `route_view_worker_operations.go` `routeViewClient.Candidates` | Answers `show rib candidates`: every Loc-RIB path per prefix, with the selected and hidden ones marked | Extends: it becomes the answer of bare `show rib`. The producer, the forked-view path and the `| limit prefix` key with the `network-prefix` kind are kept. `show rib candidates` is retired onto it |
| System RIB selected routes | `internal/component/sysrib/sysrib.go` `showRIB` | Answers bare `show rib` | Extends: the same producer answers the `| best` view of `show rib`, with the same rows |
| Command declarations, default selector, retired spellings | `internal/component/sysrib/register.go` `commandDecls`, `candidates.go` `candidatesRetiredSpellings`; `internal/component/command/command_scope.go` `RegisterDefaultSelector`, `RegisterRetiredSpellings`, `RegisterPluginCommandDeclarations` | Each command declares its default selector and its retired spellings as data, and the dispatcher rewrites or refuses the words after it | Extends: `show rib` takes the default selector `prefix`. The retired words become retired spellings of their living parents: `candidates` on `show rib`, `rib` on `show bgp`, `route` on `show ospf` and `show isis`, each with the exact pipe-form fix. No second retirement mechanism is built |
| Warning for an object named like a hiding word | `docs/architecture/api/commands.md`, Design decisions, the row of 2026-12-11 on a configured object named like a child word | Warns about a configured object whose name is a child-command word of the command that selects it, deriving the words from the command registry | Extends: the derivation also takes the retired-spelling words of the command, which hide the object the same way, so a peer named `rib` keeps its warning once `rib` stops being a child of `show bgp` |
| BGP RIB command plugin | `internal/component/bgp/plugins/cmd/rib/rib.go` `registerPipeFilters`, `registerTailJudgment`, `forwardRibRoutes`, `forwardToAdjRIBIn` | Declares `show bgp rib`'s pipes, kinds, shapes, columns and examples. Forwards the views to `bgp-rib` or `bgp-adj-rib-in` | Extends: the same declarations and the same forwarding serve the `bgp` view of `show rib`. Replaces: the operator path `show bgp rib` is deleted first (no-layering) |
| Plugin-to-plugin hidden plumbing commands | `internal/component/bgp/plugins/adj_rib_in/rib.go` `commandDecls` (`request bgp adj-rib-in query-routes`, `query-pre-policy`, `query-status`, `Hidden`), reached through `pluginserver.Dispatcher.ForwardToPlugin` | A command plugin forwards an operator view to another plugin's hidden command | Extends: a protocol view names the hidden command that materializes it, and the dispatcher forwards the re-rooted line there the same way |
| Pipe filters and the one-set-per-path rule | `internal/component/command/pipe_filter.go` `RegisterPipeFilters`, `pipe_filter_plugin.go` `RegisterPluginPipeFilters`, `internal/component/plugin/server/startup.go` `validatePipeDecls` | A plugin declares operations only on paths it declares, and a path holds one operation set | Kept as is: `show rib`'s operation set stays sysrib's alone. Extended by a separate registry of protocol views (below), so no second owner writes into `show rib`'s set |
| Pipe aliases and `| get` re-rooting | `internal/component/command/alias.go` `RegisterAliases`; `docs/architecture/cli/output-and-pipes.md`, "Depth-limited rendering" (`| roas` for `| get roas`) | A short alias re-roots a nested branch of the subject tree, which the owner materializes lazily | Extends: a protocol view is a branch of `show rib`'s tree, named by its alias, that a different plugin materializes. `| get bgp` and `| bgp` reach the same branch |
| View-versus-child refusal | `internal/component/command/view_child.go` `RegisterCommandPath` | Refuses a view named like one of the command's child commands, on both sides of the process boundary | Extends: a protocol view is a view of `show rib`, judged by the same refusal. Two plugins claiming one view name are refused the same way |
| View word and tail judgment | `internal/component/command/tail_judgment.go` `CanonicalLine` | One word after a command that names its view runs the view | Extends: `show rib bgp` runs as `show rib | bgp`, because a protocol view is a view of `show rib` |
| Value kinds | `internal/component/command/value_kind.go` `RegisterValueKind`; the `route-protocol` kind registered by `internal/component/bgp/plugin` | Each `| limit` key names a registered kind, judged by the dispatcher | Extends and moves: `show rib | limit protocol` needs the `route-protocol` kind in every build, and `ze_bgp` compiles out its current owner. Sysrib, which is always linked, registers it, and the BGP registration is deleted. The kind still checks `redistevents.ProtocolIDOf` |
| Redistribution protocol registry | `internal/core/redistevents/registry.go` `ProtocolNames`, `ProtocolIDOf` | Each producing protocol registers its name from its own package | Used as the source of the `route-protocol` kind's names and its completion. It is not used to invent per-protocol views: a view exists only when its protocol's plugin registers one |
| IGP route commands | `internal/plugins/ospf/cmd_show.go` (`show ospf route`, `show ospf route fast-reroute`, `show ospf ipv6 route`), `internal/plugins/isis/cmd_show.go` (`show isis route`) | Each IGP answers its computed route table | Extends: the same producers serve the `ospf` and `isis` views of `show rib`. Replaces: the operator paths are deleted first |
| Static route command | `internal/plugins/static/register.go` (`show static`, `showRoutes`) | Answers the static plugin's table | Extends under C-5(a): the same producer serves the `static` view. Under C-5(b) it does not apply |
| Connected plugin state | `internal/plugins/connected/connected.go` `routeObserver` | Holds the interface prefixes it offers and serves no command | Extends under C-4(a): it gains the hidden command that answers the `connected` view. Under C-4(b) it does not apply |
| Retired whole command | `plan/post-release/features/spec-cli-retired-command-hint.md` (skeleton) | Designs the hint a retired root command gives | Applies only if C-5(a) retires `show static`, which has no living parent to carry a retired spelling. This spec depends on that facility and builds none of its own |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "a command path names the subject and stops; scope, presentation and format are pipe operations after it" | agrees | The subject is `show rib`. Each protocol's table is reached by a pipe view after it, not by a path such as `show rib bgp` or `show bgp rib` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it, or deliver it somewhere, such as to a file, and it never changes what the command does. Every pipe operation has a generic implementation that works on any answer. A command may replace the generic implementation of any operation that works on its data with its own, provided its answer has the same data format as the generic's. The output format, paging, `save` and `log` only shape or deliver the answer, so a command never replaces them" | departs | A protocol view does not work on the answer of bare `show rib`: it hands the line to another producer, the protocol's own table, whose rows bare `show rib` does not hold (BGP's non-best and non-CIDR paths, C-1), and whose format differs from `show rib`'s rows. It must come first (AC-6) and has no generic implementation. The model Thomas answered asks for exactly this (`show rib \| bgp` is today's `show bgp rib`), so the departure is presented to him under C-1. After this work the row says that a protocol view of `show rib` is a re-root to its protocol's table, the one kind of pipe stage that names another producer |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed" | agrees | No storage, restart or restore path changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | Each moved answer renders as today. Bare `show rib` renders by the same rule under either C-2 option |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | `show bgp` keeps its sessions, peers and their views. Only the `rib` word after it is retired, as a retired spelling of `show bgp` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | No interface command is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No interface command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "Each operational subject owns one rich, logically nested data tree" | agrees | `show rib` becomes one subject whose tree holds the system RIB's paths and, as lazily materialized branches, each protocol's table. The four sibling commands that split it are retired |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "Ad-hoc single-key pipe names outside `\| limit <key> <value>`" | agrees | A protocol view re-roots a branch backed by that protocol's own table. It is not a single-key filter. The single-key narrowing of the system RIB by source stays `| limit protocol <name>`, which adds no `| <protocol>` filter name |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "Structured formats (`\| json`, `\| yaml`, `\| ndjson`, `\| raw`) never change shape with screen width" | agrees | No renderer changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze" | agrees | Every moved answer keeps its rows with identity fields, and bare `show rib` answers rows |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | None of those five commands changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "Uniform route payload shape and pipe lookup: Nest `show bgp rib` path attributes under `attributes` to match `show bgp rib best` uniformly (separating route metadata from BGP path attributes on both commands), and teach pipe operators (`display`, `where`, `resolve`, `origin`) nested attribute lookup." | departs | The rule holds unchanged for the same rows, now reached as `show rib \| bgp` and `show rib \| bgp \| best`. The row names the retired path, so the page's row is reworded to the new spellings in the same work |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "Every command that has `\| limit` keys declares one default selector" | agrees | `show rib` declares `prefix`. Each view keeps the default selector its table declares today, read after the view |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "When the one word typed after a command names a view that command registers" | agrees | A protocol view is a view of `show rib`, so `show rib bgp` runs as `show rib \| bgp`, judged after a registered child of `show rib` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "A word left over after a command's declared grammar" | agrees | Words after `show rib` are judged by the same order. A retired word gets its fix, and any other leftover word is refused |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "Every command declares, for each of its `\| limit` keys, the type of the key's value, and has its default key: a word typed after the command is the value of that default key, judged by that key's type. The type belongs to the command's key, so the same key name has a different type on another command: `family` on `show bgp` is a BGP address family and on `show isis route` an IS-IS route family, `prefix` on `show bgp rpki` is an IP prefix, and `protocol` on `show bgp rib` is a protocol the RIB has registered. A value the key's type refuses is refused with a problem, a why and a fix, never answered with no rows. Thomas said (voice-transcribed): "You should have a default key for each limit for each command and therefore the type of limit change for each command"; this row is the reading taken of that sentence, and its examples are not his words" | departs | The rule holds: each key keeps its command's type, the BGP keys on the BGP view and the IS-IS family key on the `isis` view, and `show rib` declares `prefix` (`network-prefix`) and `protocol` (`route-protocol`). The row names `show isis route` and `show bgp rib`, which this work retires, so its examples are reworded to the views |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family as its type (the `address-family` value kind), the value is a registered BGP address-family name only (`ipv4/unicast`): it is judged by that type's check, the address-family registry lookup with no shorthand expansion, so `show bgp \| limit family ipv4` stays refused, its fix naming `show bgp \| limit family ipv4/unicast`, and `show bgp rib \| limit family ipv4`, which today answers no rows, is refused the same way. The short forms `ipv4`, `ipv6` and `l2vpn` live only as hints in the fix of a retired `show bgp` spelling (`show bgp ipv4`, `show bgp family ipv4`, `show bgp summary ipv4`), as literal words the command's declared retired-spelling list carries. Tab in the value position of such a key offers the registered family names. The `family` keys of `show isis route` and `show neighbor` have their own command's type and are judged by it, never by the BGP address family. Asked whether `show bgp \| limit family ipv4` should newly read as `ipv4/unicast`, Thomas answered (voice-transcribed): "I would say Keep it refused as long as the tab completion offers the autocomplete for the family". Which keys have the BGP address family as their type follows from the per-command key types of the row above; it is not part of his answer" | departs | The rule holds unchanged for the BGP view: `show rib \| bgp \| limit family ipv4` is refused with the fix `show rib \| bgp \| limit family ipv4/unicast`. The `show isis route` family key moves to the `isis` view with its own type. The row names the retired paths, so it is reworded to the views in the same work |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "A retired spelling whose word stands for the value of one of the command's `\| limit` keys fills that word into its fix only when the key's declared value check accepts it, and answers any other word with the same refusal and a placeholder fix that does not copy the word: `show bgp rpki roa 192.0.2.0/24` gets the fix `show bgp rpki \| roas \| limit prefix 192.0.2.0/24`, `show bgp rpki roa 64500` the fix `show bgp rpki \| roas \| limit asn 64500`, and `show bgp rpki roa foo` the fix `show bgp rpki \| roas \| limit prefix <pfx>`. The check is the type of the key (the row on per-command `\| limit` key types): `prefix` of `show bgp rpki` is an IP prefix and `asn` an AS number, `peer` of `show bgp irr` is one peer, named or addressed, and `protocol` of `show bgp rib` a protocol the RIB has registered. The same type refuses a bad value typed on the pipe itself (`show bgp rpki \| roas \| limit prefix foo`) with a problem, a why and a fix. Shown the fixes and the pipe refusal above, Thomas answered (voice-transcribed): "silent wrong answer are a no no. but what you explained is what I want to see in term of user experience". The four types follow from the per-command key types; they are not part of his answer" | departs | The rule holds unchanged, and the new retired spellings follow it: `show bgp rib protocol ospf` gets the fix `show rib \| bgp \| limit protocol ospf`. The row names `protocol` of `show bgp rib`, which becomes `protocol` of the BGP view, so the row is reworded in the same work |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | A protocol view counts as a view of `show rib` for this refusal, and a view registered by two plugins under one name is refused the same way, at Stage 1 and in the registry |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "A configured object whose name is the word of a child command, below a command that selects that object by its default `\| limit` key, is reached only through the pipe, and Ze warns about it: the warning names the object and the pipe form that reaches it, so a BGP peer named `rib` is told that `show bgp \| limit peer rib` reaches it, because `show bgp rib` runs the RIB command. It is a warning and never a refusal: the configuration keeps the name. The names warned about are derived from the command registry, as the child-command words of every command whose default key selects that kind of object, so a child command registered later is warned about with no other edit. Interface names keep their refusal, from a set `ValidateIfaceName` derives from the same tree. Thomas chose this, the option the main session offered him on 2026-12-11; this row is the reading taken of his choice, and its wording and examples are not his words" | departs | After this work `rib` after `show bgp` is a retired spelling, not a child, and it still hides a peer named `rib` from the one-word form. The row derives the warned words from child-command words only, so it would stop warning. This design widens the derivation to the command's retired-spelling words, read from the same registry (AC-17). It stays a warning, and no list is written beside the registry. After this work the row names both kinds of word, and its example says `show bgp rib` is a retired spelling |
| `docs/architecture/cli/output-and-pipes.md` | Why one rich data tree beats fragmented subcommands | owner brief | "Each subject owns its full operational state tree" | agrees | The four routing-table commands become one subject. The page's bullet on `show bgp rib` owning route tables is reworded to `show rib` and its protocol views |
| `docs/architecture/cli/output-and-pipes.md` | Lazy server-side evaluation for heavy collections | owner brief | "Heavy child collections (such as `roas` in `show bgp rpki`" | agrees | Bare `show rib` never asks a protocol plugin for its table. A protocol's rows are materialized only when its view is selected |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Every engine operation names the message it carries" | agrees | The protocol view is a Stage 1 declaration, not an engine operation. The forward uses the existing command dispatch |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event delivery changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "a plugin that only an optional dependency edge loads" | agrees | No boot or failure behaviour changes. A view of a plugin left out at boot is absent, as in AC-8 |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No grant changes |
| `docs/architecture/cli/command-completion.md` | Design decisions | derived | "A keyed `\| limit` key that declares a value check completes its value from that declaration: the check is the type of the command's key (`docs/architecture/api/commands.md`, the row on per-command `\| limit` key types), and Tab in the value position offers the values that type accepts, enumerated from the registry its check reads and filtered by the typed prefix (`show bgp \| limit family ipv4<TAB>` offers the registered `ipv4/*` families). The BGP address family, the type of the `family` key of `show bgp` and `show bgp rib`, enumerates the registered families. A key that declares no value check, or whose type no registry enumerates (an IP prefix, an AS number), offers nothing there. Asked whether `show bgp \| limit family ipv4` should newly read as `ipv4/unicast`, Thomas answered (voice-transcribed): "Keep it refused as long as the tab completion offers the autocomplete for the family". Completion of the other types from their registries follows from the per-command key types; it is not part of his answer" | departs | The rule holds: every moved key keeps its kind and its completion, and `show rib \| limit protocol <TAB>` offers the names the `route-protocol` kind's registry holds (AC-10), with no list in the completer. The row names `show bgp rib`, which this work retires, so it is reworded to the BGP view |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "keeps the line intact and places an inline `# implied: ...` comment" | agrees | No config display changes |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Everything on the bus is a participant named by its configuration path" | agrees | No bus participant changes |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A `send > to` list written on a participant replaces the destinations" | agrees | No bus filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A `receive > from` list limits who may address a participant" | agrees | No bus filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A send and a receive allow-list of message names" | agrees | No bus filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "What is written on the participant and what is written in the `bus` section compile into one filter per participant" | agrees | No bus filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The bus does not arbitrate between participants" | agrees | The view registry refuses two owners of one view name at registration, as the command registry refuses two holders of one path. It arbitrates no bus message |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "One display shows every registered default beside what the operator wrote" | agrees | No bus display changes |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No route distribution changes. `show rib \| bgp` shows BGP's table as `show bgp rib` does |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "An origin NLRI that carries an explicit `path-information`" | agrees | No rail selection changes |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The dissemination role graph is compiled once per input generation" | agrees | No role graph changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "we should use/store the hash of the yang we pre-compiled" | agrees | The YANG of the retired commands is deleted through the normal regeneration |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated file is checked in |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The interactive CLI and config editor follow shell key conventions" | agrees | No key binding changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The settings a client gives feature X" | agrees | No config node moves. Each view's command YANG lives in the module of the plugin that registers it, so a build without the protocol has neither the view nor its node |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | No BFD leaf changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | No BFD grammar changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | No editor session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The adoption offer is by identity (account and origin)" | agrees | No editor session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Adopting requires the `config set` permission" | agrees | No editor session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | No editor session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The config editor's session verbs are verb first" | agrees | No editor verb changes. The new spellings are verb first |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The allow and deny source lists of a service are checked by the service itself" | agrees | No service source list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | No WireGuard change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes" | agrees | No address-matching config leaf is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | No firewall rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "One keyword, `none`, may stand alone in any address list" | agrees | No address list changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived | "The token-position rule for operational commands stays unchanged" | agrees | The new spellings add views and `\| limit` keys only, and no value after a command path |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`" | agrees | No config path changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | No refresh behaviour changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "Use the 5.0 format for API 4 neighbor inspection." | agrees | The ExaBGP bridge sends no retired spelling (census) |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No bridge change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "The routes of a migrated ExaBGP script skip the RIB" | agrees | No RIB switch changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "ExaBGP wrapper endpoints request `base64`" | agrees | No event format changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane verdict changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No data-plane verdict changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No egress rewriting changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | No chain changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "Within an export chain, explicit next-hop sets" | agrees | No chain changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No chain changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No chain changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every automatic filter-chain member Ze inserts" | agrees | No filter insertion changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | No start behaviour changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel" | agrees | No start behaviour changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | Sysrib, BGP and the IGPs hold the boot as before. A view registration that is refused is a defect of the declaring plugin, refused as any Stage 1 declaration is |
| `docs/architecture/core-design.md` | Design decisions | derived | "ze keeps only the management plane running" | agrees | No boot behaviour changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | No reactor change |
| `docs/architecture/core-design.md` | Design decisions | derived | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers" | agrees | No peer reporting changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No neighbour retry changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | No arbitration changes. Sysrib still names no protocol: each view registers itself, and the `route-protocol` kind reads `redistevents` |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | `read-only` covers `show rib` and every view of it, as reads |
| `docs/architecture/core-design.md` | Design decisions | derived | "A BGP prefix-list entry may name an address group" | agrees | No prefix-list change |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No suite selection changes. The checkers' commands are converted (AC-12) |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal" | agrees | No comparison changes |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race in spec #4" | agrees | No helper changes |
| `docs/architecture/web-interface.md` | Design decisions | derived | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No looking-glass auth changes |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Login form + session cookie (matching the web UI)" | agrees | No login changes |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | No looking-glass auth changes |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | The looking glass still dispatches under the user's identity. Its queries become `show rib \| bgp ...`, authorized on the canonical line (AC-18), and a profile entry naming a retired path never silently stops covering it (AC-19) |
| `docs/architecture/web-interface.md` | Design decisions | derived | "A browser that presents no credential to the web UI" | agrees | No login changes |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | No auth mode changes |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | No transport changes |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No transport changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "An install of Ze that is not a package lives under /usr/local" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "The launcher runs the latest installed version" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "The systemd unit that ze install systemd writes runs the launcher" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "Old versions are kept: installing a version removes no other" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "The version commands take the spelling the CLI grammar requires" | agrees | The new spellings follow the grammar too |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "There is no install.sh" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "Ze does not require root to run" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "A first-release version directory holds ze alone" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | No install change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "The short form at the edge of the tree is a screen display only" | agrees | No config printer changes |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No config printer changes |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A validation hint whose line is the line that opens a context" | agrees | No editor view changes |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A deactivated list entry never shares its key with another entry of the same list" | agrees | No config list changes |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "`ze config edit -f` refuses a config name the folder's store holds as a stored config" | agrees | No editor change |
| `docs/architecture/fleet-config.md` | Design decisions | derived | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener" | agrees | No fleet change |
| `docs/architecture/fleet-config.md` | Design decisions | derived | "An authorized operator can commit the first or a later version of a declared device’s configuration while it is offline" | agrees | No fleet change |
| `docs/architecture/route-selection.md` | Design decisions | derived | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block" | agrees | No load or resolution changes. A `connected` view (C-4(a)) is registered by the connected plugin and loads nothing |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | A protocol view declared at Stage 1 is a pure value, so query mode returns it with the rest of the declaration and starts nothing |
| `docs/architecture/meta/role.md` | Design decisions | derived | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | No egress behaviour changes |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | derived | "The RIB owes no order between different prefixes it sends together" | agrees | No RIB output changes |
| `docs/features/interfaces.md` | Design decisions | derived | "`ze init` claims every discovered device by default" | agrees | No init change |
| `docs/features/interfaces.md` | Design decisions | derived | "`ze init --confirm` takes only an explicit answer" | agrees | No init change |
| `docs/features/interfaces.md` | Design decisions | derived | "or `MigrateInterface` RPC exists" | agrees | No interface command is added |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived | "For a declared device that has never connected" | agrees | No fleet change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "The web and looking glass use the shared `listenerTLSMaterial` precedence" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "A certificate that cannot be presented never stops ze from starting" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener the operator configures" | agrees | No listener changes |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | derived | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | No refusal accounting changes. `show rib \| bgp \| status` answers the same counts |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Graceful Restart and Long-Lived Graceful Restart use symmetric `short-lived` and `long-lived` containers" | agrees | No GR config changes |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Preserve LLGR_STALE on every further advertisement of a route whose received COMMUNITIES carries it" | agrees | No advertisement changes |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Toward an IBGP neighbour without LLGR whose `send-community` suppresses standard communities" | agrees | No advertisement changes |
| `docs/architecture/update-building.md` | Design decisions | derived | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | No encoding changes |
| `docs/architecture/update-building.md` | Design decisions | derived | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write" | agrees | No rebuild changes |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | derived | "When a primary link fails, fib-kernel itself rewrites each protected kernel route" | agrees | No takeover changes. The backup report's text names `show rib \| ospf \| fast-reroute` |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | derived | "Fast-reroute metrics are split by layer" | agrees | No metric changes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An operator line on any command surface (CLI, SSH, web, REST, gRPC, MCP), for
  example `show rib | bgp | limit peer edge1 | json`, reaching the daemon
  dispatcher.
- A plugin's Stage 1 declaration of a protocol view, or an in-tree
  registration from `init()`.

### Transformation Path
1. Registration. The owner of `show rib` (sysrib) declares the command open to
   protocol views. A protocol plugin declares a view of `show rib`: its name,
   and the hidden command of its own that materializes it. The hidden command
   has a YANG node in the plugin's own module, under the plugin's namespace,
   named as the `bgp-adj-rib-in` plumbing is (for BGP, a hidden
   `request bgp rib query-routes`, the exact word settled at implementation),
   so the dispatch key `show bgp rib` is deleted and no operator path of that
   name remains for the catalog check to find. That hidden command
   carries the pipes, kinds, shapes, columns, default selector and examples the
   retired command carries today. The registry refuses a view whose name
   another plugin already holds, a view named like a child of `show rib`, a
   view named like one of `show rib`'s own operations, a view whose hidden
   command the plugin does not declare, and a view of a command that is not
   open to views. Each refusal has a problem, a why and a fix, at Stage 1 for
   an external plugin and in the registry for a compiled-in one.
2. Judgment. The dispatcher's tail judgment (`CanonicalLine`) reads the first
   pipe stage after `show rib`. When it names a protocol view (as `| bgp`, as
   `| get bgp`, or as the one word `show rib bgp`), the line is re-rooted: the
   protocol view's hidden command becomes the command, and the stages after the
   view become its pipe chain.
3. Validation. The remaining stages are judged against the hidden command's
   declarations, so `| limit peer edge1` is judged by the `peer-selection` kind
   exactly as `show bgp rib | limit peer edge1` is today. A stage of
   `show rib`'s own set typed before the view
   (`show rib | limit prefix 10.0.0.0/8 | bgp`) is refused, and the fix moves
   the view first, because the two commands type the same key names
   differently.
4. Authorization. The line is authorized on its canonical form, the pipe
   form after the one-word and `| get` rewrites (`show rib | bgp ...`), so
   every spelling of a view meets the same entries (AC-18). The forward to
   the hidden command is internal plumbing, as the `bgp-adj-rib-in` forward
   is today.
5. Dispatch. `ForwardToPlugin` reaches the contributing plugin over its
   connection: DirectBridge in process, RPC when forked.
6. Answer. The plugin answers its table rows, in the shape it declares. The
   generic pipes (`| json`, `| where`, `| count`, `| save`) apply to that
   answer as to any other.
7. Bare `show rib` and `show rib | best` stay inside sysrib, on its forked
   route view when sysrib runs forked.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Plugin → engine, declaration | A new Stage 1 member in `pkg/plugin/rpc` naming each protocol view (command, view name, hidden command), judged by Stage 1 checks | No |
| Engine → plugin, dispatch | `ForwardToPlugin` of the re-rooted line to the contributing plugin's hidden command, the same path `forwardToAdjRIBIn` uses | No |
| Plugin ↔ plugin, sender | `bgp-bmp` dispatches `show bgp rib | limit protocol bmp` by its path today, and moves to `show rib | bgp | limit protocol bmp` | No |

### Changed-Wire Census

**Search evidence:** On 2026-12-11, searched `internal cmd pkg` (Go, templ, JS,
Python and shell, tests excluded) for the literal strings `"show bgp rib`,
`"show rib`, `show ospf route`, `show isis route` and `"show static`, and
`test docs demos` by file count. Positive control: the producer
`internal/component/bgp/plugins/cmd/rib/rib.go` (`cmdRibShow`) and the
consumer `internal/component/lg/handler_api.go` (`cmdRIBReceived`) were both
found. The Stage 1 wire was searched in `pkg/plugin/rpc` (`PipeDecl`,
`DeclareRegistrationInput`) and its reader in
`internal/component/plugin/server` (`validatePipeDecls`). The test carriers
(`internal/le/`, `internal/test/fixture/`, `internal/chaos/`, `test/`) are
converted with the tests and listed here, not under Subsystems changed.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Command path `show bgp rib` | writer | `internal/component/bgp/plugins/cmd/rib/rib.go` `cmdRibShow`, `registerPipeFilters` | Registers the path, its RPC and its pipes | Deleted. The same handler and declarations serve the `bgp` view of `show rib` |
| Command path `show bgp rib` | reader | `internal/component/lg/handler_api.go` `cmdRIBReceived`, `cmdRIBSent`, `cmdRIBBestFamily`, `cmdRIBBMPPeer` | The looking glass dispatches these strings | Converted to `show rib \| bgp ...`. The LG `.ci` tests prove the birdwatcher answers are unchanged |
| Command path `show bgp rib` | reader | `internal/component/api/rest/server.go`, the family convenience routes | Builds `show bgp rib \| best \| limit family ...` and `show bgp rib \| limit family ...` | Converted. A REST functional test proves the route answers the same |
| Command path `show bgp rib` | reader | `internal/component/bgp/plugins/bmp/cmd_show_view.go` `branchRIB` | `DispatchCommand` of `show bgp rib \| limit protocol bmp` | Converted. The `show bmp` view test proves the answer |
| Command path `show bgp rib` | reader | `internal/plugins/flowspec-firewall/register_tables.go` `init` | A table whose command is `show bgp rib \| best \| limit family ipv4/flow` | Converted |
| Command path `show bgp rib` | reader | `internal/chaos/inprocess/state_checker.go` `CheckLiveRIB` | `ExecuteCommand` of `show bgp rib \| status` | Converted |
| Command path `show bgp rib` | reader | `internal/plugins/help/help_ai.go` `printRIBPipeline` | The AI help lines | Rewritten to the views |
| Command path `show bgp rib` | reader | `internal/component/bgp/plugins/adj_rib_in/rib.go` `commandDecls` | `ShortHelp` names the views it serves | Reworded |
| Command path `show bgp rib` | reader | `internal/component/bgp/plugins/cmd/peer/summary.go` `cmdRibShow`, `fetchRIBSummary` | The `show bgp` overview dispatches `show bgp rib \| status` (and `\| limit family <fam> \| status`) at run time for its route counts | Converted to the BGP view. The `show bgp` overview test proves the counts still appear |
| Command path `show bgp rib` | reader | `internal/component/bgp/plugins/cmd/peer/show_bgp_retired.go` `registerShowBgpRetiredSpellings` | The why and fix texts of `show bgp`'s retired spellings (`peer rib`, `adj-rib-in`, `adj-rib-in status`, `adj-rib-in pre-policy`) name `show bgp rib` | Each fix names the BGP view (`show rib \| bgp \| limit peer <sel>`, `show rib \| bgp \| adj-rib-in`), and `rib` joins the list as a retired spelling |
| Command path `show bgp rib` | writer | `internal/component/bgp/plugins/rib/rib_commands.go` `cmdShowRIB`, `fixShowRIBStatus` | `bgp-rib` serves its pipeline under the plugin command `show bgp rib`, and a fix text names `ze show bgp rib \| status` | The plugin command becomes the BGP view's hidden command, and the fix names the view |
| Command path `show bgp rib` | reader | `internal/component/bgp/plugins/rib/rib_inject.go` `refuseProtocolScope` | The refusal's problem and fix name `show bgp rib \| limit protocol <proto>` | Reworded to the view |
| Command path `show bgp rib` | reader | `internal/component/mcp/tools.go`, the tool schema's command description | Gives `'show bgp rib'` as an example command | Reworded to `show rib \| bgp` |
| Command path `show bgp rib` | reader | `internal/le/cli/dispatch/selftest.go` `liveCommands`, `internal/le/interoplab/bgp/` checkers, `internal/le/site/terminaldemo/`, `internal/test/fixture/`, `test/`, `docs/`, `demos/` | 458 files | Converted in the same work (`ai/META-DECISIONS.md`, "Ze is pre-release": a change to what Ze does converts every user the repository carries) |
| Command path `show rib` | writer | `internal/component/sysrib/register.go` `commandDecls`, `routeViewCommandHandler` | Declares and serves it | Its bare answer changes to every path. The old answer moves to `\| best` |
| Command path `show rib` | reader | `internal/le/test/netlab/live_diagnostics.go` (`rib.json`), tests and docs | Captures bare `show rib` | Converted to `show rib \| best` where the selected routes are meant |
| Command path `show rib candidates` | writer | `internal/component/sysrib/register.go` `commandDecls`, `candidates.go` `candidatesPipeDecls` | Declares and serves it | Deleted. `candidates` becomes a retired spelling of `show rib` |
| Command path `show rib candidates` | reader | `internal/component/policy/doctor.go` `hidesNextHopDiagnostic`, `internal/le/interoplab/bgp/check_rib_candidates_predicate.go`, tests and docs | The doctor fix names `show rib candidates <prefix>` | Converted to `show rib <prefix>` |
| Command paths `show ospf route`, `show isis route` | writer | `internal/plugins/ospf/cmd_show.go`, `internal/plugins/isis/cmd_show.go` | Register the paths | Deleted. The producers serve the `ospf` and `isis` views |
| Command paths `show ospf route`, `show isis route` | reader | `internal/le/test/netlab/live_diagnostics.go`, `internal/plugins/fib/kernel/backup_report.go` `fibBackupDiagnosticCode`, `internal/le/site/terminaldemo/`, tests and docs | Capture or name the paths | Converted |
| Command path `show static` | writer | `internal/plugins/static/register.go` `commandDecls`, `OnExecuteCommand` | Registers and serves the path | Under C-5(a), deleted and served as the `static` view. Under C-5(b), preserved |
| Command path `show static` | reader | tests and docs (25 files) | Send or name the path | Under C-5(a), converted. Under C-5(b), preserved |
| Stage 1 declaration of a protocol view | writer | `pkg/plugin/rpc` (the registration input), written by every in-tree protocol plugin and by any third-party plugin through `pkg/plugin/sdk` | New member | Added |
| Stage 1 declaration of a protocol view | reader | `internal/component/plugin/server` Stage 1 checks and registration | New reader | Added, with a refusal for each invalid declaration |

### Integration Points
- `command.CanonicalLine`: the re-root of a protocol view.
- `pluginserver.Dispatcher.ForwardToPlugin`: the forward to the hidden command.
- `command.RegisterValueKind`: `route-protocol`, registered by sysrib.
- The completer: after `show rib |`, Tab offers the protocol views beside
  `show rib`'s own operations. After `show rib | bgp |`, it offers the BGP
  view's operations.
- Help and the command catalog list each protocol view under `show rib`, with
  its owner.
- The warning for an object named like a hiding word derives its words from the
  child commands and the retired spellings of the command.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Every view goes through the dispatcher's judgment and `ForwardToPlugin` |
| No unintended coupling (components stay isolated) | Yes | Sysrib names no protocol. A protocol plugin names `show rib` only in its declaration |
| No duplicated functionality (extends existing, does not recreate) | Yes | Existing Mechanisms: every producer, pipe declaration and kind is moved, not rewritten |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Command answers only |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | Each protocol view is declared by its own plugin |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes, to prove at review | Searched: sysrib's `routeViewCommandHandler` switch (it learns `| best` as its own view and no protocol name), the completer, the help catalog, `help_ai.go` (hand text, rewritten), the MCP tool grouping (derived from the registry). View names derive from the view registry, and `route-protocol` names from `redistevents` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `show rib \| bgp` is a hand-off to BGP's table, not a filter of bare `show rib` | `mirrorToLocRIB` inserts only BGP's best, and only for CIDR families | The answer would drop every non-best and non-CIDR BGP path | Choice C-1, and the AC-3 test comparing `show rib \| bgp` with today's `show bgp rib` | unvalidated |
| A-2 | Thomas's "show rib \| seems nice to me" approves the retirement of the old spellings | The model put to him, and the no-layering rule | The old spellings would stay as well | The main session presents the design whole before `ready` | unvalidated |
| A-3 | The OSPF and IS-IS table shapes are whatever `spec-cli-command-rationalization-families` leaves them | That spec reshapes `show ospf*` and `show isis*` | This spec would move a shape that is still changing | Depends row: that spec closes first | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | 458 files carry `show bgp rib`, and a missed sender breaks silently at run time (the BMP plugin dispatches by path) | `./le cli dispatch check` red, or a `.ci` refused with the retired-spelling fix | Convert with a script (`ai/META-DECISIONS.md`, a rename is done with code). The retired spelling names the fix. `./le cli dispatch check` is owed |
| R-2 | The re-root lets a view's operation reach `show rib`'s set, or the reverse | A key judged by the wrong kind | AC-6: a stage before the view is refused, and each side judges its own keys |
| R-3 | A third-party plugin declares a view that shadows an in-tree one | Two owners for one name | Refused at Stage 1 (AC-7), never settled by registration order |
| R-4 | Removing the `show bgp rib` child silences the warning for a peer named `rib` | The AC-17 test | The warning's words include retired spellings (AC-17) |
| R-5 | An operator's authorization entry naming `show bgp rib` stops matching once the command is `show rib \| bgp`: a deny entry fails open, an allow entry fails closed | The AC-19 test | AC-18 canonical matching, and Choice C-6 for the stale entry |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Operator commands and every script, LG client and REST route that sends the old paths. No route, session or forwarding state changes |
| How is it reverted? | A commit revert. No config and no stored state changes |
| Who else touches this path? | `spec-cli-command-rationalization-families` (in progress: the same pipe declarations), `spec-show-bgp-rib-best-row-top-level-fields` (release fix: the `show bgp rib \| best` row shape), the LG and REST surfaces |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `show rib \| bgp \| limit peer <peer>` on the CLI | → | the view re-root in `CanonicalLine`, then `ForwardToPlugin` to the BGP view's hidden command | `test/plugin/show-rib-bgp-view.ci` |
| `show rib` bare | → | sysrib's candidates producer | `test/plugin/show-rib-every-path.ci` |
| `show rib \| best` | → | sysrib's `showRIB` | `test/plugin/show-rib-best.ci` |
| `show rib \| ospf` | → | the OSPF view's hidden command | `test/ospf/show-rib-ospf-view.ci` |
| `show rib \| isis` | → | the IS-IS view's hidden command | `test/isis/show-rib-isis-view.ci` |
| An external plugin declaring a view at Stage 1 | → | Stage 1 checks and the view registry | `TestStage1ProtocolViewDeclared` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `show rib` with OSPF, static and BGP routes for one prefix | Lists every path each protocol offered the system RIB for that prefix, with its source, next hop, distance and metric. The selected path is marked selected, and a hidden path carries the chain that hid it. The row shape follows Choice C-2 | One BGP path per prefix (BGP's best), as BGP offers no other, under Choice C-1(a). Non-CIDR BGP families appear only under `\| bgp` |
| AC-2 | `show rib \| best` | Answers the rows today's bare `show rib` answers, with the same keys and columns | None: it is the same producer |
| AC-3 | `show rib \| bgp`, with every view and key `show bgp rib` has today (`\| received`, `\| advertised`, `\| best`, `\| reason`, `\| adj-rib-in`, `\| pre-policy`, `\| status`, `\| summary`, and each `\| limit` key) | Each answers what `show bgp rib` followed by the same stages answers today, identical in `\| json`. `\| best` after `\| bgp` is BGP's best path per prefix | None: every view of the retired command survives under the BGP view |
| AC-4 | `show rib \| ospf`, `show rib \| ospf \| fast-reroute`, `show rib \| isis \| limit family ipv6` | Each answers today's `show ospf route`, `show ospf route fast-reroute` and `show isis route \| limit family ipv6` | The OSPFv3 route view takes the form `spec-cli-command-rationalization-families` leaves it |
| AC-5 | `show rib bgp`, and `show rib \| get bgp` | Run as `show rib \| bgp` and give the same answer | The pipe form stays canonical in help |
| AC-6 | `show rib \| limit prefix 10.0.0.0/8 \| bgp` | Refused: the problem says a view of `show rib` must come first, the why says the BGP view types its keys itself, the fix is `show rib \| bgp \| limit prefix 10.0.0.0/8` | `show rib \| limit prefix 10.0.0.0/8` alone stays valid: it narrows the system RIB |
| AC-7 | A second plugin declaring the view `bgp`; a view named `best`; a view whose hidden command the plugin does not declare | Each declaration is refused, at Stage 1 for an external plugin and in the registry for an in-tree one, with a problem, a why and a fix. The first owner keeps the name | None |
| AC-8 | A build without `ze_bgp`: `show rib \| bgp` | Refused: `bgp` names no view of `show rib` in this build. The fix lists the views registered in this build and `show rib \| limit protocol <name>` | `show rib` and `show rib \| best` still answer |
| AC-9 | `show bgp rib`, `show bgp rib 192.0.2.0/24`, `show bgp rib \| best`, `show bgp rib protocol ospf`, `show rib candidates`, `show rib candidates 10.0.0.0/24`, `show ospf route`, `show isis route` | Each is refused with a why and its exact replacement: `show rib \| bgp`, `show rib \| bgp \| limit prefix 192.0.2.0/24`, `show rib \| bgp \| best`, `show rib \| bgp \| limit protocol ospf`, `show rib`, `show rib 10.0.0.0/24`, `show rib \| ospf`, `show rib \| isis`. A word after the retired spelling is filled into the fix only when the key's kind accepts it (the 2026-12-10 row), and the pipe stages typed after it are carried into the fix | None: no retired spelling answers as before (no-layering) |
| AC-10 | `show rib \| limit protocol ospf`, `show rib \| limit protocol foo` | The first narrows the system RIB's paths to OSPF's. The second is refused by the `route-protocol` kind, listing the registered protocols. Tab after `\| limit protocol` offers them | `\| limit protocol bgp` answers BGP's paths in the system RIB, which differs from `\| bgp` by design (C-1) |
| AC-11 | The BGP view's hidden command typed directly by an operator | Refused, with the fix `show rib \| bgp`. This is new behaviour: today `Hidden` only keeps a command out of completion and help (`CommandRegistry.Complete`), and a typed hidden command runs | Dispatch of it by the view's re-root and by another plugin stays allowed, as the `bgp-adj-rib-in` plumbing is |
| AC-20 | Every fix, refusal, help and schema text Ze carries (the census readers) | Names the replacement spellings, and none names a retired one, except a retired spelling's own declaration | The retired-spelling declarations name the old words, which is their purpose |
| AC-12 | Every sender the census names (LG, REST, BMP, flowspec-firewall, chaos, doctor fix, help text, interoplab, terminal demos, fixtures, `.ci`, docs) | Sends or names the new spelling, and its test passes with the same answer | None |
| AC-13 | `show rib \| static` and `show static` | Answer per Choice C-5 | Per Choice C-5 |
| AC-14 | `show rib \| connected` | Answers per Choice C-4 | Per Choice C-4 |
| AC-15 | `show bgp rib rpf family ipv4/unicast address 192.0.2.1` | Answers per Choice C-3 | Per Choice C-3 |
| AC-16 | The protocol view runs with the contributing plugin forked, and with sysrib forked | Gives the same answers as in process | None |
| AC-17 | A config with a BGP peer named `rib` | The commit is accepted and warns, naming `show bgp \| limit peer rib` as the form that reaches the peer, because `show bgp rib` is a retired spelling | None: the warning stays a warning, as the 2026-12-11 row requires |
| AC-18 | An authorization profile that allows `show rib` and denies `show rib \| bgp`; the operator types `show rib bgp`, `show rib \| get bgp` and `show rib \| bgp \| received` | All three are refused by the deny entry: a protocol view is authorized on its canonical line (the pipe form after the one-word and `\| get` rewrites), so its three spellings reach authorization as one string. Today authorization matches the line as typed (`docs/guide/authorization.md`, "What string gets matched"), so a one-word spelling would pass an entry written in the pipe form | `show rib` and `show rib \| best` stay allowed by the allow entry |
| AC-19 | An authorization entry whose match names a retired spelling (`deny show bgp rib`) | Handled per Choice C-6, so the entry never silently stops covering the view that replaced it | Per Choice C-6 |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Asks why a prefix took OSPF and not BGP | `show rib 10.0.0.0/24`: the dispatcher rewrites to `\| limit prefix`, sysrib reads the Loc-RIB group, the selected path is marked | `test/plugin/show-rib-every-path.ci` |
| 2 | Looks at one BGP peer's received routes | `show rib \| bgp \| received \| limit peer edge1`: re-root, forward to `bgp-rib` | `test/plugin/show-rib-bgp-view.ci` |
| 3 | Reads Alice-LG routes for a neighbour | The LG sends `show rib \| bgp \| received \| limit peer <peer>` | the existing LG `.ci` tests, converted |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestProtocolViewReRoot` | `CanonicalLine` re-roots `\| bgp`, `\| get bgp` and the word `bgp` to the hidden command with the remaining stages | |
| `TestProtocolViewStageBeforeViewRefused` | AC-6 | |
| `TestProtocolViewRegistrationRefusals` | AC-7: two owners, a name like a child, a name like an operation of `show rib`, an undeclared hidden command, a command not open to views | |
| `TestProtocolViewAbsentInBuild` | AC-8: no BGP view registered | |
| `TestStage1ProtocolViewDeclared` | An external plugin's declaration registers, and an invalid one is refused at Stage 1 | |
| `TestShowRibAnswersEveryPath` | AC-1 over a Loc-RIB with three sources for one prefix | |
| `TestShowRibBestIsShowRIB` | AC-2 | |
| `TestRouteProtocolKindWithoutBGP` | AC-10 with BGP not linked: the kind is registered by sysrib | |
| `TestRetiredRoutingTableSpellings` | AC-9: each fix, with the typed pipe stages carried | |
| `TestBGPViewHiddenCommandRefusedWhenTyped` | AC-11 | |
| `TestObjectNamedLikeRetiredWordWarned` | AC-17 | |
| `TestProtocolViewAuthorizedOnCanonicalLine` | AC-18: the three spellings meet one deny entry | |
| `TestAuthzEntryNamingRetiredSpelling` | AC-19, per C-6 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| View name length in a Stage 1 declaration | 1-64 (the pipe-name bound `validatePipeDecls` uses) | 64 | 0 (empty) | 65 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `show-rib-every-path` | `test/plugin/` | AC-1, story 1 | |
| `show-rib-best` | `test/plugin/` | AC-2 | |
| `show-rib-bgp-view` | `test/plugin/` | AC-3, AC-5, AC-11, story 2 | |
| `show-rib-retired-spellings` | `test/ui/` | AC-9 | |
| `show-rib-view-first` | `test/ui/` | AC-6 | |
| `show-rib-ospf-view` | `test/ospf/` | AC-4 | |
| `show-rib-isis-view` | `test/isis/` | AC-4 | |
| `show-rib-bgp-view-forked` | `test/plugin/` | AC-16 | |
| `bgp-peer-named-rib-warned` | `test/parse/` | AC-17 | |
| Converted LG, REST and BMP tests | existing locations | AC-12, story 3 | |

### Interop Tests (Scope: protocol)
N-A: no wire-visible protocol behaviour changes. The interoplab checkers that
send the old spellings are converted (AC-12), and their scenarios stay green.

## Subsystems changed
- `internal/component/command` - the protocol view registry, its refusals, the re-root in the tail judgment, completion and help of views, the hiding-word warning taking retired spellings
- `internal/component/plugin/server` - Stage 1 checks and registration of a protocol view, the refusal of a hidden view command typed directly, authorization of a view on its canonical line
- `pkg/plugin/rpc` - the Stage 1 member declaring a protocol view
- `internal/component/sysrib` - `show rib` answers every path with the selected one marked, `| best`, `| limit protocol`, opening `show rib` to views, the `route-protocol` kind, retiring `show rib candidates`
- `internal/component/bgp/plugins/cmd/rib` - the `bgp` view of `show rib` with every declaration of `show bgp rib`, deleting the `show bgp rib` path
- `internal/component/bgp/plugins/cmd/peer` - the retired spelling `rib` of `show bgp`, the fixes of its other retired spellings, the overview's route-count dispatch
- `internal/component/bgp/plugins/rib` - the hidden command `bgp-rib` serves for the view, and its fix and refusal texts
- `internal/component/mcp` - the example command in the tool schema
- `internal/component/bgp/plugins/adj_rib_in` - the help of its plumbing commands
- `internal/component/bgp/plugins/bmp` - the command it dispatches
- `internal/component/bgp/plugin` - the `route-protocol` kind registration, deleted (moved to sysrib)
- `internal/plugins/ospf` - the `ospf` view, deleting `show ospf route` and its child, the retired spelling `route` of `show ospf`
- `internal/plugins/isis` - the `isis` view, deleting `show isis route`, the retired spelling `route` of `show isis`
- `internal/plugins/static` - the `static` view (Choice C-5)
- `internal/plugins/connected` - the `connected` view (Choice C-4)
- `internal/plugins/flowspec-firewall` - the table command it names
- `internal/plugins/help` - the AI help text
- `internal/plugins/fib/kernel` - the backup report text
- `internal/component/lg` - the commands the looking glass sends
- `internal/component/api/rest` - the REST convenience routes
- `internal/component/policy` - the doctor fix text

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | The command YANG of `show bgp rib`, `show ospf route`, `show isis route` (and `show static` under C-5(a)) is deleted. The hidden view commands keep a YANG node each (`ai/rules/plugins.md`: every RPC has YANG) |
| YANG validation constraints | N-A | No config leaf changes |
| YANG custom validators | N-A | No config leaf changes |
| CLI commands/flags | Yes | The command tree changes. No `--flag` |
| CLI grammar (keyword before value) | Yes | Views and `\| limit` keys only, judged by `./le cli grammar` |
| Editor autocomplete | Yes | Views and their operations complete from the registry |
| Functional test for new RPC/API | Yes | TDD Functional Tests |
| Pipe completeness | Yes | Every answer goes through the pipe chain |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | N-A | No new runtime dependency |
| Doctor code per problem class | N-A | The refusals are command answers, not runtime problems. The policy doctor's fix text is converted |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | The feature page of the RIB commands, found from `./le feature report` at implementation |
| 2 | Config syntax changed? | No | No config change |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` (the Design decisions rows named above, the Command Categories table, "RIB Commands") |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md` |
| 6 | Has a user guide page? | Yes | `docs/guide/cli.md`, `docs/guide/route-policy.md` (`show rib candidates`), the OSPF, IS-IS and static guides |
| 7 | Wire format changed? | No | No protocol wire changes |
| 8 | Plugin SDK/protocol changed? | Yes | `ai/rules/plugins.md`, `docs/architecture/api/process-protocol.md`, `docs/plugin-development/commands.md`: the Stage 1 protocol view member |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | None |
| 11 | Affects daemon comparison? | Yes | `docs/comparison.md`, where it compares routing-table commands |
| 12 | Internal architecture changed? | Yes | `docs/architecture/cli/output-and-pipes.md` (the subject bullets), `docs/architecture/api/birdwatcher-compat.md` (the commands the LG sends) |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/plugin-overview.md`, `docs/features/plugins.md`, `docs/guide/status.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation with `./le spec citation anchors spec plan/post-release/features/spec-show-rib-every-protocol.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Every example of the retired spellings, converted by script |

## Design presentation

### What changes

`show rib` becomes Ze's one routing-table command. Bare, it lists every path
each protocol offered the system RIB, with the chosen one marked, as Junos
`show route` does. `show rib | best` lists only the chosen routes.
`show rib | bgp`, `| ospf`, `| isis` (and `| static`, `| connected`, per the
choices below) open that protocol's own table, with every view and filter that
table has today. Each protocol's plugin registers its own view, so a build
without BGP has no `| bgp`, and a third-party protocol plugin can add one.
`show bgp` keeps sessions and connections. The old spellings answer with their
exact replacement.

### Before and after

1. `show rib` before: one selected route per prefix. After: every path per
   prefix, the selected one marked. The old answer is `show rib | best`.
2. `show rib candidates 10.0.0.0/24` before: every path for the prefix. After:
   refused with the fix `show rib 10.0.0.0/24`, which answers it.
3. `show bgp rib | received | limit peer edge1` before: BGP's received routes
   from edge1. After: refused with the fix
   `show rib | bgp | received | limit peer edge1`, which answers the same rows.
4. `show ospf route` before: OSPF's route table. After: refused with the fix
   `show rib | ospf`.
5. `show rib | limit protocol ospf` (new): the system RIB's paths that OSPF
   offered. `show rib | ospf` is OSPF's whole table, including routes the
   system RIB did not select.
6. `show rib | limit prefix 10.0.0.0/8 | bgp` (new): refused, fix
   `show rib | bgp | limit prefix 10.0.0.0/8`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| `show rib bgp` as a child command path | A path naming scope breaks the pipe-wins row. A child named like the view is refused by the view-versus-child row. The one word `show rib bgp` still works, as a view word |
| Keep `show bgp rib` and add `show rib \| bgp` beside it | Two spellings of one answer (`ai/rules/no-layering.md`) |
| `\| bgp` as a filter of bare `show rib` (`\| limit protocol bgp` under another name) | Loses every non-best and non-CIDR BGP path, which are BGP's table today. It is also an ad-hoc single-key pipe name, which the 2026-12-07 row forbids. That narrowing stays available as `\| limit protocol bgp` |
| Sysrib declares a view per name in `redistevents` | A central derivation would give `\| bmp` or `\| kernel` views that no plugin materializes. A view exists only when its protocol registers one |
| Letting a plugin write into another owner's operation set for `show rib` | Breaks the one-set-per-path rule `RegisterPluginPipeFilters` enforces, and makes ownership of an operation ambiguous. A separate view registry keeps each set with one owner |

### Documents departed from

- `docs/architecture/api/commands.md`, Design decisions, the row "Uniform
  route payload shape and pipe lookup": the rule stays. The row names
  `show bgp rib` and `show bgp rib best`, which become `show rib | bgp` and
  `show rib | bgp | best`. After this work the row names the views.
- Same page, the row on the `| limit family` value of `show bgp` and
  `show bgp rib`: the rule stays for `show bgp` and for the BGP view.
  `show isis route`'s family key moves to the `isis` view with its own type.
  After this work the row names `show bgp` and `show rib | bgp`.
- Same page, the row on retired spellings filling a typed word: the rule
  stays. Its example `protocol` of `show bgp rib` becomes `protocol` of the BGP
  view.
- Same page, the row of 2026-11-30 "A pipe operation works on the answer of
  the command before it": a protocol view of `show rib` hands the line to the
  protocol's own table, another producer with another format, which is what
  the model Thomas answered asks for (C-1). After this work the row names that
  re-root as the one kind of stage that names another producer, which must
  come first.
- Same page, the row of 2026-12-10 on per-command `| limit` key types: the
  rule stays. Its examples `show isis route` and `show bgp rib` become the
  `isis` and BGP views.
- Same page, the row of 2026-12-11 on a configured object named like a child
  word: the warned words widen from child-command words to child-command and
  retired-spelling words, so a peer named `rib` keeps its warning.
- `docs/architecture/cli/command-completion.md`, Design decisions, the row of
  2026-12-10: the rule stays. Its example `show bgp rib` becomes the BGP view.

### Choices for Thomas

The main session asks these one at a time, in this order.

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | What bare `show rib` holds for BGP. Example: a prefix learned from three BGP peers and from OSPF. BGP offers the system RIB only its best path, and only for IP families | (a) recommended: bare `show rib` lists the one BGP path BGP offered (its best) beside OSPF's, as the system RIB sees them. `show rib \| bgp` opens BGP's whole table (all three peers, VPN and EVPN too), and `show rib \| limit protocol bgp` narrows the bare answer to BGP's offered path. (b) bare `show rib` asks BGP for every path of every prefix and merges them in: all three peers appear, at the cost of a full BGP table dump on every bare `show rib` | |
| C-2 | The row of bare `show rib`. Example: `show rib 10.0.0.0/24` with an OSPF and a static path | (a) recommended: one row per path (prefix, family, source, next hop, distance, metric, a selected marker, hidden-by), as Junos prints, so `\| where source == ospf` and `\| count` work on paths. (b) one row per prefix with a nested `paths` list, today's `show rib candidates` shape, which the bare renderer summarizes as `paths: 2 items` | |
| C-3 | Where the RPF lookup goes. Example: today `show bgp rib rpf family ipv4/unicast address 192.0.2.1`, a longest-match lookup in the Loc-RIB that `bgp-rib` answers | (a) recommended: it moves with the RIB commands. It becomes a view of the BGP view, `show rib \| bgp \| rpf \| limit address 192.0.2.1`, answered by `bgp-rib` as today, and `show bgp rib rpf` is retired, so no `rib` node stays under `show bgp` (AC-9, AC-17 and the catalog deliverable hold). Whether `bgp-rib` answers it from BGP's own handle on the Loc-RIB is not verified: its handler was not read for this spec. (b) it stays `show bgp rib rpf family ... address ...`, the one `show bgp rib` path left: `rib` then stays a node under `show bgp`, so a bare `show bgp rib` is a parent with one child rather than a retired spelling, and the catalog deliverable must except it | |
| C-4 | What `show rib \| connected` answers. Example: an interface with 192.0.2.1/24 | (a) recommended: the connected plugin registers a `connected` view of its own table (each interface prefix it offered, its interface and address), as BGP, OSPF and IS-IS do. (b) no `connected` view: the system RIB's connected paths are `show rib \| limit protocol connected` | |
| C-5 | What happens to `show static`. Example: a static route in a named table, which never reaches the system RIB | (a) recommended: `show static` is retired, and its table becomes the `static` view (`show rib \| static`), the named-table and skipped routes included. Retiring a whole root command needs the facility of `spec-cli-retired-command-hint`. (b) `show static` stays as the static plugin's own command, and `show rib \| limit protocol static` narrows the system RIB | |
| C-6 | What an authorization entry naming a retired spelling does. Example: a profile with `deny show bgp rib` written before this work; after it, the BGP table is `show rib \| bgp`, which that entry no longer matches | (a) recommended: the commit refuses such an entry, naming the replacement (`show rib \| bgp`) as the fix, with the match words read against the retired spellings the commands declare, so the deny can never silently stop covering it. The authorization component then joins Subsystems changed, and its door and design pages are owed before implementation. (b) the entry is accepted and `ze doctor` warns, naming the replacement | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the protocol view registry, the Stage 1 member, the re-root in the tail judgment, and the BGP view registered over the existing `show bgp rib` handler, with the `show bgp rib` path deleted
   - Tests: `TestProtocolViewReRoot`, `TestStage1ProtocolViewDeclared`, `show-rib-bgp-view`
   - Verify: the entry point exists and is reachable, and the wiring test fails until the BGP view forwards
2. **Phase: show rib** -- the bare answer, `| best`, `| limit protocol`, the `route-protocol` kind moved to sysrib, the `candidates` retired spelling
   - Tests: `TestShowRibAnswersEveryPath`, `TestShowRibBestIsShowRIB`, `TestRouteProtocolKindWithoutBGP`, `show-rib-every-path`, `show-rib-best`
3. **Phase: IGP and static views** -- OSPF and IS-IS views, and static and connected per C-4 and C-5
   - Tests: `show-rib-ospf-view`, `show-rib-isis-view`
4. **Phase: refusals and warnings** -- retired spellings with carried stages, view-first, hidden command typed directly, registration refusals, a build with no BGP view, the hiding-word warning over retired spellings
   - Tests: `TestRetiredRoutingTableSpellings`, `TestProtocolViewStageBeforeViewRefused`, `TestProtocolViewRegistrationRefusals`, `TestBGPViewHiddenCommandRefusedWhenTyped`, `TestProtocolViewAbsentInBuild`, `TestObjectNamedLikeRetiredWordWarned`, `show-rib-retired-spellings`, `show-rib-view-first`, `bgp-peer-named-rib-warned`
5. **Phase: convert every user** -- by script: senders, tests, docs, demos (AC-12)
   - Verify: `./le cli dispatch check`, the converted suites

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | Every converted command answers what the old one did, identical in `\| json` (AC-3, AC-4) |
| Naming | View names are the protocol names their plugins register in `redistevents` |
| Data flow | Sysrib names no protocol. The re-root happens in the dispatcher only, never in a handler |
| Operator errors and doctor codes | Every refusal has a problem, a why and the exact fix (`ai/rules/user-facing-errors.md`) |
| Rule: no-layering | No retired spelling answers. No hidden command answers an operator directly |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| No operator path `show bgp rib`, `show rib candidates`, `show ospf route`, `show isis route` | `./le cli catalog check`, and the AC-9 test |
| No sender of a retired spelling | `./le cli dispatch check`, `git grep` on the four strings |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Authorization | A view is authorized on its canonical line, so no spelling of it bypasses an entry written for another (AC-18). A hidden view command cannot be reached by an operator to bypass a narrower grant (AC-11). An entry naming a retired path never fails open (AC-19, C-6) |
| Input validation | Every key after a view is judged by its declared kind before the forward |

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

- BGP's Loc-RIB mirror carries one path per prefix and no non-CIDR family, so
  "every path every protocol offered" and "every BGP path" are different sets.
  This is the reason a protocol view hands off to the protocol's table.
- A retired spelling hides a configured object from the one-word form exactly
  as a child command does, so the warning of the 2026-12-11 row has to take
  retired words too once a child is retired.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| A protocol view is a separate registry keyed by command and view name | Writing into `show rib`'s operation set | Keeps one owner per operation set and per view name |
| The re-root happens in the dispatcher's tail judgment | Sysrib forwarding to each protocol | Sysrib would have to name protocols, and would sit on the path of a forked BGP answer |
| The `route-protocol` kind moves to sysrib | Keeping it in BGP | `show rib \| limit protocol` must work in a build without BGP |

## Known Limitations
- None decided. The six choices above settle the open boundaries.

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
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/command/`, `./le test unit pkg path ./internal/component/sysrib/`, `./le test unit pkg path ./internal/component/plugin/server/`, `./le test unit pkg path ./internal/component/bgp/plugins/cmd/rib/`, `./le test functional plugin`, `./le test functional ui`, `./le test ospf`, `./le test isis`, `./le test static`, and `./le cli dispatch check`
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-show-rib-every-protocol.md` only, in the same `./le commit create` script (commit A preserves the spec in history)
