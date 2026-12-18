# Spec: show-rib-6-bmp

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P2 |
| Subsystem | bmp |
| Release reason | Rationalising the CLI command tree (one command per subject, old spellings deleted, such as the unified `show rib`) is release work filed under `plan/release/`: the commands that ship in the first release are the ones Ze then supports, so the tree is settled before it ships (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec planning"; Thomas 2026-12-14, transcribed: "This work is a rationalisation before release so that we can make sure it is all support the cli once released") |
| RFC gaps | - |
| Depends | `spec-show-rib-3-sysrib` (which runs after `spec-show-rib-1-command-providers` and `spec-show-rib-2-plugin-declaration`): the provider registry, the Stage 1 declaration, provider forwarding, the shared `show rib` keys and views, and the envelope rules E-1..E-5 this child's rows follow. `spec-show-rib-5-bgp-rib`: the BMP routes live in `bgp-rib`'s `bmp` protocol namespace, so this child's provider answers through `bgp-rib`'s plugin command `request bgp rib query-routes`, and the D-3 row is produced there (A-1). Lands in the one implementation commit of `spec-show-rib-4-bgp-commands`, `spec-show-rib-5-bgp-rib`, `spec-show-rib-11-bgp-received`, `spec-show-rib-12-bgp-product-senders`, `spec-show-rib-13-bgp-tooling-senders` and `spec-show-rib-14-bgp-example-rename` (D-1). Not `spec-cli-retired-command-hint`: Thomas (2026-12-14, transcribed): "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move" |
| Phase | 4 of 4 (closure ready) |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Split from | `spec-show-rib-every-protocol` |
| Updated | 2026-12-18 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Child 6 of the `show-rib` spec set (umbrella `plan/release/features/spec-show-rib-0-umbrella.md`; original `spec-show-rib-every-protocol`, design approved by Thomas on 2026-12-13). Today the only path to the routes BMP sessions report is BGP's command, `show bgp rib | limit protocol bmp` (and `show bmp | rib`, which relays it), and child 4 deletes `show bgp rib`. This child gives BMP its own provider on `show rib`: the `bgp-bmp` plugin registers the `bmp` provider (umbrella D-2), so `show rib bmp` and `show rib | limit protocol bmp` answer BMP's monitored routes in the unified envelope (umbrella D-3, child 3 E-1..E-5). It converts the `| rib` branch of `show bmp`, BMP's own comments, examples and tests, and the docs of BMP's routes view to the new spelling (`ai/META-DECISIONS.md`, "Ze is pre-release": a change converts every user in the same work). The code senders of `show bgp rib | limit protocol bmp` outside BMP are `show bgp rib` senders, converted by the child of child 4's split that owns their directory (D-5). Ruling 2 binds it (no backward compatibility: `show bgp rib | limit protocol bmp` dies with `show bgp rib` in child 4, with the ordinary refusal and no hint), and so does Ruling 3 (Ze has no users, so no authorization migration check).

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - "A plugin can run in another process", "The core knows nothing, and everything registers".
  -> Constraint: the BMP package reaches `bgp-rib` only through the command dispatcher (the provider's engine-side handler by `ForwardToPlugin`, the `| rib` branch in `bgp-bmp` by `DispatchCommand`), never a Go call; the answer is the same forked or in-process.
  -> Constraint: `bgp-bmp` is gated by `ze_bgp` and `ze_bmp`; a build without `ze_bmp` has no `bmp` provider, and nothing outside the plugin names it.
- [ ] `internal/component/bgp/plugins/bmp/README.md` - the plugin owns `show bmp` command views; it does not own Loc-RIB best-path election (`bgp-rib`).
  -> Constraint: BMP stores the routes it receives in `bgp-rib`'s `bmp` namespace and owns no route table of its own.
- [ ] `docs/architecture/plugin/plugin-relationships.md` - BGP sub-plugin map and cross-plugin dependencies.
  -> Constraint: `bgp-bmp`'s edges to `bgp-rib` stay command and bus edges.
- [ ] `docs/architecture/api/commands.md` - "Design decisions".
  -> Decision: a command path names the subject and stops (2026-08-21); `| limit` narrows before a view, `| where` filters after (2026-12-12); no backward compatibility to former spellings (2026-12-13).

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/plugins/bmp/cmd_show_view.go` - `show bmp` is the one BMP display subject; its `| get <branch>` view and branch aliases select `sessions`, `peers`, `collectors` or `rib`. `handleCommand` parses the pipe chain; `branchCommand` answers `rib` by dispatching `show bgp rib | limit protocol bmp` (constant `protocolBMP`) through `bp.plugin.DispatchCommand` within `ribDispatchTimeout` (10 s) and returns `bgp-rib`'s answer unchanged. `commandDecls` declares `show bmp` with the example `show bmp | rib`; it has two readers (`init()` registration and the Stage 1 `sdk.Registration`) and must stay one function.
- [ ] `internal/component/bgp/plugins/bmp/bmp.go` - `processRouteMonitoring` stores a monitored route with `InjectWireRoute(protocolBMP, peerKey, update)`; `withdrawPeerFeed` removes one stream with `request bgp rib withdraw protocol bmp <feed>`. The routes live in `bgp-rib`, not in `bgp-bmp`.
- [ ] `internal/component/bgp/plugins/bmp/state.go` - `monitoredPeer` reports `rib-peer` (the key its pre-policy routes are stored under) and `rib-feeds` (one key per stream); its comment names `show bgp rib | limit protocol bmp | limit peer <key>` as the reader of that key.
- [ ] `internal/component/bgp/plugins/bmp/register.go` - `bmpBusSends` declares the messages `bgp-bmp` may send, among them `cli:show bgp rib` (the `| rib` relay's dispatch) and `cli:request bgp rib withdraw router|protocol`.
- [ ] `internal/component/bgp/plugins/rib/rib.go` - `bgp-rib` registers the `bmp` redistribution protocol (`bmpProtocolID`, `NoDrain`: "monitoring collector; installs no forwarding routes").
- [ ] `internal/component/bgp/plugins/rib/rib_inject.go` - `showProtocolPipeline` answers `| limit protocol <p>` from `ribInPool[p]` through `newRoutesDocument`, the `routes` document of BGP's received routes, and answers `{"routes":[]}` for an empty namespace; `parseProtocolOperations` refuses the scopes, `| totals` and the inspection policies (`community-list`, `as-path-list`) under a protocol RIB, because it holds received routes only.
- [ ] `internal/component/bgp/plugins/rib/rib_pipeline.go` - `showPipeline` hands `| status` and `| summary` to `statusPipeline`, refuses `| best` with `| limit protocol`, and otherwise runs `showProtocolPipeline`, whose terminals are `count`, `histogram` and `graph`.

**Behavior to preserve:**
- Every query BMP's routes answer today stays answerable, with the same rows, keys and views.
- `show bmp` and its `sessions`, `peers`, `collectors` branches are unchanged; `| rib` (`| get rib`, `show bmp rib`) keeps answering the BMP routes.
- BMP routes never enter the Loc-RIB or the FIB (`NoDrain`); bare `show rib` does not list them.
- Ingestion, withdrawal and the `rib-peer`/`rib-feeds` keys are unchanged.

**Behavior to change:**
- `show rib bmp` and `show rib | limit protocol bmp` answer BMP's routes through the `bmp` provider registered by `bgp-bmp`.
- `show bmp | rib` answers exactly what `show rib bmp` answers.
- BMP's comments, examples, help and docs name `show rib bmp`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Protocol provider registry and Stage 1 declaration | Children 1 and 2 (`internal/component/command`, `internal/component/plugin/server`, `pkg/plugin/sdk`) | Keyed by `(command, protocol)`; forwards `show rib \| limit protocol <p>` to `<p>`'s hidden RPC without the selecting stage | Extended: the BMP package's `init()` registers the `bmp` provider, its hidden RPC an engine-side `RPCRegistration` beside `forwardShowBMP` (D-2, AC-10) |
| Protocol RIB namespaces in `bgp-rib` | `internal/component/bgp/plugins/rib/rib_inject.go` `showProtocolPipeline`, `ribInPool` | Holds injected protocol routes (BMP) and answers them in the `routes` document | Reused, not duplicated: the provider forwards to `bgp-rib`'s plugin command `request bgp rib query-routes` (child 5) with `\| limit protocol bmp`, which reads the `bmp` namespace; no route table is added to `bgp-bmp` |
| `show bmp` branch relay | `internal/component/bgp/plugins/bmp/cmd_show_view.go` `branchCommand` | `\| rib` dispatches `show bgp rib \| limit protocol bmp` | Replaced: `\| rib` dispatches `bgp-rib`'s `request bgp rib query-routes` with `\| limit protocol bmp`, the same command and operations the provider's engine-side handler forwards, so the two answers come from one producer and cannot differ (D-2) |
| Engine-side RPC registration of the BMP package | `internal/component/bgp/plugins/bmp/cmd_show.go` `init()` `pluginserver.RegisterRPCs`, `forwardShowBMP` | Registers `show bmp`'s handler in the daemon, which proxies to the plugin with `ForwardToPlugin`, never `Dispatch`, so it cannot recurse | Extended: the same `init()` mechanism registers the `bmp` provider's hidden RPC `request bmp rib provider-query` as an engine-side handler that forwards to `bgp-rib`, so it answers whenever `ze_bmp` is compiled in, whether or not the `bgp-bmp` process runs (D-2, AC-12) |
| Plugin-to-plugin command dispatch | `pkg/plugin/sdk` `DispatchCommand` | Lets `bgp-bmp` reach `bgp-rib` in-process or forked | Reused for the `\| rib` branch's dispatch of `request bgp rib query-routes` |
| Redistribution protocol registry | `internal/core/redistevents/registry.go`; `bgp-rib` registers `bmp` | Names `bmp` for every key the provider registry uses | Reused: the provider is keyed by the registered name `bmp` (umbrella D-2) |
| Retired spellings | (removed from the tree, 56121033c4) | - | Does not apply (Ruling 2): no spelling is retired with a hint |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | The provider's engine-side handler reaches `bgp-rib` through `ForwardToPlugin`, and the `\| rib` branch inside `bgp-bmp` reaches it through `DispatchCommand`; both work with either plugin forked (AC-7) |
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "A compile tag is a boundary, and code MUST NOT reach across it." | agrees | The `bmp` provider is registered by `bgp-bmp` from its own registration, so a build without `ze_bmp` has none; `sysrib`, `command` and `bgp-rib` name no BMP provider (AC-8) |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "a command path names the subject and stops" | agrees | BMP's routes are reached as a scope of the one subject `show rib`, `show rib bmp` being the selector's sugar for `\| limit protocol bmp` |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it, or deliver it somewhere, such as to a file, and it never changes what the command does. Every pipe operation has a generic implementation that works on any answer. A command may replace the generic implementation of any operation that works on its data with its own, provided its answer has the same data format as the generic's. The output format, paging, `save` and `log` only shape or deliver the answer, so a command never replaces them" | departs | `\| limit protocol bmp` hands the query to `bgp-bmp`'s provider, which answers a table the Loc-RIB does not hold. The provider keeps the D-3 envelope, so the generic pipes work unchanged. The page edit recording provider dispatch is child 1's (umbrella, "Documents departed from"); this child adds one provider under it |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "reserve storage for its restart marker before it is needed" | agrees | No storage, restart or restore change |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | The provider answers the named envelope with scalar counters beside the `routes` list |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | No `show bgp` change in this child |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | No interface command added |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No shell command change |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "Each operational subject owns one rich, logically nested data tree" | agrees | BMP's routes join the `show rib` subject and are materialized only when `\| limit protocol bmp` selects them; the `show bmp` tree keeps its `rib` branch, materialized only when selected, as `\| get rib` |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "Ad-hoc single-key pipe names outside `\| limit <key> <value>`" | agrees | BMP's narrowing keys are `\| limit` keys; no single-key pipe is added |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "Structured formats (`\| json`, `\| yaml`, `\| ndjson`, `\| raw`) never change shape with screen width" | agrees | No renderer change |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze" | agrees | The provider answers a list of rows carrying `prefix`, `family`, `protocol`, with the route key under `attributes` |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | No peer-row command changes |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "nested attribute lookup" | agrees | BGP path attributes and the route key sit under `attributes`, reached by the nested lookup the pipes already have |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "Every command that has `\| limit` keys declares one default selector" | agrees | The provider declares no selector; `show rib`'s is child 3's |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "When the one word typed after a command names a view that command registers" | agrees | `show bmp rib` keeps running as `show bmp \| rib` through the existing view rewrite (AC-6); no second implementation |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "A word left over after a command's declared grammar" | agrees | `show bgp rib \| limit protocol bmp` dies with `show bgp rib` and gets the ordinary refusal (child 4) |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | Each extra key declares the value kind `show bgp rib` gives it today; the shared keys keep child 3's kinds |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "The short forms `ipv4`, `ipv6` and `l2vpn` are accepted nowhere" | agrees | `show rib bmp \| limit family ipv4` is refused by the key's kind (AC-2) |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | Nothing recognises `show bgp rib \| limit protocol bmp`; every BMP text names `show rib bmp` (AC-9) |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "A command may not register a view" | agrees | `graph` is no child command of `show rib` (`rpf`, `nexthop`) |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "A configured object whose name is the word of a child command" | agrees | No child command is added, so no configured object is newly hidden |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "a selector that picks its key by a case in the dispatcher naming the RIB instead of a registration (`command.SelectByFirstAccepting`)" | agrees | `show rib bmp` reaches the provider through child 3's registered selector, `bmp` being a registered protocol name |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "`\| limit` is pre-processing: it narrows the command's own data, in the daemon or the plugin, before the command answers" | agrees | Every BMP key narrows `bgp-rib`'s `bmp` namespace before the answer; `\| count`, `\| status` and `\| summary` come after |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "The BGP peers are their own subject, `show bgp peer`" | agrees | No BGP peer change |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "`show bgp peer` answers the peer rows themselves" | agrees | No BGP peer change |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "`show bgp \| summary` answers the BGP summary" | agrees | No BGP summary change |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | No BGP summary change |
| `docs/architecture/api/commands.md` | Design decisions | // Design: page of `bmp/cmd_show.go` | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | No history change |
| `docs/architecture/api/process-protocol.md` | Design decisions | // Design: page of `bmp/inertness_test.go` | "Every engine operation names the message it carries" | agrees | No engine operation is added: the provider's hidden RPC is an engine-side `RPCRegistration` with its YANG registration, as `show bmp`'s handler is, and it forwards with `ForwardToPlugin`. The `\| rib` branch's dispatch to `bgp-rib` is a message `bgp-bmp` declares: `bmpBusSends` declares `cli:request bgp rib query-routes` in place of `cli:show bgp rib`, which is deleted, so the plugin's compiled profile authorizes exactly what it sends (D-6, AC-11) |
| `docs/architecture/api/process-protocol.md` | Design decisions | // Design: page of `bmp/inertness_test.go` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event delivery change |
| `docs/architecture/api/process-protocol.md` | Design decisions | // Design: page of `bmp/inertness_test.go` | "a plugin that only an optional dependency edge loads" | agrees | No dependency edge or boot failure change |
| `docs/architecture/api/process-protocol.md` | Design decisions | // Design: page of `bmp/inertness_test.go` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No grant change |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane configuration change |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No data-plane configuration change |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "Every data-plane selector names the plane it programs" | agrees | No data-plane selector change |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No egress change |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | No export chain change |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "Within an export chain, explicit next-hop sets" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No next-hop set change |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No next-hop change |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "Every automatic filter-chain member Ze inserts" | agrees | No filter-chain member added |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | The provider declaration is a pure value; nothing at start depends on it |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel" | agrees | No data-plane configuration change |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | No change to which services hold the boot |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | No mandatory-entry change |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "ze keeps only the management plane running" | agrees | No boot-failure change |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "Keep existing plugin failure handling" | agrees | `bgp-bmp`'s failure handling is unchanged |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | No reactor change |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers" | agrees | No peer definition change |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No neighbour change |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | BMP routes stay out of the Loc-RIB (`NoDrain`); no MPLS change |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | `show rib bmp` is authorized on the canonical line against the existing profiles (child 2) |
| `docs/architecture/core-design.md` | Design decisions | // Design: page of `bmp/bmp.go` | "A BGP prefix-list entry may name an address group" | agrees | No prefix-list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "we should use/store the hash of the yang we pre-compiled" | agrees | The hidden RPC's YANG enters the precompiled schema like any module change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated file is checked in |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "The interactive CLI and config editor follow shell key conventions" | agrees | No key handling change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "The settings a client gives feature X" | agrees | No config node added; the hidden RPC lives in `bgp-bmp`'s own module |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | No BFD change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | No BFD change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "The adoption offer is by identity (account and origin)" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "Adopting requires the `config set` permission" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "The config editor's session verbs are verb first" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "The allow and deny source lists of a service are checked by the service itself" | agrees | The BMP receiver's source checks are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | No WireGuard change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes" | agrees | No address leaf added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | No rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | No address list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | No rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody, as the literal" | agrees | No rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "Every named definition a config references by `@name` lives under `policy`" | agrees | No named definition added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "An address group names each source of its members by the form of its entries" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "A list may name a defined empty group alongside other members" | agrees | No list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | No group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups" | agrees | No group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "The longest matching prefix wins across service `allow-from` and `deny-from`" | agrees | No service list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "Equal-length matches on both service lists deny access" | agrees | No service list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "A management access change that would lock out the committing session requires a confirmed commit" | agrees | No management access change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | No startup pruning change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "Investigate chained set lookups and XFRM marks" | agrees | No IPsec change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | No group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "An address group `url` accepts HTTP and HTTPS without a scheme warning" | agrees | No group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "Use the group-level `invert yes` modifier for the complement of membership" | agrees | No group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | No group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | // Design: page of `bmp/source_access_test.go` | "refuse `invert yes` on `dynamic` address groups at commit" | agrees | No group change |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An operator line `show rib bmp ...` or `show rib | limit protocol bmp ...` on any command surface; `show bmp | rib`.

### Transformation Path
1. **Registration.** The BMP package's `init()` registers the `bmp` provider on `show rib`: protocol `bmp`, its own hidden RPC `request bmp rib provider-query`, an engine-side `RPCRegistration` beside `forwardShowBMP` (a name distinct from the `bgp` provider's `request bgp rib provider-query` and from `bgp-rib`'s `request bgp rib query-routes`), extra `| limit` keys `peer`, `asn`, `path`, `regexp`, `community` with the value kinds `show bgp rib` gives them today, extra view `graph`, and the supported families read from the BGP family registry (BMP carries BGP UPDATEs of any family `bgp-rib` stores). It is compiled in with `ze_bmp`, so the provider exists whenever the BMP package is linked, whether or not the `bgp-bmp` process runs.
2. **Selector and partition** (children 1 and 3). `show rib bmp` becomes `show rib | limit protocol bmp`; the `bmp` provider's keys and views merge; a key or view of another provider (`| received`, `| advertised`, `| limit community-list`) is refused naming its owner.
3. **Authorization and forwarding** (child 2). On the canonical line, then the dispatcher's normal lookup resolves the provider's hidden RPC to the engine-side handler (R1: engine-side registrations first), with the declared operations, the selecting stage consumed.
4. **Forwarding to `bgp-rib`** (this child). The engine-side handler of `request bmp rib provider-query` runs in the daemon: it forwards every operation it received, shared keys and shared views included, with `| limit protocol bmp`, to `bgp-rib`'s plugin command `request bgp rib query-routes` (child 5) through `ForwardToPlugin`, never `Dispatch` (as `forwardShowBMP` does), and returns the answer unchanged. It needs no running `bgp-bmp` process and no bus grant, and it never calls child 4's engine-side `request bgp rib provider-query`. The `| rib` branch inside the `bgp-bmp` process dispatches the same command with the same `| limit protocol bmp` through `DispatchCommand`, authorized by the declared bus send `cli:request bgp rib query-routes`, which replaces today's `cli:show bgp rib` grant (D-6). Neither path refuses a shared key or view (D-3), and neither dispatches a name that lands back on itself (D-2).
5. **Rows** (child 5's producer). `bgp-rib` answers the `bmp` namespace rows in the D-3 envelope under the row contract of the Acceptance Criteria.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine (provider's engine-side handler) -> `bgp-rib` | `ForwardToPlugin` (`ForwardToPluginWithPipe`) to `bgp-rib`'s plugin command `request bgp rib query-routes`; when `\| limit asn` is present, queries running `bgp-bmp` via `ForwardToPluginWithPipe` (`show bmp \| get peers`) first | Yes (`internal/component/bgp/plugins/bmp/show_rib_provider.go` `forwardBMPRIBProviderQuery`, `queryBMPMonitoredPeers`; `TestBMPProviderQueryForwardsToRIB`, `TestBMPProviderLimitASNResolvesPeersAndFeeds`; `test/plugin/show-rib-bmp-provider.ci`, `show-rib-bmp-provider-forked.ci`, `show-rib-bmp-without-bmp-plugin.ci` 80/80 `stress-repro`) |
| `bgp-bmp` (`\| rib` branch) -> `bgp-rib` | `DispatchCommandArgs` to `request bgp rib query-routes`, under the `cli:request bgp rib query-routes` bus send grant | Yes (`internal/component/bgp/plugins/bmp/cmd_show_view.go` `branchCommand`; `internal/component/bgp/plugins/bmp/register.go` `bmpBusSends`; `TestBMPRIBBranchQueriesRIB`, `TestBMPBusSendsQueryRoutes`, `TestBMPRIBBranchLimitASN`; `test/plugin/show-rib-bmp-provider.ci`, `show-rib-bmp-provider-forked.ci`, `bus-send-operation-capability.ci`) |

### Changed-Wire Census

**Search evidence:** On 2026-12-15, `git grep -n -E 'protocol bmp|get rib|bmp \| rib|cmdRIBBMPPeer'` over the whole tree, history records (`plan`, `website/changes`, `standards`) excluded. Positive control: `internal/component/bgp/plugins/bmp/cmd_show_view.go` `branchCommand`, the known sender, is found.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `show rib \| limit protocol bmp` | writer | `internal/component/bgp/plugins/bmp` provider declaration and the engine-side handler of its hidden RPC (new) | No provider exists today | Added by this child (AC-1, AC-10) |
| `show rib \| limit protocol bmp` | reader | Operators on every command surface (CLI, SSH, web, REST, gRPC, MCP), typing it or its sugar `show rib bmp`; `test/plugin/show-rib-bmp-provider.ci` (new); `test/plugin/bus-send-operation-capability.ci` (converted); the Looking Glass BMP route endpoint and the BMP fixture driver once children 12 and 13 convert them | Today they type or send the line below | Served by the new provider (AC-1 to AC-6) |
| `show bgp rib \| limit protocol bmp` | writer | `bgp-rib` `showPipeline` -> `showProtocolPipeline`, served under `show bgp rib` | Answers the `bmp` namespace today | Deleted with `show bgp rib` by `spec-show-rib-4-bgp-commands` and `spec-show-rib-5-bgp-rib`, in the same commit as this child (D-1) |
| `show bgp rib \| limit protocol bmp` | reader | `internal/component/bgp/plugins/bmp/cmd_show_view.go` `branchCommand` | Dispatches the line for `\| rib` | Replaced by the dispatch of `request bgp rib query-routes` with `\| limit protocol bmp` (D-2, AC-6) |
| `show bgp rib \| limit protocol bmp` | reader | Comments: `internal/component/bgp/plugins/bmp/state.go` `monitoredPeer`, `bmp_stage4_test.go`, `state_test.go` | Name the line | Reworded to `show rib bmp \| limit peer <key>` (`ai/rules/stale-comments.md`) |
| `show bgp rib \| limit protocol bmp` | reader | Functional tests: `test/plugin/bus-send-operation-capability.ci` (seq 13 dispatches it), `test/plugin/bmp-lg-http-routes.ci` (header comment) | Dispatch or name the line | Converted to `show rib bmp` (AC-9) |
| `show bgp rib \| limit protocol bmp` | reader | Docs: `docs/guide/bmp.md` (the `show bmp \| peers` row and the BMP RIB section), `docs/guide/command-reference.md` (`show bmp \| peers` row), `docs/architecture/api/birdwatcher-compat.md` (the `protocols/bmp` routes command), `docs/architecture/cli/command-verbs.md` (protocol RIB example) | Name the line | Reworded to `show rib bmp ...` and `show rib \| limit protocol bmp ...` (AC-9) |
| `show bgp rib \| limit protocol bmp` | reader | The Looking Glass BMP route endpoint (`cmdRIBBMPPeer` and its dispatch tests) | A `show bgp rib` sender | Converted by `spec-show-rib-12-bgp-product-senders`, which converts that directory's `show bgp rib` senders, to `show rib \| limit protocol bmp \| limit peer <name>` (D-5) |
| `show bgp rib \| limit protocol bmp` | reader | The BMP fixture driver (`plugin_fixture_04_bmp.go`) | A `show bgp rib` sender | Converted by `spec-show-rib-13-bgp-tooling-senders` with that directory's `show bgp rib` senders (D-5) |
| `show bgp rib \| limit protocol bmp` | reader | `bgp-rib` refusal and doctor fix texts (`refuseProtocolScope`, the BMP doctor fix) and their tests | Name the line | Converted by `spec-show-rib-5-bgp-rib` with `bgp-rib`'s refusal texts |
| `show bmp \| rib` | writer | `internal/component/bgp/plugins/bmp/cmd_show_view.go` `branchCommand` | Relays `bgp-rib`'s answer | Answers through `request bgp rib query-routes`, identical to `show rib bmp` (AC-6) |
| `show bmp \| rib` | reader | `test/plugin/bmp-lg-ingest.ci`, `test/plugin/bmp-lg-disconnect.ci`, `docs/guide/command-catalogue.md`, `website/data/command-equivalents.json`, the `ze-bmp-conf.yang` help texts; the BMP fixture driver (child 13) | Spelling unchanged; the answer is now the D-3 envelope | Preserved; each reader that decodes a row is checked against the envelope in the work of its owner (AC-9) |
| Bus send grant `cli:show bgp rib` | writer | `internal/component/bgp/plugins/bmp/register.go` `bmpBusSends` | Declared for the `\| rib` relay's dispatch | Deleted (D-6, AC-11) |
| Bus send grant `cli:show bgp rib` | reader | The engine's send authorization of `bgp-bmp`, compiled from its Stage 1 `MessageSendDecl`s (process-protocol.md, 2026-11-23 row) | Authorizes the relay's dispatch today | No longer granted; nothing of `bgp-bmp` sends it |
| Bus send grant `cli:request bgp rib query-routes` | writer | `internal/component/bgp/plugins/bmp/register.go` `bmpBusSends` | Not declared today | Added (D-6, AC-11) |
| Bus send grant `cli:request bgp rib query-routes` | reader | The same engine send authorization; proved end to end by the converted `test/plugin/bus-send-operation-capability.ci` step 13 (`show bmp \| rib`) | Not granted today | Authorizes the `\| rib` branch's dispatch (AC-11) |

### Integration Points
- The provider registry and its Stage 1 twin (children 1 and 2).
- `bgp-rib`'s plugin command `request bgp rib query-routes`, with `| limit protocol bmp` (child 5).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | Every query passes tail judgment, partition, canonical authorization and forwarding |
| No unintended coupling | Yes | `bgp-bmp` reaches `bgp-rib` by command only; no Go import between plugins |
| No duplicated functionality | Yes | The routes stay in `bgp-rib`'s namespace; `\| rib` and the provider's handler send the same command and operations to that one producer |
| Zero-copy preserved where applicable | N-A | Control-plane command answers only |
| Registration over hardcoding, outbound | Yes | `bgp-bmp` registers its own provider |
| Registration over hardcoding, inbound | Yes | No list outside `bgp-bmp` names the `bmp` provider |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Child 5's `request bgp rib query-routes` answers `\| limit protocol bmp` from the `bmp` namespace of `ribInPool` with the D-3 rows, and its protocol pipeline accepts every shared `\| limit` key (`prefix`, `longest-match`, `exact`, `covering`, `longer`, `next-hop`, `family`, `table`) and every shared view (`\| hidden`, `\| ecmp`, `\| best`, `\| totals`, `\| count`, `\| status`, `\| summary`, `\| histogram`) for a protocol RIB, applied to those rows | `rib_inject.go` `showProtocolPipeline` (today it refuses `\| totals` and, through `showPipeline`, `\| best`); child 5, amended by the main session's decision of 2026-12-15 after the design judge's refusal 505556402325, produces them | The provider forwards keys and views `bgp-rib` refuses, and AC-2 to AC-4 fail | Child 5's ACs for protocol RIBs; this child's AC-1 to AC-4 | confirmed (`internal/component/bgp/plugins/rib/rib_inject.go` `showProtocolPipeline`, `parseProtocolOperations`; `TestProtocolPipelineSharedLimitKeys`, `TestProtocolPipelineSharedViews`; `test/plugin/show-rib-bmp-provider.ci` & `show-rib-bmp-shared-keys-views.ci` 80/80 `stress-repro`) |
| A-4 | Child 5 writes `table` JSON null, not `default`, on a `bmp` row | E-3 ("a producer whose route sits in no table writes `null`"); a monitored route is in no table of Ze's routing-table registry | AC-1 and AC-2 fail on `table` | Child 5's row table (injected rows), its AC-4, and its test `TestInjectedRowTableNullSelectedFalse` | confirmed (`internal/component/bgp/plugins/rib/show_rib_facts_test.go` `TestInjectedRowTableNullSelectedFalse`; `test/plugin/show-rib-bmp-provider.ci` seq 10 & `show-rib-bmp-without-bmp-plugin.ci` seq 9 asserting `"table":null`, `"selected":false`) |
| A-2 | A plugin may dispatch, from inside a command handler, a command another plugin serves | `cmd_show_view.go` `branchCommand` does so today | The `\| rib` branch waits forever | AC-6, forked AC-7 | confirmed (`test/plugin/show-rib-bmp-provider.ci` seq 7-9, `test/plugin/show-rib-bmp-provider-forked.ci` seq 7 with both `bgp-bmp` and `bgp-rib` forked 80/80 `stress-repro`, `test/plugin/bus-send-operation-capability.ci` seq 14) |
| A-3 | The census above found every user of BMP's routes view | The 2026-12-15 `git grep` | A sender keeps a deleted spelling | AC-9 grep at implementation | confirmed (`git grep -n 'limit protocol bmp'` over tracked tree outside `plan/`, `website/changes/`, `standards/` shows zero `show bgp rib \| limit protocol bmp` callers; only negative-test input in `internal/component/lg/ribfake_test.go` `TestLGTestDoubleRefusesDeletedSpelling`) |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The `\| rib` branch dispatches `show rib \| limit protocol bmp`, reaching `bgp-bmp` again from inside its own handler | A hang or timeout of `show bmp \| rib` | D-2: the branch dispatches `request bgp rib query-routes`, served by `bgp-rib`, never a line that lands on `bgp-bmp`; the engine-side handler uses `ForwardToPlugin`, never `Dispatch` of its own name |
| R-2 | A view or key accepted today under `\| limit protocol bmp` is not declared by the provider | Converted tests red | AC-2 and AC-3 enumerate every key and view accepted today |
| R-3 | A sibling child does not carry its BMP sender row (D-5) | AC-9 grep finds `show bgp rib \| limit protocol bmp` | The census names the owner of each row; the main session carries the rows into those children's briefs |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | BMP route inspection (`show rib bmp`, `show bmp \| rib`) and the users of BMP's routes view. No BMP wire, ingestion or forwarding change |
| How is it reverted? | Standard revert of the set's implementation commit; no persisted state changes |
| Who else touches this path? | Children 4, 5, 11 and 14 (same commit), children 12 and 13 (same commit; BMP senders in their directories) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| `show rib bmp`, `show rib \| limit protocol bmp`, `show bmp \| rib` | -> | `bmp` provider's engine-side handler, `\| rib` branch, `bgp-rib` query | `test/plugin/show-rib-bmp-provider.ci` |
| `show rib bmp` with `bgp-bmp` not running | -> | engine-side handler, `bgp-rib` query | `test/plugin/show-rib-bmp-without-bmp-plugin.ci` |
| Same, `bgp-bmp` and `bgp-rib` forked | -> | provider forwarding across processes | `test/plugin/show-rib-bmp-provider-forked.ci` |

## Acceptance Criteria

Row contract of a `bmp` provider row (child 3 E-1..E-5; produced by child 5): `protocol` `bmp`; `family` canonical (E-4); `selected` false on every row, because BMP chooses no path: it mirrors what the monitored router sent, whichever feed carried it (E-2: `selected` is the providing protocol's own choice); `hidden` false and `hidden-reason` JSON null (BMP hides nothing); `table` JSON null, because a monitored route sits in no table of Ze's routing-table registry (E-3); `distance` JSON null (the Loc-RIB's distance is not BMP's to report, and BMP routes never enter it); `route-type` JSON null (core `route-type` is the OSPF path type, child 3 C-1); `interface` JSON null; `ecmp-paths` JSON null, since BMP forms no equal-cost group and each stored path is its own row (one flat row per path); `next-hop`, `metric` and `age` the value the stored route holds, else JSON null; the BGP path attributes and the route key (`peer`: the `rib-peer` or feed key) under `attributes`. Counters per E-5, so `routes-selected` is 0.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A BMP receiver has ingested IPv4 and IPv6 routes from two monitored peers; `show rib bmp`, `show rib \| limit protocol bmp`, `show bmp \| rib` | All three give identical JSON: `{"routes": [...], "routes-total": N, "prefixes-total": P, "routes-selected": 0}` with one flat row per stored route, every core key present on every row, values per the row contract above | None |
| AC-2 | `show rib bmp \| limit <key> <value>` for `peer` (a `rib-peer` key and a feed key from `show bmp \| peers`), `asn`, `path`, `regexp`, `community`, and the shared `family`, `prefix`, `exact`, `covering`, `longest-match`, `longer`, `next-hop`; one invalid value each; `\| limit family ipv4`; `\| limit table default` | Each key narrows BMP's rows to the routes whose field matches, applied by child 5's protocol pipeline over the injected `bmp` rows (A-1): `peer` to that key's routes, `longer` to the more-specifics of the prefix, `next-hop` to the rows with that next hop, as on any provider; an invalid value is refused by the key's kind before dispatch with a problem, a why and a fix; `\| limit family ipv4` is refused with fix `show rib bmp \| limit family ipv4/unicast`; `\| limit table default` answers the envelope with an empty `routes` list and zero counters, since every BMP row's `table` is null | None |
| AC-3 | Views `\| count`, `\| histogram`, `\| graph`, `\| status`, `\| summary` on `show rib bmp` | `\| count`, `\| histogram` and `\| graph` answer over BMP's rows as they do today under `\| limit protocol bmp`; `\| status` and `\| summary` answer child 5's counts over BMP's rows (A-1) | None |
| AC-4 | `show rib bmp \| best`, `\| hidden`, `\| ecmp`, `\| totals` | Each is forwarded to child 5 and answered over BMP's rows (A-1), none refused: `\| best`, `\| hidden` and `\| ecmp` answer the envelope with an empty `routes` list and zero counters, which is true, since every BMP row has `selected` false, `hidden` false and `ecmp-paths` null; `\| totals` answers the counters per protocol (`bmp`) and family | None |
| AC-5 | `show rib bmp \| received`, `\| advertised`, `\| sent-received`, `\| candidates`, `\| reason`, `\| adj-rib-in`, `\| pre-policy`, `\| limit community-list x`, `\| limit as-path-list x` | Refused at partition, naming `bgp` as the owner (child 1's refusal over this child's declaration) | None |
| AC-6 | `show bmp \| rib`, `show bmp \| get rib`, `show bmp rib` | Each answers exactly `show rib bmp`'s JSON, by `request bgp rib query-routes` with `\| limit protocol bmp`, the command and operations the engine-side handler forwards, and never dispatches a line that lands on `bgp-bmp` | None |
| AC-7 | `bgp-bmp` and `bgp-rib` forked | AC-1 and AC-6 give JSON identical to in-process mode | None |
| AC-8 | A build with `ze_bgp` and without `ze_bmp` | `show rib bmp` answers the Loc-RIB rows of protocol `bmp` (child 3, a registered protocol with no provider): the envelope with an empty `routes` list and zero counters, which is true, since no BMP receiver exists to store a route; the provider registry holds no `bmp` entry | None |
| AC-9 | Every census row this child owns | Converted: each sends or names `show rib bmp` or `show rib \| limit protocol bmp`, and each reader of `show bmp \| rib` it owns decodes the D-3 envelope; `git grep 'limit protocol bmp'` finds no `show bgp rib \| limit protocol bmp` outside history records and the rows the census assigns to children 4, 5, 12 and 13 | History records (`plan/learned`, journal, records, `website/changes`); the rows of the sibling children, converted in the same commit |
| AC-10 | The provider declaration; an operator typing its hidden RPC | The provider is registered from the BMP package's `init()`, its hidden RPC an engine-side `RPCRegistration`; the typed hidden RPC `request bmp rib provider-query` is refused with the fix `show rib \| limit protocol bmp` (child 2's refusal, D-9, over this child's hidden declaration) | None |
| AC-11 | `bgp-bmp`'s Stage 1 bus sends; `test/plugin/bus-send-operation-capability.ci` converted: its Run 2 config (`run2.conf`) gains a BMP block (a receiver under `environment bmp`), because `bgp-bmp`'s `ConfigRoots` auto-load it only for a `bgp bmp` or `environment bmp` block (`TestConfigRootsAutoLoadOnlyForBMPBlocks`); a step before step 13 runs `show bmp` and expects exit 0, proving `bgp-bmp` runs; step 13 runs `show bmp \| rib` and `show rib bmp` after the external endpoint injected `203.0.113.0/24` into protocol `bmp` | `bmpBusSends` declares `cli:request bgp rib query-routes` and no `cli:show bgp rib`; `show bmp` exits 0; both step-13 lines exit 0 and their output contains `203.0.113.0/24`. `show bmp \| rib` runs the `\| rib` branch inside the `bgp-bmp` process, so it can answer only when the engine authorizes that process's `request bgp rib query-routes` | None |
| AC-12 | A build with `ze_bmp`; a config with no `bgp bmp` or `environment bmp` block, so the BMP auto-load does not start `bgp-bmp`; an external endpoint has injected `203.0.113.0/24` into protocol `bmp` with `inject-wire-route` | `show rib bmp` and `show rib \| limit protocol bmp` answer the envelope holding that route's row, per the row contract: the engine-side handler forwards to `bgp-rib` without the `bgp-bmp` process, preserving what `show bgp rib \| limit protocol bmp` answers today | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Inspects the routes one monitored peer reported over BMP | `show bmp \| peers` gives the `rib-peer` key; `show rib bmp \| limit peer <key>` lists its routes | `test/plugin/show-rib-bmp-provider.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestBMPProviderDeclared` | AC-10, AC-2, AC-3: protocol `bmp`, hidden RPC registered engine-side, keys, views, families | PASS (`e78b5dc8b7`, `internal/component/bgp/plugins/bmp/show_rib_provider_test.go`) |
| `TestBMPProviderQueryForwardsToRIB` | AC-12, AC-4: the engine-side handler of `request bmp rib provider-query` sends `request bgp rib query-routes` with `\| limit protocol bmp` and every received operation (`\| best`, `\| hidden`, `\| ecmp`, `\| totals`, the shared keys) unchanged through `ForwardToPlugin` to `bgp-rib`, with no `bgp-bmp` process registered, and never calls `Dispatch` | PASS (`e78b5dc8b7`, `internal/component/bgp/plugins/bmp/show_rib_provider_test.go`) |
| `TestBMPBusSendsQueryRoutes` | AC-11: `bmpBusSends` holds `cli:request bgp rib query-routes` and no `cli:show bgp rib` | PASS (`e78b5dc8b7`, `internal/component/bgp/plugins/bmp/show_rib_provider_test.go`) |
| `TestBMPRIBBranchQueriesRIB` | AC-6: the `\| rib` branch dispatches `request bgp rib query-routes` with `\| limit protocol bmp`, the command and operations the engine-side handler forwards, and never dispatches a `show rib` line or `request bmp rib provider-query` | PASS (`e78b5dc8b7`, `internal/component/bgp/plugins/bmp/show_rib_provider_test.go`) |
| `TestBMPProviderLimitASNResolvesPeersAndFeeds` | AC-2: engine-side `\| limit asn` resolution against `show bmp \| get peers` (pre/post-policy feeds, `!` negation, asdot, `\| limit peer` intersection, empty sentinel without `bgp-bmp`) | PASS (`e78b5dc8b7`, `internal/component/bgp/plugins/bmp/show_rib_provider_test.go`) |
| `TestBMPRIBBranchLimitASN` | AC-2, AC-6: `show bmp \| rib` resolves `\| limit asn` via shared `matchBMPPeerKeys` | PASS (`e78b5dc8b7`, `internal/component/bgp/plugins/bmp/show_rib_provider_test.go`) |
| `TestBMPCmdSchemaOwnsRIBProviderQuery` | AC-8, AC-10: `ze-bmp-cmd.yang` owns `request bmp rib provider-query` with `ze:hidden true` and `ze:command "ze-bgp:bmp-rib-provider-query"` | PASS (`e78b5dc8b7`, `internal/component/bgp/plugins/bmp/yang/provider_schema_test.go`) |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| (none) | The provider adds no numeric input; the provider-name bound is child 2's | | | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `show-rib-bmp-provider` | `test/plugin/` | AC-1 to AC-6, AC-10, story 1 | PASS (80/80 `stress-repro` under 32 CPU burners on Mac, `e78b5dc8b7`) |
| `show-rib-bmp-provider-forked` | `test/plugin/` | AC-7, AC-11 (both `bgp-rib` and `bgp-bmp` forked) | PASS (80/80 `stress-repro` under 32 CPU burners on Mac, `e78b5dc8b7`) |
| `show-rib-bmp-without-bmp-plugin` | `test/plugin/` | AC-12: no BMP block, an external endpoint injects a route under protocol `bmp`, `show rib bmp` answers its row | PASS (80/80 `stress-repro` under 32 CPU burners on Mac, `e78b5dc8b7`) |
| `show-rib-bmp-shared-keys-views` | `test/plugin/` | AC-2, AC-3, AC-4: shared `show rib` keys and views over two-family BMP rows | PASS (80/80 `stress-repro` under 32 CPU burners on Mac, `e78b5dc8b7`) |
| Converted `bus-send-operation-capability` | `test/plugin/` | AC-9, AC-11 | Converted (`e78b5dc8b7`: Run 2 adds `environment bmp`, `show bmp`, `show bmp \| rib`, `show rib bmp`) |
| Converted `bmp-lg-*` | `test/plugin/` | AC-9 | Converted (`e78b5dc8b7`: `bmp-lg-http-routes.ci` updated; `bmp-lg-ingest.ci` & `bmp-lg-disconnect.ci` verified on `show bmp \| rib` + D-3 envelope via child 13 fixture) |

### Interop Tests (Scope: protocol)
N-A: no BMP wire change; the BMP receiver ingests exactly as before.

## Subsystems changed
- `internal/component/bgp/plugins/bmp` - register the `bmp` provider on `show rib` with its hidden RPC `request bmp rib provider-query` (YANG in the plugin's own module), its engine-side handler (beside `forwardShowBMP`) forwarding to `bgp-rib`'s `request bgp rib query-routes`, the `| rib` branch dispatching the same command, the bus send grant `cli:request bgp rib query-routes` replacing `cli:show bgp rib` in `bmpBusSends`, and the reworded comments, examples and tests

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | The provider's hidden RPC in `bgp-bmp`'s own YANG module |
| YANG validation constraints | N-A | No config leaf change |
| YANG custom validators | N-A | No config leaf change |
| CLI commands/flags | Yes | `show rib bmp` reached through the provider |
| CLI grammar (keyword before value) | Yes | Verified by `./le cli grammar` |
| Editor autocomplete | Yes | `bmp` after `show rib`, and BMP's keys under `\| limit protocol bmp`, complete from the registry (child 1) |
| Functional test for new RPC/API | Yes | Functional Tests above |
| Pipe completeness | Yes | The answer passes through the D-3 envelope and the pipe chain |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | N-A | None |
| Doctor code per problem class | N-A | No new problem class; `bgp-rib`'s BMP doctor fix text is child 5's |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | The BMP feature page, found via `./le feature report` |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, `docs/guide/command-catalogue.md` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/birdwatcher-compat.md` (the command the BMP route endpoint sends) |
| 5 | Plugin added/changed? | Yes | `internal/component/bgp/plugins/bmp/README.md` (`show rib bmp` provider) |
| 6 | Has a user guide page? | Yes | `docs/guide/bmp.md` |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | No | Child 2 |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | None |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | Yes | `docs/architecture/cli/command-verbs.md` (protocol RIB example) |
| 13 | Route metadata keys added/changed? | No | The D-3 keys are child 3's |
| 14 | Prometheus counters/metrics changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | Command inventory pages listing BMP's commands |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived with `./le spec citation anchors spec plan/release/features/spec-show-rib-6-bmp.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Every `show bgp rib \| limit protocol bmp` example converted (census) |

## Design presentation

### What changes

- `bgp-bmp` registers the `bmp` provider on `show rib`; `show rib bmp` is `show rib | limit protocol bmp`.
- The provider's engine-side handler and the `| rib` branch both ask `bgp-rib`'s `request bgp rib query-routes` for its `bmp` namespace, and the provider answers even when `bgp-bmp` is not running.
- BMP rows follow the envelope: `protocol` `bmp`, `selected` false, `table`, `distance` and `route-type` null, BGP attributes and the route key under `attributes`.

### Before and after

| Operator intent | Before | After |
|-----------------|--------|-------|
| Every BMP-monitored route | `show bgp rib \| limit protocol bmp` or `show bmp \| rib` | `show rib bmp` or `show bmp \| rib` |
| One monitored peer's routes | `show bgp rib \| limit protocol bmp \| limit peer <key>` | `show rib bmp \| limit peer <key>` |
| Count of BMP routes | `show bgp rib \| limit protocol bmp \| count` | `show rib bmp \| count` |

`show bgp rib | limit protocol bmp` gets Ze's ordinary refusal once child 4 deletes `show bgp rib` (umbrella D-5).

### Decisions of this child

| ID | Decision | Reason |
|----|----------|--------|
| D-1 | This child lands in the one implementation commit of children 4, 5, 11, 12, 13 and 14 | Child 4 deletes the only path to BMP's routes, so it needs this provider in the same commit; this provider needs child 5's `request bgp rib query-routes`, which lands with child 4; children 12 and 13 convert the BMP senders in their directories (D-5). Landing together is the only order with no commit where BMP's routes are unreachable or the provider has nothing to call |
| D-2 | The engine-side handler of the provider's hidden RPC `request bmp rib provider-query` forwards with `ForwardToPlugin`, never `Dispatch`, to `bgp-rib`'s `request bgp rib query-routes` with `\| limit protocol bmp`; the `\| rib` branch dispatches that same command; neither calls child 4's `request bgp rib provider-query` or a `show rib` line | One producer per answer (`bgp-rib`, `ai/rules/no-layering.md`); no handler dispatches a line routed back to itself, so none waits on itself (R-1); distinct names keep provider dispatch free of recursion; the answer does not depend on a running `bgp-bmp`, which preserves what `show bgp rib \| limit protocol bmp` answers today (main session decision, Option A) |
| D-3 | The provider refuses no shared key or view: it forwards `\| best`, `\| hidden`, `\| ecmp`, `\| totals` and every shared `\| limit` key to child 5, which answers them over the injected `bmp` rows | They are `show rib`'s shared keys and views (child 1 C-3, child 3 C-2(a)); a view that filters rows answers truly with none, since BMP selects no path, hides no row and forms no equal-cost group (main session decision, 2026-12-15) |
| D-6 | `bmpBusSends` declares `cli:request bgp rib query-routes` and no longer declares `cli:show bgp rib`, which is deleted | The `\| rib` branch sends only the new command, and a grant kept for a deleted path is a second, dead declaration (`ai/rules/no-layering.md`); the plugin's compiled profile authorizes exactly what it sends (process-protocol.md, 2026-11-23 row) |
| D-4 | `bgp-bmp`, not `bgp-rib`, registers the provider | The plugin that owns the protocol registers its provider (umbrella D-2), so removing `bgp-bmp` removes `show rib bmp`'s provider with it |
| D-5 | A code sender of `show bgp rib \| limit protocol bmp` outside `bgp-bmp` (the Looking Glass BMP endpoint, the BMP fixture driver) is converted by the child of child 4's split that converts its directory's `show bgp rib` senders (12 and 13) | The line is a `show bgp rib` sender, those children already list and read those directories, and the whole split lands in one commit with this child (D-1), so no commit leaves a sender red |

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| `bgp-rib` registers the `bmp` provider, since it holds the routes and registers the `bmp` protocol name | The BMP surface would live outside the BMP plugin, and compiling BMP out would leave its provider behind |
| Keep `show bgp rib \| limit protocol bmp` beside `show rib bmp` | Ruling 2: no backward compatibility, two spellings of one answer |
| Delete `show bmp \| rib` | The approved design converts the branch rather than deleting it (original: "convert `branchRIB` dispatch"); the branch is part of the one `show bmp` tree, and D-2 keeps one producer behind both spellings |
| Land this child before child 4 | The provider would have no `bgp-rib` command to call but the `show bgp rib` path child 4 deletes, so child 5 would edit this child's query path again |

### Documents departed from

This child's own departure is the 2026-11-30 row of `docs/architecture/api/commands.md` (provider dispatch), whose page edit child 1 carries. Before: a pipe operation works on the answer of the command before it and never changes what the command does. After: `| limit protocol bmp` on `show rib` dispatches the query to the `bmp` provider, which answers BMP's monitored routes, a table the Loc-RIB never holds, so it changes which code answers; the answer keeps the D-3 data format, so every generic pipe still works on it. The pages this child makes wrong, and edits in the same work (umbrella D-7), are the doc rows of the census: `docs/guide/bmp.md`, `docs/guide/command-reference.md`, `docs/architecture/api/birdwatcher-compat.md` and `docs/architecture/cli/command-verbs.md`.

### Choices for Thomas

None open.

## Implementation Steps

1. **Phase: provider declaration** -- register the `bmp` provider and its engine-side hidden RPC `request bmp rib provider-query` from the BMP package's `init()`, beside `forwardShowBMP`, with `TestBMPProviderDeclared` red first.
2. **Phase: query path** -- the engine-side handler forwarding every shared key and view with `| limit protocol bmp` to `bgp-rib`'s `request bgp rib query-routes` through `ForwardToPlugin`; the `| rib` branch dispatching the same command; the bus send grant replaced in `bmpBusSends`; with `TestBMPProviderQueryForwardsToRIB` and `TestBMPBusSendsQueryRoutes` red first.
3. **Phase: convert users** -- the `.ci` tests, comments and docs of the census rows this child owns.
4. **Phase: functional tests** -- `show-rib-bmp-provider`, `show-rib-bmp-provider-forked`.
   - Verify: the targeted tests under Goal Gates.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-12 has an implementation at file:line |
| Correctness | The row contract holds on every row: null where BMP holds no value, `selected` false |
| Naming | Provider name `bmp` is the registered `redistevents` name |
| Data flow | `bgp-bmp` reaches `bgp-rib` by command only |
| Operator errors | Every refusal names the problem, why and a living fix (umbrella I-6) |
| Rule: no-layering | No path still dispatches `show bgp rib \| limit protocol bmp` |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `bmp` provider | `show-rib-bmp-provider` |
| Converted users | AC-9 grep |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Authorization | `show rib bmp` is authorized on the canonical line (child 2); the hidden RPC refuses a direct operator call |
| Input validation | Every key value is judged by its kind before dispatch; refusal echoes are bounded (`boundedBMPWord`) |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Child 5's RPC cannot answer the `bmp` namespace (A-1 broken) | Child 5's design, then this child |
| A view accepted today is missing | Add it to the provider declaration (AC-3) |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- BMP owns a protocol but no table: its routes live in `bgp-rib`. The provider is BMP's surface over storage another plugin keeps, which is why it forwards rather than answers.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| `bgp-bmp` registers the `bmp` provider (D-4) | `bgp-rib` registers it | Owner registers; compiling out BMP removes its provider |
| Engine-side provider handler; `\| rib` dispatches the same `bgp-rib` command (D-2) | `\| rib` dispatches `show rib \| limit protocol bmp`; the hidden RPC as a `bgp-bmp` plugin command (needs a running `bgp-bmp`) | One producer, no self-dispatch, and the answer does not depend on a running `bgp-bmp` |
| `selected` false on every BMP row | `selected` true on Loc-RIB-feed rows | E-2: `selected` is the providing protocol's choice, and BMP chooses nothing; the feed is in the route key under `attributes` |
| Land with children 4, 5, 11, 12, 13 and 14 (D-1) | Land before child 4 | No commit leaves BMP's routes unreachable |

## Known Limitations
- BMP routes are not in the Loc-RIB, so bare `show rib` never lists them; `show rib bmp` does.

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
- [ ] AC-1..AC-12 all demonstrated
- [ ] Wiring Test table complete
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/bgp/plugins/bmp/`, the functional tests above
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
- [ ] **Commit:** `remove plan/release/features/spec-show-rib-6-bmp.md`

---

## Implementation Summary

### What Was Implemented
- Registered the `bmp` protocol provider on `show rib` in `internal/component/bgp/plugins/bmp/register.go` (`init`) and `internal/component/bgp/plugins/bmp/show_rib_provider.go` (`bmpRIBProvider`, `bmpRIBProviderKeys`, `bmpRIBProviderViews`, `bmpRIBProviderRedirect`, `registerBMPProviderAnswer`) with hidden RPC `request bmp rib provider-query` (`ze-bgp:bmp-rib-provider-query`), keys `peer`, `asn`, `path`, `regexp`, `community`, views `status`, `summary`, `count`, `graph`, empty `Families` (all registered BGP families accepted), leftover-word redirects, and unified `show rib` answer shape/columns/address-fields/table-cells.
- Added the hidden YANG node `request bmp rib provider-query` (`ze:hidden true`, `ze:command "ze-bgp:bmp-rib-provider-query"`, `ze:task-support forbidden`) to `internal/component/bgp/plugins/bmp/yang/ze-bmp-cmd.yang` and updated `internal/component/plugin/all/testdata/wire-methods.snapshot`.
- Registered the engine-side RPC handler `forwardBMPRIBProviderQuery` in `internal/component/bgp/plugins/bmp/cmd_show.go` (`init`, no `PluginCommand`) forwarding to `bgp-rib`'s `request bgp rib query-routes` via `ForwardToPluginWithPipe` with `| limit protocol bmp` and all received operations unchanged, answering even when `bgp-bmp` is not running (AC-12).
- Added monitored-peer `| limit asn` resolution in `internal/component/bgp/plugins/bmp/show_rib_provider.go` (`parseBMPASNFilter`, `matchBMPPeerKeys`, `queryBMPMonitoredPeers`, `bmpNoMatchingPeerSentinel`) and `internal/component/bgp/plugins/bmp/cmd_show_view.go` (`parseBMPShowPipe`, `branchCommand`), resolving monitored peers and pre-/post-policy feeds across internal and forked `bgp-bmp`/`bgp-rib` processes.
- Replaced `show bmp | rib`'s dispatch of deleted `show bgp rib | limit protocol bmp` with `DispatchCommandArgs` to `request bgp rib query-routes` (`cmd_show_view.go` `branchCommand`), and replaced `cli:show bgp rib` with `cli:request bgp rib query-routes` in `bmpBusSends` (`register.go`).
- Updated BMP comments, examples, doctor fixes, and tests (`bmp_stage4_test.go`, `error_report.go`, `register_doctor_codes.go`, `state.go`, `state_test.go`, `cmd_show_view.go`, `test/plugin/bus-send-operation-capability.ci`, `test/plugin/bmp-lg-http-routes.ci`), and added unit tests (`show_rib_provider_test.go`, `yang/provider_schema_test.go`) and functional tests (`show-rib-bmp-provider.ci`, `show-rib-bmp-provider-forked.ci`, `show-rib-bmp-without-bmp-plugin.ci`, `show-rib-bmp-shared-keys-views.ci`) in `e78b5dc8b7`.

### Bugs Found/Fixed
- **R1 `code-1` (`| limit asn` on BMP routes):** `bgp-rib` holds injected BMP routes under peer keys without monitored-peer AS metadata, so forwarding `| limit asn` raw to `bgp-rib` returned zero routes. Fixed in `e78b5dc8b7` by resolving `| limit asn` against `show bmp | get peers` (in `forwardBMPRIBProviderQuery` via `queryBMPMonitoredPeers` + `matchBMPPeerKeys`, and in `branchCommand` from `bp.state.peerRows()`), intersecting any `| limit peer`, expanding pre-/post-policy feeds, and sending `bmpNoMatchingPeerSentinel` when zero peers match or `bgp-bmp` is absent. Covered by `TestBMPProviderLimitASNResolvesPeersAndFeeds`, `TestBMPRIBBranchLimitASN`, and `test/plugin/show-rib-bmp-provider.ci` seq 23-25.

### Documentation Updates
- `features/bmp-delivery.md`: Added `show-rib-bmp-provider.ci`, `show-rib-bmp-provider-forked.ci`, `show-rib-bmp-without-bmp-plugin.ci`, `show-rib-bmp-shared-keys-views.ci` to `Real-path tests` and updated `Doc review` in `e78b5dc8b7` (anchors: `internal/component/bgp/plugins/bmp/txqueue.go -- txQueueLimitBytes, txQueue`, `internal/component/bgp/plugins/bmp/bmp_locrib.go -- emitReplayRequest, handleReplayComplete, closeDumpFamilies, locRIBDumpIdleTimeout`).
- `internal/component/bgp/plugins/bmp/README.md`: Added the `bmp` protocol provider on `show rib` (`show rib bmp`, `show rib | limit protocol bmp`, engine-side hidden RPC `request bmp rib provider-query`) in `e78b5dc8b7`.
- `docs/guide/bmp.md`: Updated CLI Commands, Looking Glass Integration, API Endpoints, and Route Lifecycle (`ze show rib bmp`, `show rib | limit protocol bmp`, `ze show rib bmp | limit peer <key>`, `ze show bmp | rib`) in `e78b5dc8b7` (anchors: `bmp/bmp.go -- bmpPlugin`, `bmp/yang/ze-bmp-conf.yang -- YANG config`, `rib/rib_inject.go -- handleInjectWireRoute, repairInjectedAttrs`, `rib/rib_inject_report.go -- reportInjectedUpdateMalformed, injectMalformedLimiter`).
- `docs/guide/command-reference.md`: Updated `show bmp | peers` row to reference `show rib bmp | limit peer` in `e78b5dc8b7` (anchor: `internal/component/bgp/plugins/bmp/cmd_show.go -- ForwardToPlugin proxy`).
- `docs/guide/command-catalogue.md`: Regenerated `show bmp` description/examples and `show rib` protocol `bmp` keys/views (`limit <peer|asn|path|regexp|community>`, `status`, `summary`, `count`, `graph`) in `e78b5dc8b7`.
- `docs/architecture/api/birdwatcher-compat.md`: Updated `routes/bmp/{name}` command to `show rib | limit protocol bmp | limit peer <name>` in `e78b5dc8b7` (anchor: `internal/component/bgp/plugins/bmp/bmp.go -- bmpPeerKey, bmpFeedKey`).
- `docs/architecture/cli/command-verbs.md`: Updated protocol RIB example to `show rib bmp` and `show rib bmp | advertised` refusal in `e78b5dc8b7`.
- `website/changes/fragments/show-rib-6-bmp.md`: Created operator-facing news fragment for closure (`spec: show-rib-6-bmp`, `topic: BMP`, `feature: bmp-delivery`).
- `./bin/le-show-rib/le doc check all`: All in-repo checks passed (574 YANG commands validated including `ze-bgp:bmp-rib-provider-query`, all source anchors clean, rules render/round-trip/digest clean, 3189 digest anchors resolved); only external sibling-checkout drift checks (`../wiki/command-catalog.md`, `../gh-pages/data/cli-commands.json`) failed due to sandbox isolation outside the workspace (listed in Owed commands).

### Deviations from Plan
- **Monitored-peer `| limit asn` resolution:** The original spec assumed forwarding `| limit asn` directly to `bgp-rib` would narrow BMP routes, whereas `bgp-rib` stores injected BMP routes without monitored-peer AS numbers. `forwardBMPRIBProviderQuery` now queries `show bmp | get peers` only when `| limit asn` is present (preserving AC-12 zero-dependency on `bgp-bmp` for all other queries) and rewrites matched peers/feeds into `| limit peer` selectors (or `bmpNoMatchingPeerSentinel`). `show bmp | rib` shares the same `matchBMPPeerKeys` helper.
- **`show-rib-bmp-shared-keys-views.ci`:** Added alongside the three planned `show-rib-bmp-*` `.ci` tests to exercise every shared `show rib` key and view over two-family BMP rows end-to-end.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Initial provider handler forwarded `\| limit asn` straight to `bgp-rib`'s protocol pipeline | `bgp-rib`'s `ribInPool[bmpProtocolID]` holds composite peer keys without monitored-peer AS metadata, so `\| limit asn` matched zero BMP routes | Implementation Review Gate R1 (`code-1`) | Added `queryBMPMonitoredPeers` + `matchBMPPeerKeys` in `show_rib_provider.go` and `cmd_show_view.go`, plus `TestBMPProviderLimitASNResolvesPeersAndFeeds`, `TestBMPRIBBranchLimitASN`, and `show-rib-bmp-provider.ci` seq 23-25 |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| `bgp-bmp` registers the `bmp` provider on `show rib` (`show rib bmp`, `show rib \| limit protocol bmp`) with hidden engine-side RPC `request bmp rib provider-query` | Done | `internal/component/bgp/plugins/bmp/register.go` (`init`), `show_rib_provider.go` (`bmpRIBProvider`, `registerBMPProviderAnswer`), `cmd_show.go` (`init`), `yang/ze-bmp-cmd.yang` | Registered engine-side with no `PluginCommand`; compiled out without `ze_bmp` |
| Unified D-3 row and E-5 envelope over `bgp-rib`'s `bmp` namespace via `request bgp rib query-routes` | Done | `internal/component/bgp/plugins/bmp/show_rib_provider.go` (`forwardBMPRIBProviderQuery`), `internal/component/bgp/plugins/rib/rib_inject.go` (`showProtocolPipeline`, `parseProtocolOperations`) | Shared keys/views and BMP keys/views all answered; `\| limit asn` resolved via `queryBMPMonitoredPeers` + `matchBMPPeerKeys` |
| `show bmp \| rib` (`\| get rib`, `show bmp rib`) converted to dispatch `request bgp rib query-routes` with `\| limit protocol bmp` | Done | `internal/component/bgp/plugins/bmp/cmd_show_view.go` (`branchCommand`, `parseBMPShowPipe`), `register.go` (`bmpBusSends`) | Shares one producer with provider; `cli:request bgp rib query-routes` replaces `cli:show bgp rib` |
| BMP comments, examples, doctor fixes, `.ci` tests, and docs converted off `show bgp rib \| limit protocol bmp` | Done | `bmp/{state,error_report,register_doctor_codes,cmd_show_view,bmp_stage4_test,state_test}.go`, `test/plugin/{bus-send-operation-capability,bmp-lg-http-routes}.ci`, `docs/guide/{bmp,command-reference,command-catalogue}.md`, `docs/architecture/{api/birdwatcher-compat,cli/command-verbs}.md`, `features/bmp-delivery.md`, `bmp/README.md` | Zero remaining live `show bgp rib \| limit protocol bmp` senders |
| No backward compatibility to deleted `show bgp rib \| limit protocol bmp` | Done | `internal/component/bgp/plugins/bmp/show_rib_provider.go`, `cmd_show_view.go`, `register.go` | Deleted spelling receives ordinary command refusal |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `test/plugin/show-rib-bmp-provider.ci` seq 6-10 (80/80 `stress-repro`), `internal/component/bgp/plugins/rib/rib_inject.go` (`showProtocolPipeline`, `newRoutesDocument`) | Identical D-3 JSON envelope (`routes-total:5`, `prefixes-total:4`, `routes-selected:0`, `protocol:"bmp"`, `selected:false`, `table:null`, `distance:null`, `route-type:null`, `interface:null`, `hidden:false`, `hidden-reason:null`, `ecmp-paths:null`, BGP attributes under `attributes`) across `show rib bmp`, `show rib \| limit protocol bmp`, and `show bmp \| rib` |
| AC-2 | Done | `TestBMPProviderDeclared`, `TestBMPProviderLimitASNResolvesPeersAndFeeds`, `TestBMPRIBBranchLimitASN`, `test/plugin/show-rib-bmp-provider.ci` seq 11-26, `test/plugin/show-rib-bmp-shared-keys-views.ci` seq 5-11 (80/80 `stress-repro`) | All 5 BMP keys (`peer` incl. pre/post feeds, `asn`, `path`, `regexp`, `community`) and all shared keys (`family`, `prefix`, `exact`, `covering`, `longest-match`, `longer`, `next-hop`, `table default` empty envelope) verified; `\| limit family ipv4` refused with `fix: show rib bmp \| limit family ipv4/unicast`; invalid `asn` refused with `fix:` |
| AC-3 | Done | `TestBMPProviderDeclared`, `test/plugin/show-rib-bmp-provider.ci` seq 27-32, `test/plugin/show-rib-bmp-shared-keys-views.ci` seq 15-19 (80/80 `stress-repro`) | `\| count`, `\| histogram`, `\| graph`, `\| status`, `\| summary` all answer over BMP rows |
| AC-4 | Done | `TestBMPProviderQueryForwardsToRIB`, `test/plugin/show-rib-bmp-provider.ci` seq 27, 33-35, `test/plugin/show-rib-bmp-shared-keys-views.ci` seq 12-16 (80/80 `stress-repro`) | `\| best`, `\| hidden`, `\| ecmp` answer empty D-3 envelopes (`routes:[]`, `routes-total:0`, `routes-selected:0`); `\| totals` answers per-family `bmp` counters |
| AC-5 | Done | `TestBMPProviderDeclared`, `test/plugin/show-rib-bmp-provider.ci` seq 36-37, `test/plugin/show-rib-bmp-shared-keys-views.ci` seq 20-21 (80/80 `stress-repro`) | BGP-only views (`received`, `advertised`, `sent-received`, `candidates`, `reason`, `adj-rib-in`, `pre-policy`) and keys (`community-list`, `as-path-list`) absent from BMP provider and refused at partition naming `bgp` |
| AC-6 | Done | `TestBMPRIBBranchQueriesRIB`, `test/plugin/show-rib-bmp-provider.ci` seq 7-9 (80/80 `stress-repro`) | `show bmp \| rib`, `show bmp \| get rib`, and `show bmp rib` dispatch `request bgp rib query-routes` with `protocol bmp` and never dispatch `show rib` or `request bmp rib provider-query` |
| AC-7 | Done | `test/plugin/show-rib-bmp-provider-forked.ci` seq 5-20 (80/80 `stress-repro`) | Both `bgp-rib` and `bgp-bmp` verified `"process-mode":"external"`; identical D-3 JSON, shared keys, views, and `show bmp \| rib` across processes |
| AC-8 | Done | `internal/component/plugin/all/all_ze_bmp.go` (`//go:build ze_bgp && ze_bmp`), `internal/component/bgp/plugins/bmp/register.go` (`init`), `yang/provider_schema_test.go`, `git grep` | Only `internal/component/bgp/plugins/bmp` registers `bmpRIBProvider` and owns `ze-bmp-cmd.yang`; `all_ze_bmp.go` gates the blank import on `ze_bgp && ze_bmp`, so builds without `ze_bmp` hold no `bmp` provider |
| AC-9 | Done | `git grep -n 'limit protocol bmp'` and `git grep -n 'show bgp rib'` over BMP code/docs/tests | Zero live `show bgp rib \| limit protocol bmp` callers remain outside history records; only negative-test literals in `show_rib_provider_test.go` and `internal/component/lg/ribfake_test.go` (`TestLGTestDoubleRefusesDeletedSpelling`) |
| AC-10 | Done | `TestBMPProviderDeclared`, `TestBMPCmdSchemaOwnsRIBProviderQuery`, `test/plugin/show-rib-bmp-provider.ci` seq 38 (80/80 `stress-repro`) | Registered from `bmp` `init()` engine-side (`ze:hidden true`); typing `request bmp rib provider-query` exits 1 with `fix: show rib \| limit protocol bmp` |
| AC-11 | Done | `TestBMPBusSendsQueryRoutes`, `test/plugin/bus-send-operation-capability.ci` seq 13-15, `test/plugin/show-rib-bmp-provider-forked.ci` seq 7 | `bmpBusSends` holds `cli:request bgp rib query-routes` and no `cli:show bgp rib`; Run 2 configures `environment bmp`, verifies `show bmp`, `show bmp \| rib`, and `show rib bmp` return `203.0.113.0/24` |
| AC-12 | Done | `TestBMPProviderQueryForwardsToRIB`, `test/plugin/show-rib-bmp-without-bmp-plugin.ci` seq 6-11 (80/80 `stress-repro`) | Confirmed `bgp-bmp` absent from `show system subsystem list`; `show rib bmp` and `show rib \| limit protocol bmp` return injected `203.0.113.0/24` D-3 envelope, `\| totals`, and empty `\| best` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestBMPProviderDeclared` | Done | `internal/component/bgp/plugins/bmp/show_rib_provider_test.go` (`TestBMPProviderDeclared`) | PASS (`e78b5dc8b7`) |
| `TestBMPProviderQueryForwardsToRIB` | Done | `internal/component/bgp/plugins/bmp/show_rib_provider_test.go` (`TestBMPProviderQueryForwardsToRIB`) | PASS (`e78b5dc8b7`) |
| `TestBMPBusSendsQueryRoutes` | Done | `internal/component/bgp/plugins/bmp/show_rib_provider_test.go` (`TestBMPBusSendsQueryRoutes`) | PASS (`e78b5dc8b7`) |
| `TestBMPRIBBranchQueriesRIB` | Done | `internal/component/bgp/plugins/bmp/show_rib_provider_test.go` (`TestBMPRIBBranchQueriesRIB`) | PASS (`e78b5dc8b7`) |
| `TestBMPProviderLimitASNResolvesPeersAndFeeds` (added) | Done | `internal/component/bgp/plugins/bmp/show_rib_provider_test.go` (`TestBMPProviderLimitASNResolvesPeersAndFeeds`) | PASS (`e78b5dc8b7`) |
| `TestBMPRIBBranchLimitASN` (added) | Done | `internal/component/bgp/plugins/bmp/show_rib_provider_test.go` (`TestBMPRIBBranchLimitASN`) | PASS (`e78b5dc8b7`) |
| `TestBMPCmdSchemaOwnsRIBProviderQuery` (added) | Done | `internal/component/bgp/plugins/bmp/yang/provider_schema_test.go` (`TestBMPCmdSchemaOwnsRIBProviderQuery`) | PASS (`e78b5dc8b7`) |
| `show-rib-bmp-provider.ci` | Done | `test/plugin/show-rib-bmp-provider.ci` | PASS 80/80 `stress-repro` under 32 CPU burners |
| `show-rib-bmp-provider-forked.ci` | Done | `test/plugin/show-rib-bmp-provider-forked.ci` | PASS 80/80 `stress-repro` under 32 CPU burners |
| `show-rib-bmp-without-bmp-plugin.ci` | Done | `test/plugin/show-rib-bmp-without-bmp-plugin.ci` | PASS 80/80 `stress-repro` under 32 CPU burners |
| `show-rib-bmp-shared-keys-views.ci` (added) | Done | `test/plugin/show-rib-bmp-shared-keys-views.ci` | PASS 80/80 `stress-repro` under 32 CPU burners |
| `bus-send-operation-capability.ci` | Done | `test/plugin/bus-send-operation-capability.ci` | Converted in `e78b5dc8b7` (seq 13-15) |
| `bmp-lg-http-routes.ci`, `bmp-lg-ingest.ci`, `bmp-lg-disconnect.ci` | Done | `test/plugin/bmp-lg-*.ci` | Converted/verified in `e78b5dc8b7` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/bgp/plugins/bmp/` (`show_rib_provider.go`, `show_rib_provider_test.go`, `cmd_show.go`, `cmd_show_view.go`, `register.go`, `state.go`, `state_test.go`, `bmp_stage4_test.go`, `error_report.go`, `register_doctor_codes.go`, `README.md`, `yang/ze-bmp-cmd.yang`, `yang/provider_schema_test.go`) | Done | Landed in `e78b5dc8b7` under declared subsystem `internal/component/bgp/plugins/bmp` |
| `internal/component/plugin/all/testdata/wire-methods.snapshot` | Done | Added `ze-bgp:bmp-rib-provider-query` in `e78b5dc8b7` |
| `test/plugin/{show-rib-bmp-provider,show-rib-bmp-provider-forked,show-rib-bmp-without-bmp-plugin,show-rib-bmp-shared-keys-views,bus-send-operation-capability,bmp-lg-http-routes}.ci` | Done | Landed in `e78b5dc8b7` |
| `features/bmp-delivery.md`, `docs/guide/{bmp,command-reference,command-catalogue}.md`, `docs/architecture/{api/birdwatcher-compat,cli/command-verbs}.md`, `website/data/command-equivalents.json` | Done | Updated in `e78b5dc8b7` |
| `website/changes/fragments/show-rib-6-bmp.md` | Done | Added for closure |

### Audit Summary
- **Total items:** 35 (5 Task requirements, 12 ACs, 13 TDD/functional tests, 5 file groups)
- **Done:** 35
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0 (2 refinements recorded in Deviations: engine-side `| limit asn` resolution via `show bmp | get peers` and additional `show-rib-bmp-shared-keys-views.ci` test)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| `bgp-bmp` registers the `bmp` provider on `show rib` so `show rib bmp` and `show rib \| limit protocol bmp` answer BMP's monitored routes in the unified D-3/E-5 envelope | Unit + functional tests | `TestBMPProviderDeclared`, `TestBMPProviderQueryForwardsToRIB`, `TestBMPProviderLimitASNResolvesPeersAndFeeds`, `TestBMPCmdSchemaOwnsRIBProviderQuery` PASS; `test/plugin/show-rib-bmp-provider.ci` & `show-rib-bmp-shared-keys-views.ci` PASS 80/80 `stress-repro` under 32 CPU burners on Mac |
| `show bmp \| rib` (`\| get rib`, `show bmp rib`) answers identically through `request bgp rib query-routes` under `cli:request bgp rib query-routes`, both in-process and with `bgp-bmp` + `bgp-rib` forked | Unit + functional tests | `TestBMPRIBBranchQueriesRIB`, `TestBMPBusSendsQueryRoutes`, `TestBMPRIBBranchLimitASN` PASS; `test/plugin/show-rib-bmp-provider.ci` seq 7-9 & `test/plugin/show-rib-bmp-provider-forked.ci` seq 5-20 PASS 80/80 `stress-repro`; `test/plugin/bus-send-operation-capability.ci` seq 13-15 converted; `bmp-locrib-dump-order.ci` & `bmp-locrib-forked-rib.ci` PASS on Linux (`claude`) |
| Engine-side provider answers injected BMP routes even when `bgp-bmp` is not configured or running | Unit + functional tests | `TestBMPProviderQueryForwardsToRIB` PASS; `test/plugin/show-rib-bmp-without-bmp-plugin.ci` seq 6-11 PASS 80/80 `stress-repro` under 32 CPU burners on Mac |
| BMP comments, examples, `.ci` tests, and docs converted to `show rib bmp` with no backward-compatibility shim for `show bgp rib \| limit protocol bmp` | Grep + doc check + negative tests | `git grep -n 'limit protocol bmp'` and `git grep -n 'show bgp rib'` confirm 0 live senders in BMP scope; `show-rib-bmp-provider.ci` seq 36-38 prove BGP-only view refusals and hidden RPC refusal; `./bin/le-show-rib/le doc check all` in-repo checks clean (574 YANG commands validated) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None | All in-scope deliverables and AC-1..AC-12 landed in `e78b5dc8b7` | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/show-rib-6-bmp-f52ea00f-b50d-44eb-98d6-2d1ee3f3ae96.md` |
| `./le spec review check` | `review_gate: OK (0 code files, clean, hashes match tmp/review/show-rib-6-bmp-f52ea00f-b50d-44eb-98d6-2d1ee3f3ae96.md)` |
| Rounds | 2 (implementation R1 + R2 CLEAN on `e78b5dc8b7`, plus independent inline closure `/ze-review` + `/ze-review-spec`) |
| Reviewer lenses used | Inline `/ze-review` (wiring, functional tests, doc drift, design-documents lens over all 5 derived design docs, removed-behavior, logic/guards, security/allocation, Ze Go style 7-question pass) + `/ze-review-spec` (AC-1..AC-12, Task, TDD plan, wiring, census, docs); `./bin/le-show-rib/le test weakened check base e78b5dc8b7~1` (`clean`, 311 test files); `./bin/le-show-rib/le repo check` (0 issues in Spec 6 files; 3 pre-existing unrelated firewall/addressgroup allowlist issues) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| code-1 | BLOCKER (R1) | `show rib bmp \| limit asn` forwarded raw to `bgp-rib`, returning 0 routes because `bgp-rib` lacks BMP monitored-peer AS metadata | `internal/component/bgp/plugins/bmp/show_rib_provider.go`, `cmd_show_view.go` | Fixed in `e78b5dc8b7` (`queryBMPMonitoredPeers`, `matchBMPPeerKeys`, `bmpNoMatchingPeerSentinel`, `TestBMPProviderLimitASNResolvesPeersAndFeeds`, `TestBMPRIBBranchLimitASN`, `show-rib-bmp-provider.ci` seq 23-25); independently verified CLEAN in R2 and inline closure review |
| none (R2 / closure) | NOTE | `queryBMPMonitoredPeers` returns `([]monitoredPeer, bool, error)` whose `bool` is discarded by its sole caller `forwardBMPRIBProviderQuery`; non-blocking style NOTE on already-landed code | `internal/component/bgp/plugins/bmp/show_rib_provider.go` (`queryBMPMonitoredPeers`) | Non-blocking NOTE; 0 BLOCKER, 0 ISSUE |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/bgp/plugins/bmp/show_rib_provider.go` | Yes | `-rw-r--r--@ 1 thomas staff 16207 17 Dec 23:44 internal/component/bgp/plugins/bmp/show_rib_provider.go` |
| `internal/component/bgp/plugins/bmp/show_rib_provider_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 28107 17 Dec 22:11 internal/component/bgp/plugins/bmp/show_rib_provider_test.go` |
| `internal/component/bgp/plugins/bmp/yang/provider_schema_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 2044 17 Dec 16:02 internal/component/bgp/plugins/bmp/yang/provider_schema_test.go` |
| `test/plugin/show-rib-bmp-provider.ci` | Yes | `-rw-r--r--@ 1 thomas staff 17613 17 Dec 21:43 test/plugin/show-rib-bmp-provider.ci` |
| `test/plugin/show-rib-bmp-provider-forked.ci` | Yes | `-rw-r--r--@ 1 thomas staff 10365 17 Dec 22:07 test/plugin/show-rib-bmp-provider-forked.ci` |
| `test/plugin/show-rib-bmp-without-bmp-plugin.ci` | Yes | `-rw-r--r--@ 1 thomas staff 5037 17 Dec 20:35 test/plugin/show-rib-bmp-without-bmp-plugin.ci` |
| `test/plugin/show-rib-bmp-shared-keys-views.ci` | Yes | `-rw-r--r--@ 1 thomas staff 10060 17 Dec 21:44 test/plugin/show-rib-bmp-shared-keys-views.ci` |
| `test/plugin/bus-send-operation-capability.ci` | Yes | `-rw-r--r--@ 1 thomas staff 6215 17 Dec 19:03 test/plugin/bus-send-operation-capability.ci` |
| `test/plugin/bmp-lg-http-routes.ci`, `bmp-lg-ingest.ci`, `bmp-lg-disconnect.ci` | Yes | `ls -la`: `bmp-lg-http-routes.ci` (2605 B), `bmp-lg-ingest.ci` (2552 B), `bmp-lg-disconnect.ci` (1708 B) |
| `website/changes/fragments/show-rib-6-bmp.md` | Yes | Created in closure; front matter `spec: show-rib-6-bmp`, `topic: BMP`, `feature: bmp-delivery`, 6 ordered headings |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | `show rib bmp`, `show rib \| limit protocol bmp`, `show bmp \| rib` return identical D-3/E-5 JSON envelope and row contract | Read `test/plugin/show-rib-bmp-provider.ci` seq 6-10 (80/80 `stress-repro` PASS) and `internal/component/bgp/plugins/rib/rib_inject.go` (`showProtocolPipeline`, `newRoutesDocument`) |
| AC-2 | All 5 BMP keys + shared keys narrow rows; `\| limit family ipv4` refused with `ipv4/unicast`; `\| limit table default` empty | Read `show_rib_provider.go` (`bmpRIBProviderKeys`, `forwardBMPRIBProviderQuery`, `matchBMPPeerKeys`), `TestBMPProviderDeclared`, `TestBMPProviderLimitASNResolvesPeersAndFeeds`, `show-rib-bmp-provider.ci` seq 11-26, `show-rib-bmp-shared-keys-views.ci` seq 5-11 (80/80 `stress-repro` PASS) |
| AC-3 | `\| count`, `\| histogram`, `\| graph`, `\| status`, `\| summary` answer over BMP rows | Read `show_rib_provider.go` (`bmpRIBProviderViews`), `TestBMPProviderDeclared`, `show-rib-bmp-provider.ci` seq 27-32, `show-rib-bmp-shared-keys-views.ci` seq 15-19 (80/80 `stress-repro` PASS) |
| AC-4 | `\| best`, `\| hidden`, `\| ecmp` answer empty D-3 envelopes; `\| totals` answers per-family `bmp` counters | Read `TestBMPProviderQueryForwardsToRIB`, `show-rib-bmp-provider.ci` seq 27, 33-35, `show-rib-bmp-shared-keys-views.ci` seq 12-16 (80/80 `stress-repro` PASS) |
| AC-5 | BGP-only scopes and policy-list keys refused at partition naming `bgp` | Read `show_rib_provider.go` (`bmpRIBProviderKeys`, `bmpRIBProviderViews`), `TestBMPProviderDeclared`, `show-rib-bmp-provider.ci` seq 36-37, `show-rib-bmp-shared-keys-views.ci` seq 20-21 (80/80 `stress-repro` PASS) |
| AC-6 | `show bmp \| rib`, `\| get rib`, `show bmp rib` answer via `request bgp rib query-routes` with `protocol bmp`, no self-dispatch | Read `cmd_show_view.go` (`branchCommand`), `TestBMPRIBBranchQueriesRIB`, `show-rib-bmp-provider.ci` seq 7-9 (80/80 `stress-repro` PASS) |
| AC-7 | Identical answers with both `bgp-bmp` and `bgp-rib` forked (`process separate`) | Read `test/plugin/show-rib-bmp-provider-forked.ci` seq 5-20 (confirms both `"process-mode":"external"`, 80/80 `stress-repro` PASS) |
| AC-8 | Build without `ze_bmp` holds no `bmp` provider | `git grep -n 'request bmp rib provider-query\|bmp-rib-provider-query\|bmpRIBProvider'` hits only `internal/component/bgp/plugins/bmp/` and `wire-methods.snapshot`; `internal/component/plugin/all/all_ze_bmp.go` has `//go:build ze_bgp && ze_bmp` |
| AC-9 | Every owned census row converted; zero live `show bgp rib \| limit protocol bmp` | `git grep -n 'limit protocol bmp'` and `git grep -n 'show bgp rib'` over BMP code/docs/tests confirm 0 live senders (only negative-test assertions in `show_rib_provider_test.go` and `internal/component/lg/ribfake_test.go` `TestLGTestDoubleRefusesDeletedSpelling`) |
| AC-10 | Provider registered from `bmp` `init()` engine-side; direct `request bmp rib provider-query` refused with `fix: show rib \| limit protocol bmp` | Read `register.go` (`init`), `cmd_show.go` (`init`), `yang/ze-bmp-cmd.yang` (`provider-query`), `TestBMPProviderDeclared`, `TestBMPCmdSchemaOwnsRIBProviderQuery`, `show-rib-bmp-provider.ci` seq 38 |
| AC-11 | `bmpBusSends` declares `cli:request bgp rib query-routes` and no `cli:show bgp rib`; `bus-send-operation-capability.ci` Run 2 proves `show bmp`, `show bmp \| rib`, `show rib bmp` | Read `register.go` (`bmpBusSends`), `TestBMPBusSendsQueryRoutes`, `git show e78b5dc8b7 -- test/plugin/bus-send-operation-capability.ci` (seq 13-15), `show-rib-bmp-provider-forked.ci` seq 7 |
| AC-12 | Engine-side provider answers injected BMP routes when `bgp-bmp` is not configured or running | Read `cmd_show.go` (`init`), `show_rib_provider.go` (`forwardBMPRIBProviderQuery`), `TestBMPProviderQueryForwardsToRIB`, `test/plugin/show-rib-bmp-without-bmp-plugin.ci` seq 6-11 (80/80 `stress-repro` PASS) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `show rib bmp`, `show rib \| limit protocol bmp`, `show bmp \| rib` (in-process) | `test/plugin/show-rib-bmp-provider.ci` | Yes (read full file: real BMP TCP feeder -> `bgp-bmp` -> `bgp-rib`, SSH `ze cli` seq 4-38 covering AC-1..AC-6, AC-10, user story 1; 80/80 `stress-repro` PASS) |
| `show rib bmp` with `bgp-bmp` not running | `test/plugin/show-rib-bmp-without-bmp-plugin.ci` | Yes (read full file: no BMP config block, confirms `bgp-bmp` absent at seq 6, external endpoint injects `203.0.113.0/24`, verifies `show rib bmp` & `show rib \| limit protocol bmp` seq 7-11; 80/80 `stress-repro` PASS) |
| Same with `bgp-bmp` and `bgp-rib` forked (`process separate`) | `test/plugin/show-rib-bmp-provider-forked.ci` | Yes (read full file: confirms both `"process-mode":"external"` at seq 5, verifies `show rib bmp`, `show rib \| limit protocol bmp`, `show bmp \| rib`, shared keys/views, and refusal seq 6-20; 80/80 `stress-repro` PASS) |
| Shared `show rib` keys and views on two-family BMP rows | `test/plugin/show-rib-bmp-shared-keys-views.ci` | Yes (read full file: real BMP TCP feeder with IPv4+IPv6 routes, verifies all shared keys/views and BGP-scope refusals seq 4-21; 80/80 `stress-repro` PASS) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Read `internal/component/bgp/plugins/rib/rib_inject.go` (`showProtocolPipeline`, `parseProtocolOperations`), `show_rib_protocol_pipeline_test.go` (`TestProtocolPipelineSharedLimitKeys`, `TestProtocolPipelineSharedViews`), and `show-rib-bmp-shared-keys-views.ci` (80/80 `stress-repro` PASS) |
| A-2 | confirmed | `cmd_show_view.go` (`branchCommand`, `DispatchCommandArgs`) verified in `show-rib-bmp-provider.ci` seq 7-9 and `show-rib-bmp-provider-forked.ci` seq 7 (80/80 `stress-repro` PASS) |
| A-3 | confirmed | `git grep -n 'limit protocol bmp'` and `git grep -n 'show bgp rib'` over tracked tree outside `plan/`, `website/changes/`, `standards/` confirm zero remaining live `show bgp rib \| limit protocol bmp` callers |
| A-4 | confirmed | `TestInjectedRowTableNullSelectedFalse` (`internal/component/bgp/plugins/rib/show_rib_facts_test.go`) and `show-rib-bmp-provider.ci` seq 10 / `show-rib-bmp-without-bmp-plugin.ci` seq 9 confirm `"table":null` and `"selected":false` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| 1. Feature list (`features/bmp-delivery.md`) | Read `features/bmp-delivery.md`: `Real-path tests` lists all 4 new `show-rib-bmp-*.ci` files and `Doc review` records 2026-12-17 verification | Yes |
| 3 & 15. CLI command & inventory (`docs/guide/command-reference.md`, `docs/guide/command-catalogue.md`) | Verified `e78b5dc8b7` hunks: `command-reference.md` (`show bmp \| peers` names `show rib bmp \| limit peer`), `command-catalogue.md` (`show bmp` and `show rib` protocol `bmp` keys/views); matches `show_rib_provider.go` and `cmd_show_view.go` | Yes |
| 4. API/RPC (`docs/architecture/api/birdwatcher-compat.md`) | Verified `e78b5dc8b7` hunk: `routes/bmp/{name}` names `show rib \| limit protocol bmp \| limit peer <name>`, matching `internal/component/lg/handler_api.go` (`cmdRIBBMPPeer`) | Yes |
| 5. Plugin README (`internal/component/bgp/plugins/bmp/README.md`) | Read `bmp/README.md`: overview and package list document the `bmp` provider on `show rib` and engine-side hidden RPC `request bmp rib provider-query` | Yes |
| 6. User guide (`docs/guide/bmp.md`) | Read `docs/guide/bmp.md`: CLI Commands, Looking Glass Integration, API Endpoints, and Route Lifecycle document `ze show rib bmp`, `show rib \| limit protocol bmp`, and `ze show bmp \| rib` accurately against `show_rib_provider.go` and `cmd_show_view.go` | Yes |
| 12. Internal architecture (`docs/architecture/cli/command-verbs.md`) | Verified protocol RIB section documents `show rib bmp` and `show rib bmp \| advertised` refusal | Yes |
| 16 & 17. Source anchors & examples (`./bin/le-show-rib/le doc check all`, `./bin/le-show-rib/le spec citation anchors`) | `./bin/le-show-rib/le doc check all` validated 574 YANG commands (including `ze-bgp:bmp-rib-provider-query`), all source anchors clean, 3189 digest anchors resolved; `git grep -n 'show bgp rib'` over BMP docs returns 0 hits | Yes |
| 2, 7, 8, 9, 10, 11, 13, 14. Non-applicable categories (No) | `git show --name-status e78b5dc8b7` over `internal/component/bgp/plugins/bmp/` confirms no config leaf change, no BMP wire codec change, no `pkg/plugin/` SDK change, no RFC requirement change, no new test runner/metric/route key | Yes |
