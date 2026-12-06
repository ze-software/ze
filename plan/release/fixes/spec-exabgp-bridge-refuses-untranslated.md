# Spec: the ExaBGP bridge and migration refuse what they do not translate

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | ExaBGP 6.0, 5.0 and 4.2 compatibility is agreed; a migrated config or helper script that loses a family, a flush, an End-of-RIB or a capability warning in silence runs differently from ExaBGP with no sign to the operator |
| Depends | `spec-exabgp-6-api-compatibility` (closed 2026-10-24; its item 2 defines the error answer a script receives, which this spec uses for every refusal, and it edits the same files) |
| Phase | 7/7 |
| Handoff | - |
| Updated | 2026-12-06 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Root cause S7 of the journal backlog (owner order, 2026-10-23). Seven open rows share one
mechanism: the bridge (`internal/exabgp/bridge/`, `internal/plugins/exabgp/`), the migration
(`internal/exabgp/migration/`, `ze config migrate`) and the ExaBGP test runner each translate
the subset of ExaBGP input they know and treat the rest as nothing. Nothing records which
input was consumed, so what was not consumed disappears: a family list that was never
written becomes `ipv4/unicast`, a flush becomes a Warn, an explicit `announce eor` is
swallowed by a claim, a migrated `auto-flush false` landed in a leaf nobody read (fixed 2026-10-23: the migration drops it, as ExaBGP ignores it, and the leaf is gone), the
dead-capability warnings look at the output tree where the capability can never be, and the
test runner drops `option=` lines it does not know.

Why it matters for shipping Ze: the bridge is how existing ExaBGP users move to Ze. A helper
that announces into a family Ze never declared, or waits for a flush that never happens,
fails in production with no message, and the user blames Ze or the script rather than the
translation.

