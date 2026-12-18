# Spec: show-rib-0-umbrella

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | cli |
| Priority | P2 |
| Subsystem | config-cli |
| Release reason | Rationalising the CLI command tree (one command per subject, old spellings deleted, such as the unified `show rib`) is release work filed under `plan/release/`: the commands that ship in the first release are the ones Ze then supports, so the tree is settled before it ships (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec planning"; Thomas 2026-12-14, transcribed: "This work is a rationalisation before release so that we can make sure it is all support the cli once released") |
| RFC gaps | - |
| Depends | `spec-show-rib-1-command-providers`, `spec-show-rib-2-plugin-declaration`, `spec-show-rib-3-sysrib`, `spec-show-rib-4-bgp-commands`, `spec-show-rib-5-bgp-rib`, `spec-show-rib-6-bmp`, `spec-show-rib-7-ospf`, `spec-show-rib-8-isis`, `spec-show-rib-9-static-connected`, `spec-show-rib-10-kernel-route-keys`, and the BGP sender split children `spec-show-rib-11-bgp-received`, `spec-show-rib-12-bgp-product-senders`, `spec-show-rib-13-bgp-tooling-senders`, `spec-show-rib-14-bgp-example-rename` (the umbrella closes when all children have closed). Not `spec-cli-retired-command-hint`: Thomas (2026-12-14, transcribed): "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move" |
| Phase | 4 of 4 (closure ready) |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Split from | `spec-show-rib-every-protocol` |
| Updated | 2026-12-18 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is the umbrella (child 0) of the `show-rib` spec set, which splits `spec-show-rib-every-protocol` (design approved by Thomas on 2026-12-13) into focused child specs that each change only a few subsystems, because the original listed 23 and its spec-edit gates could no longer be paid by one editor. Children 1 to 10 carry the command infrastructure, `sysrib`, each protocol provider, and `show route`; children 11 to 14 split the BGP `show bgp rib` sender directories off child 4 so every BGP change and sender conversion still lands in one commit without exceeding spec-edit reading gates. The set is release work: rationalising the CLI command tree before the first release settles the commands Ze will then support (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec planning"). The umbrella changes no code. It holds what binds several children: the approved shared design (one `show rib`, the `SelectByFirstAccepting` order, `show rib <p>` as sugar for `show rib | limit protocol <p>`, protocol-scoped providers registered by each plugin, the unified `{"routes": [...]}` envelope), the order the children run in, the cross-child decisions and invariants, the before/after table, the alternatives set aside, the documents departed from across the set, and the split table that says which child owns each subsystem and each acceptance criterion of the original. Two rulings since the approval reshape the design and bind every child. Ruling 2 (no backward compatibility, `docs/architecture/api/commands.md` Design decisions row of 2026-12-13, and Thomas 2026-12-14, transcribed: "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move"): every old spelling is deleted and gets Ze's ordinary unknown-word or unknown-command refusal, with no retired-spelling refusal, hint, help line or doc naming it. Ruling 3 (Ze has no users, `ai/META-DECISIONS.md` "Ze is pre-release", Thomas 2026-12-14: "ZE IS NOT IN PRODUCTION ... THERE IS NO USERS TO WORRY ABOUT"): no child carries an authorization-profile migration check, so Choice C-1 of the original has no object.

Ze spreads control-plane routing tables across these commands today, with different path shapes, envelopes (named object vs bare arrays), field names and filtering:

| Command today | Served by | What it answers | Child that replaces it |
|---------------|-----------|-----------------|------------------------|
| `show rib` | `sysrib` | Selected Loc-RIB winner per prefix (bare JSON array) | 3 (`show rib \| best`) |
| `show rib candidates` | `sysrib` | Every Loc-RIB candidate path, nested `paths[]` per prefix | 3 (bare `show rib`) |
| `show nexthop-table` | `sysrib` | Resolved Loc-RIB next-hop table | 3 (`show rib nexthop`) |
| `show ecmp-groups` | `sysrib` | Loc-RIB ECMP next-hop groups | 3 (`show rib \| ecmp`) |
| `show bgp rib` | `bgp-cmd-rib` -> `bgp-rib` / `bgp-adj-rib-in` | BGP's own table, every family (`routes`, except `best` which uses `best-path`) | 4 and 5 (`show rib bgp`) |
| `show bgp rib rpf` | `bgp-cmd-rib` -> `bgp-rib` | Longest-match RPF lookup in the system Loc-RIB | 3 (`show rib rpf`), deleted by 4 and 5 |
| `show ospf route`, `show ospf route fast-reroute`, `show ospf ipv6 route` | `ospf` plugin | OSPFv2/OSPFv3 computed routes and TI-LFA backups | 7 (`show rib ospf`) |
| `show isis route` | `isis` plugin | IS-IS computed routes (`ipv4`/`ipv6` shorthand family) | 8 (`show rib isis`) |
| `show static` | `static` plugin | Configured static routes, named tables, skipped routes | 9 (`show rib static`) |
| (none) | `connected` plugin | Connected interface prefixes | 9 (`show rib connected`) |
| BMP monitored tables through `show bgp rib \| limit protocol bmp` | `bgp-bmp` | BMP monitored routes | 6 (`show rib bmp`) |

`show route` / `show route lookup` (the OS kernel table, `iface`) and `show fib {kernel,vpp,dummy,p4}` (the programmed forwarding plane) stay separate subjects; child 10 aligns the `KernelRoute` JSON keys of `show route` to `prefix`, `next-hop`, `interface`.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/api/commands.md` - "Design decisions": pipe-wins, per-command `| limit` key types, `SelectByFirstAccepting`, `| limit` pre-processing vs `| where` post-processing, view-versus-child refusal, nested `attributes` lookup, the 2026-12-13 no-backward-compatibility row.
  -> Decision: a command path names the subject and stops; scope, presentation and format are pipe operations (2026-08-21).
  -> Decision: `| limit` is always pre-processing before views, and `| where` is post-processing (2026-12-12).
  -> Decision: one word after a command is judged as child command, then declared view, then default selector (`SelectByFirstAccepting`) (2026-12-09, 2026-12-12).
  -> Constraint: every `| limit` key declares its value kind, and Tab completes enumerable kinds from the registry the check reads (2026-12-10).
- [ ] `docs/architecture/cli/output-and-pipes.md` - "Why one rich data tree beats fragmented subcommands", "Lazy server-side evaluation for heavy collections".
  -> Decision: one rich tree per subject, flat row lists with identity fields, named envelope, lazy materialization of heavy protocol tables.
  -> Constraint: bare `show rib` never dumps a protocol-private table unless `| limit protocol <p>` selects that protocol's provider.
- [ ] `docs/architecture/rib/unified-locrib.md` - unified Loc-RIB arbitration and candidate paths.
  -> Constraint: `sysrib` arbitrates across all route-producing protocols without hardcoding protocol names; BGP mirrors its best CIDR path of each family into Loc-RIB, so one unicast prefix can hold up to three BGP rows there — the unicast winner (Instance 0), a configured aggregate (Instance 1) and the labeled-unicast winner mirrored into the unicast family (Instance 2), told apart by `attributes.instance` (child 3 AC-1, child 5 Required Reading).
- [ ] `ai/doors/system.md`.
  -> Constraint: a plugin can run in another process, so every provider is reached through the command dispatcher or DirectBridge, never a plain Go call ("A plugin can run in another process").
  -> Constraint: a compile tag is a boundary: always-on code (`sysrib`, `command`) never imports a gated protocol (`ze_bgp`, `ze_ospf`, `ze_isis`) and reaches it only through a registry the protocol fills from its own `init()`.
  -> Constraint: a change under `pkg/` is a change to a published contract (the Stage 1 `ProtocolProviders` member of child 2).

**Key insights:**
- BGP mirrors only its CIDR winners and configured aggregates into Loc-RIB (up to three BGP rows per unicast prefix: the unicast winner at Instance 0, an aggregate at Instance 1 and the labeled-unicast winner at Instance 2, told apart by `attributes.instance`), never its losing paths or non-CIDR families; OSPF, IS-IS, static and BMP likewise hold paths Loc-RIB never holds. Dispatching `show rib | limit protocol <p>` to `<p>`'s registered provider lets one command reach both the cross-protocol Loc-RIB (bare `show rib`) and each protocol's complete table, without duplicating tables in `sysrib`.
- `show bgp rib rpf` already runs `loc.LPM` against the system Loc-RIB, not BGP's table, so it moves to `sysrib` as `show rib rpf` and works without `ze_bgp`.
- A single named `routes` envelope with flat one-row-per-path rows and nested `attributes` makes generic pipes (`| where`, `| sort`, `| select`, `| count`, `| json`) work the same over every protocol.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/core/redistevents/registry.go` - `ProtocolNames` answers the protocol names registered at the moment of the call, sorted (registration runs in `init()`, so a later caller sees every protocol the binary linked); `ProtocolIDOf` looks one name up. This is the name space every provider is keyed by (D-2) and the set `show rib | limit protocol <TAB>` enumerates.

Every other source file `spec-show-rib-every-protocol` read as evidence is carried, in its own Current Behavior section, by the child that owns its subsystem (that spec's "Source files read" list, divided along the split table below).

**Behavior to preserve (binding on every child):**
- Every query answered today by the commands in the Task table stays answerable through `show rib`, `show rib rpf` or `show rib nexthop`, with no loss of protocol information.
- `show bgp` (sessions, peers, capabilities, statistics, history, summary, status), `clear bgp rib in|out|out-excluding-owner` and `request bgp rib inject|withdraw|fastpath` keep their paths.
- `show route` / `show route lookup` and `show fib *` stay distinct subjects outside `show rib`.
- `| limit` always precedes views (2026-12-12); `| where` always filters the answer.

**Behavior to change (across the set):**
- Bare `show rib` answers every Loc-RIB candidate path flat, one row per path, in the unified envelope, with `selected`, `hidden` and `hidden-reason` marked (child 3).
- `show rib <word>` is judged by `SelectByFirstAccepting` in the order IP address, CIDR prefix, IP prefix fragment, registered protocol name (child 3, judged by child 1's tail judgment).
- `show rib <p>` and `show rib | limit protocol <p>` dispatch to `<p>`'s registered provider and merge `<p>`'s extra `| limit` keys and sugar views (children 1 and 2; providers in 4 to 9).
- Every old spelling is deleted (Ruling 2): `show bgp rib`, `show bgp rib rpf`, `show rib candidates`, `show nexthop-table`, `show ecmp-groups`, `show ospf route`, `show ospf route fast-reroute`, `show ospf ipv6 route`, `show isis route`, `show static`, and the `| sent` view of BGP's table (C-2).
- `show route` aligns its JSON keys to `prefix`, `next-hop`, `interface` (child 10).

## Existing Mechanisms (MANDATORY)

The umbrella extends no mechanism itself; each row names the child that does, so a reader finds the owner.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| System RIB candidates and selected reads | `internal/component/sysrib/candidates.go` `candidateEntryOf`, `internal/component/sysrib/sysrib.go` `showRIB` | `show rib candidates` nests `paths[]` per prefix; `show rib` returns a bare array of selected routes | Does not apply here; child 3 reshapes both into the flat `routes` envelope with `\| best`, `\| hidden`, `\| ecmp` |
| Multi-kind default selector | `internal/component/command/command_scope.go` `SelectByFirstAccepting`, `internal/component/command/tail_judgment.go` `CanonicalLine` | `show bgp rib` uses `SelectByFirstAccepting` for `longest-match`, `exact`, `prefix` | Does not apply here; child 3 registers it on `show rib` with `protocol` as the 4th kind, child 1 owns the judgment and its refusals |
| Pipeline partition and `\| limit` ordering | `internal/component/command/pipe_partition.go` `partitionPipeChain` | Validates command-owned keys and views, refuses `\| limit` after an answer-replacing view | Does not apply here; child 1 merges the selected provider's keys and views |
| Pipe filters, one set per path | `internal/component/command/pipe_filter_plugin.go` `RegisterPluginPipeFilters`, `internal/component/plugin/server/startup.go` `validatePipeDecls` | One operation set per command path, declared only by its owner | Does not apply here; children 1 and 2 add a separate provider registry keyed by `(command, protocol)` and keep `show rib`'s base set `sysrib`'s alone |
| Plugin-to-plugin hidden plumbing RPCs | `internal/component/bgp/plugins/adj_rib_in/rib.go` `commandDecls` (`Hidden`), `pluginserver.Dispatcher.ForwardToPlugin` | `bgp-cmd-rib` forwards views to hidden commands on `bgp-adj-rib-in` | Does not apply here; child 2 forwards `show rib \| limit protocol <p>` to `<p>`'s hidden RPC and refuses its direct operator call |
| Retired spellings | (removed in `56121033c4`) | Removed from the tree | Does not apply anywhere in the set (Ruling 2): no child registers a retired spelling |
| Hiding-word configuration warning | `docs/architecture/api/commands.md` (2026-12-11 and 2026-12-14 rows) | Warns about a configured object named like a child-command word of its selecting command | Not extended (Ruling 2): the derivation stays child-command words only. Since `f3e38d2d71` (`show bgp peer` as its own subject, 2026-12-14 rows), a word after `show bgp` is never a peer, and once child 4 deletes `show bgp rib`, `rib` after `show bgp` is an unknown child word |
| Redistribution protocol registry | `internal/core/redistevents/registry.go` `ProtocolNames`, `ProtocolIDOf` | Answers the protocol names this binary registered from `init()` | Extended by the set, not here: each provider is keyed by its protocol's registered name (D-2), and child 1's completion and child 3's `route-protocol` kind read this registry rather than a list |
| Value kinds | `internal/component/command/value_kind.go`, `internal/component/sysrib/register_value_kind.go` | `route-protocol`, IP address and prefix-fragment kinds live in BGP (`ze_bgp`); `network-prefix` lives in `sysrib` | Does not apply here; child 3 registers the kinds in `sysrib` and deletes the BGP copies in `internal/component/bgp/plugin` in the same change (I-4) |
| Unified route payload and nested attribute lookup | `docs/architecture/api/commands.md` (2026-11-24 row), `internal/component/bgp/plugins/rib/rib_pipeline.go` | `show bgp rib` nests BGP attributes under `attributes`; other producers differ | Does not apply here; the envelope contract is decision D-3 below and child 3's Envelope rules E-1..E-5, each producer child implements it |
| Kernel route display | `internal/component/iface/iface.go` `KernelRoute` | Emits `destination`, `nexthop`, `device` | Does not apply here; child 10 renames the keys |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | D-2 and AC-15 of the original (children 2 to 9): every provider is reached through the command dispatcher, its hidden RPC looked up by exact name among the engine-side RPC handlers (`Dispatcher.Lookup`) first, then among the plugin commands (`ForwardToPluginWithPipe`, DirectBridge in-process, RPC forked) (child 2 D-10), and the Stage 1 declaration is a pure value |
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "A compile tag is a boundary, and code MUST NOT reach across it." | agrees | I-1 and I-2: `sysrib` and `command` import no protocol and reach each one only through the provider registry and `redistevents`, which the protocol fills from its own `init()`; a build without `ze_bgp`, `ze_ospf` or `ze_isis` answers that the provider is absent |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An operator line on any command surface (CLI, SSH, web, REST, gRPC, MCP), such as `show rib`, `show rib 10.1.1.1`, `show rib bgp | limit peer edge1 | advertised | json`, `show rib ospf | fast-reroute`, `show rib rpf ...` or `show rib nexthop`, entering the daemon dispatcher.
- A protocol plugin declaring a `ProtocolProvider` on `show rib` (in-tree during `init()`, external through Stage 1).

### Transformation Path
1. **Registration** (children 1, 2, 3, providers 4 to 9). `sysrib` declares `show rib` open to providers, its shared keys and views, its children `rpf` and `nexthop`, and `SelectByFirstAccepting(longest-match, exact, prefix, protocol)`. Each protocol plugin registers one provider `(command, protocol, hidden RPC, extra keys, extra views, supported families)`; the registry refuses collisions on both sides of the process boundary.
2. **Tail judgment** (child 1). One word after `show rib` is judged as child command, then shared view, then default selector; anything else is refused with the explicit `| limit` fix. A deleted spelling is just such a word (D-5).
3. **Pipeline partition** (child 1). `| limit` before views; `| limit protocol <p>` merges `<p>`'s keys and views; a key or view of another protocol is refused naming its owner.
4. **Authorization** (child 2). On the canonical line `show rib | limit protocol <p> ...` (AC-18 of the original); a direct operator call of a hidden provider RPC is refused.
5. **Dispatch** (child 2, D-10). To the provider's hidden RPC, looked up by exact name: an engine-side RPC handler first (`Dispatcher.Lookup`), then a plugin command (`ForwardToPluginWithPipe`), and a name neither holds answers `forwardRefusal`; the forwarding never re-enters `Dispatch`, so the line is not authorized or provider-selected again. Bare `show rib` and a registered protocol with no provider go to `sysrib`.
6. **Unified answer** (children 3 to 9). Every row answer is the envelope of D-3; residual generic pipes run over `routes`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Plugin -> engine, Stage 1 registration | `ProtocolProviders` member of `pkg/plugin/rpc.DeclareRegistrationInput`, validated in `internal/component/plugin/server` (child 2) | Yes (`TestStage1ProtocolProviderDeclared`, child 2 closed in `36d24fb4a4`) |
| Engine -> plugin, provider dispatch | The provider's hidden RPC by exact name: an engine-side RPC handler (`Dispatcher.Lookup`) first, else a plugin command through `Dispatcher.ForwardToPluginWithPipe`, in-process or forked, else `forwardRefusal`; never re-entering `Dispatch` (child 2 D-10) | Yes (children 2..9 closed; internal and forked provider `.ci` tests verified) |
| Plugin <-> plugin, internal senders | `bgp-bmp`, `bgp-cmd-peer`, `lg`, `api/rest`, `flowspec-firewall` send `show rib` spellings (converted in the same work by the owning children: 3, 4, 5, 6, 7, 8, 9, 10 and BGP sender siblings 11 to 14) | Yes (all 14 children closed; AC-2 `git grep` shows zero unconverted senders) |

### Changed-Wire Census

No wire changes in the umbrella: it changes no code. The census of `spec-show-rib-every-protocol` (search evidence of 2026-12-11 and 2026-12-13: `show bgp rib` in 458 files, `show rib` in 110, `show ospf route` in 29, `show isis route` in 35, `show static` in 25, across `test docs internal cmd demos`) is divided among the children: each child carries both the writer and reader rows of the spellings and payloads it deletes or reshapes and converts every sender in the same work (D-6). For `show bgp rib` alone, whose 458+ file blast radius exceeds one spec's reading budget, children 11 to 14 carry the non-core sender directories and land in the same commit as children 4, 5 and 6.

### Integration Points
- `SelectByFirstAccepting` on `show rib` (child 3), judged in `CanonicalLine` (child 1).
- Protocol provider registry and its Stage 1 twin (children 1 and 2).
- `partitionPipeChain` provider merging (child 1).
- `Dispatcher` canonical-line authorization and provider forwarding (child 2).
- Completer and help over the provider registry and `redistevents` (child 1).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Every query passes tail judgment, partition, canonical authorization and `Dispatcher` (children 1 and 2) |
| No unintended coupling (components stay isolated) | Yes | `sysrib` and `command` import no protocol plugin and name no protocol (I-1) |
| No duplicated functionality (extends existing, does not recreate) | Yes | Existing Mechanisms above; each child extends its row |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Control-plane command answers only |
| Registration over hardcoding, outbound (`ai/rules/plugins.md`) | Yes | Each protocol registers its own provider; a build without a protocol has no provider for it |
| Registration over hardcoding, inbound (`ai/rules/principles.md`) | Yes, to prove at review of children 1 and 3 | Partition, completer and help read the provider registry and `redistevents` (`ProtocolNames`); no list names a protocol |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | No registered `redistevents` protocol name collides with a `show rib` child, a shared view, or an IP form | Original A-1 (production `RegisterProtocol` names) | A protocol name would be shadowed | Child 1 registration collision tests (`TestProtocolProviderRegistrationRefusals`, `TestProtocolProviderChildRecordedAfter`) and all 14 closed children | confirmed |
| A-2 | `rpfLookup` needs no BGP state | Original A-2 (`rpfLookup` runs `loc.LPM`) | `show rib rpf` would need `ze_bgp` | Child 3 `TestShowRibWithoutBGPBuild` (`internal/component/sysrib/show_rib_children_test.go`) | confirmed |
| A-3 | `spec-cli-command-rationalization-families` has already closed (`9a9a9d5485`) and the retired-spelling registry removal has landed (`56121033c4`) | `git log` verified 2026-12-15 | None; no child needs a dependency on either | Checked at review | confirmed |
| A-4 | Each child converts every user of what it deletes or reshapes in the repository in the same commit (I-3, D-6) | `ai/META-DECISIONS.md` "Ze is pre-release" | A test or sender reads a deleted spelling or an old key | Each child's converted suites; fresh umbrella closure AC-2 `git grep` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | High blast radius (458+ files) leaves a sender of a deleted spelling | `./le cli dispatch check` red | I-3: each child converts by script in the same commit; the umbrella closes only on a zero grep |
| R-2 | An IP fragment and a protocol name are confused by the selector | Child 3 selector tests (`fe80`, `dead`, `bgp`, `10.0.`) | Strict IP-fragment grammar; protocol names tried only after the three IP kinds refuse |
| R-3 | A protocol-only key or view leaks into bare `show rib` or another protocol's pipeline | Child 1 partition tests | Merge only on a matching `\| limit protocol <p>` |
| R-4 | A commit deletes a spelling or reshapes an answer before all of its callers are converted | Red test or `./le cli dispatch check` | D-6: every child converts its own senders in the same commit; BGP/BMP children 4, 5, 6 and sender siblings 11 to 14 land in one commit so no intermediate commit breaks a forward or sender |
| R-5 | One value kind registered twice, or both old and new RPF commands answering | Registration panic or duplicate answer | I-4 and I-5 |
| R-6 | Converting `bgp-rib`'s `\| best` and route walks to the unified D-3 row layout adds per-row allocations on million-row tables | Child 5's `bestRowWriter` allocation test red | Keep the streamed walk with one reused row buffer (`bestRowWriter`, child 5) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Operator route inspection, Looking Glass, REST family routes, BMP route view, flowspec-firewall table lookup, the `show bgp` route-count overview, policy and FIB doctor hints, tests reading route JSON. No wire protocol, arbitration or forwarding change |
| How is it reverted? | Standard revert of each child's implementation commit; no persisted configuration or storage format changes |
| Who else touches this path? | `spec-show-bgp-rib-best-row-top-level-fields`, Looking Glass, REST, every protocol plugin (`spec-cli-command-rationalization-families` closed in `9a9a9d5485`; retired-spelling registry removed in `56121033c4`) |

## Wiring Test (MANDATORY -- NOT deferrable)

The umbrella owns no entry point; every wiring row lives in the child named here.

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| `show rib bgp \| limit peer <peer> \| received` | -> | selector, provider merge, forwarding to BGP's hidden RPC | `test/plugin/show-rib-bgp-provider.ci` (child 4) |
| bare `show rib`, `show rib 10.0.0.1`, shared views, `show rib rpf`, `show rib nexthop` | -> | `sysrib` | `show-rib-every-path`, `show-rib-shared-views`, `show-rib-children` (child 3) |
| `show rib ospf`, `show rib isis`, `show rib static`, `show rib connected`, `show rib bmp` | -> | the protocol providers | `show-rib-ospf-provider` (7), `show-rib-isis-provider` (8), `show-rib-static-connected` (9), the BMP provider test named in child 6 |
| External plugin declaring `ProtocolProviders` at Stage 1 | -> | Stage 1 validator and registry | `TestStage1ProtocolProviderDeclared` (child 2) |
| `show route` JSON | -> | `KernelRoute` keys | `TestShowRouteKernelRouteKeys` (child 10) |

## Acceptance Criteria

The umbrella's criteria are the set's own; the criteria of the original are carried by the children (the AC distribution table under "The split").

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Every child of the split table | Each is closed, its acceptance criteria demonstrated; every criterion of `spec-show-rib-every-protocol` that the rulings keep is carried by exactly one child (AC distribution table) | None |
| AC-2 | `git grep` over the tree (code, tests, fixtures, demos, docs, help, MCP schemas) for every deleted spelling of the Task table and for `best-path` | No line sends, documents, hints at or recognises a deleted spelling, and no route answer carries `best-path` (Ruling 2) | A literal inside a test proving the spelling is now an ordinary unknown word or command (D-5), and history records (`plan/learned/`, journal, records, and records of the same kind kept byte for byte: lab recordings, published-site captures and archived specs, such as the three child 13 keeps under its D-3); website posts are not records and carry the current spelling. Three more texts stay: the `## Design decisions` rows that show a deleted spelling, each until Thomas rewords it through `decision-change` (D-7; the rows for `show bgp rib` are listed in child 4's AC-10); the `revision` statements of a command YANG module, its own history; and the set's news fragments, which announce the deletions and must name what they replace |
| AC-3 | Every row of the before/after table below | The "After" spelling answers as the row says; the "Before" spelling gets Ze's ordinary refusal with no replacement named | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Checks why `10.1.1.1` uses OSPF instead of BGP | `show rib 10.1.1.1` -> `\| limit longest-match` -> `sysrib` returns every candidate with `selected` and `hidden` | `test/plugin/show-rib-every-path.ci` (child 3) |
| 2 | Inspects routes advertised to BGP peer `edge1` | `show rib bgp \| limit peer edge1 \| advertised` -> BGP provider | `test/plugin/show-rib-bgp-provider.ci` (child 4) |
| 3 | Inspects OSPFv3 routes and TI-LFA backups | `show rib ospf \| limit family ipv6/unicast`, `show rib ospf \| fast-reroute` | `test/ospf/show-rib-ospf-provider.ci` (child 7) |
| 4 | Inspects skipped static routes and connected prefixes | `show rib static \| skipped`, `show rib connected` | `test/plugin/show-rib-static-connected.ci` (child 9) |
| 5 | Queries the Looking Glass for a neighbor | LG sends `show rib \| limit protocol bgp \| limit peer <peer> \| received` under the user's profile | Converted LG `.ci` tests (children 5 and 12) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| (none in the umbrella) | Every unit test of the original is carried by the child that owns its subsystem (AC distribution table) | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| (none in the umbrella) | The provider-name bound (1-64) is child 2's | | | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| (none in the umbrella) | Stories 1 to 5 are proved by the children's tests named above | | |

### Interop Tests (Scope: protocol)
N-A: no wire-visible protocol behavior changes in any child. Interoplab checkers that send a deleted spelling are converted in the same commit as the child deleting that spelling (I-3, D-6: children 3, 5, 7, 8, 13).

## Subsystems changed
- `plan/release/features` - the umbrella's only change: its own removal once every child has closed. It changes no code; each child names its own subsystems (split table).

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | In the children: deleted command YANG, `show rib rpf`, `show rib nexthop`, each provider's hidden RPC YANG in its own module |
| YANG validation constraints | N-A | No config leaf changes in the set |
| YANG custom validators | N-A | No config leaf changes in the set |
| CLI commands/flags | N-A | In the children |
| CLI grammar (keyword before value) | N-A | In the children (`./le cli grammar`) |
| Editor autocomplete | N-A | Child 1 |
| Functional test for new RPC/API | N-A | In the children |
| Pipe completeness | N-A | In the children (D-3) |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | N-A | No new runtime dependency |
| Doctor code per problem class | N-A | Doctor fix texts converted by each child deleting the named spelling (children 3, 5, 7) |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | In the children (D-7) |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | No | In the children (D-7) |
| 4 | API/RPC added/changed? | No | In the children (D-7) |
| 5 | Plugin added/changed? | No | In the children |
| 6 | Has a user guide page? | No | In the children |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | No | Child 2 |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | None |
| 11 | Affects daemon comparison? | No | In the children |
| 12 | Internal architecture changed? | No | In the children |
| 13 | Route metadata keys added/changed? | No | In the children (D-3) |
| 14 | Prometheus counters/metrics changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | In the children |
| 16 | Any changed source file referenced by existing doc source anchors? | No | The umbrella changes no source file |
| 17 | Existing docs show config/CLI/API examples for this area? | No | Converted by the child that deletes each spelling (I-3) |

## Design presentation

### What changes

`show rib` becomes Ze's single control-plane routing-table command, and every old spelling is deleted (Ruling 2), so the command tree is settled before the first release ships it.

- **Default selector (`SelectByFirstAccepting`):** `show rib <word>`: IP address -> `| limit longest-match <ip>`, CIDR prefix -> `| limit exact <cidr>`, IP fragment (`10.0.`, `2001:db8:`) -> `| limit prefix <frag>`, registered protocol name -> `| limit protocol <name>`.
- **`show rib bgp` is `show rib | limit protocol bgp`:** protocol selection is a `| limit`, so every `| limit` precedes every view.
- **Modular protocol providers:** each protocol plugin registers its extra keys, value kinds, sugar views, supported canonical families and hidden RPC on `show rib`; core code names no protocol.
- **Sugar views and BGP pipes stay:** `| best`, `| hidden`, `| ecmp`, `| received`, `| advertised`, `| sent-received`, `| fast-reroute`, `| skipped`, `| adj-rib-in`, `| pre-policy`, `| reason`, `| status`, `| summary`, `| count`, `| totals`, `| histogram`, `| graph`, plus BGP's existing display/filter pipes (`| first`, `| last`, `| match`, `| depth`, `| recursive`, `| cidr-only`); one word per concept (`| sent` is gone, C-2).
- **Unified data structure:** D-3.
- **Loc-RIB children and the dataplane boundary:** `show rib rpf` and `show rib nexthop` are children of `show rib` owned by `sysrib`; `show route` and `show fib *` stay apart.

### Before and after

| Operator intent | Before | After |
|-----------------|--------|-------|
| All Loc-RIB candidates across protocols | `show rib candidates` (nested `paths[]`) | `show rib` (flat rows in `routes`) |
| Selected Loc-RIB winners only | `show rib` (bare array) | `show rib \| best` (or `show rib best`) |
| Longest-match lookup across Loc-RIB | (none) | `show rib 10.1.1.1` |
| BGP received routes from peer `edge1` | `show bgp rib \| limit peer edge1` | `show rib bgp \| limit peer edge1` |
| BGP advertised routes to `edge1` | `show bgp rib \| limit peer edge1 \| advertised` (or `\| sent`) | `show rib bgp \| limit peer edge1 \| advertised` |
| BGP best paths | `show bgp rib \| best` (`"best-path"` key) | `show rib bgp \| best` (`"routes"` key) |
| BGP status for IPv4 unicast | `show bgp rib \| limit family ipv4/unicast \| status` | `show rib bgp \| limit family ipv4/unicast \| status` |
| OSPFv3 routes / TI-LFA backups | `show ospf ipv6 route` / `show ospf route fast-reroute` | `show rib ospf \| limit family ipv6/unicast` / `show rib ospf \| fast-reroute` |
| IS-IS IPv6 routes | `show isis route \| limit family ipv6` | `show rib isis \| limit family ipv6/unicast` |
| Static skipped routes / connected prefixes | `show static` / (none) | `show rib static \| skipped` / `show rib connected` |
| BMP monitored routes | `show bgp rib \| limit protocol bmp` | `show rib bmp` |
| Loc-RIB RPF lookup / next-hops / ECMP | `show bgp rib rpf ...` / `show nexthop-table` / `show ecmp-groups` | `show rib rpf ...` / `show rib nexthop` / `show rib \| ecmp` |
| OS kernel route JSON keys | `destination`, `nexthop`, `device` | `prefix`, `next-hop`, `interface` |

Every "Before" spelling is refused afterwards by Ze's ordinary refusal for an unknown word or command, which names no replacement (D-5).

### Decisions binding several children

| ID | Decision | Binds children | Source |
|----|----------|----------------|--------|
| D-1 | One `show rib`; `SelectByFirstAccepting(longest-match, exact, prefix, protocol)`; `show rib <p>` is sugar for `show rib \| limit protocol <p>` and both give identical answers and authorization | 1, 2, 3, 4 to 9 | Approval 2026-12-13 |
| D-2 | A provider is registered by the plugin that owns the protocol, keyed by `(command, protocol)` with the protocol's `redistevents` name, declaring extra `\| limit` keys with value kinds, extra views, supported canonical families and one hidden RPC; the same declaration reaches the engine in-tree or through Stage 1 | 1, 2, 4 to 9 | Approval 2026-12-13 |
| D-3 | Every row answer of `show rib` (bare, every view, every provider, `\| best` included) is `{"routes": [...], "routes-total": ..., "prefixes-total": ..., "routes-selected": ...}` with flat one-row-per-path / equal-cost-next-hop rows; core fields `prefix`, `family` (canonical, `ipv4/unicast`), `protocol`, `selected`, `next-hop`, `interface`, `distance`, `metric`, `age`, `table`, `route-type`, `hidden`, `hidden-reason`, `ecmp-paths` at top level, governed by child 3's Envelope rules E-1..E-5 and Choice C-1 (`route-type` is the OSPF path type, forwarding action under `attributes.forwarding-action`; absent core values are JSON `null`; `ecmp-paths` is an integer count `>= 2` on equal-cost rows and `null` on single-path rows; `distance` is `null` where the protocol holds no per-route distance); protocol fields under `attributes`, reachable by nested pipe lookup | 3, 4, 5, 6, 7, 8, 9 | Approval 2026-12-13; child 3 E-1..E-5 and C-1 |
| D-4 | `\| limit family` on `show rib` takes canonical registered families only, narrowed to the selected provider's supported families; shorthand (`ipv4`) is refused by the key's value kind | 1, 3, 7, 8 | Approval 2026-12-13; commands.md 2026-12-10 rows |
| D-5 | A deleted spelling is an ordinary word: the parent's grammar judges it as any other word (child, view, default selector, leftover), so it gets the refusal any unknown word or command gets there, and no code, message, help line or doc recognises it. Because `show bgp peer` is now its own subject (`f3e38d2d71`, `docs/architecture/api/commands.md` 2026-12-14 rows), a word after `show bgp` is never a peer, so `rib` after `show bgp` is an unknown child word. A test asserting a deleted spelling's refusal asserts the ordinary refusal and that it names no replacement | 3, 4, 5, 7, 8, 9 | Ruling 2; `commands.md` 2026-12-14 rows |
| D-6 | No deferral of sender conversions: every child converts every user, test, fixture, interop checker, diagnostic, doctor hint and doc of the spellings or payloads it deletes or reshapes in the same commit (`ai/META-DECISIONS.md` "Ze is pre-release"). For `show bgp rib` alone, whose 458+ file blast radius exceeds one spec's reading budget, children 4, 5, 6 and sender siblings 11 to 14 land together in one commit | every child | `ai/META-DECISIONS.md` "Ze is pre-release" (BGP split 2026-12-15) |
| D-7 | A child that makes a page wrong edits that page in the same work: the child that deletes a spelling rewords every page sentence and example naming it. A `## Design decisions` row is the exception: it changes only with Thomas's words, so the child puts the row's rewording to him through `decision-change` and leaves the row as it is until he has answered (in particular child 4 for the rows of `docs/architecture/api/commands.md` and `docs/architecture/cli/command-completion.md` that show `show bgp rib`, its AC-10) | every child | `ai/rules/documentation.md` |
| D-8 | Authorization runs on the canonical line `show rib \| limit protocol <p> ...` before forwarding (original AC-18); no child adds an authorization-profile check for an old path (Ruling 3: there are no earlier profiles) | 2 | Approval 2026-12-13; Ruling 3 |

### Invariants every child keeps

| ID | Invariant |
|----|-----------|
| I-1 | `sysrib` and `command` import no protocol plugin and name no protocol; protocol plugins name `show rib` only in their provider declaration |
| I-2 | A build without `ze_bgp`, `ze_ospf` or `ze_isis` has no provider for that protocol, and `show rib`, `show rib \| best`, `show rib rpf`, `show rib nexthop` still answer |
| I-3 | The child that deletes a spelling or reshapes an answer converts, by script and in the same commit, every code sender, test, fixture, interop checker, demo and doc that names it (D-6; for `show bgp rib`, children 4, 5, 6 and 11 to 14 land in one commit) |
| I-4 | No commit registers one value kind twice: child 3 registers the moved kinds in `sysrib` and deletes their copies in `internal/component/bgp/plugin` in the same change, so the move is one step and child 4 owns no part of it |
| I-5 | No child writes a fallback, alias or forwarder from an old spelling to a new one (`ai/rules/no-layering.md`); an old command answers only until the child that deletes it lands, and the umbrella closes only when none is left |
| I-6 | No message names a deleted spelling (Ruling 2), so every refusal's fix names a living `show rib` spelling or none |

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| `show rib \| bgp` (protocol as a pipe view, 2026-12-11 draft) | Puts `\| limit` after a view against the 2026-12-12 ruling, and makes `show rib \| bgp` and `show rib \| limit protocol bgp` two answers |
| `show rib bgp` as a child command path | Breaks pipe-wins (2026-08-21) and duplicates pipe registration per protocol; the selector gives the same ergonomics as sugar |
| Keep `show bgp rib` and `show <protocol> route` beside `show rib` | Two spellings of one answer (`ai/rules/no-layering.md`) |
| Merge `show route` and `show fib` into `show rib` | Control-plane RIB, OS kernel table and dataplane FIB are distinct layers |
| Drop sugar views for `\| where` only | Thomas confirmed on 2026-12-13 that sugar words stay |
| Answer each old spelling with a retired-spelling refusal naming its replacement (the original design) | Ruling 2: no backward compatibility, and no dependency on `spec-cli-retired-command-hint` |
| Widen the hiding-word warning to retired-spelling words (original AC-17) | Ruling 2: there are no retired spellings; and since `f3e38d2d71` (`show bgp peer`), peers are no longer selected under `show bgp` (D-5) |
| Refuse at commit an authorization entry naming an old path (original Choice C-1 and the later C-3 draft) | Ruling 3: Ze has no users and no earlier profile exists |
| Move the value kinds in child 3 and delete the BGP copies in child 4 | Two children would each own half of one move, and a commit between them could register a kind twice (I-4) |
| One spec for the whole change | Its 23 subsystems made every edit owe over 3 MB of gated reading (Thomas ordered the split, 2026-12-14) |

### Documents departed from

The design table verdicts belong to the children whose subsystems derive each page; this list names, across the set, each departure and the child whose change makes the page wrong and so carries its edit (D-7). Every row below is a `## Design decisions` row, so a rewording the table names is the wording that child puts to Thomas through `decision-change`; the page keeps the row as it is until he has answered.

| Page, row | Departure | Child that edits the page |
|-----------|-----------|---------------------------|
| `docs/architecture/api/commands.md`, 2026-11-30 ("A pipe operation works on the answer of the command before it") | `\| limit protocol <p>` on a command open to providers hands the query to `<p>`'s provider and merges its keys and views, with the envelope kept | 1 |
| Same page, 2026-11-24 (uniform route payload) | Extends to every `show rib` producer and `\| best` (`routes`, not `best-path`); BGP's own route facts move under `attributes` beside the path attributes, ending the row's separation of route metadata from path attributes (child 5 C-2, Option A, decided 2026-12-15); `show bgp rib` examples reworded | 4 (paths), 5 (`best-path`, route facts under `attributes`) |
| Same page, 2026-12-10 (per-command `\| limit` key types) | `\| limit family` on `show rib` is the canonical family, narrowed per provider; examples naming `show bgp rib` and `show isis route` reworded | 3 (shared key), 4, 8 |
| Same page, 2026-12-10 (`\| limit family` on `show bgp` and `show bgp rib`) | Rule holds; `show bgp rib` and `show isis route` reworded to `show rib` | 4, 8 |
| Same page, 2026-12-11 (object named like a child word) | Rule unchanged and not widened; any remaining example naming `show bgp rib` as a child word is reworded with a living child word (`show bgp peer` already moved peer selection off `show bgp` in `f3e38d2d71`) | 4 |
| Same page, 2026-12-12 (one IP word after `show bgp rib`) | Moves to `show rib` with registered protocol names as the 4th choice (approved 2026-12-13) | 3 (selector), 4 (path) |
| Same page, 2026-12-12 (`\| limit` pre-processing, `\| where` post-processing) | Rule unchanged; examples reworded to `show rib bgp` | 4 |
| `docs/architecture/cli/command-completion.md`, 2026-12-10 | Rule unchanged; example reworded to `show rib` / `show rib bgp` | 1 (completion), 4 (path) |

### Choices for Thomas

None open. C-1 has no object (Ruling 3). C-2 was decided on 2026-12-13 (Thomas: "no backward compatibility rule"): `| sent` is removed, `| advertised` stays, and under Ruling 2 `| sent` gets the ordinary unknown-view refusal (child 4 deletes the `| sent` view, its AC-4; child 5 deletes the `sent` scope word). Child 5's own C-2 (where BGP's route facts go) was decided by Thomas on 2026-12-15 (typed): Option A, BGP's own route facts (`peer`, `direction`, `path-id`, `add-path`, the stale marks, `origin-*`, `raw-nlri`) go under `attributes` with the path attributes, as D-3 puts every protocol-only field there; the `docs/architecture/api/commands.md` 2026-11-24 row is updated to match when child 5 is implemented, the page edit landing with the change it describes (D-7).

### The split

The child's own `## Subsystems changed` section is the source; this table is the map. Every child lives under `plan/release/features/`.

| Child | Subsystems changed | Carries | Depends (set order) |
|-------|--------------------|---------|---------------------|
| `spec-show-rib-1-command-providers` (closed) | `internal/component/command`, `internal/component/command/registrywalk`, `internal/component/bgp/plugin`, `internal/component/bgp/plugins/cmd/rib` | Protocol provider registry, shared validator, collision checks, provider merging in the pipe chain, protocol-first canonical line, unknown-key and unknown-view refusals, registered leftover-word redirect, completer and help | - |
| `spec-show-rib-2-plugin-declaration` (closed) | `internal/component/plugin/server`, `internal/component/command` (`PluginCommandDeclarationsFromDecls` converts the Stage 1 `LeftoverRedirect`), `pkg/plugin/rpc`, `pkg/plugin/sdk`, `internal/core/ipc/yang` | Stage 1 `ProtocolProviders` declaration and validation, SDK type alias, hidden provider RPC direct-call refusal, canonical-line authorization, provider forwarding | 1 (closure waits for 3) |
| `spec-show-rib-3-sysrib` (closed) | `internal/component/sysrib`, `internal/component/bgp/plugin`, plus its converted sender directories | Envelope rules E-1..E-5 and flat rows on bare `show rib`, shared keys and views, `SelectByFirstAccepting`, value kinds moved in with their BGP copies deleted (I-4), `show rib rpf`, `show rib nexthop`, deletion of `candidates`, `nexthop-table`, `ecmp-groups` and conversion of all their senders | 1, 2 |
| `spec-show-rib-4-bgp-commands` (closed) | `internal/component/bgp/plugins/cmd/rib`, `internal/component/bgp/plugins/cmd/peer`, `internal/component/bgp/plugin`, `internal/plugins/help`, `internal/plugins/skills`, `internal/plugins/meta/cmd` | `bgp` provider, deletion of `show bgp rib`, `show bgp rib rpf` and `\| sent`, `fetchRIBSummary` dispatch, BGP provider redirect, `help ai` and skills | 3; lands in one commit with 5, 6 and 11 to 14 |
| `spec-show-rib-5-bgp-rib` (closed) | `internal/component/bgp/plugins/rib`, `internal/component/bgp/plugins/adj_rib_in` (shared with child 11; here only the RFC 6811 state answer of the receive gate's query), `internal/core/bgp/ribevents`, `internal/component/bgp/plugins/gr` (its graceful-restart tests read the moved stale marks), `internal/component/lg`, `internal/le/interoplab/bgp`, `internal/test/fixture` | Hidden BGP query RPC, `\| best` envelope unified (`routes`, no `best-path`), BGP route facts under `attributes` (C-2, Option A), the filters of the `origin`, `rpki` and `stale` keys (C-6), `rpfLookup` removed, `sent` scope word removed, refusal texts, `best-path`/`best-peer` reader conversion | 3; lands in one commit with 4, 6 and 11 to 14 |
| `spec-show-rib-6-bmp` (closed) | `internal/component/bgp/plugins/bmp` | `bmp` provider (`show rib bmp`), `branchRIB` and the BMP plugin's own senders converted off `show bgp rib \| limit protocol bmp` | 3; lands in one commit with 4, 5 and 11 to 14 |
| `spec-show-rib-7-ospf` (closed) | `internal/plugins/ospf`, plus its converted sender directories (`fib/kernel`, `interoplab/bgp`, `netlab`, `site/terminaldemo`, `site`, `test/fixture`, `registrywalk`) | `ospf` provider (v2 and v3, canonical family, `\| fast-reroute`), deletion of `show ospf route*` and `show ospf ipv6 route` and conversion of all their senders | 3 |
| `spec-show-rib-8-isis` (closed) | `internal/plugins/isis`, plus its converted sender directories (`interoplab/bgp`, `netlab`, `test/fixture`, `site`, `registrywalk`) | `isis` provider, deletion of `show isis route` and `isis-route-family`, conversion of all their senders | 3 |
| `spec-show-rib-9-static-connected` (closed) | `internal/plugins/static`, `internal/plugins/connected`, plus its converted sender directories (`test/fixture`, `smoke`, `cmd/show/yang`, `plugin/all`, `redistevents`, `site`) | `static` provider (`\| skipped`, named tables), deletion of `show static` and conversion of all its senders; `connected` provider | 3 |
| `spec-show-rib-10-kernel-route-keys` (closed) | `internal/component/iface`, `internal/component/lg`, `internal/test/fixture` | `KernelRoute` keys on `show route` and conversion of its readers | - (independent; approved) |
| `spec-show-rib-11-bgp-received` (closed) | `internal/component/bgp/plugins/adj_rib_in` (shared with child 5), `internal/component/bgp/reactor`, `internal/component/bgp/plugins/cmd/rib` (hidden `request bgp rib query-selected` node), `internal/component/bgp/plugins/rib` (`query-selected`, filters calling the shared packages), `internal/component/bgp/ribinspect` (new), `internal/core/bgp/aspathmatch`, `internal/core/bgp/attrmatch` (new), `internal/le/interoplab/bgp`, `internal/le/site/terminaldemo` | The Adj-RIB-In and pre-policy views on `show rib bgp`: their refusal, doctor and replay texts, the shared `\| limit` keys they answer (C-1), `selected`, `hidden` and `hidden-reason` on their rows (C-3), the filters both RIB plugins share in `ribinspect`, `aspathmatch` and `attrmatch` (C-4), and the readers of their rows converted | 1, 2, 3; lands in one commit with 4, 5, 6, 12, 13 and 14 |
| `spec-show-rib-12-bgp-product-senders` (closed) | `internal/component/lg`, `internal/component/api`, `internal/component/api/rest`, `internal/component/api/grpc`, `internal/component/mcp`, `internal/plugins/flowspec-firewall` | The product senders of `show bgp rib`: the Looking Glass lines (BGP, and the BMP endpoint `cmdRIBBMPPeer`) and its test double, REST RIB route lines, MCP texts, the flowspec-firewall table reference; a BGP line with no scope view answers `received` routes (D-7) | 1, 2, 3; lands in one commit with 4, 5, 6, 11, 13 and 14 |
| `spec-show-rib-13-bgp-tooling-senders` (closed) | `internal/le/interoplab/bgp`, `internal/test/fixture`, `internal/chaos/inprocess`, `internal/le/site/terminaldemo`, `internal/le/site`, `internal/le/site/browsertest`, `internal/le/cli/dispatch`, `internal/le/cli/catalog`, `internal/le/doc/yangcontract`, `internal/le/test/integration`, `internal/test/runner`, `internal/test/mock/tacacs` | The tooling senders: interop checkers, fixture lines and the BMP fixture driver, the chaos check, demo and site lab lines, in the canonical form a plugin dispatches (D-1) with one narrow plugin grant `cli:show rib \| limit protocol <p>` (D-4); the lab recording, the published capture and the archived spec kept as history records (D-3) | 1, 2, 3; lands in one commit with 4, 5, 6, 11, 12 and 14 |
| `spec-show-rib-14-bgp-example-rename` (closed) | `cmd/ze`, `cmd/ze/hub`, `cmd/ze/internal/cmdutil`, `internal/component/aaa`, `internal/component/authz`, `internal/component/bgp/config`, `internal/component/bgp/importobserve`, `internal/component/bgp/plugins/gr`, `internal/component/cli/client`, `internal/component/cmd/show/yang`, `internal/component/command`, `internal/component/command/registrywalk`, `internal/component/config/yang`, `internal/component/config/yang/cli`, `internal/component/plugin`, `internal/component/plugin/server`, `internal/core/bgp/aspathmatch`, `internal/core/events`, `internal/core/helpfmt`, `internal/core/ipc`, `internal/plugins/completion`, `pkg/plugin/rpc` | The scripted rename of every remaining `show bgp rib` and `show bgp rib rpf` example, comment and synthetic test name (D-1, with its override list); the registry walk reports each provider's `\| limit` keys (D-5) | 1, 2, 3; lands in one commit with 4, 5, 6, 11, 12 and 13 |

### AC distribution (original `spec-show-rib-every-protocol` criteria)

| Original AC | Subject | Child | Under the rulings |
|-------------|---------|-------|-------------------|
| AC-1 | Bare `show rib` flat rows in the envelope | 3 | Kept |
| AC-2 | `\| best`, `\| hidden`, `\| ecmp` | 3 | Kept |
| AC-3 | `show rib bgp` keys, views, envelope | 4 (provider, keys, views), 5 (envelope, `\| best`) | Kept; `\| sent` is an ordinary unknown view (C-2, Ruling 2) |
| AC-4 | OSPF, IS-IS, static, connected, BMP providers | 7, 8, 9, 6 | Kept, each child its provider |
| AC-5 | Selector rewrites and leftover-word refusals | 3 (registration), 1 (judgment and refusal) | Kept |
| AC-6 | Partition refusals | 1 | Kept |
| AC-7 | Provider registration refusals | 1 (in-tree), 2 (Stage 1) | Kept |
| AC-8 | Build without `ze_bgp` | 3 (with the moved value kinds, whose BGP copies it deletes) | Kept |
| AC-9 | Retired-spelling refusals with fixes | 3, 4, 7, 8, 9 (each for the spelling it deletes) | Dropped as written (Ruling 2); replaced by "the deleted spelling gets the ordinary refusal and names no replacement" (D-5) |
| AC-10 | Protocol-scoped completion | 1 | Kept |
| AC-11 | Hidden provider RPC refused when typed | 2 | Kept |
| AC-12 | Every internal sender converted | Each owning child converts its own senders in the same commit (children 3, 7, 8, 9, 10 directly; BGP/BMP senders across children 4, 5, 6 and 11 to 14 in one commit) | Kept; no survivor for retired-spelling declarations, since none exist |
| AC-13 | `KernelRoute` keys | 10 | Kept |
| AC-14 | `show rib rpf`, `show rib nexthop` | 3 | Kept |
| AC-15 | Forked provider and forked `sysrib` give identical JSON | 2 (forwarding), 3 (forked `sysrib`), 4 to 9 (each provider) | Kept |
| AC-16 | `\| limit covering`, `\| limit longer` | 3, and each provider child for its own keys | Kept |
| AC-17 | Peer named `rib` keeps its warning | - | Dropped (Ruling 2, D-5) |
| AC-18 | Canonical-line authorization | 2 | Kept |
| AC-19 | Authorization entry naming a retired path | - | Dropped (Ruling 3) |
| AC-20 | Fixes, hints, help, MCP schemas name living spellings only | Every child for its own texts and converted senders (BGP senders in children 4, 5, 6 and 11 to 14) | Kept, with no exception for retired-spelling declarations (Ruling 2) |

Tests dropped with them: `TestRetiredRoutingTableSpellings`, `TestObjectNamedLikeRetiredWordWarned`, `TestAuthzEntryNamingRetiredSpelling`, `show-rib-retired-spellings`, `bgp-peer-named-rib-warned`. Every other test of the original goes to the child owning its AC.

## Implementation Steps

1. **Phase: child 1, then child 2** -- child 1 (provider registry, shared validator, protocol-first canonical line, redirects), then child 2 (Stage 1 declaration, authorization and forwarding; child 2's functional closure waits for child 3).
2. **Phase: child 3** -- `sysrib` reshaped and open to providers, the value kinds moved in one step (I-4), all Loc-RIB senders converted in the same commit. Child 10 may run independently at any time.
3. **Phase: protocol providers (children 7, 8, 9; and BGP/BMP group 4, 5, 6, 11 to 14)** -- children 7 (OSPF), 8 (IS-IS) and 9 (static/connected) each land independently after child 3 with all their senders converted in the same commit; BGP and BMP (children 4, 5, 6 and BGP sender siblings 11 to 14) land together in one commit after child 3.
4. **Phase: umbrella closure** -- check every child closed, run the AC-2 grep, then close the umbrella.
   - Verify: `./le cli dispatch check`, `./le cli catalog check`, the AC-2 `git grep`.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-3 holds, and every kept original AC is closed in its child |
| Feature completeness | Every user story has a working path in its child |
| Correctness | D-1 to D-8 hold in every child; no child contradicts another |
| Naming | Provider names are the `redistevents` names; one sugar word per concept |
| Data flow | I-1: protocol dispatch happens in `Dispatcher`, never in `sysrib` or `command` |
| Operator errors and doctor codes | Every refusal has a problem, a why and a fix naming only living spellings (I-6) |
| Rule: no-layering | I-5 |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| All children closed | Their closure summaries under `plan/learned/` |
| Zero operator paths and zero senders of deleted spellings | `./le cli catalog check`, `./le cli dispatch check`, the AC-2 `git grep` |
| The envelope everywhere (no bare route array, no `best-path`) | The children's JSON assertions and the AC-2 grep |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Authorization | D-8: `show rib <p>` and `show rib \| limit protocol <p>` authorize on one canonical line; hidden provider RPCs refuse a direct operator call (child 2) |
| Input validation | Every key validates its value through its declared kind before dispatch; Stage 1 declarations are bounded (children 1 and 2) |

### Failure Routing

| Failure | Route To |
|---------|----------|
| A child contradicts a decision here | Fix the child; if the decision is wrong -> DESIGN of the umbrella |
| A child finds a sender no child owns | Add it to that child (or to the BGP sender split children 11 to 14 for `show bgp rib`) |
| Audit finds an original AC no child carries | Add it to the owning child |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- Making protocol selection `| limit protocol <p>`, with `show rib <p>` as its selector shortcut, keeps every query pre-processing first and views after, and removes the split where `show rib | bgp` and `show rib | limit protocol bgp` would be two tables.
- Deleting old spellings outright (Ruling 2) removes a whole class of machinery from the design: no retired-spelling entries, no widened warning, no authorization migration. Each deleted word falls into the grammar that already judges unknown words.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Split into focused children plus this umbrella, each child changing one subsystem group | One spec | Thomas ordered the split (2026-12-14) so each edit's gated reading stays bounded |
| File the set under `plan/release/` | `plan/post-release/` | Rationalising the CLI command tree is release work (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec planning") |
| Delete old spellings with the ordinary refusal (D-5) | Retired-spelling refusals with fixes | Ruling 2 |
| `SelectByFirstAccepting(longest-match, exact, prefix, protocol)` (D-1) | `show rib \| bgp`; `show rib bgp` child path | Obeys the 2026-12-12 ruling and keeps IP lookup first |
| Separate provider registry keyed by `(command, protocol)` with Stage 1 support (D-2) | Plugins mutating `show rib`'s single set; protocols hardcoded in `sysrib` | One owner per operation set, works across processes and for third parties |
| One envelope with flat rows and nested `attributes` (D-3) | Bare arrays, nested `paths[]`, `best-path` | Generic pipes work alike over every protocol and view |

## Known Limitations
- Bare `show rib` shows only the CIDR paths BGP offered Loc-RIB — up to three BGP rows per unicast prefix (the unicast winner at Instance 0, a configured aggregate at Instance 1 and the labeled-unicast winner at Instance 2, told apart by `attributes.instance`); full BGP, VPN, EVPN and FlowSpec inspection uses `show rib bgp`.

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
- [ ] Required Reading carries `-> Decision:` / `-> Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-3 all demonstrated
- [ ] Every user story has a working path and a passing test (in its child)
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The umbrella closure checks pass, run in the main checkout by the main thread once the last child has landed: `./le cli dispatch check`, `./le cli catalog check`, the AC-2 `git grep`, and the functional suites holding stories 1 to 5 (AC-3): `./le test functional plugin`, `./le test ospf`, `./le test isis`
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written (in the children)
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (child 2)
- [ ] Functional `.ci` tests for end-to-end behavior (in the children)
- [ ] Interop tests for protocol features: N-A, no wire-visible change

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit:** `remove plan/release/features/spec-show-rib-0-umbrella.md` once every child has closed

---

## Implementation Summary

### What Was Implemented
- No code changed by the umbrella spec itself. All 14 child specs of the `show-rib` set (splitting `spec-show-rib-every-protocol`) are implemented, verified, and closed on `main`:
  - Child 1 `spec-show-rib-1-command-providers`: closed in `4980d481c7` + `58f7817a3a`
  - Child 2 `spec-show-rib-2-plugin-declaration`: closed in `b13fe06478` + `36d24fb4a4`
  - Child 3 `spec-show-rib-3-sysrib`: closed in `03e46e0c3f` + `e87982ce16`
  - Child 4 `spec-show-rib-4-bgp-commands`: closed in `5b725041d2` + `7829de1bc0`
  - Child 5 `spec-show-rib-5-bgp-rib`: closed in `a5e956abf8` + `bf1ed7f730`
  - Child 6 `spec-show-rib-6-bmp`: closed in `36b5da02d1` + `72bb4976fc`
  - Child 7 `spec-show-rib-7-ospf`: closed in `d382435272` + `7d00034d54`
  - Child 8 `spec-show-rib-8-isis`: closed in `499d7ff7ed`
  - Child 9 `spec-show-rib-9-static-connected`: closed in `34fede8ec0` + `51c533e66c`
  - Child 10 `spec-show-rib-10-kernel-route-keys`: closed in `106c75373a` + `387269bfd4`
  - Child 11 `spec-show-rib-11-bgp-received`: closed in `e8a9779eda` + `91aa0ab50c`
  - Child 12 `spec-show-rib-12-bgp-product-senders`: closed in `38c5248d31` + `f943e3fbd6`
  - Child 13 `spec-show-rib-13-bgp-tooling-senders`: closed in `4b60fc5790` + `9293215130`
  - Child 14 `spec-show-rib-14-bgp-example-rename`: closed in `8168bc44eb` + `862cd2cf45`
- Updated the child 1 row in `### The split` so all 14 rows consistently show `(closed)`, marked `Boundaries Crossed` and `Assumptions` A-1, A-2, A-4 as verified/confirmed, and completed closure verification.

### Bugs Found/Fixed
- None in the umbrella spec. Defects found during implementation were fixed and verified inside the owning child specs before their closures (including Linux-only unit, functional, QEMU, and Docker-interop runs on `claude` at `49e91a52bb` and `8ddfc7d5e3`).

### Documentation Updates
- None in the umbrella spec (all user-facing, CLI, architecture, and website doc updates landed in the owning child specs; `## Design decisions` in `docs/architecture/api/commands.md` amended at `8ddfc7d5e3`, and child news fragments `website/changes/fragments/show-rib-3-sysrib.md` through `show-rib-12-bgp-product-senders.md` cover every operator-visible change).
- `./bin/le-show-rib/le doc check all`: YANG/handler contract passed (574 YANG commands, 495 registered handlers, 89 local handlers), command usage passed (574 nodes, 0 authored usage sentences), command help shape passed (834 nodes), rules render/round-trip/format/digest passed (35 rules), documentation hierarchy and coverage passed, digest anchors passed (3189 anchors across 23 digests). Reported only 2 sandbox EPERM stats on external checkouts (`../wiki/command-catalog.md`, `../gh-pages/data/cli-commands.json`) and 17 pre-existing unrelated source-anchor claims outside `show-rib`.

### Deviations from Plan
- None. All 14 children closed in dependency order under D-1..D-8 and I-1..I-6, with BGP/BMP children 4, 5, 6 and sender siblings 11..14 landing together in `e78b5dc8b7` (and `8ddfc7d5e3` for the `commands.md` decision amendment).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| All 14 child specs closed on `main`, splitting `spec-show-rib-every-protocol` | Done | `git ls-files 'plan/**/spec-show-rib-*'` (only `spec-show-rib-0-umbrella.md` remains) | Commits listed in Implementation Summary |
| Unified `show rib` with `SelectByFirstAccepting`, protocol-scoped providers, and unified `{"routes": [...]}` envelope (D-1..D-4) | Done | `internal/component/command/`, `internal/component/plugin/server/`, `internal/component/sysrib/`, `internal/component/bgp/plugins/{cmd/rib,rib,adj_rib_in,bmp}/`, `internal/plugins/{ospf,isis,static,connected}/` | Implemented and verified across children 1..9 and 11..14 |
| All deleted spellings removed with ordinary refusals and zero unconverted senders (D-5, D-6, Ruling 2) | Done | AC-2 `git grep` across `test/`, `docs/`, `internal/`, `cmd/`, `demos/`, `website/`, `pkg/`, `scripts/`, `Makefile`, `features/` | Only permitted AC-2 survivors remain |
| `show route` `KernelRoute` JSON keys aligned to `prefix`, `next-hop`, `interface` | Done | `internal/component/iface/cmd/show_route_test.go`, `TestShowRouteKernelRouteKeys` | Closed in child 10 (`106c75373a` + `387269bfd4`) |
| Canonical-line authorization without migration check (D-8, Ruling 3) | Done | `internal/component/plugin/server/` | Closed in child 2 (`b13fe06478` + `36d24fb4a4`) |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `git ls-files 'plan/**/spec-show-rib-*'` returns only `spec-show-rib-0-umbrella.md`; `git log` confirms closure commits for all 14 children | Every kept original AC (AC-1..AC-16, AC-18, AC-20) closed in its owning child; AC-17 and AC-19 dropped per Rulings 2 and 3 |
| AC-2 | Done | Fresh `git grep` for `show bgp rib`, `show bgp rib rpf`, `show ospf route`, `show ospf ipv6 route`, `show isis route`, `show static`, `show rib candidates`, `show nexthop-table`, `show ecmp-groups`, and `"best-path"` | Only permitted AC-2 survivors remain (refusal/negative tests, YANG `revision` history, `## Design decisions` rows pending `decision-change`, published/lab testdata history records, child news fragments, FRR peer commands, hidden `show static rib` RPC, and fixture label/field `learned-best-path`) |
| AC-3 | Done | Before/after table verified across closed children's unit, functional (`.ci`), QEMU, and Docker-interop suites (Linux-only runs green on `claude` at `49e91a52bb`, `8ddfc7d5e3`) | Final main-thread `./bin/le-show-rib/le cli dispatch check` and `./bin/le-show-rib/le cli catalog check` listed in Owed commands |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| All unit, boundary, and functional `.ci` tests of the split | Done | Owned and verified by children 1..14 (`test/plugin/show-rib-*.ci`, `test/ospf/show-rib-ospf-provider.ci`, `test/isis/show-rib-isis-provider.ci`, `test/ui/show-rib-*-deleted-spellings.ci`, `protocol_provider*_test.go`, `protocol_provider_stage1_test.go`, `show_rib_children_test.go`, `show_route_test.go`) | Umbrella owns no tests of its own; interop scenarios converted in children 3, 5, 7, 8, 13 |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `plan/release/features/spec-show-rib-0-umbrella.md` | Done | Only file in `## Subsystems changed`; updated with closure audit and removed in Commit B |

### Audit Summary
- **Total items:** 10 (5 Task requirements, 3 ACs, 1 TDD Plan row, 1 Plan file)
- **Done:** 10
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Coordinate and close all 14 child specs splitting `spec-show-rib-every-protocol` | Git history + tree check | `git ls-files 'plan/**/spec-show-rib-*'` lists only `plan/release/features/spec-show-rib-0-umbrella.md`; all 14 children closed on `main` (`58f7817a3a`, `36d24fb4a4`, `e87982ce16`, `7829de1bc0`, `bf1ed7f730`, `72bb4976fc`, `7d00034d54`, `499d7ff7ed`, `51c533e66c`, `387269bfd4`, `91aa0ab50c`, `f943e3fbd6`, `9293215130`, `862cd2cf45`) |
| Single `show rib` control-plane command with `SelectByFirstAccepting`, protocol providers, and unified `routes` envelope (Stories 1..5) | Functional `.ci` + unit tests | `test/plugin/show-rib-every-path.ci`, `test/plugin/show-rib-shared-views.ci`, `test/plugin/show-rib-children.ci`, `test/plugin/show-rib-bgp-provider.ci`, `test/plugin/show-rib-bmp-provider.ci`, `test/ospf/show-rib-ospf-provider.ci`, `test/isis/show-rib-isis-provider.ci`, `test/plugin/show-rib-static-connected.ci`, `test/plugin/bmp-lg-http-routes.ci`, `TestStage1ProtocolProviderDeclared` (`protocol_provider_stage1_test.go`), `TestShowRouteKernelRouteKeys` (`show_route_test.go`); all Linux-only unit/functional/QEMU/Docker-interop suites green on `claude` (`49e91a52bb`, `8ddfc7d5e3`) |
| Every deleted spelling removed with ordinary refusal and zero unconverted senders or `"best-path"` route keys (Ruling 2, AC-2, AC-3) | Source grep + refusal `.ci` tests | Fresh `git grep` over `test/`, `docs/`, `internal/`, `cmd/`, `demos/`, `website/`, `pkg/`, `scripts/`, `Makefile`, `features/` returns only permitted AC-2 survivors; `test/ui/show-rib-sysrib-deleted-spellings.ci`, `test/ui/show-rib-bgp-deleted-spellings.ci`, `test/ospf/show-rib-ospf-provider.ci`, `test/plugin/show-rib-static-connected.ci`, `test/plugin/show-rib-bgp-best-envelope.ci`, and `TestShowRibDeletedSpellingsUnknown` (`show_rib_children_test.go`) verify refusals and envelope shape |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None | All 14 child specs closed; `spec-cli-retired-command-hint` is explicitly out of scope per Thomas's 2026-12-14 ruling | None |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/show-rib-0-umbrella-f52ea00f-b50d-44eb-98d6-2d1ee3f3ae96.md` |
| `./le spec review check` | clean |
| Rounds | 1 |
| Reviewer lenses used | spec-completeness, design-documents, documentation-and-ac2-grep, security-checklist (inline single-agent closure per `ai/skills/ze-close.md`) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none | - | 0 BLOCKER, 0 ISSUE, 0 NOTE (`./bin/le-show-rib/le repo check` reported 0 issues in `show-rib-0-umbrella`; `./bin/le-show-rib/le test weakened check` clean; `git grep -n 'spec-show-rib-0-umbrella'` found 0 external citers) | `plan/release/features/spec-show-rib-0-umbrella.md` | - |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `test/plugin/show-rib-bgp-provider.ci`, `show-rib-every-path.ci`, `show-rib-shared-views.ci`, `show-rib-children.ci`, `show-rib-static-connected.ci`, `show-rib-bmp-provider.ci`, `show-rib-bgp-best-envelope.ci`, `bmp-lg-http-routes.ci` | Yes | `ls -la`: 10138B, 4647B, 4245B, 5667B, 8038B, 17613B, 10213B, 2605B |
| `test/ospf/show-rib-ospf-provider.ci`, `test/isis/show-rib-isis-provider.ci` | Yes | `ls -la`: 13265B, 8462B |
| `test/ui/show-rib-bgp-deleted-spellings.ci`, `test/ui/show-rib-sysrib-deleted-spellings.ci` | Yes | `ls -la`: 6490B, 3342B |
| `internal/component/plugin/server/protocol_provider_stage1_test.go`, `internal/component/iface/cmd/show_route_test.go` | Yes | `git grep -n` found `TestStage1ProtocolProviderDeclared` and `TestShowRouteKernelRouteKeys` |
| `website/changes/fragments/show-rib-{3..12}-*.md` | Yes | `ls -la website/changes/fragments/show-rib-*`: 10 child news fragments present |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Every child in the split table is closed and every kept original AC is carried by one child | `git ls-files 'plan/**/spec-show-rib-*'` returns only `plan/release/features/spec-show-rib-0-umbrella.md`; `git log --oneline` verified all 14 child closure commits (`58f7817a3a`, `36d24fb4a4`, `e87982ce16`, `7829de1bc0`, `bf1ed7f730`, `72bb4976fc`, `7d00034d54`, `499d7ff7ed`, `51c533e66c`, `387269bfd4`, `91aa0ab50c`, `f943e3fbd6`, `9293215130`, `862cd2cf45`) |
| AC-2 | `git grep` over the tree finds no unconverted sender, doc, hint, or `"best-path"` route key for any deleted spelling | Fresh `git grep` over `test/`, `docs/`, `internal/`, `cmd/`, `demos/`, `website/`, `pkg/`, `scripts/`, `Makefile`, `features/` for `show bgp rib`, `show ospf route`, `show ospf ipv6 route`, `show isis route`, `show static`, `show rib candidates`, `show nexthop-table`, `show ecmp-groups`, `"best-path"`: 0 hits in `pkg/`, `scripts/`, `Makefile`, `features/`; every hit in `test/`, `docs/`, `internal/`, `cmd/`, `demos/`, `website/` is a permitted AC-2 survivor (refusal tests, `## Design decisions` rows in `docs/architecture/api/commands.md` and `docs/architecture/cli/command-completion.md`, YANG `revision` history, `testdata` history captures, child news fragments, FRR peer commands, hidden `show static rib` RPC, fixture label / `learned-best-path`) |
| AC-3 | Every "After" row answers as specified and every "Before" row gets Ze's ordinary refusal with no replacement named | Verified across all 14 closed children's unit, functional, QEMU, and Docker-interop suites (Linux-only runs green on `claude` at `49e91a52bb`, `8ddfc7d5e3`); main-thread `./bin/le-show-rib/le cli dispatch check` and `./bin/le-show-rib/le cli catalog check` queued in Owed commands |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `show rib bgp \| limit peer <peer> \| received` | `test/plugin/show-rib-bgp-provider.ci` | Yes (read header and config; boots live daemon with 3-route peer exercising `show rib bgp`, `\| limit protocol bgp`, shared/BGP views, D-3 envelope, `\| table`, `\| resolve`) |
| bare `show rib`, `show rib 10.0.0.1`, shared views, `show rib rpf`, `show rib nexthop` | `test/plugin/show-rib-every-path.ci`, `test/plugin/show-rib-shared-views.ci`, `test/plugin/show-rib-children.ci` | Yes (read all three files; live daemon tests cover flat candidates + hidden paths, `\| best`/`\| hidden`/`\| ecmp`/`\| totals`/`\| histogram`, and `rpf`/`nexthop` child boundaries) |
| `show rib ospf`, `show rib isis`, `show rib static`, `show rib connected`, `show rib bmp` | `test/ospf/show-rib-ospf-provider.ci`, `test/isis/show-rib-isis-provider.ci`, `test/plugin/show-rib-static-connected.ci`, `test/plugin/show-rib-bmp-provider.ci` | Yes (read all four files; live daemon tests verify shorthand/pipe parity, provider keys/views, generic pipes, deleted-spelling refusals, and hidden RPC direct-call refusals) |
| External plugin declaring `ProtocolProviders` at Stage 1 | `internal/component/plugin/server/protocol_provider_stage1_test.go`, `TestStage1ProtocolProviderDeclared` | Yes (read function; verifies `JudgeDeclaration` acceptance and `engineStartupSink.onRegistration` recording in `command.ProtocolProviderFor`) |
| `show route` JSON (`KernelRoute` keys) | `internal/component/iface/cmd/show_route_test.go`, `TestShowRouteKernelRouteKeys` | Yes (read function; verifies `prefix`, `next-hop`, `interface`, absence of `destination`/`nexthop`/`device`, and `\| select`/`\| where`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestProtocolProviderRegistrationRefusals` and `TestProtocolProviderChildRecordedAfter` (`internal/component/command/protocol_provider_test.go`) enforce zero protocol/child/view collisions; all production protocols register without conflict across children 1..9 |
| A-2 | confirmed | `TestShowRibWithoutBGPBuild` (`internal/component/sysrib/show_rib_children_test.go`) proves `show rib rpf` and `show rib nexthop` answer when `bgp-rib` and BGP-only families are absent |
| A-3 | confirmed | `spec-cli-command-rationalization-families` closed in `9a9a9d5485`; retired-spelling registry removed in `56121033c4` |
| A-4 | confirmed | Every child converted its senders in its own commit (children 4, 5, 6, 11..14 together in `e78b5dc8b7`), verified by the fresh AC-2 `git grep` above |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| All 17 Documentation Update Checklist categories (`No` for umbrella) | Umbrella changes no code (`## Subsystems changed` is `plan/release/features` only); `git grep -n 'spec-show-rib-0-umbrella'` returns only the self-reference in this spec; all operator-facing docs, YANG schemas, `docs/architecture/api/commands.md` (`8ddfc7d5e3`), and 10 child news fragments (`website/changes/fragments/show-rib-3-sysrib.md`..`show-rib-12-bgp-product-senders.md`) landed in the closed children | Yes |
| `./bin/le-show-rib/le doc check all` | Verified YANG/handler contract (574 commands), command usage (574), help shape (834), 35 rules, hierarchy/coverage, and 3189 digest anchors; only unrelated pre-existing external-checkout stats (2) and unrelated anchor claims (17) reported | Yes |
