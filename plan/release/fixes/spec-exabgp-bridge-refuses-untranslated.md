# Spec: the ExaBGP bridge and migration refuse what they do not translate

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | ExaBGP 6.0, 5.0 and 4.2 compatibility is agreed; a migrated config or helper script that loses a family, a flush, an End-of-RIB or a capability warning in silence runs differently from ExaBGP with no sign to the operator |
| Depends | `spec-exabgp-6-api-compatibility` (closed 2026-10-24; its item 2 defines the error answer a script receives, which this spec uses for every refusal, and it edits the same files) |
| Phase | - |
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
| A-1 | ExaBGP sends an EOR for every `announce eor`, including after initial sync | ExaBGP `api_eor` at the pin; read before Phase 3 | the bypass is wrong; refuse with the error answer instead | read ExaBGP source at the pin and quote the function | unvalidated |
| A-2 | The ExaBGP neighbor families are known at migration time | ExaBGP neighbor `family` block, defaults per ExaBGP | the bridge family list must follow ExaBGP's own default | migrate corpus test over `test/exabgp-compat/etc` | unvalidated |
| A-3 | ExaBGP `auto-flush false` holds announcements until the script's `flush` | ExaBGP source at the pin | the leaf maps to another behaviour | read ExaBGP source and quote it | WRONG (2026-10-23): the only reader, `self._have_routes = self.neighbor.flush if update is None else update` in `peer.py`, was deleted by d337e1519 ("always check for new routes in outgoing RIB", first in 4.0.4). 4.2.25, 5.0.1 and f9bfb853b only parse, compare and print it, and send every route at once. `flush adj-rib out` resends the Adj-RIB-Out (`neighbor_rib_resend`), it releases nothing held. Resolved: the migration accepts `auto-flush` and writes nothing, and ze's unwired leaf is deleted |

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