Why a new spec and not an extension of `spec-exabgp-6-api-compatibility.md`: that spec owns
the v6 API vocabulary, versions and answer shapes in eight phases, is in progress under
another session, and none of its acceptance criteria owns these rows (checked 2026-10-23:
no AC names the family fallback, the flush RPC, the EOR claim, `auto-flush`, the migrate
warnings or the runner's option lines). This spec depends on it for the error answer and
lands after its phases that touch the same files.

The fix: every translator consumes input explicitly and refuses the remainder with the
reason and the fix; no fallback stands in for missing input. The check that keeps it: the
migration tracks consumed nodes and refuses the unconsumed at runtime, the bridge is run
over ExaBGP's own API corpus with a test that fails on any line that yields neither a
translation nor an error answer, and the runner refuses an unknown directive as the mock
already does.

**The AS_SET send half (AC-11), moved here from `spec-exabgp-6-api-compatibility.md`.**
Owner, Thomas, 2026-10-24: "Move to bridge-refuses-untranslated". The decision it carries
is the owner's of 2026-10-22: "as_set allow it via the bridge but not directly from the
plugin, so only exabgp compat can make it". ExaBGP 4.2, 5.0 and 6.0 send an AS_PATH with a
set when the script writes one (`as-path [ 65001 ] ( 65002 65003 )`; ExaBGP's `as_path` in
`static/parser.py` reads `(` as an AS_SET). Ze refuses it at two layers today:

| Layer | Today | Owed |
|-------|-------|------|
| Bridge `as-path` (`bridge_attribute.go`, `arityList` reads `[ ]` only) | `as-path ( 3 4 )` refused (`3` an unknown attribute); the `(` of `[ 1 ( 2 3 ) ]` passed through | both forms translated to the set spelling below |
| `update text` `as-path` (`plugins/cmd/update/update_text.go`, `case "as-path"`, a flat `[]uint32`; `attribute.ParseASPathText` reads one sequence) | no spelling for a set: `invalid ASN in as-path: (` | a set spelling that only update text the bridge originates may use; any other sender refused, naming RFC 9774 Section 3 |
| Send guard (`Session.writeUpdateBody`, `reactor/session_write.go`, `!raw && s.transmittedPathHoldsSet(body)`) | withdraws every non-raw UPDATE whose path holds a set, whoever built it | exempts an UPDATE whose route the bridge originated, and only that one |
| Origin grant | none | Commit `b3ed7e62ac` deleted the internal bridge plugin (`internal/plugins/exabgp/bridgeplugin/`): `ze exabgp plugin` now runs as an external OS process over TLS via `pkg/plugin/sdk` and never registers a Go-only `registry.Registration`. To preserve the owner's 2026-10-22 boundary (only ExaBGP compat can originate AS_SET; never claimable over the SDK wire by arbitrary plugins), the daemon's process manager mints an internal, non-wire grant on `process.Process` only when spawning an external endpoint whose verified command is `ze exabgp plugin`; the dispatcher reads that process-level grant from `CommandContext.Process` and the flag rides the built route down to `writeUpdateBody` |

RFC 9774 Section 3: "Unless explicitly configured by a network operator to do otherwise
(e.g., during a transition phase), BGP speakers: MUST NOT advertise BGP UPDATE messages
containing AS_SETs or AS_CONFED_SETs". The ExaBGP script an operator migrated and runs is
that configuration; Ze's own API, other plugins and config stay refused, and deleting the
guard is ruled out. The receive half is done in the exabgp-6 spec (`session as-set accept`,
5ac5c3fc0d, 3c4106d89a).

**Three migration losses found 2026-12-05 (AC-12 to AC-14).** A read-only survey of
`ze exabgp migrate` found three ExaBGP forms the migration loses or refuses: a nameless
`l2vpn { vpls { ... } }` block leaves the migrated config with no word, and two such blocks
are merged into one first; a neighbor's `flow` block that repeats a route name is refused
"duplicate list key"; and a neighbor with `inherit` loses its own `l2vpn` and `flow` blocks
in `expandInheritance`. ExaBGP 4.2, 5.0 and 6.0 accept all three forms (Current Behavior
names the source), so each fix is a translation, never a refusal. AC-2's consumed-node
check would catch the two drops as unconsumed nodes, but a refusal there is still a loss
for a config ExaBGP runs; AC-12 to AC-14 require the translation itself.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/exabgp-bridge.md` - bridge translation, families, flush, EOR
  → Constraint: the bridge lives outside the engine; the engine gains no ExaBGP awareness
- [ ] `docs/exabgp/exabgp-migration.md` - what `ze exabgp migrate` carries
  → Constraint: every refusal this spec adds is listed on this page with its fix
- [ ] `docs/exabgp/exabgp-differences.md` - documented differences
  → Decision: OPERATIONAL and multi-session are documented differences (owner rule); the migrate warning for them is a documented-difference notice, not a refusal of the whole config
- [ ] `spec-exabgp-6-api-compatibility` (closed 2026-10-24) - item 2 error answer, item 5 refusals
  → Constraint: a refusal reaches the script as that spec's error answer for the helper's API version; no second answer path
- [ ] `ai/META-DECISIONS.md` - ExaBGP compatibility section
  → Decision: "Where ze is stricter than ExaBGP without an RFC MUST behind it, ExaBGP's behaviour wins"; this answers the EOR row's open owner question
- [ ] `docs/architecture/buffer-architecture.md` - the `// Design:` page of `reactor_api_forward.go`
  → Constraint: the explicit-EOR path keeps building the marker with `message.BuildEOR` as `announceEOR` does today; AC-7 adds no buffer or encoding path

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4724.md` - End-of-RIB
  → Constraint: RFC 4724 Section 2: "An UPDATE message with no reachable Network Layer Reachability Information (NLRI) and empty withdrawn NLRI is specified as the End-of-RIB marker that can be used by a BGP speaker to indicate to its peer the completion of the initial routing update after the session is established." The section sets no limit of one marker per family per session, so the comment above `claimInitialSyncEOR` (`reactor/peer.go`) that cites one is wrong and is corrected; the claim stays as the dedup between Ze's own two initial-sync producers, and an explicit script request bypasses it, as ExaBGP sends a marker for every `announce eor`

**Key insights:**
- The bridge already refuses an unknown line (`ErrLineNotTranslated` in `Translator.Line`); the drops sit in fallbacks, Warn-only failures and claims, not in the parser
- The test mock (`readExaBGPOption` in `internal/le/interoplab/bgp/exabgp_case.go`) already refuses an option it does not read; the runner beside it (`parseExaBGPCI`) does not

## Current Behavior (MANDATORY)

**Source files read (updated 2026-12-05 after external-wrapper migration `b3ed7e62ac`):**
- [ ] `internal/plugins/exabgp/main.go` and `internal/exabgp/migration/migrate_bus.go` - `internal/plugins/exabgp/bridgeplugin/config.go` was deleted by `b3ed7e62ac`. Today `extractNeighborCaps` leaves `Families` empty for omitted/`family { all; }` and `parsePluginArgs` defaults empty `--family` to `defaultFamily` (`ipv4/unicast`)
- [ ] `internal/exabgp/migration/migrate_bus.go` - migration writes external `bus { endpoint <name> { external { run "ze exabgp plugin ..."; } } }` endpoints (the old `exabgp { bridge }` root is gone), carries explicit `--family` flags when non-`all`, and declares `bgp-watchdog` when needed
- [ ] `internal/exabgp/bridge/bridge_muxconn.go` - standalone `formatFlushRequest` still sends `ze-bgp:peer-flush` as a plugin RPC; the production external wrapper (`internal/plugins/exabgp/bridgerun/script.go`, `script.flush`) already dispatches `request peer <sel> flush` and works
- [ ] `internal/component/bgp/reactor/reactor_api_forward.go` and `peer.go` - **already fixed in `main` (verified 2026-12-06):** `AnnounceEOR` already calls `announceEOR(..., false)` so an explicit script `announce eor` bypasses `claimInitialSyncEOR` and sends a marker every time, and `claimInitialSyncEOR` in `peer.go` already states that one automatic EOR per family per session is Ze's rule, not an RFC 4724 limit (AC-7 done; only regression verification remains)
- [ ] `internal/component/config/cli/cmd_migrate.go` - Ze-to-Ze schema migration (`ze config migrate`); ExaBGP capability warnings live in `internal/exabgp/migration/migrate_unimplemented.go` (`ze exabgp migrate`)
- [ ] `internal/test/cli/cmd_exabgp.go` - `parseExaBGPCI` reads runner-owned `option=` keys (`file`, `tcp_connections`, `serial`, `env`, `allowed`, `allowed-error`, `allowed-wire*`) and leaves mock-BGP `option=` keys (`asn`, `bind`, `frames`, `notification`, `open`, `timeout`, `update`) for `interopbgp`; unknown `option=` keys should be refused against the union of both known sets
- [ ] `internal/plugins/exabgp/bridgerun/fleet.go` - an event with no BGP message is logged at Debug and dropped
- [ ] `internal/exabgp/bridge/bridge_route_forms.go` - `convertEOR` answers `ipv4/unicast` for a bare `announce eor`, as ExaBGP does (row found fixed)

**Source files read for AC-12 to AC-14 (verified 2026-12-05, read, not run):**
- [ ] `internal/exabgp/migration/migrate_routes.go` - `convertL2VPNToUpdate` reads `GetMultiValues(vpls)` (inline routes) and `GetListOrdered(vpls)` (named blocks, each through `convertNamedVPLSToUpdate`), and nothing else, so a nameless `vpls { ... }` block produces no update; `convertFlowToUpdate` names a route by its storage key `entry.Key` in its traffic-class notes, its "is not migrated" warning and its `flow route %s` errors
- [ ] `internal/component/config/parser_freeform.go` - `parseFlex` stores a `{ }` block as the container of its name through `tree.MergeContainer`, so a second nameless `vpls { }` merges into the first
- [ ] `internal/component/config/tree.go` - `mergeFrom` copies the second block's leaves over the first's (`maps.Copy(t.values, other.values)`), so two nameless blocks with different endpoints become one block holding the second endpoint; `ListEntryKey` answers the key the operator wrote for a storage key `AddListEntry` generated for a repeat
- [ ] `internal/exabgp/migration/yang/exabgp.yang` - neighbor `container l2vpn { container vpls { ze:syntax "flex"; ... } }`; `container flow { list route { key "name"; ... } }`
- [ ] `internal/component/config/parser_list.go` - `addParsedListEntry` refuses a repeated key with "duplicate list key for %s: %s" unless `allowsDuplicateParsedListEntries` admits it (a keyless display list, or a list whose only child is a `content` leaf) or either entry is inactive, so `route r1 { } route r1 { }` under `flow` is refused at parse
- [ ] `internal/exabgp/migration/migrate.go` - `collectTemplates` keys templates by `entry.Key`; `migrateNeighbors` takes the neighbor address from `entry.Key`; both read the storage key, latent while a repeat is refused. `expandInheritance` starts from `tmpl.Clone()` and copies back only the listed leaves, the `capability`, `family` and `nexthop` containers, merged `static` and `announce`, and the `process`, `static` and `api` list entries, so a neighbor's own `l2vpn` and `flow` blocks are lost when it has `inherit`

**ExaBGP source (from the 2026-12-05 migration survey, cited by the journal rows; ExaBGP 4.2, 5.0 and 6.0 accept all three forms):**
- [ ] 4.2 and 5.0 `configuration/l2vpn/vpls.py:131`, `ParseVPLS.pre()`: each `vpls` block, named or not, calls `append_route`, one route per block
- [ ] 6.0 `configuration/grammar/tree/l2vpn.py`, `VPLS_BLOCK`: an optional name, `Keep.EXTEND`, so each block adds a route
- [ ] 4.2 and 5.0 `configuration/flow/route.py:66/67`, `ParseFlowRoute.pre()`: each `route` block appends a route, a repeated name included
- [ ] 6.0 `configuration/grammar/tree/flow.py:528`, `ROUTE_BLOCK`, `Keep.EXTEND`: a repeated route name adds a route
- [ ] 4.2 and 5.0 `configuration/core/scope.py`, `Scope.transfer`; 6.0 `configuration/grammar/tree/resolve.py`: inheritance extends lists and merges dicts, so the neighbor's own blocks stay beside the template's (which side wins for a scalar is a finding of AC-14, not settled here)

**Behavior to preserve:**
- `ErrLineNotTranslated` for unknown lines; every translation the exabgp-compat suites prove today
- Watchdog process migration and bgp-watchdog binding
- The inline and named VPLS forms, which `convertL2VPNToUpdate` translates today

**Behavior to change:** each owned row; listed in the AC table.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| Named VPLS conversion | `internal/exabgp/migration/migrate_routes.go`, `convertNamedVPLSToUpdate` | turns one named `vpls <name> { ... }` block into one Ze update with its attributes and NLRI fields | extends: AC-12 sends each nameless `vpls { ... }` block through it, so a nameless block gives the fields a named one gives |
| Written key of a list entry | `internal/component/config/tree.go`, `Tree.ListEntryKey` | answers the key the operator wrote for a storage key `AddListEntry` generated; the static and announce loops of `migrate_routes.go` already read it and pass the written key to `convertRouteToUpdate` | extends: AC-13 makes the flow converter, `collectTemplates` and the neighbor address read it instead of `entry.Key` |
| Admitted repeat of a list key | `internal/component/config/parser_list.go`, `allowsDuplicateParsedListEntries` (called by `addParsedListEntry`) | the one point that lets a list keep two entries under one written key; `AddListEntry` then stores the repeat under a generated key and `ListEntryKey` answers the written one | extends: AC-13 needs the repeated flow route name kept at parse, and this is the point that admits it; the design decides what in the ExaBGP schema declares it, never a list of names |
| Inheritance | ExaBGP `Scope.transfer` (4.2, 5.0) and `resolve.py` (6.0), against Ze's `expandInheritance` and `overlayNeighbor` / `neighborBlocksReplaced` (`internal/exabgp/migration/migrate.go`) | AC-14 already walks every container and list the neighbor holds beside the template's, except `neighborBlocksReplaced` (`capability`, `family`, `nexthop`), which still replace the template's block whole | extends: AC-15 changes `overlayNeighbor` to merge `capability`, `family`, and `nexthop` blocks keyword by keyword (neighbor wins on conflict per ExaBGP 6.0) instead of replacing them whole |
| Wrapper family extraction and flag parsing | `internal/exabgp/migration/migrate_bus.go` (`extractNeighborCaps`) and `internal/plugins/exabgp/main.go` (`parsePluginArgs`) | `extractNeighborCaps` leaves `Families` empty for omitted/`family { all; }`, and `parsePluginArgs` silently defaults empty `--family` to `ipv4/unicast` | extends: AC-3 expands effective families in `extractNeighborCaps` and makes `parsePluginArgs` refuse missing `--family` instead of narrowing to `ipv4/unicast` |
| Untranslated capability warnings | `internal/exabgp/migration/migrate_unimplemented.go` (`untranslatedCapabilities`, `untranslatedCapabilityWarning`) | reads untranslated keys from `srcCap` (the input capability block) and emits a warning per peer | extends: AC-4 covers a neighbor `operational` block as well and links documented-difference notices to `docs/exabgp/exabgp-differences.md` |
| Standalone and wrapper flush | `internal/exabgp/bridge/bridge_muxconn.go` (`formatFlushRequest`) and `internal/plugins/exabgp/bridgerun/script.go` (`script.flush`) | `script.flush` already dispatches `request peer <sel> flush`, while standalone `formatFlushRequest` still sends the stale `ze-bgp:peer-flush` RPC | extends: AC-5 brings `formatFlushRequest` onto `request peer <sel> flush` and returns the script error answer on failure |
| Wrapper event dispatch | `internal/plugins/exabgp/bridgerun/fleet.go` (`Fleet.Broadcast`) | drops events that yield no encodable output at Debug | extends: AC-10 logs a once-per-event-type Warn when a subscribed event cannot be encoded while keeping routine no-message envelopes at Debug |
| Route attribute parsing and `update text` AS_PATH | `internal/exabgp/bridge/bridge_attribute.go` (`bridgeRouteAttrs`), `internal/core/bgp/attribute/text.go` (`ParseASPathText`), `internal/component/bgp/plugins/cmd/update/update_text.go` (`handleUpdateText`) | `bridgeRouteAttrs` reads `as-path [ ... ]` only; `ParseASPathText` parses a single `AS_SEQUENCE`; `handleUpdateText` accepts no `AS_SET` spelling | extends: AC-11 parses ExaBGP `as-path ( ... )` and `[ ... ( ... ) ]` in `bridgeRouteAttrs`, accepts the set spelling in `handleUpdateText`/`ParseASPathText` only under the bridge grant, and refuses all other callers naming RFC 9774 Section 3 |
| External process launch and RFC 9774 send guard | `internal/component/plugin/process/process.go` (`Process.startExternal`), `internal/component/bgp/reactor/session_write.go` (`Session.writeUpdateBody`), `internal/component/bgp/reactor/session_rfc9774.go` (`transmittedPathHoldsSet`) | `startExternal` launches external endpoints with no bridge-origin privilege; `writeUpdateBody` withdraws every non-raw UPDATE whose path holds an `AS_SET` | extends: AC-11 mints a daemon-side, non-wire AS_SET grant on `process.Process` only for verified `ze exabgp plugin` endpoints and exempts only routes originated under that grant in `writeUpdateBody` |
| Refusal of an untranslated bridge line | `internal/exabgp/bridge/bridge_command.go`, `ErrLineNotTranslated` | the bridge refuses a line it does not read rather than forwarding it | extends: the shape every bridge refusal of this spec takes (AC-8) |
| Refusal of an unread fixture option | `internal/le/interoplab/bgp/exabgp_case.go`, `readExaBGPOption` | the mock refuses any `option=` it neither acts on nor knows the runner reads | extends: AC-9 gives `parseExaBGPCI` the same refusal |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `migrate.go`, `migrate_serialize.go`, `bridge_muxconn.go`, `reactor_api_forward.go`, `peer.go`, `session_write.go` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | Touches no VPP or Linux kernel data-plane feature or commit check |
| `docs/architecture/core-design.md` | Design decisions | same | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Touches no VPP/kernel mismatch verdict |
| `docs/architecture/core-design.md` | Design decisions | same | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Touches no VPP firewall verifier or YANG backend annotation |
| `docs/architecture/core-design.md` | Design decisions | same | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | Adds or changes no data-plane selector |
| `docs/architecture/core-design.md` | Design decisions | same | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration" | agrees | Adds no session next-hop configuration; bridge and migration keep existing next-hop semantics |
| `docs/architecture/core-design.md` | Design decisions | same | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | Touches no `policy { statement }` or built-in next-hop chain reference |
| `docs/architecture/core-design.md` | Design decisions | same | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | Adds no built-in next-hop step or filter insertion |
| `docs/architecture/core-design.md` | Design decisions | same | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | Touches no export-chain next-hop folding or raw override provenance |
| `docs/architecture/core-design.md` | Design decisions | same | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Touches no policy next-hop validation |
| `docs/architecture/core-design.md` | Design decisions | same | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | Locally originated ExaBGP routes keep their originator-chosen next hop |
| `docs/architecture/core-design.md` | Design decisions | same | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam" | agrees | Adds no automatic filter-chain member |
| `docs/architecture/core-design.md` | Design decisions | same | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Migration refusals occur offline in `ze exabgp migrate`; wrapper refuses bad script lines via the script error answer and keeps unrelated services running; reload stays refused as a whole |
| `docs/architecture/core-design.md` | Design decisions | same | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | Touches no VPP/kernel start-time exclusion |
| `docs/architecture/core-design.md` | Design decisions | same | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot" | agrees | Changes no essential-service boot-holding registration |
| `docs/architecture/core-design.md` | Design decisions | same | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Changes no mandatory-plugin boot or management-plane fallback |
| `docs/architecture/core-design.md` | Design decisions | same | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | Changes neither the published peer list nor `onFilterDefinitionChanged` |
| `docs/architecture/core-design.md` | Design decisions | same | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | Adds no daemon-fatal peer definition refusal |
| `docs/architecture/core-design.md` | Design decisions | same | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Touches no BGP peer commit-retry behavior |
| `docs/architecture/core-design.md` | Design decisions | same | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Touches no firewall schema |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `// Design:` and anchors of `migrate*.go`, `main.go`, `bridge_*.go`, `fleet.go`; modified page | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | Does not alter route-refresh handling for `rib from disable` peers |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Does not alter `show neighbor` rendering |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper; the bridge config section and the internal bridge mode do not exist" | agrees | AC-3 carries explicit `--family` flags on `ze exabgp plugin` under `bus { endpoint }` and AC-11 mints the AS_SET grant on `process.Process` for verified `ze exabgp plugin` endpoints; neither adds a bridge config root or internal bridge mode |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same | "The routes of a migrated ExaBGP script skip the RIB, and the switch is on the bus, never on the BGP peer." | agrees | Migration keeps bus `rib` policy and adds no peer-side RIB switch |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready`" | agrees | AC-10 warns once per unencodable subscribed event type without changing `base64` UPDATE delivery |
| `docs/architecture/update-building.md` | Design decisions | anchored to `migrate.go`, `reactor_api_forward.go`, `peer.go` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | Preserved by the migration consumption ledger and inheritance merge |
| `docs/architecture/update-building.md` | Design decisions | same | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write that carries the stored sent receipt and no replay marker" | agrees | Explicit EOR (AC-7) and the bridge AS_SET send exemption (AC-11) do not alter rebuild or replay receipts |
| `docs/architecture/api/process-protocol.md` | Design decisions | `// Design:` of `process.go`; anchored to `migrate_bus.go` | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | departs | AC-11 authorizes AS_SET origination via a daemon-side, non-wire grant minted on `process.Process` when `startExternal` launches a verified `ze exabgp plugin` command rather than via a bus-filter profile, implementing Thomas's 2026-10-22 and 2026-10-24 ruling that only ExaBGP compat (never arbitrary plugins or config) may originate AS_SET |
| `docs/architecture/api/process-protocol.md` | Design decisions | same | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed network event losslessly" | agrees | AC-10 logs a once-per-type warning in the wrapper when an event cannot be encoded and never drops engine-to-plugin queue items |
| `docs/architecture/api/process-protocol.md` | Design decisions | same | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | Does not alter optional-dependency boot handling |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `reactor_api_forward.go`, `peer.go` | "When `\| implied` modifies an existing config line (such as inserting automatic members into a `filters [ ... ];` list), it keeps the line intact" | agrees | Touches no `\| implied` rendering |
| `docs/architecture/api/architecture.md` | Design decisions | same | "Everything on the bus is a participant named by its configuration path." | agrees | Touches no bus participant naming or registration defaults |
| `docs/architecture/api/architecture.md` | Design decisions | same | "A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds to them." | agrees | Touches no bus `send > to` semantics |
| `docs/architecture/api/architecture.md` | Design decisions | same | "A `receive > from` list limits who may address a participant." | agrees | Touches no bus `receive > from` semantics |
| `docs/architecture/api/architecture.md` | Design decisions | same | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant" | agrees | Touches no bus allow-list enforcement |
| `docs/architecture/api/architecture.md` | Design decisions | same | "What is written on the participant and what is written in the `bus` section compile into one filter per participant." | agrees | Touches no bus filter compilation |
| `docs/architecture/api/architecture.md` | Design decisions | same | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner." | agrees | Adds no bus arbitration rule |
| `docs/architecture/api/architecture.md` | Design decisions | same | "One display shows every registered default beside what the operator wrote, the defaults a written list replaced, and the line that produced each effective entry" | agrees | Touches no bus display |
| `docs/architecture/api/architecture.md` | Design decisions | same | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only, while continuing to require TLS on all non-loopback listeners." | agrees | Touches no gNMI listener |
| `docs/architecture/api/architecture.md` | Design decisions | same | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer." | agrees | Adds no RIB distribution switch on BGP peers |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | anchored to `reactor_api_forward.go`, `peer.go` | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | Preserves route-refusal counters; non-bridge AS_SET routes stay withdrawn and counted |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | anchored to `reactor_api_forward.go`, `peer.go` | "The RIB owes no order between different prefixes it sends together" | agrees | AC-14 template-first order between distinct prefixes follows this decision and keeps single-prefix ordering intact |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `update_text.go`; anchored to `peer.go` | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | Adds no selector words to command paths; AC-5 routes through existing `request peer <sel> flush` |
| `docs/architecture/api/commands.md` | Design decisions | same | "A pipe operation works on the answer of the command before it." | agrees | Adds or changes no pipe operation |
| `docs/architecture/api/commands.md` | Design decisions | same | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | AC-7 explicit EOR touches no GR restart marker reservation |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to `peer.go` | "The short form at the edge of the tree is a screen display only." | agrees | Touches no config screen-vs-file printer |
| `docs/architecture/config/syntax.md` | Design decisions | same | "A list the printer groups into one multi-entry block prints its entry on the list's own line, on a screen an operator reads" | agrees | Touches no grouped-list screen printer |
| `docs/architecture/config/syntax.md` | Design decisions | same | "A validation hint whose line is the line that opens a context (`peer edge {`, for a missing mandatory field or a duplicate remote address) is not shown in the view under that context's path" | agrees | Touches no config-editor validation hint display |
| `docs/architecture/config/syntax.md` | Design decisions | same | "A deactivated list entry never shares its key with another entry of the same list." | agrees | AC-12 and AC-13 use `ze:ordered` for ExaBGP `flow route` and `l2vpn vpls` sequences, which this decision explicitly preserves |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | anchored to `peer.go` | "With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop, and validates against its declaration" | agrees | Migration emits `ze exabgp plugin` external endpoints that answer query mode cleanly; AC-3 explicit `--family` keeps query mode valid |
| `docs/architecture/route-selection.md` | Design decisions | anchored to `session_write.go` | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block." | agrees | Touches no connected-routes autoload or RIB next-hop resolution |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `session_write.go` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | AC-11's FRR AS_SET interop scenario adds no unrelated kernel capability requirements |
| `docs/architecture/testing/interop.md` | Design decisions | same | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | Touches no historical 4.2 `api-flow` stop condition |
| `docs/architecture/testing/interop.md` | Design decisions | same | "Repair the scoped VPN helper startup race in spec #4." | agrees | Touches no VPN helper startup race |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `ze-bgp-conf.yang` | "we should use/store the hash of the yang we pre-compiled and check against it to prevent to use changed yang cache" | agrees | Any YANG description update in `ze-bgp-conf.yang` regenerates the YANG glue cache via `./le yang glue update` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "A fresh download generates the built-in YANG cache on its first build. Git tracks the source and generator." | agrees | Keeps the generated YANG cache untracked and regenerated from source |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "The interactive CLI and config editor follow shell key conventions: Ctrl+C cancels active overlays or confirmation prompts and clears the input line without quitting" | agrees | Touches no interactive CLI or config editor keybinding |
| `standards/rfc/short/rfc4724.md` | Compliance Checklist | Required Reading | "[RFC4724-4-1] [MUST] The End-of-RIB marker MUST be sent by a BGP speaker to its peer once it completes the initial routing update (including the case when there is no update to send) for an address family after the BGP session is established. (Section 4)" | agrees | Initial-sync EOR stays sent and deduplicated by `claimInitialSyncEOR`; AC-7 only lets an explicit script `announce eor` send an additional marker after initial sync, which RFC 4724 does not forbid |
| `standards/rfc/short/rfc9774.md` | Compliance Checklist | AC-11 Task | "[RFC9774-3-1] [MUST NOT] MUST NOT advertise BGP UPDATE messages containing AS_SETs or AS_CONFED_SETs (§3)" | agrees | Default path stays conformant: Ze's own API, other plugins, config, and relayed non-bridge routes stay refused/withdrawn; AC-11 adds only the RFC 9774 Section 3 operator-configured transition exemption (owner 2026-10-22, 2026-10-24) for routes originated by a verified `ze exabgp plugin` process, recorded as an uncounted deviation in `rfc9774.md` |
| `docs/architecture/exabgp-bridge.md` | Facts | AC-7 (A-1) | "ExaBGP sends an End-of-RIB marker for every explicit `announce eor` command from a helper script, including after the session's initial-sync marker." | agrees | Matches already-implemented `AnnounceEOR` (`once=false`); `unverified` fact listed under `### Choices for Thomas` with what settles it |
| `docs/architecture/exabgp-bridge.md` | Facts | AC-3 (A-2) | "ExaBGP neighbor `family` configuration defaults to all known families when omitted or written as `family { all; }`, and restricts announced families to those explicitly listed otherwise." | agrees | AC-3 expands omitted/`all` families into explicit wrapper `--family` flags; `unverified` fact listed under `### Choices for Thomas` with what settles it |
| `docs/architecture/exabgp-bridge.md` | Facts | AC-6 (A-3) | "ExaBGP ignores `auto-flush false` since 4.0.4 (commit d337e1519 deleted the only reader of `neighbor.flush` in `peer.py`) and sends every announced route at once; 4.2.25, 5.0.1 and 6.0 only parse, compare and print `auto-flush`, and `flush adj-rib out` resends the outgoing RIB without releasing held routes." | agrees | Supports AC-6 accepting and dropping `auto-flush false` as a no-op |
| `docs/architecture/exabgp-bridge.md` | Facts | AC-11 | "ExaBGP 4.2, 5.0 and 6.0 parse parenthesized ASN lists such as `as-path ( 3 4 )` and `as-path [ 65001 ] ( 65002 65003 )` into BGP AS_SET segments in route announcements." | agrees | AC-11 translates both forms in `bridge_attribute.go`; `unverified` fact listed under `### Choices for Thomas` with what settles it |
| `docs/architecture/exabgp-bridge.md` | Facts | AC-12..AC-15 | "ExaBGP 4.2, 5.0 and 6.0 accept nameless `l2vpn { vpls { ... } }` blocks (each appending a separate route), repeated `flow { route <name> { ... } }` blocks (each appending a separate route), and recursive `inherit` merging of neighbor and template sections; on scalar conflicts 4.2 and 5.0 `Scope.transfer` let the template win whereas 6.0 `resolve.py` keeps the neighbor's value." | agrees | Supports AC-12..AC-14 (done) and AC-15 merging `capability`, `family` and `nexthop` blocks with the neighbor winning on conflict per 6.0 |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An ExaBGP config through `ze exabgp migrate` or `ze config migrate`; a helper script line through the bridge; a `.ci` case through the exabgp runner

### Transformation Path
1. Migration parses the ExaBGP tree and marks each node it translates in a consumption ledger
2. Any unmarked node is refused with its path, the reason and the fix (or, for a documented difference, a notice naming the differences page)
3. The bridge translates a script line to a Ze command; a command Ze refuses, or a request the bridge cannot complete, answers the script with the error answer of the exabgp-6 spec
4. Events the script subscribed to reach it, or a Warn names the event type the bridge cannot encode

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Script and bridge | text lines and the version's error answer | No |
| Bridge and engine | text commands up, JSON events down | No |
| Migration and config | Ze config tree out; refusal list | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/exabgp/`, `internal/component/bgp/`, `internal/core/bgp/attribute/`, `internal/component/plugin/`, and `test/` for `as-path`, `ParseASPathText`, `AnnounceEOR`, `peer-flush`, and `request peer` (positive controls: `internal/exabgp/bridge/bridge_attribute.go`, `internal/component/bgp/plugins/cmd/update/update_text.go`, `internal/component/bgp/reactor/reactor_api_forward.go`, `internal/exabgp/bridge/bridge_muxconn.go`). No BGP-on-the-wire encoding format changes (BGP AS_SET segment type 1 and EOR markers are standard RFC 4271/4724 wire formats); the internal text command wire gains an AS_SET token spelling restricted to bridge-granted processes and an explicit-EOR flag on `announce eor`, while standalone `bridge_muxconn.go` switches from the stale `ze-bgp:peer-flush` RPC name to the existing `request peer <sel> flush` command.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `update text` `as-path` attribute | writer | `internal/exabgp/bridge/bridge_attribute.go` (`bridgeAttribute` `as-path` parser) | Translates ExaBGP `as-path ( ... )` and `[ ... ( ... ) ]` into `update text` | Change: emit set spelling only from bridge translation; plain sequences unchanged |
| `update text` `as-path` attribute | reader | `internal/component/bgp/plugins/cmd/update/update_text.go`, `internal/core/bgp/attribute/text.go` (`ParseASPathText`) | Parses `as-path` tokens into `attribute.ASPath` segments | Change: accept set spelling only when `CommandContext.Process` carries the daemon-minted bridge grant; refuse all other callers naming RFC 9774 Section 3 |
| `update text` `as-path` attribute | writer (unchanged callers) | CLI, external plugins, `test/plugin/*.ci`, static config | Existing callers write flat ASN sequences | Preserve: flat ASN sequences continue working unchanged; any set token from these callers is refused |
| `request peer <sel> flush` command | writer | `internal/plugins/exabgp/bridgerun/script.go` (`script.flush`) and `internal/exabgp/bridge/bridge_muxconn.go` (`formatFlushRequest`) | `bridgerun/script.go` already sends `request peer <sel> flush`; standalone `bridge_muxconn.go` sent stale `ze-bgp:peer-flush` | Change standalone `bridge_muxconn.go` to send `request peer <sel> flush`; `bridgerun/script.go` preserved |
| `request peer <sel> flush` command | reader | BGP peer-flush command handler in `internal/component/bgp/plugins/cmd/` | Dispatches flush to the peer reactor | Preserve: existing registered command unchanged |
| `announce eor` command | writer | `internal/exabgp/bridge/bridge_route_forms.go` (`convertEOR`) | Translates ExaBGP `announce eor` | Change: mark explicit EOR so `AnnounceEOR` bypasses initial-sync dedup |
| `announce eor` command | reader | `internal/component/bgp/reactor/reactor_api_forward.go` (`AnnounceEOR`) | Calls `claimInitialSyncEOR` before sending EOR | Change: explicit EOR sends marker unconditionally; internal initial-sync producers keep `claimInitialSyncEOR` |

### Integration Points
- The exabgp-6 spec's error answer writer (`AckMode` in `bridge_ack.go` as that spec reshapes it)
- `ze-bgp:peer-flush` command registration for the flush request

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | flush goes through the registered RPC; EOR through `AnnounceEOR` |
| No unintended coupling (components stay isolated) | Yes | the engine gains no ExaBGP knowledge; the EOR bypass is a flag on the command, not an ExaBGP check |
| No duplicated functionality (extends existing, does not recreate) | Yes | uses the exabgp-6 error answer and the mock's option refusal shape |
| Zero-copy preserved where applicable (refs, not copies) | N-A | control paths |
| Registration over hardcoding, outbound | Yes | no new registry |
| Registration over hardcoding, inbound | Yes | families come from the ExaBGP config, not from a default; the runner's directive set is the one it reads, refusing the rest |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | ExaBGP sends an EOR for every `announce eor`, including after initial sync | ExaBGP `api_eor` at the pin; read before Phase 3 | the bypass is wrong; refuse with the error answer instead | read ExaBGP source at the pin and quote the function | confirmed (`test/exabgp-compat/api/api-eor.ci` ported from ExaBGP `qa/api/api-eor` sends repeated IPv4/IPv6 EOR across steps 1/3/4/5 and passes; `AnnounceEOR` in `internal/component/bgp/reactor/reactor_api_forward.go` calls `announceEOR(..., false)`) |
| A-2 | The ExaBGP neighbor families are known at migration time | ExaBGP neighbor `family` block, defaults per ExaBGP | the bridge family list must follow ExaBGP's own default | migrate corpus test over `test/exabgp-compat/etc` | confirmed (`TestMigrateCorpusConsumesOrRefusesEveryNode` passes over 221 compat configs across `etc/`, `old-4.2/etc/`, `old-5.0/etc/`; `effectiveNeighborFamilies` in `migrate_family.go` expands omitted/`all`/`minimal` and explicit families into explicit `--family` flags) |
| A-3 | ExaBGP `auto-flush false` holds announcements until the script's `flush` | ExaBGP source at the pin | the leaf maps to another behaviour | read ExaBGP source and quote it | broken (2026-10-23): the only reader, `self._have_routes = self.neighbor.flush if update is None else update` in `peer.py`, was deleted by d337e1519 ("always check for new routes in outgoing RIB", first in 4.0.4). 4.2.25, 5.0.1 and f9bfb853b only parse, compare and print it, and send every route at once. `flush adj-rib out` resends the Adj-RIB-Out (`neighbor_rib_resend`), it releases nothing held. Resolved: the migration accepts `auto-flush` and writes nothing, and ze's unwired leaf is deleted (`TestMigrateAutoFlushAcceptedAndDropped`, `test/exabgp-compat/api/api-auto-flush.ci`) |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Migration refusals reject configs that migrate today | exabgp-compat encoding reds | each refusal names its fix; a documented difference is a notice, not a refusal |
| R-2 | Conflict with the exabgp-6 spec's in-flight edits | same files dirty | land after its phases touching `bridge_command.go`, `migrate.go`, `cmd_exabgp.go` |

## Blast Radius
| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | migrated configs refused, or scripts receiving errors where they received silence |
| How is it reverted? | one commit per row group |
| Who else touches this path? | `spec-exabgp-6-api-compatibility` (same files), `spec-plugin-optional-dependency-refusal` (the bridge's undeclared BGP dependency row) |

## Wiring Test (MANDATORY -- NOT deferrable)
| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze exabgp migrate` over every config in `test/exabgp-compat/etc` | → | migration consumption ledger | `TestMigrateCorpusConsumesOrRefusesEveryNode` |
| bridge over ExaBGP's API command corpus | → | `Translator.Line` and the error answer | `TestBridgeCorpusEveryLineTranslatedOrAnswered` |
| `.ci` case with an unknown `option=` line | → | `parseExaBGPCI` | `TestParseExaBGPCIRefusesUnknownOption` |
| `ze exabgp plugin` with no `--family` | → | `parsePluginArgs` | `TestWrapperFamilyExplicit` |
| script `announce eor` after initial sync (already implemented in `main`; regression proof) | → | `AnnounceEOR` (`once=false`) | `test/exabgp-compat/api/api-eor.ci` |
| script `announce route ... as-path [ 65001 ] ( 65002 65003 )` | → | bridge `as-path` set translation, update text set spelling under the bridge grant, `writeUpdateBody` exemption | `test/exabgp-compat/api/api-as-set.ci`, interop `bgp-exabgp-bridge-as-set-frr` |
| `send bgp ... update text` with the set spelling from Ze's API | → | update text refusal without the grant | `test/plugin/update-text-as-set-refused.ci` |

## Acceptance Criteria
| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | An ExaBGP config holding a node the migration does not translate | Migration refuses it with the ExaBGP path, why, and the exact fix, while still translating all supported ExaBGP configs cleanly; a documented difference (OPERATIONAL, multi-session) emits a notice naming `docs/exabgp/exabgp-differences.md` | Documented differences (`operational`, `multi-session`) and intentional no-ops (`auto-flush`) emit notices or are accepted per owner rulings rather than failing migration |
| AC-2 | Every config in `test/exabgp-compat/etc` and ExaBGP's own `qa/conf` at the pin | Every input node is explicitly marked consumed by a translator or refused with reason and fix; the corpus test passes on valid configs and fails on any unconsumed node with no refusal | Documented-difference notices and accepted no-ops (`auto-flush`) are explicitly marked consumed in the ledger |
| AC-3 | ExaBGP neighbor with families (including omitted/`all`), migrated | The wrapper endpoint's `--family` flags carry all effective families (`extractNeighborCaps` expands omitted/`all` instead of dropping them); `ze exabgp plugin` with no `--family` fails explicitly rather than narrowing to `ipv4/unicast` alone | None: omitting `--family` never falls back silently to `ipv4/unicast`; explicit `--family` lists all families declared on the neighbor |
| AC-4 | `ze exabgp migrate` on an ExaBGP config with `capability multi-session`, `capability operational` or a neighbor `operational` block | The warning fires, read from the input tree, naming the unsupported capability and `docs/exabgp/exabgp-differences.md` (note: `ze config migrate` is Ze-to-Ze schema migration, not ExaBGP migration) | Supported capabilities emit no warning; documented differences warn without aborting migration of the rest of the config |
| AC-5 | Script `flush` with `auto-flush false` | The flush reaches the peer through `request peer <sel> flush` (already working in `bridgerun/script.go`; fix remaining standalone `bridge_muxconn.go` path); when it fails, the script receives the error answer | Existing `bridgerun/script.go` flush dispatch stays unchanged |
| AC-6 | Migrated `auto-flush false` | Accepted and dropped cleanly: the migrated peer sends announcements at once, matching ExaBGP since 4.0.4 (A-3). Done 2026-10-23: `TestMigrateAutoFlushAcceptedAndDropped` | `auto-flush` is accepted as an explicit no-op because ExaBGP ignores it since 4.0.4 |
| AC-7 | Script `announce eor` after the family's initial-sync marker | Already implemented in `main` (verified 2026-12-06: `AnnounceEOR` in `reactor_api_forward.go` calls `announceEOR(..., false)` and `claimInitialSyncEOR` in `peer.go` documents the automatic-only rule without citing an RFC 4724 limit); regression proof (`api-eor.ci` / unit test) verifies explicit EOR is sent after initial sync | Internal initial-sync EOR producers keep `claimInitialSyncEOR` deduplication so initial sync still sends one marker per family |
| AC-8 | Bridge over ExaBGP's API command corpus (the `qa/api` lines and the 4.2 and 5.0 corpora the exabgp-6 spec adopts) | Every corpus line yields a valid Ze command or the version's error answer; the test fails on any line that yields neither | Lines documented as unsupported in `docs/exabgp/exabgp-differences.md` yield an explicit error answer rather than silence |
| AC-9 | A `.ci` case with `option=update:send-default-route` or any unread `option=` | The runner refuses the case, naming the unknown option line and the fix, while accepting every runner-owned and mock-BGP-owned option | Known runner options (`file`, `tcp_connections`, `serial`, `env`, `allowed*`) and known mock-BGP options (`asn`, `bind`, `frames`, `notification`, `open`, `timeout`, `update`) remain accepted |
| AC-10 | An event of a type a script subscribed to that the bridge cannot encode | A Warn once per event type names the event type while valid subscribed events keep delivering normally; a routine envelope (no message by design) stays at Debug | Routine no-message envelopes stay at Debug to avoid log noise; repeated unencodable events of the same type are deduplicated to one Warn |
| AC-11 | A script writes `announce route 10.0.0.0/24 next-hop 1.2.3.4 as-path [ 65001 ] ( 65002 65003 )`, and another `as-path ( 3 4 )` | Each reaches the peer with the AS_SET segment as written (RFC 9774 Section 3 operator exemption, owner 2026-10-22 and 2026-10-24); the same set sent through `send bgp ... update text` from Ze's API, another plugin or config is refused naming RFC 9774 Section 3; a set on a route the bridge did not originate is still withdrawn by the send guard; the AS_SET row of `oldAllowed` (`old_allowed_test.go`) is deleted and `docs/exabgp/exabgp-differences.md` drops the send paragraph; `standards/rfc/short/rfc9774.md` records the send-half deviation and RFC9774-3-1 gains the exempt polarity with a fresh discrimination record | `send bgp <peer> raw` keeps its existing test-instrument exemption; non-bridge senders stay refused and withdrawn under RFC 9774 Section 3 |
| AC-12 | `ze exabgp migrate` on a neighbor holding `l2vpn { vpls { endpoint 5; base 10702; offset 1; size 8; next-hop 192.0.2.1; } }` once, and again on a neighbor holding two nameless `vpls { ... }` blocks with different endpoints | Done and verified (`354b578409`, `86693d26c3`): one VPLS update per block, each carrying the same attribute and NLRI fields a named `vpls <name> { ... }` block with the same body gives; neither block is merged into the other (`TestMigrateNamelessVPLSBlocks` and config parser tests green) | Inline and named VPLS forms keep their existing translation |
| AC-13 | A neighbor whose `flow` block holds `route r1 { ... }` twice, with different `match` criteria | Done and verified (`354b578409`, `86693d26c3`): both routes are migrated in order; notes, warnings, and errors use `ListEntryKey` (`TestMigrateFlowRouteRepeatedName`, `TestCollectTemplatesReadsWrittenKey`, `TestMigrateNeighborRepeatedAddressKeepsWrittenAddress` green) | Non-ordered lists keep rejecting duplicate keys per `config/syntax.md` |
| AC-14 | A neighbor with `inherit T` and its own `l2vpn` and `flow` blocks, where template `T` holds routes of its own | Done and verified (`354b578409`, `f1d16c6c79`): the migrated peer carries both its own routes and the template's; chained templates resolve recursively with cycle detection, and unknown templates emit warnings (`TestMigrateInheritKeepsNeighborL2VPNAndFlow`, `TestMigrateChainedTemplateInheritanceAndCycleDetection` green) | Template-first ordering for distinct prefixes stays preserved per `rib-storage-design.md` |
| AC-15 | A neighbor with `inherit T` that writes its own `capability`, `family` or `nexthop` block, where template `T` holds a block of the same name with other keywords | The migrated peer carries the keywords of both blocks, and for a keyword both write, the neighbor's statement wins (matching ExaBGP 6.0 `resolve.py` `transfer`; 4.2/5.0 `Scope.transfer` merged sections but let the template win on scalar conflicts) | Keywords only in the template or only in the neighbor both survive; scalar conflicts pick the neighbor's value per ExaBGP 6.0 |

## End-to-End User Stories
| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | migrates an ExaBGP config with an IPv6 family | migrate, bridge family list, script announce | `test/exabgp-compat/encoding/` case for an IPv6 neighbor |
| 2 | migrates a config with `auto-flush false` and runs a helper that announces | migration drops the keyword; bridge, wire | new `test/exabgp-compat/api/api-auto-flush.ci`: announcements leave at once, as ExaBGP sends them |
| 3 | runs a helper that sends `announce eor` twice | bridge, `AnnounceEOR`, wire | `test/exabgp-compat/api/api-eor.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestMigrateCorpusConsumesOrRefusesEveryNode` | `internal/exabgp/migration/migrate_test.go` | AC-1, AC-2 | |
| `TestMigrateWritesBridgeFamilies` | same | AC-3 | |
| `TestWrapperFamilyExplicit` | `internal/plugins/exabgp/wrapper_test.go` | AC-3 | |
| `TestConfigMigrateWarnsOnInputCapabilities` | `internal/component/config/cli/cmd_migrate_test.go` | AC-4 | |
| `TestBridgeFlushReachesRegisteredRPC` | `internal/exabgp/bridge/bridge_muxconn_test.go` | AC-5 | |
| `TestExplicitEORBypassesInitialSyncClaim` | `internal/component/bgp/reactor/reactor_api_forward_test.go` | AC-7 | |
| `TestBridgeCorpusEveryLineTranslatedOrAnswered` | `internal/exabgp/bridge/bridge_corpus_test.go` | AC-8 | |
| `TestParseExaBGPCIRefusesUnknownOption` | `internal/test/cli/cmd_exabgp_test.go` | AC-9 | |
| `TestFleetWarnsOnUnencodableSubscribedEvent` | `internal/plugins/exabgp/bridgerun/fleet_test.go` | AC-10 | |
| `TestBridgeASPathSetForms` | `internal/exabgp/bridge/bridge_attribute_test.go` | AC-11: `( 3 4 )` and `[ 1 ( 2 3 ) ]` translate to the set spelling | |
| `TestUpdateTextASSetNeedsBridgeGrant` | `internal/component/bgp/plugins/cmd/update/update_text_test.go` | AC-11: set spelling accepted with the grant, refused without, reason names RFC 9774 Section 3 | |
| `TestWriteUpdateBodySendsBridgeOriginatedSet`, `TestWriteUpdateBodyWithdrawsOtherSet` | `internal/component/bgp/reactor/session_write_test.go` | AC-11: exemption by origin only; red with the exemption off | |
| `TestMigrateNamelessVPLSBlocks` | `internal/exabgp/migration/migrate_losses_test.go` | AC-12: one nameless block gives the update a named block with the same body gives; two nameless blocks give two updates with their own endpoints | written 2026-12-05, not run |
| `TestMigrateFlowRouteRepeatedName` | same | AC-13: both `route r1` blocks migrate in order; no note, warning or error names `r1#1` | |
| `TestMigrateInheritKeepsNeighborL2VPNAndFlow` | same | AC-14: the inheriting neighbor's own `l2vpn` and `flow` routes and the template's all reach the migrated peer | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| N-A | no numeric input added | N/A | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `api-eor` | `test/exabgp-compat/api/` | second explicit EOR reaches the peer | |
| `api-auto-flush` | `test/exabgp-compat/api/` | with `auto-flush false`, announcements leave at once (ExaBGP since 4.0.4) | |
| `api-check` | `test/exabgp-compat/api/` | runs once the mock reads `send-default-route`, or is refused by the runner until it does | |
| `cli-exabgp-migrate-untranslated-refused` | `test/parse/` | migrate refuses an untranslated node with its fix | |
| `api-as-set` | `test/exabgp-compat/api/` | AC-11: a script's AS_SET reaches the mock peer as written; green under `--dut exabgp` at the main pin first | |
| `update-text-as-set-refused` | `test/plugin/` | AC-11: the set spelling from Ze's API is refused with the reason | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| exabgp-compat suites against the pinned ExaBGP | `test/exabgp-compat/` | ExaBGP 5.0.13 and ExaBGP main (pins of the exabgp-6 spec) | Ze answers each line as ExaBGP does, the EOR and flush included | |
| `bgp-exabgp-bridge-as-set-frr` | `test/interop/scenarios/` | FRR (`no bgp reject-as-sets`) | AC-11: a bridge script's AS_SET is in FRR's table as written; red with the `writeUpdateBody` exemption off, image rebuilt | |

## Files to Modify
- `internal/exabgp/migration/migrate.go`, `migrate_bus.go`, `migrate_serialize.go` - consumption ledger, wrapper families for omitted/`all`, refusals
- `internal/plugins/exabgp/main.go` - explicit `--family` handling (replaces deleted `bridgeplugin/config.go`)
- `internal/exabgp/bridge/bridge_muxconn.go`, `internal/exabgp/bridge/bridge_batch.go` - standalone flush through the registered command path (SDK wrapper already works)
- `internal/test/cli/cmd_exabgp.go` - refuse unknown `option=` outside runner + mock sets
- `internal/plugins/exabgp/bridgerun/fleet.go` - Warn on unencodable subscribed events
- `internal/exabgp/bridge/bridge_attribute.go`, `internal/component/bgp/plugins/cmd/update/update_text.go`, `internal/core/bgp/attribute/text.go`, `internal/component/plugin/process/process.go`, `internal/component/bgp/reactor/session_write.go`, `internal/exabgp/bridge/old_allowed_test.go`, `internal/component/bgp/yang/ze-bgp-conf.yang`, `standards/rfc/short/rfc9774.md` - AC-11 AS_SET send half (bridge set parsing, update text set spelling under daemon-side process grant, `writeUpdateBody` exemption, RFC 9774 records)
- `docs/architecture/exabgp-bridge.md`, `docs/exabgp/exabgp-migration.md`, `docs/exabgp/exabgp-differences.md`

## Files to Create
- `internal/exabgp/bridge/bridge_corpus_test.go`
- `test/exabgp-compat/api/api-auto-flush.ci` and its script
- `test/parse/cli-exabgp-migrate-untranslated-refused.ci`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | `exabgp { bridge }` was deleted by `b3ed7e62ac`; wrapper endpoints use ordinary `bus { endpoint }` with `ze exabgp plugin --family` flags |
| YANG validation constraints | No | wrapper `--family` validation lives in `parsePluginArgs` (`internal/plugins/exabgp/main.go`), not in a bridge YANG leaf-list |
| YANG custom validators | No | |
| CLI commands/flags | No | |
| CLI grammar (keyword before value) | N-A | |
| Editor autocomplete | N-A | |
| Functional test for new RPC/API | N-A | no new RPC |
| Pipe completeness | N-A | |
| Env var registration | No | |
| Doctor check for runtime dependencies | No | |
| Prometheus counters/metrics | No | |
| BGP family surface (new SAFI / capability / attribute) | No | the bridge's family list follows the config; `ai/patterns/bgp-family.md` migration section 5b unchanged |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | |
| 2 | Config syntax changed? | Yes | `docs/exabgp/exabgp-migration.md` (family written, refusals) |
| 3 | CLI command added/changed? | No | |
| 4 | API/RPC added/changed? | No | |
| 5 | Plugin added/changed? | Yes | `docs/architecture/exabgp-bridge.md` |
| 6 | Has a user guide page? | Yes | `docs/exabgp/exabgp-migration.md` |
| 7 | Wire format changed? | No | |
| 8 | Plugin SDK/protocol changed? | No | |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `rfc/short/rfc4724.md`: explicit EOR after initial sync |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md` exabgp runner directives |
| 11 | Affects daemon comparison? | No | |
| 12 | Internal architecture changed? | No | |
| 13 | Route metadata keys added/changed? | No | |
| 14 | Prometheus counters added/changed? | No | |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/architecture/exabgp-bridge.md`, `docs/exabgp/exabgp-differences.md` declared by bridge files; also declared by files named here: `docs/architecture/config/syntax.md` (affected if it shows the bridge block without `family`), `docs/architecture/core-design.md` (unaffected: the engine gains no ExaBGP awareness; the EOR bypass is a flag on an existing command, confirmed in Phase 4), `docs/architecture/testing/ci-format.md` (affected: the exabgp runner refuses unknown `option=` lines). Run `./le spec citation anchors spec plan/release/fixes/spec-exabgp-bridge-refuses-untranslated.md` per phase and name any further declared page |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | migration page examples of the bridge block |

## Design presentation

### What changes

Every ExaBGP translation path — `ze exabgp migrate`, the `ze exabgp plugin` wrapper and bridge, AS_SET origination in `update text` and the BGP send guard, and the ExaBGP functional test runner — stops dropping or substituting untranslated input in silence. Migration tracks consumed input nodes in a runtime ledger, refuses untranslated nodes with path/reason/fix, expands omitted/`all` neighbor families into explicit wrapper `--family` flags, warns on documented differences (`operational`, `multi-session`, including neighbor `operational` blocks) from the input tree, and merges `capability`/`family`/`nexthop` blocks across `inherit` (AC-1..4, AC-15; AC-6, AC-7, and AC-12..14 are already done in `main`). The bridge sends standalone flushes through `request peer <sel> flush`, warns once per unencodable subscribed event type, proves every line of ExaBGP's API corpus yields a command or an error answer, and translates ExaBGP `as-path ( ... )` AS_SET segments under a daemon-side `process.Process` grant minted only for verified `ze exabgp plugin` endpoints while keeping non-bridge senders refused under RFC 9774 Section 3 (AC-5, AC-8, AC-10..11). The ExaBGP `.ci` runner refuses unknown `option=` directives outside the known runner and mock-BGP sets (AC-9).

### Before and after

1. **Untranslated ExaBGP config node (AC-1, AC-2):**
   - Before: `ze exabgp migrate` silently drops an unhandled ExaBGP leaf or container with exit 0.
   - After: `ze exabgp migrate` refuses the config, naming the unconsumed ExaBGP path, why it is not translated, and the operator fix (or emits a documented-difference notice naming `docs/exabgp/exabgp-differences.md` for `operational`/`multi-session`).
2. **Omitted or `all` family on a migrated neighbor (AC-3):**
   - Before: `extractNeighborCaps` leaves `Families` empty and `ze exabgp plugin` falls back to `ipv4/unicast` alone.
   - After: `ze exabgp migrate` writes explicit `--family` flags for every effective family on the wrapper endpoint, and `ze exabgp plugin` with no `--family` fails explicitly rather than narrowing to `ipv4/unicast`.
3. **Standalone bridge flush (AC-5):**
   - Before: `bridge_muxconn.go` sends the stale `ze-bgp:peer-flush` RPC name; errors are logged as Warn only.
   - After: `bridge_muxconn.go` sends `request peer <sel> flush` (matching `bridgerun/script.go`) and returns the version's error answer on failure.
4. **ExaBGP `as-path` with `AS_SET` (AC-11):**
   - Before: `announce route 10.0.0.0/24 next-hop 1.2.3.4 as-path [ 65001 ] ( 65002 65003 )` fails in the bridge or is withdrawn by `writeUpdateBody`.
   - After: a verified `ze exabgp plugin` process carries a daemon-minted grant on `process.Process`, allowing `update text` and `writeUpdateBody` to send the `AS_SET` segment as written, while Ze's own CLI, config, and all other plugins stay refused naming RFC 9774 Section 3.
5. **Template inheritance merging `capability`/`family`/`nexthop` (AC-15):**
   - Before: a neighbor's `capability`, `family`, or `nexthop` block replaces the inherited template block whole, losing template keywords.
   - After: `expandInheritance` merges both blocks keyword by keyword, with the neighbor's value winning on conflict (matching ExaBGP 6.0 `resolve.py`).
6. **Unknown `option=` in ExaBGP `.ci` cases (AC-9):**
   - Before: `parseExaBGPCI` silently ignores unrecognized `option=` lines.
   - After: `parseExaBGPCI` refuses any `option=` outside the union of runner-owned and mock-BGP-owned keys, naming the line and the fix.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Maintain a static allow-list of translated ExaBGP keywords instead of a runtime consumption ledger (AC-1, AC-2) | A second list drifts from the actual translation code; marking nodes as they are read proves consumption directly |
| Keep `ipv4/unicast` default when `--family` is omitted in `ze exabgp plugin` (AC-3) | Silent narrowing to IPv4 unicast is the defect this spec removes |
| Refuse explicit `announce eor` after initial sync with an error answer (AC-7, already done) | RFC 4724 Section 2 sets no one-EOR limit and ExaBGP sends every explicit EOR; owner rule gives ExaBGP precedence where no RFC MUST forbids it |
| Delete the RFC 9774 send guard or pass an AS_SET grant on the SDK wire (AC-11) | Deleting the guard violates RFC 9774 Section 3 and the owner's 2026-10-22 ruling; a wire grant could be claimed by any external plugin |

### Documents departed from

1. **`docs/architecture/api/process-protocol.md`**, section `Design decisions` (decision of 2026-11-23):
   - **Statement:** "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter"
   - **Before:** Every plugin capability/authorization derives solely from the bus-filter profile compiled for its identity; no per-process launch-command grant exists.
   - **After:** To preserve Thomas's 2026-10-22 and 2026-10-24 ruling that only ExaBGP compat (never Ze's API, config, or arbitrary external plugins) may originate `AS_SET` after `b3ed7e62ac` moved the ExaBGP bridge to an external `ze exabgp plugin` process, `Process.startExternal` mints one internal, non-wire boolean grant on `process.Process` solely when spawning a verified `ze exabgp plugin` endpoint; `process-protocol.md` documents this narrow launch-verified exception alongside the bus-filter profile rule.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Approve the narrow departure from `docs/architecture/api/process-protocol.md` (2026-11-23) for AC-11's daemon-side `process.Process` AS_SET grant (replacing the deleted internal `registry.Registration` grant after `b3ed7e62ac`) | (a) Recommended: mint the non-wire AS_SET grant on `process.Process` only for verified `ze exabgp plugin` endpoints; (b) expose an explicit per-endpoint bus config leaf instead | Pending approval |
| C-2 | Unverified Fact (A-1): "ExaBGP sends an End-of-RIB marker for every explicit `announce eor` command from a helper script, including after the session's initial-sync marker." Settled by reading `src/exabgp/reactor/api/command/announce.py` `announce_eor` at the 6.0 compatibility pin (note: `AnnounceEOR` already implements this in `main`) | (a) Confirm before closing AC-7 regression tests | Pending verification at pin |
| C-3 | Unverified Fact (A-2): "ExaBGP neighbor `family` configuration defaults to all known families when omitted or written as `family { all; }`, and restricts announced families to those explicitly listed otherwise." Settled by reading `src/exabgp/configuration/neighbor/family.py` at the 6.0 compatibility pin before implementing AC-3 | (a) Verify exact default family list at the 6.0 pin in AC-3 phase | Pending verification at pin |
| C-4 | Unverified Fact (AC-11): "ExaBGP 4.2, 5.0 and 6.0 parse parenthesized ASN lists such as `as-path ( 3 4 )` and `as-path [ 65001 ] ( 65002 65003 )` into BGP AS_SET segments in route announcements." Settled by reading `static/parser.py` `as_path` at the 4.2, 5.0 and 6.0 pins before implementing AC-11 | (a) Verify accepted bracket/parenthesis forms at the pins in AC-11 phase | Pending verification at pin |

## Implementation Steps

1. **Phase: Wiring** - corpus tests and runner test written red
2. **Phase: runner and migrate warnings** - AC-4, AC-9
3. **Phase: families** - AC-3, user story 1
4. **Phase: EOR and flush** - read ExaBGP at the pin (A-1, A-3), then AC-5 to AC-7
5. **Phase: consumption ledger** - AC-1, AC-2
6. **Phase: bridge corpus and events** - AC-8, AC-10
7. **Phase: AS_SET send half** - AC-11, after the registry work named in Task lands: `api-as-set` green under `--dut exabgp` first; then the grant, the set spelling, the exemption, each test red before; interop red with the exemption off; RFC 9774 records
8. **Phase: migration losses** - AC-12 to AC-14, each unit test red before its translation

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Correctness | each behaviour follows ExaBGP at the pin, quoted; RFC outranks only where it says MUST |
| Data flow | no ExaBGP knowledge enters the engine |
| Rule: no-layering | the family fallback is deleted, not kept beside the refusal |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| corpus tests | `TestMigrateCorpusConsumesOrRefusesEveryNode`, `TestBridgeCorpusEveryLineTranslatedOrAnswered` green, red when a refusal is removed |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | script lines that fail translation are answered, never executed partially |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read ExaBGP at the pin and the producer |
| Lint failure | Fix inline |
| Functional test fails | Check the AC |
| Audit finds a missing AC | Back to the relevant phase |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- Every drop sits after a successful parse; the parsers already refuse unknown words

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Explicit `announce eor` bypasses the initial-sync claim | refuse it with an error answer | RFC 4724 Section 2 sets no limit and ExaBGP sends it; owner rule: ExaBGP's behaviour wins where Ze is stricter without an RFC MUST |
| Runtime consumption ledger in the migration | a static list of translated keywords | a list is a second declaration that drifts |
| Bridge family list from the config, refused when empty | keep the `ipv4/unicast` default | the default is the defect |
| AC-12 and AC-13: the ExaBGP schema declares `flow route` and `l2vpn vpls` a sequence with the existing `ze:ordered` extension, widened from leaf-lists to lists and flex containers; three generic readers follow it: `allowsDuplicateParsedListEntries` (the hierarchical and the set parser), `parseFlex` for a nameless block, and `mergeFrom` for a container written twice (implemented 2026-12-05, verification owed) | a list of names in the generic parser; a new extension; modelling `flow route` as a flex container, whose named blocks already repeat | the engine names no feature (`ai/META-DECISIONS.md`, "Code and dependencies"); `ze:ordered` already means "a sequence, not a set, so a repeat is kept", and one declaration with one meaning is fewer facts than two; a flex block would turn an unknown section of a flow route from a refusal into a warning |
| AC-14: `expandInheritance` walks what the neighbor holds and keeps the template's routes first, then the neighbor's own; a leaf both set takes the value set first, as ExaBGP 6.0, with a warning because 4.2 and 5.0 differ (implemented 2026-12-05, verification owed) | ExaBGP's own order (the neighbor's routes first); the 4.2 and 5.0 scalar rule | ExaBGP's wire order follows neither list (`conf-template.ci` expects the template's route first), Ze owes no order between different prefixes (`docs/architecture/plugin/rib-storage-design.md`, decision of 2026-12-04), and the template-first order is the one the migration already wrote; 6.0 states the 4.2 rule was an accident ("The template won before 6.0") |
| AS_SET send half lives here (AC-11), moved from `spec-exabgp-6-api-compatibility.md` (owner, Thomas, 2026-10-24: "Move to bridge-refuses-untranslated") | keep it in the exabgp-6 spec | it is a bridge line Ze does not translate today, the mechanism this spec owns; the exabgp-6 spec closes with the receive half done |
| Only bridge-originated routes may carry an AS_SET (owner, 2026-10-22: "as_set allow it via the bridge but not directly from the plugin, so only exabgp compat can make it"), granted by a daemon-side process-manager flag on `process.Process` minted only for verified `ze exabgp plugin` endpoints (updated 2026-12-05 after `b3ed7e62ac` deleted the internal bridge plugin) | delete the send guard; an operator config leaf; a grant on the SDK wire | deleting the guard is ruled out by the owner; a grant on the wire can be claimed by any external plugin |

## Known Limitations
- AS_SET in `as-path` is AC-11 here (moved 2026-10-24). Other mistranslations that Ze refuses (`clear adj-rib out` without selector, `announce route-refresh` read as a route, `interface-set`) and absent vocabulary (`vpls`, `ping`) were handled by `spec-exabgp-6-api-compatibility` (closed 2026-10-24) and its journal rows, not here

## RFC Documentation (Scope: protocol)

Correct the comment above `claimInitialSyncEOR` and quote RFC 4724 Section 2 above the explicit-EOR path.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `zero-value-as-valid-answer.md` | 2026-09-06 | bridge `parseConfig` falls back to ipv4/unicast; migration writes no family |
| `check-cannot-see-the-change-it-looks-for.md` | 2026-09-06 | `findUnsupportedFeatures` reads the migrated tree |
| `unwired-feature.md` | 2026-10-22 | `auto-flush` written by migrate, read by nothing |
| `unwired-feature.md` | 2026-10-17 | bridge `announce eor` dropped by `claimInitialSyncEOR` |
| `gate-excludes-part-of-its-population.md` | 2026-09-06 | `discoverExaBGPSuite` drops unknown `option=` lines |
| `declared-format-contradicts-payload.md` | 2026-09-19 | bridge drops events that carry no BGP message |
| `conflicting-feature-contracts.md` | 2026-10-21 | migration `TestInterfaceSetExtCommunityRefusals` "dotted as number" red after asdot `asn.Parse` |
| `declared-format-contradicts-payload.md` | 2026-09-06 | `update` event to an API process: empty peer address, zero ASN, no `message` |
| `delegation-hands-the-callee-a-different-argv.md` | 2026-10-17 | bridge `clear adj-rib out` dispatches `clear bgp rib out` with no selector |
| `delegation-hands-the-callee-a-different-argv.md` | 2026-10-17 | bridge reads `announce route-refresh` as a route, sends `-refresh` |
| `parser-refuses-a-form-its-producer-emits.md` | 2026-10-17 | `update text` refuses the bridge's interface-set and rate-limit extended communities |
| `parser-refuses-a-form-its-producer-emits.md` | 2026-10-21 | bridge `as-path` refuses ExaBGP's `( )` AS_SET segment (AC-11) |
| `unwired-feature.md` | 2026-09-05 | `conf-watchdog` against `migrateProcesses` dropping the watchdog |
| `unwired-feature.md` | 2026-10-17 | bridge refuses `announce vpls`, `withdraw vpls` and `ping` |
| `unwired-feature.md` | 2026-10-17 | API-created peer does not attach the creating process |
| `zero-value-as-valid-answer.md` | 2026-10-20 | `convertEOR` expands a bare `announce eor` over every family |
| `silent-fall-through.md` | 2026-12-05 | `convertL2VPNToUpdate` drops a nameless `l2vpn { vpls { } }` block, and merges two (AC-12) |
| `silent-fall-through.md` | 2026-12-05 | `expandInheritance` drops an inheriting neighbor's own `l2vpn` and `flow` blocks (AC-14) |
| `parser-refuses-a-form-its-producer-emits.md` | 2026-12-05 | migrate refuses a repeated `flow route` name; the converter names the storage key (AC-13) |
| `silent-fall-through.md` | 2026-12-05 | `overlayNeighbor` replaces a template's `capability`, `family` or `nexthop` block whole when the inheriting neighbor writes its own (AC-15) |

20 rows.

## Rows found already fixed

| Class file | Date | Surface (short) | Evidence (2026-10-23) |
|------------|------|-----------------|-----------------------|
| `zero-value-as-valid-answer.md` | 2026-10-20 | `convertEOR` expands a bare eor over declared families | `convertEOR` (`bridge_route_forms.go`) answers `ipv4/unicast` for a bare `announce eor`, quoting ExaBGP's `api_eor` |
| `gate-excludes-part-of-its-population.md` | 2026-09-19 | `readExaBGPCase` drops `:json:` expectations | `readExaBGPCase` (`internal/le/interoplab/bgp/exabgp_case.go`) attaches each `json:` line to the frame above it and refuses an unknown step kind and an unread option |
| `parser-refuses-a-form-its-producer-emits.md` | 2026-10-14 | bridge `convertAnnounceSRPolicy` leftover tokens refused by `parseSRPolicySection` | 2026-10-24: fixed by the exabgp-6 spec's AC-28, af18a709d8 and 9dea34f1b9; the row is marked fixed |

## Rows examined, not owned

| Class file | Date | Surface (short) | Why |
|------------|------|-----------------|-----|
| `unwired-feature.md` | 2026-09-05 | `conf-watchdog` against `migrateProcesses` | the drop is fixed (`migrate.go` carries processes and binds bgp-watchdog); the open remainder is the watchdog sequence the fixture expects, a different mechanism |
| `silent-fall-through.md` | 2026-10-20 | exabgp bridge reaches BGP undeclared | owned by `spec-plugin-optional-dependency-refusal.md` |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Files to Modify names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints

### Goal Gates (MUST pass)
- [ ] AC-1..AC-15 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete
- [ ] Targeted tests pass: scoped `./le test unit pkg` runs of every changed package plus `./le test functional exabgp` for the api and encoding cases named above (GitHub CI verifies the pushed commit; no agent runs `./le verify`)
- [ ] Every A-N confirmed or broken
- [ ] Every item this spec did not do is a spec of its own, named here

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (N-A)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec + journal rows re-pointed
- [ ] **Commit B:** `remove plan/release/fixes/spec-exabgp-bridge-refuses-untranslated.md` only

---

## Implementation Summary

### What Was Implemented
- **Phase A (`ad7fb9a31d` — AC-5, AC-8, AC-9, AC-10):**
  - `internal/test/cli/cmd_exabgp.go` (`parseExaBGPCI`, `isKnownExaBGPMockOption`): refuses any `option=` directive outside the union of runner-owned and mock-BGP-owned keys, naming file, line, option, and fix (`TestParseExaBGPCIRefusesUnknownOption`).
  - `internal/exabgp/bridge/bridge_muxconn.go` (`formatFlushRequest`): routes standalone flush through `formatDispatchRequest` with `request peer <selector> flush`, matching `bridgerun/script.go`, returning ExaBGP error answers on refusal (`TestBridgeFlushReachesRegisteredRPC`).
  - `internal/exabgp/bridge/bridge_corpus_test.go` (`TestBridgeCorpusEveryLineTranslatedOrAnswered`): proves every non-empty command line in ExaBGP 4.2, 5.0, and `test/exabgp-compat/*/*.ci` yields either a Ze command, a local action, or an explicit error answer.
  - `internal/plugins/exabgp/bridgerun/fleet.go` (`Fleet.Broadcast`, `warnUnencodableOnce`, `deriveReceiveSubscription`) and `register_doctor_codes.go` (`codeDoctorUnencodableEvent`): warns once per unencodable subscribed event type under `doctor-exabgp-unencodable-event` while keeping routine no-message envelopes at Debug and silent text events silent (`TestFleetWarnsOnUnencodableSubscribedEvent`).
- **Phase B (`4e316c0c84` — AC-1, AC-2, AC-3, AC-4, AC-15):**
  - `internal/exabgp/migration/migrate_ledger.go` (`consumptionLedger`, `untranslatedNodeError`) wired across `migrate.go`, `migrate_routes.go`, `migrate_bus.go`, `migrate_api_events.go`, `migrate_receive_policy.go`, and `migrate_unimplemented.go`: records every consumed ExaBGP node and refuses any unconsumed leaf, multi-value, container, or list entry with path, reason, and fix (`TestMigrateCorpusConsumesOrRefusesEveryNode`, `test/parse/cli-exabgp-migrate-untranslated-refused.ci`).
  - `internal/exabgp/migration/migrate_family.go` (`effectiveNeighborFamilies`), `migrate_bus.go` (`extractNeighborCaps`, `buildWrapperRunCommand`), and `internal/plugins/exabgp/main.go` (`parsePluginArgs`): expands omitted, `all`, and `minimal` neighbor families into explicit `--family` flags and removes the silent `ipv4/unicast` fallback in `ze exabgp plugin` (`TestMigrateWritesBridgeFamilies`, `TestWrapperFamilyExplicit`).
  - `internal/exabgp/migration/yang/exabgp.yang` (`container operational`) and `migrate_unimplemented.go` (`untranslatedCapabilityWarning`, `operationalBlockWarning`): warns on `capability multi-session`, `capability operational`, and neighbor-level `operational` blocks citing `docs/exabgp/exabgp-differences.md` (`TestMigrateWarnsOnInputCapabilitiesAndOperational`).
  - `internal/exabgp/migration/migrate.go` (`overlayNeighbor`, `overlayCapability`, `overlayNexthop`): deleted `neighborBlocksReplaced` and merged `capability`, `family`, and `nexthop` blocks keyword by keyword with the neighbor winning on conflict per ExaBGP 6.0 (`TestMigrateInheritMergesCapabilityFamilyNexthop`).
- **Phase C-1 & C-2 (`e94827f166`, `4239bdb81c` — AC-11, AC-6/AC-11 functional + interop tests):**
  - `internal/component/plugin/process/process.go` (`Process.AllowsASSetOrigination`, `isVerifiedExaBGPPluginCommand`, `tokenizeShellWords`): mints an internal, immutable, non-wire boolean grant only for external processes launching a verified direct `ze exabgp plugin` command (`TestProcessAllowsASSetOrigination`, `TestVerifiedExaBGPPluginCommandBinaryPath`).
  - `internal/core/bgp/attribute/text.go` (`ParseASPathTextWithSets`, `ParseASPathArgsWithSets`, `ContainsASSet`) and `builder.go` (`Builder.SetASPathAttr`): preserves ordered multi-segment `AS_SEQUENCE`/`AS_SET` paths while keeping `ParseASPathText` refusing sets by default (`as_set_text_test.go`).
  - `internal/exabgp/bridge/bridge_attribute.go` (`arityASPath`, `takeASPathValue`, `takeASPathSegments`, `takeASPathDelimited`): translates ExaBGP `as-path ( ... )`, `[ ... ] ( ... )`, and `[ ... ( ... ) ]` forms (`TestBridgeASPathSetForms`).
  - `internal/component/bgp/plugins/cmd/update/update_text.go` (`ParseSendableUpdateTextWithProcess`, `handleUpdateText`, `parseCommonAttributeTextWithASSet`, `errASSetNotAllowed`) and `cursor.go`: gates parenthesized AS_SET tokens on `ctx.Process.AllowsASSetOrigination()`, refusing Ze CLI, API, internal plugins, and arbitrary external plugins naming RFC 9774 Section 3 (`TestUpdateTextASSetNeedsBridgeGrant`, `test/plugin/update-text-as-set-refused.ci`).
  - `internal/component/bgp/types/types.go` (`NLRIGroup.AllowASSet`, `NLRIBatch.AllowASSet` `json:"-"`) and `internal/component/bgp/reactor/` (`forward_pool.go`, `origin_build.go`, `origin_direct.go`, `origin_intake.go`, `peer.go`, `peer_initial_sync.go`, `reactor_api_batch.go`, `selected_origin.go`, `session_rfc9774.go`, `session_write.go`): propagates internal-only `allowASSet` into `Session.writeUpdateBodyWithOptions`, exempting only originated bridge routes (`fwdItem.originated && fwdItem.allowASSet` or explicit `allowASSet`) while keeping relayed, static, and non-bridge routes withdrawn and counted (`rfc9774_as_set_bridge_test.go`, `test/exabgp-compat/api/api-as-set.ci`, `test/exabgp-compat/api/api-auto-flush.ci`, interop `bgp-exabgp-bridge-as-set-frr`).
  - Deleted the AS_SET row from `internal/exabgp/bridge/old_allowed_test.go`, updated `old_commands_test.go` to pass a verified bridge `Process`, updated `standards/rfc/short/rfc9774.md` with the uncounted send-half deviation, and recorded 3 fresh `RFC9774-3-1` discrimination proofs in `standards/rfc/discrimination/rfc9774/RFC9774-3-1.json`.
- **Prior landed work verified in `main` (AC-6, AC-7, AC-12..AC-14):**
  - AC-6 (`auto-flush` dropped as no-op): `copySimpleFields` (`migrate.go`), `TestMigrateAutoFlushAcceptedAndDropped`, and new `test/exabgp-compat/api/api-auto-flush.ci`.
  - AC-7 (explicit `announce eor` bypasses initial-sync claim): `AnnounceEOR` (`reactor_api_forward.go`), `claimInitialSyncEOR` (`peer.go`), `test/exabgp-compat/api/api-eor.ci`.
  - AC-12..AC-14 (nameless VPLS, repeated FlowSpec route names, `inherit` keeping neighbor `l2vpn`/`flow`): commits `354b578409`, `86693d26c3`, `f1d16c6c79`.

### Bugs Found/Fixed
- While wiring the migration consumption ledger (AC-1/AC-2), `buildUpdateAttributeBlock` (`internal/exabgp/migration/migrate_routes.go`) was found not reading `bgp-prefix-sid-srv6` from parsed route attributes; fixed in `4e316c0c84` and covered by `TestMigrateCorpusConsumesOrRefusesEveryNode`.
- `old_commands_test.go` passed no `Process` to `ParseSendableUpdateText`, which would have refused ExaBGP 4.2/5.0 AS_SET corpus lines once the `oldAllowed` exemption was deleted; updated `oldJudge` to pass a verified `ze exabgp plugin` `Process` (`4239bdb81c`, `TestOldCommands50` 4250/4250 pass).

### Documentation Updates
- `docs/architecture/testing/ci-format.md` (`ad7fb9a31d`): documented runner refusal of unknown `option=` directives; source anchors `internal/test/cli/cmd_exabgp.go -- parseExaBGPCI, isKnownExaBGPMockOption, exaBGPClientEnv` and test anchor `TestParseExaBGPCIRefusesUnknownOption`.
- `docs/functional-tests.md` (`ad7fb9a31d` + closure hunk `tmp/hunk-77aa0034-functional-tests.patch`): documented runner + mock `option=` refusal with source/test anchors and repointed line 4854 from the closing spec path to `docs/exabgp/exabgp-differences.md`.
- `docs/exabgp/exabgp-migration.md` (`4e316c0c84`): documented consumption-ledger refusals, `multi-session`/`operational` notices, explicit `--family` flags, and keyword-by-keyword `capability`/`family`/`nexthop` inheritance merge with source anchors (`migrate_ledger.go`, `migrate_unimplemented.go`, `migrate_bus.go`, `migrate_family.go`, `migrate.go`).
- `docs/architecture/api/process-protocol.md` (`e94827f166`, `4239bdb81c`): added `### Launch-verified ExaBGP bridge AS_SET grant` and the narrow exception row in `## Design decisions` (approved departure `ad3635b590`) with source/test anchors `internal/component/plugin/process/process.go -- Process.AllowsASSetOrigination, isVerifiedExaBGPPluginCommand` and `TestProcessAllowsASSetOrigination`.
- `docs/architecture/exabgp-bridge.md` (`4239bdb81c`): added `## as-path AS_SET send translation and launch-verified grant` with source anchors (`bridge_attribute.go`, `process.go`, `update_text.go`, `session_write.go`) and updated Facts table references to bare stem.
- `docs/exabgp/exabgp-differences.md` (`4239bdb81c`): removed the AS_SET send-refusal bullet ("Four differences remain.") and updated the AS_SET summary.
- `standards/rfc/short/rfc9774.md` (`4239bdb81c`): recorded the uncounted owner-approved send-half deviation for `ze exabgp plugin` endpoints (`RFC9774-3-1`).
- `internal/component/bgp/yang/ze-bgp-conf.yang` (`4239bdb81c`): updated `session as-set` description to note the narrow `ze exabgp plugin` send exemption.
- `./le doc check all`: 0 issues on every ExaBGP, process-protocol, RFC 9774, ci-format, and functional-tests page (the 2 reported drift items in the shared checkout are unrelated: `docs/guide/dataplane-features.md` and `internal/le/cli/catalog/catalog.go`).

### Deviations from Plan
- **Broken assumption A-3 (`auto-flush false`):** ExaBGP deleted the only reader of `neighbor.flush` in commit `d337e1519` (4.0.4) and sends routes immediately. Rather than holding routes until `flush`, migration accepts and drops `auto-flush` as a no-op and Ze's unwired leaf was deleted (proven by `TestMigrateAutoFlushAcceptedAndDropped` and `test/exabgp-compat/api/api-auto-flush.ci`).
- **AC-4 test location/name:** The TDD plan originally named `TestConfigMigrateWarnsOnInputCapabilities` in `internal/component/config/cli/cmd_migrate_test.go`. Because `ze config migrate` is Ze-to-Ze schema migration while ExaBGP capability/operational warnings live in `internal/exabgp/migration/migrate_unimplemented.go` (noted in AC-4), the test landed as `TestMigrateWarnsOnInputCapabilitiesAndOperational` in `internal/exabgp/migration/migrate_losses_test.go`. The unrelated dead-code row `plan/journal/check-cannot-see-the-change-it-looks-for.md:22` for `cmd_migrate.go` remains open under `cmd_migrate.go`'s owner.
- **AC-7 unit test name:** Explicit EOR bypass (`AnnounceEOR` passing `once=false`) had already landed on `main` before Phase A with `TestManualEORPeerReceivesOnlyTheRequestedMarker` and `TestFailedEndOfRIBWriteHandsBackOnlyAnOwnedClaim` (`internal/component/bgp/reactor/reactor_api_forward_test.go`) plus `test/exabgp-compat/api/api-eor.ci` rather than adding a duplicate `TestExplicitEORBypassesInitialSyncClaim`.
- **AC-11 origin grant mechanism:** Following `b3ed7e62ac` (which removed the internal `bridgeplugin` and moved `ze exabgp plugin` to an external OS process), the non-wire grant moved from a Go-only `registry.Registration` field to an immutable daemon-minted `allowsASSetOrigination` field on `process.Process` (owner-approved departure `ad3635b590` from `docs/architecture/api/process-protocol.md` 2026-11-23).
- **AC-11 unit test file names:** Reactor send-guard tests landed in `internal/component/bgp/reactor/rfc9774_as_set_bridge_test.go` (following the `rfcNNNN_` naming convention) rather than `session_write_test.go`, and update-text gate tests landed in `internal/component/bgp/plugins/cmd/update/as_set_test.go` rather than `update_text_test.go`.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | A-3 assumed ExaBGP `auto-flush false` holds announced routes until the script sends `flush` | ExaBGP deleted the only reader of `neighbor.flush` in commit `d337e1519` (4.0.4) and sends every route immediately; 4.2.25, 5.0.1 and 6.0 only parse, compare and print `auto-flush` | Reading ExaBGP `peer.py` at the 4.2.25, 5.0.1 and 6.0 pins on 2026-10-23 | Accepted and dropped `auto-flush` as a no-op in `copySimpleFields`, deleted the unwired Ze leaf, documented the verified fact in `docs/architecture/exabgp-bridge.md`, and proved end-to-end with `test/exabgp-compat/api/api-auto-flush.ci` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Runtime migration consumption ledger refusing unconsumed nodes with path/reason/fix | Done | `internal/exabgp/migration/migrate_ledger.go:19` (`consumptionLedger`), `migrate.go:110` | Audited over all 221 compat corpus configs |
| Documented-difference notices for `multi-session`, `operational`, and neighbor `operational` block | Done | `internal/exabgp/migration/migrate_unimplemented.go:93` (`untranslatedCapabilityWarning`, `operationalBlockWarning`) | Cites `docs/exabgp/exabgp-differences.md` |
| Explicit `--family` expansion and removal of silent `ipv4/unicast` fallback | Done | `internal/exabgp/migration/migrate_family.go:54` (`effectiveNeighborFamilies`), `internal/plugins/exabgp/main.go:192` (`parsePluginArgs`) | Refuses missing `--family` with `opererr.New` |
| Standalone bridge flush through registered `request peer <sel> flush` and error answer on failure | Done | `internal/exabgp/bridge/bridge_muxconn.go:67` (`formatFlushRequest`) | Matches `bridgerun/script.go` |
| Accepted `auto-flush false` no-op matching ExaBGP since 4.0.4 | Done | `internal/exabgp/migration/migrate.go:982` (`copySimpleFields`) | Proven by `api-auto-flush.ci` |
| Explicit `announce eor` bypasses initial-sync claim | Done | `internal/component/bgp/reactor/reactor_api_forward.go:97` (`AnnounceEOR`), `peer.go:2832` (`claimInitialSyncEOR`) | Automatic initial-sync/replay keep claim dedup |
| ExaBGP API corpus test proving every line yields command, local action, or error answer | Done | `internal/exabgp/bridge/bridge_corpus_test.go:57` (`TestBridgeCorpusEveryLineTranslatedOrAnswered`) | Covers 4.2, 5.0, `test/exabgp-compat/*/*.ci` |
| ExaBGP `.ci` runner refuses unknown `option=` directives | Done | `internal/test/cli/cmd_exabgp.go:534` (`parseExaBGPCI`, `isKnownExaBGPMockOption`) | Refuses outside runner + mock union |
| Warn once per unencodable subscribed event type; routine envelopes stay Debug | Done | `internal/plugins/exabgp/bridgerun/fleet.go:245` (`Fleet.Broadcast`, `warnUnencodableOnce`), `register_doctor_codes.go:13` | Registered code `doctor-exabgp-unencodable-event` |
| AS_SET send half strictly for verified `ze exabgp plugin` endpoints; all other callers refused/withdrawn | Done | `internal/component/plugin/process/process.go:613` (`AllowsASSetOrigination`), `internal/core/bgp/attribute/text.go:312`, `internal/exabgp/bridge/bridge_attribute.go:671`, `internal/component/bgp/plugins/cmd/update/update_text.go:500`, `internal/component/bgp/reactor/session_write.go:910` | RFC 9774 §3 deviation + proofs + FRR interop |
| Migration losses: nameless VPLS, repeated FlowSpec names, `inherit` keeping `l2vpn`/`flow` and merging `capability`/`family`/`nexthop` | Done | `internal/exabgp/migration/migrate_routes.go`, `internal/exabgp/migration/migrate.go:706` (`overlayNeighbor`, `overlayCapability`, `overlayNexthop`) | ExaBGP 6.0 neighbor-wins conflict rule |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestMigrateCorpusConsumesOrRefusesEveryNode` (`migrate_ledger_test.go`), `test/parse/cli-exabgp-migrate-untranslated-refused.ci` | Refuses unconsumed nodes with path, why, fix |
| AC-2 | Done | `TestMigrateCorpusConsumesOrRefusesEveryNode` (`migrate_ledger_test.go`) | 221 compat corpus configs consumed without false refusal |
| AC-3 | Done | `TestMigrateWritesBridgeFamilies` (`migrate_ledger_test.go`), `TestWrapperFamilyExplicit` (`wrapper_test.go`), `test/plugin/exabgp-script-endpoints.ci` | Omitted/`all`/`minimal` expanded; missing `--family` refused |
| AC-4 | Done | `TestMigrateWarnsOnInputCapabilitiesAndOperational` (`migrate_losses_test.go`) | Reads input tree; warns citing `docs/exabgp/exabgp-differences.md` |
| AC-5 | Done | `TestBridgeFlushReachesRegisteredRPC` (`bridge_muxconn_test.go`) | Dispatches `request peer <sel> flush`; error answer on refusal |
| AC-6 | Done | `TestMigrateAutoFlushAcceptedAndDropped` (`migrate_auto_flush_test.go`), `test/exabgp-compat/api/api-auto-flush.ci` | Accepted as no-op; announcements leave immediately |
| AC-7 | Done | `test/exabgp-compat/api/api-eor.ci`, `TestManualEORPeerReceivesOnlyTheRequestedMarker`, `TestFailedEndOfRIBWriteHandsBackOnlyAnOwnedClaim` (`reactor_api_forward_test.go`) | `AnnounceEOR` calls `announceEOR(..., false)` |
| AC-8 | Done | `TestBridgeCorpusEveryLineTranslatedOrAnswered` (`bridge_corpus_test.go`) | 4.2, 5.0, `qa-api-ci`, and v4/v6 unsupported probes |
| AC-9 | Done | `TestParseExaBGPCIRefusesUnknownOption` (`cmd_exabgp_test.go`) | Refuses unknown `option=`, accepts all known runner/mock options and tracked fixtures |
| AC-10 | Done | `TestFleetWarnsOnUnencodableSubscribedEvent` (`fleet_test.go`) | Once-per-type Warn under `doctor-exabgp-unencodable-event`; routine envelopes at Debug |
| AC-11 | Done | `TestProcessAllowsASSetOrigination`, `TestParseASPathTextRefusesASSet`, `TestParseASPathTextWithSets`, `TestBridgeASPathSetForms`, `TestUpdateTextASSetNeedsBridgeGrant`, `TestWriteUpdateBodySendsBridgeOriginatedSet`, `TestWriteUpdateBodyWithdrawsOtherSet`, `test/exabgp-compat/api/api-as-set.ci`, `test/plugin/update-text-as-set-refused.ci`, `bgp-exabgp-bridge-as-set-frr`, `standards/rfc/discrimination/rfc9774/RFC9774-3-1.json` | `old_allowed_test.go` AS_SET row deleted; `TestOldCommands50` 4250/4250 pass |
| AC-12 | Done | `TestMigrateNamelessVPLSBlocks` (`migrate_losses_test.go`) | Landed in `354b578409`, `86693d26c3` |
| AC-13 | Done | `TestMigrateFlowRouteRepeatedName`, `TestCollectTemplatesReadsWrittenKey`, `TestMigrateNeighborRepeatedAddressKeepsWrittenAddress` (`migrate_losses_test.go`) | Landed in `354b578409`, `86693d26c3` |
| AC-14 | Done | `TestMigrateInheritKeepsNeighborL2VPNAndFlow`, `TestMigrateChainedTemplateInheritanceAndCycleDetection` (`migrate_losses_test.go`) | Landed in `354b578409`, `f1d16c6c79` |
| AC-15 | Done | `TestMigrateInheritMergesCapabilityFamilyNexthop` (`migrate_losses_test.go`) | Merges `capability`, `family`, `nexthop` keyword by keyword, neighbor wins |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestMigrateCorpusConsumesOrRefusesEveryNode` | Done | `internal/exabgp/migration/migrate_ledger_test.go:49` | Exact name |
| `TestMigrateWritesBridgeFamilies` | Done | `internal/exabgp/migration/migrate_ledger_test.go:208` | Exact name |
| `TestWrapperFamilyExplicit` | Done | `internal/plugins/exabgp/wrapper_test.go:395` | Exact name |
| `TestConfigMigrateWarnsOnInputCapabilities` | Changed | `internal/exabgp/migration/migrate_losses_test.go:500` (`TestMigrateWarnsOnInputCapabilitiesAndOperational`) | See Deviations: ExaBGP warnings live in `internal/exabgp/migration` |
| `TestBridgeFlushReachesRegisteredRPC` | Done | `internal/exabgp/bridge/bridge_muxconn_test.go:24` | Exact name |
| `TestExplicitEORBypassesInitialSyncClaim` | Changed | `internal/component/bgp/reactor/reactor_api_forward_test.go:299` (`TestManualEORPeerReceivesOnlyTheRequestedMarker`, `TestFailedEndOfRIBWriteHandsBackOnlyAnOwnedClaim`) + `test/exabgp-compat/api/api-eor.ci` | See Deviations: already landed on `main` |
| `TestBridgeCorpusEveryLineTranslatedOrAnswered` | Done | `internal/exabgp/bridge/bridge_corpus_test.go:57` | Exact name |
| `TestParseExaBGPCIRefusesUnknownOption` | Done | `internal/test/cli/cmd_exabgp_test.go:579` | Exact name |
| `TestFleetWarnsOnUnencodableSubscribedEvent` | Done | `internal/plugins/exabgp/bridgerun/fleet_test.go:1007` | Exact name |
| `TestBridgeASPathSetForms` | Done | `internal/exabgp/bridge/bridge_attribute_test.go:424` | Exact name |
| `TestUpdateTextASSetNeedsBridgeGrant` | Done | `internal/component/bgp/plugins/cmd/update/as_set_test.go:31` | File split to `as_set_test.go` |
| `TestWriteUpdateBodySendsBridgeOriginatedSet`, `TestWriteUpdateBodyWithdrawsOtherSet` | Done | `internal/component/bgp/reactor/rfc9774_as_set_bridge_test.go:45,153` | File named `rfc9774_as_set_bridge_test.go` for RFC 9774 tagging |
| `TestMigrateNamelessVPLSBlocks` | Done | `internal/exabgp/migration/migrate_losses_test.go:34` | Exact name |
| `TestMigrateFlowRouteRepeatedName` | Done | `internal/exabgp/migration/migrate_losses_test.go:97` | Exact name |
| `TestMigrateInheritKeepsNeighborL2VPNAndFlow` | Done | `internal/exabgp/migration/migrate_losses_test.go:158` | Exact name |
| `TestMigrateInheritMergesCapabilityFamilyNexthop` | Done | `internal/exabgp/migration/migrate_losses_test.go:409` | Added for AC-15 |
| `api-eor`, `api-auto-flush`, `api-as-set` | Done | `test/exabgp-compat/api/` | All 3 pass (`3/3`, 4.5s) |
| `cli-exabgp-migrate-untranslated-refused` | Done | `test/parse/cli-exabgp-migrate-untranslated-refused.ci` | Passes (`1/1`, 1.4s) |
| `update-text-as-set-refused` | Done | `test/plugin/update-text-as-set-refused.ci` | Passes (`1/1`, 1.6s) |
| `bgp-exabgp-bridge-as-set-frr` | Done | `test/interop/scenarios/bgp-exabgp-bridge-as-set-frr/`, `internal/le/interoplab/bgp/register_exabgp_bridge_as_set.go` | Registered and verified by `TestExaBGPBridgeInteropScenariosRegistered`; Docker run listed in Owed commands |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/exabgp/migration/migrate.go`, `migrate_bus.go`, `migrate_family.go`, `migrate_ledger.go`, `migrate_routes.go`, `migrate_unimplemented.go`, `migrate_api_events.go`, `migrate_receive_policy.go`, `yang/exabgp.yang` | Done | Consumption ledger, explicit families, operational warning, inherit merge (`4e316c0c84`) |
| `internal/plugins/exabgp/main.go` | Done | Refuses missing `--family` (`4e316c0c84`) |
| `internal/exabgp/bridge/bridge_muxconn.go` | Done | Flush routes through `formatDispatchRequest` (`ad7fb9a31d`) |
| `internal/test/cli/cmd_exabgp.go` | Done | Refuses unknown `option=` (`ad7fb9a31d`) |
| `internal/plugins/exabgp/bridgerun/fleet.go`, `register_doctor_codes.go` | Done | Once-per-type Warn on unencodable subscribed events (`ad7fb9a31d`) |
| `internal/exabgp/bridge/bridge_attribute.go`, `old_allowed_test.go`, `old_commands_test.go` | Done | AS_SET translation and corpus wiring (`e94827f166`, `4239bdb81c`) |
| `internal/core/bgp/attribute/text.go`, `builder.go` | Done | Multi-segment `AS_PATH` parser and `SetASPathAttr` (`e94827f166`, `4239bdb81c`) |
| `internal/component/plugin/process/process.go` | Done | Launch-verified `AllowsASSetOrigination` grant (`e94827f166`) |
| `internal/component/bgp/plugins/cmd/update/update_text.go`, `cursor.go` | Done | Bridge-gated AS_SET parsing and RFC 9774 §3 refusal (`4239bdb81c`) |
| `internal/component/bgp/types/types.go`, `reactor/*.go`, `yang/ze-bgp-conf.yang` | Done | Internal `AllowASSet` propagation and `writeUpdateBodyWithOptions` exemption (`4239bdb81c`) |
| `standards/rfc/short/rfc9774.md`, `standards/rfc/discrimination/rfc9774/RFC9774-3-1.json` | Done | Deviation documented + 3 fresh discrimination proofs (`4239bdb81c`) |
| `docs/architecture/exabgp-bridge.md`, `docs/exabgp/exabgp-migration.md`, `docs/exabgp/exabgp-differences.md`, `docs/architecture/api/process-protocol.md`, `docs/architecture/testing/ci-format.md`, `docs/functional-tests.md` | Done | All updated with source anchors |
| `internal/exabgp/bridge/bridge_corpus_test.go`, `test/exabgp-compat/api/api-auto-flush.ci`, `test/exabgp-compat/api/api-as-set.ci`, `test/parse/cli-exabgp-migrate-untranslated-refused.ci`, `test/plugin/update-text-as-set-refused.ci`, `test/interop/scenarios/bgp-exabgp-bridge-as-set-frr/` | Done | All created and verified |

### Audit Summary
- **Total items:** 15 acceptance criteria (AC-1..AC-15)
- **Done:** 15
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 4 minor plan deviations recorded in Deviations from Plan (A-3 broken assumption resolved; AC-4 test moved to `internal/exabgp/migration`; AC-7 already landed on `main`; AC-11 grant moved to `process.Process` after `b3ed7e62ac` with owner approval `ad3635b590`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Migration tracks every consumed input node and refuses untranslated settings with path, reason, and fix | Unit + Functional | `TestMigrateCorpusConsumesOrRefusesEveryNode` (PASS, 1.753s, 221 compat configs) + `./le test bgp parse cli-exabgp-migrate-untranslated-refused` (PASS 1/1, 1.4s) |
| Migrated wrappers declare explicit `--family` flags and refuse omitted `--family` rather than narrowing to `ipv4/unicast` | Unit + Functional | `TestMigrateWritesBridgeFamilies`, `TestWrapperFamilyExplicit`, and `test/plugin/exabgp-script-endpoints.ci` |
| Documented differences (`multi-session`, `operational`, neighbor `operational`) warn citing `docs/exabgp/exabgp-differences.md` | Unit | `TestMigrateWarnsOnInputCapabilitiesAndOperational` (`migrate_losses_test.go`) |
| Inherited `capability`, `family`, and `nexthop` blocks merge keyword by keyword with neighbor winning (ExaBGP 6.0) | Unit | `TestMigrateInheritMergesCapabilityFamilyNexthop` (`migrate_losses_test.go`) |
| Standalone flush reaches `request peer <sel> flush` and returns error answer on failure; `auto-flush false` sends immediately | Unit + Functional | `TestBridgeFlushReachesRegisteredRPC` (`bridge_muxconn_test.go`), `TestMigrateAutoFlushAcceptedAndDropped`, `./le test exabgp api api-auto-flush` (PASS) |
| Explicit `announce eor` sends a marker after initial sync while automatic producers keep dedup | Unit + Functional | `./le test exabgp api api-eor` (PASS) + `TestManualEORPeerReceivesOnlyTheRequestedMarker` / `TestFailedEndOfRIBWriteHandsBackOnlyAnOwnedClaim` (`reactor_api_forward_test.go`) |
| Every ExaBGP API corpus line yields a Ze command, local action, or explicit error answer | Unit | `TestBridgeCorpusEveryLineTranslatedOrAnswered`, `TestOldCommands50` (4250/4250), `TestOldCommands42` (`./le test unit pkg path ./internal/exabgp/bridge/` PASS, 56.868s) |
| ExaBGP `.ci` runner refuses unknown `option=` directives | Unit | `TestParseExaBGPCIRefusesUnknownOption` (`cmd_exabgp_test.go`) |
| Unencodable subscribed events warn once per type under registered doctor code while routine envelopes stay Debug | Unit | `TestFleetWarnsOnUnencodableSubscribedEvent` (`fleet_test.go`) |
| Verified `ze exabgp plugin` scripts originate `AS_SET` segments while Ze CLI, API, config, relayed routes, and other plugins stay refused/withdrawn under RFC 9774 §3 | Unit + Functional + RFC discrimination + Interop | `./le test unit pkg path ./internal/component/bgp/reactor/ run "TestWriteUpdateBodySendsBridgeOriginatedSet|TestWriteUpdateBodyWithdrawsOtherSet|TestRFC9774"` (PASS, 2.848s), `./le test bgp plugin update-text-as-set-refused` (PASS 1/1, 1.6s), `./le test exabgp api api-as-set` (PASS), `./le rfc discriminate stem rfc9774` (0 stale, 0 unproven), `TestExaBGPBridgeInteropScenariosRegistered` (PASS, 2.457s) for `bgp-exabgp-bridge-as-set-frr` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Delete unreachable `findUnsupportedFeatures` / `checkUnsupportedInPeerTree` in Ze-to-Ze `ze config migrate` (`internal/component/config/cli/cmd_migrate.go:270,282`) | AC-4 explicitly scopes capability warnings to `ze exabgp migrate` (`migrate_unimplemented.go`); `ze config migrate` is Ze-to-Ze schema migration, so deleting its dead helper is separate post-release cleanup | `plan/post-release/engineering/spec-config-migrate-remove-dead-unsupported-checks.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/exabgp-bridge-refuses-untranslated-e8759717-3310-4d8a-8288-b9ae2269c192.md` |
| `./le spec review check` | clean (`./le commit check ... tree HEAD^{tree}` returned `clean: true`, `verdict: clean` over all 66 `HEAD` code blobs including `internal/component/plugin/process/process.go` blob `49192b59d331dcb4f8eeaf1c3d9033084a9b9408` after sibling commit `3be9c1835d`) |
| Rounds | 1 |
| Reviewer lenses used | logic+wiring, security+edge-cases+ze-go-style (7-question pass), design-documents+RFC+spec-completeness |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | NOTE | `writeUpdateBodyAllowASSet` is an unexported convenience wrapper called only by `TestWriteUpdateBodySendsBridgeOriginatedSet`, while production routes flow through `s.sentForward.originated && s.sentForward.allowASSet` (also proven by `AnnounceNLRIBatch` in the same test) | `internal/component/bgp/reactor/session_write.go:902` | Non-blocking NOTE; recorded and proceeding |
| 2 | NOTE | `test/draft/parse/cli-exabgp-migrate-repeated-blocks.ci` from earlier AC-12..AC-14 work remains in `test/draft/parse/` while unit tests in `migrate_losses_test.go` already prove AC-12..AC-14 | `test/draft/parse/cli-exabgp-migrate-repeated-blocks.ci` | Non-blocking NOTE; recorded and proceeding |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/exabgp/bridge/bridge_corpus_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 9231 6 Dec 01:31 internal/exabgp/bridge/bridge_corpus_test.go` |
| `internal/exabgp/bridge/bridge_muxconn_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 4984 6 Dec 00:52 internal/exabgp/bridge/bridge_muxconn_test.go` |
| `internal/exabgp/migration/migrate_ledger.go` | Yes | `-rw-r--r--@ 1 thomas staff 7053 6 Dec 00:58 internal/exabgp/migration/migrate_ledger.go` |
| `internal/exabgp/migration/migrate_ledger_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 7916 6 Dec 01:17 internal/exabgp/migration/migrate_ledger_test.go` |
| `internal/component/plugin/process/as_set_grant_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 7191 6 Dec 01:10 internal/component/plugin/process/as_set_grant_test.go` |
| `internal/core/bgp/attribute/as_set_text_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 12737 6 Dec 01:12 internal/core/bgp/attribute/as_set_text_test.go` |
| `internal/component/bgp/plugins/cmd/update/as_set_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 5771 6 Dec 09:35 internal/component/bgp/plugins/cmd/update/as_set_test.go` |
| `internal/component/bgp/reactor/rfc9774_as_set_bridge_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 11292 6 Dec 09:55 internal/component/bgp/reactor/rfc9774_as_set_bridge_test.go` |
| `internal/le/interoplab/bgp/register_exabgp_bridge_as_set.go` | Yes | `-rw-r--r--@ 1 thomas staff 1401 6 Dec 09:38 internal/le/interoplab/bgp/register_exabgp_bridge_as_set.go` |
| `test/exabgp-compat/api/api-as-set.ci` (+ `etc/api-as-set.conf`, `etc/run/api-as-set.run`) | Yes | `-rw-r--r--@ 1 thomas staff 972 6 Dec 09:52 test/exabgp-compat/api/api-as-set.ci` |
| `test/exabgp-compat/api/api-auto-flush.ci` (+ `etc/api-auto-flush.conf`, `etc/run/api-auto-flush.run`) | Yes | `-rw-r--r--@ 1 thomas staff 595 6 Dec 09:52 test/exabgp-compat/api/api-auto-flush.ci` |
| `test/exabgp-compat/api/api-eor.ci` | Yes | `-rw-r--r-- 1 thomas staff 483 7 Sep 10:51 test/exabgp-compat/api/api-eor.ci` |
| `test/parse/cli-exabgp-migrate-untranslated-refused.ci` | Yes | `-rw-r--r--@ 1 thomas staff 1020 6 Dec 01:06 test/parse/cli-exabgp-migrate-untranslated-refused.ci` |
| `test/plugin/update-text-as-set-refused.ci` | Yes | `-rw-r--r--@ 1 thomas staff 2282 6 Dec 09:38 test/plugin/update-text-as-set-refused.ci` |
| `test/interop/scenarios/bgp-exabgp-bridge-as-set-frr/{frr.conf,ze.conf}` | Yes | `frr.conf` (536 B), `ze.conf` (1299 B) |
| `website/changes/fragments/exabgp-bridge-refuses-untranslated.md` | Yes | `-rw-r--r--@ 1 thomas staff 2744 6 Dec 10:30 website/changes/fragments/exabgp-bridge-refuses-untranslated.md` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1, AC-2 | Runtime consumption ledger refuses unconsumed ExaBGP nodes and consumes all 221 compat corpus configs | `consumptionLedger.check` (`internal/exabgp/migration/migrate_ledger.go:196`); `TestMigrateCorpusConsumesOrRefusesEveryNode` PASS (1.753s); `./le test bgp parse cli-exabgp-migrate-untranslated-refused` PASS (1/1, 1.4s) |
| AC-3 | Explicit `--family` flags expanded for omitted/`all`/`minimal`; missing `--family` refused in `ze exabgp plugin` | `effectiveNeighborFamilies` (`migrate_family.go:54`), `parsePluginArgs` (`internal/plugins/exabgp/main.go:192`); `TestMigrateWritesBridgeFamilies`, `TestWrapperFamilyExplicit` |
| AC-4 | Input-tree warnings for `multi-session`, `operational`, and neighbor `operational` block citing `docs/exabgp/exabgp-differences.md` | `untranslatedCapabilityWarning`, `operationalBlockWarning` (`migrate_unimplemented.go:93,158`); `TestMigrateWarnsOnInputCapabilitiesAndOperational` |
| AC-5 | Standalone flush uses `request peer <sel> flush` and returns error answer on failure | `formatFlushRequest` (`bridge_muxconn.go:67`); `TestBridgeFlushReachesRegisteredRPC` (`./le test unit pkg path ./internal/exabgp/bridge/` PASS, 56.868s) |
| AC-6 | `auto-flush false` accepted as no-op and announcements leave immediately | `copySimpleFields` (`migrate.go:982`); `TestMigrateAutoFlushAcceptedAndDropped`, `./le test exabgp api api-auto-flush` PASS |
| AC-7 | Explicit `announce eor` sends marker after initial sync; automatic sync/replay keep dedup | `AnnounceEOR` (`reactor_api_forward.go:97`), `claimInitialSyncEOR` (`peer.go:2832`); `./le test exabgp api api-eor` PASS |
| AC-8 | Every ExaBGP API corpus line yields Ze command, local action, or explicit error answer | `TestBridgeCorpusEveryLineTranslatedOrAnswered`, `TestOldCommands50` (4250/4250), `TestOldCommands42` PASS (56.868s) |
| AC-9 | Runner refuses unknown `option=` lines naming file, line, option, and fix | `parseExaBGPCI`, `isKnownExaBGPMockOption` (`internal/test/cli/cmd_exabgp.go:534,571`); `TestParseExaBGPCIRefusesUnknownOption` |
| AC-10 | Unencodable subscribed events warn once per type under registered doctor code; routine envelopes stay Debug | `Fleet.Broadcast`, `warnUnencodableOnce` (`bridgerun/fleet.go:245,387`), `codeDoctorUnencodableEvent` (`register_doctor_codes.go:13`); `TestFleetWarnsOnUnencodableSubscribedEvent` |
| AC-11 | Verified `ze exabgp plugin` scripts originate `AS_SET`; non-bridge callers refused naming RFC 9774 §3 and non-bridge routes withdrawn | `Process.AllowsASSetOrigination` (`process.go:613`), `handleUpdateText` (`update_text.go:1367`), `Session.writeUpdateBodyWithOptions` (`session_write.go:910`); reactor unit tests PASS (2.848s), `update-text-as-set-refused` PASS (1/1, 1.6s), `api-as-set` PASS, `./le rfc discriminate stem rfc9774` 0 stale / 0 unproven, `TestExaBGPBridgeInteropScenariosRegistered` PASS (2.457s) |
| AC-12..AC-14 | Nameless VPLS, repeated FlowSpec names, `inherit` keeping `l2vpn`/`flow` | `migrate_routes.go`, `migrate.go` (`354b578409`, `86693d26c3`, `f1d16c6c79`); `migrate_losses_test.go` |
| AC-15 | Inherited `capability`, `family`, `nexthop` merge keyword by keyword with neighbor winning | `overlayNeighbor`, `overlayCapability`, `overlayNexthop` (`migrate.go:706,758,822`); `TestMigrateInheritMergesCapabilityFamilyNexthop` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze exabgp migrate` untranslated node refusal | `test/parse/cli-exabgp-migrate-untranslated-refused.ci` | Yes (read file: runs `ze exabgp migrate exabgp.conf` on `unknown-exabgp-event`, asserts exit 1 + path + `cannot be migrated` + doc fix; PASS 1/1) |
| `ze exabgp migrate` explicit `--family` flags on wrapper endpoint | `test/plugin/exabgp-script-endpoints.ci` | Yes (read diff: asserts `--family` flags present on migrated `ze exabgp plugin` run lines and `ze config validate` passes) |
| `auto-flush false` immediate announcement | `test/exabgp-compat/api/api-auto-flush.ci` | Yes (read file: migrates `auto-flush false`, announces `1.1.0.0/24` without `flush`, asserts exact UPDATE wire frame; PASS) |
| Explicit `announce eor` after initial sync | `test/exabgp-compat/api/api-eor.ci` | Yes (read file: sends repeated `announce eor ipv4 unicast` and `ipv6 unicast` across steps 1/3/4/5 and asserts exact EOR wire frames; PASS) |
| Bridge script AS_SET origination | `test/exabgp-compat/api/api-as-set.ci` | Yes (read file: announces `as-path [ 65001 ] ( 65002 65003 )` and `as-path ( 3 4 )`, asserts exact 4-octet AS_PATH wire bytes with segment type `01` AS_SET; PASS) |
| Non-bridge `update text` AS_SET refusal | `test/plugin/update-text-as-set-refused.ci` | Yes (read file: flat sequence succeeds; bracketed seq+set, bracketed set, and bare set all refused with `RFC 9774 Section 3`, `ze exabgp plugin`, and `fix:`; PASS 1/1) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `test/exabgp-compat/api/api-eor.ci` (ported from ExaBGP `qa/api/api-eor`) asserts repeated explicit EOR markers after initial sync and passes; `AnnounceEOR` (`internal/component/bgp/reactor/reactor_api_forward.go:97`) sends every explicit EOR (`once=false`) |
| A-2 | confirmed | `TestMigrateCorpusConsumesOrRefusesEveryNode` passes across all 221 ExaBGP compat configs (`etc/`, `old-4.2/etc/`, `old-5.0/etc/`); `effectiveNeighborFamilies` (`migrate_family.go:54`) expands omitted/`all`/`minimal` and explicit families into explicit `--family` flags |
| A-3 | broken (resolved 2026-10-23) | ExaBGP commit `d337e1519` (4.0.4) deleted the only reader of `neighbor.flush`; `docs/architecture/exabgp-bridge.md:40`, `TestMigrateAutoFlushAcceptedAndDropped`, and `test/exabgp-compat/api/api-auto-flush.ci` confirm immediate announcement |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Config/migration syntax & refusals (`docs/exabgp/exabgp-migration.md`) | Anchors to `migrate_ledger.go`, `migrate_unimplemented.go`, `migrate_bus.go`, `migrate_family.go`, `migrate.go` | Yes (`./le doc check all`: 0 issues on page) |
| Bridge architecture & AS_SET grant (`docs/architecture/exabgp-bridge.md`) | Anchors to `bridge_attribute.go`, `process.go`, `update_text.go`, `session_write.go` | Yes (`./le doc check all`: 0 issues on page) |
| ExaBGP differences (`docs/exabgp/exabgp-differences.md`) | AS_SET send-refusal bullet removed ("Four differences remain."); updated send/receive AS_SET summary | Yes (`./le doc check all`: 0 issues on page) |
| Process protocol departure (`docs/architecture/api/process-protocol.md`) | `### Launch-verified ExaBGP bridge AS_SET grant` + `## Design decisions` row (`ad3635b590`); anchors to `process.go` and `as_set_grant_test.go` | Yes (`./le doc check all`: 0 issues on page) |
| Test runner directives (`docs/architecture/testing/ci-format.md`, `docs/functional-tests.md`) | Anchors to `cmd_exabgp.go` (`parseExaBGPCI`, `isKnownExaBGPMockOption`) + closing spec citation repointed to `docs/exabgp/exabgp-differences.md` | Yes (`./le doc check all`: 0 issues on both pages) |
| RFC compliance (`standards/rfc/short/rfc9774.md`, `standards/rfc/short/rfc4724.md`) | `./le rfc tree`: `rfc9774` MUST 3/3 Ze proven, `rfc4724` MUST 26/26 Ze proven; `RFC9774-3-1.json` has 3 fresh proofs | Yes |
| Spec citations (`./le spec citation`) | `git grep -n "plan/release/fixes/spec-exabgp-bridge-refuses-untranslated\.md"` returns 0 external citers (`docs/functional-tests.md`, `plan/records/release-user-defects-by-impact.md`, `plan/handover/2026-12-05-hook-false-refusals.md` all updated) | Yes |
