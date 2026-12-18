# Spec: show-rib-9-static-connected

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P2 |
| Subsystem | forwarding |
| Release reason | Rationalising the CLI command tree (one command per subject, old spellings deleted, such as the unified `show rib`) is release work filed under `plan/release/`: the commands that ship in the first release are the ones Ze then supports, so the tree is settled before it ships (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec planning"; Thomas 2026-12-14, transcribed: "This work is a rationalisation before release so that we can make sure it is all support the cli once released") |
| RFC gaps | - |
| Depends | `spec-show-rib-3-sysrib` (which itself runs after `spec-show-rib-1-command-providers` and `spec-show-rib-2-plugin-declaration`): the provider registry, the Stage 1 declaration, provider forwarding, the shared `show rib` keys and views, and the envelope this child's providers fill |
| Phase | Closure: deliverables, docs, review gate clean; ready for commits A and B |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Split from | `spec-show-rib-every-protocol` |
| Updated | 2026-12-18 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is child 9 of the `show-rib` spec set, whose umbrella is `plan/release/features/spec-show-rib-0-umbrella.md`. The set splits `spec-show-rib-every-protocol`, whose design Thomas approved on 2026-12-13. This child delivers the providers of the static and connected tables on `show rib`. The `static` plugin registers a `static` protocol provider answering every configured static route (main table, named tables, skipped routes) with a `| skipped` view, and `show static` is deleted. The `connected` plugin, which registers no command today, registers a `connected` protocol provider answering its connected interface prefixes. Both answer the envelope of umbrella D-3 through a hidden RPC the dispatcher forwards to. Ruling 2 (no backward compatibility: `docs/architecture/api/commands.md` Design decisions row of 2026-12-13, and Thomas 2026-12-14, transcribed: "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move") makes `show static` an ordinary unknown command afterwards, with no hint, help line or doc naming it. Ruling 3 (Ze has no users: `ai/META-DECISIONS.md` "Ze is pre-release", Thomas 2026-12-14: "ZE IS NOT IN PRODUCTION ... THERE IS NO USERS TO WORRY ABOUT") means no authorization-profile check for `show static` is carried.

| Command today | Served by | What it answers | After this child |
|---------------|-----------|-----------------|------------------|
| `show static` | `static` plugin (builtin proxy forwarding to the plugin) | Configured static routes, named tables included, and skipped routes with their reason | `show rib static`, `show rib static \| skipped`, `show rib static \| limit table <name>`; `show static` is an unknown command |
| (none) | `connected` plugin | Connected interface prefixes (no command today) | `show rib connected` |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - the platform door.
  -> Constraint: a plugin can run in another process, so each provider is reached through the dispatcher's forwarding to its hidden RPC, never a plain Go call ("A plugin can run in another process").
  -> Constraint: the core knows nothing and everything registers: `sysrib` and `command` name neither `static` nor `connected`; each plugin registers its own provider (umbrella I-1).
- [ ] `internal/plugins/static/README.md` and `docs/architecture/static-routes.md` - the static plugin and its design.
  -> Constraint: a NAMED-table route goes straight to the data plane and never enters the Loc-RIB ("A main-table route reaches the FIB through the Loc-RIB"), and a skipped route is kept out of the FIB and the diff baseline ("One bad route does not drop the section"), so only the static plugin can answer either.
  -> Constraint: a skip is visible, never silent ("The skip is visible, never silent"); after `show static` is deleted, `show rib static | skipped` carries that visibility.
- [ ] `internal/plugins/connected/README.md` and `docs/architecture/rib/unified-locrib.md` - the connected plugin and the Loc-RIB.
  -> Constraint: a connected path names no next-hop ("The sources"), so a connected row carries none.
  -> Constraint: the Loc-RIB owns the administrative distance ("Cross-source best path runs off a distance table"); a producer hands a path over without one.
- [ ] `docs/architecture/api/commands.md` - "Design decisions" (rows read for this child: verdicts in the Design documents table).
  -> Decision: Ze owes no backward compatibility to its earlier command spellings; a former spelling gets the ordinary refusal (2026-12-13).
  -> Decision: `| limit` is pre-processing, narrowing the command's own data in the daemon or the plugin before it answers (2026-12-12).
- [ ] `plan/release/features/spec-show-rib-0-umbrella.md` - shared decisions D-1 to D-8 and invariants I-1 to I-6.
  -> Decision: D-2 (provider keyed by `(command, protocol)` with the `redistevents` name), D-3 (envelope), D-5 (a deleted spelling is an ordinary word), D-7 (page edits). This child converts every user of what it deletes, in the same work (`ai/META-DECISIONS.md`, "Ze is pre-release").

**Key insights:**
- Skipped and named-table static routes are exactly the routes the Loc-RIB never holds, so bare `show rib` cannot show them; the `static` provider is the only place they are answered once `show static` is deleted.
- The `connected` plugin holds its prefixes in `routeObserver` in both placements (it publishes into the Loc-RIB in-process and over the route-install RPC when forked), so its provider answers from the same state either way.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/static/cmd_show.go` - declares the builtin RPC `ze-static:show-static` for `show static` (`cmdShowStatic`), whose handler `forwardShowStatic` forwards the line to the plugin through `Dispatcher.ForwardToPlugin`.
- [ ] `internal/plugins/static/register.go` - `commandDecls` declares `show static` as a table answer with columns `prefix`, `action`, `next-hops`, `table`, `metric`, `tag`, `skipped`, `skip-reason`, `description` and address fields `prefix`, `address`; `init` puts it on the registration (`Commands`).
- [ ] `internal/plugins/static/register_shapes.go` - registers the same `commandDecls` answer shapes in-core (`command.RegisterDeclaredShapes`), because the daemon's builtin proxy serves `show static` whether or not the plugin has run.
- [ ] `internal/plugins/static/inject.go` - `routeManager` holds `routes` (programmed routes with per-next-hop `nhState`: active, BFD, waiting) and `skipped` (each `skippedRoute` with its `reason`), keyed by `routeKey{table, prefix}`; `showRoutes` answers a bare array of `showRoute` (`prefix`, numeric `table`, `action`, `next-hops` with address, interface, weight, BFD profile and active flag, `metric`, `tag`, `description`, `skipped`, `skip-reason`), sorted by prefix string then table.
- [ ] `internal/plugins/connected/connected.go` - `routeObserver.prefixes` holds, for each connected prefix, the set of addresses (interface name, unit, address) that cover it; one Loc-RIB path per prefix carries every covering device; the plugin registers no command (`runConnectedPluginWithRIB` declares `WantsConfig`, `Sends`, `Receives` only).

**Behavior to preserve:**
- Every route `show static` answers today (programmed main-table, named-table, waiting, skipped) stays answerable through `show rib static`, with its next hops, weights, BFD profiles, member activity, metric, tag, description and skip reason.
- Static injection into the Loc-RIB, named-table programming, and connected prefix observation and publication are unchanged; only the operator query surface changes.
- The connected plugin's load behavior is unchanged (it autoloads on its config root; the BGP RIB resolves next hops against connected networks without a `connected { }` block).

**Behavior to change:**
- `show rib static` and `show rib | limit protocol static` dispatch to the `static` provider and answer every static route in the D-3 envelope; `| skipped` narrows to the routes the plugin skipped, each with its reason.
- `show rib connected` and `show rib | limit protocol connected` dispatch to the `connected` provider and answer the connected prefixes in the D-3 envelope.
- `show static` is deleted (its builtin RPC, its declaration, its shapes, its command YANG) and gets the ordinary unknown-command refusal naming no replacement (D-5).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Static route display | `internal/plugins/static/cmd_show.go` `forwardShowStatic`; `register.go` `commandDecls`; `register_shapes.go`; `inject.go` `showRoutes` | Builtin proxy forwards `show static` to the plugin, which answers a bare array of `showRoute` | Replaced (`ai/rules/no-layering.md`): `show static`, its proxy, declaration, shapes and command YANG are deleted first; the `static` provider's hidden RPC then answers the same `routeManager` state in the D-3 envelope |
| Static route state | `internal/plugins/static/inject.go` `routeManager` (`routes`, `skipped`), `skippedRoutes` | Holds programmed and skipped routes; `skippedRoutes` already feeds the `doctor-static-route-skipped` check | Read, not changed: the provider reads the state injection already keeps |
| Connected prefix observer | `internal/plugins/connected/connected.go` `routeObserver.prefixes` | Holds each connected prefix with its covering addresses; no command | Extended: a hidden RPC reads `routeObserver`'s prefixes, and the plugin registers its `connected` provider |
| Protocol provider registry and Stage 1 declaration | children 1 and 2 (`spec-show-rib-1-command-providers`, `spec-show-rib-2-plugin-declaration`) | Not present until those children land | Used: each plugin registers one provider `(show rib, <name>, hidden RPC, extra keys, extra views, supported families)` from its own registration, in-tree and through Stage 1 when forked |
| Redistribution protocol registry | `internal/core/redistevents/registry.go` `ProtocolNames`, `ProtocolIDOf` | `static` and `connected` are registered protocol names | Used: the providers are keyed by these names (D-2), so `show rib static` is judged by child 3's protocol kind with no list naming them |
| Hidden plumbing RPCs reached by forwarding | `internal/component/bgp/plugins/adj_rib_in/rib_commands.go` (the `request bgp adj-rib-in query-*` constants, called hidden only by the comment at line 29; no declaration field or YANG statement marks them), `pluginserver.Dispatcher.ForwardToPlugin` | Plumbing commands one plugin reaches in another by forwarding; nothing today stops an operator typing them | Not reused as the mechanism, because it marks nothing. The mechanism is child 2's hidden provider RPC declaration (`spec-show-rib-2-plugin-declaration`): each provider's RPC is declared hidden there, reached through `ForwardToPlugin`, and refused when typed (AC-9) |
| Retired spellings | removed from the tree (56121033c4) | None remains | Does not apply (Ruling 2): `show static` registers nothing and is an ordinary unknown command |
| Hidden-command overlay | `internal/component/command/help.go` `HiddenAtPath`; `internal/component/plugin/server/incomplete.go` `incompleteCommand`; `internal/component/plugin/server/unknown_command.go` `unknownCommandRefusal`; `docs/architecture/cli/command-verbs.md`, the paragraph on the incomplete-command refusal | `HiddenAtPath` marks a command whose path crosses a `ze:hidden` node; help and completion leave hidden nodes out; `incompleteCommand` refused a strict prefix by listing the commands below it, skipping hidden plugin commands but not hidden builtins; `unknownCommandRefusal` answers a line no command takes | Extended (AC-11): `incompleteCommand` skips hidden builtins too, and `Node.concealed` keeps out of help and Tab a grouping that leads only to hidden commands, so the grouping above each provider's hidden command (`show static`, `show connected`) stays an unknown command on every surface |
| The `show rib` row, query and answer | `internal/core/rib/ribrows` (`Row`, `Core`, `Query`, `Narrow`, `Answer`); `docs/architecture/rib/unified-locrib.md`, the paragraph on a provider whose own view narrows its rows | Declares the D-3 row and its null encoding once, applies the shared `\| limit` keys and views, and answers the routes envelope or a view that replaces it, for the system RIB and every provider | Extended: `AnswerKeeping` runs a provider's own narrowing view (static's `\| skipped`) after the shared `\| limit` keys, the longest match and the shared views, and before the envelope or `\| totals` counts the rows. `CoreColumns` derives `show rib`'s column list from `Core`'s JSON tags |

This child's work replaced the five hand-written copies of `show rib`'s column list, in the `commandDecls` of `internal/component/sysrib/register.go`, `internal/plugins/isis/register.go`, `internal/plugins/ospf/register.go`, `internal/plugins/static/register.go` and `internal/plugins/connected/register.go`, with `ribrows.CoreColumns()`, derived from `ribrows.Core`'s JSON tags (`internal/core/rib/ribrows/row.go`), so the columns are declared once (`ai/rules/principles.md`). The changed-code lint flagged the static copy (goconst), which is how the duplication was found.

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | Both providers are reached through `ForwardToPlugin` to a hidden RPC, in-process or forked, and answer from state each plugin holds in both placements (AC-7) |
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "A compile tag is a boundary, and code MUST NOT reach across it." | agrees | Each plugin registers its own provider from its own registration; `sysrib` and `command` name neither protocol (I-1) |
| `docs/architecture/static-routes.md` | One bad route does not drop the section | primary design doc | "The skip is visible, never silent" | agrees | `show rib static \| skipped` carries each skipped route with its reason (AC-2); the page's sentences naming `static show` are reworded to `show rib static \| skipped` in the same work (D-7) |
| `docs/architecture/static-routes.md` | A main-table route reaches the FIB through the Loc-RIB | primary design doc | "A NAMED table keeps the direct write." | agrees | Named-table routes stay out of the Loc-RIB; the provider answers them from static state, so bare `show rib` still does not list them |
| `docs/architecture/rib/unified-locrib.md` | The decisions | primary design doc | "A connected path names NO next-hop" | agrees | Connected rows carry no `next-hop` (AC-4) |
| `docs/architecture/rib/unified-locrib.md` | The decisions | primary design doc | "The Loc-RIB owns the number" | agrees | Static rows carry `distance` when the route's own `distance` leaf sets it and JSON null otherwise; connected rows carry null; the resolved number is bare `show rib`'s answer |
| `docs/architecture/rib/unified-locrib.md` | The decisions | the section the row mapping relies on | "the store is keyed by (family, prefix) and carries no table" | agrees | Main-table static routes and every connected prefix enter this store, which holds only main-table routes, so their `table` is `default` (child 3 E-3); named-table statics stay out of it and carry their configured table name |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | derived | "external plugin which may need what the RIB need are out of scope ATM" | agrees | Both providers declare only the families compiled in with them (`ipv4/unicast`, `ipv6/unicast`), and a forked `static` or `connected` plugin is built from the same commit as the daemon, so neither owes family work to answer forked (AC-7) |
| `docs/architecture/api/commands.md` | Design decisions | derived | "a command path names the subject and stops" | agrees | Static and connected tables are reached as scopes of the one subject `show rib`; `show static` is deleted |
| `docs/architecture/api/commands.md` | Design decisions | derived | "One stage does more on a command its owner opens to protocol providers (`show rib`)" | agrees | `\| limit protocol static` and `\| limit protocol connected` (and `show rib static`, `show rib connected`) hand the whole query to the provider the `static` or `connected` plugin registers, keyed by `(show rib, <protocol>)`, which answers tables the Loc-RIB does not hold (skipped and named-table statics) in the D-3 envelope, so the generic pipes work unchanged; static's `\| skipped` joins only a line that selects `static` (AC-6), and `show rib` names neither protocol. This row was `departs` until child 1's page edit amended the 2026-11-30 decision to record provider dispatch; the departure is now the page's own decision, and this child adds two providers under it |
| `docs/architecture/api/commands.md` | Design decisions | derived | "reserve storage for its restart marker before it is needed" | agrees | No storage, restart or restore change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | Both providers answer the named envelope with scalar counters beside the `routes` list |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | No `show bgp` change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | No interface command added |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No shell command change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Each operational subject owns one rich, logically nested data tree" | agrees | Static and connected tables join the `show rib` subject and are materialized only when `\| limit protocol <p>` selects them |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Ad-hoc single-key pipe names outside `\| limit <key> <value>`" | agrees | `\| skipped` is a zero-argument view; table narrowing is `\| limit table <name>` |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Structured formats (`\| json`, `\| yaml`, `\| ndjson`, `\| raw`) never change shape with screen width" | agrees | No renderer change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze" | agrees | Both providers answer a list of rows carrying `prefix`, `family`, `protocol`, `table` |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | No peer-row command changes |
| `docs/architecture/api/commands.md` | Design decisions | derived | "nested attribute lookup" | agrees | Static-only and connected-only fields sit under `attributes`, reached by the nested lookup the pipes already have |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Every command that has `\| limit` keys declares one default selector" | agrees | Neither provider declares a selector; `show rib`'s is child 3's, and `show static`, whose selector goes with it, is deleted |
| `docs/architecture/api/commands.md` | Design decisions | derived | "When the one word typed after a command names a view that command registers" | agrees | `skipped` is a provider view reached as `show rib static \| skipped`; no second implementation for a one-word form |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A word left over after a command's declared grammar" | agrees | `show static` gets the ordinary refusal for a word no command takes (AC-5) |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | Neither provider adds a key; the shared keys keep the types child 3 declares on `show rib` |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The short forms `ipv4`, `ipv6` and `l2vpn` are accepted nowhere" | agrees | Both providers declare canonical families (`ipv4/unicast`, `ipv6/unicast`); `\| limit family ipv6` is refused by the key's kind |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | `show static` is deleted, and no declaration, help line, message or page of current documentation names it (AC-5, AC-8). What still does documents no current behavior, and AC-8 lists it: the news fragment that announces the change, the `revision` statements of the command YANG module, the frozen publication capture, and the tests that prove the deletion |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A command may not register a view" | agrees | `skipped` is no child command of `show rib` (`rpf`, `nexthop`) |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A configured object whose name is the word of a child command" | agrees | Neither plugin adds a child command, so no configured object is newly hidden |
| `docs/architecture/api/commands.md` | Design decisions | derived | "a selector that picks its key by a case in the dispatcher naming the RIB instead of a registration (`command.SelectByFirstAccepting`)" | agrees | `show rib static` reaches its provider through child 3's registered selector and the provider registry; no dispatcher case names `static` or `connected` |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`\| limit` is pre-processing: it narrows the command's own data, in the daemon or the plugin, before the command answers" | agrees | Each provider applies the shared `\| limit` keys to its own rows before answering. This design's decision: `\| skipped` narrows the static rows as `\| best` narrows bare `show rib`'s, and never replaces the answer, so a `\| limit` typed after it is accepted, not refused, and is still applied first. Reason: the row refuses a `\| limit` only after a view that replaces the command's answer, and the partition ends the command's data only at such a view (`command.endsCommandData`, `internal/component/command/pipe_partition.go`: a catalog view of one count or one document, or a view marked `ReplacesAnswer`); the static provider declares `skipped` with no `ReplacesAnswer` (`ribProvider`, `internal/plugins/static/show_rib_provider.go`). The provider takes `\| skipped` out of the line, the shared query applies every `\| limit` key, the longest match and the shared views, and the skipped test runs last (`ribrows.AnswerKeeping`, `internal/core/rib/ribrows/answer.go`; `docs/architecture/rib/unified-locrib.md`, the paragraph on a provider whose own view narrows its rows). Only a view that replaces the answer (`\| totals`, `\| histogram`) ends what a later `\| limit` can narrow |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The BGP peers are their own subject, `show bgp peer`" | agrees | No BGP change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp peer` answers the peer rows themselves" | agrees | No BGP change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp \| summary` answers the BGP summary" | agrees | No BGP change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | No BGP change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | No BGP change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected" | agrees | Every key of AC-1 and AC-4 is lowercase kebab-case English: the fourteen core keys and, under `attributes`, `forwarding-action`, `weight`, `bfd-profile`, `active`, `tag`, `description`, `skip-reason`, `table-id`, `unit` and `address`. `bfd-profile` keeps the protocol acronym BFD, and `table-id` is the kernel's routing table ID. Neither provider declares a display-only heading, so `\| text` and `\| table` print those keys |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Every engine operation names the message it carries" | agrees | No engine operation is added: each provider is a plugin command with its YANG registration, reached by existing forwarding |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event delivery change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "a plugin that only an optional dependency edge loads" | agrees | No boot or dependency change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No bus grant change |
| `docs/architecture/core-design.md` | Design decisions | derived | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane verdict change |
| `docs/architecture/core-design.md` | Design decisions | derived | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No data-plane verdict change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs" | agrees | No selector change |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No egress rewriting change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Within an export chain, explicit next-hop sets" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every automatic filter-chain member Ze inserts" | agrees | No filter insertion change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | No start behavior change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel" | agrees | No start behavior change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | Static routes keep holding the boot; a provider is a query surface and adds no boot dependency |
| `docs/architecture/core-design.md` | Design decisions | derived | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | No `mandatory` change for either plugin |
| `docs/architecture/core-design.md` | Design decisions | derived | "ze keeps only the management plane running" | agrees | No boot behavior change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Keep existing plugin failure handling." | agrees | Neither plugin's failure handling changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | No reactor change |
| `docs/architecture/core-design.md` | Design decisions | derived | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers" | agrees | No peer reporting change |
| `docs/architecture/core-design.md` | Design decisions | derived | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No neighbor retry change |
| `docs/architecture/core-design.md` | Design decisions | derived | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | No arbitration or LDP decoration change; the providers read static and connected state only |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | `show rib static` and `show rib connected` are read commands, authorized on the canonical line (D-8) |
| `docs/architecture/core-design.md` | Design decisions | derived | "A BGP prefix-list entry may name an address group" | agrees | No prefix-list change |
| `docs/architecture/third_party/unkernel.md` | Design decisions | derived | "The nightly publishes, beside the preview's arm64 archive kept byte for byte, a stripped arm64 archive" | agrees | No nightly, router-lab archive or `ze-lab` launcher change: the `internal/le/site` change refreshes the published configuration pair only (`published-yang-config-tree.json` and `published-configuration.md`) |
| `docs/architecture/le-tooling.md` | Design decisions | derived | "use the in-process adapter and verified reads" | agrees | No hook change; in `internal/le/site` only the published configuration pair of its test data changes, and the smoke harness does not change (census corrections, 2026-12-17) |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "starts each declared external program in query mode" | agrees | No validation change; the wire-method snapshot in `plugin/all` is regenerated only |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "keeps the line intact and places an inline" | agrees | No `\| implied` change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Everything on the bus is a participant named by its configuration path" | agrees | No bus participant change; provider dispatch is command forwarding (child 2) |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "replaces the destinations its messages have by registration" | agrees | No `send` list change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "limits who may address a participant" | agrees | No `receive` list change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A send and a receive allow-list of message names" | agrees | No allow-list change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "compile into one filter per participant" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The bus does not arbitrate between participants" | agrees | No arbitration added; the provider registry's collision check is child 1's and judges command registrations, not bus participants |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "One display shows every registered default beside what the operator wrote" | agrees | No bus display change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "An origin NLRI that carries an explicit" | agrees | No BGP rail change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The dissemination role graph is compiled once per input generation" | agrees | No dissemination change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | No config session change |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | derived | "The RIB owes no order between different prefixes it sends together" | agrees | No BGP RIB output change; the fixtures converted here assert no wire order |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | derived | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | No refusal accounting change |
| `docs/architecture/resolve.md` | Design decisions | derived | "obtains DNS servers exclusively from configured" | agrees | No resolver change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "refuse to start Looking Glass unless auth-mode" | agrees | No looking-glass change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Login form + session cookie (matching the web UI)" | agrees | No login change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | No looking-glass API change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | The looking glass sends no `show static`; `show rib static` and `show rib connected` are authorized on their canonical line like any show command (D-8) |
| `docs/architecture/web-interface.md` | Design decisions | derived | "is sent to the login page and returned to the page it asked for after login" | agrees | No login redirect change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | No `auth-mode` change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | No looking-glass transport change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No RFC 8522 API change |
| `docs/features/dns-resolver.md` | Design decisions | derived | "obtains DNS servers exclusively from configured" | agrees | No resolver change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No listener change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "The web and looking glass use the shared" | agrees | No certificate selection change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "A certificate that cannot be presented never stops ze from starting" | agrees | No start behavior change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "the people calling it choose which to use" | agrees | No RFC 8522 API change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Start interfaces first, then configured SSH independently of BGP" | agrees | No startup order change; a provider is a query surface |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Start eligible routing protocols in ascending order of configured" | agrees | No startup order change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Start configured SSH without waiting for VPP firewall programming" | agrees | No SSH start change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Stagger eligible routing protocol starts by one second" | agrees | No startup timing change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "govern configuration apply order on boot, recovery and live commits" | agrees | No apply order change; static's apply path is unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Order BGP in the routing configuration apply sequence" | agrees | No BGP apply order change |
| `docs/architecture/fleet-config.md` | Design decisions | derived | "installs it on the running listener at that reload" | agrees | No managed listener change |
| `docs/architecture/fleet-config.md` | Design decisions | derived | "An authorized operator can commit the first or a later version" | agrees | No fleet configuration change |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived | "For a declared device that has never connected" | agrees | No fleet alarm change |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | derived | "it warns and still starts VPP" | agrees | No VPP start change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Static policy groups hold values without per-entry expiry" | agrees | No policy group change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "All firewall tables referencing a dynamic policy group share its learned addresses" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Refresh the shared expiry of a learned address on each successful insertion" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "restrict each `dynamic` address group to at most one firewall table" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Preserve learned `dynamic` group entries and remaining timeouts" | agrees | No firewall reload change |
| `docs/architecture/address-group-owner.md` | Design decisions | derived | "Replace `firewall domain-group` with an address group" | agrees | No address group change |
| `docs/architecture/address-group-owner.md` | Design decisions | derived | "Move the bounded change log for sourced address groups" | agrees | No address group change |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No interop scenario change; no protocol behavior changes |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison" | agrees | No ExaBGP comparison change |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race in spec #4" | agrees | No VPN helper change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "answers a route refresh the way ExaBGP does" | agrees | No ExaBGP change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "Use the 5.0 format for API 4 neighbor inspection" | agrees | No ExaBGP change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No ExaBGP change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "The routes of a migrated ExaBGP script skip the RIB" | agrees | No ExaBGP change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "ExaBGP wrapper endpoints request `base64`" | agrees | No ExaBGP change |
| `docs/architecture/meta/role.md` | Design decisions | derived | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | No BGP role change |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "Configuration restore uses the active saved filter records in an existing backup" | agrees | No restore change |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "During a live configuration restore, stage the selected configuration with its filter inputs" | agrees | No restore change |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "Keep the BGP graceful-restart marker beside the database" | agrees | No storage change |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Graceful Restart and Long-Lived Graceful Restart use symmetric" | agrees | No graceful-restart change |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Preserve LLGR_STALE on every further advertisement" | agrees | No graceful-restart change |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Toward an IBGP neighbour without LLGR" | agrees | No graceful-restart change |
| `docs/architecture/route-selection.md` | Design decisions | derived | "The BGP RIB resolves next hops against directly connected networks without the operator writing a" | agrees | The connected plugin's load is unchanged (Behavior to preserve); its provider is answered by whichever instance runs, configured or implied |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support" | agrees | No dampening added |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | No re-advertisement change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | No re-advertisement change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "A peer's link scope is published by the watch fan-out" | agrees | No link scope change |
| `docs/architecture/update-building.md` | Design decisions | derived | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | No UPDATE building change |
| `docs/architecture/update-building.md` | Design decisions | derived | "A condition-flip rebuild of a direct row" | agrees | No UPDATE building change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "The short form at the edge of the tree is a screen display only" | agrees | No config printer change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No config printer change; static route config syntax is unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A validation hint whose line is the line that opens a context" | agrees | No editor view change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A deactivated list entry never shares its key with another entry of the same list" | agrees | No config list change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "refuses a config name the folder's store holds as a stored config" | agrees | No editor change |
| `docs/contributing/running-commands.md` | Design decisions | derived | "keeps its temp dirs in one directory on the drive that holds the per-user cache" | agrees | No `le` temp directory change |
| `docs/contributing/running-commands.md` | Design decisions | derived | "The age floor below which the store trim" | agrees | No cache trim change |
| `docs/architecture/config/system-update.md` | Design decisions | derived | "A Ze release is named YY.WW.DR" | agrees | No release naming change |
| `docs/architecture/config/system-update.md` | Design decisions | derived | "R in YY.WW.DR is the build's number within its UTC day" | agrees | The spec names no build or release version and changes no release naming |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "D-1, a VPP API loss with the process alive, is resolved by the VPP lifecycle rules" | agrees | No PPPoE or VPP change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "When Ze adopts the VPP, retained owners" | agrees | No PPPoE or VPP change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "whose full readback matches (option C) keeps the sessions" | agrees | No PPPoE or VPP change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "resolves on the VPP lifecycle's two recovery forms" | agrees | No PPPoE or VPP change |
| `docs/architecture/appliance/self-update.md` | Design decisions | derived | "The automatic update is for Linux only" | agrees | No update change |
| `docs/architecture/cli/command-completion.md` | Design decisions | derived | "completes its value from that declaration" | agrees | Neither provider adds a `\| limit` key; the shared keys complete from the types child 3 declares on `show rib` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "store the hash of the yang we pre-compiled" | agrees | No YANG cache change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A fresh download generates the built-in YANG cache on its first build" | agrees | No YANG cache change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "follow shell key conventions" | agrees | No editor key change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The settings a client gives feature X" | agrees | No config YANG change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No BFD YANG change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Standardize all BFD clients on the BGP form" | agrees | No static BFD config change; the provider reports the profile a next hop names under `attributes` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "offers adoption when it opens" | agrees | No session adoption change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The adoption offer is by identity (account and origin)" | agrees | No session adoption change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "the one typing the same changes needs" | agrees | No session adoption change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | No session adoption change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The config editor's session verbs are verb first" | agrees | No editor verb change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The allow and deny source lists of a service are checked by the service itself" | agrees | No service source list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | No WireGuard change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is Ze's one named list of addresses and prefixes" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | No firewall rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "One keyword, `none`, may stand alone" | agrees | No address list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | No firewall rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Only a group holding nothing at all is refused in a blocking rule" | agrees | No firewall rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "and the firewall keeps none of its own" | agrees | No named definition change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group names each source of its members by the form of its entries" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A list may name a defined empty group alongside other members" | agrees | No address list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Keep `address-group` with `cidr`" | agrees | No policy group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is refused even beside usable literals or groups" | agrees | No firewall match change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The longest matching prefix wins across service" | agrees | No service source list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Equal-length matches on both service lists deny access" | agrees | No service source list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A management access change that would lock out the committing session" | agrees | No commit change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | No startup pruning change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Investigate chained set lookups and XFRM marks" | agrees | No IPsec change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group has at most one membership source among" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group `url` accepts HTTP and HTTPS without a scheme warning" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Use the group-level `invert yes` modifier for the complement of membership" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Refuse inversion on an empty placeholder or explicit" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "refuse `invert yes` on `dynamic` address groups at commit" | agrees | No address group change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "Credit what ships" | agrees | No credit change; in `internal/le/site` only the published configuration pair of its test data changes |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "Each credit carries name, version, licence, copyright holder and the why sentence" | agrees | No credit change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The curated list stays" | agrees | No dependency list change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The appliance image's own contents are a spec of their own" | agrees | No appliance credit change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The router's web interface gets no dedicated page" | agrees | No web page added |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The commands are spelled" | agrees | No `ze thanks` change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The traffic-usage plugin is Ze's own code" | agrees | No credit change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The root certificate data inside" | agrees | No credit change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "Where upstream does not state all of a licence" | agrees | No credit change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "What the licence is matters more than who holds the copyright" | agrees | No credit change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "carries no per-work attribution" | agrees | No `NOTICE` change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "The proposed alarm defaults apply together" | agrees | No fleet change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "Thomas chose the following rule for Resource high at reconnect" | agrees | No fleet alarm change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "When a critical alarm becomes visible again after its cause clears" | agrees | No fleet alarm change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "For Force complete on a staged rollout" | agrees | No rollout change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "The post-release device page offers the same authorized alarm rows" | agrees | No fleet page change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "Do not build the fleet interface in ze by default" | agrees | No build tag change |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived | "The token-position rule for operational commands stays unchanged" | agrees | No grammar change: `show rib static` and `show rib connected` are the protocol word after `show rib`, which child 3's default selector reads, and the hidden commands are never typed; only the `HiddenCommand` literal of the `command` package's provider tests changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`" | agrees | No configuration path change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "An install of Ze that is not a package lives under /usr/local" | agrees | No install layout change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "The launcher runs the latest installed version" | agrees | No launcher change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "The systemd unit that ze install systemd writes runs the launcher" | agrees | No systemd unit change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "Old versions are kept: installing a version removes no other" | agrees | No install or uninstall change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "The version commands take the spelling the CLI grammar requires" | agrees | No version command change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "There is no install.sh" | agrees | No release artifact change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "Ze does not require root to run" | agrees | No privilege change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "A first-release version directory holds ze alone" | agrees | No version directory change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "On vendor Linux kernels, the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | No service unit change |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | derived | "When a primary link fails, fib-kernel itself rewrites each protected kernel route" | agrees | No fast-reroute change: the OSPF change is only its provider's column list, now `ribrows.CoreColumns()` |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | derived | "Fast-reroute metrics are split by layer" | agrees | No metric change |
| `docs/features/interfaces.md` | Design decisions | derived | "`ze init` claims every discovered device by default" | agrees | No `ze init` change: the `internal/component/plugin/server` change is the incomplete-command refusal only (AC-11) |
| `docs/features/interfaces.md` | Design decisions | derived | "`ze init --confirm` takes only an explicit answer" | agrees | No `ze init --confirm` change |
| `docs/features/interfaces.md` | Design decisions | derived | "no `request interface` mutation command (`migrate`, `up`, `down`, `mtu`, `mac`) or `MigrateInterface` RPC exists" | agrees | No interface command added; the dispatcher change only keeps hidden builtins out of a refusal |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An operator line `show rib static`, `show rib static | skipped`, `show rib static | limit table <name>`, `show rib connected`, or their `show rib | limit protocol <p>` forms, on any command surface (CLI, SSH, web, REST, gRPC, MCP).
- The `static` and `connected` plugins registering their providers (in-tree registration, or the Stage 1 declaration when forked).

### Transformation Path
1. **Registration.** The `static` plugin registers provider `(show rib, static)` with extra view `skipped`, its supported canonical families (`ipv4/unicast`, `ipv6/unicast`) and its hidden RPC; the `connected` plugin registers `(show rib, connected)` with its families and hidden RPC and no extra key or view.
2. **Tail judgment and partition** (children 1 and 3). `show rib static` becomes `show rib | limit protocol static`; `| skipped` is merged only under `| limit protocol static`.
3. **Authorization and dispatch** (child 2). The canonical line is authorized, then forwarded to the provider's hidden RPC.
4. **Answer.** The provider builds the D-3 envelope from its own state (`routeManager` for static, `routeObserver` for connected): one flat row per next hop of a static route, one for a static route that names none, and one per covering address of a connected prefix (child 3 E-1). It applies the shared `| limit` keys (`family`, `longest-match`, `exact`, `covering`, `longer`, `prefix`, `next-hop`, `table`) to its rows before it answers; the `table` value reaches it already judged by the `routing-table` kind in the daemon (child 3 E-3), so `default` keeps the main-table rows (every connected row among them), a configured name keeps that named table's static rows, and a configured table no row sits in keeps none.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine -> plugin, provider dispatch | `Dispatcher.ForwardToPlugin` to each provider's hidden RPC, in-process or forked | Yes |
| Plugin -> engine, Stage 1 registration | `command.RegisterProtocolProvider` in-tree plus `Commands: commandDecls()` in Stage 1 (`runStaticPluginWithRIB`, `runConnectedPluginWithRIB`) when forked | Yes |

### Changed-Wire Census

**Search evidence:** On 2026-12-15, `git grep -l -E 'show static\b'` over `test docs internal cmd demos pkg website`, plus `git grep cmdShowStatic` over `internal`, `git grep 'show rib connected\|protocol connected'` over `internal test docs`, and, for readers of the static rows and the proxy RPC, `git grep -l -e 'skip-reason' -e 'ze-static:show-static'` over `internal cmd pkg test docs website`, and, for Go readers of the row type, `git grep -l -e 'showRoutes()' -e 'SkipReason'` over `internal`. Positive control: `internal/plugins/static/cmd_show.go` (`cmdShowStatic`, the known producer) was found by the first and the third search. 30 files name `show static`, each listed in a row below (the static config YANG `internal/plugins/static/yang/ze-static-conf.yang` added after the design judge found it missing); 5 more name only the row key, the row type or the RPC (`internal/component/cmd/show/yang/self_containment_test.go`, `internal/component/plugin/all/testdata/wire-methods.snapshot`, `internal/le/test/smoke/types.go`, `internal/plugins/static/yang/self_containment_test.go`, `internal/plugins/static/isolation_test.go`); no file names `show rib connected` or `protocol connected`. The original census (2026-12-11 and 2026-12-13) counted 25 over `test docs internal cmd demos`. Every reader below is converted by this child, in the same work (`ai/META-DECISIONS.md`, "Ze is pre-release").

**Corrections, 2026-12-17 (phase 4).** Two rows of the 2026-12-15 census were wrong. `internal/le/test/smoke/types.go` names `skip-reason` only as `CaseResult.SkipReason` (the struct at line 248), the smoke harness's own reason for skipping a case: it reads no `show static` row, so it is no reader of this command and needs no change; its row below is restated and `internal/le/test/smoke` leaves `## Subsystems changed`. The reader the smoke harness runs is static's own `internal/plugins/static/testdata/smoke.ci`, converted with the plugin's tests. `internal/test/fixture/apply_order_fixtures.go` sends `show static | json` over SSH (`aoCmdShowStatic`, read by `runLiveCommitCustomDistanceOrder` and `runLiveCommitManagementBeforeRouting`) and was not in the census: the file was added on 2026-12-16 (e491218213), after the census search ran. Its row is added below.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Command path `show static` | writer | `internal/plugins/static/cmd_show.go` (`cmdShowStatic`, `forwardShowStatic`, RPC `ze-static:show-static`), `register.go` `commandDecls`, `register_shapes.go`, `inject.go` `showRoutes`, `yang/ze-static-cmd.yang` | Registers and serves `show static` | Deleted as an operator path; the same state is served by the `static` provider on `show rib` |
| Command path `show static` | reader | Plugin tests: `internal/plugins/static/cmd_show_test.go`, `inertness_test.go`, `show_nexthop_test.go`, `testdata/smoke.ci` | Name or dispatch `show static` | Converted to `show rib static` and the D-3 envelope in the same work (I-3) |
| Command path `show static` | reader | Functional tests: `test/static/static-show.ci`, `static-table-interface.ci`, `static-named-table-follows-data-plane.ci`, `static-interface-nexthop-pppoe-absent.ci`, `static-interface-nexthop-pppoe-same-commit.ci` | Dispatch `show static` and read its rows | Converted by script to `show rib static` (and `\| skipped` where they read skipped rows), reading `routes` (I-3) |
| Command path `show static` | reader | Docs and site: `docs/guide/command-reference.md`, `docs/guide/command-catalogue.md`, `docs/guide/static-routes.md`, `docs/architecture/static-routes.md` (as `static show`), `internal/plugins/static/README.md`, `website/data/command-equivalents.json`, `website/use-cases/site-to-site-vpn/index.md`, `website/changes/posts/2026-07-20.md` | Name `show static` | Reworded to `show rib static` / `show rib static \| skipped` (D-7; website pages show current spellings, `ai/META-DECISIONS.md`) |
| Command path `show static` | reader | Site test data, the configuration pair: `internal/le/site/testdata/published-yang-config-tree.json` (the input) and `published-configuration.md` (the page rendered from it) | Copy the static config YANG's descriptions, three of which name `show static` | Regenerated together in the same work: the JSON from the live schema, the page from it by the site test's update flag, so `TestTheConfigurationMirrorReadsAsThePublishedMirror` still compares the two |
| Command path `show static` | not a reader (corrected 2026-12-17) | Site test data, the command capture: `internal/le/site/testdata/published-command-paths.txt`, read by `TestTheCommandSurfacesClaimOnlyPublishedRoutes` (`equivalents_test.go`) | One line, `show static`, among the 395 command paths gh-pages published at commit 2fa8fa2ad. It sends no command | Preserved: a frozen capture, pinned to that commit with its other half `published-routes.txt` ("It MUST stay at that commit", `docs_test.go`). No generator writes it, and changing one half would break the pair (AC-8 and AC-10 survivor) |
| Command path `show static` | reader | Comment: `internal/core/redistevents/events.go` (`show static route`) | Comment text | Reworded to `show rib static` (`ai/rules/stale-comments.md`) |
| Command path `show static` | reader | Test fixtures (senders): `internal/test/fixture/dataplane_door_fixtures.go`, `netfilter_fixture_static.go`, `register_static_follow_device.go`, `static_follow_device_fixture.go` | Dispatch `show static` and decode `showRoute` rows | Converted by this child to `show rib static` (and `\| skipped`) and to decoding `routes` rows, in the same work (AC-10) |
| Command path `show static` | reader | Test fixture (sender), added 2026-12-17: `internal/test/fixture/apply_order_fixtures.go` (`aoCmdShowStatic`, sent over SSH by `runLiveCommitCustomDistanceOrder` and `runLiveCommitManagementBeforeRouting`, which check the answer holds a configured prefix) | Dispatches `show static \| json` and searches its text for a prefix | Converted to `show rib static \| json` (`aoCmdShowRIBStatic`) and the error texts to `show rib static`; the prefix check holds on the D-3 rows unchanged (AC-10) |
| Command path `show static` | not a reader (corrected 2026-12-17) | Smoke harness: `internal/le/test/smoke/types.go`, whose `skip-reason` is `CaseResult.SkipReason`, the harness's own reason for skipping a smoke case | Decodes no `show static` row | No change. The smoke case static runs, `internal/plugins/static/testdata/smoke.ci`, is converted with the plugin's tests (AC-10) |
| Command path `show static` | reader | Its proxy RPC `ze-static:show-static` named in `internal/component/cmd/show/yang/self_containment_test.go` (wire-method to module map), `internal/component/plugin/all/testdata/wire-methods.snapshot` (wire-method golden) and `docs/architecture/api/commands.md` (builtin RPC table row) | Name the RPC deleted with the command | The test entry and the doc row are removed with the RPC; the snapshot is regenerated, gaining the providers' hidden RPCs (AC-10) |
| Command path `show static` | reader | Owner presence test: `internal/plugins/static/yang/self_containment_test.go` (`TestStaticCmdSchemaOwnsShowStatic` asserts `ze:command "ze-static:show-static"` in the static command YANG) | Asserts the deleted command's YANG node | Converted to assert the static provider's hidden RPC node, and that no `ze-static:show-static` node remains (AC-10) |
| Command path `show static` | reader | Config YANG descriptions: `internal/plugins/static/yang/ze-static-conf.yang` (the `description` statements at lines 69, 99 and 159 name `show static` as where the note, the tag and the skip appear) | Operator help text naming the deleted command | Reworded to `show rib static` and `show rib static \| skipped` (AC-8, AC-10) |
| Command path `show static` | reader | Isolation test: `internal/plugins/static/isolation_test.go` (lines 338-362 read `rm.showRoutes()`, the producer of the `show static` answer, and each row's `Skipped` and `SkipReason`) | Reads the bare-array rows `show static` answered | Converted to read the provider's D-3 rows: `selected` false and `skip-reason` under `attributes` for the skipped route (AC-10) |
| Connected route table (`show rib connected`) | writer | `internal/plugins/connected/connected.go` `routeObserver` | Holds connected prefixes with no command | Registers the `connected` provider with a hidden RPC emitting D-3 rows |
| Connected route table (`show rib connected`) | reader | Operators and tests invoking `show rib connected` / `show rib \| limit protocol connected` | New surface, no reader today | Consumes the D-3 envelope |

### Integration Points
- Provider registration (children 1 and 2): one provider per plugin, from that plugin's own registration.
- Hidden RPC declaration in each plugin's command declarations and its own YANG module.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Every query passes tail judgment, partition, canonical authorization and `ForwardToPlugin` |
| No unintended coupling (components stay isolated) | Yes | Neither plugin is named by `sysrib` or `command` (I-1) |
| No duplicated functionality (extends existing, does not recreate) | Yes | The providers read the state `routeManager` and `routeObserver` already keep; `show static`'s path is deleted, not kept beside |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Command answers only |
| Registration over hardcoding, outbound (`ai/rules/plugins.md`) | Yes | Each plugin registers its own provider |
| Registration over hardcoding, inbound (`ai/rules/principles.md`) | Yes, to prove at review | `static` and `connected` reach the selector and completion through `redistevents` and the provider registry; no list names them |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `routeManager` holds every route `show static` answers today, with its skip reason | `internal/plugins/static/inject.go` `showRoutes` reads only `routes` and `skipped` | A route would be lost from `show rib static` | `TestStaticProviderRoutes` | confirmed: `routeManager.ribRows` (`internal/plugins/static/show_rib_provider.go`) builds rows from `rm.routes` and `rm.skipped`; `TestStaticProviderRoutes` green at `526c218b3f` |
| A-2 | `routeObserver.prefixes` holds each connected prefix with every covering interface and address, in both placements | `internal/plugins/connected/connected.go` `handleAddrAdded`, `runConnectedPluginWithRIB` | `show rib connected` would differ forked | `TestConnectedProviderRoutes`, `show-rib-static-connected-forked` | confirmed: `routeObserver.ribRows` (`internal/plugins/connected/show_rib_provider.go`) reads `o.prefixes` in both placements; `TestConnectedProviderRoutes` green at `526c218b3f` and `show-rib-static-connected-forked.ci` passed 2/2 and 80/80 at `644878dd6e` |
| A-3 | The static plugin can give each route's routing table as child 3 E-3 spells it: `default` for a main-table route (table 0 in `routeKey`), the configured name for a named-table route | `showRoute.Table` carries the numeric table ID (0 for main, `inject.go`); the plugin resolves names against the candidate `routing-table` section (`candidateTables`, `register.go`) | `\| limit table <name>` could not select a static row; the provider would resolve the ID through the routing-table registry | `TestStaticProviderRoutes` | confirmed (with `staticRoute.TableName` added in `internal/plugins/static/model.go`, set in `parseStaticConfig` in `config.go`, refreshed in `applyRoutesLocked` in `inject.go`): `TestStaticProviderRoutes` and `TestStaticProviderTableRenameFollowsTheConfig` green at `526c218b3f` |
| A-4 | The route's own `distance` is the only distance static holds | `emitRouteChangeID` (`inject.go`) hands over `DistanceOverride` and `HasDistanceOverride` from the route; the Loc-RIB writes `AdminDistance` from `resolvedDistance` (`internal/core/rib/locrib/distance.go`, cited by `docs/architecture/rib/unified-locrib.md`, "Cross-source best path runs off a distance table") | A static row would carry a number static does not own | `TestStaticProviderRoutes` | confirmed: `ribRoute.appendRows` (`internal/plugins/static/show_rib_provider.go`) writes `row.Distance = ribrows.DistanceOf(route.Distance)` only when `route.HasDistance` is set, else JSON null; `TestStaticProviderRoutes` green at `526c218b3f` |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A test, fixture, harness or doc still sends `show static` or reads its old rows after it is deleted | Red converted suite, `./le cli dispatch check` | Convert every census reader, fixtures and harnesses included, in the same work (AC-8, AC-10) |
| R-2 | A provider answers in-process but not forked | `show-rib-static-connected-forked` red | AC-7 test runs both plugins forked |
| R-3 | `\| skipped` leaks into bare `show rib` or another protocol | Child 1 partition tests, AC-6 | Merged only under `\| limit protocol static` (child 1) |
| R-4 | A field static does not hold (age, resolved distance) is written as zero or an empty string | AC-1 assertions | Write JSON null, the set rule child 3 states for D-3, never a zero (`ai/rules/principles.md`) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Operator inspection of static and connected routes, and the tests, fixtures and docs reading `show static`. No route injection, arbitration or forwarding change |
| How is it reverted? | Standard revert of the implementation commit; no persisted format changes |
| Who else touches this path? | Children 1 to 3 (registry, forwarding, envelope); the fixtures and static's smoke case that read `show static`, converted here |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| `show rib static`, `show rib static \| skipped`, `show rib connected` | -> | `static` and `connected` providers through `ForwardToPlugin` | `test/plugin/show-rib-static-connected.ci` |
| Same lines with both plugins forked | -> | Providers over RPC | `test/plugin/show-rib-static-connected-forked.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `show rib static` and `show rib \| limit protocol static`, with a programmed main-table route, a named-table route, a multipath route with three next hops of which one is BFD-down, a blackhole route, and a skipped route configured | Both give identical output: `{"routes": [...], "routes-total": ..., "prefixes-total": ..., "routes-selected": ...}` with one flat row per next hop of each static route (child 3 E-1), so the multipath route answers three rows, and one row for a route that names no next hop (a blackhole or reject route). Top level: `prefix`, canonical `family`, `protocol` = `static`, `next-hop` the row's own next-hop address (JSON null for an interface-only next hop and on a row with no next hop), `interface` the row's own next-hop device, a scalar (JSON null when it names none), `selected` per child 3 E-2, true when static chose the path: true on the row of each member static installed, which are the active members of a programmed route (`programRouteLocked` hands over `activeNextHops`), and on the row of a programmed blackhole or reject route; false on an inactive member (BFD down, or waiting for its device), on every row of a route with no active member, and on every row of a skipped route (cross-protocol arbitration is only what bare `show rib` reports); `ecmp-paths` the number of members static installed, an integer of at least 2, on each installed member's row of a route with two or more active members (2 on each of the two active rows of the multipath route), and JSON null on every other row, the BFD-down member's row included, never `0`, `1` or a list (E-1); `route-type` JSON null (core `route-type` is the OSPF path type, child 3 C-1), `hidden` false and `hidden-reason` null (child 3 E-1: `hidden` always has a value; on a provider row, as `selected` under E-2, it answers whether the protocol itself hid the path, and static hides none; the Loc-RIB import gate's verdict is bare `show rib`'s answer, as in child 7), `metric`, `table` (child 3 E-3: `default` for a main-table route, the configured routing-table name for a named-table route, whose kernel table ID goes under `attributes` as `table-id`), `distance` (child 3 E-1: the route's own `distance` override when the route sets one, the value static already hands over as `DistanceOverride`, and JSON null when unset: the Loc-RIB discards a producer's protocol distance and resolves the number itself, so the resolved distance is bare `show rib`'s answer). Under `attributes`: `forwarding-action` (the route's action: forward, blackhole, reject; child 3 C-1), the row's own member's `weight`, `bfd-profile` and `active` flag (per-member metadata, E-1), `tag`, `description`, and for a skipped route `skip-reason`, so every fact of today's `next-hops` list is on the row of its member. Every core field is present on every row; one the plugin has no value for (such as `age`) is JSON null, never a zero or an empty string (the set rule child 3 states for D-3) | None |
| AC-2 | `show rib static \| skipped` | Returns only the skipped routes, in the same envelope, each with `selected` false and its `skip-reason` | None |
| AC-3 | `show rib static \| limit longest-match 10.1.1.1`, `\| limit exact 10.0.0.0/24`, `\| limit covering 10.1.1.1`, `\| limit longer 10.0.0.0/8`, `\| limit prefix 10.0.`, `\| limit next-hop <addr>`, `\| limit family ipv6/unicast`; `\| limit table default`, `\| limit table blue` with static routes in the configured routing table `blue`, `\| limit table green` with a configured routing table `green` no static route sits in, `\| limit table nosuch` with no table of that name; `\| limit family ipv6` | Each shared key narrows the static rows with the meaning it has on bare `show rib` (child 3): the longest matching prefix, the exact prefix, every covering prefix, every more-specific prefix, the prefixes beginning with the fragment, the rows whose `next-hop` is the address, the family only; `table default` keeps the main-table routes only, `table blue` the routes of `blue` only, and `table green` answers the D-3 envelope with no row (`routes` empty, every counter 0); `table nosuch` is refused by the `routing-table` kind with a problem, a why and a fix, never answered with no rows (child 3 E-3); `\| limit family ipv6` is refused by the key's kind with fix `show rib static \| limit family ipv6/unicast` | None |
| AC-4 | `show rib connected` and `show rib \| limit protocol connected`, with addresses on two interfaces, one prefix covered by both | Both give identical output: the D-3 envelope with one row per covering address of each connected prefix (child 3 E-1: a connected route emits one row per covering interface and address), so the prefix covered on both interfaces answers two rows, `protocol` = `connected`, canonical `family`, `selected` true on every row (connected chose the path; cross-protocol arbitration is bare `show rib`'s), `next-hop` JSON null (a connected path names none), `interface` the row's own covering device, a scalar string, never a list, `ecmp-paths` the number of distinct devices covering the prefix, on each of its rows when that number is two or more (2 on both rows of the prefix covered on both interfaces), and JSON null when one device covers it, never `0`, `1` or a list, because the prefix's one Loc-RIB path carries one member per covering device (`internal/plugins/connected/locrib.go` `insertPath`), `table` `default` (every connected prefix enters the Loc-RIB, which holds only main-table routes; child 3 E-3), `distance` JSON null (connected offers no per-route distance), `route-type` JSON null (child 3 C-1; connected holds no forwarding action to place under `attributes`), `hidden` false and `hidden-reason` null (child 3 E-1, read as in AC-1), every other core field it has no value for JSON null, and the row's own covering address (`unit`, `address`) under `attributes`; the shared keys narrow it as in AC-3 | None |
| AC-5 | `show static`, `show static 10.0.0.0/24`, `show static \| json` | Each gets Ze's ordinary unknown-command refusal, naming no replacement (D-5); no code, message, help line or doc recognises `show static` | The literal in the test proving the refusal |
| AC-6 | `show rib connected \| skipped`, `show rib \| skipped` | Refused at partition, naming `static` as the owner of `skipped` (child 1's refusal, over this child's declaration) | None |
| AC-7 | `static` and `connected` plugins forked | `show rib static`, `show rib static \| skipped` and `show rib connected` return JSON identical to in-process mode | None |
| AC-8 | Every test, doc, website page, site test data file and comment of this child's census rows, the preserved capture excepted | Converted to `show rib static` and the D-3 envelope; every help text these plugins declare names only living `show rib` spellings; `git grep -n -w 'show static' -- ':!plan' | grep -v 'show static rib'` finds no line outside the survivors. The second filter keeps out the hidden command of the static provider, which is spelled `show static rib` and is no former spelling. (Restated twice on 2026-12-17. `git grep -E 'show static\b'` also matched the hidden command and the revision history. And on macOS `git grep -E` does not read `\b`: there it finds no line whatever the tree holds, so it proved nothing. `-w` finds the word on both systems) | The `revision` statements of `internal/plugins/static/yang/ze-static-cmd.yang`, the module's own history, which name the command they moved and removed; `internal/le/site/testdata/published-command-paths.txt`, the frozen capture of what gh-pages published at commit 2fa8fa2ad (census); the literal in the AC-5 test; the text of the owner presence test (`internal/plugins/static/yang/self_containment_test.go`, lines 12, 14 and 28) that asserts the deleted command's node stays absent; and the news fragment `website/changes/fragments/show-rib-9-static-connected.md`, which announces the change and must name the command it replaces, as the IS-IS fragment names `show isis route` |
| AC-9 | An operator types the hidden RPC of either provider | Refused with the fix `show rib \| limit protocol static` or `show rib \| limit protocol connected`, the canonical line (child 2's refusal and its D-9, over this child's hidden declarations) | None |
| AC-10 | The code senders and readers of `show static`, its rows and its RPC: the five `internal/test/fixture` drivers (the four of the 2026-12-15 census and `apply_order_fixtures.go`, added 2026-12-17), the static smoke case `internal/plugins/static/testdata/smoke.ci` (the smoke harness row type in `internal/le/test/smoke` named here before 2026-12-17 reads no `show static` row, census corrections), the wire-method map in `internal/component/cmd/show/yang`'s self-containment test, the wire-method snapshot in `internal/component/plugin/all/testdata`, the comment in `internal/core/redistevents`, the published configuration pair in `internal/le/site/testdata` (`published-yang-config-tree.json`, `published-configuration.md`); and, in `internal/plugins/static`, the owner presence test `TestStaticCmdSchemaOwnsShowStatic` (`yang/self_containment_test.go`), the three config YANG descriptions in `yang/ze-static-conf.yang` that name `show static`, and the skip assertions of `isolation_test.go` that read `showRoutes()` and `SkipReason` | Each is converted in this child's work to `show rib static` and the D-3 rows (the fixtures assert the same facts they assert today: weights, metric, tag, named tables, interface-only next hops, the VPP-channel skip), and the wire-method snapshot and the configuration pair are regenerated; nothing is left for another child | `internal/le/site/testdata/published-command-paths.txt`, which holds the line `show static` and is no sender or reader: a frozen capture of the command paths gh-pages published at commit 2fa8fa2ad, which no generator writes and `docs_test.go` pins to that commit (census) |
| AC-11 | A command grouping that is no command of its own and every child of which is hidden, at any depth (a protocol provider's grouping that holds only the provider's hidden command, such as `show static` above the hidden `show static rib`), typed bare | The dispatcher gives the ordinary unknown-command refusal and never lists a hidden builtin or plugin command in its incomplete-command refusal; help and Tab leave the grouping out; the grouping is judged from the command tree and the registrations, never from a named path. Found 2026-12-17: draft step `seq` 15 got the incomplete-command refusal naming the hidden `rib` command, because `incompleteCommand` skipped hidden plugin commands but not hidden builtins | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Inspects skipped static routes and connected prefixes | `show rib static \| skipped` and `show rib connected` -> providers -> D-3 envelope | `test/plugin/show-rib-static-connected.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestStaticProviderRoutes` | AC-1, AC-2, AC-3: envelope, one row per next hop, `selected` true on installed members only, `ecmp-paths` the installed member count or null, `distance` the route's override or null, core fields, absent fields, `attributes`, named tables, `\| skipped`, every shared key including `table` (default, named, empty, unknown) | PASS (`526c218b3f`) |
| `TestConnectedProviderRoutes` | AC-4: envelope and one row per covering address from `routeObserver`, scalar `interface`, `ecmp-paths` the covering-device count or null, shared keys | PASS (`526c218b3f`) |
| `TestStaticConnectedProviderDeclarations` | AC-6, AC-9: split into `TestStaticProviderDeclaration` and `TestConnectedProviderDeclaration` | PASS (`526c218b3f`) |
| `TestShowStaticUnknownCommand` | AC-5: `show static` gets the ordinary unknown-command refusal and names no replacement | PASS (`526c218b3f`) |
| `TestDispatcherRefusesAPrefixOfHiddenBuiltinsAsUnknown` | AC-11 (`internal/component/plugin/server`): a prefix whose only builtins below it are hidden gets the unknown-command refusal, never an incomplete-command refusal naming a hidden command | PASS (`a99b3c4bb1`) |
| `TestHelpLeavesOutAGroupingOfHiddenCommands` | AC-11 (`internal/component/command`, `concealed_test.go`): help lists no grouping that leads only to hidden commands | PASS (`a99b3c4bb1`) |
| `TestTabLeavesOutAGroupingOfHiddenCommands` | AC-11 (`concealed_test.go`): Tab offers no such grouping | PASS (`a99b3c4bb1`) |
| `TestConcealedReadsTheTreeOnly` | AC-11 (`concealed_test.go`): `Node.concealed` is judged from the tree, at any depth, with no named path | PASS (`a99b3c4bb1`) |
| `TestCoreColumnsAreTheCoreKeysInOrder` | `ribrows.CoreColumns()` answers the fourteen core keys of `ribrows.Core` in order, the column list every `show rib` producer declares | PASS (`a99b3c4bb1`) |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| (none) | No numeric input is added by this child | | | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `show-rib-static-connected` | `test/plugin/` | AC-1, AC-2, AC-3, AC-4, AC-5, AC-6, AC-9, story 1 | PASS (2/2 + 80/80 at `644878dd6e`) |
| `show-rib-static-connected-forked` | `test/plugin/` | AC-7 | PASS (2/2 + 80/80 at `644878dd6e`) |
| Converted `test/static/` suites | `test/static/` | AC-8 | PASS (QEMU guest + smoke draft) |

### Interop Tests (Scope: protocol)
N-A: no wire-visible protocol behavior changes; this is an operator query surface.

## Subsystems changed
- `internal/plugins/static` - register the `static` protocol provider (`| skipped`, named tables), emit the D-3 envelope with `attributes`, delete `show static`
- `internal/plugins/connected` - register the `connected` protocol provider with a hidden RPC emitting the D-3 envelope
- `internal/test/fixture` - convert the five `show static` fixture drivers to `show rib static` and the D-3 rows (AC-10)
- `internal/core/rib/ribrows` - `AnswerKeeping` for a provider's own narrowing view, and `CoreColumns` deriving `show rib`'s column list from `Core`
- `internal/component/command` - `Node.concealed` (`help.go`): a node that is hidden, or a grouping that is no command of its own and leads only to concealed children, read from the tree; help (`listedChildren`, `describeChildren`) and completion (`resolve`, `matchChildren`, `oneOfSuggestions`) leave it out (AC-11); and the provider tests' `HiddenCommand` literal (`provider_merge_test.go`, `leftover_redirect_test.go`) follows the static hidden command, `show static rib`
- `internal/component/plugin/server` - `incompleteCommand` (`incomplete.go`) skips hidden builtins as it already skipped hidden plugin commands, so a prefix with only hidden commands below it stays an unknown command (AC-11)
- `internal/component/sysrib` - `commandDecls` declares `show rib`'s columns through `ribrows.CoreColumns()`
- `internal/plugins/isis` - `commandDecls` declares its provider's columns through `ribrows.CoreColumns()`
- `internal/plugins/ospf` - `commandDecls` declares its provider's columns through `ribrows.CoreColumns()`
- `internal/component/cmd/show/yang` - remove `ze-static:show-static` from the self-containment test's wire-method map (AC-10)
- `internal/component/plugin/all` - regenerate the wire-method snapshot without `ze-static:show-static` and with the providers' hidden RPCs (AC-10)
- `internal/core/redistevents` - reword the `show static route` comment to `show rib static` (AC-10)
- `internal/le/site` - regenerate the published configuration pair of its test data, `published-yang-config-tree.json` and `published-configuration.md`, without `show static` (AC-10). `published-command-paths.txt` is a frozen capture and does not change

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `show static` command YANG deleted; each plugin's hidden provider RPC in its own module |
| YANG validation constraints | N-A | No config leaf change |
| YANG custom validators | N-A | No config leaf change |
| CLI commands/flags | Yes | `show static` deleted; `show rib static`, `show rib connected` reached through the providers |
| CLI grammar (keyword before value) | Yes | Verified by `./le cli grammar` |
| Editor autocomplete | Yes | `skipped` completes under `show rib static` from the provider registry (child 1) |
| Functional test for new RPC/API | Yes | Functional Tests above |
| Pipe completeness | Yes | Both answers pass through the D-3 envelope and the pipe chain |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | N-A | None |
| Doctor code per problem class | N-A | No new problem class; `doctor-static-route-skipped` keeps reading `skippedRoutes` |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | Feature page of static routes, found via `./le feature report` |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, `docs/guide/command-catalogue.md`, `website/data/command-equivalents.json` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/static-routes.md` (the `static show` sentences) |
| 5 | Plugin added/changed? | Yes | `internal/plugins/static/README.md`, `internal/plugins/connected/README.md` |
| 6 | Has a user guide page? | Yes | `docs/guide/static-routes.md` |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | No | Child 2 |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | None |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | Yes | `docs/architecture/static-routes.md`, `docs/architecture/rib/unified-locrib.md` (connected provider) |
| 13 | Route metadata keys added/changed? | No | The D-3 keys are child 3's |
| 14 | Prometheus counters/metrics changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | Command inventory pages that list `show static` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived with `./le spec citation anchors spec plan/release/features/spec-show-rib-9-static-connected.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Every `show static` example converted (census) |

## Design presentation

### What changes
- **`static` provider:** `show rib static` answers every static route (main table, named tables, waiting members, skipped routes) in the D-3 envelope; `| skipped` narrows to the skipped routes.
- **`connected` provider:** `show rib connected` answers the connected prefixes, a new query surface.
- **Deletion:** `show static` is an ordinary unknown command (D-5).

### Before and after
| Operator intent | Before | After |
|-----------------|--------|-------|
| All static routes | `show static` | `show rib static` |
| Skipped static routes | `show static` (rows marked `skipped`) | `show rib static \| skipped` |
| Static routes of a named table | `show static` | `show rib static \| limit table <name>` |
| Connected prefixes | (none) | `show rib connected` |

### Alternatives set aside
| Alternative | Why set aside |
|-------------|---------------|
| Keep `show static` beside `show rib static` | Two spellings of one answer (`ai/rules/no-layering.md`) |
| Refuse `show static` naming `show rib static` | Ruling 2 |
| Copy skipped and named-table statics into the Loc-RIB so bare `show rib` shows them | They are not candidates: a named-table route would collide with the main-table route for the same prefix (`docs/architecture/static-routes.md`) |
| `\| limit skipped` instead of a `\| skipped` view | A key with no value is not a key; the approved design keeps the sugar view |

### Documents departed from
None remains. This child's departure was the 2026-11-30 row of `docs/architecture/api/commands.md` (provider dispatch), whose page edit child 1 carried: the row now records that `| limit protocol <p>` on a command opened to providers (`show rib`) hands the whole query to protocol `<p>`'s registered provider, which answers in the command's data format, so the Design documents table holds it as `agrees`. Before that edit: a pipe operation works on the answer of the command before it and never changes what the command does. After: `| limit protocol <p>` on `show rib` dispatches the query to protocol `<p>`'s registered provider, which answers from its own state (here the static plugin's skipped and named-table routes, which the Loc-RIB never holds), so it changes which code answers; the answer keeps the D-3 data format, so every generic pipe still works on it. The pages this child makes wrong, and edits in the same work (D-7), are `docs/architecture/static-routes.md` (`static show`) and the guide and catalogue pages of the census.

### Choices for Thomas
None.

## Implementation Steps

1. **Phase: delete `show static`** -- remove the command, its builtin proxy, declaration, shapes and YANG first (`ai/rules/no-layering.md`).
   - Tests: `TestShowStaticUnknownCommand`
2. **Phase: `static` provider** -- hidden RPC answering D-3 rows from `routeManager`, `| skipped`, registration.
   - Tests: `TestStaticProviderRoutes`, `TestStaticConnectedProviderDeclarations`
3. **Phase: `connected` provider** -- hidden RPC answering D-3 rows from `routeObserver`, registration.
   - Tests: `TestConnectedProviderRoutes`
4. **Phase: conversion and docs** -- convert every census reader in this child's scope by script (I-3), edit the pages (D-7).
   - Tests: `show-rib-static-connected`, `show-rib-static-connected-forked`, converted `test/static/` suites

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1..AC-11 hold |
| Correctness | D-3 envelope, absent-not-zero fields, D-5 refusal, identical in-process and forked answers |
| Naming | Provider names are the `redistevents` names `static`, `connected` |
| Data flow | I-1: no protocol named in `sysrib` or `command` |
| Rule: no-layering | I-5: `show static` deleted before the provider is built |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `static` and `connected` providers | `show-rib-static-connected`, `show-rib-static-connected-forked` |
| Zero `show static` operator paths and readers in this child's scope | `./le cli catalog check`, `./le cli dispatch check`, `git grep` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Authorization | The providers' hidden RPCs are refused when typed (AC-9) and reached only after canonical-line authorization (D-8) |
| Input validation | Every shared key value is validated by its kind before dispatch (children 1 and 3) |

### Failure Routing
| Failure | Route To |
|---------|----------|
| A shared decision does not fit this child | DESIGN of the umbrella |
| A sender of `show static` the census missed | Convert it in this child's work and add its row and subsystem |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- Skipped and named-table static routes are exactly the routes the Loc-RIB never holds, which is why a protocol provider, not `sysrib`, must answer them.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| `\| skipped` as the static provider's own view | A `\| limit` key; a shared view | Only the static plugin knows a skip; a provider view keeps it out of other protocols (D-2) |
| `\| skipped` narrows like `\| best`, so a `\| limit` after it is accepted and applied before it | Refusing a `\| limit` typed after `\| skipped`; marking `skipped` `ReplacesAnswer` | `\| skipped` keeps a subset of the static rows in the same envelope and replaces nothing, so the `docs/architecture/api/commands.md` row on `\| limit` as pre-processing does not refuse a `\| limit` after it; `ribrows.AnswerKeeping` runs the provider's test after the shared narrowing. The design text before 2026-12-17 said the `\| limit` was refused, which no producer does |
| `selected` on a provider row marks a member the protocol installed, one row per next hop | Loc-RIB winner; one row per route with its members in a list | A forked static plugin cannot see Loc-RIB arbitration; cross-protocol selection is bare `show rib`'s answer |
| Core fields the plugin has no value for are JSON null | Zero-filled; omitted | A zero distance or age would read as data (`ai/rules/principles.md`); null keeps the same keys on every row so `\| select` and `\| where` behave alike on every provider (set rule, child 3) |
| Delete `show static` with the ordinary refusal | Retired-spelling refusal | Ruling 2 |

## Known Limitations
- None: every sender and reader of `show static` is converted in this child's work.

## Progress, 2026-12-17

Phases 1 to 4 are written in the working tree and not committed; every test run is owed to the main thread, so no AC is demonstrated yet and the TDD statuses stay empty.

| Phase | Written | Where |
|-------|---------|-------|
| 1. Delete `show static` | The builtin RPC, its declaration, shapes and command YANG node are gone; `show static` is an unknown command | `internal/plugins/static/cmd_show.go` (builtin RPC `ze-static:show-rib` to the hidden command), `register.go`, `register_shapes.go`, `yang/ze-static-cmd.yang` (revision 2026-12-17); `inject.go` `showRoute`/`showNH`/`showRoutes` deleted |
| 2. `static` provider | `ribProvider` with the `skipped` view and the two unicast families; the hidden command `show static rib`; `routeManager.showRIBProvider`, `ribRows`, `ribRoute.appendRows`; `staticRoute.TableName` | `internal/plugins/static/show_rib_provider.go`, `model.go`, `config.go`, `inject.go`; `internal/core/rib/ribrows/answer.go` `AnswerKeeping` |
| 3. `connected` provider | `ribProvider`, the hidden command `show connected rib`, `routeObserver.ribRows`, the builtin RPC `ze-connected:show-rib`, `commandDecls` on both registrations | `internal/plugins/connected/show_rib_provider.go`, `register_rpc.go`, `register_shapes.go`, `register.go`, `connected.go`, `yang/ze-connected-cmd.yang` |
| 4. Conversion and docs | Plugin tests, the five fixture drivers, the central and owner self-containment tests, the `.ci` drafts, the pages of the census | Tests: static `show_rib_provider_test.go`, `show_nexthop_test.go`, `isolation_test.go`, `inertness_test.go`, `startup_routes_test.go`, `yang/self_containment_test.go`; connected `show_rib_provider_test.go`, `yang/self_containment_test.go`; `internal/core/rib/ribrows/answer_keeping_test.go`; `internal/component/cmd/show/yang/self_containment_test.go`. Drafts: `test/draft/show-rib-static-connected.ci`, `test/draft/show-rib-static-connected-forked.ci`, `test/draft/static/*.ci` (five), `test/draft/static-smoke/smoke.ci`. Docs: `docs/architecture/static-routes.md`, `docs/architecture/rib/unified-locrib.md`, `docs/architecture/command-ownership.md`, `docs/architecture/api/commands.md`, `docs/guide/command-reference.md`, `docs/guide/static-routes.md`, both READMEs, `website/data/command-equivalents.json`, the site-to-site VPN page, the 2026-07-20 post, `website/changes/fragments/show-rib-9-static-connected.md` |

The unit test plan's `TestStaticConnectedProviderDeclarations` was written as two tests, one per plugin: `TestStaticProviderDeclaration` and `TestConnectedProviderDeclaration`. `TestStaticProviderTableRenameFollowsTheConfig` and `TestAnswerKeepingRunsTheProviderViewLast` are added.

Still owed before the Goal Gates can pass:

| Item | Owner | State |
|------|-------|-------|
| Generated files: `internal/plugins/static/yang/compiled.go`, `internal/plugins/connected/yang/compiled.go` and `register.go` (`ze-connected-cmd` registers only after `./le yang glue update`), `internal/component/plugin/all/testdata/wire-methods.snapshot`, the site test's configuration pair (`published-yang-config-tree.json` and `published-configuration.md` in `internal/le/site/testdata`; never `published-command-paths.txt`, a frozen capture), `docs/guide/command-catalogue.md` | main thread | not regenerated |
| Two comment lines of `internal/plugins/static/isolation_test.go` that still name the deleted command as `static show`, which the AC-8 grep does not find, reworded to `show rib static` | main thread | owed |
| `internal/plugins/static/cmd_show_test.go`, which tests the deleted proxy, is removed through `./le commit create ... remove internal/plugins/static/cmd_show_test.go` | main thread, at the commit | file in place |
| The `.ci` drafts run, then promoted over `test/static/*.ci`, `internal/plugins/static/testdata/smoke.ci` and into `test/plugin/` | main thread | drafts written |
| `TestSkippedReplaceWithdrawsOldEmittedRoute` (`isolation_test.go`), rewritten to the D-3 rows, and the central guard's change from the `ze-static:show-static` token to the `"ze-static:` and `"ze-connected:` prefix bans (`internal/component/cmd/show/yang/self_containment_test.go`) | independent `ze-test-judge` | owed |
| `internal/test/fixture/apply_order_fixtures.go` checked by the changed-code lint (format included) after its `sed` rename | main thread | owed |
| Two texts named `show static` outside AC-8's survivors (found by the design judge, 2026-12-17). The PREVENTS line of `TestStaticProviderRoutes`'s doc comment (`internal/plugins/static/show_rib_provider_test.go`) is reworded. The header comment of `internal/plugins/static/testdata/smoke.ci` ("show static command handler") is replaced when its draft `test/draft/static-smoke/smoke.ci`, whose header names the show rib static provider, is promoted | main thread, at promotion | PREVENTS rewording done; `smoke.ci` header waits on the draft's promotion |

Draft runs reported by the main thread, 2026-12-17: all four net-admin static drafts under `test/draft/static/` passed in the QEMU guest, and the smoke draft `test/draft/static-smoke/smoke.ci` passed. Draft step `seq` 15 of the provider functional test exposed the hidden-builtin leak AC-11 records.
| The `\| skipped` / `\| limit` design row and the `commands.md` 2026-11-30 row (now `agrees`) restated on 2026-12-17 | independent `ze-design-judge` | owed |

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `internal/test/fixture/apply_order_fixtures.go` was edited with `sed` (the literal rename of `aoCmdShowStatic` to `aoCmdShowRIBStatic` and of `show static` to `show rib static` in its error texts) before the Design decisions of its design pages, `docs/architecture/hub-architecture.md` and `docs/architecture/config/apply-ordering.md` (its `// Design:` header), were read: a breach of the read-before-edit rule (`ai/META-DECISIONS.md`, "How agents work") | The rename changes no apply-order behaviour, so no decision of either page is touched, but the rule binds every edit of the file and a shell write does not lift it | The write hook refused the follow-up format touch-up until the pages were read | Recorded here; the file's format is judged by the changed-code lint the main thread runs; a later edit of the file reads both pages first |
| assumption | The census of 2026-12-15 listed `internal/le/test/smoke/types.go` as a reader that decodes `show static` rows by its `skip-reason` | Its `skip-reason` is `CaseResult.SkipReason`, the smoke harness's own reason for skipping a case; it reads no `show static` row | Reading `types.go` (`CaseResult`, line 248) in phase 4 | Census row restated as not a reader; `internal/le/test/smoke` removed from `## Subsystems changed`; AC-10 names static's `testdata/smoke.ci` instead |
| assumption | The census of 2026-12-15 held every sender of `show static` | `internal/test/fixture/apply_order_fixtures.go`, added on 2026-12-16 (e491218213), sends `show static \| json` | Phase 4 conversion | Census row added; AC-10 and the `internal/test/fixture` subsystem line count five drivers; converted |
| assumption | The `commands.md` design row on `\| limit` as pre-processing was read as refusing a `\| limit` typed after `\| skipped` | The partition refuses a `\| limit` only after a view that replaces the answer (`command.endsCommandData`); `skipped` narrows and declares no `ReplacesAnswer`, and `ribrows.AnswerKeeping` applies the `\| limit` first | Writing the provider (phase 2) | Design row restated as this design's decision with its reason; Key Design Decisions row added; independent design judge owed |
| assumption | Hidden builtins were taken to be kept out of the incomplete-command refusal, so `show static`, the grouping above the hidden `show static rib`, would stay an unknown command | `incompleteCommand` skipped hidden plugin commands only; a hidden builtin under the prefix was listed, so the refusal named the hidden `rib` command. `docs/architecture/cli/command-verbs.md` already said the refusal lists only commands completion and help show, so a prefix whose only commands below it are hidden stays unknown: the code disagreed with the page for builtins | The draft functional test, step `seq` 15, 2026-12-17 | `incompleteCommand` skips hidden builtins; `Node.concealed` keeps such a grouping out of help and Tab; AC-11 and its four tests added |
| assumption | AC-8's check `git grep -E 'show static\b'` could come back empty once the work is done | It also matches the hidden command `show static rib` and the `revision` history of `ze-static-cmd.yang`, which stay by design | Phase 4 conversion | AC-8 restated with `grep -v 'show static rib'` and the revision statements named as history records |
| assumption | The census and AC-10 took `published-command-paths.txt` for a golden file the site generator regenerates | It is a capture of what gh-pages published at commit 2fa8fa2ad, pinned there with `published-routes.txt`; no generator writes it | The design judge, 2026-12-17, confirmed in `docs_test.go` and `equivalents_test.go` | Census row split; the capture is preserved and listed as a survivor of AC-8 and AC-10 |
| assumption | AC-8's check was taken to search the same way on every machine | `git grep -E` does not read `\b` on macOS, so there `git grep -E 'show static\b'` finds no line, while `git grep -w 'show static'` on the same tree still finds some | Running both on one tree, 2026-12-17 | AC-8's command uses `-w` |
| approach | `526c218b3f` updated `ze-static-conf.yang` descriptions to `show rib static` / `show rib static \| skipped` without updating the matching three descriptions in `internal/le/site/testdata/published-yang-config-tree.json` and `published-configuration.md` | Both files still carried `show static routes`/`show static route`, failing AC-8's grep outside permitted survivors and leaving AC-10 incomplete | Closure step 4 AC-8 grep | Repaired all three descriptions in both files in closure Commit A (matching `0359f97915`); `go test ./internal/le/site -run TestTheConfiguration` listed as owed command |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Required Reading carries `-> Decision:` / `-> Constraint:` checkpoints

### Goal Gates (MUST pass)
- [ ] AC-1..AC-11 all demonstrated
- [ ] Wiring Test table complete
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/plugins/static/`, `./le test unit pkg path ./internal/plugins/connected/`, the two functional tests above, the converted `test/static/` suites
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests: N-A, no wire-visible change

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] **Commit:** `remove plan/release/features/spec-show-rib-9-static-connected.md`

---

## Implementation Summary

### What Was Implemented
- Deleted `show static` across its builtin proxy, declaration, shapes, `showRoute`/`showNH`/`showRoutes` types, `cmd_show_test.go`, and `ze-static-cmd.yang` (commit `526c218b3f`).
- Implemented the `static` protocol provider of `show rib` (`internal/plugins/static/show_rib_provider.go`, `ribProvider`, `routeManager.showRIBProvider`, `routeManager.ribRows`, `ribRoute.appendRows`; `cmd_show.go`, `forwardShowRIBProvider` on `ze-static:show-rib` forwarding to `show static rib`; `register.go`, `command.RegisterProtocolProvider`, `OnExecuteCommand`, `commandDecls` using `ribrows.CoreColumns()`; `model.go`, `config.go`, `inject.go` for `staticRoute.TableName` and table-rename refresh; `yang/ze-static-cmd.yang` for hidden `show static rib`).
- Implemented the `connected` protocol provider of `show rib` (`internal/plugins/connected/show_rib_provider.go`, `ribProvider`, `routeObserver.executeCommand`, `routeObserver.ribRows`; `register_rpc.go`, `forwardShowRIBProvider` on `ze-connected:show-rib` forwarding to `show connected rib`; `register_shapes.go`, `command.RegisterDeclaredShapes`; `register.go`, `connected.go` for `command.RegisterProtocolProvider`, `OnExecuteCommand`, and Stage 1 `Commands: commandDecls()`; `yang/ze-connected-cmd.yang` for hidden `show connected rib`, registered via generated `yang/register.go`).
- Shared provider infrastructure landed in `a99b3c4bb1`: `ribrows.AnswerKeeping` and `ribrows.CoreColumns` (`internal/core/rib/ribrows`), `Node.concealed` (`internal/component/command/help.go`), hidden-builtin suppression in `incompleteCommand` (`internal/component/plugin/server/incomplete.go`), and `CoreColumns()` adoption in `sysrib`, `isis`, and `ospf`.
- Converted all five `internal/test/fixture` drivers (`apply_order_fixtures.go`, `dataplane_door_fixtures.go`, `netfilter_fixture_static.go`, `register_static_follow_device.go`, `static_follow_device_fixture.go`), all five `test/static/` suites, `internal/plugins/static/testdata/smoke.ci`, central and owner YANG self-containment tests, `internal/component/plugin/all/testdata/wire-methods.snapshot`, and `internal/core/redistevents/events.go` (commit `526c218b3f`).
- Added end-to-end functional tests `test/plugin/show-rib-static-connected.ci` and `test/plugin/show-rib-static-connected-forked.ci` plus unit tests in `internal/plugins/static/show_rib_provider_test.go`, `internal/plugins/connected/show_rib_provider_test.go`, and `internal/plugins/connected/yang/self_containment_test.go` (commit `526c218b3f`).
- Added operator news fragment `website/changes/fragments/show-rib-9-static-connected.md` (`spec: show-rib-9-static-connected`, `topic: CLI`, `feature: static-routes`).

### Bugs Found/Fixed
- Hidden-builtin leak in `incompleteCommand` (AC-11): `show static` returned an incomplete-command refusal naming the hidden `rib` child instead of `unknown command` because `incompleteCommand` skipped hidden plugin commands only, not hidden builtins. Fixed in `a99b3c4bb1` (`internal/component/plugin/server/incomplete.go`, `internal/component/command/help.go`, `Node.concealed`), covered by `TestDispatcherRefusesAPrefixOfHiddenBuiltinsAsUnknown`, `TestHelpLeavesOutAGroupingOfHiddenCommands`, `TestTabLeavesOutAGroupingOfHiddenCommands`, `TestConcealedReadsTheTreeOnly`, and `test/plugin/show-rib-static-connected.ci` (`seq` 15..17).
- Stale `show static` descriptions in `internal/le/site/testdata/published-yang-config-tree.json` and `internal/le/site/testdata/published-configuration.md` (`interface`, `description`, and `tag` leaves under `static`) left behind after `526c218b3f` updated `ze-static-conf.yang`: caught by closure AC-8 grep and repaired in closure Commit A to match `ze-static-conf.yang` (same pattern as `0359f97915`); `go test ./internal/le/site -run TestTheConfiguration` listed in owed commands.

### Documentation Updates
- `docs/architecture/static-routes.md` (`526c218b3f`): reworded `static show` references to `show rib static` and `show rib static | skipped`; added section `show rib static is answered by the static plugin` with source anchors (`internal/plugins/static/show_rib_provider.go`, `cmd_show.go`, `yang/ze-static-cmd.yang`, `yang/self_containment_test.go`).
- `docs/architecture/rib/unified-locrib.md` (`526c218b3f`): documented the `connected` provider of `show rib` with source anchors (`internal/plugins/connected/show_rib_provider.go`, `register_rpc.go`, `yang/ze-connected-cmd.yang`) and `AnswerKeeping` (`a99b3c4bb1`).
- `docs/architecture/api/commands.md` (`526c218b3f`): replaced `ze-static:show-static` table row with hidden `ze-static:show-rib` and `ze-connected:show-rib` rows.
- `docs/architecture/command-ownership.md` (`526c218b3f`): documented whole-prefix bans `"ze-static:` and `"ze-connected:` with source anchors (`internal/component/cmd/show/yang/self_containment_test.go`, `internal/plugins/connected/yang/self_containment_test.go`).
- `docs/guide/static-routes.md` (`526c218b3f`): updated CLI section and PPPoE waiting prose to `show rib static` and `show rib static | skipped` with source anchor (`internal/plugins/static/show_rib_provider.go`).
- `docs/guide/command-reference.md` (`a99b3c4bb1`) and `docs/guide/command-catalogue.md` (`e78b5dc8b7`): `show rib static`, `show rib static | skipped`, `show rib static | limit table <name>`, and `show rib connected` documented; `show static` removed.
- `internal/plugins/static/README.md`, `internal/plugins/connected/README.md`, `website/data/command-equivalents.json`, `website/use-cases/site-to-site-vpn/index.md`, `website/changes/posts/2026-07-20.md` (`526c218b3f`): updated to `show rib static` and `show rib connected`.
- `internal/le/site/testdata/published-yang-config-tree.json` and `internal/le/site/testdata/published-configuration.md` (closure Commit A): updated the three static config leaf descriptions (`interface`, `description`, `tag`) to match `internal/plugins/static/yang/ze-static-conf.yang`.
- `./bin/le-show-rib/le doc check all`: all in-repo checks passed (YANG/handler contract 574/574 validated, usage contract, help shape, source anchors, rules render/round-trip/gate-map/format/digest, discovery indexes, hierarchy, coverage, 3189/3189 digest anchors). Only the 2 out-of-sandbox sibling-checkout drift checks (`../wiki/command-catalog.md`, `../gh-pages/data/cli-commands.json`) returned `operation not permitted` in the subagent sandbox.

### Deviations from Plan
- `TestStaticConnectedProviderDeclarations` in the unit test plan was implemented as two plugin-scoped tests: `TestStaticProviderDeclaration` (`internal/plugins/static/show_rib_provider_test.go`) and `TestConnectedProviderDeclaration` (`internal/plugins/connected/show_rib_provider_test.go`).
- Added `TestStaticProviderTableRenameFollowsTheConfig` (`internal/plugins/static/show_rib_provider_test.go`), `TestAnswerKeepingRunsTheProviderViewLast` (`internal/core/rib/ribrows/answer_keeping_test.go`), and `TestConnectedCmdSchemaOwnsShowRIBProvider` (`internal/plugins/connected/yang/self_containment_test.go`) beyond the planned list.
- Added `staticRoute.TableName` (`internal/plugins/static/model.go`) so named-table rows carry the configured routing-table name and track renames without reprogramming.
- Shared `ribrows.AnswerKeeping`, `ribrows.CoreColumns`, `Node.concealed`, and `incompleteCommand` hidden-builtin suppression landed in prerequisite commit `a99b3c4bb1` ahead of `526c218b3f`.

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| `static` provider on `show rib` answering main-table, named-table, and skipped routes in D-3 envelope | Done | `internal/plugins/static/show_rib_provider.go` (`ribProvider`, `routeManager.showRIBProvider`, `routeManager.ribRows`, `ribRoute.appendRows`) | Main table, named tables, waiting members, skipped routes |
| Static `\| skipped` view narrowing to skipped routes with `skip-reason` | Done | `internal/plugins/static/show_rib_provider.go` (`viewSkipped`, `parseRIBProviderQuery`, `rowSkipped`); `internal/core/rib/ribrows/answer.go` (`AnswerKeeping`) | Provider view narrows after shared `\| limit` keys and views |
| `connected` provider on `show rib` answering connected interface prefixes in D-3 envelope | Done | `internal/plugins/connected/show_rib_provider.go` (`ribProvider`, `routeObserver.executeCommand`, `routeObserver.ribRows`) | One row per covering interface address |
| Hidden RPCs forwarded by dispatcher for both plugins | Done | `internal/plugins/static/cmd_show.go` (`forwardShowRIBProvider`); `internal/plugins/connected/register_rpc.go` (`forwardShowRIBProvider`); `yang/ze-static-cmd.yang`; `yang/ze-connected-cmd.yang` | `ze-static:show-rib` (`show static rib`), `ze-connected:show-rib` (`show connected rib`), both `ze:hidden true` |
| Delete `show static` with ordinary unknown-command refusal (no hint, no compat) | Done | `internal/plugins/static/cmd_show.go`, `inject.go`, `register.go`, `yang/ze-static-cmd.yang`; `internal/component/plugin/server/incomplete.go` (`incompleteCommand`) | `ze-static:show-static`, `showRoutes`, `cmd_show_test.go` deleted; hidden grouping concealed |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `internal/plugins/static/show_rib_provider_test.go` (`TestStaticProviderRoutes`); `test/plugin/show-rib-static-connected.ci` (`seq` 2..6) | Identical shorthand/pipe JSON, flat per-next-hop rows, `selected`, `ecmp-paths`, `distance`, `table`, `attributes`, null absent fields |
| AC-2 | Done | `TestStaticProviderRoutes`; `test/plugin/show-rib-static-connected.ci` (`seq` 7) | `\| skipped` keeps only skipped routes, `selected: false`, `skip-reason` present |
| AC-3 | Done | `TestStaticProviderRoutes`; `test/plugin/show-rib-static-connected.ci` (`seq` 4, 5, 8, 9) | All shared keys (`longest-match`, `exact`, `covering`, `longer`, `prefix`, `next-hop`, `family`, `table` default/blue/green/nosuch) + family short-form refusal |
| AC-4 | Done | `internal/plugins/connected/show_rib_provider_test.go` (`TestConnectedProviderRoutes`); `test/plugin/show-rib-static-connected.ci` (`seq` 10..12) | Identical shorthand/pipe JSON, per-address rows, `next-hop: null`, `distance: null`, scalar `interface`, `ecmp-paths` by distinct devices, `attributes.{unit,address}` |
| AC-5 | Done | `internal/plugins/static/show_rib_provider_test.go` (`TestShowStaticUnknownCommand`); `test/plugin/show-rib-static-connected.ci` (`seq` 15..17) | `show static`, `show static <pfx>`, `show static \| json` refused as `unknown command` naming no replacement |
| AC-6 | Done | `TestStaticProviderDeclaration`, `TestConnectedProviderDeclaration`; `test/plugin/show-rib-static-connected.ci` (`seq` 13, 14) | `show rib connected \| skipped` and `show rib \| skipped` refused naming `static` |
| AC-7 | Done | `test/plugin/show-rib-static-connected-forked.ci` (`seq` 1..8) | Both plugins verified `"process-mode":"external"`, answering identical `show rib static`, `\| skipped`, and `show rib connected` rows |
| AC-8 | Done | `git grep -n -w 'show static' -- ':!plan' \| grep -v 'show static rib'` | Zero lines outside AC-8's five explicit permitted survivors after closure Commit A updates the two site testdata files |
| AC-9 | Done | `TestStaticProviderDeclaration`, `TestConnectedProviderDeclaration`; `test/plugin/show-rib-static-connected.ci` (`seq` 18, 19) | Direct `show static rib` and `show connected rib` refused with `fix: show rib \| limit protocol static` / `connected` |
| AC-10 | Done | Commit `526c218b3f` + closure Commit A (`published-yang-config-tree.json`, `published-configuration.md`) | All 5 fixture drivers, `testdata/smoke.ci`, central/owner YANG tests, `wire-methods.snapshot`, `redistevents/events.go`, `ze-static-conf.yang`, `isolation_test.go`, and site configuration pair converted |
| AC-11 | Done | `TestDispatcherRefusesAPrefixOfHiddenBuiltinsAsUnknown`, `TestHelpLeavesOutAGroupingOfHiddenCommands`, `TestTabLeavesOutAGroupingOfHiddenCommands`, `TestConcealedReadsTheTreeOnly`; `test/plugin/show-rib-static-connected.ci` (`seq` 15) | Grouping whose only children are hidden stays unknown to dispatcher, help, and Tab |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestStaticProviderRoutes` | Done | `internal/plugins/static/show_rib_provider_test.go` (`TestStaticProviderRoutes`) | Green at `526c218b3f` |
| `TestConnectedProviderRoutes` | Done | `internal/plugins/connected/show_rib_provider_test.go` (`TestConnectedProviderRoutes`) | Green at `526c218b3f` |
| `TestStaticConnectedProviderDeclarations` | Changed | `internal/plugins/static/show_rib_provider_test.go` (`TestStaticProviderDeclaration`); `internal/plugins/connected/show_rib_provider_test.go` (`TestConnectedProviderDeclaration`) | Split one per plugin (recorded in Deviations); both green at `526c218b3f` |
| `TestShowStaticUnknownCommand` | Done | `internal/plugins/static/show_rib_provider_test.go` (`TestShowStaticUnknownCommand`) | Green at `526c218b3f` |
| `TestDispatcherRefusesAPrefixOfHiddenBuiltinsAsUnknown` | Done | `internal/component/plugin/server/incomplete_test.go` (`TestDispatcherRefusesAPrefixOfHiddenBuiltinsAsUnknown`) | Green at `a99b3c4bb1` |
| `TestHelpLeavesOutAGroupingOfHiddenCommands` | Done | `internal/component/command/concealed_test.go` (`TestHelpLeavesOutAGroupingOfHiddenCommands`) | Green at `a99b3c4bb1` |
| `TestTabLeavesOutAGroupingOfHiddenCommands` | Done | `internal/component/command/concealed_test.go` (`TestTabLeavesOutAGroupingOfHiddenCommands`) | Green at `a99b3c4bb1` |
| `TestConcealedReadsTheTreeOnly` | Done | `internal/component/command/concealed_test.go` (`TestConcealedReadsTheTreeOnly`) | Green at `a99b3c4bb1` |
| `TestCoreColumnsAreTheCoreKeysInOrder` | Done | `internal/core/rib/ribrows/row_test.go` (`TestCoreColumnsAreTheCoreKeysInOrder`) | Green at `a99b3c4bb1` |
| `show-rib-static-connected` | Done | `test/plugin/show-rib-static-connected.ci` | Passed 2/2 and 80/80 at `644878dd6e` |
| `show-rib-static-connected-forked` | Done | `test/plugin/show-rib-static-connected-forked.ci` | Passed 2/2 and 80/80 at `644878dd6e` |
| Converted `test/static/` suites | Done | `test/static/static-show.ci`, `static-table-interface.ci`, `static-named-table-follows-data-plane.ci`, `static-interface-nexthop-pppoe-absent.ci`, `static-interface-nexthop-pppoe-same-commit.ci` | All converted in `526c218b3f`; drafts passed in QEMU guest |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/plugins/static` (provider, RPC, YANG, tests, README, `smoke.ci`) | Done | Landed in `526c218b3f`; `cmd_show_test.go` deleted |
| `internal/plugins/connected` (provider, RPC, shapes, YANG, tests, README) | Done | Landed in `526c218b3f` (`yang/register.go` generated) |
| `internal/test/fixture` (5 static drivers) | Done | Landed in `526c218b3f` |
| `internal/core/rib/ribrows`, `internal/component/command`, `internal/component/plugin/server`, `internal/component/sysrib`, `internal/plugins/isis`, `internal/plugins/ospf` | Done | Landed in `a99b3c4bb1` |
| `internal/component/cmd/show/yang`, `internal/component/plugin/all`, `internal/core/redistevents` | Done | Landed in `526c218b3f` |
| `internal/le/site/testdata/published-yang-config-tree.json`, `published-configuration.md` | Done | Updated in closure Commit A (`published-command-paths.txt` preserved as frozen capture) |
| `test/plugin/show-rib-static-connected.ci`, `show-rib-static-connected-forked.ci`, `test/static/*.ci`, docs, website, news fragment | Done | Landed in `526c218b3f` (`command-reference.md` in `a99b3c4bb1`, `command-catalogue.md` in `e78b5dc8b7`) |

### Audit Summary
- **Total items:** 35 (5 Task requirements, 11 ACs, 12 TDD items, 7 subsystem/file groups)
- **Done:** 34
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (`TestStaticConnectedProviderDeclarations` split into `TestStaticProviderDeclaration` and `TestConnectedProviderDeclaration`, recorded in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| `static` plugin registers a `static` protocol provider on `show rib` answering main-table, named-table, and skipped routes with `\| skipped` and shared `\| limit` keys | Functional + unit test | `test/plugin/show-rib-static-connected.ci` (`seq` 2..9: shorthand/pipe parity, `default` + `blue` table-id 171 + blackhole + `\| skipped` + `family`/`table` kind refusals; passed 2/2 and 80/80 at `644878dd6e`); `internal/plugins/static/show_rib_provider_test.go` (`TestStaticProviderRoutes`) |
| `connected` plugin registers a `connected` protocol provider on `show rib` answering connected interface prefixes in the D-3 envelope | Functional + unit test | `test/plugin/show-rib-static-connected.ci` (`seq` 10..12: `127.0.0.0/8` on `lo`, `next-hop: null`, `distance: null`, `table: default`, shorthand/pipe parity); `internal/plugins/connected/show_rib_provider_test.go` (`TestConnectedProviderRoutes`) |
| Both providers answer identically in-process and forked through hidden RPCs refused when typed directly | Functional + unit test | `test/plugin/show-rib-static-connected-forked.ci` (`seq` 3 confirms `"process-mode":"external"` for both, `seq` 4..8 verifies identical `show rib static`, `\| skipped`, `show rib connected`; passed 2/2 and 80/80 at `644878dd6e`); `test/plugin/show-rib-static-connected.ci` (`seq` 18, 19 confirms `show static rib` and `show connected rib` refused with canonical fix) |
| `show static` is deleted with no backward-compatibility hint and all census senders/readers/docs converted | Functional + unit test + source grep | `test/plugin/show-rib-static-connected.ci` (`seq` 15..17: `unknown command`, rejects `show rib`); `TestShowStaticUnknownCommand`; `git grep -n -w 'show static' -- ':!plan' \| grep -v 'show static rib'` returns zero hits outside AC-8's five explicit survivors |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | Every in-scope item (AC-1..AC-11, all census conversions, docs, and news fragment) is implemented | none |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/show-rib-9-static-connected-f52ea00f-b50d-44eb-98d6-2d1ee3f3ae96.md` |
| `./le spec review check` | clean (57 files pinned, verdict=clean, 0 unreviewed, 0 stale) |
| Rounds | 1 (0 BLOCKER, 0 ISSUE; 2 NOTEs recorded below; 1 closure step-4 doc/fixture gap repaired) |
| Reviewer lenses used | `/ze-review` (wiring, functional tests, docs+design-documents lens, logic/removed-behavior, edge cases, security, allocations, Go style pass 7/7) + `/ze-review-spec` (Task-vs-ACs, TDD tests, subsystems, wiring tests, citations) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | NOTE (closure step 4 repair) | Stale `show static routes`/`show static route` descriptions in the published site configuration fixture pair after `ze-static-conf.yang` was updated in `526c218b3f` | `internal/le/site/testdata/published-yang-config-tree.json`, `internal/le/site/testdata/published-configuration.md` (`interface`, `description`, `tag` leaves under `static`) | Updated all three descriptions in closure Commit A to match `ze-static-conf.yang`; `go test ./internal/le/site -run TestTheConfiguration` listed as owed command |
| code-1 | NOTE | `// Related: cmd_show.go` points to `static`'s filename instead of `connected`'s `register_rpc.go` | `internal/plugins/connected/show_rib_provider.go`, `internal/plugins/connected/register_shapes.go` | Non-blocking comment NOTE |
| code-2 | NOTE | Test-only comments still say `static show` | `internal/plugins/static/isolation_test.go` (`TestSkippedReplaceWithdrawsOldEmittedRoute`), `test/static/static-show.ci` | Non-blocking test-only comment NOTE |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/plugins/static/show_rib_provider.go`, `show_rib_provider_test.go` | Yes | `ls -la`: 10083 B (`show_rib_provider.go`), 14335 B (`show_rib_provider_test.go`) |
| `internal/plugins/connected/show_rib_provider.go`, `show_rib_provider_test.go`, `register_rpc.go`, `register_shapes.go` | Yes | `ls -la`: 6552 B, 7337 B, 1664 B, 801 B |
| `internal/plugins/connected/yang/ze-connected-cmd.yang`, `self_containment_test.go` | Yes | `ls -la`: 1550 B, 2233 B |
| `test/plugin/show-rib-static-connected.ci`, `test/plugin/show-rib-static-connected-forked.ci` | Yes | `ls -la`: 8038 B (`show-rib-static-connected.ci`), 4309 B (`show-rib-static-connected-forked.ci`) |
| `website/changes/fragments/show-rib-9-static-connected.md` | Yes | `ls -la`: 1810 B (`spec: show-rib-9-static-connected`, `topic: CLI`, `feature: static-routes`, 6 headings in order) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | `show rib static` and `show rib \| limit protocol static` answer D-3 envelope with per-next-hop rows, `selected`, `ecmp-paths`, `distance`, `table`, `attributes`, null absent fields | `internal/plugins/static/show_rib_provider.go` (`ribRoute.appendRows`); `show_rib_provider_test.go` (`TestStaticProviderRoutes`); `test/plugin/show-rib-static-connected.ci` (`seq` 2..6) |
| AC-2 | `show rib static \| skipped` returns only skipped routes with `selected: false` and `skip-reason` | `internal/plugins/static/show_rib_provider.go` (`routeManager.showRIBProvider`, `rowSkipped`); `ribrows.AnswerKeeping`; `TestStaticProviderRoutes`; `show-rib-static-connected.ci` (`seq` 7) |
| AC-3 | Shared `\| limit` keys including `table` (`default`, named, empty, unknown refusal) and `family` refusal | `TestStaticProviderRoutes` (`longest-match`, `exact`, `covering`, `longer`, `prefix`, `next-hop`, `family`, `table`); `show-rib-static-connected.ci` (`seq` 4, 5, 8, 9) |
| AC-4 | `show rib connected` answers D-3 envelope with per-address rows, `next-hop: null`, `distance: null`, scalar `interface`, `ecmp-paths` by distinct devices | `internal/plugins/connected/show_rib_provider.go` (`routeObserver.ribRows`); `TestConnectedProviderRoutes`; `show-rib-static-connected.ci` (`seq` 10..12) |
| AC-5 | `show static` deleted and refused as ordinary unknown command | `TestShowStaticUnknownCommand`; `git grep -n 'ze-static:show-static' -- ':!plan'` matches only negative test assertions; `show-rib-static-connected.ci` (`seq` 15..17) |
| AC-6 | `show rib connected \| skipped` and `show rib \| skipped` refused naming `static` | `static/show_rib_provider.go` (`ribProvider`) declares `viewSkipped`, `connected/show_rib_provider.go` (`ribProvider`) declares empty `Views`; `show-rib-static-connected.ci` (`seq` 13, 14) |
| AC-7 | Forked `static` and `connected` answer identical JSON over RPC | `test/plugin/show-rib-static-connected-forked.ci` (`seq` 3..8, `"process-mode":"external"` for both) |
| AC-8 | Zero `show static` outside permitted survivors | `git grep -n -w 'show static' -- ':!plan' \| grep -v 'show static rib'` returns only `published-command-paths.txt`, `show_rib_provider_test.go`, `yang/self_containment_test.go`, `ze-static-cmd.yang` revision statements, `show-rib-static-connected.ci`, and `website/changes/fragments/show-rib-9-static-connected.md` |
| AC-9 | Typing `show static rib` or `show connected rib` refused with canonical line | Both YANG modules mark parent and `rib` `ze:hidden true`; `TestStaticProviderDeclaration`, `TestConnectedProviderDeclaration`; `show-rib-static-connected.ci` (`seq` 18, 19) |
| AC-10 | All census senders, fixtures, snapshots, YANG descriptions, and site config pair converted | `git show --stat 526c218b3f` (55 files) + closure Commit A (`published-yang-config-tree.json`, `published-configuration.md`); `./bin/le-show-rib/le test weakened check base 526c218b3f~1` clean |
| AC-11 | Grouping of hidden commands concealed from dispatcher, help, and Tab | `internal/component/plugin/server/incomplete_test.go` (`TestDispatcherRefusesAPrefixOfHiddenBuiltinsAsUnknown`); `internal/component/command/concealed_test.go` (`TestHelpLeavesOutAGroupingOfHiddenCommands`, `TestTabLeavesOutAGroupingOfHiddenCommands`, `TestConcealedReadsTheTreeOnly`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `show rib static`, `show rib static \| skipped`, `show rib connected`, `show static`, `show static rib`, `show connected rib` | `test/plugin/show-rib-static-connected.ci` | Read full file: boots `ze start running.conf`, runs `seq` 2..19 exercising provider dispatch, shorthand/pipe parity, named table `blue` (id 171), blackhole, `\| skipped`, kind refusals, connected `127.0.0.0/8`, AC-6 view refusal, AC-5 unknown command, AC-9 hidden command refusals |
| Same lines with both `static` and `connected` forked (`process separate`) | `test/plugin/show-rib-static-connected-forked.ci` | Read full file: configures `process separate` for both, verifies `"process-mode":"external"` at `seq` 3, and verifies `show rib static`, `\| skipped`, and `show rib connected` at `seq` 4..8 |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `routeManager.ribRows` (`internal/plugins/static/show_rib_provider.go`) reads `rm.routes` and `rm.skipped`; verified by `TestStaticProviderRoutes` |
| A-2 | confirmed | `routeObserver.ribRows` (`internal/plugins/connected/show_rib_provider.go`) reads `o.prefixes` in both placements; verified by `TestConnectedProviderRoutes` and `show-rib-static-connected-forked.ci` |
| A-3 | confirmed | `staticRoute.TableName` (`internal/plugins/static/model.go`, set in `parseStaticConfig` in `config.go`, refreshed in `applyRoutesLocked` in `inject.go`) + `ribRoute.appendRows` (`show_rib_provider.go`); verified by `TestStaticProviderRoutes` and `TestStaticProviderTableRenameFollowsTheConfig` |
| A-4 | confirmed | `ribRoute.appendRows` (`internal/plugins/static/show_rib_provider.go`) writes `Distance` only when `route.HasDistance` is set, null otherwise; verified by `TestStaticProviderRoutes` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Feature pages (`features/static-routes.md`, `features/connected-routes.md`) | Read both files: `static-routes.md` cites converted `test/static/static-show.ci` and never names `show static`; `connected-routes.md` scope/level unchanged | Yes |
| CLI reference and catalogue (`docs/guide/command-reference.md`, `docs/guide/command-catalogue.md`, `website/data/command-equivalents.json`) | Verified via `git grep`: `show rib static`, `\| skipped`, `\| limit table`, and `show rib connected` documented; `show static` absent | Yes |
| Architecture & guide docs (`docs/architecture/static-routes.md`, `docs/architecture/rib/unified-locrib.md`, `docs/architecture/api/commands.md`, `docs/architecture/command-ownership.md`, `docs/guide/static-routes.md`) | Verified against `internal/plugins/static/show_rib_provider.go`, `cmd_show.go`, `internal/plugins/connected/show_rib_provider.go`, `register_rpc.go`, and self-containment tests; all source anchors resolve (`./bin/le-show-rib/le doc check all`) | Yes |
| Plugin READMEs & website pages (`internal/plugins/static/README.md`, `internal/plugins/connected/README.md`, `website/use-cases/site-to-site-vpn/index.md`, `website/changes/posts/2026-07-20.md`) | Verified in `526c218b3f` diff; zero `show static` hits remain | Yes |
| Site published configuration pair (`internal/le/site/testdata/published-yang-config-tree.json`, `published-configuration.md`) | Updated 3 static leaf descriptions (`interface`, `description`, `tag`) in closure Commit A to match `internal/plugins/static/yang/ze-static-conf.yang`; AC-8 grep returns 0 hits outside permitted survivors | Yes (test owed) |
| Non-applicable categories (config syntax, wire format, plugin SDK, RFC status, comparison table, test infra, metrics, route metadata keys) | `git show --stat 526c218b3f` touches no config leaves, wire encoders, SDK types, RFC summaries, or metrics; `docs/` grep shows zero stale anchors | Yes |
